import {
	Class,
	Spec,
} from '../../proto/common.js';

import {
	APLAction,

	APLActionCastSpell,
	APLActionChannelSpell,
	APLActionMultidot,
	APLActionMultishield,
	APLActionMultihot,
	APLActionAutocastOtherCooldowns,

	APLActionWait,
	APLActionGroupReference,
	APLActionWaitUntil,
	APLActionSchedule,

	APLActionSequence,
	APLActionResetSequence,
	APLActionStrictSequence,

	APLActionChangeTarget,
	APLActionActivateAura,
	APLActionCancelAura,
	APLActionResetSwing,
	APLActionRestartAttack,
	APLActionStartAttack,
	APLActionStopAttack,
	APLActionStopAttackUntil,
	APLActionTriggerICD,
	APLActionItemSwap,
	APLActionItemSwap_SwapSet as ItemSwapSet,
	APLActionRelicSwap,
	APLActionRelicSwap_SwapSet as RelicSwapSet,
	APLActionMetaGemSwap,
	APLActionMetaGemSwap_Target as MetaGemSwapTarget,
	APLActionMove,
	APLActionMoveDuration,
	APLActionCustomRotation,
	APLActionCatOptimalRotationAction,

	APLValue,
} from '../../proto/apl.js';

import { isHealingSpec } from '../../proto_utils/utils.js';
import { EventID } from '../../typed_event.js';
import { itemSwapEnabledSpecs, relicSwapEnabledSpecs } from '../../individual_sim_ui.js';
import { Input, InputConfig } from '../input.js';
import { Player } from '../../player.js';
import { TextDropdownPicker } from '../dropdown_picker.js';
import { ListItemPickerConfig, ListPicker } from '../list_picker.js';
import { FeralDruid_Rotation_AplType } from '../../proto/druid.js';
import { HunterAction, HunterActionWeave } from '../../proto/hunter.js';
import { WarlockAction, WarlockActionPetAttack, WarlockActionPetPassive, WarlockProcDemonicPact } from '../../proto/warlock.js';

import * as AplHelpers from './apl_helpers.js';
import * as AplValues from './apl_values.js';

export interface APLActionPickerConfig extends InputConfig<Player<any>, APLAction> {
}

export type APLActionKind = APLAction['action']['oneofKind'];
type APLActionImplStruct<F extends APLActionKind> = Extract<APLAction['action'], {oneofKind: F}>;
type APLActionImplTypesUnion = {
	[f in NonNullable<APLActionKind>]: f extends keyof APLActionImplStruct<f> ? APLActionImplStruct<f>[f] : never;
};
export type APLActionImplType = APLActionImplTypesUnion[NonNullable<APLActionKind>]|undefined;

export class APLActionPicker extends Input<Player<any>, APLAction> {

	private kindPicker: TextDropdownPicker<Player<any>, APLActionKind>;

	private readonly actionDiv: HTMLElement;
	private currentKind: APLActionKind;
	private actionPicker: Input<Player<any>, any> | null;

	private readonly conditionPicker: AplValues.APLValuePicker;

