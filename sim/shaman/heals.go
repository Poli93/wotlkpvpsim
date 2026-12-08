package shaman

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Restoration heals. Where TrinityCore 3.3.5 and AzerothCore differ this follows TrinityCore and says so.

// healingPower is the spell's healing power plus Nature's Blessing: 5% of intellect a point, healing only (aura 175).
func (shaman *Shaman) healingPower(spell *core.Spell, target *core.Unit) float64 {
	return spell.HealingPower(target) + 0.05*float64(shaman.Talents.NaturesBlessing)*shaman.GetStat(stats.Intellect)
}

// healingMultiplier is a heal's caster multiplier: Purification's healing done (aura 136, its own factor) times the
// heal's spell mods (aura 108 SPELLMOD_DAMAGE), which add up as in TrinityCore's ApplySpellMod (AzerothCore
// multiplies them).
func (shaman *Shaman) healingMultiplier(spellMods ...float64) float64 {
	sum := 1.0
	for _, mod := range spellMods {
		sum += mod
	}
	return (1 + 0.02*float64(shaman.Talents.Purification)) * sum
}

// healingThreat is a heal's threat: half the healing, less Healing Grace's 5% a point.
func (shaman *Shaman) healingThreat() float64 {
	return 0.5 * (1 - 0.05*float64(shaman.Talents.HealingGrace))
}

func (shaman *Shaman) registerAncestralHealingSpell() {
	shaman.AncestralAwakening = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 52752},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		// SPELL_ATTR3_IGNORE_CASTER_MODIFIERS: no Purification
		Flags: core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreAttackerModifiers,

		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: shaman.healingThreat(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealHealing(sim, target, shaman.ancestralHealingAmount, spell.OutcomeAlwaysHit)
		},
	})
}

// procAncestralAwakening is spell_sha_ancestral_awakening: a heal crit heals the living raid member lowest in health
// percent for the talent's 10% a point of it (the 40 yd area is the whole raid here; ties keep raid order). A unit
// without a health bar (the raid sim's DPS) counts as full health.
func (shaman *Shaman) procAncestralAwakening(sim *core.Simulation, crit *core.SpellResult) {
	if shaman.Talents.AncestralAwakening == 0 || crit.Damage <= 0 {
		return
	}
	var target *core.Unit
	lowest := 0.0
	for _, unit := range shaman.Env.Raid.AllUnits {
		pct := 1.0
		if unit.HasHealthBar() {
			if unit.CurrentHealth() <= 0 {
				continue
			}
			pct = unit.CurrentHealthPercent()
		}
		if target == nil || pct < lowest {
			target, lowest = unit, pct
		}
	}
	if target == nil {
		return
	}
	shaman.ancestralHealingAmount = float64(int32(crit.Damage * 0.1 * float64(shaman.Talents.AncestralAwakening)))
	shaman.AncestralAwakening.Cast(sim, target)
}

// dealEarthlivingHeal deals a heal Earthliving can proc from, noting whether its target was under 35% before it.
func (shaman *Shaman) dealEarthlivingHeal(sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
	target := result.Target
	shaman.healTargetUnder35 = target.HasHealthBar() && target.CurrentHealth() < target.MaxHealth()*0.35
	spell.DealHealing(sim, result)
}

// impWaterShieldChance is Improved Water Shield's chance on a heal's crit: 33% a point, then
// spell_sha_imp_water_shield's percent of it (60 for Lesser Healing Wave, 30 for Chain Heal, 100 otherwise).
func (shaman *Shaman) impWaterShieldChance(pct float64) float64 {
	return []float64{0, 0.33, 0.66, 1}[shaman.Talents.ImprovedWaterShield] * pct / 100
}

// procImpWaterShield gives an orb's mana without using one, with Water Shield up.
func (shaman *Shaman) procImpWaterShield(sim *core.Simulation, chance float64) {
	if chance == 0 || shaman.SelfBuffs.Shield != proto.ShamanShield_WaterShield {
		return
	}
	if chance >= 1 || sim.RandomFloat("imp water shield") < chance {
		shaman.AddMana(sim, shaman.waterShieldOrbMana, shaman.waterShieldManaMetrics)
	}
}

func (shaman *Shaman) consumeTidalWave(sim *core.Simulation) {
	if shaman.tidalWaveProc != nil && shaman.tidalWaveProc.IsActive() {
		shaman.tidalWaveProc.RemoveStack(sim)
	}
}

func (shaman *Shaman) refreshTidalWaves(sim *core.Simulation) {
	if shaman.tidalWaveProc != nil {
		shaman.tidalWaveProc.Activate(sim)
		shaman.tidalWaveProc.SetStacks(sim, 2)
	}
}

