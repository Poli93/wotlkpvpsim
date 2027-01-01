import {
	ArmorType,
	EquipmentSpec,
	Faction,
	ItemSlot,
	Profession,
	SimDatabase,
	Stat, PseudoStat,
	RangedWeaponType,
	WeaponType,
	UnitReference,
	UnitReference_Type as UnitType,
} from './proto/common.js';
import { BulkSimCandidatesResult, BulkSimRequest, BulkSimResult, BulkSettings, Player as PlayerProto, ProgressMetrics, Raid as RaidProto } from './proto/api.js';
import { ComputeStatsRequest, ComputeStatsResult } from './proto/api.js';
import { RaidSimRequest, RaidSimResult } from './proto/api.js';
import { SimOptions } from './proto/api.js';
import { StatWeightsRequest, StatWeightsResult } from './proto/api.js';
import {
	DatabaseFilters,
	SimSettings as SimSettingsProto,
	SourceFilterOption,
	RaidFilterOption,
} from './proto/ui.js';
import { Database } from './proto_utils/database.js';
import { MAX_JC_GEMS } from './proto_utils/gear.js';
import { SimResult } from './proto_utils/sim_result.js';
import { enchantAppliesToItem } from './proto_utils/utils.js';
import { getBrowserLanguageCode, setLanguageCode } from './constants/lang.js';
import { Encounter } from './encounter.js';
import { Player, UnitMetadata } from './player.js';
import { Raid } from './raid.js';
import { EventID, TypedEvent } from './typed_event.js';
import { getEnumValues } from './utils.js';
import { SimCancelledError, WorkerPool } from './worker_pool.js';
import { runConcurrentBulkSim } from './bulk_sim_concurrent.js';
import type { BulkGemPass } from './bulk_gem_pass.js';
import { runConcurrentSim, runConcurrentStatWeights } from './sim_concurrent.js';

import * as OtherConstants from './constants/other.js';

// Per-browser setting (like the language), not part of saved/exported sim settings.
const CPU_CORES_STORAGE_KEY = `${OtherConstants.REPO_NAME}_wasmconcurrency`;

export type RaidSimData = {
	request: RaidSimRequest,
	result: RaidSimResult,
};

export type StatWeightsData = {
	request: StatWeightsRequest,
	result: StatWeightsResult,
};

export enum SimSettingCategories {
	Gear = 0,
	Talents,
	Rotation,
	Consumes,
	Miscellaneous, // Spec-specific settings, Distance from target, tank status, etc
	External, // Buffs and debuffs
	Encounter,
	UISettings, // # iterations, EP weights, filters, etc
}

// Core Sim module which deals only with api types, no UI-related stuff.
export class Sim {
	private readonly workerPool: WorkerPool;
	// Cancels the running batch sim (its own workers, see runBulkSim).
	private bulkSimAbort: AbortController | null = null;
	private raidSimAbort: AbortController | null = null;

	private iterations: number = 3000;
	private phase: number = OtherConstants.CURRENT_PHASE;
	private faction: Faction = Faction.Alliance;
	private fixedRngSeed: number = 0;
	private filters: DatabaseFilters = Sim.defaultFilters();
	private showDamageMetrics: boolean = true;
	private showThreatMetrics: boolean = false;
	private showHealingMetrics: boolean = false;
	private showExperimental: boolean = false;
	private showEPValues: boolean = false;
	private language: string = '';
	// Warmane hostile batching (see sim/core/hostile_batch.go). Periods: 0 = the sim's default.
	private hostileBatching: boolean = true;
	private batchPeriodMs: number = 0;
	private batchDriftMs: number = 0;
	// Warmane spell queue window (see sim/core/cast.go effectiveTimeWithQueue). Window: 0 = the sim's default.
	private spellQueueWindow: boolean = true;
	private spellQueueWindowMs: number = 0;
	// The player's round trip to the server (see sim/core/swap_timing.go). 0 = the sim's default.
	private pingMs: number = 0;
	// Warmane Input Delay (see sim/core/apl_input_delay.go): presses after the Player's Input Delay, plus the Ping after server events.
	private inputDelay: boolean = true;
	// Number of web workers a sim is split over; 0 = off (single worker).
	private wasmConcurrency: number = 0;

	readonly raid: Raid;
	readonly encounter: Encounter;

	private db_: Database | null = null;

	readonly iterationsChangeEmitter = new TypedEvent<void>();
	readonly phaseChangeEmitter = new TypedEvent<void>();
	readonly factionChangeEmitter = new TypedEvent<void>();
	readonly fixedRngSeedChangeEmitter = new TypedEvent<void>();
	readonly lastUsedRngSeedChangeEmitter = new TypedEvent<void>();
	readonly filtersChangeEmitter = new TypedEvent<void>();
	readonly showDamageMetricsChangeEmitter = new TypedEvent<void>();
	readonly showThreatMetricsChangeEmitter = new TypedEvent<void>();
	readonly showHealingMetricsChangeEmitter = new TypedEvent<void>();
	readonly showExperimentalChangeEmitter = new TypedEvent<void>();
	readonly showEPValuesChangeEmitter = new TypedEvent<void>();
	readonly languageChangeEmitter = new TypedEvent<void>();
	readonly hostileBatchingChangeEmitter = new TypedEvent<void>();
	readonly spellQueueWindowChangeEmitter = new TypedEvent<void>();
	readonly pingChangeEmitter = new TypedEvent<void>();
	readonly inputDelayChangeEmitter = new TypedEvent<void>();
	readonly wasmConcurrencyChangeEmitter = new TypedEvent<void>();
	readonly crashEmitter = new TypedEvent<SimError>();

