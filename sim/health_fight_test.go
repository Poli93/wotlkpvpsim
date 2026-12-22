package sim

import (
	"math"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	googleProto "google.golang.org/protobuf/proto"
)

// With Use Health on, a fight ends when the targets' health or the duration runs out, whichever
// comes first.

func healthFightRequest(t *testing.T, health float64, duration float64) *proto.RaidSimRequest {
	request := presetRaidSimRequest(t, "FuryWarrior_p4", 203)
	request.Encounter = googleProto.Clone(request.Encounter).(*proto.Encounter)
	request.Encounter.UseHealth = true
	request.Encounter.Duration = duration
	request.Encounter.DurationVariation = 0
	for i, target := range request.Encounter.Targets {
		for len(target.Stats) <= int(stats.Health) {
			target.Stats = append(target.Stats, 0)
		}
		target.Stats[stats.Health] = 0
		if i == 0 {
			target.Stats[stats.Health] = health
		}
	}
	return request
}

func runHealthFight(t *testing.T, request *proto.RaidSimRequest) *proto.RaidSimResult {
	t.Helper()
	result := core.RunRaidSim(googleProto.Clone(request).(*proto.RaidSimRequest))
	if result.ErrorResult != "" {
		t.Fatal(result.ErrorResult)
	}
	return result
}

func TestHealthFightEndsAtHealth(t *testing.T) {
	const health = 500_000
	result := runHealthFight(t, healthFightRequest(t, health, 300))
	if result.AvgIterationDuration >= 200 {
		t.Fatalf("fight took %v s, the target should have died long before the 300 s limit", result.AvgIterationDuration)
	}
	// Damage over the real fight length: the health plus the overkill of the last hit.
	dist := result.RaidMetrics.Dps
	if dist.Stdev == 0 {
		t.Error("every iteration has the same DPS")
	}
	if damage := dist.Avg * result.AvgIterationDuration; math.Abs(damage/health-1) > 0.05 {
		t.Errorf("%v DPS over %v s is %v damage, want about %v", dist.Avg, result.AvgIterationDuration, damage, health)
	}
}

func TestHealthFightEndsAtDuration(t *testing.T) {
	result := runHealthFight(t, healthFightRequest(t, 1e9, 60))
	if result.AvgIterationDuration != 60 {
		t.Errorf("fight took %v s, want the 60 s limit", result.AvgIterationDuration)
	}
}

func TestHealthFightWithoutHealthUsesDuration(t *testing.T) {
	request := healthFightRequest(t, 0, 60)
	withToggle := runHealthFight(t, request)
	request.Encounter.UseHealth = false
	without := runHealthFight(t, request)
	if withToggle.RaidMetrics.Dps.Avg != without.RaidMetrics.Dps.Avg || withToggle.AvgIterationDuration != 60 {
		t.Errorf("%v DPS over %v s, want %v over 60 s", withToggle.RaidMetrics.Dps.Avg, withToggle.AvgIterationDuration, without.RaidMetrics.Dps.Avg)
	}
}

func TestHealthFightInstantKill(t *testing.T) {
	result := runHealthFight(t, healthFightRequest(t, 1, 60))
	if dps := result.RaidMetrics.Dps.Avg; math.IsNaN(dps) || math.IsInf(dps, 0) || result.AvgIterationDuration >= 10 {
		t.Errorf("%v DPS over %v s", dps, result.AvgIterationDuration)
	}
}

func TestHealthFightSplitAndReplay(t *testing.T) {
	request := healthFightRequest(t, 500_000, 300)
	single := runHealthFight(t, request)
	merged := runSplitAndCombine(t, request, 4)
	if !closeEnough(single.AvgIterationDuration, merged.AvgIterationDuration) {
		t.Errorf("avg iteration duration %v, merged %v", single.AvgIterationDuration, merged.AvgIterationDuration)
	}
	checkDist(t, "raid dps", single.RaidMetrics.Dps, merged.RaidMetrics.Dps)

	dist := single.RaidMetrics.Dps
	if got := replaySeed(t, request, dist.MaxSeed).RaidMetrics.Dps.Avg; got != dist.Max {
		t.Errorf("best seed %d replays %v DPS, want %v", dist.MaxSeed, got, dist.Max)
	}
}
