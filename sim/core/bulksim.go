package core

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	goproto "google.golang.org/protobuf/proto"

	"github.com/wowsims/wotlk/sim/core/proto"
)

const (
	defaultIterationsPerCombo = 1000
)

// raidSimRunner runs a standard raid simulation.
type raidSimRunner func(*proto.RaidSimRequest, chan *proto.ProgressMetrics, bool) *proto.RaidSimResult

// bulkSimRunner runs a bulk simulation.
type bulkSimRunner struct {
	// SingleRaidSimRunner used to run one simulation of the bulk.
	SingleRaidSimRunner raidSimRunner
	// Request used for this bulk simulation.
	Request *proto.BulkSimRequest
}

func BulkSim(ctx context.Context, request *proto.BulkSimRequest, progress chan *proto.ProgressMetrics) *proto.BulkSimResult {
	bulk := &bulkSimRunner{
		SingleRaidSimRunner: runSim,
		Request:             request,
	}

	result, err := bulk.Run(ctx, progress)
	if err != nil {
		result = &proto.BulkSimResult{
			ErrorResult: err.Error(),
		}
	}

	if progress != nil {
		progress <- &proto.ProgressMetrics{
			FinalBulkResult: result,
		}
		close(progress)
	}

	return result
}

type singleBulkSim struct {
	req *proto.RaidSimRequest
	cl  *raidSimRequestChangeLog
	eq  *equipmentSubstitution
}

func (b *bulkSimRunner) Run(pctx context.Context, progress chan *proto.ProgressMetrics) (result *proto.BulkSimResult, resultErr error) {
	ctx, cancel := context.WithCancel(pctx)
	defer func() {
		if err := recover(); err != nil {
			result = &proto.BulkSimResult{
				ErrorResult: fmt.Sprintf("%v\nStack Trace:\n%s", err, string(debug.Stack())),
			}
		}
		cancel()
	}()

	plan, err := b.plan(ctx)
	if err != nil {
		return nil, err
	}
	return b.runPlan(ctx, plan, progress)
}

// BulkSimCandidates returns every combination of a batch and fast mode's rounds, for the browser to
// sim over several web workers itself (ui/core/bulk_sim_concurrent.ts). It is the same plan
// BulkSim's own runner uses.
func BulkSimCandidates(request *proto.BulkSimRequest) (result *proto.BulkSimCandidatesResult) {
	defer func() {
		if err := recover(); err != nil {
			result = &proto.BulkSimCandidatesResult{
				ErrorResult: fmt.Sprintf("%v\nStack Trace:\n%s", err, string(debug.Stack())),
			}
		}
	}()

	// plan clears the player's database to save memory, but the workers need it to know the
	// batch's items.
	var database *proto.SimDatabase
	for _, party := range request.GetBaseSettings().GetRaid().GetParties() {
		for _, player := range party.GetPlayers() {
			if player.GetName() != "" {
				database = player.GetDatabase()
			}
		}
	}

	b := &bulkSimRunner{Request: request}
	plan, err := b.plan(context.Background())
	if err != nil {
		return &proto.BulkSimCandidatesResult{ErrorResult: err.Error()}
	}

	baseRequest := goproto.Clone(request.BaseSettings).(*proto.RaidSimRequest)
	baseRequest.Raid.Parties[0].Players[0].Database = database

	result = &proto.BulkSimCandidatesResult{
		Iterations:      int32(plan.iterations),
		StartIterations: int32(plan.startIterations),
		Survivors:       int32(bulkFastModeSurvivors(plan.maxResults)),
		MaxResults:      int32(plan.maxResults),
		BaseRequest:     baseRequest,
	}
	for _, combo := range plan.combos {
		player := combo.req.Raid.Parties[0].Players[0]
		candidate := &proto.BulkSimCandidate{
			Equipment:      player.Equipment,
			ItemsAdded:     combo.cl.AddedItems,
			TalentLoadout:  combo.cl.TalentLoadout,
			IsEquippedGear: !combo.eq.HasItemReplacements() && combo.cl.TalentLoadout == nil,
		}
		if combo.cl.TalentLoadout != nil {
			candidate.TalentsString = player.TalentsString
			candidate.Glyphs = player.Glyphs
		}
		result.Candidates = append(result.Candidates, candidate)
	}
	return result
}

// bulkSimPlan is everything a batch sim runs: every valid combination, and how many iterations
// each round uses. The browser runs the same plan over several web workers (BulkSimCandidates).
type bulkSimPlan struct {
	combos    []singleBulkSim
	baseCombo singleBulkSim // the equipped gear with the current talents
	// The full iteration count every shown result and the equipped gear finish at.
	iterations int64
	// Fast mode's quick first round; equal to iterations when nothing is culled.
	startIterations int64
	maxResults      int
}

