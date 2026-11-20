package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (druid *Druid) registerMaulSpell() {
	numHits := core.TernaryInt32(druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfMaul) && druid.Env.GetNumTargets() > 1, 2, 1)

	druid.Maul = druid.RegisterSpell(Bear, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48480},
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagIncludeTargetBonusDamage | core.SpellFlagNoOnCastComplete,

		RageCost: core.RageCostOptions{
			Cost:   15 - float64(druid.Talents.Ferocity),
			Refund: 0.8,
		},

		DamageMultiplier: 1 + 0.1*float64(druid.Talents.SavageFury),
		CritMultiplier:   druid.MeleeCritMultiplier(Bear),
		ThreatMultiplier: 1,
		FlatThreatBonus:  422, // Warmane

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// Need to specially deactivate CC here in case maul is cast simultaneously with another spell.
			if druid.ClearcastingAura != nil {
				druid.ClearcastingAura.Deactivate(sim)
			}

			modifier := 1.0
			if druid.BleedCategories.Get(target).AnyActive() {
				modifier += .3
			}
			if druid.IsRendAndTearActive(target) {
				modifier *= 1.0 + (0.04 * float64(druid.Talents.RendAndTear))
			}

			landingDelay := time.Duration(-1)
			curTarget := target
			for hitIndex := int32(0); hitIndex < numHits; hitIndex++ {
				baseDamage := druid.maulFlatBaseDamage() +
					spell.Unit.MHWeaponDamage(sim, spell.MeleeAttackPower()) +
					spell.BonusWeaponDamage()
				baseDamage *= modifier

				result := spell.CalcDamage(sim, curTarget, baseDamage, spell.OutcomeMeleeSpecialHitAndCrit)

				if !result.Landed() {
					spell.IssueRefund(sim)
				}

				if result.DidCrit() {
					if landingDelay < 0 {
						landingDelay = time.Duration(sim.RandomFloat("Maul Landing") * float64(maulLandingDelayMax))
					}
					dealMaulCritOnLanding(sim, spell, result, landingDelay)
				} else {
					spell.DealDamage(sim, result)
				}

				curTarget = sim.Environment.NextTargetUnit(curTarget)
			}

			druid.MaulQueueAura.Deactivate(sim)
		},
	})

	druid.MaulQueueAura = druid.RegisterAura(core.Aura{
		Label:    "Maul Queue Aura",
		ActionID: druid.Maul.ActionID,
		Duration: core.NeverExpires,
	})

	druid.MaulQueueSpell = druid.RegisterSpell(Bear, core.SpellConfig{
		ActionID:    druid.Maul.WithTag(1),
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagAPL,

		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return !druid.MaulQueueAura.IsActive() &&
				druid.CurrentRage() >= druid.Maul.DefaultCast.Cost &&
				sim.CurrentTime >= druid.Hardcast.Expires
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			druid.MaulQueueAura.Activate(sim)
		},
	})
}

// Warmane lands hostile actions on its next server batch, 0-200 ms (uniform) after the swing. As in
// TrinityCore, the base damage and the crit roll are fixed at the swing (launch), while the crit bonus is
// applied when the hit lands (CalculateSpellDamageTaken). A Maul crit that lands after a shift to Cat Form
// therefore gets Predatory Instincts (x2.2 instead of x2.0) on the bear-sized hit; validated in-game 8/8
// crits. Only crits are deferred, since nothing about a normal hit depends on the landing form.
const maulLandingDelayMax = 200 * time.Millisecond

func dealMaulCritOnLanding(sim *core.Simulation, spell *core.Spell, result *core.SpellResult, delay time.Duration) {
	if delay <= 0 {
		spell.DealDamage(sim, result)
		return
	}

	// Copy out of the spell's result cache so a crit still in flight at the end of the fight
	// doesn't keep the cache marked in use.
	landing := *result
	spell.DisposeResult(result)
	swingCritMultiplier := spell.EffectiveCritMultiplier()

	core.StartDelayedAction(sim, core.DelayedActionOptions{
		DoAt: sim.CurrentTime + delay,
		OnAction: func(sim *core.Simulation) {
			// Predatory Instincts swaps Maul's crit multiplier while in Cat Form.
			if landingCritMultiplier := spell.EffectiveCritMultiplier(); landingCritMultiplier != swingCritMultiplier {
				landing.Damage *= landingCritMultiplier / swingCritMultiplier
			}
			// Threat is also computed on landing, with the form's threat multiplier at that moment.
			landing.Threat = spell.ThreatFromDamage(landing.Outcome, landing.Damage)
			spell.DealDamage(sim, &landing)
		},
	})
}

func (druid *Druid) QueueMaul(sim *core.Simulation) {
	if druid.MaulQueueSpell.CanCast(sim, druid.CurrentTarget) {
		druid.MaulQueueSpell.Cast(sim, druid.CurrentTarget)
	}
}

// Returns true if the regular melee swing should be used, false otherwise.
func (druid *Druid) MaulReplaceMH(sim *core.Simulation, mhSwingSpell *core.Spell) *core.Spell {
	if !druid.MaulQueueAura.IsActive() {
		return mhSwingSpell
	}

	if !druid.Maul.Spell.CanCast(sim, druid.CurrentTarget) {
		druid.MaulQueueAura.Deactivate(sim)
		return mhSwingSpell
	}

	return druid.Maul.Spell
}
