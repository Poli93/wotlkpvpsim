import {
	Class,
	Spec,
	Stat,
} from '../../proto/common.js';

import {
	ShamanTotems_TotemType as TotemType,
} from '../../proto/shaman.js';

import {
	APLValue,
	APLValueAnd,
	APLValueOr,
	APLValueNot,
	APLValueCompare,
	APLValueCompare_ComparisonOperator as ComparisonOperator,
	APLValueMath,
	APLValueMath_MathOperator as MathOperator,
	APLValueMax,
	APLValueMin,
	APLValueConst,
	APLValueCurrentTime,
	APLValueCurrentTimePercent,
	APLValueRemainingTime,
	APLValueRemainingTimePercent,
	APLValueIsExecutePhase,
	APLValueIsExecutePhase_ExecutePhaseThreshold as ExecutePhaseThreshold,
	APLValueCurrentHealth,
	APLValueCurrentHealthPercent,
	APLValueMissingHealth,
	APLValueHurtUnitCount,
	APLValueNearbyHurtCount,
	APLValueTimeToNextDamage,
	APLValueCurrentMana,
	APLValueCurrentManaPercent,
	APLValueCurrentRage,
	APLValueCurrentEnergy,
	APLValueMaxEnergy,
	APLValueTimeToMaxEnergy,
	APLValueCurrentComboPoints,
	APLValueCurrentRunicPower,
	APLValueCurrentRuneCount,
	APLValueCurrentRuneDeath,
	APLValueCurrentRuneActive,
	APLValueCurrentNonDeathRuneCount,
	APLValueRuneSlotCooldown,
	APLValueRuneGrace,
	APLValueRuneSlotGrace,
	APLValueGCDIsReady,
	APLValueGCDTimeToReady,
	APLValueAutoTimeToNext,
	APLValueAutoSwingSpeed,
	APLValueSpellCanCast,
	APLValueSpellIsReady,
	APLValueSpellTimeToReady,
	APLValueSpellCastTime,
	APLValueSpellGCDHastedDuration,
	APLValueSpellTravelTime,
	APLValueSpellCPM,
	APLValueSpellIsChanneling,
	APLValueSpellChanneledTicks,
	APLValueSpellCurrentCost,
	APLValueSpellExpectedDamage,
	APLValueChannelClipDelay,
	APLValueFrontOfTarget,
	APLValueUnitIsMoving,
	APLValueDistanceFromTarget,
	APLValueAuraIsActive,
	APLValueAuraIsActiveWithReactionTime,
	APLValueAuraRemainingTime,
	APLValueAuraNumStacks,
	APLValueAuraInternalCooldown,
	APLValueAuraICDIsReadyWithReactionTime,
	APLValueAuraShouldRefresh,
	APLValueAuraDuration,
	APLValueAuraActiveTime,
	APLValueAuraIsKnown,
	APLValueAnyItemStatProcsActive,
	APLValueItemProcsMinRemainingICD,
	APLValueDotIsActive,
	APLValueDotRemainingTime,
	APLValueDotBaseDuration,
	APLValueHostileBatchPeriod,
	APLValueInputDelay,
	APLValueCatRipMaxRemainingTime,
	APLValueCatShiftEnergyCap,
	APLValueCatIdolweaveEnabled,
	APLValueVariableRef,
	APLValueVariable,
	APLValueFloor,
	APLValueEnergyRegenPerSecond,
	APLValueSpellBaseCost,
	APLValueSpellFullCooldown,
	APLValueDruidBleedIsActive,
	APLValueSequenceIsComplete,
	APLValueSequenceIsReady,
	APLValueSequenceTimeToReady,
	APLValueRuneCooldown,
	APLValueNextRuneCooldown,
	APLValueNumberTargets,
	APLValueTotemRemainingTime,
	APLValueCatExcessEnergy,
	APLValueRogueExcessEnergy,
	APLValueWarlockShouldRecastDrainSoul,
	APLValueWarlockShouldRefreshCorruption,
	APLValueCatNewSavageRoarDuration,
	APLValueBossSpellTimeToReady,
	APLValueBossSpellIsCasting,
	APLValueAutoTimeToNext_AutoType,
} from '../../proto/apl.js';

import { EventID } from '../../typed_event.js';
import { isHealingSpec } from '../../proto_utils/utils.js';
import { Input, InputConfig } from '../input.js';
import { Player } from '../../player.js';
import { TextDropdownPicker, TextDropdownValueConfig } from '../dropdown_picker.js';
import { ListItemPickerConfig, ListPicker } from '../list_picker.js';
import { AdaptiveStringPicker } from '../string_picker.js';
import { ActionId } from '../../proto_utils/action_id.js';

import * as AplHelpers from './apl_helpers.js';

// Specs with an Input Delay setting: only they show the Input Delay value and the Never Queued
// option of Cast. The delay is 0 for every other spec.
export const inputDelaySpecs: Array<Spec> = [Spec.SpecFeralDruid];

export interface APLValuePickerConfig extends InputConfig<Player<any>, APLValue | undefined> {
}

export type APLValueKind = APLValue['value']['oneofKind'];
export type APLValueImplStruct<F extends APLValueKind> = Extract<APLValue['value'], {oneofKind: F}>;
type APLValueImplTypesUnion = {
	[f in NonNullable<APLValueKind>]: f extends keyof APLValueImplStruct<f> ? APLValueImplStruct<f>[f] : never;
};
export type APLValueImplType = APLValueImplTypesUnion[NonNullable<APLValueKind>]|undefined;

export class APLValuePicker extends Input<Player<any>, APLValue | undefined> {

	private kindPicker: TextDropdownPicker<Player<any>, APLValueKind>;

	private currentKind: APLValueKind;
	private valuePicker: Input<Player<any>, any> | null;