	// Emits when any of the settings change (but not the raid / encounter).
	readonly settingsChangeEmitter: TypedEvent<void>;

	// Emits when any player, target, or pet has metadata changes (spells or auras).
	readonly unitMetadataEmitter = new TypedEvent<void>('UnitMetadata');

	// Emits when any of the above emitters emit.
	readonly changeEmitter: TypedEvent<void>;

	// Fires when a raid sim API call completes.
	readonly simResultEmitter = new TypedEvent<SimResult>();

	// Fires when a bulk sim API call starts.
	readonly bulkSimStartEmitter = new TypedEvent<BulkSimRequest>();
	// Fires when a bulk sim API call completes..
	readonly bulkSimResultEmitter = new TypedEvent<BulkSimResult>();

	private readonly _initPromise: Promise<any>;
	private lastUsedRngSeed: number = 0;

	// These callbacks are needed so we can apply BuffBot modifications automatically before sending requests.
	private modifyRaidProto: ((raidProto: RaidProto) => void) = () => { };
	// Healer sims: the healer team around the player (healer_roster.ts), sent as Raid.co_healers.
	private coHealers: (() => Array<PlayerProto>) = () => [];

	constructor() {
		this.workerPool = new WorkerPool(1);
		this.setWasmConcurrency(TypedEvent.nextEventID(), Sim.loadWasmConcurrency());
		this._initPromise = Database.get().then(db => {
			this.db_ = db;
		});

		this.raid = new Raid(this);
		this.encounter = new Encounter(this);

		this.settingsChangeEmitter = TypedEvent.onAny([
			this.iterationsChangeEmitter,
			this.phaseChangeEmitter,
			this.fixedRngSeedChangeEmitter,
			this.filtersChangeEmitter,
			this.showDamageMetricsChangeEmitter,
			this.showThreatMetricsChangeEmitter,
			this.showHealingMetricsChangeEmitter,
			this.showExperimentalChangeEmitter,
			this.showEPValuesChangeEmitter,
			this.languageChangeEmitter,
			this.hostileBatchingChangeEmitter,
			this.spellQueueWindowChangeEmitter,
			this.pingChangeEmitter,
			this.inputDelayChangeEmitter,
		]);

		this.changeEmitter = TypedEvent.onAny([
			this.settingsChangeEmitter,
			this.raid.changeEmitter,
			this.encounter.changeEmitter,
		]);

		TypedEvent.onAny([this.raid.changeEmitter, this.encounter.changeEmitter]).on(eventID => this.updateCharacterStats(eventID));
	}

	waitForInit(): Promise<void> {
		return this._initPromise;
	}

	// True when sims run as wasm in the browser (false when served by the local app, which already uses every core).
	isWasm(): Promise<boolean> {
		return this.workerPool.isWasm();
	}

	private async shouldUseWasmConcurrency(): Promise<boolean> {
		return this.wasmConcurrency >= 2 && this.workerPool.getNumWorkers() >= 2 && await this.workerPool.isWasm();
	}

	getWasmConcurrency(): number {
		return this.wasmConcurrency;
	}
	setWasmConcurrency(eventID: EventID, newWasmConcurrency: number) {
		if (newWasmConcurrency == this.wasmConcurrency) {
			return;
		}
		this.wasmConcurrency = newWasmConcurrency;
		try {
			window.localStorage.setItem(CPU_CORES_STORAGE_KEY, String(newWasmConcurrency));
		} catch (e) { }
		this.workerPool.isWasm().then(isWasm => {
			// The local app's net worker forwards to native code that already uses every core.
			if (isWasm) {
				const maxWorkers = navigator.hardwareConcurrency || 1;
				this.workerPool.setNumWorkers(Math.max(1, Math.min(this.wasmConcurrency, maxWorkers)));
			}
		});
		this.wasmConcurrencyChangeEmitter.emit(eventID);
	}

	// The saved setting, or by default half the cores (at most 4), like the Cata/MoP sims.
	private static loadWasmConcurrency(): number {
		let saved = NaN;
		try {
			saved = parseInt(window.localStorage.getItem(CPU_CORES_STORAGE_KEY) ?? 'NaN');
		} catch (e) { }
		if (!isNaN(saved)) {
			return saved;
		}
		const cores = navigator.hardwareConcurrency || 1;
		return cores > 1 ? Math.min(4, Math.floor(cores / 2)) : 0;
	}

	get db(): Database {
		return this.db_!;
	}

	setModifyRaidProto(newModFn: (raidProto: RaidProto) => void) {
		this.modifyRaidProto = newModFn;
	}
	setCoHealers(coHealers: () => Array<PlayerProto>) {
		this.coHealers = coHealers;
	}
	// The co-healers the healing encounter asks for (healer_roster.ts reads its team), none outside healer sims.
	getCoHealers(): Array<PlayerProto> {
		return this.raid.getHealingEncounter() ? this.coHealers() : [];
	}

