package core

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

// Multi-core support, ported from the Cata/MoP sims: one sim's iterations are split over
// several independent sims (web workers in the browser, goroutines natively) and the results
// are merged back together.
//
// Every iteration reseeds its RNG to RandomSeed+i, so starting each split at the seed of its
// first global iteration makes the merged result reproduce a single-core run iteration by
// iteration (as long as no spec leaks state from one iteration into the next).

// Splits a sim into min(splitCount, iterations) sims.
func SplitSimRequestForConcurrency(request *proto.RaidSimRequest, splitCount int32) *proto.RaidSimRequestSplitResult {
	res := &proto.RaidSimRequestSplitResult{}

	if splitCount <= 0 {
		res.ErrorResult = "Split count can't be 0 or negative!"
		return res
	}
	if request.SimOptions == nil || request.SimOptions.Iterations <= 0 {
		res.ErrorResult = "Iterations can't be 0 or negative!"
		return res
	}

	base := googleProto.Clone(request).(*proto.RaidSimRequest)
	// A zero seed means "random". Pick it once here, so all splits continue one seed sequence.
	if base.SimOptions.RandomSeed == 0 {
		base.SimOptions.RandomSeed = time.Now().UnixNano()
	}

	splitCount = min(splitCount, base.SimOptions.Iterations)
	iterPerSplit := base.SimOptions.Iterations / splitCount

	split := make([]*proto.RaidSimRequest, splitCount)
	nextStartSeed := base.SimOptions.RandomSeed
	for i := range split {
		split[i] = googleProto.Clone(base).(*proto.RaidSimRequest)
		split[i].SimOptions.Iterations = iterPerSplit
		if i == 0 {
			split[i].SimOptions.Iterations += base.SimOptions.Iterations % splitCount
		} else {
			split[i].SimOptions.DebugFirstIteration = false // Only the first split produces the timeline logs.
		}
		split[i].SimOptions.RandomSeed = nextStartSeed
		nextStartSeed += int64(split[i].SimOptions.Iterations)
	}

	res.SplitsDone = splitCount
	res.Requests = split
	return res
}

// Merges the results of split sims, which must be given in split order.
func CombineConcurrentSimResults(results []*proto.RaidSimResult, isDebug bool) *proto.RaidSimResult {
	if len(results) == 0 {
		return &proto.RaidSimResult{ErrorResult: "No sim results to combine!"}
	}
	for _, r := range results {
		if r == nil {
			return &proto.RaidSimResult{ErrorResult: "Missing one or more split sim results!"}
		}
		if r.ErrorResult != "" {
			return r
		}
	}
	if len(results) == 1 {
		return results[0]
	}

	combined := googleProto.Clone(results[0]).(*proto.RaidSimResult)
	totalDuration := combined.AvgIterationDuration * float64(iterationsOf(combined))
	for _, add := range results[1:] {
		mergeRaidResult(combined, add)
		totalDuration += add.AvgIterationDuration * float64(iterationsOf(add))
		if isDebug {
			combined.Logs += "-SIMSTART-\n" + add.Logs
		}
	}
	combined.AvgIterationDuration = totalDuration / float64(combined.IterationsDone)
	return combined
}

func iterationsOf(r *proto.RaidSimResult) int32 {
	if r.IterationsDone > 0 {
		return r.IterationsDone
	}
	return r.GetRaidMetrics().GetDps().GetAggregatorData().GetN()
}

func mergeRaidResult(base *proto.RaidSimResult, add *proto.RaidSimResult) {
	base.IterationsDone = iterationsOf(base) + iterationsOf(add)

	mergeDist(base.RaidMetrics.Dps, add.RaidMetrics.Dps)
	mergeDist(base.RaidMetrics.Hps, add.RaidMetrics.Hps)
	for i, party := range add.RaidMetrics.Parties {
		baseParty := base.RaidMetrics.Parties[i]
		mergeDist(baseParty.Dps, party.Dps)
		mergeDist(baseParty.Hps, party.Hps)
		for j, player := range party.Players {
			mergeUnit(baseParty.Players[j], player)
		}
	}
	for i, target := range add.EncounterMetrics.Targets {
		mergeUnit(base.EncounterMetrics.Targets[i], target)
	}
	mergeHealingEncounter(base.HealingEncounterMetrics, add.HealingEncounterMetrics)
}

