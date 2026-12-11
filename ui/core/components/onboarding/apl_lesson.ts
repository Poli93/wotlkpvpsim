import type { JsonObject } from '@protobuf-ts/runtime';

import type { IndividualSimUI } from '../../individual_sim_ui';
import { APLListItem, APLPrepullAction, APLRotation, APLRotation_Type as APLRotationType } from '../../proto/apl';
import { ActionID, Spec } from '../../proto/common';
import { IndividualSimSettings } from '../../proto/ui';
import { TypedEvent } from '../../typed_event';
import { TourStep } from './tour';
import { endActiveTour, hasResult, ROTATION_TAB, runSimTour, SimTourContext } from './tour_runner';

// The APL lesson: on the Fire Mage page, the player builds the non-T10 Fire preset's rotation
// (ui/mage/apls/fire.apl.json) from an empty list, one idea at a time, simming after each step to see what the new
// line adds. The last stage tests an idea that loses DPS (the Scorch refresh above Pyroblast, as in the preset),
// to show why every change gets a sim. On the lesson's setup that costs about 1%.

/** Set before moving to the Fire Mage page, which starts the lesson once it has loaded. */
const PENDING_KEY = '__wotlk_apl_lesson';
/** The player's mage settings while the lesson runs; a page closed mid-lesson gets them back on its next load. */
const BACKUP_KEY = '__wotlk_apl_lesson_backup';
/** A fixed seed: every stage sims the same fights, so a difference is the new line's doing, not luck. */
const LESSON_SEED = 1;
/** How long the mage page settles, once loaded, before the lesson opens. */
const RESUME_DELAY_MS = 900;

const PRIORITY_LIST = '.rotation-tab .apl-list-item-picker';
const PREPULL_LIST = '.rotation-tab .apl-prepull-action-picker';
const SIMULATE = '.sim-sidebar-actions .dps-action';
const RESULT = '.sim-sidebar-results .results-sim';

const FIREBALL = 42833;
const PYROBLAST = 42891;
const LIVING_BOMB = 55360;
const SCORCH = 42859;
const MIRROR_IMAGE = 55342;

// The Fire preset's lines, as the lesson adds them.
const FIREBALL_LINE: JsonObject = { action: { castSpell: { spellId: { spellId: FIREBALL } } } };
const PYROBLAST_LINE: JsonObject = {
	action: { condition: { auraIsActiveWithReactionTime: { auraId: { spellId: 44448 } } }, castSpell: { spellId: { spellId: PYROBLAST } } },
};
const LIVING_BOMB_LINE: JsonObject = {
	action: { multidot: { spellId: { spellId: LIVING_BOMB }, maxDots: 10, maxOverlap: { const: { val: '0ms' } } } },
};
const SCORCH_DEBUFF_LINE: JsonObject = {
	action: {
		condition: { auraShouldRefresh: { auraId: { spellId: 12873 }, maxOverlap: { const: { val: '4s' } } } },
		castSpell: { spellId: { spellId: SCORCH } },
	},
};
const COOLDOWNS_LINE: JsonObject = { action: { autocastOtherCooldowns: {} } };
const PREPULL_LINES: Array<JsonObject> = [
	{ action: { castSpell: { spellId: { spellId: MIRROR_IMAGE } } }, doAtValue: { const: { val: '-2s' } } },
	{ action: { castSpell: { spellId: { otherId: 'OtherActionPotion' } } }, doAtValue: { const: { val: '-1s' } } },
];
const spellIdOf = (id?: ActionID): number | undefined => (id?.rawId.oneofKind === 'spellId' ? id.rawId.spellId : undefined);

const castsSpell = (item: APLListItem, spell: number) =>
	item.action?.action.oneofKind === 'castSpell' && spellIdOf(item.action.action.castSpell.spellId) === spell;

const multidots = (item: APLListItem, spell: number) =>
	item.action?.action.oneofKind === 'multidot' && spellIdOf(item.action.action.multidot.spellId) === spell;

const conditionKind = (item: APLListItem) => item.action?.condition?.value.oneofKind;

// The aura an aura condition points at, once the player has picked one.
const conditionAura = (item: APLListItem): ActionID | undefined => {
	const value = item.action?.condition?.value;
	switch (value?.oneofKind) {
		case 'auraIsActive':
			return value.auraIsActive.auraId;
		case 'auraIsActiveWithReactionTime':
			return value.auraIsActiveWithReactionTime.auraId;
		case 'auraShouldRefresh':
			return value.auraShouldRefresh.auraId;
		default:
			return undefined;
	}
};
const hasAura = (item: APLListItem) => !!conditionAura(item)?.rawId.oneofKind;

