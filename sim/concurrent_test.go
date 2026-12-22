package sim

import (
	"math"
	"os"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	"google.golang.org/protobuf/encoding/protojson"
	googleProto "google.golang.org/protobuf/proto"
)

// Multi-core sims split the iterations over several sims and merge the results. Each iteration
// reseeds to seed+i, so a split run must reproduce a single run iteration by iteration.

func loadPresetSettings(t *testing.T, name string) *proto.IndividualSimSettings {
	data, err := os.ReadFile("specreport_presets/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	settings := &proto.IndividualSimSettings{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(data, settings); err != nil {
		t.Fatal(err)
	}
	return settings
}

func presetRaidSimRequest(t *testing.T, name string, iterations int32) *proto.RaidSimRequest {
	s := loadPresetSettings(t, name)
	raid := core.SinglePlayerRaidProto(s.GetPlayer(), s.GetPartyBuffs(), s.GetRaidBuffs(), s.GetDebuffs())
	raid.Tanks = s.GetTanks()
	return &proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  s.GetEncounter(),
		SimOptions: &proto.SimOptions{Iterations: iterations, RandomSeed: 4242, DebugFirstIteration: true},
	}
}

// Runs each split separately, like the web worker pool does, then merges them.
func runSplitAndCombine(t *testing.T, request *proto.RaidSimRequest, splitCount int32) *proto.RaidSimResult {
	split := core.SplitRaidSimRequest(&proto.RaidSimRequestSplitRequest{SplitCount: splitCount, Request: request})
	if split.ErrorResult != "" {
		t.Fatal(split.ErrorResult)
	}
	results := make([]*proto.RaidSimResult, len(split.Requests))
	for i, req := range split.Requests {
		results[i] = core.RunRaidSim(req)
	}
	combined := core.CombineRaidSimResults(&proto.RaidSimResultCombinationRequest{Results: results})
	if combined.ErrorResult != "" {
		t.Fatal(combined.ErrorResult)
	}
	return combined
}

