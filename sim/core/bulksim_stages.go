package core

import (
	"context"
	"errors"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"

	goproto "google.golang.org/protobuf/proto"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// The staged batch sim, after the MoP sim's (sim/core/bulk there).
//
// Every combination runs on the same seed sequence (iteration i reseeds to seed + i), so two
// combinations' per-iteration DPS can be compared pairwise, which cancels most of the noise they
// share. That lets the batch:
//  1. sim every combination a little (the low stage) and drop the ones statistically behind the
//     cutoff, the last row the results show (MoP culls against the leader, which hid real
//     upgrades from the rows under the top few; Forever culls against the cutoff too),
//  2. sim the rest more (medium) and drop again,
//  3. bring the rest to the final precision (high), with the user's iteration count as the minimum,
//  4. give the top results extra iterations until their order is settled (the finalist tie-break).
//
// Each stage continues the previous one: an entry's next sim starts at seed + its iterations so far
// and is merged into its result, exactly as if it had run them all at once. The equipped gear (the
// baseline) is simmed in lockstep with the combinations, so it always has as many iterations.
//
// ui/core/bulk_sim_concurrent.ts mirrors this file for the browser, so the browser and the local app
// behave the same: keep the two in step.

const (
	// The top results that get the finalist tie-break.
	bulkSimFinalists = 5
	// Smaller batches skip straight to the high stage.
	bulkSimMinStagedCombinations = 20
	bulkSimCullingCoefficient    = 1.35
	bulkSimCombinationLogMin     = 10.0
	bulkSimMaxAdaptivePasses     = 2
	// An adaptive pass can grow a stage to at most this many times its iterations.
	bulkSimAdaptiveMaxIterationMultiplier = 4
	// The finalist tie-break adds at most this many times the iterations run so far.
	bulkSimFinalistMaxExtraIterationMultiplier = 3
	bulkSimSurvivorSoftCapMultiplier           = 2
	bulkSimLowStageSurvivorScaleReference      = 1000
	bulkSimMediumStageSurvivorScaleReference   = 100
	// The two-sided 95% z threshold.
	bulkSimZ95 = 1.96
)

// The marginal cull test compares the sum of both candidates' half-widths, sqrt(2) wider than the
// standard error of the difference it really tests. Keeping that factor with the paired estimate
// means pairing only removes the noise the shared seeds cancel, without tightening the test (MoP).
var bulkSimPairedIntervalConservatism = math.Sqrt2

type bulkSimStageConfig struct {
	stage proto.BulkSimStage
	// The high stage uses the user's iteration count instead, when it's set.
	minIterations  int64
	targetErrorPct float64
	// The best this many always survive the stage, and at least the rows the results show.
	minSurvivors int
	// 0: the stage keeps everything. Never under the rows the results show.
	maxSurvivors       int
	cullingCoefficient float64
}

var bulkSimStageConfigs = []bulkSimStageConfig{
	{stage: proto.BulkSimStage_BulkSimStageLow, minIterations: 100, targetErrorPct: 1, minSurvivors: 20, maxSurvivors: 100, cullingCoefficient: bulkSimCullingCoefficient},
	{stage: proto.BulkSimStage_BulkSimStageMedium, minIterations: 1000, targetErrorPct: 0.2, minSurvivors: 5, maxSurvivors: 25, cullingCoefficient: bulkSimCullingCoefficient},
	{stage: proto.BulkSimStage_BulkSimStageHigh, minIterations: 1000, targetErrorPct: 0.05},
}

// bulkSimEntry is one combination, or the equipped gear, and everything simmed for it so far.
type bulkSimEntry struct {
	combo singleBulkSim
	// Slimmed (slimBulkSimResult); the raid DPS and the first party's HPS keep their per-iteration values.
	result *proto.RaidSimResult
	// Healers are ranked by HPS: their DPS is 0, or melee noise (a Holy Paladin's).
	rankByHps bool
}

// The metric the batch ranks by: raid DPS, or for healers the first party's HPS (the player's: in a healer
// sim the raid's has the co-healers' healing in it, which the player's gear only shifts between healers).
func (e *bulkSimEntry) score() *proto.DistributionMetrics {
	if e.rankByHps {
		if parties := e.result.GetRaidMetrics().GetParties(); len(parties) > 0 {
			return parties[0].GetHps()
		}
		return nil
	}
	return e.result.GetRaidMetrics().GetDps()
}

func (e *bulkSimEntry) iterations() int64 {
	return int64(len(e.score().GetAllValues()))
}

func (e *bulkSimEntry) avg() float64 {
	return e.score().GetAvg()
}

// bulkSimExtend sims each entry iterations[i] more, continuing its seed sequence (seed + its
// iterations so far), and merges that into its result.
type bulkSimExtend func(ctx context.Context, stage proto.BulkSimStage, entries []*bulkSimEntry, iterations []int64) error

// Sims every entry that has fewer than target iterations up to target.
func bulkSimExtendTo(ctx context.Context, stage proto.BulkSimStage, entries []*bulkSimEntry, target int64, extend bulkSimExtend) error {
	var todo []*bulkSimEntry
	var deltas []int64
	for _, entry := range entries {
		if delta := target - entry.iterations(); delta > 0 {
			todo = append(todo, entry)
			deltas = append(deltas, delta)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	return extend(ctx, stage, todo, deltas)
}

// runBulkSimStages runs a plan's stages and returns the equipped gear and the combinations that
// made it through, simmed.
func runBulkSimStages(ctx context.Context, plan *bulkSimPlan, extend bulkSimExtend) (*bulkSimEntry, []*bulkSimEntry, error) {
	baseline := &bulkSimEntry{combo: plan.baseCombo, rankByHps: plan.rankByHps}
	candidates := make([]*bulkSimEntry, 0, len(plan.combos))
	for _, combo := range plan.combos {
		if !combo.isBase() {
			candidates = append(candidates, &bulkSimEntry{combo: combo, rankByHps: plan.rankByHps})
		}
	}

	// Culling intervals are corrected for how many combinations the run started with, not how many
	// are left: the survivors were picked by the same noisy numbers (MoP).
	originalCount := len(candidates)
	// The culling keeps every combination that could still be one of the rows shown.
	shownRows := max(plan.maxResults, 1)

	// Versions of a gear set (the page's gem pass) are settled first, whatever the batch's size or Fast
	// Mode, with the low and medium stages' precision: they share the seeds, so the worse ones fall
	// behind fast. Versions still tied after that are within about 0.1% of each other, so only each
	// set's best goes on: simming every version to full precision would multiply the batch's cost.
	for _, config := range bulkSimStageConfigs[:2] {
		if bulkSimGearSetCount(candidates) == len(candidates) {
			break
		}
		iterations, err := runBulkSimStage(ctx, config, plan.iterations, baseline, candidates, extend)
		if err != nil {
			return nil, nil, err
		}
		candidates = cullBulkSimVersions(candidates, iterations, config.cullingCoefficient*bulkSimCombinationErrorMultiplier(originalCount))
	}
	candidates = bulkSimBestPerGearSet(candidates)

	legacy := !plan.fastMode || bulkSimShouldUseLegacy(plan.iterations, len(candidates), shownRows)
	for _, config := range bulkSimStageConfigs {
		if legacy && config.stage != proto.BulkSimStage_BulkSimStageHigh {
			continue
		}
		if !bulkSimShouldRunStage(config, len(candidates), shownRows) {
			continue
		}
		iterations, err := runBulkSimStage(ctx, config, plan.iterations, baseline, candidates, extend)
		if err != nil {
			return nil, nil, err
		}
		if config.maxSurvivors > 0 {
			candidates = selectBulkSimSurvivors(candidates, iterations, config, originalCount, shownRows)
		}
	}

	if err := runBulkSimFinalistStage(ctx, baseline, candidates, extend); err != nil {
		return nil, nil, err
	}
	return baseline, candidates, nil
}

// Runs one low/medium/high stage and returns its iteration count. The equipped gear goes first: its
// spread sets how many iterations the stage needs for its target precision. Then every
// combination is brought to that count, with up to bulkSimMaxAdaptivePasses more passes if the
// observed precision still misses the target.
func runBulkSimStage(ctx context.Context, config bulkSimStageConfig, userIterations int64, baseline *bulkSimEntry, candidates []*bulkSimEntry, extend bulkSimExtend) (int64, error) {
	minIterations := bulkSimStageMinIterations(config, userIterations)
	if err := bulkSimExtendTo(ctx, config.stage, []*bulkSimEntry{baseline}, minIterations, extend); err != nil {
		return 0, err
	}

	iterations := max(minIterations, bulkSimTargetIterations(config.targetErrorPct, baseline.score(), len(candidates)), baseline.iterations())
	all := append([]*bulkSimEntry{baseline}, candidates...)
	if err := bulkSimExtendTo(ctx, config.stage, all, iterations, extend); err != nil {
		return 0, err
	}

	maxAdaptiveIterations := iterations * bulkSimAdaptiveMaxIterationMultiplier
	for pass := 1; pass <= bulkSimMaxAdaptivePasses; pass++ {
		if bulkSimObservedStageErrorPct(all, iterations, len(candidates)) <= config.targetErrorPct {
			break
		}
		target := min(maxAdaptiveIterations, max(iterations+1, bulkSimStageTargetIterations(config.targetErrorPct, all, len(candidates))))
		if target <= iterations {
			break
		}
		if err := bulkSimExtendTo(ctx, config.stage, all, target, extend); err != nil {
			return 0, err
		}
		iterations = target
	}
	return iterations, nil
}

// The finalist tie-break: the top bulkSimFinalists results (and the equipped gear, in lockstep) get
// more iterations, doubling each round, until every neighbor in their order is statistically
// separated or bulkSimFinalistMaxExtraIterationMultiplier times their iterations were added.
func runBulkSimFinalistStage(ctx context.Context, baseline *bulkSimEntry, results []*bulkSimEntry, extend bulkSimExtend) error {
	// One version per gear set: the results show each set once.
	finalists := topBulkSimEntries(bulkSimBestPerGearSet(results), bulkSimFinalists)
	if len(finalists) < 2 {
		return nil
	}
	iterations := baseline.iterations()
	for _, finalist := range finalists {
		if finalist.iterations() != iterations {
			return nil
		}
	}
	if iterations == 0 || !bulkSimUnresolvedFinalistPair(finalists) {
		return nil
	}

	budget := iterations * bulkSimFinalistMaxExtraIterationMultiplier
	var used int64
	for used < budget && bulkSimUnresolvedFinalistPair(finalists) {
		additional := min(iterations+used, budget-used)
		all := append([]*bulkSimEntry{baseline}, finalists...)
		if err := bulkSimExtendTo(ctx, proto.BulkSimStage_BulkSimStageFinalist, all, iterations+used+additional, extend); err != nil {
			return err
		}
		used += additional
		finalists = topBulkSimEntries(finalists, len(finalists))
	}
	return nil
}

func bulkSimStageMinIterations(config bulkSimStageConfig, userIterations int64) int64 {
	if config.stage == proto.BulkSimStage_BulkSimStageHigh && userIterations > 0 {
		return userIterations
	}
	return config.minIterations
}

// How many combinations a stage keeps at most, before the soft cap. Big batches keep more, and a
// stage always has room for the rows the results show.
func bulkSimStageMaxSurvivors(config bulkSimStageConfig, count int, shownRows int) int {
	if config.maxSurvivors == 0 {
		return 0
	}
	var reference int
	switch config.stage {
	case proto.BulkSimStage_BulkSimStageLow:
		reference = bulkSimLowStageSurvivorScaleReference
	case proto.BulkSimStage_BulkSimStageMedium:
		reference = bulkSimMediumStageSurvivorScaleReference
	default:
		return max(config.maxSurvivors, shownRows)
	}
	maxSurvivors := config.maxSurvivors
	if count > reference {
		scale := math.Sqrt(float64(count) / float64(reference))
		maxSurvivors = max(maxSurvivors, int(math.Ceil(float64(config.maxSurvivors)*scale)))
	}
	return max(maxSurvivors, shownRows)
}

// A culling stage only runs when there's more to cull than it would keep.
func bulkSimShouldRunStage(config bulkSimStageConfig, count int, shownRows int) bool {
	maxSurvivors := bulkSimStageMaxSurvivors(config, count, shownRows)
	return maxSurvivors == 0 || count > maxSurvivors
}

// Small batches, and ones where the culling stages wouldn't save iterations, only run the high
// stage (MoP's "legacy" bulk sim).
func bulkSimShouldUseLegacy(userIterations int64, count int, shownRows int) bool {
	if count < bulkSimMinStagedCombinations {
		return true
	}
	return bulkSimStagedIterationsUpperBound(userIterations, count, shownRows) >= userIterations*int64(count)
}

func bulkSimStagedIterationsUpperBound(userIterations int64, count int, shownRows int) int64 {
	remaining := count
	var iterations int64
	for _, config := range bulkSimStageConfigs {
		if config.stage == proto.BulkSimStage_BulkSimStageHigh {
			break
		}
		if !bulkSimShouldRunStage(config, remaining, shownRows) {
			continue
		}
		iterations += bulkSimStageMinIterations(config, userIterations) * int64(remaining+1)
		remaining = min(remaining, bulkSimStageMaxSurvivors(config, remaining, shownRows))
	}
	return iterations + userIterations*int64(remaining+1)
}

// A practical stand-in for a multiple-comparison correction: more combinations get slightly wider
// intervals, without the full Bonferroni cost (MoP).
func bulkSimCombinationErrorMultiplier(count int) float64 {
	return math.Sqrt(math.Max(1, math.Log10(math.Max(float64(count), bulkSimCombinationLogMin))))
}

// The iterations for a standard error of targetErrorPct of the mean: stdev / sqrt(iterations).
func bulkSimTargetIterations(targetErrorPct float64, dps *proto.DistributionMetrics, count int) int64 {
	if dps == nil || dps.Avg <= 0 {
		return 0
	}
	targetError := dps.Avg * targetErrorPct / 100
	if targetError <= 0 {
		return 0
	}
	// x*x rather than Pow: exact in both Go and JS, so the browser's copy rounds the same way.
	ratio := dps.Stdev * bulkSimCombinationErrorMultiplier(count) / targetError
	return int64(math.Ceil(ratio * ratio))
}

func bulkSimStageTargetIterations(targetErrorPct float64, entries []*bulkSimEntry, count int) int64 {
	var target int64
	for _, entry := range entries {
		target = max(target, bulkSimTargetIterations(targetErrorPct, entry.score(), count))
	}
	return target
}

func bulkSimDpsError(dps *proto.DistributionMetrics, iterations int64) float64 {
	if dps == nil || iterations <= 0 {
		return 0
	}
	return dps.Stdev / math.Sqrt(float64(iterations))
}

// The worst relative error among the entries; one noisy entry can still sway the culling.
func bulkSimObservedStageErrorPct(entries []*bulkSimEntry, iterations int64, count int) float64 {
	var worst float64
	for _, entry := range entries {
		dps := entry.score()
		if dps == nil || dps.Avg <= 0 {
			continue
		}
		worst = math.Max(worst, bulkSimDpsError(dps, iterations)*bulkSimCombinationErrorMultiplier(count)/dps.Avg*100)
	}
	return worst
}

// bulkSimPairedDiff returns the mean per-iteration DPS difference a - b over the iterations both
// ran (the same seeds, since every entry continues one seed sequence), and its standard error.
// ok is false when either has no per-iteration values.
func bulkSimPairedDiff(a *bulkSimEntry, b *bulkSimEntry) (diff float64, stdErr float64, ok bool) {
	aValues, bValues := a.score().GetAllValues(), b.score().GetAllValues()
	n := min(len(aValues), len(bValues))
	if n == 0 {
		return 0, 0, false
	}
	var sum, sumSq float64
	for i := 0; i < n; i++ {
		d := aValues[i] - bValues[i]
		sum += d
		sumSq += d * d
	}
	count := float64(n)
	mean := sum / count
	variance := math.Max(0, sumSq/count-mean*mean)
	return mean, math.Sqrt(variance / count), true
}

// Keeps the combinations that could still plausibly be one of the rows shown. The best shownRows
// (at least minSurvivors) by mean always stay; any other stays unless it's further behind the
// cutoff, the last of those, than the culling interval. So a gear set is only dropped when it
// statistically can't make the list, and every row shown is one of the true best. A soft cap keeps
// a stage from passing on everything when many results are tied (MoP).
func selectBulkSimSurvivors(results []*bulkSimEntry, iterations int64, config bulkSimStageConfig, originalCount int, shownRows int) []*bulkSimEntry {
	intervalMultiplier := config.cullingCoefficient * bulkSimCombinationErrorMultiplier(originalCount)
	// Big batches keep more, counted in gear sets: versions of one set don't make a batch bigger.
	maxSurvivors := bulkSimStageMaxSurvivors(config, bulkSimGearSetCount(results), shownRows)
	results = cullBulkSimVersions(results, iterations, intervalMultiplier)
	if maxSurvivors == 0 || len(results) <= maxSurvivors {
		return results
	}

	// maxSurvivors is at least shownRows, so there's a cutoff and something past it.
	ranked := topBulkSimEntries(results, len(results))
	keep := min(max(config.minSurvivors, shownRows), len(ranked))
	cutoff := ranked[keep-1]
	cutoffLowerBound := cutoff.avg() - bulkSimDpsError(cutoff.score(), iterations)*intervalMultiplier

	survivors := slices.Clone(ranked[:keep])
	for _, result := range ranked[keep:] {
		if bulkSimIsCulled(result, cutoff, cutoffLowerBound, iterations, intervalMultiplier) {
			continue
		}
		survivors = append(survivors, result)
	}

	if softCap := maxSurvivors * bulkSimSurvivorSoftCapMultiplier; len(survivors) > softCap {
		survivors = topBulkSimEntries(survivors, softCap)
	}
	return survivors
}

// Versions of one gear set (its items gemmed differently, see BulkSimCandidate.gear_set) share the
// seeds, so the set's best version pulls ahead of worse ones quickly. Those statistically behind it
// are dropped, by the same test as the cull, so they don't take the places of other gear sets.
func cullBulkSimVersions(results []*bulkSimEntry, iterations int64, intervalMultiplier float64) []*bulkSimEntry {
	best := map[int]*bulkSimEntry{}
	for _, result := range results {
		if b, ok := best[result.combo.gearSet]; !ok || result.avg() > b.avg() {
			best[result.combo.gearSet] = result
		}
	}
	if len(best) == len(results) {
		return results
	}
	kept := make([]*bulkSimEntry, 0, len(best))
	for _, result := range results {
		b := best[result.combo.gearSet]
		bLowerBound := b.avg() - bulkSimDpsError(b.score(), iterations)*intervalMultiplier
		if result != b && bulkSimIsCulled(result, b, bLowerBound, iterations, intervalMultiplier) {
			continue
		}
		kept = append(kept, result)
	}
	return kept
}

// The best version of each gear set, in the entries' order.
func bulkSimBestPerGearSet(entries []*bulkSimEntry) []*bulkSimEntry {
	best := map[int]*bulkSimEntry{}
	for _, entry := range entries {
		if b, ok := best[entry.combo.gearSet]; !ok || entry.avg() > b.avg() {
			best[entry.combo.gearSet] = entry
		}
	}
	bestOnly := make([]*bulkSimEntry, 0, len(best))
	for _, entry := range entries {
		if best[entry.combo.gearSet] == entry {
			bestOnly = append(bestOnly, entry)
		}
	}
	return bestOnly
}

func bulkSimGearSetCount(entries []*bulkSimEntry) int {
	gearSets := map[int]struct{}{}
	for _, entry := range entries {
		gearSets[entry.combo.gearSet] = struct{}{}
	}
	return len(gearSets)
}

// Whether a combination is far enough behind best (the cutoff, or its gear set's best version) to
// drop. Paired over the shared seeds when possible, else comparing both confidence intervals.
func bulkSimIsCulled(result *bulkSimEntry, best *bulkSimEntry, bestLowerBound float64, iterations int64, intervalMultiplier float64) bool {
	if _, pairedErr, ok := bulkSimPairedDiff(result, best); ok {
		return best.avg()-result.avg() > pairedErr*intervalMultiplier*bulkSimPairedIntervalConservatism
	}
	return result.avg()+bulkSimDpsError(result.score(), iterations)*intervalMultiplier < bestLowerBound
}

// Whether two neighbors in the finalists' order (sorted by mean) still can't be told apart.
func bulkSimUnresolvedFinalistPair(sortedFinalists []*bulkSimEntry) bool {
	for i := 0; i+1 < len(sortedFinalists); i++ {
		upper, lower := sortedFinalists[i], sortedFinalists[i+1]
		_, pairedErr, ok := bulkSimPairedDiff(lower, upper)
		if !ok || pairedErr == 0 {
			continue
		}
		if math.Abs(upper.avg()-lower.avg()) <= bulkSimZ95*pairedErr {
			return true
		}
	}
	return false
}

// Whether a and b are statistically different (95%): paired over their shared seeds when possible,
// else an unpaired z-test.
func bulkSimSignificantlyDifferent(a *bulkSimEntry, b *bulkSimEntry) bool {
	if diff, pairedErr, ok := bulkSimPairedDiff(a, b); ok {
		return math.Abs(diff) > bulkSimZ95*pairedErr
	}
	aErr, bErr := bulkSimDpsError(a.score(), a.iterations()), bulkSimDpsError(b.score(), b.iterations())
	return math.Abs(a.avg()-b.avg()) > bulkSimZ95*math.Sqrt(aErr*aErr+bErr*bErr)
}

// The best entries by mean, best first; ties keep their order.
func topBulkSimEntries(entries []*bulkSimEntry, limit int) []*bulkSimEntry {
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, func(a, b *bulkSimEntry) int {
		switch {
		case a.avg() > b.avg():
			return -1
		case a.avg() < b.avg():
			return 1
		}
		return 0
	})
	if len(sorted) > limit {
		sorted = sorted[:limit]
	}
	return sorted
}

// bulkSimResultFromStages builds what the batch tab shows: the results and the equipped gear, best
// first, at most maxResults rows, each with its precision and its statistical ties. Each gear set
// shows once, with its best version.
func bulkSimResultFromStages(baseline *bulkSimEntry, results []*bulkSimEntry, maxResults int) *proto.BulkSimResult {
	rows := topBulkSimEntries(append(bulkSimBestPerGearSet(results), baseline), maxResults)

	result := &proto.BulkSimResult{
		EquippedGearResult: bulkSimComboResult(baseline),
		RankByHps:          baseline.rankByHps,
	}
	for i, entry := range rows {
		row := bulkSimComboResult(entry)
		if entry != baseline {
			row.ItemsAdded = entry.combo.cl.AddedItems
			row.TalentLoadout = entry.combo.cl.TalentLoadout
			row.SameAsEquipped = !bulkSimSignificantlyDifferent(entry, baseline)
		}
		if i > 0 {
			row.TiedWithPrevious = !bulkSimSignificantlyDifferent(entry, rows[i-1])
		}
		result.Results = append(result.Results, row)
	}
	return result
}

func bulkSimComboResult(entry *bulkSimEntry) *proto.BulkComboResult {
	return &proto.BulkComboResult{
		UnitMetrics: entry.result.GetRaidMetrics().GetParties()[0].GetPlayers()[0],
		DpsError:    bulkSimZ95 * bulkSimDpsError(entry.score(), entry.iterations()),
		Iterations:  int32(entry.iterations()),
	}
}

// slimBulkSimResult drops what the batch doesn't show (per-action, aura, resource and pet metrics,
// targets, logs) and every per-iteration value but the raid DPS's and HPS's (the ranking metrics),
// so big batches stay small.
func slimBulkSimResult(result *proto.RaidSimResult) *proto.RaidSimResult {
	result.Logs = ""
	clearValues := func(dists ...*proto.DistributionMetrics) {
		for _, dist := range dists {
			if dist != nil {
				dist.AllValues = nil
			}
		}
	}
	for i, party := range result.GetRaidMetrics().GetParties() {
		clearValues(party.Dps)
		if i > 0 {
			clearValues(party.Hps) // the first party's ranks healers (bulkSimEntry.score)
		}
		for _, player := range party.Players {
			player.Actions, player.Auras, player.Resources, player.Pets = nil, nil, nil, nil
			clearValues(player.Dps, player.Dpasp, player.Threat, player.Dtps, player.Tmi, player.Hps, player.Tto)
		}
	}
	// Merging reads the targets, so the encounter metrics stay, empty.
	if result.EncounterMetrics == nil {
		result.EncounterMetrics = &proto.EncounterMetrics{}
	}
	result.EncounterMetrics.Targets = nil
	return result
}

// nativeExtend sims on this machine: one sim per CPU core at a time (one at a time in a wasm
// worker), reporting the stage's progress every second.
func (b *bulkSimRunner) nativeExtend(progress chan *proto.ProgressMetrics) bulkSimExtend {
	return func(ctx context.Context, stage proto.BulkSimStage, entries []*bulkSimEntry, iterations []int64) error {
		var totalIterations int64
		for _, n := range iterations {
			totalIterations += n
		}

		var mu sync.Mutex
		iterationsDone := make([]int64, len(entries))
		completedSims := 0
		report := func() {
			if progress == nil {
				return
			}
			mu.Lock()
			var done int64
			for _, n := range iterationsDone {
				done += n
			}
			metrics := &proto.ProgressMetrics{
				BulkStage:           stage,
				TotalSims:           int32(len(entries)),
				CompletedSims:       int32(completedSims),
				TotalIterations:     int32(totalIterations),
				CompletedIterations: int32(done),
			}
			mu.Unlock()
			progress <- metrics
		}

		stopReporter := make(chan struct{})
		var reporterDone sync.WaitGroup
		reporterDone.Add(1)
		go func() {
			defer reporterDone.Done()
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			report()
			for {
				select {
				case <-stopReporter:
					return
				case <-ctx.Done():
					return
				case <-ticker.C:
					report()
				}
			}
		}()

		errs := make([]error, len(entries))
		tickets := make(chan struct{}, max(1, runtime.NumCPU()))
		var wg sync.WaitGroup
		for i, entry := range entries {
			tickets <- struct{}{}
			// Cancelled: start no more sims (the running ones stop at their next iteration).
			if ctx.Err() != nil {
				<-tickets
				errs[i] = ctx.Err()
				break
			}
			wg.Add(1)
			go func(i int, entry *bulkSimEntry) {
				defer wg.Done()
				defer func() { <-tickets }()

				request := goproto.Clone(entry.combo.req).(*proto.RaidSimRequest)
				request.SimOptions.Iterations = int32(iterations[i])
				request.SimOptions.RandomSeed += entry.iterations()
				request.SimOptions.SaveAllValues = true
				request.SimOptions.DebugFirstIteration = false
				request.SimOptions.Debug = false

				// runSim closes the channel when it's done, except in tests, so read until it returns.
				simProgress := make(chan *proto.ProgressMetrics, 16)
				simDone := make(chan struct{})
				var readerDone sync.WaitGroup
				readerDone.Add(1)
				go func() {
					defer readerDone.Done()
					for {
						select {
						case p, ok := <-simProgress:
							if !ok {
								return
							}
							if p.CompletedIterations > 0 {
								mu.Lock()
								iterationsDone[i] = min(int64(p.CompletedIterations), iterations[i])
								mu.Unlock()
							}
						case <-simDone:
							return
						}
					}
				}()
				simResult := b.SingleRaidSimRunner(ctx, request, simProgress, false)
				close(simDone)
				readerDone.Wait()

				if simResult == nil || simResult.ErrorResult != "" {
					errs[i] = errors.New("simulation failed: " + simResult.GetErrorResult())
					return
				}
				simResult = slimBulkSimResult(simResult)
				if entry.result != nil {
					// In seed order: what was simmed so far comes first.
					simResult = CombineConcurrentSimResults([]*proto.RaidSimResult{entry.result, simResult}, false)
					if simResult.ErrorResult != "" {
						errs[i] = errors.New(simResult.ErrorResult)
						return
					}
				}
				entry.result = simResult

				mu.Lock()
				iterationsDone[i] = iterations[i]
				completedSims++
				mu.Unlock()
			}(i, entry)
		}
		wg.Wait()
		close(stopReporter)
		reporterDone.Wait()
		report()

		return errors.Join(errs...)
	}
}
