import {
	Class,
	Consumes,
	Cooldowns,
	Faction,
	GemColor,
	Glyphs,
	HandType,
	HealingModel,
	IndividualBuffs,
	ItemSlot,
	MetaGemWeave,
	Profession,
	PseudoStat,
	Race,
	UnitReference,
	SimDatabase,
	SimGem,
	Spec,
	Stat,
	UnitStats,
} from './proto/common.js';
import {
	AuraStats as AuraStatsProto,
	SpellStats as SpellStatsProto,
	UnitMetadata as UnitMetadataProto,
} from './proto/api.js';
import {
	APLRotation,
	APLRotation_Type as APLRotationType,
	SimpleRotation,
} from './proto/apl.js';
import {
	DungeonDifficulty,
	Expansion,
	RaidFilterOption,
	SourceFilterOption,
	UIEnchant as Enchant,
	UIGem as Gem,
	UIItem as Item,
	UIItem_FactionRestriction,
} from './proto/ui.js';

import { PlayerStats } from './proto/api.js';
import { Player as PlayerProto } from './proto/api.js';
import { StatWeightsResult } from './proto/api.js';
import { ActionId } from './proto_utils/action_id.js';
import { EquippedItem, getWeaponDPS } from './proto_utils/equipped_item.js';

import { playerTalentStringToProto } from './talents/factory.js';
import { Gear, ItemSwapGear, RelicSwapGear } from './proto_utils/gear.js';
import {
	isUnrestrictedGem,
	gemMatchesSocket,
} from './proto_utils/gems.js';
import { Stats } from './proto_utils/stats.js';

import {
	AL_CATEGORY_HARD_MODE,
	ClassSpecs,
	SpecRotation,
	SpecTalents,
	SpecTypeFunctions,
	SpecOptions,
	canEquipEnchant,
	canEquipItem,
	classColors,
	emptyUnitReference,
	enchantAppliesToItem,
	getTalentTree,
	getTalentTreeIcon,
	getTalentTreePoints,
	getMetaGemEffectEP,
	isTankSpec,
	newUnitReference,
	raceToFaction,
	specToClass,
	specToEligibleRaces,
	specTypeFunctions,
	withSpecProto,
} from './proto_utils/utils.js';

import * as Mechanics from './constants/mechanics.js';
import { getLanguageCode } from './constants/lang.js';
import { EventID, TypedEvent } from './typed_event.js';
import { Party, MAX_PARTY_SIZE } from './party.js';
import { Raid } from './raid.js';
import { Sim, SimSettingCategories } from './sim.js';
import { stringComparator, sum } from './utils.js';
import { Database } from './proto_utils/database.js';

export interface AuraStats {
	data: AuraStatsProto,
	id: ActionId,
}
export interface SpellStats {
	data: SpellStatsProto,
	id: ActionId,
}

export class UnitMetadata {
	private name: string;
	private auras: Array<AuraStats>;
	private spells: Array<SpellStats>;

	constructor() {
		this.name = '';
		this.auras = [];
		this.spells = [];
	}

	getName(): string {
		return this.name;
	}

	getAuras(): Array<AuraStats> {
		return this.auras.slice();
	}

	getSpells(): Array<SpellStats> {
		return this.spells.slice();
	}

	// Returns whether any updates were made.
	async update(metadata: UnitMetadataProto): Promise<boolean> {
		let newSpells = metadata!.spells.map(spell => {
			return {
				data: spell,
				id: ActionId.fromProto(spell.id!),
			};
		});
		let newAuras = metadata!.auras.map(aura => {
			return {
				data: aura,
				id: ActionId.fromProto(aura.id!),
			};
		});

		await Promise.all([...newSpells, ...newAuras].map(newSpell => newSpell.id.fill().then(newId => newSpell.id = newId)));

		newSpells = newSpells.sort((a, b) => stringComparator(a.id.name, b.id.name))
		newAuras = newAuras.sort((a, b) => stringComparator(a.id.name, b.id.name))

		let anyUpdates = false;
		if (metadata.name != this.name) {
			this.name = metadata.name;
			anyUpdates = true;
		}
		if (newSpells.length != this.spells.length || newSpells.some((newSpell, i) => !newSpell.id.equals(this.spells[i].id) || !SpellStatsProto.equals(newSpell.data, this.spells[i].data))) {
			this.spells = newSpells;
			anyUpdates = true;
		}
		// Compare the AuraStats data (hasIcd, maxStacks, ...) as well as the id, not just the id.
		// An aura can keep the same id across gear changes while its flags change - e.g. equipping
		// the Black Magic weapon enchant flips the always-registered "Black Magic Proc" aura from
		// hasIcd:false to hasIcd:true. Ignoring the data left such changes invisible to the APL
		// pickers (the ICD-aura dropdown never refreshed).
		if (newAuras.length != this.auras.length || newAuras.some((newAura, i) => !newAura.id.equals(this.auras[i].id) || !AuraStatsProto.equals(newAura.data, this.auras[i].data))) {
			this.auras = newAuras;
			anyUpdates = true;
		}

		return anyUpdates;
	}
}

export class UnitMetadataList {
	private metadatas: Array<UnitMetadata>;

	constructor() {
		this.metadatas = [];
	}

	async update(newMetadatas: Array<UnitMetadataProto>): Promise<boolean> {
		const oldLen = this.metadatas.length;

		if (newMetadatas.length > oldLen) {
			for (let i = oldLen; i < newMetadatas.length; i++) {
				this.metadatas.push(new UnitMetadata());
			}
		} else if (newMetadatas.length < oldLen) {
			this.metadatas = this.metadatas.slice(0, newMetadatas.length);
		}

		const anyUpdates = await Promise.all(newMetadatas.map((metadata, i) => this.metadatas[i].update(metadata)));

		return oldLen != this.metadatas.length || anyUpdates.some(v => v);
	}

	asList(): Array<UnitMetadata> {
		return this.metadatas.slice();
	}
}

export interface MeleeCritCapInfo {
	meleeCrit: number,
	meleeHit: number,
	expertise: number,
	suppression: number,
	glancing: number,
	debuffCrit: number,
	hasOffhandWeapon: boolean,
	meleeHitCap: number,
	expertiseCap: number,
	remainingMeleeHitCap: number,
	remainingExpertiseCap: number,
	baseCritCap: number,
	specSpecificOffset: number,
	playerCritCapDelta: number
}

export interface AvoidanceCapInfo {
	dodge: number,
	block: number,
	parry: number,
	baseMiss: number,
	miss: number,
	hitDebuff: number,
	baseAvoidance: number,
	playerAvoidanceCapDelta: number
}

export interface CritImmunityInfo {
	bossCrit: number,          // % chance the primary target crits a player with 0 defense/resilience
	defenseSkill: number,      // whole defense skill above level*5, incl. runeforges and the sigil proc
	defense: number,           // % crit reduction from defense skill
	resilience: number,        // % crit reduction from resilience
	talents: number,           // % crit reduction from talents (Survival of the Fittest)
	hasUnfalteringKnight: boolean,
	sigil: number,             // % of `defense` that comes from the Sigil of the Unfaltering Knight proc
	totalReduction: number,
	defenseRatingNeeded: number,    // extra defense rating needed with nothing else changed
	resilienceRatingNeeded: number, // extra resilience needed with nothing else changed
	defenseRatingSpare: number,     // defense rating that can be dropped while staying immune
	resilienceRatingSpare: number,  // resilience that can be dropped while staying immune
	critImmunityDelta: number,      // totalReduction - bossCrit: >= 0 means crit immune
}

export type AutoRotationGenerator<SpecType extends Spec> = (player: Player<SpecType>) => APLRotation;
export type SimpleRotationGenerator<SpecType extends Spec> = (player: Player<SpecType>, simpleRotation: SpecRotation<SpecType>, cooldowns: Cooldowns) => APLRotation;

export interface PlayerConfig<SpecType extends Spec> {
	autoRotation: AutoRotationGenerator<SpecType>,
	simpleRotation?: SimpleRotationGenerator<SpecType>,
}

const SPEC_CONFIGS: Partial<Record<Spec, PlayerConfig<any>>> = {};

export function registerSpecConfig(spec: Spec, config: PlayerConfig<any>) {
	SPEC_CONFIGS[spec] = config;
}

export function getSpecConfig<SpecType extends Spec>(spec: SpecType): PlayerConfig<SpecType> {
	const config = SPEC_CONFIGS[spec] as PlayerConfig<SpecType>;
	if (!config) {
		throw new Error('No config registered for Spec: ' + spec);
	}
	return config;
}

// Manages all the gear / consumes / other settings for a single Player.
export class Player<SpecType extends Spec> {
	readonly sim: Sim;
	private party: Party | null;
	private raid: Raid | null;