const line = (json: JsonObject) => APLListItem.fromJson(json);

const lessonSteps = (simUI: IndividualSimUI<any>): Array<TourStep<SimTourContext>> => {
	const player = simUI.player;
	// What the player sees: a line turned off with its eye does not count.
	const shownLines = () => player.aplRotation.priorityList.filter(item => !item.hide);
	const findLine = (test: (item: APLListItem) => boolean) => shownLines().findIndex(test);
	const aboveFireball = (index: number) => {
		const fireball = findLine(item => castsSpell(item, FIREBALL));
		return index >= 0 && (fireball < 0 || index < fireball);
	};

	// "Do it for me": changes the list the way the step asks.
	const edit = (change: (list: Array<APLListItem>) => Array<APLListItem>) => {
		const rotation = APLRotation.clone(player.aplRotation);
		rotation.priorityList = change(rotation.priorityList);
		player.setAplRotation(TypedEvent.nextEventID(), rotation);
	};
	const putAboveFireball = (list: Array<APLListItem>, item: APLListItem) => {
		const fireball = list.findIndex(entry => castsSpell(entry, FIREBALL));
		list.splice(fireball >= 0 ? fireball : list.length, 0, item);
		return list;
	};
	const replaceAboveFireball = (test: (item: APLListItem) => boolean, json: JsonObject) => () =>
		edit(list => putAboveFireball(list.filter(item => !test(item)), line(json)));

	// Each stage is compared with the one before: the result it starts from becomes the reference.
	const saveReference = () => document.querySelector<HTMLElement>('.sim-sidebar-results .results-sim-set-reference')?.click();

	const simulate = (id: string, body: string): TourStep<SimTourContext> => ({ id, title: 'Sim it', body, target: SIMULATE, waitFor: 'simulation' });
	const result = (id: string, title: string, body: string): TourStep<SimTourContext> => ({ id, title, body, target: RESULT, applies: hasResult });
	const build = (step: Omit<TourStep<SimTourContext>, 'tab' | 'undimmed'>): TourStep<SimTourContext> => ({ ...step, tab: ROTATION_TAB, undimmed: true });

	const isPyroblast = (item: APLListItem) => castsSpell(item, PYROBLAST);
	const isLivingBomb = (item: APLListItem) => multidots(item, LIVING_BOMB);
	const isScorchDebuff = (item: APLListItem) => castsSpell(item, SCORCH) && conditionKind(item) === 'auraShouldRefresh' && hasAura(item);
	const scorchAbovePyroblast = () => {
		const scorch = findLine(isScorchDebuff);
		const pyroblast = findLine(isPyroblast);
		return scorch >= 0 && pyroblast >= 0 && scorch < pyroblast;
	};
	// Stage 6: Scorch above Pyroblast for the idea, back above Fireball (under Living Bomb) to undo it.
	const moveScorch = (first: boolean) => () =>
		edit(list => {
			const scorch = list.find(isScorchDebuff) ?? line(SCORCH_DEBUFF_LINE);
			const rest = list.filter(item => item !== scorch);
			if (!first) return putAboveFireball(rest, scorch);
			const pyroblast = rest.findIndex(isPyroblast);
			rest.splice(pyroblast >= 0 ? pyroblast : 0, 0, scorch);
			return rest;
		});

	return [
		{
			id: 'lesson_welcome',
			title: 'APL Course: Fire Mage',
			body: 'You will build the Fire rotation from an empty list, one line at a time, and sim after each step to see what every line adds. The course runs on the Mage sim for now, with a standard Fire setup and an empty rotation; your own mage settings come back at the end.',
		},
		{
			id: 'lesson_empty',
			title: 'An empty list',
			body: 'With nothing in the list, your mage does nothing. You will build it from the bottom up, starting with the filler.',
			tab: ROTATION_TAB,
			target: PRIORITY_LIST,
		},
		build({
			id: 'stage1_fireball',
			title: '1. The filler',
			body: 'Click New Action, choose Cast, then pick Fireball under Spell › Spells. The filler is what you cast when nothing better is ready.',
			target: PRIORITY_LIST,
			waitFor: () => findLine(item => castsSpell(item, FIREBALL)) >= 0,
			assist: { label: 'Do it for me', run: () => edit(list => [...list, line(FIREBALL_LINE)]) },
		}),
		simulate('stage1_simulate', 'Press Simulate to see what Fireball alone does.'),
		{
			...result('stage1_result', 'Your baseline', 'This is Fireball on its own. It is saved as the reference, so each next sim shows what the new line adds.'),
			enter: saveReference,
		},
		build({
			id: 'stage2_pyroblast',
			title: '2. React to procs',
			body: 'Add Cast Pyroblast, then set its If: to Aura › Aura Active (with Reaction Time) on Hot Streak. Hot Streak makes your next Pyroblast instant.',
			target: PRIORITY_LIST,
			waitFor: () => findLine(item => isPyroblast(item) && conditionKind(item)?.startsWith('auraIsActive') === true && hasAura(item)) >= 0,
			assist: { label: 'Do it for me', run: replaceAboveFireball(isPyroblast, PYROBLAST_LINE) },
		}),
		build({
			id: 'stage2_order',
			title: 'Order is priority',
			body: 'New actions land at the bottom. Drag Pyroblast above Fireball by its arrows, or Fireball would always go first.',
			target: PRIORITY_LIST,
			waitFor: () => aboveFireball(findLine(isPyroblast)),
			assist: { label: 'Move it for me', run: replaceAboveFireball(isPyroblast, PYROBLAST_LINE) },
		}),
		simulate('stage2_simulate', 'Press Simulate again.'),
		result('stage2_result', 'What it added', 'The difference from the reference is what Pyroblast on Hot Streak adds.'),
		build({
			id: 'stage3_living_bomb',
			title: '3. Keep a DoT up',
			body: 'Add Casting › Multi Dot with Living Bomb, above Fireball. It keeps Living Bomb ticking on the target.',
			target: PRIORITY_LIST,
			enter: saveReference,
			waitFor: () => aboveFireball(findLine(isLivingBomb)),
			assist: { label: 'Do it for me', run: replaceAboveFireball(isLivingBomb, LIVING_BOMB_LINE) },
		}),
		simulate('stage3_simulate', 'Press Simulate again.'),
		result('stage3_result', 'What it added', 'The difference is what keeping Living Bomb up adds.'),
		build({
			id: 'stage4_scorch',
			title: '4. Keep a debuff up',
			body: 'Add Cast Scorch with If: Aura › Should Refresh Aura on Improved Scorch, above Fireball. It keeps a 5% spell crit debuff on the target.',
			target: PRIORITY_LIST,
			enter: saveReference,
			waitFor: () => aboveFireball(findLine(isScorchDebuff)),
			assist: { label: 'Do it for me', run: replaceAboveFireball(isScorchDebuff, SCORCH_DEBUFF_LINE) },
		}),
		simulate('stage4_simulate', 'Press Simulate again.'),
		result(
			'stage4_result',
			'What it added',
			"That is the crit debuff's value. The course turned off the raid's own crit debuffs: with one of them up, this line never casts.",
		),
		build({
			id: 'stage5_cooldowns',
			title: '5. Cooldowns',
			body: 'Add Casting › Autocast Other Cooldowns and drag it to the top. It uses your cooldowns and trinkets as soon as they are ready.',
			target: PRIORITY_LIST,
			enter: saveReference,
			waitFor: () => shownLines()[0]?.action?.action.oneofKind === 'autocastOtherCooldowns',
			assist: {
				label: 'Do it for me',
				run: () => edit(list => [line(COOLDOWNS_LINE), ...list.filter(item => item.action?.action.oneofKind !== 'autocastOtherCooldowns')]),
			},
		}),
		build({
			id: 'stage5_prepull',
			title: 'Before the pull',
			body: 'Click New Prepull Action, choose Cast and pick Mirror Image, then set Do At to -2s. The images are then out when the fight starts.',
			target: PREPULL_LIST,
			waitFor: () =>
				player.aplRotation.prepullActions.some(
					action => !action.hide && action.action?.action.oneofKind === 'castSpell' && spellIdOf(action.action.action.castSpell.spellId) === MIRROR_IMAGE,
				),
			assist: {
				label: 'Do it for me',
				run: () => {
					const rotation = APLRotation.clone(player.aplRotation);
					rotation.prepullActions = PREPULL_LINES.map(json => APLPrepullAction.fromJson(json));
					player.setAplRotation(TypedEvent.nextEventID(), rotation);
				},
			},
		}),
		simulate('stage5_simulate', 'Press Simulate again.'),
		result('stage5_result', 'What it added', 'The difference is what cooldowns and a prepull Mirror Image add.'),
		build({
			id: 'stage6_idea',
			title: '6. Test an idea',
			body: 'An idea: put Scorch first, so the debuff never drops. Drag Scorch above Pyroblast, then sim it.',
			target: PRIORITY_LIST,
			enter: saveReference,
			waitFor: scorchAbovePyroblast,
			assist: { label: 'Move it for me', run: moveScorch(true) },
		}),
		simulate('stage6_simulate', 'Press Simulate to test it.'),
		result('stage6_result', 'It cost DPS', 'Casting Scorch first delays your instant Pyroblasts. Not every idea helps, so sim each change before you keep it.'),
		build({
			id: 'stage6_undo',
			title: 'Undo it',
			body: 'Drag Scorch back down, under Living Bomb.',
			target: PRIORITY_LIST,
			waitFor: () => !scorchAbovePyroblast(),
			assist: { label: 'Move it for me', run: moveScorch(false) },
		}),
		{
			id: 'lesson_save',
			title: 'Keep your rotation',
			body: 'Name it and click Save Rotation. Saved rotations stay after the course, for any Fire setup.',
			tab: ROTATION_TAB,
			target: '.rotation-tab .saved-data-manager-root',
		},
		{
			id: 'lesson_finish',
			title: 'Course done',
			body: 'That is a full Fire rotation, built and tested line by line. Your mage settings are back as they were.',
		},
	];
};

