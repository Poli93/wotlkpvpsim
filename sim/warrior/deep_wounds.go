package warrior

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// --- Deep Wounds "vomiting" and "munching"  ---
// https://github.com/ForgeGit/ignite_wotlk
// https://web.archive.org/web/20100722122439/http://elitistjerks.com/f81/t37680-depth_fury_dps_discussion/p128/#post1672984
//
// DW does not apply on the triggering crit; it lands after a server-side delay.
// Measured spread from logs is ~160-360ms (median ~250ms) on a ~33ms grid, BUT a
// VARIABLE delay currently breaks the rolling-bank/vomit accounting: applications can
// resolve out of crit order and the bank is mis-read, inventing a ~17% DW loss that
// reality does NOT have (in-game, which has the real spread, matches the FIXED-delay
// sim). So the delay is pinned to a FIXED 200ms until the banking is made lossless
// under a variable delay. Min==Max keeps the RandomFloat call (stable RNG stream).
// TODO: make the vomit/rolling bank order-independent, then restore the 160-360ms spread.
var (
	DeepWoundsApplicationDelayMin = 200 * time.Millisecond
	DeepWoundsApplicationDelayMax = 200 * time.Millisecond
)

// deepWoundsMunchChance: probability a resolved (gap>0) crit pair collapses into a
// single Deep Wounds application (the earlier chunk is lost), as a function of the gap
// between the two crits. A SINGLE logistic ramp: ~88% as gap->0, crossing 50% at
// ~80ms, decaying toward 0 by ~150ms (the deepWoundsMunchWindow cutoff).
//
// Derived by 1-application-vs-2 event counting on isolated crit pairs, then a binomial
// MLE logistic fit. PING-INDEPENDENT: W=78.5ms CI[73,84] on the ~30ms-ping
// Rost/Cleaveability logs, W=83ms CI[78,88] on the ~75ms-ping desync logs -> ~80ms.
//
// The RAW logs also show a secondary bump near ~210ms. That is NOT part of this munch
// curve -- it is Warmane's offhand-lineup delay: when an OH swing would land within
// ~25ms of a MH swing the server pushes the OH ~210ms late (confirmed on non-crit
// swings too; ~40-55% of tight lineups, delay 165-249ms). Those pushed OH crits still
// munch because ~210ms < the ~250ms application delay, showing up as a second lobe at
// ~210ms *logged* gap. It is a real, separate swing-timing feature, deliberately NOT
// modeled here (the delay itself has no DPS impact); this curve is only the primary DW
// munch lobe. TODO: if we ever model the OH-lineup delay, the munch window likely
// becomes the pending-application window (~250ms) instead of this ~80ms fit.
// gap==0 (Whirlwind MH+OH, truly simultaneous) always munches.
const (
	deepWoundsMunch50Pct = 80.0 // gap in ms at which the munch chance is 50%
	deepWoundsMunchSlope = 0.03 // logistic steepness (per ms)
)

// deepWoundsMunchWindow: hard cutoff -- crit pairs farther apart than this never munch
// (within it, munch chance follows deepWoundsMunchChance, 50% at ~80ms). Hardcoded (no
// longer a UI option). OPEN QUESTION: whether the true window is ~80/150ms or larger.
var deepWoundsMunchWindow = 150 * time.Millisecond

func deepWoundsMunchChance(gap time.Duration) float64 {
	ms := float64(gap.Milliseconds())
	return 1.0 / (1.0 + math.Exp(deepWoundsMunchSlope*(ms-deepWoundsMunch50Pct)))
}

// Sentinel "nothing yet this iteration"; far enough negative that no window check
// matches before the first proc.
const dwNever = time.Duration(-1 << 60)

func (warrior *Warrior) applyDeepWounds() {
	if warrior.Talents.DeepWounds == 0 {
		return
	}

	warrior.DeepWounds = warrior.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 12867},
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreModifiers,

		DamageMultiplier: 1,
		ThreatMultiplier: 1,

		Dot: core.DotConfig{
			Aura: core.Aura{
				Label: "DeepWounds",
			},
			NumberOfTicks: 6,
			TickLength:    time.Second * 1,

			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.SnapshotAttackerMultiplier = target.PseudoStats.PeriodicPhysicalDamageTakenMultiplier
				dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeTick)
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.Dot(target).ApplyOrReset(sim)
			spell.CalcAndDealOutcome(sim, target, spell.OutcomeAlwaysHit)
		},
	})

	warrior.RegisterAura(core.Aura{
		Label:    "Deep Wounds Talent",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			n := len(warrior.Env.AllUnits)
			if len(warrior.dwLastCritTime) != n {
				warrior.dwLastCritTime = make([]time.Duration, n)
				warrior.dwLastChunk = make([]float64, n)
				warrior.dwLastRetainedTick = make([]time.Duration, n)
			}
			for i := range warrior.dwLastCritTime {
				warrior.dwLastCritTime[i] = dwNever
				warrior.dwLastChunk[i] = 0
				warrior.dwLastRetainedTick[i] = dwNever
			}
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell.ProcMask.Matches(core.ProcMaskEmpty) || !spell.SpellSchool.Matches(core.SpellSchoolPhysical) {
				return
			}
			if result.Outcome.Matches(core.OutcomeCrit) {
				warrior.procDeepWounds(sim, result.Target, spell.IsOH())
			}
		},
	})
}

