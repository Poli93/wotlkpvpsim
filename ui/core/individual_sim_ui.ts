import { CharacterStats, StatMods } from './components/character_stats';
import { ContentBlock } from './components/content_block';
import { EmbeddedDetailedResults } from './components/detailed_results';
import { SimHistory } from './components/detailed_results/sim_history';
import { EncounterPickerConfig } from './components/encounter_picker';
import * as Exporters from './components/exporters';
import * as IconInputs from './components/icon_inputs';
import { IMPORT_EXPORT_ICONS } from './components/import_export_icons';
import * as Importers from './components/importers';
import { BulkTab } from './components/individual_sim_ui/bulk_tab';
import type { BatchGemOptimizer } from './components/suggest_gems_action';
import { GearTab } from './components/individual_sim_ui/gear_tab';
import { autoOpenSimTour } from './components/onboarding/sim_tour';
import { RotationTab } from './components/individual_sim_ui/rotation_tab';
import { SettingsTab } from './components/individual_sim_ui/settings_tab';
import { TalentsTab } from './components/individual_sim_ui/talents_tab';
import * as InputHelpers from './components/input_helpers';
import * as OtherInputs from './components/other_inputs';
import { addRaidSimAction, RaidSimResultsManager } from './components/raid_sim_action';
import { SavedDataConfig } from './components/saved_data_manager';
import { addStatWeightsAction } from './components/stat_weights_action';
import * as Mechanics from './constants/mechanics';
import * as Tooltips from './constants/tooltips';
import { simLaunchStatuses } from './launched_sims';
import { Player, PlayerConfig, registerSpecConfig as registerPlayerConfig } from './player';
import { PresetGear, PresetRotation } from './preset_utils';
import { StatWeightsResult } from './proto/api';
import {
	Consumes,
	Debuffs,
	Encounter as EncounterProto,
	EquipmentSpec,
	Faction,
	Glyphs,
	HandType,
	IndividualBuffs,
	ItemSlot,
	PartyBuffs,
	Profession,
	PseudoStat,
	Race,
	RaidBuffs,
	Spec,
	Stat,
} from './proto/common';
import { IndividualSimSettings, SavedTalents } from './proto/ui';
import { getMetaGemConditionDescription } from './proto_utils/gems';
import { SimResult } from './proto_utils/sim_result';
import { professionNames } from './proto_utils/names';
import { Stats } from './proto_utils/stats';
import {
	getTalentPoints,
	isHealingSpec,
	isTankSpec,
	SpecOptions,
	specToEligibleRaces,
	specToLocalStorageKey,
	specTypeFunctions,
} from './proto_utils/utils';
import { CURRENT_PHASE } from './constants/other';
import { defaultHealingEncounter, withCurrentPresetEvents } from './healing_encounter_presets';
import { SimSettingCategories } from './sim';
import { SimUI, SimWarning } from './sim_ui';
import { EventID, TypedEvent } from './typed_event';

const SAVED_GEAR_STORAGE_KEY = '__savedGear__';
const SAVED_ROTATION_STORAGE_KEY = '__savedRotation__';
const SAVED_SETTINGS_STORAGE_KEY = '__savedSettings__';
const SAVED_TALENTS_STORAGE_KEY = '__savedTalents__';

export type InputConfig<ModObject> =
	| InputHelpers.TypedBooleanPickerConfig<ModObject>
	| InputHelpers.TypedNumberPickerConfig<ModObject>
	| InputHelpers.TypedEnumPickerConfig<ModObject>;

export interface InputSection {
	tooltip?: string;
	inputs: Array<InputConfig<Player<any>>>;
}

export interface OtherDefaults {
	profession1?: Profession;
	profession2?: Profession;
	distanceFromTarget?: number;
	channelClipDelay?: number;
	nibelungAverageCasts?: number;
}

