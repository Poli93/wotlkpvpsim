package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// Restoration heals. Where TrinityCore 3.3.5 and AzerothCore differ this follows TrinityCore and says so; the
// talent, glyph, set and relic numbers are read from Spell.dbc (tools/_dbcaudit).

// Tree of Life acts as no form for the heals: every heal casts in it.
const healForms = Humanoid | Tree

// hotCostReduction is Tree of Life's passive (5420): -20% cost on Rejuvenation, Regrowth, Lifebloom and Wild Growth,
// in any form once the talent is taken.
func (druid *Druid) hotCostReduction() float64 {
	return core.TernaryFloat64(druid.Talents.TreeOfLife, 0.2, 0)
}

// Moonglow takes 3% a point off Healing Touch, Rejuvenation, Regrowth and Nourish; Tranquil Spirit 2% a point off
// Healing Touch and Nourish.
func (druid *Druid) moonglowCost() float64       { return 0.03 * float64(druid.Talents.Moonglow) }
func (druid *Druid) tranquilSpiritCost() float64 { return 0.02 * float64(druid.Talents.TranquilSpirit) }

// healThreatMultiplier is half the healing, less Subtlety's 10% a point.
func (druid *Druid) healThreatMultiplier() float64 {
	return 0.5 * (1 - 0.1*float64(druid.Talents.Subtlety))
}

// directHealMultiplier is a direct heal's SPELLMOD_DAMAGE percents, Gift of Nature's 2% a point and the spell's own,
// which add up (TrinityCore's ApplySpellMod; AzerothCore multiplies them).
func (druid *Druid) directHealMultiplier(own ...float64) float64 {
	sum := 1 + 0.02*float64(druid.Talents.GiftOfNature)
	for _, mod := range own {
		sum += mod
	}
	return sum
}

// periodicHealMultiplier is a hot's SPELLMOD_DOT percents: Genesis' 1% and Gift of Nature's 2% a point plus the
// hot's own, added up.
func (druid *Druid) periodicHealMultiplier(own ...float64) float64 {
	sum := 1 + 0.01*float64(druid.Talents.Genesis) + 0.02*float64(druid.Talents.GiftOfNature)
	for _, mod := range own {
		sum += mod
	}
	return sum
}

// empoweredRejuvenation is its SPELLMOD_BONUS_MULTIPLIER: 4% a point more coefficient on Rejuvenation, Regrowth,
// Lifebloom (ticks and bloom) and Wild Growth.
func (druid *Druid) empoweredRejuvenation() float64 {
	return 1 + 0.04*float64(druid.Talents.EmpoweredRejuvenation)
}

// healingDonePct is the druid's healing done percents that come and go (aura 136): Master Shapeshifter's 2% a point
// in Tree of Life. A heal takes it as it's dealt, a hot as it goes on.
func (druid *Druid) healingDonePct() float64 {
	if druid.TreeOfLifeAura != nil && druid.TreeOfLifeAura.IsActive() {
		return 1 + 0.02*float64(druid.Talents.MasterShapeshifter)
	}
	return 1
}

// hotTick is a hot's amount per tick as AuraEffect::CalculateAmount works it out in TrinityCore: the base and the
// healing power times the done percents, a flat SPELLMOD_DOT on that, then the SPELLMOD_DOT percents.
func (druid *Druid) hotTick(spell *core.Spell, target *core.Unit, base, coeff, flat, periodic, done float64) float64 {
	return ((base+coeff*spell.HealingPower(target))*done + flat) * periodic
}

func tickHot(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
	dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeTick)
}

// landHot is the hit of a cast that only puts a hot on, which Omen of Clarity procs from.
func (druid *Druid) landHot(sim *core.Simulation, spell *core.Spell, target *core.Unit) {
	spell.CalcAndDealOutcome(sim, target, spell.OutcomeAlwaysHit)
}

// dealDirectHeal deals a direct heal and what its crit sets off: Nature's Grace and Living Seed.
func (druid *Druid) dealDirectHeal(sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
	crit, heal, target := result.DidCrit(), result.Damage, result.Target
	druid.tryNaturesGrace(sim, spell, result)
	spell.DealHealing(sim, result)
	if crit {
		druid.plantLivingSeed(sim, spell, target, heal)
	}
}

