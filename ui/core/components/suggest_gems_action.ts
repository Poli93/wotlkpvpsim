import { IndividualSimUI } from '../individual_sim_ui.js';
import { Player } from '../player.js';
import { Sim } from '../sim.js';
import { Gear, MAX_JC_GEMS } from '../proto_utils/gear.js';
import { EquippedItem } from '../proto_utils/equipped_item.js';
import { TypedEvent } from '../typed_event.js';
import { SimCancelledError } from '../worker_pool.js';
import { Stats } from '../proto_utils/stats.js';
import { GemColor, Stat, Profession, ItemSlot, Spec, TristateEffect } from '../proto/common.js';
import * as Mechanics from '../constants/mechanics.js';

interface GemCapsData {
	gemId: number
	statCaps: Stats
}

interface SocketData {
	itemSlot: ItemSlot
	socketIdx: number
}

interface SocketBonusData {
	itemSlot: ItemSlot | null
	socketBonus: number
}

// A gemming decision that the sim settles. Each option applies one setting, and the first is the default.
interface GemChoice {
	options: Array<() => void>
}

function makeGemChoice<T>(values: Array<T>, apply: (value: T) => void): GemChoice {
	return { options: values.map(value => () => apply(value)) };
}

// What the batch sim uses of a spec's Suggest Gems (IndividualSimUI.gemOptimizer).
export interface BatchGemOptimizer {
	// A copy to gem the batch's gear sets with, so it can't disturb Suggest Gems.
	forBatch(): BatchGemOptimizer;
	// The gem sets the rules pick for gear (all its sockets), with no sims: one per version (see
	// getBatchVersions), duplicates dropped. evaluate gives the stats of a gear set.
	batchGemSets(gear: Gear, evaluate: (gear: Gear) => Stats): Promise<Array<Gear>>;
	// Runs Suggest Gems, sims included, on gear (equipped for it) and returns the gems it settles on.
	refineGems(gear: Gear, signal: AbortSignal, onProgress: (numTested: number, numToTest: number) => void): Promise<Gear>;
}

abstract class GemOptimizer implements BatchGemOptimizer {
	protected readonly player: Player<Spec>;
	protected readonly sim: Sim;
	protected readonly gemPriorityByColor: Record<GemColor, Array<GemCapsData>>; 
	abstract metaGemID: number;	
	static allGemColors: Array<GemColor> = [GemColor.GemColorRed, GemColor.GemColorYellow, GemColor.GemColorBlue];
	static minTrialIterations: number = 5000;
	static screenIterations: number = 1000;
	static screenMargin: number = 0.003;
	static numChoicePasses: number = 2;
	epWeights!: Stats;
	useJcGems!: boolean;
	isBlacksmithing!: boolean;
	numSocketedJcGems!: number;
	jcUpgradePriority: Array<GemCapsData>;
	trialSeed: number = 0;
	trialDpsCache: Map<string, number> = new Map<string, number>();
	onProgress: (numTested: number, numToTest: number) => void = () => { };
	// Aborted by the Stop button.
	signal: AbortSignal | null = null;
	// Batch copies (forBatch) read a gear set's stats from this instead of setting it on the player.
	private statsEvaluator: ((gear: Gear) => Stats) | null = null;

	static jcUpgradesById: Record<number, number> = {
		40118: 42154,
		40125: 42156,
		40112: 42143,
		40111: 42142,
		40119: 36767,
		40114: 36766,
		40113: 42144,
		40128: 42150,
	};

	constructor(simUI: IndividualSimUI<any>) {
		this.player = simUI.player;
		this.sim = simUI.sim;
		simUI.gemOptimizer = this;

		// Initialize empty arrays of gem priorities for each socket color
		this.gemPriorityByColor = {} as Record<GemColor, Array<GemCapsData>>;
		
		for (var gemColor of GemOptimizer.allGemColors) {
			this.gemPriorityByColor[gemColor] = new Array<GemCapsData>();
		}

		this.jcUpgradePriority = new Array<GemCapsData>();	

		// While it runs, the button turns into Stop (like Simulate), which puts the gems back as they were.
		let running: AbortController | null = null;
		const button = simUI.addAction('Suggest Gems', 'suggest-gems-action', async () => {
			if (running) {
				button.disabled = true;
				button.innerHTML = `<i class="fas fa-times me-1"></i>Stopping...`;
				this.sim.cancelSims(running);
				return;
			}

			const abort = new AbortController();
			running = abort;
			this.signal = abort.signal;
			const startingGear = this.player.getGear();

			// The gear keeps changing until this finishes, so a sim started in the meantime would use a partial gem set.
			const previousContents = button.innerHTML;
			simUI.setActionsDisabled(true);
			button.disabled = false;
			button.classList.replace('btn-primary', 'btn-danger');
			const showProgress = (progress: string) => {
				if (!abort.signal.aborted) {
					button.innerHTML = `<i class="fas fa-times me-1"></i>Stop${progress}`;
				}
			};
			showProgress('');
			this.onProgress = (numTested, numToTest) => showProgress(` ${numTested}/${numToTest}`);

			try {
				try {
					await this.optimizeGems();
				} catch (e) {
					if (!(e instanceof SimCancelledError)) {
						throw e;
					}
					// Stopped: back to the gems from before.
					this.player.setGear(TypedEvent.nextEventID(), startingGear);
				}

				// The automatic stat updates can finish out of order, so make sure the displayed stats match the final gear.
				await this.sim.updateCharacterStats(TypedEvent.nextEventID());
			} finally {
				running = null;
				this.signal = null;
				button.classList.replace('btn-danger', 'btn-primary');
				button.innerHTML = previousContents;
				simUI.setActionsDisabled(false);
			}
		});
	}