// Applies a spec's OtherDefaults (professions, distance, channel clip delay, Nibelung casts),
// with the fallbacks used for anything left unset. Shared by the individual sims and the raid
// sim so a player starts with the same settings in both.
export function applyOtherDefaults(eventID: EventID, player: Player<any>, other?: OtherDefaults) {
	const [profession1, profession2] = defaultProfessions(other);
	player.setProfession1(eventID, profession1);
	player.setProfession2(eventID, profession2);
	player.setDistanceFromTarget(eventID, other?.distanceFromTarget || 0);
	player.setChannelClipDelay(eventID, other?.channelClipDelay || 0);
	player.setNibelungAverageCasts(eventID, other?.nibelungAverageCasts || 11);
}

export function defaultProfessions(other?: OtherDefaults): [Profession, Profession] {
	return [other?.profession1 || Profession.Engineering, other?.profession2 || Profession.Jewelcrafting];
}

// A spec build (e.g. Combat Rogue): its talents, glyphs, spec options and consumables. The
// single source for both sims: the individual sim starts in its default build and offers all
// builds as presets, and the raid sim's "add player" picker has one button per build. Gear is not
// listed here: it comes from `presets.gear` for the build's talent tree and the sim's phase.
export interface PresetBuild<SpecType extends Spec> {
	spec: Spec;
	// Talents + glyphs. Either one set, or sets keyed by the first phase they apply from (the
	// latest at or before the sim's phase is used), for builds that change talents with gear.
	talents: SavedTalents | Record<number, SavedTalents>;
	specOptions: SpecOptions<SpecType>;
	consumes: Consumes;
	// The build the individual sim starts in. Defaults to the first build.
	isDefault?: boolean;

	defaultName: string;
	// Raid sim players get their race from the raid's faction, not the spec's best race.
	defaultFactionRaces: Record<Faction, Race>;
	// Gear presets from `presets.gear` this build should never start in (e.g. 2H sets for a
	// dual-wield build, or the alternative of two same-phase sets).
	excludeGear?: Array<PresetGear>;
	// Overrides on top of the spec's `defaults.other`.
	otherDefaults?: OtherDefaults;

	tooltip: string;
	iconUrl: string;
}

export function buildTalentsForPhase(build: PresetBuild<any>, phase: number): SavedTalents {
	if (SavedTalents.is(build.talents)) {
		return build.talents;
	}
	const byPhase = build.talents as Record<number, SavedTalents>;
	const phases = Object.keys(byPhase).map(Number).sort((a, b) => a - b);
	const applicable = phases.filter(p => p <= phase);
	return byPhase[applicable.length ? applicable[applicable.length - 1] : phases[0]];
}

export function getDefaultBuild<SpecType extends Spec>(config: IndividualSimUIConfig<SpecType>): PresetBuild<SpecType> {
	return config.builds.find(build => build.isDefault) || config.builds[0];
}

// Puts a player in a build: talents + glyphs for `phase`, spec options and consumables.
export function applyBuild(eventID: EventID, player: Player<any>, build: PresetBuild<any>, phase: number) {
	const talents = buildTalentsForPhase(build, phase);
	TypedEvent.freezeAllAndDo(() => {
		player.setTalentsString(eventID, talents.talentsString);
		player.setGlyphs(eventID, talents.glyphs || Glyphs.create());
		player.setSpecOptions(eventID, build.specOptions);
		player.setConsumes(eventID, build.consumes);
	});
}

// Whether a player is currently exactly in `build` (for `phase`).
export function isInBuild(player: Player<any>, build: PresetBuild<any>, phase: number): boolean {
	const talents = buildTalentsForPhase(build, phase);
	return player.getTalentsString() == talents.talentsString
		&& Glyphs.equals(player.getGlyphs(), talents.glyphs || Glyphs.create())
		&& specTypeFunctions[player.spec].optionsEquals(player.getSpecOptions(), build.specOptions)
		&& Consumes.equals(player.getConsumes(), build.consumes);
}

