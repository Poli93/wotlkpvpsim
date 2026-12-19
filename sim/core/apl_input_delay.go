package core

import (
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// Input Delay models a player pressing keys on Warmane, where nothing is queued at a GCD end
// (sniffed: the client holds back presses during its GCD and the server rejects any that arrive
// early). A GCD spell the rotation picks goes off one Input Delay later (drawn per press between
// the min and max, sniffed 63-150 ms medians at a GCD end), whether it waited for
// the GCD, Energy, a cooldown or a timer: the rotation looks again then and acts on what it
// sees, without a second delay. If the spell only became castable through something the client
// learns from the server (an energize like Tiger's Fury, rage from a hit, a proc like
// Clearcasting), the client sees it one Ping later, so it goes off Ping + Input Delay after that
// event (sniffed: Tiger's Fury -> Shred ~ round trip + 140 ms). A spell queued behind a hard cast
// (the Warmane spell queue) and the opener go off on time, and off-GCD spells (Tiger's Fury,
// Maul) are never held back. With an Input Delay of 0 (every spec but feral by default) none of
// this runs.

// noteQueuePoint records when a hard cast an action just started ends: the spell the rotation
// picks right then is queued behind it by the server, so it goes off on time.
func (apl *APLRotation) noteQueuePoint(sim *Simulation, castEnd time.Duration) {
	if end := apl.unit.Hardcast.Expires; end != castEnd && end > sim.CurrentTime {
		apl.queueAt = end
	}
}

// atQueuePoint reports whether a hard cast the rotation started ends right now (or the fight
// starts, which the player plans for).
func (apl *APLRotation) atQueuePoint(sim *Simulation) bool {
	return sim.CurrentTime == apl.queueAt || sim.CurrentTime == 0
}

// InputDelayPending reports whether the rotation is waiting out an Input Delay.
func (apl *APLRotation) InputDelayPending(sim *Simulation) bool {
	return apl.reactAt > sim.CurrentTime
}

// InputDelayEndsAt is when the Input Delay the rotation is waiting out ends (0 or the past: none).
func (apl *APLRotation) InputDelayEndsAt() time.Duration {
	return apl.reactAt
}

// InputDelayStartedAt is when the rotation started the Input Delay it is waiting out.
func (apl *APLRotation) InputDelayStartedAt() time.Duration {
	return apl.reactStartedAt
}

// drawInputDelay is the delay of one press: uniform between InputDelayMin and InputDelayMax.
func (unit *Unit) drawInputDelay(sim *Simulation) time.Duration {
	lo, hi := unit.InputDelayMin, unit.InputDelayMax
	if hi <= lo {
		return unit.InputDelay
	}
	return lo + time.Duration(sim.RandomFloat("Input Delay")*float64(hi-lo))
}

// reactionDelay is the reaction time of APL conditions with reaction time. With an Input Delay
// (feral) the aura reaches the client one Ping after the server applies it.
func (unit *Unit) reactionDelay(sim *Simulation) time.Duration {
	if unit.InputDelay > 0 {
		return unit.ReactionTime + sim.Ping()
	}
	return unit.ReactionTime
}

// InputDelayHolds reports whether the Input Delay holds back the spell the rotation wants to
// cast now, and if so starts the delay. Only spells that trigger the GCD are held. Hardcoded
// rotations call it before casting.
func (apl *APLRotation) InputDelayHolds(sim *Simulation, spell *Spell) bool {
	if apl.unit.InputDelay <= 0 || sim.CurrentTime < 0 || spell == nil || spell.DefaultCast.GCD <= 0 {
		return false
	}
	if apl.reactAt > sim.CurrentTime {
		// Already waiting out the delay for a spell above this one.
		return true
	}
	seenAt := apl.unit.clientSeesCastableAt(sim, spell)
	if seenAt <= sim.CurrentTime && (apl.reacting || apl.atQueuePoint(sim)) {
		return false
	}
	apl.reactAt = max(sim.CurrentTime, seenAt) + apl.unit.drawInputDelay(sim)
	apl.reactStartedAt = sim.CurrentTime
	if sim.Log != nil {
		apl.unit.Log(sim, "Input Delay: acting in %s", apl.reactAt-sim.CurrentTime)
	}
	return true
}

func (apl *APLRotation) inputDelayHoldsAction(sim *Simulation, action *APLAction) bool {
	if !action.delayKnown {
		action.delayKnown = true
		if len(action.impl.GetInnerActions()) == 0 {
			for _, spell := range action.GetAllSpells() {
				if spell.DefaultCast.GCD > 0 {
					action.delaySpell = spell
					break
				}
			}
		}
	}
	if action.delaySpell == nil || !apl.inLoop {
		return false
	}
	return apl.InputDelayHolds(sim, action.delaySpell)
}

// startLook marks a look at or after the end of an Input Delay: it acts without a further delay.
func (apl *APLRotation) startLook(sim *Simulation) {
	apl.reacting = apl.reactAt > 0 && sim.CurrentTime >= apl.reactAt
}

// endLook clears a finished Input Delay, and returns when the rotation should look next while
// the GCD is free: at the end of a delay it started, or 0 for the usual idle poll.
func (apl *APLRotation) endLook(sim *Simulation) time.Duration {
	if apl.reacting {
		apl.reacting = false
		if apl.reactAt <= sim.CurrentTime {
			apl.reactAt = 0
		}
	}
	if apl.reactAt > sim.CurrentTime {
		return apl.reactAt
	}
	return 0
}

// A resource gain the client only learns about from the server (not the regen it predicts).
type serverGain struct {
	at     time.Duration
	amount float64
}

// noteServerGain records a gain of Energy or Rage from the server (an energize, rage from a
// hit), for the Input Delay. Gains older than one Ping are dropped: the client knows them.
func (unit *Unit) noteServerGain(sim *Simulation, gains *[]serverGain, amount float64) {
	if unit.InputDelay <= 0 || amount <= 0 || sim.CurrentTime < 0 {
		return
	}
	cut := sim.CurrentTime - sim.Ping()
	kept := (*gains)[:0]
	for _, g := range *gains {
		if g.at > cut {
			kept = append(kept, g)
		}
	}
	*gains = append(kept, serverGain{at: sim.CurrentTime, amount: amount})
}

// clientSeesCastableAt is when the client can know the spell is castable: now, or one Ping after
// the most recent server event it needs (a resource gain the spell couldn't pay for without, or a
// proc checked by ServerEventChecks).
func (unit *Unit) clientSeesCastableAt(sim *Simulation, spell *Spell) time.Duration {
	ping := sim.Ping()
	if ping <= 0 {
		return sim.CurrentTime
	}
	seen := sim.CurrentTime
	cost := spell.ApplyCostModifiers(spell.DefaultCast.Cost)
	switch spell.Cost.(type) {
	case *EnergyCost:
		if at, ok := enablingGain(unit.serverEnergyGains, unit.CurrentEnergy(), cost, sim.CurrentTime-ping); ok {
			seen = max(seen, at+ping)
		}
	case *RageCost:
		if at, ok := enablingGain(unit.serverRageGains, unit.CurrentRage(), cost, sim.CurrentTime-ping); ok {
			seen = max(seen, at+ping)
		}
	}
	for _, check := range unit.ServerEventChecks {
		if at, ok := check(sim, spell); ok && at > sim.CurrentTime-ping {
			seen = max(seen, at+ping)
		}
	}
	return seen
}

// enablingGain finds the gain after `since` that made `cost` affordable: taking the newest gains
// away one by one, the one without which `current` no longer covers the cost.
func enablingGain(gains []serverGain, current float64, cost float64, since time.Duration) (time.Duration, bool) {
	for i := len(gains) - 1; i >= 0 && gains[i].at > since; i-- {
		current -= gains[i].amount
		if current < cost-1e-9 {
			return gains[i].at, true
		}
	}
	return 0, false
}

type APLValueInputDelay struct {
	DefaultAPLValueImpl
	unit *Unit
}

func (rot *APLRotation) newValueInputDelay(_ *proto.APLValueInputDelay) APLValue {
	return &APLValueInputDelay{unit: rot.unit}
}
func (value *APLValueInputDelay) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueInputDelay) GetDuration(*Simulation) time.Duration {
	return value.unit.InputDelay
}
func (value *APLValueInputDelay) String() string {
	return "Input Delay()"
}
