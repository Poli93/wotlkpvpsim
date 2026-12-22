package druid

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	//	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func (druid *Druid) ThickHideMultiplier() float64 {
	thickHideMulti := 1.0

	if druid.Talents.ThickHide > 0 {
		thickHideMulti += 0.04 + 0.03*float64(druid.Talents.ThickHide-1)
	}

	return thickHideMulti
}

func (druid *Druid) BearArmorMultiplier() float64 {
	sotfMulti := 1.0 + 0.33/3.0*float64(druid.Talents.SurvivalOfTheFittest)
	return 4.7 * sotfMulti
}

func (druid *Druid) ApplyTalents() {
	druid.AddStat(stats.SpellHit, float64(druid.Talents.BalanceOfPower)*2*core.SpellHitRatingPerHitChance)
	druid.AddStat(stats.SpellCrit, float64(druid.Talents.NaturalPerfection)*1*core.CritRatingPerCritChance)
	druid.PseudoStats.CastSpeedMultiplier *= 1 + (float64(druid.Talents.CelestialFocus) * 0.01)
	druid.PseudoStats.DamageDealtMultiplier *= 1 + (float64(druid.Talents.EarthAndMoon) * 0.02)
	druid.PseudoStats.SpiritRegenRateCasting = float64(druid.Talents.Intensity) * (0.5 / 3)
	druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexPhysical] *= 1 + 0.02*float64(druid.Talents.Naturalist)
	druid.ApplyEquipScaling(stats.Armor, druid.ThickHideMultiplier())

	if druid.Talents.LunarGuidance > 0 {
		bonus := 0.04 * float64(druid.Talents.LunarGuidance)
		druid.AddStatDependency(stats.Intellect, stats.SpellPower, bonus)
	}

	if druid.Talents.Dreamstate > 0 {
		bonus := 0.04 * float64(druid.Talents.Dreamstate)
		druid.AddStatDependency(stats.Intellect, stats.MP5, bonus)
	}

	if druid.Talents.HeartOfTheWild > 0 {
		bonus := 0.04 * float64(druid.Talents.HeartOfTheWild)
		druid.MultiplyStat(stats.Intellect, 1.0+bonus)
	}

	if druid.Talents.ImprovedFaerieFire > 0 && druid.CurrentTarget.HasAuraWithTag(core.FaerieFireAuraTag) {
		druid.AddStat(stats.SpellCrit, float64(druid.Talents.ImprovedFaerieFire)*1*core.CritRatingPerCritChance)
	}

	if druid.Talents.SurvivalOfTheFittest > 0 {
		bonus := 0.02 * float64(druid.Talents.SurvivalOfTheFittest)
		druid.MultiplyStat(stats.Stamina, 1.0+bonus)
		druid.MultiplyStat(stats.Strength, 1.0+bonus)
		druid.MultiplyStat(stats.Agility, 1.0+bonus)
		druid.MultiplyStat(stats.Intellect, 1.0+bonus)
		druid.MultiplyStat(stats.Spirit, 1.0+bonus)
		druid.PseudoStats.ReducedCritTakenChance += 0.02 * float64(druid.Talents.SurvivalOfTheFittest)
	}

	if druid.Talents.ImprovedMarkOfTheWild > 0 {
		bonus := 0.01 * float64(druid.Talents.ImprovedMarkOfTheWild)
		druid.MultiplyStat(stats.Stamina, 1.0+bonus)
		druid.MultiplyStat(stats.Strength, 1.0+bonus)
		druid.MultiplyStat(stats.Agility, 1.0+bonus)
		druid.MultiplyStat(stats.Intellect, 1.0+bonus)
		druid.MultiplyStat(stats.Spirit, 1.0+bonus)
	}

	if druid.Talents.PrimalPrecision > 0 {
		druid.AddStat(stats.Expertise, 5.0*float64(druid.Talents.PrimalPrecision)*core.ExpertisePerQuarterPercentReduction)
	}

	if druid.Talents.LivingSpirit > 0 {
		bonus := 0.05 * float64(druid.Talents.LivingSpirit)
		druid.MultiplyStat(stats.Spirit, 1.0+bonus)
	}

	druid.setupNaturesGrace()
	druid.applyGiftOfTheEarthmother()
	druid.registerNaturesSwiftnessCD()
	druid.applyEarthAndMoon()
	druid.applyMoonkinForm()
	druid.applyPrimalFury()
	druid.applyFuror()
	druid.applyOmenOfClarity()
	druid.applyEclipse()
	druid.applyImprovedLotp()
	druid.applyPredatoryInstincts()
	druid.applyNaturalReaction()
	druid.applyOwlkinFrenzy()
	druid.applyInfectedWounds()
	druid.applyPredatoryStrikes()
}