// plan builds and validates every combination of the batch and decides fast mode's rounds.
// It pins the request's random seed.
func (b *bulkSimRunner) plan(ctx context.Context) (*bulkSimPlan, error) {
	// Bulk simming is only supported for the single-player use (i.e. not whole raid-wide simming).
	// Verify that we have exactly 1 player.
	var playerCount int
	var player *proto.Player
	for _, p := range b.Request.GetBaseSettings().GetRaid().GetParties() {
		for _, pl := range p.GetPlayers() {
			// TODO(Riotdog-GehennasEU): Better way to check if a player is valid/set?
			if pl.Name != "" {
				player = pl
				playerCount++
			}
		}
	}
	if playerCount != 1 || player == nil {
		return nil, fmt.Errorf("bulksim: expected exactly 1 player, found %d", playerCount)
	}
	if player.GetDatabase() != nil {
		addToDatabase(player.GetDatabase())
	}
	// reduce to just base party.
	b.Request.BaseSettings.Raid.Parties = []*proto.Party{b.Request.BaseSettings.Raid.Parties[0]}
	// clean to reduce memory
	player.Database = nil

	// Gems (the replaced item's, then auto-gem's defaults) are filled in per combination by
	// createNewRequestWithSubstitution, since they depend on which item gets replaced.

	iterations := b.Request.GetBulkSettings().GetIterationsPerCombo()
	if iterations <= 0 {
		iterations = defaultIterationsPerCombo
	}

	canDualWield2H := bulkCanDualWield2H(player.Class, player.TalentsString)

	// Every combination runs on the same seed sequence so they're compared fairly. Seed 0 means
	// each sim picks its own from the clock, so pick one for the whole batch up front.
	if simOptions := b.Request.BaseSettings.GetSimOptions(); simOptions != nil && simOptions.RandomSeed == 0 {
		simOptions.RandomSeed = time.Now().UnixNano()
	}

	items := b.Request.GetBulkSettings().GetItems()
	// numItems := len(items)
	// if b.Request.BulkSettings.Combinations && numItems > maxItemCount {
	// 	return nil, fmt.Errorf("too many items specified (%d > %d), not computationally feasible", numItems, maxItemCount)
	// }

	// Create all distinct combinations of (item, slot). For example, let's say the only item we
	// want to bulk sim is a one-handed item that can be worn both as an off-hand or a main-hand weapon.
	// For each slot, we will create one itemWithSlot pair, so (item, off-hand) and (item, main-hand).
	// We verify later that we are not emitting any invalid equipment set.
	var distinctItemSlotCombos []*itemWithSlot
	for index, is := range items {
		item, ok := ItemsByID[is.Id]
		if !ok {
			return nil, fmt.Errorf("unknown item with id %d in bulk settings", is.Id)
		}
		for _, slot := range bulkEligibleSlotsForItem(item, canDualWield2H) {
			distinctItemSlotCombos = append(distinctItemSlotCombos, &itemWithSlot{
				Item:  is,
				Slot:  slot,
				Index: index,
			})
		}
	}
	baseItems := player.Equipment.Items

	allCombos := generateAllEquipmentSubstitutions(ctx, baseItems, b.Request.BulkSettings.Combinations, distinctItemSlotCombos, canDualWield2H)

	var validCombos []singleBulkSim
	count := 0
	for sub := range allCombos {
		count++
		if count > 1000000 {
			panic("over 1 million combos, abandoning attempt")
		}
		substitutedRequest, changeLog := createNewRequestWithSubstitution(b.Request.BaseSettings, sub, b.Request.BulkSettings, canDualWield2H)
		if isValidEquipment(substitutedRequest.Raid.Parties[0].Players[0].Equipment, canDualWield2H) {
			// Need to sim base dps of gear loudout
			validCombos = append(validCombos, singleBulkSim{req: substitutedRequest, cl: changeLog, eq: sub})
			// Todo(Netzone-GehennasEU): Make this its own step?
			if !b.Request.BulkSettings.SimTalents {

			} else {
				var talentsToSim = b.Request.BulkSettings.GetTalentsToSim()

				if len(talentsToSim) > 0 {
					for _, talent := range talentsToSim {
						sr := goproto.Clone(substitutedRequest).(*proto.RaidSimRequest)
						cl := *changeLog
						if sr.Raid.Parties[0].Players[0].TalentsString == talent.TalentsString && goproto.Equal(talent.Glyphs, sr.Raid.Parties[0].Players[0].Glyphs) {
							continue
						}

						sr.Raid.Parties[0].Players[0].TalentsString = talent.TalentsString
						sr.Raid.Parties[0].Players[0].Glyphs = talent.Glyphs
						// A loadout without Titan's Grip can't wield this combo's two-handers together.
						if !isValidEquipment(sr.Raid.Parties[0].Players[0].Equipment, bulkCanDualWield2H(player.Class, talent.TalentsString)) {
							continue
						}
						cl.TalentLoadout = talent
						validCombos = append(validCombos, singleBulkSim{req: sr, cl: &cl, eq: sub})
					}
				}
			}
		}
	}

	// TODO(Riotdog-GehennasEU): Make this configurable?
	maxResults := 30

	// Keep the equipped gear's combo so it can be re-simmed after it's culled.
	var baseCombo *singleBulkSim
	for i := range validCombos {
		if !validCombos[i].eq.HasItemReplacements() && validCombos[i].cl.TalentLoadout == nil {
			combo := validCombos[i]
			baseCombo = &combo
			break
		}
	}
	if baseCombo == nil {
		return nil, fmt.Errorf("no base result for equipped gear found in bulk sim")
	}

	newIters := int64(iterations)
	// Fast mode sims everything with fewer iterations first and keeps only the best few, but only
	// when that sims fewer iterations in total than running every combination at the full count.
	if b.Request.BulkSettings.FastMode {
		newIters = bulkFastModeStartIterations(len(validCombos), int64(iterations), maxResults)
	}

	maxIterations := max(newIters*int64(len(validCombos)), int64(iterations)*int64(bulkFastModeSurvivors(maxResults)+1))
	if maxIterations > math.MaxInt32 {
		return nil, fmt.Errorf("number of total iterations %d too large", maxIterations)
	}

	return &bulkSimPlan{
		combos:          validCombos,
		baseCombo:       *baseCombo,
		iterations:      int64(iterations),
		startIterations: newIters,
		maxResults:      maxResults,
	}, nil
}