// mergeHealingEncounter weighs the splits' averages by their iterations.
func mergeHealingEncounter(base *proto.HealingEncounterMetrics, add *proto.HealingEncounterMetrics) {
	if base == nil || add == nil {
		return
	}
	nb, na := float64(distN(base.DamageTaken)), float64(distN(add.DamageTaken))
	n := nb + na
	if n == 0 {
		return
	}
	avg := func(b, a float64) float64 { return (b*nb + a*na) / n }
	base.AbsorbedPerSecond = avg(base.AbsorbedPerSecond, add.AbsorbedPerSecond)
	base.UnhealedPerSecond = avg(base.UnhealedPerSecond, add.UnhealedPerSecond)
	base.SecondsBelow_35 = avg(base.SecondsBelow_35, add.SecondsBelow_35)
	for i, u := range add.Units {
		if i >= len(base.Units) {
			break
		}
		bu := base.Units[i]
		bu.DamageTakenPerSecond = avg(bu.DamageTakenPerSecond, u.DamageTakenPerSecond)
		bu.HealingTakenPerSecond = avg(bu.HealingTakenPerSecond, u.HealingTakenPerSecond)
		bu.Deaths = avg(bu.Deaths, u.Deaths)
		bu.SecondsBelow_35 = avg(bu.SecondsBelow_35, u.SecondsBelow_35)
	}
	mergeDist(base.DamageTaken, add.DamageTaken)
	mergeDist(base.Deaths, add.Deaths)
}

// Sample count (iterations) behind a distribution.
func distN(d *proto.DistributionMetrics) int32 {
	return d.GetAggregatorData().GetN()
}

func mergeDist(base *proto.DistributionMetrics, add *proto.DistributionMetrics) {
	if base == nil || add == nil {
		return
	}
	if base.AggregatorData == nil || add.AggregatorData == nil {
		panic("Split sim results are missing aggregator data!")
	}
	nb, na := float64(base.AggregatorData.N), float64(add.AggregatorData.N)
	n := nb + na
	if n == 0 {
		return
	}

	// The splits run consecutive iterations, so ties go the same way as in one long run:
	// the first maximum and the last minimum win.
	if na > 0 && (nb == 0 || add.Max > base.Max) {
		base.Max, base.MaxSeed = add.Max, add.MaxSeed
	}
	if na > 0 && (nb == 0 || add.Min <= base.Min) {
		base.Min, base.MinSeed = add.Min, add.MinSeed
	}

	base.Avg = (base.Avg*nb + add.Avg*na) / n
	base.AggregatorData.N += add.AggregatorData.N
	base.AggregatorData.SumSq += add.AggregatorData.SumSq
	base.Stdev = math.Sqrt(math.Max(0, base.AggregatorData.SumSq/n-base.Avg*base.Avg))

	if len(add.Hist) > 0 && base.Hist == nil {
		base.Hist = make(map[int32]int32, len(add.Hist))
	}
	for k, v := range add.Hist {
		base.Hist[k] += v
	}
	// base holds the earlier iterations, so its seed stays the bucket's first.
	if len(add.HistSeeds) > 0 && base.HistSeeds == nil {
		base.HistSeeds = make(map[int32]int64, len(add.HistSeeds))
	}
	for k, v := range add.HistSeeds {
		if _, ok := base.HistSeeds[k]; !ok {
			base.HistSeeds[k] = v
		}
	}
	if len(add.HistDurations) > 0 && base.HistDurations == nil {
		base.HistDurations = make(map[int32]float64, len(add.HistDurations))
	}
	for k, v := range add.HistDurations {
		base.HistDurations[k] += v
	}
	base.AllValues = append(base.AllValues, add.AllValues...)
}

type actionIDKey struct {
	kind uint8
	id   int32
	tag  int32
}

func newActionIDKey(id *proto.ActionID) actionIDKey {
	key := actionIDKey{tag: id.GetTag()}
	switch raw := id.GetRawId().(type) {
	case *proto.ActionID_SpellId:
		key.kind, key.id = 1, raw.SpellId
	case *proto.ActionID_ItemId:
		key.kind, key.id = 2, raw.ItemId
	case *proto.ActionID_OtherId:
		key.kind, key.id = 3, int32(raw.OtherId)
	}
	return key
}

// Keys entries by ID plus how often that ID already appeared, so duplicate IDs pair up in order.
type occurrenceKey[K comparable] struct {
	key K
	nth int
}

func indexByOccurrence[T any, K comparable](items []T, keyOf func(T) K) map[occurrenceKey[K]]T {
	seen := make(map[K]int, len(items))
	out := make(map[occurrenceKey[K]]T, len(items))
	for _, item := range items {
		k := keyOf(item)
		out[occurrenceKey[K]{k, seen[k]}] = item
		seen[k]++
	}
	return out
}