export interface IndividualSimUIConfig<SpecType extends Spec> extends PlayerConfig<SpecType> {
	// Additional css class to add to the root element.
	cssClass: string;
	// Used to generate schemed components. E.g. 'shaman', 'druid', 'raid'
	cssScheme: string;

	knownIssues?: Array<string>;
	warnings?: Array<(simUI: IndividualSimUI<SpecType>) => SimWarning>;

	epStats: Array<Stat>;
	epPseudoStats?: Array<PseudoStat>;
	epReferenceStat: Stat;
	displayStats: Array<Stat>;
	modifyDisplayStats?: (player: Player<SpecType>) => StatMods;

	// Talents, spec options and consumables come from the default build (see `builds`).
	defaults: {
		gear: EquipmentSpec;
		epWeights: Stats;

		raidBuffs: RaidBuffs;
		partyBuffs: PartyBuffs;
		individualBuffs: IndividualBuffs;

		debuffs: Debuffs;

		other?: OtherDefaults;
	};

	playerInputs?: InputSection;
	playerIconInputs: Array<IconInputs.IconInputConfig<Player<SpecType>, any>>;
	petConsumeInputs?: Array<IconInputs.IconInputConfig<Player<SpecType>, any>>;
	rotationInputs?: InputSection;
	rotationIconInputs?: Array<IconInputs.IconInputConfig<Player<any>, any>>;
	includeBuffDebuffInputs: Array<any>;
	excludeBuffDebuffInputs: Array<any>;
	otherInputs: InputSection;
	// Currently, many classes don't support item swapping, and only in certain slots.
	// So enable it only where it is supported.
	itemSwapSlots?: Array<ItemSlot>;
	itemSwapCustomInputs?: Array<IconInputs.IconInputConfig<Player<SpecType>, any>>;
	// Optional second swap set ("Swap2"). Set the slots where a spec cycles a slot through 3+
	// items (e.g. an off-hand alternating between its default and two proc enchants).
	itemSwap2Slots?: Array<ItemSlot>;

	// Relic (idol/libram/totem/sigil) swapping. Set the relic slot(s) where it's supported.
	relicSwapSlots?: Array<ItemSlot>;

	// For when extra sections are needed (e.g. Shaman totems)
	customSections?: Array<
		(parentElem: HTMLElement, simUI: IndividualSimUI<SpecType>) => ContentBlock
	>;

	encounterPicker: EncounterPickerConfig;

	presets: {
		gear: Array<PresetGear>;
		talents: Array<SavedDataConfig<Player<any>, SavedTalents>>;
		rotations: Array<PresetRotation>;
	};

	builds: Array<PresetBuild<SpecType>>;
}

export function registerSpecConfig<SpecType extends Spec>(
	spec: SpecType,
	config: IndividualSimUIConfig<SpecType>,
): IndividualSimUIConfig<SpecType> {
	registerPlayerConfig(spec, config);
	return config;
}

export const itemSwapEnabledSpecs: Array<Spec> = [];
export const relicSwapEnabledSpecs: Array<Spec> = [];

export interface Settings {
	raidBuffs: RaidBuffs;
	partyBuffs: PartyBuffs;
	individualBuffs: IndividualBuffs;
	consumes: Consumes;
	race: Race;
	professions?: Array<Profession>;
}

// Extended shared UI for all individual player sims.
export abstract class IndividualSimUI<SpecType extends Spec> extends SimUI {
	readonly player: Player<SpecType>;
	readonly individualConfig: IndividualSimUIConfig<SpecType>;

	private raidSimResultsManager: RaidSimResultsManager | null;
	private simHistory: SimHistory | null = null;

	prevEpIterations: number;
	prevEpSimResult: StatWeightsResult | null;
	dpsRefStat?: Stat;
	healRefStat?: Stat;
	tankRefStat?: Stat;

