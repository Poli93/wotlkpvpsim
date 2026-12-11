import { Tab } from 'bootstrap';

import type { IndividualSimUI } from '../../individual_sim_ui';
import { OnboardingTour, TourOutcome, TourStep } from './tour';

// What the basic and advanced tours share: the page's tabs, what it offers, and one tour on screen at a time.

export const GEAR_TAB = 'gear-tab';
export const SETTINGS_TAB = 'settings-tab';
export const TALENTS_TAB = 'talents-tab';
export const ROTATION_TAB = 'rotation-tab';
export const BULK_TAB = 'bulk-tab';
export const RESULTS_TAB = 'detailed-results-tab-tab';

export const DISCORD_URL = 'https://discord.gg/fZEEfHqUHn';

/** What the spec page offers, so a step with nothing to show is left out of the tour and its count. */
export interface SimTourContext {
	/** A finished run to point at. */
	hasResult: boolean;
}

export const hasResult = (context: SimTourContext) => context.hasResult;

export const tabLinkSelector = (tab: string) => `.sim-tabs .nav-link[data-bs-target="#${tab}"]`;

/** The selector of a detailed results sub-tab's link, by its pane's id. */
export const resultsTabLinkSelector = (pane: string) => `.detailed-results .nav-link[data-bs-target="#${pane}"]`;

// The tab strip's open tab, by its pane's id.
const openTab = (): string | null =>
	document.querySelector('.sim-tabs .nav-link.active')?.getAttribute('data-bs-target')?.replace(/^#/, '') ?? null;

export const activateTab = (tab: string) => {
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

export interface SimTourRun {
	/** In order; the first card carries the logo. */
	steps: ReadonlyArray<TourStep<SimTourContext>>;
	/** After the tour has ended and the page is back on the tab the player started from. */
	onEnd: (outcome: TourOutcome) => void;
}

let activeTour: { tour: OnboardingTour<SimTourContext>; stop: () => void } | null = null;

export const isTourRunning = () => activeTour != null;

/**
 * Ends the tour on the page, if any, so it puts back what it changed. A tour that saves the player's settings
 * calls this first, or it would save what the other tour had changed.
 */
export const endActiveTour = () => activeTour?.tour.cancel();

/** Starts a tour from its first card. A tour already running is ended first. */
export const runSimTour = (simUI: IndividualSimUI<any>, run: SimTourRun) => {
	endActiveTour();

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
		steps: run.steps,
		context,
		prepare: step => {
			if (step.tab) activateTab(step.tab);
		},
		media: step => (step === run.steps[0] ? logo() : null),
		onEnd: ({ outcome }) => {
			stop();
			if (startTab && startTab !== openTab()) activateTab(startTab);
			// A narrow window scrolls the header sideways to reach its toolbar: bring the open tab back into view.
			document.querySelector('.sim-tabs .nav-link.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
			run.onEnd(outcome);
		},
	});
	activeTour = { tour, stop };
};
