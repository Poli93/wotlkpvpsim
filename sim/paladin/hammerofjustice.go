package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (paladin *Paladin) registerHammerOfJusticeSpell() {
	actionID := core.ActionID{SpellID: 10308}

	paladin.HoJAuras = paladin.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
		return target.GetOrRegisterAura(core.Aura{
			Label:    "Hammer of Justice" + paladin.Label,
			ActionID: actionID,
			Duration: time.Second * 6,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				target.PseudoStats.Stunned = true
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				target.PseudoStats.Stunned = false
			},
		})
	})

	paladin.HammerOfJustice = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.03,
			Multiplier: 1 - 0.02*float64(paladin.Talents.Benediction),
		},
		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    paladin.NewTimer(),
				Duration: time.Second * 45,
			},
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			result := spell.CalcOutcome(sim, target, spell.OutcomeMagicHit)
			if result.Landed() {
				paladin.HoJAuras.Get(target).Activate(sim)
			}
		},

		RelatedAuras: []core.AuraArray{paladin.HoJAuras},
	})
}