	readonly spec: Spec;
	private name: string = '';
	private buffs: IndividualBuffs = IndividualBuffs.create();
	private consumes: Consumes = Consumes.create();
	private bonusStats: Stats = new Stats();
	private gear: Gear = new Gear({});
	//private bulkEquipmentSpec: BulkEquipmentSpec = BulkEquipmentSpec.create();
	private enableItemSwap: boolean = false;
	private itemSwapGear: ItemSwapGear = new ItemSwapGear({});
	// Optional second swap set ("Swap2"), used to cycle a slot through 3+ items.
	private itemSwapGear2: ItemSwapGear = new ItemSwapGear({});
	private enableRelicSwap: boolean = false;
	private relicSwapGear: RelicSwapGear = new RelicSwapGear({});
	private swapReactionTime: number = 0;
	private metaGemWeave: MetaGemWeave = MetaGemWeave.create();
	private race: Race;
	private profession1: Profession = 0;
	private profession2: Profession = 0;
	aplRotation: APLRotation = APLRotation.create();
	private talentsString: string = '';
	private glyphs: Glyphs = Glyphs.create();
	private specOptions: SpecOptions<SpecType>;
	private reactionTime: number = 0;
	private channelClipDelay: number = 0;
	// Input Delay range in ms as stored (0 = the sim's default, negative = an explicit 0).
	private inputDelayMinMs: number = 0;
	private inputDelayMaxMs: number = 0;
	private inFrontOfTarget: boolean = false;
	private distanceFromTarget: number = 0;
	private nibelungAverageCasts: number = 11;
	private nibelungAverageCastsSet: boolean = false;
	private disableAutoAttacks: boolean = false;
	private healingModel: HealingModel = HealingModel.create();
	private healingEnabled: boolean = false;

	private readonly autoRotationGenerator: AutoRotationGenerator<SpecType> | null = null;
	private readonly simpleRotationGenerator: SimpleRotationGenerator<SpecType> | null = null;

	private itemEPCache = new Array<Map<number, number>>();
	private gemEPCache = new Map<number, number>();
	private enchantEPCache = new Map<number, number>();
	private talents: SpecTalents<SpecType> | null = null;

	readonly specTypeFunctions: SpecTypeFunctions<SpecType>;

	private static readonly numEpRatios = 6;
	private epRatios: Array<number> = new Array<number>(Player.numEpRatios).fill(0);
	private epWeights: Stats = new Stats();
	private currentStats: PlayerStats = PlayerStats.create();
	private metadata: UnitMetadata = new UnitMetadata();
	private petMetadatas: UnitMetadataList = new UnitMetadataList();

	readonly nameChangeEmitter = new TypedEvent<void>('PlayerName');
	readonly buffsChangeEmitter = new TypedEvent<void>('PlayerBuffs');
	readonly consumesChangeEmitter = new TypedEvent<void>('PlayerConsumes');
	readonly bonusStatsChangeEmitter = new TypedEvent<void>('PlayerBonusStats');
	readonly gearChangeEmitter = new TypedEvent<void>('PlayerGear');
	readonly itemSwapChangeEmitter = new TypedEvent<void>('PlayerItemSwap');
	readonly relicSwapChangeEmitter = new TypedEvent<void>('PlayerRelicSwap');
	readonly metaGemWeaveChangeEmitter = new TypedEvent<void>('PlayerMetaGemWeave');
	readonly professionChangeEmitter = new TypedEvent<void>('PlayerProfession');
	readonly raceChangeEmitter = new TypedEvent<void>('PlayerRace');
	readonly rotationChangeEmitter = new TypedEvent<void>('PlayerRotation');
	readonly talentsChangeEmitter = new TypedEvent<void>('PlayerTalents');
	readonly glyphsChangeEmitter = new TypedEvent<void>('PlayerGlyphs');
	readonly specOptionsChangeEmitter = new TypedEvent<void>('PlayerSpecOptions');
	readonly inFrontOfTargetChangeEmitter = new TypedEvent<void>('PlayerInFrontOfTarget');
	readonly distanceFromTargetChangeEmitter = new TypedEvent<void>('PlayerDistanceFromTarget');
	readonly healingModelChangeEmitter = new TypedEvent<void>('PlayerHealingModel');
	readonly epWeightsChangeEmitter = new TypedEvent<void>('PlayerEpWeights');
	readonly miscOptionsChangeEmitter = new TypedEvent<void>('PlayerMiscOptions');

	readonly currentStatsEmitter = new TypedEvent<void>('PlayerCurrentStats');
	readonly epRatiosChangeEmitter = new TypedEvent<void>('PlayerEpRatios');
	readonly epRefStatChangeEmitter = new TypedEvent<void>('PlayerEpRefStat');

	// Emits when any of the above emitters emit.
	readonly changeEmitter: TypedEvent<void>;

	constructor(spec: Spec, sim: Sim) {
		this.sim = sim;
		this.party = null;
		this.raid = null;

		this.spec = spec;
		this.race = specToEligibleRaces[this.spec][0];
		this.specTypeFunctions = specTypeFunctions[this.spec] as SpecTypeFunctions<SpecType>;
		this.specOptions = this.specTypeFunctions.optionsCreate();

		const specConfig = SPEC_CONFIGS[this.spec] as PlayerConfig<SpecType>;
		if (!specConfig) {
			throw new Error('Could not find spec config for spec: ' + this.spec);
		}
		this.autoRotationGenerator = specConfig.autoRotation;
		if (specConfig.simpleRotation) {
			this.simpleRotationGenerator = specConfig.simpleRotation;
		} else {
			this.simpleRotationGenerator = null;
		}

		for(let i = 0; i < ItemSlot.ItemSlotRanged+1; ++i) {
			this.itemEPCache[i] = new Map();
		}

		this.changeEmitter = TypedEvent.onAny([
			this.nameChangeEmitter,
			this.buffsChangeEmitter,
			this.consumesChangeEmitter,
			this.bonusStatsChangeEmitter,
			this.gearChangeEmitter,
			this.itemSwapChangeEmitter,
			this.relicSwapChangeEmitter,
			this.metaGemWeaveChangeEmitter,
			this.professionChangeEmitter,
			this.raceChangeEmitter,
			this.rotationChangeEmitter,
			this.talentsChangeEmitter,
			this.glyphsChangeEmitter,
			this.specOptionsChangeEmitter,
			this.miscOptionsChangeEmitter,
			this.inFrontOfTargetChangeEmitter,
			this.distanceFromTargetChangeEmitter,
			this.healingModelChangeEmitter,
			this.epWeightsChangeEmitter,
			this.epRatiosChangeEmitter,
			this.epRefStatChangeEmitter,
		], 'PlayerChange');
	}

	getSpecIcon(): string {
		return getTalentTreeIcon(this.spec, this.getTalentsString());
	}

	getClass(): Class {
		return specToClass[this.spec];
	}

	getClassColor(): string {
		return classColors[this.getClass()];
	}

	isSpec<T extends Spec>(spec: T): this is Player<T> {
		return this.spec == spec;
	}
	isClass<T extends Class>(clazz: T): this is Player<ClassSpecs<T>> {
		return this.getClass() == clazz;
	}

	getParty(): Party | null {
		return this.party;
	}

	getRaid(): Raid | null {
		return this.raid;
	}

	// Returns this player's index within its party [0-4].
	getPartyIndex(): number {
		if (this.party == null) {
			throw new Error('Can\'t get party index for player without a party!');
		}

		return this.party.getPlayers().indexOf(this);
	}

	// Returns this player's index within its raid [0-24].
	getRaidIndex(): number {
		if (this.party == null) {
			throw new Error('Can\'t get raid index for player without a party!');
		}

		return this.party.getIndex() * MAX_PARTY_SIZE + this.getPartyIndex();
	}

	// This should only ever be called from party.
	setParty(newParty: Party | null) {
		if (newParty == null) {
			this.party = null;
			this.raid = null;
		} else {
			this.party = newParty;
			this.raid = newParty.raid;
		}
	}

	getOtherPartyMembers(): Array<Player<any>> {
		if (this.party == null) {
			return [];
		}

		return this.party.getPlayers().filter(player => player != null && player != this) as Array<Player<any>>;
	}

	// Returns all items that this player can wear in the given slot.
	getItems(slot: ItemSlot): Array<Item> {
		return this.sim.db.getItems(slot).filter(item => canEquipItem(item, this.spec, slot));
	}

	// Returns all enchants that this player can wear in the given slot.
	getEnchants(slot: ItemSlot): Array<Enchant> {
		return this.sim.db.getEnchants(slot).filter(enchant => canEquipEnchant(enchant, this.spec));
	}

	// Returns all gems that this player can wear of the given color.
	getGems(socketColor?: GemColor): Array<Gem> {
		return this.sim.db.getGems(socketColor);
	}

	getEpWeights(): Stats {
		return this.epWeights;
	}

	setEpWeights(eventID: EventID, newEpWeights: Stats) {
		this.epWeights = newEpWeights;
		this.epWeightsChangeEmitter.emit(eventID);

		this.gemEPCache = new Map();
		this.enchantEPCache = new Map();
		for(let i = 0; i < ItemSlot.ItemSlotRanged+1; ++i) {
			this.itemEPCache[i] = new Map();
		}
	}

