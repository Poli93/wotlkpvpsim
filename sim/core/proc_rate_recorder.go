package core

import (
	"slices"
	"time"
)

// ProcRate is one proc roll a piece of gear sets up, as the gear tab shows it.
// tools/procrates collects these to write the gear tab's proc rate notices.
type ProcRate struct {
	PPM    float64       // Procs per minute; 0 for a flat chance.
	Chance float64       // From 0 to 1; 0 for a PPM.
	ICD    time.Duration // Internal cooldown; 0 if none.
	Label  string        // What rolls it, where gear rolls more than one rate, such as "Starfire".
}

var procRateRecorder func(ProcRate)

// SetProcRateRecorder makes every proc roll set up from now on call record. Only
// tools/procrates sets one: with none set, recording does nothing.
func SetProcRateRecorder(record func(ProcRate)) {
	procRateRecorder = record
}

// RecordProcRate reports a proc roll that gear or a talent sets up by hand,
// without ProcTrigger or NewPPMManager, so the UI can show its rate. Call it
// where the effect is set up, not where it rolls. A rate of 0 (a talent at
// rank 0) is not recorded.
func RecordProcRate(rate ProcRate) {
	if procRateRecorder != nil && (rate.PPM != 0 || rate.Chance != 0) {
		procRateRecorder(rate)
	}
}

// ItemEffectIDs returns the IDs of every item and gem with an effect, sorted.
func ItemEffectIDs() []int32 {
	ids := make([]int32, 0, len(itemEffects))
	for id := range itemEffects {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// EnchantEffectIDs returns the effect IDs of every enchant with an effect, weapon ones included, sorted.
func EnchantEffectIDs() []int32 {
	ids := make([]int32, 0, len(enchantEffects)+len(weaponEffects))
	for id := range enchantEffects {
		ids = append(ids, id)
	}
	for id := range weaponEffects {
		if !HasEnchantEffect(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// ItemSets returns every registered item set.
func ItemSets() []*ItemSet {
	return sets
}
