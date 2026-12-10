package warlock

import (
	"math"
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func (warlock *Warlock) ApplyTalents() {
	// Demonic Embrace
	if warlock.Talents.DemonicEmbrace > 0 {
		warlock.MultiplyStat(stats.Stamina, 1.01+(float64(warlock.Talents.DemonicEmbrace)*0.03))
	}

	// Molten Skin
	warlock.PseudoStats.DamageTakenMultiplier *= 1. - 0.02*float64(warlock.Talents.MoltenSkin)

	// Malediction
	maledictionMultiplier := 1. + 0.01*float64(warlock.Talents.Malediction)
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexShadow] *= maledictionMultiplier
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexFire] *= maledictionMultiplier
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexArcane] *= maledictionMultiplier
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexNature] *= maledictionMultiplier
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexHoly] *= maledictionMultiplier

	warlock.setupDemonicPact()

	// Suppression (Add 1% hit per point)
	warlock.AddStat(stats.SpellHit, float64(warlock.Talents.Suppression)*core.SpellHitRatingPerHitChance)

	// Backlash (Add 1% crit per point)
	warlock.AddStat(stats.SpellCrit, float64(warlock.Talents.Backlash)*core.CritRatingPerCritChance)

	warlock.applyDeathsEmbrace()
	warlock.applyFelSynergy()

	// Fel Vitality
	if warlock.Talents.FelVitality > 0 {
		bonus := 1.0 + 0.01*float64(warlock.Talents.FelVitality)
		warlock.MultiplyStat(stats.Mana, bonus)
		warlock.MultiplyStat(stats.Health, bonus)
	}

	// Demonic Tactics, applies even without pet out
	if warlock.Talents.DemonicTactics > 0 {
		warlock.AddStats(stats.Stats{
			stats.MeleeCrit: float64(warlock.Talents.DemonicTactics) * 2 * core.CritRatingPerCritChance,
			stats.SpellCrit: float64(warlock.Talents.DemonicTactics) * 2 * core.CritRatingPerCritChance,
		})
	}

	warlock.setupNightfall()
	warlock.setupShadowEmbrace()
	warlock.setupEradication()
	warlock.setupMoltenCore()
	warlock.setupDecimation()
	warlock.setupPyroclasm()
	warlock.setupBackdraft()
	warlock.setupImprovedSoulLeech()
	warlock.setupEmpoweredImp()
	warlock.setupGlyphOfLifeTapAura()
}

func (warlock *Warlock) applyDeathsEmbrace() {
	if warlock.Talents.DeathsEmbrace <= 0 {
		return
	}

	actionID := core.ActionID{SpellID: 47200}

	multiplier := 1.0 + 0.04*float64(warlock.Talents.DeathsEmbrace)
	warlock.RegisterResetEffect(func(sim *core.Simulation) {
		sim.RegisterExecutePhaseCallback(func(sim *core.Simulation, isExecute int32) {
			if isExecute == 35 {
				//warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexShadow] *= multiplier
				warlock.DeathsEmbraceAura.Activate(sim)
			}
		})
	})

	warlock.DeathsEmbraceAura = warlock.RegisterAura(core.Aura{
		Label:    "Death's Embrace",
		ActionID: actionID,
		Duration: core.NeverExpires,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			// cleanup needed
			//for _, spell := range warlock.Spellbook {
			//if spell.Flags.Matches(SpellFlagBuilder|SpellFlagFinisher) && spell.DamageMultiplier > 0 {
			//spell.DamageMultiplier *= multiplier
			warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexShadow] *= multiplier
			//}
			//}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			//for _, spell := range warlock.Spellbook {
			//if spell.Flags.Matches(SpellFlagBuilder|SpellFlagFinisher) && spell.DamageMultiplier > 0 {
			//spell.DamageMultiplier /= multiplier
			warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexShadow] /= multiplier
			//}
			//}
		},
	})

}

func (warlock *Warlock) applyWeaponImbue() {
	if warlock.Options.WeaponImbue == proto.Warlock_Options_GrandFirestone {
		warlock.AddStat(stats.SpellCrit, 49*(1+1.5*float64(warlock.Talents.MasterConjuror)))
	}
	if warlock.Options.WeaponImbue == proto.Warlock_Options_GrandSpellstone {
		warlock.AddStat(stats.SpellHaste, 60*(1+1.5*float64(warlock.Talents.MasterConjuror)))
	}
}

