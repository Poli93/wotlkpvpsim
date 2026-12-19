package core

import (
	"time"
)

// DefaultPing is the player's round trip to the server (ms) when SimOptions.ping_ms is unset.
const DefaultPing = 50 * time.Millisecond

// pingFromOptions maps SimOptions.ping_ms to the sim's ping: 0 = DefaultPing, negative = an explicit 0.
func pingFromOptions(options interface{ GetPingMs() int32 }) time.Duration {
	return batchMs(options.GetPingMs(), DefaultPing)
}

// Ping is the player's round trip to the server in this sim.
func (sim *Simulation) Ping() time.Duration {
	return sim.ping
}

// In-combat swap timing (sniffed on Warmane, feralSQW: idol swaps with the shift into Cat Form):
//   - The client sends an /equipset pressed with a shapeshift only once the shift has landed on
//     the client, so it reaches the server one round trip after the shift (HoldSwapsUntil).
//   - The server changes the gear on the next hostile batch step after the request arrives.
//   - The server then sends the swap's 1.5s GCD (Combat Swap) and the client starts that GCD
//     when the packet arrives, so the next spell reaches the server one round trip plus the swap
//     GCD after the swap. A swap made mid-GCD therefore does not ride the running GCD: it starts
//     a fresh one that usually ends later.
// A swap on a free GCD still costs Character.SwapGCD from the press.

// HoldSwapsUntil holds swaps pressed before t until t: the client sends them once a shapeshift
// pressed with them has landed on the client.
func (character *Character) HoldSwapsUntil(t time.Duration) {
	character.swapsHeldUntil = max(character.swapsHeldUntil, t)
}

// swapArrival is when a swap pressed now reaches the server.
func (character *Character) swapArrival(sim *Simulation) time.Duration {
	if sim.CurrentTime < 0 {
		return sim.CurrentTime
	}
	return max(sim.CurrentTime, character.swapsHeldUntil)
}

// SwapAppliesAt is when the server changes the gear for a swap pressed now: the next hostile batch
// step after the request arrives (the arrival itself without batching, and right away before the pull).
func (character *Character) SwapAppliesAt(sim *Simulation) time.Duration {
	arrival := character.swapArrival(sim)
	if sim.CurrentTime < 0 || !sim.HostileBatchingEnabled() {
		return arrival
	}
	return max(sim.NextHostileBatchStep(arrival), sim.CurrentTime)
}

// afterSwapApplies runs f when the server changes the gear for a swap pressed now (after the hits
// landing on that batch step) and returns that time and whether f was deferred.
func (character *Character) afterSwapApplies(sim *Simulation, f func(*Simulation)) (time.Duration, bool) {
	at := character.SwapAppliesAt(sim)
	if at <= sim.CurrentTime {
		f(sim)
		return sim.CurrentTime, false
	}
	if sim.HostileBatchingEnabled() {
		work := sim.hostileBatch.stepWork(sim, at)
		work.after = append(work.after, f)
	} else {
		StartDelayedAction(sim, DelayedActionOptions{DoAt: at, OnAction: f})
	}
	return at, true
}

// extendGCDForMidGCDSwap starts the GCD of a swap pressed mid-GCD, which the server applies at
// appliesAt: the next spell can reach the server one round trip plus the swap GCD later.
func (character *Character) extendGCDForMidGCDSwap(sim *Simulation, appliesAt time.Duration) {
	if sim.CurrentTime <= 0 {
		return
	}
	swapGCD := character.SwapGCD
	if swapGCD <= 0 {
		swapGCD = GCDDefault
	}
	if end := appliesAt + sim.Ping() + swapGCD; end > character.NextGCDAt() {
		character.SetGCDTimer(sim, end)
	}
}

// ExtendGCDForMidGCDSwap is extendGCDForMidGCDSwap for a swap pressed now (e.g. a feral idolweave
// with no idol to swap, which only resets the swing).
func (character *Character) ExtendGCDForMidGCDSwap(sim *Simulation) {
	character.extendGCDForMidGCDSwap(sim, character.SwapAppliesAt(sim))
}