	constructor(parent: HTMLElement, player: Player<any>, config: APLValuePickerConfig) {
		super(parent, 'apl-value-picker-root', player, config);

		const isPrepull = this.rootElem.closest('.apl-prepull-action-picker') != null;

		const allValueKinds = (Object.keys(valueKindFactories) as Array<NonNullable<APLValueKind>>)
			.filter(valueKind => valueKindFactories[valueKind].includeIf?.(player, isPrepull) ?? true);

		this.kindPicker = new TextDropdownPicker(this.rootElem, player, {
			defaultLabel: 'No Condition',
			values: [{
				value: undefined,
				label: '<None>',
			} as TextDropdownValueConfig<APLValueKind>].concat(allValueKinds.map(kind => {
				const factory = valueKindFactories[kind];
				return {
					value: kind,
					label: factory.label,
					submenu: factory.submenu,
					tooltip: factory.fullDescription ? `<p>${factory.shortDescription}</p> ${factory.fullDescription}` : factory.shortDescription,
				};
			})),
			equals: (a, b) => a == b,
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: (_player: Player<any>) => this.getSourceValue()?.value.oneofKind,
			setValue: (eventID: EventID, player: Player<any>, newKind: APLValueKind) => {
				const sourceValue = this.getSourceValue();
				const oldKind = sourceValue?.value.oneofKind;
				if (oldKind == newKind) {
					return;
				}

				if (newKind) {
					const factory = valueKindFactories[newKind];
					let newSourceValue = this.makeAPLValue(newKind, factory.newValue());
					if (sourceValue) {
						// Some pre-fill logic when swapping kinds.
						if (oldKind && this.valuePicker) {
							if (newKind == 'not') {
								(newSourceValue.value as APLValueImplStruct<'not'>).not.val = this.makeAPLValue(oldKind, this.valuePicker.getInputValue());
							} else if (sourceValue.value.oneofKind == 'not' && sourceValue.value.not.val?.value.oneofKind == newKind) {
								newSourceValue = sourceValue.value.not.val;
							} else if (newKind == 'and') {
								if (sourceValue.value.oneofKind == 'or') {
									(newSourceValue.value as APLValueImplStruct<'and'>).and.vals = sourceValue.value.or.vals;
								} else {
									(newSourceValue.value as APLValueImplStruct<'and'>).and.vals = [this.makeAPLValue(oldKind, this.valuePicker.getInputValue())];
								}
							} else if (newKind == 'or') {
								if (sourceValue.value.oneofKind == 'and') {
									(newSourceValue.value as APLValueImplStruct<'or'>).or.vals = sourceValue.value.and.vals;
								} else {
									(newSourceValue.value as APLValueImplStruct<'or'>).or.vals = [this.makeAPLValue(oldKind, this.valuePicker.getInputValue())];
								}
							} else if (newKind == 'min') {
								if (sourceValue.value.oneofKind == 'max') {
									(newSourceValue.value as APLValueImplStruct<'min'>).min.vals = sourceValue.value.max.vals;
								} else {
									(newSourceValue.value as APLValueImplStruct<'min'>).min.vals = [this.makeAPLValue(oldKind, this.valuePicker.getInputValue())];
								}
							} else if (newKind == 'max') {
								if (sourceValue.value.oneofKind == 'min') {
									(newSourceValue.value as APLValueImplStruct<'max'>).max.vals = sourceValue.value.min.vals;
								} else {
									(newSourceValue.value as APLValueImplStruct<'max'>).max.vals = [this.makeAPLValue(oldKind, this.valuePicker.getInputValue())];
								}
							} else if (sourceValue.value.oneofKind == 'and' && sourceValue.value.and.vals?.[0]?.value.oneofKind == newKind) {
								newSourceValue = sourceValue.value.and.vals[0];
							} else if (sourceValue.value.oneofKind == 'or' && sourceValue.value.or.vals?.[0]?.value.oneofKind == newKind) {
								newSourceValue = sourceValue.value.or.vals[0];
							} else if (sourceValue.value.oneofKind == 'min' && sourceValue.value.min.vals?.[0]?.value.oneofKind == newKind) {
								newSourceValue = sourceValue.value.min.vals[0];
							} else if (sourceValue.value.oneofKind == 'max' && sourceValue.value.max.vals?.[0]?.value.oneofKind == newKind) {
								newSourceValue = sourceValue.value.max.vals[0];
							} else if (newKind == 'cmp') {
								(newSourceValue.value as APLValueImplStruct<'cmp'>).cmp.lhs = this.makeAPLValue(oldKind, this.valuePicker.getInputValue());
							}
						}
					}
					if (sourceValue) {
						sourceValue.value = newSourceValue.value;
					} else {
						this.setSourceValue(eventID, newSourceValue);
					}
				} else {
					this.setSourceValue(eventID, undefined);
				}
				player.rotationChangeEmitter.emit(eventID);
			},
		});

		this.currentKind = undefined;
		this.valuePicker = null;

		this.init();
	}

	getInputElem(): HTMLElement | null {
		return this.rootElem;
	}

	getInputValue(): APLValue | undefined {
		const kind = this.kindPicker.getInputValue();
		if (!kind) {
			return undefined;
		} else {
			return APLValue.create({
				value: {
					oneofKind: kind,
					...((() => {
						const val: any = {};
						if (kind && this.valuePicker) {
							val[kind] = this.valuePicker.getInputValue();
						}
						return val;
					})()),
				},
			})
		}
	}

	setInputValue(newValue: APLValue | undefined) {
		const newKind = newValue?.value.oneofKind;
		this.updateValuePicker(newKind);

		if (newKind && newValue) {
			this.valuePicker!.setInputValue((newValue.value as any)[newKind]);
		}
	}

	private makeAPLValue<K extends NonNullable<APLValueKind>>(kind: K, implVal: APLValueImplTypesUnion[K]): APLValue {
		if (!kind) {
			return APLValue.create();
		}
		const obj: any = { oneofKind: kind };
		obj[kind] = implVal;
		return APLValue.create({value: obj});
	}

	private updateValuePicker(newKind: APLValueKind) {
		const oldKind = this.currentKind;
		if (newKind == oldKind) {
			return;
		}
		this.currentKind = newKind;

		if (this.valuePicker) {
			this.valuePicker.rootElem.remove();
			this.valuePicker = null;
		}

		if (!newKind) {
			return;
		}

		this.kindPicker.setInputValue(newKind);

		const factory = valueKindFactories[newKind];
		this.valuePicker = factory.factory(this.rootElem, this.modObject, {
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: () => {
				const sourceVal = this.getSourceValue();
				return sourceVal ? (sourceVal.value as any)[newKind] || factory.newValue() : factory.newValue();
			},
			setValue: (eventID: EventID, player: Player<any>, newValue: any) => {
				const sourceVal = this.getSourceValue();
				if (sourceVal) {
					(sourceVal.value as any)[newKind] = newValue;
				}
				player.rotationChangeEmitter.emit(eventID);
			},
		});
	}
}

type ValueKindConfig<T> = {
	label: string,
	submenu?: Array<string>,
	shortDescription: string,
	fullDescription?: string,
	newValue: () => T,
	includeIf?: (player: Player<any>, isPrepull: boolean) => boolean,
	factory: (parent: HTMLElement, player: Player<any>, config: InputConfig<Player<any>, T>) => Input<Player<any>, T>,
};

function comparisonOperatorFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => ComparisonOperator.OpEq,
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'None',
			equals: (a, b) => a == b,
			values: [
				{ value: ComparisonOperator.OpEq, label: '==' },
				{ value: ComparisonOperator.OpNe, label: '!=' },
				{ value: ComparisonOperator.OpGe, label: '>=' },
				{ value: ComparisonOperator.OpGt, label: '>' },
				{ value: ComparisonOperator.OpLe, label: '<=' },
				{ value: ComparisonOperator.OpLt, label: '<' },
			],
		}),
	};
}

function mathOperatorFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => MathOperator.OpAdd,
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'None',
			equals: (a, b) => a == b,
			values: [
				{ value: MathOperator.OpAdd, label: '+' },
				{ value: MathOperator.OpSub, label: '-' },
				{ value: MathOperator.OpMul, label: '*' },
				{ value: MathOperator.OpDiv, label: '/' },
			],
		}),
	};
}

function executePhaseThresholdFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => ExecutePhaseThreshold.E20,
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'None',
			equals: (a, b) => a == b,
			values: [
				{ value: ExecutePhaseThreshold.E20, label: '20%' },
				{ value: ExecutePhaseThreshold.E25, label: '25%' },
				{ value: ExecutePhaseThreshold.E35, label: '35%' },
			],
		}),
	};
}

function totemTypeFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => TotemType.Water,
		factory: (parent, player, config) => new TextDropdownPicker(parent, player, {
			...config,
			defaultLabel: 'None',
			equals: (a, b) => a == b,
			values: [
				{ value: TotemType.Earth, label: 'Earth' },
				{ value: TotemType.Air, label: 'Air' },
				{ value: TotemType.Fire, label: 'Fire' },
				{ value: TotemType.Water, label: 'Water' },
			],
		}),
	};
}

