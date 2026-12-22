import {
	BulkComboResult,
	BulkSimCandidate,
	BulkSimCandidatesResult,
	BulkSimRequest,
	BulkSimResult,
	BulkSimStage,
	DistributionMetrics,
	ProgressMetrics,
	RaidSimRequest,
	RaidSimResult,
	RaidSimResultCombinationRequest,
	UnitMetrics,
} from './proto/api.js';
import { runConcurrentSim } from './sim_concurrent.js';
import { SimCancelledError, WorkerPool } from './worker_pool.js';

// Multi-core batch sim, after the MoP sim's browser bulk sim (ui/sim/wasm/bulk_sim there).
//
// One worker lists every combination of the batch (BulkSimCandidates in sim/core/bulksim.go), then
// the staged batch sim runs with each combination simmed on its own worker, all on the same seed
// sequence so they're compared fairly.
//
// The stages below MIRROR sim/core/bulksim_stages.go, which the local app runs: the same constants,
// functions (with the same names, camelCased) and order of decisions, so the browser and the local
// app give the same results. Keep the two in step; the Go side has the unit tests.

const PROGRESS_INTERVAL_MS = 250;

// --- Constants and stage settings (bulksim_stages.go) ---

const BULK_SIM_FINALISTS = 5;
const BULK_SIM_MIN_STAGED_COMBINATIONS = 20;
const BULK_SIM_CULLING_COEFFICIENT = 1.35;
const BULK_SIM_COMBINATION_LOG_MIN = 10;
const BULK_SIM_MAX_ADAPTIVE_PASSES = 2;
const BULK_SIM_ADAPTIVE_MAX_ITERATION_MULTIPLIER = 4;
const BULK_SIM_FINALIST_MAX_EXTRA_ITERATION_MULTIPLIER = 3;
const BULK_SIM_SURVIVOR_SOFT_CAP_MULTIPLIER = 2;
const BULK_SIM_LOW_STAGE_SURVIVOR_SCALE_REFERENCE = 1000;
const BULK_SIM_MEDIUM_STAGE_SURVIVOR_SCALE_REFERENCE = 100;
const BULK_SIM_Z95 = 1.96;
const BULK_SIM_PAIRED_INTERVAL_CONSERVATISM = Math.SQRT2;

interface BulkSimStageConfig {
	stage: BulkSimStage;
	minIterations: number;
	targetErrorPct: number;
	minSurvivors: number;
	maxSurvivors: number;
	cullingCoefficient: number;
}

const BULK_SIM_STAGE_CONFIGS: Array<BulkSimStageConfig> = [
	{ stage: BulkSimStage.BulkSimStageLow, minIterations: 100, targetErrorPct: 1, minSurvivors: 20, maxSurvivors: 100, cullingCoefficient: BULK_SIM_CULLING_COEFFICIENT },
	{ stage: BulkSimStage.BulkSimStageMedium, minIterations: 1000, targetErrorPct: 0.2, minSurvivors: 5, maxSurvivors: 25, cullingCoefficient: BULK_SIM_CULLING_COEFFICIENT },
	{ stage: BulkSimStage.BulkSimStageHigh, minIterations: 1000, targetErrorPct: 0.05, minSurvivors: 0, maxSurvivors: 0, cullingCoefficient: 0 },
];

// One combination, or the equipped gear, and everything simmed for it so far.
interface BulkSimEntry {
	candidate: BulkSimCandidate;
	// Slimmed (slimResult); the raid DPS and the first party's HPS keep their per-iteration values.
	result?: RaidSimResult;
	// Healers are ranked by HPS: their DPS is 0, or melee noise (a Holy Paladin's).
	rankByHps: boolean;
}

// The metric the batch ranks by: raid DPS, or for healers the first party's HPS (bulkSimEntry.score in
// bulksim_stages.go: in a healer sim the raid's has the co-healers' healing in it).
function entryScore(entry: BulkSimEntry): DistributionMetrics | undefined {
	return entry.rankByHps ? entry.result?.raidMetrics?.parties[0]?.hps : entry.result?.raidMetrics?.dps;
}
function entryIterations(entry: BulkSimEntry): number {
	return entryScore(entry)?.allValues.length ?? 0;
}
function entryAvg(entry: BulkSimEntry): number {
	return entryScore(entry)?.avg ?? 0;
}

