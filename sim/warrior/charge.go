package warrior

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (warrior *Warrior) registerChargeSpell() {
	actionID := core.ActionID{SpellID: 11578}

	warrior.ChargeAuras = warrior.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
		return target.GetOrRegisterAura(core.Aura{
			Label:    "Charge" + warrior.Label,
			ActionID: actionID,
			Duration: time.Second * 2,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				target.PseudoStats.Stunned = true
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				target.PseudoStats.Stunned = false
			},
		})
	})

	warrior.Charge = warrior.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		Flags:       core.SpellFlagAPL | core.SpellFlagCastTimeNoGCD,

		RageCost: core.RageCostOptions{
			Cost: 10 - float64(warrior.Talents.FocusedRage),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true,
			CD: core.Cooldown{
				Timer:    warrior.NewTimer(),
				Duration: 15,
			},
		},
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return warrior.StanceMatches(BattleStance)
		},

		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			result := spell.CalcOutcome(sim, target, spell.OutcomeMeleeSpecialHit)
			if result.Landed() {
				warrior.ChargeAuras.Get(target).Activate(sim)
			}
		},

		RelatedAuras: []core.AuraArray{warrior.ChargeAuras},
	})
}
