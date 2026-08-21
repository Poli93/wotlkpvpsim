package toc

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Twin Val'kyr (Fjola Lightbane + Eydis Darkbane), modeled as a two-target cleave
// scenario for the "is it worth AoEing?" question. The raid stacks a single essence,
// so the opposite-essence twin you focus takes bonus damage (Empowering Light/Dark),
// while the same-essence twin is shielded and takes reduced damage.
//
//	Target 0 = Fjola Lightbane  -> +100% damage taken (your empowered focus target)
//	Target 1 = Eydis Darkbane   -> -50% damage taken  (shielded off-target)
//
// Damage to either twin drains the shared health pool (handled by the core engine
// when Use Health is enabled). Both modifiers are flat/constant simplifications.
const (
	twinValkyrPrimaryDamageTakenMultiplier   = 2.0 // +100% on the focused twin
	twinValkyrOffTargetDamageTakenMultiplier = 0.5 // -50% on the shielded twin
)

func addTwinValkyr25H(bossPrefix string) {
	// Empowered focus twin (+100% damage taken).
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
		AI: NewTwinValkyrAI("Empowered Essence (+100% Damage Taken)", core.ActionID{SpellID: 65686}, twinValkyrPrimaryDamageTakenMultiplier),
	})

	// Shielded off-target twin (-50% damage taken).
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
		AI: NewTwinValkyrAI("Essence Shield (-50% Damage Taken)", core.ActionID{SpellID: 65684}, twinValkyrOffTargetDamageTakenMultiplier),
	})

	core.AddPresetEncounter("Twin Val'kyr", []string{
		bossPrefix + "/Fjola Lightbane",
		bossPrefix + "/Eydis Darkbane",
	})
}

// twinValkyrAI applies a permanent flat damage-taken multiplier to its twin,
// standing in for the essence empowerment (>1) or shield (<1) mechanic.
type twinValkyrAI struct {
	label      string
	actionID   core.ActionID
	multiplier float64

	Target *core.Target
}

func NewTwinValkyrAI(label string, actionID core.ActionID, multiplier float64) core.AIFactory {
	return func() core.TargetAI {
		return &twinValkyrAI{label: label, actionID: actionID, multiplier: multiplier}
	}
}

func (ai *twinValkyrAI) Initialize(target *core.Target, _ *proto.Target) {
	ai.Target = target

	multiplier := ai.multiplier
	core.MakePermanent(target.GetOrRegisterAura(core.Aura{
		Label:    ai.label,
		ActionID: ai.actionID,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.PseudoStats.DamageTakenMultiplier *= multiplier
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.PseudoStats.DamageTakenMultiplier /= multiplier
		},
	}))
}

func (ai *twinValkyrAI) Reset(*core.Simulation) {}

func (ai *twinValkyrAI) ExecuteCustomRotation(*core.Simulation) {}