// runPlan sims a plan on this machine (all CPU cores natively, one wasm worker in the browser).
func (b *bulkSimRunner) runPlan(ctx context.Context, plan *bulkSimPlan, progress chan *proto.ProgressMetrics) (result *proto.BulkSimResult, resultErr error) {
	maxResults, iterations := plan.maxResults, plan.iterations

	// TODO: we could theoretically make getRankedResults accept a channel of validCombos that stream in to it and launches sims as it gets them...
	rankedResults, baseResult, err := b.getRankedResults(ctx, plan.combos, plan.startIterations, progress)
	if err != nil {
		return nil, err
	}
	if survivors := bulkFastModeSurvivors(maxResults); plan.startIterations < iterations && len(rankedResults) > survivors {
		rankedResults = rankedResults[:survivors]
	}

	// Final pass: fast mode's survivors, and the equipped gear they're compared to, at the full
	// iteration count. A no-op when everything already ran at the full count.
	rankedResults, baseResult, err = b.finalizeIterations(ctx, rankedResults, baseResult, plan.baseCombo, iterations, progress)
	if err != nil {
		return nil, err
	}
	if len(rankedResults) > maxResults {
		rankedResults = rankedResults[:maxResults]
	}

	bum := baseResult.Result.GetRaidMetrics().GetParties()[0].GetPlayers()[0]
	bum.Actions = nil
	bum.Auras = nil
	bum.Resources = nil
	bum.Pets = nil

	result = &proto.BulkSimResult{
		EquippedGearResult: &proto.BulkComboResult{
			UnitMetrics: bum,
		},
	}

	for _, r := range rankedResults {
		um := r.Result.GetRaidMetrics().GetParties()[0].GetPlayers()[0]
		um.Actions = nil
		um.Auras = nil
		um.Resources = nil
		um.Pets = nil
		result.Results = append(result.Results, &proto.BulkComboResult{
			ItemsAdded:    r.ChangeLog.AddedItems,
			UnitMetrics:   um,
			TalentLoadout: r.ChangeLog.TalentLoadout,
		})
	}

	if progress != nil {
		progress <- &proto.ProgressMetrics{
			FinalBulkResult: result,
		}
	}

	return result, nil
}

func (b *bulkSimRunner) getRankedResults(pctx context.Context, validCombos []singleBulkSim, iterations int64, progress chan *proto.ProgressMetrics) ([]*itemSubstitutionSimResult, *itemSubstitutionSimResult, error) {
	concurrency := runtime.NumCPU() + 1
	if concurrency <= 0 {
		concurrency = 2
	}

	tickets := make(chan struct{}, concurrency)
	for i := 0; i < concurrency; i++ {
		tickets <- struct{}{}
	}

	results := make(chan *itemSubstitutionSimResult, 10)

	numCombinations := int32(len(validCombos))
	totalIterationsUpperBound := int64(numCombinations) * iterations

	var totalCompletedIterations int32
	var totalCompletedSims int32

	ctx, cancel := context.WithCancel(pctx)
	// reporter for all sims combined.
	go func() {
		for ctx.Err() == nil {
			complIters := atomic.LoadInt32(&totalCompletedIterations)
			complSims := atomic.LoadInt32(&totalCompletedSims)

			// stop reporting
			if complIters == int32(totalIterationsUpperBound) || numCombinations == complSims {
				return
			}

			progress <- &proto.ProgressMetrics{
				TotalSims:           numCombinations,
				CompletedSims:       complSims,
				CompletedIterations: complIters,
				TotalIterations:     int32(totalIterationsUpperBound),
			}
			time.Sleep(time.Second)
		}
	}()

	// launcher for all combos (limited by concurrency max)
	go func() {
		for _, singleCombo := range validCombos {
			<-tickets
			singleSimProgress := make(chan *proto.ProgressMetrics)

			// watches this progress and pushes up to main reporter.
			go func(prog chan *proto.ProgressMetrics) {
				var prevDone int32
				for p := range singleSimProgress {
					delta := p.CompletedIterations - prevDone
					atomic.AddInt32(&totalCompletedIterations, delta)
					prevDone = p.CompletedIterations
					if p.FinalRaidResult != nil {
						break
					}
				}
			}(singleSimProgress)
			// actually run the sim in here.
			go func(sub singleBulkSim) {
				// overwrite the requests iterations with the input for this function.

				sub.req.SimOptions.Iterations = int32(iterations)
				results <- &itemSubstitutionSimResult{
					Request:      sub.req,
					Result:       b.SingleRaidSimRunner(sub.req, singleSimProgress, false),
					Substitution: sub.eq,
					ChangeLog:    sub.cl,
				}
				atomic.AddInt32(&totalCompletedSims, 1)
				tickets <- struct{}{} // when done, allow for new sim to be launched.
			}(singleCombo)
		}
	}()

	rankedResults := make([]*itemSubstitutionSimResult, numCombinations)
	var baseResult *itemSubstitutionSimResult

	for i := range rankedResults {
		result := <-results
		if result.Result == nil || result.Result.ErrorResult != "" {
			cancel() // cancel reporter
			return nil, nil, errors.New("simulation failed: " + result.Result.ErrorResult)
		}
		if result.isBase() {
			baseResult = result
		}
		rankedResults[i] = result
	}
	cancel() // cancel reporter

	sort.Slice(rankedResults, func(i, j int) bool {
		return rankedResults[i].Score() > rankedResults[j].Score()
	})
	return rankedResults, baseResult, nil
}