func (druid *Druid) registerHealingTouchSpell() {
	glyph := druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfHealingTouch)
	// Glyph of Healing Touch (54825): -25% cost, -50% healing, -1.5 s cast
	glyphCost := core.TernaryFloat64(glyph, 0.25, 0)
	glyphHealing := core.TernaryFloat64(glyph, -0.5, 0)
	glyphCast := core.TernaryDuration(glyph, 1500*time.Millisecond, 0)
	// Empowered Touch: +20% coefficient a point (SPELLMOD_BONUS_MULTIPLIER flat)
	coeff := 1.61 + 0.2*float64(druid.Talents.EmpoweredTouch)

	druid.HealingTouch = druid.RegisterSpell(healForms, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48378},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | SpellFlagNaturesGrace | SpellFlagOmenTrigger,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.33,
			Multiplier: 1 - druid.moonglowCost() - druid.tranquilSpiritCost() - glyphCost,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Second*3 - time.Millisecond*100*time.Duration(druid.Talents.Naturalist) - glyphCast,
			},
		},

		BonusCritRating:  2 * float64(druid.Talents.NaturesMajesty) * core.CritRatingPerCritChance,
		DamageMultiplier: druid.directHealMultiplier(glyphHealing),
		CritMultiplier:   druid.DefaultHealingCritMultiplier(),
		ThreatMultiplier: druid.healThreatMultiplier(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := (sim.Roll(3761, 4439) + coeff*spell.HealingPower(target)) * druid.healingDonePct()
			druid.dealDirectHeal(sim, spell, spell.CalcHealing(sim, target, baseHealing, spell.OutcomeHealingCrit))
		},
	})
}

// anyDruidHot is whether any druid's hot of the spell the pick returns is on the target.
func (druid *Druid) anyDruidHot(target *core.Unit, pick func(other *Druid) *DruidSpell) bool {
	for _, unit := range druid.Env.Raid.AllPlayerUnits {
		if other, ok := druid.Env.Raid.GetPlayerFromUnit(unit).(DruidAgent); ok {
			if spell := pick(other.GetDruid()); spell != nil && spell.Hot(target).IsActive() {
				return true
			}
		}
	}
	return false
}

func (druid *Druid) registerRegrowthSpell() {
	// Glyph of Regrowth (54743, class script 7798): +20% healing done when any druid's Regrowth is on the target
	glyph := druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfRegrowth)
	glyphBonus := func(target *core.Unit) float64 {
		if glyph && druid.anyDruidHot(target, func(d *Druid) *DruidSpell { return d.Regrowth }) {
			return 1.2
		}
		return 1
	}
	er := druid.empoweredRejuvenation()
	periodic := druid.periodicHealMultiplier()

	druid.Regrowth = druid.RegisterSpell(healForms, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48443},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | SpellFlagNaturesGrace | SpellFlagOmenTrigger,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.29,
			Multiplier: 1 - druid.hotCostReduction() - druid.moonglowCost(),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Second * 2,
			},
		},

		BonusCritRating:  5 * float64(druid.Talents.NaturesBounty) * core.CritRatingPerCritChance,
		DamageMultiplier: druid.directHealMultiplier(),
		CritMultiplier:   druid.DefaultHealingCritMultiplier(),
		ThreatMultiplier: druid.healThreatMultiplier(),

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Regrowth",
			},
			// Nature's Splendor adds 6 s
			NumberOfTicks: 7 + core.TernaryInt32(druid.Talents.NaturesSplendor, 2, 0),
			TickLength:    time.Second * 3,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = druid.hotTick(dot.Spell, target, 335, 0.1878*er, 0, periodic, druid.healingDonePct()*glyphBonus(target))
				dot.SnapshotAttackerMultiplier = 1
			},
			OnTick: tickHot,
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// the heal and its crit are worked out first (the glyph sees the old Regrowth), then the hot goes on
			done := druid.healingDonePct() * glyphBonus(target)
			baseHealing := (sim.Roll(2257, 2517) + regrowthDirectCoeff*er*spell.HealingPower(target)) * done
			result := spell.CalcHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
			spell.Hot(target).Apply(sim)
			druid.dealDirectHeal(sim, spell, result)
		},
	})
}