	// withCoHealers: false for requests that only read the player's own stats.
	getModifiedRaidProto(withCoHealers: boolean = true): RaidProto {
		const raidProto = this.raid.toProto(false, true);
		this.modifyRaidProto(raidProto);
		if (withCoHealers) {
			raidProto.coHealers = this.getCoHealers();
		}

		// Remove any inactive meta gems, since the backend doesn't have its own validation.
		[raidProto.parties.flatMap(party => party.players), raidProto.coHealers].forEach(players => {
			players.forEach(player => {
				if (!player.equipment) {
					return;
				}

				let gear = this.db.lookupEquipmentSpec(player.equipment);
				let gearChanged = false;

				const isBlacksmith = [player.profession1, player.profession2].includes(Profession.Blacksmithing);

				// Disable meta gem if inactive.
				if (gear.hasInactiveMetaGem(isBlacksmith)) {
					gear = gear.withoutMetaGem();
					gearChanged = true;
				}

				// Remove bonus sockets if not blacksmith.
				if (!isBlacksmith) {
					gear = gear.withoutBlacksmithSockets();
					gearChanged = true;
				}

				if (gearChanged) {
					player.equipment = gear.asSpec();
				}
			});
		});

		return raidProto;
	}

	makeRaidSimRequest(debug: boolean): RaidSimRequest {
		const raid = this.getModifiedRaidProto();
		const encounter = this.encounter.toProto();

		// TODO: remove any replenishment from sim request here? probably makes more sense to do it inside the sim to protect against accidents

		return RaidSimRequest.create({
			raid: raid,
			encounter: encounter,
			simOptions: this.makeSimOptions({
				iterations: debug ? 1 : this.getIterations(),
				randomSeed: BigInt(this.nextRngSeed()),
				debugFirstIteration: true,
			}),
		});
	}

	// Sim options with the sim-wide mechanics settings (hostile batching, spell queue window) filled in.
	private makeSimOptions(base: Partial<SimOptions>): SimOptions {
		return SimOptions.create({
			...base,
			disableHostileBatching: !this.hostileBatching,
			batchPeriodMs: this.batchPeriodMs,
			batchDriftMs: this.batchDriftMs,
			disableSpellQueueWindow: !this.spellQueueWindow,
			spellQueueWindowMs: this.spellQueueWindowMs,
			pingMs: this.pingMs,
			disableInputDelay: !this.inputDelay,
		});
	}

	// gemPass: the batch's gem pass (bulk_gem_pass.ts), when Optimize Gems is on.
	async runBulkSim(bulkSettings: BulkSettings, bulkItemsDb: SimDatabase, onProgress: Function, gemPass?: BulkGemPass): Promise<BulkSimResult> {
		if (this.raid.isEmpty()) {
			throw new Error('Raid is empty! Try adding some players first.');
		} else if (this.encounter.targets.length < 1) {
			throw new Error('Encounter has no targets! Try adding some targets first.');
		}

		await this.waitForInit();

		const request = BulkSimRequest.create({
			baseSettings: this.makeRaidSimRequest(false),
			bulkSettings: bulkSettings,
		});

		if (request.baseSettings != null && request.baseSettings.simOptions != null) {
			request.baseSettings.simOptions.debugFirstIteration = false;
		}

		if (!request.baseSettings?.raid || request.baseSettings?.raid?.parties.length == 0 || request.baseSettings?.raid?.parties[0].players.length == 0) {
			throw new Error('Raid must contain exactly 1 player for bulk sim.');
		}

		// Attach the extra database to the player.
		const playerDatabase = request.baseSettings.raid.parties[0].players[0].database;
		playerDatabase?.items.push(...bulkItemsDb.items);
		playerDatabase?.enchants.push(...bulkItemsDb.enchants);
		playerDatabase?.gems.push(...bulkItemsDb.gems);

		this.bulkSimStartEmitter.emit(TypedEvent.nextEventID(), request);

		// Debugging: "?bulkRunner=go" in the address runs the batch through the Go runner (in one wasm
		// worker), the code the local app uses, to compare it with the browser's mirror of it.
		const forceGoRunner = new URLSearchParams(window.location.search).get('bulkRunner') == 'go';

		let result: BulkSimResult;
		if ((await this.workerPool.isWasm()) && !forceGoRunner) {
			// In the browser the batch is spread over its own wasm workers, as many as "Use Multiple
			// CPU Cores" gives the main pool (even with one worker, fast mode then extends its survivors
			// instead of re-simming them). Its own, so cancelling can stop them mid-sim without touching
			// Simulate, stat weights or the stats panel, which share the main pool.
			const batchPool = new WorkerPool(this.workerPool.getNumWorkers());
			const abort = new AbortController();
			this.bulkSimAbort = abort;
			try {
				result = await runConcurrentBulkSim(request, batchPool, progress => onProgress(progress), abort.signal, plan =>
					this.prepareBatchPlan(plan, batchPool, progress => onProgress(progress), abort.signal, gemPass),
				);
			} finally {
				batchPool.terminate();
				if (this.bulkSimAbort === abort) {
					this.bulkSimAbort = null;
				}
			}
			if (abort.signal.aborted) {
				// Cancelled: no results and no error.
				return result;
			}
		} else {
			// The local app's sim server runs the whole batch natively on every core, on the gear sets
			// prepared here exactly as the browser's are. Cancelling has the server stop it.
			const abort = new AbortController();
			this.bulkSimAbort = abort;
			try {
				const plan = await this.workerPool.bulkSimCandidates(request);
				if (plan.errorResult) {
					throw new SimError(plan.errorResult);
				}
				await this.prepareBatchPlan(plan, this.workerPool, progress => onProgress(progress), abort.signal, gemPass);
				request.candidates = plan.candidates;
				// With the gems the gem pass added.
				request.baseSettings!.raid!.parties[0].players[0].database = plan.baseRequest!.raid!.parties[0].players[0].database;
				result = await this.workerPool.bulkSimAsync(request, onProgress, abort.signal);
			} catch (e) {
				// The batch tab resets on the final result, so it's always sent.
				if (!(e instanceof SimCancelledError)) {
					result = BulkSimResult.create({ errorResult: e instanceof Error ? e.message : String(e) });
					onProgress(ProgressMetrics.create({ finalBulkResult: result }));
					throw e;
				}
				// Cancelled: no results and no error.
				result = BulkSimResult.create();
				onProgress(ProgressMetrics.create({ finalBulkResult: result }));
				return result;
			} finally {
				if (this.bulkSimAbort === abort) {
					this.bulkSimAbort = null;
				}
			}
		}
		if (result.errorResult != "") {
			throw new SimError(result.errorResult);
		}

		this.bulkSimResultEmitter.emit(TypedEvent.nextEventID(), result);
		return result;
	}