// Puts the player's mage settings back, from the backup taken when the lesson started.
const restoreBackup = (simUI: IndividualSimUI<any>) => {
	const backup = window.localStorage.getItem(BACKUP_KEY);
	window.localStorage.removeItem(BACKUP_KEY);
	if (!backup) return;
	try {
		simUI.fromProto(TypedEvent.nextEventID(), IndividualSimSettings.fromJsonString(backup, { ignoreUnknownFields: true }));
	} catch (e) {
		console.warn('Failed to restore the settings from before the APL Course: ' + e);
	}
};

// A standard Fire setup with an empty APL: the spec's defaults (a Fire build and gear), without the raid's spell
// crit debuffs, so keeping Improved Scorch up has a value to show.
const loadLessonStart = (simUI: IndividualSimUI<any>) => {
	const eventID = TypedEvent.nextEventID();
	TypedEvent.freezeAllAndDo(() => {
		simUI.applyDefaults(eventID);
		const debuffs = simUI.sim.raid.getDebuffs();
		debuffs.shadowMastery = false;
		debuffs.improvedScorch = false;
		debuffs.wintersChill = false;
		simUI.sim.raid.setDebuffs(eventID, debuffs);
		simUI.sim.setFixedRngSeed(eventID, LESSON_SEED);
		simUI.player.setAplRotation(eventID, APLRotation.create({ type: APLRotationType.TypeAPL }));
	});
};