// Sims each entry iterations[i] more, continuing its seed sequence, and merges that into its result.
type BulkSimExtend = (stage: BulkSimStage, entries: Array<BulkSimEntry>, iterations: Array<number>) => Promise<void>;

// Prepares the batch's gear sets before they're simmed (Sim.prepareBatchPlan): enchant checks, the gem
// pass. It may change, add or drop candidates.
export type BulkSimPlanPreparer = (plan: BulkSimCandidatesResult) => Promise<void>;

// signal cancels the batch: workerPool is terminated (stopping its sims mid-run, the only way to
// interrupt wasm), so it must be a pool only this batch uses. A cancelled batch returns an empty
// result without an error.
export async function runConcurrentBulkSim(
	request: BulkSimRequest,
	workerPool: WorkerPool,
	onProgress: (progress: ProgressMetrics) => void,
	signal?: AbortSignal,
	prepare?: BulkSimPlanPreparer,
): Promise<BulkSimResult> {
	const onAbort = () => workerPool.terminate();
	signal?.addEventListener('abort', onAbort);

	let result: BulkSimResult;
	try {
		if (signal?.aborted) {
			throw new SimCancelledError();
		}
		result = await runBatch(request, workerPool, onProgress, signal, prepare);
	} catch (e) {
		if (signal?.aborted) {
			result = BulkSimResult.create();
		} else {
			const errorResult = e instanceof Error ? e.message : String(e);
			console.error(errorResult);
			result = BulkSimResult.create({ errorResult: errorResult });
		}
	} finally {
		signal?.removeEventListener('abort', onAbort);
	}
	// The batch tab resets its pending state on the final result, so it's always sent.
	onProgress(ProgressMetrics.create({ finalBulkResult: result }));
	return result;
}

async function runBatch(
	request: BulkSimRequest,
	workerPool: WorkerPool,
	onProgress: (progress: ProgressMetrics) => void,
	signal?: AbortSignal,
	prepare?: BulkSimPlanPreparer,
): Promise<BulkSimResult> {
	const plan = await workerPool.bulkSimCandidates(request);
	if (plan.errorResult) {
		throw new Error(plan.errorResult);
	}
	if (prepare) {
		await prepare(plan);
	}

	const extend: BulkSimExtend = (stage, entries, iterations) => runExtend(plan, stage, entries, iterations, workerPool, onProgress, signal);
	const { baseline, results } = await runBulkSimStages(plan, request.bulkSettings?.fastMode ?? false, extend);
	return bulkSimResultFromStages(baseline, results, plan.maxResults);
}

// --- The stages (bulksim_stages.go) ---

async function bulkSimExtendTo(stage: BulkSimStage, entries: Array<BulkSimEntry>, target: number, extend: BulkSimExtend) {
	const todo: Array<BulkSimEntry> = [];
	const deltas: Array<number> = [];
	for (const entry of entries) {
		const delta = target - entryIterations(entry);
		if (delta > 0) {
			todo.push(entry);
			deltas.push(delta);
		}
	}
	if (todo.length > 0) {
		await extend(stage, todo, deltas);
	}
}

