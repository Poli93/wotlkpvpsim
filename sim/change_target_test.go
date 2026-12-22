package sim

import (
	"strconv"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// A target swap must happen at the time its condition asks for, even in the middle of a GCD,
// and later casts must go to the new target.
func TestChangeTargetTiming(t *testing.T) {
	currentTime := &proto.APLValue{Value: &proto.APLValue_CurrentTime{CurrentTime: &proto.APLValueCurrentTime{}}}
	remainingTime := &proto.APLValue{Value: &proto.APLValue_RemainingTime{RemainingTime: &proto.APLValueRemainingTime{}}}
	cmp := func(lhs *proto.APLValue, op proto.APLValueCompare_ComparisonOperator, val string) *proto.APLValue {
		return &proto.APLValue{Value: &proto.APLValue_Cmp{Cmp: &proto.APLValueCompare{Op: op, Lhs: lhs, Rhs: aplConst(val)}}}
	}

	// Sinister Strike every second from the pull with energy to spare early on, so these times
	// are inside a GCD.
	for _, tc := range []struct {
		name      string
		condition *proto.APLValue
		want      float64
	}{
		{"== mid-GCD", cmp(currentTime, proto.APLValueCompare_OpEq, "1.53s"), 1.53},
		{">= mid-GCD", cmp(currentTime, proto.APLValueCompare_OpGe, "1.53s"), 1.53},
		{"== without a unit", cmp(currentTime, proto.APLValueCompare_OpEq, "12"), 12},
		{"remaining time ==", cmp(remainingTime, proto.APLValueCompare_OpEq, "12.34s"), 17.66},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sinisterStrike := &proto.ActionID{RawId: &proto.ActionID_SpellId{SpellId: 48638}}
			player := &proto.Player{
				Name:          "Swapper",
				Class:         proto.Class_ClassRogue,
				Race:          proto.Race_RaceHuman,
				Equipment:     core.GetGearSet("../ui/rogue/gear_sets", "p1_combat").GearSet,
				TalentsString: "00532000523-0252051050035010223100501251",
				Spec:          &proto.Player_Rogue{Rogue: &proto.Rogue{Options: &proto.Rogue_Options{}}},
				Rotation: &proto.APLRotation{
					Type: proto.APLRotation_TypeAPL,
					PriorityList: []*proto.APLListItem{
						{Action: &proto.APLAction{
							Condition: tc.condition,
							Action: &proto.APLAction_ChangeTarget{ChangeTarget: &proto.APLActionChangeTarget{
								NewTarget: &proto.UnitReference{Type: proto.UnitReference_Target, Index: 1},
							}},
						}},
						{Action: &proto.APLAction{Action: &proto.APLAction_CastSpell{CastSpell: &proto.APLActionCastSpell{SpellId: sinisterStrike}}}},
					},
				},
				ReactionTimeMs: 100,
			}
			result := core.RunRaidSim(&proto.RaidSimRequest{
				Raid:       core.SinglePlayerRaidProto(player, core.FullPartyBuffs, core.FullRaidBuffs, core.FullDebuffs),
				Encounter:  &proto.Encounter{Duration: 30, Targets: []*proto.Target{core.NewDefaultTarget(), core.NewDefaultTarget()}},
				SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 101, IsTest: true, Debug: true},
			})
			if result.ErrorResult != "" {
				t.Fatalf("sim error: %s", result.ErrorResult)
			}

			swappedAt := -1.0
			hits := [2]int{}
			for _, rawLine := range strings.Split(result.Logs, "\n") {
				m := movementLogTimeRegex.FindStringSubmatch(rawLine)
				if m == nil {
					continue
				}
				ts, _ := strconv.ParseFloat(m[1], 64)
				line := movementLogLine{time: ts, text: m[2]}
				if strings.Contains(line.text, "Changing target to") {
					if swappedAt >= 0 {
						t.Fatalf("swapped more than once")
					}
					swappedAt = line.time
				}
				// White hits have no travel or batching, so they show the target right away.
				if !strings.Contains(line.text, "OtherID: 3") || strings.Contains(line.text, "DEBUG") {
					continue
				}
				if strings.Contains(line.text, "[Target 1]") && !strings.HasPrefix(line.text, "[Target") {
					hits[0]++
					if swappedAt >= 0 && line.time > swappedAt {
						t.Errorf("white hit on the old target at %.2f, after the swap", line.time)
					}
				} else if strings.Contains(line.text, "[Target 2]") && !strings.HasPrefix(line.text, "[Target") {
					hits[1]++
				}
			}
			if swappedAt != tc.want {
				t.Errorf("swapped at %.2f, want %.2f", swappedAt, tc.want)
			}
			if hits[0] == 0 || hits[1] == 0 {
				t.Errorf("expected white hits on both targets, got %v", hits)
			}
		})
	}
}