func (shaman *Shaman) registerLesserHealingWaveSpell() {
	impShieldChance := shaman.impWaterShieldChance(60)
	hasGlyph := shaman.HasMajorGlyph(proto.ShamanMajorGlyph_GlyphOfLesserHealingWave)
	// Tidal Waves' SPELLMOD_BONUS_MULTIPLIER: +2% coefficient a point
	spellCoeff := 0.8057 + 0.02*float64(shaman.Talents.TidalWaves)

	// the Totems of the Third Wind add healing power (class script 3736), which the coefficient scales
	relicHealingPower := 0 +
		core.TernaryFloat64(shaman.Ranged().ID == 51501, 459, 0) +
		core.TernaryFloat64(shaman.Ranged().ID == 42599, 404, 0) +
		core.TernaryFloat64(shaman.Ranged().ID == 42598, 320, 0) +
		core.TernaryFloat64(shaman.Ranged().ID == 42597, 267, 0) +
		core.TernaryFloat64(shaman.Ranged().ID == 42596, 236, 0) +
		core.TernaryFloat64(shaman.Ranged().ID == 42595, 204, 0)

	shaman.LesserHealingWave = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 49276},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.15,
			Multiplier: 1 - .01*float64(shaman.Talents.TidalFocus),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Millisecond * 1500,
			},
		},

		BonusCritRating:  float64(shaman.Talents.TidalMastery) * core.CritRatingPerCritChance,
		DamageMultiplier: shaman.healingMultiplier(),
		CritMultiplier:   shaman.DefaultHealingCritMultiplier(),
		ThreatMultiplier: shaman.healingThreat(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(1624, 1852) + spellCoeff*(shaman.healingPower(spell, target)+relicHealingPower)
			if hasGlyph && shaman.EarthShield != nil && shaman.EarthShield.Hot(target).IsActive() {
				baseHealing *= 1.2
			}
			result := spell.CalcHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
			crit := result.DidCrit()
			shaman.dealEarthlivingHeal(sim, spell, result)
			if crit {
				shaman.procImpWaterShield(sim, impShieldChance)
				shaman.procAncestralAwakening(sim, result)
			}
			shaman.consumeTidalWave(sim)
		},
	})
}

func (shaman *Shaman) registerRiptideSpell() {
	if !shaman.Talents.Riptide {
		return
	}
	impShieldChance := shaman.impWaterShieldChance(100)
	// the glyph adds 6 s to the 15 s hot, 2 more ticks
	extraTicks := core.TernaryInt32(shaman.HasMajorGlyph(proto.ShamanMajorGlyph_GlyphOfRiptide), 2, 0)
	// T8's 2 piece takes 1 s off the cooldown, T9's adds 20% healing (direct and periodic)
	cooldown := time.Second * time.Duration(core.TernaryInt32(shaman.HasSetBonus(ItemSetWorldbreakerRegalia, 2), 5, 6))
	setHealing := core.TernaryFloat64(shaman.HasSetBonus(ItemSetThrallsGarb, 2), .2, 0)

	shaman.Riptide = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 61301},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.18,
			Multiplier: 1 - .01*float64(shaman.Talents.TidalFocus) - 0.02*float64(shaman.Talents.MentalQuickness),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    shaman.NewTimer(),
				Duration: cooldown,
			},
		},

		BonusCritRating:  float64(shaman.Talents.TidalMastery) * core.CritRatingPerCritChance,
		DamageMultiplier: shaman.healingMultiplier(setHealing),
		CritMultiplier:   shaman.DefaultHealingCritMultiplier(),
		ThreatMultiplier: shaman.healingThreat(),

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Riptide",
			},
			NumberOfTicks: 5 + extraTicks,
			TickLength:    time.Second * 3,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = 334 + 0.188*shaman.healingPower(dot.Spell, target)
				dot.SnapshotAttackerMultiplier = dot.Spell.CasterHealingMultiplier()
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeTick)
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(1604, 1736) + 0.402*shaman.healingPower(spell, target)
			result := spell.CalcHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
			crit := result.DidCrit()
			shaman.dealEarthlivingHeal(sim, spell, result)
			spell.Hot(target).Apply(sim)
			if crit {
				shaman.procImpWaterShield(sim, impShieldChance)
				shaman.procAncestralAwakening(sim, result)
			}
			shaman.refreshTidalWaves(sim)
		},
	})
}