	/*
	 * The value of a gem depends on the gear, the rotation, and the encounter in
	 * ways that neither EP weights nor hardcoded thresholds capture reliably. So
	 * build the gem set for each option of each choice, and let the sim decide,
	 * using a shared seed to cancel out most of the noise. Choices are settled
	 * one at a time, so this is a local search rather than an exhaustive one. A
	 * second pass catches options that only pay off after a later choice changed.
	 */
	async optimizeGems() {
		const startingGear = this.player.getGear();
		const choices = this.getGemChoices();
		choices.forEach(choice => choice.options[0]());

		await this.buildGemSet();

		this.trialSeed = this.sim.nextRngSeed();
		this.trialDpsCache = new Map<string, number>();

		const numOptions = choices.reduce((total, choice) => total + choice.options.length - 1, 0);
		let numTested = 0;
		let numToTest = GemOptimizer.numChoicePasses * numOptions;
		let bestGear = this.player.getGear();
		const selected = choices.map(() => 0);

		for (let pass = 0; pass < GemOptimizer.numChoicePasses; pass++) {
			let changed = false;

			for (const [choiceIdx, choice] of choices.entries()) {
				// The option in place when the choice starts was already compared against every other one, even
				// after another one wins (counting it again made the progress pass its total, like 13/12).
				const startSelected = selected[choiceIdx];
				for (const [optionIdx, option] of choice.options.entries()) {
					if (optionIdx == startSelected || optionIdx == selected[choiceIdx]) {
						continue;
					}

					numTested += 1;
					this.onProgress(numTested, numToTest);
					option();
					await this.buildGemSet();

					const gear = this.player.getGear();

					// Options often don't matter on a given gear set, so skip the sims in that case.
					if (!gear.equals(bestGear) && await this.isGearBetter(gear, bestGear)) {
						bestGear = gear;
						selected[choiceIdx] = optionIdx;
						changed = true;
					}
				}

				choice.options[selected[choiceIdx]]();
			}

			// Another pass over the same selections would only repeat the same results.
			if (!changed) {
				numToTest = numTested;
				break;
			}
		}

		// The search can miss combinations that need several choices to change at once, so never replace gems that sim
		// higher, unless they break the Jewelcrafting gem limit (a batch's gear can carry more than 3 over).
		const startingGearAllowed = startingGear.getJCGems(this.player.isBlacksmithing()).length <= MAX_JC_GEMS;
		if (startingGearAllowed && !startingGear.equals(bestGear) && await this.isGearBetter(startingGear, bestGear)) {
			bestGear = startingGear;
		}

		await this.updateGear(bestGear);
	}

	/*
	 * Most candidates are clearly worse, so screen them with a short sim first,
	 * and only spend a full-length sim on those within reach of the best so far.
	 */
	async isGearBetter(gear: Gear, bestGear: Gear): Promise<boolean> {
		const iterations = Math.max(this.sim.getIterations(), GemOptimizer.minTrialIterations);
		const screenDps = await this.computeGearDps(gear, GemOptimizer.screenIterations);
		const bestScreenDps = await this.computeGearDps(bestGear, GemOptimizer.screenIterations);

		if (screenDps < bestScreenDps * (1 - GemOptimizer.screenMargin)) {
			return false;
		}

		return await this.computeGearDps(gear, iterations) > await this.computeGearDps(bestGear, iterations);
	}

	// Different options often produce the same gem set, and the shared seed makes a repeat sim pointless.
	async computeGearDps(gear: Gear, iterations: number): Promise<number> {
		const key = `${iterations}:${JSON.stringify(gear.asSpec())}`;
		let dps = this.trialDpsCache.get(key);

		if (dps == undefined) {
			this.throwIfStopped();
			this.player.setGear(TypedEvent.nextEventID(), gear);
			dps = await this.sim.computeTrialDps(iterations, this.trialSeed, this.signal ?? undefined);
			this.trialDpsCache.set(key, dps);
		}

		return dps;
	}

	getGemChoices(): Array<GemChoice> {
		return [];
	}

	/*
	 * The batch sim's versions of a gear set's gems: each applies one setting on top of the default
	 * options, and the batch sims every resulting gem set and keeps the best. The rules alone can't
	 * tell which is best where the sim settles it (Suggest Gems' choices), like ArP past its cap.
	 */
	getBatchVersions(): Array<() => void> {
		return [() => { }];
	}

	forBatch(): BatchGemOptimizer {
		const copy = Object.assign(Object.create(Object.getPrototypeOf(this)), this) as GemOptimizer;
		// The priority lists are filled in per gear set, so the copy needs its own.
		(copy as any).gemPriorityByColor = { ...this.gemPriorityByColor };
		copy.signal = null;
		return copy;
	}

	async batchGemSets(gear: Gear, evaluate: (gear: Gear) => Stats): Promise<Array<Gear>> {
		this.statsEvaluator = evaluate;
		this.useJcGems = this.player.hasProfession(Profession.Jewelcrafting);
		const gemSets = new Array<Gear>();
		for (const version of this.getBatchVersions()) {
			this.getGemChoices().forEach(choice => choice.options[0]());
			version();
			const gemSet = await this.buildGemSet(gear);
			if (!gemSets.some(other => other.equals(gemSet))) {
				gemSets.push(gemSet);
			}
		}
		return gemSets;
	}

	async refineGems(gear: Gear, signal: AbortSignal, onProgress: (numTested: number, numToTest: number) => void): Promise<Gear> {
		this.signal = signal;
		this.onProgress = onProgress;
		try {
			this.player.setGear(TypedEvent.nextEventID(), gear);
			await this.optimizeGems();
			return this.player.getGear();
		} finally {
			this.signal = null;
			this.onProgress = () => { };
		}
	}

	// Gems startGear (the equipped gear by default) from scratch, and returns the gem set.
	async buildGemSet(startGear: Gear = this.player.getGear()): Promise<Gear> {
		// First, clear all existing gems
		let optimizedGear = startGear.withoutGems();
		this.numSocketedJcGems = 0;

		// Store relevant player attributes for use in optimizations
		this.epWeights = this.player.getEpWeights();
		this.useJcGems = this.player.hasProfession(Profession.Jewelcrafting);
		this.isBlacksmithing = this.player.isBlacksmithing();

		/*
		 * Use subclass-specific logic to rank order gems of each color by value
		 * and calculate the associated stat caps for each gem (when applicable).
		 */
		const ungemmedStats = await this.updateGear(optimizedGear);
		this.updateGemPriority(optimizedGear, ungemmedStats);

		// Next, socket and activate the meta
		optimizedGear = optimizedGear.withMetaGem(this.sim.db.lookupGem(this.metaGemID));
		optimizedGear = this.activateMetaGem(optimizedGear);
		await this.updateGear(optimizedGear);

		// Now loop through all gem colors where a priority list has been defined
		for (var gemColor of GemOptimizer.allGemColors) {
			if (this.gemPriorityByColor[gemColor].length > 0) {
				optimizedGear = await this.fillGemsByColor(optimizedGear, gemColor);

				// Also substitute JC gems by priority while respecting stat caps
				if (this.useJcGems) {
					optimizedGear = await this.substituteJcGems(optimizedGear);
				}
			}
		}

		return optimizedGear;
	}
	
