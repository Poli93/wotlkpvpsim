package core

import (
	"fmt"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// APL values and actions for healer sims (healing_encounter.go).

type APLValueMissingHealth struct {
	DefaultAPLValueImpl
	unit UnitReference
}

func (rot *APLRotation) newValueMissingHealth(config *proto.APLValueMissingHealth) APLValue {
	unit := rot.GetSourceUnit(config.SourceUnit)
	if unit.Get() == nil {
		return nil
	}
	return &APLValueMissingHealth{
		unit: unit,
	}
}
func (value *APLValueMissingHealth) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeFloat
}
func (value *APLValueMissingHealth) GetFloat(sim *Simulation) float64 {
	unit := value.unit.Get()
	if unit == nil {
		return 0
	}
	return unit.PredictedMissingHealth()
}
func (value *APLValueMissingHealth) String() string {
	return "Missing Health"
}

type APLValueHurtUnitCount struct {
	DefaultAPLValueImpl
	unit          *Unit
	healthPercent float64
	partyOnly     bool
}

func (rot *APLRotation) newValueHurtUnitCount(config *proto.APLValueHurtUnitCount) APLValue {
	healthPercent := config.HealthPercent
	if healthPercent > 1 {
		// Accept 80 as well as 0.8.
		healthPercent /= 100
	}
	return &APLValueHurtUnitCount{
		unit:          rot.unit,
		healthPercent: healthPercent,
		partyOnly:     config.PartyOnly,
	}
}
func (value *APLValueHurtUnitCount) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeInt
}
func (value *APLValueHurtUnitCount) GetInt(sim *Simulation) int32 {
	return value.unit.HurtUnitCount(value.healthPercent, value.partyOnly)
}
func (value *APLValueHurtUnitCount) String() string {
	return fmt.Sprintf("Hurt Units(< %.0f%%)", value.healthPercent*100)
}

// APLActionMultihot casts a heal over time on the most hurt raid unit that is missing at least the minimum
// health and lacks the caster's hot, or has less than max overlap left of it. Outside a healer sim's raid (the
// raid sim) it keeps the hot on the caster's current target instead.
type APLActionMultihot struct {
	defaultAPLActionImpl
	unit       *Unit
	spell      *Spell
	maxOverlap APLValue
	minMissing APLValue
	scope      proto.UnitReference_Type

	nextTarget *Unit
}

func (rot *APLRotation) newActionMultihot(config *proto.APLActionMultihot) APLActionImpl {
	spell := rot.GetAPLSpell(config.SpellId)
	if spell == nil {
		return nil
	}
	target := rot.unit.CurrentTarget
	if targets := rot.unit.Env.Raid.HealingTargets(); len(targets) > 0 {
		target = targets[0]
	}
	if target == nil || spell.Hot(target) == nil {
		rot.ValidationWarning("Spell %s does not have an associated HoT", ProtoToActionID(config.SpellId))
		return nil
	}

	maxOverlap := rot.coerceTo(rot.newAPLValue(config.MaxOverlap), proto.APLValueType_ValueTypeDuration)
	if maxOverlap == nil {
		maxOverlap = rot.newValueConst(&proto.APLValueConst{Val: "0ms"})
	}
	minMissing := rot.coerceTo(rot.newAPLValue(config.MinMissingHealth), proto.APLValueType_ValueTypeFloat)
	if minMissing == nil {
		minMissing = rot.newValueConst(&proto.APLValueConst{Val: "1"})
	}

	scope := map[proto.APLActionMultihot_Scope]proto.UnitReference_Type{
		proto.APLActionMultihot_All:      proto.UnitReference_MostHurt,
		proto.APLActionMultihot_Tanks:    proto.UnitReference_MostHurtTank,
		proto.APLActionMultihot_Melee:    proto.UnitReference_MostHurtMelee,
		proto.APLActionMultihot_Ranged:   proto.UnitReference_MostHurtRanged,
		proto.APLActionMultihot_NonTanks: proto.UnitReference_MostHurtNonTank,
	}[config.Scope]

	return &APLActionMultihot{
		unit:       rot.unit,
		spell:      spell,
		maxOverlap: maxOverlap,
		minMissing: minMissing,
		scope:      scope,
	}
}
func (action *APLActionMultihot) GetAPLValues() []APLValue {
	return []APLValue{action.maxOverlap, action.minMissing}
}
func (action *APLActionMultihot) Reset(*Simulation) {
	action.nextTarget = nil
}
func (action *APLActionMultihot) IsReady(sim *Simulation) bool {
	maxOverlap := action.maxOverlap.GetDuration(sim)
	// 0 puts the hot on units at full health too (blanketing the raid).
	minMissing := max(action.minMissing.GetFloat(sim), 0)

	var targets []*Unit
	if enc := sim.Raid.healingEncounter; enc != nil {
		targets = enc.ScopeUnits(action.scope)
	}
	if len(targets) == 0 {
		target := action.unit.CurrentTarget
		if target == nil {
			return false
		}
		hot := action.spell.Hot(target)
		ready := (hot == nil || !hot.IsActive() || hot.RemainingDuration(sim) < maxOverlap) && action.spell.CanCast(sim, target)
		action.nextTarget = TernaryUnit(ready, target)
		return ready
	}

	var best *Unit
	bestPercent := 0.0
	for _, target := range targets {
		if missing := target.PredictedMissingHealth(); missing < minMissing || (minMissing > 0 && missing <= 0) {
			continue
		}
		percent := target.PredictedHealthPercent()
		if best != nil && percent >= bestPercent {
			continue
		}
		hot := action.spell.Hot(target)
		if hot != nil && hot.IsActive() && hot.RemainingDuration(sim) >= maxOverlap {
			continue
		}
		if action.spell.CanCast(sim, target) {
			best, bestPercent = target, percent
		}
	}
	action.nextTarget = best
	return best != nil
}
func (action *APLActionMultihot) Execute(sim *Simulation) {
	action.spell.Cast(sim, action.nextTarget)
}
func (action *APLActionMultihot) String() string {
	return fmt.Sprintf("Multihot(%s)", action.spell.ActionID)
}

// TernaryUnit is unit when cond holds, else nil.
func TernaryUnit(cond bool, unit *Unit) *Unit {
	if cond {
		return unit
	}
	return nil
}
