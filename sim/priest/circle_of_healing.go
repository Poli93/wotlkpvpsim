package priest

import (
	"cmp"
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (priest *Priest) registerCircleOfHealingSpell() {
	if !priest.Talents.CircleOfHealing {
		return
	}

	numTargets := 5 + core.TernaryInt(priest.HasMajorGlyph(proto.PriestMajorGlyph_GlyphOfCircleOfHealing), 1, 0)
	var targets []*core.Unit

	priest.CircleOfHealing = priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48089},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | core.SpellFlagCasterHealingReceived,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.21,
			Multiplier: 1 - []float64{0, .04, .07, .10}[priest.Talents.MentalAgility],
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    priest.NewTimer(),
				Duration: time.Second * 6,
			},
		},

		BonusCritRating: float64(priest.Talents.HolySpecialization) * 1 * core.CritRatingPerCritChance,
		// Twin Disciplines reaches Circle of Healing (Spell.dbc), which the sim missed
		DamageMultiplier: priest.healMultiplier(.02*float64(priest.Talents.SpiritualHealing),
			.02*float64(priest.Talents.DivineProvidence), .01*float64(priest.Talents.TwinDisciplines),
			core.TernaryFloat64(priest.HasSetBonus(ItemSetCrimsonAcolytesRaiment, 4), .1, 0)),
		CritMultiplier:   priest.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			targets = circleOfHealingTargets(targets[:0], priest.Env.Raid, target, numTargets)
			healFromSP := 0.4029 * spell.HealingPower(target)
			for _, aoeTarget := range targets {
				baseHealing := sim.Roll(958, 1058) + healFromSP
				spell.CalcAndDealHealing(sim, aoeTarget, baseHealing, spell.OutcomeHealingCrit)
			}
		},
	})
}

// circleOfHealingTargets is spell_pri_circle_of_healing's pick: the living raid members within the spell's 15 yd
// of the target and, past n of them, the n lowest in health percent, a tie keeping raid order. Without a healing
// encounter everyone is in range.
func circleOfHealingTargets(targets []*core.Unit, raid *core.Raid, center *core.Unit, n int) []*core.Unit {
	for _, unit := range raid.AllUnits {
		if unit.HasHealthBar() && unit.CurrentHealth() <= 0 {
			continue
		}
		if !raid.WithinYards(center, unit, 15) {
			continue
		}
		targets = append(targets, unit)
	}
	if len(targets) > n {
		slices.SortStableFunc(targets, func(a, b *core.Unit) int {
			return cmp.Compare(healthPct(a), healthPct(b))
		})
		targets = targets[:n]
	}
	return targets
}