// bulkFastModeSurvivors is how many combinations fast mode keeps after its quick first round: twice
// the shown results, so the cut-off has a margin. Every combination runs on the same seed sequence,
// so at 1000+ iterations the noise in the difference between two of them is around 0.05%, far too
// little to push a real top result below this.
func bulkFastModeSurvivors(maxResults int) int {
	return maxResults * 2
}

// bulkFastModeStartIterations returns the iteration count fast mode's quick first round runs at.
//
// Fast mode sims every combination at the start count, keeps bulkFastModeSurvivors, and re-sims
// those plus the equipped gear at the full count. The start is Cata's: a tenth of the full count,
// kept between 1000 and 2000 (the old 1/100 started at 50, too few to cull on). (Cata's halving
// rounds, which double the iterations each time, cost as much per round as the first one, so
// they barely save anything at our 3000-iteration default.)
//
// When that wouldn't sim fewer iterations than every combination at the full count, it returns the
// full count, i.e. no culling.
//
// ui/core/components/individual_sim_ui/bulk_tab.ts mirrors this for its round counter.
func bulkFastModeStartIterations(numCombos int, iterations int64, maxResults int) int64 {
	start := min(min(max(iterations/10, 1000), 2000), iterations)
	survivors := int64(min(numCombos, bulkFastModeSurvivors(maxResults)))
	cost := int64(numCombos)*start + (survivors+1)*iterations
	if start >= iterations || cost >= int64(numCombos)*iterations {
		return iterations
	}
	return start
}

// finalizeIterations re-sims at the full iteration count every given result that ran with fewer
// iterations, plus the equipped gear when its latest result did, and returns the results re-sorted.
// The equipped gear's own row is only added back when it was among the given results.
func (b *bulkSimRunner) finalizeIterations(ctx context.Context, ranked []*itemSubstitutionSimResult, base *itemSubstitutionSimResult, baseCombo singleBulkSim, iterations int64, progress chan *proto.ProgressMetrics) ([]*itemSubstitutionSimResult, *itemSubstitutionSimResult, error) {
	final := make([]*itemSubstitutionSimResult, 0, len(ranked))
	var rerun []singleBulkSim
	baseShown := false
	for _, r := range ranked {
		baseShown = baseShown || r.isBase()
		if int64(r.Request.SimOptions.Iterations) >= iterations {
			final = append(final, r)
		} else {
			rerun = append(rerun, singleBulkSim{req: r.Request, cl: r.ChangeLog, eq: r.Substitution})
		}
	}
	if !baseShown && (base == nil || int64(base.Request.SimOptions.Iterations) < iterations) {
		rerun = append(rerun, baseCombo)
	}
	if len(rerun) == 0 {
		return ranked, base, nil
	}

	rerunResults, rerunBase, err := b.getRankedResults(ctx, rerun, iterations, progress)
	if err != nil {
		return nil, nil, err
	}
	if rerunBase != nil {
		base = rerunBase
	}
	for _, r := range rerunResults {
		if r.isBase() && !baseShown {
			continue
		}
		final = append(final, r)
	}
	sort.Slice(final, func(i, j int) bool {
		return final[i].Score() > final[j].Score()
	})
	return final, base, nil
}

// itemSubstitutionSimResult stores the request and response of a simulation, along with the used
// equipment susbstitution and a changelog of which items were added and removed from the base
// equipment set.
type itemSubstitutionSimResult struct {
	Request      *proto.RaidSimRequest
	Result       *proto.RaidSimResult
	Substitution *equipmentSubstitution
	ChangeLog    *raidSimRequestChangeLog
}

// isBase is true for the equipped gear with the current talents.
func (r *itemSubstitutionSimResult) isBase() bool {
	return !r.Substitution.HasItemReplacements() && r.ChangeLog.TalentLoadout == nil
}

// Score used to rank results.
func (r *itemSubstitutionSimResult) Score() float64 {
	if r.Result == nil || r.Result.ErrorResult != "" {
		return 0
	}
	return r.Result.RaidMetrics.Dps.Avg
}

// equipmentSubstitution specifies all items to be used as replacements for the equipped gear.
type equipmentSubstitution struct {
	Items []*itemWithSlot
}

// HasChanges returns true if the equipment substitution has any item replacmenets.
func (es *equipmentSubstitution) HasItemReplacements() bool {
	return len(es.Items) > 0
}

