package paladin

import (
	"math"
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Holy Paladin heals. Where TrinityCore 3.3.5 and AzerothCore script a rule differently this follows TrinityCore
// and says so.

// healingDonePct is the paladin's healing done percents (aura 136) on a heal that takes caster modifiers:
// Divinity's 1% a point, Avenging Wrath's 20% and T10's 2 piece 35% under Divine Illumination.
func (paladin *Paladin) healingDonePct() float64 {
	pct := 1 + 0.01*float64(paladin.Talents.Divinity)
	if paladin.AvengingWrathAura != nil && paladin.AvengingWrathAura.IsActive() {
		pct *= 1.2
	}
	if paladin.holyItems.t10DivineIllumination && paladin.DivineIlluminationAura != nil && paladin.DivineIlluminationAura.IsActive() {
		pct *= 1.35
	}
	return pct
}

// divinePleaFactor is what Divine Plea leaves of Holy Light, Flash of Light and Holy Shock's heal: 54428's effect 1
// is a -50% spell mod on their damage (aura 108, misc 0), the bucket Healing Light's 4% a point is in, and percent
// spell mods of one aura type add (TC ApplySpellMod): 1 + 0.12 - 0.5 = 0.62 with 3/3 Healing Light, against the 1.12
// the spells' damage multiplier holds. 1 without the aura.
func (paladin *Paladin) divinePleaFactor() float64 {
	if paladin.DivinePleaAura == nil || !paladin.DivinePleaAura.IsActive() {
		return 1
	}
	healingLight := paladin.healingLightMultiplier()
	return (healingLight - 0.5) / healingLight
}

// effectiveHeal is what of a heal about to land the target is missing (HealInfo::GetEffectiveHeal).
func effectiveHeal(target *core.Unit, heal float64) float64 {
	if !target.HasHealthBar() {
		return heal
	}
	return min(heal, max(0, target.MaxHealth()-target.CurrentHealth()))
}

// directHeal deals Holy Light, Flash of Light or Holy Shock's heal, then what it sets off: the talents, the items
// and Light's Beacon's copy. baseHealing is the roll plus spell power; the libram's flat comes after the done
// percents and before the spell mods (SpellHealingBonusDone, then ApplySpellMod).
func (paladin *Paladin) directHeal(sim *core.Simulation, target *core.Unit, spell *core.Spell, baseHealing float64, copySpell *core.Spell) {
	baseHealing = (baseHealing*paladin.healingDonePct() + paladin.flatHealing(spell)) * paladin.divinePleaFactor()

	infusionCrit := 0.0
	if spell == paladin.HolyLight {
		infusionCrit = paladin.infusionHolyLightCrit()
	}
	spell.BonusCritRating += infusionCrit
	result := spell.CalcHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
	spell.BonusCritRating -= infusionCrit
	paladin.useDivineFavor(sim)

	crit, heal := result.DidCrit(), result.Damage
	effective := effectiveHeal(target, heal)
	beaconAmount := beforeHealingTaken(spell, target, heal)
	spell.DealHealing(sim, result)

	switch spell {
	case paladin.HolyLight:
		if infusionCrit != 0 {
			paladin.infusionOfLight.aura.Deactivate(sim)
		}
		paladin.lightsGraceOnHolyLight(sim)
		paladin.onHolyLight(sim, target, heal, effective)
		if crit {
			paladin.illuminate(sim, paladin.HolyLight)
		}
	case paladin.FlashOfLight:
		paladin.infusionOnFlashOfLight(sim, target, heal)
		if crit {
			paladin.illuminate(sim, paladin.FlashOfLight)
		}
	case paladin.HolyShockHeal:
		paladin.onHolyShockHeal(sim, target, crit, heal)
		if crit {
			// the script reads the cost of 48825, the Holy Shock cast
			paladin.illuminate(sim, paladin.HolyShock)
			paladin.infusionOnHolyShockCrit(sim)
		}
	}

	if heal > 0 {
		paladin.copyToBeacon(sim, target, copySpell, beaconAmount)
	}
}

func (paladin *Paladin) registerHolyLightSpell() {
	// spell_bonus_data 1.66 (AzerothCore's table has 0.481; our earlier 1.679 kept the known 166%)
	const spellCoeff = 1.66

	// T7's 4 piece takes 5% off Holy Light's cost
	costMultiplier := 1 - core.TernaryFloat64(paladin.HasSetBonus(ItemSetRedemptionRegalia, 4), 0.05, 0)

	paladin.HolyLight = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48782},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.29,
			Multiplier: costMultiplier,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Millisecond * 2500,
			},
			// melee swings during the cast: AutoAttackOptions.CastsBlockSwings (holy/holy.go)
			ModifyCast: func(_ *core.Simulation, _ *core.Spell, cast *core.Cast) {
				paladin.lightsGraceCastTime(cast)
				paladin.holinessCastTime(cast)
			},
		},

		BonusCritRating:  paladin.sanctifiedLightCrit(),
		DamageMultiplier: paladin.healingLightMultiplier(),
		CritMultiplier:   paladin.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseHealing := sim.Roll(4888, 5444) + spellCoeff*spell.HealingPower(target)
			paladin.directHeal(sim, target, spell, baseHealing, paladin.beacon.holyLight)
		},
	})

	// Libram of Renewal hackfix (the user's): the base cost floored, then the libram's 113 off, both before the
	// percent cost mods. The Glyph of Seal of Wisdom is a cost multiplier while the seal is up (holy_items.go).
	if paladin.Ranged().ID == libramOfRenewal {
		base := paladin.BaseMana * 0.29
		floored := math.Floor(base + 1e-9)
		paladin.HolyLight.DefaultCast.Cost -= (base - floored) * costMultiplier
		paladin.HolyLight.DefaultCast.Cost -= 113.0 * costMultiplier
	}
}