async function runBulkSimStages(
	plan: BulkSimCandidatesResult,
	fastMode: boolean,
	extend: BulkSimExtend,
): Promise<{ baseline: BulkSimEntry; results: Array<BulkSimEntry> }> {
	const baseCandidate = plan.candidates.find(c => c.isEquippedGear);
	if (!baseCandidate) {
		throw new Error('no base result for equipped gear found in bulk sim');
	}
	const baseline: BulkSimEntry = { candidate: baseCandidate, rankByHps: plan.rankByHps };
	let candidates: Array<BulkSimEntry> = plan.candidates
		.filter(c => !c.isEquippedGear)
		.map(candidate => ({ candidate, rankByHps: plan.rankByHps }));

	const userIterations = plan.iterations;
	const originalCount = candidates.length;
	// The culling keeps every combination that could still be one of the rows shown.
	const shownRows = Math.max(plan.maxResults, 1);

	// Versions of a gear set (the gem pass) are settled first, whatever the batch's size or Fast Mode,
	// with the low and medium stages' precision: they share the seeds, so the worse ones fall behind
	// fast. Versions still tied after that are within about 0.1% of each other, so only each set's best
	// goes on: simming every version to full precision would multiply the batch's cost.
	for (const config of BULK_SIM_STAGE_CONFIGS.slice(0, 2)) {
		if (bulkSimGearSetCount(candidates) == candidates.length) {
			break;
		}
		const iterations = await runBulkSimStage(config, userIterations, baseline, candidates, extend);
		candidates = cullBulkSimVersions(candidates, iterations, config.cullingCoefficient * bulkSimCombinationErrorMultiplier(originalCount));
	}
	candidates = bulkSimBestPerGearSet(candidates);

	const legacy = !fastMode || bulkSimShouldUseLegacy(userIterations, candidates.length, shownRows);
	for (const config of BULK_SIM_STAGE_CONFIGS) {
		if (legacy && config.stage != BulkSimStage.BulkSimStageHigh) {
			continue;
		}
		if (!bulkSimShouldRunStage(config, candidates.length, shownRows)) {
			continue;
		}
		const iterations = await runBulkSimStage(config, userIterations, baseline, candidates, extend);
		if (config.maxSurvivors > 0) {
			candidates = selectBulkSimSurvivors(candidates, iterations, config, originalCount, shownRows);
		}
	}

	await runBulkSimFinalistStage(baseline, candidates, extend);
	return { baseline, results: candidates };
}

async function runBulkSimStage(
	config: BulkSimStageConfig,
	userIterations: number,
	baseline: BulkSimEntry,
	candidates: Array<BulkSimEntry>,
	extend: BulkSimExtend,
): Promise<number> {
	const minIterations = bulkSimStageMinIterations(config, userIterations);
	await bulkSimExtendTo(config.stage, [baseline], minIterations, extend);

	let iterations = Math.max(minIterations, bulkSimTargetIterations(config.targetErrorPct, entryScore(baseline), candidates.length), entryIterations(baseline));
	const all = [baseline, ...candidates];
	await bulkSimExtendTo(config.stage, all, iterations, extend);

	const maxAdaptiveIterations = iterations * BULK_SIM_ADAPTIVE_MAX_ITERATION_MULTIPLIER;
	for (let pass = 1; pass <= BULK_SIM_MAX_ADAPTIVE_PASSES; pass++) {
		if (bulkSimObservedStageErrorPct(all, iterations, candidates.length) <= config.targetErrorPct) {
			break;
		}
		const target = Math.min(maxAdaptiveIterations, Math.max(iterations + 1, bulkSimStageTargetIterations(config.targetErrorPct, all, candidates.length)));
		if (target <= iterations) {
			break;
		}
		await bulkSimExtendTo(config.stage, all, target, extend);
		iterations = target;
	}
	return iterations;
}

async function runBulkSimFinalistStage(baseline: BulkSimEntry, results: Array<BulkSimEntry>, extend: BulkSimExtend) {
	// One version per gear set: the results show each set once.
	let finalists = topBulkSimEntries(bulkSimBestPerGearSet(results), BULK_SIM_FINALISTS);
	if (finalists.length < 2) {
		return;
	}
	const iterations = entryIterations(baseline);
	if (finalists.some(finalist => entryIterations(finalist) != iterations)) {
		return;
	}
	if (iterations == 0 || !bulkSimUnresolvedFinalistPair(finalists)) {
		return;
	}

	const budget = iterations * BULK_SIM_FINALIST_MAX_EXTRA_ITERATION_MULTIPLIER;
	let used = 0;
	while (used < budget && bulkSimUnresolvedFinalistPair(finalists)) {
		const additional = Math.min(iterations + used, budget - used);
		await bulkSimExtendTo(BulkSimStage.BulkSimStageFinalist, [baseline, ...finalists], iterations + used + additional, extend);
		used += additional;
		finalists = topBulkSimEntries(finalists, finalists.length);
	}
}

function bulkSimStageMinIterations(config: BulkSimStageConfig, userIterations: number): number {
	if (config.stage == BulkSimStage.BulkSimStageHigh && userIterations > 0) {
		return userIterations;
	}
	return config.minIterations;
}