	// Prepares the batch's gear sets, in the browser and for the local app alike: each one's gear like
	// the equipped gear (prepareBatchGear), then the gem pass. Stopped by signal between steps.
	private async prepareBatchPlan(
		plan: BulkSimCandidatesResult,
		workerPool: WorkerPool,
		onProgress: (progress: ProgressMetrics) => void,
		signal: AbortSignal,
		gemPass?: BulkGemPass,
	) {
		const player = plan.baseRequest!.raid!.parties[0].players[0];
		const isBlacksmith = [player.profession1, player.profession2].includes(Profession.Blacksmithing);
		for (const candidate of plan.candidates) {
			candidate.equipment = this.prepareBatchGear(candidate.equipment!, isBlacksmith, candidate.itemsAdded.map(added => added.slot));
			// The results show, and Equip puts on, exactly what was simmed.
			for (const added of candidate.itemsAdded) {
				added.item = candidate.equipment.items[added.slot];
			}
		}
		if (gemPass) {
			await gemPass(plan, workerPool, onProgress, signal);
		}
		if (signal.aborted) {
			throw new SimCancelledError();
		}
	}

	// Prepares a batch combination's gear like the equipped gear is prepared for a sim
	// (getModifiedRaidProto), plus batch-only checks on the swapped-in items (changedSlots):
	//  - auto-enchant copies the replaced item's enchant, so an enchant the new item can't take
	//    (2H-only, shield, staff, ranged) is dropped,
	//  - a batch item keeps its own gems and takes the replaced item's (and Auto Gem's), which can add
	//    up to more than the 3 Jewelcrafting gems allowed: the extra ones, on the swapped-in items
	//    first, become the normal gem with the same stats.
	// The equipped gear itself is simmed as is. The Go side has no enchant types, meta gem
	// requirements or professions on gems, so this runs here.
	private prepareBatchGear(equipment: EquipmentSpec, isBlacksmith: boolean, changedSlots: Array<ItemSlot>): EquipmentSpec {
		let gear = this.db.lookupEquipmentSpec(equipment);
		for (const slot of changedSlots) {
			const item = gear.getEquippedItem(slot);
			if (item?.enchant && !enchantAppliesToItem(item.enchant, item.item)) {
				// true: the batch already only sims weapon pairs that can be wielded together.
				gear = gear.withEquippedItem(slot, item.withEnchant(null), true);
			}
		}
		if (!isBlacksmith) {
			gear = gear.withoutBlacksmithSockets();
		}
		if (changedSlots.length > 0) {
			gear = gear.withJcGemLimit(MAX_JC_GEMS, isBlacksmith, gem => this.db.normalGemFor(gem), changedSlots);
		}
		if (gear.hasInactiveMetaGem(isBlacksmith)) {
			gear = gear.withoutMetaGem();
		}
		return gear.asSpec();
	}

	// Cancels the running batch sim, if any. In the browser only the batch's own workers stop; in
	// the local app the server stops the batch.
	cancelBulkSim() {
		this.bulkSimAbort?.abort();
	}

	// Stops the running Simulate, if any (the Stop button). In the local app the server stops the sim.
	// A running wasm sim can't be interrupted, so in the browser the main pool's workers are replaced
	// with fresh ones: anything else running on them at the time (the stats panel, stat weights)
	// fails with SimCancelledError too.
	cancelRaidSim() {
		const abort = this.raidSimAbort;
		if (!abort) {
			return;
		}
		this.raidSimAbort = null;
		this.cancelSims(abort);
	}

	// Stops the sims started with abort's signal (Simulate, Suggest Gems' computeTrialDps), the
	// same way as cancelRaidSim.
	cancelSims(abort: AbortController) {
		abort.abort();
		this.workerPool.isWasm().then(isWasm => {
			if (isWasm) {
				this.workerPool.restart();
				// A stats update may have been running on the old workers.
				this.updateCharacterStats(TypedEvent.nextEventID());
			}
		});
	}

