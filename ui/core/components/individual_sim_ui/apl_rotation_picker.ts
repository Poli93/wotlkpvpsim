import { Tooltip } from 'bootstrap';

import { EventID, TypedEvent } from '../../typed_event.js';
import { Player } from '../../player.js';
import { ListItemPickerConfig, ListPicker } from '../list_picker.js';
import { AdaptiveStringPicker } from '../string_picker.js';
import {
	APLRotation,
	APLListItem,
	APLAction,
	APLValueVariable,
	APLGroup,
	APLPrepullAction,
	APLValue,
	APLValueConst,
} from '../../proto/apl.js';

import { Component } from '../component.js';
import { Input, InputConfig } from '../input.js';
import { ActionId } from '../../proto_utils/action_id.js';
import { SimUI } from '../../sim_ui.js';

import { APLActionPicker } from './apl_actions.js';
import { APLValuePicker, APLValueImplStruct, APLVariablePicker } from './apl_values.js';

export class APLRotationPicker extends Component {
	private static nextId = 0;

	constructor(parent: HTMLElement, simUI: SimUI, modPlayer: Player<any>) {
		super(parent, 'apl-rotation-picker-root');

		// Priority List (prepull + priority list) and Variables on separate tabs, so the rotation
		// itself is what you see first. Ids are unique: the raid sim shows several of these.
		const id = `apl-rotation-picker-${APLRotationPicker.nextId++}`;
		this.rootElem.innerHTML = `
			<ul class="nav nav-tabs apl-rotation-picker-tabs" role="tablist">
				<li class="nav-item" role="presentation">
					<a class="nav-link active" type="button" role="tab" data-bs-toggle="tab"
						data-bs-target="#${id}-priority" aria-controls="${id}-priority" aria-selected="true">Priority List</a>
				</li>
				<li class="nav-item" role="presentation">
					<a class="nav-link apl-groups-tab-link" type="button" role="tab" data-bs-toggle="tab"
						data-bs-target="#${id}-groups" aria-controls="${id}-groups" aria-selected="false">Action Groups</a>
				</li>
				<li class="nav-item" role="presentation">
					<a class="nav-link apl-variables-tab-link" type="button" role="tab" data-bs-toggle="tab"
						data-bs-target="#${id}-variables" aria-controls="${id}-variables" aria-selected="false">Variables</a>
				</li>
			</ul>
			<div class="tab-content">
				<div id="${id}-priority" class="tab-pane fade active show" role="tabpanel"></div>
				<div id="${id}-groups" class="tab-pane fade" role="tabpanel"></div>
				<div id="${id}-variables" class="tab-pane fade" role="tabpanel"></div>
			</div>
		`;
		const priorityPane = this.rootElem.querySelector(`#${id}-priority`) as HTMLElement;
		const groupsPane = this.rootElem.querySelector(`#${id}-groups`) as HTMLElement;
		const variablesPane = this.rootElem.querySelector(`#${id}-variables`) as HTMLElement;

		const variablesTabLink = this.rootElem.querySelector('.apl-variables-tab-link') as HTMLElement;
		const groupsTabLink = this.rootElem.querySelector('.apl-groups-tab-link') as HTMLElement;
		const updateTabLabels = () => {
			const variables = modPlayer.aplRotation.valueVariables.length;
			variablesTabLink.textContent = variables > 0 ? `Variables (${variables})` : 'Variables';
			const groups = modPlayer.aplRotation.groups.length;
			groupsTabLink.textContent = groups > 0 ? `Action Groups (${groups})` : 'Action Groups';
		};
		updateTabLabels();
		modPlayer.rotationChangeEmitter.on(updateTabLabels);

		new ListPicker<Player<any>, APLGroup>(groupsPane, modPlayer, {
			extraCssClasses: ['apl-group-list-picker'],
			title: 'Action Groups',
			titleTooltip: 'Named lists of actions. A Group Reference action in the Priority List runs the first ready action of its group, as if the group\'s actions were written out there. A group\'s variables are only seen by its own actions.',
			itemLabel: 'Action Group',
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: (player: Player<any>) => player.aplRotation.groups,
			setValue: (eventID: EventID, player: Player<any>, newValue: Array<APLGroup>) => {
				player.aplRotation.groups = newValue;
				player.rotationChangeEmitter.emit(eventID);
			},
			newItem: () => APLGroup.create({
				name: '',
			}),
			copyItem: (oldItem: APLGroup) => APLGroup.clone(oldItem),
			newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLGroup>, index: number, config: ListItemPickerConfig<Player<any>, APLGroup>) => new APLGroupPicker(parent, modPlayer, config),
			inlineMenuBar: true,
		});

