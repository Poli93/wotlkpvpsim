package core

import (
	"fmt"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

type APLValueDotIsActive struct {
	DefaultAPLValueImpl
	dot DotReference
}

func (rot *APLRotation) newValueDotIsActive(config *proto.APLValueDotIsActive) APLValue {
	dot := rot.GetAPLDot(rot.GetTargetUnit(config.TargetUnit), config.SpellId)
	if dot.Get() == nil {
		return nil
	}
	return &APLValueDotIsActive{
		dot: dot,
	}
}
func (value *APLValueDotIsActive) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueDotIsActive) GetBool(sim *Simulation) bool {
	dot := value.dot.Get()
	return dot != nil && dot.IsActiveOrPending() // a DoT on its way to the hostile batch step counts as up
}
func (value *APLValueDotIsActive) String() string {
	return fmt.Sprintf("Dot Is Active(%s)", value.dot.spell.ActionID)
}

type APLValueDotRemainingTime struct {
	DefaultAPLValueImpl
	dot DotReference
}

func (rot *APLRotation) newValueDotRemainingTime(config *proto.APLValueDotRemainingTime) APLValue {
	dot := rot.GetAPLDot(rot.GetTargetUnit(config.TargetUnit), config.SpellId)
	if dot.Get() == nil {
		return nil
	}
	return &APLValueDotRemainingTime{
		dot: dot,
	}
}
func (value *APLValueDotRemainingTime) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueDotRemainingTime) GetDuration(sim *Simulation) time.Duration {
	dot := value.dot.Get()
	if dot == nil {
		return 0
	}
	if dot.IsPending() { // on its way to the hostile batch step: the duration it will have
		return dot.RemainingDurationOrPending(sim)
	}
	return dot.RemainingDuration(sim)
}
func (value *APLValueDotRemainingTime) String() string {
	return fmt.Sprintf("Dot Remaining Time(%s)", value.dot.spell.ActionID)
}

// APLValueDotBaseDuration is the DoT's full duration when freshly applied (its base number
// of ticks, e.g. with set bonuses that add ticks), not counting later extensions.
type APLValueDotBaseDuration struct {
	DefaultAPLValueImpl
	dot          DotReference
	baseDuration time.Duration
}

func (rot *APLRotation) newValueDotBaseDuration(config *proto.APLValueDotBaseDuration) APLValue {
	dot := rot.GetAPLDot(rot.GetTargetUnit(config.TargetUnit), config.SpellId)
	if dot.Get() == nil {
		return nil
	}
	return &APLValueDotBaseDuration{
		dot:          dot,
		baseDuration: dot.Get().TickLength * time.Duration(dot.Get().NumberOfTicks),
	}
}
func (value *APLValueDotBaseDuration) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueDotBaseDuration) GetDuration(_ *Simulation) time.Duration {
	return value.baseDuration
}
func (value *APLValueDotBaseDuration) String() string {
	return fmt.Sprintf("Dot Base Duration(%s)", value.dot.spell.ActionID)
}