	async updateGear(gear: Gear): Promise<Stats> {
		this.throwIfStopped();
		if (this.statsEvaluator) {
			return this.statsEvaluator(gear);
		}
		this.player.setGear(TypedEvent.nextEventID(), gear);
		const playerStats = await this.sim.computePlayerStats(this.player);
		this.throwIfStopped();
		return Stats.fromProto(playerStats.finalStats);
	}

	// The stats requests can't be stopped mid-way (they're quick), so check between steps.
	private throwIfStopped() {
		if (this.signal?.aborted) {
			throw new SimCancelledError();
		}
	}

	gemEP(gemId: number): number {
		return new Stats(this.sim.db.lookupGem(gemId)!.stats).computeEP(this.epWeights);
	}


	/**
	 * Helper method for meta gem activation.
	 *
	 * @remarks
	 * Based on the ansatz that most specs are forced to use a suboptimal gem color in
	 * order to statisfy their meta requirements. As a result, it is helpful to
	 * compute the item slot in a gear set that provides the strongest socket bonus 
	 * for that color, since this should minimize the "cost" of activation.
	 *
	 * @param gear - Ungemmed gear set
	 * @param color - Socket color used for meta gem activation
	 * @param singleOnly - If true, exclude items containing more than one socket of the specified color. If false, instead normalize the socket bonus by the number of such sockets.
	 * @param blacklistedColor - If non-null, exclude items containing any sockets of this color (assumed to be different from the color used for activation).
	 * @returns Optimal item slot for activation under the specified constraints, or null if not found.
	 */	
	findStrongestSocketBonus(gear: Gear, color: GemColor, singleOnly: boolean, blacklistedColor: GemColor | null): SocketBonusData {
		let optimalSlot: ItemSlot | null = null;
		let maxSocketBonusEP: number = 1e-8;

		for (var slot of gear.getItemSlots()) {
			const item = gear.getEquippedItem(slot);

			if (!item) {
				continue;
			}

			if (item.numSocketsOfColor(blacklistedColor) != 0) {
				continue;
			}

			const numSockets = item.numSocketsOfColor(color);

			if ((numSockets == 0) || (singleOnly && (numSockets != 1))) {
				continue;
			}

			const socketBonusEP = new Stats(item.item.socketBonus).computeEP(this.epWeights);
			const normalizedEP = socketBonusEP / numSockets;

			if (normalizedEP > maxSocketBonusEP) {
				optimalSlot = slot;
				maxSocketBonusEP = normalizedEP;
			}
		}

		return { itemSlot: optimalSlot, socketBonus: maxSocketBonusEP };
	}
	
	socketGemInFirstMatchingSocket(gear: Gear, itemSlot: ItemSlot | null, colorToMatch: GemColor, gemId: number): Gear {
		if (itemSlot != null) {
			const item = gear.getEquippedItem(itemSlot);

			if (!item) {
				return gear;
			}

			for (const [socketIdx, socketColor] of item!.allSocketColors().entries()) {
				if (socketColor == colorToMatch) {
					return gear.withEquippedItem(itemSlot, item!.withGem(this.sim.db.lookupGem(gemId), socketIdx), true);
				}
			}
		}

		return gear;
	}

	async fillGemsByColor(gear: Gear, color: GemColor): Promise<Gear> {
		const socketList = this.findSocketsByColor(gear, color);
		return await this.fillGemsToCaps(gear, socketList, this.gemPriorityByColor[color], 0, 0);
	}
	
	/**
	 * Shared wrapper for compiling eligible sockets for each gem priority list.
	 *
	 * @remarks
	 * Subclasses are required to implement the allowGemInSocket method, which
	 * contains the (spec-specific) logic on when to match socket bonuses etc.
	 *
	 * @param gear - Partially gemmed gear set
	 * @param color - Color associated with a single gem priority list
	 * @returns Array of sockets that will be filled using the priority list associated with the specified color.
	 */	
	findSocketsByColor(gear: Gear, color: GemColor): Array<SocketData> {
		const socketList = new Array<SocketData>();

		for (var slot of gear.getItemSlots()) {
			const item = gear.getEquippedItem(slot);

			if (!item) {
				continue;
			}

			for (const [socketIdx, socketColor] of item.curSocketColors(this.isBlacksmithing).entries()) {
				if (item!.hasSocketedGem(socketIdx)) {
					continue;
				}

				if (this.allowGemInSocket(color, socketColor, slot, item)) {
					socketList.push({ itemSlot: slot, socketIdx: socketIdx });
				}
			}
		}

		return socketList;
	}

	async substituteJcGems(gear: Gear): Promise<Gear> {
		let updatedGear = await this.upgradeJcGems(gear);

		/*
		 * Direct upgrades can leave JC slots unused when the only base gems
		 * present are ones whose upgrade would overshoot their cap (e.g. Precise
		 * rubies sitting right below the Expertise cap). In that case, swap one of
		 * them for a lower priority JC gem instead, which also frees up room under
		 * the cap for upgrading the remaining copies.
		 */
		while (this.numSocketedJcGems < 3) {
			const crossGear = await this.crossSubstituteJcGem(updatedGear);

			if (crossGear == null) {
				break;
			}

			this.numSocketedJcGems += 1;
			updatedGear = await this.upgradeJcGems(crossGear);
		}

		return updatedGear;
	}

