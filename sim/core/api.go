// Proto-based function interface for the simulator
package core

import (
	"context"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

/**
 * Returns character stats taking into account gear / buffs / consumes / etc
 */
func ComputeStats(csr *proto.ComputeStatsRequest) *proto.ComputeStatsResult {
	encounter := csr.Encounter
	if encounter == nil {
		encounter = &proto.Encounter{}
	}

	_, raidStats, encounterStats := NewEnvironment(csr.Raid, encounter, true)

	return &proto.ComputeStatsResult{
		RaidStats:      raidStats,
		EncounterStats: encounterStats,
	}
}

/**
 * Returns stat weights and EP values, with standard deviations, for all stats.
 */
func StatWeights(request *proto.StatWeightsRequest) *proto.StatWeightsResult {
	result := CalcStatWeight(request, stats.Stat(request.EpReferenceStat), nil)
	return result.ToProto()
}

func StatWeightsAsync(request *proto.StatWeightsRequest, progress chan *proto.ProgressMetrics) {
	go func() {
		result := CalcStatWeight(request, stats.Stat(request.EpReferenceStat), progress)
		progress <- &proto.ProgressMetrics{
			FinalWeightResult: result.ToProto(),
		}
	}()
}

/**
 * Runs multiple iterations of the sim with a full raid.
 */
func RunRaidSim(request *proto.RaidSimRequest) *proto.RaidSimResult {
	return RunSim(request, nil)
}

func RunRaidSimAsync(request *proto.RaidSimRequest, progress chan *proto.ProgressMetrics) {
	go RunSim(request, progress)
}

// Like RunRaidSimAsync, but spread over splitCount goroutines (native multi-core).
// Stops (with a SimCancelledError result) once ctx is done.
func RunRaidSimConcurrentAsync(ctx context.Context, request *proto.RaidSimRequest, splitCount int32, progress chan *proto.ProgressMetrics) {
	go RunConcurrentRaidSimWithContext(ctx, request, splitCount, progress)
}

/**
 * Multi-core helpers for the web worker pool: split one sim into several, and merge their results.
 */
func SplitRaidSimRequest(request *proto.RaidSimRequestSplitRequest) *proto.RaidSimRequestSplitResult {
	return SplitSimRequestForConcurrency(request.Request, request.SplitCount)
}

func CombineRaidSimResults(request *proto.RaidSimResultCombinationRequest) *proto.RaidSimResult {
	return CombineConcurrentSimResults(request.Results, false)
}

/**
 * Stat weights in steps, so each sim can be split over multiple web workers:
 * build the sim requests, run them, then compute the weights from their results.
 */
func StatWeightRequests(request *proto.StatWeightsRequest) *proto.StatWeightRequestsData {
	return BuildStatWeightRequests(request)
}

func StatWeightCompute(request *proto.StatWeightsCalcRequest) *proto.StatWeightsResult {
	if errStr := statWeightsCalcError(request); errStr != "" {
		return &proto.StatWeightsResult{ErrorResult: errStr}
	}
	return ComputeStatWeights(request).ToProto()
}

func RunBulkSim(request *proto.BulkSimRequest) *proto.BulkSimResult {
	return BulkSim(context.Background(), request, nil)
}

func RunBulkSimAsync(ctx context.Context, request *proto.BulkSimRequest, progress chan *proto.ProgressMetrics) {
	go BulkSim(ctx, request, progress)
}
