package core

import (
	"fmt"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// disabled to avoid confusion by players as of yet
/*
func (rot *APLRotation) newValueAuraIsKnown(config *proto.APLValueAuraIsKnown) APLValue {
	if config.AuraId == nil {
		return nil
	}

	aura := rot.GetAPLAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)

	return rot.newValueConst(&proto.APLValueConst{
		Val: Ternary(aura.Get() != nil, "true", "false"),
	})
} */

type APLValueAuraIsActive struct {
	DefaultAPLValueImpl
	aura AuraReference
	rot  *APLRotation
}

func (rot *APLRotation) newValueAuraIsActive(config *proto.APLValueAuraIsActive) APLValue {
	aura := rot.GetAPLAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	rot.wakeWhenSeen(aura.Get())
	return &APLValueAuraIsActive{
		aura: aura,
		rot:  rot,
	}
}
func (value *APLValueAuraIsActive) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueAuraIsActive) GetBool(sim *Simulation) bool {
	return value.rot.auraSeenActive(sim, value.aura.Get())
}
func (value *APLValueAuraIsActive) String() string {
	return fmt.Sprintf("Aura Active(%s)", value.aura.String())
}

type APLValueAuraIsActiveWithReactionTime struct {
	DefaultAPLValueImpl
	aura AuraReference
	unit *Unit
	rot  *APLRotation
}

func (rot *APLRotation) newValueAuraIsActiveWithReactionTime(config *proto.APLValueAuraIsActiveWithReactionTime) APLValue {
	aura := rot.GetAPLAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	rot.wakeAfterReactionTime(aura.Get())
	return &APLValueAuraIsActiveWithReactionTime{
		aura: aura,
		unit: rot.unit,
		rot:  rot,
	}
}

// wakeAfterReactionTime makes the rotation look again once the aura has been up for the
// reaction time. Otherwise a condition waiting out the reaction time only turns true at the
// next unrelated rotation check (an Energy tick, a swing, the idle poll), up to ~100 ms late.
func (rot *APLRotation) wakeAfterReactionTime(aura *Aura) {
	if rot.reactionWakeAuras == nil {
		rot.reactionWakeAuras = make(map[*Aura]bool)
	}
	if rot.reactionWakeAuras[aura] {
		return
	}
	rot.reactionWakeAuras[aura] = true
	rot.wakeWhenSeen(aura)

	unit := rot.unit
	aura.ApplyOnGain(func(aura *Aura, sim *Simulation) {
		if sim.CurrentTime < 0 {
			return
		}
		if unit.InputDelayOn(sim) {
			return // the Input Delay's client view wakes the rotation (wakeWhenSeen)
		}
		StartDelayedAction(sim, DelayedActionOptions{
			DoAt:     sim.CurrentTime + unit.reactionDelay(sim),
			Priority: ActionPriorityGCD,
			OnAction: func(sim *Simulation) {
				if aura.IsActive() && !sim.Options.Interactive {
					rot.DoNextAction(sim)
				}
			},
		})
	})
}
func (value *APLValueAuraIsActiveWithReactionTime) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueAuraIsActiveWithReactionTime) GetBool(sim *Simulation) bool {
	aura := value.aura.Get()
	if value.unit.InputDelayOn(sim) {
		// The press draws its own Input Delay, so the reaction is the client seeing the aura.
		return value.rot.auraSeenActive(sim, aura)
	}
	return aura.IsActive() && aura.TimeActive(sim) >= value.unit.reactionDelay(sim)
}
func (value *APLValueAuraIsActiveWithReactionTime) String() string {
	return fmt.Sprintf("Aura Active With Reaction Time(%s)", value.aura.String())
}

type APLValueAuraRemainingTime struct {
	DefaultAPLValueImpl
	aura AuraReference
	rot  *APLRotation
}