func (paladin *Paladin) registerFlashOfLightSpell() {
	const spellCoeff = 1.0

	paladin.FlashOfLight = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48785},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.07,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Millisecond * 1500,
			},
			// melee swings during the cast: AutoAttackOptions.CastsBlockSwings (holy/holy.go)
			ModifyCast: func(_ *core.Simulation, _ *core.Spell, cast *core.Cast) {
				paladin.infusionFlashCastTime(cast)
			},
		},

		BonusCritRating:  paladin.glyphOfFlashOfLightCrit(),
		DamageMultiplier: paladin.healingLightMultiplier(),
		CritMultiplier:   paladin.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// rank 9 at level 80
			baseHealing := sim.Roll(788, 882) + spellCoeff*spell.HealingPower(target)
			bonusCrit := paladin.sacredShieldFlashCrit(target)
			spell.BonusCritRating += bonusCrit
			paladin.directHeal(sim, target, spell, baseHealing, paladin.beacon.other)
			spell.BonusCritRating -= bonusCrit
		},
	})
}

// registerDivineFavorSpell is 20216: +100% crit on the next Holy Light, Flash of Light or Holy Shock. Its 2 minute
// cooldown starts when the buff goes (SPELL_ATTR0_COOLDOWN_ON_EVENT).
func (paladin *Paladin) registerDivineFavorSpell() {
	if !paladin.Talents.DivineFavor {
		return
	}
	actionID := core.ActionID{SpellID: 20216}
	bonusCrit := 100 * core.CritRatingPerCritChance
	var affected []*core.Spell
	for _, spell := range []*core.Spell{paladin.HolyLight, paladin.FlashOfLight, paladin.HolyShockHeal, paladin.HolyShockDamage} {
		if spell != nil {
			affected = append(affected, spell)
		}
	}
	cooldown := core.Cooldown{Timer: paladin.NewTimer(), Duration: time.Minute * 2}

	paladin.DivineFavorAura = paladin.RegisterAura(core.Aura{
		Label:    "Divine Favor",
		ActionID: actionID,
		Duration: core.NeverExpires,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			for _, spell := range affected {
				spell.BonusCritRating += bonusCrit
			}
			cooldown.Set(core.NeverExpires)
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			for _, spell := range affected {
				spell.BonusCritRating -= bonusCrit
			}
			cooldown.Set(sim.CurrentTime + cooldown.Duration)
		},
	})

	paladin.DivineFavor = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.03,
			Multiplier: 1 - 0.02*float64(paladin.Talents.Benediction),
		},
		Cast: core.CastConfig{
			CD: cooldown,
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			paladin.DivineFavorAura.Activate(sim)
		},
	})
}

// useDivineFavor takes Divine Favor's one charge once a spell it covers has rolled its crit.
func (paladin *Paladin) useDivineFavor(sim *core.Simulation) {
	if paladin.DivineFavorAura != nil && paladin.DivineFavorAura.IsActive() {
		paladin.DivineFavorAura.Deactivate(sim)
	}
}

// registerDivineIlluminationSpell is 31842: half cost on every spell for 15 s (aura 72, a cost multiplier).
func (paladin *Paladin) registerDivineIlluminationSpell() {
	if !paladin.Talents.DivineIllumination {
		return
	}
	actionID := core.ActionID{SpellID: 31842}

	paladin.DivineIlluminationAura = paladin.RegisterAura(core.Aura{
		Label:    "Divine Illumination",
		ActionID: actionID,
		Duration: time.Second * 15,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.PseudoStats.CostMultiplier -= 0.5
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			aura.Unit.PseudoStats.CostMultiplier += 0.5
		},
	})

	paladin.DivineIllumination = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagAPL,

		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    paladin.NewTimer(),
				Duration: time.Minute * 3,
			},
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			paladin.DivineIlluminationAura.Activate(sim)
		},
	})
}

// lowestHealthUnits fills targets with up to count raid units with a health bar within yards of skip (its center,
// left out itself; everyone without a healing encounter), lowest health percent first (a stable sort keeps raid order among equals, as TrinityCore's HealthPctOrderPred).
func lowestHealthUnits(targets []*core.Unit, raid *core.Raid, skip *core.Unit, yards float64, count int) []*core.Unit {
	for _, unit := range raid.AllUnits {
		if unit == skip || !unit.HasHealthBar() || unit.CurrentHealth() <= 0 {
			continue
		}
		if !raid.WithinYards(skip, unit, yards) {
			continue
		}
		targets = append(targets, unit)
	}
	if len(targets) > count {
		slices.SortStableFunc(targets, func(a, b *core.Unit) int {
			pa, pb := a.CurrentHealthPercent(), b.CurrentHealthPercent()
			if pa < pb {
				return -1
			} else if pa > pb {
				return 1
			}
			return 0
		})
		targets = targets[:count]
	}
	return targets
}
