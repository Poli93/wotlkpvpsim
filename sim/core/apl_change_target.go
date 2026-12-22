package core

import (
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// Changing target is off the GCD, but the rotation only looks for something to do when the GCD
// is ready. So the Change Target lines of the priority list are also checked on their own:
// every aplTargetSwapInterval, and at the exact times their conditions compare the current or
// remaining time to (a check for "Current Time == 60s" would otherwise never see 60s).
const aplTargetSwapInterval = time.Millisecond * 50

type aplTargetSwaps struct {
	actions []*APLAction

	currentTimes   []time.Duration // Times compared to Current Time.
	remainingTimes []time.Duration // Times compared to Remaining Time.
}

// newTargetSwaps returns nil if the priority list has no Change Target lines.
func (rot *APLRotation) newTargetSwaps() *aplTargetSwaps {
	swaps := &aplTargetSwaps{}
	for _, action := range rot.priorityList {
		if _, ok := action.impl.(*APLActionChangeTarget); ok {
			swaps.actions = append(swaps.actions, action)
			swaps.findTimes(action.condition)
		}
	}
	if len(swaps.actions) == 0 {
		return nil
	}
	return swaps
}

func (swaps *aplTargetSwaps) findTimes(value APLValue) {
	if value == nil {
		return
	}
	if ref, ok := value.(*APLValueVariableRef); ok {
		swaps.findTimes(ref.shared.inner)
		return
	}
	if cmp, ok := value.(*APLValueCompare); ok {
		swaps.addTime(cmp.lhs, cmp.rhs)
		swaps.addTime(cmp.rhs, cmp.lhs)
	}
	for _, inner := range value.GetInnerValues() {
		swaps.findTimes(inner)
	}
}

func (swaps *aplTargetSwaps) addTime(timeValue APLValue, constValue APLValue) {
	constant, ok := constValue.(*APLValueConst)
	if !ok || timeValue.Type() != proto.APLValueType_ValueTypeDuration {
		return
	}
	switch timeValue.(type) {
	case *APLValueCurrentTime:
		swaps.currentTimes = append(swaps.currentTimes, constant.GetDuration(nil))
	case *APLValueRemainingTime:
		swaps.remainingTimes = append(swaps.remainingTimes, constant.GetDuration(nil))
	}
}

// startTargetSwapChecks is called on the pull.
func (rot *APLRotation) startTargetSwapChecks(sim *Simulation) {
	if rot == nil || rot.targetSwaps == nil || sim.Options.Interactive {
		return
	}
	swaps := rot.targetSwaps

	checkAt := func(at time.Duration, onCheck func(sim *Simulation)) {
		sim.AddPendingAction(&PendingAction{
			NextActionAt: at,
			Priority:     ActionPriorityDOT, // ahead of the GCD and swings of the same moment
			OnAction:     onCheck,
		})
	}

	for _, at := range swaps.currentTimes {
		if at >= sim.CurrentTime {
			checkAt(at, rot.checkTargetSwaps)
		}
	}
	for _, remaining := range swaps.remainingTimes {
		if at := sim.CurrentTime + sim.GetRemainingDuration() - remaining; at >= sim.CurrentTime {
			checkAt(at, rot.checkTargetSwaps)
		}
	}

	var poll func(sim *Simulation)
	poll = func(sim *Simulation) {
		rot.checkTargetSwaps(sim)
		checkAt(sim.CurrentTime+aplTargetSwapInterval, poll)
	}
	checkAt(sim.CurrentTime, poll)
}

func (rot *APLRotation) checkTargetSwaps(sim *Simulation) {
	if rot.inLoop {
		return
	}

	rot.evalGeneration++ // a new look: variable values are worked out again
	for _, action := range rot.targetSwaps.actions {
		if (action.condition != nil && !action.condition.GetBool(sim)) || !action.impl.IsReady(sim) {
			continue
		}
		action.Execute(sim)
		rot.evalGeneration++

		// Nothing in progress: act on the new target now instead of at the next look.
		if rot.unit.GCD.IsReady(sim) && rot.unit.Hardcast.Expires <= sim.CurrentTime {
			rot.DoNextAction(sim)
		}
		return
	}
}