func (es *equipmentSubstitution) CanonicalHash() string {
	slotToID := map[proto.ItemSlot]int32{}
	for _, repl := range es.Items {
		slotToID[repl.Slot] = repl.Item.Id
	}

	// Canonical representation always has the ring or trinket with smaller item ID in slot1
	// if the equipment substitution mentions two rings or trinkets.
	if ring1, ok := slotToID[proto.ItemSlot_ItemSlotFinger1]; ok {
		if ring2, ok := slotToID[proto.ItemSlot_ItemSlotFinger2]; ok {
			if ring1 == ring2 {
				return ""
			}
			if ring1 > ring2 {
				slotToID[proto.ItemSlot_ItemSlotFinger1], slotToID[proto.ItemSlot_ItemSlotFinger2] = ring2, ring1
			}
		}
	}
	if trink1, ok := slotToID[proto.ItemSlot_ItemSlotTrinket1]; ok {
		if trink2, ok := slotToID[proto.ItemSlot_ItemSlotTrinket2]; ok {
			if trink1 == trink2 {
				return ""
			}
			if trink1 > trink2 {
				slotToID[proto.ItemSlot_ItemSlotTrinket1], slotToID[proto.ItemSlot_ItemSlotTrinket2] = trink2, trink1
			}
		}
	}

	parts := make([]string, 0, len(proto.ItemSlot_name))
	for i := 0; i < len(proto.ItemSlot_name); i++ {
		if id, ok := slotToID[proto.ItemSlot(i)]; ok {
			parts = append(parts, fmt.Sprintf("%d=%d", i, id))
		}
	}

	return strings.Join(parts, ":")
}

// Must match warrior.TalentTreeSizes (core can't import the warrior package).
var bulkWarriorTalentTreeSizes = [3]int{31, 27, 27}

// bulkCanDualWield2H mirrors the UI's Player.canDualWield2H: a warrior with Titan's Grip.
func bulkCanDualWield2H(class proto.Class, talentsString string) bool {
	if class != proto.Class_ClassWarrior {
		return false
	}
	talents := &proto.WarriorTalents{}
	FillTalentsProto(talents.ProtoReflect(), talentsString, bulkWarriorTalentTreeSizes)
	return talents.TitansGrip
}

// bulkValidWeaponCombo mirrors the UI's validWeaponCombo (ui/core/proto_utils/utils.ts), so the
// batch sim only sims weapon pairs the Equip button can actually equip. Unknown or empty weapons
// always pass.
func bulkValidWeaponCombo(mainHandID int32, offHandID int32, canDualWield2H bool) bool {
	mainHand, mhOk := ItemsByID[mainHandID]
	offHand, ohOk := ItemsByID[offHandID]
	if mainHandID == 0 || offHandID == 0 || !mhOk || !ohOk {
		return true
	}
	for _, weapon := range []Item{mainHand, offHand} {
		if weapon.HandType != proto.HandType_HandTypeTwoHand {
			continue
		}
		if !canDualWield2H || weapon.WeaponType == proto.WeaponType_WeaponTypePolearm || weapon.WeaponType == proto.WeaponType_WeaponTypeStaff {
			return false
		}
	}
	return true
}

// bulkEligibleSlotsForItem is eligibleSlotsForItem plus the off hand for two-handers a Titan's
// Grip warrior can dual wield.
func bulkEligibleSlotsForItem(item Item, canDualWield2H bool) []proto.ItemSlot {
	if canDualWield2H && item.Type == proto.ItemType_ItemTypeWeapon && item.HandType == proto.HandType_HandTypeTwoHand &&
		item.WeaponType != proto.WeaponType_WeaponTypePolearm && item.WeaponType != proto.WeaponType_WeaponTypeStaff {
		return []proto.ItemSlot{proto.ItemSlot_ItemSlotMainHand, proto.ItemSlot_ItemSlotOffHand}
	}
	return eligibleSlotsForItem(item)
}

// isValidEquipment returns true if the specified equipment spec is valid: a weapon pair the
// player can wield together, and no duplicate rings or trinkets.
func isValidEquipment(equipment *proto.EquipmentSpec, canDualWield2H bool) bool {
	// Validate weapons
	if !bulkValidWeaponCombo(equipment.Items[proto.ItemSlot_ItemSlotMainHand].GetId(), equipment.Items[proto.ItemSlot_ItemSlotOffHand].GetId(), canDualWield2H) {
		return false
	}

	// Validate trinkets/rings for duplicate IDs
	if equipment.Items[proto.ItemSlot_ItemSlotFinger1].Id == equipment.Items[proto.ItemSlot_ItemSlotFinger2].Id && equipment.Items[proto.ItemSlot_ItemSlotFinger1].Id != 0 {
		return false
	} else if equipment.Items[proto.ItemSlot_ItemSlotTrinket1].Id == equipment.Items[proto.ItemSlot_ItemSlotTrinket2].Id && equipment.Items[proto.ItemSlot_ItemSlotTrinket1].Id != 0 {
		return false
	}

	// Validate rings/trinkets for heroic/non-heroic (matching name)
	f1, ok1 := ItemsByID[equipment.Items[proto.ItemSlot_ItemSlotFinger1].Id]
	f2, ok2 := ItemsByID[equipment.Items[proto.ItemSlot_ItemSlotFinger2].Id]
	if ok1 && ok2 && f1.Name == f2.Name {
		return false
	}

	t1, ok1 := ItemsByID[equipment.Items[proto.ItemSlot_ItemSlotTrinket1].Id]
	t2, ok2 := ItemsByID[equipment.Items[proto.ItemSlot_ItemSlotTrinket2].Id]
	if ok1 && ok2 && t1.Name == t2.Name {
		return false
	}

	return true
}