export function valueFieldConfig(field: string, options?: Partial<AplHelpers.APLPickerBuilderFieldConfig<any, any>>): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: APLValue.create,
		factory: (parent, player, config) => new APLValuePicker(parent, player, config),
		...(options || {}),
	};
}

// One named variable: a name and a value. Shown on one line as "name = formula"; the value's
// editor opens with the edit button, so long lists of variables stay readable.
export class APLVariablePicker extends Input<Player<any>, APLValueVariable> {
	private readonly player: Player<any>;

	private readonly namePicker: Input<Player<any>, string>;
	// Built the first time the editor opens: a big APL has dozens of variables.
	private valuePicker: APLValuePicker | null = null;
	private readonly summaryElem: HTMLElement;
	private readonly editorElem: HTMLElement;
	private readonly toggleIcon: HTMLElement;

	private getItem(): APLValueVariable {
		return this.getSourceValue() || APLValueVariable.create();
	}

	constructor(parent: HTMLElement, player: Player<any>, config: ListItemPickerConfig<Player<any>, APLValueVariable>) {
		super(parent, 'apl-variable-item-root', player, config);
		this.player = player;

		this.namePicker = new AdaptiveStringPicker(this.rootElem, this.player, {
			extraCssClasses: ['apl-variable-name'],
			changedEvent: () => this.player.rotationChangeEmitter,
			getValue: () => this.getItem().name,
			setValue: (eventID: EventID, player: Player<any>, newValue: string) => {
				this.getItem().name = newValue;
				this.player.rotationChangeEmitter.emit(eventID);
			},
			inline: true,
		});
		(this.namePicker.getInputElem() as HTMLElement).title = 'Refer to this variable from any action with the Variable value and this name.';

		this.summaryElem = document.createElement('span');
		this.summaryElem.classList.add('apl-variable-summary');
		this.rootElem.appendChild(this.summaryElem);

		const toggleElem = ListPicker.makeActionElem('apl-variable-edit', 'fa-pen');
		this.toggleIcon = toggleElem.childNodes[0] as HTMLElement;
		toggleElem.title = 'Edit the value';
		this.rootElem.appendChild(toggleElem);

		this.editorElem = document.createElement('div');
		this.editorElem.classList.add('apl-variable-editor');
		this.editorElem.style.display = 'none';
		this.rootElem.appendChild(this.editorElem);

		const editing = () => this.editorElem.style.display != 'none';
		const showEditor = (show: boolean) => {
			if (show && !this.valuePicker) {
				this.valuePicker = new APLValuePicker(this.editorElem, this.player, {
					changedEvent: () => this.player.rotationChangeEmitter,
					getValue: () => this.getItem().value,
					setValue: (eventID: EventID, player: Player<any>, newValue: APLValue | undefined) => {
						this.getItem().value = newValue;
						this.player.rotationChangeEmitter.emit(eventID);
					},
				});
			}
			this.editorElem.style.display = show ? '' : 'none';
			this.summaryElem.style.display = show ? 'none' : '';
			this.toggleIcon.classList.toggle('fa-pen', !show);
			this.toggleIcon.classList.toggle('fa-check', show);
			toggleElem.title = show ? 'Done' : 'Edit the value';
		};
		toggleElem.addEventListener('click', () => showEditor(!editing()));
		this.summaryElem.addEventListener('click', () => showEditor(true));

		this.init();
		this.updateSummary();
		this.player.rotationChangeEmitter.on(() => this.updateSummary());
	}

	private async updateSummary() {
		const text = await describeAPLValue(this.getItem().value);
		this.summaryElem.textContent = `= ${text}`;
		this.summaryElem.title = text;
	}

	getInputElem(): HTMLElement | null {
		return this.rootElem;
	}

	getInputValue(): APLValueVariable {
		return APLValueVariable.create({
			name: this.namePicker.getInputValue(),
			value: this.valuePicker ? this.valuePicker.getInputValue() : this.getItem().value,
		});
	}

	setInputValue(newValue: APLValueVariable) {
		if (!newValue) {
			return;
		}
		this.namePicker.setInputValue(newValue.name);
		this.valuePicker?.setInputValue(newValue.value);
	}
}

const compareOps: Record<number, string> = { 1: '=', 2: '≠', 3: '<', 4: '≤', 5: '>', 6: '≥' };
const mathOps: Record<number, string> = { 1: '+', 2: '−', 3: '×', 4: '÷' };

// A one-line, readable form of a value, e.g. "Furor Cap − 5" or
// "Dot Remaining Time (Lacerate) < 3s and not Clearcasting". Spell/aura names come from the
// item database.
export async function describeAPLValue(value: APLValue | undefined): Promise<string> {
	const v = value?.value;
	if (!v || !v.oneofKind) {
		return '?';
	}
	const all = async (vals: Array<APLValue>, wrapKind: string, sep: string) =>
		(await Promise.all(vals.map(async inner => {
			const text = await describeAPLValue(inner);
			return inner.value.oneofKind == wrapKind ? `(${text})` : text;
		}))).join(sep);

	switch (v.oneofKind) {
		case 'const':
			return v.const.val;
		case 'variableRef':
			return v.variableRef.name || '?';
		case 'and':
			return await all(v.and.vals, 'or', ' and ');
		case 'or':
			return await all(v.or.vals, 'and', ' or ');
		case 'not': {
			const inner = v.not.val?.value.oneofKind;
			const text = await describeAPLValue(v.not.val);
			return inner == 'variableRef' || inner == 'const' ? `not ${text}` : `not (${text})`;
		}
		case 'cmp':
			return `${await describeAPLValue(v.cmp.lhs)} ${compareOps[v.cmp.op] || '?'} ${await describeAPLValue(v.cmp.rhs)}`;
		case 'math': {
			const side = async (x: APLValue | undefined) => {
				const text = await describeAPLValue(x);
				return x?.value.oneofKind == 'math' ? `(${text})` : text;
			};
			return `${await side(v.math.lhs)} ${mathOps[v.math.op] || '?'} ${await side(v.math.rhs)}`;
		}
		case 'min':
			return `min(${await all(v.min.vals, '', ', ')})`;
		case 'max':
			return `max(${await all(v.max.vals, '', ', ')})`;
		case 'floor':
			return `round down(${await describeAPLValue(v.floor.val)})`;
	}

	const label = (valueKindFactories as any)[v.oneofKind]?.label || v.oneofKind;
	const fields = (v as any)[v.oneofKind] || {};
	const names: Array<string> = [];
	for (const key of ['spellId', 'auraId']) {
		if (fields[key]) {
			try {
				const id = await ActionId.fromProto(fields[key]).fill();
				names.push(id.name || id.toString());
			} catch {
				names.push('?');
			}
		}
	}
	return names.length ? `${label} (${names.join(', ')})` : label;
}

// A list of variables, for actions that set variables (Group Reference).
export function variableListFieldConfig(field: string, options?: Partial<AplHelpers.APLPickerBuilderFieldConfig<any, any>>): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => [],
		factory: (parent, player, config) => new ListPicker<Player<any>, APLValueVariable>(parent, player, {
			...config,
			itemLabel: 'Variable',
			newItem: () => APLValueVariable.create({ name: '' }),
			copyItem: (oldValue: APLValueVariable) => APLValueVariable.clone(oldValue),
			newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLValueVariable>, index: number, config: ListItemPickerConfig<Player<any>, APLValueVariable>) => new APLVariablePicker(parent, player, config),
			allowedActions: ['create', 'delete', 'move'],
			actions: {
				create: {
					useIcon: true,
				},
			},
		}),
		...(options || {}),
	};
}

