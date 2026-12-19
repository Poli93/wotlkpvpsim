package core

import (
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

type OnSwapItem func(*Simulation)

const offset = proto.ItemSlot_ItemSlotMainHand

// Pseudo-abilities logged on every in-combat weapon swap so swaps are visible on the
// detailed-results timeline, one per direction so the player can see both when and how the
// swap happened. Both spell ids only supply the generic Trade_Engineering icon (136243);
// nothing casts them and they deal no damage. The UI renames them "Swapped Set" / "Main Set"
// (see nameOverrides in ui/core/proto_utils/action_id.ts).
var (
	itemSwapToSwapMarkerActionID = ActionID{SpellID: 4039} // equipped the swap set -> "Swapped Set"
	itemSwapToMainMarkerActionID = ActionID{SpellID: 6119} // equipped the main set -> "Main Set"
)

type ItemSwap struct {
	character       *Character
	onSwapCallbacks []OnSwapItem

	// Which slots to actually swap.
	slots []proto.ItemSlot

	// originalItems holds the main-set item for each swappable slot (indexed by slot-offset).
	// It is captured once from the equipped gear and never mutated.
	originalItems [3]Item
	// swapSets holds each configured swap set's items (swapSets[0] == "Swap1", swapSets[1] ==
	// "Swap2", ...). An empty item (ID 0) for a slot means that set keeps the main item there.
	swapSets [][3]Item
	// currentSet is which set is equipped right now: 0 == main, 1..len(swapSets) == a swap set.
	currentSet int

	// twoHandedOffHandAllowed is set for characters that can hold a 2H weapon in each hand
	// (Titan's Grip): a 2H main hand then doesn't force the off hand empty.
	twoHandedOffHandAllowed bool

	// restoring is true while reset() puts the main set back at the start of an iteration.
	restoring bool

	// APL swaps pressed but not applied yet (they wait for the hostile batch step, see swapToAfterBatch), and the
	// set the last one equips.
	pendingSwaps int
	pendingSet   int
}

// AllowTwoHandedOffHand lets a 2H main hand keep its off hand during a swap (Titan's Grip).
func (swap *ItemSwap) AllowTwoHandedOffHand() {
	swap.twoHandedOffHandAllowed = true
}

func (character *Character) enableItemSwap(itemSwap *proto.ItemSwap) {
	set1 := [3]Item{toItem(itemSwap.MhItem), toItem(itemSwap.OhItem), toItem(itemSwap.RangedItem)}
	set2 := [3]Item{toItem(itemSwap.MhItem2), toItem(itemSwap.OhItem2), toItem(itemSwap.RangedItem2)}

	swapSets := [][3]Item{set1}
	if set2[0].ID != 0 || set2[1].ID != 0 || set2[2].ID != 0 {
		swapSets = append(swapSets, set2)
	}

	// A slot is swappable if any set configures a non-empty item for it. MH and OH are handled
	// together, because a 2H main-hand swap has to unequip the off-hand (present MH + empty OH).
	hasMh, hasOh, hasRanged := false, false, false
	for _, set := range swapSets {
		hasMh = hasMh || set[0].ID != 0
		hasOh = hasOh || set[1].ID != 0
		hasRanged = hasRanged || set[2].ID != 0
	}

	var slots []proto.ItemSlot
	if hasMh || hasOh {
		slots = append(slots, proto.ItemSlot_ItemSlotMainHand, proto.ItemSlot_ItemSlotOffHand)
	}
	if hasRanged {
		slots = append(slots, proto.ItemSlot_ItemSlotRanged)
	}

	if len(slots) == 0 {
		return
	}

	character.ItemSwap = ItemSwap{
		character: character,
		slots:     slots,
		originalItems: [3]Item{
			character.Equipment[proto.ItemSlot_ItemSlotMainHand],
			character.Equipment[proto.ItemSlot_ItemSlotOffHand],
			character.Equipment[proto.ItemSlot_ItemSlotRanged],
		},
		swapSets:   swapSets,
		currentSet: 0,
	}
}

func (swap *ItemSwap) initialize(character *Character) {
	swap.character = character
}

// finalize re-captures the main set from the equipped gear. enableItemSwap runs in NewCharacter,
// before the class constructor and Initialize, which can still change the equipped weapons (e.g.
// a shaman's Flametongue Weapon adds its spell power to the weapon item). Without this, swapping
// back to the main set would equip the pre-imbue copy and silently drop those stats.
func (swap *ItemSwap) finalize() {
	if !swap.IsEnabled() {
		return
	}
	character := swap.character
	swap.originalItems = [3]Item{
		character.Equipment[proto.ItemSlot_ItemSlotMainHand],
		character.Equipment[proto.ItemSlot_ItemSlotOffHand],
		character.Equipment[proto.ItemSlot_ItemSlotRanged],
	}
}

// NumSwapSets returns how many alternate swap sets are configured (1 for the classic single
// swap, 2 when a Swap2 is also configured).
func (swap *ItemSwap) NumSwapSets() int {
	return len(swap.swapSets)
}

// CurrentSet returns which set is equipped: 0 == main, 1..NumSwapSets() == a swap set.
func (swap *ItemSwap) CurrentSet() int {
	return swap.currentSet
}

// TargetSet is the set that will be equipped once the pending APL swaps apply (CurrentSet if none).
func (swap *ItemSwap) TargetSet() int {
	if swap.pendingSwaps > 0 {
		return swap.pendingSet
	}
	return swap.currentSet
}

// swapToAfterBatch is an APL (macro) swap, like an /equipset on Warmane: the gear changes when the server applies
// the swap, on the next hostile batch step after the request arrives (after the hits landing on it). A swap on a
// free GCD takes its GCD at the press; one pressed mid-GCD starts a fresh swap GCD one round trip after the server
// applies it (see swap_timing.go).
func (swap *ItemSwap) swapToAfterBatch(sim *Simulation, targetSet int) {
	character := swap.character
	gcdReady := character.GCD.IsReady(sim)
	swap.pendingSwaps++
	swap.pendingSet = targetSet
	appliesAt, deferred := character.afterSwapApplies(sim, func(sim *Simulation) {
		swap.pendingSwaps--
		swap.swapTo(sim, targetSet)
	})
	if gcdReady {
		if deferred {
			character.SetGCDTimer(sim, sim.CurrentTime+character.SwapGCD)
		}
	} else {
		character.extendGCDForMidGCDSwap(sim, appliesAt)
	}
}

// itemForSet resolves the item a given set wants in a slot; an empty configured item falls back
// to the main-set item, so a set only has to name the slots it actually changes.
func (swap *ItemSwap) itemForSet(setIdx int, slot proto.ItemSlot) Item {
	idx := slot - offset
	if setIdx == 0 {
		return swap.originalItems[idx]
	}
	item := swap.swapSets[setIdx-1][idx]
	if item.ID == 0 {
		return swap.originalItems[idx]
	}
	return item
}

// SwapItemsForSet holds the configured items of every swap set, used by the character setup to
// register the item/enchant effects of gear that only appears in a swap set.
func (swap *ItemSwap) SwapSets() [][3]Item {
	return swap.swapSets
}

func (character *Character) RegisterOnItemSwap(callback OnSwapItem) {
	//if character == nil || !character.ItemSwap.IsEnabled() { // removed for rogue poison swaps
	if character == nil {
		return
	}

	character.ItemSwap.onSwapCallbacks = append(character.ItemSwap.onSwapCallbacks, callback)
}

// Helper for handling Effects that use PPMManager to toggle the aura on/off
func (swap *ItemSwap) RegisterOnSwapItemForEffectWithPPMManager(effectID int32, ppm float64, ppmm *PPMManager, aura *Aura) {
	character := swap.character
	character.RegisterOnItemSwap(func(sim *Simulation) {
		procMask := character.GetProcMaskForEnchant(effectID)
		*ppmm = character.AutoAttacks.NewPPMManager(ppm, procMask)

		if ppmm.Chance(procMask) == 0 {
			aura.Deactivate(sim)
		} else {
			aura.Activate(sim)
		}
	})

}

// Helper for handling Effects that use the itemID to toggle the aura on and off
func (swap *ItemSwap) RegisterOnSwapItemForItemEffect(itemID int32, aura *Aura) {
	character := swap.character
	character.RegisterOnItemSwap(func(sim *Simulation) {
		procMask := character.GetProcMaskForItem(itemID)

		if procMask == ProcMaskUnknown {
			aura.Deactivate(sim)
		} else {
			aura.Activate(sim)
		}
	})
}

// Helper for handling Effects that use the effectID to toggle the aura on and off
func (swap *ItemSwap) RegisterOnSwapItemForEnchantEffect(effectID int32, aura *Aura) {
	character := swap.character
	character.RegisterOnItemSwap(func(sim *Simulation) {
		procMask := character.GetProcMaskForEnchant(effectID)

		if procMask == ProcMaskUnknown {
			aura.Deactivate(sim)
		} else {
			aura.Activate(sim)
		}
	})
}

// Helper for handling Items that use PPMManager to dynamically toggle the aura and update weapon speed
func (swap *ItemSwap) RegisterOnSwapItemForItemEffectWithPPMManager(itemID int32, ppm float64, ppmm *PPMManager, aura *Aura) {
	character := swap.character
	character.RegisterOnItemSwap(func(sim *Simulation) {
		procMask := character.GetProcMaskForItem(itemID)
		*ppmm = character.AutoAttacks.NewPPMManager(ppm, procMask)

		if procMask == ProcMaskUnknown {
			aura.Deactivate(sim)
		} else {
			aura.Activate(sim)
		}
	})
}

func (swap *ItemSwap) IsEnabled() bool {
	return swap.character != nil && len(swap.slots) > 0
}

// IsRestoring reports whether the current swap is the start-of-iteration swap back to the main
// set. Unit.reset has already restored stats, pseudo-stats and spell values (crit multiplier,
// bonus crit rating, ...) to their initial main-set values by then, so an OnItemSwap callback
// must not apply deltas to those again; it should only bring its own tracked state back.
func (swap *ItemSwap) IsRestoring() bool {
	return swap.restoring
}

func (swap *ItemSwap) IsSwapped() bool {
	return swap.currentSet != 0
}

// GetItem returns the first swap set's configured item for a slot (Swap1). Kept for callers that
// inspect the swap weapons at setup time (e.g. imbue / stat-correction setup); an unconfigured
// slot returns an empty Item, exactly like the pre-multi-set behavior.
func (swap *ItemSwap) GetItem(slot proto.ItemSlot) *Item {
	if slot-offset < 0 {
		panic("Not able to swap Item " + slot.String() + " not supported")
	}
	if len(swap.swapSets) == 0 {
		return &Item{}
	}
	return &swap.swapSets[0][slot-offset]
}

func (swap *ItemSwap) CalcStatChanges(slots []proto.ItemSlot) stats.Stats {
	newStats := stats.Stats{}
	for _, slot := range slots {
		oldItemStats := swap.getItemStats(swap.character.Equipment[slot])
		newItemStats := swap.getItemStats(*swap.GetItem(slot))
		newStats = newStats.Add(newItemStats.Subtract(oldItemStats))
	}

	return newStats
}

// swapTo equips the given set (0 == main, 1..NumSwapSets() == a swap set), changing only the
// slots that actually differ from what is equipped now (no redundant re-equip of an unchanged
// slot). Same-ID / different-enchant weapons DO swap (that is the whole point of weapon dancing).
func (swap *ItemSwap) swapTo(sim *Simulation, targetSet int) {
	if !swap.IsEnabled() || targetSet == swap.currentSet || targetSet < 0 || targetSet > len(swap.swapSets) {
		return
	}

	character := swap.character

	// A 2H main-hand forces the off-hand empty (unequipped), unless the character can dual
	// wield 2H weapons (Titan's Grip).
	has2H := !swap.twoHandedOffHandAllowed &&
		swap.itemForSet(targetSet, proto.ItemSlot_ItemSlotMainHand).HandType == proto.HandType_HandTypeTwoHand

	meleeWeaponSwapped := false
	rangedWeaponSwapped := false
	newStats := stats.Stats{}
	for _, slot := range swap.slots {
		desired := swap.itemForSet(targetSet, slot)
		if slot == proto.ItemSlot_ItemSlotOffHand && has2H {
			desired = Item{}
		}

		oldItem := character.Equipment[slot]
		if itemsEquivalent(desired, oldItem) {
			continue
		}

		character.Equipment[slot] = desired
		newStats = newStats.Add(swap.getItemStats(desired).Subtract(swap.getItemStats(oldItem)))
		swap.swapWeapon(slot)
		if slot == proto.ItemSlot_ItemSlotMainHand || slot == proto.ItemSlot_ItemSlotOffHand {
			meleeWeaponSwapped = true
		} else if slot == proto.ItemSlot_ItemSlotRanged {
			rangedWeaponSwapped = true
		}
	}

	swap.currentSet = targetSet

	// When restoring the main set at reset, the stats already are the main set's (Unit.reset
	// restored the initial stats), so adding the difference again would corrupt them.
	if !swap.restoring {
		character.AddStatsDynamic(sim, newStats)

		if sim.Log != nil {
			sim.Log("Item Swap Stats: %v", newStats)
		}
	}

	for _, onSwap := range swap.onSwapCallbacks {
		onSwap(sim)
	}

	// Swapping either weapon resets BOTH swing timers in-game (verified on Warmane: an off-hand
	// swap also resets the main-hand swing), so reset both whenever a melee weapon changed.
	if character.AutoAttacks.AutoSwingMelee && meleeWeaponSwapped && sim.CurrentTime > 0 {
		character.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime, false)
	}

	// Swapping the ranged weapon restarts the Auto Shot timer in-game.
	if character.AutoAttacks.AutoSwingRanged && rangedWeaponSwapped && sim.CurrentTime > 0 {
		character.AutoAttacks.ResetRangedSwing(sim)
	}

	// If GCD is ready then use the GCD, otherwise we assume it's being used along side a spell.
	if !swap.restoring && character.GCD.IsReady(sim) {
		newGCD := sim.CurrentTime + character.SwapGCD
		character.SetGCDTimer(sim, newGCD)
	}

	// Emit a pseudo-cast so each in-combat weapon swap shows up on the detailed-results
	// timeline (e.g. to see the weapon-dance windows at a glance without reading the log).
	// The marker distinguishes swapping back to the main set from swapping to any alternate
	// set; the timeline is built by parsing these two log lines into a cast entry.
	if sim.Log != nil && sim.CurrentTime > 0 {
		markerID := itemSwapToMainMarkerActionID
		if swap.currentSet != 0 {
			markerID = itemSwapToSwapMarkerActionID
		}
		character.Log(sim, "Casting %s (Cost = %0.03f, Cast Time = %s, Effective Time = %s)", markerID, 0.0, time.Duration(0), time.Duration(0))
		character.Log(sim, "Completed cast %s", markerID)
	}
}