	constructor(parent: HTMLElement, player: Player<any>, config: APLActionPickerConfig) {
		super(parent, 'apl-action-picker-root', player, config);

		this.conditionPicker = new AplValues.APLValuePicker(this.rootElem, this.modObject, {
			label: 'If:',
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: (player: Player<any>) => this.getSourceValue()?.condition,
			setValue: (eventID: EventID, player: Player<any>, newValue: APLValue | undefined) => {
				const srcVal = this.getSourceValue();
				if (srcVal) {
					srcVal.condition = newValue;
					player.rotationChangeEmitter.emit(eventID);
				} else {
					this.setSourceValue(eventID, APLAction.create({
						condition: newValue,
					}));
				}
			},
		});
		this.conditionPicker.rootElem.classList.add('apl-action-condition', 'apl-priority-list-only');

		this.actionDiv = document.createElement('div');
		this.actionDiv.classList.add('apl-action-picker-action');
		this.rootElem.appendChild(this.actionDiv);

		const isPrepull = this.rootElem.closest('.apl-prepull-action-picker') != null;

		const allActionKinds = (Object.keys(actionKindFactories) as Array<NonNullable<APLActionKind>>)
			.filter(actionKind => actionKindFactories[actionKind].includeIf?.(player, isPrepull) ?? true);

		this.kindPicker = new TextDropdownPicker(this.actionDiv, player, {
			defaultLabel: 'Action',
			values: allActionKinds
				.map(actionKind => {
					const factory = actionKindFactories[actionKind];
					return {
						value: actionKind,
						label: factory.label,
						submenu: factory.submenu,
						tooltip: factory.fullDescription ? `<p>${factory.shortDescription}</p> ${factory.fullDescription}` : factory.shortDescription,
					};
				}),
			equals: (a, b) => a == b,
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: (player: Player<any>) => this.getSourceValue()?.action.oneofKind,
			setValue: (eventID: EventID, player: Player<any>, newKind: APLActionKind) => {
				const sourceValue = this.getSourceValue();
				const oldKind = sourceValue?.action.oneofKind;
				if (oldKind == newKind) {
					return;
				}

				if (newKind) {
					const factory = actionKindFactories[newKind];
					let newSourceValue = this.makeAPLAction(newKind, factory.newValue());
					if (sourceValue) {
						// Some pre-fill logic when swapping kinds.
						if (oldKind && this.actionPicker) {
							if (newKind == 'sequence') {
								if (sourceValue.action.oneofKind == 'strictSequence') {
									(newSourceValue.action as APLActionImplStruct<'sequence'>).sequence.actions = sourceValue.action.strictSequence.actions;
								} else {
									(newSourceValue.action as APLActionImplStruct<'sequence'>).sequence.actions = [this.makeAPLAction(oldKind, this.actionPicker.getInputValue())];
								}
							} else if (newKind == 'strictSequence') {
								if (sourceValue.action.oneofKind == 'sequence') {
									(newSourceValue.action as APLActionImplStruct<'strictSequence'>).strictSequence.actions = sourceValue.action.sequence.actions;
								} else {
									(newSourceValue.action as APLActionImplStruct<'strictSequence'>).strictSequence.actions = [this.makeAPLAction(oldKind, this.actionPicker.getInputValue())];
								}
							} else if (sourceValue.action.oneofKind == 'sequence' && sourceValue.action.sequence.actions?.[0]?.action.oneofKind == newKind) {
								newSourceValue = sourceValue.action.sequence.actions[0];
							} else if (sourceValue.action.oneofKind == 'strictSequence' && sourceValue.action.strictSequence.actions?.[0]?.action.oneofKind == newKind) {
								newSourceValue = sourceValue.action.strictSequence.actions[0];
							}
						}
					}
					if (sourceValue) {
						sourceValue.action = newSourceValue.action;
					} else {
						this.setSourceValue(eventID, newSourceValue);
					}
				} else {
					sourceValue.action = {
						oneofKind: newKind,
					};
				}
				player.rotationChangeEmitter.emit(eventID);
			},
		});

		this.currentKind = undefined;
		this.actionPicker = null;

		this.init();
	}

	getInputElem(): HTMLElement | null {
		return this.rootElem;
	}

	getInputValue(): APLAction {
		const actionKind = this.kindPicker.getInputValue();
		return APLAction.create({
			condition: this.conditionPicker.getInputValue(),
			action: {
				oneofKind: actionKind,
				...((() => {
					const val: any = {};
					if (actionKind && this.actionPicker) {
						val[actionKind] = this.actionPicker.getInputValue();
					}
					return val;
				})()),
			},
		})
	}

	setInputValue(newValue: APLAction) {
		if (!newValue) {
			return;
		}

		this.conditionPicker.setInputValue(newValue.condition || APLValue.create());

		const newActionKind = newValue.action.oneofKind;
		this.updateActionPicker(newActionKind);

		if (newActionKind) {
			this.actionPicker!.setInputValue((newValue.action as any)[newActionKind]);
		}
	}

	private makeAPLAction<K extends NonNullable<APLActionKind>>(kind: K, implVal: APLActionImplTypesUnion[K]): APLAction {
		if (!kind) {
			return APLAction.create();
		}
		const obj: any = { oneofKind: kind };
		obj[kind] = implVal;
		return APLAction.create({action: obj});
	}

	private updateActionPicker(newActionKind: APLActionKind) {
		const actionKind = this.currentKind;
		if (newActionKind == actionKind) {
			return;
		}
		this.currentKind = newActionKind;

		if (this.actionPicker) {
			this.actionPicker.rootElem.remove();
			this.actionPicker = null;
		}

		if (!newActionKind) {
			return;
		}

		this.kindPicker.setInputValue(newActionKind);

		const factory = actionKindFactories[newActionKind];
		this.actionPicker = factory.factory(this.actionDiv, this.modObject, {
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: () => (this.getSourceValue()?.action as any)?.[newActionKind] || factory.newValue(),
			setValue: (eventID: EventID, player: Player<any>, newValue: any) => {
				const sourceValue = this.getSourceValue();
				if (sourceValue) {
					(sourceValue?.action as any)[newActionKind] = newValue;
				}
				player.rotationChangeEmitter.emit(eventID);
			},
		});
		this.actionPicker.rootElem.classList.add('apl-action-' + newActionKind);
	}
}