func closeEnough(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

// Stdev comes from sumSq/n - avg², which cancels badly when the spread is tiny (a constant value
// can come out as 1e-6 instead of 0), so compare variances relative to avg² instead.
func stdevCloseEnough(s1, s2, avg float64) bool {
	return math.Abs(s1*s1-s2*s2) <= 1e-9*math.Max(1, avg*avg)
}

func checkDist(t *testing.T, label string, single, merged *proto.DistributionMetrics) {
	t.Helper()
	if !closeEnough(single.Avg, merged.Avg) || !stdevCloseEnough(single.Stdev, merged.Stdev, single.Avg) {
		t.Errorf("%s: avg/stdev %v/%v, merged %v/%v", label, single.Avg, single.Stdev, merged.Avg, merged.Stdev)
	}
	if single.Max != merged.Max || single.MaxSeed != merged.MaxSeed || single.Min != merged.Min || single.MinSeed != merged.MinSeed {
		t.Errorf("%s: max/min (seeds) %v(%d)/%v(%d), merged %v(%d)/%v(%d)", label,
			single.Max, single.MaxSeed, single.Min, single.MinSeed, merged.Max, merged.MaxSeed, merged.Min, merged.MinSeed)
	}
	if len(single.Hist) != len(merged.Hist) {
		t.Errorf("%s: histogram has %d buckets, merged %d", label, len(single.Hist), len(merged.Hist))
	}
	for k, v := range single.Hist {
		if merged.Hist[k] != v {
			t.Errorf("%s: histogram bucket %d = %d, merged %d", label, k, v, merged.Hist[k])
		}
	}
	if len(single.HistSeeds) != len(merged.HistSeeds) || len(single.HistDurations) != len(merged.HistDurations) {
		t.Errorf("%s: histogram seeds/durations have %d/%d buckets, merged %d/%d", label,
			len(single.HistSeeds), len(single.HistDurations), len(merged.HistSeeds), len(merged.HistDurations))
	}
	for k, v := range single.HistSeeds {
		if merged.HistSeeds[k] != v {
			t.Errorf("%s: histogram bucket %d seed = %d, merged %d", label, k, v, merged.HistSeeds[k])
		}
	}
	for k, v := range single.HistDurations {
		if !closeEnough(merged.HistDurations[k], v) {
			t.Errorf("%s: histogram bucket %d duration = %v, merged %v", label, k, v, merged.HistDurations[k])
		}
	}
	if single.AggregatorData.N != merged.AggregatorData.N {
		t.Errorf("%s: n = %d, merged %d", label, single.AggregatorData.N, merged.AggregatorData.N)
	}
}

func checkUnit(t *testing.T, label string, single, merged *proto.UnitMetrics) {
	t.Helper()
	checkDist(t, label+" dps", single.Dps, merged.Dps)
	checkDist(t, label+" hps", single.Hps, merged.Hps)
	checkDist(t, label+" dtps", single.Dtps, merged.Dtps)
	if single.AgentCasts != merged.AgentCasts {
		t.Errorf("%s: agent casts %d, merged %d", label, single.AgentCasts, merged.AgentCasts)
	}

	mergedActions := map[string]*proto.ActionMetrics{}
	for _, a := range merged.Actions {
		mergedActions[a.Id.String()] = a
	}
	if len(single.Actions) != len(merged.Actions) {
		t.Errorf("%s: %d actions, merged %d", label, len(single.Actions), len(merged.Actions))
	}
	for _, a := range single.Actions {
		m := mergedActions[a.Id.String()]
		if m == nil {
			t.Errorf("%s: action %s missing after merge", label, a.Id)
			continue
		}
		for i, tgt := range a.Targets {
			mt := m.Targets[i]
			if tgt.Casts != mt.Casts || tgt.ManualCasts != mt.ManualCasts || tgt.Hits != mt.Hits || tgt.Crits != mt.Crits || tgt.Misses != mt.Misses || !closeEnough(tgt.Damage, mt.Damage) {
				t.Errorf("%s: action %s target %d differs: %v vs %v", label, a.Id, i, tgt, mt)
			}
		}
	}

	if len(single.Auras) != len(merged.Auras) {
		t.Errorf("%s: %d auras, merged %d", label, len(single.Auras), len(merged.Auras))
	}
	for i, aura := range single.Auras {
		if i >= len(merged.Auras) {
			break
		}
		m := merged.Auras[i]
		if !closeEnough(aura.UptimeSecondsAvg, m.UptimeSecondsAvg) || !stdevCloseEnough(aura.UptimeSecondsStdev, m.UptimeSecondsStdev, aura.UptimeSecondsAvg) || !closeEnough(aura.ProcsAvg, m.ProcsAvg) {
			t.Errorf("%s: aura %s differs: %v vs %v", label, aura.Id, aura, m)
		}
	}

	for i, pet := range single.Pets {
		checkUnit(t, label+" pet "+pet.Name, pet, merged.Pets[i])
	}
}

func TestConcurrentSplitMatchesSingleRun(t *testing.T) {
	for _, preset := range []string{"FuryWarrior_p4", "ShadowPriest_p4", "EnhShamanWF_p4"} {
		t.Run(preset, func(t *testing.T) {
			request := presetRaidSimRequest(t, preset, 403) // not divisible by the split count
			single := core.RunRaidSim(googleProto.Clone(request).(*proto.RaidSimRequest))
			if single.ErrorResult != "" {
				t.Fatal(single.ErrorResult)
			}

			for _, merged := range []*proto.RaidSimResult{
				runSplitAndCombine(t, request, 4),
				core.RunConcurrentRaidSim(googleProto.Clone(request).(*proto.RaidSimRequest), 3, nil),
			} {
				if merged.IterationsDone != request.SimOptions.Iterations {
					t.Errorf("iterations done %d, want %d", merged.IterationsDone, request.SimOptions.Iterations)
				}
				if merged.Logs != single.Logs {
					t.Errorf("first-iteration logs differ (%d vs %d bytes)", len(single.Logs), len(merged.Logs))
				}
				if !closeEnough(single.AvgIterationDuration, merged.AvgIterationDuration) {
					t.Errorf("avg iteration duration %v, merged %v", single.AvgIterationDuration, merged.AvgIterationDuration)
				}
				checkDist(t, "raid dps", single.RaidMetrics.Dps, merged.RaidMetrics.Dps)
				checkUnit(t, "player", single.RaidMetrics.Parties[0].Players[0], merged.RaidMetrics.Parties[0].Players[0])
				checkUnit(t, "target", single.EncounterMetrics.Targets[0], merged.EncounterMetrics.Targets[0])
			}
		})
	}
}

func TestConcurrentStatWeightsMatchSingleRun(t *testing.T) {
	s := loadPresetSettings(t, "FuryWarrior_p4")
	newRequest := func() *proto.StatWeightsRequest {
		return &proto.StatWeightsRequest{
			Player:          googleProto.Clone(s.GetPlayer()).(*proto.Player),
			RaidBuffs:       s.GetRaidBuffs(),
			PartyBuffs:      s.GetPartyBuffs(),
			Debuffs:         s.GetDebuffs(),
			Encounter:       s.GetEncounter(),
			SimOptions:      &proto.SimOptions{Iterations: 300, RandomSeed: 777},
			StatsToWeigh:    []proto.Stat{proto.Stat_StatStrength, proto.Stat_StatAttackPower, proto.Stat_StatArmorPenetration},
			EpReferenceStat: proto.Stat_StatAttackPower,
		}
	}

	single := core.StatWeights(newRequest())

	// The web worker path: build the sims, split each over 4 workers, merge, compute.
	requests := core.StatWeightRequests(newRequest())
	calc := &proto.StatWeightsCalcRequest{
		BaseResult:      runSplitAndCombine(t, requests.BaseRequest, 4),
		EpReferenceStat: requests.EpReferenceStat,
	}
	for _, r := range requests.StatSimRequests {
		calc.StatSimResults = append(calc.StatSimResults, &proto.StatWeightsStatResultData{
			StatData:   r.StatData,
			ResultLow:  runSplitAndCombine(t, r.RequestLow, 4),
			ResultHigh: runSplitAndCombine(t, r.RequestHigh, 4),
		})
	}
	split := core.StatWeightCompute(calc)
	if split.ErrorResult != "" {
		t.Fatal(split.ErrorResult)
	}

	for _, stat := range []stats.Stat{stats.Strength, stats.AttackPower, stats.ArmorPenetration} {
		w1, w2 := single.Dps.Weights.Stats[stat], split.Dps.Weights.Stats[stat]
		e1, e2 := single.Dps.EpValues.Stats[stat], split.Dps.EpValues.Stats[stat]
		if !closeEnough(w1, w2) || !closeEnough(e1, e2) {
			t.Errorf("stat %d: weight %v / EP %v single, %v / %v split", stat, w1, e1, w2, e2)
		}
	}
	// Armor penetration is capped in this preset (weight 0 either way); the others must be real weights.
	if single.Dps.Weights.Stats[stats.Strength] == 0 || single.Dps.Weights.Stats[stats.AttackPower] == 0 {
		t.Errorf("expected non-zero Strength/AP weights, got %v / %v", single.Dps.Weights.Stats[stats.Strength], single.Dps.Weights.Stats[stats.AttackPower])
	}
}