	getDefaultEpRatios(isTankSpec: boolean, isHealingSpec: boolean): Array<number> {
		const defaultRatios = new Array(Player.numEpRatios).fill(0);
		if (isHealingSpec) {
			// By default only value HPS EP for healing spec
			defaultRatios[1] = 1;
		} else if (isTankSpec) {
			// By default value TPS and DTPS EP equally for tanking spec
			defaultRatios[2] = 1;
			defaultRatios[3] = 1;
		} else {
			// By default only value DPS EP
			defaultRatios[0] = 1;
		}
		return defaultRatios;
	}

	getEpRatios() {
		return this.epRatios.slice();
	}

	setEpRatios(eventID: EventID, newRatios: Array<number>) {
		this.epRatios = newRatios;
		this.epRatiosChangeEmitter.emit(eventID);
	}

	async computeStatWeights(eventID: EventID, epStats: Array<Stat>, epPseudoStats: Array<PseudoStat>, epReferenceStat: Stat, onProgress: Function): Promise<StatWeightsResult> {
		const result = await this.sim.statWeights(this, epStats, epPseudoStats, epReferenceStat, onProgress);
		return result;
	}

	getCurrentStats(): PlayerStats {
		return PlayerStats.clone(this.currentStats);
	}

	setCurrentStats(eventID: EventID, newStats: PlayerStats) {
		this.currentStats = newStats;
		this.currentStatsEmitter.emit(eventID);
	}

	getMetadata(): UnitMetadata {
		return this.metadata;
	}

	getPetMetadatas(): UnitMetadataList {
		return this.petMetadatas;
	}

	async updateMetadata(): Promise<boolean> {
		const playerPromise = this.metadata.update(this.currentStats.metadata!);
		const petsPromise = this.petMetadatas.update(this.currentStats.pets.map(p => p.metadata!));
		const playerUpdated = await playerPromise;
		const petsUpdated = await petsPromise;
		return playerUpdated || petsUpdated;
	}

	getName(): string {
		return this.name;
	}
	setName(eventID: EventID, newName: string) {
		if (newName != this.name) {
			this.name = newName;
			this.nameChangeEmitter.emit(eventID);
		}
	}

	getLabel(): string {
		if (this.party) {
			return `${this.name} (#${this.getRaidIndex() + 1})`;
		} else {
			return this.name;
		}
	}

	getRace(): Race {
		return this.race;
	}
	setRace(eventID: EventID, newRace: Race) {
		if (newRace != this.race) {
			this.race = newRace;
			this.raceChangeEmitter.emit(eventID);
		}
	}

	getProfession1(): Profession {
		return this.profession1;
	}
	setProfession1(eventID: EventID, newProfession: Profession) {
		if (newProfession != this.profession1) {
			this.profession1 = newProfession;
			this.professionChangeEmitter.emit(eventID);
		}
	}
	getProfession2(): Profession {
		return this.profession2;
	}
	setProfession2(eventID: EventID, newProfession: Profession) {
		if (newProfession != this.profession2) {
			this.profession2 = newProfession;
			this.professionChangeEmitter.emit(eventID);
		}
	}
	getProfessions(): Array<Profession> {
		return [this.profession1, this.profession2].filter(p => p != Profession.ProfessionUnknown);
	}
	setProfessions(eventID: EventID, newProfessions: Array<Profession>) {
		TypedEvent.freezeAllAndDo(() => {
			this.setProfession1(eventID, newProfessions[0] || Profession.ProfessionUnknown);
			this.setProfession2(eventID, newProfessions[1] || Profession.ProfessionUnknown);
		});
	}
	hasProfession(prof: Profession): boolean {
		return this.getProfessions().includes(prof);
	}
	isBlacksmithing(): boolean {
		return this.hasProfession(Profession.Blacksmithing);
	}

	getFaction(): Faction {
		return raceToFaction[this.getRace()];
	}

	getBuffs(): IndividualBuffs {
		// Make a defensive copy
		return IndividualBuffs.clone(this.buffs);
	}

	setBuffs(eventID: EventID, newBuffs: IndividualBuffs) {
		if (IndividualBuffs.equals(this.buffs, newBuffs))
			return;

		// Make a defensive copy
		this.buffs = IndividualBuffs.clone(newBuffs);
		this.buffsChangeEmitter.emit(eventID);
	}

	getConsumes(): Consumes {
		// Make a defensive copy
		return Consumes.clone(this.consumes);
	}

	setConsumes(eventID: EventID, newConsumes: Consumes) {
		if (Consumes.equals(this.consumes, newConsumes))
			return;

		// Make a defensive copy
		this.consumes = Consumes.clone(newConsumes);
		this.consumesChangeEmitter.emit(eventID);
	}

	canDualWield2H(): boolean {
		return this.getClass() == Class.ClassWarrior && (this.getTalents() as SpecTalents<Spec.SpecWarrior>).titansGrip;
	}

	equipItem(eventID: EventID, slot: ItemSlot, newItem: EquippedItem | null) {
		this.setGear(eventID, this.gear.withEquippedItem(slot, newItem, this.canDualWield2H()));
	}

	getEquippedItem(slot: ItemSlot): EquippedItem | null {
		return this.gear.getEquippedItem(slot);
	}

	getGear(): Gear {
		return this.gear;
	}

	setGear(eventID: EventID, newGear: Gear) {
		if (newGear.equals(this.gear))
			return;

		this.gear = newGear;
		this.gearChangeEmitter.emit(eventID);
	}

	getEnableItemSwap(): boolean {
		return this.enableItemSwap;
	}

	setEnableItemSwap(eventID: EventID, newEnableItemSwap: boolean) {
		if (newEnableItemSwap == this.enableItemSwap)
			return;

		this.enableItemSwap = newEnableItemSwap;
		this.itemSwapChangeEmitter.emit(eventID);
	}

	equipItemSwapitem(eventID: EventID, slot: ItemSlot, newItem: EquippedItem | null) {
		this.setItemSwapGear(eventID, this.itemSwapGear.withEquippedItem(slot, newItem, this.canDualWield2H()));
	}

	getItemSwapItem(slot: ItemSlot): EquippedItem | null {
		return this.itemSwapGear.getEquippedItem(slot);
	}

	getItemSwapGear(): ItemSwapGear {
		return this.itemSwapGear;
	}

	setItemSwapGear(eventID: EventID, newItemSwapGear: ItemSwapGear) {
		if (newItemSwapGear.equals(this.itemSwapGear))
			return;

		this.itemSwapGear = newItemSwapGear;
		this.itemSwapChangeEmitter.emit(eventID);
	}

	// Second swap set ("Swap2") — mirrors the first set's accessors.
	equipItemSwapitem2(eventID: EventID, slot: ItemSlot, newItem: EquippedItem | null) {
		this.setItemSwapGear2(eventID, this.itemSwapGear2.withEquippedItem(slot, newItem, this.canDualWield2H()));
	}

	getItemSwapItem2(slot: ItemSlot): EquippedItem | null {
		return this.itemSwapGear2.getEquippedItem(slot);
	}

	getItemSwapGear2(): ItemSwapGear {
		return this.itemSwapGear2;
	}

	setItemSwapGear2(eventID: EventID, newItemSwapGear: ItemSwapGear) {
		if (newItemSwapGear.equals(this.itemSwapGear2))
			return;

		this.itemSwapGear2 = newItemSwapGear;
		this.itemSwapChangeEmitter.emit(eventID);
	}

	getEnableRelicSwap(): boolean {
		return this.enableRelicSwap;
	}

	setEnableRelicSwap(eventID: EventID, newEnableRelicSwap: boolean) {
		if (newEnableRelicSwap == this.enableRelicSwap)
			return;

		this.enableRelicSwap = newEnableRelicSwap;
		this.relicSwapChangeEmitter.emit(eventID);
	}

	equipRelicSwapItem(eventID: EventID, slot: ItemSlot, newItem: EquippedItem | null) {
		this.setRelicSwapGear(eventID, this.relicSwapGear.withEquippedItem(slot, newItem, this.canDualWield2H()));
	}

	getRelicSwapItem(slot: ItemSlot): EquippedItem | null {
		return this.relicSwapGear.getEquippedItem(slot);
	}

	getRelicSwapGear(): RelicSwapGear {
		return this.relicSwapGear;
	}

	setRelicSwapGear(eventID: EventID, newRelicSwapGear: RelicSwapGear) {
		if (newRelicSwapGear.equals(this.relicSwapGear))
			return;

		this.relicSwapGear = newRelicSwapGear;
		this.relicSwapChangeEmitter.emit(eventID);
	}

	getMetaGemWeave(): MetaGemWeave {
		// Make a defensive copy
		return MetaGemWeave.clone(this.metaGemWeave);
	}