function bulkSimStageMaxSurvivors(config: BulkSimStageConfig, count: number, shownRows: number): number {
	if (config.maxSurvivors == 0) {
		return 0;
	}
	let reference: number;
	switch (config.stage) {
		case BulkSimStage.BulkSimStageLow:
			reference = BULK_SIM_LOW_STAGE_SURVIVOR_SCALE_REFERENCE;
			break;
		case BulkSimStage.BulkSimStageMedium:
			reference = BULK_SIM_MEDIUM_STAGE_SURVIVOR_SCALE_REFERENCE;
			break;
		default:
			return Math.max(config.maxSurvivors, shownRows);
	}
	let maxSurvivors = config.maxSurvivors;
	if (count > reference) {
		const scale = Math.sqrt(count / reference);
		maxSurvivors = Math.max(maxSurvivors, Math.ceil(config.maxSurvivors * scale));
	}
	return Math.max(maxSurvivors, shownRows);
}

function bulkSimShouldRunStage(config: BulkSimStageConfig, count: number, shownRows: number): boolean {
	const maxSurvivors = bulkSimStageMaxSurvivors(config, count, shownRows);
	return maxSurvivors == 0 || count > maxSurvivors;
}

function bulkSimShouldUseLegacy(userIterations: number, count: number, shownRows: number): boolean {
	if (count < BULK_SIM_MIN_STAGED_COMBINATIONS) {
		return true;
	}
	return bulkSimStagedIterationsUpperBound(userIterations, count, shownRows) >= userIterations * count;
}

function bulkSimStagedIterationsUpperBound(userIterations: number, count: number, shownRows: number): number {
	let remaining = count;
	let iterations = 0;
	for (const config of BULK_SIM_STAGE_CONFIGS) {
		if (config.stage == BulkSimStage.BulkSimStageHigh) {
			break;
		}
		if (!bulkSimShouldRunStage(config, remaining, shownRows)) {
			continue;
		}
		iterations += bulkSimStageMinIterations(config, userIterations) * (remaining + 1);
		remaining = Math.min(remaining, bulkSimStageMaxSurvivors(config, remaining, shownRows));
	}
	return iterations + userIterations * (remaining + 1);
}

function bulkSimCombinationErrorMultiplier(count: number): number {
	return Math.sqrt(Math.max(1, Math.log10(Math.max(count, BULK_SIM_COMBINATION_LOG_MIN))));
}

function bulkSimTargetIterations(targetErrorPct: number, dps: DistributionMetrics | undefined, count: number): number {
	if (!dps || dps.avg <= 0) {
		return 0;
	}
	const targetError = (dps.avg * targetErrorPct) / 100;
	if (targetError <= 0) {
		return 0;
	}
	// x*x rather than pow: exact in both Go and JS, so both round the same way.
	const ratio = (dps.stdev * bulkSimCombinationErrorMultiplier(count)) / targetError;
	return Math.ceil(ratio * ratio);
}

function bulkSimStageTargetIterations(targetErrorPct: number, entries: Array<BulkSimEntry>, count: number): number {
	let target = 0;
	for (const entry of entries) {
		target = Math.max(target, bulkSimTargetIterations(targetErrorPct, entryScore(entry), count));
	}
	return target;
}

function bulkSimDpsError(dps: DistributionMetrics | undefined, iterations: number): number {
	if (!dps || iterations <= 0) {
		return 0;
	}
	return dps.stdev / Math.sqrt(iterations);
}

function bulkSimObservedStageErrorPct(entries: Array<BulkSimEntry>, iterations: number, count: number): number {
	let worst = 0;
	for (const entry of entries) {
		const dps = entryScore(entry);
		if (!dps || dps.avg <= 0) {
			continue;
		}
		worst = Math.max(worst, ((bulkSimDpsError(dps, iterations) * bulkSimCombinationErrorMultiplier(count)) / dps.avg) * 100);
	}
	return worst;
}

