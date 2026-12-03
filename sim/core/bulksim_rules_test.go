package core

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
)

const (
	bulkTestTwoHandAxe = 990001
	bulkTestPolearm    = 990002
	bulkTestOneHandA   = 990003
	bulkTestOneHandB   = 990004
	bulkTestHeadBase   = 990100 // batch head items are bulkTestHeadBase+i

	// Fury's last talent (proto field 58 = 31 Arms + 27 Fury) is Titan's Grip.
	bulkTestTitansGripTalents = "-000000000000000000000000001"
)

func addBulkTestWeapons() {
	weapon := func(id int32, hand proto.HandType, weaponType proto.WeaponType) *proto.SimItem {
		return &proto.SimItem{Id: id, Type: proto.ItemType_ItemTypeWeapon, HandType: hand, WeaponType: weaponType}
	}
	addToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{
		weapon(bulkTestTwoHandAxe, proto.HandType_HandTypeTwoHand, proto.WeaponType_WeaponTypeAxe),
		weapon(bulkTestPolearm, proto.HandType_HandTypeTwoHand, proto.WeaponType_WeaponTypePolearm),
		weapon(bulkTestOneHandA, proto.HandType_HandTypeOneHand, proto.WeaponType_WeaponTypeSword),
		weapon(bulkTestOneHandB, proto.HandType_HandTypeOneHand, proto.WeaponType_WeaponTypeSword),
	}})
}

func bulkTestEquipment(mainHand int32, offHand int32) *proto.EquipmentSpec {
	equipment := &proto.EquipmentSpec{Items: make([]*proto.ItemSpec, len(proto.ItemSlot_name))}
	for i := range equipment.Items {
		equipment.Items[i] = &proto.ItemSpec{}
	}
	equipment.Items[proto.ItemSlot_ItemSlotMainHand].Id = mainHand
	equipment.Items[proto.ItemSlot_ItemSlotOffHand].Id = offHand
	return equipment
}

func TestBulkCanDualWield2H(t *testing.T) {
	for _, tc := range []struct {
		comment string
		class   proto.Class
		talents string
		want    bool
	}{
		{"warrior with Titan's Grip", proto.Class_ClassWarrior, bulkTestTitansGripTalents, true},
		{"warrior without Titan's Grip", proto.Class_ClassWarrior, "3022032023335100102012213231251", false},
		{"non-warrior with the same talent string", proto.Class_ClassPaladin, bulkTestTitansGripTalents, false},
	} {
		if got := bulkCanDualWield2H(tc.class, tc.talents); got != tc.want {
			t.Errorf("%s: bulkCanDualWield2H = %v, want %v", tc.comment, got, tc.want)
		}
	}
}

func TestBulkWeaponRules(t *testing.T) {
	addBulkTestWeapons()

	for _, tc := range []struct {
		comment        string
		mainHand       int32
		offHand        int32
		canDualWield2H bool
		want           bool
	}{
		{"two one-handers", bulkTestOneHandA, bulkTestOneHandB, false, true},
		{"two-hander alone", bulkTestTwoHandAxe, 0, false, true},
		{"two-hander with an off hand, no Titan's Grip", bulkTestTwoHandAxe, bulkTestOneHandA, false, false},
		{"two-hander with an off hand, Titan's Grip", bulkTestTwoHandAxe, bulkTestOneHandA, true, true},
		{"polearm with an off hand, Titan's Grip", bulkTestPolearm, bulkTestOneHandA, true, false},
		{"polearm in the off hand, Titan's Grip", bulkTestTwoHandAxe, bulkTestPolearm, true, false},
	} {
		if got := isValidEquipment(bulkTestEquipment(tc.mainHand, tc.offHand), tc.canDualWield2H); got != tc.want {
			t.Errorf("%s: isValidEquipment = %v, want %v", tc.comment, got, tc.want)
		}
	}

	axe, polearm := ItemsByID[bulkTestTwoHandAxe], ItemsByID[bulkTestPolearm]
	if got := len(bulkEligibleSlotsForItem(axe, true)); got != 2 {
		t.Errorf("Titan's Grip two-hander should fit both hands, got %d slots", got)
	}
	if got := len(bulkEligibleSlotsForItem(axe, false)); got != 1 {
		t.Errorf("two-hander without Titan's Grip should fit the main hand only, got %d slots", got)
	}
	if got := len(bulkEligibleSlotsForItem(polearm, true)); got != 1 {
		t.Errorf("polearm should fit the main hand only even with Titan's Grip, got %d slots", got)
	}
}

