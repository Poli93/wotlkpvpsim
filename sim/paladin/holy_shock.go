package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// registerHolyShockSpell is 48825 (spell_pal_holy_shock): 48821's heal on a friendly target, 48823's damage on an
// enemy.
func (paladin *Paladin) registerHolyShockSpell() {
	if !paladin.Talents.HolyShock {
		return
	}

	paladin.HolyShockHeal = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48821},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

		BonusCritRating:  paladin.sanctifiedLightCrit() + paladin.setHolyShockCrit(),
		DamageMultiplier: paladin.healingLightMultiplier(),
		CritMultiplier:   paladin.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(2401, 2599) + 0.8057*spell.HealingPower(target)
			paladin.directHeal(sim, target, spell, baseHealing, paladin.beacon.other)
		},
	})

	paladin.HolyShockDamage = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48823},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellDamage,
		Flags:       core.SpellFlagNoOnCastComplete,

		BonusCritRating:  paladin.sanctifiedLightCrit() + paladin.setHolyShockCrit(),
		DamageMultiplier: paladin.healingLightMultiplier(),
		CritMultiplier:   paladin.SpellCritMultiplier(),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := sim.Roll(1296, 1402) + 0.4286*spell.SpellPower()
			result := spell.CalcDamage(sim, target, baseDamage, spell.OutcomeMagicHitAndCrit)
			landed, crit := result.Landed(), result.DidCrit()
			spell.DealDamage(sim, result)
			if landed {
				paladin.useDivineFavor(sim)
			}
			if crit {
				paladin.infusionOnHolyShockCrit(sim)
			}
		},
	})

	paladin.HolyShock = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48825},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.18,
			Multiplier: 1 - 0.02*float64(paladin.Talents.Benediction),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    paladin.NewTimer(),
				Duration: time.Second*6 - paladin.glyphOfHolyShockCooldown(),
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			if target.Type == core.EnemyUnit {
				paladin.HolyShockDamage.Cast(sim, target)
			} else {
				paladin.HolyShockHeal.Cast(sim, target)
			}
		},
	})
}