export function valueListFieldConfig(field: string): AplHelpers.APLPickerBuilderFieldConfig<any, any> {
	return {
		field: field,
		newValue: () => [],
		factory: (parent, player, config) => new ListPicker<Player<any>, APLValue | undefined>(parent, player, {
			...config,
			// Override setValue to replace undefined elements with default messages.
			setValue: (eventID: EventID, player: Player<any>, newValue: Array<APLValue | undefined>) => {
				config.setValue(eventID, player, newValue.map(val => val || APLValue.create()));
			},
			itemLabel: 'Value',
			newItem: APLValue.create,
			copyItem: (oldValue: APLValue | undefined) => oldValue ? APLValue.clone(oldValue) : oldValue,
			newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLValue | undefined>, index: number, config: ListItemPickerConfig<Player<any>, APLValue | undefined>) => new APLValuePicker(parent, player, config),
			allowedActions: ['create', 'delete'],
			actions: {
				create: {
					useIcon: true,
				},
			},
		}),
	};
}

function inputBuilder<T extends APLValueImplType>(config: {
	label: string,
	submenu?: Array<string>,
	shortDescription: string,
	fullDescription?: string,
	newValue: () => T,
	includeIf?: (player: Player<any>, isPrepull: boolean) => boolean,
	fields: Array<AplHelpers.APLPickerBuilderFieldConfig<T, keyof T>>,
}): ValueKindConfig<T> {
	return {
		label: config.label,
		submenu: config.submenu,
		shortDescription: config.shortDescription,
		fullDescription: config.fullDescription,
		newValue: config.newValue,
		includeIf: config.includeIf,
		factory: AplHelpers.aplInputBuilder(config.newValue, config.fields),
	};
}