func TestCreateNewRequestWithSubstitutionWeapons(t *testing.T) {
	addBulkTestWeapons()

	request := func(mainHand int32, offHand int32) *proto.RaidSimRequest {
		return &proto.RaidSimRequest{Raid: &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{{Equipment: bulkTestEquipment(mainHand, offHand)}}}}}}
	}
	substitute := func(slot proto.ItemSlot, id int32) *equipmentSubstitution {
		return &equipmentSubstitution{Items: []*itemWithSlot{{Item: &proto.ItemSpec{Id: id}, Slot: slot}}}
	}

	// A two-hander replacing a one-hander unequips the off hand, like the UI's Equip button.
	got, _ := createNewRequestWithSubstitution(request(bulkTestOneHandA, bulkTestOneHandB), substitute(proto.ItemSlot_ItemSlotMainHand, bulkTestTwoHandAxe), &proto.BulkSettings{}, false)
	if oh := got.Raid.Parties[0].Players[0].Equipment.Items[proto.ItemSlot_ItemSlotOffHand].Id; oh != 0 {
		t.Errorf("two-hander without Titan's Grip should unequip the off hand, off hand is %d", oh)
	}

	// With Titan's Grip the off hand stays.
	got, _ = createNewRequestWithSubstitution(request(bulkTestOneHandA, bulkTestOneHandB), substitute(proto.ItemSlot_ItemSlotMainHand, bulkTestTwoHandAxe), &proto.BulkSettings{}, true)
	if oh := got.Raid.Parties[0].Players[0].Equipment.Items[proto.ItemSlot_ItemSlotOffHand].Id; oh != bulkTestOneHandB {
		t.Errorf("Titan's Grip should keep the off hand, off hand is %d", oh)
	}

	// An off hand under an equipped two-hander is kept, so the combo is rejected.
	got, _ = createNewRequestWithSubstitution(request(bulkTestTwoHandAxe, 0), substitute(proto.ItemSlot_ItemSlotOffHand, bulkTestOneHandA), &proto.BulkSettings{}, false)
	if isValidEquipment(got.Raid.Parties[0].Players[0].Equipment, false) {
		t.Errorf("an off hand under a two-hander without Titan's Grip should be invalid")
	}
}

func TestGenerateCombinationsSkipsInvalidWeaponPairs(t *testing.T) {
	addBulkTestWeapons()

	combos := []*itemWithSlot{
		{Item: &proto.ItemSpec{Id: bulkTestTwoHandAxe}, Slot: proto.ItemSlot_ItemSlotMainHand},
		{Item: &proto.ItemSpec{Id: bulkTestOneHandA}, Slot: proto.ItemSlot_ItemSlotMainHand},
		{Item: &proto.ItemSpec{Id: bulkTestOneHandA}, Slot: proto.ItemSlot_ItemSlotOffHand},
	}
	baseItems := bulkTestEquipment(bulkTestOneHandB, bulkTestOneHandB).Items

	for _, canDualWield2H := range []bool{false, true} {
		sawTwoHandWithOffHand := false
		for sub := range generateAllEquipmentSubstitutions(context.Background(), baseItems, true, combos, canDualWield2H) {
			if !sub.hasValidWeaponPair(canDualWield2H) {
				t.Errorf("Titan's Grip %v: generated an unwieldable weapon pair %v", canDualWield2H, sub.CanonicalHash())
			}
			var mainHand, offHand int32
			for _, repl := range sub.Items {
				switch repl.Slot {
				case proto.ItemSlot_ItemSlotMainHand:
					mainHand = repl.Item.Id
				case proto.ItemSlot_ItemSlotOffHand:
					offHand = repl.Item.Id
				}
			}
			if mainHand == bulkTestTwoHandAxe && offHand == bulkTestOneHandA {
				sawTwoHandWithOffHand = true
			}
		}
		if sawTwoHandWithOffHand != canDualWield2H {
			t.Errorf("Titan's Grip %v: two-hander + off hand generated = %v", canDualWield2H, sawTwoHandWithOffHand)
		}
	}
}

