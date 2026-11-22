import { Spec } from '../core/proto/common.js';
import { DeepWoundsMechanism } from '../core/proto/warrior.js';
import { EventID, TypedEvent } from '../core/typed_event.js';
import { Player } from '../core/player.js';

import * as InputHelpers from '../core/components/input_helpers.js';

// Tunables for the Warmane Deep Wounds munch/vomit model, shared by DPS and Protection warrior.
// They live in SpecOptions.deepWoundsMechanism and only show while Options > Warmane Spell Batching is on: the model
// is part of the batching (with batching off Deep Wounds applies instantly, with no delay, munch or vomit).
// Millisecond fields: 0 in the proto = built-in default (so old saved settings keep today's behavior);
// a typed 0 is stored as -1 so it stays distinguishable from "unset".
// The batch clock itself (period / drift) is sim-wide now: Options > Warmane Spell Batching.

type DWSpec = Spec.SpecWarrior | Spec.SpecProtectionWarrior;

// Display copy of the sim's default (dwDefaultDelayMoment in sim/warrior/deep_wounds.go) -- keep the two in sync.
// The sim uses its own value whenever the field is left at 0; this only decides what the box shows.
const DW_DEFAULTS = {
	delayMomentMs: 150,
};

function getMechanism<SpecType extends DWSpec>(player: Player<SpecType>): DeepWoundsMechanism {
	return (player.getSpecOptions() as any).deepWoundsMechanism || DeepWoundsMechanism.create();
}

function setMechanism<SpecType extends DWSpec>(eventID: EventID, player: Player<SpecType>, update: Partial<DeepWoundsMechanism>) {
	const options = player.getSpecOptions() as any;
	options.deepWoundsMechanism = DeepWoundsMechanism.create({ ...getMechanism(player), ...update });
	player.setSpecOptions(eventID, options);
}

const modelOn = <SpecType extends DWSpec>(player: Player<SpecType>) => player.sim.getHostileBatching();
const modelChanged = <SpecType extends DWSpec>(player: Player<SpecType>) =>
	TypedEvent.onAny([player.specOptionsChangeEmitter, player.sim.hostileBatchingChangeEmitter]);

function msInput<SpecType extends DWSpec>(field: keyof typeof DW_DEFAULTS, label: string, tooltip: string, showWhen: (player: Player<SpecType>) => boolean) {
	return InputHelpers.makeSpecOptionsNumberInput<SpecType>({
		fieldName: 'deepWoundsMechanism' as any,
		label: label,
		labelTooltip: `${tooltip} Default: ${DW_DEFAULTS[field]} ms.`,
		showWhen: showWhen,
		changeEmitter: modelChanged,
		getValue: (player: Player<SpecType>) => {
			const v = getMechanism(player)[field];
			return v === 0 ? DW_DEFAULTS[field] : Math.max(v, 0);
		},
		setValue: (eventID: EventID, player: Player<SpecType>, newVal: number) => {
			const v = Math.max(Math.round(newVal), 0);
			setMechanism(eventID, player, { [field]: v === DW_DEFAULTS[field] ? 0 : v === 0 ? -1 : v });
		},
	});
}

export function makeDeepWoundsMechanismInputs<SpecType extends DWSpec>() {
	return [
		msInput<SpecType>('delayMomentMs', 'DW: DelayMoment (ms)',
			'Warmane server delay between the Deep Wounds bank READ (on the batch step after a crit) and the WRITE. A tick in between is dealt but never subtracted (vomit); crits that read on the same batch step overwrite each other (munch). Only applies with Options > Warmane Spell Batching on.', modelOn),
	];
}
