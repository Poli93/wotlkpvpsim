package core

import (
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

func newBatchTestSim(opts *proto.SimOptions) *Simulation {
	sim := &Simulation{hostileBatch: newHostileBatch(opts, 1234)}
	sim.hostileBatch.reset()
	return sim
}

func TestHostileBatchDisabled(t *testing.T) {
	sim := newBatchTestSim(&proto.SimOptions{DisableHostileBatching: true})
	if sim.HostileBatchingEnabled() {
		t.Fatal("batching should be off")
	}
	for _, x := range []time.Duration{0, 37 * time.Millisecond, 5 * time.Second} {
		if got := sim.NextHostileBatchStep(x); got != x {
			t.Fatalf("disabled: NextHostileBatchStep(%v) = %v, want %v", x, got, x)
		}
	}
}

func TestHostileBatchExactGrid(t *testing.T) {
	sim := newBatchTestSim(&proto.SimOptions{BatchPeriodMs: 200, BatchDriftMs: -1})
	phase := sim.hostileBatch.phase
	if phase < 0 || phase >= 200*time.Millisecond {
		t.Fatalf("phase %v outside [0, 200ms)", phase)
	}
	for x := time.Duration(0); x < 3*time.Second; x += 7 * time.Millisecond {
		step := sim.NextHostileBatchStep(x)
		if step < x || step-x >= 200*time.Millisecond {
			t.Fatalf("step %v for %v is not within one period after it", step, x)
		}
		if (step-phase)%(200*time.Millisecond) != 0 {
			t.Fatalf("step %v is off the grid (phase %v)", step, phase)
		}
		if sim.NextHostileBatchStep(step) != step {
			t.Fatalf("a time on a step must resolve on that step")
		}
	}
	if sim.NextHostileBatchStep(-time.Second) != -time.Second {
		t.Fatalf("prepull times are not batched")
	}
}

func TestHostileBatchDriftingClock(t *testing.T) {
	sim := newBatchTestSim(&proto.SimOptions{}) // defaults: 200ms period, 10ms drift
	if !sim.HostileBatchingEnabled() {
		t.Fatal("batching should be on by default")
	}
	prev := time.Duration(-1)
	var sum time.Duration
	n := 0
	for x := time.Duration(0); x < 60*time.Second; x += time.Millisecond {
		sim.CurrentTime = x
		step := sim.NextHostileBatchStep(x)
		if step < x || step-x > 300*time.Millisecond {
			t.Fatalf("step %v for %v out of range", step, x)
		}
		if step != prev {
			if prev >= 0 {
				sum += step - prev
				n++
			}
			prev = step
		}
	}
	if mean := sum / time.Duration(n); mean < 195*time.Millisecond || mean > 205*time.Millisecond {
		t.Fatalf("mean step length %v, want ~200ms", mean)
	}
}
