package core

import (
	"time"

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

	// Set when the APL contains a Ranged Slot Swap action: the APL then does the swapping, and
	// automatic swaps (e.g. a feral idolweave) step aside.
	aplControlled bool

	// Set by specs (feral idolweave) to make an APL Ranged Slot Swap action work without a swap
	// relic: it then swaps to a copy of the equipped relic (swing reset and GCD, no new effect).
	SwapToCopyWhenUnset bool

	// Set by specs to give a swap made mid-GCD a minimum delay on the GCD (feral idolweave:
	// 200ms), used when the player's Swap Reaction Time is lower.
	MinMidGCDDelay time.Duration

	// APL swaps pressed but not applied yet (waiting for the hostile batch step, see SwapRelicAfterBatch).
	pendingSwaps int
}

// RelicSwapMidGCDDelay is what a relic swap made mid-GCD adds to the GCD: the player's Swap
// Reaction Time, but at least the spec's minimum.
func (character *Character) RelicSwapMidGCDDelay() time.Duration {
	return max(character.RelicSwap.MinMidGCDDelay, character.RelicSwapReactionTime)
}

// enableCopySwap holds a copy of the equipped relic in the swap set.
// EnableCopySwap sets the swap up to swap the equipped relic with a copy of itself (no relic
// picked in the Relic Swap set): a swap then only resets the swing timer. False if no relic
// is equipped.
func (swap *RelicSwap) EnableCopySwap(character *Character) bool {
	return swap.enableCopySwap(character)
}

func (swap *RelicSwap) enableCopySwap(character *Character) bool {
	equipped := character.Equipment[relicSlot]
	if equipped.ID == 0 {
		return false
	}
	swap.character = character
	swap.unEquippedRelic = equipped
	swap.enabled = true
	swap.swapped = false
	return true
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

// WillBeSwapped is IsSwapped once the pending APL swaps apply.
func (swap *RelicSwap) WillBeSwapped() bool {
	return swap.swapped != (swap.pendingSwaps%2 == 1)
}

// SwapRelicAfterBatch is an APL (macro) relic swap: the GCD is taken at the press, the relic changes on the next
// hostile batch step after the hits landing on it, like an /equipset on Warmane (see ItemSwap.swapToAfterBatch).
func (swap *RelicSwap) SwapRelicAfterBatch(sim *Simulation) {
	if !swap.IsEnabled() {
		return
	}
	if !sim.HostileBatchingEnabled() || sim.CurrentTime < 0 {
		swap.SwapRelic(sim)
		return
	}
	swap.applyGCD(sim)
	swap.pendingSwaps++
	sim.AfterHostileBatchLanding(func(sim *Simulation) {
		swap.pendingSwaps--
		swap.exchange(sim)
	})
}

// IsAPLControlled reports whether the APL swaps the relic itself (it has a Ranged Slot Swap
// action), in which case automatic relic swaps must not run.
func (swap *RelicSwap) IsAPLControlled() bool {
	return swap.aplControlled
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

	swap.exchange(sim)
	swap.applyGCD(sim)
}

// SwapRelicWithoutGCD performs the same exchange as SwapRelic (stats, effects, swing
// reset) but leaves the GCD to the caller. Used when the swap rides another action's
// GCD with its own delay model, e.g. a feral idolweave on the shift back into Cat Form.
func (swap *RelicSwap) SwapRelicWithoutGCD(sim *Simulation) {
	if !swap.IsEnabled() {
		return
	}

	swap.exchange(sim)
}

func (swap *RelicSwap) exchange(sim *Simulation) {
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
}

// applyGCD models the in-combat cost of a relic swap:
//   - When the GCD is ready (a fresh swap), it costs a full swap GCD. The swap GCD is
//     Character.SwapGCD (1.5s, haste-independent, for everyone including cat form and
//     Unholy Presence; 1.0s only for rogues).
//   - When swapped while already mid-GCD, the swap rides the in-progress GCD and only adds
//     the player's reaction time (Character.RelicSwapReactionTime, 0-300ms) on top, or the
//     spec's minimum (RelicSwap.MinMidGCDDelay) if that is higher.
//
// The pre-pull reset (sim.CurrentTime == 0) restores gear without imposing any GCD.
func (swap *RelicSwap) applyGCD(sim *Simulation) {
	if sim.CurrentTime <= 0 {
		return
	}

	character := swap.character
	swapGCD := character.SwapGCD
	if swapGCD <= 0 {
		swapGCD = GCDDefault
	}

	if character.GCD.IsReady(sim) {
		character.SetGCDTimer(sim, sim.CurrentTime+swapGCD)
	} else {
		character.SetGCDTimer(sim, character.NextGCDAt()+character.RelicSwapMidGCDDelay())
	}
}

func (swap *RelicSwap) reset(sim *Simulation) {
	swap.pendingSwaps = 0
	if !swap.IsEnabled() || !swap.IsSwapped() {
		return
	}

	swap.SwapRelic(sim)
}
