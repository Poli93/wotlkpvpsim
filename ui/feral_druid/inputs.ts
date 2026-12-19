import { UnitReference, UnitReference_Type as UnitType } from '../core/proto/common.js';
import { ItemSlot, ItemSpec, Spec } from '../core/proto/common.js';
import { APLRotation_Type } from '../core/proto/apl.js';
import { ActionId } from '../core/proto_utils/action_id.js';
import { Player } from '../core/player.js';
import { EventID, TypedEvent } from '../core/typed_event.js';

import * as InputHelpers from '../core/components/input_helpers.js';

import {
	FeralDruid_Rotation_AplType as AplType,
	FeralDruid_Rotation_BiteModeType as BiteModeType,
	FeralDruid_Rotation_BearweaveType as BearweaveType,
} from '../core/proto/druid.js';

// Configuration for spec-specific UI elements on the settings tab.
// These don't need to be in a separate file but it keeps things cleaner.

export const SelfInnervate = InputHelpers.makeSpecOptionsBooleanIconInput<Spec.SpecFeralDruid>({
	fieldName: 'innervateTarget',
	id: ActionId.fromSpellId(29166),
	extraCssClasses: [
		'within-raid-sim-hide',
	],
	getValue: (player: Player<Spec.SpecFeralDruid>) => player.getSpecOptions().innervateTarget?.type == UnitType.Player,
	setValue: (eventID: EventID, player: Player<Spec.SpecFeralDruid>, newValue: boolean) => {
		const newOptions = player.getSpecOptions();
		newOptions.innervateTarget = UnitReference.create({
			type: newValue ? UnitType.Player : UnitType.Unknown,
			index: 0,
		});
		player.setSpecOptions(eventID, newOptions);
	},
});

// Input Delay range: 0 is stored for the default and a typed 0 as -1 (like the Options pickers).
function inputDelayInput(fieldName: 'inputDelayMinMs' | 'inputDelayMaxMs', label: string, defaultMs: number, labelTooltip: string) {
	return InputHelpers.makeSpecOptionsNumberInput<Spec.SpecFeralDruid>({
		fieldName: fieldName,
		label: label,
		labelTooltip: labelTooltip,
		getValue: (player: Player<Spec.SpecFeralDruid>) => {
			const v = player.getSpecOptions()[fieldName];
			return v === 0 ? defaultMs : Math.max(v, 0);
		},
		setValue: (eventID: EventID, player: Player<Spec.SpecFeralDruid>, newValue: number) => {
			const v = Math.max(Math.round(newValue), 0);
			const newOptions = player.getSpecOptions();
			newOptions[fieldName] = v === defaultMs ? 0 : v === 0 ? -1 : v;
			player.setSpecOptions(eventID, newOptions);
		},
	});
}

const inputDelayHelp = 'Warmane queues nothing at a GCD end, so every GCD spell (shifts too) goes off a random delay between Input Delay (min) and (max) after it becomes possible: '
	+ 'after the GCD ends, or after the Energy or cooldown it waited for. This is only how fast you press (a key spammer: about half its repeat interval), '
	+ 'so don\'t include your ping: set that in Options. When the spell waited for something only the server tells you about (Tiger\'s Fury\'s Energy, rage from a hit, '
	+ 'a Clearcasting proc), your Ping is added. Off-GCD spells (Tiger\'s Fury, Maul) aren\'t delayed. The average is what the rotations plan with and the reaction time '
	+ 'of APL conditions with reaction time (plus your Ping). Both 0 turns it off.';

export const InputDelayMinMs = inputDelayInput('inputDelayMinMs', 'Input Delay (min)', 50,
	'Your fastest press after a spell becomes possible, in milliseconds. Default: 50 ms. ' + inputDelayHelp);
export const InputDelayMaxMs = inputDelayInput('inputDelayMaxMs', 'Input Delay (max)', 150,
	'Your slowest press after a spell becomes possible, in milliseconds. Default: 150 ms. ' + inputDelayHelp);

