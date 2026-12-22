package core

import (
	"context"
	"fmt"
	"math"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	goproto "google.golang.org/protobuf/proto"

	"github.com/wowsims/wotlk/sim/core/proto"
)

const (
	defaultIterationsPerCombo = 1000
)

// raidSimRunner runs a standard raid simulation.
type raidSimRunner func(context.Context, *proto.RaidSimRequest, chan *proto.ProgressMetrics, bool) *proto.RaidSimResult

// bulkSimRunner runs a bulk simulation.
type bulkSimRunner struct {
	// SingleRaidSimRunner used to run one simulation of the bulk.
	SingleRaidSimRunner raidSimRunner
	// Request used for this bulk simulation.
	Request *proto.BulkSimRequest
}

func BulkSim(ctx context.Context, request *proto.BulkSimRequest, progress chan *proto.ProgressMetrics) *proto.BulkSimResult {
	bulk := &bulkSimRunner{
		SingleRaidSimRunner: runSimWithContext,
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
	// The equipped gear with the current talents.
	base bool
	// Combinations with the same gear set are versions of one set of items, gemmed differently
	// (BulkSimCandidate.gear_set).
	gearSet int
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

// BulkSimCandidates returns every combination of a batch, for the browser to run the stages over
// several web workers itself (ui/core/bulk_sim_concurrent.ts, mirroring bulksim_stages.go). It is
// the same plan BulkSim's own runner uses.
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
		Iterations:  int32(plan.iterations),
		MaxResults:  int32(plan.maxResults),
		RankByHps:   plan.rankByHps,
		BaseRequest: baseRequest,
	}
	for _, combo := range plan.combos {
		player := combo.req.Raid.Parties[0].Players[0]
		candidate := &proto.BulkSimCandidate{
			Equipment:      player.Equipment,
			ItemsAdded:     combo.cl.AddedItems,
			TalentLoadout:  combo.cl.TalentLoadout,
			IsEquippedGear: combo.base,
			GearSet:        int32(combo.gearSet),
		}
		if combo.cl.TalentLoadout != nil {
			candidate.TalentsString = player.TalentsString
			candidate.Glyphs = player.Glyphs
		}
		result.Candidates = append(result.Candidates, candidate)
	}
	return result
}

// bulkSimPlan is everything a batch sim runs: every valid combination, and the settings its
// stages use. The browser runs the same plan over several web workers (BulkSimCandidates).
type bulkSimPlan struct {
	combos    []singleBulkSim
	baseCombo singleBulkSim // the equipped gear with the current talents
	// The full iteration count every shown result and the equipped gear finish at.
	iterations int64
	// Fast mode: run the culling stages (bulksim_stages.go).
	fastMode   bool
	maxResults int
	// Healers are ranked by HPS, everyone else by DPS.
	rankByHps bool
}

// plan builds and validates every combination of the batch.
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
	// The raid keeps all its parties: healer sims place their heal-target dummies in party slots
	// past the first party (cutting the raid to one party made every healer batch sim fail with
	// "Raid is full"), and the main sim runs the same raid.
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

	var validCombos []singleBulkSim
	if candidates := b.Request.GetCandidates(); len(candidates) > 0 {
		validCombos = bulkSimCombosFromCandidates(b.Request.BaseSettings, candidates)
	} else {
		var err error
		if validCombos, err = b.generateCombos(ctx, player, canDualWield2H); err != nil {
			return nil, err
		}
	}

	// TODO(Riotdog-GehennasEU): Make this configurable?
	maxResults := 30

	// Keep the equipped gear's combo so it can be re-simmed after it's culled.
	var baseCombo *singleBulkSim
	for i := range validCombos {
		if validCombos[i].base {
			combo := validCombos[i]
			baseCombo = &combo
			break
		}
	}
	if baseCombo == nil {
		return nil, fmt.Errorf("no base result for equipped gear found in bulk sim")
	}

	// The int32 progress counters must hold every stage's iterations.
	if int64(len(validCombos))*int64(max(iterations, 1000)) > math.MaxInt32 {
		return nil, fmt.Errorf("too many combinations (%d) to sim", len(validCombos))
	}

	return &bulkSimPlan{
		combos:     validCombos,
		baseCombo:  *baseCombo,
		iterations: int64(iterations),
		fastMode:   b.Request.BulkSettings.FastMode,
		rankByHps:  bulkSimRanksByHps(player),
		maxResults: maxResults,
	}, nil
}

