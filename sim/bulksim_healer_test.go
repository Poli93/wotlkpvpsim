package sim

import (
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

// A healer's batch sim: the raid has the healer's heal-target dummies in party slots past the first
// party (cutting the raid to one party failed every healer batch with "Raid is full"), and the
// results are ranked by HPS.
func TestBulkSimHealer(t *testing.T) {
	s := loadPresetSettings(t, "HolyPaladin_p4")
	player := googleProto.Clone(s.GetPlayer()).(*proto.Player)
	player.Name = "Player"

	raid := core.SinglePlayerRaidProto(player, s.GetPartyBuffs(), s.GetRaidBuffs(), s.GetDebuffs())
	raid.Tanks = s.GetTanks()
	raid.TargetDummies = 9 // what the UI sets for healers
	for len(raid.Parties) < 5 {
		raid.Parties = append(raid.Parties, &proto.Party{})
	}

	// The equipped helm as the batch item: the result should be the same as the equipped gear.
	head := player.Equipment.Items[proto.ItemSlot_ItemSlotHead]
	result := core.RunBulkSim(&proto.BulkSimRequest{
		BaseSettings: &proto.RaidSimRequest{
			Raid:       raid,
			Encounter:  s.GetEncounter(),
			SimOptions: &proto.SimOptions{Iterations: 100, RandomSeed: 4242},
		},
		BulkSettings: &proto.BulkSettings{
			Items:              []*proto.ItemSpec{googleProto.Clone(head).(*proto.ItemSpec)},
			FastMode:           true,
			IterationsPerCombo: 100,
		},
	})
	if result.ErrorResult != "" {
		t.Fatalf("healer batch failed: %s", result.ErrorResult)
	}
	if !result.RankByHps {
		t.Errorf("a healer's batch should be ranked by HPS")
	}
	if len(result.Results) != 2 {
		t.Fatalf("got %d rows, want 2 (the helm and the equipped gear)", len(result.Results))
	}
	for i, row := range result.Results {
		if row.UnitMetrics.GetHps().GetAvg() <= 0 {
			t.Errorf("row %d has no HPS", i)
		}
		if len(row.ItemsAdded) > 0 && !row.SameAsEquipped {
			t.Errorf("the equipped helm as a batch item should be the same as the equipped gear")
		}
	}
}
