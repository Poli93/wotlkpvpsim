package druid

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	"math"
)

type DruidForm uint8

const (
	Humanoid DruidForm = 1 << iota
	Bear
	Cat
	Moonkin
	Tree
	Any = Humanoid | Bear | Cat | Moonkin | Tree
)

// Converts from 0.009327 to 0.0085
const AnimalSpiritRegenSuppression = 0.911337

func (form DruidForm) Matches(other DruidForm) bool {
	return (form & other) != 0
}

func (druid *Druid) GetForm() DruidForm {
	return druid.form
}

func (druid *Druid) InForm(form DruidForm) bool {
	return druid.form.Matches(form)
}

func (druid *Druid) ClearForm(sim *core.Simulation) {
	if druid.InForm(Cat) {
		druid.CatFormAura.Deactivate(sim)
	} else if druid.InForm(Bear) {
		druid.BearFormAura.Deactivate(sim)
	} else if druid.InForm(Moonkin) {
		panic("cant clear moonkin form")
	}
	druid.form = Humanoid
	druid.SetCurrentPowerBar(core.ManaBar)
}

// LeaveFormWithThreat drops cat/bear form the way a player does and adds the threat Warmane
// gives for it (ThreatLog, 2026-11-17), split over the mobs in combat like all shapeshift
// threat: leaving Bear Form is 10 at the bear multiplier (still active when it lands, 20.73),
// leaving Cat Form is 10 at x1 (the cat multiplier is already gone). ClearForm stays silent
// for the pre-pull form set in Reset.
func (druid *Druid) LeaveFormWithThreat(sim *core.Simulation) {
	if druid.InForm(Bear) {
		druid.BearForm.ApplySplitThreat(sim, 10)
		druid.ClearForm(sim)
	} else if druid.InForm(Cat) {
		druid.ClearForm(sim)
		druid.CatForm.ApplySplitThreat(sim, 10)
	}
}

func (druid *Druid) GetCatWeapon() core.Weapon {
	return core.Weapon{
		BaseDamageMin:        43,
		BaseDamageMax:        66,
		SwingSpeed:           1.0,
		NormalizedSwingSpeed: 1.0,
		CritMultiplier:       druid.MeleeCritMultiplier(Cat),
		AttackPowerPerDPS:    core.DefaultAttackPowerPerDPS,
	}
}

func (druid *Druid) GetBearWeapon() core.Weapon {
	return core.Weapon{
		BaseDamageMin:        109,
		BaseDamageMax:        165,
		SwingSpeed:           2.5,
		NormalizedSwingSpeed: 2.5,
		CritMultiplier:       druid.MeleeCritMultiplier(Bear),
		AttackPowerPerDPS:    core.DefaultAttackPowerPerDPS,
	}
}

// Bonus stats for both cat and bear that don't depend on the equipped weapon.
func (druid *Druid) GetFormShiftStats() stats.Stats {
	return stats.Stats{
		stats.AttackPower: float64(druid.Talents.PredatoryStrikes) * 0.5 * float64(druid.Level),
		stats.MeleeCrit:   float64(druid.Talents.SharpenedClaws) * 2 * core.CritRatingPerCritChance,
	}
}

// GetFormWeaponStats is the cat/bear bonus that comes from the currently equipped main hand:
// feral attack power from the weapon's DPS, plus Predatory Strikes on the weapon's (and its
// enchant's) attack power. It is recomputed whenever a form is gained and whenever the weapon
// is swapped while in form, so an item swap changes it like it does in-game.
func (druid *Druid) GetFormWeaponStats() stats.Stats {
	s := stats.Stats{}
	weapon := druid.GetMHWeapon()
	if weapon == nil {
		return s
	}

	predStrikes := (0.2 / 3) * float64(druid.Talents.PredatoryStrikes)

	dps := (weapon.WeaponDamageMax+weapon.WeaponDamageMin)/2.0/weapon.SwingSpeed + druid.PseudoStats.BonusMHDps
	weapAp := weapon.Stats[stats.AttackPower] + weapon.Enchant.Stats[stats.AttackPower]
	fap := math.Floor((dps - 54.8) * 14)

	s[stats.AttackPower] += fap
	s[stats.AttackPower] += (fap + weapAp) * predStrikes

	// 'Dynamic' enchants whose AP depends on the target (just Scourgebane currently).
	if weapon.Enchant.EffectID == 3247 && druid.CurrentTarget.MobType == proto.MobType_MobTypeUndead {
		s[stats.AttackPower] += 140 * predStrikes
	}
	return s
}

