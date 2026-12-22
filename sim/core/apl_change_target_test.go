package core

import (
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

func setupTwoTargetSim() (*Simulation, *FakeAgent, *APLRotation) {
	sim := NewSim(&proto.RaidSimRequest{
		SimOptions: &proto.SimOptions{RandomSeed: 100, DisableHostileBatching: true},
		Raid: &proto.Raid{
			Parties: []*proto.Party{{
				Players: []*proto.Player{{
					Name:      "Caster",
					Class:     proto.Class_ClassShaman,
					Consumes:  &proto.Consumes{},
					Buffs:     &proto.IndividualBuffs{},
					Spec:      &proto.Player_ElementalShaman{},
					Equipment: &proto.EquipmentSpec{},
				}},
				Buffs: &proto.PartyBuffs{},
			}},
		},
		Encounter: &proto.Encounter{
			Targets: []*proto.Target{
				{Name: "first", Level: 83, MobType: proto.MobType_MobTypeDemon},
				{Name: "second", Level: 83, MobType: proto.MobType_MobTypeDemon},
			},
			Duration: 180,
		},
	})
	sim.Reset()
	fa := sim.Raid.Parties[0].Players[0].(*FakeAgent)
	return sim, fa, &APLRotation{unit: &fa.Unit}
}

func targetRef(index int32) *proto.UnitReference {
	return &proto.UnitReference{Type: proto.UnitReference_Target, Index: index}
}

func TestChangeTargetSwitchesTarget(t *testing.T) {
	sim, fa, rot := setupTwoTargetSim()
	first, second := sim.Encounter.TargetUnits[0], sim.Encounter.TargetUnits[1]

	change := rot.newActionChangeTarget(&proto.APLActionChangeTarget{NewTarget: targetRef(1)})
	if !change.IsReady(sim) {
		t.Fatalf("Change Target should be ready while on another target")
	}
	change.Execute(sim)
	if fa.CurrentTarget != second {
		t.Fatalf("Current target is %s, expected %s", fa.CurrentTarget.Label, second.Label)
	}
	if change.IsReady(sim) {
		t.Fatalf("Change Target should not be ready once on the target")
	}

	fa.Character.reset(sim, fa)
	if fa.CurrentTarget != first {
		t.Fatalf("The next iteration should start on the first target")
	}
}

// The picker shows an unset target as "Current Target", so it must not make the unit target itself.
func TestChangeTargetWithoutTargetDoesNothing(t *testing.T) {
	sim, _, rot := setupTwoTargetSim()
	if rot.newActionChangeTarget(&proto.APLActionChangeTarget{}).IsReady(sim) {
		t.Fatalf("Change Target without a target should do nothing")
	}
}

func TestDotValuesFollowChangedTarget(t *testing.T) {
	sim, fa, rot := setupTwoTargetSim()
	first, second := sim.Encounter.TargetUnits[0], sim.Encounter.TargetUnits[1]
	spellID := &proto.ActionID{RawId: &proto.ActionID_SpellId{SpellId: 42}}

	active := rot.newValueDotIsActive(&proto.APLValueDotIsActive{SpellId: spellID})
	remaining := rot.newValueDotRemainingTime(&proto.APLValueDotRemainingTime{SpellId: spellID})
	activeOnFirst := rot.newValueDotIsActive(&proto.APLValueDotIsActive{SpellId: spellID, TargetUnit: targetRef(0)})

	expect := func(when string, wantActive bool, wantRemaining time.Duration) {
		t.Helper()
		if got := active.GetBool(sim); got != wantActive {
			t.Errorf("%s: Dot Is Active = %v, want %v", when, got, wantActive)
		}
		if got := remaining.GetDuration(sim); got != wantRemaining {
			t.Errorf("%s: Dot Remaining Time = %s, want %s", when, got, wantRemaining)
		}
		if !activeOnFirst.GetBool(sim) {
			t.Errorf("%s: the value with a fixed target should stay on that target", when)
		}
	}

	fa.Spell.Dot(first).Apply(sim)
	duration := fa.Spell.Dot(first).RemainingDuration(sim)
	expect("on the first target", true, duration)
	fa.CurrentTarget = second
	expect("on the second target", false, 0)
	fa.Spell.Dot(second).Apply(sim)
	expect("second target dotted", true, duration)
}
