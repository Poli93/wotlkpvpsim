package core

import (
	"context"
	"math"
	"slices"
	"sync"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// stagesFakeItem is a batch head piece for the fake sim: its DPS edge, and the salt of its own
// per-iteration noise (two items with the same salt and edge sim identically).
type stagesFakeItem struct {
	edge float64
	salt uint64
}

// stagesFakeSim stands in for runSim. Iteration i's DPS is 10000 + the item's edge + shared noise
// from the seed (the same for every item, like real shared rolls) + the item's own noise, so the
// paired statistics see what they do in a real batch.
type stagesFakeSim struct {
	// A healer: the values above are its HPS, and its DPS runs the opposite way, so ranking by the
	// wrong metric reverses the order.
	healer bool
	mu     sync.Mutex
	items  map[int32]stagesFakeItem
	// Every sim: its head item and iterations.
	sims []struct {
		head       int32
		iterations int32
	}
}

func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// About standard normal (Irwin-Hall), deterministic in its inputs.
func stagesFakeNoise(seed int64, salt uint64) float64 {
	x := uint64(seed)*0x2545F4914F6CDD1D ^ salt
	var sum float64
	for k := 0; k < 12; k++ {
		x = splitmix64(x)
		sum += float64(x>>11) / float64(1<<53)
	}
	return sum - 6
}

func stagesFakeDist(values []float64) *proto.DistributionMetrics {
	var sum, sumSq float64
	minV, maxV := math.Inf(1), math.Inf(-1)
	for _, v := range values {
		sum += v
		sumSq += v * v
		minV, maxV = math.Min(minV, v), math.Max(maxV, v)
	}
	n := float64(len(values))
	avg := sum / n
	return &proto.DistributionMetrics{
		Avg:            avg,
		Stdev:          math.Sqrt(math.Max(0, sumSq/n-avg*avg)),
		Min:            minV,
		Max:            maxV,
		AllValues:      slices.Clone(values),
		AggregatorData: &proto.AggregatorData{N: int32(len(values)), SumSq: sumSq},
	}
}

func (f *stagesFakeSim) run(_ context.Context, rsr *proto.RaidSimRequest, _ chan *proto.ProgressMetrics, _ bool) *proto.RaidSimResult {
	head := rsr.Raid.Parties[0].Players[0].Equipment.Items[proto.ItemSlot_ItemSlotHead].Id
	item := f.items[head] // the equipped gear (head 0) has no edge and salt 0
	values := make([]float64, rsr.SimOptions.Iterations)
	for i := range values {
		seed := rsr.SimOptions.RandomSeed + int64(i)
		values[i] = 10000 + item.edge + 100*stagesFakeNoise(seed, 1) + 20*stagesFakeNoise(seed, 1000+item.salt)
	}

	f.mu.Lock()
	f.sims = append(f.sims, struct {
		head       int32
		iterations int32
	}{head, rsr.SimOptions.Iterations})
	f.mu.Unlock()

	if f.healer {
		dpsValues := make([]float64, len(values))
		for i, v := range values {
			dpsValues[i] = 20000 - v
		}
		return &proto.RaidSimResult{
			RaidMetrics: &proto.RaidMetrics{
				Dps: stagesFakeDist(dpsValues),
				Hps: stagesFakeDist(values),
				Parties: []*proto.PartyMetrics{{
					Dps:     stagesFakeDist(dpsValues),
					Hps:     stagesFakeDist(values),
					Players: []*proto.UnitMetrics{{Dps: stagesFakeDist(dpsValues), Hps: stagesFakeDist(values)}},
				}},
			},
			EncounterMetrics: &proto.EncounterMetrics{},
			IterationsDone:   rsr.SimOptions.Iterations,
		}
	}
	return &proto.RaidSimResult{
		RaidMetrics: &proto.RaidMetrics{
			Dps: stagesFakeDist(values),
			Parties: []*proto.PartyMetrics{{
				Dps:     stagesFakeDist(values),
				Players: []*proto.UnitMetrics{{Dps: stagesFakeDist(values)}},
			}},
		},
		EncounterMetrics: &proto.EncounterMetrics{},
		IterationsDone:   rsr.SimOptions.Iterations,
	}
}

type stagesFakeRun struct {
	result *proto.BulkSimResult
	sim    *stagesFakeSim
	stages []proto.BulkSimStage
}

// Runs a batch of head pieces with the fake sim. items[i] becomes head bulkTestHeadBase+i.
func runStagesFake(t *testing.T, items []stagesFakeItem, fastMode bool, iterations int32, seed int64) stagesFakeRun {
	return runStagesFakeAs(t, items, fastMode, iterations, seed, false)
}

// runStagesFake as a mage, or as a Holy Paladin (a healer) with healer set.
func runStagesFakeAs(t *testing.T, items []stagesFakeItem, fastMode bool, iterations int32, seed int64, healer bool) stagesFakeRun {
	db := &proto.SimDatabase{}
	fake := &stagesFakeSim{items: map[int32]stagesFakeItem{}, healer: healer}
	var specs []*proto.ItemSpec
	for i, item := range items {
		id := int32(bulkTestHeadBase + i)
		db.Items = append(db.Items, &proto.SimItem{Id: id, Type: proto.ItemType_ItemTypeHead})
		specs = append(specs, &proto.ItemSpec{Id: id})
		fake.items[id] = item
	}
	addToDatabase(db)

	player := &proto.Player{Name: "p", Class: proto.Class_ClassMage, Equipment: bulkTestEquipment(0, 0)}
	if healer {
		player.Class = proto.Class_ClassPaladin
		player.Spec = &proto.Player_HolyPaladin{HolyPaladin: &proto.HolyPaladin{}}
	}

	progress := make(chan *proto.ProgressMetrics, 100000)
	bulk := &bulkSimRunner{
		SingleRaidSimRunner: fake.run,
		Request: &proto.BulkSimRequest{
			BaseSettings: &proto.RaidSimRequest{
				Raid:       &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{player}}}},
				SimOptions: &proto.SimOptions{Iterations: iterations, RandomSeed: seed},
			},
			BulkSettings: &proto.BulkSettings{Items: specs, FastMode: fastMode, IterationsPerCombo: iterations},
		},
	}
	result, err := bulk.Run(context.Background(), progress)
	if err != nil {
		t.Fatalf("bulk sim failed: %v", err)
	}
	if result.ErrorResult != "" {
		t.Fatalf("bulk sim failed: %s", result.ErrorResult)
	}

	run := stagesFakeRun{result: result, sim: fake}
	for drained := false; !drained; {
		select {
		case p := <-progress:
			if p.BulkStage != proto.BulkSimStage_BulkSimStageUnknown && !slices.Contains(run.stages, p.BulkStage) {
				run.stages = append(run.stages, p.BulkStage)
			}
		default:
			drained = true
		}
	}
	return run
}