// generateAllEquipmentSubstitutions generates all possible valid equipment substitutions for the
// given bulk sim request. Also returns the unchanged equipment ("base equipment set") set as the
// first result. This ensures that simming over all possible equipment substitutions includes the
// base case as well.
func generateAllEquipmentSubstitutions(_ context.Context, baseItems []*proto.ItemSpec, combinations bool, distinctItemSlotCombos []*itemWithSlot, canDualWield2H bool) chan *equipmentSubstitution {
	results := make(chan *equipmentSubstitution)
	go func() {
		defer close(results)

		// No substitutions (base case).
		results <- &equipmentSubstitution{}

		// Organize everything by slot.
		itemsBySlot := make([][]*proto.ItemSpec, 17)
		for _, is := range distinctItemSlotCombos {
			itemsBySlot[is.Slot] = append(itemsBySlot[is.Slot], is.Item)
		}

		if !combinations {
			// seenCombos lets us deduplicate trinket/ring combos.
			comboChecker := ItemComboChecker{}

			// Pre-seed the existing item combos
			comboChecker.HasCombo(baseItems[proto.ItemSlot_ItemSlotFinger1].Id, baseItems[proto.ItemSlot_ItemSlotFinger2].Id)
			comboChecker.HasCombo(baseItems[proto.ItemSlot_ItemSlotTrinket1].Id, baseItems[proto.ItemSlot_ItemSlotTrinket2].Id)

			for slotid, slot := range itemsBySlot {
				for _, item := range slot {
					sub := equipmentSubstitution{
						Items: []*itemWithSlot{{Item: item, Slot: proto.ItemSlot(slotid)}},
					}
					// Handle finger/trinket specially to generate combos
					switch slotid {
					case int(proto.ItemSlot_ItemSlotFinger1), int(proto.ItemSlot_ItemSlotTrinket1):
						if !comboChecker.HasCombo(item.Id, baseItems[slotid+1].Id) {
							results <- &sub
						}
						// Generate extra combos
						subslot := slotid + 1
						for _, subitem := range itemsBySlot[subslot] {
							if shouldSkipCombo(baseItems, subitem, proto.ItemSlot(subslot), comboChecker, sub) {
								continue
							}
							miniCombo := createReplacement(sub, &itemWithSlot{Item: subitem, Slot: proto.ItemSlot(subslot)})
							results <- &miniCombo
						}
					case int(proto.ItemSlot_ItemSlotFinger2), int(proto.ItemSlot_ItemSlotTrinket2):
						// Ensure we don't have this combo with the base equipment.
						if !comboChecker.HasCombo(item.Id, baseItems[slotid-1].Id) {
							results <- &sub
						}
					default:
						results <- &sub
					}
				}
			}
			return
		}

		// Simming all combinations of items. This is useful to find the e.g.
		// the best set of items in your bags.
		subComboChecker := SubstitutionComboChecker{}
		for i := 0; i < len(itemsBySlot); i++ {
			genSlotCombos(proto.ItemSlot(i), baseItems, equipmentSubstitution{}, itemsBySlot, subComboChecker, results, canDualWield2H)
		}
	}()

	return results
}

func createReplacement(repl equipmentSubstitution, item *itemWithSlot) equipmentSubstitution {
	newItems := make([]*itemWithSlot, len(repl.Items))
	copy(newItems, repl.Items)
	newItems = append(newItems, item)
	repl.Items = newItems
	return repl
}

func shouldSkipCombo(baseItems []*proto.ItemSpec, item *proto.ItemSpec, slot proto.ItemSlot, comboChecker ItemComboChecker, replacements equipmentSubstitution) bool {
	switch slot {
	case proto.ItemSlot_ItemSlotFinger1, proto.ItemSlot_ItemSlotTrinket1:
		return comboChecker.HasCombo(item.Id, baseItems[slot+1].Id)
	case proto.ItemSlot_ItemSlotFinger2, proto.ItemSlot_ItemSlotTrinket2:

		for _, repl := range replacements.Items {
			if slot == proto.ItemSlot_ItemSlotFinger2 && repl.Slot == proto.ItemSlot_ItemSlotFinger1 ||
				slot == proto.ItemSlot_ItemSlotTrinket2 && repl.Slot == proto.ItemSlot_ItemSlotTrinket1 {
				return comboChecker.HasCombo(repl.Item.Id, item.Id)
			}
		}
		// Since we didn't find an item in the opposite slot, check against base items.
		return comboChecker.HasCombo(item.Id, baseItems[slot-1].Id)
	}
	return false
}

