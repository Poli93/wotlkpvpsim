package core

import (
	"math"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// The UI's healing encounter presets (ui/core/healing_encounter_presets.ts), for the healer test suites and the
// preset calibration. Keep the two in step.

// healingEncounterScale multiplies a preset's hits for a raid size, by content phase (index 0 = pre-raid). Calibrated
// (Dec 2026) against the standard healer team (healer_roster.ts) in each phase's preset gear, 180 s fights, the
// healer pages' default buffs: the damage is 90% of the most the team heals with at most one death a fight, so
// healing is contested (30-55% team overheal, 45-70% in Tank Burst, whose spikes limit it) but the raid survives.
var healingEncounterScale = map[proto.HealingEncounter_Preset]map[proto.HealingEncounter_RaidSize][]float64{
	proto.HealingEncounter_PresetMixed: {
		proto.HealingEncounter_RaidSize25: {1.8, 1.97, 2.27, 2.54, 2.9, 3.06},
		proto.HealingEncounter_RaidSize10: {1.8, 1.88, 2.21, 2.43, 2.72, 2.93},
	},
	proto.HealingEncounter_PresetTankBurst: {
		proto.HealingEncounter_RaidSize25: {1.45, 1.53, 1.7, 1.9, 2.16, 2.29},
		proto.HealingEncounter_RaidSize10: {1.37, 1.38, 1.59, 1.77, 1.94, 2.12},
	},
	proto.HealingEncounter_PresetRaidAoe: {
		proto.HealingEncounter_RaidSize25: {2.11, 2.78, 3.3, 3.89, 4.82, 5.14},
		proto.HealingEncounter_RaidSize10: {3.33, 3.71, 4.56, 5.09, 6.05, 6.5},
	},
	proto.HealingEncounter_PresetAoePulses: {
		proto.HealingEncounter_RaidSize25: {1.79, 2.1, 2.42, 2.62, 2.95, 3.14},
		proto.HealingEncounter_RaidSize10: {2.53, 2.59, 2.93, 3.17, 3.56, 3.74},
	},
}

// healingEncounterRaidScale10 shapes a 10-man preset: its raid hits are this much of the 25-man's relative to the
// tank hits (then the whole preset is scaled by healingEncounterScale).
const healingEncounterRaidScale10 = 0.85

func healingEncounterPresetEvents(preset proto.HealingEncounter_Preset) []*proto.DamageEvent {
	physical := proto.SpellSchool_SpellSchoolPhysical
	switch preset {
	case proto.HealingEncounter_PresetTankBurst:
		return []*proto.DamageEvent{
			{Label: "Boss melee", Target: proto.DamageEvent_MainTank, Amount: 9000, PeriodSeconds: 2, AvoidChance: 0.3, School: physical},
			{Label: "Crushing blow", Target: proto.DamageEvent_MainTank, Amount: 22000, PeriodSeconds: 20, JitterSeconds: 2, StartSeconds: 8, School: physical},
			{Label: "Add melee", Target: proto.DamageEvent_OffTank, Amount: 4500, PeriodSeconds: 1.6, AvoidChance: 0.3, School: physical},
			{Label: "Shadow bolt", Target: proto.DamageEvent_RandomRaid, NumTargets: 1, Amount: 4000, PeriodSeconds: 5, JitterSeconds: 1, School: proto.SpellSchool_SpellSchoolShadow},
		}
	case proto.HealingEncounter_PresetRaidAoe:
		return []*proto.DamageEvent{
			{Label: "Boss melee", Target: proto.DamageEvent_MainTank, Amount: 5000, PeriodSeconds: 2, AvoidChance: 0.3, School: physical},
			{Label: "Pulsing aura", Target: proto.DamageEvent_Raid, Amount: 800, PeriodSeconds: 3, School: proto.SpellSchool_SpellSchoolShadow},
			{Label: "Stacking blight", Target: proto.DamageEvent_Raid, Pattern: proto.DamageEvent_Dot, Amount: 500, PeriodSeconds: 30, Ticks: 10, TickSeconds: 3, StartSeconds: 5, School: proto.SpellSchool_SpellSchoolNature},
			{Label: "Melee cleave", Target: proto.DamageEvent_Melee, Amount: 2500, PeriodSeconds: 8, JitterSeconds: 2, School: physical},
		}
	case proto.HealingEncounter_PresetAoePulses:
		return []*proto.DamageEvent{
			{Label: "Boss melee", Target: proto.DamageEvent_MainTank, Amount: 5000, PeriodSeconds: 2, AvoidChance: 0.3, School: physical},
			{Label: "Nova", Target: proto.DamageEvent_Raid, Amount: 7000, PeriodSeconds: 15, JitterSeconds: 1, School: proto.SpellSchool_SpellSchoolFire},
			{Label: "Lingering flames", Target: proto.DamageEvent_Raid, Pattern: proto.DamageEvent_Dot, Amount: 600, PeriodSeconds: 15, JitterSeconds: 1, Ticks: 3, TickSeconds: 2, School: proto.SpellSchool_SpellSchoolFire},
		}
	default:
		return []*proto.DamageEvent{
			{Label: "Boss melee", Target: proto.DamageEvent_MainTank, Amount: 7000, PeriodSeconds: 2, AvoidChance: 0.3, School: physical},
			{Label: "Heavy strike", Target: proto.DamageEvent_MainTank, Amount: 14000, PeriodSeconds: 15, JitterSeconds: 2, StartSeconds: 6, School: physical},
			{Label: "Add melee", Target: proto.DamageEvent_OffTank, Amount: 3000, PeriodSeconds: 2, AvoidChance: 0.3, School: physical},
			{Label: "Raid AoE", Target: proto.DamageEvent_Raid, Amount: 2500, PeriodSeconds: 10, JitterSeconds: 1, School: proto.SpellSchool_SpellSchoolShadow},
			{Label: "Random bolts", Target: proto.DamageEvent_RandomRaid, NumTargets: 3, Amount: 3000, PeriodSeconds: 3, JitterSeconds: 0.5, School: proto.SpellSchool_SpellSchoolFrost},
			{Label: "Melee cleave", Target: proto.DamageEvent_Melee, Amount: 2000, PeriodSeconds: 6, JitterSeconds: 1, School: physical},
		}
	}
}

// HealingEncounterPreset is a damage preset's events and dummy health for a raid size and content phase (0 =
// pre-raid), with every hit scaled by `scale` on top (1 for the UI's preset; the calibration varies it).
func HealingEncounterPreset(preset proto.HealingEncounter_Preset, size proto.HealingEncounter_RaidSize, phase int32, scale float64) *proto.HealingEncounter {
	if preset == proto.HealingEncounter_PresetCustom {
		preset = proto.HealingEncounter_PresetMixed
	}
	phaseScale := HealingEncounterPresetScale(preset, size, phase)
	events := healingEncounterPresetEvents(preset)
	for _, e := range events {
		isTank := e.Target == proto.DamageEvent_MainTank || e.Target == proto.DamageEvent_OffTank || e.Target == proto.DamageEvent_Tanks
		sizeScale := 1.0
		if size == proto.HealingEncounter_RaidSize10 && !isTank {
			sizeScale = healingEncounterRaidScale10
		}
		e.Variance = 0.1
		e.Amount = math.Round(e.Amount * phaseScale * sizeScale * scale)
	}
	tank, dps := DummyHealthForPhase(phase)
	return &proto.HealingEncounter{
		RaidSize:   size,
		Preset:     preset,
		Phase:      phase,
		TankHealth: tank,
		DpsHealth:  dps,
		Events:     events,
	}
}

// HealingEncounterPresetScale is a preset's calibrated damage scale for a raid size and content phase.
func HealingEncounterPresetScale(preset proto.HealingEncounter_Preset, size proto.HealingEncounter_RaidSize, phase int32) float64 {
	if preset == proto.HealingEncounter_PresetCustom {
		preset = proto.HealingEncounter_PresetMixed
	}
	scales := healingEncounterScale[preset][size]
	return scales[min(max(phase, 0), int32(len(scales)-1))]
}

// MixedHealingEncounter is the Mixed preset, the healer pages' default.
func MixedHealingEncounter(size proto.HealingEncounter_RaidSize, phase int32) *proto.HealingEncounter {
	return HealingEncounterPreset(proto.HealingEncounter_PresetMixed, size, phase, 1)
}
