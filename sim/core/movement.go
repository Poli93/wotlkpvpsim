package core

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// Movement support, ported from wowsims/cata (sim/core/movement.go).
//
// A unit's position is a single number: its distance from its target, in yards
// (Unit.DistanceFromTarget). A movement is a PendingAction that interpolates the
// position linearly between its start and end; the position is only materialized
// when someone asks for it (UpdatePosition), e.g. at the start of every APL
// evaluation. While moving, hardcasts are blocked (see SpellFlagCanCastWhileMoving)
// and auto attacks are started / stopped as weapons enter or leave their range.

type MovementAction struct {
	PendingAction
	srcPosition float64       // starting position
	endPosition float64       // position once the movement completes
	startTime   time.Duration // starting time of the movement
	speed       float64       // signed movement speed in yards/second, can be 0

	// Position updates scheduled at the exact moments this movement crosses an auto
	// attack range boundary (see scheduleRangeCheckpoints).
	checkpoints []*PendingAction
}

func (action *MovementAction) cancel(sim *Simulation) {
	action.Cancel(sim)
	for _, checkpoint := range action.checkpoints {
		checkpoint.Cancel(sim)
	}
}

func (action *MovementAction) GetCurrentPosition(sim *Simulation) float64 {
	// Snap to the exact destination when done, so that float / ms rounding can never
	// leave the unit a hair away from where an APL Move() asked it to go (which would
	// make that Move() ready again and loop forever on zero-length moves).
	if sim.CurrentTime >= action.NextActionAt {
		return action.endPosition
	}
	return action.srcPosition + float64(sim.CurrentTime-action.startTime)*action.speed/float64(time.Second)
}

func (unit *Unit) initMovement() {
	unit.moveAura = unit.GetOrRegisterAura(Aura{
		Label:     "Movement",
		ActionID:  ActionID{OtherID: proto.OtherAction_OtherActionMove},
		Duration:  NeverExpires,
		MaxStacks: 30, // stacks show the current distance in yards on the timeline

		OnGain: func(aura *Aura, sim *Simulation) {
			unit.Moving = true
		},
		OnExpire: func(aura *Aura, sim *Simulation) {
			unit.Moving = false
			unit.movementAction = nil
		},
	})

	// Moving is not a real cast: it must not fire "on cast" procs.
	flags := SpellFlagMeleeMetrics | SpellFlagNoOnCastComplete
	if unit.Type == EnemyUnit {
		// Targets don't move (yet), and a target with no opponents (sparse raid) has no
		// attack tables for its spell metrics to index into.
		flags |= SpellFlagNoMetrics
	}

	unit.moveSpell = unit.GetOrRegisterSpell(SpellConfig{
		ActionID: ActionID{OtherID: proto.OtherAction_OtherActionMove},
		Flags:    flags,

		ApplyEffects: func(sim *Simulation, target *Unit, spell *Spell) {
			unit.moveAura.Activate(sim)
			unit.moveAura.SetStacks(sim, max(int32(unit.DistanceFromTarget), 1))
		},
	})
}

// MoveTo moves the unit to the given distance from its target at its current
// movement speed.
func (unit *Unit) MoveTo(moveRange float64, sim *Simulation) {
	moveRange = max(moveRange, 0)
	if moveRange == unit.DistanceFromTarget {
		return
	}

	unit.UpdatePosition(sim)
	moveDistance := moveRange - unit.DistanceFromTarget
	speed := unit.GetMovementSpeed()
	timeToMove := DurationFromSeconds(math.Abs(moveDistance) / speed)
	registerMovementAction(unit, sim, TernaryFloat64(moveDistance < 0, -speed, speed), moveRange, sim.CurrentTime+timeToMove)
}

// MoveDuration makes the unit move for the given duration without changing its
// distance to the target (e.g. strafing / dodging a void zone).
func (unit *Unit) MoveDuration(duration time.Duration, sim *Simulation) {
	if duration <= 0 {
		return
	}

	unit.UpdatePosition(sim)
	registerMovementAction(unit, sim, 0, unit.DistanceFromTarget, sim.CurrentTime+duration)
}

func (unit *Unit) UpdatePosition(sim *Simulation) {
	if !unit.Moving {
		return
	}

	oldDist := unit.DistanceFromTarget
	unit.DistanceFromTarget = unit.movementAction.GetCurrentPosition(sim)
	if oldDist == unit.DistanceFromTarget {
		return
	}

	unit.OnMovement(sim, unit.DistanceFromTarget, MovementUpdate)

	unit.AutoAttacks.onDistanceChanged(sim, oldDist)

	yards := max(int32(unit.DistanceFromTarget), 1) // never set to 0 yards as we deactivate the aura
	if yards != unit.moveAura.GetStacks() {
		unit.moveAura.SetStacks(sim, yards)
	}
}

func (unit *Unit) FinalizeMovement(sim *Simulation) {
	if !unit.Moving {
		return
	}

	unit.UpdatePosition(sim)
	unit.moveAura.Deactivate(sim)
	unit.AutoAttacks.onMovementEnd(sim)
	if sim.Log != nil {
		unit.Log(sim, "Stopped walking at %.2f yards", unit.DistanceFromTarget)
	}

	unit.OnMovement(sim, unit.DistanceFromTarget, MovementEnd)
}

// Counts walks the rotation makes outside the movement model, such as a hunter's melee weave, which steps the unit
// between ranges without a Move action. Each counts toward APM like a walk from standing, on the Moving row.
func (unit *Unit) CountWalksByHand(walks int) {
	if unit.moveSpell == nil {
		return
	}
	for range walks {
		unit.moveSpell.CountManualCast(unit.CurrentTarget)
	}
}

