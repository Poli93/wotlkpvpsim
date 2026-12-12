import type { BatchGemOptimizer } from './components/suggest_gems_action.js';
import {
	BulkSimCandidate,
	BulkSimCandidatesResult,
	BulkSimStage,
	ComputeStatsRequest,
	ItemSpecWithSlot,
	ProgressMetrics,
	Raid as RaidProto,
} from './proto/api.js';
import { EquipmentSpec, ItemSlot, ItemSpec, Profession, SimGem, Stat, UnitStats } from './proto/common.js';
import { UIGem } from './proto/ui.js';
import { Database } from './proto_utils/database.js';
import { Gear } from './proto_utils/gear.js';
import { Stats } from './proto_utils/stats.js';
import { getEnumValues } from './utils.js';
import { SimCancelledError, WorkerPool } from './worker_pool.js';

// The batch sim's gem pass (BulkSettings.optimize_gems): every gear set is re-gemmed for its own
// caps with the spec's Suggest Gems rules, before the stages, the way the MoP sim's batch re-reforges
// every gear set first. Keeping your gems would sim a swap that moves your hit, expertise or ArP
// under or over its cap as worse than it is, since you'd re-gem for it.
//
// For every gear set (on the current talents) the batch sims:
//  - the gear set as before: the batch items' own gems, the replaced items' gems, Auto Gem's,
//  - and each gem set the rules pick for the whole gear set (one per version, see
//    GemOptimizer.getBatchVersions: for physical DPS specs, ArP aimed at its target and one and two
//    gems past it, and no ArP).
// They're versions of one gear set (BulkSimCandidate.gear_set): the stages drop the versions behind
// the set's best and show each gear set once, with its best version.
//
// The rules check a gear set's stats after every gem they place. Asking the sim each time would take
// hours for a big batch, so the stats come from a model: a gear set's stats without gems (one stats
// request per gear set), plus its gems' stats (and socket bonuses) through what a point of each stat
// adds to the final stats (a stats request per stat, once). Final stats are linear in gear stats
// (buffs and talents scale them, the way stat weights add bonus stats), so this is exact but for
// gem effects that aren't stats.

// The gear sets re-gemmed per round of stats requests, and how often the page gets to repaint.
const BULK_GEM_PASS_CHUNK = 32;
// Bonus stat amount used to measure what a point of a stat adds.
const BULK_GEM_PASS_PROBE = 1000;

export type BulkGemPass = (
	plan: BulkSimCandidatesResult,
	workerPool: WorkerPool,
	onProgress: (progress: ProgressMetrics) => void,
	signal?: AbortSignal,
) => Promise<void>;

export function makeBulkGemPass(optimizer: BatchGemOptimizer, db: Database): BulkGemPass {
	return (plan, workerPool, onProgress, signal) => runBulkGemPass(optimizer.forBatch(), db, plan, workerPool, onProgress, signal);
}

