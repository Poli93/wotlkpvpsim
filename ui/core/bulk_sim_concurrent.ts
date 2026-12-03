import {
	BulkComboResult,
	BulkSimCandidate,
	BulkSimCandidatesResult,
	BulkSimRequest,
	BulkSimResult,
	Player,
	ProgressMetrics,
	RaidSimRequest,
	RaidSimResult,
	RaidSimResultCombinationRequest,
	UnitMetrics,
} from './proto/api.js';
import { EquipmentSpec, ItemSlot } from './proto/common.js';
import { runConcurrentSim } from './sim_concurrent.js';
import { SimCancelledError, WorkerPool } from './worker_pool.js';

// Multi-core batch sim, after the MoP sim's browser bulk sim (ui/sim/wasm/bulk_sim there).
//
// One worker lists every combination of the batch (BulkSimCandidates in sim/core/bulksim.go, the
// same plan the Go runner uses), then the combinations are simmed one per worker, all on the same
// seed sequence so they're compared fairly.
//
// Fast mode: a quick round of every combination at plan.startIterations, then the best
// plan.survivors and the equipped gear are extended to the full count. The extension only sims
// the remaining iterations, starting at seed + startIterations, and is merged with the quick round.
// Every iteration reseeds to seed + i, so that equals simming the full count from scratch, which
// is what the Go runner does (same results up to float rounding).

const PROGRESS_INTERVAL_MS = 250;

interface BulkSimTask {
	candidate: BulkSimCandidate;
	iterations: number;
	// Iterations already simmed for this candidate: the task continues the seed sequence there.
	seedOffset: number;
}

interface SimmedCandidate {
	candidate: BulkSimCandidate;
	result: RaidSimResult;
}

// Prepares a combination's gear for its sim (see Sim.prepareBatchGear); changedSlots are the slots
// the combination swaps items into.
export type BulkSimGearPreparer = (equipment: EquipmentSpec, player: Player, changedSlots: Array<ItemSlot>) => EquipmentSpec;