type ActionKindConfig<T> = {
	label: string,
	submenu?: Array<string>,
	shortDescription: string,
	fullDescription?: string,
	includeIf?: (player: Player<any>, isPrepull: boolean) => boolean,
	newValue: () => T,
	factory: (parent: HTMLElement, player: Player<any>, config: InputConfig<Player<any>, T>) => Input<Player<any>, T>,
};

function itemSwapSetFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => ItemSwapSet.Swap1,
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'None',
			equals: (a, b) => a == b,
			values: [
				{ value: ItemSwapSet.Main, label: 'Main' },
				{ value: ItemSwapSet.Swap1, label: 'Swapped' },
				{ value: ItemSwapSet.Swap2, label: 'Swapped 2' },
			],
		}),
	};
}

function relicSwapSetFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => RelicSwapSet.Swap1,
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'None',
			equals: (a, b) => a == b,
			values: [
				{ value: RelicSwapSet.Main, label: 'Main' },
				{ value: RelicSwapSet.Swap1, label: 'Swapped' },
			],
		}),
	};
}

function metaGemSwapTargetFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => MetaGemSwapTarget.Weave,
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'None',
			equals: (a, b) => a == b,
			values: [
				{ value: MetaGemSwapTarget.Main, label: 'Main Meta' },
				{ value: MetaGemSwapTarget.Weave, label: 'Swapped Meta' },
			],
		}),
	};
}

// Never Queued, shown only for specs with an Input Delay setting.
function neverQueuedFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	const base = AplHelpers.booleanFieldConfig(field, 'Never Queued', {
		labelTooltip: 'Can\'t be queued at a GCD end (e.g. a shapeshift): with an Input Delay set, it goes off one Input Delay after the rotation picks it. If the rotation was waiting for it anyway, it goes off after just the one Input Delay.',
	});
	return {
		...base,
		factory: (parent, player, config, getParentValue) => {
			const picker = base.factory(parent, player, config, getParentValue);
			if (!AplValues.inputDelaySpecs.includes(player.spec)) {
				picker.rootElem.style.display = 'none';
			}
			return picker;
		},
	};
}

function actionFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: APLValue.create,
		factory: (parent, player, config) => new APLActionPicker(parent, player, config),
	};
}

function actionListFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => [],
		factory: (parent, player, config) => new ListPicker<Player<any>, APLAction>(parent, player, {
			...config,
			// Override setValue to replace undefined elements with default messages.
			setValue: (eventID: EventID, player: Player<any>, newValue: Array<APLAction>) => {
				config.setValue(eventID, player, newValue.map(val => val || APLAction.create()));
			},
			itemLabel: 'Action',
			newItem: APLAction.create,
			copyItem: (oldValue: APLAction) => oldValue ? APLAction.clone(oldValue) : oldValue,
			newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLAction>, index: number, config: ListItemPickerConfig<Player<any>, APLAction>) => new APLActionPicker(parent, player, config),
			allowedActions: ['create', 'delete', 'move'],
			actions: {
				create: {
					useIcon: true,
				}
			}
		}),
	};
}


function warlockPetCommandFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => ({ oneofKind: 'petAttack', petAttack: WarlockActionPetAttack.create() }),
		// The dropdown's value type must match the field type (the WarlockAction
		// 'action' oneof wrapper), because TextDropdownPicker has no source<->value
		// projection (V == T). Using projected primitives (e.g. the oneofKind
		// string) works for live edits but breaks on reload, because the parent
		// APLPickerBuilder round-trips the raw wrapper object through
		// setInputValue/getInputValue - it wouldn't match a string option and the
		// picker would collapse to the default. So the option values ARE wrappers,
		// compared by oneofKind, and we rely on the framework's getValue/setValue.
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'Attack',
			equals: (a, b) => a?.oneofKind == b?.oneofKind,
			values: [
				{ value: { oneofKind: 'petAttack', petAttack: WarlockActionPetAttack.create() }, label: 'Attack' },
				{ value: { oneofKind: 'petPassive', petPassive: WarlockActionPetPassive.create() }, label: 'Passive' },
			],
		}),
	};
}

function hunterWeaveMeleeFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => ({ oneofKind: 'weave', weave: HunterActionWeave.create({ melee: true }) }),
		// The dropdown value type must match the field type (the HunterAction
		// 'action' oneof wrapper) so it round-trips through the parent
		// APLPickerBuilder on reload - see warlockPetCommandFieldConfig for the
		// full explanation. Projecting to a bare bool broke persistence: on
		// refresh both weave actions collapsed to the default.
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'Ranged',
			equals: (a, b) => a?.weave?.melee == b?.weave?.melee,
			values: [
				{ value: { oneofKind: 'weave', weave: HunterActionWeave.create({ melee: true }) }, label: 'Melee' },
				{ value: { oneofKind: 'weave', weave: HunterActionWeave.create({ melee: false }) }, label: 'Ranged' },
			],
		}),
	};
}