func (warlock *Warlock) setupGlyphOfLifeTapAura() {
	if !warlock.HasMajorGlyph(proto.WarlockMajorGlyph_GlyphOfLifeTap) {
		return
	}

	statDep := warlock.NewDynamicStatDependency(stats.Spirit, stats.SpellPower, 0.2)
	warlock.GlyphOfLifeTapAura = warlock.RegisterAura(core.Aura{
		Label:    "Glyph Of LifeTap Aura",
		ActionID: core.ActionID{SpellID: 63321},
		Duration: time.Second * 40,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			warlock.EnableDynamicStatDep(sim, statDep)
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			warlock.DisableDynamicStatDep(sim, statDep)
		},
	})
}

func (warlock *Warlock) setupEmpoweredImp() {
	if warlock.Talents.EmpoweredImp <= 0 || warlock.Options.Summon != proto.Warlock_Options_Imp {
		return
	}

	warlock.Pet.PseudoStats.DamageDealtMultiplier *= 1.0 + 0.1*float64(warlock.Talents.EmpoweredImp)

	var affectedSpells []*core.Spell
	warlock.EmpoweredImpAura = warlock.RegisterAura(core.Aura{
		Label:    "Empowered Imp Proc Aura",
		ActionID: core.ActionID{SpellID: 47283},
		Duration: time.Second * 8,
		OnInit: func(aura *core.Aura, sim *core.Simulation) {
			affectedSpells = core.FilterSlice([]*core.Spell{
				warlock.Immolate,
				warlock.ShadowBolt,
				warlock.Incinerate,
				warlock.Shadowburn,
				warlock.SoulFire,
				warlock.ChaosBolt,
				warlock.SearingPain,
				// missing: shadowfury, shadowflame, seed explosion (not dot)
				//          rain of fire (consumes proc on cast start, but doesn't increase crit, ticks
				//          also consume the proc but do seem to benefit from the increaesed crit)
			}, func(spell *core.Spell) bool { return spell != nil })
		},
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			for _, spell := range affectedSpells {
				spell.BonusCritRating += 100 * core.CritRatingPerCritChance
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			for _, spell := range affectedSpells {
				spell.BonusCritRating -= 100 * core.CritRatingPerCritChance
			}
		},
		OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
			if slices.Contains(affectedSpells, spell) {
				aura.Deactivate(sim)
			}
		},
	})

	warlock.Pet.RegisterAura(core.Aura{
		Label:    "Empowered Imp Hidden Aura",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if result.DidCrit() {
				warlock.EmpoweredImpAura.Activate(sim)
			}
		},
	})
}

func (warlock *Warlock) setupDecimation() {
	if warlock.Talents.Decimation <= 0 {
		return
	}

	decimationMod := 0.2 * float64(warlock.Talents.Decimation)
	warlock.DecimationAura = warlock.RegisterAura(core.Aura{
		Label:    "Decimation Proc Aura",
		ActionID: core.ActionID{SpellID: 63167},
		Duration: time.Second * 10,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			warlock.SoulFire.CastTimeMultiplier -= decimationMod
			warlock.SoulFire.DefaultCast.GCD = time.Duration(float64(warlock.SoulFire.DefaultCast.GCD) * (1 - decimationMod))
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			warlock.SoulFire.CastTimeMultiplier += decimationMod
			warlock.SoulFire.DefaultCast.GCD = time.Duration(float64(warlock.SoulFire.DefaultCast.GCD) / (1 - decimationMod))
		},
	})

	decimation := warlock.RegisterAura(core.Aura{
		Label:    "Decimation Talent Hidden Aura",
		Duration: core.NeverExpires,
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if result.Landed() && (spell == warlock.ShadowBolt || spell == warlock.Incinerate || spell == warlock.SoulFire) {
				warlock.DecimationAura.Activate(sim)
			}
		},
	})

	warlock.RegisterResetEffect(func(sim *core.Simulation) {
		sim.RegisterExecutePhaseCallback(func(sim *core.Simulation, isExecute int32) {
			if isExecute == 35 {
				decimation.Activate(sim)
			}
		})
	})
}