func mergeUnit(base *proto.UnitMetrics, add *proto.UnitMetrics) {
	nb, na := float64(distN(base.Dps)), float64(distN(add.Dps))
	if n := nb + na; n > 0 {
		base.SecondsOomAvg = (base.SecondsOomAvg*nb + add.SecondsOomAvg*na) / n
		base.ChanceOfDeath = (base.ChanceOfDeath*nb + add.ChanceOfDeath*na) / n
	}

	mergeDist(base.Dps, add.Dps)
	mergeDist(base.Dpasp, add.Dpasp)
	mergeDist(base.Threat, add.Threat)
	mergeDist(base.Dtps, add.Dtps)
	mergeDist(base.Tmi, add.Tmi)
	mergeDist(base.Hps, add.Hps)
	mergeDist(base.Tto, add.Tto)
	mergeDist(base.RawHps, add.RawHps)

	base.AgentCasts += add.AgentCasts

	// Actions are emitted from a map, so their order differs between results: match by ID.
	actions := make(map[actionIDKey]*proto.ActionMetrics, len(base.Actions))
	for _, a := range base.Actions {
		actions[newActionIDKey(a.Id)] = a
	}
	for _, addAction := range add.Actions {
		baseAction, ok := actions[newActionIDKey(addAction.Id)]
		if !ok {
			base.Actions = append(base.Actions, googleProto.Clone(addAction).(*proto.ActionMetrics))
			continue
		}
		mergeAction(baseAction, addAction)
	}

	// Auras and resources can be registered mid-fight, so their lists can differ between splits.
	auraKey := func(a *proto.AuraMetrics) actionIDKey { return newActionIDKey(a.Id) }
	auras := indexByOccurrence(base.Auras, auraKey)
	seenAuras := map[actionIDKey]int{}
	for _, addAura := range add.Auras {
		k := auraKey(addAura)
		baseAura, ok := auras[occurrenceKey[actionIDKey]{k, seenAuras[k]}]
		seenAuras[k]++
		if !ok {
			base.Auras = append(base.Auras, googleProto.Clone(addAura).(*proto.AuraMetrics))
			continue
		}
		mergeAura(baseAura, addAura)
	}

	type resourceKey struct {
		action actionIDKey
		typ    proto.ResourceType
	}
	resKey := func(r *proto.ResourceMetrics) resourceKey { return resourceKey{newActionIDKey(r.Id), r.Type} }
	resources := indexByOccurrence(base.Resources, resKey)
	seenResources := map[resourceKey]int{}
	for _, addRes := range add.Resources {
		k := resKey(addRes)
		baseRes, ok := resources[occurrenceKey[resourceKey]{k, seenResources[k]}]
		seenResources[k]++
		if !ok {
			base.Resources = append(base.Resources, googleProto.Clone(addRes).(*proto.ResourceMetrics))
			continue
		}
		baseRes.Events += addRes.Events
		baseRes.Gain += addRes.Gain
		baseRes.ActualGain += addRes.ActualGain
	}

	for i, addPet := range add.Pets {
		if i < len(base.Pets) {
			mergeUnit(base.Pets[i], addPet)
		} else {
			base.Pets = append(base.Pets, googleProto.Clone(addPet).(*proto.UnitMetrics))
		}
	}
}

func mergeAction(base *proto.ActionMetrics, add *proto.ActionMetrics) {
	targets := make(map[int32]*proto.TargetedActionMetrics, len(base.Targets))
	for _, t := range base.Targets {
		targets[t.UnitIndex] = t
	}
	for _, at := range add.Targets {
		bt, ok := targets[at.UnitIndex]
		if !ok {
			base.Targets = append(base.Targets, googleProto.Clone(at).(*proto.TargetedActionMetrics))
			continue
		}
		bt.Casts += at.Casts
		bt.Hits += at.Hits
		bt.Crits += at.Crits
		bt.Misses += at.Misses
		bt.Dodges += at.Dodges
		bt.Parries += at.Parries
		bt.Blocks += at.Blocks
		bt.Glances += at.Glances
		bt.Damage += at.Damage
		bt.Threat += at.Threat
		bt.Healing += at.Healing
		bt.Shielding += at.Shielding
		bt.Overheal += at.Overheal
		bt.CastTimeMs += at.CastTimeMs
		bt.ManualCasts += at.ManualCasts
	}
}