// registerFormItemSwap keeps a form's paw weapon and weapon-derived stats in place across an
// item swap. Swapping a weapon in cat/bear form changes the stats the weapon grants, but the
// druid keeps attacking with paws: the core item swap equips the real weapon on the auto
// attack, so put the paws back and refresh the weapon-derived form bonus.
func (druid *Druid) registerFormItemSwap(formAura *core.Aura, pawWeapon core.Weapon, weaponBonus *stats.Stats) {
	druid.RegisterOnItemSwap(func(sim *core.Simulation) {
		// Forms are inactive at the start-of-iteration swap back (auras were reset); the form
		// recomputes its weapon bonus when it is gained again.
		if !formAura.IsActive() || druid.ItemSwap.IsRestoring() {
			return
		}
		druid.AutoAttacks.SetMH(pawWeapon)

		newBonus := druid.GetFormWeaponStats()
		druid.AddStatsDynamic(sim, newBonus.Subtract(*weaponBonus))
		*weaponBonus = newBonus
	})
}

func (druid *Druid) registerCatFormSpell() {
	actionID := core.ActionID{SpellID: 768}

	srm := druid.getSavageRoarMultiplier()

	statBonus := druid.GetFormShiftStats().Add(stats.Stats{
		stats.AttackPower: float64(druid.Level) * 2,
		stats.MeleeCrit:   2 * float64(druid.Talents.MasterShapeshifter) * core.CritRatingPerCritChance,
	})

	agiApDep := druid.NewDynamicStatDependency(stats.Agility, stats.AttackPower, 1)

	var hotwDep *stats.StatDependency
	if druid.Talents.HeartOfTheWild > 0 {
		hotwDep = druid.NewDynamicMultiplyStat(stats.AttackPower, 1.0+0.02*float64(druid.Talents.HeartOfTheWild))
	}

	clawWeapon := druid.GetCatWeapon()

	predBonus := stats.Stats{}

	druid.CatFormAura = druid.RegisterAura(core.Aura{
		Label:      "Cat Form",
		ActionID:   actionID,
		Duration:   core.NeverExpires,
		BuildPhase: core.Ternary(druid.StartingForm.Matches(Cat), core.CharacterBuildPhaseBase, core.CharacterBuildPhaseNone),
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if !druid.Env.MeasuringStats && druid.form != Humanoid {
				druid.ClearForm(sim)
			}
			druid.form = Cat
			druid.SetCurrentPowerBar(core.EnergyBar)

			druid.AutoAttacks.SetMH(clawWeapon)

			druid.PseudoStats.ThreatMultiplier *= 0.71
			druid.PseudoStats.SpiritRegenMultiplier *= AnimalSpiritRegenSuppression
			druid.PseudoStats.BaseDodge += 0.02 * float64(druid.Talents.FeralSwiftness)

			predBonus = druid.GetFormWeaponStats()
			druid.AddStatsDynamic(sim, predBonus)
			druid.AddStatsDynamic(sim, statBonus)
			druid.EnableDynamicStatDep(sim, agiApDep)
			if hotwDep != nil {
				druid.EnableDynamicStatDep(sim, hotwDep)
			}

			if !druid.Env.MeasuringStats {
				if druid.Talents.LeaderOfThePack {
					druid.Env.Raid.ChangeLeaderOfThePackProvider(sim, &druid.Unit, 1)
				}

				druid.AutoAttacks.SetReplaceMHSwing(nil)
				druid.AutoAttacks.EnableAutoSwing(sim)
				druid.manageCooldownsEnabled()
				druid.UpdateManaRegenRates()

				// These buffs stay up, but corresponding changes don't
				if druid.SavageRoarAura.IsActive() {
					druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexPhysical] *= srm
				}

				if druid.PredatoryInstinctsAura != nil {
					druid.PredatoryInstinctsAura.Activate(sim)
				}
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			druid.form = Humanoid

			druid.AutoAttacks.SetMH(druid.WeaponFromMainHand(druid.MeleeCritMultiplier(Humanoid)))

			druid.PseudoStats.ThreatMultiplier /= 0.71
			druid.PseudoStats.SpiritRegenMultiplier /= AnimalSpiritRegenSuppression
			druid.PseudoStats.BaseDodge -= 0.02 * float64(druid.Talents.FeralSwiftness)

			druid.AddStatsDynamic(sim, predBonus.Invert())
			druid.AddStatsDynamic(sim, statBonus.Invert())
			druid.DisableDynamicStatDep(sim, agiApDep)
			if hotwDep != nil {
				druid.DisableDynamicStatDep(sim, hotwDep)
			}

			if !druid.Env.MeasuringStats {
				if druid.Talents.LeaderOfThePack {
					druid.Env.Raid.ChangeLeaderOfThePackProvider(sim, &druid.Unit, -1)
				}

				druid.AutoAttacks.SetReplaceMHSwing(nil)
				druid.AutoAttacks.EnableAutoSwing(sim)
				druid.manageCooldownsEnabled()
				druid.UpdateManaRegenRates()

				druid.TigersFuryAura.Deactivate(sim)

				// These buffs stay up, but corresponding changes don't
				if druid.SavageRoarAura.IsActive() {
					druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexPhysical] /= srm
				}

				if druid.PredatoryInstinctsAura != nil {
					druid.PredatoryInstinctsAura.Deactivate(sim)
				}
			}
		},
	})

	druid.registerFormItemSwap(druid.CatFormAura, clawWeapon, &predBonus)

	energyMetrics := druid.NewEnergyMetrics(actionID)

	druid.CatForm = druid.RegisterSpell(Any, core.SpellConfig{
		ActionID: actionID,
		Flags:    core.SpellFlagNoOnCastComplete | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.35,
			Multiplier: (1 - 0.2*float64(druid.Talents.KingOfTheJungle)) * (1 - 0.1*float64(druid.Talents.NaturalShapeshifter)),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true,
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			maxShiftEnergy := float64(20 * druid.Talents.Furor)

			energyDelta := maxShiftEnergy - druid.CurrentEnergy()

			if energyDelta < 0 {
				druid.SpendEnergy(sim, -energyDelta, energyMetrics)
			}
			// Warmane: entering Cat Form is 60 threat at x1 (before the cat multiplier applies).
			druid.LeaveFormWithThreat(sim)
			spell.ApplySplitThreat(sim, 60)
			druid.CatFormAura.Activate(sim)
			// An /equipset pressed with the shift goes out once the shift lands on the client (sniffed).
			druid.HoldSwapsUntil(sim.CurrentTime + sim.Ping())
		},
	})
}