func (warlock *Warlock) setupPyroclasm() {
	if warlock.Talents.Pyroclasm <= 0 {
		return
	}

	pyroclasmDamageBonus := 1 + 0.02*float64(warlock.Talents.Pyroclasm)

	warlock.PyroclasmAura = warlock.RegisterAura(core.Aura{
		Label:    "Pyroclasm",
		ActionID: core.ActionID{SpellID: 63244},
		Duration: time.Second * 10,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexShadow] *= pyroclasmDamageBonus
			aura.Unit.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexFire] *= pyroclasmDamageBonus
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexShadow] /= pyroclasmDamageBonus
			aura.Unit.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexFire] /= pyroclasmDamageBonus
		},
	})

	warlock.RegisterAura(core.Aura{
		Label:    "Pyroclasm Talent Hidden Aura",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if (spell == warlock.Conflagrate || spell == warlock.SearingPain) && result.DidCrit() {
				warlock.PyroclasmAura.Activate(sim)
			}
		},
	})
}

func (warlock *Warlock) setupEradication() {
	if warlock.Talents.Eradication <= 0 {
		return
	}

	castSpeedMultiplier := []float64{1, 1.06, 1.12, 1.20}[warlock.Talents.Eradication]
	core.RecordProcRate(core.ProcRate{Chance: 0.06})
	warlock.EradicationAura = warlock.RegisterAura(core.Aura{
		Label:    "Eradication",
		ActionID: core.ActionID{SpellID: 64371},
		Duration: time.Second * 10,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.MultiplyCastSpeed(castSpeedMultiplier)
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.MultiplyCastSpeed(1 / castSpeedMultiplier)
		},
	})

	warlock.RegisterAura(core.Aura{
		Label:    "Eradication Talent Hidden Aura",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnPeriodicDamageDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell == warlock.Corruption {
				if sim.Proc(0.06, "Eradication") {
					warlock.EradicationAura.Activate(sim)
				}
			}
		},
	})
}

func (warlock *Warlock) ShadowEmbraceDebuffAura(target *core.Unit) *core.Aura {
	shadowEmbraceBonus := 0.01 * float64(warlock.Talents.ShadowEmbrace)

	return target.GetOrRegisterAura(core.Aura{
		Label:     "Shadow Embrace-" + warlock.Label,
		ActionID:  core.ActionID{SpellID: 32391},
		Duration:  time.Second * 12,
		MaxStacks: 3,
		OnStacksChange: func(aura *core.Aura, sim *core.Simulation, oldStacks int32, newStacks int32) {
			warlock.AttackTables[aura.Unit.UnitIndex].HauntSEDamageTakenMultiplier /= 1.0 + shadowEmbraceBonus*float64(oldStacks)
			warlock.AttackTables[aura.Unit.UnitIndex].HauntSEDamageTakenMultiplier *= 1.0 + shadowEmbraceBonus*float64(newStacks)
		},
	})
}

func (warlock *Warlock) setupShadowEmbrace() {
	if warlock.Talents.ShadowEmbrace <= 0 {
		return
	}

	warlock.ShadowEmbraceAuras = warlock.NewEnemyAuraArray(warlock.ShadowEmbraceDebuffAura)

	warlock.RegisterAura(core.Aura{
		Label:    "Shadow Embrace Talent Hidden Aura",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if (spell == warlock.ShadowBolt || spell == warlock.Haunt) && result.Landed() {
				aura := warlock.ShadowEmbraceAuras.Get(result.Target)
				aura.Activate(sim)
				aura.AddStack(sim)
			}
		},
	})
}