func (druid *Druid) setupNaturesGrace() {
	if druid.Talents.NaturesGrace == 0 {
		return
	}

	druid.NaturesGraceProcAura = druid.RegisterAura(core.Aura{
		Label:    "Natures Grace Proc",
		ActionID: core.ActionID{SpellID: 16886},
		Duration: time.Second * 3,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			druid.MultiplyCastSpeed(1.2)
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			druid.MultiplyCastSpeed(1 / 1.2)
		},
	})

	druid.naturesGraceProcChance = []float64{0, .33, .66, 1}[druid.Talents.NaturesGrace]
	core.RecordProcRate(core.ProcRate{Chance: druid.naturesGraceProcChance})
}

// tryNaturesGrace procs Nature's Grace from a crit when the spell finishes casting (the crit roll), not when its
// damage lands. Measured on Warmane: a Starfire crit applies Nature's Grace at cast completion, ~50-120ms before the
// (batched) damage, so the very next cast is hasted (2.05s -> 1.72s). Eclipse and Moonkin Form's mana do wait for
// the hit. Called by the Nature's Grace spells right after they roll their result.
func (druid *Druid) tryNaturesGrace(sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
	if druid.NaturesGraceProcAura == nil || !result.DidCrit() || !spell.Flags.Matches(SpellFlagNaturesGrace) {
		return
	}
	if sim.Proc(druid.naturesGraceProcChance, "Natures Grace") {
		druid.NaturesGraceProcAura.Activate(sim)
	}
}

func (druid *Druid) registerNaturesSwiftnessCD() {
	if !druid.Talents.NaturesSwiftness {
		return
	}
	actionID := core.ActionID{SpellID: 17116}

	var nsAura *core.Aura
	nsSpell := druid.RegisterSpell(Humanoid|Moonkin|Tree, core.SpellConfig{
		ActionID: actionID,
		Flags:    core.SpellFlagNoOnCastComplete,
		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    druid.NewTimer(),
				Duration: time.Minute * 3,
			},
		},
		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
			nsAura.Activate(sim)
		},
	})

	nsAura = druid.RegisterAura(core.Aura{
		Label:    "Natures Swiftness",
		ActionID: actionID,
		Duration: core.NeverExpires,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Starfire != nil {
				druid.Starfire.CastTimeMultiplier -= 1
			}
			if druid.Wrath != nil {
				druid.Wrath.CastTimeMultiplier -= 1
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Starfire != nil {
				druid.Starfire.CastTimeMultiplier += 1
			}
			if druid.Wrath != nil {
				druid.Wrath.CastTimeMultiplier += 1
			}
		},
		OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
			if !druid.Wrath.IsEqual(spell) && !druid.Starfire.IsEqual(spell) {
				return
			}

			// Remove the buff and put skill on CD
			aura.Deactivate(sim)
			nsSpell.CD.Use(sim)
			druid.UpdateMajorCooldowns()
		},
	})

	druid.AddMajorCooldown(core.MajorCooldown{
		Spell: nsSpell.Spell,
		Type:  core.CooldownTypeDPS,
		ShouldActivate: func(sim *core.Simulation, character *core.Character) bool {
			// Don't use NS unless we're casting a full-length starfire or wrath.
			return !character.HasTemporarySpellCastSpeedIncrease()
		},
	})
}

