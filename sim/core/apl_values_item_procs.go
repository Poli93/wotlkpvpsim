package core

import (
	"fmt"
	"strings"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// itemStatProcs holds the unit's item and enchant procs that have an internal cooldown and give one of the stats
// asked for. Adapted from the item proc values of wowsims Forever (apl_values_aura_sets.go), with a minimum size.
//
// Values built on it are never nil: without a matching proc none is ever active and the next one never comes, so a
// rotation that waits for procs just doesn't wait.
type itemStatProcs struct {
	DefaultAPLValueImpl
	statTypes []stats.Stat
	auras     []*Aura
}

func (rot *APLRotation) newItemStatProcs(statTypes [3]int32, minIcdSeconds float64, minBonus float64) itemStatProcs {
	procs := itemStatProcs{}
	for _, statType := range statTypes {
		if statType >= 0 && statType < int32(stats.Len) {
			procs.statTypes = append(procs.statTypes, stats.Stat(statType))
		}
	}
	if len(procs.statTypes) == 0 {
		rot.ValidationWarning("Item procs need at least one stat to look for")
	}

	minIcd := DurationFromSeconds(minIcdSeconds)
	for _, aura := range rot.unit.auras {
		if aura.Icd != nil && aura.Icd.Duration >= minIcd && aura.buffsAnyStat(procs.statTypes, minBonus) {
			procs.auras = append(procs.auras, aura)
		}
	}
	return procs
}

// buffsAnyStat is whether the aura adds at least minBonus of one of the stats. Attack power counts for half, like in
// the item budget, so one minimum fits it and the other stats.
func (aura *Aura) buffsAnyStat(statTypes []stats.Stat, minBonus float64) bool {
	if aura.buffedStats == nil {
		return false
	}
	for _, stat := range statTypes {
		bonus := aura.buffedStats[stat]
		if stat == stats.AttackPower || stat == stats.RangedAttackPower {
			bonus /= 2
		}
		if bonus > 0 && bonus >= minBonus {
			return true
		}
	}
	return false
}

func (procs *itemStatProcs) statNames() string {
	return strings.Join(MapSlice(procs.statTypes, func(stat stats.Stat) string { return stat.StatName() }), ", ")
}

type APLValueAnyItemStatProcsActive struct {
	itemStatProcs
}

func (rot *APLRotation) newValueAnyItemStatProcsActive(config *proto.APLValueAnyItemStatProcsActive) APLValue {
	return &APLValueAnyItemStatProcsActive{
		itemStatProcs: rot.newItemStatProcs([3]int32{config.StatType1, config.StatType2, config.StatType3}, config.MinIcdSeconds, config.MinBonus),
	}
}
func (value *APLValueAnyItemStatProcsActive) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueAnyItemStatProcsActive) GetBool(_ *Simulation) bool {
	for _, aura := range value.auras {
		if aura.IsActive() {
			return true
		}
	}
	return false
}
func (value *APLValueAnyItemStatProcsActive) String() string {
	return fmt.Sprintf("Any Stat Proc Active(%s)", value.statNames())
}

type APLValueItemProcsMinRemainingICD struct {
	itemStatProcs
}

func (rot *APLRotation) newValueItemProcsMinRemainingICD(config *proto.APLValueItemProcsMinRemainingICD) APLValue {
	return &APLValueItemProcsMinRemainingICD{
		itemStatProcs: rot.newItemStatProcs([3]int32{config.StatType1, config.StatType2, config.StatType3}, config.MinIcdSeconds, config.MinBonus),
	}
}
func (value *APLValueItemProcsMinRemainingICD) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueItemProcsMinRemainingICD) GetDuration(sim *Simulation) time.Duration {
	next := NeverExpires
	for _, aura := range value.auras {
		if aura.ProcSource != nil && !aura.ProcSource.IsActive() {
			continue // its item is swapped out
		}
		next = min(next, aura.Icd.TimeToReady(sim))
	}
	return next
}
func (value *APLValueItemProcsMinRemainingICD) String() string {
	return fmt.Sprintf("Time To Next Stat Proc(%s)", value.statNames())
}