	// Fails with SimCancelledError when stopped by cancelRaidSim().
	async runRaidSim(eventID: EventID, onProgress: Function): Promise<SimResult> {
		if (this.raid.isEmpty()) {
			throw new Error('Raid is empty! Try adding some players first.');
		} else if (this.encounter.targets.length < 1) {
			throw new Error('Encounter has no targets! Try adding some targets first.');
		}

		const abort = new AbortController();
		this.raidSimAbort = abort;
		try {
			await this.waitForInit();
			// Stopped before the sim reached the workers.
			if (abort.signal.aborted) {
				throw new SimCancelledError();
			}

			const request = this.makeRaidSimRequest(false);

			var result = await this.shouldUseWasmConcurrency()
				? await runConcurrentSim(request, this.workerPool, onProgress)
				: await this.workerPool.raidSimAsync(request, onProgress, { signal: abort.signal });
			if (abort.signal.aborted) {
				throw new SimCancelledError();
			}
			if (result.errorResult != "") {
				throw new SimError(result.errorResult);
			}
			const simResult = await SimResult.makeNew(request, result);
			this.simResultEmitter.emit(eventID, simResult);
			return simResult;
		} finally {
			if (this.raidSimAbort === abort) {
				this.raidSimAbort = null;
			}
		}
	}

	// Runs the current setup without publishing any results, so that candidate setups can be compared.
	// Fails with SimCancelledError when stopped through signal (see cancelSims).
	// onProgress gets the iterations done so far.
	async computeTrialDps(iterations: number, rngSeed: number, signal?: AbortSignal, onProgress?: (completed: number, total: number) => void): Promise<number> {
		await this.waitForInit();
		if (signal?.aborted) {
			throw new SimCancelledError();
		}

		const request = this.makeRaidSimRequest(false);
		request.simOptions!.iterations = iterations;
		request.simOptions!.randomSeed = BigInt(rngSeed);
		request.simOptions!.debugFirstIteration = false;

		const reportProgress = (progress: ProgressMetrics) => onProgress?.(progress.completedIterations, progress.totalIterations);
		const result = await this.shouldUseWasmConcurrency()
			? await runConcurrentSim(request, this.workerPool, reportProgress)
			: await this.workerPool.raidSimAsync(request, reportProgress, { signal: signal });
		if (signal?.aborted) {
			throw new SimCancelledError();
		}
		if (result.errorResult != "") {
			throw new SimError(result.errorResult);
		}

		return result.raidMetrics!.dps!.avg;
	}

	async runRaidSimWithLogs(eventID: EventID): Promise<SimResult> {
		if (this.raid.isEmpty()) {
			throw new Error('Raid is empty! Try adding some players first.');
		} else if (this.encounter.targets.length < 1) {
			throw new Error('Encounter has no targets! Try adding some targets first.');
		}

		await this.waitForInit();

		const request = this.makeRaidSimRequest(true);
		const result = await this.workerPool.raidSimAsync(request, () => { });
		if (result.errorResult != "") {
			throw new SimError(result.errorResult);
		}
		const simResult = await SimResult.makeNew(request, result);
		this.simResultEmitter.emit(eventID, simResult);
		return simResult;
	}

	// Replays one iteration of fullRun: iteration i of a run uses seed randomSeed + i, so one
	// iteration on that seed with fullRun's own request reproduces it exactly, logs included.
	async runRaidSimReplay(eventID: EventID, fullRun: SimResult, seed: bigint): Promise<SimResult> {
		await this.waitForInit();

		const request = RaidSimRequest.clone(fullRun.request);
		request.simOptions!.iterations = 1;
		request.simOptions!.randomSeed = seed;
		request.simOptions!.debugFirstIteration = true;
		const result = await this.workerPool.raidSimAsync(request, () => { });
		if (result.errorResult != "") {
			throw new SimError(result.errorResult);
		}
		const simResult = await SimResult.makeNew(request, result);
		simResult.replayOf = fullRun;
		this.simResultEmitter.emit(eventID, simResult);
		return simResult;
	}

	/*
	 * Computes a player's stats for the setup at the time of this call. Unlike
	 * player.getCurrentStats(), the result can't be overwritten by responses to
	 * other in-flight requests, which may finish out of order.
	 */
	async computePlayerStats(player: Player<any>) {
		await this.waitForInit();

		const playerIndex = this.raid.getPlayers().indexOf(player);
		const result = await this.workerPool.computeStats(ComputeStatsRequest.create({
			raid: this.getModifiedRaidProto(false),
			encounter: this.encounter.toProto(),
		}));

		if (result.errorResult != "") {
			throw new SimError(result.errorResult);
		}

		return result.raidStats!.parties[Math.floor(playerIndex / 5)].players[playerIndex % 5];
	}

	// This should be invoked internally whenever stats might have changed.
	async updateCharacterStats(eventID: EventID) {
		if (eventID == 0) {
			// Skip the first event ID because it interferes with the loaded stats.
			return;
		}
		eventID = TypedEvent.nextEventID();

		await this.waitForInit();

		// Capture the current players so we avoid issues if something changes while
		// request is in-flight.
		const players = this.raid.getPlayers();

		const req = ComputeStatsRequest.create({
			raid: this.getModifiedRaidProto(false),
			encounter: this.encounter.toProto(),
		});
		let result: ComputeStatsResult;
		try {
			result = await this.workerPool.computeStats(req);
		} catch (e) {
			// Its worker was replaced by a stopped Simulate, which starts a new update.
			if (e instanceof SimCancelledError) {
				return;
			}
			throw e;
		}

		if (result.errorResult != "") {
			this.crashEmitter.emit(eventID, new SimError(result.errorResult));
			return;
		}

		TypedEvent.freezeAllAndDo(async () => {
			const playerUpdatePromises = result.raidStats!.parties
				.map((partyStats, partyIndex) =>
					partyStats.players.map((playerStats, playerIndex) => {
						const player = players[partyIndex * 5 + playerIndex];
						if (player) {
							player.setCurrentStats(eventID, playerStats);
							return player.updateMetadata();
						} else {
							return null;
						}
					}))
				.flat()
				.filter(p => p != null) as Array<Promise<boolean>>;
			
			const targetUpdatePromise = this.encounter.targetsMetadata.update(result.encounterStats!.targets.map(t => t.metadata!));
			
			const anyUpdates = await Promise.all(playerUpdatePromises.concat([targetUpdatePromise]));
			if (anyUpdates.some(v => v)) {
				this.unitMetadataEmitter.emit(eventID);
			}
		});
	}