		new ListPicker<Player<any>, APLValueVariable>(variablesPane, modPlayer, {
			extraCssClasses: ['apl-variable-picker'],
			title: 'Variables',
			titleTooltip: 'Named values: define a condition or number once and use it in any action with the Variable value.',
			itemLabel: 'Variable',
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: (player: Player<any>) => player.aplRotation.valueVariables,
			setValue: (eventID: EventID, player: Player<any>, newValue: Array<APLValueVariable>) => {
				player.aplRotation.valueVariables = newValue;
				player.rotationChangeEmitter.emit(eventID);
			},
			newItem: () => APLValueVariable.create({
				name: '',
			}),
			copyItem: (oldItem: APLValueVariable) => APLValueVariable.clone(oldItem),
			newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLValueVariable>, index: number, config: ListItemPickerConfig<Player<any>, APLValueVariable>) => new APLVariablePicker(parent, modPlayer, config),
			inlineMenuBar: true,
		});

		new ListPicker<Player<any>, APLPrepullAction>(priorityPane, modPlayer, {
			extraCssClasses: ['apl-prepull-action-picker'],
			title: 'Prepull Actions',
			titleTooltip: 'Actions to perform before the pull.',
			itemLabel: 'Prepull Action',
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: (player: Player<any>) => player.aplRotation.prepullActions,
			setValue: (eventID: EventID, player: Player<any>, newValue: Array<APLPrepullAction>) => {
				player.aplRotation.prepullActions = newValue;
				player.rotationChangeEmitter.emit(eventID);
			},
			newItem: () => APLPrepullAction.create({
				action: {},
				doAtValue: {
					value: {oneofKind: 'const', const: { val: '-1s' }}
				},
			}),
			copyItem: (oldItem: APLPrepullAction) => APLPrepullAction.clone(oldItem),
			newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLPrepullAction>, index: number, config: ListItemPickerConfig<Player<any>, APLPrepullAction>) => new APLPrepullActionPicker(parent, modPlayer, config, index),
			inlineMenuBar: true,
		});

		new ListPicker<Player<any>, APLListItem>(priorityPane, modPlayer, {
			extraCssClasses: ['apl-list-item-picker'],
			title: 'Priority List',
			titleTooltip: 'At each decision point, the simulation will perform the first valid action from this list.',
			itemLabel: 'Action',
			changedEvent: (player: Player<any>) => player.rotationChangeEmitter,
			getValue: (player: Player<any>) => player.aplRotation.priorityList,
			setValue: (eventID: EventID, player: Player<any>, newValue: Array<APLListItem>) => {
				player.aplRotation.priorityList = newValue;
				player.rotationChangeEmitter.emit(eventID);
			},
			newItem: () => APLListItem.create({
				action: {},
			}),
			copyItem: (oldItem: APLListItem) => APLListItem.clone(oldItem),
			newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLListItem>, index: number, config: ListItemPickerConfig<Player<any>, APLListItem>) => new APLListItemPicker(parent, modPlayer, config, index),
			inlineMenuBar: true,
		});

		//modPlayer.rotationChangeEmitter.on(() => console.log('APL: ' + APLRotation.toJsonString(modPlayer.aplRotation)))
	}
}

