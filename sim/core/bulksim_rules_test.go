package core

import (
	"context"
	"fmt"
	"slices"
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

	axe, polearm := ItemsByID()[bulkTestTwoHandAxe], ItemsByID()[bulkTestPolearm]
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

// The browser's multi-worker batch sim gets its combinations from BulkSimCandidates.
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
		if result.Iterations != 3000 || result.MaxResults != 30 {
			t.Errorf("%d items: got iterations %d, max results %d, want 3000, 30", numItems, result.Iterations, result.MaxResults)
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

const (
	bulkTestOneHandC = 990005
	bulkTestShield   = 990006
)

// The main hand / off hand pairs a batch sims, "main+off" by test weapon letter.
func bulkTestWeaponPairs(t *testing.T, mainHand int32, offHand int32, batch []int32, combinations bool) []string {
	addBulkTestWeapons()
	addToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{
		{Id: bulkTestOneHandC, Type: proto.ItemType_ItemTypeWeapon, HandType: proto.HandType_HandTypeOneHand, WeaponType: proto.WeaponType_WeaponTypeSword},
		{Id: bulkTestShield, Type: proto.ItemType_ItemTypeWeapon, HandType: proto.HandType_HandTypeOffHand, WeaponType: proto.WeaponType_WeaponTypeShield},
	}})
	names := map[int32]string{0: "-", bulkTestOneHandA: "A", bulkTestOneHandB: "B", bulkTestOneHandC: "C", bulkTestShield: "S", bulkTestTwoHandAxe: "2H", bulkTestUniqueA: "U", bulkTestUniqueHeroic: "Uh"}

	player := &proto.Player{Name: "p", Class: proto.Class_ClassRogue, Equipment: bulkTestEquipment(mainHand, offHand)}
	var items []*proto.ItemSpec
	for _, id := range batch {
		items = append(items, &proto.ItemSpec{Id: id})
	}
	b := &bulkSimRunner{Request: &proto.BulkSimRequest{
		BaseSettings: &proto.RaidSimRequest{Raid: &proto.Raid{Parties: []*proto.Party{{Players: []*proto.Player{player}}}}, SimOptions: &proto.SimOptions{}},
		BulkSettings: &proto.BulkSettings{Items: items, Combinations: combinations},
	}}
	combos, err := b.generateCombos(context.Background(), player, false)
	if err != nil {
		t.Fatal(err)
	}
	var pairs []string
	for _, combo := range combos {
		equipment := combo.req.Raid.Parties[0].Players[0].Equipment
		pairs = append(pairs, names[equipment.Items[proto.ItemSlot_ItemSlotMainHand].Id]+"+"+names[equipment.Items[proto.ItemSlot_ItemSlotOffHand].Id])
	}
	return pairs
}

// A dual wielder's new weapon is also tried with the worn weapon it replaces moved to the other hand.
func TestBulkSimWornWeaponMoves(t *testing.T) {
	for _, tc := range []struct {
		comment      string
		mainHand     int32
		offHand      int32
		batch        []int32
		combinations bool
		want         []string
	}{
		{"one new one-hander", bulkTestOneHandA, bulkTestOneHandB, []int32{bulkTestOneHandC}, false,
			[]string{"A+B", "C+B", "C+A", "A+C", "B+C"}},
		{"one new one-hander, Combinations", bulkTestOneHandA, bulkTestOneHandB, []int32{bulkTestOneHandC}, true,
			[]string{"A+B", "C+B", "C+A", "B+C", "B+A", "A+C"}},
		{"shield in the off hand: nothing moves", bulkTestOneHandA, bulkTestShield, []int32{bulkTestOneHandC}, false,
			[]string{"A+S", "C+S", "A+C"}},
		{"the batch weapon is the worn main hand", bulkTestOneHandA, bulkTestOneHandB, []int32{bulkTestOneHandA}, false,
			[]string{"A+B", "A+B", "A+A", "B+A"}},
		{"two of the same worn: no repeat", bulkTestOneHandA, bulkTestOneHandA, []int32{bulkTestOneHandC}, false,
			[]string{"A+A", "C+A", "A+C"}},
	} {
		got := bulkTestWeaponPairs(t, tc.mainHand, tc.offHand, tc.batch, tc.combinations)
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: weapon pairs %v, want %v", tc.comment, got, tc.want)
		}
	}
}

const (
	bulkTestUniqueA      = 990007
	bulkTestUniqueHeroic = 990008 // the heroic version of bulkTestUniqueA: another ID, the same name
)

func addBulkTestUniqueWeapons() {
	addToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{
		{Id: bulkTestUniqueA, Name: "Unique Blade", Unique: true, Type: proto.ItemType_ItemTypeWeapon, HandType: proto.HandType_HandTypeOneHand, WeaponType: proto.WeaponType_WeaponTypeSword},
		{Id: bulkTestUniqueHeroic, Name: "Unique Blade", Unique: true, Type: proto.ItemType_ItemTypeWeapon, HandType: proto.HandType_HandTypeOneHand, WeaponType: proto.WeaponType_WeaponTypeSword},
	}})
}

// Unique-Equipped weapons aren't simmed in both hands, and one batch copy of a weapon fills one hand.
func TestBulkSimUniqueWeapons(t *testing.T) {
	addBulkTestWeapons()
	addBulkTestUniqueWeapons()
	for _, tc := range []struct {
		comment  string
		mainHand int32
		offHand  int32
		want     bool
	}{
		{"two copies of a unique weapon", bulkTestUniqueA, bulkTestUniqueA, false},
		{"its normal and heroic versions", bulkTestUniqueA, bulkTestUniqueHeroic, false},
		{"a unique weapon with another weapon", bulkTestUniqueA, bulkTestOneHandA, true},
		{"two copies of a weapon that isn't unique", bulkTestOneHandA, bulkTestOneHandA, true},
	} {
		if got := isValidEquipment(bulkTestEquipment(tc.mainHand, tc.offHand), false); got != tc.want {
			t.Errorf("%s: isValidEquipment = %v, want %v", tc.comment, got, tc.want)
		}
	}

	for _, tc := range []struct {
		comment      string
		mainHand     int32
		offHand      int32
		batch        []int32
		combinations bool
		want         []string
	}{
		{"worn unique weapon added again", bulkTestUniqueA, bulkTestOneHandB, []int32{bulkTestUniqueA}, false,
			[]string{"U+B", "U+B", "B+U"}},
		{"unique weapon, Combinations", bulkTestOneHandA, bulkTestOneHandB, []int32{bulkTestUniqueA, bulkTestUniqueHeroic}, true,
			[]string{"A+B", "U+B", "U+A", "Uh+B", "Uh+A", "B+U", "B+Uh", "B+A", "A+U", "A+Uh"}},
		{"one copy of a one-hander, Combinations", bulkTestOneHandA, bulkTestOneHandB, []int32{bulkTestOneHandC}, true,
			[]string{"A+B", "C+B", "C+A", "B+C", "B+A", "A+C"}},
		{"two copies of a one-hander, Combinations", bulkTestOneHandA, bulkTestOneHandB, []int32{bulkTestOneHandC, bulkTestOneHandC}, true,
			nil}, // checked below: C+C only from two copies
	} {
		got := bulkTestWeaponPairs(t, tc.mainHand, tc.offHand, tc.batch, tc.combinations)
		if tc.want == nil {
			if !slices.Contains(got, "C+C") {
				t.Errorf("%s: two batch copies should be simmed in both hands, got %v", tc.comment, got)
			}
			continue
		}
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s: weapon pairs %v, want %v", tc.comment, got, tc.want)
		}
	}
}