func (rot *APLRotation) newValueAuraRemainingTime(config *proto.APLValueAuraRemainingTime) APLValue {
	aura := rot.GetAPLAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	rot.wakeWhenSeen(aura.Get())
	return &APLValueAuraRemainingTime{
		aura: aura,
		rot:  rot,
	}
}
func (value *APLValueAuraRemainingTime) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueAuraRemainingTime) GetDuration(sim *Simulation) time.Duration {
	aura := value.aura.Get()
	if value.rot.auraGainHidden(sim, aura) {
		return 0
	}
	return aura.RemainingDuration(sim)
}
func (value *APLValueAuraRemainingTime) String() string {
	return fmt.Sprintf("Aura Remaining Time(%s)", value.aura.String())
}

// APLValueAuraIsKnown reports whether the unit has the aura at all (e.g. a set bonus's
// indicator aura), active or not. Unlike Aura Is Active it is valid for auras that don't
// exist, so it can guard conditions that depend on them.
type APLValueAuraIsKnown struct {
	DefaultAPLValueImpl
	known bool
	label string
}

func (rot *APLRotation) newValueAuraIsKnown(config *proto.APLValueAuraIsKnown) APLValue {
	sourceUnit := rot.GetSourceUnit(config.SourceUnit)
	known := false
	if sourceUnit.Get() != nil {
		aura := NewAuraReference(sourceUnit, config.AuraId)
		known = aura.Get() != nil
	}
	return &APLValueAuraIsKnown{
		known: known,
		label: ProtoToActionID(config.AuraId).String(),
	}
}
func (value *APLValueAuraIsKnown) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueAuraIsKnown) GetBool(_ *Simulation) bool {
	return value.known
}
func (value *APLValueAuraIsKnown) String() string {
	return fmt.Sprintf("Aura Is Known(%s)", value.label)
}

type APLValueAuraDuration struct {
	DefaultAPLValueImpl
	aura AuraReference
}

func (rot *APLRotation) newValueAuraDuration(config *proto.APLValueAuraDuration) APLValue {
	aura := rot.GetAPLAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	return &APLValueAuraDuration{
		aura: aura,
	}
}
func (value *APLValueAuraDuration) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueAuraDuration) GetDuration(_ *Simulation) time.Duration {
	return value.aura.Get().Duration
}
func (value *APLValueAuraDuration) String() string {
	return fmt.Sprintf("Aura Duration(%s)", value.aura.String())
}

type APLValueAuraActiveTime struct {
	DefaultAPLValueImpl
	aura AuraReference
	rot  *APLRotation
}

func (rot *APLRotation) newValueAuraActiveTime(config *proto.APLValueAuraActiveTime) APLValue {
	aura := rot.GetAPLAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	rot.wakeWhenSeen(aura.Get())
	return &APLValueAuraActiveTime{
		aura: aura,
		rot:  rot,
	}
}
func (value *APLValueAuraActiveTime) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueAuraActiveTime) GetDuration(sim *Simulation) time.Duration {
	aura := value.aura.Get()
	if !value.rot.auraSeenActive(sim, aura) {
		return 0
	}
	return sim.CurrentTime - aura.StartedAt()
}
func (value *APLValueAuraActiveTime) String() string {
	return fmt.Sprintf("Aura Active Time(%s)", value.aura.String())
}

type APLValueAuraNumStacks struct {
	DefaultAPLValueImpl
	aura AuraReference
	rot  *APLRotation
}

func (rot *APLRotation) newValueAuraNumStacks(config *proto.APLValueAuraNumStacks) APLValue {
	aura := rot.GetAPLAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	if aura.Get().MaxStacks == 0 {
		rot.ValidationWarning("%s is not a stackable aura", ProtoToActionID(config.AuraId))
		return nil
	}
	rot.wakeWhenSeen(aura.Get())
	return &APLValueAuraNumStacks{
		aura: aura,
		rot:  rot,
	}
}
func (value *APLValueAuraNumStacks) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeInt
}
func (value *APLValueAuraNumStacks) GetInt(sim *Simulation) int32 {
	return value.rot.auraSeenStacks(sim, value.aura.Get())
}
func (value *APLValueAuraNumStacks) String() string {
	return fmt.Sprintf("Aura Num Stacks(%s)", value.aura.String())
}

