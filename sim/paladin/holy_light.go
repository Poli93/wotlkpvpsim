package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	//"github.com/wowsims/wotlk/sim/core/proto"
)

func (paladin *Paladin) registerHolyLightSpell() {
	spellCoeff := (2.5 / 3.5 * 1.25 * 1.88) // + 0.04*float64(priest.Talents.EmpoweredHealing)

	paladin.HolyLight = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48782},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.29,
			Multiplier: 1,
			/*Multiplier: 1 -
			.05*float64(priest.Talents.ImprovedFlashHeal) -
			core.TernaryFloat64(priest.HasMajorGlyph(proto.PriestMajorGlyph_GlyphOfFlashHeal), .1, 0),*/
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Millisecond * 2500,
			},
		},

		//BonusCritRating: float64(priest.Talents.HolySpecialization) * 1 * core.CritRatingPerCritChance,
		DamageMultiplier: 1,
		/*DamageMultiplier: 1 *
		(1 + .02*float64(priest.Talents.SpiritualHealing)) *
		(1 + .01*float64(priest.Talents.BlessedResilience)) *
		(1 + .02*float64(priest.Talents.FocusedPower)),*/
		CritMultiplier:   paladin.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 1,
		//ThreatMultiplier: 1 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(4888, 5444) + spellCoeff*spell.HealingPower(target)
			spell.CalcAndDealHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
		},
	})
}