// The head item a result row swaps in; 0 for the equipped gear's row.
func stagesRowHead(row *proto.BulkComboResult) int32 {
	for _, added := range row.ItemsAdded {
		if added.Slot == proto.ItemSlot_ItemSlotHead {
			return added.Item.Id
		}
	}
	return 0
}

func (r stagesFakeRun) totalIterations() int64 {
	var total int64
	for _, sim := range r.sim.sims {
		total += int64(sim.iterations)
	}
	return total
}

func TestBulkSimStageMath(t *testing.T) {
	if got := bulkSimCombinationErrorMultiplier(5); got != 1 {
		t.Errorf("combination multiplier for 5 = %v, want 1", got)
	}
	if got, want := bulkSimCombinationErrorMultiplier(1000), math.Sqrt(3); math.Abs(got-want) > 1e-12 {
		t.Errorf("combination multiplier for 1000 = %v, want %v", got, want)
	}
	// 1% of 10000 is 100, and a stdev of 300 needs (300/100)^2 = 9 iterations for that.
	if got := bulkSimTargetIterations(1, &proto.DistributionMetrics{Avg: 10000, Stdev: 300}, 5); got != 9 {
		t.Errorf("target iterations = %d, want 9", got)
	}

	low, medium, high := bulkSimStageConfigs[0], bulkSimStageConfigs[1], bulkSimStageConfigs[2]
	for _, tc := range []struct {
		config bulkSimStageConfig
		count  int
		want   int
	}{
		{low, 500, 100}, {low, 4000, 200}, {medium, 100, 30}, {medium, 400, 50}, {high, 400, 0},
	} {
		if got := bulkSimStageMaxSurvivors(tc.config, tc.count, 30); got != tc.want {
			t.Errorf("max survivors of stage %v with %d combinations = %d, want %d", tc.config.stage, tc.count, got, tc.want)
		}
	}
	if bulkSimShouldRunStage(low, 100, 30) || !bulkSimShouldRunStage(low, 101, 30) || !bulkSimShouldRunStage(high, 1, 30) || bulkSimShouldRunStage(medium, 30, 30) || !bulkSimShouldRunStage(medium, 31, 30) {
		t.Errorf("wrong stages run: low runs above 100 combinations, medium above the 30 rows shown, high always")
	}
	if got := bulkSimStageMinIterations(high, 3000); got != 3000 {
		t.Errorf("the high stage's minimum should be the user's iterations, got %d", got)
	}

	for _, tc := range []struct {
		count int
		want  bool
	}{
		// Under 20 combinations.
		{19, true},
		// Only the high stage would run, plus the equipped gear: 3000*26 >= 3000*25.
		{25, true},
		// Low 100*301 + medium 1000*101 + high 3000*31 = 224100, far under 3000*300.
		{300, false},
	} {
		if got := bulkSimShouldUseLegacy(3000, tc.count, 30); got != tc.want {
			t.Errorf("legacy for %d combinations at 3000 iterations = %v, want %v", tc.count, got, tc.want)
		}
	}
}