func TestItemComboCheckerKey(t *testing.T) {
	ic := ItemComboChecker{}
	if ic.generateComboKey(50000, 40000) == ic.generateComboKey(50016, 39999) {
		t.Errorf("different ring/trinket pairs share a combo key")
	}
	if ic.generateComboKey(50000, 40000) != ic.generateComboKey(40000, 50000) {
		t.Errorf("combo key should not depend on slot order")
	}
}

type fakeBulkSimRun struct {
	result *proto.BulkSimResult
	// Iteration count of each gear set's last sim (key 0 = the equipped gear).
	lastIterations  map[int32]int32
	totalIterations int64
	seeds           map[int64]bool
}

// runFakeBulkSim runs a batch of numItems head pieces with a fake sim whose DPS rises with the item
// ID.
func runFakeBulkSim(t *testing.T, numItems int, fastMode bool, iterations int32, seed int64) fakeBulkSimRun {
	db := &proto.SimDatabase{}
	var items []*proto.ItemSpec
	for i := 0; i < numItems; i++ {
		id := int32(bulkTestHeadBase + i)
		db.Items = append(db.Items, &proto.SimItem{Id: id, Type: proto.ItemType_ItemTypeHead})
		items = append(items, &proto.ItemSpec{Id: id})
	}
	addToDatabase(db)

	var mu sync.Mutex
	run := fakeBulkSimRun{lastIterations: map[int32]int32{}, seeds: map[int64]bool{}}
	fakeRunSim := func(rsr *proto.RaidSimRequest, progress chan *proto.ProgressMetrics, _ bool) *proto.RaidSimResult {
		head := rsr.Raid.Parties[0].Players[0].Equipment.Items[proto.ItemSlot_ItemSlotHead].Id
		mu.Lock()
		if rsr.SimOptions.Iterations > iterations {
			t.Errorf("sim ran %d iterations, above the %d asked for", rsr.SimOptions.Iterations, iterations)
		}
		run.lastIterations[head] = rsr.SimOptions.Iterations
		run.totalIterations += int64(rsr.SimOptions.Iterations)
		run.seeds[rsr.SimOptions.RandomSeed] = true
		mu.Unlock()
		go func() {
			progress <- &proto.ProgressMetrics{CompletedIterations: rsr.SimOptions.Iterations, FinalRaidResult: &proto.RaidSimResult{}}
		}()
		dps := 1000.0 // equipped gear
		if head != 0 {
			dps += float64(head-bulkTestHeadBase) + 1
		}
		return &proto.RaidSimResult{RaidMetrics: &proto.RaidMetrics{
			Dps:     &proto.DistributionMetrics{Avg: dps},
			Parties: []*proto.PartyMetrics{{Players: []*proto.UnitMetrics{{}}}},
		}}
	}

	// Never closed: the bulk sim's progress reporters may still send after Run returns.
	progress := make(chan *proto.ProgressMetrics, 100)
	go func() {
		for range progress {
		}
	}()

	bulk := &bulkSimRunner{
		SingleRaidSimRunner: fakeRunSim,
		Request: &proto.BulkSimRequest{
			BaseSettings: &proto.RaidSimRequest{
				Raid:       &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{{Name: "p", Class: proto.Class_ClassMage, Equipment: bulkTestEquipment(0, 0)}}}}},
				SimOptions: &proto.SimOptions{Iterations: iterations, RandomSeed: seed},
			},
			BulkSettings: &proto.BulkSettings{Items: items, FastMode: fastMode, IterationsPerCombo: iterations},
		},
	}
	result, err := bulk.Run(context.Background(), progress)
	if err != nil {
		t.Fatalf("bulk sim failed: %v", err)
	}
	run.result = result
	return run
}

