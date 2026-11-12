package core

import (
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

type APLValueAutoTimeToNext struct {
	DefaultAPLValueImpl
	unit     *Unit
	autoType proto.APLValueAutoTimeToNext_AutoType
}

func (rot *APLRotation) newValueAutoTimeToNext(config *proto.APLValueAutoTimeToNext) APLValue {
	return &APLValueAutoTimeToNext{
		unit:     rot.unit,
		autoType: config.AutoType,
	}
}
func (value *APLValueAutoTimeToNext) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueAutoTimeToNext) GetDuration(sim *Simulation) time.Duration {
	switch value.autoType {
	case proto.APLValueAutoTimeToNext_AutoTypeRanged:
		return max(0, value.unit.AutoAttacks.NextRangedAttackAt()-sim.CurrentTime)
	case proto.APLValueAutoTimeToNext_AutoTypeMainHand:
		return max(0, value.unit.AutoAttacks.MainhandSwingAt()-sim.CurrentTime)
	case proto.APLValueAutoTimeToNext_AutoTypeOffHand:
		return max(0, value.unit.AutoAttacks.OffhandSwingAt()-sim.CurrentTime)
	}
	return max(0, value.unit.AutoAttacks.NextAttackAt()-sim.CurrentTime)
}
func (value *APLValueAutoTimeToNext) String() string {
	switch value.autoType {
	case proto.APLValueAutoTimeToNext_AutoTypeRanged:
		return "Auto Time To Next (Ranged)"
	case proto.APLValueAutoTimeToNext_AutoTypeMainHand:
		return "Auto Time To Next (Main Hand)"
	case proto.APLValueAutoTimeToNext_AutoTypeOffHand:
		return "Auto Time To Next (Off Hand)"
	}
	return "Auto Time To Next"
}

type APLValueAutoSwingSpeed struct {
	DefaultAPLValueImpl
	unit     *Unit
	autoType proto.APLValueAutoTimeToNext_AutoType
}

func (rot *APLRotation) newValueAutoSwingSpeed(config *proto.APLValueAutoSwingSpeed) APLValue {
	return &APLValueAutoSwingSpeed{
		unit:     rot.unit,
		autoType: config.AutoType,
	}
}
func (value *APLValueAutoSwingSpeed) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueAutoSwingSpeed) GetDuration(sim *Simulation) time.Duration {
	switch value.autoType {
	case proto.APLValueAutoTimeToNext_AutoTypeRanged:
		return value.unit.AutoAttacks.RangedSwingDuration()
	case proto.APLValueAutoTimeToNext_AutoTypeOffHand:
		return value.unit.AutoAttacks.OffhandSwingSpeed()
	}
	return value.unit.AutoAttacks.MainhandSwingSpeed()
}
func (value *APLValueAutoSwingSpeed) String() string {
	switch value.autoType {
	case proto.APLValueAutoTimeToNext_AutoTypeRanged:
		return "Auto Swing Speed (Ranged)"
	case proto.APLValueAutoTimeToNext_AutoTypeOffHand:
		return "Auto Swing Speed (Off Hand)"
	}
	return "Auto Swing Speed (Main Hand)"
}