func genSlotCombos(slot proto.ItemSlot, baseItems []*proto.ItemSpec, baseRepl equipmentSubstitution, replaceBySlot [][]*proto.ItemSpec, comboChecker SubstitutionComboChecker, results chan *equipmentSubstitution, canDualWield2H bool) {
	// Iterate all items in this slot, add to the baseRepl, then descend to add all other item combos.
	for _, item := range replaceBySlot[slot] {
		// Create a new equipment substitution from the current replacements plus the new item.
		combo := createReplacement(baseRepl, &itemWithSlot{Slot: slot, Item: item})
		// Skip weapon pairs that can't be wielded together (e.g. a two-hander with an off hand),
		// and everything built on top of them.
		if !combo.hasValidWeaponPair(canDualWield2H) {
			continue
		}
		if comboChecker.HasCombo(combo) {
			continue
		}
		results <- &combo

		// Now descend to each other slot to pair with this combo.
		for j := slot + 1; int(j) < len(replaceBySlot); j++ {
			genSlotCombos(j, baseItems, combo, replaceBySlot, comboChecker, results, canDualWield2H)
		}
	}
}

// hasValidWeaponPair returns false when the substitution itself puts two weapons in the hands
// that can't be wielded together. Pairs with an equipped weapon are checked later.
func (es *equipmentSubstitution) hasValidWeaponPair(canDualWield2H bool) bool {
	var mainHandID, offHandID int32
	for _, repl := range es.Items {
		switch repl.Slot {
		case proto.ItemSlot_ItemSlotMainHand:
			mainHandID = repl.Item.Id
		case proto.ItemSlot_ItemSlotOffHand:
			offHandID = repl.Item.Id
		}
	}
	return bulkValidWeaponCombo(mainHandID, offHandID, canDualWield2H)
}

// itemWithSlot pairs an item with its fixed item slot.
type itemWithSlot struct {
	Item *proto.ItemSpec
	Slot proto.ItemSlot

	// This index refers to the item's position in the BulkEquipmentSpec of the player and serves as
	// a unique item ID. It is used to verify that a valid equipmentSubstitution only references an
	// item once.
	Index int
}

// raidSimRequestChangeLog stores a change log of which items were added and removed from the base
// equipment set.
type raidSimRequestChangeLog struct {
	AddedItems    []*proto.ItemSpecWithSlot
	TalentLoadout *proto.TalentLoadout
}

// createNewRequestWithSubstitution creates a copy of the input RaidSimRequest and applis the given
// equipment susbstitution to the player's equipment. Copies enchant if specified and possible.
//
// Like equipping in the UI, putting a main hand in that can't be wielded with the equipped off hand
// (a two-hander without Titan's Grip) unequips the off hand. An off hand that can't go with the
// equipped main hand is left in place, so isValidEquipment rejects that combo.
//
// Each new item keeps the gems and enchant picked for it; empty sockets get the replaced item's gems
// and then auto-gem's defaults (bulkSimFillGems), and with auto-enchant a missing enchant comes from
// the replaced item. Whether that enchant fits the new item (2H-only, shield, staff) is checked by
// the browser's batch runner, which has the enchant types.
func createNewRequestWithSubstitution(readonlyInputRequest *proto.RaidSimRequest, substitution *equipmentSubstitution, settings *proto.BulkSettings, canDualWield2H bool) (*proto.RaidSimRequest, *raidSimRequestChangeLog) {
	request := goproto.Clone(readonlyInputRequest).(*proto.RaidSimRequest)
	changeLog := &raidSimRequestChangeLog{}
	player := request.Raid.Parties[0].Players[0]
	equipment := player.Equipment
	var replacesMainHand, replacesOffHand bool
	for _, is := range substitution.Items {
		replacesMainHand = replacesMainHand || is.Slot == proto.ItemSlot_ItemSlotMainHand
		replacesOffHand = replacesOffHand || is.Slot == proto.ItemSlot_ItemSlotOffHand
	}
	for _, is := range substitution.Items {
		oldItem := equipment.Items[is.Slot]
		// A copy: the same batch item replaces different items in different combinations.
		newItem := goproto.Clone(is.Item).(*proto.ItemSpec)
		if settings.GetAutoEnchant() && oldItem.GetEnchant() > 0 && newItem.Enchant == 0 {
			newItem.Enchant = oldItem.Enchant
		}
		newItem.Gems = bulkSimFillGems(oldItem, is.Item, is.Slot, settings)

		equipment.Items[is.Slot] = newItem
		changeLog.AddedItems = append(changeLog.AddedItems, &proto.ItemSpecWithSlot{
			Item: newItem,
			Slot: is.Slot,
		})
	}

	mainHand, offHand := equipment.Items[proto.ItemSlot_ItemSlotMainHand], equipment.Items[proto.ItemSlot_ItemSlotOffHand]
	if replacesMainHand && !replacesOffHand && !bulkValidWeaponCombo(mainHand.GetId(), offHand.GetId(), canDualWield2H) {
		equipment.Items[proto.ItemSlot_ItemSlotOffHand] = &proto.ItemSpec{}
	}
	return request, changeLog
}