func TestBulkSimPairedDiff(t *testing.T) {
	entry := func(values ...float64) *bulkSimEntry {
		return &bulkSimEntry{result: &proto.RaidSimResult{RaidMetrics: &proto.RaidMetrics{Dps: stagesFakeDist(values)}}}
	}
	a := entry(10, 12, 14, 99)
	b := entry(9, 11, 12)
	// Paired over the 3 iterations both ran: differences 1, 1, 2.
	diff, stdErr, ok := bulkSimPairedDiff(a, b)
	wantErr := math.Sqrt((6.0/3 - math.Pow(4.0/3, 2)) / 3)
	if !ok || math.Abs(diff-4.0/3) > 1e-12 || math.Abs(stdErr-wantErr) > 1e-12 {
		t.Errorf("paired diff = %v ± %v (ok %v), want %v ± %v", diff, stdErr, ok, 4.0/3, wantErr)
	}
	if _, stdErr, _ := bulkSimPairedDiff(a, a); stdErr != 0 || bulkSimSignificantlyDifferent(a, a) {
		t.Errorf("an entry should never differ from itself")
	}
}

// Healers rank by the first party's HPS: with co-healers the raid's HPS has their healing in it too.
func TestBulkSimHealerScore(t *testing.T) {
	entry := &bulkSimEntry{rankByHps: true, result: slimBulkSimResult(&proto.RaidSimResult{RaidMetrics: &proto.RaidMetrics{
		Hps: stagesFakeDist([]float64{100, 110}),
		Parties: []*proto.PartyMetrics{
			{Hps: stagesFakeDist([]float64{30, 32})},
			{Hps: stagesFakeDist([]float64{70, 78})},
		},
	}})}
	if got := entry.avg(); got != 31 {
		t.Errorf("healer score = %v, want the first party's 31", got)
	}
	if got := entry.iterations(); got != 2 {
		t.Errorf("healer iterations = %v, want 2: slimming keeps the first party's HPS values", got)
	}
}

// A big batch runs every stage, keeps only what could be best, and ranks the best items correctly.
func TestBulkSimStagedFindsTheBest(t *testing.T) {
	var items []stagesFakeItem
	for i := 0; i < 300; i++ {
		items = append(items, stagesFakeItem{edge: float64(i) * 3, salt: uint64(i + 1)})
	}
	run := runStagesFake(t, items, true, 1000, 101)

	// 3 DPS apart, more than the 30 rows shown are still close after the quick check, so the medium
	// stage culls too. (It already reaches 1000 iterations, so the high stage has nothing to add.)
	for _, stage := range []proto.BulkSimStage{proto.BulkSimStage_BulkSimStageLow, proto.BulkSimStage_BulkSimStageMedium} {
		if !slices.Contains(run.stages, stage) {
			t.Errorf("stage %v didn't run, ran %v", stage, run.stages)
		}
	}
	rows := run.result.Results
	if len(rows) == 0 || len(rows) > 30 {
		t.Fatalf("got %d rows, want 1-30", len(rows))
	}
	// The best 5 items, best first: each is 3 DPS (0.03%) better than the next.
	for i := 0; i < 5; i++ {
		if got, want := stagesRowHead(rows[i]), int32(bulkTestHeadBase+299-i); got != want {
			t.Errorf("row %d is item %d, want %d", i, got, want)
		}
	}
	for i, row := range rows {
		if row.Iterations < 1000 {
			t.Errorf("row %d finished at %d iterations, under the 1000 asked for", i, row.Iterations)
		}
	}
	if eq := run.result.EquippedGearResult; eq.Iterations != rows[0].Iterations {
		t.Errorf("equipped gear at %d iterations, the top result at %d: they should be in lockstep", eq.Iterations, rows[0].Iterations)
	}
	if total, full := run.totalIterations(), int64(301*1000); total >= full {
		t.Errorf("the stages simmed %d iterations, not fewer than everything at full (%d)", total, full)
	}

	// Packed 0.05 DPS apart, most items are still in the running after the quick check, so the
	// medium stage culls again before the final precision.
	var dense []stagesFakeItem
	for i := 0; i < 300; i++ {
		dense = append(dense, stagesFakeItem{edge: float64(i) * 0.05, salt: uint64(i + 1)})
	}
	run = runStagesFake(t, dense, true, 1000, 101)
	// (The medium stage already reaches 1000 iterations at its precision, so the high stage has
	// nothing left to add here.)
	for _, stage := range []proto.BulkSimStage{proto.BulkSimStage_BulkSimStageLow, proto.BulkSimStage_BulkSimStageMedium} {
		if !slices.Contains(run.stages, stage) {
			t.Errorf("dense batch: stage %v didn't run, ran %v", stage, run.stages)
		}
	}
	if got := len(run.result.Results); got > 30 {
		t.Errorf("dense batch: %d rows, more than 30", got)
	}
	for i, row := range run.result.Results {
		if row.Iterations < 1000 {
			t.Errorf("dense batch: row %d at %d iterations, under 1000", i, row.Iterations)
		}
	}
}

