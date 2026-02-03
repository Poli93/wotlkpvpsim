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
		ActionID:    core.ActionID{SpellID: 48996},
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
			CD: core.Cooldown{
				Timer:    hunter.NewTimer(),
				Duration: time.Second * 6,
			},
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
			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeSpecialHitAndCrit)

			// Deactivate the queue after the damage lands
			if hunter.raptorStrikeQueueAura != nil {
				hunter.raptorStrikeQueueAura.Deactivate(sim)
			}
		},
	})

	// Register the Queue spell and Aura (mirrors warrior.makeQueueSpellsAndAura)
	hunter.makeRaptorStrikeQueueSpell()
}

func (hunter *Hunter) makeRaptorStrikeQueueSpell() {
	// 2. THE AURA
	// When active, converts the next white hit into Raptor Strike
	hunter.raptorStrikeQueueAura = hunter.RegisterAura(core.Aura{
		Label:    "Raptor Strike Queue Aura",
		ActionID: hunter.RaptorStrike.ActionID,
		Duration: core.NeverExpires,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if hunter.raptorStrikeQueueAura != nil {
				hunter.raptorStrikeQueueAura.Deactivate(sim)
			}
			// EXACT WARRIOR BEHAVIOR: Disable DW penalty while queued
			if hunter.HasOHWeapon() {
				hunter.PseudoStats.DisableDWMissPenalty = true
			}
			hunter.raptorStrikeQueueAura = aura
			hunter.raptorStrikeQueuedSpell = hunter.RaptorStrike
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			if hunter.HasOHWeapon() {
				hunter.PseudoStats.DisableDWMissPenalty = false
			}
			hunter.raptorStrikeQueuedSpell = nil
		},
	})

	// 3. THE QUEUE SPELL (APL ACTION)
	// This is what the APL calls. It has NO cast time and NO GCD cost.
	hunter.RegisterSpell(core.SpellConfig{
		ActionID:    hunter.RaptorStrike.WithTag(1),
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		// EXACT FLAGS FROM WARRIOR: MeleeMetrics | APL
		// Note: NO SpellFlagNoOnCastComplete here. This allows the APL to see it "happened".
		Flags: core.SpellFlagMeleeMetrics | core.SpellFlagAPL,

		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return !hunter.raptorStrikeQueueAura.IsActive() &&
				hunter.CurrentMana() >= hunter.RaptorStrike.DefaultCast.Cost &&
				hunter.RaptorStrike.IsReady(sim)
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			hunter.raptorStrikeQueueAura.Activate(sim)
		},
	})
}

// 4. THE SWAP LOGIC
// Mirrors: warrior.TryHSOrCleave
func (hunter *Hunter) TryRaptorStrike(sim *core.Simulation, mhSwingSpell *core.Spell) *core.Spell {
	// If the aura isn't active, just do a normal swing
	if !hunter.raptorStrikeQueueAura.IsActive() {
		return mhSwingSpell
	}

	// Double check we can still cast (mana/CD) at the moment of the swing
	if !hunter.raptorStrikeQueuedSpell.CanCast(sim, hunter.CurrentTarget) {
		hunter.raptorStrikeQueueAura.Deactivate(sim)
		return mhSwingSpell
	}

	return hunter.raptorStrikeQueuedSpell
}
