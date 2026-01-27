package warrior

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (warrior *Warrior) registerHamstringSpell() {
	actionID := core.ActionID{SpellID: 1715}

	warrior.HamstringAuras = warrior.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
		return target.GetOrRegisterAura(core.Aura{
			Label:    "Hamstring" + warrior.Label,
			ActionID: actionID,
			Duration: time.Second * 10,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				//target.PseudoStats.Stunned = true
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				//target.PseudoStats.Stunned = false
			},
		})
	})

	warrior.Hamstring = warrior.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagAPL,

		RageCost: core.RageCostOptions{
			Cost: 10 - float64(warrior.Talents.FocusedRage),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true,
		},
		// ExtraCastCondition still needs to be implemented, unnecessary as Hamstring can be used in Battle/Berserker(?)

		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			result := spell.CalcOutcome(sim, target, spell.OutcomeMeleeSpecialHit)
			if result.Landed() {
				warrior.HamstringAuras.Get(target).Activate(sim)
			}
		},

		RelatedAuras: []core.AuraArray{warrior.HamstringAuras},
	})
}