func TestBulkSimFinishesAtFullIterations(t *testing.T) {
	const iterations = 3000
	for _, tc := range []struct {
		numItems int
		fastMode bool
	}{
		{10, true}, {45, true}, {200, true}, {1000, true}, {10, false},
	} {
		run := runFakeBulkSim(t, tc.numItems, tc.fastMode, iterations, 101)
		result, lastIterations := run.result, run.lastIterations

		if got := lastIterations[0]; got != iterations {
			t.Errorf("%d items, fast %v: equipped gear finished at %d iterations, want %d", tc.numItems, tc.fastMode, got, iterations)
		}
		wantResults := min(tc.numItems+1, 30)
		if len(result.Results) != wantResults {
			t.Fatalf("%d items, fast %v: got %d results, want %d", tc.numItems, tc.fastMode, len(result.Results), wantResults)
		}
		// The fake's DPS rises with the item ID (equipped gear, ID 0, lowest), so sorted by DPS
		// means sorted by ID.
		prevHead := int32(1 << 30)
		for i, r := range result.Results {
			head := int32(0)
			for _, added := range r.ItemsAdded {
				head = added.Item.Id
			}
			if got := lastIterations[head]; got != iterations {
				t.Errorf("%d items, fast %v: result %d (item %d) finished at %d iterations, want %d", tc.numItems, tc.fastMode, i, head, got, iterations)
			}
			if head >= prevHead {
				t.Errorf("%d items, fast %v: results not sorted by DPS at %d", tc.numItems, tc.fastMode, i)
			}
			prevHead = head
		}
		if best := result.Results[0].ItemsAdded[0].Item.Id; best != int32(bulkTestHeadBase+tc.numItems-1) {
			t.Errorf("%d items, fast %v: best result is item %d, want %d", tc.numItems, tc.fastMode, best, bulkTestHeadBase+tc.numItems-1)
		}
	}
}

// Fast mode re-runs its combinations from scratch each round, so it must only cull when that sims
// fewer iterations than running everything at the full count.
func TestBulkSimFastModeNeverCostsMore(t *testing.T) {
	for _, iterations := range []int32{1000, 1100, 3000, 12500} {
		for _, numItems := range []int{5, 30, 31, 40, 46, 47, 60, 100, 300} {
			fast := runFakeBulkSim(t, numItems, true, iterations, 101).totalIterations
			full := runFakeBulkSim(t, numItems, false, iterations, 101).totalIterations
			if fast > full {
				t.Errorf("%d items at %d iterations: fast mode simmed %d iterations, more than the %d without it", numItems, iterations, fast, full)
			}
		}
	}

	// Big batches are what fast mode is for.
	fast := runFakeBulkSim(t, 1000, true, 3000, 101).totalIterations
	full := runFakeBulkSim(t, 1000, false, 3000, 101).totalIterations
	if fast*2 > full {
		t.Errorf("1000 items: fast mode simmed %d iterations, expected well under half of %d", fast, full)
	}
}

func TestBulkSimSharesOneSeed(t *testing.T) {
	for _, fastMode := range []bool{false, true} {
		run := runFakeBulkSim(t, 100, fastMode, 3000, 0)
		if len(run.seeds) != 1 || run.seeds[0] {
			t.Errorf("fast %v, seed 0: every sim should share one picked seed, got %v", fastMode, run.seeds)
		}
	}
}

