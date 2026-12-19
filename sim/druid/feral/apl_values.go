package feral

import (
	"fmt"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/druid"
)

func (cat *FeralDruid) NewAPLValue(rot *core.APLRotation, config *proto.APLValue) core.APLValue {
	switch config.Value.(type) {
	case *proto.APLValue_CatExcessEnergy:
		return cat.newValueCatExcessEnergy(rot, config.GetCatExcessEnergy())
	case *proto.APLValue_CatNewSavageRoarDuration:
		return cat.newValueCatNewSavageRoarDuration(rot, config.GetCatNewSavageRoarDuration())
	case *proto.APLValue_CatRipMaxRemainingTime:
		return &APLValueCatRipMaxRemainingTime{cat: cat}
	case *proto.APLValue_CatShiftEnergyCap:
		return &APLValueCatShiftEnergyCap{cat: cat}
	case *proto.APLValue_CatIdolweaveEnabled:
		return &APLValueCatIdolweaveEnabled{cat: cat}
	case *proto.APLValue_DruidBleedIsActive:
		return cat.newValueDruidBleedIsActive(rot, config.GetDruidBleedIsActive())
	default:
		return nil
	}
}

type APLValueCatExcessEnergy struct {
	core.DefaultAPLValueImpl
	cat         *FeralDruid
	excludeRake bool
}

func (cat *FeralDruid) newValueCatExcessEnergy(_ *core.APLRotation, config *proto.APLValueCatExcessEnergy) core.APLValue {
	return &APLValueCatExcessEnergy{
		cat:         cat,
		excludeRake: config.ExcludeRake,
	}
}
func (value *APLValueCatExcessEnergy) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeFloat
}

// GetFloat is the Optimal Rotation's excessE: current Energy minus the Energy we have to
// pool for the upcoming Rip (at 5 CP), Rake, Mangle and Savage Roar refreshes.
func (value *APLValueCatExcessEnergy) GetFloat(sim *core.Simulation) float64 {
	cat := value.cat
	pendingPool := PoolingActions{}
	pendingPool.create(4)

	simTimeRemain := sim.GetRemainingDuration()
	if ripDot := cat.Rip.CurDot(); ripDot.IsActive() && ripDot.RemainingDuration(sim) < simTimeRemain-time.Second*10 && cat.ComboPoints() == 5 {
		ripCost := core.Ternary(cat.berserkExpectedAt(sim, ripDot.ExpiresAt()), druid.BerserkCost(cat.Rip.DefaultCast.Cost), cat.Rip.DefaultCast.Cost)
		pendingPool.addAction(ripDot.ExpiresAt(), ripCost)
	}
	if rakeDot := cat.Rake.CurDot(); !value.excludeRake && rakeDot.IsActive() && rakeDot.RemainingDuration(sim) < simTimeRemain-rakeDot.Duration {
		rakeCost := core.Ternary(cat.berserkExpectedAt(sim, rakeDot.ExpiresAt()), druid.BerserkCost(cat.Rake.DefaultCast.Cost), cat.Rake.DefaultCast.Cost)
		pendingPool.addAction(rakeDot.ExpiresAt(), rakeCost)
	}
	// Mangle (or another bleed damage debuff, e.g. Trauma) on the target. Looked up here:
	// cat.bleedAura is only kept up to date by the Optimal Rotation.
	bleedAura := cat.CurrentTarget.GetExclusiveEffectCategory(core.BleedEffectCategory).GetActiveAura()
	if bleedAura.IsActive() && bleedAura.RemainingDuration(sim) < simTimeRemain-time.Second {
		mangleCost := core.Ternary(cat.berserkExpectedAt(sim, bleedAura.ExpiresAt()), druid.BerserkCost(cat.MangleCat.DefaultCast.Cost), cat.MangleCat.DefaultCast.Cost)
		pendingPool.addAction(bleedAura.ExpiresAt(), mangleCost)
	}
	if cat.SavageRoarAura.IsActive() {
		roarCost := core.Ternary(cat.berserkExpectedAt(sim, cat.SavageRoarAura.ExpiresAt()), druid.BerserkCost(cat.SavageRoar.DefaultCast.Cost), cat.SavageRoar.DefaultCast.Cost)
		pendingPool.addAction(cat.SavageRoarAura.ExpiresAt(), roarCost)
	}

	pendingPool.sort()

	floatingEnergy := pendingPool.calcFloatingEnergy(cat, sim)
	return cat.CurrentEnergy() - floatingEnergy
}