func (druid *Druid) applyEarthAndMoon() {
	if druid.Talents.EarthAndMoon == 0 {
		return
	}

	eamAuras := druid.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
		return core.EarthAndMoonAura(target, druid.Talents.EarthAndMoon)
	})
	druid.Env.RegisterPreFinalizeEffect(func() {
		if druid.Starfire != nil {
			druid.Starfire.RelatedAuras = append(druid.Starfire.RelatedAuras, eamAuras)
		}
		if druid.Wrath != nil {
			druid.Wrath.RelatedAuras = append(druid.Wrath.RelatedAuras, eamAuras)
		}
	})

	earthAndMoonSpell := druid.RegisterSpell(Any, core.SpellConfig{
		ActionID: core.ActionID{SpellID: 60432},
		ProcMask: core.ProcMaskSuppressedProc,
		Flags:    core.SpellFlagNoLogs,
		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			eamAuras.Get(target).Activate(sim)
		},
	})

	druid.RegisterAura(core.Aura{
		Label:    "Earth And Moon Talent",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if result.Landed() && (druid.Starfire.IsEqual(spell) || druid.Wrath.IsEqual(spell)) {
				earthAndMoonSpell.Cast(sim, result.Target)
			}
		},
	})
}

func (druid *Druid) applyPrimalFury() {
	if druid.Talents.PrimalFury == 0 {
		return
	}

	procChance := []float64{0, 0.5, 1}[druid.Talents.PrimalFury]
	core.RecordProcRate(core.ProcRate{Chance: procChance})
	actionID := core.ActionID{SpellID: 37117}
	rageMetrics := druid.NewRageMetrics(actionID)
	cpMetrics := druid.NewComboPointMetrics(actionID)

	druid.RegisterAura(core.Aura{
		Label:    "Primal Fury",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if druid.InForm(Bear) {
				if result.Outcome.Matches(core.OutcomeCrit) {
					if sim.Proc(procChance, "Primal Fury") {
						druid.AddRage(sim, 5, rageMetrics)
					}
				}
			} else if druid.InForm(Cat) {
				if druid.IsMangle(spell) || druid.Shred.IsEqual(spell) || druid.Rake.IsEqual(spell) {
					if result.Outcome.Matches(core.OutcomeCrit) {
						if sim.Proc(procChance, "Primal Fury") {
							druid.AddComboPoints(sim, result.Target, 1, cpMetrics)
						}
					}
				}
			}
		},
	})
}

// Rend and Tear applies on any bleeding target, including bleeds from other raid members (Rend, Deep Wounds, Rupture, etc).
// Assume Bleed Active stands in for other players' bleeds in individual sims; the raid sim UI turns it off.
func (druid *Druid) IsRendAndTearActive(target *core.Unit) bool {
	return druid.AssumeBleedActive || target.IsBleeding()
}

// We're using an aura so that the APL can know if the Druid has furor for powershifting logic
/*
func (druid *Druid) applyFuror() {
	if druid.Talents.Furor == 0 {
		return
	}

	spellID := []int32{0, 17056, 17058, 17059, 17060, 17061}[druid.Talents.Furor]

	druid.FurorAura = druid.RegisterAura(core.Aura{
		Label:    "Furor",
		ActionID: core.ActionID{SpellID: spellID},
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
	})
}
*/

func (druid *Druid) applyFuror() {
	// Unconditionally register the indicators with a Tag for the APL UI

	druid.FurorRank1Aura = druid.RegisterAura(core.Aura{
		Label:    "Furor Rank 1 Indicator",
		ActionID: core.ActionID{SpellID: 17056, Tag: 1},
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Talents.Furor == 1 {
				aura.Activate(sim)
			}
		},
	})

	druid.FurorRank2Aura = druid.RegisterAura(core.Aura{
		Label:    "Furor Rank 2 Indicator",
		ActionID: core.ActionID{SpellID: 17058, Tag: 2},
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Talents.Furor == 2 {
				aura.Activate(sim)
			}
		},
	})

	druid.FurorRank3Aura = druid.RegisterAura(core.Aura{
		Label:    "Furor Rank 3 Indicator",
		ActionID: core.ActionID{SpellID: 17059, Tag: 3},
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Talents.Furor == 3 {
				aura.Activate(sim)
			}
		},
	})

	druid.FurorRank4Aura = druid.RegisterAura(core.Aura{
		Label:    "Furor Rank 4 Indicator",
		ActionID: core.ActionID{SpellID: 17060, Tag: 4},
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Talents.Furor == 4 {
				aura.Activate(sim)
			}
		},
	})

	druid.FurorRank5Aura = druid.RegisterAura(core.Aura{
		Label:    "Furor Rank 5 Indicator",
		ActionID: core.ActionID{SpellID: 17061, Tag: 5},
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Talents.Furor == 5 {
				aura.Activate(sim)
			}
		},
	})

	// Map the base FurorAura reference for any backend powershifting logic
	switch druid.Talents.Furor {
	case 1:
		druid.FurorAura = druid.FurorRank1Aura
	case 2:
		druid.FurorAura = druid.FurorRank2Aura
	case 3:
		druid.FurorAura = druid.FurorRank3Aura
	case 4:
		druid.FurorAura = druid.FurorRank4Aura
	case 5:
		druid.FurorAura = druid.FurorRank5Aura
	default:
		druid.FurorAura = nil
	}
}

