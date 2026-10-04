package sim

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// Behavioral tests for core movement (sim/core/movement.go) driven through the APL
// Move / Move Duration actions.

func aplConst(val string) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_Const{Const: &proto.APLValueConst{Val: val}}}
}

func aplAnd(vals ...*proto.APLValue) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_And{And: &proto.APLValueAnd{Vals: vals}}}
}

func aplNot(val *proto.APLValue) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_Not{Not: &proto.APLValueNot{Val: val}}}
}

func aplTimeCmp(op proto.APLValueCompare_ComparisonOperator, seconds float64) *proto.APLValue {
	return &proto.APLValue{Value: &proto.APLValue_Cmp{Cmp: &proto.APLValueCompare{
		Op:  op,
		Lhs: &proto.APLValue{Value: &proto.APLValue_CurrentTime{CurrentTime: &proto.APLValueCurrentTime{}}},
		Rhs: aplConst(fmt.Sprintf("%gs", seconds)),
	}}}
}

func aplTimeBetween(from, to float64) *proto.APLValue {
	return aplAnd(
		aplTimeCmp(proto.APLValueCompare_OpGe, from),
		aplTimeCmp(proto.APLValueCompare_OpLt, to))
}

func aplMove(yards float64, condition *proto.APLValue) *proto.APLListItem {
	return &proto.APLListItem{Action: &proto.APLAction{
		Condition: condition,
		Action:    &proto.APLAction_Move{Move: &proto.APLActionMove{RangeFromTarget: aplConst(fmt.Sprintf("%g", yards))}},
	}}
}

type movementLogLine struct {
	time float64
	text string
}

var movementLogTimeRegex = regexp.MustCompile(`^\[(-?\d+\.\d+)\] (.*)$`)

func runMovementSim(t *testing.T, player *proto.Player, duration float64) []movementLogLine {
	t.Helper()

	result := core.RunRaidSim(&proto.RaidSimRequest{
		Raid:       core.SinglePlayerRaidProto(player, core.FullPartyBuffs, core.FullRaidBuffs, core.FullDebuffs),
		Encounter:  &proto.Encounter{Duration: duration, Targets: []*proto.Target{core.NewDefaultTarget()}},
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 101, IsTest: true, Debug: true},
	})
	if result.ErrorResult != "" {
		t.Fatalf("sim error: %s", result.ErrorResult)
	}

	var lines []movementLogLine
	for _, line := range strings.Split(result.Logs, "\n") {
		m := movementLogTimeRegex.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ts, _ := strconv.ParseFloat(m[1], 64)
		lines = append(lines, movementLogLine{time: ts, text: m[2]})
	}
	return lines
}

func logTimes(lines []movementLogLine, substr string) []float64 {
	var times []float64
	for _, line := range lines {
		if strings.Contains(line.text, substr) {
			times = append(times, line.time)
		}
	}
	return times
}

// A dual-wielding melee steps out to 10 yards and back. Auto attacks must stop the
// moment it leaves 5 yards and resume the moment it re-enters (not at the next APL
// evaluation), and only two movements (one per Move) may happen.
func TestMovementMeleeAutoAttackRange(t *testing.T) {
	player := &proto.Player{
		Name:          "Mover",
		Class:         proto.Class_ClassWarrior,
		Race:          proto.Race_RaceOrc,
		Equipment:     core.GetGearSet("../ui/warrior/gear_sets", "p1_fury").GearSet,
		TalentsString: "302023102331-305053000520310053120500351",
		Spec:          &proto.Player_Warrior{Warrior: &proto.Warrior{Options: &proto.Warrior_Options{StartingRage: 50}}},
		Rotation: &proto.APLRotation{
			Type: proto.APLRotation_TypeAPL,
			PriorityList: []*proto.APLListItem{
				aplMove(10, aplTimeBetween(10, 20)),
				aplMove(0, aplTimeCmp(proto.APLValueCompare_OpGe, 20)),
			},
		},
		DistanceFromTarget: 0,
		ReactionTimeMs:     100,
	}

	lines := runMovementSim(t, player, 40)
	swings := logTimes(lines, "Casting {OtherID: 3, Tag: ")

	if moves := len(logTimes(lines, "Aura gained: {OtherID: 18}")); moves != 2 {
		t.Fatalf("expected 2 movements, got %d", moves)
	}

	swingsBefore := 0
	firstSwingBack := -1.0
	for _, ts := range swings {
		switch {
		case ts < 10:
			swingsBefore++
		case ts > 10.80 && ts < 20.70:
			// Leaving melee range: Move(10) starts by 10.05s, 5 yards at 7 yd/s = 0.71s.
			t.Fatalf("melee swing at %.2fs while out of melee range", ts)
		case ts >= 20 && firstSwingBack < 0:
			firstSwingBack = ts
		}
	}

	if swingsBefore == 0 {
		t.Fatalf("expected melee swings before moving out")
	}
	// Move(0) starts by 20.05s and re-enters 5 yards 0.71s later. The swing timer has
	// long elapsed, so the first swing must land right at re-entry.
	if firstSwingBack < 20.70 || firstSwingBack > 20.80 {
		t.Fatalf("expected the first swing back right at melee re-entry (~20.71-20.77s), got %.2fs", firstSwingBack)
	}

	lastSwingOut := 0.0
	for _, ts := range swings {
		if ts < 20 {
			lastSwingOut = ts
		}
	}
	t.Logf("%d swings before 10s, last swing before re-entry at %.2fs, first swing back at %.2fs", swingsBefore, lastSwingOut, firstSwingBack)
}