	setMetaGemWeave(eventID: EventID, newMetaGemWeave: MetaGemWeave) {
		if (MetaGemWeave.equals(this.metaGemWeave, newMetaGemWeave))
			return;

		// Make a defensive copy
		this.metaGemWeave = MetaGemWeave.clone(newMetaGemWeave);
		this.metaGemWeaveChangeEmitter.emit(eventID);
	}

	getSwapReactionTime(): number {
		return this.swapReactionTime;
	}

	setSwapReactionTime(eventID: EventID, newSwapReactionTime: number) {
		if (newSwapReactionTime == this.swapReactionTime)
			return;

		this.swapReactionTime = newSwapReactionTime;
		this.miscOptionsChangeEmitter.emit(eventID);
	}

	/*
	setBulkEquipmentSpec(eventID: EventID, newBulkEquipmentSpec: BulkEquipmentSpec) {
		if (BulkEquipmentSpec.equals(this.bulkEquipmentSpec, newBulkEquipmentSpec))
			return;

		TypedEvent.freezeAllAndDo(() => {
			this.bulkEquipmentSpec = newBulkEquipmentSpec;
			this.bulkGearChangeEmitter.emit(eventID);
		});
	}

	getBulkEquipmentSpec(): BulkEquipmentSpec {
		return BulkEquipmentSpec.clone(this.bulkEquipmentSpec);
	}
	*/

	getBonusStats(): Stats {
		return this.bonusStats;
	}

	setBonusStats(eventID: EventID, newBonusStats: Stats) {
		if (newBonusStats.equals(this.bonusStats))
			return;

		this.bonusStats = newBonusStats;
		this.bonusStatsChangeEmitter.emit(eventID);
	}

	getAvoidanceCapInfo(): AvoidanceCapInfo {
		const finalStats = this.currentStats.finalStats;
		// level 82 suppression vs the player:
		// difference of 5 weapon skill for every level, (5*2)*0.04*4 = 1.6
		const suppression = 1.6;
		
		const dodge = (finalStats?.pseudoStats[PseudoStat.PseudoStatDodge] || 0.0) * 100;
		let parry = (finalStats?.pseudoStats[PseudoStat.PseudoStatParry] || 0.0) * 100;
		
		let baseBlock = 5.00;
		
		let block = (baseBlock + (((this.currentStats.finalStats?.stats[Stat.StatBlock] || 0.0) / Mechanics.BLOCK_RATING_PER_BLOCK_CHANCE) + (Mechanics.MISS_DODGE_PARRY_BLOCK_CRIT_CHANCE_PER_DEFENSE * Math.floor((this.currentStats.finalStats?.stats[Stat.StatDefense] || 0.0)) / Mechanics.DEFENSE_RATING_PER_DEFENSE)));
		let baseMiss = 5.00; // or 7 if Night Elf
	
		
		if(this.race === Race.RaceNightElf) {
			// https://www.wowhead.com/wotlk/spell=20582/Quickness
			baseMiss = 7; 
		}
		
		// 5 + (1/(0.0625 + 0.956/(GetCombatRating(CR_DEFENSE_SKILL)/4.918498039*0.04)))
		let miss = baseMiss + (1 / ( (1/16) + (0.9560 / (Math.floor( (this.currentStats.finalStats?.stats[Stat.StatDefense] || 0.0) / 4.918498039 ) * 0.04))));
		
		if(this.spec === Spec.SpecFeralTankDruid) {
			// druids k value is 0.9720 while dks paladins and warriors is 0.9560
			// https://web.archive.org/web/20100808144625/http://elitistjerks.com/f15/t29453-combat_ratings_level_80_a
			miss = baseMiss + (1 / ( (1/16) + (0.9720 / (Math.floor( (this.currentStats.finalStats?.stats[Stat.StatDefense] || 0.0) / 4.918498039 ) * 0.04))));
			parry = 0;
			block = 0;
		}
		
		if(this.spec === Spec.SpecTankDeathknight) {
			block = 0;
		}

		let hitDebuff = 0.0;

		const debuffs = this.sim.raid.getDebuffs();
		if (debuffs.insectSwarm || debuffs.scorpidSting) {
			hitDebuff = 3.0;
		}
		
		const baseAvoidance = dodge + block + parry + miss;
		const attackTable = 100 + suppression;
		const playerAvoidanceCapDelta = attackTable - (baseAvoidance + hitDebuff);
		
		return {
			dodge,
			block,
			parry,
			baseMiss,
			miss,
			hitDebuff,
			baseAvoidance,
			playerAvoidanceCapDelta
		};
	}
	
	getAvoidanceCap() {
		return this.getAvoidanceCapInfo().playerAvoidanceCapDelta
	}

	// Melee crit immunity vs the primary target. The game floors defense skill to whole points, each worth
	// 0.04%; resilience is continuous. Runeforges (Nerubian Carapace +13, Stoneskin Gargoyle +25 skill) are
	// already in the sim's defense rating as exact skill multiples, so flooring the total stays exact.
	getCritImmunityInfo(): CritImmunityInfo {
		const finalStats = this.currentStats.finalStats;
		const ratingPerDefense = Mechanics.DEFENSE_RATING_PER_DEFENSE;
		const critPerDefense = Mechanics.MISS_DODGE_PARRY_BLOCK_CRIT_CHANCE_PER_DEFENSE;
		const eps = 1e-6;

		// Same default as the sim (target.go): 5% + 0.2% per level above the player, unless the target has its own crit.
		const target = this.sim.encounter.primaryTarget;
		const customCrit = target.stats[Stat.StatMeleeCrit] || 0;
		const levelDiff = Math.min(3, Math.max(0, (target.level || Mechanics.BOSS_LEVEL) - Mechanics.CHARACTER_LEVEL));
		const bossCrit = customCrit > 0 ? customCrit / Mechanics.MELEE_CRIT_RATING_PER_CRIT_CHANCE : 5 + 0.2 * levelDiff;

		// Sigil of the Unfaltering Knight: every Icy Touch grants +53 defense rating for 30s (spell 62146).
		const hasUnfalteringKnight = this.getClass() == Class.ClassDeathknight &&
			this.getGear().getEquippedItem(ItemSlot.ItemSlotRanged)?.item.id == 40714;
		const sigilRating = hasUnfalteringKnight ? 53 : 0;

		const defenseRating = (finalStats?.stats[Stat.StatDefense] || 0) + sigilRating;
		const defenseSkill = Math.floor(defenseRating / ratingPerDefense + eps);
		const defense = defenseSkill * critPerDefense;
		const sigil = defense - Math.floor((defenseRating - sigilRating) / ratingPerDefense + eps) * critPerDefense;

		const resilienceRating = finalStats?.stats[Stat.StatResilience] || 0;
		const resilience = resilienceRating / Mechanics.RESILIENCE_RATING_PER_CRIT_REDUCTION_CHANCE;

		let talents = 0;
		if (this.getClass() == Class.ClassDruid) {
			talents = 2 * ((this as unknown as Player<Spec.SpecFeralTankDruid>).getTalents().survivalOfTheFittest || 0);
		}

		const totalReduction = defense + resilience + talents;

		// Smallest whole-point defense skill that closes the gap, then the rating that reaches it.
		const skillNeeded = Math.max(0, Math.ceil((bossCrit - resilience - talents) / critPerDefense - eps));
		const defenseRatingNeeded = Math.max(0, Math.ceil(skillNeeded * ratingPerDefense - defenseRating - eps));
		const resilienceRatingNeeded = Math.max(0, Math.ceil((bossCrit - defense - talents) * Mechanics.RESILIENCE_RATING_PER_CRIT_REDUCTION_CHANCE - resilienceRating - eps));
		const defenseRatingSpare = Math.max(0, Math.floor(defenseRating - sigilRating - Math.max(0, skillNeeded * ratingPerDefense - sigilRating) + eps));
		const resilienceRatingSpare = Math.max(0, Math.floor(resilienceRating - Math.max(0, (bossCrit - defense - talents) * Mechanics.RESILIENCE_RATING_PER_CRIT_REDUCTION_CHANCE) + eps));

		return {
			bossCrit,
			defenseSkill,
			defense,
			resilience,
			talents,
			hasUnfalteringKnight,
			sigil,
			totalReduction,
			defenseRatingNeeded,
			resilienceRatingNeeded,
			defenseRatingSpare,
			resilienceRatingSpare,
			// rounded so 140 skill vs 5.6% reads as exactly 0 instead of a float hair under
			critImmunityDelta: Math.round((totalReduction - bossCrit) * 1e6) / 1e6,
		};
	}