func mergeAura(base *proto.AuraMetrics, add *proto.AuraMetrics) {
	if base.AggregatorData == nil || add.AggregatorData == nil {
		panic("Split sim results are missing aura aggregator data!")
	}
	nb, na := float64(base.AggregatorData.N), float64(add.AggregatorData.N)
	n := nb + na
	if n == 0 {
		return
	}
	base.UptimeSecondsAvg = (base.UptimeSecondsAvg*nb + add.UptimeSecondsAvg*na) / n
	base.ProcsAvg = (base.ProcsAvg*nb + add.ProcsAvg*na) / n
	base.AggregatorData.N += add.AggregatorData.N
	base.AggregatorData.SumSq += add.AggregatorData.SumSq
	base.UptimeSecondsStdev = math.Sqrt(math.Max(0, base.AggregatorData.SumSq/n-base.UptimeSecondsAvg*base.UptimeSecondsAvg))
}

// Runs a sim natively on several goroutines (one per split) and reports merged progress.
// Like RunSim, it sends the final result on progress but does not rely on split channels
// being closed (test-mode sims never close theirs).
func RunConcurrentRaidSim(request *proto.RaidSimRequest, splitCount int32, progress chan *proto.ProgressMetrics) *proto.RaidSimResult {
	return RunConcurrentRaidSimWithContext(context.Background(), request, splitCount, progress)
}

// Like RunConcurrentRaidSim, but every split stops once ctx is done, with a SimCancelledError result.
func RunConcurrentRaidSimWithContext(ctx context.Context, request *proto.RaidSimRequest, splitCount int32, progress chan *proto.ProgressMetrics) (result *proto.RaidSimResult) {
	defer func() {
		if err := recover(); err != nil {
			result = &proto.RaidSimResult{ErrorResult: fmt.Sprintf("%v", err)}
			if progress != nil {
				progress <- &proto.ProgressMetrics{FinalRaidResult: result}
			}
		}
		if progress != nil {
			close(progress)
		}
	}()

	splitRes := SplitSimRequestForConcurrency(request, splitCount)
	if splitRes.ErrorResult != "" {
		result = &proto.RaidSimResult{ErrorResult: splitRes.ErrorResult}
		if progress != nil {
			progress <- &proto.ProgressMetrics{FinalRaidResult: result}
		}
		return result
	}

	type update struct {
		idx int
		pm  *proto.ProgressMetrics
	}
	numSplits := len(splitRes.Requests)
	updates := make(chan update, 32*numSplits)
	for i, req := range splitRes.Requests {
		splitProgress := make(chan *proto.ProgressMetrics, 32)
		go RunSimWithContext(ctx, req, splitProgress)
		go func() {
			for pm := range splitProgress {
				updates <- update{i, pm}
				if pm.FinalRaidResult != nil {
					return
				}
			}
		}()
	}

	itersDone := make([]int32, numSplits)
	dps := make([]float64, numSplits)
	hps := make([]float64, numSplits)
	presim := make([]bool, numSplits)
	finals := make([]*proto.RaidSimResult, numSplits)
	merged := func() *proto.ProgressMetrics {
		pm := &proto.ProgressMetrics{TotalIterations: request.SimOptions.Iterations}
		var weight float64
		for i := range itersDone {
			pm.CompletedIterations += itersDone[i]
			pm.PresimRunning = pm.PresimRunning || presim[i]
			pm.Dps += dps[i] * float64(itersDone[i])
			pm.Hps += hps[i] * float64(itersDone[i])
			weight += float64(itersDone[i])
		}
		if weight > 0 {
			pm.Dps /= weight
			pm.Hps /= weight
		}
		return pm
	}

	var lastReport time.Time
	for remaining := numSplits; remaining > 0; {
		u := <-updates
		presim[u.idx] = u.pm.PresimRunning
		if u.pm.CompletedIterations > 0 {
			itersDone[u.idx] = u.pm.CompletedIterations
			dps[u.idx] = u.pm.Dps
			hps[u.idx] = u.pm.Hps
		}
		if u.pm.FinalRaidResult != nil {
			finals[u.idx] = u.pm.FinalRaidResult
			remaining--
			continue
		}
		if progress != nil && time.Since(lastReport) > 100*time.Millisecond {
			progress <- merged()
			lastReport = time.Now()
		}
	}

	if ctx.Err() != nil {
		result = &proto.RaidSimResult{ErrorResult: SimCancelledError}
		if progress != nil {
			progress <- &proto.ProgressMetrics{FinalRaidResult: result}
		}
		return result
	}

	result = CombineConcurrentSimResults(finals, request.SimOptions.Debug)
	if progress != nil {
		pm := merged()
		pm.CompletedIterations = pm.TotalIterations
		if result.RaidMetrics != nil {
			pm.Dps, pm.Hps = progressDpsHps(result.RaidMetrics, request.Raid != nil && request.Raid.HealingEncounter != nil)
		}
		pm.FinalRaidResult = result
		progress <- pm
	}
	return result
}
