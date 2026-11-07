import {
	APLRotation,
	APLRotation_Type as APLRotationType,
} from './proto/apl';
import {
	EquipmentSpec,
    Faction,
    Spec,
} from './proto/common';
import {
    SavedRotation,
} from './proto/ui';

import { Player } from './player';
import {
    SpecRotation,
	specTypeFunctions,
} from './proto_utils/utils';

import * as Tooltips from './constants/tooltips.js';

export interface PresetGear {
	name: string;
	gear: EquipmentSpec;
	tooltip?: string;
	enableWhen?: (obj: Player<any>) => boolean;
	// Content phase this set is BiS for (0 = pre-raid). The raid sim uses it to pick the
	// starting gear of newly added players.
	phase?: number;
}

export interface PresetRotation {
	name: string;
	rotation: SavedRotation;
	tooltip?: string;
	enableWhen?: (obj: Player<any>) => boolean;
}

export interface PresetGearOptions {
    talentTree?: number,
    talentTrees?: Array<number>,
    faction?: Faction,
    customCondition?: (player: Player<any>) => boolean,
    // Required so the raid sim can pick this set for its phase picker (0 = pre-raid).
    phase: number,

    tooltip?: string,
}

export interface PresetRotationOptions {
    talentTree?: number,
}

export function makePresetGear(name: string, gearJson: any, options: PresetGearOptions): PresetGear {
    const gear = EquipmentSpec.fromJson(gearJson);
    return makePresetGearHelper(name, gear, options);
}

function makePresetGearHelper(name: string, gear: EquipmentSpec, options: PresetGearOptions): PresetGear {
    let conditions: Array<(player: Player<any>) => boolean> = [];
    if (options.talentTree != undefined) {
        conditions.push((player: Player<any>) => player.getTalentTree() == options.talentTree);
    }
    if (options.talentTrees != undefined) {
        conditions.push((player: Player<any>) => (options.talentTrees || []).includes(player.getTalentTree()));
    }
    if (options.faction != undefined) {
        conditions.push((player: Player<any>) => player.getFaction() == options.faction);
    }
    if (options.customCondition != undefined) {
        conditions.push(options.customCondition);
    }

    return {
        name: name,
        tooltip: options.tooltip || Tooltips.BASIC_BIS_DISCLAIMER,
        gear: gear,
        enableWhen: conditions.length > 0
            ? (player: Player<any>) => conditions.every(cond => cond(player))
            : undefined,
        phase: options.phase,
    };
}

// Picks the gear a player starts with when added to the raid sim: among the presets the
// player's individual sim would offer (same talent tree / faction / custom conditions),
// the one from the highest phase that is <= `phase`. Ties go to the earliest preset in the
// list unless `prefer` picks one.
export function findPresetGearForPhase(
    presets: Array<PresetGear>,
    player: Player<any>,
    phase: number,
    prefer?: (preset: PresetGear) => boolean,
): PresetGear | undefined {
    const eligible = presets.filter(p =>
        p.phase != undefined && p.phase <= phase && (!p.enableWhen || p.enableWhen(player)));
    if (eligible.length == 0) {
        return undefined;
    }
    const bestPhase = Math.max(...eligible.map(p => p.phase!));
    const candidates = eligible.filter(p => p.phase == bestPhase);
    return (prefer && candidates.find(prefer)) || candidates[0];
}

export function makePresetAPLRotation(name: string, rotationJson: any, options?: PresetRotationOptions): PresetRotation {
    const rotation = SavedRotation.create({
        rotation: APLRotation.fromJson(rotationJson),
    });
    return makePresetRotationHelper(name, rotation, options);
}

export function makePresetSimpleRotation<SpecType extends Spec>(name: string, spec: SpecType, simpleRotation: SpecRotation<SpecType>, options?: PresetRotationOptions): PresetRotation {
    const rotation = SavedRotation.create({
		rotation: {
			type: APLRotationType.TypeSimple,
			simple: {
				specRotationJson: JSON.stringify(specTypeFunctions[spec].rotationToJson(simpleRotation)),
			},
		},
    });
    return makePresetRotationHelper(name, rotation, options);
}

function makePresetRotationHelper(name: string, rotation: SavedRotation, options?: PresetRotationOptions): PresetRotation {
    let conditions: Array<(player: Player<any>) => boolean> = [];
    if (options?.talentTree != undefined) {
        conditions.push((player: Player<any>) => player.getTalentTree() == options.talentTree);
    }

    return {
        name: name,
        rotation: rotation,
        enableWhen: conditions.length > 0
            ? (player: Player<any>) => conditions.every(cond => cond(player))
            : undefined,
    };
}