export const AssumeBleedActive = InputHelpers.makeSpecOptionsBooleanInput<Spec.SpecFeralDruid>({
	fieldName: 'assumeBleedActive',
	label: 'Assume Bleed Always Active',
	labelTooltip: 'Assume bleed always exists for \'Rend and Tear\' calculations. Otherwise will only calculate based on own rip/rake/lacerate.',
	extraCssClasses: ['within-raid-sim-hide'],
})

export const BearWeaveType = InputHelpers.makeSpecOptionsEnumInput<Spec.SpecFeralDruid, BearweaveType>({
	fieldName: 'bearWeaveType',
	label: 'Bearweaving Type',
	labelTooltip: 'Selects which hardcoded bearweave rotation variant to run. Mangleweave maintains the Mangle (bleed) debuff from Bear Form ontop of other abilities; Lacerateweaving additionally stacks and maintains Lacerate.',
	values: [
		{ name: 'None', value: BearweaveType.None },
		{ name: 'Mangleweaving', value: BearweaveType.Mangle },
		{ name: 'Lacerateweaving', value: BearweaveType.Lacerate },
	],
})

export const IdolWeaveActive = InputHelpers.makeSpecOptionsBooleanInput<Spec.SpecFeralDruid>({
	fieldName: 'idolWeaveActive',
	label: 'Enables Idolweaving',
	labelTooltip:
		'Swaps idols when shifting back into Cat Form (after a bearweave or flowerweave) to reset the swing timer. Each swap adds a 200ms delay to the shift GCD. The feral APLs swap idols only while this is checked (Idolweave Enabled).',
})

// Idols offered by the Idolweave Idol picker.
const IDOLWEAVE_SAME_IDOL = 0;
const IDOLWEAVE_CUSTOM = -1;
const IDOLWEAVE_IDOLS = [
	{ name: 'Same idol (swing reset only)', value: IDOLWEAVE_SAME_IDOL },
	{ name: 'Idol of the Ravenous Beast', value: 40713 },
	{ name: 'Idol of Mutilation', value: 47668 },
	{ name: 'Idol of the Crying Moon', value: 50456 },
	{ name: 'Idol of the Corruptor', value: 45509 },
	{ name: 'Idol of Worship', value: 39757 },
	{ name: 'Wrathful Gladiator\'s Idol of Resolve', value: 51429 },
	{ name: 'Relentless Gladiator\'s Idol of Resolve', value: 42591 },
];

// Simple front-end for the Ranged Slot Swap set: picking an idol here enables relic swapping
// with that idol, and each idolweave then swaps between it and the equipped idol. It's the
// same state the Ranged Slot Swap widget / APL action use, so the two always agree.
export const IdolWeaveIdol = InputHelpers.makeSpecOptionsEnumInput<Spec.SpecFeralDruid, number>({
	fieldName: 'idolWeaveActive',
	label: 'Idolweave Idol',
	labelTooltip: 'Idol to swap with your equipped idol on each idolweave.',
	values: IDOLWEAVE_IDOLS.concat([{ name: 'Custom (Ranged Slot Swap)', value: IDOLWEAVE_CUSTOM }]),
	getValue: (player: Player<Spec.SpecFeralDruid>) => {
		if (!player.getEnableRelicSwap()) {
			return IDOLWEAVE_SAME_IDOL;
		}
		const id = player.getRelicSwapItem(ItemSlot.ItemSlotRanged)?.item.id ?? IDOLWEAVE_SAME_IDOL;
		return IDOLWEAVE_IDOLS.some(idol => idol.value == id) ? id : IDOLWEAVE_CUSTOM;
	},
	setValue: (eventID: EventID, player: Player<Spec.SpecFeralDruid>, newValue: number) => {
		if (newValue == IDOLWEAVE_CUSTOM) {
			return;
		}
		TypedEvent.freezeAllAndDo(() => {
			if (newValue == IDOLWEAVE_SAME_IDOL) {
				player.setEnableRelicSwap(eventID, false);
				player.equipRelicSwapItem(eventID, ItemSlot.ItemSlotRanged, null);
				return;
			}
			const idol = player.sim.db.lookupItemSpec(ItemSpec.create({ id: newValue }));
			player.equipRelicSwapItem(eventID, ItemSlot.ItemSlotRanged, idol);
			player.setEnableRelicSwap(eventID, idol != null);
		});
	},
	changeEmitter: (player: Player<Spec.SpecFeralDruid>) => player.relicSwapChangeEmitter,
})

