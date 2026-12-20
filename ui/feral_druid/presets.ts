import {
	Consumes,
	Faction,
	Food,
	Potions,
	Flask,
	Glyphs,
	Spec,
} from '../core/proto/common.js';
import { SavedTalents } from '../core/proto/ui.js';

import {
	FeralDruid_Rotation as FeralDruidRotation,
	FeralDruid_Options as FeralDruidOptions,
	DruidMajorGlyph,
	DruidMinorGlyph,
	FeralDruid_Rotation_BearweaveType,
	FeralDruid_Rotation_BiteModeType,
	FeralDruid_Rotation_AplType,
} from '../core/proto/druid.js';

import * as PresetUtils from '../core/preset_utils.js';

// Preset options for this spec.
// Eventually we will import these values for the raid sim too, so its good to
// keep them in a separate file.

import PreraidGear from './gear_sets/preraid.gear.json';
export const PRERAID_PRESET = PresetUtils.makePresetGear('Preraid Preset', PreraidGear, { phase: 0 });
import P1Gear from './gear_sets/p1.gear.json';
export const P1_PRESET = PresetUtils.makePresetGear('P1 Preset', P1Gear, { phase: 1 });
import P2Gear from './gear_sets/p2.gear.json';
export const P2_PRESET = PresetUtils.makePresetGear('P2 Preset', P2Gear, { phase: 2 });
import P3AllianceGear from './gear_sets/p3_alliance.gear.json';
export const P3_PRESET_ALLI = PresetUtils.makePresetGear('P3 Preset [A]', P3AllianceGear, { faction: Faction.Alliance, phase: 3 });
import P3HordeGear from './gear_sets/p3_horde.gear.json';
export const P3_PRESET_HORDE = PresetUtils.makePresetGear('P3 Preset [H]', P3HordeGear, { faction: Faction.Horde, phase: 3 });
import P4Gear from './gear_sets/p4.gear.json';
export const P4_PRESET = PresetUtils.makePresetGear('P4 Preset', P4Gear, { phase: 4 });
import P5Gear from './gear_sets/p5.gear.json';
export const P5_PRESET = PresetUtils.makePresetGear('P5 Preset', P5Gear, { phase: 5 });

import DefaultApl from './apls/default.apl.json';
export const APL_ROTATION_DEFAULT = PresetUtils.makePresetAPLRotation('APL Default', DefaultApl);

import LacerateweavingApl from './apls/lacerateweaving.apl.json';
export const APL_ROTATION_LACERATEWEAVING = PresetUtils.makePresetAPLRotation('Lacerateweaving', LacerateweavingApl);

import MangleweavingApl from './apls/mangleweaving.apl.json';
export const APL_ROTATION_MANGLEWEAVING = PresetUtils.makePresetAPLRotation('Mangleweaving', MangleweavingApl);

import FlowerweavingApl from './apls/flowerweaving.apl.json';
export const APL_ROTATION_FLOWERWEAVING = PresetUtils.makePresetAPLRotation('Flowerweaving (/stopattack)', FlowerweavingApl);

import FlowerweavingNoStopattackApl from './apls/flowerweaving_no_stopattack.apl.json';
export const APL_ROTATION_FLOWERWEAVING_NO_STOPATTACK = PresetUtils.makePresetAPLRotation('Flowerweaving (no /stopattack)', FlowerweavingNoStopattackApl);

import MonocatApl from './apls/monocat.apl.json';
export const APL_ROTATION_MONOCAT = PresetUtils.makePresetAPLRotation('Monocat', MonocatApl);

// Commented out in the meantime, still a work in progress
/*
import FlowerweaveIdolweaveApl from './apls/flowerweave_idolweave.apl.json';
export const APL_ROTATION_FLOWERWEAVE_IDOLWEAVE = PresetUtils.makePresetAPLRotation('Flowerweave (no /stopattack) + Idolweave', FlowerweaveIdolweaveApl);

import FlowerweaveStopattackApl from './apls/flowerweave_stopattack.apl.json';
export const APL_ROTATION_FLOWERWEAVE_STOPATTACK = PresetUtils.makePresetAPLRotation('Flowerweave (/stopattack)', FlowerweaveStopattackApl);

import FlowerweaveIdolweaveFullApl from './apls/flowerweave_idolweave_full.apl.json';
export const APL_ROTATION_FLOWERWEAVE_IDOLWEAVE_FULL = PresetUtils.makePresetAPLRotation('Flowerweave Full APL (no /stopattack + idol swap)', FlowerweaveIdolweaveFullApl);

import FlowerweaveStopattackFullApl from './apls/flowerweave_stopattack_full.apl.json';
export const APL_ROTATION_FLOWERWEAVE_STOPATTACK_FULL = PresetUtils.makePresetAPLRotation('Flowerweave Full APL (/stopattack)', FlowerweaveStopattackFullApl);
*/

import CustomExampleApl from './apls/custom_apl_example.apl.json';
export const APL_ROTATION_CUSTOM_EXAMPLE = PresetUtils.makePresetAPLRotation('Custom APL Example', CustomExampleApl);

export const DefaultRotation = FeralDruidRotation.create({
	rotationType: FeralDruid_Rotation_AplType.SingleTarget,

	bearWeaveType: FeralDruid_Rotation_BearweaveType.None,
	minCombosForRip: 5,
	minCombosForBite: 5,

	useRake: true,
	useBite: true,
	mangleSpam: false,
	biteModeType: FeralDruid_Rotation_BiteModeType.Emperical,
	biteTime: 4.0,
	berserkBiteThresh: 25.0,
	berserkFfThresh: 15.0,
	powerbear: false,
	minRoarOffset: 12.0,
	ripLeeway: 3.0,
	maintainFaerieFire: true,
	hotUptime: 0.0,
	idolWeave: false,
	flowerWeave: false,
	raidTargets: 30,
	maxFfDelay: 0.1,
	prePopOoc: true,
});

export const SIMPLE_ROTATION_DEFAULT = PresetUtils.makePresetSimpleRotation('Simple Default', Spec.SpecFeralDruid, DefaultRotation);

// Default talents. Uses the wowhead calculator format, make the talents on
// https://wowhead.com/wotlk/talent-calc and copy the numbers in the url.
export const StandardTalents = {
	name: 'Standard',
	data: SavedTalents.create({
		talentsString: '-543202132322010053120030310511-203503012',
		glyphs: Glyphs.create({
			//major1: DruidMajorGlyph.GlyphOfOmenOfClarity,
			major1: DruidMajorGlyph.GlyphOfRip,
			major2: DruidMajorGlyph.GlyphOfSavageRoar,
			major3: DruidMajorGlyph.GlyphOfShred,
			minor1: DruidMinorGlyph.GlyphOfDash,
			minor2: DruidMinorGlyph.GlyphOfTheWild,
			minor3: DruidMinorGlyph.GlyphOfUnburdenedRebirth,
		}),
	}),
};

export const DefaultOptions = FeralDruidOptions.create({
	assumeBleedActive: true,
	bearWeaveType: FeralDruid_Rotation_BearweaveType.None,
	giftOfTheWildTargets: 30,
});

export const DefaultConsumes = Consumes.create({
	flask: Flask.FlaskOfEndlessRage,
	food: Food.FoodDragonfinFilet,
	defaultPotion: Potions.PotionOfSpeed,
});