// One action group, collapsed to a line ("> Cat Form  9 actions, 25 variables"). Opened, it shows
// the group's Actions and Variables on two tabs.
class APLGroupPicker extends Input<Player<any>, APLGroup> {
	private readonly player: Player<any>;

	private readonly namePicker: Input<Player<any>, string>;

	private getItem(): APLGroup {
		return this.getSourceValue() || APLGroup.create();
	}

	constructor(parent: HTMLElement, player: Player<any>, config: ListItemPickerConfig<Player<any>, APLGroup>) {
		super(parent, 'apl-group-picker-root', player, config);
		this.player = player;

		const headerElem = document.createElement('div');
		headerElem.classList.add('apl-group-header');
		this.rootElem.appendChild(headerElem);

		const toggleElem = ListPicker.makeActionElem('apl-group-toggle', 'fa-chevron-right');
		const toggleIcon = toggleElem.childNodes[0] as HTMLElement;
		toggleElem.title = 'Show the group';
		headerElem.appendChild(toggleElem);

		this.namePicker = new AdaptiveStringPicker(headerElem, this.player, {
			extraCssClasses: ['apl-group-name'],
			changedEvent: () => this.player.rotationChangeEmitter,
			getValue: () => this.getItem().name,
			setValue: (eventID: EventID, player: Player<any>, newValue: string) => {
				this.getItem().name = newValue;
				this.player.rotationChangeEmitter.emit(eventID);
			},
			inline: true,
		});
		(this.namePicker.getInputElem() as HTMLElement).title = 'Run this group from the Priority List with a Group Reference action and this name.';

		const countsElem = document.createElement('span');
		countsElem.classList.add('apl-group-counts');
		headerElem.appendChild(countsElem);

		const bodyElem = document.createElement('div');
		bodyElem.classList.add('apl-group-body');
		bodyElem.style.display = 'none';
		this.rootElem.appendChild(bodyElem);

		const tabsElem = document.createElement('div');
		tabsElem.classList.add('apl-group-tabs');
		bodyElem.appendChild(tabsElem);
		const actionsTab = document.createElement('a');
		const variablesTab = document.createElement('a');
		for (const tab of [actionsTab, variablesTab]) {
			tab.href = 'javascript:void(0)';
			tab.setAttribute('role', 'button');
			tab.classList.add('apl-group-tab');
			tabsElem.appendChild(tab);
		}
		const actionsElem = document.createElement('div');
		const variablesElem = document.createElement('div');
		bodyElem.appendChild(actionsElem);
		bodyElem.appendChild(variablesElem);

		const showTab = (actions: boolean) => {
			actionsElem.style.display = actions ? '' : 'none';
			variablesElem.style.display = actions ? 'none' : '';
			actionsTab.classList.toggle('active', actions);
			variablesTab.classList.toggle('active', !actions);
		};
		actionsTab.title = 'The group\'s actions, in priority order.';
		variablesTab.title = 'Variables only this group\'s actions see. They take precedence over the rotation\'s variables of the same name.';
		actionsTab.addEventListener('click', () => showTab(true));
		variablesTab.addEventListener('click', () => showTab(false));
		showTab(true);

		// The group's lists are built the first time it opens: a big APL's groups hold hundreds
		// of inputs.
		let built = false;
		const setOpen = (open: boolean) => {
			if (open && !built) {
				built = true;
				buildLists();
			}
			bodyElem.style.display = open ? '' : 'none';
			toggleIcon.classList.toggle('fa-chevron-right', !open);
			toggleIcon.classList.toggle('fa-chevron-down', open);
			toggleElem.title = open ? 'Hide the group' : 'Show the group';
		};
		toggleElem.addEventListener('click', () => setOpen(bodyElem.style.display == 'none'));

		const updateCounts = () => {
			const group = this.getItem();
			const actions = group.actions.length;
			const variables = group.variables.length;
			countsElem.textContent = `${actions} action${actions == 1 ? '' : 's'}, ${variables} variable${variables == 1 ? '' : 's'}`;
			actionsTab.textContent = `Actions (${actions})`;
			variablesTab.textContent = `Variables (${variables})`;
		};
		updateCounts();
		this.player.rotationChangeEmitter.on(updateCounts);

		const buildLists = () => {
			new ListPicker<Player<any>, APLListItem>(actionsElem, this.player, {
				extraCssClasses: ['apl-list-item-picker', 'apl-group-actions'],
				itemLabel: 'Action',
				changedEvent: () => this.player.rotationChangeEmitter,
				getValue: () => this.getItem().actions,
				setValue: (eventID: EventID, player: Player<any>, newValue: Array<APLListItem>) => {
					this.getItem().actions = newValue;
					this.player.rotationChangeEmitter.emit(eventID);
				},
				newItem: () => APLListItem.create({ action: {} }),
				copyItem: (oldItem: APLListItem) => APLListItem.clone(oldItem),
				newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLListItem>, index: number, config: ListItemPickerConfig<Player<any>, APLListItem>) => new APLListItemPicker(parent, this.player, config, index, false),
				inlineMenuBar: true,
			});

			new ListPicker<Player<any>, APLValueVariable>(variablesElem, this.player, {
				extraCssClasses: ['apl-variable-picker', 'apl-group-variables'],
				itemLabel: 'Variable',
				changedEvent: () => this.player.rotationChangeEmitter,
				getValue: () => this.getItem().variables,
				setValue: (eventID: EventID, player: Player<any>, newValue: Array<APLValueVariable>) => {
					this.getItem().variables = newValue;
					this.player.rotationChangeEmitter.emit(eventID);
				},
				newItem: () => APLValueVariable.create({ name: '' }),
				copyItem: (oldItem: APLValueVariable) => APLValueVariable.clone(oldItem),
				newItemPicker: (parent: HTMLElement, listPicker: ListPicker<Player<any>, APLValueVariable>, index: number, config: ListItemPickerConfig<Player<any>, APLValueVariable>) => new APLVariablePicker(parent, this.player, config),
				inlineMenuBar: true,
			});
		};
		this.init();
	}

	getInputElem(): HTMLElement | null {
		return this.rootElem;
	}

	getInputValue(): APLGroup {
		return APLGroup.create({
			...this.getItem(),
			name: this.namePicker.getInputValue(),
		});
	}

	setInputValue(newValue: APLGroup) {
		if (!newValue) {
			return;
		}
		this.namePicker.setInputValue(newValue.name);
	}
}