// Small batches, and fast mode off, skip the culling stages.
func TestBulkSimLegacy(t *testing.T) {
	var items []stagesFakeItem
	for i := 0; i < 10; i++ {
		items = append(items, stagesFakeItem{edge: float64(i) * 40, salt: uint64(i + 1)})
	}
	for _, fastMode := range []bool{true, false} {
		run := runStagesFake(t, items, fastMode, 1000, 7)
		for _, stage := range run.stages {
			if stage == proto.BulkSimStage_BulkSimStageLow || stage == proto.BulkSimStage_BulkSimStageMedium {
				t.Errorf("fast mode %v, 10 items: culling stage %v ran", fastMode, stage)
			}
		}
		// Everything, the equipped gear included, is shown.
		if got := len(run.result.Results); got != 11 {
			t.Errorf("fast mode %v: got %d rows, want 11", fastMode, got)
		}
		for i, row := range run.result.Results {
			if row.Iterations < 1000 {
				t.Errorf("fast mode %v: row %d at %d iterations, under 1000", fastMode, i, row.Iterations)
			}
		}
	}
}

// The tie-break stops as soon as the top results are separated, and spends its whole budget on
// ones that can't be.
func TestBulkSimFinalistTieBreak(t *testing.T) {
	separated := []stagesFakeItem{}
	for i := 0; i < 25; i++ {
		separated = append(separated, stagesFakeItem{edge: float64(i) * 50, salt: uint64(i + 1)})
	}
	run := runStagesFake(t, separated, true, 1000, 11)
	rows := run.result.Results
	if rows[0].Iterations != rows[6].Iterations {
		t.Errorf("well separated results: the top row got %d iterations, row 6 %d; no tie-break was needed", rows[0].Iterations, rows[6].Iterations)
	}

	// The best two have the same edge but their own noise: they can never be told apart.
	twins := slices.Clone(separated)
	twins[23].edge = twins[24].edge
	run = runStagesFake(t, twins, true, 1000, 11)
	rows = run.result.Results
	if top, rest := rows[0].Iterations, rows[6].Iterations; top != 4*rest {
		t.Errorf("tied top results: got %d iterations, want the full tie-break budget, 4x the %d before it", top, rest)
	}
	if !rows[1].TiedWithPrevious {
		t.Errorf("the twin results should be marked as tied")
	}
	if rows[2].TiedWithPrevious {
		t.Errorf("the third result is 50 DPS behind and shouldn't be marked as tied")
	}
}

// An item that sims exactly like the equipped gear is "the same as equipped" and tied with it.
func TestBulkSimEquippedFlags(t *testing.T) {
	items := []stagesFakeItem{{edge: 0, salt: 0}, {edge: 200, salt: 5}, {edge: -200, salt: 6}}
	run := runStagesFake(t, items, true, 1000, 3)
	rows := run.result.Results
	if len(rows) != 4 {
		t.Fatalf("got %d rows, want 4", len(rows))
	}
	for i, row := range rows {
		head := stagesRowHead(row)
		switch head {
		case bulkTestHeadBase: // the copy of the equipped gear
			if !row.SameAsEquipped || !(row.TiedWithPrevious || rows[i+1].TiedWithPrevious) {
				t.Errorf("the equipped copy should be the same as equipped and tied with its row")
			}
		case bulkTestHeadBase + 1, bulkTestHeadBase + 2:
			if row.SameAsEquipped {
				t.Errorf("item %d is 200 DPS off and shouldn't be the same as equipped", head)
			}
		}
		if row.DpsError <= 0 {
			t.Errorf("row %d has no ± error", i)
		}
	}
}