// generateCombos builds every valid combination of the batch's items with the equipped gear (and
// with each talent loadout to sim).
func (b *bulkSimRunner) generateCombos(ctx context.Context, player *proto.Player, canDualWield2H bool) ([]singleBulkSim, error) {
	var validCombos []singleBulkSim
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
		item, ok := ItemsByID()[is.Id]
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

	// Combinations: a dual wielder's worn weapons can also move to the other hand once a batch
	// weapon takes one, so every hand order of the new and worn weapons gets simmed.
	if b.Request.BulkSettings.Combinations {
		distinctItemSlotCombos = append(distinctItemSlotCombos, bulkSimWornWeaponMoves(baseItems, distinctItemSlotCombos, canDualWield2H)...)
	}

	allCombos := generateAllEquipmentSubstitutions(ctx, baseItems, b.Request.BulkSettings.Combinations, distinctItemSlotCombos, canDualWield2H)

	count := 0
	for sub := range allCombos {
		count++
		if count > 1000000 {
			panic("over 1 million combos, abandoning attempt")
		}
		if sub.leavesWornWeaponInBothHands(baseItems) {
			continue
		}
		substitutedRequest, changeLog := createNewRequestWithSubstitution(b.Request.BaseSettings, sub, b.Request.BulkSettings, canDualWield2H)
		if isValidEquipment(substitutedRequest.Raid.Parties[0].Players[0].Equipment, canDualWield2H) {
			// Need to sim base dps of gear loudout
			validCombos = append(validCombos, singleBulkSim{req: substitutedRequest, cl: changeLog, base: !sub.HasItemReplacements(), gearSet: len(validCombos)})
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
						validCombos = append(validCombos, singleBulkSim{req: sr, cl: &cl, gearSet: len(validCombos)})
					}
				}
			}
		}
	}
	return validCombos, nil
}

// bulkSimCombosFromCandidates turns gear sets the page prepared (BulkSimRequest.candidates) into
// combinations.
func bulkSimCombosFromCandidates(baseSettings *proto.RaidSimRequest, candidates []*proto.BulkSimCandidate) []singleBulkSim {
	combos := make([]singleBulkSim, 0, len(candidates))
	for _, candidate := range candidates {
		req := goproto.Clone(baseSettings).(*proto.RaidSimRequest)
		player := req.Raid.Parties[0].Players[0]
		player.Equipment = candidate.Equipment
		if candidate.TalentLoadout != nil {
			player.TalentsString = candidate.TalentsString
			player.Glyphs = candidate.Glyphs
		}
		combos = append(combos, singleBulkSim{
			req:     req,
			cl:      &raidSimRequestChangeLog{AddedItems: candidate.ItemsAdded, TalentLoadout: candidate.TalentLoadout},
			base:    candidate.IsEquippedGear,
			gearSet: int(candidate.GearSet),
		})
	}
	return combos
}

// runPlan sims a plan's stages on this machine (all CPU cores natively, one at a time in a wasm
// worker).
func (b *bulkSimRunner) runPlan(ctx context.Context, plan *bulkSimPlan, progress chan *proto.ProgressMetrics) (*proto.BulkSimResult, error) {
	baseline, results, err := runBulkSimStages(ctx, plan, b.nativeExtend(progress))
	if err != nil {
		return nil, err
	}
	return bulkSimResultFromStages(baseline, results, plan.maxResults), nil
}

// bulkSimRanksByHps is true for the healing specs (isHealingSpec in ui/core/proto_utils/utils.ts):
// their DPS is 0, or melee noise, so a batch ranks them by HPS.
func bulkSimRanksByHps(player *proto.Player) bool {
	switch player.GetSpec().(type) {
	case *proto.Player_HolyPaladin, *proto.Player_HealingPriest, *proto.Player_RestorationDruid, *proto.Player_RestorationShaman:
		return true
	}
	return false
}

