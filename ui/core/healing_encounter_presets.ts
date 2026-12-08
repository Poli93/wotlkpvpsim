import {
	DamageEvent,
	DamageEvent_Pattern as Pattern,
	DamageEvent_Target as Target,
	HealingEncounter,
	HealingEncounter_Preset as Preset,
	HealingEncounter_RaidSize as RaidSize,
	SpellSchool,
} from './proto/common.js';

// Damage presets for the healer sims' raid (HealingEncounter). Amounts are per hit, after armor and
// resistances, before healingEncounterPreset scales them for the phase and raid size. Mirrored in
// sim/core/healing_encounter_presets.go (the healer test suites and the calibration): keep the two in step.

export const HEALING_ENCOUNTER_PRESETS: Array<{ preset: Preset; name: string; tooltip: string }> = [
	{
		preset: Preset.PresetMixed,
		name: 'Mixed',
		tooltip: 'Steady tank damage with a big hit now and then, random raid hits and a raid-wide AoE every 10 s.',
	},
	{
		preset: Preset.PresetTankBurst,
		name: 'Tank Burst',
		tooltip: 'Heavy, spiky damage on both tanks; little raid damage. Rewards big direct heals on the tanks.',
	},
	{
		preset: Preset.PresetRaidAoe,
		name: 'Constant Raid AoE',
		tooltip: 'Raid-wide damage that never stops (pulsing AoE and stacking DoTs), light tank damage. Rewards AoE heals and HoTs.',
	},
	{
		preset: Preset.PresetAoePulses,
		name: 'AoE Pulses',
		tooltip: 'Large raid-wide hits every 15 s with quiet gaps between them, light tank damage. Rewards burst AoE healing.',
	},
];

// Multiplies a preset's hits for a raid size, by content phase (index 0 = pre-raid). Calibrated (Dec 2026)
// against the standard healer team (healer_roster.ts) in each phase's preset gear, 180 s fights and the
// healer pages' default buffs: the damage is 90% of the most the team heals with at most one death a fight,
// so healing is contested (30-55% team overheal, 45-70% in Tank Burst, whose spikes limit it) but survivable.
const PRESET_SCALE: Partial<Record<Preset, Record<RaidSize, Array<number>>>> = {
	[Preset.PresetMixed]: {
		[RaidSize.RaidSize25]: [1.8, 1.97, 2.27, 2.54, 2.9, 3.06],
		[RaidSize.RaidSize10]: [1.8, 1.88, 2.21, 2.43, 2.72, 2.93],
	},
	[Preset.PresetTankBurst]: {
		[RaidSize.RaidSize25]: [1.45, 1.53, 1.7, 1.9, 2.16, 2.29],
		[RaidSize.RaidSize10]: [1.37, 1.38, 1.59, 1.77, 1.94, 2.12],
	},
	[Preset.PresetRaidAoe]: {
		[RaidSize.RaidSize25]: [2.11, 2.78, 3.3, 3.89, 4.82, 5.14],
		[RaidSize.RaidSize10]: [3.33, 3.71, 4.56, 5.09, 6.05, 6.5],
	},
	[Preset.PresetAoePulses]: {
		[RaidSize.RaidSize25]: [1.79, 2.1, 2.42, 2.62, 2.95, 3.14],
		[RaidSize.RaidSize10]: [2.53, 2.59, 2.93, 3.17, 3.56, 3.74],
	},
};
// Shapes a 10-man preset: its raid hits are this much of the 25-man's relative to the tank hits (then the
// whole preset is scaled by PRESET_SCALE).
const RAID_SCALE_10 = 0.85;

// Max health of the tank and DPS dummies at a phase (matches core.DummyHealthForPhase).
export function dummyHealthForPhase(phase: number): { tank: number; dps: number } {
	const p = Math.max(phase, 1);
	return { tank: 40000 + 5000 * (p - 1), dps: 20000 + 2500 * (p - 1) };
}

function event(fields: Partial<DamageEvent>): DamageEvent {
	return DamageEvent.create({ variance: 0.1, ...fields });
}