class APLPrepullActionPicker extends Input<Player<any>, APLPrepullAction> {
	private readonly player: Player<any>;

	private readonly hidePicker: Input<Player<any>, boolean>;
	private readonly doAtPicker: Input<Player<any>, string>;
	private readonly actionPicker: APLActionPicker;

	private getItem(): APLPrepullAction {
		return this.getSourceValue() || APLPrepullAction.create({
			action: {},
		});
	}

	constructor(parent: HTMLElement, player: Player<any>, config: ListItemPickerConfig<Player<any>, APLPrepullAction>, index: number) {
		config.enableWhen = () => !this.getItem().hide;
		super(parent, 'apl-list-item-picker-root', player, config);
		this.player = player;

		const itemHeaderElem = ListPicker.getItemHeaderElem(this);
		makeListItemWarnings(itemHeaderElem, player, player => player.getCurrentStats().rotationStats?.prepullActions[index]?.warnings || []);

		this.hidePicker = new HidePicker(itemHeaderElem, player, {
			changedEvent: () => this.player.rotationChangeEmitter,
			getValue: () => this.getItem().hide,
			setValue: (eventID: EventID, player: Player<any>, newValue: boolean) => {
				this.getItem().hide = newValue;
				this.player.rotationChangeEmitter.emit(eventID);
			},
		});

		this.doAtPicker = new AdaptiveStringPicker(this.rootElem, this.player, {
			label: 'Do At',
			labelTooltip: 'Time before pull to do the action. Should be negative, and formatted like, \'-1s\' or \'-2500ms\'.',
			extraCssClasses: ['apl-prepull-actions-doat'],
			changedEvent: () => this.player.rotationChangeEmitter,
			getValue: () => (this.getItem().doAtValue?.value as APLValueImplStruct<'const'>|undefined)?.const.val || '',
			setValue: (eventID: EventID, player: Player<any>, newValue: string) => {
				if (newValue) {
					this.getItem().doAtValue = APLValue.create({
						value: {oneofKind: 'const', const: { val: newValue }}
					});
				} else {
					this.getItem().doAtValue = undefined;
				}
				this.player.rotationChangeEmitter.emit(eventID);
			},
			inline: true,
		});
		//this.doAtPicker = new APLValuePicker(this.rootElem, this.player, {
		//	label: 'Do At',
		//	labelTooltip: 'Time before pull to do the action. Should be negative, and formatted like, \'-1s\' or \'-2500ms\'.',
		//	extraCssClasses: ['apl-prepull-actions-doat'],
		//	changedEvent: () => this.player.rotationChangeEmitter,
		//	getValue: () => this.getItem().doAtValue,
		//	setValue: (eventID: EventID, player: Player<any>, newValue: APLValue | undefined) => {
		//		this.getItem().doAtValue = newValue;
		//		this.player.rotationChangeEmitter.emit(eventID);
		//	},
		//	inline: true,
		//});

		this.actionPicker = new APLActionPicker(this.rootElem, this.player, {
			changedEvent: () => this.player.rotationChangeEmitter,
			getValue: () => this.getItem().action!,
			setValue: (eventID: EventID, player: Player<any>, newValue: APLAction) => {
				this.getItem().action = newValue;
				this.player.rotationChangeEmitter.emit(eventID);
			},
		});
		this.init();
	}