	readonly bt: BulkTab;
	// The spec's Suggest Gems, if it has one: the batch sim re-gems its gear sets with its rules.
	gemOptimizer: BatchGemOptimizer | null = null;

	constructor(
		parentElem: HTMLElement,
		player: Player<SpecType>,
		config: IndividualSimUIConfig<SpecType>,
	) {
		super(parentElem, player.sim, {
			cssClass: config.cssClass,
			cssScheme: config.cssScheme,
			spec: player.spec,
			knownIssues: config.knownIssues,
			launchStatus: simLaunchStatuses[player.spec],
		});
		this.rootElem.classList.add('individual-sim-ui');
		this.player = player;
		// Every spec presses with an Input Delay (sim/core/apl_input_delay.go).
		config.otherInputs = {
			...config.otherInputs,
			inputs: [OtherInputs.InputDelayMin, OtherInputs.InputDelayMax, ...(config.otherInputs?.inputs || [])],
		};
		this.individualConfig = config;
		this.raidSimResultsManager = null;
		this.prevEpIterations = 0;
		this.prevEpSimResult = null;

		if (
			(config.itemSwapSlots || []).length > 0 &&
			!itemSwapEnabledSpecs.includes(player.spec)
		) {
			itemSwapEnabledSpecs.push(player.spec);
		}

		if (
			(config.relicSwapSlots || []).length > 0 &&
			!relicSwapEnabledSpecs.includes(player.spec)
		) {
			relicSwapEnabledSpecs.push(player.spec);
		}

		this.addWarning({
			updateOn: this.player.gearChangeEmitter,
			getContent: () => {
				if (!this.player.getGear().hasInactiveMetaGem(this.player.isBlacksmithing())) {
					return '';
				}

				const metaGem = this.player.getGear().getMetaGem()!;
				return `Meta gem disabled (${metaGem.name}): ${getMetaGemConditionDescription(
					metaGem,
				)}`;
			},
		});
		this.addWarning({
			updateOn: TypedEvent.onAny([
				this.player.gearChangeEmitter,
				this.player.professionChangeEmitter,
			]),
			getContent: () => {
				const failedProfReqs = this.player
					.getGear()
					.getFailedProfessionRequirements(this.player.getProfessions());
				if (failedProfReqs.length == 0) {
					return '';
				}

				return failedProfReqs.map(
					fpr =>
						`${fpr.name} requires ${professionNames.get(
							fpr.requiredProfession,
						)!}, but it is not selected.`,
				);
			},
		});
		this.addWarning({
			updateOn: this.player.gearChangeEmitter,
			getContent: () => {
				const jcGems = this.player.getGear().getJCGems(this.player.isBlacksmithing());
				if (jcGems.length <= 3) {
					return '';
				}

				return `Only 3 Jewelcrafting Gems are allowed, but ${jcGems.length} are equipped.`;
			},
		});
		this.addWarning({
			updateOn: this.player.talentsChangeEmitter,
			getContent: () => {
				const talentPoints = getTalentPoints(this.player.getTalentsString());

				if (talentPoints == 0) {
					// Just return here, so we don't show a warning during page load.
					return '';
				} else if (talentPoints < Mechanics.MAX_TALENT_POINTS) {
					return 'Unspent talent points.';
				} else if (talentPoints > Mechanics.MAX_TALENT_POINTS) {
					return 'More than maximum talent points spent.';
				} else {
					return '';
				}
			},
		});
		this.addWarning({
			updateOn: TypedEvent.onAny([
				this.player.gearChangeEmitter,
				this.player.talentsChangeEmitter,
			]),
			getContent: () => {
				if (
					!this.player.canDualWield2H() &&
					((this.player.getEquippedItem(ItemSlot.ItemSlotMainHand)?.item.handType ==
						HandType.HandTypeTwoHand &&
						this.player.getEquippedItem(ItemSlot.ItemSlotOffHand) != null) ||
						this.player.getEquippedItem(ItemSlot.ItemSlotOffHand)?.item.handType ==
							HandType.HandTypeTwoHand)
				) {
					return "Dual wielding two-handed weapon(s) without Titan's Grip spec.";
				} else {
					return '';
				}
			},
		});
		(config.warnings || []).forEach(warning => this.addWarning(warning(this)));

		if (!this.isWithinRaidSim) {
			// This needs to go before all the UI components so that gear loading is the
			// first callback invoked from waitForInit().
			this.sim.waitForInit().then(() => {
				this.loadSettings();

				if (isHealingSpec(this.player.spec)) {
					alert(Tooltips.HEALING_SIM_DISCLAIMER);
				}

				autoOpenSimTour(this);
			});
		}

		this.addSidebarComponents();
		this.addGearTab();
		this.bt = this.addBulkTab();
		this.addSettingsTab();
		this.addTalentsTab();
		this.addRotationTab();

		if (!this.isWithinRaidSim) {
			this.addDetailedResultsTab();
		}

		this.addTopbarComponents();
	}

