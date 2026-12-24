package core

import (
	"slices"
	"testing"
	"time"
)

func checkActive(t *testing.T, sim *Simulation, want ...int32) {
	t.Helper()
	var got []int32
	for _, unit := range sim.Encounter.ActiveTargetUnits {
		got = append(got, unit.Index)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Active targets are %v, expected %v", got, want)
	}
}

func TestTargetLeavesAndAppears(t *testing.T) {
	sim, fa, _ := setupTwoTargetSim()
	first, second := sim.Encounter.Targets[0], sim.Encounter.Targets[1]
	checkActive(t, sim, 0, 1)

	debuff := second.GetOrRegisterAura(Aura{Label: "Test Debuff", Duration: time.Minute})
	permanent := second.GetOrRegisterAura(Aura{Label: "Test Raid Debuff", Duration: NeverExpires})
	debuff.init(sim)
	debuff.Activate(sim)
	permanent.Activate(sim)
	fa.CurrentTarget = &second.Unit

	second.Leave(sim)
	checkActive(t, sim, 0)
	if fa.CurrentTarget != &first.Unit {
		t.Fatalf("Still attacking %s after it left", fa.CurrentTarget.Label)
	}
	if debuff.IsActive() || !permanent.IsActive() {
		t.Fatalf("Leaving should drop the debuffs (still up: %t) and keep the permanent ones (still up: %t)", debuff.IsActive(), permanent.IsActive())
	}
	if next := sim.Environment.NextTargetUnit(&first.Unit); next != &first.Unit {
		t.Fatalf("The next target of the only active one is %s", next.Label)
	}

	debuff.Activate(sim) // from something that was on its way
	second.Appear(sim)
	checkActive(t, sim, 0, 1)
	if debuff.IsActive() {
		t.Fatalf("A target should appear without debuffs")
	}
	if fa.CurrentTarget != &first.Unit {
		t.Fatalf("A target that appears should not become the current target by itself")
	}

	second.Leave(sim)
	sim.Cleanup()
	sim.Reset()
	checkActive(t, sim, 0, 1)
}

func TestTargetOutOfReachKeepsDebuffs(t *testing.T) {
	sim, fa, _ := setupTwoTargetSim()
	first, second := sim.Encounter.Targets[0], sim.Encounter.Targets[1]
	debuff := first.GetOrRegisterAura(Aura{Label: "Test Debuff", Duration: time.Minute})
	debuff.Activate(sim)

	first.SetInReach(sim, false)
	checkActive(t, sim, 1)
	if !debuff.IsActive() || !first.IsEnabled() {
		t.Fatalf("A target out of reach should keep fighting, with its debuffs")
	}
	if fa.CurrentTarget != &second.Unit {
		t.Fatalf("Still attacking %s while it is out of reach", fa.CurrentTarget.Label)
	}
	first.SetInReach(sim, true)
	checkActive(t, sim, 0, 1)
}

func TestTankStaysOnTargetOutOfReach(t *testing.T) {
	sim, fa, _ := setupTwoTargetSim()
	first := sim.Encounter.Targets[0]
	first.CurrentTarget = &fa.Unit

	first.SetInReach(sim, false)
	if fa.CurrentTarget != &first.Unit {
		t.Fatalf("The tank should stay on its target while it is out of reach")
	}
	first.SetInReach(sim, true)
	first.Leave(sim)
	if fa.CurrentTarget == &first.Unit {
		t.Fatalf("The tank should not stay on a target that is gone")
	}
}

func TestLastActiveTargetCantLeave(t *testing.T) {
	sim, _, _ := setupTwoTargetSim()
	sim.Encounter.Targets[1].Leave(sim)
	defer func() {
		if recover() == nil {
			t.Fatalf("The last active target left")
		}
	}()
	sim.Encounter.Targets[0].Leave(sim)
}