	getInputElem(): HTMLElement | null {
		return this.rootElem;
	}

	getInputValue(): APLPrepullAction {
		const item = APLPrepullAction.create({
			hide: this.hidePicker.getInputValue(),
			doAtValue: {
				value: {oneofKind: 'const', const: { val: this.doAtPicker.getInputValue() }},
			},
			action: this.actionPicker.getInputValue(),
		});
		return item;
	}

	setInputValue(newValue: APLPrepullAction) {
		if (!newValue) {
			return;
		}
		this.hidePicker.setInputValue(newValue.hide);
		this.doAtPicker.setInputValue((newValue.doAtValue?.value as APLValueImplStruct<'const'>|undefined)?.const.val || '');
		this.actionPicker.setInputValue(newValue.action || APLAction.create());
	}
}

class APLListItemPicker extends Input<Player<any>, APLListItem> {
	private readonly player: Player<any>;

	private readonly hidePicker: Input<Player<any>, boolean>;
	private readonly actionPicker: APLActionPicker;

	private getItem(): APLListItem {
		return this.getSourceValue() || APLListItem.create({
			action: {},
		});
	}

	constructor(parent: HTMLElement, player: Player<any>, config: ListItemPickerConfig<Player<any>, APLListItem>, index: number, withWarnings: boolean = true) {
		config.enableWhen = () => !this.getItem().hide;
		super(parent, 'apl-list-item-picker-root', player, config);
		this.player = player;

		const itemHeaderElem = ListPicker.getItemHeaderElem(this);
		if (withWarnings) {
			makeListItemWarnings(itemHeaderElem, player, player => player.getCurrentStats().rotationStats?.priorityList[index]?.warnings || []);
		}

		this.hidePicker = new HidePicker(itemHeaderElem, player, {
			changedEvent: () => this.player.rotationChangeEmitter,
			getValue: () => this.getItem().hide,
			setValue: (eventID: EventID, player: Player<any>, newValue: boolean) => {
				this.getItem().hide = newValue;
				this.player.rotationChangeEmitter.emit(eventID);
			},
		});

		this.actionPicker = new APLActionPicker(this.rootElem, this.player, {
			changedEvent: () => this.player.rotationChangeEmitter,
			getValue: () => this.getItem().action!,
			setValue: (eventID: EventID, player: Player<any>, newValue: APLAction) => {
				this.getItem().action = newValue;
				this.player.rotationChangeEmitter.emit(eventID);
			},
		});
		this.init();
	}