	private loadSettings() {
		const initEventID = TypedEvent.nextEventID();
		TypedEvent.freezeAllAndDo(() => {
			this.applyDefaults(initEventID);

			const savedSettings = window.localStorage.getItem(this.getSettingsStorageKey());
			if (savedSettings != null) {
				try {
					const settings = IndividualSimSettings.fromJsonString(savedSettings, { ignoreUnknownFields: true });
					this.fromProto(initEventID, settings);
				} catch (e) {
					console.warn('Failed to parse saved settings: ' + e);
				}
			}

			// Loading from link needs to happen after loading saved settings, so that partial link imports
			// (e.g. rotation only) include the previous settings for other categories.
			try {
				const urlParseResults = Importers.IndividualLinkImporter.tryParseUrlLocation(
					window.location,
				);
				if (urlParseResults) {
					this.fromProto(
						initEventID,
						urlParseResults.settings,
						urlParseResults.categories,
					);
				}
			} catch (e) {
				console.warn('Failed to parse link settings: ' + e);
			}
			window.location.hash = '';

			this.player.setName(initEventID, 'Player');

			// This needs to go last so it doesn't re-store things as they are initialized.
			this.changeEmitter.on(_eventID => {
				const jsonStr = IndividualSimSettings.toJsonString(this.toProto());
				window.localStorage.setItem(this.getSettingsStorageKey(), jsonStr);
			});
		});
	}

	private addSidebarComponents() {
		this.raidSimResultsManager = addRaidSimAction(this);
		addStatWeightsAction(
			this,
			this.individualConfig.epStats,
			this.individualConfig.epPseudoStats,
			this.individualConfig.epReferenceStat,
		);

		const _characterStats = new CharacterStats(
			this.rootElem.querySelector('.sim-sidebar-stats') as HTMLElement,
			this.player,
			this.individualConfig.displayStats,
			this.individualConfig.modifyDisplayStats,
		);
	}

	private addGearTab() {
		const gearTab = new GearTab(this.simTabContentsContainer, this);
		gearTab.rootElem.classList.add('active', 'show');
	}

	private addBulkTab(): BulkTab {
		return new BulkTab(this.simTabContentsContainer, this);
	}

	private addSettingsTab() {
		new SettingsTab(this.simTabContentsContainer, this);
	}

	private addTalentsTab() {
		new TalentsTab(this.simTabContentsContainer, this);
	}

	private addRotationTab() {
		new RotationTab(this.simTabContentsContainer, this);
	}

	private addDetailedResultsTab() {
		this.addTab(
			'Results',
			'detailed-results-tab',
			`
			<div class="detailed-results">
			</div>
		`,
		);

		const detailedResults = new EmbeddedDetailedResults(
			this.rootElem.getElementsByClassName('detailed-results')[0] as HTMLElement,
			this,
			this.raidSimResultsManager!,
		);

		detailedResults.rootElem.querySelector('.sim-history-tab-tab')?.classList.remove('hide');
		this.simHistory = new SimHistory(detailedResults.rootElem.querySelector('.sim-history') as HTMLElement, this);
	}

