import type { IndividualSimUI } from '../../individual_sim_ui';
import { APLRotation, APLRotation_Type as APLRotationType } from '../../proto/apl';
import { Spec } from '../../proto/common';
import { TypedEvent } from '../../typed_event';
import { startAplLesson } from './apl_lesson';
import { TourStep } from './tour';
import { endActiveTour, hasResult, RESULTS_TAB, resultsTabLinkSelector, ROTATION_TAB, runSimTour, SimTourContext, tabLinkSelector } from './tour_runner';

// The advanced tour: reading one fight on the Timeline, then the rotation as an APL and what one line of it is
// worth. It never opens by itself: the basic tour's last card and Sim Options offer it.

const TIMELINE_LINK = resultsTabLinkSelector('timelineTab');
const TIMELINE_PICKER = '#timelineTab .timeline-chart-picker';
const PRIORITY_LIST = '.rotation-tab .apl-list-item-picker';

// The items of the priority list, in its order. Only the list's own items: an action such as a Sequence holds
// lists of its own.
const priorityListItems = (): Array<Element> => {
	const list = document.querySelector(PRIORITY_LIST);
	return list ? [...list.querySelectorAll(':scope > .list-picker-items > .list-picker-item-container')] : [];
};

const setTimelineChart = (chart: 'rotation' | 'dps') => {
	const picker = document.querySelector<HTMLSelectElement>(TIMELINE_PICKER);
	if (!picker || picker.value === chart) return;
	picker.value = chart;
	picker.dispatchEvent(new Event('change'));
};