	async statWeights(player: Player<any>, epStats: Array<Stat>, epPseudoStats: Array<PseudoStat>, epReferenceStat: Stat, onProgress: Function): Promise<StatWeightsResult> {
		if (this.raid.isEmpty()) {
			throw new Error('Raid is empty! Try adding some players first.');
		} else if (this.encounter.targets.length < 1) {
			throw new Error('Encounter has no targets! Try adding some targets first.');
		}

		await this.waitForInit();

		if (player.getParty() == null) {
			console.warn('Trying to get stat weights without a party!');
			return StatWeightsResult.create();
		} else {
			const tanks = this.raid.getTanks().map(tank => tank.index).includes(player.getRaidIndex())
				? [UnitReference.create({ type: UnitType.Player, index: 0 })]
				: [];
			const request = StatWeightsRequest.create({
				player: player.toProto(false, true),
				raidBuffs: this.raid.getBuffs(),
				partyBuffs: player.getParty()!.getBuffs(),
				debuffs: this.raid.getDebuffs(),
				encounter: this.encounter.toProto(),
				simOptions: this.makeSimOptions({
					iterations: this.getIterations(),
					randomSeed: BigInt(this.nextRngSeed()),
					debug: false,
				}),
				tanks: tanks,
				healingEncounter: this.raid.getHealingEncounter(),
				coHealers: this.getCoHealers(),

				statsToWeigh: epStats,
				pseudoStatsToWeigh: epPseudoStats,
				epReferenceStat: epReferenceStat,
			});
			var result = await this.shouldUseWasmConcurrency()
				? await runConcurrentStatWeights(request, this.workerPool, onProgress)
				: await this.workerPool.statWeightsAsync(request, onProgress);
			if (result.errorResult) {
				throw new SimError(result.errorResult);
			}
			return result;
		}
	}

	getUnitMetadata(ref: UnitReference|undefined, contextPlayer: Player<any>|null, defaultRef: UnitReference): UnitMetadata|undefined {
		if (!ref || ref.type == UnitType.Unknown) {
			return this.getUnitMetadata(defaultRef, contextPlayer, defaultRef);
		} else if (ref.type == UnitType.Player) {
			return this.raid.getPlayerFromUnitReference(ref)?.getMetadata();
		} else if (ref.type == UnitType.Target) {
			return this.encounter.targetsMetadata.asList()[ref.index];
		} else if (ref.type == UnitType.Pet) {
			const owner = this.raid.getPlayerFromUnitReference(ref.owner, contextPlayer);
			if (owner) {
				return owner.getPetMetadatas().asList()[ref.index];
			} else {
				return undefined;
			}
		} else if (ref.type == UnitType.Self) {
			return contextPlayer?.getMetadata();
		} else if (ref.type == UnitType.CurrentTarget) {
			return this.encounter.targetsMetadata.asList()[0];
		}
		return undefined;
	}

	getPhase(): number {
		return this.phase;
	}
	setPhase(eventID: EventID, newPhase: number) {
		if (newPhase != this.phase && newPhase > 0) {
			this.phase = newPhase;
			this.phaseChangeEmitter.emit(eventID);
		}
	}

	getFaction(): Faction {
		return this.faction;
	}
	setFaction(eventID: EventID, newFaction: Faction) {
		if (newFaction != this.faction && !!newFaction) {
			this.faction = newFaction;
			this.factionChangeEmitter.emit(eventID);
		}
	}

	getFixedRngSeed(): number {
		return this.fixedRngSeed;
	}
	setFixedRngSeed(eventID: EventID, newFixedRngSeed: number) {
		if (newFixedRngSeed != this.fixedRngSeed) {
			this.fixedRngSeed = newFixedRngSeed;
			this.fixedRngSeedChangeEmitter.emit(eventID);
		}
	}

	static MAX_RNG_SEED = Math.pow(2, 32) - 1;
	nextRngSeed(): number {
		let rngSeed = 0;
		if (this.fixedRngSeed) {
			rngSeed = this.fixedRngSeed;
		} else {
			rngSeed = Math.floor(Math.random() * Sim.MAX_RNG_SEED);
		}

		this.lastUsedRngSeed = rngSeed;
		this.lastUsedRngSeedChangeEmitter.emit(TypedEvent.nextEventID());
		return rngSeed;
	}
	getLastUsedRngSeed(): number {
		return this.lastUsedRngSeed;
	}

	getFilters(): DatabaseFilters {
		// Make a defensive copy
		return DatabaseFilters.clone(this.filters);
	}
	setFilters(eventID: EventID, newFilters: DatabaseFilters) {
		if (DatabaseFilters.equals(newFilters, this.filters)) {
			return;
		}

		// Make a defensive copy
		this.filters = DatabaseFilters.clone(newFilters);
		this.filtersChangeEmitter.emit(eventID);
	}

