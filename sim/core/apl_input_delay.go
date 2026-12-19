package core

import (
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// Input Delay models a player who can only queue the spell that goes off at a GCD end. A GCD
// spell the rotation picks at any other moment, because it waited for Energy, a cooldown, a
// proc or a timer, goes off one Input Delay later: the rotation looks again then and acts on
// what it sees, without a second delay. A Cast Spell marked Never Queued (a shapeshift) waits
// out the delay even at a GCD end. Off-GCD spells (Tiger's Fury, Maul) are never held back.
// With an Input Delay of 0 (every spec but feral by default) none of this runs.

// noteQueuePoint records when the GCD or cast an action just started (or extended) ends: the
// spell the rotation picks right then was queued, so it goes off on time. gcdAt and castEnd are
// the GCD and cast ends from before the action; the idle poll's short GCD pause isn't a GCD.
func (apl *APLRotation) noteQueuePoint(sim *Simulation, gcdAt time.Duration, castEnd time.Duration) {
	unit := apl.unit
	if unit.GCD.ReadyAt() == gcdAt && unit.Hardcast.Expires == castEnd {
		return
	}
	if end := max(unit.GCD.ReadyAt(), unit.Hardcast.Expires); end > sim.CurrentTime {
		apl.queueAt = end
	}
}

// atQueuePoint reports whether a GCD or cast the rotation started ends right now (or the fight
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

// InputDelayHolds reports whether the Input Delay holds back a spell the rotation wants to cast
// now, and if so starts the delay. usesGCD: the spell triggers the GCD; neverQueued: it can't
// be queued at a GCD end either. Hardcoded rotations call it before casting.
func (apl *APLRotation) InputDelayHolds(sim *Simulation, usesGCD bool, neverQueued bool) bool {
	delay := apl.unit.InputDelay
	if delay <= 0 || apl.reacting || sim.CurrentTime < 0 {
		return false
	}
	if !usesGCD && !neverQueued {
		return false
	}
	if apl.reactAt > sim.CurrentTime {
		// Already waiting out the delay for a spell above this one.
		return true
	}
	if !neverQueued && apl.atQueuePoint(sim) {
		return false
	}
	apl.reactAt = sim.CurrentTime + delay
	if sim.Log != nil {
		apl.unit.Log(sim, "Input Delay: acting in %s", delay)
	}
	return true
}

func (apl *APLRotation) inputDelayHoldsAction(sim *Simulation, action *APLAction) bool {
	if !action.delayKnown {
		action.delayKnown = true
		if len(action.impl.GetInnerActions()) == 0 {
			for _, spell := range action.GetAllSpells() {
				if spell.DefaultCast.GCD > 0 {
					action.usesGCD = true
				}
			}
		}
	}
	neverQueued := false
	if impl, ok := action.impl.(*APLActionCastSpell); ok {
		neverQueued = impl.neverQueued
	}
	if !action.usesGCD && !neverQueued {
		return false
	}
	return apl.inputDelayHolds(sim, action.usesGCD, neverQueued)
}

func (apl *APLRotation) inputDelayHolds(sim *Simulation, usesGCD bool, neverQueued bool) bool {
	if !apl.inLoop {
		return false
	}
	return apl.InputDelayHolds(sim, usesGCD, neverQueued)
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
		apl.reactAt = 0
	}
	if apl.reactAt > sim.CurrentTime {
		return apl.reactAt
	}
	return 0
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