func (druid *Druid) registerRejuvenationSpell() {
	er := druid.empoweredRejuvenation()
	periodic := druid.periodicHealMultiplier(0.05 * float64(druid.Talents.ImprovedRejuvenation))
	flat := druid.rejuvenationFlatHealing()
	t9Crit := druid.HasSetBonus(ItemSetMalfurionsGarb, 4)

	druid.Rejuvenation = druid.RegisterSpell(healForms, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48441},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | SpellFlagOmenTrigger,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.18,
			Multiplier: 1 - druid.hotCostReduction() - druid.moonglowCost(),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		DamageMultiplier: 1,
		CritMultiplier:   druid.DefaultHealingCritMultiplier(),
		ThreatMultiplier: druid.healThreatMultiplier(),

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Rejuvenation",
			},
			// Nature's Splendor adds 3 s
			NumberOfTicks: 5 + core.TernaryInt32(druid.Talents.NaturesSplendor, 1, 0),
			TickLength:    time.Second * 3,
			// Glyph of Rapid Rejuvenation: haste shortens the ticks and the hot with them
			AffectedByCastSpeed: druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfRapidRejuvenation),
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = druid.hotTick(dot.Spell, target, rejuvenationTickBase, 0.376*er, flat, periodic, druid.healingDonePct())
				dot.SnapshotAttackerMultiplier = 1
				// T9's 4 piece: the ticks crit on the chance the hot took as it went on
				dot.SnapshotCritChance = dot.Spell.HealingCritChance()
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				if t9Crit {
					dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeSnapshotCrit)
				} else {
					tickHot(sim, target, dot)
				}
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.Hot(target).Apply(sim)
			druid.landHot(sim, spell, target)
			druid.rejuvenationAppliedT8(sim, target)
		},
	})
	druid.Rejuvenation.DefaultCast.Cost += druid.rejuvenationFlatCost() * (1 - druid.hotCostReduction() - druid.moonglowCost())
}

// rejuvenationTickBase is rank 15's tick.
const rejuvenationTickBase = 338

// regrowthDirectCoeff is Regrowth's heal coefficient on Warmane: 0.539 (raid logs, 438 casts; retail's value too).
// AzerothCore's spell_bonus_data has 0.3.
const regrowthDirectCoeff = 0.539

func (druid *Druid) registerNourishSpell() {
	glyph := druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfNourish)
	// T7's 4 piece (60137, class script 8477): +5% healing done for each of the druid's Rejuvenation, Regrowth and
	// Lifebloom stacks on the target. TrinityCore's Unit::SpellHealingBonusDone reads it; AzerothCore doesn't.
	t7 := druid.HasSetBonus(ItemSetDreamwalkerRegalia, 4)
	t9Crit := core.TernaryFloat64(druid.HasSetBonus(ItemSetMalfurionsGarb, 2), 5, 0)
	// Empowered Touch: +10% coefficient a point
	coeff := 0.672 + 0.1*float64(druid.Talents.EmpoweredTouch)

	druid.Nourish = druid.RegisterSpell(healForms, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 50464},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | SpellFlagNaturesGrace | SpellFlagOmenTrigger,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.18,
			Multiplier: 1 - druid.moonglowCost() - druid.tranquilSpiritCost(),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Millisecond * 1500,
			},
		},

		BonusCritRating: (2*float64(druid.Talents.NaturesMajesty) + 5*float64(druid.Talents.NaturesBounty) + t9Crit) *
			core.CritRatingPerCritChance,
		DamageMultiplier: druid.directHealMultiplier(),
		CritMultiplier:   druid.DefaultHealingCritMultiplier(),
		ThreatMultiplier: druid.healThreatMultiplier(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			done := druid.healingDonePct()
			if t7 {
				done *= 1 + 0.05*float64(druid.hotStacks(target))
			}
			baseHealing := (sim.Roll(1883, 2187) + coeff*spell.HealingPower(target)) * done
			// spell_dru_nourish: the glyph's 6% for each of the druid's hots on the target
			if glyph {
				baseHealing *= 1 + 0.06*float64(druid.countHots(target))
			}
			// Unit::SpellHealingBonusTaken: x1.2 with any druid's Rejuvenation, Regrowth, Lifebloom or Wild Growth on
			// the target (AzerothCore: the caster's own only)
			if druid.anyDruidHot(target, func(d *Druid) *DruidSpell { return d.Rejuvenation }) ||
				druid.anyDruidHot(target, func(d *Druid) *DruidSpell { return d.Regrowth }) ||
				druid.anyDruidHot(target, func(d *Druid) *DruidSpell { return d.Lifebloom }) ||
				druid.anyDruidHot(target, func(d *Druid) *DruidSpell { return d.WildGrowth }) {
				baseHealing *= 1.2
			}
			druid.dealDirectHeal(sim, spell, spell.CalcHealing(sim, target, baseHealing, spell.OutcomeHealingCrit))
		},
	})
}