	async crossSubstituteJcGem(gear: Gear): Promise<Gear | null> {
		const socketedGems = gear.getAllGems(this.isBlacksmithing);

		for (const [baseIdx, baseData] of this.jcUpgradePriority.entries()) {
			const baseGem = this.sim.db.lookupGem(baseData.gemId);

			if (!socketedGems.includes(baseGem!)) {
				continue;
			}

			const baseEP = new Stats(baseGem!.stats).computeEP(this.epWeights);

			for (const jcData of this.jcUpgradePriority.slice(baseIdx + 1)) {
				const jcGem = this.sim.db.lookupGem(GemOptimizer.jcUpgradesById[jcData.gemId]);

				// Keep the socket color (and thus socket bonuses) intact, and only accept swaps that gain EP.
				if ((jcGem!.color != baseGem!.color) || (new Stats(jcGem!.stats).computeEP(this.epWeights) <= baseEP)) {
					continue;
				}

				const testGear = gear.withSingleGemSubstitution(baseGem, jcGem, this.isBlacksmithing);
				const newStats = await this.updateGear(testGear);

				if (newStats.belowCaps(jcData.statCaps)) {
					return testGear;
				}
			}
		}

		await this.updateGear(gear);
		return null;
	}

	async upgradeJcGems(gear: Gear): Promise<Gear> {
		let updatedGear: Gear = gear;
		let gemIdx = 0;

		while ((this.numSocketedJcGems < 3) && (gemIdx < this.jcUpgradePriority.length)) {
			const gemData = this.jcUpgradePriority[gemIdx];
			const baseGem = this.sim.db.lookupGem(gemData.gemId);

			if (!updatedGear.getAllGems(this.isBlacksmithing).includes(baseGem!)) {
				gemIdx += 1;
				continue;
			}

			const upgradedGem = this.sim.db.lookupGem(GemOptimizer.jcUpgradesById[gemData.gemId]);
			const testGear = updatedGear.withSingleGemSubstitution(baseGem, upgradedGem, this.isBlacksmithing);
			const newStats = await this.updateGear(testGear);

			if (newStats.belowCaps(gemData.statCaps)) {
				updatedGear = testGear;
				this.numSocketedJcGems += 1;
			} else {
				await this.updateGear(updatedGear);
				gemIdx += 1;
			}	
		}

		return updatedGear;
	}
	
	async fillGemsToCaps(gear: Gear, socketList: Array<SocketData>, gemCaps: Array<GemCapsData>, numPasses: number, firstIdx: number): Promise<Gear> {
		let updatedGear: Gear = gear;
		const currentGem = this.sim.db.lookupGem(gemCaps[numPasses].gemId);

		// On the first pass, we simply fill all sockets with the highest priority gem
		if (numPasses == 0) {
			for (var socketData of socketList.slice(firstIdx)) {
				updatedGear = updatedGear.withGem(socketData.itemSlot, socketData.socketIdx, currentGem);
			}
		}

		// If we are below the relevant stat cap for the gem we just filled on the last pass, then we are finished.
		let newStats = await this.updateGear(updatedGear);
		const currentCap = gemCaps[numPasses].statCaps;

		if (newStats.belowCaps(currentCap) || (numPasses == gemCaps.length - 1)) {
			return updatedGear;
		}

		// If we exceeded the stat cap, then work backwards through the socket list and replace each gem with the next highest priority option until we are below the cap
		const nextGem = this.sim.db.lookupGem(gemCaps[numPasses + 1].gemId);
		const nextCap = gemCaps[numPasses + 1].statCaps;
		let capForReplacement = currentCap.subtract(nextCap);

		if (currentCap.computeEP(capForReplacement) <= 0) {
			capForReplacement = currentCap;
		}

		for (var idx = socketList.length - 1; idx >= firstIdx; idx--) {
			if (newStats.belowCaps(capForReplacement)) {
				break;
			}

			updatedGear = updatedGear.withGem(socketList[idx].itemSlot, socketList[idx].socketIdx, nextGem);
			newStats = await this.updateGear(updatedGear);
		}

		// Now run a new pass to check whether we've exceeded the next stat cap
		let nextIdx = idx + 1;

		if (!newStats.belowCaps(currentCap)) {
			nextIdx = firstIdx;
		}

		return await this.fillGemsToCaps(updatedGear, socketList, gemCaps, numPasses + 1, nextIdx);
	}

	abstract activateMetaGem(gear: Gear): Gear;

	abstract updateGemPriority(ungemmedGear: Gear, passiveStats: Stats): void;

	abstract allowGemInSocket(gemColor: GemColor, socketColor: GemColor, itemSlot: ItemSlot, item: EquippedItem): boolean;
}

export class PhysicalDPSGemOptimizer extends GemOptimizer {
	metaGemID: number = 41398; // Relentless Earthsiege Diamond
	arpSlop: number = 11;
	expSlop: number = 4;
	hitTarget: number = 8. * 32.79;
	hitSlop: number = 4;
	useArpGems: boolean;
	useExpGems: boolean;
	useAgiGems: boolean;
	useStrGems: boolean;
	arpGemsDisabled: boolean = false;
	expGemsDisabled: boolean = false;
	// The batch's ArP versions aim this far past the ArP target (getBatchVersions).
	arpTargetOffset: number = 0;
	static arpPerGem: number = 20; // Fractured Cardinal Ruby
	jcQuickGems: boolean = false;
	agiRedGemId: number = 40112; // Delicate Cardinal Ruby
	agiHitGemId: number = 40148; // Glinting Ametrine
	agiYellowGemId: number = 40147; // Deadly Ametrine
	strYellowGemId: number = 40142; // Inscribed Ametrine
	arpTarget!: number;
	passiveArp!: number;
	arpStackDetected!: boolean;
	passiveHit!: number;
	tearSlot!: ItemSlot | null;

	constructor(simUI: IndividualSimUI<any>, useArpGems: boolean, useExpGems: boolean, useAgiGems: boolean, useStrGems: boolean) {
		super(simUI);
		this.useArpGems = useArpGems;
		this.useExpGems = useExpGems;
		this.useAgiGems = useAgiGems;
		this.useStrGems = useStrGems;
	}

