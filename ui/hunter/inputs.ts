import { Spec } from '../core/proto/common.js';
import { ActionId } from '../core/proto_utils/action_id.js';
import { Player } from '../core/player.js';
import { TypedEvent } from '../core/typed_event.js';
import { makePetTypeInputConfig } from '../core/talents/hunter_pet.js';

import * as InputHelpers from '../core/components/input_helpers.js';

import {
	Hunter_Rotation_RotationType as RotationType,
	Hunter_Rotation_StingType as StingType,
	Hunter_Options_Ammo as Ammo,
	Hunter_Options_MeleeWeaveShotPriority as MeleeWeaveShotPriority,
} from '../core/proto/hunter.js';

// Configuration for spec-specific UI elements on the settings tab.
// These don't need to be in a separate file but it keeps things cleaner.

export const WeaponAmmo = InputHelpers.makeSpecOptionsEnumIconInput<Spec.SpecHunter, Ammo>({
	fieldName: 'ammo',
	numColumns: 2,
	values: [
		{ value: Ammo.AmmoNone, tooltip: 'No Ammo' },
		{ actionId: ActionId.fromItemId(52021), value: Ammo.IcebladeArrow },
		{ actionId: ActionId.fromItemId(41165), value: Ammo.SaroniteRazorheads },
		{ actionId: ActionId.fromItemId(41586), value: Ammo.TerrorshaftArrow },
		{ actionId: ActionId.fromItemId(31737), value: Ammo.TimelessArrow },
		{ actionId: ActionId.fromItemId(34581), value: Ammo.MysteriousArrow },
		{ actionId: ActionId.fromItemId(33803), value: Ammo.AdamantiteStinger },
		{ actionId: ActionId.fromItemId(28056), value: Ammo.BlackflightArrow },
	],
});

export const PetTypeInput = makePetTypeInputConfig();

export const PetUptime = InputHelpers.makeSpecOptionsNumberInput<Spec.SpecHunter>({
	fieldName: 'petUptime',
	label: 'Pet Uptime (%)',
	labelTooltip: 'Percent of the fight duration for which your pet will be alive.',
	percent: true,
});

export const UseHuntersMark = InputHelpers.makeSpecOptionsBooleanIconInput<Spec.SpecHunter>({
	fieldName: 'useHuntersMark',
	id: ActionId.fromSpellId(53338),
});

export const SniperTrainingUptime = InputHelpers.makeSpecOptionsNumberInput<Spec.SpecHunter>({
	fieldName: 'sniperTrainingUptime',
	label: 'ST Uptime (%)',
	labelTooltip:
		'Uptime for the Sniper Training talent, as a percent of the fight duration. Ignored when the rotation uses Move / Move Duration: Sniper Training is then modeled from movement (applied after standing still for 6 sec, refreshed every 6 sec of standing still, runs down while moving).',
	percent: true,
	showWhen: (player: Player<Spec.SpecHunter>) => player.getTalents().sniperTraining > 0,
	changeEmitter: (player: Player<Spec.SpecHunter>) => TypedEvent.onAny([player.specOptionsChangeEmitter, player.talentsChangeEmitter]),
});

export const SniperTrainingStopDelayMs = InputHelpers.makeSpecOptionsNumberInput<Spec.SpecHunter>({
	fieldName: 'sniperTrainingStopDelayMs',
	label: 'ST Stop Delay (ms)',
	labelTooltip:
		'<b>Only used when your rotation contains Move or Move Duration.</b> Otherwise ST Uptime (%) is used.' +
		'<br><br><b>How Sniper Training works on the server:</b> once every second the server checks whether you are moving. ' +
		'Each check that finds you standing still counts down from 6; a check that finds you moving starts the count over. ' +
		'After 6 still checks in a row the buff is applied (or refreshed) for 15 seconds. Moving never removes the buff, it just stops it from being refreshed.' +
		'<br><br><b>What this setting does:</b> after you stop moving, the server keeps treating you as moving for this many milliseconds (network latency / server batching). ' +
		'This makes every step look longer to the server, so its once-per-second checks catch more of your meleeweave steps and reset the count more often.' +
		'<br><br><b>Higher value = lower Sniper Training uptime.</b> 0 = the server sees your steps exactly as long as they are.' +
		'<br><br><b>Default 0</b>: gives the ~70-80% meleeweave Sniper Training uptime considered realistic.',
	showWhen: (player: Player<Spec.SpecHunter>) => player.getTalents().sniperTraining > 0,
	changeEmitter: (player: Player<Spec.SpecHunter>) => TypedEvent.onAny([player.specOptionsChangeEmitter, player.talentsChangeEmitter]),
});

export const TimeToTrapWeaveMs =InputHelpers.makeSpecOptionsNumberInput<Spec.SpecHunter>({
	fieldName: 'timeToTrapWeaveMs',
	label: 'Trap Weave Time',
	labelTooltip: 'Amount of time for Explosive Trap, in milliseconds, between when you start moving towards the boss and when you re-engage your ranged autos.',
});