async function runBulkGemPass(
	optimizer: BatchGemOptimizer,
	db: Database,
	plan: BulkSimCandidatesResult,
	workerPool: WorkerPool,
	onProgress: (progress: ProgressMetrics) => void,
	signal?: AbortSignal,
) {
	const baseRequest = plan.baseRequest!;
	const player = baseRequest.raid!.parties[0].players[0];
	const isBlacksmith = [player.profession1, player.profession2].includes(Profession.Blacksmithing);
	const equipped = plan.candidates.find(candidate => candidate.isEquippedGear)!;
	const equippedGear = db.lookupEquipmentSpec(equipped.equipment!);

	// Talent loadouts other than the current talents keep their gems: the rules read the current talents.
	const toGem = plan.candidates.filter(candidate => !candidate.talentLoadout);
	// Every stat a gem or socket bonus could have.
	const stats = (getEnumValues(Stat) as Array<Stat>).filter(stat => ![Stat.StatEnergy, Stat.StatRage].includes(stat));
	const total = toGem.length;
	let done = 0;
	const report = () =>
		onProgress(
			ProgressMetrics.create({
				bulkStage: BulkSimStage.BulkSimStageGems,
				completedSims: done,
				totalSims: total,
				completedIterations: done,
				totalIterations: total,
			}),
		);
	const throwIfStopped = () => {
		if (signal?.aborted) {
			throw new SimCancelledError();
		}
	};
	report();

	// The player's final stats in a gear set, with bonus stats on top.
	const computeFinalStats = async (equipment: EquipmentSpec, bonusStats?: UnitStats): Promise<Array<number>> => {
		const request = ComputeStatsRequest.create({
			raid: withPlayer(baseRequest.raid!, equipment, bonusStats),
			encounter: baseRequest.encounter,
		});
		const result = await workerPool.computeStats(request);
		if (result.errorResult) {
			throw new Error(result.errorResult);
		}
		return Stats.fromProto(result.raidStats!.parties[0].players[0].finalStats).asArray();
	};

	// What a point of each stat adds to the final stats: perPoint[stat][finalStat].
	const ungemmedEquipped = equippedGear.withoutGems().asSpec();
	const [zero, ...probes] = await Promise.all(
		[undefined, ...stats].map(stat =>
			computeFinalStats(
				ungemmedEquipped,
				stat === undefined ? undefined : new Stats().withStat(stat, BULK_GEM_PASS_PROBE).toProto(),
			),
		),
	);
	const perPoint = probes.map(probe => probe.map((value, i) => (value - zero[i]) / BULK_GEM_PASS_PROBE));

	const statsModel = (ungemmedFinal: Array<number>) => (gear: Gear): Stats => {
		const gemStats = gear.statsFromGems(isBlacksmith).asArray();
		const final = ungemmedFinal.slice();
		stats.forEach((stat, i) => {
			const amount = gemStats[stat];
			if (amount) {
				const added = perPoint[i];
				for (let j = 0; j < final.length; j++) {
					final[j] += amount * added[j];
				}
			}
		});
		return new Stats(final);
	};

	const versionsByCandidate = new Map<BulkSimCandidate, Array<Gear>>();
	for (let start = 0; start < toGem.length; start += BULK_GEM_PASS_CHUNK) {
		throwIfStopped();
		const chunk = toGem.slice(start, start + BULK_GEM_PASS_CHUNK);
		const gears = chunk.map(candidate => db.lookupEquipmentSpec(candidate.equipment!));
		const ungemmedFinals = await Promise.all(gears.map(gear => computeFinalStats(gear.withoutGems().asSpec())));
		throwIfStopped();
		for (let i = 0; i < chunk.length; i++) {
			const gemSets = await optimizer.batchGemSets(gears[i], statsModel(ungemmedFinals[i]));
			versionsByCandidate.set(
				chunk[i],
				gemSets.map(gemSet => (gemSet.hasInactiveMetaGem(isBlacksmith) ? gemSet.withoutMetaGem() : gemSet)),
			);
		}
		done += chunk.length;
		report();
		// Let the page repaint (and the Cancel button work) between rounds.
		await new Promise(resolve => setTimeout(resolve, 0));
	}

	// The candidates and their versions; the equipped gear's versions are a gear set of their own
	// (the equipped gear is the baseline, not a result).
	const equippedRegemmed = Math.max(...plan.candidates.map(candidate => candidate.gearSet)) + 1;
	const candidates = new Array<BulkSimCandidate>();
	for (const candidate of plan.candidates) {
		candidates.push(candidate);
		const seen = new Set<string>([equipmentKey(candidate.equipment!)]);
		for (const gemSet of versionsByCandidate.get(candidate) ?? []) {
			const equipment = gemSet.asSpec();
			const key = equipmentKey(equipment);
			if (seen.has(key)) {
				continue;
			}
			seen.add(key);
			candidates.push(
				BulkSimCandidate.create({
					equipment: equipment,
					itemsAdded: changedItems(equipment, equipped.equipment!),
					gearSet: candidate.isEquippedGear ? equippedRegemmed : candidate.gearSet,
				}),
			);
		}
	}
	plan.candidates = candidates;

	// The sims only know the gems in the player's database: the equipped gear's and the batch's.
	const database = player.database!;
	const known = new Set(database.gems.map(gem => gem.id));
	for (const candidate of candidates) {
		for (const item of candidate.equipment!.items) {
			for (const gemId of item.gems) {
				const gem = gemId && !known.has(gemId) ? db.lookupGem(gemId) : null;
				if (gem) {
					database.gems.push(SimGem.fromJson(UIGem.toJson(gem), { ignoreUnknownFields: true }));
					known.add(gemId);
				}
			}
		}
	}
}

// The raid with the batch player wearing equipment (and bonus stats). Shallow copies: the rest,
// the player's database with it, is shared.
function withPlayer(raid: RaidProto, equipment: EquipmentSpec, bonusStats?: UnitStats): RaidProto {
	const [party, ...parties] = raid.parties;
	const [player, ...players] = party.players;
	return {
		...raid,
		parties: [{ ...party, players: [{ ...player, equipment: equipment, bonusStats: bonusStats }, ...players] }, ...parties],
	};
}

function equipmentKey(equipment: EquipmentSpec): string {
	return EquipmentSpec.toJsonString(equipment);
}

// The slots where equipment differs from the equipped gear: what the results show and Equip puts on.
function changedItems(equipment: EquipmentSpec, equipped: EquipmentSpec): Array<ItemSpecWithSlot> {
	const changed = new Array<ItemSpecWithSlot>();
	equipment.items.forEach((item, slot) => {
		const equippedItem = equipped.items[slot] ?? ItemSpec.create();
		if (!ItemSpec.equals(item, equippedItem)) {
			changed.push(ItemSpecWithSlot.create({ item: item, slot: slot as ItemSlot }));
		}
	});
	return changed;
}