// The mean per-iteration DPS difference a - b over the iterations both ran, and its standard error;
// undefined when either has no per-iteration values.
function bulkSimPairedDiff(a: BulkSimEntry, b: BulkSimEntry): { diff: number; stdErr: number } | undefined {
	const aValues = entryScore(a)?.allValues ?? [];
	const bValues = entryScore(b)?.allValues ?? [];
	const n = Math.min(aValues.length, bValues.length);
	if (n == 0) {
		return undefined;
	}
	let sum = 0;
	let sumSq = 0;
	for (let i = 0; i < n; i++) {
		const d = aValues[i] - bValues[i];
		sum += d;
		sumSq += d * d;
	}
	const mean = sum / n;
	const variance = Math.max(0, sumSq / n - mean * mean);
	return { diff: mean, stdErr: Math.sqrt(variance / n) };
}

// Keeps the combinations that could still be one of the rows shown: the best shownRows always, any
// other unless it's statistically behind the cutoff, the last of those (selectBulkSimSurvivors in
// bulksim_stages.go).
function selectBulkSimSurvivors(
	results: Array<BulkSimEntry>,
	iterations: number,
	config: BulkSimStageConfig,
	originalCount: number,
	shownRows: number,
): Array<BulkSimEntry> {
	const intervalMultiplier = config.cullingCoefficient * bulkSimCombinationErrorMultiplier(originalCount);
	// Big batches keep more, counted in gear sets: versions of one set don't make a batch bigger.
	const maxSurvivors = bulkSimStageMaxSurvivors(config, bulkSimGearSetCount(results), shownRows);
	results = cullBulkSimVersions(results, iterations, intervalMultiplier);
	if (maxSurvivors == 0 || results.length <= maxSurvivors) {
		return results;
	}

	// maxSurvivors is at least shownRows, so there's a cutoff and something past it.
	const ranked = topBulkSimEntries(results, results.length);
	const keep = Math.min(Math.max(config.minSurvivors, shownRows), ranked.length);
	const cutoff = ranked[keep - 1];
	const cutoffLowerBound = entryAvg(cutoff) - bulkSimDpsError(entryScore(cutoff), iterations) * intervalMultiplier;

	let survivors = ranked.slice(0, keep);
	for (const result of ranked.slice(keep)) {
		if (bulkSimIsCulled(result, cutoff, cutoffLowerBound, iterations, intervalMultiplier)) {
			continue;
		}
		survivors.push(result);
	}

	const softCap = maxSurvivors * BULK_SIM_SURVIVOR_SOFT_CAP_MULTIPLIER;
	if (survivors.length > softCap) {
		survivors = topBulkSimEntries(survivors, softCap);
	}
	return survivors;
}

// Versions of one gear set (its items gemmed differently, see BulkSimCandidate.gearSet) share the
// seeds, so the set's best version pulls ahead of worse ones quickly. Those statistically behind it
// are dropped, by the same test as the cull, so they don't take the places of other gear sets.
function cullBulkSimVersions(results: Array<BulkSimEntry>, iterations: number, intervalMultiplier: number): Array<BulkSimEntry> {
	const best = bestEntryByGearSet(results);
	if (best.size == results.length) {
		return results;
	}
	return results.filter(result => {
		const b = best.get(result.candidate.gearSet)!;
		const bLowerBound = entryAvg(b) - bulkSimDpsError(entryScore(b), iterations) * intervalMultiplier;
		return result == b || !bulkSimIsCulled(result, b, bLowerBound, iterations, intervalMultiplier);
	});
}

function bestEntryByGearSet(entries: Array<BulkSimEntry>): Map<number, BulkSimEntry> {
	const best = new Map<number, BulkSimEntry>();
	for (const entry of entries) {
		const b = best.get(entry.candidate.gearSet);
		if (!b || entryAvg(entry) > entryAvg(b)) {
			best.set(entry.candidate.gearSet, entry);
		}
	}
	return best;
}

// The best version of each gear set, in the entries' order.
function bulkSimBestPerGearSet(entries: Array<BulkSimEntry>): Array<BulkSimEntry> {
	const best = bestEntryByGearSet(entries);
	return entries.filter(entry => best.get(entry.candidate.gearSet) == entry);
}

function bulkSimGearSetCount(entries: Array<BulkSimEntry>): number {
	return new Set(entries.map(entry => entry.candidate.gearSet)).size;
}

