import { Tooltip } from 'bootstrap';
// eslint-disable-next-line @typescript-eslint/no-unused-vars
import { element, fragment } from 'tsx-vanilla';

import { Player } from '../player.js';
import { ItemSlot, Spec } from '../proto/common.js';
import { SimUI } from '../sim_ui.js';
import { EventID, TypedEvent } from '../typed_event.js';
import { BooleanPicker } from './boolean_picker.js';
import { Component } from './component.js';
import { IconItemSwapPicker } from './gear_picker.js';
import { ItemSwapGear } from '../proto_utils/gear.js';
import { Input } from './input.js';
import * as IconInputs from './icon_inputs.js';

export interface ItemSwapConfig<SpecType extends Spec> {
	itemSlots: Array<ItemSlot>;
	note?: string;
	customIconInputs?: Array<IconInputs.IconInputConfig<Player<SpecType>, any>>;
	// Which swap set this picker edits: 1 (default) == the primary set, 2 == the optional
	// second set (Swap2). The second picker shares the global "Enable Item Swapping" toggle.
	swapSet?: number;
}

export class ItemSwapPicker<SpecType extends Spec> extends Component {
	private readonly itemSlots: Array<ItemSlot>;
	private readonly swapSet: number;

	constructor(parentElem: HTMLElement, simUI: SimUI, player: Player<SpecType>, config: ItemSwapConfig<SpecType>) {
		super(parentElem, 'item-swap-picker-root');
		this.itemSlots = config.itemSlots;
		this.swapSet = config.swapSet ?? 1;
		const isSet2 = this.swapSet === 2;

		// The "Enable Item Swapping" toggle is global; only the first picker shows it.
		if (!isSet2) {
			new BooleanPicker(this.rootElem, player, {
				reverse: true,
				label: 'Enable Item Swapping',
				labelTooltip: 'Allows configuring an Item Swap Set which is used with the <b>Item Swap</b> APL action.',
				extraCssClasses: ['input-inline'],
				getValue: (player: Player<SpecType>) => player.getEnableItemSwap(),
				setValue(eventID: EventID, player: Player<SpecType>, newValue: boolean) {
					player.setEnableItemSwap(eventID, newValue);
				},
				changedEvent: (player: Player<SpecType>) => player.itemSwapChangeEmitter,
			});
		}

		const swapPickerContainer = document.createElement('div');
		swapPickerContainer.classList.add('input-root', 'input-inline');
		this.rootElem.appendChild(swapPickerContainer);

		let noteElem: Element;
		if (config.note) {
			noteElem = this.rootElem.appendChild(<p className="form-text">{config.note}</p>);
		}

		const toggleEnabled = () => {
			if (!player.getEnableItemSwap()) {
				swapPickerContainer.classList.add('hide');
				noteElem?.classList.add('hide');
			} else {
				swapPickerContainer.classList.remove('hide');
				noteElem?.classList.remove('hide');
			}
		};
		player.itemSwapChangeEmitter.on(toggleEnabled);
		toggleEnabled();

		const label = document.createElement('label');
		label.classList.add('form-label');
		label.textContent = isSet2 ? 'Item Swap 2' : 'Item Swap';
		swapPickerContainer.appendChild(label);

		const itemSwapContainer = Input.newGroupContainer();
		itemSwapContainer.classList.add('icon-group');
		swapPickerContainer.appendChild(itemSwapContainer);

		const swapButtonFragment = document.createElement('fragment');
		swapButtonFragment.innerHTML = `
			<a
				href="javascript:void(0)"
				class="gear-swap-icon"
				role="button"
				data-bs-title="Swap with equipped items"
			>
				<i class="fas fa-arrows-rotate me-1"></i>
			</a>
		`;

		const swapButton = swapButtonFragment.children[0] as HTMLElement;
		itemSwapContainer.appendChild(swapButton);

		swapButton.addEventListener('click', _event => this.swapWithGear(TypedEvent.nextEventID(), player));
		Tooltip.getOrCreateInstance(swapButton);

		this.itemSlots.forEach(itemSlot => {
			new IconItemSwapPicker(itemSwapContainer, simUI, player, itemSlot, this.swapSet);
		});
		if (config.customIconInputs) {
			config.customIconInputs.forEach(inputConfig => {
				IconInputs.buildIconInput(itemSwapContainer, player, inputConfig);
			});
		}
	}

	private getSwapGear(player: Player<SpecType>): ItemSwapGear {
		return this.swapSet === 2 ? player.getItemSwapGear2() : player.getItemSwapGear();
	}

	private setSwapGear(eventID: EventID, player: Player<SpecType>, gear: ItemSwapGear) {
		if (this.swapSet === 2) {
			player.setItemSwapGear2(eventID, gear);
		} else {
			player.setItemSwapGear(eventID, gear);
		}
	}

	swapWithGear(eventID: EventID, player: Player<SpecType>) {
		let newGear = player.getGear();
		let newIsg = this.getSwapGear(player);

		this.itemSlots.forEach(slot => {
			const gearItem = player.getGear().getEquippedItem(slot);
			const swapItem = this.getSwapGear(player).getEquippedItem(slot);

			newGear = newGear.withEquippedItem(slot, swapItem, player.canDualWield2H());
			newIsg = newIsg.withEquippedItem(slot, gearItem, player.canDualWield2H());
		});

		TypedEvent.freezeAllAndDo(() => {
			player.setGear(eventID, newGear);
			this.setSwapGear(eventID, player, newIsg);
		});
	}
}