func (druid *Druid) registerBearFormSpell() {
	actionID := core.ActionID{SpellID: 9634}
	healthMetrics := druid.NewHealthMetrics(actionID)

	statBonus := druid.GetFormShiftStats().Add(stats.Stats{
		stats.AttackPower: 3 * float64(druid.Level),
	})

	stamDep := druid.NewDynamicMultiplyStat(stats.Stamina, 1.25)

	var potpDep *stats.StatDependency
	if druid.Talents.ProtectorOfThePack > 0 {
		potpDep = druid.NewDynamicMultiplyStat(stats.AttackPower, 1.0+0.02*float64(druid.Talents.ProtectorOfThePack))
	}

	var hotwDep *stats.StatDependency
	if druid.Talents.HeartOfTheWild > 0 {
		hotwDep = druid.NewDynamicMultiplyStat(stats.Stamina, 1.0+0.02*float64(druid.Talents.HeartOfTheWild))
	}

	potpdtm := 1 - 0.04*float64(druid.Talents.ProtectorOfThePack)

	clawWeapon := druid.GetBearWeapon()
	predBonus := stats.Stats{}

	druid.BearFormAura = druid.RegisterAura(core.Aura{
		Label:      "Bear Form",
		ActionID:   actionID,
		Duration:   core.NeverExpires,
		BuildPhase: core.Ternary(druid.StartingForm.Matches(Bear), core.CharacterBuildPhaseBase, core.CharacterBuildPhaseNone),
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if !druid.Env.MeasuringStats && druid.form != Humanoid {
				druid.ClearForm(sim)
			}
			druid.form = Bear
			druid.SetCurrentPowerBar(core.RageBar)

			druid.AutoAttacks.SetMH(clawWeapon)

			// changed from 2.1021 to 2.0735 to fit 3.3.5a
			// https://web.archive.org/web/20130902020437/http://www.tankspot.com/showthread.php?47813-WOTLK-Bear-Threat-Values
			druid.PseudoStats.ThreatMultiplier *= 2.0735
			druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexPhysical] *= 1.0 + 0.02*float64(druid.Talents.MasterShapeshifter)
			druid.PseudoStats.DamageTakenMultiplier *= potpdtm
			druid.PseudoStats.SpiritRegenMultiplier *= AnimalSpiritRegenSuppression
			druid.PseudoStats.BaseDodge += 0.02 * float64(druid.Talents.FeralSwiftness+druid.Talents.NaturalReaction)

			predBonus = druid.GetFormWeaponStats()
			druid.AddStatsDynamic(sim, predBonus)
			druid.AddStatsDynamic(sim, statBonus)
			druid.ApplyDynamicEquipScaling(sim, stats.Armor, druid.BearArmorMultiplier())
			if potpDep != nil {
				druid.EnableDynamicStatDep(sim, potpDep)
			}

			// Preserve fraction of max health when shifting
			healthFrac := druid.CurrentHealth() / druid.MaxHealth()
			druid.EnableDynamicStatDep(sim, stamDep)
			if hotwDep != nil {
				druid.EnableDynamicStatDep(sim, hotwDep)
			}
			druid.GainHealth(sim, healthFrac*druid.MaxHealth()-druid.CurrentHealth(), healthMetrics)

			if !druid.Env.MeasuringStats {
				if druid.Talents.LeaderOfThePack {
					druid.Env.Raid.ChangeLeaderOfThePackProvider(sim, &druid.Unit, 1)
				}

				druid.AutoAttacks.SetReplaceMHSwing(druid.ReplaceBearMHFunc)
				druid.AutoAttacks.EnableAutoSwing(sim)

				druid.manageCooldownsEnabled()
				druid.UpdateManaRegenRates()
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			druid.form = Humanoid
			druid.AutoAttacks.SetMH(druid.WeaponFromMainHand(druid.MeleeCritMultiplier(Humanoid)))

			// changed from 2.1021 to 2.0735 to fit 3.3.5a
			// https://web.archive.org/web/20130902020437/http://www.tankspot.com/showthread.php?47813-WOTLK-Bear-Threat-Values
			druid.PseudoStats.ThreatMultiplier /= 2.0735
			druid.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexPhysical] /= 1.0 + 0.02*float64(druid.Talents.MasterShapeshifter)
			druid.PseudoStats.DamageTakenMultiplier /= potpdtm
			druid.PseudoStats.SpiritRegenMultiplier /= AnimalSpiritRegenSuppression
			druid.PseudoStats.BaseDodge -= 0.02 * float64(druid.Talents.FeralSwiftness+druid.Talents.NaturalReaction)

			druid.AddStatsDynamic(sim, predBonus.Invert())
			druid.AddStatsDynamic(sim, statBonus.Invert())
			druid.RemoveDynamicEquipScaling(sim, stats.Armor, druid.BearArmorMultiplier())
			if potpDep != nil {
				druid.DisableDynamicStatDep(sim, potpDep)
			}

			healthFrac := druid.CurrentHealth() / druid.MaxHealth()
			druid.DisableDynamicStatDep(sim, stamDep)
			if hotwDep != nil {
				druid.DisableDynamicStatDep(sim, hotwDep)
			}
			druid.RemoveHealth(sim, druid.CurrentHealth()-healthFrac*druid.MaxHealth())

			if !druid.Env.MeasuringStats {
				if druid.Talents.LeaderOfThePack {
					druid.Env.Raid.ChangeLeaderOfThePackProvider(sim, &druid.Unit, -1)
				}

				druid.AutoAttacks.SetReplaceMHSwing(nil)
				druid.AutoAttacks.EnableAutoSwing(sim)

				druid.manageCooldownsEnabled()
				druid.UpdateManaRegenRates()
				druid.EnrageAura.Deactivate(sim)
				druid.MaulQueueAura.Deactivate(sim)
			}
		},
	})

	druid.registerFormItemSwap(druid.BearFormAura, clawWeapon, &predBonus)

	rageMetrics := druid.NewRageMetrics(actionID)
	// Furor's shapeshift rage gives no threat on Warmane.
	rageMetrics.NoThreat = true

	furorProcChance := []float64{0, 0.2, 0.4, 0.6, 0.8, 1}[druid.Talents.Furor]
	core.RecordProcRate(core.ProcRate{Chance: furorProcChance})

	druid.BearForm = druid.RegisterSpell(Any, core.SpellConfig{
		ActionID: actionID,
		Flags:    core.SpellFlagNoOnCastComplete | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.35,
			Multiplier: (1 - 0.2*float64(druid.Talents.KingOfTheJungle)) * (1 - 0.1*float64(druid.Talents.NaturalShapeshifter)),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true,
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			rageDelta := 0 - druid.CurrentRage()
			if sim.Proc(furorProcChance, "Furor") {
				rageDelta += 10
			}
			if rageDelta > 0 {
				druid.AddRage(sim, rageDelta, rageMetrics)
			} else if rageDelta < 0 {
				druid.SpendRage(sim, -rageDelta, rageMetrics)
			}
			// Warmane: entering Bear Form is 121 threat at x1 (before the bear multiplier applies).
			druid.LeaveFormWithThreat(sim)
			spell.ApplySplitThreat(sim, 121)
			druid.BearFormAura.Activate(sim)
			// An /equipset pressed with the shift goes out once the shift lands on the client (sniffed).
			druid.HoldSwapsUntil(sim.CurrentTime + sim.Ping())
		},
	})
}