	getGemChoices(): Array<GemChoice> {
		const choices = [
			makeGemChoice([false, true], value => this.expGemsDisabled = value),

			// Hit past the melee cap can still pay off, for white attacks and for spell hit on Rigid and Accurate gems.
			makeGemChoice([8, 11, 15, 21], value => this.hitTarget = value * Mechanics.MELEE_HIT_RATING_PER_HIT_CHANCE),
		];

		if (this.useAgiGems) {
			choices.push(
				makeGemChoice([40112, 40114, 40147, 40150, 40156, 40159, 40128], value => this.agiRedGemId = value), // Delicate or Bright Cardinal Ruby, Deadly, Deft, Wicked, or Stark Ametrine, or Quick King's Amber
				makeGemChoice([40148, 40157], value => this.agiHitGemId = value), // Glinting or Pristine Ametrine
				makeGemChoice([40147, 40150, 40156, 40159, 40128], value => this.agiYellowGemId = value), // Deadly, Deft, Wicked, or Stark Ametrine, or Quick King's Amber
			);

			if (this.useJcGems) {
				choices.push(makeGemChoice([false, true], value => this.jcQuickGems = value));
			}
		}

		if (this.useStrGems) {
			choices.push(makeGemChoice([40142, 40146], value => this.strYellowGemId = value)); // Inscribed or Fierce Ametrine
		}

		/*
		 * ArP gems fill every socket, which hides the differences between the
		 * options above. So settle those first, against the strongest gem set
		 * that doesn't use ArP, rather than comparing ArP with untuned defaults.
		 */
		choices.push(makeGemChoice([true, false], value => this.arpGemsDisabled = value));
		return choices;
	}

	/*
	 * The default options gem no ArP (Suggest Gems settles ArP with sims), so the versions add ArP
	 * aimed at its target, and one and two gems past it: with ArP procs, past the cap can pay off.
	 */
	getBatchVersions(): Array<() => void> {
		const withArp = (offset: number) => () => {
			this.arpGemsDisabled = false;
			this.arpTargetOffset = offset;
		};
		return [
			() => this.arpTargetOffset = 0,
			withArp(0),
			withArp(PhysicalDPSGemOptimizer.arpPerGem),
			withArp(2 * PhysicalDPSGemOptimizer.arpPerGem),
		];
	}

	shouldGemArp(): boolean {
		return this.useArpGems && !this.arpGemsDisabled;
	}

	shouldGemExp(): boolean {
		return this.useExpGems && !this.expGemsDisabled;
	}

	updateGemPriority(ungemmedGear: Gear, passiveStats: Stats) {
		// First calculate any gear-dependent stat caps.
		this.arpTarget = this.calcArpTarget(ungemmedGear) + this.arpTargetOffset;
		const critCap = this.calcCritCap(ungemmedGear);
		const expCap = new Stats().withStat(Stat.StatExpertise, this.calcExpTarget() + this.expSlop);
		this.passiveHit = passiveStats.getStat(Stat.StatMeleeHit);
		const hitCap = new Stats().withStat(Stat.StatMeleeHit, this.hitTarget + this.hitSlop);

		// Reset optimal Tear slot from prior calculations
		this.tearSlot = null;
		
		/*
		 * For specs that gem ArP, determine whether the current gear
		 * configuration will optimally hard stack Fractured gems or not.
		 */
		this.passiveArp = passiveStats.getStat(Stat.StatArmorPenetration);
		this.arpStackDetected = this.detectArpStackConfiguration(ungemmedGear);

		/*
		 * Use tighter constraint on overcapping ArP for hard stack setups, so as
		 * to reduce the number of missed yellow socket bonuses.
		 */
		const arpSlop = this.arpStackDetected ? 4 : this.arpSlop;
		const arpCap = new Stats().withStat(Stat.StatArmorPenetration, this.arpTarget + arpSlop);

		// Update red gem priority
		const redGemCaps = new Array<GemCapsData>();

		// Fractured Cardinal Ruby
		if (this.shouldGemArp()) {
			redGemCaps.push({ gemId: 40117, statCaps: arpCap });
		}

		// Precise Cardinal Ruby
		if (this.shouldGemExp()) {
			redGemCaps.push({ gemId: 40118, statCaps: expCap });
		}

		// Delicate or Bright Cardinal Ruby, Stark Ametrine, or Quick King's Amber
		if (this.useAgiGems) {
			redGemCaps.push({ gemId: this.agiRedGemId, statCaps: critCap });
		}

		// Bold Cardinal Ruby
		if (this.useStrGems) {
			redGemCaps.push({ gemId: 40111, statCaps: new Stats() });
		}

		this.gemPriorityByColor[GemColor.GemColorRed] = redGemCaps;

		// Update yellow gem priority
		const yellowGemCaps = new Array<GemCapsData>();

		// Accurate Ametrine
		if (this.shouldGemExp()) {
			yellowGemCaps.push({ gemId: 40162, statCaps: hitCap.add(expCap) });
		}

		// Rigid Ametrine
		yellowGemCaps.push({ gemId: 40125, statCaps: hitCap });

		// Fractured Cardinal Ruby
		if (this.arpStackDetected) {
			yellowGemCaps.push({ gemId: 40117, statCaps: arpCap });
		}
		
		// Accurate Ametrine (needed to add twice to catch some edge cases)
		if (this.shouldGemExp()) {
			yellowGemCaps.push({ gemId: 40162, statCaps: hitCap.add(expCap) });
		}

		// Glinting or Pristine Ametrine
		if (this.useAgiGems) {
			yellowGemCaps.push({ gemId: this.agiHitGemId, statCaps: hitCap.add(critCap) });
		}

		// Etched Ametrine
		if (this.useStrGems) {
			yellowGemCaps.push({ gemId: 40143, statCaps: hitCap });
		}

		// Deadly or Stark Ametrine, or Quick King's Amber
		if (this.useAgiGems) {
			yellowGemCaps.push({ gemId: this.agiYellowGemId, statCaps: critCap });
		}

		// Inscribed or Fierce Ametrine
		if (this.useStrGems) {
			yellowGemCaps.push({ gemId: this.strYellowGemId, statCaps: critCap });
		}

		// Fierce Ametrine
		if (this.useStrGems) {
			yellowGemCaps.push({ gemId: 40146, statCaps: new Stats() });
		}
		
		this.gemPriorityByColor[GemColor.GemColorYellow] = yellowGemCaps;

		// Update JC upgrade priority
		this.jcUpgradePriority = new Array<GemCapsData>();
		
		if (this.shouldGemExp()) {
			this.jcUpgradePriority.push({ gemId: 40118, statCaps: expCap });
		}
		
		// Quick Dragon's Eyes are only available once the yellow sockets are filled, so also skip the red upgrades in that case.
		if (this.jcQuickGems && (this.agiYellowGemId == 40128)) {
			this.jcUpgradePriority.push({ gemId: 40128, statCaps: new Stats() });
		} else if (this.useAgiGems && (this.agiRedGemId in GemOptimizer.jcUpgradesById)) {
			this.jcUpgradePriority.push({ gemId: this.agiRedGemId, statCaps: critCap });
		}

		if (this.useStrGems) {
			this.jcUpgradePriority.push({ gemId: 40111, statCaps: new Stats() });
		}
	}