// The browser's multi-worker batch sim gets its combinations and rounds from BulkSimCandidates.
func TestBulkSimCandidates(t *testing.T) {
	for _, numItems := range []int{10, 200} {
		db := &proto.SimDatabase{}
		var items []*proto.ItemSpec
		for i := 0; i < numItems; i++ {
			id := int32(bulkTestHeadBase + i)
			db.Items = append(db.Items, &proto.SimItem{Id: id, Type: proto.ItemType_ItemTypeHead})
			items = append(items, &proto.ItemSpec{Id: id})
		}
		result := BulkSimCandidates(&proto.BulkSimRequest{
			BaseSettings: &proto.RaidSimRequest{
				Raid:       &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{{Name: "p", Class: proto.Class_ClassMage, Equipment: bulkTestEquipment(0, 0), Database: db}}}}},
				SimOptions: &proto.SimOptions{Iterations: 3000},
			},
			BulkSettings: &proto.BulkSettings{Items: items, FastMode: true, IterationsPerCombo: 3000},
		})
		if result.ErrorResult != "" {
			t.Fatalf("%d items: %s", numItems, result.ErrorResult)
		}

		if len(result.Candidates) != numItems+1 {
			t.Errorf("%d items: got %d candidates, want %d", numItems, len(result.Candidates), numItems+1)
		}
		wantStart := bulkFastModeStartIterations(numItems+1, 3000, 30)
		if result.Iterations != 3000 || int64(result.StartIterations) != wantStart || result.Survivors != 60 || result.MaxResults != 30 {
			t.Errorf("%d items: got rounds %d/%d/%d/%d, want 3000/%d/60/30", numItems, result.Iterations, result.StartIterations, result.Survivors, result.MaxResults, wantStart)
		}

		base := result.BaseRequest
		if base.SimOptions.RandomSeed == 0 {
			t.Errorf("%d items: the base request's seed should be pinned", numItems)
		}
		if got := len(base.Raid.Parties[0].Players[0].GetDatabase().GetItems()); got != numItems {
			t.Errorf("%d items: the base request should keep the player's database, has %d items", numItems, got)
		}

		equipped := 0
		for _, candidate := range result.Candidates {
			head := candidate.Equipment.Items[proto.ItemSlot_ItemSlotHead].Id
			if candidate.IsEquippedGear {
				equipped++
				if len(candidate.ItemsAdded) != 0 || head != 0 {
					t.Errorf("%d items: the equipped gear candidate changes items", numItems)
				}
				continue
			}
			if len(candidate.ItemsAdded) != 1 || candidate.ItemsAdded[0].Item.Id != head {
				t.Errorf("%d items: candidate gear (head %d) doesn't match its items added %v", numItems, head, candidate.ItemsAdded)
			}
		}
		if equipped != 1 {
			t.Errorf("%d items: %d candidates are the equipped gear, want exactly 1", numItems, equipped)
		}
	}
}