	getShowDamageMetrics(): boolean {
		return this.showDamageMetrics;
	}
	setShowDamageMetrics(eventID: EventID, newShowDamageMetrics: boolean) {
		if (newShowDamageMetrics != this.showDamageMetrics) {
			this.showDamageMetrics = newShowDamageMetrics;
			this.showDamageMetricsChangeEmitter.emit(eventID);
		}
	}

	getShowThreatMetrics(): boolean {
		return this.showThreatMetrics;
	}
	setShowThreatMetrics(eventID: EventID, newShowThreatMetrics: boolean) {
		if (newShowThreatMetrics != this.showThreatMetrics) {
			this.showThreatMetrics = newShowThreatMetrics;
			this.showThreatMetricsChangeEmitter.emit(eventID);
		}
	}

	getShowHealingMetrics(): boolean {
		return this.showHealingMetrics;
	}
	setShowHealingMetrics(eventID: EventID, newShowHealingMetrics: boolean) {
		if (newShowHealingMetrics != this.showHealingMetrics) {
			this.showHealingMetrics = newShowHealingMetrics;
			this.showHealingMetricsChangeEmitter.emit(eventID);
		}
	}

	getShowExperimental(): boolean {
		return this.showExperimental;
	}
	setShowExperimental(eventID: EventID, newShowExperimental: boolean) {
		if (newShowExperimental != this.showExperimental) {
			this.showExperimental = newShowExperimental;
			this.showExperimentalChangeEmitter.emit(eventID);
		}
	}

	getShowEPValues(): boolean {
		return this.showEPValues;
	}
	setShowEPValues(eventID: EventID, newShowEPValues: boolean) {
		if (newShowEPValues != this.showEPValues) {
			this.showEPValues = newShowEPValues;
			this.showEPValuesChangeEmitter.emit(eventID);
		}
	}

	getLanguage(): string {
		return this.language;
	}
	setLanguage(eventID: EventID, newLanguage: string) {
		newLanguage = newLanguage || getBrowserLanguageCode();
		if (newLanguage != this.language) {
			this.language = newLanguage;
			setLanguageCode(this.language);
			this.languageChangeEmitter.emit(eventID);
		}
	}

	getHostileBatching(): boolean {
		return this.hostileBatching;
	}
	setHostileBatching(eventID: EventID, newHostileBatching: boolean) {
		if (newHostileBatching != this.hostileBatching) {
			this.hostileBatching = newHostileBatching;
			this.hostileBatchingChangeEmitter.emit(eventID);
		}
	}
	// Batch period / drift in ms as stored (0 = the sim's default, negative = an explicit 0).
	getBatchPeriodMs(): number {
		return this.batchPeriodMs;
	}
	setBatchPeriodMs(eventID: EventID, newBatchPeriodMs: number) {
		if (newBatchPeriodMs != this.batchPeriodMs) {
			this.batchPeriodMs = newBatchPeriodMs;
			this.hostileBatchingChangeEmitter.emit(eventID);
		}
	}
	getBatchDriftMs(): number {
		return this.batchDriftMs;
	}
	setBatchDriftMs(eventID: EventID, newBatchDriftMs: number) {
		if (newBatchDriftMs != this.batchDriftMs) {
			this.batchDriftMs = newBatchDriftMs;
			this.hostileBatchingChangeEmitter.emit(eventID);
		}
	}

	getSpellQueueWindow(): boolean {
		return this.spellQueueWindow;
	}
	setSpellQueueWindow(eventID: EventID, newSpellQueueWindow: boolean) {
		if (newSpellQueueWindow != this.spellQueueWindow) {
			this.spellQueueWindow = newSpellQueueWindow;
			this.spellQueueWindowChangeEmitter.emit(eventID);
		}
	}
	// Queue window in ms as stored (0 = the sim's default, negative = an explicit 0).
	getSpellQueueWindowMs(): number {
		return this.spellQueueWindowMs;
	}
	setSpellQueueWindowMs(eventID: EventID, newSpellQueueWindowMs: number) {
		if (newSpellQueueWindowMs != this.spellQueueWindowMs) {
			this.spellQueueWindowMs = newSpellQueueWindowMs;
			this.spellQueueWindowChangeEmitter.emit(eventID);
		}
	}
	// Ping in ms as stored (0 = the sim's default, negative = an explicit 0).
	getPingMs(): number {
		return this.pingMs;
	}
	setPingMs(eventID: EventID, newPingMs: number) {
		if (newPingMs != this.pingMs) {
			this.pingMs = newPingMs;
			this.pingChangeEmitter.emit(eventID);
		}
	}

	getInputDelay(): boolean {
		return this.inputDelay;
	}
	setInputDelay(eventID: EventID, newInputDelay: boolean) {
		if (newInputDelay != this.inputDelay) {
			this.inputDelay = newInputDelay;
			this.inputDelayChangeEmitter.emit(eventID);
		}
	}

	getIterations(): number {
		return this.iterations;
	}
	setIterations(eventID: EventID, newIterations: number) {
		if (newIterations != this.iterations) {
			this.iterations = newIterations;
			this.iterationsChangeEmitter.emit(eventID);
		}
	}