const startOnMagePage = (simUI: IndividualSimUI<any>) => {
	// Before the backup: a tour still running (another lesson) puts its own changes back first.
	endActiveTour();
	window.localStorage.setItem(BACKUP_KEY, IndividualSimSettings.toJsonString(simUI.toProto()));
	loadLessonStart(simUI);
	runSimTour(simUI, {
		steps: lessonSteps(simUI),
		onEnd: () => {
			restoreBackup(simUI);
			// The lesson's reference means nothing to the player's own setup.
			document.querySelector<HTMLElement>('.sim-sidebar-results .results-sim-reference-delete')?.click();
		},
	});
};

const openMagePage = () => {
	window.localStorage.setItem(PENDING_KEY, '1');
	window.location.href = new URL('../mage/', window.location.href).href;
};

/**
 * Starts the APL Course: here on the Fire Mage page, or on another spec's page after a card warns that it opens
 * the Mage sim (unless the card that offered it already said so: `confirmed`).
 */
export const startAplLesson = (simUI: IndividualSimUI<any>, options?: { confirmed?: boolean }) => {
	if (simUI.player.spec === Spec.SpecMage) {
		startOnMagePage(simUI);
	} else if (options?.confirmed) {
		openMagePage();
	} else {
		runSimTour(simUI, {
			steps: [
				{
					id: 'course_mage_only',
					title: 'APL Course',
					body: 'The APL Course runs on the Mage sim for now, so this page will switch to Mage. Your settings here stay as they are.',
					choices: [{ label: 'Stay here' }, { label: 'Open the Mage sim', primary: true, then: openMagePage }],
				},
			],
			onEnd: () => {},
		});
	}
};

/**
 * On a spec page's load: starts a lesson the player asked for on another page, or puts back the mage settings a
 * lesson left behind when its page was closed. True when the lesson is starting, so nothing else opens.
 */
export const resumeAplLesson = (simUI: IndividualSimUI<any>): boolean => {
	if (simUI.player.spec !== Spec.SpecMage || simUI.isWithinRaidSim) return false;
	if (window.localStorage.getItem(BACKUP_KEY)) restoreBackup(simUI);
	if (!window.localStorage.getItem(PENDING_KEY)) return false;
	window.localStorage.removeItem(PENDING_KEY);
	setTimeout(() => startOnMagePage(simUI), RESUME_DELAY_MS);
	return true;
};
