package core

import (
	"context"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// A gear set prepared by the page (BulkSimRequest.candidates): versions of one gear set share its
// gearSet. With the fake sim a version is told apart by its head item, so each version here is its
// own head item.
type versionsFakeCandidate struct {
	item    stagesFakeItem
	gearSet int32
}

// Runs prepared candidates with the fake sim. candidates[i] wears head bulkTestHeadBase+i.
func runVersionsFake(t *testing.T, candidates []versionsFakeCandidate, iterations int32, seed int64) stagesFakeRun {
	db := &proto.SimDatabase{}
	fake := &stagesFakeSim{items: map[int32]stagesFakeItem{}}
	equipped := bulkTestEquipment(0, 0)
	request := &proto.BulkSimRequest{
		BaseSettings: &proto.RaidSimRequest{
			Raid:       &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{{Name: "p", Class: proto.Class_ClassMage, Equipment: equipped}}}}},
			SimOptions: &proto.SimOptions{Iterations: iterations, RandomSeed: seed},
		},
		// No items: the batch must sim the candidates, not build combinations.
		BulkSettings: &proto.BulkSettings{FastMode: true, IterationsPerCombo: iterations},
		Candidates:   []*proto.BulkSimCandidate{{Equipment: equipped, IsEquippedGear: true, GearSet: -1}},
	}
	for i, candidate := range candidates {
		id := int32(bulkTestHeadBase + i)
		db.Items = append(db.Items, &proto.SimItem{Id: id, Type: proto.ItemType_ItemTypeHead})
		fake.items[id] = candidate.item
		equipment := bulkTestEquipment(0, 0)
		equipment.Items[proto.ItemSlot_ItemSlotHead] = &proto.ItemSpec{Id: id}
		request.Candidates = append(request.Candidates, &proto.BulkSimCandidate{
			Equipment:  equipment,
			ItemsAdded: []*proto.ItemSpecWithSlot{{Item: &proto.ItemSpec{Id: id}, Slot: proto.ItemSlot_ItemSlotHead}},
			GearSet:    candidate.gearSet,
		})
	}
	addToDatabase(db)

	bulk := &bulkSimRunner{SingleRaidSimRunner: fake.run, Request: request}
	result, err := bulk.Run(context.Background(), make(chan *proto.ProgressMetrics, 100000))
	if err != nil {
		t.Fatalf("bulk sim failed: %v", err)
	}
	if result.ErrorResult != "" {
		t.Fatalf("bulk sim failed: %s", result.ErrorResult)
	}
	return stagesFakeRun{result: result, sim: fake}
}

func TestBulkSimSimsPreparedCandidates(t *testing.T) {
	run := runVersionsFake(t, []versionsFakeCandidate{
		{item: stagesFakeItem{edge: 50, salt: 1}, gearSet: 0},
		{item: stagesFakeItem{edge: 100, salt: 2}, gearSet: 1},
	}, 1000, 7)
	rows := run.result.Results
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want the 2 candidates and the equipped gear", len(rows))
	}
	if got, want := stagesRowHead(rows[0]), int32(bulkTestHeadBase+1); got != want {
		t.Errorf("top row is item %d, want %d", got, want)
	}
	if rows[2].ItemsAdded != nil {
		t.Errorf("the last row should be the equipped gear, got items %v", rows[2].ItemsAdded)
	}
}

