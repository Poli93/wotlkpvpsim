package priest

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (priest *Priest) registerRenewSpell() {
	actionID := core.ActionID{SpellID: 48068}
	// Empowered Renew: +5% coefficient a rank (SPELLMOD_BONUS_MULTIPLIER percent)
	spellCoeff := 0.376 * (1 + .05*float64(priest.Talents.EmpoweredRenew))

	if priest.Talents.EmpoweredRenew > 0 {
		priest.EmpoweredRenew = priest.RegisterSpell(core.SpellConfig{
			ActionID:    core.ActionID{SpellID: 63543},
			SpellSchool: core.SpellSchoolHoly,
			ProcMask:    core.ProcMaskSpellHealing,
			Flags:       core.SpellFlagNoOnCastComplete | core.SpellFlagHelpful,

			BonusCritRating: float64(priest.Talents.HolySpecialization) * 1 * core.CritRatingPerCritChance,
			// 63544 takes no spell mod (Spell.dbc), only the healing done auras
			DamageMultiplier: priest.healingDoneMultiplier(),
			CritMultiplier:   priest.DefaultHealingCritMultiplier(),
			ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				// spell_pri_renew (TrinityCore): 5% a rank of the hot's amount (its caster's bonuses in, the target's
				// healing taken not) times its ticks
				hot := priest.Renew.Hot(target)
				tick := float64(int32(hot.SnapshotBaseDamage * hot.SnapshotAttackerMultiplier))
				baseHealing := tick * float64(priest.renewTicks()) * .05 * float64(priest.Talents.EmpoweredRenew)
				spell.CalcAndDealHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
			},
		})
	}

	priest.Renew = priest.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | core.SpellFlagCasterHealingReceived,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.17,
			Multiplier: 1 - []float64{0, .04, .07, .10}[priest.Talents.MentalAgility],
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		DamageMultiplier: priest.renewHealingMultiplier(),
		ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Renew",
			},
			NumberOfTicks: priest.renewTicks(),
			TickLength:    time.Second * 3,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = 280 + spellCoeff*dot.Spell.HealingPower(target)
				dot.SnapshotAttackerMultiplier = dot.Spell.CasterHealingMultiplier()
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeTick)
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.SpellMetrics[target.UnitIndex].Hits++
			spell.Hot(target).Apply(sim)

			if priest.EmpoweredRenew != nil {
				priest.EmpoweredRenew.Cast(sim, target)
			}
		},
	})
}

func (priest *Priest) renewTicks() int32 {
	return 5 - core.TernaryInt32(priest.HasMajorGlyph(proto.PriestMajorGlyph_GlyphOfRenew), 1, 0)
}

// renewHealingMultiplier is Renew's SPELLMOD_DOT percents, added up (Spiritual Healing, Twin Disciplines, Improved
// Renew, the glyph), times the healing done auras.
func (priest *Priest) renewHealingMultiplier() float64 {
	return priest.healMultiplier(.02*float64(priest.Talents.SpiritualHealing), .01*float64(priest.Talents.TwinDisciplines),
		.05*float64(priest.Talents.ImprovedRenew),
		core.TernaryFloat64(priest.HasMajorGlyph(proto.PriestMajorGlyph_GlyphOfRenew), .25, 0))
}