	getInputElem(): HTMLElement | null {
		return this.rootElem;
	}

	getInputValue(): APLListItem {
		const item = APLListItem.create({
			hide: this.hidePicker.getInputValue(),
			action: this.actionPicker.getInputValue(),
		});
		return item;
	}

	setInputValue(newValue: APLListItem) {
		if (!newValue) {
			return;
		}
		this.hidePicker.setInputValue(newValue.hide);
		this.actionPicker.setInputValue(newValue.action || APLAction.create());
	}
}

function makeListItemWarnings(itemHeaderElem: HTMLElement, player: Player<any>, getWarnings: (player: Player<any>) => Array<string>) {
	const warningsElem = ListPicker.makeActionElem('apl-warnings', 'fa-exclamation-triangle');
	warningsElem.classList.add('warning', 'link-warning');
	warningsElem.setAttribute('data-bs-html', 'true');
	const warningsTooltip = Tooltip.getOrCreateInstance(warningsElem, {
		customClass: 'dropdown-tooltip',
		title: 'Warnings',
		html: true,
	});
	itemHeaderElem.appendChild(warningsElem);

	const updateWarnings = async () => {
		warningsTooltip.setContent({ '.tooltip-inner': '' });
		const warnings = getWarnings(player);
		if (warnings.length == 0) {
			warningsElem.style.visibility = 'hidden';
		} else {
			warningsElem.style.visibility = 'visible';
			const formattedWarnings = await Promise.all(warnings.map(w => ActionId.replaceAllInString(w)));
			warningsTooltip.setContent({
				'.tooltip-inner': `
				<p>This action has warnings, and might not behave as expected.</p>
				<ul>
					${formattedWarnings.map(w => `<li>${w}</li>`).join('')}
				</ul>
			`});
		}
	};
	updateWarnings();
	player.currentStatsEmitter.on(updateWarnings);
}

class HidePicker extends Input<Player<any>, boolean> {
	private readonly inputElem: HTMLElement;
	private readonly iconElem: HTMLElement;
	private tooltip: Tooltip;

	constructor(parent: HTMLElement, modObject: Player<any>, config: InputConfig<Player<any>, boolean>) {
		super(parent, 'hide-picker-root', modObject, config);

		this.inputElem = ListPicker.makeActionElem('hide-picker-button', 'fa-eye');
		this.iconElem = this.inputElem.childNodes[0] as HTMLElement;
		this.rootElem.appendChild(this.inputElem);
		this.tooltip = Tooltip.getOrCreateInstance(this.inputElem, { title: 'Enable/Disable' });

		this.init();

		this.inputElem.addEventListener('click', () => {
			this.setInputValue(!this.getInputValue());
			this.inputChanged(TypedEvent.nextEventID());
		});
	}

	getInputElem(): HTMLElement {
		return this.inputElem;
	}

	getInputValue(): boolean {
		return this.iconElem.classList.contains('fa-eye-slash');
	}

	setInputValue(newValue: boolean) {
		if (newValue) {
			this.iconElem.classList.add('fa-eye-slash');
			this.iconElem.classList.remove('fa-eye');
			this.tooltip.setContent({ '.tooltip-inner': 'Enable Action' });
		} else {
			this.iconElem.classList.add('fa-eye');
			this.iconElem.classList.remove('fa-eye-slash');
			this.tooltip.setContent({ '.tooltip-inner': 'Disable Action' });
		}
	}
}