	async runSim(onProgress: (_?: any) => void): Promise<SimResult | null> {
		// Snapshot before running, since settings can be changed while the sim is in progress.
		const snapshot = this.simHistory?.takeSnapshot();
		const result = await super.runSim(onProgress);
		if (result && snapshot) {
			this.simHistory!.addResult(snapshot, result);
		}
		return result;
	}

	private addTopbarComponents() {
		this.simHeader.addImportLink(
			'JSON',
			_parent => new Importers.IndividualJsonImporter(this.rootElem, this),
			true,
			IMPORT_EXPORT_ICONS.json,
		);
		this.simHeader.addImportLink(
			'80U',
			_parent => new Importers.Individual80UImporter(this.rootElem, this),
			true,
			IMPORT_EXPORT_ICONS.eightyUpgrades,
		);
		this.simHeader.addImportLink(
			'WoWHead (Gear planner)',
			_parent => new Importers.IndividualWowheadGearPlannerImporter(this.rootElem, this),
			false,
			IMPORT_EXPORT_ICONS.wowhead,
		);
		this.simHeader.addImportLink(
			'WoWHead (Talent calc)',
			_parent => new Importers.IndividualWowheadTalentImporter(this.rootElem, this),
			false,
			IMPORT_EXPORT_ICONS.wowhead,
		);
		this.simHeader.addImportLink(
			'Addon',
			_parent => new Importers.IndividualAddonImporter(this.rootElem, this),
			true,
			IMPORT_EXPORT_ICONS.addon,
		);
		this.simHeader.addImportLink(
			'Warmane Armory',
			_parent => new Importers.IndividualWarmaneImporter(this.rootElem, this),
			false,
			IMPORT_EXPORT_ICONS.warmane,
		);
		// Hidden while the automatic Warmane importer covers talents and glyphs; re-enable if it breaks again.
		// this.simHeader.addImportLink(
		// 	'Warmane Armory (Manual)',
		// 	_parent => new Importers.IndividualWarmaneAutoImporter(this.rootElem, this),
		// 	false,
		// 	IMPORT_EXPORT_ICONS.warmane,
		// );

		this.simHeader.addExportLink(
			'Link',
			_parent => new Exporters.IndividualLinkExporter(this.rootElem, this),
			false,
			IMPORT_EXPORT_ICONS.link,
		);
		this.simHeader.addExportLink(
			'JSON',
			_parent => new Exporters.IndividualJsonExporter(this.rootElem, this),
			true,
			IMPORT_EXPORT_ICONS.json,
		);
		this.simHeader.addExportLink(
			'WoWHead',
			_parent => new Exporters.IndividualWowheadGearPlannerExporter(this.rootElem, this),
			false,
			IMPORT_EXPORT_ICONS.wowhead,
		);
		this.simHeader.addExportLink(
			'80U EP',
			_parent => new Exporters.Individual80UEPExporter(this.rootElem, this),
			false,
			IMPORT_EXPORT_ICONS.eightyUpgrades,
		);
		this.simHeader.addExportLink(
			'Pawn EP',
			_parent => new Exporters.IndividualPawnEPExporter(this.rootElem, this),
			false,
			IMPORT_EXPORT_ICONS.pawn,
		);
		this.simHeader.addExportLink(
			'CLI',
			_parent => new Exporters.IndividualCLIExporter(this.rootElem, this),
			true,
			IMPORT_EXPORT_ICONS.cli,
		);
	}