const valueKindFactories: {[f in NonNullable<APLValueKind>]: ValueKindConfig<APLValueImplTypesUnion[f]>} = {
	// Operators
	'const': inputBuilder({
		label: 'Const',
		shortDescription: 'A fixed value.',
		fullDescription: `
		<p>
			Examples:
			<ul>
				<li><b>Number:</b> '123', '0.5', '-10'</li>
				<li><b>Time:</b> '100ms', '5s', '3m'</li>
				<li><b>Percentage:</b> '30%'</li>
			</ul>
		</p>
		`,
		newValue: APLValueConst.create,
		fields: [
			AplHelpers.stringFieldConfig('val'),
		],
	}),
	'cmp': inputBuilder({
		label: 'Compare',
		submenu: ['Logic'],
		shortDescription: 'Compares two values.',
		newValue: APLValueCompare.create,
		fields: [
			valueFieldConfig('lhs'),
			comparisonOperatorFieldConfig('op'),
			valueFieldConfig('rhs'),
		],
	}),
	'math': inputBuilder({
		label: 'Math',
		submenu: ['Logic'],
		shortDescription: 'Do basic math on two values.',
		newValue: APLValueMath.create,
		fields: [
			valueFieldConfig('lhs'),
			mathOperatorFieldConfig('op'),
			valueFieldConfig('rhs'),
		],
	}),
	'max': inputBuilder({
		label: 'Max',
		submenu: ['Logic'],
		shortDescription: 'Returns the largest value among the subvalues.',
		newValue: APLValueMax.create,
		fields: [
			valueListFieldConfig('vals'),
		],
	}),
	'min': inputBuilder({
		label: 'Min',
		submenu: ['Logic'],
		shortDescription: 'Returns the smallest value among the subvalues.',
		newValue: APLValueMin.create,
		fields: [
			valueListFieldConfig('vals'),
		],
	}),
	'and': inputBuilder({
		label: 'All of',
		submenu: ['Logic'],
		shortDescription: 'Returns <b>True</b> if all of the sub-values are <b>True</b>, otherwise <b>False</b>',
		newValue: APLValueAnd.create,
		fields: [
			valueListFieldConfig('vals'),
		],
	}),
	'or': inputBuilder({
		label: 'Any of',
		submenu: ['Logic'],
		shortDescription: 'Returns <b>True</b> if any of the sub-values are <b>True</b>, otherwise <b>False</b>',
		newValue: APLValueOr.create,
		fields: [
			valueListFieldConfig('vals'),
		],
	}),
	'not': inputBuilder({
		label: 'Not',
		submenu: ['Logic'],
		shortDescription: 'Returns the opposite of the inner value, i.e. <b>True</b> if the value is <b>False</b> and vice-versa.',
		newValue: APLValueNot.create,
		fields: [
			valueFieldConfig('val'),
		],
	}),
	'variableRef': inputBuilder({
		label: 'Variable',
		submenu: ['Logic'],
		shortDescription: 'The value of a variable from the Variables list, by name. Define a condition or number once there and use it in any action.',
		newValue: APLValueVariableRef.create,
		fields: [
			AplHelpers.stringFieldConfig('name', {
				labelTooltip: 'Name of the variable, as written in the Variables list.',
			}),
		],
	}),
	'floor': inputBuilder({
		label: 'Round Down',
		submenu: ['Math'],
		shortDescription: 'Rounds a number down to a whole number (a time: down to whole seconds).',
		newValue: APLValueFloor.create,
		fields: [
			valueFieldConfig('val'),
		],
	}),

	// Encounter
	'currentTime': inputBuilder({
		label: 'Current Time',
		submenu: ['Encounter'],
		shortDescription: 'Elapsed time of the current sim iteration.',
		newValue: APLValueCurrentTime.create,
		fields: [],
	}),
	'currentTimePercent': inputBuilder({
		label: 'Current Time (%)',
		submenu: ['Encounter'],
		shortDescription: 'Elapsed time of the current sim iteration, as a percentage.',
		newValue: APLValueCurrentTimePercent.create,
		fields: [],
	}),
	'remainingTime': inputBuilder({
		label: 'Remaining Time',
		submenu: ['Encounter'],
		shortDescription: 'Elapsed time of the remaining sim iteration.',
		newValue: APLValueRemainingTime.create,
		fields: [],
	}),
	'hostileBatchPeriod': inputBuilder({
		label: 'Hostile Batch Period',
		submenu: ['Encounter'],
		shortDescription: 'Period of the server\'s hostile batch, or 0 when batching is off. Effects on enemies (e.g. a DoT refresh) land on the next batch step, up to one period after the cast.',
		newValue: APLValueHostileBatchPeriod.create,
		fields: [],
	}),
	'inputDelay': inputBuilder({
		label: 'Input Delay',
		submenu: ['Encounter'],
		shortDescription: 'The player\'s average Input Delay (between its min and max), or 0 when it\'s off. Every GCD spell goes off about this long after it becomes possible, since nothing is queued at a GCD end. Use it to plan around the delay, e.g. leave Energy room for it.',
		includeIf: (player: Player<any>, _isPrepull: boolean) => inputDelaySpecs.includes(player.spec),
		newValue: APLValueInputDelay.create,
		fields: [],
	}),
	'remainingTimePercent': inputBuilder({
		label: 'Remaining Time (%)',
		submenu: ['Encounter'],
		shortDescription: 'Elapsed time of the remaining sim iteration, as a percentage.',
		newValue: APLValueRemainingTimePercent.create,
		fields: [],
	}),
	'isExecutePhase': inputBuilder({
		label: 'Is Execute Phase',
		submenu: ['Encounter'],
		shortDescription: '<b>True</b> if the encounter is in Execute Phase, meaning the target\'s health is less than the given threshold, otherwise <b>False</b>.',
		newValue: APLValueIsExecutePhase.create,
		fields: [
			executePhaseThresholdFieldConfig('threshold'),
		],
	}),
	'numberTargets': inputBuilder({
		label: 'Number of Targets',
		submenu: ['Encounter'],
		shortDescription: 'Count of targets that can be hit right now. Targets that come and go, like the Val\'kyrs of the Lich King\'s Phase 2, only count while they are in reach.',
		newValue: APLValueNumberTargets.create,
		fields: [],
	}),
	'frontOfTarget': inputBuilder({
		label: 'Front of Target',
		submenu: ['Encounter'],
		shortDescription: '<b>True</b> if facing from of target',
		newValue: APLValueFrontOfTarget.create,
		fields: [],
	}),

	// Movement
	'unitIsMoving': inputBuilder({
		label: 'Is Moving',
		submenu: ['Movement'],
		shortDescription: '<b>True</b> while the unit is moving (see the Move / Move Duration actions).',
		newValue: APLValueUnitIsMoving.create,
		fields: [AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources')],
	}),
	'distanceFromTarget': inputBuilder({
		label: 'Distance From Target',
		submenu: ['Movement'],
		shortDescription: 'Current distance from the target, in yards. Updates continuously while moving.',
		newValue: APLValueDistanceFromTarget.create,
		fields: [AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources')],
	}),

	// Boss
	'bossSpellIsCasting': inputBuilder({
		label: 'Spell is Casting',
		submenu: ['Boss'],
		shortDescription: '',
		newValue: APLValueBossSpellIsCasting.create,
		fields: [
			AplHelpers.unitFieldConfig('targetUnit', 'targets'),
			AplHelpers.actionIdFieldConfig('spellId', 'non_instant_spells', 'targetUnit', 'currentTarget'),
		]
	}),
	'bossSpellTimeToReady': inputBuilder({
		label: 'Spell Time to Ready',
		submenu: ['Boss'],
		shortDescription: '',
		newValue: APLValueBossSpellTimeToReady.create,
		fields: [
			AplHelpers.unitFieldConfig('targetUnit', 'targets'),
			AplHelpers.actionIdFieldConfig('spellId', 'spells', 'targetUnit', 'currentTarget'),
		]
	}),

	// Resources
	'currentHealth': inputBuilder({
		label: 'Health',
		submenu: ['Resources'],
		shortDescription: 'Amount of currently available Health.',
		newValue: APLValueCurrentHealth.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
		],
	}),
	'currentHealthPercent': inputBuilder({
		label: 'Health (%)',
		submenu: ['Resources'],
		shortDescription: 'Amount of currently available Health, as a percentage.',
		newValue: APLValueCurrentHealthPercent.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
		],
	}),
	'missingHealth': inputBuilder({
		label: 'Missing Health',
		submenu: ['Resources'],
		shortDescription: 'Max Health minus current Health of a unit, e.g. Most Hurt or a tank (healer sims).',
		includeIf: (player: Player<any>, _isPrepull: boolean) => isHealingSpec(player.spec),
		newValue: APLValueMissingHealth.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
		],
	}),
	'hurtUnitCount': inputBuilder({
		label: 'Hurt Units',
		submenu: ['Resources'],
		shortDescription: 'How many raid members are below a health percent (healer sims), e.g. to pick an AoE heal.',
		includeIf: (player: Player<any>, _isPrepull: boolean) => isHealingSpec(player.spec),
		newValue: () => APLValueHurtUnitCount.create({ healthPercent: 80 }),
		fields: [
			AplHelpers.numberFieldConfig('healthPercent', true, {
				label: 'Below %',
				labelTooltip: 'Counts raid members below this health percent.',
			}),
			AplHelpers.booleanFieldConfig('partyOnly', 'Party Only', {
				labelTooltip: 'Only count your own party (Prayer of Healing, Chain Heal on your group, ...).',
			}),
		],
	}),
	'nearbyHurtCount': inputBuilder({
		label: 'Nearby Hurt',
		submenu: ['Resources'],
		shortDescription: 'How many raid members stand within a radius of a unit (itself included) and are hurt (healer sims): an AoE heal on a lone target is wasted, use a single-target heal then.',
		includeIf: (player: Player<any>, _isPrepull: boolean) => isHealingSpec(player.spec),
		newValue: () => APLValueNearbyHurtCount.create({ radiusYards: 15 }),
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.numberFieldConfig('radiusYards', true, {
				label: 'Radius (yd)',
				labelTooltip: 'Chain Heal jumps 12.5 yd; Wild Growth and Circle of Healing reach 15 yd. 0 means 15.',
			}),
			AplHelpers.numberFieldConfig('healthPercent', true, {
				label: 'Below %',
				labelTooltip: 'Only count raid members below this health percent. 0 counts any missing health.',
			}),
		],
	}),
	'timeToNextDamage': inputBuilder({
		label: 'Time to Next Damage',
		submenu: ['Encounter'],
		shortDescription: 'Time until the next scheduled damage hits a part of the raid, like a boss timer (healer sims): start a heal or shield so it lands as the damage does. Random-target hits don\'t count.',
		includeIf: (player: Player<any>, _isPrepull: boolean) => isHealingSpec(player.spec),
		newValue: APLValueTimeToNextDamage.create,
		fields: [AplHelpers.timeToNextDamageGroupFieldConfig('group')],
	}),
	'currentMana': inputBuilder({
		label: 'Mana',
		submenu: ['Resources'],
		shortDescription: 'Amount of currently available Mana.',
		newValue: APLValueCurrentMana.create,
		fields: [],
	}),
	'currentManaPercent': inputBuilder({
		label: 'Mana (%)',
		submenu: ['Resources'],
		shortDescription: 'Amount of currently available Mana, as a percentage.',
		newValue: APLValueCurrentManaPercent.create,
		fields: [],
	}),
	'currentRage': inputBuilder({
		label: 'Rage',
		submenu: ['Resources'],
		shortDescription: 'Amount of currently available Rage.',
		newValue: APLValueCurrentRage.create,
		fields: [],
	}),
	'currentEnergy': inputBuilder({
		label: 'Energy',
		submenu: ['Resources'],
		shortDescription: 'Amount of currently available Energy.',
		newValue: APLValueCurrentEnergy.create,
		fields: [],
	}),
	'energyRegenPerSecond': inputBuilder({
		label: 'Energy Regen Per Second',
		submenu: ['Resources'],
		shortDescription: 'Energy regenerated per second, including the average energy from Combat Potency.',
		newValue: APLValueEnergyRegenPerSecond.create,
		fields: [],
	}),
	'maxEnergy': inputBuilder({
		label: 'Max Energy',
		submenu: ['Resources'],
		shortDescription: 'Maximum Energy, including talents and glyphs such as Vigor.',
		newValue: APLValueMaxEnergy.create,
		fields: [],
	}),
	'timeToMaxEnergy': inputBuilder({
		label: 'Time to Max Energy',
		submenu: ['Resources'],
		shortDescription: 'Expected time until Energy is full at the current regen rate, including the average energy from Combat Potency. <b>0</b> if Energy is already full.',
		newValue: APLValueTimeToMaxEnergy.create,
		fields: [],
	}),
	'currentComboPoints': inputBuilder({
		label: 'Combo Points',
		submenu: ['Resources'],
		shortDescription: 'Amount of Combo Points on the current target.',
		newValue: APLValueCurrentComboPoints.create,
		fields: [],
	}),
	'currentRunicPower': inputBuilder({
		label: 'Runic Power',
		submenu: ['Resources'],
		shortDescription: 'Amount of currently available Runic Power.',
		newValue: APLValueCurrentRunicPower.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [],
	}),

	// Resources Rune
	'currentRuneCount': inputBuilder({
		label: 'Num Runes',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Amount of currently available Runes of certain type including Death.',
		newValue: APLValueCurrentRuneCount.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeTypeFieldConfig('runeType', true),
		],
	}),
	'currentNonDeathRuneCount': inputBuilder({
		label: 'Num Non Death Runes',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Amount of currently available Runes of certain type ignoring Death',
		newValue: APLValueCurrentNonDeathRuneCount.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeTypeFieldConfig('runeType', false),
		],
	}),
	'currentRuneActive': inputBuilder({
		label: 'Rune Is Ready',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Is the rune of a certain slot currently available.',
		newValue: APLValueCurrentRuneActive.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeSlotFieldConfig('runeSlot'),
		],
	}),
	'currentRuneDeath': inputBuilder({
		label: 'Rune Is Death',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Is the rune of a certain slot currently converted to Death.',
		newValue: APLValueCurrentRuneDeath.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeSlotFieldConfig('runeSlot'),
		],
	}),
	'runeCooldown': inputBuilder({
		label: 'Rune Cooldown',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Amount of time until a rune of certain type is ready to use.<br><b>NOTE:</b> Returns 0 if there is a rune available',
		newValue: APLValueRuneCooldown.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeTypeFieldConfig('runeType', false),
		],
	}),
	'nextRuneCooldown': inputBuilder({
		label: 'Next Rune Cooldown',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Amount of time until a 2nd rune of certain type is ready to use.<br><b>NOTE:</b> Returns 0 if there are 2 runes available',
		newValue: APLValueNextRuneCooldown.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeTypeFieldConfig('runeType', false),
		],
	}),
	'runeSlotCooldown': inputBuilder({
		label: 'Rune Slot Cooldown',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Amount of time until a rune of certain slot is ready to use.<br><b>NOTE:</b> Returns 0 if rune is ready',
		newValue: APLValueRuneSlotCooldown.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeSlotFieldConfig('runeSlot'),
		],
	}),
	'runeGrace': inputBuilder({
		label: 'Rune Grace Period',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Amount of rune grace period available for certain rune type.',
		newValue: APLValueRuneGrace.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeTypeFieldConfig('runeType', false),
		],
	}),
	'runeSlotGrace': inputBuilder({
		label: 'Rune Slot Grace Period',
		submenu: ['Resources', 'Runes'],
		shortDescription: 'Amount of rune grace period available for certain rune slot.',
		newValue: APLValueRuneSlotGrace.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassDeathknight,
		fields: [
			AplHelpers.runeSlotFieldConfig('runeSlot'),
		],
	}),

	// GCD
	'gcdIsReady': inputBuilder({
		label: 'GCD Is Ready',
		submenu: ['GCD'],
		shortDescription: '<b>True</b> if the GCD is not on cooldown, otherwise <b>False</b>.',
		newValue: APLValueGCDIsReady.create,
		fields: [],
	}),
	'gcdTimeToReady': inputBuilder({
		label: 'GCD Time To Ready',
		submenu: ['GCD'],
		shortDescription: 'Amount of time remaining before the GCD comes off cooldown, or <b>0</b> if it is not on cooldown.',
		newValue: APLValueGCDTimeToReady.create,
		fields: [],
	}),

	// Auto attacks
	'autoTimeToNext': inputBuilder({
		label: 'Time To Next Auto',
		submenu: ['Auto'],
		shortDescription: 'Amount of time remaining before the next Main-hand or Off-hand melee attack (<b>Melee</b>), the next swing of one hand only (<b>Main Hand</b> / <b>Off Hand</b>), or the next ranged auto attack such as Auto Shot (<b>Ranged</b>), or <b>0</b> if it is already due.',
		newValue: APLValueAutoTimeToNext.create,
		fields: [AplHelpers.autoTypeFieldConfig('autoType')],
	}),
	'autoSwingSpeed': inputBuilder({
		label: 'Swing Speed',
		submenu: ['Auto'],
		shortDescription: 'Current attack speed of the chosen weapon',
		newValue: () => APLValueAutoSwingSpeed.create({ autoType: APLValueAutoTimeToNext_AutoType.AutoTypeMainHand }),
		fields: [AplHelpers.autoTypeFieldConfig('autoType', false)],
	}),

	// Spells
	'spellCurrentCost': inputBuilder({
		label: 'Current Cost',
		submenu: ['Spell'],
		shortDescription: 'Returns current resource cost of spell',
		newValue: APLValueSpellCurrentCost.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellBaseCost': inputBuilder({
		label: 'Base Cost',
		submenu: ['Spell'],
		shortDescription: 'Resource cost of the spell with talents, but without temporary reductions such as Berserk or Clearcasting.',
		newValue: APLValueSpellBaseCost.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellFullCooldown': inputBuilder({
		label: 'Full Cooldown',
		submenu: ['Spell'],
		shortDescription: 'Full length of the spell\'s cooldown with talents and glyphs, whether or not it is on cooldown.',
		newValue: APLValueSpellFullCooldown.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellExpectedDamage': inputBuilder({
		label: 'Expected Damage',
		submenu: ['Spell'],
		shortDescription: 'Expected damage of casting the spell right now: its initial hit plus every DoT tick that lands before the fight ends, at current stats (crit included as an average).',
		fullDescription: `
			<p>Divide by the spell's base cost to get damage per resource, e.g. cast Rake only while <code>Expected Damage(Rake) / 35 > Expected Damage(Shred) / 42</code>.</p>
			<p>Prefer a constant base cost over <b>Current Cost</b> here: Current Cost drops to 0 on Clearcasting, which makes both sides infinite.</p>
			<p>Only spells with an expected damage model are supported (currently Rake, Shred, and several Shadow Priest and Warlock spells).</p>
		`,
		newValue: APLValueSpellExpectedDamage.create,
		fields: [
			AplHelpers.unitFieldConfig('targetUnit', 'targets'),
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellCanCast': inputBuilder({
		label: 'Can Cast',
		submenu: ['Spell'],
		shortDescription: '<b>True</b> if all requirements for casting the spell are currently met, otherwise <b>False</b>.',
		fullDescription: `
			<p>The <b>Cast Spell</b> action does not need to be conditioned on this, because it applies this check automatically.</p>
		`,
		newValue: APLValueSpellCanCast.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellIsReady': inputBuilder({
		label: 'Is Ready',
		submenu: ['Spell'],
		shortDescription: '<b>True</b> if the spell is not on cooldown, otherwise <b>False</b>.',
		newValue: APLValueSpellIsReady.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellTimeToReady': inputBuilder({
		label: 'Time To Ready',
		submenu: ['Spell'],
		shortDescription: 'Amount of time remaining before the spell comes off cooldown, or <b>0</b> if it is not on cooldown.',
		newValue: APLValueSpellTimeToReady.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellCastTime': inputBuilder({
		label: 'Cast Time',
		submenu: ['Spell'],
		shortDescription: 'Amount of time to cast the spell including any haste and spell cast time adjustments.',
		newValue: APLValueSpellCastTime.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellGcdHastedDuration': inputBuilder({
		label: 'GCD Hasted Duration',
		submenu: ['Spell'],
		shortDescription: 'The global cooldown the spell triggers when cast now: shortened by haste, but never below 1s. <b>0</b> for spells off the GCD.',
		newValue: APLValueSpellGCDHastedDuration.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellTravelTime': inputBuilder({
		label: 'Travel Time',
		submenu: ['Spell'],
		shortDescription: 'Amount of time for the spell to travel to the target.',
		newValue: APLValueSpellTravelTime.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellCpm': inputBuilder({
		label: 'CPM',
		submenu: ['Spell'],
		shortDescription: 'Casts Per Minute for the spell so far in the current iteration.',
		newValue: APLValueSpellCPM.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'castable_spells', ''),
		],
	}),
	'spellIsChanneling': inputBuilder({
		label: 'Is Channeling',
		submenu: ['Spell'],
		shortDescription: '<b>True</b> if this spell is currently being channeled, otherwise <b>False</b>.',
		newValue: APLValueSpellIsChanneling.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'channel_spells', ''),
		],
	}),
	'spellChanneledTicks': inputBuilder({
		label: 'Channeled Ticks',
		submenu: ['Spell'],
		shortDescription: 'The number of completed ticks in the current channel of this spell, or <b>0</b> if the spell is not being channeled.',
		newValue: APLValueSpellChanneledTicks.create,
		fields: [
			AplHelpers.actionIdFieldConfig('spellId', 'channel_spells', ''),
		],
	}),
	'channelClipDelay': inputBuilder({
		label: 'Channel Clip Delay',
		submenu: ['Spell'],
		shortDescription: 'The amount of time specified by the <b>Channel Clip Delay</b> setting.',
		newValue: APLValueChannelClipDelay.create,
		fields: [
		],
	}),

	// Auras
	/* // disable AuraIsKnown to avoid confusion by players as there is no use for it yet
	'auraIsKnown': inputBuilder({
		label: 'Aura Known',
		submenu: ['Aura'],
		shortDescription: '<b>True</b> if the aura is currently known, otherwise <b>False</b>.',
		newValue: APLValueAuraIsKnown.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'all_spells', 'sourceUnit'),
		],
	}),
	*/
	'auraIsActive': inputBuilder({
		label: 'Aura Active',
		submenu: ['Aura'],
		shortDescription: '<b>True</b> if the aura is currently active, otherwise <b>False</b>.',
		newValue: APLValueAuraIsActive.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'auras', 'sourceUnit'),
		],
	}),
	'auraIsActiveWithReactionTime': inputBuilder({
		label: 'Aura Active (with Reaction Time)',
		submenu: ['Aura'],
		shortDescription: '<b>True</b> if the aura is currently active AND it has been active for at least as long as the player reaction time (configured in Settings), otherwise <b>False</b>.',
		newValue: APLValueAuraIsActiveWithReactionTime.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'auras', 'sourceUnit'),
		],
	}),
	'auraRemainingTime': inputBuilder({
		label: 'Aura Remaining Time',
		submenu: ['Aura'],
		shortDescription: 'Time remaining before this aura will expire, or 0 if the aura is not currently active.',
		newValue: APLValueAuraRemainingTime.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'auras', 'sourceUnit'),
		],
	}),
	'auraNumStacks': inputBuilder({
		label: 'Aura Num Stacks',
		submenu: ['Aura'],
		shortDescription: 'Number of stacks of the aura.',
		newValue: APLValueAuraNumStacks.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'stackable_auras', 'sourceUnit'),
		],
	}),
	'auraInternalCooldown': inputBuilder({
		label: 'Aura Remaining ICD',
		submenu: ['Aura'],
		shortDescription: 'Time remaining before this aura\'s internal cooldown will be ready, or <b>0</b> if the ICD is ready now.',
		newValue: APLValueAuraInternalCooldown.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'icd_auras', 'sourceUnit'),
		],
	}),
	'auraIcdIsReadyWithReactionTime': inputBuilder({
		label: 'Aura ICD Is Ready (with Reaction Time)',
		submenu: ['Aura'],
		shortDescription: '<b>True</b> if the aura\'s ICD is currently ready OR it was put on CD recently, within the player\'s reaction time (configured in Settings), otherwise <b>False</b>.',
		newValue: APLValueAuraICDIsReadyWithReactionTime.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'icd_auras', 'sourceUnit'),
		],
	}),
	'anyItemStatProcsActive': inputBuilder({
		label: 'Any Stat Proc Active',
		submenu: ['Aura'],
		shortDescription: '<b>True</b> if an item or enchant proc that gives any of the chosen stats is active, otherwise <b>False</b>.',
		fullDescription: `
			<p>Counts item and enchant procs with an internal cooldown that give any of the chosen stats, e.g. Sharpened Twilight Scale for Attack Power. Procs without an internal cooldown, like Berserking, are left out.</p>
			<p><b>Min Bonus</b> leaves out small procs. Attack Power counts for half, so 300 means 600 Attack Power or 300 of any other stat.</p>
		`,
		newValue: () => APLValueAnyItemStatProcsActive.create({ statType1: Stat.StatAttackPower, statType2: -1, statType3: -1 }),
		fields: AplHelpers.itemStatProcFieldConfigs(),
	}),
	'itemProcsMinRemainingIcd': inputBuilder({
		label: 'Time To Next Stat Proc',
		submenu: ['Aura'],
		shortDescription: 'Time remaining before the next item or enchant proc that gives any of the chosen stats comes off its internal cooldown, or <b>0</b> if one can proc now.',
		fullDescription: `
			<p>Counts item and enchant procs with an internal cooldown that give any of the chosen stats, e.g. Sharpened Twilight Scale for Attack Power. Procs without an internal cooldown, like Berserking, are left out.</p>
			<p><b>Min Bonus</b> leaves out small procs. Attack Power counts for half, so 300 means 600 Attack Power or 300 of any other stat.</p>
			<p>If you have no such proc, this is an endless amount of time.</p>
		`,
		newValue: () => APLValueItemProcsMinRemainingICD.create({ statType1: Stat.StatAttackPower, statType2: -1, statType3: -1 }),
		fields: AplHelpers.itemStatProcFieldConfigs(),
	}),
	'auraShouldRefresh': inputBuilder({
		label: 'Should Refresh Aura',
		submenu: ['Aura'],
		shortDescription: 'Whether this aura should be refreshed, e.g. for the purpose of maintaining a debuff.',
		fullDescription: `
		<p>This condition checks not only the specified aura but also any other auras on the same unit, including auras applied by other raid members, which apply the same debuff category.</p>
		<p>For example, 'Should Refresh Debuff(Sunder Armor)' will return <b>False</b> if the unit has an active Expose Armor aura.</p>
		`,
		newValue: () => APLValueAuraShouldRefresh.create({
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
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources_targets_first'),
			AplHelpers.actionIdFieldConfig('auraId', 'exclusive_effect_auras', 'sourceUnit', 'currentTarget'),
			valueFieldConfig('maxOverlap', {
				label: 'Overlap',
				labelTooltip: 'Maximum amount of time before the aura expires when it may be refreshed.',
			}),
		],
	}),

	// DoT
	'auraDuration': inputBuilder({
		label: 'Aura Duration',
		submenu: ['Aura'],
		shortDescription: 'Full duration of this aura when it is applied (e.g. Berserk with its glyph), whether or not it is active.',
		newValue: APLValueAuraDuration.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'auras', 'sourceUnit'),
		],
	}),
	'auraActiveTime': inputBuilder({
		label: 'Aura Active Time',
		submenu: ['Aura'],
		shortDescription: 'How long this aura has been active since it was last gained (e.g. time since shifting into a form), or 0 if it is not active.',
		newValue: APLValueAuraActiveTime.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'auras', 'sourceUnit'),
		],
	}),
	'auraIsKnown': inputBuilder({
		label: 'Aura Is Known',
		submenu: ['Aura'],
		shortDescription: '<b>True</b> if the unit has this aura at all, active or not, e.g. a set bonus indicator. Unlike Aura Active, it works for auras the unit does not have.',
		newValue: APLValueAuraIsKnown.create,
		fields: [
			AplHelpers.unitFieldConfig('sourceUnit', 'aura_sources'),
			AplHelpers.actionIdFieldConfig('auraId', 'auras', 'sourceUnit'),
		],
	}),
	'dotIsActive': inputBuilder({
		label: 'Dot Is Active',
		submenu: ['DoT'],
		shortDescription: '<b>True</b> if the specified dot is currently ticking, otherwise <b>False</b>.',
		newValue: APLValueDotIsActive.create,
		fields: [
			AplHelpers.unitFieldConfig('targetUnit', 'targets'),
			AplHelpers.actionIdFieldConfig('spellId', 'dot_spells', ''),
		],
	}),
	'dotRemainingTime': inputBuilder({
		label: 'Dot Remaining Time',
		submenu: ['DoT'],
		shortDescription: 'Time remaining before the last tick of this DoT will occur, or 0 if the DoT is not currently ticking.',
		newValue: APLValueDotRemainingTime.create,
		fields: [
			AplHelpers.unitFieldConfig('targetUnit', 'targets'),
			AplHelpers.actionIdFieldConfig('spellId', 'dot_spells', ''),
		],
	}),
	'dotBaseDuration': inputBuilder({
		label: 'Dot Base Duration',
		submenu: ['DoT'],
		shortDescription: 'Full duration of this DoT when freshly applied (set bonuses that add ticks included, later extensions not).',
		newValue: APLValueDotBaseDuration.create,
		fields: [
			AplHelpers.unitFieldConfig('targetUnit', 'targets'),
			AplHelpers.actionIdFieldConfig('spellId', 'dot_spells', ''),
		],
	}),
	'sequenceIsComplete': inputBuilder({
		label: 'Sequence Is Complete',
		submenu: ['Sequence'],
		shortDescription: '<b>True</b> if there are no more subactions left to execute in the sequence, otherwise <b>False</b>.',
		newValue: APLValueSequenceIsComplete.create,
		fields: [
			AplHelpers.stringFieldConfig('sequenceName'),
		],
	}),
	'sequenceIsReady': inputBuilder({
		label: 'Sequence Is Ready',
		submenu: ['Sequence'],
		shortDescription: '<b>True</b> if the next subaction in the sequence is ready to be executed, otherwise <b>False</b>.',
		newValue: APLValueSequenceIsReady.create,
		fields: [
			AplHelpers.stringFieldConfig('sequenceName'),
		],
	}),
	'sequenceTimeToReady': inputBuilder({
		label: 'Sequence Time To Ready',
		submenu: ['Sequence'],
		shortDescription: 'Returns the amount of time remaining until the next subaction in the sequence will be ready.',
		newValue: APLValueSequenceTimeToReady.create,
		fields: [
			AplHelpers.stringFieldConfig('sequenceName'),
		],
	}),

	// Class/spec specific values
	'totemRemainingTime': inputBuilder({
		label: 'Totem Remaining Time',
		submenu: ['Shaman'],
		shortDescription: 'Returns the amount of time remaining until the totem will expire.',
		newValue: APLValueTotemRemainingTime.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassShaman,
		fields: [
			totemTypeFieldConfig('totemType'),
		],
	}),
	'catExcessEnergy': inputBuilder({
		label: 'Excess Energy',
		submenu: ['Feral Druid'],
		shortDescription: 'Returns the amount of excess energy available, after subtracting energy that will be needed to maintain DoTs.',
		newValue: APLValueCatExcessEnergy.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.spec == Spec.SpecFeralDruid,
		fields: [
			AplHelpers.booleanFieldConfig('excludeRake', 'Exclude Rake', {
				labelTooltip: 'Don\'t pool Energy for the next Rake. The weaving rotations don\'t.',
			}),
		],
	}),
	'catNewSavageRoarDuration': inputBuilder({
		label: 'New Savage Roar Duration',
		submenu: ['Feral Druid'],
		shortDescription: 'Returns duration of savage roar based on current combo points',
		newValue: APLValueCatNewSavageRoarDuration.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.spec == Spec.SpecFeralDruid,
		fields: [
		],
	}),
	'catRipMaxRemainingTime': inputBuilder({
		label: 'Rip Max Remaining Time',
		submenu: ['Feral Druid'],
		shortDescription: 'How long Rip would last if it got every Glyph of Shred extension it has left, or 0 without Rip.',
		newValue: APLValueCatRipMaxRemainingTime.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.spec == Spec.SpecFeralDruid,
		fields: [],
	}),
	'catShiftEnergyCap': inputBuilder({
		label: 'Cat Shift Energy Cap',
		submenu: ['Feral Druid'],
		shortDescription: 'The most Energy kept when shifting into Cat Form: 20 per point of Furor. Energy above it is lost.',
		newValue: APLValueCatShiftEnergyCap.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.spec == Spec.SpecFeralDruid,
		fields: [],
	}),
	'catIdolweaveEnabled': inputBuilder({
		label: 'Idolweave Enabled',
		submenu: ['Feral Druid'],
		shortDescription: '<b>True</b> if <b>Enables Idolweaving</b> is checked in the settings. Gate idol swaps (Ranged Slot Swap) on it so the setting turns them on and off.',
		newValue: APLValueCatIdolweaveEnabled.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.spec == Spec.SpecFeralDruid,
		fields: [],
	}),
	'druidBleedIsActive': inputBuilder({
		label: 'Bleed Is Active',
		submenu: ['Feral Druid'],
		shortDescription: '<b>True</b> if the target is bleeding (Rend and Tear), or always with Assume Bleed Active.',
		newValue: APLValueDruidBleedIsActive.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.spec == Spec.SpecFeralDruid,
		fields: [
			AplHelpers.unitFieldConfig('targetUnit', 'targets'),
		],
	}),
	'rogueExcessEnergy': inputBuilder({
		label: 'Excess Energy',
		submenu: ['Rogue'],
		shortDescription: 'Returns current energy minus the energy that the upcoming Slice and Dice / Expose Armor (at 3+ combo points) and 5 combo point Rupture refreshes will need, after regen until each one expires.',
		newValue: APLValueRogueExcessEnergy.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.spec == Spec.SpecRogue,
		fields: [
		],
	}),
	'warlockShouldRecastDrainSoul': inputBuilder({
		label: 'Should Recast Drain Soul',
		submenu: ['Warlock'],
		shortDescription: 'Returns <b>True</b> if the current Drain Soul channel should be immediately recast, to get a better snapshot.',
		newValue: APLValueWarlockShouldRecastDrainSoul.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassWarlock,
		fields: [
		],
	}),
	'warlockShouldRefreshCorruption': inputBuilder({
		label: 'Should Refresh Corruption',
		submenu: ['Warlock'],
		shortDescription: 'Returns <b>True</b> if the current Corruption has expired, or should be refreshed to get a better snapshot.',
		newValue: APLValueWarlockShouldRefreshCorruption.create,
		includeIf: (player: Player<any>, isPrepull: boolean) => player.getClass() == Class.ClassWarlock,
		fields: [
			AplHelpers.unitFieldConfig('targetUnit', 'targets'),
		],
	}),
};