// signal cancels the batch: workerPool is terminated (stopping its sims mid-run, the only way to
// interrupt wasm), so it must be a pool only this batch uses. A cancelled batch returns an empty
// result without an error.
export async function runConcurrentBulkSim(
	request: BulkSimRequest,
	workerPool: WorkerPool,
	onProgress: (progress: ProgressMetrics) => void,
	signal?: AbortSignal,
	prepareGear?: BulkSimGearPreparer,
): Promise<BulkSimResult> {
	const onAbort = () => workerPool.terminate();
	signal?.addEventListener('abort', onAbort);

	let result: BulkSimResult;
	try {
		if (signal?.aborted) {
			throw new SimCancelledError();
		}
		result = await runBatch(request, workerPool, onProgress, signal, prepareGear);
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
	prepareGear?: BulkSimGearPreparer,
): Promise<BulkSimResult> {
	const plan = await workerPool.bulkSimCandidates(request);
	if (plan.errorResult) {
		throw new Error(plan.errorResult);
	}
	if (prepareGear) {
		const player = plan.baseRequest!.raid!.parties[0].players[0];
		for (const candidate of plan.candidates) {
			candidate.equipment = prepareGear(
				candidate.equipment!,
				player,
				candidate.itemsAdded.map(added => added.slot),
			);
			// The results show, and Equip puts on, exactly what was simmed.
			for (const added of candidate.itemsAdded) {
				added.item = candidate.equipment.items[added.slot];
			}
		}
	}
	if (!plan.candidates.some(c => c.isEquippedGear)) {
		throw new Error('no base result for equipped gear found in bulk sim');
	}
	const fullIterations = plan.iterations;
	const startIterations = plan.startIterations;

	// Quick round (or the only round, when fast mode doesn't cull).
	let simmed = await runPass(
		plan,
		plan.candidates.map(candidate => ({ candidate, iterations: startIterations, seedOffset: 0 })),
		workerPool,
		onProgress,
		signal,
	);
	sortByDps(simmed);

	let shown = simmed;
	let equipped = simmed.find(s => s.candidate.isEquippedGear)!;
	if (startIterations < fullIterations) {
		const survivors = simmed.slice(0, plan.survivors);
		const equippedSurvived = survivors.includes(equipped);
		const toExtend = equippedSurvived ? survivors : [...survivors, equipped];

		const extensions = await runPass(
			plan,
			toExtend.map(s => ({ candidate: s.candidate, iterations: fullIterations - startIterations, seedOffset: startIterations })),
			workerPool,
			onProgress,
			signal,
		);
		const extended = await Promise.all(
			toExtend.map(async (s, i) => {
				// In seed order: the quick round's iterations come first.
				const merged = await workerPool.raidSimResultCombination(
					RaidSimResultCombinationRequest.create({ results: [s.result, extensions[i].result] }),
				);
				if (merged.errorResult) {
					throw new Error(merged.errorResult);
				}
				return { candidate: s.candidate, result: merged };
			}),
		);

		equipped = extended.find(s => s.candidate.isEquippedGear)!;
		// The equipped gear's own row only shows when it made the cut on its own.
		shown = equippedSurvived ? extended : extended.filter(s => s !== equipped);
		sortByDps(shown);
	}

	return BulkSimResult.create({
		equippedGearResult: BulkComboResult.create({ unitMetrics: playerMetrics(equipped.result) }),
		results: shown.slice(0, plan.maxResults).map(s =>
			BulkComboResult.create({
				itemsAdded: s.candidate.itemsAdded,
				unitMetrics: playerMetrics(s.result),
				talentLoadout: s.candidate.talentLoadout,
			}),
		),
	});
}

// Sims every task and returns their results in task order. With at least as many tasks as workers,
// each worker sims one combination at a time; with fewer, each combination is split over all
// workers in turn so none sit idle.
async function runPass(
	plan: BulkSimCandidatesResult,
	tasks: Array<BulkSimTask>,
	workerPool: WorkerPool,
	onProgress: (progress: ProgressMetrics) => void,
	signal?: AbortSignal,
): Promise<Array<SimmedCandidate>> {
	const totalIterations = tasks.reduce((sum, task) => sum + task.iterations, 0);
	const iterationsDone: Array<number> = new Array(tasks.length).fill(0);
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
				totalSims: tasks.length,
				completedSims: completedSims,
				totalIterations: totalIterations,
				completedIterations: iterationsDone.reduce((a, b) => a + b, 0),
			}),
		);
	};
	report(true);

	const results: Array<SimmedCandidate> = new Array(tasks.length);
	const runTask = async (index: number, split: boolean) => {
		const task = tasks[index];
		const onTaskProgress = (pm: ProgressMetrics) => {
			if (pm.completedIterations > 0) {
				iterationsDone[index] = Math.min(pm.completedIterations, task.iterations);
				report(false);
			}
		};
		const request = makeCandidateRequest(plan.baseRequest!, task);
		const result = split
			? await runConcurrentSim(request, workerPool, onTaskProgress, { quiet: true })
			: await workerPool.raidSimAsync(request, onTaskProgress, { quiet: true });
		if (!result || result.errorResult) {
			throw new Error(result?.errorResult || 'A batch sim returned no result.');
		}
		results[index] = { candidate: task.candidate, result: slimResult(result) };
		iterationsDone[index] = task.iterations;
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
	if (tasks.length < numWorkers) {
		for (let i = 0; i < tasks.length; i++) {
			throwIfCancelled();
			await runTask(i, true);
		}
	} else {
		let next = 0;
		let failed = false;
		const lane = async () => {
			while (!failed && next < tasks.length) {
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
	return results;
}

function makeCandidateRequest(baseRequest: RaidSimRequest, task: BulkSimTask): RaidSimRequest {
	const request = RaidSimRequest.clone(baseRequest);
	const player = request.raid!.parties[0].players[0];
	player.equipment = task.candidate.equipment;
	if (task.candidate.talentLoadout) {
		player.talentsString = task.candidate.talentsString;
		player.glyphs = task.candidate.glyphs;
	}
	request.simOptions!.iterations = task.iterations;
	request.simOptions!.randomSeed = request.simOptions!.randomSeed + BigInt(task.seedOffset);
	request.simOptions!.debugFirstIteration = false;
	request.simOptions!.debug = false;
	return request;
}

// Only the DPS/HPS distributions are shown, and a batch can sim a thousand combinations, so drop
// the per-action, aura, resource and pet metrics and the logs. Results are slimmed the same way
// before they're merged, so merging stays consistent.
function slimResult(result: RaidSimResult): RaidSimResult {
	result.logs = '';
	for (const party of result.raidMetrics?.parties ?? []) {
		for (const player of party.players) {
			slimUnit(player);
		}
	}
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

function playerMetrics(result: RaidSimResult): UnitMetrics | undefined {
	return result.raidMetrics?.parties[0]?.players[0];
}

function sortByDps(simmed: Array<SimmedCandidate>) {
	simmed.sort((a, b) => (b.result.raidMetrics?.dps?.avg ?? 0) - (a.result.raidMetrics?.dps?.avg ?? 0));
}