func (druid *Druid) applyOmenOfClarity() {
	// Feral 2p needs clearcasting aura
	if !druid.Talents.OmenOfClarity && !druid.HasSetBonus(ItemSetNightsongBattlegear, 2) {
		return
	}
	if druid.Talents.OmenOfClarity {
		core.RecordProcRate(core.ProcRate{PPM: 3.5})
	}

	// T10-2P
	var lasherweave2P *core.Aura
	if druid.HasSetBonus(ItemSetLasherweaveRegalia, 2) {
		lasherweave2P = druid.RegisterAura(core.Aura{
			Label:    "T10-2P proc",
			ActionID: core.ActionID{SpellID: 70718},
			Duration: time.Second * 6,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexArcane] *= 1.15
				druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexNature] *= 1.15
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexArcane] /= 1.15
				druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexNature] /= 1.15
			},
		})
	}

	var affectedSpells []*DruidSpell
	// Input Delay: a spell that is only affordable thanks to a fresh Clearcasting waits for the
	// client to see the proc (one Ping, see core apl_input_delay.go).
	druid.ServerEventChecks = append(druid.ServerEventChecks, func(sim *core.Simulation, spell *core.Spell) (time.Duration, bool) {
		cc := druid.ClearcastingAura
		if cc == nil || !cc.IsActive() {
			return 0, false
		}
		for _, affected := range affectedSpells {
			if affected.Spell != spell {
				continue
			}
			spell.CostMultiplier += 1
			fullCost := spell.ApplyCostModifiers(spell.DefaultCast.Cost)
			spell.CostMultiplier -= 1
			current := druid.CurrentMana()
			if druid.HasEnergyBar() && spell.Cost != nil {
				if _, ok := spell.Cost.(*core.EnergyCost); ok {
					current = druid.CurrentEnergy()
				}
			}
			if _, ok := spell.Cost.(*core.RageCost); ok {
				current = druid.CurrentRage()
			}
			return cc.StartedAt(), fullCost > current
		}
		return 0, false
	})
	druid.ClearcastingAura = druid.RegisterAura(core.Aura{
		Label:    "Clearcasting",
		ActionID: core.ActionID{SpellID: 16870},
		Duration: time.Second * 15,
		OnInit: func(aura *core.Aura, sim *core.Simulation) {
			affectedSpells = core.FilterSlice([]*DruidSpell{
				// Balance
				druid.Hurricane,
				druid.InsectSwarm,
				druid.Moonfire,
				// TODO druid.Starfall, not sure how the proc chance is affected.
				druid.Starfire,
				druid.Typhoon,
				druid.Wrath,

				// Restoration
				druid.HealingTouch,
				druid.Regrowth,
				druid.Rejuvenation,
				druid.Nourish,
				druid.Swiftmend,
				druid.Lifebloom,
				druid.WildGrowth,

				// Feral
				druid.DemoralizingRoar,
				druid.FerociousBite,
				druid.Lacerate,
				druid.MangleBear,
				druid.MangleCat,
				druid.Maul,
				druid.Rake,
				druid.Rip,
				druid.Shred,
				druid.SwipeBear,
				druid.SwipeCat,
			}, func(spell *DruidSpell) bool { return spell != nil })
		},
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			for _, spell := range affectedSpells {
				spell.CostMultiplier -= 1
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			for _, spell := range affectedSpells {
				spell.CostMultiplier += 1
			}
		},
		OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
			if aura.RemainingDuration(sim) == aura.Duration {
				// OnCastComplete is called after OnSpellHitDealt / etc, so don't deactivate
				// if it was just activated.
				return
			}
			// A proc that lands mid-cast is used by the cast in progress, which then costs no mana (Warmane
			// decides a hardcast's cost when it completes, see core recalcManaCostAtCompletion).

			for _, as := range affectedSpells {
				if as.IsEqual(spell) {
					aura.Deactivate(sim)
					break
				}
			}
		},
	})

	if !druid.Talents.OmenOfClarity {
		return
	}

	clearcastingThreat := druid.newSelfBuffThreat(core.ActionID{SpellID: 16870}, 10) // Warmane

	druid.ProcOoc = func(sim *core.Simulation) {
		druid.ClearcastingAura.Activate(sim)
		clearcastingThreat(sim)
		if lasherweave2P != nil {
			lasherweave2P.Activate(sim)
		}
	}

	// Glyph of Omen of Clarity removed (match 3.3.5a)
	// hasOocGlyph := druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfOmenOfClarity)

	druid.RegisterAura(core.Aura{
		Label:    "Omen of Clarity",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			isPS := false
			if druid.InFlightPredatoryStrikes > 0 && druid.Wrath != nil && druid.Wrath.IsEqual(spell) {
				isPS = true
				druid.InFlightPredatoryStrikes--
			}

			// Warmane combat logs: white swings and spells proc OoC on miss/dodge/parry/block
			// at the same rate as hits (only Immune never procs, which the sim doesn't model), so
			// avoided attacks are not filtered out here.

			// https://github.com/JamminL/wotlk-classic-bugs/issues/66#issuecomment-1182017571
			if druid.HurricaneTickSpell.IsEqual(spell) {
				//curCastTickSpeed := spell.CurDot().TickPeriod().Seconds() / 10
				curCastTickSpeed := druid.Hurricane.AOEDot().TickPeriod().Seconds() / 10 // fixed OOC fishing for Hurricane ticks for procs and not hits
				hurricaneCoeff := 1.0 - (7.0 / 9.0)
				spellCoeff := hurricaneCoeff * curCastTickSpeed
				chanceToProc := ((1.5 / 60) * 3.5) * spellCoeff
				if sim.RandomFloat("Clearcasting") < chanceToProc {
					druid.ProcOoc(sim)
				}
			} else if druid.AutoAttacks.PPMProc(sim, 3.5, core.ProcMaskMeleeWhiteHit, "Omen of Clarity", spell) { // Melee
				druid.ProcOoc(sim)
			} else if druid.Maul.IsEqual(spell) {
				// Warmane combat logs: Maul procs OoC like an instant spell (3.5/60 * 1.5s = 8.75%), not
				// like the white swing it replaces, rolled once per target hit and on any outcome
				// (dummy test 409/4879 = 8.4%). No other feral special attack procs it.
				if sim.RandomFloat("Omen of Clarity") < (1.5/60)*3.5 {
					druid.ProcOoc(sim)
				}
			} else if spell.Flags.Matches(SpellFlagOmenTrigger) { // Spells
				// Heavily based on comment here
				// https://github.com/JamminL/wotlk-classic-bugs/issues/66#issuecomment-1182017571
				// Instants are treated as 1.5

				// need to test on Warmane if uses current cast time or default cast time
				// Uses current cast time rather than default cast time (PPM is constant with haste)
				castTime := spell.CurCast.CastTime.Seconds()
				if castTime == 0 {
					castTime = 1.5
				}

				chanceToProc := (castTime / 60) * 3.5
				// removed to fit Warmane, warmane uses 3.5/60*CastTime for all spells and 1.5 for instants
				// spells consumed by Predator's Swiftness use 3.5/60*10
				// presumably spells consumbed by Nature's Swiftness use 3.5/60*180
				/*
					if druid.Typhoon.IsEqual(spell) { // Add Typhoon
						chanceToProc *= 0.25
					} else if druid.Moonfire.IsEqual(spell) { // Add Moonfire
						chanceToProc *= 0.076
				*/
				/* } else */
				if isPS {
					chanceToProc = (10.0 / 60.0) * 3.5
				}
				if druid.GiftOfTheWild.IsEqual(spell) { // Add Gift of the Wild
					// the above comment says it's 0.0875 * (1-0.924) which apparently is out-dated,
					// there is no longer an instant suppression factor
					// Assume druid.GiftOfTheWildTargets targets are hit (defaults to
					// 30 = 25man + pets, but user-configurable via "GotW Raid Targets").
					chanceToProc = 1 - math.Pow(1-chanceToProc, float64(druid.GiftOfTheWildTargets))

				} /* else {
					chanceToProc *= 0.666
				}
				*/
				if sim.RandomFloat("Clearcasting") < chanceToProc {
					druid.ProcOoc(sim)
				}
			}
		},
		// A direct heal lands through OnHealDealt, not OnSpellHitDealt; hots proc it from their landHot hit.
		OnHealDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if !spell.Flags.Matches(SpellFlagOmenTrigger) {
				return
			}
			castTime := spell.CurCast.CastTime.Seconds()
			if castTime == 0 {
				castTime = 1.5
			}
			if sim.RandomFloat("Clearcasting") < (castTime/60)*3.5 {
				druid.ProcOoc(sim)
			}
		},
		// Removed Faefire Fire procing Omen of Clarity glyph to match 3.3.5a
		/*
			OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
				if druid.FaerieFire.IsEqual(spell) && druid.InForm(Cat|Bear) && hasOocGlyph {
					druid.ProcOoc(sim)
				}
			}, */
	})
}

