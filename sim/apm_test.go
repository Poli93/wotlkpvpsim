package sim

import (
	"os"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// APM counts the presses of the rotation (manual_casts on each action, summed into agent_casts). These run every
// spec report preset and check that every press lands on an action row, that auto attacks and procs never count,
// and that a next-swing ability counts its press, not its swing.

func manualCasts(action *proto.ActionMetrics) int32 {
	var n int32
	for _, t := range action.Targets {
		n += t.ManualCasts
	}
	return n
}

func TestApmPressesLandOnActionRows(t *testing.T) {
	entries, err := os.ReadDir("specreport_presets")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		t.Run(name, func(t *testing.T) {
			result := core.RunRaidSim(presetRaidSimRequest(t, name, 20))
			if result.ErrorResult != "" {
				t.Fatal(result.ErrorResult)
			}
			player := result.RaidMetrics.Parties[0].Players[0]

			var sum int32
			for _, action := range player.Actions {
				presses := manualCasts(action)
				sum += presses
				if action.Id.GetOtherId() == proto.OtherAction_OtherActionAttack || action.Id.GetOtherId() == proto.OtherAction_OtherActionShoot {
					if presses != 0 {
						t.Errorf("auto attack %s counts %d presses", action.Id, presses)
					}
				}
			}
			if sum != player.AgentCasts {
				t.Errorf("action rows hold %d presses, the unit counted %d", sum, player.AgentCasts)
			}

			apm, _ := core.SummarizeUnitActivity(player, 20, result.AvgIterationDuration)
			if apm < 10 || apm > 150 {
				t.Errorf("APM %.1f is out of any sane range", apm)
			}
		})
	}
}

// Heroic Strike's press is the queue (tag 1); the swing that hits (tag 0) is no press.
func TestApmCountsHeroicStrikeOncePerQueue(t *testing.T) {
	result := core.RunRaidSim(presetRaidSimRequest(t, "FuryWarrior_p4", 20))
	if result.ErrorResult != "" {
		t.Fatal(result.ErrorResult)
	}
	var queued, swung int32
	for _, action := range result.RaidMetrics.Parties[0].Players[0].Actions {
		if action.Id.GetSpellId() != 47450 {
			continue
		}
		switch action.Id.Tag {
		case 0:
			swung += manualCasts(action)
		case 1:
			queued += manualCasts(action)
		}
	}
	if queued == 0 || swung != 0 {
		t.Errorf("Heroic Strike presses: queue %d, swing %d; want the queue above 0 and the swing 0", queued, swung)
	}
}