export const TimeToMeleeWeaveMs = InputHelpers.makeSpecOptionsNumberInput<Spec.SpecHunter>({
	fieldName: 'timeToMeleeWeaveMs',
	label: 'Melee Weave Time',
	labelTooltip: 'Amount of time for Melee Weaving, in milliseconds, between when you start moving towards the boss and when you engage your melee autos.',
});

export const MeleeWeaveShotPriorityInput = InputHelpers.makeSpecOptionsEnumInput<Spec.SpecHunter, MeleeWeaveShotPriority>({
	fieldName: 'meleeWeaveShotPriority',
	label: 'Melee Weave Ability Priority',
	labelTooltip:
		'While melee weaving, prioritize what is held back to let an imminent melee attack land first.' +
		'<br><br><b>Prio all melee:</b> hold a shot for any imminent melee (auto attack or Raptor Strike).' +
		'<br><b>Prio Raptor Strike only:</b> hold a shot only for a Raptor Strike' +
		'<br><b>Prio Shots first:</b> never hold a shot for an upcoming melee. (Melee still weaves around shots.)' +
		'<br><br>("Imminent" = if the next melee swing is due within your Melee Weave Hold Threshold.)' +
		'<br><br>Only applies in melee range with a non-zero Melee Weave Time. (Ranged hunters are unaffected)',
	values: [
		{ name: 'Prio all melee', value: MeleeWeaveShotPriority.WeaveAllMelee },
		{ name: 'Prio Raptor Strike only', value: MeleeWeaveShotPriority.WeaveRaptorOnly },
		{ name: 'Prio Shots first (never hold)', value: MeleeWeaveShotPriority.ShotsFirst },
	],
});

export const MeleeWeaveHoldThresholdMs = InputHelpers.makeSpecOptionsNumberInput<Spec.SpecHunter>({
	fieldName: 'meleeWeaveHoldThresholdMs',
	label: 'Melee Weave Hold Threshold',
	labelTooltip:
		'How close an incoming melee swing must be, in milliseconds, for a shot-based ability to be held back to weave it in.' +
		'<br><br>This is a look-ahead window (how much GCD delay is worth catching a swing), <b>not</b> a reaction time.' +
		'<br><br>Set to <b>0</b> to use your Melee Weave Time.' +
		'<br><br>(Value in milliseconds, a 0.25s window = <b>250</b>.',
}); 

export const HunterRotationConfig = {
	inputs: [
		InputHelpers.makeRotationEnumInput<Spec.SpecHunter, RotationType>({
			fieldName: 'type',
			label: 'Type',
			values: [
				{ name: 'Single Target', value: RotationType.SingleTarget },
				{ name: 'AOE', value: RotationType.Aoe },
			],
		}),
		InputHelpers.makeRotationEnumInput<Spec.SpecHunter, StingType>({
			fieldName: 'sting',
			label: 'Sting',
			labelTooltip: 'Maintains the selected Sting on the primary target.',
			values: [
				{ name: 'None', value: StingType.NoSting },
				{ name: 'Scorpid Sting', value: StingType.ScorpidSting },
				{ name: 'Serpent Sting', value: StingType.SerpentSting },
			],
			showWhen: (player: Player<Spec.SpecHunter>) => player.getSimpleRotation().type == RotationType.SingleTarget,
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecHunter>({
			fieldName: 'trapWeave',
			label: 'Trap Weave',
			labelTooltip: 'Uses Explosive Trap at appropriate times. Note that selecting this will disable Black Arrow because they share a CD.',
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecHunter>({
			fieldName: 'allowExplosiveShotDownrank',
			label: 'Allow ES Downrank',
			labelTooltip: 'Weaves Explosive Shot Rank 3 during LNL procs. This works because the rank 3 and rank 4 dots can stack.',
			showWhen: (player: Player<Spec.SpecHunter>) => player.getSimpleRotation().type != RotationType.Custom && player.getTalents().explosiveShot && player.getTalents().lockAndLoad > 0,
			changeEmitter: (player: Player<Spec.SpecHunter>) => TypedEvent.onAny([player.rotationChangeEmitter, player.talentsChangeEmitter]),
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecHunter>({
			fieldName: 'multiDotSerpentSting',
			label: 'Multi-Dot Serpent Sting',
			labelTooltip: 'Casts Serpent Sting on multiple targets',
			changeEmitter: (player: Player<Spec.SpecHunter>) => TypedEvent.onAny([player.rotationChangeEmitter, player.talentsChangeEmitter]),
		}),
		InputHelpers.makeRotationNumberInput<Spec.SpecHunter>({
			fieldName: 'viperStartManaPercent',
			label: 'Viper Start Mana %',
			labelTooltip: 'Switch to Aspect of the Viper when mana goes below this amount.',
			percent: true,
		}),
		InputHelpers.makeRotationNumberInput<Spec.SpecHunter>({
			fieldName: 'viperStopManaPercent',
			label: 'Viper Stop Mana %',
			labelTooltip: 'Switch back to Aspect of the Hawk when mana goes above this amount.',
			percent: true,
		}),
	],
};