// Excess Energy changes with time (pooled refreshes coming due), not only with Energy, so
// the APL has to look again on every Energy tick.
func (value *APLValueCatExcessEnergy) NeedsEveryEnergyTick() bool { return true }

func (value *APLValueCatExcessEnergy) String() string {
	if value.excludeRake {
		return "Cat Excess Energy(no Rake)"
	}
	return "Cat Excess Energy()"
}

// APLValueCatRipMaxRemainingTime is how long Rip would last if it got every Glyph of Shred
// extension it has left, or 0 without Rip. The Optimal Rotation plans Savage Roar clips and
// Rakes around this end time.
type APLValueCatRipMaxRemainingTime struct {
	core.DefaultAPLValueImpl
	cat *FeralDruid
}

func (value *APLValueCatRipMaxRemainingTime) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueCatRipMaxRemainingTime) GetDuration(sim *core.Simulation) time.Duration {
	cat := value.cat
	ripDot := cat.Rip.CurDot()
	if !ripDot.IsActive() {
		return 0
	}
	return ripDot.StartedAt() + time.Duration(cat.maxRipTicks)*ripDot.TickLength - sim.CurrentTime
}
func (value *APLValueCatRipMaxRemainingTime) String() string {
	return "Rip Max Remaining Time()"
}

// APLValueCatIdolweaveEnabled is the Enables Idolweaving setting, so an APL's idol swaps can
// follow it like the Optimal Rotation's idolweave does.
type APLValueCatIdolweaveEnabled struct {
	core.DefaultAPLValueImpl
	cat *FeralDruid
}

func (value *APLValueCatIdolweaveEnabled) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueCatIdolweaveEnabled) GetBool(_ *core.Simulation) bool {
	return value.cat.IdolWeaveActive
}
func (value *APLValueCatIdolweaveEnabled) String() string {
	return "Idolweave Enabled()"
}

// APLValueCatShiftEnergyCap is the most Energy kept when shifting into Cat Form: 20 per point
// of Furor (Cat Form's ApplyEffects); anything above it is lost.
type APLValueCatShiftEnergyCap struct {
	core.DefaultAPLValueImpl
	cat *FeralDruid
}

func (value *APLValueCatShiftEnergyCap) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeFloat
}
func (value *APLValueCatShiftEnergyCap) GetFloat(_ *core.Simulation) float64 {
	return float64(20 * value.cat.Talents.Furor)
}
func (value *APLValueCatShiftEnergyCap) String() string {
	return "Cat Shift Energy Cap()"
}

// APLValueDruidBleedIsActive reports whether the target is bleeding, for Rend and Tear and
// the Omen of Clarity Rake/Rip checks. Assume Bleed Active makes it always true.
type APLValueDruidBleedIsActive struct {
	core.DefaultAPLValueImpl
	cat    *FeralDruid
	target core.UnitReference
}

func (cat *FeralDruid) newValueDruidBleedIsActive(rot *core.APLRotation, config *proto.APLValueDruidBleedIsActive) core.APLValue {
	target := rot.GetTargetUnit(config.TargetUnit)
	if target.Get() == nil {
		return nil
	}
	return &APLValueDruidBleedIsActive{
		cat:    cat,
		target: target,
	}
}
func (value *APLValueDruidBleedIsActive) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeBool
}
func (value *APLValueDruidBleedIsActive) GetBool(_ *core.Simulation) bool {
	return value.cat.IsRendAndTearActive(value.target.Get())
}
func (value *APLValueDruidBleedIsActive) String() string {
	return fmt.Sprintf("Bleed Is Active(%s)", value.target.Get().Label)
}

type APLValueCatNewSavageRoarDuration struct {
	core.DefaultAPLValueImpl
	cat *FeralDruid
}

func (cat *FeralDruid) newValueCatNewSavageRoarDuration(_ *core.APLRotation, _ *proto.APLValueCatNewSavageRoarDuration) core.APLValue {
	return &APLValueCatNewSavageRoarDuration{
		cat: cat,
	}
}
func (value *APLValueCatNewSavageRoarDuration) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}
func (value *APLValueCatNewSavageRoarDuration) GetDuration(_ *core.Simulation) time.Duration {
	cat := value.cat
	return cat.SavageRoarDurationTable[cat.ComboPoints()]
}
func (value *APLValueCatNewSavageRoarDuration) String() string {
	return "New Savage Roar Duration()"
}

