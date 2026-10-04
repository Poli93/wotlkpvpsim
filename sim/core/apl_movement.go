package core

import (
	"fmt"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// APL actions and values for movement (see movement.go). Ported from wowsims/cata.

type APLActionMove struct {
	defaultAPLActionImpl
	unit      *Unit
	moveRange APLValue
}

func (rot *APLRotation) newActionMove(config *proto.APLActionMove) APLActionImpl {
	moveRange := rot.coerceTo(rot.newAPLValue(config.RangeFromTarget), proto.APLValueType_ValueTypeFloat)
	if moveRange == nil {
		return nil
	}

	return &APLActionMove{
		unit:      rot.unit,
		moveRange: moveRange,
	}
}
func (action *APLActionMove) GetAPLValues() []APLValue {
	return []APLValue{action.moveRange}
}
func (action *APLActionMove) IsReady(sim *Simulation) bool {
	isPrepull := sim.CurrentTime < 0
	return !action.unit.Moving &&
		(max(action.moveRange.GetFloat(sim), 0) != action.unit.DistanceFromTarget || isPrepull) &&
		action.unit.Hardcast.Expires <= sim.CurrentTime &&
		action.unit.ChanneledDot == nil
}
func (action *APLActionMove) Execute(sim *Simulation) {
	moveRange := action.moveRange.GetFloat(sim)
	if sim.Log != nil {
		action.unit.Log(sim, "[DEBUG] Moving to %.1f yards", moveRange)
	}

	action.unit.MoveTo(moveRange, sim)
}
func (action *APLActionMove) String() string {
	return fmt.Sprintf("Move(%s)", action.moveRange)
}

type APLActionMoveDuration struct {
	defaultAPLActionImpl
	unit         *Unit
	moveDuration APLValue
}

func (rot *APLRotation) newActionMoveDuration(config *proto.APLActionMoveDuration) APLActionImpl {
	moveDuration := rot.coerceTo(rot.newAPLValue(config.Duration), proto.APLValueType_ValueTypeDuration)
	if moveDuration == nil {
		return nil
	}

	return &APLActionMoveDuration{
		unit:         rot.unit,
		moveDuration: moveDuration,
	}
}
func (action *APLActionMoveDuration) GetAPLValues() []APLValue {
	return []APLValue{action.moveDuration}
}
func (action *APLActionMoveDuration) IsReady(sim *Simulation) bool {
	// Only allow a new movement if we're not already moving, or the current movement
	// ends this very step.
	if action.unit.Moving && action.unit.movementAction.NextActionAt != sim.CurrentTime {
		return false
	}

	if action.moveDuration.GetDuration(sim) <= 0 {
		return false
	}

	// Can't start moving in the middle of a cast or channel.
	return (action.unit.Hardcast.Expires <= sim.CurrentTime || action.unit.Hardcast.CanMove) && action.unit.ChanneledDot == nil
}
func (action *APLActionMoveDuration) Execute(sim *Simulation) {
	action.unit.MoveDuration(action.moveDuration.GetDuration(sim), sim)
}
func (action *APLActionMoveDuration) String() string {
	return fmt.Sprintf("MoveDuration(%s)", action.moveDuration)
}

type APLValueUnitIsMoving struct {
	DefaultAPLValueImpl
	unit UnitReference
}

func (rot *APLRotation) newValueUnitIsMoving(config *proto.APLValueUnitIsMoving) APLValue {
	unit := rot.GetSourceUnit(config.SourceUnit)
	if unit.Get() == nil {
		return nil
	}
	return &APLValueUnitIsMoving{
		unit: unit,
	}
}
func (value *APLValueUnitIsMoving) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueUnitIsMoving) GetBool(sim *Simulation) bool {
	return value.unit.Get().Moving
}
func (value *APLValueUnitIsMoving) String() string {
	return "Is Moving"
}

type APLValueDistanceFromTarget struct {
	DefaultAPLValueImpl
	unit UnitReference
}

func (rot *APLRotation) newValueDistanceFromTarget(config *proto.APLValueDistanceFromTarget) APLValue {
	unit := rot.GetSourceUnit(config.SourceUnit)
	if unit.Get() == nil {
		return nil
	}
	return &APLValueDistanceFromTarget{
		unit: unit,
	}
}
func (value *APLValueDistanceFromTarget) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeFloat
}
func (value *APLValueDistanceFromTarget) GetFloat(sim *Simulation) float64 {
	// Position is only materialized on demand while moving.
	value.unit.Get().UpdatePosition(sim)
	return value.unit.Get().DistanceFromTarget
}
func (value *APLValueDistanceFromTarget) String() string {
	return "Distance From Target"
}