// isBase is true for the equipped gear with the current talents.
func (s singleBulkSim) isBase() bool {
	return s.base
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
	mainHand, mhOk := ItemsByID()[mainHandID]
	offHand, ohOk := ItemsByID()[offHandID]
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
	// Unique-Equipped weapons: not two copies (nor a normal and a heroic version) in both hands.
	mh, ok1 := ItemsByID()[equipment.Items[proto.ItemSlot_ItemSlotMainHand].GetId()]
	oh, ok2 := ItemsByID()[equipment.Items[proto.ItemSlot_ItemSlotOffHand].GetId()]
	if ok1 && ok2 && mh.Unique && oh.Unique && (mh.ID == oh.ID || mh.Name == oh.Name) {
		return false
	}

	// Validate trinkets/rings for duplicate IDs
	if equipment.Items[proto.ItemSlot_ItemSlotFinger1].Id == equipment.Items[proto.ItemSlot_ItemSlotFinger2].Id && equipment.Items[proto.ItemSlot_ItemSlotFinger1].Id != 0 {
		return false
	} else if equipment.Items[proto.ItemSlot_ItemSlotTrinket1].Id == equipment.Items[proto.ItemSlot_ItemSlotTrinket2].Id && equipment.Items[proto.ItemSlot_ItemSlotTrinket1].Id != 0 {
		return false
	}

	// Validate rings/trinkets for heroic/non-heroic (matching name)
	f1, ok1 := ItemsByID()[equipment.Items[proto.ItemSlot_ItemSlotFinger1].Id]
	f2, ok2 := ItemsByID()[equipment.Items[proto.ItemSlot_ItemSlotFinger2].Id]
	if ok1 && ok2 && f1.Name == f2.Name {
		return false
	}

	t1, ok1 := ItemsByID()[equipment.Items[proto.ItemSlot_ItemSlotTrinket1].Id]
	t2, ok2 := ItemsByID()[equipment.Items[proto.ItemSlot_ItemSlotTrinket2].Id]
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
					case int(proto.ItemSlot_ItemSlotMainHand), int(proto.ItemSlot_ItemSlotOffHand):
						results <- &sub
						// A dual wielder can also move the weapon this one replaces to the other hand.
						if moved := bulkSimWornWeaponMove(baseItems, proto.ItemSlot(slotid), item, canDualWield2H); moved != nil {
							swapped := createReplacement(sub, moved)
							results <- &swapped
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
		// One batch item is one copy: it can't fill two slots (a one-hander in both hands). Every slot
		// it fits shares its ItemSpec, so the same pointer means the same copy.
		if slices.ContainsFunc(baseRepl.Items, func(repl *itemWithSlot) bool { return repl.Item == item }) {
			continue
		}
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

func bulkSimOtherHand(slot proto.ItemSlot) proto.ItemSlot {
	if slot == proto.ItemSlot_ItemSlotMainHand {
		return proto.ItemSlot_ItemSlotOffHand
	}
	return proto.ItemSlot_ItemSlotMainHand
}

// bulkSimIsDualWielding is true when the worn gear has a weapon in each hand (not a shield or a
// held-in-off-hand item): only then can a worn weapon move to the other hand.
func bulkSimIsDualWielding(baseItems []*proto.ItemSpec) bool {
	mainHand, mhOk := ItemsByID()[baseItems[proto.ItemSlot_ItemSlotMainHand].GetId()]
	offHand, ohOk := ItemsByID()[baseItems[proto.ItemSlot_ItemSlotOffHand].GetId()]
	if !mhOk || !ohOk || mainHand.Type != proto.ItemType_ItemTypeWeapon || offHand.Type != proto.ItemType_ItemTypeWeapon {
		return false
	}
	return offHand.WeaponType != proto.WeaponType_WeaponTypeShield && offHand.WeaponType != proto.WeaponType_WeaponTypeOffHand
}

// bulkSimWornWeaponMove returns the worn weapon in slot moved to the other hand, for a dual wielder
// putting item in slot: so a new main hand is also tried with the old main hand in the off hand
// (and a new off hand with the old off hand in the main hand), not only with the other worn weapon.
// nil when the worn weapon can't go in the other hand, or the move only repeats another combination.
func bulkSimWornWeaponMove(baseItems []*proto.ItemSpec, slot proto.ItemSlot, item *proto.ItemSpec, canDualWield2H bool) *itemWithSlot {
	if !bulkSimIsDualWielding(baseItems) {
		return nil
	}
	other := bulkSimOtherHand(slot)
	worn := baseItems[slot]
	// The same weapon in both hands, or a pair already simmed with the other worn weapon.
	if worn.GetId() == item.GetId() || worn.GetId() == baseItems[other].GetId() {
		return nil
	}
	wornData := ItemsByID()[worn.GetId()]
	if !slices.Contains(bulkEligibleSlotsForItem(wornData, canDualWield2H), other) {
		return nil
	}
	return &itemWithSlot{Item: worn, Slot: other, Index: -1}
}

// bulkSimWornWeaponMoves are the worn weapons as options for the other hand, for Combinations: a
// dual wielder's, once any batch item goes in a hand.
func bulkSimWornWeaponMoves(baseItems []*proto.ItemSpec, batch []*itemWithSlot, canDualWield2H bool) []*itemWithSlot {
	if !slices.ContainsFunc(batch, func(is *itemWithSlot) bool {
		return is.Slot == proto.ItemSlot_ItemSlotMainHand || is.Slot == proto.ItemSlot_ItemSlotOffHand
	}) {
		return nil
	}
	var moves []*itemWithSlot
	for _, slot := range []proto.ItemSlot{proto.ItemSlot_ItemSlotMainHand, proto.ItemSlot_ItemSlotOffHand} {
		if move := bulkSimWornWeaponMove(baseItems, slot, &proto.ItemSpec{}, canDualWield2H); move != nil {
			moves = append(moves, move)
		}
	}
	return moves
}

// leavesWornWeaponInBothHands is true when the substitution moves a worn weapon to the other hand
// but keeps it in its own hand too (one copy can't be in both).
func (es *equipmentSubstitution) leavesWornWeaponInBothHands(baseItems []*proto.ItemSpec) bool {
	for _, repl := range es.Items {
		if repl.Slot != proto.ItemSlot_ItemSlotMainHand && repl.Slot != proto.ItemSlot_ItemSlotOffHand {
			continue
		}
		from := bulkSimOtherHand(repl.Slot)
		if repl.Item != baseItems[from] {
			continue
		}
		if !slices.ContainsFunc(es.Items, func(r *itemWithSlot) bool { return r.Slot == from }) {
			return true
		}
	}
	return false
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
	newData, ok := ItemsByID()[newItem.GetId()]
	if !ok {
		return newItem.GetGems()
	}
	numSockets := len(newData.GemSockets)
	gems := make([]int32, numSockets, numSockets+1)
	copy(gems, newItem.GetGems())

	var oldSocketCount int
	if oldData, ok := ItemsByID()[oldItem.GetId()]; ok {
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
		gem, ok := GemsByID()[gemID]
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
