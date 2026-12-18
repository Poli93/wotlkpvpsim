package core

import (
	"fmt"
	"strings"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// APLActionStopAttack is /stopattack: auto attacks stop but keep their swing timer, so a
// swing that comes due while stopped goes out as soon as they restart. They restart after
// the duration, or earlier if something else restarts them (e.g. a druid shapeshift).
type APLActionStopAttack struct {
	defaultAPLActionImpl
	unit     *Unit
	duration APLValue

	restart *PendingAction
}

func (rot *APLRotation) newActionStopAttack(config *proto.APLActionStopAttack) APLActionImpl {
	unit := rot.unit
	durationVal := rot.coerceTo(rot.newAPLValue(config.Duration), proto.APLValueType_ValueTypeDuration)
	if durationVal == nil {
		return nil
	}

	return &APLActionStopAttack{
		unit:     unit,
		duration: durationVal,
	}
}
func (action *APLActionStopAttack) GetAPLValues() []APLValue {
	return []APLValue{action.duration}
}
func (action *APLActionStopAttack) Reset(*Simulation) {
	action.restart = nil
}
func (action *APLActionStopAttack) IsReady(sim *Simulation) bool {
	aa := &action.unit.AutoAttacks
	duration := action.duration.GetDuration(sim)
	if duration <= 0 {
		return false
	}
	if aa.IsEnabled() {
		return true
	}
	// Also ready to extend another Stop Attack that is still running (one that ends now
	// included), so two back-to-back stops chain instead of this one waiting for the attacks
	// to restart.
	ownRunning := action.restart != nil && !action.restart.consumed && !action.restart.cancelled
	return !ownRunning && sim.CurrentTime <= aa.stopAttackUntil && sim.CurrentTime+duration > aa.stopAttackUntil
}

func (action *APLActionStopAttack) Execute(sim *Simulation) {
	if sim.Log != nil {
		action.unit.Log(sim, "Stopping auto attacks")
	}
	aa := &action.unit.AutoAttacks
	aa.CancelAutoSwing(sim)
	until := sim.CurrentTime + action.duration.GetDuration(sim)
	aa.stopAttackUntil = max(aa.stopAttackUntil, until)

	if action.restart != nil {
		action.restart.Cancel(sim)
	}
	action.restart = &PendingAction{
		NextActionAt: until,
		OnAction: func(sim *Simulation) {
			// Does nothing if a later Stop Attack still holds the attacks off.
			aa.EnableAutoSwing(sim)
		},
	}
	sim.AddPendingAction(action.restart)
}

func (action *APLActionStopAttack) String() string {
	return fmt.Sprintf("Stop Attack(%s)", action.duration)
}

type APLActionStartAttack struct {
	defaultAPLActionImpl
	unit *Unit
}

func (rot *APLRotation) newActionStartAttack(_ *proto.APLActionStartAttack) APLActionImpl {
	return &APLActionStartAttack{
		unit: rot.unit,
	}
}
func (action *APLActionStartAttack) IsReady(sim *Simulation) bool {
	aa := &action.unit.AutoAttacks
	return (aa.AutoSwingMelee || aa.AutoSwingRanged) && !aa.IsEnabled()
}

func (action *APLActionStartAttack) Execute(sim *Simulation) {
	if sim.Log != nil {
		action.unit.Log(sim, "Starting auto attacks")
	}
	aa := &action.unit.AutoAttacks
	// Ends any running Stop Attack: its own restart then finds the attacks already on.
	aa.stopAttackUntil = 0
	aa.EnableAutoSwing(sim)
}

func (action *APLActionStartAttack) String() string {
	return "Start Attack()"
}

type APLActionWait struct {
	defaultAPLActionImpl
	unit     *Unit
	duration APLValue

	curWaitTime time.Duration
}

func (rot *APLRotation) newActionWait(config *proto.APLActionWait) APLActionImpl {
	unit := rot.unit
	durationVal := rot.coerceTo(rot.newAPLValue(config.Duration), proto.APLValueType_ValueTypeDuration)
	if durationVal == nil {
		return nil
	}

	return &APLActionWait{
		unit:     unit,
		duration: durationVal,
	}
}
func (action *APLActionWait) GetAPLValues() []APLValue {
	return []APLValue{action.duration}
}
func (action *APLActionWait) IsReady(sim *Simulation) bool {
	return action.duration.GetDuration(sim) > 0
}

func (action *APLActionWait) Execute(sim *Simulation) {
	action.unit.Rotation.pushControllingAction(action)
	action.curWaitTime = sim.CurrentTime + action.duration.GetDuration(sim)

	pa := &PendingAction{
		Priority:     ActionPriorityLow,
		OnAction:     action.unit.gcdAction.OnAction,
		NextActionAt: action.curWaitTime,
	}
	sim.AddPendingAction(pa)
}

func (action *APLActionWait) GetNextAction(sim *Simulation) *APLAction {
	if sim.CurrentTime >= action.curWaitTime {
		action.unit.Rotation.popControllingAction(action)
		return action.unit.Rotation.getNextAction(sim)
	} else {
		return nil
	}
}

func (action *APLActionWait) String() string {
	return fmt.Sprintf("Wait(%s)", action.duration)
}

type APLActionWaitUntil struct {
	defaultAPLActionImpl
	unit      *Unit
	condition APLValue
}

func (rot *APLRotation) newActionWaitUntil(config *proto.APLActionWaitUntil) APLActionImpl {
	unit := rot.unit
	conditionVal := rot.coerceTo(rot.newAPLValue(config.Condition), proto.APLValueType_ValueTypeBool)
	if conditionVal == nil {
		return nil
	}

	return &APLActionWaitUntil{
		unit:      unit,
		condition: conditionVal,
	}
}
func (action *APLActionWaitUntil) GetAPLValues() []APLValue {
	return []APLValue{action.condition}
}
func (action *APLActionWaitUntil) IsReady(sim *Simulation) bool {
	return !action.condition.GetBool(sim)
}

func (action *APLActionWaitUntil) Execute(sim *Simulation) {
	action.unit.Rotation.pushControllingAction(action)
}

func (action *APLActionWaitUntil) GetNextAction(sim *Simulation) *APLAction {
	if action.condition.GetBool(sim) {
		action.unit.Rotation.popControllingAction(action)
		return action.unit.Rotation.getNextAction(sim)
	} else {
		return nil
	}
}

func (action *APLActionWaitUntil) String() string {
	return fmt.Sprintf("WaitUntil(%s)", action.condition)
}

//////////////////////////////////////////////////////////////////////////////////////////////

type APLActionStopAttackUntil struct {
	defaultAPLActionImpl
	unit      *Unit
	condition APLValue
}

func (rot *APLRotation) newActionStopAttackUntil(config *proto.APLActionStopAttackUntil) APLActionImpl {
	unit := rot.unit
	conditionVal := rot.coerceTo(rot.newAPLValue(config.Condition), proto.APLValueType_ValueTypeBool)
	if conditionVal == nil {
		return nil
	}

	return &APLActionStopAttackUntil{
		unit:      unit,
		condition: conditionVal,
	}
}
func (action *APLActionStopAttackUntil) GetAPLValues() []APLValue {
	return []APLValue{action.condition}
}
func (action *APLActionStopAttackUntil) IsReady(sim *Simulation) bool {
	return !action.condition.GetBool(sim)
}

func (action *APLActionStopAttackUntil) Execute(sim *Simulation) {
	action.unit.Rotation.pushControllingAction(action)
}

func (action *APLActionStopAttackUntil) GetNextAction(sim *Simulation) *APLAction {
	if action.condition.GetBool(sim) {
		action.unit.Rotation.popControllingAction(action)
		return action.unit.Rotation.getNextAction(sim)
	}

	checkInterval := time.Millisecond * 50
	nextAttack := action.unit.AutoAttacks.NextAttackAt()
	if nextAttack < sim.CurrentTime+checkInterval {
		action.unit.AutoAttacks.DelayMeleeBy(sim, sim.CurrentTime+checkInterval-nextAttack+1)
	}

	action.unit.WaitUntil(sim, sim.CurrentTime+checkInterval)
	return nil
}

func (action *APLActionStopAttackUntil) String() string {
	return fmt.Sprintf("StopAttackUntil(%s)", action.condition)
}

type APLActionSchedule struct {
	defaultAPLActionImpl
	innerAction *APLAction

	timings       []time.Duration
	nextTimingIdx int
}

func (rot *APLRotation) newActionSchedule(config *proto.APLActionSchedule) APLActionImpl {
	innerAction := rot.newAPLAction(config.InnerAction)
	if innerAction == nil {
		return nil
	}

	timingStrs := strings.Split(config.Schedule, ",")
	if len(timingStrs) == 0 {
		return nil
	}

	timings := make([]time.Duration, len(timingStrs))
	valid := true
	for i, timingStr := range timingStrs {
		if durVal, err := time.ParseDuration(strings.TrimSpace(timingStr)); err == nil {
			timings[i] = durVal
		} else {
			rot.ValidationWarning("Invalid duration value '%s'", strings.TrimSpace(timingStr))
			valid = false
		}
	}
	if !valid {
		return nil
	}

	return &APLActionSchedule{
		innerAction: innerAction,
		timings:     timings,
	}
}
func (action *APLActionSchedule) Reset(*Simulation) {
	action.nextTimingIdx = 0
}
func (action *APLActionSchedule) GetInnerActions() []*APLAction {
	return []*APLAction{action.innerAction}
}
func (action *APLActionSchedule) IsReady(sim *Simulation) bool {
	return action.nextTimingIdx < len(action.timings) &&
		sim.CurrentTime >= action.timings[action.nextTimingIdx] &&
		action.innerAction.IsReady(sim)
}

func (action *APLActionSchedule) Execute(sim *Simulation) {
	action.nextTimingIdx++
	action.innerAction.Execute(sim)
}

func (action *APLActionSchedule) String() string {
	return fmt.Sprintf("Schedule(%s, %s)", action.timings, action.innerAction)
}