	applyDefaults(eventID: EventID) {
		TypedEvent.freezeAllAndDo(() => {
			const tankSpec = isTankSpec(this.player.spec);
			const healingSpec = isHealingSpec(this.player.spec);

			//Special case for Totem of Wrath keeps buff and debuff sync'd
			const towEnabled =
				this.individualConfig.defaults.raidBuffs.totemOfWrath ||
				this.individualConfig.defaults.debuffs.totemOfWrath;
			this.individualConfig.defaults.raidBuffs.totemOfWrath = towEnabled;
			this.individualConfig.defaults.debuffs.totemOfWrath = towEnabled;

			this.player.applySharedDefaults(eventID);
			this.player.setRace(eventID, specToEligibleRaces[this.player.spec][0]);
			this.player.setGear(
				eventID,
				this.sim.db.lookupEquipmentSpec(this.individualConfig.defaults.gear),
			);
			applyBuild(eventID, this.player, getDefaultBuild(this.individualConfig),
				this.isWithinRaidSim ? this.sim.getPhase() : CURRENT_PHASE);
			this.player.setBuffs(eventID, this.individualConfig.defaults.individualBuffs);
			this.player.getParty()!.setBuffs(eventID, this.individualConfig.defaults.partyBuffs);
			this.player.getRaid()!.setBuffs(eventID, this.individualConfig.defaults.raidBuffs);
			this.player.setEpWeights(eventID, this.individualConfig.defaults.epWeights);
			const defaultRatios = this.player.getDefaultEpRatios(tankSpec, healingSpec);
			this.player.setEpRatios(eventID, defaultRatios);
			applyOtherDefaults(eventID, this.player, this.individualConfig.defaults.other);

			if (this.isWithinRaidSim) {
				this.sim.raid.setTargetDummies(eventID, 0);
				this.sim.raid.setHealingEncounter(eventID, undefined);
			} else {
				this.sim.raid.setTargetDummies(eventID, 0);
				this.sim.raid.setHealingEncounter(eventID, healingSpec ? defaultHealingEncounter(this.sim.getPhase()) : undefined);
				this.sim.encounter.applyDefaults(eventID);
				this.sim.raid.setDebuffs(eventID, this.individualConfig.defaults.debuffs);
				this.sim.applyDefaults(eventID, tankSpec, healingSpec);

				if (tankSpec) {
					this.sim.raid.setTanks(eventID, [this.player.makeUnitReference()]);
				} else {
					this.sim.raid.setTanks(eventID, []);
				}
			}
		});
	}

	getSavedGearStorageKey(): string {
		return this.getStorageKey(SAVED_GEAR_STORAGE_KEY);
	}

	getSavedRotationStorageKey(): string {
		return this.getStorageKey(SAVED_ROTATION_STORAGE_KEY);
	}

	getSavedSettingsStorageKey(): string {
		return this.getStorageKey(SAVED_SETTINGS_STORAGE_KEY);
	}

	getSavedTalentsStorageKey(): string {
		return this.getStorageKey(SAVED_TALENTS_STORAGE_KEY);
	}

	// Returns the actual key to use for local storage, based on the given key part and the site context.
	getStorageKey(keyPart: string): string {
		// Local storage is shared by all sites under the same domain, so we need to use
		// different keys for each spec site.
		return specToLocalStorageKey[this.player.spec] + keyPart;
	}

	toProto(exportCategories?: Array<SimSettingCategories>): IndividualSimSettings {
		const exportCategory = (cat: SimSettingCategories) =>
			!exportCategories || exportCategories.length == 0 || exportCategories.includes(cat);

		const proto = IndividualSimSettings.create({
			player: this.player.toProto(true, false, exportCategories),
		});

		if (exportCategory(SimSettingCategories.Miscellaneous)) {
			IndividualSimSettings.mergePartial(proto, {
				tanks: this.sim.raid.getTanks(),
			});
		}
		if (exportCategory(SimSettingCategories.Encounter)) {
			IndividualSimSettings.mergePartial(proto, {
				encounter: this.sim.encounter.toProto(),
				healingEncounter: this.sim.raid.getHealingEncounter(),
			});
		}
		if (exportCategory(SimSettingCategories.External)) {
			IndividualSimSettings.mergePartial(proto, {
				partyBuffs: this.player.getParty()?.getBuffs() || PartyBuffs.create(),
				raidBuffs: this.sim.raid.getBuffs(),
				debuffs: this.sim.raid.getDebuffs(),
				targetDummies: this.sim.raid.getTargetDummies(),
			});
		}
		if (exportCategory(SimSettingCategories.UISettings)) {
			IndividualSimSettings.mergePartial(proto, {
				settings: this.sim.toProto(),
				epWeightsStats: this.player.getEpWeights().toProto(),
				epRatios: this.player.getEpRatios(),
				dpsRefStat: this.dpsRefStat,
				healRefStat: this.healRefStat,
				tankRefStat: this.tankRefStat,
			});
		}

		return proto;
	}