// A caster spamming Shadow Bolt is told to keep moving between 10s and 20s. No hardcast
// may start while moving, the move may only start once the current cast finishes, and
// casting resumes afterwards.
func TestMovementBlocksHardcasts(t *testing.T) {
	player := &proto.Player{
		Name:          "Mover",
		Class:         proto.Class_ClassWarlock,
		Race:          proto.Race_RaceOrc,
		Equipment:     core.GetGearSet("../ui/warlock/gear_sets", "p4_destro").GearSet,
		TalentsString: "-03310030003-05203205210331051335230351",
		Spec: &proto.Player_Warlock{Warlock: &proto.Warlock{Options: &proto.Warlock_Options{
			Armor:  proto.Warlock_Options_FelArmor,
			Summon: proto.Warlock_Options_NoSummon,
		}}},
		Rotation: &proto.APLRotation{
			Type: proto.APLRotation_TypeAPL,
			PriorityList: []*proto.APLListItem{
				{Action: &proto.APLAction{
					Condition: aplAnd(
						aplTimeBetween(10, 20),
						aplNot(&proto.APLValue{Value: &proto.APLValue_UnitIsMoving{UnitIsMoving: &proto.APLValueUnitIsMoving{}}})),
					Action: &proto.APLAction_MoveDuration{MoveDuration: &proto.APLActionMoveDuration{Duration: aplConst("3s")}},
				}},
				{Action: &proto.APLAction{
					Action: &proto.APLAction_CastSpell{CastSpell: &proto.APLActionCastSpell{SpellId: &proto.ActionID{RawId: &proto.ActionID_SpellId{SpellId: 47809}}}},
				}},
			},
		},
		DistanceFromTarget: 30,
		ReactionTimeMs:     100,
	}

	lines := runMovementSim(t, player, 40)

	gained := logTimes(lines, "Aura gained: {OtherID: 18}")
	faded := logTimes(lines, "Aura faded: {OtherID: 18}")
	if len(gained) == 0 || len(gained) != len(faded) {
		t.Fatalf("expected matching movement start/end logs, got %d starts and %d ends", len(gained), len(faded))
	}

	bolts := logTimes(lines, "Casting {SpellID: 47809}")
	boltsBefore, boltsAfter := 0, 0
	for _, ts := range bolts {
		for i := range gained {
			if ts > gained[i] && ts < faded[i] {
				t.Fatalf("Shadow Bolt cast started at %.2fs while moving (%.2fs - %.2fs)", ts, gained[i], faded[i])
			}
		}
		if ts < gained[0] {
			boltsBefore++
		}
		if ts >= faded[len(faded)-1] {
			boltsAfter++
		}
	}
	if boltsBefore == 0 || boltsAfter == 0 {
		t.Fatalf("expected Shadow Bolts before and after moving, got %d before and %d after", boltsBefore, boltsAfter)
	}

	// The first move must wait for the Shadow Bolt in progress at 10s to finish, i.e.
	// it starts exactly when a bolt completes.
	if completions := logTimes(lines, "Completed cast {SpellID: 47809}"); !containsTime(completions, gained[0]) {
		t.Fatalf("expected the first move (%.2fs) to start when a Shadow Bolt completes", gained[0])
	}

	t.Logf("moving %.2fs - %.2fs in %d moves; %d bolts before, %d after", gained[0], faded[len(faded)-1], len(gained), boltsBefore, boltsAfter)
}

func containsTime(times []float64, ts float64) bool {
	for _, x := range times {
		if x == ts {
			return true
		}
	}
	return false
}