	getMeleeCritCapInfo(): MeleeCritCapInfo {
		const meleeCrit = (this.currentStats.finalStats?.stats[Stat.StatMeleeCrit] || 0.0) / Mechanics.MELEE_CRIT_RATING_PER_CRIT_CHANCE;
		const meleeHit = (this.currentStats.finalStats?.stats[Stat.StatMeleeHit] || 0.0) / Mechanics.MELEE_HIT_RATING_PER_HIT_CHANCE;
		const expertise = (this.currentStats.finalStats?.stats[Stat.StatExpertise] || 0.0) / Mechanics.EXPERTISE_PER_QUARTER_PERCENT_REDUCTION / 4;
		//const agility = (this.currentStats.finalStats?.stats[Stat.StatAgility] || 0.0) / this.getClass();
		const suppression = 4.8;
		const glancing = 24.0;

		const hasOffhandWeapon = this.getGear().getEquippedItem(ItemSlot.ItemSlotOffHand)?.item.weaponSpeed !== undefined;
		// Due to warrior HS bug, hit cap for crit cap calculation should be 8% instead of 27%
		const meleeHitCap = hasOffhandWeapon && this.spec != Spec.SpecWarrior ? 27.0 : 8.0;
		const dodgeCap = 6.5
		const parryCap = this.getInFrontOfTarget() ? 14.0 : 0
		const expertiseCap = dodgeCap + parryCap

		const remainingMeleeHitCap = Math.max(meleeHitCap - meleeHit, 0.0);
		const remainingDodgeCap = Math.max(dodgeCap - expertise, 0.0)
		const remainingParryCap = Math.max(parryCap - expertise, 0.0)
		const remainingExpertiseCap = remainingDodgeCap + remainingParryCap

		let specSpecificOffset = 0.0;

		if(this.spec === Spec.SpecEnhancementShaman) {
			// Elemental Devastation uptime is near 100%
			const ranks = (this as Player<Spec.SpecEnhancementShaman>).getTalents().elementalDevastation;
			specSpecificOffset = 3.0 * ranks;
		}

		let debuffCrit = 0.0;

		const debuffs = this.sim.raid.getDebuffs();
		if (debuffs.totemOfWrath || debuffs.heartOfTheCrusader || debuffs.masterPoisoner) {
			debuffCrit = 3.0;
		}

		const baseCritCap = 100.0 - glancing + suppression - remainingMeleeHitCap - remainingExpertiseCap - specSpecificOffset;
		const playerCritCapDelta = meleeCrit - baseCritCap + debuffCrit;

		return {
			meleeCrit,
			meleeHit,
			expertise,
			suppression,
			glancing,
			debuffCrit,
			hasOffhandWeapon,
			meleeHitCap,
			expertiseCap,
			remainingMeleeHitCap,
			remainingExpertiseCap,
			baseCritCap,
			specSpecificOffset,
			playerCritCapDelta
		};
	}

	getMeleeCritCap() {
		return this.getMeleeCritCapInfo().playerCritCapDelta
	}

	setAplRotation(eventID: EventID, newRotation: APLRotation) {
		if (APLRotation.equals(newRotation, this.aplRotation))
			return;

		this.aplRotation = APLRotation.clone(newRotation);
		this.rotationChangeEmitter.emit(eventID);
	}

	getSimpleRotation(): SpecRotation<SpecType> {
		const jsonStr = this.aplRotation.simple?.specRotationJson || '';
		if (!jsonStr) {
			return this.specTypeFunctions.rotationCreate();
		}

		try {
			const json = JSON.parse(jsonStr);
			return this.specTypeFunctions.rotationFromJson(json);
		} catch (e) {
			console.warn(`Error parsing rotation spec options: ${e}\n\nSpec options: '${jsonStr}'`);
			return this.specTypeFunctions.rotationCreate();
		}
	}

	setSimpleRotation(eventID: EventID, newRotation: SpecRotation<SpecType>) {
		if (this.specTypeFunctions.rotationEquals(newRotation, this.getSimpleRotation()))
			return;

		if (!this.aplRotation.simple) {
			this.aplRotation.simple = SimpleRotation.create();
		}
		this.aplRotation.simple.specRotationJson = JSON.stringify(this.specTypeFunctions.rotationToJson(newRotation));

		this.rotationChangeEmitter.emit(eventID);
	}

	getSimpleCooldowns(): Cooldowns {
		// Make a defensive copy
		return Cooldowns.clone(this.aplRotation.simple?.cooldowns || Cooldowns.create());
	}

	setSimpleCooldowns(eventID: EventID, newCooldowns: Cooldowns) {
		if (Cooldowns.equals(this.getSimpleCooldowns(), newCooldowns))
			return;

		if (!this.aplRotation.simple) {
			this.aplRotation.simple = SimpleRotation.create();
		}
		this.aplRotation.simple.cooldowns = newCooldowns;
		this.rotationChangeEmitter.emit(eventID);
	}

	getRotationType(): APLRotationType {
		if (this.aplRotation.type == APLRotationType.TypeUnknown) {
			return APLRotationType.TypeAPL;
		} else {
			return this.aplRotation.type;
		}
	}

	hasSimpleRotationGenerator(): boolean {
		return this.simpleRotationGenerator != null;
	}

	getResolvedAplRotation(): APLRotation {
		const type = this.getRotationType();
		if (type == APLRotationType.TypeAuto && this.autoRotationGenerator) {
			// Clone to avoid modifying preset rotations, which are often returned directly.
			const rot = APLRotation.clone(this.autoRotationGenerator(this));
			rot.type = APLRotationType.TypeAuto;
			return rot;
		} else if (type == APLRotationType.TypeSimple && this.simpleRotationGenerator) {
			// Clone to avoid modifying preset rotations, which are often returned directly.
			const simpleRot = this.getSimpleRotation();
			const rot = APLRotation.clone(this.simpleRotationGenerator(this, simpleRot, this.getSimpleCooldowns()));
			rot.simple = this.aplRotation.simple;
			rot.type = APLRotationType.TypeSimple;
			return rot;
		} else {
			return this.aplRotation;
		}
	}

	getTalents(): SpecTalents<SpecType> {
		if (this.talents == null) {
			this.talents = playerTalentStringToProto(this.spec, this.talentsString) as SpecTalents<SpecType>;
		}
		return this.talents!;
	}

	getTalentsString(): string {
		return this.talentsString;
	}

	setTalentsString(eventID: EventID, newTalentsString: string) {
		if (newTalentsString == this.talentsString)
			return;

		this.talentsString = newTalentsString;
		this.talents = null;
		this.talentsChangeEmitter.emit(eventID);
	}

	getTalentTree(): number {
		return getTalentTree(this.getTalentsString());
	}

	getTalentTreePoints(): Array<number> {
		return getTalentTreePoints(this.getTalentsString())
	}

	getTalentTreeIcon(): string {
		return getTalentTreeIcon(this.spec, this.getTalentsString());
	}

	getGlyphs(): Glyphs {
		// Make a defensive copy
		return Glyphs.clone(this.glyphs);
	}

	setGlyphs(eventID: EventID, newGlyphs: Glyphs) {
		if (Glyphs.equals(this.glyphs, newGlyphs))
			return;

		// Make a defensive copy
		this.glyphs = Glyphs.clone(newGlyphs);
		this.glyphsChangeEmitter.emit(eventID);
	}

	getMajorGlyphs(): Array<number> {
		return [
			this.glyphs.major1,
			this.glyphs.major2,
			this.glyphs.major3,
		].filter(glyph => glyph != 0);
	}

	getMinorGlyphs(): Array<number> {
		return [
			this.glyphs.minor1,
			this.glyphs.minor2,
			this.glyphs.minor3,
		].filter(glyph => glyph != 0);
	}

	getAllGlyphs(): Array<number> {
		return this.getMajorGlyphs().concat(this.getMinorGlyphs());
	}

	getSpecOptions(): SpecOptions<SpecType> {
		return this.specTypeFunctions.optionsCopy(this.specOptions);
	}

	setSpecOptions(eventID: EventID, newSpecOptions: SpecOptions<SpecType>) {
		if (this.specTypeFunctions.optionsEquals(newSpecOptions, this.specOptions))
			return;

		this.specOptions = this.specTypeFunctions.optionsCopy(newSpecOptions);
		this.specOptionsChangeEmitter.emit(eventID);
	}

	getDisableAutoAttacks(): boolean {
		return this.disableAutoAttacks;
	}

	setDisableAutoAttacks(eventID: EventID, newDisableAutoAttacks: boolean) {
		if (newDisableAutoAttacks == this.disableAutoAttacks)
			return;

		this.disableAutoAttacks = newDisableAutoAttacks;
		this.miscOptionsChangeEmitter.emit(eventID);
	}

	getReactionTime(): number {
		return this.reactionTime;
	}

	setReactionTime(eventID: EventID, newReactionTime: number) {
		if (newReactionTime == this.reactionTime)
			return;

		this.reactionTime = newReactionTime;
		this.miscOptionsChangeEmitter.emit(eventID);
	}

	getInputDelayMinMs(): number {
		return this.inputDelayMinMs;
	}

	setInputDelayMinMs(eventID: EventID, newInputDelayMinMs: number) {
		if (newInputDelayMinMs == this.inputDelayMinMs)
			return;

		this.inputDelayMinMs = newInputDelayMinMs;
		this.miscOptionsChangeEmitter.emit(eventID);
	}

