package sim

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

var comboPointLogRegex = regexp.MustCompile(`(Gained|Spent|Lost) (\d+) combo points`)

// Combo points stay on the target they were built on: after a swap no finisher can use them, even
// one cast on yourself. They are still there when swapping back, unless a point was added elsewhere.
func TestComboPointsStayOnTarget(t *testing.T) {
	cmpTime := func(op proto.APLValueCompare_ComparisonOperator, val string) *proto.APLValue {
		currentTime := &proto.APLValue{Value: &proto.APLValue_CurrentTime{CurrentTime: &proto.APLValueCurrentTime{}}}
		return &proto.APLValue{Value: &proto.APLValue_Cmp{Cmp: &proto.APLValueCompare{Op: op, Lhs: currentTime, Rhs: aplConst(val)}}}
	}
	swapTo := func(index int32, at string) *proto.APLListItem {
		return &proto.APLListItem{Action: &proto.APLAction{
			Condition: cmpTime(proto.APLValueCompare_OpEq, at),
			Action: &proto.APLAction_ChangeTarget{ChangeTarget: &proto.APLActionChangeTarget{
				NewTarget: &proto.UnitReference{Type: proto.UnitReference_Target, Index: index},
			}},
		}}
	}
	cast := func(spellID int32, condition *proto.APLValue) *proto.APLListItem {
		return &proto.APLListItem{Action: &proto.APLAction{
			Condition: condition,
			Action: &proto.APLAction_CastSpell{CastSpell: &proto.APLActionCastSpell{
				SpellId: &proto.ActionID{RawId: &proto.ActionID_SpellId{SpellId: spellID}},
			}},
		}}
	}

	rogue := func() *proto.Player {
		return &proto.Player{
			Class:         proto.Class_ClassRogue,
			Race:          proto.Race_RaceHuman,
			Equipment:     core.GetGearSet("../ui/rogue/gear_sets", "p1_combat").GearSet,
			TalentsString: "00532000523-0252051050035010223100501251",
			Spec:          &proto.Player_Rogue{Rogue: &proto.Rogue{Options: &proto.Rogue_Options{}}},
		}
	}
	feral := func() *proto.Player {
		return &proto.Player{
			Class:         proto.Class_ClassDruid,
			Race:          proto.Race_RaceTauren,
			Equipment:     core.GetGearSet("../ui/feral_druid/gear_sets", "p1").GearSet,
			TalentsString: "-503202132322010053120230310511-205503012",
			Spec:          &proto.Player_FeralDruid{FeralDruid: &proto.FeralDruid{Options: &proto.FeralDruid_Options{}}},
		}
	}

	for _, tc := range []struct {
		name              string
		player            func() *proto.Player
		builder, finisher int32
	}{
		{"Eviscerate", rogue, 48638, 48668},
		{"Rupture", rogue, 48638, 48672},
		{"Slice and Dice", rogue, 48638, 6774},
		{"Ferocious Bite", feral, 48572, 48577},
		{"Rip", feral, 48572, 49800},
		{"Savage Roar", feral, 48572, 52610},
	} {
		// Builds on target 1, swaps at 6s and only then may use the finisher. Returns the points
		// built before the swap, and the combo point events after it as (time, verb, amount).
		type event struct {
			time   float64
			verb   string
			amount int
		}
		run := func(t *testing.T, list ...*proto.APLListItem) (int, []event) {
			player := tc.player()
			player.Name = "Builder"
			player.Rotation = &proto.APLRotation{Type: proto.APLRotation_TypeAPL, PriorityList: list}
			result := core.RunRaidSim(&proto.RaidSimRequest{
				Raid:       core.SinglePlayerRaidProto(player, core.FullPartyBuffs, core.FullRaidBuffs, core.FullDebuffs),
				Encounter:  &proto.Encounter{Duration: 20, Targets: []*proto.Target{core.NewDefaultTarget(), core.NewDefaultTarget()}},
				SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 101, IsTest: true, Debug: true},
			})
			if result.ErrorResult != "" {
				t.Fatalf("sim error: %s", result.ErrorResult)
			}
			built := 0
			var after []event
			for _, line := range strings.Split(result.Logs, "\n") {
				ts, cp := movementLogTimeRegex.FindStringSubmatch(line), comboPointLogRegex.FindStringSubmatch(line)
				if ts == nil || cp == nil {
					continue
				}
				at, _ := strconv.ParseFloat(ts[1], 64)
				amount, _ := strconv.Atoi(cp[2])
				if at < 6 {
					built = min(built+amount, 5)
				} else {
					after = append(after, event{at, cp[1], amount})
				}
			}
			if built < 2 {
				t.Fatalf("expected at least 2 combo points before the swap, got %d", built)
			}
			return built, after
		}

		t.Run(tc.name+"/lost on building elsewhere", func(t *testing.T) {
			built, after := run(t,
				swapTo(1, "6s"),
				cast(tc.finisher, cmpTime(proto.APLValueCompare_OpGe, "6s")),
				cast(tc.builder, nil),
			)
			if len(after) < 3 || after[0].verb != "Lost" || after[0].amount != built || after[1].verb != "Gained" {
				t.Fatalf("expected %d points lost, then a new one, got %v", built, after)
			}
			gained := 0
			for _, e := range after[1:] {
				if e.verb == "Spent" {
					if e.amount != gained {
						t.Errorf("finisher used %d points, only %d were built on the new target", e.amount, gained)
					}
					return
				}
				gained += e.amount
			}
			t.Errorf("the finisher was never used: %v", after)
		})

		t.Run(tc.name+"/kept on swapping back", func(t *testing.T) {
			built, after := run(t,
				swapTo(1, "6s"),
				swapTo(0, "9s"),
				cast(tc.finisher, cmpTime(proto.APLValueCompare_OpGe, "6s")),
				cast(tc.builder, cmpTime(proto.APLValueCompare_OpLt, "6s")),
			)
			if len(after) == 0 || after[0].verb != "Spent" || after[0].amount != built || after[0].time < 9 {
				t.Errorf("expected the %d points to be used after swapping back at 9s, got %v", built, after)
			}
		})
	}
}