function presetEvents(preset: Preset): Array<DamageEvent> {
	switch (preset) {
		case Preset.PresetTankBurst:
			return [
				event({ label: 'Boss melee', target: Target.MainTank, pattern: Pattern.Periodic, amount: 9000, periodSeconds: 2, avoidChance: 0.3 }),
				event({ label: 'Crushing blow', target: Target.MainTank, pattern: Pattern.Periodic, amount: 22000, periodSeconds: 20, jitterSeconds: 2, startSeconds: 8 }),
				event({ label: 'Add melee', target: Target.OffTank, pattern: Pattern.Periodic, amount: 4500, periodSeconds: 1.6, avoidChance: 0.3 }),
				event({ label: 'Shadow bolt', target: Target.RandomRaid, numTargets: 1, pattern: Pattern.Periodic, amount: 4000, periodSeconds: 5, jitterSeconds: 1, school: SpellSchool.SpellSchoolShadow }),
			];
		case Preset.PresetRaidAoe:
			return [
				event({ label: 'Boss melee', target: Target.MainTank, pattern: Pattern.Periodic, amount: 5000, periodSeconds: 2, avoidChance: 0.3 }),
				event({ label: 'Pulsing aura', target: Target.Raid, pattern: Pattern.Periodic, amount: 800, periodSeconds: 3, school: SpellSchool.SpellSchoolShadow }),
				event({ label: 'Stacking blight', target: Target.Raid, pattern: Pattern.Dot, amount: 500, periodSeconds: 30, ticks: 10, tickSeconds: 3, startSeconds: 5, school: SpellSchool.SpellSchoolNature }),
				event({ label: 'Melee cleave', target: Target.Melee, pattern: Pattern.Periodic, amount: 2500, periodSeconds: 8, jitterSeconds: 2 }),
			];
		case Preset.PresetAoePulses:
			return [
				event({ label: 'Boss melee', target: Target.MainTank, pattern: Pattern.Periodic, amount: 5000, periodSeconds: 2, avoidChance: 0.3 }),
				event({ label: 'Nova', target: Target.Raid, pattern: Pattern.Periodic, amount: 7000, periodSeconds: 15, jitterSeconds: 1, school: SpellSchool.SpellSchoolFire }),
				event({ label: 'Lingering flames', target: Target.Raid, pattern: Pattern.Dot, amount: 600, periodSeconds: 15, jitterSeconds: 1, ticks: 3, tickSeconds: 2, school: SpellSchool.SpellSchoolFire }),
			];
		case Preset.PresetMixed:
		default:
			return [
				event({ label: 'Boss melee', target: Target.MainTank, pattern: Pattern.Periodic, amount: 7000, periodSeconds: 2, avoidChance: 0.3 }),
				event({ label: 'Heavy strike', target: Target.MainTank, pattern: Pattern.Periodic, amount: 14000, periodSeconds: 15, jitterSeconds: 2, startSeconds: 6 }),
				event({ label: 'Add melee', target: Target.OffTank, pattern: Pattern.Periodic, amount: 3000, periodSeconds: 2, avoidChance: 0.3 }),
				event({ label: 'Raid AoE', target: Target.Raid, pattern: Pattern.Periodic, amount: 2500, periodSeconds: 10, jitterSeconds: 1, school: SpellSchool.SpellSchoolShadow }),
				event({ label: 'Random bolts', target: Target.RandomRaid, numTargets: 3, pattern: Pattern.Periodic, amount: 3000, periodSeconds: 3, jitterSeconds: 0.5, school: SpellSchool.SpellSchoolFrost }),
				event({ label: 'Melee cleave', target: Target.Melee, pattern: Pattern.Periodic, amount: 2000, periodSeconds: 6, jitterSeconds: 1 }),
			];
	}
}

const isTankTarget = (target: Target) => target == Target.MainTank || target == Target.OffTank || target == Target.Tanks;

// The preset's events and dummy health for a raid size and content phase (0 = pre-raid).
export function healingEncounterPreset(preset: Preset, raidSize: RaidSize, phase: number): HealingEncounter {
	const base = preset == Preset.PresetCustom ? Preset.PresetMixed : preset;
	const scales = PRESET_SCALE[base]![raidSize];
	const phaseScale = scales[Math.min(Math.max(phase, 0), scales.length - 1)];
	const events = presetEvents(base).map(e => {
		const sizeScale = raidSize == RaidSize.RaidSize10 && !isTankTarget(e.target) ? RAID_SCALE_10 : 1;
		e.amount = Math.round(e.amount * phaseScale * sizeScale);
		return e;
	});
	const health = dummyHealthForPhase(phase);
	return HealingEncounter.create({
		raidSize: raidSize,
		preset: preset == Preset.PresetCustom ? Preset.PresetMixed : preset,
		phase: phase,
		events: events,
		tankHealth: health.tank,
		dpsHealth: health.dps,
	});
}

// A saved encounter with its preset's events rebuilt. A preset's events are only ever the preset's (editing them
// makes it Custom), so this carries a recalibrated preset to saved settings; health and the rest stay as saved.
export function withCurrentPresetEvents(encounter: HealingEncounter): HealingEncounter {
	if (encounter.preset == Preset.PresetCustom) {
		return encounter;
	}
	const refreshed = HealingEncounter.clone(encounter);
	refreshed.events = healingEncounterPreset(encounter.preset, encounter.raidSize, encounter.phase).events;
	return refreshed;
}

export function defaultHealingEncounter(phase: number): HealingEncounter {
	return healingEncounterPreset(Preset.PresetMixed, RaidSize.RaidSize25, phase);
}