	getInputDelayMaxMs(): number {
		return this.inputDelayMaxMs;
	}

	setInputDelayMaxMs(eventID: EventID, newInputDelayMaxMs: number) {
		if (newInputDelayMaxMs == this.inputDelayMaxMs)
			return;

		this.inputDelayMaxMs = newInputDelayMaxMs;
		this.miscOptionsChangeEmitter.emit(eventID);
	}

	getChannelClipDelay(): number {
		return this.channelClipDelay;
	}

	setChannelClipDelay(eventID: EventID, newChannelClipDelay: number) {
		if (newChannelClipDelay == this.channelClipDelay)
			return;

		this.channelClipDelay = newChannelClipDelay;
		this.miscOptionsChangeEmitter.emit(eventID);
	}

	getInFrontOfTarget(): boolean {
		return this.inFrontOfTarget;
	}

	setInFrontOfTarget(eventID: EventID, newInFrontOfTarget: boolean) {
		if (newInFrontOfTarget == this.inFrontOfTarget)
			return;

		this.inFrontOfTarget = newInFrontOfTarget;
		this.inFrontOfTargetChangeEmitter.emit(eventID);
	}

	getDistanceFromTarget(): number {
		return this.distanceFromTarget;
	}

	setDistanceFromTarget(eventID: EventID, newDistanceFromTarget: number) {
		if (newDistanceFromTarget == this.distanceFromTarget)
			return;

		this.distanceFromTarget = newDistanceFromTarget;
		this.distanceFromTargetChangeEmitter.emit(eventID);
	}

	getNibelungAverageCasts(): number {
		return this.nibelungAverageCasts;
	}

	setNibelungAverageCastsSet(eventID: EventID, newnibelungAverageCastsSet: boolean) {
		if (newnibelungAverageCastsSet == this.nibelungAverageCastsSet)
			return;

		this.nibelungAverageCastsSet = newnibelungAverageCastsSet;
	}

	setNibelungAverageCasts(eventID: EventID, newnibelungAverageCasts: number) {
		if (newnibelungAverageCasts == this.nibelungAverageCasts)
			return;

		this.nibelungAverageCasts = Math.min(newnibelungAverageCasts, 16);
		this.miscOptionsChangeEmitter.emit(eventID);
	}

	setDefaultHealingParams(hm: HealingModel) {
		var boss = this.sim.encounter.primaryTarget;
		var dualWield = boss.dualWield;
		if (hm.cadenceSeconds == 0) {
			hm.cadenceSeconds = 1.5 * boss.swingSpeed;
			if (dualWield) {
				hm.cadenceSeconds /= 2;
			}
		}
		if (hm.hps == 0) {
			hm.hps = 0.175 * boss.minBaseDamage / boss.swingSpeed;
			if (dualWield) {
				hm.hps *= 1.5;
			}
		}
	}

	enableHealing() {
		this.healingEnabled = true;
		var hm = this.getHealingModel();
		if (hm.cadenceSeconds == 0 || hm.hps == 0) {
			this.setDefaultHealingParams(hm)
			this.setHealingModel(0, hm)
		}
	}

	getHealingModel(): HealingModel {
		// Make a defensive copy
		return HealingModel.clone(this.healingModel);
	}

	setHealingModel(eventID: EventID, newHealingModel: HealingModel) {
		if (HealingModel.equals(this.healingModel, newHealingModel))
			return;

		// Make a defensive copy
		this.healingModel = HealingModel.clone(newHealingModel);
		// If we have enabled healing model and try to set 0s cadence or 0 incoming HPS, then set intelligent defaults instead based on boss parameters.
		if (this.healingEnabled) {
			this.setDefaultHealingParams(this.healingModel)
		}
		this.healingModelChangeEmitter.emit(eventID);
	}

	computeStatsEP(stats?: Stats): number {
		if (stats == undefined) {
			return 0;
		}
		return stats.computeEP(this.epWeights);
	}

	computeGemEP(gem: Gem): number {
		if (this.gemEPCache.has(gem.id)) {
			return this.gemEPCache.get(gem.id)!;
		}

		const epFromStats = this.computeStatsEP(new Stats(gem.stats));
		const epFromEffect = getMetaGemEffectEP(this.spec, gem, Stats.fromProto(this.currentStats.finalStats));
		let bonusEP = 0;
		// unique items are slightly worse than non-unique because you can have only one.
		if (gem.unique) {
			bonusEP -= 0.01;
		}

		let ep = epFromStats + epFromEffect + bonusEP;
		this.gemEPCache.set(gem.id, ep);
		return ep;
	}

	computeEnchantEP(enchant: Enchant): number {
		if (this.enchantEPCache.has(enchant.effectId)) {
			return this.enchantEPCache.get(enchant.effectId)!;
		}

		let ep = this.computeStatsEP(new Stats(enchant.stats));
		this.enchantEPCache.set(enchant.effectId, ep);
		return ep
	}

	computeItemEP(item: Item, slot: ItemSlot): number {
		if (item == null)
			return 0;

		let cached = this.itemEPCache[slot].get(item.id);
		if (cached !== undefined)
			return cached;

		let itemStats = new Stats(item.stats);
		if (item.weaponSpeed > 0) {
			const weaponDps = getWeaponDPS(item);
			if (slot == ItemSlot.ItemSlotMainHand) {
				itemStats = itemStats.withPseudoStat(PseudoStat.PseudoStatMainHandDps, weaponDps);
			} else if (slot == ItemSlot.ItemSlotOffHand) {
				itemStats = itemStats.withPseudoStat(PseudoStat.PseudoStatOffHandDps, weaponDps);
			} else if (slot == ItemSlot.ItemSlotRanged) {
				itemStats = itemStats.withPseudoStat(PseudoStat.PseudoStatRangedDps, weaponDps);
			}
		}

		let ep = itemStats.computeEP(this.epWeights);

		// unique items are slightly worse than non-unique because you can have only one.
		if (item.unique) {
			ep -= 0.01;
		}

		// Compare whether its better to match sockets + get socket bonus, or just use best gems.
		const bestGemEPNotMatchingSockets = sum(item.gemSockets.map(socketColor => {
			const gems = this.sim.db.getGems(socketColor).filter(gem => isUnrestrictedGem(gem, this.sim.getPhase()));
			if (gems.length > 0) {
				return Math.max(...gems.map(gem => this.computeGemEP(gem)));
			} else {
				return 0;
			}
		}));

		const bestGemEPMatchingSockets = sum(item.gemSockets.map(socketColor => {
			const gems = this.sim.db.getGems(socketColor).filter(gem => isUnrestrictedGem(gem, this.sim.getPhase()) && gemMatchesSocket(gem, socketColor));
			if (gems.length > 0) {
				return Math.max(...gems.map(gem => this.computeGemEP(gem)));
			} else {
				return 0;
			}
		})) + this.computeStatsEP(new Stats(item.socketBonus));

		ep += Math.max(bestGemEPMatchingSockets, bestGemEPNotMatchingSockets);

		this.itemEPCache[slot].set(item.id, ep);
		return ep;
	}

	setWowheadData(equippedItem: EquippedItem, elem: HTMLElement) {
		const parts = [];

		const lang = getLanguageCode();
		const langPrefix = lang ? lang + '.' : '';
		parts.push(`domain=${langPrefix}wotlk`);

		const isBlacksmithing = this.hasProfession(Profession.Blacksmithing);
		if (equippedItem.gems.length > 0) {
			parts.push('gems=' + equippedItem.curGems(isBlacksmithing).map(gem => gem ? gem.id : 0).join(':'));
		}
		if (equippedItem.enchant != null) {
			parts.push('ench=' + equippedItem.enchant.effectId);
		}
		parts.push('pcs=' + this.gear.asArray().filter(ei => ei != null).map(ei => ei!.item.id).join(':'));

		if (equippedItem.hasExtraSocket(isBlacksmithing)) {
			parts.push('sock');
		}

		elem.dataset.wowhead = parts.join('&');
		elem.dataset.whtticon = 'false';
	}

	static ARMOR_SLOTS: Array<ItemSlot> = [
		ItemSlot.ItemSlotHead,
		ItemSlot.ItemSlotShoulder,
		ItemSlot.ItemSlotChest,
		ItemSlot.ItemSlotWrist,
		ItemSlot.ItemSlotHands,
		ItemSlot.ItemSlotLegs,
		ItemSlot.ItemSlotWaist,
		ItemSlot.ItemSlotFeet,
	];

	static WEAPON_SLOTS: Array<ItemSlot> = [
		ItemSlot.ItemSlotMainHand,
		ItemSlot.ItemSlotOffHand,
	];