func (warlock *Warlock) setupNightfall() {
	if warlock.Talents.Nightfall <= 0 && !warlock.HasMajorGlyph(proto.WarlockMajorGlyph_GlyphOfCorruption) {
		return
	}

	nightfallProcChance := 0.02*float64(warlock.Talents.Nightfall) +
		0.04*core.TernaryFloat64(warlock.HasMajorGlyph(proto.WarlockMajorGlyph_GlyphOfCorruption), 1, 0)
	core.RecordProcRate(core.ProcRate{Chance: nightfallProcChance})

	warlock.NightfallProcAura = warlock.RegisterAura(core.Aura{
		Label:    "Nightfall Shadow Trance",
		ActionID: core.ActionID{SpellID: 17941},
		Duration: time.Second * 10,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			warlock.ShadowBolt.CastTimeMultiplier -= 1
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			warlock.ShadowBolt.CastTimeMultiplier += 1
		},
		OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
			// Check if the shadowbolt was instant cast and not a normal one
			if spell == warlock.ShadowBolt && spell.CurCast.CastTime == 0 {
				aura.Deactivate(sim)
			}
		},
	})

	warlock.RegisterAura(core.Aura{
		Label:    "Nightfall Hidden Aura",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnPeriodicDamageDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell == warlock.Corruption || spell == warlock.DrainLife {
				if sim.Proc(nightfallProcChance, "Nightfall") {
					warlock.NightfallProcAura.Activate(sim)
				}
			}
		},
	})
}

func (warlock *Warlock) setupMoltenCore() {
	if warlock.Talents.MoltenCore <= 0 {
		return
	}

	castReduction := 0.1 * float64(warlock.Talents.MoltenCore)
	core.RecordProcRate(core.ProcRate{Chance: 0.04 * float64(warlock.Talents.MoltenCore)})
	moltenCoreDamageBonus := 1 + 0.06*float64(warlock.Talents.MoltenCore)
	moltenCoreCritBonus := 5 * float64(warlock.Talents.MoltenCore) * core.CritRatingPerCritChance

	warlock.MoltenCoreAura = warlock.RegisterAura(core.Aura{
		Label:     "Molten Core Proc Aura",
		ActionID:  core.ActionID{SpellID: 71165},
		Duration:  time.Second * 15,
		MaxStacks: 3,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			warlock.Incinerate.DamageMultiplier *= moltenCoreDamageBonus
			warlock.Incinerate.CastTimeMultiplier -= castReduction
			warlock.Incinerate.DefaultCast.GCD = time.Duration(float64(warlock.Incinerate.DefaultCast.GCD) * (1 - castReduction))
			warlock.SoulFire.DamageMultiplier *= moltenCoreDamageBonus
			warlock.SoulFire.BonusCritRating += moltenCoreCritBonus
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			warlock.Incinerate.DamageMultiplier /= moltenCoreDamageBonus
			warlock.Incinerate.CastTimeMultiplier += castReduction
			warlock.Incinerate.DefaultCast.GCD = time.Duration(float64(warlock.Incinerate.DefaultCast.GCD) / (1 - castReduction))
			warlock.SoulFire.DamageMultiplier /= moltenCoreDamageBonus
			warlock.SoulFire.BonusCritRating -= moltenCoreCritBonus
		},
		OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
			if spell == warlock.Incinerate || spell == warlock.SoulFire {
				aura.RemoveStack(sim)
			}
		},
	})

	warlock.RegisterAura(core.Aura{
		Label: "Molten Core Hidden Aura",
		// ActionID: core.ActionID{SpellID: 47247},
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnPeriodicDamageDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell == warlock.Corruption {
				if sim.Proc(0.04*float64(warlock.Talents.MoltenCore), "Molten Core") {
					warlock.MoltenCoreAura.Activate(sim)
					warlock.MoltenCoreAura.SetStacks(sim, 3)
				}
			}
		},
	})
}

