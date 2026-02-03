package hunter

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	// "github.com/wowsims/wotlk/sim/core/proto"
)

func (hunter *Hunter) registerRaptorStrikeSpell() {
	// 1. DAMAGE SPELL
	// This mirrors the Warrior's "Heroic Strike" registration.
	// It handles the actual damage dealing when the swing lands.
	hunter.RaptorStrike = hunter.RegisterSpell(core.SpellConfig{
		ActionID: core.ActionID{SpellID: 48996},
		//ActionID:    core.ActionID{SpellID: 48996}.WithTag(1),
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial, // Becomes a yellow hit
		// EXACT FLAGS FROM WARRIOR: MeleeMetrics | IncludeTargetBonus | NoOnCastComplete
		Flags: core.SpellFlagMeleeMetrics | core.SpellFlagIncludeTargetBonusDamage | core.SpellFlagNoOnCastComplete,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.04,
			Multiplier: 1 - 0.2*float64(hunter.Talents.Resourcefulness),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{},
		},

		BonusCritRating:  float64(hunter.Talents.SavageStrikes) * 10 * core.CritRatingPerCritChance,
		DamageMultiplier: 1,
		CritMultiplier:   hunter.critMultiplier(false, false, false),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := 335 +
				spell.Unit.MHWeaponDamage(sim, spell.MeleeAttackPower()) +
				spell.BonusWeaponDamage()

			// In WotLK, Raptor Strike can crit and trigger procs just like Heroic Strike
			result := spell.CalcDamage(sim, target, baseDamage, spell.OutcomeMeleeWeaponSpecialHitAndCrit)

			spell.DealDamage(sim, result)

			// Deactivate the queue after the damage lands
			if hunter.curQueueAura != nil {
				hunter.curQueueAura.Deactivate(sim)
			}
			hunter.RaptorStrike.CD.Use(sim)
		},
	})

	hunter.RaptorStrike.CD = core.Cooldown{
		Timer:    hunter.NewTimer(),
		Duration: time.Second * 6,
	}

	hunter.makeQueueSpellsAndAura(hunter.RaptorStrike)
}

func (hunter *Hunter) makeQueueSpellsAndAura(srcSpell *core.Spell) *core.Spell {
	queueAura := hunter.RegisterAura(core.Aura{
		Label: "Raptor Strike Queue Aura-" + srcSpell.ActionID.String(),
		//Label:    "Raptor Strike Queue Aura",
		ActionID: srcSpell.ActionID,
		Duration: core.NeverExpires,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if hunter.curQueueAura != nil {
				hunter.curQueueAura.Deactivate(sim)
			}
			hunter.PseudoStats.DisableDWMissPenalty = true
			hunter.curQueueAura = aura
			hunter.curQueuedAutoSpell = srcSpell
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			hunter.PseudoStats.DisableDWMissPenalty = false
			hunter.curQueueAura = nil
			hunter.curQueuedAutoSpell = nil
		},
	})

	queueSpell := hunter.RegisterSpell(core.SpellConfig{
		ActionID: srcSpell.WithTag(1),
		//ActionID:    srcSpell.WithTag(0),
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagAPL,

		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return hunter.curQueueAura != queueAura &&
				hunter.CurrentMana() >= srcSpell.DefaultCast.Cost &&
				sim.CurrentTime >= hunter.Hardcast.Expires &&
				srcSpell.CD.IsReady(sim)
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			queueAura.Activate(sim)
		},
	})

	return queueSpell
}

// 4. THE SWAP LOGIC
// Mirrors: warrior.TryHSOrCleave
func (hunter *Hunter) TryRaptorStrike(sim *core.Simulation, mhSwingSpell *core.Spell) *core.Spell {
	if !hunter.curQueueAura.IsActive() {
		return mhSwingSpell
	}

	if !hunter.curQueuedAutoSpell.CD.IsReady(sim) || hunter.CurrentMana() < hunter.curQueuedAutoSpell.DefaultCast.Cost {
		hunter.curQueueAura.Deactivate(sim)
		return mhSwingSpell
	}

	return hunter.curQueuedAutoSpell
}
