package core

import (
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// RelicSwap is a self-contained subsystem for swapping the relic slot (idol / libram /
// totem / sigil), kept separate from ItemSwap (weapons) on purpose:
//   - it only ever touches the single ranged/relic slot, and
//   - it uses a different in-combat GCD model than the weapon swap (see applyGCD).
//
// Like a weapon swap, an in-combat relic swap resets the melee swing timers (Warmane).
//
// Specs hook idol/libram/etc effects in via RegisterOnRelicSwap so the previous relic's
// buff is removed and the new one applied as it enters/leaves the slot.

const relicSlot = proto.ItemSlot_ItemSlotRanged

type OnSwapRelic func(*Simulation)

type RelicSwap struct {
	character       *Character
	onSwapCallbacks []OnSwapRelic

	// The relic that is currently NOT equipped (held in the swap set).
	unEquippedRelic Item

	enabled bool
	swapped bool
}

func (character *Character) enableRelicSwap(relicSwap *proto.RelicSwap) {
	if relicSwap == nil || relicSwap.RelicItem == nil || relicSwap.RelicItem.Id == 0 {
		return
	}

	character.RelicSwap = RelicSwap{
		character:       character,
		unEquippedRelic: toItem(relicSwap.RelicItem),
		enabled:         true,
		swapped:         false,
	}
}

func (swap *RelicSwap) initialize(character *Character) {
	swap.character = character
}

// RegisterOnRelicSwap registers a callback fired whenever the relic is swapped (in either
// direction). Safe to call even when relic swapping is disabled; the callback simply never
// fires in that case. Used by specs to toggle relic-specific buffs on/off.
func (character *Character) RegisterOnRelicSwap(callback OnSwapRelic) {
	if character == nil {
		return
	}
	character.RelicSwap.onSwapCallbacks = append(character.RelicSwap.onSwapCallbacks, callback)
}

func (swap *RelicSwap) IsEnabled() bool {
	return swap.character != nil && swap.enabled
}

func (swap *RelicSwap) IsSwapped() bool {
	return swap.swapped
}

// GetUnequippedRelic returns the relic currently held in the swap set.
func (swap *RelicSwap) GetUnequippedRelic() *Item {
	return &swap.unEquippedRelic
}

func (swap *RelicSwap) relicItemStats(item Item) stats.Stats {
	itemStats := item.Stats
	itemStats = itemStats.Add(item.Enchant.Stats)
	for _, gem := range item.Gems {
		itemStats = itemStats.Add(gem.Stats)
	}
	return itemStats
}

// SwapRelic exchanges the equipped relic with the swap-set relic, applies the stat delta,
// fires the on-swap callbacks (so buffs toggle) and applies the GCD cost.
func (swap *RelicSwap) SwapRelic(sim *Simulation) {
	if !swap.IsEnabled() {
		return
	}

	character := swap.character

	oldRelic := character.Equipment[relicSlot]
	newRelic := swap.unEquippedRelic

	character.Equipment[relicSlot] = newRelic
	swap.unEquippedRelic = oldRelic

	statDelta := swap.relicItemStats(newRelic).Subtract(swap.relicItemStats(oldRelic))
	character.AddStatsDynamic(sim, statDelta)

	if sim.Log != nil {
		character.Log(sim, "Relic Swap Stats: %v", statDelta)
	}

	swap.swapped = !swap.swapped

	// Toggle relic-specific buffs based on what is now equipped.
	for _, onSwap := range swap.onSwapCallbacks {
		onSwap(sim)
	}

	// Any equipment swap resets both melee swing timers, same as ItemSwap.
	if character.AutoAttacks.AutoSwingMelee && sim.CurrentTime > 0 {
		character.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime, false)
	}

	swap.applyGCD(sim)
}

// applyGCD models the in-combat cost of a relic swap:
//   - When the GCD is ready (a fresh swap), it costs a full swap GCD. The swap GCD is
//     Character.RelicSwapGCD (1.5s by default, haste-independent; 1.0s for energy users
//     like rogues/ferals and DKs in Unholy Presence).
//   - When swapped while already mid-GCD, the swap rides the in-progress GCD and only adds
//     the player's reaction time (Character.RelicSwapReactionTime, 0-300ms) on top.
//
// The pre-pull reset (sim.CurrentTime == 0) restores gear without imposing any GCD.
func (swap *RelicSwap) applyGCD(sim *Simulation) {
	if sim.CurrentTime <= 0 {
		return
	}

	character := swap.character
	swapGCD := character.RelicSwapGCD
	if swapGCD <= 0 {
		swapGCD = GCDDefault
	}

	if character.GCD.IsReady(sim) {
		character.SetGCDTimer(sim, sim.CurrentTime+swapGCD)
	} else {
		character.SetGCDTimer(sim, character.NextGCDAt()+character.RelicSwapReactionTime)
	}
}

func (swap *RelicSwap) reset(sim *Simulation) {
	if !swap.IsEnabled() || !swap.IsSwapped() {
		return
	}

	swap.SwapRelic(sim)
}