func (druid *Druid) applyEclipse() {
	druid.SolarICD = core.Cooldown{Timer: druid.NewTimer(), Duration: 0}
	druid.LunarICD = core.Cooldown{Timer: druid.NewTimer(), Duration: 0}
	if druid.Talents.Eclipse == 0 {
		return
	}

	// Delay between eclipses
	eclipseDuration := time.Millisecond * 15000
	interEclipseDelay := eclipseDuration - time.Millisecond*500 // not necessary currently

	// Solar
	solarProcChance := (1.0 / 3.0) * float64(druid.Talents.Eclipse)
	solarProcBonus := 0.4 + core.TernaryFloat64(druid.HasSetBonus(ItemSetNightsongGarb, 2), 0.07, 0)
	druid.SolarICD.Duration = time.Millisecond * 30000
	core.RecordProcRate(core.ProcRate{Chance: (1.0 / 3.0) * float64(druid.Talents.Eclipse), ICD: druid.SolarICD.Duration, Label: "for Solar Eclipse"})
	druid.SolarEclipseProcAura = druid.RegisterAura(core.Aura{
		Icd:      &druid.SolarICD,
		Label:    "Solar Eclipse proc",
		Duration: eclipseDuration,
		ActionID: core.ActionID{SpellID: 48517},
		// Additive with Moonfury (same spell mod type), so it goes on the additive multiplier
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			druid.Wrath.DamageMultiplierAdditive += solarProcBonus
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			druid.Wrath.DamageMultiplierAdditive -= solarProcBonus
		},
	})

	druid.RegisterAura(core.Aura{
		Label:    "Eclipse (Solar)",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if !result.Outcome.Matches(core.OutcomeCrit) {
				return
			}
			if !druid.Starfire.IsEqual(spell) {
				return
			}
			if !druid.SolarICD.Timer.IsReady(sim) {
				return
			}
			// Fixed the mutual Eclipse exclusivity check to look at aura states rather than a static timers
			//if druid.LunarICD.Timer.TimeToReady(sim) > interEclipseDelay {
			if druid.LunarEclipseProcAura.IsActive() {
				return
			}
			lunarTimeToReady := druid.LunarICD.Timer.TimeToReady(sim)
			if lunarTimeToReady <= eclipseDuration && lunarTimeToReady > interEclipseDelay {
				return
			}
			if sim.RandomFloat("Eclipse (Solar)") < solarProcChance {
				druid.SolarICD.Use(sim)
				druid.SolarEclipseProcAura.Activate(sim)
			}
		},
	})

	// Lunar
	lunarProcChance := 0.2 * float64(druid.Talents.Eclipse)
	lunarBonusCrit := (40 + core.TernaryFloat64(druid.HasSetBonus(ItemSetNightsongGarb, 2), 7, 0)) * core.CritRatingPerCritChance
	druid.LunarICD.Duration = time.Millisecond * 30000
	core.RecordProcRate(core.ProcRate{Chance: lunarProcChance, ICD: druid.LunarICD.Duration, Label: "for Lunar Eclipse"})
	druid.LunarEclipseProcAura = druid.RegisterAura(core.Aura{
		Icd:      &druid.LunarICD,
		Label:    "Lunar Eclipse proc",
		Duration: eclipseDuration,
		ActionID: core.ActionID{SpellID: 48518},
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			druid.Starfire.BonusCritRating += lunarBonusCrit
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			druid.Starfire.BonusCritRating -= lunarBonusCrit
		},
	})
	druid.RegisterAura(core.Aura{
		Label:    "Eclipse (Lunar)",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if !result.Outcome.Matches(core.OutcomeCrit) {
				return
			}
			if !druid.Wrath.IsEqual(spell) {
				return
			}
			if !druid.LunarICD.Timer.IsReady(sim) {
				return
			}
			// Fixed the mutual Eclipse exclusivity check to look at aura states rather than a static timers
			//if druid.SolarICD.Timer.TimeToReady(sim) > interEclipseDelay {
			if druid.SolarEclipseProcAura.IsActive() {
				return
			}
			solarTimeToReady := druid.SolarICD.Timer.TimeToReady(sim)
			if solarTimeToReady <= eclipseDuration && solarTimeToReady > interEclipseDelay {
				return
			}
			if sim.RandomFloat("Eclipse (Lunar)") < lunarProcChance {
				druid.LunarICD.Use(sim)
				druid.LunarEclipseProcAura.Activate(sim)
			}
		},
	})
}