	static readonly ALL_ARMOR_TYPES = (getEnumValues(ArmorType) as Array<ArmorType>).filter(v => v != 0);
	static readonly ALL_WEAPON_TYPES = (getEnumValues(WeaponType) as Array<WeaponType>).filter(v => v != 0);
	static readonly ALL_RANGED_WEAPON_TYPES = (getEnumValues(RangedWeaponType) as Array<RangedWeaponType>).filter(v => v != 0);
	static readonly ALL_SOURCES = (getEnumValues(SourceFilterOption) as Array<SourceFilterOption>).filter(v => v != 0);
	static readonly ALL_RAIDS = (getEnumValues(RaidFilterOption) as Array<RaidFilterOption>).filter(v => v != 0);

	toProto(): SimSettingsProto {
		const filters = this.getFilters();
		if (filters.armorTypes.length == Sim.ALL_ARMOR_TYPES.length) {
			filters.armorTypes = [];
		}
		if (filters.weaponTypes.length == Sim.ALL_WEAPON_TYPES.length) {
			filters.weaponTypes = [];
		}
		if (filters.rangedWeaponTypes.length == Sim.ALL_RANGED_WEAPON_TYPES.length) {
			filters.rangedWeaponTypes = [];
		}
		if (filters.sources.length == Sim.ALL_SOURCES.length) {
			filters.sources = [];
		}
		if (filters.raids.length == Sim.ALL_RAIDS.length) {
			filters.raids = [];
		}

		return SimSettingsProto.create({
			iterations: this.getIterations(),
			phase: this.getPhase(),
			fixedRngSeed: BigInt(this.getFixedRngSeed()),
			showDamageMetrics: this.getShowDamageMetrics(),
			showThreatMetrics: this.getShowThreatMetrics(),
			showHealingMetrics: this.getShowHealingMetrics(),
			showExperimental: this.getShowExperimental(),
			showEpValues: this.getShowEPValues(),
			language: this.getLanguage(),
			faction: this.getFaction(),
			filters: filters,
			disableHostileBatching: !this.getHostileBatching(),
			batchPeriodMs: this.getBatchPeriodMs(),
			batchDriftMs: this.getBatchDriftMs(),
			disableSpellQueueWindow: !this.getSpellQueueWindow(),
			spellQueueWindowMs: this.getSpellQueueWindowMs(),
			pingMs: this.getPingMs(),
			disableInputDelay: !this.getInputDelay(),
		});
	}

	fromProto(eventID: EventID, proto: SimSettingsProto) {
		TypedEvent.freezeAllAndDo(() => {
			this.setIterations(eventID, proto.iterations || 3000);
			this.setPhase(eventID, proto.phase || OtherConstants.CURRENT_PHASE);
			this.setFixedRngSeed(eventID, Number(proto.fixedRngSeed));
			this.setShowDamageMetrics(eventID, proto.showDamageMetrics);
			this.setShowThreatMetrics(eventID, proto.showThreatMetrics);
			this.setShowHealingMetrics(eventID, proto.showHealingMetrics);
			this.setShowExperimental(eventID, proto.showExperimental);
			this.setShowEPValues(eventID, proto.showEpValues);
			this.setLanguage(eventID, proto.language);
			this.setFaction(eventID, proto.faction || Faction.Alliance)
			this.setHostileBatching(eventID, !proto.disableHostileBatching);
			this.setBatchPeriodMs(eventID, proto.batchPeriodMs);
			this.setBatchDriftMs(eventID, proto.batchDriftMs);
			this.setSpellQueueWindow(eventID, !proto.disableSpellQueueWindow);
			this.setSpellQueueWindowMs(eventID, proto.spellQueueWindowMs);
			this.setPingMs(eventID, proto.pingMs);
			this.setInputDelay(eventID, !proto.disableInputDelay);

			const filters = proto.filters || Sim.defaultFilters();
			if (filters.armorTypes.length == 0) {
				filters.armorTypes = Sim.ALL_ARMOR_TYPES.slice();
			}
			if (filters.weaponTypes.length == 0) {
				filters.weaponTypes = Sim.ALL_WEAPON_TYPES.slice();
			}
			if (filters.rangedWeaponTypes.length == 0) {
				filters.rangedWeaponTypes = Sim.ALL_RANGED_WEAPON_TYPES.slice();
			}
			if (filters.sources.length == 0) {
				filters.sources = Sim.ALL_SOURCES.slice();
			}
			if (filters.raids.length == 0) {
				filters.raids = Sim.ALL_RAIDS.slice();
			}
			// These used to be filterable; a saved selection would hide items with no checkbox left to clear it.
			filters.stats = filters.stats.filter(stat => stat != Stat.StatStamina && stat != Stat.StatSpellPenetration);
			this.setFilters(eventID, filters);
		});
	}

	applyDefaults(eventID: EventID, isTankSim: boolean, isHealingSim: boolean) {
		this.fromProto(eventID, SimSettingsProto.create({
			iterations: 3000,
			phase: OtherConstants.CURRENT_PHASE,
			faction: Faction.Alliance,
			showDamageMetrics: !isHealingSim,
			showThreatMetrics: isTankSim,  
			showHealingMetrics: isHealingSim,
			language: this.getLanguage(), // Don't change language.
			filters: Sim.defaultFilters(),
			showEpValues: false,
		}));
	}

	static defaultFilters(): DatabaseFilters {
		return DatabaseFilters.create({
			oneHandedWeapons: true,
			twoHandedWeapons: true,
		});
	}
}

export class SimError extends Error {
	readonly errorStr: string;

	constructor(errorStr: string) {
		super(errorStr);
		this.errorStr = errorStr;
	}
}
