package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (paladin *Paladin) registerSacredShieldSpell() {
	actionID := core.ActionID{SpellID: 53601}
	absorbActionID := core.ActionID{SpellID: 58597}

	ssAbsorb := paladin.RegisterSpell(core.SpellConfig{
		ActionID:    absorbActionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

		DamageMultiplier: 1 * (1 + 0.1*float64(paladin.Talents.DivineGuardian)),
		ThreatMultiplier: 1,

		Shield: core.ShieldConfig{
			Aura: core.Aura{
				Label:    "Sacred Shield Absorb",
				ActionID: absorbActionID,
				Duration: time.Second * 6,
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			absorb := 500.0 + 0.75*spell.HealingPower(target)
			spell.Shield(target).Apply(sim, absorb)
		},
	})

	duration := time.Second * 30
	if paladin.Talents.DivineGuardian > 0 {
		duration += time.Second * 15 * time.Duration(paladin.Talents.DivineGuardian)
	}

	paladin.SacredShieldAuras = paladin.NewAllyAuraArray(func(target *core.Unit) *core.Aura {
		return target.GetOrRegisterAura(core.Aura{
			Label:    "Sacred Shield-" + paladin.Label,
			ActionID: actionID,
			Duration: duration,
			Icd: &core.Cooldown{
				Timer:    target.NewTimer(),
				Duration: time.Second * 6,
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				if paladin.SacredShieldTarget == aura.Unit {
					paladin.SacredShieldTarget = nil
				}
			},
			OnSpellHitTaken: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if result.Damage > 0 && aura.Icd.IsReady(sim) {
					aura.Icd.Use(sim)
					ssAbsorb.Cast(sim, aura.Unit)
				}
			},
		})
	})

	paladin.SacredShield = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.12,
			Multiplier: 1 - 0.02*float64(paladin.Talents.Benediction),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			if paladin.SacredShieldTarget != nil {
				paladin.SacredShieldAuras.Get(paladin.SacredShieldTarget).Deactivate(sim)
			}
			paladin.SacredShieldTarget = target
			paladin.SacredShieldAuras.Get(target).Activate(sim)
		},
	})
}