func (cat *FeralDruid) NewAPLAction(rot *core.APLRotation, config *proto.APLAction) core.APLActionImpl {
	switch config.Action.(type) {
	case *proto.APLAction_CatOptimalRotationAction:
		return cat.newActionCatOptimalRotationAction(rot, config.GetCatOptimalRotationAction())
	default:
		return nil
	}
}

type APLActionCatOptimalRotationAction struct {
	cat        *FeralDruid
	lastAction time.Duration
	lastLoop   int
}

// everyEnergyTick makes the APL look again on every Energy tick, which the single target
// Optimal Rotation needs as it decides on Excess Energy (see APLValueCatExcessEnergy).
type everyEnergyTick struct{ core.DefaultAPLValueImpl }

func (everyEnergyTick) Type() proto.APLValueType      { return proto.APLValueType_ValueTypeBool }
func (everyEnergyTick) GetBool(*core.Simulation) bool { return false }
func (everyEnergyTick) NeedsEveryEnergyTick() bool    { return true }
func (everyEnergyTick) String() string                { return "Every Energy Tick" }

func (impl *APLActionCatOptimalRotationAction) GetInnerActions() []*core.APLAction { return nil }
func (impl *APLActionCatOptimalRotationAction) GetAPLValues() []core.APLValue {
	return []core.APLValue{everyEnergyTick{}}
}
func (impl *APLActionCatOptimalRotationAction) Finalize(*core.APLRotation) {}
func (impl *APLActionCatOptimalRotationAction) GetNextAction(*core.Simulation) *core.APLAction {
	return nil
}

func (cat *FeralDruid) newActionCatOptimalRotationAction(_ *core.APLRotation, config *proto.APLActionCatOptimalRotationAction) core.APLActionImpl {
	rotationOptions := &proto.FeralDruid_Rotation{
		RotationType:       config.RotationType,
		MaintainFaerieFire: true,
		UseRake:            config.UseRake,
		UseBite:            config.UseBite,
		BiteTime:           config.BiteTime,
		MangleSpam:         false,
		MaxFfDelay:         config.MaxFfDelay,
		Powerbear:          false,
		MinRoarOffset:      config.MinRoarOffset,
		RipLeeway:          config.RipLeeway,
		HotUptime:          0.0,
		FlowerWeave:        config.FlowerWeave,
		ManualParams:       config.ManualParams,
		IdolWeave:          config.IdolWeave,

		FlowerWeaveNoStopAttack: config.FlowerWeaveNoStopAttack,
	}

	cat.setupRotation(rotationOptions)

	return &APLActionCatOptimalRotationAction{
		cat: cat,
	}
}

func (action *APLActionCatOptimalRotationAction) IsReady(sim *core.Simulation) bool {
	if action.cat.Rotation.RotationType == proto.FeralDruid_Rotation_SingleTarget {
		// Once per run of the priority list.
		return action.lastLoop != action.cat.Unit.Rotation.LoopCount()
	}
	return sim.CurrentTime > action.lastAction
}

func (action *APLActionCatOptimalRotationAction) Execute(sim *core.Simulation) {
	cat := action.cat

	if cat.Rotation.RotationType == proto.FeralDruid_Rotation_SingleTarget {
		action.lastLoop = cat.Unit.Rotation.LoopCount()
		// Tiger's Fury before and after the GCD decision, as an APL re-checks its Tiger's
		// Fury line after casting.
		cat.doTigersFury(sim)
		cat.singleTargetStep(sim)
		cat.doTigersFury(sim)
		return
	}

	if cat.GCD.IsReady(sim) && (cat.rotationAction == nil || sim.CurrentTime >= cat.rotationAction.NextActionAt) {
		cat.OnGCDReady(sim)
	}

	cat.doTigersFury(sim)
	action.lastAction = sim.CurrentTime
}

func (action *APLActionCatOptimalRotationAction) Reset(*core.Simulation) {
	action.cat.usingHardcodedAPL = true
	action.lastAction = core.DurationFromSeconds(-100)
}

func (action *APLActionCatOptimalRotationAction) String() string {
	return "Execute Optimal Cat Action()"
}