func TestBulkSimStagesDeterministic(t *testing.T) {
	var items []stagesFakeItem
	for i := 0; i < 150; i++ {
		items = append(items, stagesFakeItem{edge: float64(i%40) * 4, salt: uint64(i + 1)})
	}
	a := runStagesFake(t, items, true, 1000, 99).result
	b := runStagesFake(t, items, true, 1000, 99).result
	if len(a.Results) != len(b.Results) {
		t.Fatalf("different row counts: %d vs %d", len(a.Results), len(b.Results))
	}
	for i := range a.Results {
		if stagesRowHead(a.Results[i]) != stagesRowHead(b.Results[i]) || a.Results[i].UnitMetrics.Dps.Avg != b.Results[i].UnitMetrics.Dps.Avg {
			t.Errorf("row %d differs between two runs with the same seed", i)
		}
	}
}

// Healers are ranked by HPS: here their DPS runs the other way, so ranking by DPS would reverse
// the order. Everyone else stays ranked by DPS.
func TestBulkSimRanksHealersByHps(t *testing.T) {
	var items []stagesFakeItem
	for i := 0; i < 150; i++ {
		items = append(items, stagesFakeItem{edge: float64(i) * 3, salt: uint64(i + 1)})
	}
	run := runStagesFakeAs(t, items, true, 1000, 21, true)
	if !run.result.RankByHps {
		t.Errorf("a Holy Paladin's batch should be ranked by HPS")
	}
	rows := run.result.Results
	for i := 0; i < 5; i++ {
		if got, want := stagesRowHead(rows[i]), int32(bulkTestHeadBase+149-i); got != want {
			t.Errorf("row %d is item %d, want %d (the best HPS first)", i, got, want)
		}
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].UnitMetrics.Hps.Avg > rows[i-1].UnitMetrics.Hps.Avg {
			t.Errorf("rows not sorted by HPS at %d", i)
		}
	}

	if runStagesFake(t, items, true, 1000, 21).result.RankByHps {
		t.Errorf("a mage's batch should be ranked by DPS")
	}
	for _, tc := range []struct {
		player *proto.Player
		want   bool
	}{
		{&proto.Player{Spec: &proto.Player_HolyPaladin{}}, true},
		{&proto.Player{Spec: &proto.Player_HealingPriest{}}, true},
		{&proto.Player{Spec: &proto.Player_RestorationDruid{}}, true},
		{&proto.Player{Spec: &proto.Player_RestorationShaman{}}, true},
		{&proto.Player{Spec: &proto.Player_ShadowPriest{}}, false},
		{&proto.Player{Spec: &proto.Player_ProtectionPaladin{}}, false},
	} {
		if got := bulkSimRanksByHps(tc.player); got != tc.want {
			t.Errorf("ranks %T by HPS = %v, want %v", tc.player.Spec, got, tc.want)
		}
	}
}

// Culling drops a gear set only when it's statistically behind the last row shown, so a big batch
// still shows its true best 30 in order. (Culling against the leader kept only the top 20 here.)
func TestBulkSimShowsTheTrueTop30(t *testing.T) {
	var items []stagesFakeItem
	for i := 0; i < 120; i++ {
		// 20 DPS (0.2%) apart: far more than the noise, far less than the leader's lead over row 30.
		items = append(items, stagesFakeItem{edge: float64(i) * 20, salt: uint64(i + 1)})
	}
	run := runStagesFake(t, items, true, 3000, 17)
	if !slices.Contains(run.stages, proto.BulkSimStage_BulkSimStageLow) {
		t.Errorf("the quick check didn't run, ran %v", run.stages)
	}
	rows := run.result.Results
	if len(rows) != 30 {
		t.Fatalf("got %d rows, want 30", len(rows))
	}
	for i, row := range rows {
		if got, want := stagesRowHead(row), int32(bulkTestHeadBase+119-i); got != want {
			t.Errorf("row %d is item %d, want %d", i, got, want)
		}
	}
	if total, full := run.totalIterations(), int64(121*3000); total >= full {
		t.Errorf("the stages simmed %d iterations, not fewer than everything at full (%d)", total, full)
	}
}
