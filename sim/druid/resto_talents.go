package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Restoration talents that hang off the heals.

// applyGiftOfTheEarthmother is its spell haste, 2% a point (its Lifebloom GCD cut is in lifebloom.go).
func (druid *Druid) applyGiftOfTheEarthmother() {
	if points := druid.Talents.GiftOfTheEarthmother; points > 0 {
		druid.MultiplyCastSpeed(1 + 0.02*float64(points))
	}
}

// registerLivingSeed is spell_dru_living_seed: a crit of Healing Touch, Regrowth's heal, Nourish or Swiftmend has the
// rank's 33/66/100% chance to plant 48504 on its target for 30% of the heal, overheal included. The seed's charge
// goes on the target's next hit taken, healing that amount (48503, which takes none of the druid's modifiers and
// can't crit). A new seed replaces the old one.
func (druid *Druid) registerLivingSeed() {
	if druid.Talents.LivingSeed == 0 {
		return
	}
	chance := []float64{0, 0.33, 0.66, 1}[druid.Talents.LivingSeed]
	druid.livingSeedAmounts = make([]float64, len(druid.Env.AllUnits))

	druid.LivingSeedHeal = druid.RegisterSpell(Any, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48503},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreAttackerModifiers,

		DamageMultiplier: 1,
		ThreatMultiplier: 0, // SPELL_ATTR1_NO_THREAT

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealHealing(sim, target, druid.livingSeedAmounts[target.UnitIndex], spell.OutcomeAlwaysHit)
		},
	})

	druid.livingSeeds = druid.NewAllyAuraArray(func(unit *core.Unit) *core.Aura {
		return unit.GetOrRegisterAura(core.Aura{
			Label:    "Living Seed-" + druid.Label,
			ActionID: core.ActionID{SpellID: 48504},
			Duration: time.Second * 15,
			OnSpellHitTaken: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if result.Landed() && spell.Unit.Type == core.EnemyUnit {
					aura.Deactivate(sim)
					druid.LivingSeedHeal.Cast(sim, aura.Unit)
				}
			},
		})
	})
	druid.livingSeedChance = chance
	core.RecordProcRate(core.ProcRate{Chance: chance})
}

// plantLivingSeed rolls Living Seed for a crit of one of its heals.
func (druid *Druid) plantLivingSeed(sim *core.Simulation, spell *core.Spell, target *core.Unit, heal float64) {
	if druid.livingSeeds == nil || heal <= 0 {
		return
	}
	if !druid.HealingTouch.IsEqual(spell) && !druid.Regrowth.IsEqual(spell) && !druid.Nourish.IsEqual(spell) &&
		(druid.Swiftmend == nil || !druid.Swiftmend.IsEqual(spell)) {
		return
	}
	if !sim.Proc(druid.livingSeedChance, "Living Seed") {
		return
	}
	druid.livingSeedAmounts[target.UnitIndex] = float64(int32(heal * 0.3))
	druid.livingSeeds.Get(target).Activate(sim)
}

// applyRevitalize is spell_dru_revitalize (same in both cores): each tick of the druid's Rejuvenation or Wild Growth
// has 5% a point to give its target 1% of its max mana. The rage, energy and runic power it gives other targets
// isn't modelled.
func (druid *Druid) applyRevitalize() {
	if druid.Talents.Revitalize == 0 || (druid.Rejuvenation == nil && druid.WildGrowth == nil) {
		return
	}
	chance := 0.05 * float64(druid.Talents.Revitalize)
	core.RecordProcRate(core.ProcRate{Chance: chance})
	metrics := make(map[*core.Unit]*core.ResourceMetrics)
	for _, unit := range druid.Env.Raid.AllUnits {
		if unit.HasManaBar() {
			metrics[unit] = unit.NewManaMetrics(core.ActionID{SpellID: 48542})
		}
	}

	druid.RegisterAura(core.Aura{
		Label:    "Revitalize",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnPeriodicHealDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			isRejuv := druid.Rejuvenation != nil && druid.Rejuvenation.IsEqual(spell)
			isWildGrowth := druid.WildGrowth != nil && druid.WildGrowth.IsEqual(spell)
			isBlessing := druid.BlessingOfTheEternal != nil && druid.BlessingOfTheEternal.IsEqual(spell)
			if !isRejuv && !isWildGrowth && !isBlessing || result.Damage <= 0 {
				return
			}
			target := result.Target
			m := metrics[target]
			if m == nil || !sim.Proc(chance, "Revitalize") {
				return
			}
			target.AddMana(sim, float64(int32(target.MaxMana()/100)), m)
		},
	})
}
