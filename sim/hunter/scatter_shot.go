package hunter

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (hunter *Hunter) registerScatterShotSpell() {
	if !hunter.Talents.ScatterShot {
		return
	}

	hunter.ScatterShot = hunter.RegisterSpell(core.SpellConfig{
		ActionID:     core.ActionID{SpellID: 19503},
		SpellSchool:  core.SpellSchoolPhysical,
		ProcMask:     core.ProcMaskRangedSpecial,
		Flags:        core.SpellFlagMeleeMetrics | core.SpellFlagIncludeTargetBonusDamage | core.SpellFlagAPL | SpellFlagMarkedForDeath,
		MissileSpeed: 60,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.08,
			Multiplier: 1 - 0.03*float64(hunter.Talents.Efficiency),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true, // Hunter GCD is locked at 1.5s
			CD: core.Cooldown{
				Timer:    hunter.NewTimer(),
				Duration: time.Second * 30,
			},
		},

		DamageMultiplier: 0.5,
		CritMultiplier:   hunter.critMultiplier(true, false, false),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := hunter.RangedWeaponDamage(sim, hunter.unmarkedRangedAttackPower()) +
				hunter.AmmoDamageBonus +
				spell.BonusWeaponDamage()

			spell.WaitTravelTime(sim, func(sim *core.Simulation) {
				baseDamage += hunter.huntersMarkWeaponDamage(spell, target, hunter.AutoAttacks.Ranged().SwingSpeed, 0.5)
				spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeRangedHitAndCrit)
			})
		},
	})
}