export const FlowerWeaveActive = InputHelpers.makeSpecOptionsBooleanInput<Spec.SpecFeralDruid>({
	fieldName: 'flowerWeaveActive',
	label: 'Enables Flowerweaving',
	labelTooltip: 'Enables Gift of the Wild weaving into the monocat rotation.',
})

function IsFlowerweaving(player: Player<Spec.SpecFeralDruid>): boolean {
	return player.getSpecOptions().flowerWeaveActive || player.getSimpleRotation().rotationType == AplType.Aoe;
}

export const FlowerWeaveStopAttack = InputHelpers.makeSpecOptionsBooleanInput<Spec.SpecFeralDruid>({
	fieldName: 'flowerWeaveNoStopAttack',
	label: 'Flowerweave /stopattack',
	labelTooltip:
		'Cast Gift of the Wild with /stopattack: no swing in caster form, and the held cat swing goes out as soon as you are back in Cat Form. Unchecked, the pending swing lands in caster form with your weapon, and its swing timer carries into Cat Form unless Idolweaving resets it.',
	getValue: (player: Player<Spec.SpecFeralDruid>) => !player.getSpecOptions().flowerWeaveNoStopAttack,
	setValue: (eventID: EventID, player: Player<Spec.SpecFeralDruid>, newValue: boolean) => {
		const newOptions = player.getSpecOptions();
		newOptions.flowerWeaveNoStopAttack = !newValue;
		player.setSpecOptions(eventID, newOptions);
	},
	showWhen: IsFlowerweaving,
	changeEmitter: (player: Player<Spec.SpecFeralDruid>) => TypedEvent.onAny([player.specOptionsChangeEmitter, player.rotationChangeEmitter]),
})

export const GiftOfTheWildTargets = InputHelpers.makeSpecOptionsNumberInput<Spec.SpecFeralDruid>({
	fieldName: 'giftOfTheWildTargets',
	label: 'GotW Targets',
	labelTooltip: 'Number of targets to assume hit by Gift of the Wild when computing its Omen of Clarity proc chance (relevant for Flowerweaving). Defaults to 30 (25-man raid + pets). Leave at 0 or 30 to use the default.',
})

function ShouldShowAdvParamST(player: Player<Spec.SpecFeralDruid>): boolean {
	let rot = player.getSimpleRotation();
	return rot.manualParams && rot.rotationType == AplType.SingleTarget;
}

function ShouldShowAdvParamAoe(player: Player<Spec.SpecFeralDruid>): boolean {
	let rot = player.getSimpleRotation();
	return rot.manualParams && rot.rotationType == AplType.Aoe;
}