func (druid *Druid) applyOwlkinFrenzy() {
	if druid.Talents.OwlkinFrenzy == 0 {
		return
	}

	druid.OwlkinFrenzyAura = druid.RegisterAura(core.Aura{
		Label:    "Owlkin Frenzy proc",
		ActionID: core.ActionID{SpellID: 48393},
		Duration: time.Second * 10,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			druid.PseudoStats.DamageDealtMultiplier *= 1.1
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			druid.PseudoStats.DamageDealtMultiplier /= 1.1
		},
	})
}

func (druid *Druid) applyImprovedLotp() {
	if druid.Talents.ImprovedLeaderOfThePack == 0 {
		return
	}

	actionID := core.ActionID{SpellID: 34300}
	manaMetrics := druid.NewManaMetrics(actionID)
	healthMetrics := druid.NewHealthMetrics(actionID)
	manaRestore := float64(druid.Talents.ImprovedLeaderOfThePack) * 0.04
	healthRestore := 0.5 * manaRestore

	icd := core.Cooldown{
		Timer:    druid.NewTimer(),
		Duration: time.Second * 6,
	}

	druid.RegisterAura(core.Aura{
		Icd:      &icd,
		Label:    "Improved Leader of the Pack",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if !result.Landed() {
				return
			}
			if !spell.ProcMask.Matches(core.ProcMaskMeleeOrRanged) || !result.Outcome.Matches(core.OutcomeCrit) {
				return
			}
			if !icd.IsReady(sim) {
				return
			}
			icd.Use(sim)
			druid.AddMana(sim, druid.MaxMana()*manaRestore, manaMetrics)
			druid.GainHealth(sim, druid.MaxHealth()*healthRestore, healthMetrics)
		},
	})
}