	detectArpStackConfiguration(ungemmedGear: Gear): boolean {
		if (!this.shouldGemArp()) {
			return false;
		}

		/*
		 * Generate a "dummy" list of red sockets in order to determine whether
		 * ignoring yellow socket bonuses to stack more ArP gems will be correct.
		 * Subtract 2 from the length of this list to account for meta gem +
		 * Nightmare Tear.
		 */
		const dummyRedSocketList = this.findSocketsByColor(ungemmedGear, GemColor.GemColorRed);
		const numRedSockets = dummyRedSocketList.length - 2;
		let projectedArp = this.passiveArp + 20 * numRedSockets;

		if (this.useJcGems) {
			projectedArp += 42;
		}

		return (this.arpTarget > 1000) && (projectedArp > 648) && (projectedArp + 20 < this.arpTarget + 4);
	}

	activateMetaGem(gear: Gear): Gear {
		/*
		 * Use a single Nightmare Tear for meta activation. Prioritize blue
		 * sockets for it if possible, and fall back to yellow sockets if not.
		 */
		const blueSlotCandidate = this.findBlueTearSlot(gear);
		const yellowSlotCandidate = this.findYellowTearSlot(gear);

		let tearColor = GemColor.GemColorBlue;
		this.tearSlot = blueSlotCandidate.itemSlot;

		if ((this.tearSlot == null) || (this.arpStackDetected && (yellowSlotCandidate.socketBonus > blueSlotCandidate.socketBonus))) {
			tearColor = GemColor.GemColorYellow;
			this.tearSlot = yellowSlotCandidate.itemSlot;
		}

		return this.socketTear(gear, tearColor);
	}
	
	socketTear(gear: Gear, tearColor: GemColor): Gear {
		return this.socketGemInFirstMatchingSocket(gear, this.tearSlot, tearColor, 49110);
	}
	
	findBlueTearSlot(gear: Gear): SocketBonusData {
		// Eligible Tear slots have only one blue socket max.
		const singleOnly = true;

		/*
		 * Additionally, for hard ArP stack configurations, only use blue sockets
		 * for Tear if there are no yellow sockets in that item slot, since hard
		 * ArP stacks ignore yellow socket bonuses in favor of stacking more
		 * Fractured gems.
		 */
		const blacklistedColor = this.arpStackDetected ? GemColor.GemColorYellow : null;

		return this.findStrongestSocketBonus(gear, GemColor.GemColorBlue, singleOnly, blacklistedColor);
	}

	findYellowTearSlot(gear: Gear): SocketBonusData {
		return this.findStrongestSocketBonus(gear, GemColor.GemColorYellow, false, GemColor.GemColorBlue);
	}
	
	allowGemInSocket(gemColor: GemColor, socketColor: GemColor, itemSlot: ItemSlot, item: EquippedItem): boolean {
		const ignoreYellowSockets = ((item!.numSocketsOfColor(GemColor.GemColorBlue) > 0) && (itemSlot != this.tearSlot));
		let matchYellowSocket = false;
		
		if ((socketColor == GemColor.GemColorYellow) && !ignoreYellowSockets) {
			matchYellowSocket = new Stats(item.item.socketBonus).computeEP(this.epWeights) > 1e-8;
		}

		return ((gemColor == GemColor.GemColorYellow) && matchYellowSocket) || ((gemColor == GemColor.GemColorRed) && !matchYellowSocket);
	}
	
	findSocketsByColor(gear: Gear, color: GemColor): Array<SocketData> {
		const socketList = super.findSocketsByColor(gear, color);

		if (this.arpStackDetected && (color == GemColor.GemColorYellow)) {
			this.sortYellowSockets(gear, socketList);
		}

		return socketList;
	}
	
	sortYellowSockets(gear: Gear, yellowSocketList: Array<SocketData>) {
		yellowSocketList.sort((a,b) => {
			// If both yellow sockets belong to the same item, then treat them equally.
			const slot1 = a.itemSlot;
			const slot2 = b.itemSlot;

			if (slot1 == slot2) {
				return 0;
			}

			// If an item already has a Nightmare Tear socketed, then bump up any yellow sockets in it to highest priority.
			if (slot1 == this.tearSlot) {
				return -1;
			}

			if (slot2 == this.tearSlot) {
				return 1;
			}

			// For all other cases, sort by the ratio of the socket bonus value divided by the number of yellow sockets required to activate it.
			const item1 = gear.getEquippedItem(slot1);
			const bonus1 = new Stats(item1!.item.socketBonus).computeEP(this.epWeights);
			const item2 = gear.getEquippedItem(slot2);
			const bonus2 = new Stats(item2!.item.socketBonus).computeEP(this.epWeights);
			return bonus2 / item2!.numSocketsOfColor(GemColor.GemColorYellow) - bonus1 / item1!.numSocketsOfColor(GemColor.GemColorYellow);
		});
	}
	
