import type { IndividualSimUI } from '../../individual_sim_ui';
import { startAdvancedTour } from './advanced_tour';
import { resumeAplLesson } from './apl_lesson';
import { readTourOutcome, TourStep, writeTourOutcome } from './tour';
import {
	BULK_TAB,
	DISCORD_URL,
	GEAR_TAB,
	hasResult,
	isTourRunning,
	RESULTS_TAB,
	resultsTabLinkSelector,
	ROTATION_TAB,
	runSimTour,
	SETTINGS_TAB,
	SimTourContext,
	tabLinkSelector,
	TALENTS_TAB,
} from './tour_runner';

// Without the spec prefix: the tour opens by itself once per browser, on whichever spec page comes first.
const ONBOARDING_STORAGE_KEY = '__wotlk_onboarding';
/** How long the page settles, once loaded, before the tour opens by itself. */
const FIRST_OPEN_DELAY_MS = 900;

// One card per tab of the detailed results, opening it. A tab the spec does not show (healing for a DPS spec)
// is passed over.
const resultsTab = (id: string, pane: string, title: string, body: string): TourStep<SimTourContext> => {
	const link = resultsTabLinkSelector(pane);
	return { id, title, body, tab: RESULTS_TAB, press: link, target: link, optional: true, applies: hasResult };
};

/** The spec page's tour, in order. */
const SIM_TOUR_STEPS: ReadonlyArray<TourStep<SimTourContext>> = [
	{
		id: 'welcome',
		title: 'Welcome to WoWSims',
		body: 'A short look around the page, from your gear to a finished sim. Move through it with the left and right arrow keys, or skip it any time; Sim Options (the cog at the top) can start it again.',
	},
	{
		id: 'gear_tab',
		title: 'Gear',
		body: "This tab is your character's equipment: what you wear and the gear sets to start from.",
		tab: GEAR_TAB,
		target: tabLinkSelector(GEAR_TAB),
	},
	{
		id: 'import',
		title: 'Import',
		body: 'Bring in your character from the Warmane Armory, the WoWSims addon, a Wowhead gear planner or a shared link.',
		target: '.import-dropdown',
	},
	{
		id: 'export',
		title: 'Export',
		body: 'Share your setup as a link, or export it to Wowhead, Pawn or JSON.',
		target: '.export-dropdown',
	},
	{
		id: 'gear_list',
		title: 'Your equipment',
		body: 'Every slot with the item in it, its enchant and gems.',
		tab: GEAR_TAB,
		target: '.gear-tab .gear-picker-root',
	},
	{
		id: 'gear_picker',
		title: 'Change an item',
		body: "Click an item's icon or name to open the gear picker, then choose the item, its enchant and gems.",
		tab: GEAR_TAB,
		target: '.gear-tab .gear-picker-root .item-picker-root',
	},
	{
		id: 'gem_summary',
		title: 'Gems',
		body: 'All the gems you have socketed, and which socket bonuses are active.',
		tab: GEAR_TAB,
		target: '.gear-tab .gem-summary-root',
		optional: true,
	},
	{
		id: 'gear_presets',
		title: 'Gear sets',
		body: 'Load a preset gear set to start from, or save your own to load later.',
		tab: GEAR_TAB,
		target: '.gear-tab .saved-data-manager-root',
	},
	{
		id: 'settings_tab',
		title: 'Settings',
		body: 'Everything around your character: the fight, your race and professions, consumables, buffs and debuffs.',
		tab: SETTINGS_TAB,
		target: tabLinkSelector(SETTINGS_TAB),
	},
	{
		id: 'encounter',
		title: 'Encounter',
		body: 'The fight: how long it lasts, the target, and how much the length varies.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .encounter-settings',
	},
	{
		id: 'player',
		title: 'Player',
		body: 'Your race, professions and other character details that change the numbers.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .player-settings',
	},
	{
		id: 'consumables',
		title: 'Consumables',
		body: 'Potions, flasks, food and the rest you bring to the fight.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .consumes-settings',
	},
	{
		id: 'other',
		title: 'Spec settings',
		body: 'Settings that only this spec has.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .other-settings',
		optional: true,
	},
	{
		id: 'buffs',
		title: 'Raid buffs',
		body: 'Buffs your raid or party gives you. Hover one to see what it does.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .buffs-settings',
	},
	{
		id: 'debuffs',
		title: 'Debuffs',
		body: 'Debuffs your raid keeps on the target.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .debuffs-settings',
	},
	{
		id: 'settings_presets',
		title: 'Save your settings',
		body: 'Save an encounter or all of these settings, and load them again later.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .tab-panel-right',
	},
	{
		id: 'talents_tab',
		title: 'Talents',
		body: 'Pick your talents and glyphs here.',
		tab: TALENTS_TAB,
		target: tabLinkSelector(TALENTS_TAB),
	},
	{
		id: 'talents_builds',
		title: 'Builds',
		body: 'A build sets talents, glyphs, spec options and consumables in one click. You can save your own talents below it.',
		tab: TALENTS_TAB,
		target: '.talents-tab .saved-data-manager-root',
	},
	{
		id: 'rotation_tab',
		title: 'Rotation',
		body: 'How the sim plays your character in the fight.',
		tab: ROTATION_TAB,
		target: tabLinkSelector(ROTATION_TAB),
	},
	{
		id: 'rotation_type',
		title: 'Rotation type',
		body: "Auto plays the spec's recommended rotation, which suits most players. APL lets you write your own, action by action.",
		tab: ROTATION_TAB,
		target: '.rotation-tab .rotation-tab-header',
	},
	{
		id: 'rotation_presets',
		title: 'Saved rotations',
		body: "Load a preset rotation or save your own. With APL selected, you can read and edit a preset's actions.",
		tab: ROTATION_TAB,
		target: '.rotation-tab .saved-data-manager-root',
	},
	{
		id: 'iterations',
		title: 'Iterations',
		body: 'How many fights each sim runs. More fights give a steadier average but take longer.',
		target: '.sim-sidebar-actions .iterations-picker',
	},
	{
		id: 'simulate',
		title: 'Run the sim',
		body: "Press Simulate to run the fight with everything you've set. The tour continues when it finishes.",
		target: '.sim-sidebar-actions .dps-action',
		waitFor: 'simulation',
	},
	{
		id: 'result',
		title: 'Your result',
		body: 'Your average DPS (HPS for healers) from that run, and how much it varies between fights.',
		target: '.sim-sidebar-results .results-sim',
		applies: hasResult,
	},
	{
		id: 'reference',
		title: 'Compare changes',
		body: 'Save this result as a reference, change something and sim again to see the difference.',
		target: '.sim-sidebar-results .results-sim-reference',
		optional: true,
		applies: hasResult,
	},
	{
		id: 'results_tab',
		title: 'Results',
		body: 'The details of your last run. Each tab shows one part of it.',
		tab: RESULTS_TAB,
		target: tabLinkSelector(RESULTS_TAB),
	},
	resultsTab('results_damage', 'damageTab', 'Damage', 'Damage by ability: how much each one did, and how often it hit and crit.'),
	resultsTab('results_healing', 'healingTab', 'Healing', 'Healing by ability.'),
	resultsTab('results_damage_taken', 'damageTakenTab', 'Damage taken', 'What hit you, and how much of it you avoided.'),
	resultsTab('results_buffs', 'buffsTab', 'Buffs', 'How often each buff was up on you.'),
	resultsTab('results_debuffs', 'debuffsTab', 'Debuffs', 'How often each debuff was up on the target.'),
	resultsTab('results_casts', 'castsTab', 'Casts', 'How many times you cast each ability.'),
	resultsTab('results_resources', 'resourcesTab', 'Resources', 'What you spent and gained, such as mana, rage or energy.'),
	resultsTab('results_timeline', 'timelineTab', 'Timeline', 'One fight laid out over time: casts, buffs and resources.'),
	resultsTab('results_log', 'logTab', 'Log', 'Every event of one fight, line by line.'),
	resultsTab('results_history', 'historyTab', 'History', 'Your earlier runs on this page, and what you changed between them.'),
	{
		id: 'bulk_tab',
		title: 'Batch sim',
		body: 'Sim many gear combinations at once to find the best of the items you have.',
		tab: BULK_TAB,
		target: tabLinkSelector(BULK_TAB),
	},
	{
		id: 'stat_weights',
		title: 'Stat weights',
		body: 'Works out how much each stat is worth to you. The gear picker uses these weights to rank items.',
		target: '.sim-sidebar-actions .ep-weights-action',
	},
	{
		id: 'suggest_gems',
		title: 'Suggest gems',
		body: 'Sims different gem setups on your gear and keeps the one with the most DPS. Click it again to stop.',
		target: '.sim-sidebar-actions .suggest-gems-action',
		optional: true,
	},
	{
		id: 'sim_options',
		title: 'Sim options',
		body: 'The RNG seed, CPU cores for faster sims, Warmane spell batching, and buttons to restart the tours.',
		target: '.sim-toolbar .sim-options',
		// A narrow window cuts the header's toolbar off.
		optional: true,
	},
];

