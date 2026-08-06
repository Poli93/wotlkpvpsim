package toc

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// The Twin Val'kyr (Fjola Lightbane + Eydis Darkbane) share a health pool in a
// sense, but the interesting sim question is a cleave/AoE one: your raid picks a
// single essence (Light or Dark), so only ONE twin takes full damage from you.
// The other twin — the one matching your essence — has her shield up and takes
// heavily reduced damage. We model that "off-target" twin with a permanent 50%
// damage-taken reduction so you can compare a single-target APL (burn the full
// twin) against a cleave/AoE APL (hit both, second one at half value).
//
// Encounter layout:
//
//	Target 0 = Fjola Lightbane  -> full damage (your focus target)
//	Target 1 = Eydis Darkbane   -> 50% damage taken (shielded off-target)
const twinValkyrDamageTakenMultiplier = 0.5

func addTwinValkyr25H(bossPrefix string) {
	// Full-damage twin (primary focus target).
	core.AddPresetTarget(&core.PresetTarget{
		PathPrefix: bossPrefix,
		Config: &proto.Target{
			Id:        34497, // Fjola Lightbane
			Name:      "Fjola Lightbane",
			Level:     83,
			MobType:   proto.MobType_MobTypeHumanoid,
			TankIndex: 0,

			Stats: stats.Stats{
				stats.Health:      3_349_320, // Est. ToGC 25 per-twin health
				stats.Armor:       10643,
				stats.AttackPower: 805,
				stats.BlockValue:  76,
			}.ToFloatArray(),

			SpellSchool:      proto.SpellSchool_SpellSchoolPhysical,
			SwingSpeed:       2.0,
			MinBaseDamage:    12000, // Est.
			SuppressDodge:    false,
			ParryHaste:       false,
			DualWield:        false,
			DualWieldPenalty: false,
			DamageSpread:     0.3333,
			TargetInputs:     make([]*proto.TargetInput, 0),
		},
		AI: nil, // Full-damage twin needs no special behavior.
	})

	// Shielded off-target twin (takes 50% reduced damage).
	core.AddPresetTarget(&core.PresetTarget{
		PathPrefix: bossPrefix,
		Config: &proto.Target{
			Id:        34496, // Eydis Darkbane
			Name:      "Eydis Darkbane",
			Level:     83,
			MobType:   proto.MobType_MobTypeHumanoid,
			TankIndex: 0,

			Stats: stats.Stats{
				stats.Health:      3_349_320, // Est. ToGC 25 per-twin health
				stats.Armor:       10643,
				stats.AttackPower: 805,
				stats.BlockValue:  76,
			}.ToFloatArray(),

			SpellSchool:      proto.SpellSchool_SpellSchoolPhysical,
			SwingSpeed:       2.0,
			MinBaseDamage:    12000, // Est.
			SuppressDodge:    false,
			ParryHaste:       false,
			DualWield:        false,
			DualWieldPenalty: false,
			DamageSpread:     0.3333,
			TargetInputs:     make([]*proto.TargetInput, 0),
		},
		AI: NewShieldedTwinAI(),
	})

	core.AddPresetEncounter("Twin Val'kyr", []string{
		bossPrefix + "/Fjola Lightbane",
		bossPrefix + "/Eydis Darkbane",
	})
}

// ShieldedTwinAI applies a permanent damage-taken reduction representing the
// essence-shield on the twin matching the raid's chosen essence.
type ShieldedTwinAI struct {
	Target *core.Target
}

func NewShieldedTwinAI() core.AIFactory {
	return func() core.TargetAI {
		return &ShieldedTwinAI{}
	}
}

func (ai *ShieldedTwinAI) Initialize(target *core.Target, _ *proto.Target) {
	ai.Target = target

	core.MakePermanent(target.GetOrRegisterAura(core.Aura{
		Label:    "Essence Shield (-50% Damage Taken)",
		ActionID: core.ActionID{SpellID: 65684}, // Dark Essence shield
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.PseudoStats.DamageTakenMultiplier *= twinValkyrDamageTakenMultiplier
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.PseudoStats.DamageTakenMultiplier /= twinValkyrDamageTakenMultiplier
		},
	}))
}

func (ai *ShieldedTwinAI) Reset(*core.Simulation) {}

func (ai *ShieldedTwinAI) ExecuteCustomRotation(*core.Simulation) {}