	calcArpTarget(gear: Gear): number {
		let arpTarget = 1399;

		/*
		 * First handle ArP proc trinkets. If more than one of these are equipped
		 * simultaneously, it is assumed that the user is desyncing them via ICD
		 * resets, such that the soft cap is set by the strongest proc.
		 */
		if (gear.hasTrinket(45931)) {
			arpTarget -= 665; // Mjolnir Runestone
		} else if (gear.hasTrinket(50198)) {
			arpTarget -= 678; // Needle-Encrusted Scorpion
		} else if (gear.hasTrinket(40256)) {
			arpTarget -= 612; // Grim Toll
		}

		// Then check for Executioner enchant
		const weapon = gear.getEquippedItem(ItemSlot.ItemSlotMainHand);

		if (weapon?.enchant?.effectId == 3225) {
			arpTarget -= 120;
		}

		return arpTarget;
	}

	calcExpTarget(): number {
		return 6.5 * 32.79;
	}
	
	calcCritCap(gear: Gear): Stats {
		/*
		 * Only some specs incorporate Crit soft caps into their gemming logic, so
		 * the parent method here simply returns an empty Stats object (meaning
		 * that Crit cap will just be ignored elsewhere in the code). Custom
		 * spec-specific subclasses can override this as desired.
		 */
		return new Stats();
	}
	
	async fillGemsByColor(gear: Gear, color: GemColor): Promise<Gear> {
		/*
		 * Parent logic substitutes JC gems after filling normal gems first, but
		 * for specs that gem ArP, it is more optimal to pre-fill some Fractured
		 * Dragon's Eyes if doing so gets us closer to the target.
		 */
		let updatedGear: Gear = gear;

		if ((color == GemColor.GemColorRed) && this.shouldGemArp() && this.useJcGems) {
			updatedGear = this.optimizeJcArpGems(updatedGear);
		}

		// Likewise, if we still have JC gems available after finishing the red gems, then force utilization of JC Hit gems if possible.
		if ((color == GemColor.GemColorYellow) && this.useJcGems && (this.numSocketedJcGems < 3)) {
			updatedGear = this.fillJcHitGems(updatedGear);
		}

		return await super.fillGemsByColor(updatedGear, color);
	}

	calcDistanceToArpTarget(numJcArpGems: number, numRedSockets: number): number {
		const numNormalArpGems = Math.max(0, Math.min(numRedSockets - 3, Math.floor((this.arpTarget + this.arpSlop - this.passiveArp - 34 * numJcArpGems) / 20)));
		const projectedArp = this.passiveArp + 34 * numJcArpGems + 20 * numNormalArpGems;
		return Math.abs(projectedArp - this.arpTarget);
	}

	optimizeJcArpGems(gear: Gear): Gear {
		// First determine how many of the JC gems should be 34 ArP gems
		const redSocketList = this.findSocketsByColor(gear, GemColor.GemColorRed);
		const numRedSockets = redSocketList.length;
		let optimalJcArpGems = [0,1,2,3].reduce((m,x)=> this.calcDistanceToArpTarget(m, numRedSockets)<this.calcDistanceToArpTarget(x, numRedSockets) ? m:x);
		optimalJcArpGems = Math.min(optimalJcArpGems, numRedSockets);

		// Now socket just those gems, saving other JC substitutions for later
		let updatedGear: Gear = gear;

		for (let i = 0; i < optimalJcArpGems; i++) {
			updatedGear = updatedGear.withGem(redSocketList[i].itemSlot, redSocketList[i].socketIdx, this.sim.db.lookupGem(42153));
		}

		this.numSocketedJcGems = optimalJcArpGems;
		return updatedGear;
	}

	fillJcHitGems(gear: Gear): Gear {
		const yellowSocketList = this.findSocketsByColor(gear, GemColor.GemColorYellow);
		const maxJcHitGems = Math.min(3 - this.numSocketedJcGems, yellowSocketList.length);
		const desiredJcHitGems = Math.max(0, Math.floor((this.hitTarget + this.hitSlop - this.passiveHit) / 34));
		const numJcHitGems = Math.min(desiredJcHitGems, maxJcHitGems);

		let updatedGear: Gear = gear;

		for (let i = 0; i < numJcHitGems; i++) {
			updatedGear = updatedGear.withGem(yellowSocketList[i].itemSlot, yellowSocketList[i].socketIdx, this.sim.db.lookupGem(42156));
		}

		this.numSocketedJcGems += numJcHitGems;
		return updatedGear;
	}
}

export class SpellDPSGemOptimizer extends GemOptimizer {
	metaGemID: number = 41285; // Chaotic Skyflare Diamond
	numBlueGemsForMeta: number = 2;
	blueGemId: number = 40133; // Purified Dreadstone
	yellowGemId: number = 40155; // Reckless Ametrine
	socketMatching: 'value' | 'all' | 'none' = 'value';
	hitSlop: number = 4;
	matchedSlots: Set<ItemSlot> = new Set<ItemSlot>();
	hitCap!: Stats;

	static runedRubyId: number = 40113;
	static veiledAmetrineId: number = 40153;

	getGemChoices(): Array<GemChoice> {
		return [
			makeGemChoice<'value' | 'all' | 'none'>(['value', 'all', 'none'], value => this.socketMatching = value),
			makeGemChoice([40155, 40152, 40151], value => this.yellowGemId = value), // Reckless, Potent, or Luminous Ametrine
		];
	}

	updateGemPriority(ungemmedGear: Gear, passiveStats: Stats) {
		this.matchedSlots = new Set<ItemSlot>();
		this.hitCap = new Stats().withStat(Stat.StatSpellHit, this.calcSpellHitTarget() + this.hitSlop);

		this.gemPriorityByColor[GemColor.GemColorRed] = [{ gemId: SpellDPSGemOptimizer.runedRubyId, statCaps: new Stats() }];
		this.gemPriorityByColor[GemColor.GemColorYellow] = [
			{ gemId: SpellDPSGemOptimizer.veiledAmetrineId, statCaps: this.hitCap },
			{ gemId: this.yellowGemId, statCaps: new Stats() },
		];
		this.gemPriorityByColor[GemColor.GemColorBlue] = [{ gemId: this.blueGemId, statCaps: new Stats() }];
		this.jcUpgradePriority = [{ gemId: SpellDPSGemOptimizer.runedRubyId, statCaps: new Stats() }];
	}