// Versions of one gear set: the batch shows each gear set once, with its best version, and drops
// versions statistically behind their set's best early, so they don't crowd out other gear sets.
func TestBulkSimGearSetVersions(t *testing.T) {
	const numSets = 60
	var candidates []versionsFakeCandidate
	for set := 0; set < numSets; set++ {
		edge := float64(set) * 4
		for v, versionEdge := range []float64{0, -40, 6} {
			candidates = append(candidates, versionsFakeCandidate{
				item:    stagesFakeItem{edge: edge + versionEdge, salt: uint64(3*set + v + 1)},
				gearSet: int32(set),
			})
		}
	}
	run := runVersionsFake(t, candidates, 1000, 11)

	rows := run.result.Results
	seen := map[int32]bool{}
	for i, row := range rows {
		if row.ItemsAdded == nil {
			continue // the equipped gear
		}
		set := (stagesRowHead(row) - bulkTestHeadBase) / 3
		if seen[set] {
			t.Errorf("row %d: gear set %d shows twice", i, set)
		}
		seen[set] = true
	}
	// The best gear set, with its best version (+6).
	if got, want := stagesRowHead(rows[0]), int32(bulkTestHeadBase+3*(numSets-1)+2); got != want {
		t.Errorf("top row is item %d, want %d (the best set's best version)", got, want)
	}

	// The -40 versions are dropped after the quick check, even in the gear sets that survive it.
	finalIterations := int64(rows[0].Iterations)
	for set := 0; set < numSets; set++ {
		worst := int32(bulkTestHeadBase + 3*set + 1)
		var simmed int64
		for _, sim := range run.sim.sims {
			if sim.head == worst {
				simmed += int64(sim.iterations)
			}
		}
		if simmed >= finalIterations {
			t.Errorf("gear set %d's version 40 DPS behind ran %d iterations, as many as the results", set, simmed)
		}
	}
}

func TestBulkSimBestPerGearSet(t *testing.T) {
	entry := func(gearSet int, avg float64) *bulkSimEntry {
		return &bulkSimEntry{
			combo:  singleBulkSim{gearSet: gearSet},
			result: &proto.RaidSimResult{RaidMetrics: &proto.RaidMetrics{Dps: &proto.DistributionMetrics{Avg: avg}}},
		}
	}
	a1, b1, a2, c1, b2 := entry(1, 10), entry(2, 30), entry(1, 20), entry(3, 5), entry(2, 25)
	got := bulkSimBestPerGearSet([]*bulkSimEntry{a1, b1, a2, c1, b2})
	want := []*bulkSimEntry{b1, a2, c1}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d: got gear set %d at %v, want gear set %d at %v", i, got[i].combo.gearSet, got[i].avg(), want[i].combo.gearSet, want[i].avg())
		}
	}
	if n := bulkSimGearSetCount([]*bulkSimEntry{a1, b1, a2, c1, b2}); n != 3 {
		t.Errorf("gear set count = %d, want 3", n)
	}
}

// A small batch skips the culling stages (it runs everything to full precision), but its gear sets'
// versions still get their quick check: the clearly worse ones don't run to full precision.
func TestBulkSimVersionsInSmallBatch(t *testing.T) {
	var candidates []versionsFakeCandidate
	for set := 0; set < 4; set++ {
		for v, versionEdge := range []float64{0, -60, 3} {
			candidates = append(candidates, versionsFakeCandidate{
				item:    stagesFakeItem{edge: float64(set)*30 + versionEdge, salt: uint64(3*set + v + 1)},
				gearSet: int32(set),
			})
		}
	}
	run := runVersionsFake(t, candidates, 4000, 13)

	rows := run.result.Results
	if len(rows) != 5 {
		t.Fatalf("got %d rows, want the 4 gear sets and the equipped gear", len(rows))
	}
	finalIterations := int64(rows[0].Iterations)
	for set := 0; set < 4; set++ {
		worst := int32(bulkTestHeadBase + 3*set + 1)
		var simmed int64
		for _, sim := range run.sim.sims {
			if sim.head == worst {
				simmed += int64(sim.iterations)
			}
		}
		if simmed == 0 || simmed >= finalIterations {
			t.Errorf("gear set %d's version 60 DPS behind ran %d iterations, want a quick check under the results' %d", set, simmed, finalIterations)
		}
	}

	// Only one version per gear set goes on to full precision.
	for set := 0; set < 4; set++ {
		full := 0
		for v := 0; v < 3; v++ {
			head := int32(bulkTestHeadBase + 3*set + v)
			var simmed int64
			for _, sim := range run.sim.sims {
				if sim.head == head {
					simmed += int64(sim.iterations)
				}
			}
			if simmed >= finalIterations {
				full++
			}
		}
		if full != 1 {
			t.Errorf("gear set %d: %d versions ran to full precision, want 1", set, full)
		}
	}
}
