package feral

import (
	"strings"
	"testing"

	_ "github.com/wowsims/wotlk/sim/common"
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

const (
	idolMutilation    = 47668
	idolRavenousBeast = 40713
	idolCryingMoon    = 50456

	mutilationCatProc = "SpellID: 67355"
	cryingMoonProc    = "SpellID: 71175"
)

// runIdolweave runs the flowerweave rotation with idolweaving, gear idol `equipped` and
// Idolweave Idol `weave` (0 = same idol, swing reset only). A single iteration is logged.
func runIdolweave(t *testing.T, equipped int32, weave int32, iterations int32) *proto.RaidSimResult {
	t.Helper()
	return runIdolweaveWith(t, PlayerOptionsFlowerweave, StandardTalents, equipped, weave, iterations)
}

func runIdolweaveWith(t *testing.T, spec *proto.Player_FeralDruid, talents string, equipped int32, weave int32, iterations int32, rotationMods ...func(*proto.APLRotation)) *proto.RaidSimResult {
	t.Helper()
	return runIdolweaveSetting(t, true, spec, talents, equipped, weave, iterations, rotationMods...)
}

// runIdolweaveSetting is runIdolweaveWith with the Enables Idolweaving setting given.
func runIdolweaveSetting(t *testing.T, idolweave bool, spec *proto.Player_FeralDruid, talents string, equipped int32, weave int32, iterations int32, rotationMods ...func(*proto.APLRotation)) *proto.RaidSimResult {
	t.Helper()
	options := googleProto.Clone(spec.FeralDruid).(*proto.FeralDruid)
	options.Options.IdolWeaveActive = idolweave

	rotation := googleProto.Clone(core.GetAplRotation("../../../ui/feral_druid/apls", "default").Rotation).(*proto.APLRotation)
	for _, mod := range rotationMods {
		mod(rotation)
	}

	gear := googleProto.Clone(core.GetGearSet("../../../ui/feral_druid/gear_sets", "p4").GearSet).(*proto.EquipmentSpec)
	gear.Items[proto.ItemSlot_ItemSlotRanged] = &proto.ItemSpec{Id: equipped}

	player := &proto.Player{
		Race:          proto.Race_RaceTauren,
		Class:         proto.Class_ClassDruid,
		Equipment:     gear,
		Consumes:      FullConsumes,
		Spec:          &proto.Player_FeralDruid{FeralDruid: options},
		Buffs:         core.FullIndividualBuffs,
		Glyphs:        StandardGlyphs,
		TalentsString: talents,
		Rotation:      rotation,
	}
	if weave != 0 {
		player.EnableRelicSwap = true
		player.RelicSwap = &proto.RelicSwap{RelicItem: &proto.ItemSpec{Id: weave}}
	}

	result := core.RunRaidSim(&proto.RaidSimRequest{
		Raid: core.SinglePlayerRaidProto(player, core.FullPartyBuffs, core.FullRaidBuffs, core.FullDebuffs),
		Encounter: &proto.Encounter{
			Duration: 300,
			Targets:  []*proto.Target{core.NewDefaultTarget()},
		},
		SimOptions: &proto.SimOptions{Iterations: iterations, RandomSeed: 101, IsTest: true, Debug: iterations == 1},
	})
	if result.ErrorResult != "" {
		t.Fatalf("sim failed: %s", result.ErrorResult)
	}
	return result
}

// Walks the log and reports whether the two auras were ever active at the same time. "Aura
// gained" is logged before the aura's OnGain runs, so a replaced proc fades in the lines right
// after at the same timestamp: overlap is only checked once the timestamp moves on.
func everOverlap(logs string, a string, b string) bool {
	activeA, activeB := false, false
	lastStamp := ""
	for _, line := range strings.Split(logs, "\n") {
		if stamp, _, ok := strings.Cut(line, "]"); ok && stamp != lastStamp {
			if activeA && activeB {
				return true
			}
			lastStamp = stamp
		}
		gained := strings.Contains(line, "Aura gained: ")
		faded := strings.Contains(line, "Aura faded: ")
		if !gained && !faded {
			continue
		}
		if strings.Contains(line, a) {
			activeA = gained
		} else if strings.Contains(line, b) {
			activeB = gained
		}
	}
	return activeA && activeB
}

func TestIdolweaveSwapsIdols(t *testing.T) {
	logs := runIdolweave(t, idolMutilation, idolRavenousBeast, 1).Logs

	if !strings.Contains(logs, "Idol weave: swapped to Idol of the Ravenous Beast") ||
		!strings.Contains(logs, "Idol weave: swapped to Idol of Mutilation") {
		t.Fatalf("expected idolweave to toggle between Mutilation and Ravenous Beast")
	}

	// The Mutilation Agility proc keeps running after the swap to Ravenous Beast, so some Shreds
	// land with Ravenous Beast equipped while the proc is up.
	inRavenous, procUp, shredsWithBoth := false, false, 0
	for _, line := range strings.Split(logs, "\n") {
		switch {
		case strings.Contains(line, "Idol weave: swapped to Idol of the Ravenous Beast"):
			inRavenous = true
		case strings.Contains(line, "Idol weave: swapped to Idol of Mutilation"):
			inRavenous = false
		case strings.Contains(line, "Aura gained: {"+mutilationCatProc):
			procUp = true
		case strings.Contains(line, "Aura faded: {"+mutilationCatProc):
			procUp = false
		case strings.Contains(line, "Completed cast {SpellID: 48572}"):
			if inRavenous && procUp {
				shredsWithBoth++
			}
		}
	}
	if shredsWithBoth == 0 {
		t.Errorf("expected Shreds with Ravenous Beast equipped and the Mutilation proc still up")
	}
	t.Logf("Shreds with Ravenous Beast + Mutilation proc: %d", shredsWithBoth)
}

// Bearweaving (here Lacerateweave) idolweaves on every return from Dire Bear Form to Cat Form,
// the same as flowerweaving, and never on the shift into Bear.
func TestIdolweaveBearweave(t *testing.T) {
	logs := runIdolweaveWith(t, PlayerOptionsLacerateweave, BearweaveTalents, idolMutilation, idolRavenousBeast, 1).Logs

	catReturns, bearShifts, swaps, swapsInBear := 0, 0, 0, 0
	inBear := false
	for _, line := range strings.Split(logs, "\n") {
		switch {
		case strings.Contains(line, "Aura gained: {SpellID: 9634}"): // Dire Bear Form
			inBear = true
			bearShifts++
		case strings.Contains(line, "Aura gained: {SpellID: 768}"): // Cat Form
			if inBear {
				catReturns++
			}
			inBear = false
		case strings.Contains(line, "Idol weave: swapped to"):
			swaps++
			if inBear {
				swapsInBear++
			}
		}
	}
	t.Logf("Lacerateweave: %d shifts into Bear, %d returns to Cat, %d idol swaps", bearShifts, catReturns, swaps)
	if bearShifts == 0 {
		t.Fatalf("expected the Lacerateweave rotation to shift into Dire Bear Form")
	}
	if swaps != catReturns {
		t.Errorf("expected one idol swap per return to Cat Form, got %d swaps for %d returns", swaps, catReturns)
	}
	if swapsInBear != 0 {
		t.Errorf("expected no idol swaps in Bear Form, got %d", swapsInBear)
	}
	if !strings.Contains(logs, "Idol weave: swapped to Idol of the Ravenous Beast") ||
		!strings.Contains(logs, "Idol weave: swapped to Idol of Mutilation") {
		t.Errorf("expected Lacerateweave idolweaves to toggle between Mutilation and Ravenous Beast")
	}
}

// A Ranged Slot Swap action in the APL means the player swaps idols manually, so the automatic
// idolweave turns off (no swap, swing reset or delay from it); a hidden action doesn't count.
func TestIdolweaveOffWhenAplSwapsRelic(t *testing.T) {
	addRelicSwap := func(hide bool) func(*proto.APLRotation) {
		return func(rotation *proto.APLRotation) {
			rotation.PriorityList = append([]*proto.APLListItem{{
				Hide: hide,
				Action: &proto.APLAction{
					// Swap to the weave idol once, at 10s.
					Condition: &proto.APLValue{Value: &proto.APLValue_Cmp{Cmp: &proto.APLValueCompare{
						Op:  proto.APLValueCompare_OpGe,
						Lhs: &proto.APLValue{Value: &proto.APLValue_CurrentTime{CurrentTime: &proto.APLValueCurrentTime{}}},
						Rhs: &proto.APLValue{Value: &proto.APLValue_Const{Const: &proto.APLValueConst{Val: "10s"}}},
					}}},
					Action: &proto.APLAction_RelicSwap{RelicSwap: &proto.APLActionRelicSwap{SwapSet: proto.APLActionRelicSwap_Swap1}},
				},
			}}, rotation.PriorityList...)
		}
	}

	manual := runIdolweaveWith(t, PlayerOptionsFlowerweave, StandardTalents, idolMutilation, idolRavenousBeast, 1, addRelicSwap(false)).Logs
	if strings.Contains(manual, "Idol weave:") {
		t.Errorf("expected no automatic idolweave when the APL has a Ranged Slot Swap action")
	}
	if strings.Count(manual, "Relic Swap to set") != 1 {
		t.Errorf("expected exactly one APL relic swap, got %d", strings.Count(manual, "Relic Swap to set"))
	}

	hidden := runIdolweaveWith(t, PlayerOptionsFlowerweave, StandardTalents, idolMutilation, idolRavenousBeast, 1, addRelicSwap(true)).Logs
	if !strings.Contains(hidden, "Idol weave: swapped to") {
		t.Errorf("expected the automatic idolweave when the APL's Ranged Slot Swap action is hidden")
	}
}

// useFeralApl replaces the rotation with one of the feral APL presets.
func useFeralApl(name string) func(*proto.APLRotation) {
	return func(rotation *proto.APLRotation) {
		apl := googleProto.Clone(core.GetAplRotation("../../../ui/feral_druid/apls", name).Rotation).(*proto.APLRotation)
		rotation.PrepullActions = apl.PrepullActions
		rotation.PriorityList = apl.PriorityList
		rotation.ValueVariables = apl.ValueVariables
		rotation.Groups = apl.Groups
	}
}

// The Lacerateweaving APL idolweaves with Ranged Slot Swap actions on every return to Cat Form, like
// the automatic idolweave. With no Idolweave Idol picked it swaps to a copy of the equipped idol
// (swing reset only), so it works without any setup.
func TestLacerateweaveAplIdolSwap(t *testing.T) {
	useLacerateApl := useFeralApl("lacerateweaving")

	for _, weave := range []int32{0, idolRavenousBeast} {
		logs := runIdolweaveWith(t, PlayerOptionsLacerateweave, BearweaveTalents, idolMutilation, weave, 1, useLacerateApl).Logs
		swaps := strings.Count(logs, "Relic Swap to set")
		catReturns := strings.Count(logs, "Completed cast {SpellID: 768}")
		t.Logf("weave idol %d: %d APL idol swaps for %d returns to Cat", weave, swaps, catReturns)
		if catReturns == 0 || swaps != catReturns {
			t.Errorf("weave idol %d: expected one idol swap per return to Cat, got %d swaps for %d returns", weave, swaps, catReturns)
		}
		if strings.Count(logs, "Relic Swap to set Swap1")-strings.Count(logs, "Relic Swap to set Main") > 1 {
			t.Errorf("weave idol %d: expected the swaps to alternate between the two idols", weave)
		}
		if strings.Contains(logs, "Idol weave:") {
			t.Errorf("weave idol %d: expected the automatic idolweave to step aside for the APL", weave)
		}
		if weave == 0 && strings.Contains(logs, "Relic Swap Stats: {\"") {
			t.Errorf("expected a swap to a copy of the equipped idol to change no stats")
		}
	}
}

// The feral APLs only swap idols while Enables Idolweaving is checked, like the Optimal Rotation.
func TestFeralAplsIdolSwapFollowsSetting(t *testing.T) {
	for _, apl := range []struct {
		name    string
		spec    *proto.Player_FeralDruid
		talents string
	}{
		{"lacerateweaving", PlayerOptionsLacerateweave, BearweaveTalents},
		{"mangleweaving", PlayerOptionsMangleweave, BearweaveTalents},
		{"flowerweaving", PlayerOptionsFlowerweave, StandardTalents},
		{"flowerweaving_no_stopattack", PlayerOptionsFlowerweave, StandardTalents},
	} {
		for _, idolweave := range []bool{false, true} {
			logs := runIdolweaveSetting(t, idolweave, apl.spec, apl.talents, idolMutilation, idolRavenousBeast, 1, useFeralApl(apl.name)).Logs
			swaps := strings.Count(logs, "Relic Swap to set")
			catReturns := strings.Count(logs, "Completed cast {SpellID: 768}")
			if catReturns == 0 {
				t.Errorf("%s: expected returns to Cat Form", apl.name)
			}
			if !idolweave && swaps != 0 {
				t.Errorf("%s: expected no idol swaps with Enables Idolweaving off, got %d", apl.name, swaps)
			}
			if idolweave && swaps != catReturns {
				t.Errorf("%s: expected one idol swap per return to Cat Form, got %d swaps for %d returns", apl.name, swaps, catReturns)
			}
		}
	}
}

func TestIdolweaveProcsReplaceEachOther(t *testing.T) {
	logs := runIdolweave(t, idolMutilation, idolCryingMoon, 1).Logs
	if !strings.Contains(logs, "Aura gained: {"+mutilationCatProc) || !strings.Contains(logs, "Aura gained: {"+cryingMoonProc) {
		t.Fatalf("expected both the Mutilation and Crying Moon procs to occur")
	}
	if everOverlap(logs, mutilationCatProc, cryingMoonProc) {
		t.Errorf("Mutilation and Crying Moon procs were active at the same time")
	}
}

func TestIdolweaveIdolChoiceDps(t *testing.T) {
	same := runIdolweave(t, idolMutilation, 0, 300).RaidMetrics.Dps.Avg
	ravenous := runIdolweave(t, idolMutilation, idolRavenousBeast, 300).RaidMetrics.Dps.Avg
	crying := runIdolweave(t, idolMutilation, idolCryingMoon, 300).RaidMetrics.Dps.Avg
	t.Logf("Mutilation idolweave DPS: same idol %.1f, +Ravenous Beast %.1f (%+.2f%%), +Crying Moon %.1f (%+.2f%%)",
		same, ravenous, 100*(ravenous/same-1), crying, 100*(crying/same-1))
	if ravenous == same {
		t.Errorf("weaving Ravenous Beast should change DPS vs same-idol weaving")
	}
}
