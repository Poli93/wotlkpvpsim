package priest

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// raidHealTargets are the units a raid-wide heal picks from: the healing encounter's raid, else the raid's players.
func (priest *Priest) raidHealTargets() []*core.Unit {
	if units := priest.Env.Raid.HealingTargets(); units != nil {
		return units
	}
	return priest.Env.Raid.AllPlayerUnits
}

// raidSmartHealTargets are raidHealTargets with the healing encounter's pets (spell_pri_divine_hymn's RaidCheck
// takes a raid member's pet).
func (priest *Priest) raidSmartHealTargets() []*core.Unit {
	if units := priest.Env.Raid.SmartHealTargets(); units != nil {
		return units
	}
	return priest.Env.Raid.AllPlayerUnits
}

// lowestHealthUnits returns the n units with the lowest health percent (TC Trinity::HealthPctOrderPred), in raid
// order on ties.
func lowestHealthUnits(units []*core.Unit, n int) []*core.Unit {
	picks := slices.Clone(units)
	slices.SortStableFunc(picks, func(a, b *core.Unit) int {
		pa, pb := healthPct(a), healthPct(b)
		switch {
		case pa < pb:
			return -1
		case pa > pb:
			return 1
		}
		return 0
	})
	return picks[:min(n, len(picks))]
}

// Divine Hymn (64843): an 8 s channel, hasted (AttributesEx5 0x2000), that every 2 s heals the 3 lowest health
// raid members (64844, TC spell_pri_divine_hymn) and gives them 10% more healing received for 8 s.
func (priest *Priest) registerDivineHymnSpell() {
	// aura 118: only the largest healing received bonus counts (core NewHealingPctAura)
	hymnBuffs := priest.NewAllyAuraArray(func(unit *core.Unit) *core.Aura {
		return unit.NewHealingPctAura(core.Aura{
			Label:    "Divine Hymn-" + priest.Label,
			ActionID: core.ActionID{SpellID: 64844},
			Duration: time.Second * 8,
		}, 0.1)
	})

	heal := priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 64844},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagCasterHealingReceived,

		// Divine Providence is its only spell mod (Spell.dbc); Holy Specialization's crit doesn't reach it
		DamageMultiplier: priest.healMultiplier(.02 * float64(priest.Talents.DivineProvidence)),
		CritMultiplier:   priest.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// TODO: research Divine Hymn's coefficient on Warmane (raid logs or an in-game test at two spell power
			// levels): 0.5362 is AzerothCore's spell_bonus_data, Spell.dbc's bonus multiplier is 0.564.
			// Check on Warmane (no raid-log priest had both a known spell power and Hymn heals to fit it).
			baseHealing := sim.Roll(3024, 3342) + 0.5362*spell.HealingPower(target)
			spell.CalcAndDealHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
			// a second Hymn heal refreshes it
			hymnBuffs.Get(target).Activate(sim)
		},
	})

	priest.DivineHymn = priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 64843},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagChanneled | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.63,
			Multiplier: 1 - .05*float64(priest.Talents.ImprovedHealing),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    priest.NewTimer(),
				Duration: time.Minute * 8,
			},
		},
		ThreatMultiplier: 0,

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Divine Hymn Channel",
			},
			NumberOfTicks:       4,
			TickLength:          time.Second * 2,
			AffectedByCastSpeed: true,
			OnTick: func(sim *core.Simulation, _ *core.Unit, dot *core.Dot) {
				for _, unit := range lowestHealthUnits(priest.raidSmartHealTargets(), 3) {
					heal.Cast(sim, unit)
				}
			},
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			spell.Hot(&priest.Unit).Apply(sim)
		},
	})
}

// Guardian Spirit (47788): 40% more healing received for 10 s, and the first lethal hit is absorbed and the target
// healed for 50% of its maximum health instead (TC spell_pri_guardian_spirit, 48153). With the glyph the
// cooldown resets to 1 min if it ran out unused.
func (priest *Priest) registerGuardianSpiritSpell() {
	if !priest.Talents.GuardianSpirit {
		return
	}

	saveHeal := priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48153},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreModifiers,

		DamageMultiplier: 1,
		ThreatMultiplier: 0,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealHealing(sim, target, target.MaxHealth()*0.5, spell.OutcomeAlwaysHit)
		},
	})

	hasGlyph := priest.HasMajorGlyph(proto.PriestMajorGlyph_GlyphOfGuardianSpirit)
	var castAt time.Duration
	triggered := false

	auras := priest.NewAllyAuraArray(func(unit *core.Unit) *core.Aura {
		// aura 118: only the largest healing received bonus counts (core NewHealingPctAura)
		aura := unit.NewHealingPctAura(core.Aura{
			Label:    "Guardian Spirit-" + priest.Label,
			ActionID: core.ActionID{SpellID: 47788},
			Duration: time.Second * 10,
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				if hasGlyph && !triggered {
					priest.GuardianSpirit.CD.Set(castAt + time.Minute)
				}
			},
		}, 0.4)
		unit.RegisterDeathSave(func(sim *core.Simulation) bool {
			if !aura.IsActive() {
				return false
			}
			triggered = true
			// the aura goes first, so the save heal doesn't get the 40%
			aura.Deactivate(sim)
			saveHeal.Cast(sim, aura.Unit)
			return true
		})
		return aura
	})

	priest.GuardianSpirit = priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 47788},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.06,
			Multiplier: 1 - []float64{0, .04, .07, .10}[priest.Talents.MentalAgility],
		},
		Cast: core.CastConfig{
			// no global cooldown (Spell.dbc StartRecoveryTime 0)
			CD: core.Cooldown{
				Timer:    priest.NewTimer(),
				Duration: time.Minute * 3,
			},
		},
		ThreatMultiplier: 0,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			castAt = sim.CurrentTime
			triggered = false
			auras.Get(target).Activate(sim)
		},
	})
}