// bulkSimFillGems returns the gems for newItem going into slot in place of oldItem.
//
// The gems picked for the batch item stay. Every socket that's still empty gets one of the replaced
// item's gems, a color match first (so socket bonuses carry over), then any socket the gem fits
// (meta gems only in meta sockets, others anywhere else), the way MoP's batch sim re-homes gems.
// With auto-gem, the default gem for the socket's color fills whatever is left.
//
// The extra socket past the item's own (the belt buckle on a waist, Blacksmithing sockets on wrists
// and hands) keeps a gem picked for it, else takes the replaced item's extra gem, else, on a waist
// with auto-gem, the default red gem (auto-gem assumes a belt buckle). Whether a Blacksmithing
// socket counts is decided later, like for equipped gear.
func bulkSimFillGems(oldItem *proto.ItemSpec, newItem *proto.ItemSpec, slot proto.ItemSlot, settings *proto.BulkSettings) []int32 {
	newData, ok := ItemsByID[newItem.GetId()]
	if !ok {
		return newItem.GetGems()
	}
	numSockets := len(newData.GemSockets)
	gems := make([]int32, numSockets, numSockets+1)
	copy(gems, newItem.GetGems())

	var oldSocketCount int
	if oldData, ok := ItemsByID[oldItem.GetId()]; ok {
		oldSocketCount = len(oldData.GemSockets)
	}
	oldGems := oldItem.GetGems()

	// The replaced item's socketed gems into the new item's empty sockets: every gem's color match
	// first, then the rest wherever they fit, so one gem can't take the socket another one matches.
	var leftover []Gem
	for i, gemID := range oldGems {
		if i >= oldSocketCount || gemID == 0 {
			continue
		}
		gem, ok := GemsByID[gemID]
		if !ok {
			continue
		}
		socket := bulkSimFirstEmptySocket(newData.GemSockets, gems, func(socketColor proto.GemColor) bool {
			// ColorIntersects alone would let a prismatic gem "match" a meta socket.
			return bulkSimGemFits(gem, socketColor) && ColorIntersects(gem.Color, socketColor)
		})
		if socket == -1 {
			leftover = append(leftover, gem)
			continue
		}
		gems[socket] = gem.ID
	}
	for _, gem := range leftover {
		socket := bulkSimFirstEmptySocket(newData.GemSockets, gems, func(socketColor proto.GemColor) bool {
			return bulkSimGemFits(gem, socketColor)
		})
		if socket != -1 {
			gems[socket] = gem.ID
		}
	}

	if settings.GetAutoGem() {
		for i, socketColor := range newData.GemSockets {
			if gems[i] != 0 {
				continue
			}
			switch {
			case ColorIntersects(socketColor, proto.GemColor_GemColorRed):
				gems[i] = settings.DefaultRedGem
			case ColorIntersects(socketColor, proto.GemColor_GemColorYellow):
				gems[i] = settings.DefaultYellowGem
			case ColorIntersects(socketColor, proto.GemColor_GemColorBlue):
				gems[i] = settings.DefaultBlueGem
			case ColorIntersects(socketColor, proto.GemColor_GemColorMeta):
				gems[i] = settings.DefaultMetaGem
			}
		}
	}

	// The extra socket.
	var extraGem int32
	if len(newItem.GetGems()) > numSockets {
		extraGem = newItem.GetGems()[numSockets]
	}
	if extraGem == 0 && len(oldGems) > oldSocketCount {
		extraGem = oldGems[oldSocketCount]
	}
	if extraGem == 0 && slot == proto.ItemSlot_ItemSlotWaist && settings.GetAutoGem() {
		extraGem = settings.DefaultRedGem
	}
	if extraGem != 0 {
		gems = append(gems, extraGem)
	}
	return gems
}

// Meta gems only go in meta sockets, and other gems in any other socket.
func bulkSimGemFits(gem Gem, socketColor proto.GemColor) bool {
	return (gem.Color == proto.GemColor_GemColorMeta) == (socketColor == proto.GemColor_GemColorMeta)
}

func bulkSimFirstEmptySocket(socketColors []proto.GemColor, gems []int32, fits func(proto.GemColor) bool) int {
	for i, socketColor := range socketColors {
		if gems[i] == 0 && fits(socketColor) {
			return i
		}
	}
	return -1
}

type ItemComboChecker map[int64]struct{}

func (ic *ItemComboChecker) HasCombo(itema int32, itemb int32) bool {
	if itema == itemb {
		return true
	}
	key := ic.generateComboKey(itema, itemb)
	if _, ok := (*ic)[key]; ok {
		return true
	} else {
		(*ic)[key] = struct{}{}
	}
	return false
}

// put this function on ic just so it isn't in global namespace
// The key is order independent and packs both IDs into separate halves, so two different pairs
// never share a key (the old `a + b<<4` key collided, e.g. 50000/40000 and 50016/39999).
func (ic *ItemComboChecker) generateComboKey(itemA int32, itemB int32) int64 {
	if itemA < itemB {
		itemA, itemB = itemB, itemA
	}
	return int64(itemA)<<32 | int64(uint32(itemB))
}

type SubstitutionComboChecker map[string]struct{}

func (ic *SubstitutionComboChecker) HasCombo(replacements equipmentSubstitution) bool {
	key := replacements.CanonicalHash()
	if key == "" {
		// Invalid combo.
		return true
	}
	if _, ok := (*ic)[key]; ok {
		return true
	}
	(*ic)[key] = struct{}{}
	return false
}
