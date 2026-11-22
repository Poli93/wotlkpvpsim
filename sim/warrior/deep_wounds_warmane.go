package warrior

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Warmane Deep Wounds: a read/write race on the damage bank.
//
//	crit ── wait for the next batch step (0..~200ms for a white swing; 0 for Bloodthirst/Whirlwind, whose hit
//	     │   itself lands on a step through the sim-wide hostile batch, core/hostile_batch.go)
//	     └─ READ:  bank = what is left + this crit's chunk
//	        └─ Delay Moment (150ms) ─ WRITE: install that value, restart the 1s tick timer
//
// Nothing is special-cased; both bugs follow from READ and WRITE being apart:
//   - VOMIT: a tick between READ and WRITE is dealt, then the WRITE restores the pre-tick bank, so the tick is
//     paid out and kept. Measured: vomit iff the tick lands after the crit's batch step (Trauma timestamp) and
//     before the refresh (19/19 controlled refreshes; 14.9k-refresh ledger; read-at-crit ruled out).
//   - MUNCH: crits that READ on the same batch step start from the same bank; their writes land together in
//     crit order and the last one wins, so the earlier crit's chunk is lost. Measured: 46/46 lined-up
//     dual-wield double crits and the controlled two-crit case kept only one chunk.
//
// Same rule for white swings and abilities: measured from the cast, Bloodthirst's crit -> refresh delay equals a
// white swing's (mean 253 vs 254ms, p1 167/168, p99 350/350). Lined-up off-hand swings resolve with the main hand
// on Warmane (only their combat-log line is ~200ms late), so no off-hand delay is modeled.
// Structure mirrors AzerothCore's blizzlike munching (Unit::CastDelayedSpellWithPeriodicAmount + AuraMunchingQueue).

// One WRITE waiting on the queue: the bank value computed at its READ.
type dwPendingWrite struct {
	seq   int64   // crit order; the last write of an update wins
	value float64 // total bank to install (bank at READ + this crit's chunk)
}

// Per-target write queue: exec time -> the writes serviced in that update.
type dwTargetQueue map[time.Duration][]dwPendingWrite

func (warrior *Warrior) resetDWQueues() {
	n := len(warrior.Env.AllUnits)
	if len(warrior.dwQueues) != n {
		warrior.dwQueues = make([]dwTargetQueue, n)
	}
	for i := range warrior.dwQueues {
		warrior.dwQueues[i] = make(dwTargetQueue)
	}
}

func (warrior *Warrior) procDeepWoundsWarmane(sim *core.Simulation, target *core.Unit, chunk float64) {
	// Writes of one update are applied in the order the critting hits were launched (the last one wins), not the
	// order their procs ran: a batched Heroic Strike's proc runs when it lands, but it was launched with the
	// main-hand swing, before an off-hand swing at the same moment.
	seq := sim.HitSequence()
	if seq == 0 {
		warrior.dwCritSeq++
		seq = warrior.dwCritSeq
	}
	critTime := sim.CurrentTime

	// With hostile batching off this is the crit itself: no batch, so no munch.
	readAt := sim.NextHostileBatchStep(critTime)
	writeAt := readAt + warrior.dw.D

	doRead := func(sim *core.Simulation) {
		dot := warrior.DeepWounds.Dot(target)
		bank := 0.0
		if dot.IsActive() {
			bank = dot.SnapshotBaseDamage * float64(dot.NumberOfTicks-dot.TickCount)
		}
		warrior.dwQueueWrite(sim, target, writeAt, dwPendingWrite{seq: seq, value: bank + chunk})
	}

	if readAt <= critTime {
		doRead(sim)
	} else {
		core.StartDelayedAction(sim, core.DelayedActionOptions{DoAt: readAt, OnAction: doRead})
	}
}

func (warrior *Warrior) dwQueueWrite(sim *core.Simulation, target *core.Unit, at time.Duration, w dwPendingWrite) {
	queue := warrior.dwQueues[target.UnitIndex]
	pending, exists := queue[at]
	queue[at] = append(pending, w)
	if exists {
		return
	}
	core.StartDelayedAction(sim, core.DelayedActionOptions{
		DoAt: at,
		OnAction: func(sim *core.Simulation) {
			warrior.dwExecuteWrites(sim, target, at)
		},
	})
}

// dwExecuteWrites services every WRITE due in this update in crit order: each installs the value from its own
// READ, so the last one wins (munch) and the log shows one refresh.
func (warrior *Warrior) dwExecuteWrites(sim *core.Simulation, target *core.Unit, at time.Duration) {
	queue := warrior.dwQueues[target.UnitIndex]
	writes := queue[at]
	delete(queue, at)
	final := slices.MaxFunc(writes, func(a, b dwPendingWrite) int { return int(a.seq - b.seq) })

	dot := warrior.DeepWounds.Dot(target)
	dot.SnapshotBaseDamage = final.value / float64(dot.NumberOfTicks)
	dot.SnapshotAttackerMultiplier = 1
	warrior.DeepWounds.Cast(sim, target) // ApplyOrReset: the tick timer restarts from this write
}