// Lightwell (48087): lasts 3 min with 10 charges (59907); a raid member who clicks it gets Lightwell Renew
// (48085): 1540 every 2 s for 6 s, cast as the priest, cancelled once the target has taken 30% of its maximum
// health in damage (TC spell_pri_lightwell_renew). The Glyph of Lightwell adds 20%.
//
// TODO: match Lightwell to Warmane. Who clicks it and when is a guess here (the lowest health raid member under
// 50% health without Lightwell Renew, checked every second), and the 0.3333 per tick coefficient is
// AzerothCore's for the lower ranks (rank 6, 48085, has no row). Check both, and the 10 charges, in logs.
func (priest *Priest) registerLightwellSpell() {
	if !priest.Talents.Lightwell {
		return
	}

	const clickBelowHealth = 0.5
	glyph := core.TernaryFloat64(priest.HasMajorGlyph(proto.PriestMajorGlyph_GlyphOfLightwell), 1.2, 1)

	damageTaken := make([]float64, len(priest.Env.AllUnits))
	renew := priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48085},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagCasterHealingReceived,

		DamageMultiplier: priest.healingDoneMultiplier() * glyph,
		ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Lightwell Renew",
				OnGain: func(aura *core.Aura, sim *core.Simulation) {
					damageTaken[aura.Unit.UnitIndex] = 0
				},
				OnSpellHitTaken: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
					damageTaken[aura.Unit.UnitIndex] += result.Damage
					if damageTaken[aura.Unit.UnitIndex] >= 0.3*aura.Unit.MaxHealth() {
						aura.Deactivate(sim)
					}
				},
			},
			NumberOfTicks: 3,
			TickLength:    time.Second * 2,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = 1540 + 0.3333*dot.Spell.HealingPower(target)
				dot.SnapshotAttackerMultiplier = dot.Spell.CasterHealingMultiplier()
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

	charges := 0
	var clicker *core.PendingAction
	well := priest.RegisterAura(core.Aura{
		Label:     "Lightwell",
		ActionID:  core.ActionID{SpellID: 48087},
		Duration:  time.Minute * 3,
		MaxStacks: 10,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			charges = 10
			aura.SetStacks(sim, int32(charges))
			clicker = core.StartPeriodicAction(sim, core.PeriodicActionOptions{
				Period: time.Second,
				OnAction: func(sim *core.Simulation) {
					for _, unit := range lowestHealthUnits(priest.raidHealTargets(), 1) {
						if healthPct(unit) >= clickBelowHealth || renew.Hot(unit).IsActive() {
							return
						}
						renew.Cast(sim, unit)
						charges--
						aura.SetStacks(sim, int32(charges))
						if charges == 0 {
							aura.Deactivate(sim)
						}
					}
				},
			})
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			if clicker != nil {
				clicker.Cancel(sim)
				clicker = nil
			}
		},
	})

	priest.Lightwell = priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48087},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.17,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Millisecond * 500,
			},
			CD: core.Cooldown{
				Timer:    priest.NewTimer(),
				Duration: time.Minute * 3,
			},
		},
		ThreatMultiplier: 0,

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			well.Activate(sim)
		},
	})
}

// Desperate Prayer (48173): heals the priest, 2 min cooldown. No healing spell mod reaches it (Spell.dbc); Holy
// Specialization adds crit.
func (priest *Priest) registerDesperatePrayerSpell() {
	if !priest.Talents.DesperatePrayer {
		return
	}

	priest.DesperatePrayer = priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48173},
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
				Duration: time.Minute * 2,
			},
		},

		BonusCritRating:  float64(priest.Talents.HolySpecialization) * 1 * core.CritRatingPerCritChance,
		DamageMultiplier: priest.healingDoneMultiplier(),
		CritMultiplier:   priest.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(3716, 4384) + 0.8057*spell.HealingPower(&priest.Unit)
			spell.CalcAndDealHealing(sim, &priest.Unit, baseHealing, spell.OutcomeHealingCrit)
		},
	})
}

// Holy Nova (48078): heals the priest's party for 48076 (713-827, 0.303). Divine Providence and the Glyph of
// Holy Nova add to it, Holy Specialization adds crit.
// TODO: it only reaches party members within 10 yd; without positions the whole party is healed. Its damage part
// (enemies within 10 yd) is left out: a healer stands away from the boss.
func (priest *Priest) registerHolyNovaSpell() {
	heal := priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48076},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagCasterHealingReceived,

		BonusCritRating: float64(priest.Talents.HolySpecialization) * 1 * core.CritRatingPerCritChance,
		DamageMultiplier: priest.healMultiplier(.02*float64(priest.Talents.DivineProvidence),
			core.TernaryFloat64(priest.HasMajorGlyph(proto.PriestMajorGlyph_GlyphOfHolyNova), .2, 0)),
		CritMultiplier:   priest.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(713, 827) + 0.303*spell.HealingPower(target)
			spell.CalcAndDealHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
		},
	})

	priest.HolyNova = priest.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48078},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.20,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},
		ThreatMultiplier: 0,

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			for _, agent := range priest.Party.Players {
				heal.Cast(sim, &agent.GetCharacter().Unit)
			}
		},
	})
}