function inputBuilder<T>(config: {
	label: string,
	submenu?: Array<string>,
	shortDescription: string,
	fullDescription?: string,
	includeIf?: (player: Player<any>, isPrepull: boolean) => boolean,
	newValue: () => T,
	fields: Array<AplHelpers.APLPickerBuilderFieldConfig<T, any>>,
}): ActionKindConfig<T> {
	return {
		label: config.label,
		submenu: config.submenu,
		shortDescription: config.shortDescription,
		fullDescription: config.fullDescription,
		includeIf: config.includeIf,
		newValue: config.newValue,
		factory: AplHelpers.aplInputBuilder(config.newValue, config.fields),
	};
}

const actionKindFactories: {[f in NonNullable<APLActionKind>]: ActionKindConfig<APLActionImplTypesUnion[f]>} = {
	['castSpell']: inputBuilder({
		label: 'Cast',
		shortDescription: 'Casts the spell if possible, i.e. resource/cooldown/GCD/etc requirements are all met.',
		newValue: APLActionCastSpell.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
			AplHelpers.unitFieldConfig('target', 'targets'),
			neverQueuedFieldConfig('neverQueued'),
		],
	}),
	['multidot']: inputBuilder({
		label: 'Multi Dot',
		submenu: ['Casting'],
		shortDescription: 'Keeps a DoT active on multiple targets by casting the specified spell.',
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: () => APLActionMultidot.create({
			maxDots: 3,
			maxOverlap: {
				value: {
					oneofKind: 'const',
					const: {
						val: '0ms',
					},
				},
			},
		}),
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'dot_spells', ''),
			AplHelpers.numberFieldConfig('maxDots', false, {
				label: 'Max Dots',
				labelTooltip: 'Maximum number of DoTs to simultaneously apply.',
			}),
			AplValues.valueFieldConfig('maxOverlap', {
				label: 'Overlap',
				labelTooltip: 'Maximum amount of time before a DoT expires when it may be refreshed.',
			}),
		],
	}),
	['multihot']: inputBuilder({
		label: 'Multi HoT',
		submenu: ['Casting'],
		shortDescription: 'Casts a HoT on the most hurt raid member (of the chosen scope) who is missing at least the given health and lacks your HoT (healer sims).',
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull && isHealingSpec(player.spec),
		newValue: () => APLActionMultihot.create({
			maxOverlap: {
				value: {
					oneofKind: 'const',
					const: {
						val: '0ms',
					},
				},
			},
			minMissingHealth: {
				value: {
					oneofKind: 'const',
					const: {
						val: '1000',
					},
				},
			},
		}),
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
			AplValues.valueFieldConfig('maxOverlap', {
				label: 'Overlap',
				labelTooltip: 'Maximum amount of time before a HoT expires when it may be refreshed.',
			}),
			AplValues.valueFieldConfig('minMissingHealth', {
				label: 'Min Missing',
				labelTooltip: 'Only targets missing at least this much health (heals being cast at them counted). 0 also covers targets at full health, to blanket the raid.',
			}),
			AplHelpers.multihotScopeFieldConfig('scope'),
		],
	}),
	['multishield']: inputBuilder({
		label: 'Multi Shield',
		submenu: ['Casting'],
		shortDescription: 'Keeps a Shield active on multiple targets by casting the specified spell.',
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull && isHealingSpec(player.spec),
		newValue: () => APLActionMultishield.create({
			maxShields: 3,
			maxOverlap: {
				value: {
					oneofKind: 'const',
					const: {
						val: '0ms',
					},
				},
			},
		}),
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'shield_spells', ''),
			AplHelpers.numberFieldConfig('maxShields', false, {
				label: 'Max Shields',
				labelTooltip: 'Maximum number of Shields to simultaneously apply. In healer sims 0 means no cap.',
			}),
			AplHelpers.multihotScopeFieldConfig('scope'),
			AplValues.valueFieldConfig('maxOverlap', {
				label: 'Overlap',
				labelTooltip: 'Maximum amount of time before a Shield expires when it may be refreshed.',
			}),
		],
	}),
	['channelSpell']: inputBuilder({
		label: 'Channel',
		submenu: ['Casting'],
		shortDescription: 'Channels the spell if possible, i.e. resource/cooldown/GCD/etc requirements are all met.',
		fullDescription: `
			<p>The difference between channeling a spell vs casting the spell is that channels can be interrupted. If the <b>Interrupt If</b> parameter is empty, this action is equivalent to <b>Cast</b>.</p>
			<p>The channel will be interrupted only if all of the following are true:</p>
			<ul>
				<li>Immediately following a tick of the channel</li>
				<li>The <b>Interrupt If</b> condition evaluates to <b>True</b></li>
				<li>Another action in the APL list is available</li>
			</ul>
			<p>Note that if you simply want to allow other actions to interrupt the channel, set <b>Interrupt If</b> to <b>True</b>.</p>
		`,
		newValue: () => APLActionChannelSpell.create({
			interruptIf: {
				value: {
					oneofKind: 'gcdIsReady',
					gcdIsReady: {},
				}
			},
		}),
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'channel_spells', ''),
			AplHelpers.unitFieldConfig('target', 'targets'),
			AplValues.valueFieldConfig('interruptIf', {
				label: 'Interrupt If',
				labelTooltip: 'Condition which must be true to allow the channel to be interrupted.',
			}),
			AplHelpers.booleanFieldConfig('allowRecast', 'Recast', {
				labelTooltip: 'If checked, interrupts of this channel will recast the spell.',
			}),
		],
	}),
	['autocastOtherCooldowns']: inputBuilder({
		label: 'Autocast Other Cooldowns',
		submenu: ['Casting'],
		shortDescription: 'Auto-casts cooldowns as soon as they are ready.',
		fullDescription: `
			<ul>
				<li>Does not auto-cast cooldowns which are already controlled by other actions in the priority list.</li>
				<li>Cooldowns are usually cast immediately upon becoming ready, but there are some basic smart checks in place, e.g. don't use Mana CDs when near full mana.</li>
			</ul>
		`,
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: APLActionAutocastOtherCooldowns.create,
		fields: [],
	}),
	['wait']: inputBuilder({
		label: 'Wait',
		submenu: ['Timing'],
		shortDescription: 'Pauses all APL actions for a specified amount of time.',
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: () => APLActionWait.create({
			duration: {
				value: {
					oneofKind: 'const',
					const: {
						val: '1000ms',
					},
				},
			},
		}),
		fields: [
			AplValues.valueFieldConfig('duration'),
		],
	}),
	['waitUntil']: inputBuilder({
		label: 'Wait Until',
		submenu: ['Timing'],
		shortDescription: 'Pauses all APL actions until the specified condition is <b>True</b>.',
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: () => APLActionWaitUntil.create(),
		fields: [
			AplValues.valueFieldConfig('condition'),
		],
	}),
	['schedule']: inputBuilder({
		label: 'Scheduled Action',
		submenu: ['Timing'],
		shortDescription: 'Executes the inner action once at each specified timing.',
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: () => APLActionSchedule.create({
			schedule: '0s, 60s',
			innerAction: {
				action: {oneofKind: 'castSpell', castSpell: APLActionCastSpell.create()},
			},
		}),
		fields: [
			AplHelpers.stringFieldConfig('schedule', {
				label: 'Do At',
				labelTooltip: 'Comma-separated list of timings. The inner action will be performed once at each timing.',
			}),
			actionFieldConfig('innerAction'),
		],
	}),
	['groupReference']: inputBuilder({
		label: 'Group Reference',
		shortDescription: 'Runs the first ready action of an action group (Action Groups tab), as if the group\'s actions were written out here.',
		fullDescription: `
			<p>Use the <b>name</b> field to refer to the group. Under <b>Variables</b> you can give the group's variables other values for this reference only.</p>
		`,
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: APLActionGroupReference.create,
		fields: [
			AplHelpers.stringFieldConfig('groupName', {
				labelTooltip: 'Name of the action group, as written in the Action Groups tab.',
			}),
			AplValues.variableListFieldConfig('variables', {
				label: 'Variables',
				labelTooltip: 'Optional: values for the group\'s variables, for this reference only.',
			}),
		],
	}),
	['sequence']: inputBuilder({
		label: 'Sequence',
		submenu: ['Sequences'],
		shortDescription: 'A list of sub-actions to execute in the specified order.',
		fullDescription: `
			<p>Once one of the sub-actions has been performed, the next sub-action will not necessarily be immediately executed next. The system will restart at the beginning of the whole actions list (not the sequence). If the sequence is executed again, it will perform the next sub-action.</p>
			<p>When all actions have been performed, the sequence does NOT automatically reset; instead, it will be skipped from now on. Use the <b>Reset Sequence</b> action to reset it, if desired.</p>
		`,
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: APLActionSequence.create,
		fields: [
			AplHelpers.stringFieldConfig('name'),
			actionListFieldConfig('actions'),
		],
	}),
	['resetSequence']: inputBuilder({
		label: 'Reset Sequence',
		submenu: ['Sequences'],
		shortDescription: 'Restarts a sequence, so that the next time it executes it will perform its first sub-action.',
		fullDescription: `
			<p>Use the <b>name</b> field to refer to the sequence to be reset. The desired sequence must have the same (non-empty) value for its <b>name</b>.</p>
		`,
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: APLActionResetSequence.create,
		fields: [
			AplHelpers.stringFieldConfig('sequenceName'),
		],
	}),
	['strictSequence']: inputBuilder({
		label: 'Strict Sequence',
		submenu: ['Sequences'],
		shortDescription: 'Like a regular <b>Sequence</b>, except all sub-actions are executed immediately after each other and the sequence resets automatically upon completion.',
		fullDescription: `
			<p>Strict Sequences do not begin unless ALL sub-actions are ready.</p>
		`,
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: APLActionStrictSequence.create,
		fields: [
			actionListFieldConfig('actions'),
		],
	}),
	['changeTarget']: inputBuilder({
		label: 'Change Target',
		submenu: ['Misc'],
		shortDescription: 'Sets the current target, which is the target of auto attacks and most casts by default.',
		newValue: () => APLActionChangeTarget.create(),
		fields: [
			AplHelpers.unitFieldConfig('newTarget', 'targets'),
		],
	}),
	['activateAura']: inputBuilder({
		label: 'Activate Aura',
		submenu: ['Misc'],
		shortDescription: 'Activates an aura',
		//includeIf: (player: Player<any>, isPrepull: boolean) => isPrepull,
		newValue: () => APLActionActivateAura.create(),
		fields: [
			AplHelpers.actionIdFieldConfig('auraId', 'auras'),
		],
	}),
	['cancelAura']: inputBuilder({
		label: 'Cancel Aura',
		submenu: ['Misc'],
		shortDescription: 'Deactivates an aura, equivalent to /cancelaura.',
		newValue: () => APLActionCancelAura.create(),
		fields: [
			AplHelpers.actionIdFieldConfig('auraId', 'auras'),
		],
	}),
	['resetSwing']: inputBuilder({
		label: 'Reset Swing',
		submenu: ['Misc'],
		shortDescription: 'Resets the swing timer, equivalent to spells resetting the swing timer or other weaving effects that reset swing.',
		newValue: () => APLActionResetSwing.create(),
		fields: [],
	}),
	['restartAttack']: inputBuilder({
		label: 'Sync/Desync Macro',
		submenu: ['Misc'],
		shortDescription: 'One press of the sync/desync macro (<b>/tar player, /targetlasttarget, /startattack</b>): the off hand\'s next swing moves to half a swing from now (unless it is already due later), the main hand is untouched, and a queued Heroic Strike or Cleave is cancelled. Your Heroic Strike / Cleave lines are checked right after the press, so they can queue it again for that swing if their conditions allow.',
		fullDescription: `
		<p>Measured on Warmane. A press only delays the off hand, never brings it forward, so it does nothing in the first half of the off hand's swing.</p>
		<p>To desync same-speed weapons, press when both hands are about to land together: the main hand swings on time and the off hand half a swing later. Keeping the condition true over several moments holds the off hand back, like spamming the macro.</p>
		<p>To sync them, press at the main hand's halfway point while the off hand is still due before the main hand: the off hand then lands together with the main hand. If the off hand lands early in the main hand's swing, press once right before that off-hand swing first, then again at the halfway point.</p>
		<p>Each press shows as <b>Sync/Desync Macro</b> in the timeline.</p>
		<p>Sync/Desync Macro lines are also checked right before every melee swing and at the halfway point of every main-hand swing (nothing else in the rotation is), so a condition like <b>Time To Next Auto (Melee) &lt;= 100ms</b> catches the swing that is about to land. 100ms is a realistic press with a swing timer; pressing a bit early only shortens the gap between the hands by that much.</p>
		`,
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: () => APLActionRestartAttack.create(),
		fields: [],
	}),
	['stopAttack']: inputBuilder({
		label: 'Stop Attack',
		submenu: ['Misc'],
		shortDescription: 'Stops auto attacks for the duration, equivalent to /stopattack. Nothing else restarts them before the duration is over (not even shapeshifting into Cat or Bear Form), except a <b>Start Attack</b>. The swing timer keeps running, so a swing that comes due while stopped goes out as soon as attacks restart. A Stop Attack used while another is running extends it.',
		newValue: () => APLActionStopAttack.create({
			duration: {
				value: {
					oneofKind: 'const',
					const: {
						val: '1500ms',
					},
				},
			},
		}),
		fields: [
			AplValues.valueFieldConfig('duration'),
		],
	}),
	['startAttack']: inputBuilder({
		label: 'Start Attack',
		submenu: ['Misc'],
		shortDescription: 'Turns auto attacks back on, equivalent to /startattack, ending a running <b>Stop Attack</b>. Only used while auto attacks are off.',
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: () => APLActionStartAttack.create(),
		fields: [],
	}),
	['stopAttackUntil']: inputBuilder({
		label: 'Stop Attack Until',
		submenu: ['Misc'],
		shortDescription: 'Pauses all auto-attacks until the specified condition is <b>True</b>.',
		includeIf: (player: Player<any>, isPrepull: boolean) => !isPrepull,
		newValue: () => APLActionStopAttackUntil.create(),
		fields: [
			AplValues.valueFieldConfig('condition'),
		],
	}),
	['triggerIcd']: inputBuilder({
		label: 'Trigger ICD',
		submenu: ['Misc'],
		shortDescription: 'Triggers an aura\'s ICD, putting it on cooldown. Example usage would be to desync an ICD cooldown before combat starts.',
		includeIf: (player: Player<any>, isPrepull: boolean) => isPrepull,
		newValue: () => APLActionTriggerICD.create(),
		fields: [
			AplHelpers.actionIdFieldConfig('auraId', 'icd_auras'),
		],
	}),
	['itemSwap']: inputBuilder({
		label: 'Item Swap',
		submenu: ['Misc'],
		shortDescription: 'Swaps items, using the swap set specified in Settings.',
		includeIf: (player: Player<any>, isPrepull: boolean) => itemSwapEnabledSpecs.includes(player.spec),
		newValue: () => APLActionItemSwap.create(),
		fields: [
			itemSwapSetFieldConfig('swapSet'),
		],
	}),
	['relicSwap']: inputBuilder({
		label: 'Ranged Slot Swap',
		submenu: ['Misc'],
		shortDescription: 'Swaps the ranged slot item (idol/libram/totem/sigil), using the ranged slot swap set specified in Settings.',
		includeIf: (player: Player<any>, isPrepull: boolean) => relicSwapEnabledSpecs.includes(player.spec),
		newValue: () => APLActionRelicSwap.create(),
		fields: [
			relicSwapSetFieldConfig('swapSet'),
		],
	}),
	['metaGemSwap']: inputBuilder({
		label: 'Meta Gem Swap',
		submenu: ['Misc'],
		shortDescription: 'Swaps meta gem, using the swap set specified in Settings.',
		fullDescription: `
		<p>Using this action anywhere (prepull or priority list) disables the auto gem swap behaviour and hands the decision of when to weave to the APL.</p>
		`,
		newValue: () => APLActionMetaGemSwap.create(),
		fields: [
			metaGemSwapTargetFieldConfig('target'),
		],
	}),
	['move']: inputBuilder({
		label: 'Move',
		submenu: ['Misc'],
		shortDescription: 'Starts moving to the desired range from the target (7 yards/second). Hardcasts and channels are not possible while moving, and auto attacks stop / resume as you leave / enter their range.',
		newValue: () => APLActionMove.create(),
		fields: [
			AplValues.valueFieldConfig('rangeFromTarget', {
				label: 'to Range',
				labelTooltip: 'Desired range from target, in yards.',
			}),
		],
	}),
	['moveDuration']: inputBuilder({
		label: 'Move Duration',
		submenu: ['Misc'],
		shortDescription: 'Moves for the given duration without changing the range from the target (e.g. dodging a void zone). Hardcasts and channels are not possible while moving.',
		newValue: () => APLActionMoveDuration.create(),
		fields: [
			AplValues.valueFieldConfig('duration', {
				label: 'Duration',
				labelTooltip: 'Amount of time the character should move.',
			}),
		],
	}),

	['customRotation']: inputBuilder({
		label: 'Custom Rotation',
		//submenu: ['Misc'],
		shortDescription: 'INTERNAL ONLY',
		includeIf: (player: Player<any>, isPrepull: boolean) => false, // Never show this, because its internal only.
		newValue: () => APLActionCustomRotation.create(),
		fields: [
		],
	}),

	// Class/spec specific actions
	['catOptimalRotationAction']: inputBuilder({
		label: 'Optimal Rotation Action',
		submenu: ['Feral Druid'],
		shortDescription: 'Executes optimized Feral DPS rotation using hardcoded legacy algorithm.',
		includeIf: (player: Player<any>, isPrepull: boolean) => player.spec == Spec.SpecFeralDruid,
		newValue: () => APLActionCatOptimalRotationAction.create({
			rotationType: FeralDruid_Rotation_AplType.SingleTarget,
			manualParams: true,
			maxFfDelay: 0.1,
			minRoarOffset: 25.0,
			ripLeeway: 4,
			useRake: true,
			useBite: true,
			biteTime: 4.0,
			flowerWeave: false,
		}),
		fields: [
			AplHelpers.rotationTypeFieldConfig('rotationType'),
			AplHelpers.booleanFieldConfig('manualParams', 'Manual Advanced Parameters', {
				'labelTooltip': 'Manually specify advanced parameters, otherwise will use preset defaults.',
			}),
			AplHelpers.numberFieldConfig('maxFfDelay', true, {
				'label': 'Max FF Delay',
				'labelTooltip': 'Max allowed FF delay to fit in damage casts. Ignored if not using manual advanced parameters.',
			}),
			AplHelpers.numberFieldConfig('minRoarOffset', true, {
				'label': 'Roar Offset',
				'labelTooltip': 'Targeted offset in Rip/Roar timings. Ignored for AOE rotation or if not using manual advanced parameters.',
			}),
			AplHelpers.numberFieldConfig('ripLeeway', false, {
				'label': 'Rip Leeway',
				'labelTooltip': 'Rip leeway when optimizing Roar clips. Ignored for AOE rotation or if not using manual advanced parameters.',
			}),
			AplHelpers.booleanFieldConfig('useRake', 'Use Rake', {
				'labelTooltip': 'Use Rake during rotation. Ignored for AOE rotation or if not using manual advanced parameters.',
			}),
			AplHelpers.booleanFieldConfig('useBite', 'Bite during rotation', {
				'labelTooltip': 'Use Bite during rotation rather than exclusively at end of fight. Ignored for AOE rotation or if not using manual advanced parameters.',
			}),
			AplHelpers.numberFieldConfig('biteTime', true, {
				'label': 'Bite Time',
				'labelTooltip': 'Min seconds remaining on Rip/Roar to allow a Bite. Ignored if not Biting during rotation.',
			}),
			AplHelpers.booleanFieldConfig('flowerWeave', 'Flower Weave', {
				'labelTooltip': 'Fish for Clearcasting procs with Gift of the Wild. Always on for the AOE rotation. Also enabled by the Flowerweaving option in Settings.',
			}),
			AplHelpers.booleanFieldConfig('flowerWeaveNoStopAttack', 'Flower Weave without /stopattack', {
				'labelTooltip': 'Keep auto-attacking while casting Gift of the Wild: the pending swing lands in caster form with your weapon. Combine with Idol Weave to reset the slow weapon timer on returning to Cat Form.',
			}),
			AplHelpers.booleanFieldConfig('idolWeave', 'Idol Weave', {
				'labelTooltip': 'Swap idols when shifting back into Cat Form to reset the swing timer, adding a 200ms delay to the shift GCD. Also enabled by the Idolweaving option in Settings.',
			}),
		],
	}),
	['hunterAction']: inputBuilder({
		label: 'Melee Weave',
		submenu: ['Hunter'],
		shortDescription: 'Executes melee weaving rotation using APL',
		includeIf: (player: Player<any>) => player.spec == Spec.SpecHunter,
		newValue: () => HunterAction.create({
			action: {
				oneofKind: 'weave',
				weave: HunterActionWeave.create({ melee: true }),
			},
		}),
		fields: [
			// Use 'action' here to target the oneof wrapper field
			hunterWeaveMeleeFieldConfig('action'),
		],
	}),
	['warlockAction']: inputBuilder({
		label: 'Pet Command',
		submenu: ['Warlock'],
		shortDescription: 'Sends the (already-summoned) demon to <b>Attack</b> or <b>Passive</b>. While passive the pet stays summoned but drives no Demonic Pact procs. If the rotation contains this action the pet starts the encounter not attacking.',
		includeIf: (player: Player<any>) => player.spec == Spec.SpecWarlock,
		newValue: () => WarlockAction.create({
			action: {
				oneofKind: 'petAttack',
				petAttack: WarlockActionPetAttack.create(),
			},
		}),
		fields: [
			// Use 'action' here to target the oneof wrapper field
			warlockPetCommandFieldConfig('action'),
		],
	}),
	['warlockProcDemonicPact']: inputBuilder({
		label: 'Proc Demonic Pact',
		submenu: ['Warlock'],
		shortDescription: 'Forces a Demonic Pact proc: snapshots the warlock\'s current spell power at the time of the proc and consumes the 20s ICD (Can only fire when DP ICD is ready.)',
		includeIf: (player: Player<any>) => player.spec == Spec.SpecWarlock,
		newValue: () => WarlockProcDemonicPact.create(),
		fields: [],
	}),
};