func (shaman *Shaman) registerHealingWaveSpell() {
	impShieldChance := shaman.impWaterShieldChance(100)
	// Totem of Misery takes 79 off the base cost
	manaDiscount := core.TernaryFloat64(shaman.Ranged().ID == 39728, 79, 0)
	// Healing Way (+8, 16 or 25%) and T7's 4 piece (+5%) are spell mods
	healingWay := []float64{0, .08, .16, .25}[shaman.Talents.HealingWay]
	setHealing := core.TernaryFloat64(shaman.HasSetBonus(ItemSetEarthshatterRegalia, 4), .05, 0)
	// Tidal Waves' SPELLMOD_BONUS_MULTIPLIER: +4% coefficient a point
	spellCoeff := 1.611 + 0.04*float64(shaman.Talents.TidalWaves)
	glyphHeal := shaman.HasMajorGlyph(proto.ShamanMajorGlyph_GlyphOfHealingWave)
	if glyphHeal {
		shaman.registerGlyphOfHealingWaveHeal()
	}

	shaman.HealingWave = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 49273},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			FlatCost:   0.25*shaman.BaseMana - manaDiscount,
			Multiplier: 1 - .01*float64(shaman.Talents.TidalFocus),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
				// Improved Healing Wave: 0.1 s off a point (2.5 s at 5/5, the user's earlier fix)
				CastTime: time.Millisecond * time.Duration(3000-100*shaman.Talents.ImprovedHealingWave),
			},
		},

		BonusCritRating:  float64(shaman.Talents.TidalMastery) * core.CritRatingPerCritChance,
		DamageMultiplier: shaman.healingMultiplier(healingWay, setHealing),
		CritMultiplier:   shaman.DefaultHealingCritMultiplier(),
		ThreatMultiplier: shaman.healingThreat(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(3034, 3466) + spellCoeff*shaman.healingPower(spell, target)
			result := spell.CalcHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
			crit, heal := result.DidCrit(), result.Damage
			shaman.dealEarthlivingHeal(sim, spell, result)
			if crit {
				shaman.procImpWaterShield(sim, impShieldChance)
				shaman.procAncestralAwakening(sim, result)
			}
			if glyphHeal && target != &shaman.Unit {
				shaman.healFromGlyphOfHealingWave(sim, heal)
			}
			shaman.consumeTidalWave(sim)
		},
	})
}

// earthShieldCooldown is 379's 3.5 s on the target: one charge at a time.
const earthShieldCooldown = time.Millisecond * 3500

// earthShieldHit spends one charge on a hit the target took: its heal (379), then the shield goes when the last
// charge is used. (core.Dot.ManualTick would cancel before healing on the last charge.)
func (shaman *Shaman) earthShieldHit(sim *core.Simulation, target *core.Unit) {
	if sim.CurrentTime < shaman.earthShieldReadyAt[target] {
		return
	}
	hot := shaman.EarthShield.Hot(target)
	if !hot.IsActive() || hot.NumTicksRemaining(sim) <= 0 {
		return
	}
	shaman.earthShieldReadyAt[target] = sim.CurrentTime + earthShieldCooldown
	hot.TickCount++
	hot.TickOnce(sim)
	if hot.NumTicksRemaining(sim) <= 0 {
		hot.Cancel(sim)
	}
}

// registerEarthShieldSpell is 49284. The charge follows AzerothCore's spell_sha_earth_shield: the
// healing bonus with Purification, then the glyph's 20%, then Improved Shields once more on what the bonuses
// added. TrinityCore's script only casts 379 for the aura's amount, and where it adds spell power depends on its DB
// rows, which weren't checked.
func (shaman *Shaman) registerEarthShieldSpell() {
	if !shaman.Talents.EarthShield {
		return
	}
	shaman.earthShieldReadyAt = make(map[*core.Unit]time.Duration)
	glyphBonus := core.TernaryFloat64(shaman.HasMajorGlyph(proto.ShamanMajorGlyph_GlyphOfEarthShield), 0.2, 0)
	improvedShields := 0.05 * float64(shaman.Talents.ImprovedShields)
	purification := 1 + 0.02*float64(shaman.Talents.Purification)
	// Improved Shields and Improved Earth Shield raise the base points (SPELLMOD_EFFECT1)
	basePoints := 337 * (1 + improvedShields + 0.05*float64(shaman.Talents.ImprovedEarthShield))

	shaman.EarthShield = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 49284},
		SpellSchool: core.SpellSchoolNature,
		// the charge's heal (379) is cast by the shielded unit, so it sets off none of the shaman's heal procs
		ProcMask: core.ProcMaskEmpty,
		Flags:    core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.15,
			Multiplier: 1 - .01*float64(shaman.Talents.TidalFocus) - 0.02*float64(shaman.Talents.MentalQuickness),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		// the charge's 379 crits off the shaman; only Tidal Mastery's ranks 4 and 5 list it in their class mask
		BonusCritRating:  core.TernaryFloat64(shaman.Talents.TidalMastery >= 4, float64(shaman.Talents.TidalMastery), 0) * core.CritRatingPerCritChance,
		CritMultiplier:   shaman.DefaultHealingCritMultiplier(),
		DamageMultiplier: 1,
		ThreatMultiplier: shaman.healingThreat(),

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label:    "Earth Shield",
				ActionID: core.ActionID{SpellID: 379},
				OnSpellHitTaken: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
					// a hit a shield took whole still uses a charge
					if result.Landed() && spell.Unit.Type == core.EnemyUnit {
						shaman.earthShieldHit(sim, aura.Unit)
					}
				},
			},
			NumberOfTicks: 6 + shaman.Talents.ImprovedEarthShield,
			TickLength:    time.Minute*10 + 1, // charges are spent on hits, never on a timer
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				bonus := 0.5371 * shaman.healingPower(dot.Spell, target)
				charge := float64(int32((basePoints + bonus) * purification))
				charge += float64(int32(charge * glyphBonus))
				charge += float64(int32((charge - basePoints) * improvedShields))
				dot.SnapshotBaseDamage = charge
				dot.SnapshotAttackerMultiplier = 1
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.Spell.OutcomeHealingCrit)
			},
		},
		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.Hot(target).Apply(sim)
		},
	})
}
