package sim

import (
	"math"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

// The detailed results replay an iteration by running one iteration on its seed. That only works
// if the seeds the histogram reports (best, worst and one per bucket) reproduce their iteration exactly.

func replaySeed(t *testing.T, request *proto.RaidSimRequest, seed int64) *proto.RaidSimResult {
	t.Helper()
	replay := googleProto.Clone(request).(*proto.RaidSimRequest)
	replay.SimOptions.Iterations = 1
	replay.SimOptions.RandomSeed = seed
	result := core.RunRaidSim(replay)
	if result.ErrorResult != "" {
		t.Fatal(result.ErrorResult)
	}
	return result
}

func TestReplaySeedReproducesIteration(t *testing.T) {
	for _, preset := range []string{"FuryWarrior_p4", "ShadowPriest_p4", "EnhShamanWF_p4"} {
		t.Run(preset, func(t *testing.T) {
			request := presetRaidSimRequest(t, preset, 300)
			full := core.RunConcurrentRaidSim(googleProto.Clone(request).(*proto.RaidSimRequest), 3, nil)
			if full.ErrorResult != "" {
				t.Fatal(full.ErrorResult)
			}
			dist := full.RaidMetrics.Parties[0].Players[0].Dps

			if got := replaySeed(t, request, dist.MaxSeed).RaidMetrics.Parties[0].Players[0].Dps.Avg; got != dist.Max {
				t.Errorf("best seed %d replays %v DPS, want %v", dist.MaxSeed, got, dist.Max)
			}
			if got := replaySeed(t, request, dist.MinSeed).RaidMetrics.Parties[0].Players[0].Dps.Avg; got != dist.Min {
				t.Errorf("worst seed %d replays %v DPS, want %v", dist.MinSeed, got, dist.Min)
			}

			if len(dist.HistSeeds) != len(dist.Hist) || len(dist.HistDurations) != len(dist.Hist) {
				t.Fatalf("%d buckets but %d seeds and %d durations", len(dist.Hist), len(dist.HistSeeds), len(dist.HistDurations))
			}
			checked := 0
			for bucket, seed := range dist.HistSeeds {
				if checked == 10 {
					break
				}
				checked++
				replay := replaySeed(t, request, seed)
				dps := replay.RaidMetrics.Parties[0].Players[0].Dps.Avg
				if got := int32(math.Round(dps/10) * 10); got != bucket {
					t.Errorf("bucket %d seed %d replays %v DPS (bucket %d)", bucket, seed, dps, got)
				}
				if dist.Hist[bucket] == 1 && !closeEnough(dist.HistDurations[bucket], replay.FirstIterationDuration) {
					t.Errorf("bucket %d seed %d replays a %v s fight, want %v s", bucket, seed, replay.FirstIterationDuration, dist.HistDurations[bucket])
				}
			}
		})
	}
}