export const FeralDruidRotationConfig = {
	inputs: [
		InputHelpers.makeRotationEnumInput<Spec.SpecFeralDruid, AplType>({
			fieldName: 'rotationType',
			label: 'Type',
			values: [
				{ name: 'Single Target', value: AplType.SingleTarget },
				{ name: 'AOE', value: AplType.Aoe },
			],
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecFeralDruid>({
			fieldName: 'prePopOoc',
			label: 'Pre-pop Clearcasting',
			labelTooltip: 'Start fight with clearcasting',
			showWhen: (player: Player<Spec.SpecFeralDruid>) => player.getTalents().omenOfClarity,
			changeEmitter: (player: Player<Spec.SpecFeralDruid>) => TypedEvent.onAny([player.rotationChangeEmitter, player.talentsChangeEmitter]),
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecFeralDruid>({
			fieldName: 'prePopBerserk',
			label: 'Pre-pop Berserk',
			labelTooltip: 'Pre pop berserk 1 sec before fight',
			showWhen: (player: Player<Spec.SpecFeralDruid>) => player.getTalents().berserk,
			changeEmitter: (player: Player<Spec.SpecFeralDruid>) => TypedEvent.onAny([player.rotationChangeEmitter, player.talentsChangeEmitter]),
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecFeralDruid>({
			fieldName: 'manualParams',
			label: 'Manual Advanced Parameters',
			labelTooltip: 'Manually specify advanced parameters, otherwise will use preset defaults',
		}),
		InputHelpers.makeRotationNumberInput<Spec.SpecFeralDruid>({
			fieldName: 'maxFfDelay',
			label: 'Max FF Delay',
			labelTooltip: 'Max allowed delay to wait for ff to come off CD in seconds',
			float: true,
			positive: true,
			showWhen: (player: Player<Spec.SpecFeralDruid>) => player.getSimpleRotation().manualParams,
		}),
		InputHelpers.makeRotationNumberInput<Spec.SpecFeralDruid>({
			fieldName: 'minRoarOffset',
			label: 'Roar Offset',
			labelTooltip: 'Targeted offset in Rip/Roar timings',
			showWhen: ShouldShowAdvParamST,
		}),
		InputHelpers.makeRotationNumberInput<Spec.SpecFeralDruid>({
			fieldName: 'ripLeeway',
			label: 'Rip Leeway',
			labelTooltip: 'Rip leeway when determining roar clips',
			showWhen: ShouldShowAdvParamST,
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecFeralDruid>({
			fieldName: 'useRake',
			label: 'Use Rake',
			labelTooltip: 'Use rake during rotation',
			showWhen: ShouldShowAdvParamST,
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecFeralDruid>({
			fieldName: 'useBite',
			label: 'Bite during rotation',
			labelTooltip: 'Use bite during rotation rather than just at end',
			showWhen: ShouldShowAdvParamST,
		}),
		InputHelpers.makeRotationNumberInput<Spec.SpecFeralDruid>({
			fieldName: 'biteTime',
			label: 'Bite Time',
			labelTooltip: 'Min seconds on Rip/Roar to bite',
			showWhen: (player: Player<Spec.SpecFeralDruid>) =>
				ShouldShowAdvParamST(player) && player.getSimpleRotation().useBite == true && player.getSimpleRotation().biteModeType == BiteModeType.Emperical,
		}),
		InputHelpers.makeRotationBooleanInput<Spec.SpecFeralDruid>({
			fieldName: 'flowerWeave',
			label: 'Flower Weave',
			labelTooltip: 'Fish for clearcasting during rotation with gotw',
			showWhen: ShouldShowAdvParamAoe,
		}),
		InputHelpers.makeRotationNumberInput<Spec.SpecFeralDruid>({
			extraCssClasses: ['used-in-apl'],
			fieldName: 'raidTargets',
			label: 'GotW Raid Targets',
			labelTooltip: 'Raid size to assume for clearcast proc chance (can include pets as well, so 25 man raid potentically can be ~30)',
			showWhen: (player: Player<Spec.SpecFeralDruid>) => player.aplRotation.type != APLRotation_Type.TypeSimple || (ShouldShowAdvParamAoe(player) && player.getSimpleRotation().flowerWeave == true),
		}),
		// Can be uncommented if/when analytical bite mode is added
		//InputHelpers.makeRotationEnumInput<Spec.SpecFeralDruid, BiteModeType>({
		//	fieldName: 'biteModeType',
		//	label: 'Bite Mode',
		//	labelTooltip: 'Underlying "Bite logic" to use',
		//	values: [
		//		{ name: 'Emperical', value: BiteModeType.Emperical },
		//	],
		//	showWhen: (player: Player<Spec.SpecFeralDruid>) => player.getSimpleRotation().useBite == true
		//}),
		InputHelpers.makeRotationNumberInput<Spec.SpecFeralDruid>({
			fieldName: 'hotUptime',
			label: 'Revitalize Hot Uptime',
			labelTooltip: 'Hot uptime percentage to assume when theorizing energy gains',
			percent: true,
			showWhen: (player: Player<Spec.SpecFeralDruid>) => player.getSimpleRotation().useBite == true && player.getSimpleRotation().biteModeType == BiteModeType.Analytical,
		}),
	],
};