// The last card offers the advanced tour, which starts once this one has ended.
const finishStep = (simUI: IndividualSimUI<any>): TourStep<SimTourContext> => ({
	id: 'finish',
	title: "You're set",
	body: `There is more to find on the page as you go. Questions? Ask on the <a href="${DISCORD_URL}" target="_blank">Backport Discord</a>. Next, the advanced tour covers the Timeline and writing your own rotation (APL).`,
	choices: [
		{ label: 'Done' },
		{ label: 'Advanced tour', primary: true, then: () => startAdvancedTour(simUI) },
	],
});

/** Starts the tour from its first card. A tour already running is replaced. */
export const startSimTour = (simUI: IndividualSimUI<any>) => {
	runSimTour(simUI, {
		steps: [...SIM_TOUR_STEPS, finishStep(simUI)],
		onEnd: outcome => writeTourOutcome(ONBOARDING_STORAGE_KEY, outcome),
	});
};

/** Opens the tour by itself the first time a player opens any spec page, once the page has loaded. */
export const autoOpenSimTour = (simUI: IndividualSimUI<any>) => {
	// A lesson the player started on another spec's page opens here instead.
	if (resumeAplLesson(simUI)) return;
	if (simUI.isWithinRaidSim || readTourOutcome(ONBOARDING_STORAGE_KEY) !== null) return;
	setTimeout(() => {
		if (!isTourRunning() && readTourOutcome(ONBOARDING_STORAGE_KEY) === null) startSimTour(simUI);
	}, FIRST_OPEN_DELAY_MS);
};