func (warrior *Warrior) procDeepWounds(sim *core.Simulation, target *core.Unit, isOh bool) {
	dot := warrior.DeepWounds.Dot(target)
	idx := target.UnitIndex

	critTime := sim.CurrentTime
	baseAtCrit := core.TernaryFloat64(dot.IsActive(), dot.SnapshotBaseDamage, 0)

	attackTable := warrior.AttackTables[target.UnitIndex]
	var awd float64
	if isOh {
		adm := warrior.AutoAttacks.OHAuto().AttackerDamageMultiplier(attackTable)
		tdm := warrior.AutoAttacks.OHAuto().TargetDamageMultiplier(attackTable, false)
		awd = ((warrior.AutoAttacks.OH().CalculateAverageWeaponDamage(dot.Spell.MeleeAttackPower()) * 0.5) + dot.Spell.BonusWeaponDamage()) * adm * tdm
	} else { // MH, Ranged (e.g. Thunder Clap)
		adm := warrior.AutoAttacks.MHAuto().AttackerDamageMultiplier(attackTable)
		tdm := warrior.AutoAttacks.MHAuto().TargetDamageMultiplier(attackTable, false)
		awd = (warrior.AutoAttacks.MH().CalculateAverageWeaponDamage(dot.Spell.MeleeAttackPower()) + dot.Spell.BonusWeaponDamage()) * adm * tdm
	}
	newDamage := awd * 0.16 * float64(warrior.Talents.DeepWounds)

	// Munch is decided HERE, at crit time, in crit order -- so the gap is always >= 0.
	// (Deciding it at application time is unsafe now that the delay is random: two
	// applications can resolve out of crit order, giving a bogus NEGATIVE gap that the
	// chance curve reads as "~0ms apart" -> ~100% munch, which massively over-munches.)
	// gap==0 (e.g. Whirlwind's MH+OH, truly simultaneous) always collapses; otherwise
	// roll the measured single-lobe curve (50% at ~80ms, ~0 by ~150ms). Window 0 = off.
	gap := critTime - warrior.dwLastCritTime[idx]
	munch := gap == 0
	if !munch && deepWoundsMunchWindow > 0 && gap < deepWoundsMunchWindow {
		munch = sim.RandomFloat("Deep Wounds Munch") < deepWoundsMunchChance(gap)
	}
	munchedChunk := warrior.dwLastChunk[idx]
	warrior.dwLastCritTime[idx] = critTime
	warrior.dwLastChunk[idx] = newDamage

	// Server-side application delay, sampled uniformly in [min,max] per application.
	appDelay := DeepWoundsApplicationDelayMin + time.Duration(sim.RandomFloat("Deep Wounds Application Delay")*float64(DeepWoundsApplicationDelayMax-DeepWoundsApplicationDelayMin))

	core.StartDelayedAction(sim, core.DelayedActionOptions{
		DoAt: critTime + appDelay,
		OnAction: func(sim *core.Simulation) {
			outstanding := core.TernaryFloat64(dot.IsActive(), dot.SnapshotBaseDamage*float64(dot.NumberOfTicks-dot.TickCount), 0)

			// Apply the munch decided at crit time: drop the earlier crit's chunk.
			if munch {
				outstanding -= munchedChunk
				if outstanding < 0 {
					outstanding = 0
				}
			}

			// Vomit: a tick that fires between the crit and this application is RETAINED
			// in the bank -- its damage was dealt, but the delayed write restores the
			// pre-tick snapshot, so it is never subtracted. DETERMINISTIC, and the window
			// is EXACTLY this application's crit->application delay (appDelay), so it now
			// varies per application with the sampled 160-360ms delay.
			// Confirmed by controlled Dwtest logs: a crit landing just BEFORE a tick (so
			// its delayed application lands on/after the tick) always retains it;
			// a crit landing AFTER the tick never does. Each tick is retained at most once.
			if dot.IsActive() {
				lastTick := dot.NextTickAt() - dot.TickPeriod()
				if lastTick > critTime && lastTick > warrior.dwLastRetainedTick[idx] {
					outstanding += baseAtCrit
					warrior.dwLastRetainedTick[idx] = lastTick
				}
			}

			dot.SnapshotBaseDamage = (outstanding + newDamage) / float64(dot.NumberOfTicks)
			dot.SnapshotAttackerMultiplier = 1
			warrior.DeepWounds.Cast(sim, target)
		},
	})
}