func (warlock *Warlock) setupBackdraft() {
	if warlock.Talents.Backdraft <= 0 {
		return
	}

	castTimeModifier := 0.1 * float64(warlock.Talents.Backdraft)
	var affectedSpells []*core.Spell

	warlock.BackdraftAura = warlock.RegisterAura(core.Aura{
		Label:     "Backdraft Proc Aura",
		ActionID:  core.ActionID{SpellID: 54277},
		Duration:  time.Second * 15,
		MaxStacks: 3,
		OnInit: func(aura *core.Aura, sim *core.Simulation) {
			affectedSpells = core.FilterSlice([]*core.Spell{
				warlock.Incinerate,
				warlock.SoulFire,
				warlock.ShadowBolt,
				warlock.ChaosBolt,
				warlock.Immolate,
				warlock.SearingPain,
			}, func(spell *core.Spell) bool { return spell != nil })
		},
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			for _, destroSpell := range affectedSpells {
				destroSpell.CastTimeMultiplier -= castTimeModifier
				destroSpell.DefaultCast.GCD = time.Duration(float64(destroSpell.DefaultCast.GCD) * (1 - castTimeModifier))
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			for _, destroSpell := range affectedSpells {
				destroSpell.CastTimeMultiplier += castTimeModifier
				destroSpell.DefaultCast.GCD = time.Duration(float64(destroSpell.DefaultCast.GCD) / (1 - castTimeModifier))
			}
		},
		OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
			if slices.Contains(affectedSpells, spell) {
				aura.RemoveStack(sim)
			}
		},
	})

	warlock.RegisterAura(core.Aura{
		Label:    "Backdraft Hidden Aura",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell == warlock.Conflagrate && result.Landed() {
				warlock.BackdraftAura.Activate(sim)
				warlock.BackdraftAura.SetStacks(sim, 3)
			}
		},
	})
}

func (warlock *Warlock) everlastingAfflictionRefresh(sim *core.Simulation, target *core.Unit) {
	procChance := 0.2 * float64(warlock.Talents.EverlastingAffliction)

	if warlock.Corruption.Dot(target).IsActive() && sim.Proc(procChance, "EverlastingAffliction") {
		warlock.Corruption.Dot(target).Rollover(sim)
	}
}

func (warlock *Warlock) setupImprovedSoulLeech() {
	if warlock.Talents.ImprovedSoulLeech <= 0 {
		return
	}

	soulLeechProcChance := 0.1 * float64(warlock.Talents.SoulLeech)
	impSoulLeechProcChance := float64(warlock.Talents.ImprovedSoulLeech) / 2.
	core.RecordProcRate(core.ProcRate{Chance: soulLeechProcChance})
	core.RecordProcRate(core.ProcRate{Chance: soulLeechProcChance * impSoulLeechProcChance, Label: "for Replenishment"})
	actionID := core.ActionID{SpellID: 54118}
	impSoulLeechManaMetric := warlock.NewManaMetrics(actionID)
	var impSoulLeechPetManaMetric *core.ResourceMetrics
	if warlock.Pet != nil {
		impSoulLeechPetManaMetric = warlock.Pet.NewManaMetrics(actionID)
	}
	replSrc := warlock.Env.Raid.NewReplenishmentSource(core.ActionID{SpellID: 54118})

	warlock.RegisterAura(core.Aura{
		Label:    "Improved Soul Leech Hidden Aura",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if (spell == warlock.Conflagrate || spell == warlock.ShadowBolt || spell == warlock.ChaosBolt ||
				spell == warlock.SoulFire || spell == warlock.Incinerate) && result.Landed() {
				if !sim.Proc(soulLeechProcChance, "SoulLeech") {
					return
				}

				restorePct := float64(warlock.Talents.ImprovedSoulLeech) / 100
				warlock.AddMana(sim, warlock.MaxMana()*restorePct, impSoulLeechManaMetric)
				pet := warlock.Pet
				if pet != nil {
					pet.AddMana(sim, pet.MaxMana()*restorePct, impSoulLeechPetManaMetric)
				}

				if sim.Proc(impSoulLeechProcChance, "ImprovedSoulLeech") {
					warlock.Env.Raid.ProcReplenishment(sim, replSrc)
				}
			}
		},
	})
}

func (warlock *Warlock) updateDPASP(sim *core.Simulation) {
	if sim.CurrentTime < 0 {
		return
	}

	dpspCurrent := warlock.DemonicPactAura.ExclusiveEffects[0].Priority
	currentTimeJump := sim.CurrentTime.Seconds() - warlock.PreviousTime.Seconds()

	if currentTimeJump > 0 {
		warlock.DPSPAggregate += dpspCurrent * currentTimeJump
		warlock.Metrics.UpdateDpasp(dpspCurrent * currentTimeJump)

		if sim.Log != nil {
			warlock.Log(sim, "[Info] Demonic Pact spell power bonus average [%.0f]",
				warlock.DPSPAggregate/sim.CurrentTime.Seconds())
		}
	}

	warlock.PreviousTime = sim.CurrentTime
}