func (druid *Druid) applyPredatoryInstincts() {
	if druid.Talents.PredatoryInstincts == 0 {
		return
	}

	onGainMod := druid.MeleeCritMultiplier(Cat)
	onExpireMod := druid.MeleeCritMultiplier(Humanoid)

	druid.PredatoryInstinctsAura = druid.RegisterAura(core.Aura{
		Label:    "Predatory Instincts",
		ActionID: core.ActionID{SpellID: 33867},
		Duration: core.NeverExpires,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			druid.Lacerate.CritMultiplier = onGainMod
			druid.Rip.CritMultiplier = onGainMod
			druid.Rake.CritMultiplier = onGainMod
			// Maul can't be cast in Cat Form, but a crit still waiting on the hostile batch lands with this
			// (core/hostile_batch.go applies the crit bonus at landing).
			druid.Maul.CritMultiplier = onGainMod
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			druid.Lacerate.CritMultiplier = onExpireMod
			druid.Rip.CritMultiplier = onExpireMod
			druid.Rake.CritMultiplier = onExpireMod
			druid.Maul.CritMultiplier = onExpireMod
		},
	})
}

func (druid *Druid) applyNaturalReaction() {
	if druid.Talents.NaturalReaction == 0 {
		return
	}

	actionID := core.ActionID{SpellID: 59072}
	rageMetrics := druid.NewRageMetrics(actionID)
	rageAdded := float64(druid.Talents.NaturalReaction)

	core.MakeProcTriggerAura(&druid.Unit, core.ProcTrigger{
		Name:     "Natural Reaction Trigger",
		Callback: core.CallbackOnSpellHitTaken,
		ProcMask: core.ProcMaskMelee,
		Handler: func(sim *core.Simulation, _ *core.Spell, result *core.SpellResult) {
			if druid.InForm(Bear) && result.Outcome.Matches(core.OutcomeDodge) {
				druid.AddRage(sim, rageAdded, rageMetrics)
			}
		},
	})
}

