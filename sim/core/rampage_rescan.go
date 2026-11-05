package core

import (
	"time"

	"github.com/wowsims/wotlk/sim/core/stats"
)

// Warmane only re-checks an area aura's targets when the aura owner's rescan timer
// fires (TrinityCore's Aura::UpdateTargetMap, but every ~3 s instead of 500 ms).
// Measured with a packet capture: a 3000 ms timer that restarts without carrying the
// server-update overshoot, ~12 ms on average. A var so tools can compare against an
// instant rescan (the old always-on Rampage).
var WarmaneAreaAuraRescanPeriod = 3012 * time.Millisecond

// rampageRescan models the +5% melee crit of a LotP-providing druid while a Rampage
// warrior is also in the raid. LotP and Rampage don't stack, so in cat/bear the druid's
// own LotP keeps Rampage off it. Leaving form drops LotP at once, but Rampage only
// reaches the druid on the warrior's next rescan, 0-3 s later, while it's still in
// caster form. Re-entering form brings LotP back instantly and pushes Rampage off.
// Other raid members keep Rampage and are unaffected.
type rampageRescan struct {
	lotpAura    *Aura
	rampageAura *Aura
	unit        *Unit
	inForm      int32          // cat/bear form count; a cat->bear shift passes through 0 at one timestamp
	phase       time.Duration  // the warrior's rescan clock, random per iteration
	arrival     *PendingAction // Rampage landing on the next rescan after leaving form
}

func registerRampageRescanAura(character *Character) {
	critAura := func(label string, spellID int32, buildPhase CharacterBuildPhase) *Aura {
		return character.GetOrRegisterAura(Aura{
			Label:      label,
			ActionID:   ActionID{SpellID: spellID},
			Duration:   NeverExpires,
			BuildPhase: buildPhase,
			OnGain: func(_ *Aura, sim *Simulation) {
				character.AddStatDynamic(sim, stats.MeleeCrit, 5*CritRatingPerCritChance)
			},
			OnExpire: func(_ *Aura, sim *Simulation) {
				character.AddStatDynamic(sim, stats.MeleeCrit, -5*CritRatingPerCritChance)
			},
		})
	}
	r := &rampageRescan{
		// The druid starts in cat/bear, so only LotP counts in the character-stats snapshot.
		lotpAura:    critAura(LeaderOfThePackAuraLabel, 24932, CharacterBuildPhaseBuffs),
		rampageAura: critAura("Rampage", 29801, CharacterBuildPhaseNone),
		unit:        &character.Unit,
	}
	raid := character.Env.Raid
	raid.rampageRescans = append(raid.rampageRescans, r)
}

// Every providing druid starts in cat/bear form, so LotP begins active.
func (r *rampageRescan) reset(sim *Simulation) {
	r.cancelArrival(sim)
	r.inForm = 1
	r.phase = DurationFromSeconds(sim.RandomFloat("Rampage Rescan") * WarmaneAreaAuraRescanPeriod.Seconds())
	r.rampageAura.Deactivate(sim)
	r.lotpAura.Activate(sim)
}

func (r *rampageRescan) formChange(sim *Simulation, delta int32) {
	wasInForm := r.inForm > 0
	r.inForm = max(r.inForm+delta, 0)

	if !wasInForm && r.inForm > 0 {
		// The druid's own LotP is back and pushes Rampage off: the same 5% either way.
		r.cancelArrival(sim)
		r.rampageAura.Deactivate(sim)
		r.lotpAura.Activate(sim)
	} else if wasInForm && r.inForm == 0 {
		r.lotpAura.Deactivate(sim)
		r.arrival = StartDelayedAction(sim, DelayedActionOptions{
			DoAt: r.nextRescan(sim.CurrentTime),
			OnAction: func(sim *Simulation) {
				r.arrival = nil
				r.rampageAura.Activate(sim)
			},
		})
	}
}

// First rescan tick strictly after t.
func (r *rampageRescan) nextRescan(t time.Duration) time.Duration {
	if t < r.phase {
		return r.phase
	}
	return r.phase + ((t-r.phase)/WarmaneAreaAuraRescanPeriod+1)*WarmaneAreaAuraRescanPeriod
}

func (r *rampageRescan) cancelArrival(sim *Simulation) {
	if r.arrival != nil {
		r.arrival.Cancel(sim)
		r.arrival = nil
	}
}