	static readonly DIFFICULTY_SRCS: Partial<Record<SourceFilterOption, DungeonDifficulty>> = {
		[SourceFilterOption.SourceDungeon]: DungeonDifficulty.DifficultyNormal,
		[SourceFilterOption.SourceDungeonH]: DungeonDifficulty.DifficultyHeroic,
		[SourceFilterOption.SourceRaid10]: DungeonDifficulty.DifficultyRaid10,
		[SourceFilterOption.SourceRaid10H]: DungeonDifficulty.DifficultyRaid10H,
		[SourceFilterOption.SourceRaid25]: DungeonDifficulty.DifficultyRaid25,
		[SourceFilterOption.SourceRaid25H]: DungeonDifficulty.DifficultyRaid25H,
	};

	static readonly HEROIC_TO_NORMAL: Partial<Record<DungeonDifficulty, DungeonDifficulty>> = {
		[DungeonDifficulty.DifficultyHeroic]: DungeonDifficulty.DifficultyNormal,
		[DungeonDifficulty.DifficultyRaid10H]: DungeonDifficulty.DifficultyRaid10,
		[DungeonDifficulty.DifficultyRaid25H]: DungeonDifficulty.DifficultyRaid25,
	};

	static readonly RAID_IDS: Partial<Record<RaidFilterOption, number>> = {
		[RaidFilterOption.RaidNaxxramas]: 3456,
		[RaidFilterOption.RaidEyeOfEternity]: 4500,
		[RaidFilterOption.RaidObsidianSanctum]: 4493,
		[RaidFilterOption.RaidVaultOfArchavon]: 4603,
		[RaidFilterOption.RaidUlduar]: 4273,
		[RaidFilterOption.RaidTrialOfTheCrusader]: 4722,
		[RaidFilterOption.RaidOnyxiasLair]: 2159,
		[RaidFilterOption.RaidIcecrownCitadel]: 4812,
		[RaidFilterOption.RaidRubySanctum]: 4987,
	};

	filterItemData<T>(itemData: Array<T>, getItemFunc: (val: T) => Item, slot: ItemSlot): Array<T> {
		const filters = this.sim.getFilters();

		const filterItems = (itemData: Array<T>, filterFunc: (item: Item) => boolean) => {
			return itemData.filter(itemElem => filterFunc(getItemFunc(itemElem)));
		};

		// When the user hasn't explicitly overridden the faction filter, default to the
		// player's own faction so opposite-faction items (e.g. ToC/ToGC reskins) are hidden.
		let factionRestriction = filters.factionRestriction;
		if (factionRestriction == UIItem_FactionRestriction.UNSPECIFIED) {
			if (this.getFaction() == Faction.Alliance) {
				factionRestriction = UIItem_FactionRestriction.ALLIANCE_ONLY;
			} else if (this.getFaction() == Faction.Horde) {
				factionRestriction = UIItem_FactionRestriction.HORDE_ONLY;
			}
		}
		if (factionRestriction != UIItem_FactionRestriction.UNSPECIFIED && factionRestriction != UIItem_FactionRestriction.BOTH) {
			itemData = filterItems(itemData, item => item.factionRestriction == factionRestriction || item.factionRestriction == UIItem_FactionRestriction.UNSPECIFIED);
		}

		if (!filters.sources.includes(SourceFilterOption.SourceCrafting)) {
			itemData = filterItems(itemData, item => !item.sources.some(itemSrc => itemSrc.source.oneofKind == 'crafted'));
		}
		if (!filters.sources.includes(SourceFilterOption.SourceQuest)) {
			itemData = filterItems(itemData, item => !item.sources.some(itemSrc => itemSrc.source.oneofKind == 'quest'));
		}

		for (const [srcOptionStr, difficulty] of Object.entries(Player.DIFFICULTY_SRCS)) {
			const srcOption = parseInt(srcOptionStr) as SourceFilterOption;
			if (!filters.sources.includes(srcOption)) {
				itemData = filterItems(itemData, item =>
					!item.sources.some(itemSrc =>
						itemSrc.source.oneofKind == 'drop' && itemSrc.source.drop.difficulty == difficulty));

				if (difficulty == DungeonDifficulty.DifficultyRaid10H || difficulty == DungeonDifficulty.DifficultyRaid25H) {
					const normalDifficulty = Player.HEROIC_TO_NORMAL[difficulty];
					itemData = filterItems(itemData, item =>
						!item.sources.some(itemSrc =>
							itemSrc.source.oneofKind == 'drop' && itemSrc.source.drop.difficulty == normalDifficulty && itemSrc.source.drop.category == AL_CATEGORY_HARD_MODE));
				}
			}
		}

		if (!filters.raids.includes(RaidFilterOption.RaidVanilla)) {
			itemData = filterItems(itemData, item => item.expansion != Expansion.ExpansionVanilla);
		}
		if (!filters.raids.includes(RaidFilterOption.RaidTbc)) {
			itemData = filterItems(itemData, item => item.expansion != Expansion.ExpansionTbc);
		}
		for (const [raidOptionStr, zoneId] of Object.entries(Player.RAID_IDS)) {
			const raidOption = parseInt(raidOptionStr) as RaidFilterOption;
			if (!filters.raids.includes(raidOption)) {
				itemData = filterItems(itemData, item =>
					!item.sources.some(itemSrc =>
						itemSrc.source.oneofKind == 'drop' && itemSrc.source.drop.zoneId == zoneId));
			}
		}

		if (filters.stats.length > 0) {
			itemData = filterItems(itemData, item => filters.stats.every(stat =>
				item.stats[stat] > 0 || (stat == Stat.StatAttackPower && item.stats[Stat.StatRangedAttackPower] > 0)));
		}

		if (Player.ARMOR_SLOTS.includes(slot)) {
			itemData = filterItems(itemData, item => {
				if (!filters.armorTypes.includes(item.armorType)) {
					return false;
				}

				return true;
			});
		} else if (Player.WEAPON_SLOTS.includes(slot)) {
			itemData = filterItems(itemData, item => {
				if (!filters.weaponTypes.includes(item.weaponType)) {
					return false;
				}
				if (!filters.oneHandedWeapons && item.handType != HandType.HandTypeTwoHand) {
					return false;
				}
				if (!filters.twoHandedWeapons && item.handType == HandType.HandTypeTwoHand) {
					return false;
				}

				const minSpeed = slot == ItemSlot.ItemSlotMainHand ? filters.minMhWeaponSpeed : filters.minOhWeaponSpeed;
				const maxSpeed = slot == ItemSlot.ItemSlotMainHand ? filters.maxMhWeaponSpeed : filters.maxOhWeaponSpeed;
				if (minSpeed > 0 && item.weaponSpeed < minSpeed) {
					return false;
				}
				if (maxSpeed > 0 && item.weaponSpeed > maxSpeed) {
					return false;
				}

				return true;
			});
		} else if (slot == ItemSlot.ItemSlotRanged) {
			itemData = filterItems(itemData, item => {
				if (!filters.rangedWeaponTypes.includes(item.rangedWeaponType)) {
					return false;
				}

				const minSpeed = filters.minRangedWeaponSpeed;
				const maxSpeed = filters.maxRangedWeaponSpeed;
				if (minSpeed > 0 && item.weaponSpeed < minSpeed) {
					return false;
				}
				if (maxSpeed > 0 && item.weaponSpeed > maxSpeed) {
					return false;
				}

				return true;
			});
		}
		return itemData;
	}

	filterEnchantData<T>(enchantData: Array<T>, getEnchantFunc: (val: T) => Enchant, slot: ItemSlot, currentEquippedItem: EquippedItem | null): Array<T> {
		if (!currentEquippedItem) {
			return enchantData;
		}

		//const filters = this.sim.getFilters();

		return enchantData.filter(enchantElem => {
			const enchant = getEnchantFunc(enchantElem);

			if (!enchantAppliesToItem(enchant, currentEquippedItem.item)) {
				return false;
			}

			return true;
		});
	}

	filterGemData<T>(gemData: Array<T>, getGemFunc: (val: T) => Gem, slot: ItemSlot, socketColor: GemColor): Array<T> {
		const filters = this.sim.getFilters();

		const isJewelcrafting = this.hasProfession(Profession.Jewelcrafting);
		return gemData.filter(gemElem => {
			const gem = getGemFunc(gemElem);
			if (!isJewelcrafting && gem.requiredProfession == Profession.Jewelcrafting) {
				return false;
			}

			if (filters.matchingGemsOnly && !gemMatchesSocket(gem, socketColor)) {
				return false;
			}

			return true;
		});
	}

	makeUnitReference(): UnitReference {
		if (this.party == null) {
			return emptyUnitReference();
		} else {
			return newUnitReference(this.getRaidIndex());
		}
	}

	private toDatabase(): SimDatabase {
		const dbGear = this.getGear().toDatabase()
		const dbItemSwapGear = this.getItemSwapGear().toDatabase();
		const dbItemSwapGear2 = this.getItemSwapGear2().toDatabase();
		const dbRelicSwapGear = this.getRelicSwapGear().toDatabase();
		const weaveGem = this.metaGemWeave.enabled ? this.sim.db.lookupGem(this.metaGemWeave.gemId) : null;
		const dbMetaGemWeave = SimDatabase.create({
			gems: weaveGem ? [SimGem.fromJson(Gem.toJson(weaveGem), { ignoreUnknownFields: true })] : [],
		});
		return Database.mergeSimDatabases(
			Database.mergeSimDatabases(
				Database.mergeSimDatabases(Database.mergeSimDatabases(dbGear, dbItemSwapGear), dbItemSwapGear2),
				dbRelicSwapGear),
			dbMetaGemWeave);
	}