func (druid *Druid) manageCooldownsEnabled() {
	// Disable cooldowns not usable in form and/or delay others
	if druid.StartingForm.Matches(Cat | Bear) {
		for _, mcd := range druid.disabledMCDs {
			mcd.Enable()
		}
		druid.disabledMCDs = nil

		if druid.InForm(Humanoid) {
			// Disable cooldown that incurs a gcd, so we dont get stuck out of form when we dont need to (Greater Drums)
			for _, mcd := range druid.GetMajorCooldowns() {
				if mcd.Spell.DefaultCast.GCD > 0 {
					mcd.Disable()
					druid.disabledMCDs = append(druid.disabledMCDs, mcd)
				}
			}
		}
	}
}

func (druid *Druid) applyMoonkinForm() {
	if !druid.InForm(Moonkin) || !druid.Talents.MoonkinForm {
		return
	}

	druid.MultiplyStat(stats.Intellect, 1+(0.02*float64(druid.Talents.Furor)))
	druid.PseudoStats.DamageDealtMultiplier *= 1 + (float64(druid.Talents.MasterShapeshifter) * 0.02)
	if druid.Talents.ImprovedMoonkinForm > 0 {
		druid.AddStatDependency(stats.Spirit, stats.SpellPower, 0.1*float64(druid.Talents.ImprovedMoonkinForm))
	}

	manaMetrics := druid.NewManaMetrics(core.ActionID{SpellID: 24858})
	druid.RegisterAura(core.Aura{
		Label:    "Moonkin Form",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if result.DidCrit() {
				if druid.Moonfire.IsEqual(spell) || druid.Starfire.IsEqual(spell) || druid.Wrath.IsEqual(spell) {
					druid.AddMana(sim, 0.02*druid.MaxMana(), manaMetrics)
				}
			}
		},
	})
}