func registerMovementAction(unit *Unit, sim *Simulation, speed float64, endPosition float64, endTime time.Duration) {
	if unit.movementAction != nil {
		unit.movementAction.cancel(sim)
	} else {
		// A walk from standing is one press. Turning a walk under way, or re-planning it at a new speed, is none.
		unit.moveSpell.CastByHand(sim, unit.CurrentTarget)
		unit.AutoAttacks.onMovementStart(sim)
	}

	movementAction := &MovementAction{
		startTime:   sim.CurrentTime,
		speed:       speed,
		srcPosition: unit.DistanceFromTarget,
		endPosition: endPosition,
	}

	movementAction.NextActionAt = endTime
	movementAction.OnAction = func(sim *Simulation) {
		unit.FinalizeMovement(sim)

		// WotLK's APL loop has no reaction-time scheduler (Cata's RotationTimer), so
		// re-evaluate the rotation as soon as we arrive. Off-GCD actions (e.g. the next
		// Move()) fire immediately; GCD actions are still picked up by the normal
		// GCD / 50ms idle polling.
		if unit.Rotation != nil && !sim.Options.Interactive {
			unit.Rotation.DoNextAction(sim)
		}
	}

	// The results page's Movement tab draws each walk from this line and the stop that ends it.
	if sim.Log != nil {
		unit.Log(sim, "Walking from %.2f to %.2f yards over %.3fs", movementAction.srcPosition, endPosition, (endTime - sim.CurrentTime).Seconds())
	}
	unit.OnMovement(sim, unit.DistanceFromTarget, MovementStart)
	unit.movementAction = movementAction
	sim.AddPendingAction(&movementAction.PendingAction)
	movementAction.scheduleRangeCheckpoints(sim, unit)
}

// Position is otherwise only materialized when the APL runs, which in WotLK can be a
// whole GCD apart. So auto attacks start / stop exactly when a range boundary is crossed
// (e.g. melee resumes the moment a hunter steps into 5 yards), schedule a position
// update just past each crossing.
func (action *MovementAction) scheduleRangeCheckpoints(sim *Simulation, unit *Unit) {
	if action.speed == 0 {
		return
	}

	src, end := action.srcPosition, action.endPosition
	for _, boundary := range unit.AutoAttacks.rangeBoundaries() {
		// Moving outward the boundary is crossed once position > boundary, moving inward
		// once position <= boundary; either way 1ns past the exact crossing time.
		crosses := (src <= boundary && boundary < end) || (end <= boundary && boundary < src)
		if !crosses {
			continue
		}

		crossAt := action.startTime + DurationFromSeconds(math.Abs(boundary-src)/math.Abs(action.speed)) + 1
		if crossAt >= action.NextActionAt {
			continue // the end of the movement updates the position anyway
		}

		checkpoint := &PendingAction{
			NextActionAt: crossAt,
			OnAction:     unit.UpdatePosition,
		}
		action.checkpoints = append(action.checkpoints, checkpoint)
		sim.AddPendingAction(checkpoint)
	}
}

type MovementUpdateType byte

const (
	MovementStart MovementUpdateType = iota
	MovementUpdate
	MovementEnd
)

type MovementCallback func(sim *Simulation, position float64, kind MovementUpdateType)

func (unit *Unit) RegisterMovementCallback(callback MovementCallback) {
	unit.movementCallbacks = append(unit.movementCallbacks, callback)
}

func (unit *Unit) OnMovement(sim *Simulation, position float64, kind MovementUpdateType) {
	for _, movementCallback := range unit.movementCallbacks {
		movementCallback(sim, position, kind)
	}
}

func (unit *Unit) MultiplyMovementSpeed(sim *Simulation, amount float64) {
	oldMultiplier := unit.PseudoStats.MovementSpeedMultiplier
	oldSpeed := unit.GetMovementSpeed()
	unit.PseudoStats.MovementSpeedMultiplier *= amount
	if sim.Log != nil {
		unit.Log(sim, "[DEBUG] Movement speed changed from %.2f (%.2f%%) to %.2f (%.2f%%)", oldSpeed, (oldMultiplier-1)*100.0, unit.GetMovementSpeed(), (unit.PseudoStats.MovementSpeedMultiplier-1)*100.0)
	}

	// A pending MoveTo depends on our movement speed, so re-plan it to the same
	// destination at the new speed. (MoveDuration has speed 0 and a fixed length.)
	if unit.movementAction != nil && unit.movementAction.speed != 0 {
		unit.MoveTo(unit.movementAction.endPosition, sim)
	}
}

// Returns the units current movement speed in yards / second
func (unit *Unit) GetMovementSpeed() float64 {
	if unit.Type == PlayerUnit {
		return 7. * unit.PseudoStats.MovementSpeedMultiplier
	}

	return 8. * unit.PseudoStats.MovementSpeedMultiplier
}

func (unit *Unit) NewMovementSpeedAura(label string, actionID ActionID, multiplier float64) *Aura {
	aura := MakePermanent(unit.GetOrRegisterAura(Aura{
		Label:    label,
		ActionID: actionID,
	}))

	aura.NewMovementSpeedEffect(multiplier)

	return aura
}

// Movement speed effects don't stack with each other; only the strongest applies.
func (aura *Aura) NewMovementSpeedEffect(multiplier float64) *ExclusiveEffect {
	return aura.NewExclusiveEffect("MovementSpeed", true, ExclusiveEffect{
		Priority: multiplier,
		OnGain: func(ee *ExclusiveEffect, sim *Simulation) {
			ee.Aura.Unit.MultiplyMovementSpeed(sim, 1+multiplier)
		},
		OnExpire: func(ee *ExclusiveEffect, sim *Simulation) {
			ee.Aura.Unit.MultiplyMovementSpeed(sim, 1.0/(1+multiplier))
		},
	})
}