function bulkSimIsCulled(result: BulkSimEntry, best: BulkSimEntry, bestLowerBound: number, iterations: number, intervalMultiplier: number): boolean {
	const paired = bulkSimPairedDiff(result, best);
	if (paired) {
		return entryAvg(best) - entryAvg(result) > paired.stdErr * intervalMultiplier * BULK_SIM_PAIRED_INTERVAL_CONSERVATISM;
	}
	return entryAvg(result) + bulkSimDpsError(entryScore(result), iterations) * intervalMultiplier < bestLowerBound;
}

function bulkSimUnresolvedFinalistPair(sortedFinalists: Array<BulkSimEntry>): boolean {
	for (let i = 0; i + 1 < sortedFinalists.length; i++) {
		const upper = sortedFinalists[i];
		const lower = sortedFinalists[i + 1];
		const paired = bulkSimPairedDiff(lower, upper);
		if (!paired || paired.stdErr == 0) {
			continue;
		}
		if (Math.abs(entryAvg(upper) - entryAvg(lower)) <= BULK_SIM_Z95 * paired.stdErr) {
			return true;
		}
	}
	return false;
}

function bulkSimSignificantlyDifferent(a: BulkSimEntry, b: BulkSimEntry): boolean {
	const paired = bulkSimPairedDiff(a, b);
	if (paired) {
		return Math.abs(paired.diff) > BULK_SIM_Z95 * paired.stdErr;
	}
	const aErr = bulkSimDpsError(entryScore(a), entryIterations(a));
	const bErr = bulkSimDpsError(entryScore(b), entryIterations(b));
	return Math.abs(entryAvg(a) - entryAvg(b)) > BULK_SIM_Z95 * Math.sqrt(aErr * aErr + bErr * bErr);
}

// The best entries by mean, best first; ties keep their order (sort is stable).
function topBulkSimEntries(entries: Array<BulkSimEntry>, limit: number): Array<BulkSimEntry> {
	return entries
		.slice()
		.sort((a, b) => entryAvg(b) - entryAvg(a))
		.slice(0, limit);
}

// Each gear set shows once, with its best version.
function bulkSimResultFromStages(baseline: BulkSimEntry, results: Array<BulkSimEntry>, maxResults: number): BulkSimResult {
	const rows = topBulkSimEntries([...bulkSimBestPerGearSet(results), baseline], maxResults);
	return BulkSimResult.create({
		equippedGearResult: bulkSimComboResult(baseline),
		rankByHps: baseline.rankByHps,
		results: rows.map((entry, i) => {
			const row = bulkSimComboResult(entry);
			if (entry !== baseline) {
				row.itemsAdded = entry.candidate.itemsAdded;
				row.talentLoadout = entry.candidate.talentLoadout;
				row.sameAsEquipped = !bulkSimSignificantlyDifferent(entry, baseline);
			}
			if (i > 0) {
				row.tiedWithPrevious = !bulkSimSignificantlyDifferent(entry, rows[i - 1]);
			}
			return row;
		}),
	});
}

function bulkSimComboResult(entry: BulkSimEntry): BulkComboResult {
	return BulkComboResult.create({
		unitMetrics: entry.result?.raidMetrics?.parties[0]?.players[0],
		dpsError: BULK_SIM_Z95 * bulkSimDpsError(entryScore(entry), entryIterations(entry)),
		iterations: entryIterations(entry),
	});
}

// --- Running sims on the workers ---