// itemsEquivalent reports whether two items are the same weapon for swap purposes: same item id,
// same enchant, and same gems. Two 50737s with different enchants are NOT equivalent, so a same
// -name weapon dance still swaps.
func itemsEquivalent(a, b Item) bool {
	if a.ID != b.ID || a.Enchant.EffectID != b.Enchant.EffectID || len(a.Gems) != len(b.Gems) {
		return false
	}
	for i := range a.Gems {
		if a.Gems[i].ID != b.Gems[i].ID {
			return false
		}
	}
	return true
}

func (swap *ItemSwap) getItemStats(item Item) stats.Stats {
	itemStats := item.Stats
	itemStats = itemStats.Add(item.Enchant.Stats)

	for _, gem := range item.Gems {
		itemStats = itemStats.Add(gem.Stats)
	}

	return itemStats
}

// swapWeapon points the auto attack of a swapped slot at the newly equipped weapon. The auto
// attack keeps the crit multiplier it already has: that value is class-specific (talents, meta
// gem, set up in each class's Initialize), not a property of the weapon, so rebuilding it here
// from a generic default would silently drop it. Classes whose crit multiplier does depend on
// the weapon (e.g. warrior Poleaxe Specialization) update it from an OnItemSwap callback, which
// runs after this.
func (swap *ItemSwap) swapWeapon(slot proto.ItemSlot) {
	character := swap.character
	aa := &character.AutoAttacks

	switch slot {
	case proto.ItemSlot_ItemSlotMainHand:
		if aa.AutoSwingMelee {
			aa.SetMH(character.WeaponFromMainHand(aa.MHAuto().CritMultiplier))
		}
	case proto.ItemSlot_ItemSlotOffHand:
		if aa.AutoSwingMelee {
			weapon := character.WeaponFromOffHand(aa.OHAuto().CritMultiplier)
			aa.SetOH(weapon)

			aa.IsDualWielding = weapon.SwingSpeed != 0
			character.PseudoStats.CanBlock = character.OffHand().WeaponType == proto.WeaponType_WeaponTypeShield
		}
	case proto.ItemSlot_ItemSlotRanged:
		if aa.AutoSwingRanged {
			aa.SetRanged(character.WeaponFromRanged(aa.RangedAuto().CritMultiplier))
		}
	}
}

func (swap *ItemSwap) reset(sim *Simulation) {
	swap.pendingSwaps = 0
	if !swap.IsEnabled() || swap.currentSet == 0 {
		return
	}

	swap.restoring = true
	swap.swapTo(sim, 0)
	swap.restoring = false
}

func toItem(itemSpec *proto.ItemSpec) Item {
	if itemSpec == nil {
		return Item{}
	}

	return NewItem(ItemSpec{
		ID:      itemSpec.Id,
		Gems:    itemSpec.Gems,
		Enchant: itemSpec.Enchant,
	})
}