func TestBulkSimFillGems(t *testing.T) {
	const (
		red, yellow, blue, meta, prismatic = 991001, 991002, 991003, 991004, 991005
	)
	socketed := func(id int32, itemType proto.ItemType, sockets ...proto.GemColor) *proto.SimItem {
		return &proto.SimItem{Id: id, Type: itemType, GemSockets: sockets}
	}
	addToDatabase(&proto.SimDatabase{
		Gems: []*proto.SimGem{
			{Id: red, Color: proto.GemColor_GemColorRed},
			{Id: yellow, Color: proto.GemColor_GemColorYellow},
			{Id: blue, Color: proto.GemColor_GemColorBlue},
			{Id: meta, Color: proto.GemColor_GemColorMeta},
			{Id: prismatic, Color: proto.GemColor_GemColorPrismatic},
		},
		Items: []*proto.SimItem{
			socketed(991100, proto.ItemType_ItemTypeHead, proto.GemColor_GemColorMeta, proto.GemColor_GemColorRed, proto.GemColor_GemColorBlue),
			socketed(991101, proto.ItemType_ItemTypeHead, proto.GemColor_GemColorBlue, proto.GemColor_GemColorMeta),
			socketed(991102, proto.ItemType_ItemTypeHead, proto.GemColor_GemColorRed, proto.GemColor_GemColorYellow),
			socketed(991103, proto.ItemType_ItemTypeHead, proto.GemColor_GemColorMeta),
			socketed(991104, proto.ItemType_ItemTypeHead, proto.GemColor_GemColorRed, proto.GemColor_GemColorYellow, proto.GemColor_GemColorBlue, proto.GemColor_GemColorMeta),
			socketed(991105, proto.ItemType_ItemTypeHead, proto.GemColor_GemColorRed),
			socketed(991200, proto.ItemType_ItemTypeWaist, proto.GemColor_GemColorRed),
			socketed(991201, proto.ItemType_ItemTypeWaist, proto.GemColor_GemColorBlue),
		},
	})
	autoGem := &proto.BulkSettings{AutoGem: true, DefaultRedGem: red, DefaultYellowGem: yellow, DefaultBlueGem: blue, DefaultMetaGem: meta}
	spec := func(id int32, gems ...int32) *proto.ItemSpec { return &proto.ItemSpec{Id: id, Gems: gems} }

	for _, tc := range []struct {
		comment  string
		oldItem  *proto.ItemSpec
		newItem  *proto.ItemSpec
		slot     proto.ItemSlot
		settings *proto.BulkSettings
		want     []int32
	}{
		{"gems move into matching sockets, the one without room is dropped",
			spec(991100, meta, red, blue), spec(991101), proto.ItemSlot_ItemSlotHead, &proto.BulkSettings{}, []int32{blue, meta}},
		{"picked gems stay, the rest go wherever they fit",
			spec(991100, meta, red, blue), spec(991102, yellow), proto.ItemSlot_ItemSlotHead, &proto.BulkSettings{}, []int32{yellow, red}},
		{"a prismatic gem never goes into a meta socket",
			spec(991105, prismatic), spec(991103), proto.ItemSlot_ItemSlotHead, &proto.BulkSettings{}, []int32{0}},
		{"auto-gem fills what the old gems don't",
			spec(991105, red), spec(991104), proto.ItemSlot_ItemSlotHead, autoGem, []int32{red, yellow, blue, meta}},
		{"without auto-gem, sockets nothing fits stay empty",
			spec(991105, red), spec(991104), proto.ItemSlot_ItemSlotHead, &proto.BulkSettings{}, []int32{red, 0, 0, 0}},
		{"the belt buckle gem carries over",
			spec(991200, red, yellow), spec(991201), proto.ItemSlot_ItemSlotWaist, &proto.BulkSettings{}, []int32{red, yellow}},
		{"auto-gem gives a waist without a buckle gem the default red",
			spec(991200, red), spec(991201), proto.ItemSlot_ItemSlotWaist, autoGem, []int32{red, red}},
	} {
		got := bulkSimFillGems(tc.oldItem, tc.newItem, tc.slot, tc.settings)
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: got %v, want %v", tc.comment, got, tc.want)
		}
	}

	// The batch item is shared between combinations, so filling its gems must not change it.
	batchItem := spec(991101)
	base := bulkTestEquipment(0, 0)
	base.Items[proto.ItemSlot_ItemSlotHead] = spec(991100, meta, red, blue)
	request := &proto.RaidSimRequest{Raid: &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{{Equipment: base}}}}}}
	got, changeLog := createNewRequestWithSubstitution(request, &equipmentSubstitution{Items: []*itemWithSlot{{Item: batchItem, Slot: proto.ItemSlot_ItemSlotHead}}}, &proto.BulkSettings{}, false)
	if len(batchItem.Gems) != 0 {
		t.Errorf("the shared batch item was changed: %v", batchItem.Gems)
	}
	if head := got.Raid.Parties[0].Players[0].Equipment.Items[proto.ItemSlot_ItemSlotHead]; fmt.Sprint(head.Gems) != fmt.Sprint([]int32{blue, meta}) {
		t.Errorf("simmed head gems %v, want %v", head.Gems, []int32{blue, meta})
	}
	if added := changeLog.AddedItems[0].Item; fmt.Sprint(added.Gems) != fmt.Sprint([]int32{blue, meta}) {
		t.Errorf("the result's item shows gems %v, want the simmed %v", added.Gems, []int32{blue, meta})
	}
}