func (druid *Druid) applyInfectedWounds() {
	if druid.Talents.InfectedWounds == 0 {
		return
	}

	iwAuras := druid.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
		return core.InfectedWoundsAura(target, druid.Talents.InfectedWounds)
	})
	druid.Env.RegisterPreFinalizeEffect(func() {
		if druid.Shred != nil {
			druid.Shred.RelatedAuras = append(druid.Shred.RelatedAuras, iwAuras)
		}
		if druid.MangleCat != nil {
			druid.MangleCat.RelatedAuras = append(druid.MangleCat.RelatedAuras, iwAuras)
		}
		if druid.MangleBear != nil {
			druid.MangleBear.RelatedAuras = append(druid.MangleBear.RelatedAuras, iwAuras)
		}
		if druid.Maul != nil {
			druid.Maul.RelatedAuras = append(druid.Maul.RelatedAuras, iwAuras)
		}
	})

	druid.RegisterAura(core.Aura{
		Label:    "Infected Wounds Talent",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if result.Landed() && (druid.Shred.IsEqual(spell) || druid.Maul.IsEqual(spell) || druid.MangleCat.IsEqual(spell) || druid.MangleBear.IsEqual(spell)) {
				iwAuras.Get(result.Target).Activate(sim)
			}
		},
	})
}

func (druid *Druid) applyPredatoryStrikes() {
	if druid.Talents.PredatoryStrikes == 0 {
		druid.PredatoryStrikesApplier = func(sim *core.Simulation, numPoints int32) {}
		return
	}

	procChancePerCP := []float64{0, 0.07, 0.13, 0.20}[druid.Talents.PredatoryStrikes]
	core.RecordProcRate(core.ProcRate{Chance: procChancePerCP, Label: "per combo point"})

	druid.PredatoryStrikesProcAura = druid.RegisterAura(core.Aura{
		Label:    "Predatory Strikes Proc",
		ActionID: core.ActionID{SpellID: 69369},
		Duration: time.Second * 8,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Wrath != nil {
				druid.Wrath.CastTimeMultiplier -= 1
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			if druid.Wrath != nil {
				druid.Wrath.CastTimeMultiplier += 1
			}
		},
		OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
			isAffectedSpell := (druid.Wrath != nil && druid.Wrath.IsEqual(spell))

			if isAffectedSpell {
				druid.InFlightPredatoryStrikes++
				aura.Deactivate(sim)
			}
		},
	})

	druid.PredatoryStrikesApplier = func(sim *core.Simulation, numPoints int32) {
		if numPoints > 0 {
			procChance := float64(numPoints) * procChancePerCP
			if sim.RandomFloat("Predatory Strikes") < procChance {
				druid.PredatoryStrikesProcAura.Activate(sim)
			}
		}
	}
}