	toLink(): string {
		return Exporters.IndividualLinkExporter.createLink(this);
	}

	fromProto(
		eventID: EventID,
		settings: IndividualSimSettings,
		includeCategories?: Array<SimSettingCategories>,
	) {
		const loadCategory = (cat: SimSettingCategories) =>
			!includeCategories || includeCategories.length == 0 || includeCategories.includes(cat);

		const tankSpec = isTankSpec(this.player.spec);
		const healingSpec = isHealingSpec(this.player.spec);

		TypedEvent.freezeAllAndDo(() => {
			if (!settings.player) {
				return;
			}

			this.player.fromProto(eventID, settings.player, includeCategories);

			if (loadCategory(SimSettingCategories.Miscellaneous)) {
				this.sim.raid.setTanks(eventID, settings.tanks || []);
			}
			if (loadCategory(SimSettingCategories.External)) {
				this.sim.raid.setBuffs(eventID, settings.raidBuffs || RaidBuffs.create());
				this.sim.raid.setDebuffs(eventID, settings.debuffs || Debuffs.create());
				const party = this.player.getParty();
				if (party) {
					party.setBuffs(eventID, settings.partyBuffs || PartyBuffs.create());
				}
				this.sim.raid.setTargetDummies(eventID, settings.targetDummies);
			}
			if (loadCategory(SimSettingCategories.Encounter)) {
				this.sim.encounter.fromProto(
					eventID,
					settings.encounter || EncounterProto.create(),
				);
				if (isHealingSpec(this.player.spec) && !this.isWithinRaidSim) {
					// Settings saved before healing encounters had 9 target dummies instead.
					this.sim.raid.setHealingEncounter(eventID, settings.healingEncounter
						? withCurrentPresetEvents(settings.healingEncounter)
						: defaultHealingEncounter(this.sim.getPhase()));
					this.sim.raid.setTargetDummies(eventID, 0);
				}
			}
			if (loadCategory(SimSettingCategories.UISettings)) {
				if (settings.epWeightsStats) {
					this.player.setEpWeights(eventID, Stats.fromProto(settings.epWeightsStats));
				} else {
					this.player.setEpWeights(eventID, this.individualConfig.defaults.epWeights);
				}

				const defaultRatios = this.player.getDefaultEpRatios(tankSpec, healingSpec);
				if (settings.epRatios) {
					const missingRatios = new Array<number>(
						defaultRatios.length - settings.epRatios.length,
					).fill(0);
					this.player.setEpRatios(eventID, settings.epRatios.concat(missingRatios));
				} else {
					this.player.setEpRatios(eventID, defaultRatios);
				}

				if (settings.dpsRefStat) {
					this.dpsRefStat = settings.dpsRefStat;
				}
				if (settings.healRefStat) {
					this.healRefStat = settings.healRefStat;
				}
				if (settings.tankRefStat) {
					this.tankRefStat = settings.tankRefStat;
				}

				if (settings.settings) {
					this.sim.fromProto(eventID, settings.settings);
				} else {
					this.sim.applyDefaults(eventID, tankSpec, healingSpec);
				}
			}
		});
	}
}
