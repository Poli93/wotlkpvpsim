package shaman

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Glyph of Healing Wave, Tidal Force and T10's Chained Heal.

// registerGlyphOfHealingWaveHeal is 55533, which spell_sha_glyph_of_healing_wave casts on the shaman for 20% of a
// Healing Wave on someone else. No spell power, spell mod or healing done percent reaches it.
func (shaman *Shaman) registerGlyphOfHealingWaveHeal() {
	shaman.glyphOfHealingWaveHeal = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 55533},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreAttackerModifiers,

		DamageMultiplier: 1,
		CritMultiplier:   shaman.DefaultHealingCritMultiplier(),
		ThreatMultiplier: shaman.healingThreat(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealHealing(sim, target, shaman.glyphHealAmount, spell.OutcomeHealingCrit)
		},
	})
}

// healFromGlyphOfHealingWave heals for CalculatePct(heal, 20) of the whole heal, overheal included.
func (shaman *Shaman) healFromGlyphOfHealingWave(sim *core.Simulation, heal float64) {
	amount := float64(int32(heal * 0.2))
	if amount <= 0 {
		return
	}
	shaman.glyphHealAmount = amount
	shaman.glyphOfHealingWaveHeal.Cast(sim, &shaman.Unit)
}

// registerTidalForce is 55198 and its aura 55166: three charges of 20% crit for Healing Wave, Lesser Healing Wave
// and Chain Heal, one going on each crit of those, for 20 s.
func (shaman *Shaman) registerTidalForce() {
	if !shaman.Talents.TidalForce {
		return
	}
	heals := []*core.Spell{shaman.HealingWave, shaman.LesserHealingWave, shaman.ChainHeal}

	aura := shaman.RegisterAura(core.Aura{
		Label:     "Tidal Force",
		ActionID:  core.ActionID{SpellID: 55166},
		Duration:  time.Second * 20,
		MaxStacks: 3,
		OnStacksChange: func(aura *core.Aura, sim *core.Simulation, oldStacks int32, newStacks int32) {
			bonus := core.CritRatingPerCritChance * 20 * float64(newStacks-oldStacks)
			for _, heal := range heals {
				heal.BonusCritRating += bonus
			}
		},
		OnHealDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if result.DidCrit() && slices.Contains(heals, spell) {
				aura.RemoveStack(sim)
			}
		},
	})

	shaman.TidalForce = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 55198},
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskEmpty,
		// off the GCD and no cast of a heal: it doesn't use up T10's Rapid Currents
		Flags: core.SpellFlagAPL | core.SpellFlagNoOnCastComplete,
		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    shaman.NewTimer(),
				Duration: time.Minute * 3,
			},
		},
		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			aura.Activate(sim)
			aura.SetStacks(sim, aura.MaxStacks)
		},
	})
}

// registerChainedHeal is 70809, the hot T10's 4 piece puts on the target of a Chain Heal crit.
func (shaman *Shaman) registerChainedHeal() {
	shaman.chainedHeal = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 70809},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: shaman.healingThreat(),

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Chained Heal",
			},
			NumberOfTicks: 3,
			TickLength:    time.Second * 3,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				// each tick takes the healing done percent (Purification) and the target's healing taken
				dot.SnapshotBaseDamage = shaman.chainedHealAmount
				dot.SnapshotAttackerMultiplier = 1 + 0.02*float64(shaman.Talents.Purification)
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeTick)
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.SpellMetrics[target.UnitIndex].Hits++
			spell.Hot(target).Apply(sim)
		},
	})
}

// chainHealHeals is spell_sha_t10_restoration_4p_bonus as TrinityCore has it: a Chain Heal crit casts the hot on its
// target for int32(int32(heal × 25%) / 3) a tick, replacing the shaman's hot already there. (AzerothCore rolls what
// the old hot had left into the new one and lands it on its own 400 ms step.)
func (shaman *Shaman) chainHealHeals(sim *core.Simulation, target *core.Unit, heal float64) {
	if shaman.chainedHeal == nil || heal <= 0 {
		return
	}
	shaman.chainedHealAmount = float64(int32(heal*0.25) / 3)
	shaman.chainedHeal.Cast(sim, target)
}
