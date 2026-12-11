import { Tab } from 'bootstrap';

import type { IndividualSimUI } from '../../individual_sim_ui';
import { OnboardingTour, readTourOutcome, TourStep, writeTourOutcome } from './tour';

// Without the spec prefix: the tour opens by itself once per browser, on whichever spec page comes first.
const ONBOARDING_STORAGE_KEY = '__wotlk_onboarding';
/** How long the page settles, once loaded, before the tour opens by itself. */
const FIRST_OPEN_DELAY_MS = 900;
const DISCORD_URL = 'https://discord.gg/fZEEfHqUHn';

const GEAR_TAB = 'gear-tab';
const SETTINGS_TAB = 'settings-tab';
const TALENTS_TAB = 'talents-tab';
const ROTATION_TAB = 'rotation-tab';
const BULK_TAB = 'bulk-tab';
const RESULTS_TAB = 'detailed-results-tab-tab';

/** What the spec page offers, so a step with nothing to show is left out of the tour and its count. */
interface SimTourContext {
	/** A finished run to point at. */
	hasResult: boolean;
}

const hasResult = (context: SimTourContext) => context.hasResult;

const tabLinkSelector = (tab: string) => `.sim-tabs .nav-link[data-bs-target="#${tab}"]`;

// One card per tab of the detailed results, opening it. A tab the spec does not show (healing for a DPS spec)
// is passed over.
const resultsTab = (id: string, pane: string, title: string, body: string): TourStep<SimTourContext> => {
	const link = `.detailed-results .nav-link[data-bs-target="#${pane}"]`;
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
		body: 'Bring in your character from the Warmane Armory or the WoWSims addon, a Wowhead gear planner, or a link someone shared.',
		target: '.import-dropdown',
	},
	{
		id: 'export',
		title: 'Export',
		body: 'Share your whole setup as a link, or take it to Wowhead, Pawn or the command-line sim.',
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
		body: "Click an item's icon or name to open the gear picker. Choose the item there, then its enchant and gems.",
		tab: GEAR_TAB,
		target: '.gear-tab .gear-picker-root .item-picker-root',
	},
	{
		id: 'gem_summary',
		title: 'Gems',
		body: 'Every gem you have socketed, counted, and which socket bonuses are active.',
		tab: GEAR_TAB,
		target: '.gear-tab .gem-summary-root',
		optional: true,
	},
	{
		id: 'gear_presets',
		title: 'Gear sets',
		body: 'Load a preset set to start from, or save your own and load it again later.',
		tab: GEAR_TAB,
		target: '.gear-tab .saved-data-manager-root',
	},
	{
		id: 'settings_tab',
		title: 'Settings',
		body: 'Everything around your character for the sim: the fight, your race and professions, consumables, buffs and debuffs.',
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
		body: 'Your race, professions and the other things about your character that change the numbers.',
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
		body: 'Settings only this spec has.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .other-settings',
		optional: true,
	},
	{
		id: 'buffs',
		title: 'Raid buffs',
		body: 'What your raid or party gives you. Hover a buff to see what it is.',
		tab: SETTINGS_TAB,
		target: '.settings-tab .buffs-settings',
	},
	{
		id: 'debuffs',
		title: 'Debuffs',
		body: 'The debuffs your raid keeps on the target.',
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
		body: "A build sets talents, glyphs, the spec's options and consumables in one click. Below it you can save your own talents.",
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
		body: "Auto plays the spec's default rotation for your talents, so most players can leave it as it is. Simple, where a spec has it, gives a few options. APL lets you write your own rotation, action by action.",
		tab: ROTATION_TAB,
		target: '.rotation-tab .rotation-tab-header',
	},
	{
		id: 'rotation_presets',
		title: 'Saved rotations',
		body: 'Load a preset rotation, or save your own. With APL selected, a preset shows its whole list of actions to read or change.',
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
		body: 'Press Simulate to run the fight with everything you have set. The tour moves on by itself when the run finishes.',
		target: '.sim-sidebar-actions .dps-action',
		waitFor: 'simulation',
	},
	{
		id: 'result',
		title: 'Your result',
		body: 'Your DPS (HPS for a healer) from that run, and how much it varies from fight to fight. It updates every time you run the sim.',
		target: '.sim-sidebar-results .results-sim',
		applies: hasResult,
	},
	{
		id: 'reference',
		title: 'Compare changes',
		body: 'Save this result as a reference, then change something and sim again: the result shows the difference from the reference.',
		target: '.sim-sidebar-results .results-sim-reference',
		optional: true,
		applies: hasResult,
	},
	{
		id: 'results_tab',
		title: 'Results',
		body: 'The details of the last run. Each tab shows one part of it.',
		tab: RESULTS_TAB,
		target: tabLinkSelector(RESULTS_TAB),
	},
	resultsTab('results_damage', 'damageTab', 'Damage', 'Damage by ability: how much each one did, how often it hit and crit.'),
	resultsTab('results_healing', 'healingTab', 'Healing', 'Healing by ability.'),
	resultsTab('results_damage_taken', 'damageTakenTab', 'Damage taken', 'What hit you, and how much of it you avoided.'),
	resultsTab('results_buffs', 'buffsTab', 'Buffs', 'How often each buff was up on you.'),
	resultsTab('results_debuffs', 'debuffsTab', 'Debuffs', 'How often each debuff was up on the target.'),
	resultsTab('results_casts', 'castsTab', 'Casts', 'How many times you cast each ability.'),
	resultsTab('results_resources', 'resourcesTab', 'Resources', 'What you spent and gained, such as mana, rage or energy.'),
	resultsTab('results_timeline', 'timelineTab', 'Timeline', 'One fight laid out over time: casts, buffs and resources.'),
	resultsTab('results_log', 'logTab', 'Log', 'Every event of one fight, line by line.'),
	resultsTab('results_history', 'historyTab', 'History', 'Your earlier runs on this page, with what you changed between them.'),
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
		body: 'Work out how much each stat is worth to you. The gear picker uses the weights to rank items.',
		target: '.sim-sidebar-actions .ep-weights-action',
	},
	{
		id: 'suggest_gems',
		title: 'Suggest gems',
		body: 'Tries different gem setups on your gear and sims each one with your current settings, then keeps the one that does the most DPS, so it takes a little while. Press it again to stop and keep your old gems.',
		target: '.sim-sidebar-actions .suggest-gems-action',
		optional: true,
	},
	{
		id: 'sim_options',
		title: 'Sim options',
		body: 'The RNG seed, more CPU cores for faster sims, Warmane spell batching, and the button that starts this tour again.',
		target: '.sim-toolbar .sim-options',
		// A narrow window cuts the header's toolbar off.
		optional: true,
	},
	{
		id: 'finish',
		title: "You're set",
		body: `There is more to find on the page as you go. If you have a question or something looks wrong, ask on the <a href="${DISCORD_URL}" target="_blank">Backport Discord</a>.`,
	},
];

