package warrior

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Warmane Deep Wounds: a read/write race on the damage bank.
//
//	crit ── wait for the next batch step (0..~160ms; 0 for Bloodthirst/Whirlwind, whose damage is on a step)
//	     └─ READ:  bank = what is left + this crit's chunk
//	        └─ Delay Moment (160ms) ─ WRITE: install that value, restart the 1s tick timer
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
	warrior.dwSteps = warrior.dwSteps[:0]
}

// dwNextStep returns the first batch step at or after x. The clock starts at the per-iteration random phase and
// each step is T + U(-a, a) after the previous one (a = drift*sqrt(3), i.e. SD = drift), generated lazily. Steps
// are only queried at or after the current time, so older ones are pruned. Drift 0 = the exact grid.
func (warrior *Warrior) dwNextStep(sim *core.Simulation, x time.Duration) time.Duration {
	T := warrior.dw.T
	if T <= 0 {
		return x
	}
	if warrior.dw.S <= 0 {
		return warrior.dwBatchTick(x)
	}
	a := float64(warrior.dw.S) * math.Sqrt(3)
	if len(warrior.dwSteps) == 0 {
		warrior.dwSteps = append(warrior.dwSteps, warrior.dwBatchPhase)
	}
	for warrior.dwSteps[len(warrior.dwSteps)-1] < x {
		step := max(time.Duration(float64(T)+(2*sim.RandomFloat("Deep Wounds Batch Drift")-1)*a), T/2)
		warrior.dwSteps = append(warrior.dwSteps, warrior.dwSteps[len(warrior.dwSteps)-1]+step)
	}
	i := sort.Search(len(warrior.dwSteps), func(i int) bool { return warrior.dwSteps[i] >= x })
	if drop := sort.Search(len(warrior.dwSteps), func(i int) bool { return warrior.dwSteps[i] >= sim.CurrentTime-T }); drop > 64 {
		warrior.dwSteps = append(warrior.dwSteps[:0], warrior.dwSteps[drop:]...)
		i -= drop
	}
	return warrior.dwSteps[i]
}

func (warrior *Warrior) procDeepWoundsWarmane(sim *core.Simulation, target *core.Unit, chunk float64) {
	warrior.dwCritSeq++
	seq := warrior.dwCritSeq
	critTime := sim.CurrentTime

	readAt := warrior.dwNextStep(sim, critTime)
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