const advancedTourSteps = (simUI: IndividualSimUI<any>, state: AdvancedTourState): Array<TourStep<SimTourContext>> => {
	const player = simUI.player;
	const onMagePage = player.spec === Spec.SpecMage;
	const hiddenActions = () => player.aplRotation.priorityList.filter(item => item.hide).length;
	// The first action the player can see with a condition, to take apart.
	const conditionalAction = (): Element | null => {
		const index = player.aplRotation.priorityList.findIndex(item => !item.hide && !!item.action?.condition?.value.oneofKind);
		return index >= 0 ? priorityListItems()[index] ?? null : null;
	};
	let hiddenBefore = 0;

	return [
		{
			id: 'advanced_welcome',
			title: 'Advanced tour',
			body: 'Read one fight on the Timeline, then see how your rotation is written as an APL (Action Priority List) and what one line of it is worth. Anything the tour changes in your rotation is put back at the end.',
		},
		{
			id: 'advanced_simulate',
			title: 'A fight to look at',
			body: "First, press Simulate so there's a fight to look at. The tour continues when it finishes.",
			target: '.sim-sidebar-actions .dps-action',
			waitFor: 'simulation',
			applies: context => !context.hasResult,
		},
		{
			id: 'timeline_tab',
			title: 'Timeline',
			body: 'One fight from your last run, laid out over time. It shows a single fight, not the average.',
			tab: RESULTS_TAB,
			press: TIMELINE_LINK,
			target: TIMELINE_LINK,
			applies: hasResult,
		},
		{
			id: 'timeline_rotation',
			title: 'Rotation view',
			body: 'Each row is an ability or buff, and each mark is a cast. Hover a mark for details, and drag to move along the fight.',
			tab: RESULTS_TAB,
			press: TIMELINE_LINK,
			enter: () => setTimelineChart('rotation'),
			target: '#timelineTab .rotation-container',
			applies: hasResult,
		},
		{
			id: 'timeline_rows',
			title: 'Hide rows',
			body: 'Click the eye on a row to hide it. Hidden rows wait below the chart, ready to bring back.',
			tab: RESULTS_TAB,
			press: TIMELINE_LINK,
			target: '#timelineTab .rotation-labels',
			applies: hasResult,
		},
		{
			id: 'timeline_dps',
			title: 'DPS view',
			body: 'Your DPS and mana over the fight, with markers where major cooldowns were used.',
			tab: RESULTS_TAB,
			press: TIMELINE_LINK,
			enter: () => {
				state.changedTimeline = true;
				setTimelineChart('dps');
			},
			leave: () => setTimelineChart('rotation'),
			target: '#timelineTab .dps-resources-plot',
			applies: hasResult,
		},
		{
			id: 'rotation_tab',
			title: 'Rotation',
			body: 'This is where the rotation behind that fight is set.',
			tab: ROTATION_TAB,
			target: tabLinkSelector(ROTATION_TAB),
		},
		{
			id: 'rotation_type',
			title: 'Auto and APL',
			body: "Auto plays the spec's preset rotation. The tour switched to APL, which shows that same rotation as a list you can edit.",
			tab: ROTATION_TAB,
			// Switching by hand from Auto shows the stored APL, which is empty for a new player: start from what Auto plays.
			enter: () => {
				if (player.getRotationType() === APLRotationType.TypeAPL) return;
				const rotation = APLRotation.clone(player.getResolvedAplRotation());
				rotation.type = APLRotationType.TypeAPL;
				player.setAplRotation(TypedEvent.nextEventID(), rotation);
			},
			leave: () => state.restore(),
			target: '.rotation-tab .rotation-tab-header',
		},
		{
			id: 'apl_prepull',
			title: 'Prepull actions',
			body: 'Actions done before the pull, each at a set time: -2s means two seconds before the fight.',
			tab: ROTATION_TAB,
			target: '.rotation-tab .apl-prepull-action-picker',
		},
		{
			id: 'apl_priority',
			title: 'Priority list',
			body: 'Every time you can act, the sim goes down this list and does the first action that can run.',
			tab: ROTATION_TAB,
			target: PRIORITY_LIST,
		},
		{
			id: 'apl_action',
			title: 'One action',
			body: "Each action is what to cast, plus an <b>If:</b> condition for when. Without a condition, it runs whenever it's ready.",
			tab: ROTATION_TAB,
			target: conditionalAction,
			optional: true,
		},
		{
			id: 'apl_controls',
			title: 'Its controls',
			body: 'Turn the action off with the eye, drag the arrows to move it, or copy and delete it.',
			tab: ROTATION_TAB,
			// The action's own header, not those of the lists inside its condition.
			target: () => (conditionalAction() ?? priorityListItems()[0])?.querySelector(':scope > .list-picker-item-header') ?? null,
			optional: true,
		},
		{
			id: 'apl_new',
			title: 'New action',
			body: 'Adds an action at the bottom of the list. Choose what it casts, then drag it up into place.',
			tab: ROTATION_TAB,
			target: `${PRIORITY_LIST} > .list-picker-new-button`,
			optional: true,
		},
		{
			id: 'exercise_reference',
			title: 'Try it: what is an action worth?',
			body: 'The tour saved your result as a reference, so your next sim shows the difference.',
			enter: () => document.querySelector<HTMLElement>('.sim-sidebar-results .results-sim-set-reference')?.click(),
			target: '.sim-sidebar-results .results-sim-reference',
			applies: hasResult,
		},
		{
			id: 'exercise_disable',
			title: 'Turn one off',
			body: 'Click the eye on any action to turn it off. The tour continues when you do.',
			tab: ROTATION_TAB,
			enter: () => {
				hiddenBefore = hiddenActions();
			},
			waitFor: () => hiddenActions() > hiddenBefore,
			target: PRIORITY_LIST,
			applies: hasResult,
		},
		{
			id: 'exercise_simulate',
			title: 'Sim without it',
			body: 'Press Simulate to run the fight without that action.',
			target: '.sim-sidebar-actions .dps-action',
			waitFor: 'simulation',
			applies: hasResult,
		},
		{
			id: 'exercise_compare',
			title: 'What it was worth',
			body: 'The difference is what that action was worth. Small differences can just be random noise.',
			target: '.sim-sidebar-results .results-sim',
			applies: hasResult,
		},
		{
			id: 'saved_rotations',
			title: 'Saved rotations',
			body: 'Load a preset rotation, or save your own APL to come back to later.',
			tab: ROTATION_TAB,
			target: '.rotation-tab .saved-data-manager-root',
		},
		{
			id: 'advanced_finish',
			title: "That's the advanced tour",
			body: `Your rotation is back as it was. Next, the APL Course builds a whole rotation with you, step by step.${onMagePage ? '' : ' It runs on the Mage sim for now, so this page will switch to Mage.'}`,
			choices: [
				{ label: 'Done' },
				{ label: 'APL Course', primary: true, then: () => startAplLesson(simUI, { confirmed: true }) },
			],
		},
	];
};

// What the tour changed, to put back.
interface AdvancedTourState {
	/** The timeline was switched to its DPS graph. */
	changedTimeline: boolean;
	restore: () => void;
}

/** Starts the advanced tour from its first card. A tour already running is replaced. */
export const startAdvancedTour = (simUI: IndividualSimUI<any>) => {
	// Before taking the snapshot: a tour still running puts its own changes back first.
	endActiveTour();
	const player = simUI.player;
	const original = APLRotation.clone(player.aplRotation);
	const state: AdvancedTourState = {
		changedTimeline: false,
		restore: () => player.setAplRotation(TypedEvent.nextEventID(), original),
	};

	// Closing or reloading the page mid-tour must not leave the player on the tour's APL. Settings are saved as
	// they change, so restoring here still reaches storage.
	const restoreOnLeave = () => state.restore();
	window.addEventListener('pagehide', restoreOnLeave);

	runSimTour(simUI, {
		steps: advancedTourSteps(simUI, state),
		onEnd: () => {
			window.removeEventListener('pagehide', restoreOnLeave);
			state.restore();
			if (state.changedTimeline) setTimelineChart('rotation');
		},
	});
};