// Sims each entry iterations[i] more, continuing its seed sequence, and merges that into its
// result. With at least as many entries as workers, each worker sims one at a time; with fewer, each
// one is split over all workers in turn so none sit idle.
async function runExtend(
	plan: BulkSimCandidatesResult,
	stage: BulkSimStage,
	entries: Array<BulkSimEntry>,
	iterations: Array<number>,
	workerPool: WorkerPool,
	onProgress: (progress: ProgressMetrics) => void,
	signal?: AbortSignal,
) {
	const totalIterations = iterations.reduce((sum, n) => sum + n, 0);
	const iterationsDone: Array<number> = new Array(entries.length).fill(0);
	let completedSims = 0;
	let lastReport = 0;
	const report = (force: boolean) => {
		const now = Date.now();
		if (!force && now - lastReport < PROGRESS_INTERVAL_MS) {
			return;
		}
		lastReport = now;
		onProgress(
			ProgressMetrics.create({
				bulkStage: stage,
				totalSims: entries.length,
				completedSims: completedSims,
				totalIterations: totalIterations,
				completedIterations: iterationsDone.reduce((a, b) => a + b, 0),
			}),
		);
	};
	report(true);

	const runTask = async (index: number, split: boolean) => {
		const entry = entries[index];
		const onTaskProgress = (pm: ProgressMetrics) => {
			if (pm.completedIterations > 0) {
				iterationsDone[index] = Math.min(pm.completedIterations, iterations[index]);
				report(false);
			}
		};
		const request = makeCandidateRequest(plan.baseRequest!, entry.candidate, iterations[index], entryIterations(entry));
		let result = split
			? await runConcurrentSim(request, workerPool, onTaskProgress, { quiet: true })
			: await workerPool.raidSimAsync(request, onTaskProgress, { quiet: true });
		if (!result || result.errorResult) {
			throw new Error(result?.errorResult || 'A batch sim returned no result.');
		}
		result = slimResult(result);
		if (entry.result) {
			// In seed order: what was simmed so far comes first.
			result = await workerPool.raidSimResultCombination(RaidSimResultCombinationRequest.create({ results: [entry.result, result] }));
			if (result.errorResult) {
				throw new Error(result.errorResult);
			}
		}
		entry.result = result;
		iterationsDone[index] = iterations[index];
		completedSims++;
		report(false);
	};

	// A cancel terminates the pool, which fails the running sims; this stops new ones starting.
	const throwIfCancelled = () => {
		if (signal?.aborted) {
			throw new SimCancelledError();
		}
	};

	const numWorkers = workerPool.getNumWorkers();
	if (entries.length < numWorkers) {
		for (let i = 0; i < entries.length; i++) {
			throwIfCancelled();
			await runTask(i, true);
		}
	} else {
		let next = 0;
		let failed = false;
		const lane = async () => {
			while (!failed && next < entries.length) {
				throwIfCancelled();
				const index = next++;
				try {
					await runTask(index, false);
				} catch (e) {
					failed = true;
					throw e;
				}
			}
		};
		await Promise.all(Array.from({ length: numWorkers }, lane));
	}
	throwIfCancelled();
	report(true);
}

function makeCandidateRequest(baseRequest: RaidSimRequest, candidate: BulkSimCandidate, iterations: number, seedOffset: number): RaidSimRequest {
	const request = RaidSimRequest.clone(baseRequest);
	const player = request.raid!.parties[0].players[0];
	player.equipment = candidate.equipment;
	if (candidate.talentLoadout) {
		player.talentsString = candidate.talentsString;
		player.glyphs = candidate.glyphs;
	}
	request.simOptions!.iterations = iterations;
	request.simOptions!.randomSeed = request.simOptions!.randomSeed + BigInt(seedOffset);
	// The stages compare combinations iteration by iteration.
	request.simOptions!.saveAllValues = true;
	request.simOptions!.debugFirstIteration = false;
	request.simOptions!.debug = false;
	return request;
}

// slimBulkSimResult in bulksim_stages.go: drops what the batch doesn't show (per-action, aura,
// resource and pet metrics, targets, logs) and every per-iteration value but the raid DPS's and the
// first party's HPS's (the ranking metrics).
// Results are slimmed the same way before they're merged, so merging stays consistent.
function slimResult(result: RaidSimResult): RaidSimResult {
	result.logs = '';
	const clearValues = (...dists: Array<DistributionMetrics | undefined>) => {
		for (const dist of dists) {
			if (dist) {
				dist.allValues = [];
			}
		}
	};
	(result.raidMetrics?.parties ?? []).forEach((party, i) => {
		clearValues(party.dps);
		if (i > 0) {
			clearValues(party.hps); // the first party's ranks healers (entryScore)
		}
		for (const player of party.players) {
			slimUnit(player);
			clearValues(player.dps, player.dpasp, player.threat, player.dtps, player.tmi, player.hps, player.tto);
		}
	});
	if (result.encounterMetrics) {
		result.encounterMetrics.targets = [];
	}
	return result;
}

function slimUnit(unit: UnitMetrics) {
	unit.actions = [];
	unit.auras = [];
	unit.resources = [];
	unit.pets = [];
}
