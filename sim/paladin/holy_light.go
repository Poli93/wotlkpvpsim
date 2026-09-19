package paladin

import (
	"math"
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (paladin *Paladin) registerHolyLightSpell() {
	spellCoeff := (2.5 / 3.5 * 1.25 * 1.88) // + 0.04*float64(priest.Talents.EmpoweredHealing)

	var glyphHeal *core.Spell
	var glyphHealAmount float64

	if paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfHolyLight) {
		glyphHeal = paladin.RegisterSpell(core.SpellConfig{
			ActionID:    core.ActionID{SpellID: 54968},
			SpellSchool: core.SpellSchoolHoly,
			ProcMask:    core.ProcMaskSpellHealing,
			Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

			DamageMultiplier: 1,
			ThreatMultiplier: 0.5,

			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				spell.CalcAndDealHealing(sim, target, glyphHealAmount, spell.OutcomeAlwaysHit)
			},
		})
	}

	paladin.HolyLight = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48782},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.29,
			Multiplier: 1 -
				core.TernaryFloat64(paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfSealOfWisdom), .05, 0),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Millisecond * 2500,
			},
			ModifyCast: func(sim *core.Simulation, spell *core.Spell, cast *core.Cast) {
				if cast.CastTime > 0 {
					paladin.AutoAttacks.DelayMeleeBy(sim, cast.CastTime)
				}
			},
		},

		BonusCritRating: float64(paladin.Talents.SanctifiedLight) * 2 * core.CritRatingPerCritChance,
		DamageMultiplier: 1 *
			(1 + .04*float64(paladin.Talents.HealingLight)),
		/*DamageMultiplier: 1 *
		(1 + .02*float64(priest.Talents.SpiritualHealing)) *
		(1 + .01*float64(priest.Talents.BlessedResilience)) *
		(1 + .02*float64(priest.Talents.FocusedPower)),*/
		CritMultiplier:   paladin.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5,
		//ThreatMultiplier: 1 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(4888, 5444) + spellCoeff*spell.HealingPower(target)
			result := spell.CalcAndDealHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)

			if glyphHeal != nil && result.Damage > 0 {
				glyphHealAmount = result.Damage * 0.1

				targets := paladin.Env.Raid.AllUnits
				type Candidate struct {
					Unit *core.Unit
					HPP  float64
				}
				candidates := make([]Candidate, 0, len(targets))
				for _, unit := range targets {
					// Skip the primary target and any unit without a health bar — only units
					// with health (e.g. healing target dummies) are valid splash targets, and
					// CurrentHealthPercent would nil-deref on a bar-less unit.
					if unit == target || !unit.HasHealthBar() {
						continue
					}
					candidates = append(candidates, Candidate{Unit: unit, HPP: unit.CurrentHealthPercent()})
				}

				slices.SortFunc(candidates, func(a, b Candidate) int {
					if a.HPP < b.HPP {
						return -1
					}
					if a.HPP > b.HPP {
						return 1
					}
					return 0
				})

				for i := 0; i < len(candidates) && i < int(paladin.GlyphOfHolyLightTargets); i++ {
					glyphHeal.Cast(sim, candidates[i].Unit)
				}
			}
		},
	})

	// Libram of Renewal hackfix
	if paladin.Ranged().ID == 40705 {
		base := paladin.BaseMana * 0.29
		floored := math.Floor(base + 1e-9)

		mult := 1.0
		if paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfSealOfWisdom) {
			mult = 0.95
		}

		paladin.HolyLight.DefaultCast.Cost -= (base - floored) * mult

		reduction := 113.0 * mult
		paladin.HolyLight.DefaultCast.Cost -= reduction
	}
}