	/*
	 * The 17% cap is reduced by anything that isn't already in the final stats:
	 * target debuffs here, and school-specific talents in spec subclasses.
	 */
	calcSpellHitTarget(): number {
		const debuffs = this.sim.raid.getDebuffs();
		const raidDebuffHit = (debuffs.misery || (debuffs.faerieFire == TristateEffect.TristateEffectImproved)) ? 3 : 0;
		return (17 - Math.max(raidDebuffHit, this.ownSpellHitDebuffPercent())) * Mechanics.SPELL_HIT_RATING_PER_HIT_CHANCE;
	}

	ownSpellHitDebuffPercent(): number {
		return 0;
	}

	// EP gained by matching an item's sockets, relative to filling them all with the best red gem.
	calcSocketMatchValue(item: EquippedItem): number {
		let matchValue = new Stats(item.item.socketBonus).computeEP(this.epWeights);
		const redEP = this.gemEP(SpellDPSGemOptimizer.runedRubyId);

		for (const socketColor of item.item.gemSockets) {
			if (socketColor == GemColor.GemColorYellow) {
				matchValue += this.gemEP(this.yellowGemId) - redEP;
			} else if (socketColor == GemColor.GemColorBlue) {
				matchValue += this.gemEP(this.blueGemId) - redEP;
			}
		}

		return matchValue;
	}

	activateMetaGem(gear: Gear): Gear {
		const blueGem = this.sim.db.lookupGem(this.blueGemId);
		let updatedGear = gear;
		let numBlueGems = 0;

		// Prefer the blue sockets that cost the least EP to match.
		const blueSocketValue = (slot: ItemSlot): number => {
			const item = gear.getEquippedItem(slot)!;
			return this.calcSocketMatchValue(item) / item.numSocketsOfColor(GemColor.GemColorBlue);
		};
		const blueSlots = gear.getItemSlots()
			.filter(slot => (gear.getEquippedItem(slot)?.numSocketsOfColor(GemColor.GemColorBlue) ?? 0) > 0)
			.sort((a, b) => blueSocketValue(b) - blueSocketValue(a));

		for (const slot of blueSlots) {
			if (numBlueGems >= this.numBlueGemsForMeta) {
				break;
			}

			this.matchedSlots.add(slot);

			for (const [socketIdx, socketColor] of gear.getEquippedItem(slot)!.allSocketColors().entries()) {
				if (socketColor == GemColor.GemColorBlue) {
					updatedGear = updatedGear.withGem(slot, socketIdx, blueGem);
					numBlueGems += 1;
				}
			}
		}

		// With too few blue sockets, fall back to whichever other sockets are free.
		for (const slot of updatedGear.getItemSlots()) {
			const item = updatedGear.getEquippedItem(slot);

			if (!item) {
				continue;
			}

			for (const [socketIdx, socketColor] of item.curSocketColors(this.isBlacksmithing).entries()) {
				if ((numBlueGems < this.numBlueGemsForMeta) && (socketColor != GemColor.GemColorMeta) && !item.hasSocketedGem(socketIdx)) {
					updatedGear = updatedGear.withGem(slot, socketIdx, blueGem);
					numBlueGems += 1;
				}
			}
		}

		return updatedGear;
	}

	allowGemInSocket(gemColor: GemColor, socketColor: GemColor, itemSlot: ItemSlot, item: EquippedItem): boolean {
		const isMatchable = (socketColor == GemColor.GemColorYellow) || (socketColor == GemColor.GemColorBlue);

		const matchByValue = (this.socketMatching == 'value') && (this.calcSocketMatchValue(item) > 0);

		if (isMatchable && (this.matchedSlots.has(itemSlot) || (this.socketMatching == 'all') || matchByValue)) {
			return gemColor == socketColor;
		}

		return gemColor == GemColor.GemColorRed;
	}

	async fillGemsByColor(gear: Gear, color: GemColor): Promise<Gear> {
		const updatedGear = await super.fillGemsByColor(gear, color);

		// Blue sockets are filled last, so any remaining hit deficit is now known.
		return (color == GemColor.GemColorBlue) ? await this.fillRemainingHitGems(updatedGear) : updatedGear;
	}

	/*
	 * Matched yellow sockets alone often can't reach the hit cap. Veiled
	 * Ametrines also match red sockets, so they can replace Runed Rubies
	 * without losing any socket bonuses.
	 */
	async fillRemainingHitGems(gear: Gear): Promise<Gear> {
		const runedRuby = this.sim.db.lookupGem(SpellDPSGemOptimizer.runedRubyId);
		const veiledAmetrine = this.sim.db.lookupGem(SpellDPSGemOptimizer.veiledAmetrineId);
		let updatedGear = gear;

		while (true) {
			const testGear = updatedGear.withSingleGemSubstitution(runedRuby, veiledAmetrine, this.isBlacksmithing);

			if (testGear === updatedGear) {
				return updatedGear;
			}

			const newStats = await this.updateGear(testGear);

			if (!newStats.belowCaps(this.hitCap)) {
				await this.updateGear(updatedGear);
				return updatedGear;
			}

			updatedGear = testGear;
		}
	}
}

export class TankGemOptimizer extends GemOptimizer {
	metaGemID: number = 41380; // Austere Earthsiege Diamond
	
	updateGemPriority(ungemmedGear: Gear, passiveStats: Stats) {
		// Base class just stuffs pure Stamina gems everywhere
		const blueGemCaps = new Array<GemCapsData>();
		blueGemCaps.push({ gemId: 40119, statCaps: new Stats() });
		this.gemPriorityByColor[GemColor.GemColorBlue] = blueGemCaps;
		this.jcUpgradePriority = blueGemCaps;
	}
	
	activateMetaGem(gear: Gear): Gear {
		/*
		 * Use a single Shifting Dreadstone gem for meta activation, in the slot
		 * with the strongest bonus for a single red socket.
		 */
		return this.socketGemInFirstMatchingSocket(gear, this.findStrongestSocketBonus(gear, GemColor.GemColorRed, true, GemColor.GemColorYellow).itemSlot, GemColor.GemColorRed, 40130);
	}
	
	allowGemInSocket(gemColor: GemColor, socketColor: GemColor, itemSlot: ItemSlot, item: EquippedItem): boolean {
		return gemColor == GemColor.GemColorBlue;
	}
}
