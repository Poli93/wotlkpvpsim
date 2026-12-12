package priest

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (priest *Priest) registerPrayerOfHealingSpell() {
	// the Prayer of Healing heal the glyph's hot comes off
	var glyphHeal float64
	var glyphSpell *core.Spell

	priest.PrayerOfHealing = priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48072},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | core.SpellFlagCasterHealingReceived,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.48,
			Multiplier: 1 -
				.1*float64(priest.Talents.HealingPrayers) -
				core.TernaryFloat64(priest.HasSetBonus(ItemSetVestmentsOfAbsolution, 2), 0.1, 0),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Second * 3,
			},
		},

		BonusCritRating: 0 +
			1*float64(priest.Talents.HolySpecialization)*core.CritRatingPerCritChance +
			core.TernaryFloat64(priest.HasSetBonus(ItemSetSanctificationRegalia, 2), 10*core.CritRatingPerCritChance, 0),
		DamageMultiplier: priest.healMultiplier(.02*float64(priest.Talents.SpiritualHealing), .02*float64(priest.Talents.DivineProvidence)),
		CritMultiplier:   priest.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			targetAgent := target.Env.Raid.GetPlayerFromUnitIndex(target.UnitIndex)
			party := targetAgent.GetCharacter().Party

			for _, partyAgent := range party.PlayersAndPets {
				partyTarget := &partyAgent.GetCharacter().Unit
				// the spell's 30 yd around its target (healing encounters place the raid)
				if !sim.Raid.WithinYards(target, partyTarget, 30) {
					continue
				}
				baseHealing := sim.Roll(2109, 2228) + 0.526*spell.HealingPower(partyTarget)
				result := spell.CalcHealing(sim, partyTarget, baseHealing, spell.OutcomeHealingCrit)
				heal := result.Damage
				spell.DealHealing(sim, result)
				// spell_pri_glyph_of_prayer_of_healing: 20% of the heal (crit and healing taken in) over the hot's 2
				// ticks, nothing off a heal of 0
				if glyphSpell != nil && heal > 0 {
					glyphHeal = float64(int32(heal*0.2) / 2)
					glyphSpell.Hot(partyTarget).Apply(sim)
				}
			}
		},
	})

	if priest.HasMajorGlyph(proto.PriestMajorGlyph_GlyphOfPrayerOfHealing) {
		glyphSpell = priest.GetOrRegisterSpell(core.SpellConfig{
			ActionID:    core.ActionID{ItemID: 42409},
			SpellSchool: core.SpellSchoolHoly,
			ProcMask:    core.ProcMaskSpellHealing,
			Flags:       core.SpellFlagNoOnCastComplete | core.SpellFlagHelpful,

			// 56161's class mask is 0: no talent or spell mod, only the healing done auras at each tick
			DamageMultiplier: 1,
			ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

			Hot: core.DotConfig{
				Aura: core.Aura{
					Label: "PoH Glyph",
				},
				NumberOfTicks: 2,
				TickLength:    time.Second * 3,
				OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
					dot.SnapshotBaseDamage = glyphHeal
					dot.SnapshotAttackerMultiplier = priest.healingDoneMultiplier()
				},
				OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
					dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeTick)
				},
			},
		})
	}
}