	toProto(forExport?: boolean, forSimming?: boolean, exportCategories?: Array<SimSettingCategories>): PlayerProto {
		const exportCategory = (cat: SimSettingCategories) =>
				!exportCategories
				|| exportCategories.length == 0
				|| exportCategories.includes(cat);

		const gear = this.getGear();
		const aplRotation = forSimming ? this.getResolvedAplRotation() : this.aplRotation;

		let player = PlayerProto.create({
			class: this.getClass(),
			database: forExport ? undefined : this.toDatabase(),
		});
		if (exportCategory(SimSettingCategories.Gear)) {
			PlayerProto.mergePartial(player, {
				equipment: gear.asSpec(),
				bonusStats: this.getBonusStats().toProto(),
				enableItemSwap: this.getEnableItemSwap(),
				itemSwap: (() => {
					const swap = this.getItemSwapGear().toProto();
					const swap2 = this.getItemSwapGear2().toProto();
					swap.mhItem2 = swap2.mhItem;
					swap.ohItem2 = swap2.ohItem;
					swap.rangedItem2 = swap2.rangedItem;
					return swap;
				})(),
				enableRelicSwap: this.getEnableRelicSwap(),
				relicSwap: this.getRelicSwapGear().toProto(),
				metaGemWeave: this.getMetaGemWeave(),
			});
		}
		if (exportCategory(SimSettingCategories.Talents)) {
			PlayerProto.mergePartial(player, {
				talentsString: this.getTalentsString(),
				glyphs: this.getGlyphs(),
			});
		}
		if (exportCategory(SimSettingCategories.Rotation)) {
			PlayerProto.mergePartial(player, {
				cooldowns: Cooldowns.create({ hpPercentForDefensives: this.getSimpleCooldowns().hpPercentForDefensives }),
				rotation: aplRotation,
			});
		}
		if (exportCategory(SimSettingCategories.Consumes)) {
			PlayerProto.mergePartial(player, {
				consumes: this.getConsumes(),
			});
		}
		if (exportCategory(SimSettingCategories.Miscellaneous)) {
			PlayerProto.mergePartial(player, {
				name: this.getName(),
				race: this.getRace(),
				profession1: this.getProfession1(),
				profession2: this.getProfession2(),
				reactionTimeMs: this.getReactionTime(),
				swapReactionTimeMs: this.getSwapReactionTime(),
				channelClipDelayMs: this.getChannelClipDelay(),
				inputDelayMinMs: this.getInputDelayMinMs(),
				inputDelayMaxMs: this.getInputDelayMaxMs(),
				inFrontOfTarget: this.getInFrontOfTarget(),
				distanceFromTarget: this.getDistanceFromTarget(),
				healingModel: this.getHealingModel(),
				nibelungAverageCasts: this.getNibelungAverageCasts(),
				nibelungAverageCastsSet: this.nibelungAverageCastsSet,
				disableAutoAttacks: this.getDisableAutoAttacks(),
			});
			player = withSpecProto(this.spec, player, this.getSpecOptions());
		}
		if (exportCategory(SimSettingCategories.External)) {
			PlayerProto.mergePartial(player, {
				buffs: this.getBuffs(),
			});
		}
		return player;
	}

	fromProto(eventID: EventID, proto: PlayerProto, includeCategories?: Array<SimSettingCategories>) {
		const loadCategory = (cat: SimSettingCategories) =>
				!includeCategories
				|| includeCategories.length == 0
				|| includeCategories.includes(cat);

		// For backwards compatibility with legacy rotations (removed on 2024/01/15).
		if (proto.rotation?.type == APLRotationType.TypeLegacy) {
			proto.rotation.type = APLRotationType.TypeAuto;
		}

		TypedEvent.freezeAllAndDo(() => {
			if (loadCategory(SimSettingCategories.Gear)) {
				this.setGear(eventID, proto.equipment ? this.sim.db.lookupEquipmentSpec(proto.equipment) : new Gear({}));
				this.setEnableItemSwap(eventID, proto.enableItemSwap);
				this.setItemSwapGear(eventID, proto.itemSwap ? this.sim.db.lookupItemSwap(proto.itemSwap) : new ItemSwapGear({}));
				this.setItemSwapGear2(eventID, proto.itemSwap ? this.sim.db.lookupItemSwap2(proto.itemSwap) : new ItemSwapGear({}));
				this.setEnableRelicSwap(eventID, proto.enableRelicSwap);
				this.setRelicSwapGear(eventID, proto.relicSwap ? this.sim.db.lookupRelicSwap(proto.relicSwap) : new RelicSwapGear({}));
				this.setMetaGemWeave(eventID, proto.metaGemWeave || MetaGemWeave.create());
				this.setBonusStats(eventID, Stats.fromProto(proto.bonusStats || UnitStats.create()));
				//this.setBulkEquipmentSpec(eventID, BulkEquipmentSpec.create()); // Do not persist the bulk equipment settings.
			}
			if (loadCategory(SimSettingCategories.Talents)) {
				this.setTalentsString(eventID, proto.talentsString);
				this.setGlyphs(eventID, proto.glyphs || Glyphs.create());
			}
			if (loadCategory(SimSettingCategories.Rotation)) {
				if (proto.rotation?.type == APLRotationType.TypeUnknown || proto.rotation?.type == APLRotationType.TypeLegacy) {
					if (!proto.rotation) {
						proto.rotation = APLRotation.create();
					}
					proto.rotation.type = APLRotationType.TypeAuto;
				}
				this.setAplRotation(eventID, proto.rotation || APLRotation.create())
			}
			if (loadCategory(SimSettingCategories.Consumes)) {
				this.setConsumes(eventID, proto.consumes || Consumes.create());
			}
			if (loadCategory(SimSettingCategories.Miscellaneous)) {
				this.setSpecOptions(eventID, this.specTypeFunctions.optionsFromPlayer(proto));
				this.setName(eventID, proto.name);
				this.setRace(eventID, proto.race);
				this.setProfession1(eventID, proto.profession1);
				this.setProfession2(eventID, proto.profession2);
				this.setReactionTime(eventID, proto.reactionTimeMs);
				this.setSwapReactionTime(eventID, proto.swapReactionTimeMs);
				this.setChannelClipDelay(eventID, proto.channelClipDelayMs);
				this.setInputDelayMinMs(eventID, proto.inputDelayMinMs);
				this.setInputDelayMaxMs(eventID, proto.inputDelayMaxMs);
				this.setInFrontOfTarget(eventID, proto.inFrontOfTarget);
				this.setDistanceFromTarget(eventID, proto.distanceFromTarget);
				this.setNibelungAverageCastsSet(eventID, proto.nibelungAverageCastsSet);
				if (this.nibelungAverageCastsSet) {
					this.setNibelungAverageCasts(eventID, proto.nibelungAverageCasts);
				}
				this.setHealingModel(eventID, proto.healingModel || HealingModel.create());
				this.setDisableAutoAttacks(eventID, proto.disableAutoAttacks || false); 
			}
			if (loadCategory(SimSettingCategories.External)) {
				this.setBuffs(eventID, proto.buffs || IndividualBuffs.create());
			}
		});
	}

	clone(eventID: EventID): Player<SpecType> {
		const newPlayer = new Player<SpecType>(this.spec, this.sim);
		newPlayer.fromProto(eventID, this.toProto());
		return newPlayer;
	}

	applySharedDefaults(eventID: EventID) {
		TypedEvent.freezeAllAndDo(() => {
			this.setEnableItemSwap(eventID, false);
			this.setItemSwapGear(eventID, new ItemSwapGear({}));
			this.setItemSwapGear2(eventID, new ItemSwapGear({}));
			this.setEnableRelicSwap(eventID, false);
			this.setRelicSwapGear(eventID, new RelicSwapGear({}));
			this.setMetaGemWeave(eventID, MetaGemWeave.create());
			this.setReactionTime(eventID, 200);
			this.setSwapReactionTime(eventID, 200);
			this.setInFrontOfTarget(eventID, isTankSpec(this.spec));
			this.setDisableAutoAttacks(eventID, false);
			this.setHealingModel(eventID, HealingModel.create({
				burstWindow: isTankSpec(this.spec) ? 6 : 0,
			}));
			this.setSimpleCooldowns(eventID, Cooldowns.create({
				hpPercentForDefensives: isTankSpec(this.spec) ? 0.35 : 0,
			}));
			this.setBonusStats(eventID, new Stats());

			this.setAplRotation(eventID, APLRotation.create({
				type: APLRotationType.TypeAuto,
			}))
		});
	}
}