// The tab strip's open tab, by its pane's id.
const openTab = (): string | null =>
	document.querySelector('.sim-tabs .nav-link.active')?.getAttribute('data-bs-target')?.replace(/^#/, '') ?? null;

const activateTab = (tab: string) => {
	const link = document.querySelector<HTMLElement>(tabLinkSelector(tab));
	if (link && !link.classList.contains('active')) Tab.getOrCreateInstance(link).show();
};

const logo = (): HTMLElement => {
	const img = document.createElement('img');
	img.className = 'onboarding-tour-logo';
	img.src = '/wotlk/assets/img/WoW-Simulator-Icon.png';
	img.alt = '';
	return img;
};

let activeTour: { tour: OnboardingTour<SimTourContext>; stop: () => void } | null = null;

/** Starts the tour from its first card. A tour already running is replaced. */
export const startSimTour = (simUI: IndividualSimUI<any>) => {
	if (activeTour) {
		activeTour.tour.dispose();
		activeTour.stop();
	}

	// The tour opens tabs as it goes. The player gets back the one they were on.
	const startTab = openTab();
	const context = (): SimTourContext => {
		const content = simUI.resultsViewer.contentElem;
		return { hasResult: content.style.display !== 'none' && !!content.querySelector('.results-sim-reference') };
	};

	// A run started from the page: running, then done if a result came in.
	let gotResult = false;
	const onRunning = (_eventID: unknown, running: boolean) => {
		if (running) {
			gotResult = false;
			tour.setSimulation('running');
		} else {
			tour.refresh();
			tour.setSimulation(gotResult ? 'done' : 'idle');
		}
	};
	const onResult = () => {
		gotResult = true;
	};
	const runningListener = simUI.simRunningEmitter.on(onRunning);
	const resultListener = simUI.sim.simResultEmitter.on(onResult);
	const stop = () => {
		runningListener.dispose();
		resultListener.dispose();
		if (activeTour?.tour === tour) activeTour = null;
	};

	const tour: OnboardingTour<SimTourContext> = new OnboardingTour<SimTourContext>({
		container: simUI.rootElem,
		steps: SIM_TOUR_STEPS,
		context,
		prepare: step => {
			if (step.tab) activateTab(step.tab);
		},
		media: step => (step.id === 'welcome' ? logo() : null),
		onEnd: ({ outcome }) => {
			stop();
			if (startTab && startTab !== openTab()) activateTab(startTab);
			// A narrow window scrolls the header sideways to reach its toolbar: bring the open tab back into view.
			document.querySelector('.sim-tabs .nav-link.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
			writeTourOutcome(ONBOARDING_STORAGE_KEY, outcome);
		},
	});
	activeTour = { tour, stop };
};

/** Opens the tour by itself the first time a player opens any spec page, once the page has loaded. */
export const autoOpenSimTour = (simUI: IndividualSimUI<any>) => {
	if (simUI.isWithinRaidSim || readTourOutcome(ONBOARDING_STORAGE_KEY) !== null) return;
	setTimeout(() => {
		if (!activeTour && readTourOutcome(ONBOARDING_STORAGE_KEY) === null) startSimTour(simUI);
	}, FIRST_OPEN_DELAY_MS);
};
