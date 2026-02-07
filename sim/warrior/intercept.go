package warrior

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (warrior *Warrior) registerInterceptSpell() {
	actionID := core.ActionID{SpellID: 20252}

	warrior.InterceptAuras = warrior.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
		return target.GetOrRegisterAura(core.Aura{
			Label:    "Intercept" + warrior.Label,
			ActionID: actionID,
			Duration: time.Second * 3,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				target.PseudoStats.Stunned = true
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				target.PseudoStats.Stunned = false
			},
		})
	})

	warrior.Intercept = warrior.RegisterSpell(core.SpellConfig{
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
				Duration: 30,
				//Duration: warrior.intensifyRageCooldown(time.Minute * 5),
			},
		},
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return warrior.StanceMatches(BerserkerStance)
		},

		DamageMultiplier: 1,
		CritMultiplier:   warrior.critMultiplier(mh),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := 0.12 * spell.MeleeAttackPower()
			result := spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeSpecialHitAndCrit)
			if result.Landed() {
				warrior.InterceptAuras.Get(target).Activate(sim)
			}
		},

		RelatedAuras: []core.AuraArray{warrior.InterceptAuras},
	})
}