type APLValueAuraInternalCooldown struct {
	DefaultAPLValueImpl
	aura AuraReference
	rot  *APLRotation
}

func (rot *APLRotation) newValueAuraInternalCooldown(config *proto.APLValueAuraInternalCooldown) APLValue {
	aura := rot.GetAPLICDAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	rot.wakeWhenSeen(aura.Get())
	return &APLValueAuraInternalCooldown{
		aura: aura,
		rot:  rot,
	}
}
func (value *APLValueAuraInternalCooldown) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueAuraInternalCooldown) GetDuration(sim *Simulation) time.Duration {
	aura := value.aura.Get()
	if value.rot.auraGainHidden(sim, aura) {
		return 0 // the client doesn't know about the proc (and its cooldown) yet
	}
	return aura.Icd.TimeToReady(sim)
}
func (value *APLValueAuraInternalCooldown) String() string {
	return fmt.Sprintf("Aura Remaining ICD(%s)", value.aura.String())
}

type APLValueAuraICDIsReadyWithReactionTime struct {
	DefaultAPLValueImpl
	aura AuraReference
	unit *Unit
	rot  *APLRotation
}

func (rot *APLRotation) newValueAuraICDIsReadyWithReactionTime(config *proto.APLValueAuraICDIsReadyWithReactionTime) APLValue {
	aura := rot.GetAPLICDAura(rot.GetSourceUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	rot.wakeWhenSeen(aura.Get())
	return &APLValueAuraICDIsReadyWithReactionTime{
		aura: aura,
		unit: rot.unit,
		rot:  rot,
	}
}
func (value *APLValueAuraICDIsReadyWithReactionTime) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueAuraICDIsReadyWithReactionTime) GetBool(sim *Simulation) bool {
	aura := value.aura.Get()
	if value.unit.InputDelayOn(sim) {
		return aura.Icd.IsReady(sim) || value.rot.auraGainHidden(sim, aura)
	}
	return aura.Icd.IsReady(sim) || (aura.IsActive() && aura.TimeActive(sim) < value.unit.reactionDelay(sim))
}
func (value *APLValueAuraICDIsReadyWithReactionTime) String() string {
	return fmt.Sprintf("Aura ICD Is Ready with Reaction Time(%s)", value.aura.String())
}

type APLValueAuraShouldRefresh struct {
	DefaultAPLValueImpl
	aura       AuraReference
	maxOverlap APLValue
}

func (rot *APLRotation) newValueAuraShouldRefresh(config *proto.APLValueAuraShouldRefresh) APLValue {
	aura := rot.GetAPLAura(rot.GetTargetUnit(config.SourceUnit), config.AuraId)
	if aura.Get() == nil {
		return nil
	}

	maxOverlap := rot.coerceTo(rot.newAPLValue(config.MaxOverlap), proto.APLValueType_ValueTypeDuration)
	if maxOverlap == nil {
		maxOverlap = rot.newValueConst(&proto.APLValueConst{Val: "0ms"})
	}

	return &APLValueAuraShouldRefresh{
		aura:       aura,
		maxOverlap: maxOverlap,
	}
}
func (value *APLValueAuraShouldRefresh) GetInnerValues() []APLValue {
	return []APLValue{value.maxOverlap}
}
func (value *APLValueAuraShouldRefresh) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueAuraShouldRefresh) GetBool(sim *Simulation) bool {
	return value.aura.Get().ShouldRefreshExclusiveEffects(sim, value.maxOverlap.GetDuration(sim))
}
func (value *APLValueAuraShouldRefresh) String() string {
	return fmt.Sprintf("Should Refresh Aura(%s)", value.aura.String())
}