// countHots is the druid's periodic heals on the target, which Glyph of Nourish counts.
func (druid *Druid) countHots(target *core.Unit) int {
	n := 0
	for _, spell := range []*DruidSpell{druid.Rejuvenation, druid.Regrowth, druid.Lifebloom, druid.WildGrowth, druid.BlessingOfTheEternal} {
		if spell != nil && spell.Hot(target).IsActive() {
			n++
		}
	}
	return n
}

// hotStacks is the druid's Rejuvenation, Regrowth and Lifebloom stacks on the target (T7's 4 piece).
func (druid *Druid) hotStacks(target *core.Unit) int32 {
	n := int32(0)
	for _, spell := range []*DruidSpell{druid.Rejuvenation, druid.Regrowth} {
		if spell != nil && spell.Hot(target).IsActive() {
			n++
		}
	}
	if druid.Lifebloom != nil && druid.Lifebloom.Hot(target).IsActive() {
		n += druid.lifeblooms[target.UnitIndex].stacks
	}
	return n
}

func (druid *Druid) registerSwiftmendSpell() {
	if !druid.Talents.Swiftmend {
		return
	}
	keepsHot := druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfSwiftmend)
	// T8's 2 piece: +10% (SPELLMOD_DAMAGE)
	t8 := core.TernaryFloat64(druid.HasSetBonus(ItemSetNightsongRegalia, 2), 0.1, 0)

	druid.Swiftmend = druid.RegisterSpell(healForms, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 18562},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | SpellFlagNaturesGrace | SpellFlagOmenTrigger,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.16,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    druid.NewTimer(),
				Duration: time.Second * 15,
			},
		},

		DamageMultiplier: 1 + t8,
		CritMultiplier:   druid.DefaultHealingCritMultiplier(),
		ThreatMultiplier: druid.healThreatMultiplier(),

		// AURA_STATE_SWIFTMEND: a Rejuvenation or Regrowth on the target
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			hot, _ := druid.swiftmendHot(target)
			return hot != nil
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			hot, ticks := druid.swiftmendHot(target)
			if hot == nil {
				return
			}
			// TrinityCore's Spell::EffectHeal: the effect's 1 plus the hot's amount (its caster's bonuses in, the
			// target's healing taken not: the script works it out and drops it) times 4 or 6 ticks, then Swiftmend's
			// own done percents and the target's healing taken
			tick := hot.SnapshotBaseDamage * hot.SnapshotAttackerMultiplier
			baseHealing := (1 + float64(int32(tick))*float64(ticks)) * druid.healingDonePct()
			if !keepsHot {
				hot.Cancel(sim)
			}
			druid.dealDirectHeal(sim, spell, spell.CalcHealing(sim, target, baseHealing, spell.OutcomeHealingCrit))
		},
	})
}

// swiftmendHot is the druid's Rejuvenation (4 ticks) or Regrowth (6) on the target with the least time left. Another
// druid's would count too on the server (AURA_STATE_SWIFTMEND isn't per caster); the sim only looks at the druid's own.
func (druid *Druid) swiftmendHot(target *core.Unit) (*core.Dot, int32) {
	var pick *core.Dot
	var ticks int32
	for _, c := range []struct {
		spell *DruidSpell
		ticks int32
	}{{druid.Rejuvenation, 4}, {druid.Regrowth, 6}, {druid.BlessingOfTheEternal, 4}} {
		if c.spell == nil {
			continue
		}
		if hot := c.spell.Hot(target); hot.IsActive() && (pick == nil || hot.ExpiresAt() < pick.ExpiresAt()) {
			pick, ticks = hot, c.ticks
		}
	}
	return pick, ticks
}