func (warlock *Warlock) setupDemonicPact() {
	if warlock.Talents.DemonicPact == 0 {
		return
	}

	dpMult := 0.02 * float64(warlock.Talents.DemonicPact)
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexShadow] *= 1. + dpMult
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexFire] *= 1. + dpMult
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexArcane] *= 1. + dpMult
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexNature] *= 1. + dpMult
	warlock.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexHoly] *= 1. + dpMult

	if warlock.Options.Summon == proto.Warlock_Options_NoSummon {
		return
	}

	// https://www.wowhead.com/blue-tracker/topic/us/wrath-classic-warlock-update-1285286
	// reverted to 20 icd (3.3.5a)
	icd := core.Cooldown{
		Timer: warlock.NewTimer(),
		//Duration: 1 * time.Second,
		Duration: 20 * time.Second,
	}

	var demonicPactAuras [25]*core.Aura
	for _, party := range warlock.Party.Raid.Parties {
		for _, player := range party.Players {
			demonicPactAuras[player.GetCharacter().Index] = core.DemonicPactAura(player.GetCharacter())
		}
	}
	warlock.DemonicPactAura = demonicPactAuras[warlock.Index]

	// Expose the 20s proc ICD on the warlock's own Demonic Pact aura so it is
	// trackable in the APL (Aura Remaining ICD / Aura ICD Is Ready). This is the
	// same Cooldown the proc gates on below, so it reflects the real time until
	// the next refresh - useful for timing the Pet Attack action. Attaching an
	// Icd only feeds metadata + those APL values; it does not gate the proc
	// itself (that stays manual, via icd.IsReady/Use below).
	warlock.DemonicPactAura.Icd = &icd

	// forces a Demonic Pact proc
	warlock.procDemonicPact = func(sim *core.Simulation) {
		icd.Use(sim)

		lastBonus := 0.0
		if warlock.DemonicPactAura.IsActive() {
			lastBonus = warlock.DemonicPactAura.ExclusiveEffects[0].Priority
		}
		newSPBonus := math.Round(dpMult * (warlock.GetStat(stats.SpellPower) - lastBonus))

		warlock.updateDPASP(sim)
		for _, dpAura := range demonicPactAuras {
			if dpAura != nil {
				dpAura.ExclusiveEffects[0].SetPriority(sim, newSPBonus)
				dpAura.Activate(sim)
			}
		}
	}

	warlock.Pet.RegisterAura(core.Aura{
		Label:    "Demonic Pact Hidden Aura",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			warlock.PreviousTime = 0
			warlock.DPSPAggregate = 0 // per-iteration average in the debug log
			aura.Activate(sim)
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			warlock.updateDPASP(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if !result.DidCrit() || !icd.IsReady(sim) {
				return
			}

			warlock.procDemonicPact(sim)
		},
	})
}

func (warlock *Warlock) applyFelSynergy() {
	if warlock.Talents.FelSynergy == 0 || warlock.Pet == nil {
		return
	}

	procChance := 0.5 * float64(warlock.Talents.FelSynergy)
	core.RecordProcRate(core.ProcRate{Chance: procChance})

	warlock.felSynergyHeal = warlock.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 54181},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagNoOnCastComplete | core.SpellFlagHelpful,

		DamageMultiplier: 1,
		ThreatMultiplier: 0,
	})

	procTracker := warlock.RegisterAura(core.Aura{
		Label:    "Fel Synergy Proc",
		ActionID: core.ActionID{SpellID: 54181},
		Duration: time.Millisecond,
	})

	core.MakePermanent(warlock.RegisterAura(core.Aura{
		Label: "Fel Synergy Passive",
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if !spell.ProcMask.Matches(core.ProcMaskSpellDamage) || result.Damage <= 0 {
				return
			}

			if procChance == 1.0 || sim.Proc(procChance, "Fel Synergy") {
				baseHealing := result.Damage * 0.15

				procTracker.Activate(sim)

				//warlock.felSynergyHeal.CalcAndDealHealing(sim, &warlock.Pet.Unit, baseHealing, warlock.felSynergyHeal.OutcomeAlwaysHit)
				spell.CalcAndDealHealing(sim, &warlock.Pet.Unit, baseHealing, spell.OutcomeAlwaysHit)
			}
		},
	}))
}
