package core

import (
	"fmt"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

type APLActionChangeTarget struct {
	defaultAPLActionImpl
	unit      *Unit
	newTarget UnitReference
}

func (rot *APLRotation) newActionChangeTarget(config *proto.APLActionChangeTarget) APLActionImpl {
	newTarget := rot.GetTargetUnit(config.NewTarget)
	if newTarget.Get() == nil {
		return nil
	}
	return &APLActionChangeTarget{
		unit:      rot.unit,
		newTarget: newTarget,
	}
}
func (action *APLActionChangeTarget) IsReady(sim *Simulation) bool {
	newTarget := action.newTarget.Get()
	return action.unit.CurrentTarget != newTarget && !sim.isInactiveTarget(newTarget)
}
func (action *APLActionChangeTarget) Execute(sim *Simulation) {
	if sim.Log != nil {
		action.unit.Log(sim, "Changing target to %s", action.newTarget.Get().Label)
	}
	action.unit.CurrentTarget = action.newTarget.Get()
}
func (action *APLActionChangeTarget) String() string {
	return fmt.Sprintf("Change Target(%s)", action.newTarget.Get().Label)
}

type APLActionCancelAura struct {
	defaultAPLActionImpl
	aura *Aura
}

type APLActionResetSwing struct {
	defaultAPLActionImpl
	unit           *Unit
	lastExecutedAt time.Duration
}

type APLActionActivateAura struct {
	defaultAPLActionImpl
	aura *Aura
}

func (rot *APLRotation) newActionResetSwing(config *proto.APLActionResetSwing) APLActionImpl {
	return &APLActionResetSwing{
		unit:           rot.unit,
		lastExecutedAt: -1,
	}
}

func (action *APLActionResetSwing) Reset(sim *Simulation) {
	action.lastExecutedAt = -1
}

func (action *APLActionResetSwing) IsReady(sim *Simulation) bool {
	return action.unit.AutoAttacks.IsEnabled() && action.lastExecutedAt != sim.CurrentTime
}

func (action *APLActionResetSwing) Execute(sim *Simulation) {
	action.lastExecutedAt = sim.CurrentTime
	if sim.Log != nil {
		action.unit.Log(sim, "Resetting Swing Timer")
	}
	action.unit.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime, false)
}

func (action *APLActionResetSwing) String() string {
	return "Reset Swing()"
}

type APLActionRestartAttack struct {
	defaultAPLActionImpl
	unit           *Unit
	lastExecutedAt time.Duration
}

func (rot *APLRotation) newActionRestartAttack(config *proto.APLActionRestartAttack) APLActionImpl {
	return &APLActionRestartAttack{
		unit:           rot.unit,
		lastExecutedAt: -1,
	}
}

func (action *APLActionRestartAttack) Reset(sim *Simulation) {
	action.lastExecutedAt = -1
}

// At most one press per moment: a press that changes nothing would otherwise stay ready forever.
func (action *APLActionRestartAttack) IsReady(sim *Simulation) bool {
	return action.unit.AutoAttacks.IsEnabled() && action.lastExecutedAt != sim.CurrentTime
}

func (action *APLActionRestartAttack) Execute(sim *Simulation) {
	action.lastExecutedAt = sim.CurrentTime
	action.unit.PressRestartAttack(sim)
}

func (action *APLActionRestartAttack) String() string {
	return "Sync/Desync Macro()"
}

func (rot *APLRotation) newActionCancelAura(config *proto.APLActionCancelAura) APLActionImpl {
	aura := rot.GetAPLAura(rot.GetSourceUnit(&proto.UnitReference{Type: proto.UnitReference_Self}), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	return &APLActionCancelAura{
		aura: aura.Get(),
	}
}

func (rot *APLRotation) newActionActivateAura(config *proto.APLActionActivateAura) APLActionImpl {
	aura := rot.GetAPLAura(rot.GetSourceUnit(&proto.UnitReference{Type: proto.UnitReference_Self}), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	return &APLActionActivateAura{
		aura: aura.Get(),
	}
}

func (action *APLActionCancelAura) IsReady(sim *Simulation) bool {
	return action.aura.IsActive()
}
func (action *APLActionCancelAura) Execute(sim *Simulation) {
	if sim.Log != nil {
		action.aura.Unit.Log(sim, "Cancelling aura %s", action.aura.ActionID)
	}
	action.aura.Deactivate(sim)
}
func (action *APLActionCancelAura) String() string {
	return fmt.Sprintf("Cancel Aura(%s)", action.aura.ActionID)
}

func (action *APLActionActivateAura) IsReady(sim *Simulation) bool {
	return true
}

func (action *APLActionActivateAura) Execute(sim *Simulation) {
	if sim.Log != nil {
		action.aura.Unit.Log(sim, "Activating aura %s", action.aura.ActionID)
	}
	action.aura.Activate(sim)
}

func (action *APLActionActivateAura) String() string {
	return fmt.Sprintf("Activate Aura(%s)", action.aura.ActionID)
}

type APLActionTriggerICD struct {
	defaultAPLActionImpl
	aura *Aura
}

func (rot *APLRotation) newActionTriggerICD(config *proto.APLActionTriggerICD) APLActionImpl {
	aura := rot.GetAPLICDAura(rot.GetSourceUnit(&proto.UnitReference{Type: proto.UnitReference_Self}), config.AuraId)
	if aura.Get() == nil {
		return nil
	}
	return &APLActionTriggerICD{
		aura: aura.Get(),
	}
}
func (action *APLActionTriggerICD) IsReady(sim *Simulation) bool {
	return action.aura.IsActive()
}
func (action *APLActionTriggerICD) Execute(sim *Simulation) {
	if sim.Log != nil {
		action.aura.Unit.Log(sim, "Triggering ICD %s", action.aura.ActionID)
	}
	action.aura.Icd.Use(sim)
}
func (action *APLActionTriggerICD) String() string {
	return fmt.Sprintf("Trigger ICD(%s)", action.aura.ActionID)
}

type APLActionItemSwap struct {
	defaultAPLActionImpl
	character *Character
	swapSet   proto.APLActionItemSwap_SwapSet
	targetSet int
}

// itemSwapSetIndex maps the APL swap-set enum to the engine's set index (Main == 0, Swap1 == 1,
// Swap2 == 2).
func itemSwapSetIndex(s proto.APLActionItemSwap_SwapSet) int {
	switch s {
	case proto.APLActionItemSwap_Swap1:
		return 1
	case proto.APLActionItemSwap_Swap2:
		return 2
	default:
		return 0
	}
}

func (rot *APLRotation) newActionItemSwap(config *proto.APLActionItemSwap) APLActionImpl {
	if config.SwapSet == proto.APLActionItemSwap_Unknown {
		rot.ValidationWarning("Unknown item swap set")
		return nil
	}

	character := rot.unit.Env.Raid.GetPlayerFromUnit(rot.unit).GetCharacter()
	if !character.ItemSwap.IsEnabled() {
		if config.SwapSet != proto.APLActionItemSwap_Main {
			rot.ValidationWarning("No swap set configured in Settings.")
		}
		return nil
	}

	targetSet := itemSwapSetIndex(config.SwapSet)
	if targetSet > character.ItemSwap.NumSwapSets() {
		rot.ValidationWarning("Swap set %s is not configured in Settings.", config.SwapSet)
		return nil
	}

	return &APLActionItemSwap{
		character: character,
		swapSet:   config.SwapSet,
		targetSet: targetSet,
	}
}
func (action *APLActionItemSwap) IsReady(sim *Simulation) bool {
	return action.character.ItemSwap.TargetSet() != action.targetSet
}
func (action *APLActionItemSwap) Execute(sim *Simulation) {
	if sim.Log != nil {
		action.character.Log(sim, "Item Swap to set %s", action.swapSet)
	}

	action.character.ItemSwap.swapToAfterBatch(sim, action.targetSet)
}
func (action *APLActionItemSwap) String() string {
	return fmt.Sprintf("Item Swap(%s)", action.swapSet)
}

type APLActionRelicSwap struct {
	defaultAPLActionImpl
	character *Character
	swapSet   proto.APLActionRelicSwap_SwapSet
}

func (rot *APLRotation) newActionRelicSwap(config *proto.APLActionRelicSwap) APLActionImpl {
	if config.SwapSet == proto.APLActionRelicSwap_Unknown {
		rot.ValidationWarning("Unknown relic swap set")
		return nil
	}

	character := rot.unit.Env.Raid.GetPlayerFromUnit(rot.unit).GetCharacter()
	if !character.RelicSwap.IsEnabled() && character.RelicSwap.SwapToCopyWhenUnset {
		character.RelicSwap.enableCopySwap(character)
	}
	if !character.RelicSwap.IsEnabled() {
		if config.SwapSet != proto.APLActionRelicSwap_Main {
			rot.ValidationWarning("No relic swap set configured in Settings.")
		}
		return nil
	}

	// The APL now does the relic swapping (manual), so automatic swaps step aside.
	character.RelicSwap.aplControlled = true

	return &APLActionRelicSwap{
		character: character,
		swapSet:   config.SwapSet,
	}
}
func (action *APLActionRelicSwap) IsReady(sim *Simulation) bool {
	return (action.swapSet == proto.APLActionRelicSwap_Main) == action.character.RelicSwap.WillBeSwapped()
}
func (action *APLActionRelicSwap) Execute(sim *Simulation) {
	if sim.Log != nil {
		action.character.Log(sim, "Relic Swap to set %s", action.swapSet)
	}

	// SwapRelic simply toggles which relic is equipped; swapping back to the main set and
	// swapping to the alternate set are the same operation.
	action.character.RelicSwap.SwapRelicAfterBatch(sim)
}
func (action *APLActionRelicSwap) String() string {
	return fmt.Sprintf("Relic Swap(%s)", action.swapSet)
}

type APLActionMetaGemSwap struct {
	defaultAPLActionImpl
	character *Character
	target    proto.APLActionMetaGemSwap_Target
}

func (rot *APLRotation) newActionMetaGemSwap(config *proto.APLActionMetaGemSwap) APLActionImpl {
	if config.Target == proto.APLActionMetaGemSwap_Unknown {
		rot.ValidationWarning("Unknown meta gem swap target")
		return nil
	}

	character := rot.unit.Env.Raid.GetPlayerFromUnit(rot.unit).GetCharacter()
	if !character.MetaGemWeave.IsEnabled() {
		rot.ValidationWarning("Meta gem weaving is not enabled in Settings.")
		return nil
	}

	// The APL now decides when to weave (and whether to pull with the weave gem, via a prepull
	// swap); the swap back on proc stays automatic.
	character.MetaGemWeave.aplControlled = true

	return &APLActionMetaGemSwap{
		character: character,
		target:    config.Target,
	}
}
func (action *APLActionMetaGemSwap) IsReady(sim *Simulation) bool {
	mgw := &action.character.MetaGemWeave
	if action.target == proto.APLActionMetaGemSwap_Main {
		return mgw.IsWeaveSocketed()
	}
	// Socketing the weave gem while its ICD is still running would only lose the main meta.
	return !mgw.IsWeaveSocketed() && mgw.WeaveReady(sim)
}
func (action *APLActionMetaGemSwap) Execute(sim *Simulation) {
	action.character.MetaGemWeave.socket(sim, action.target == proto.APLActionMetaGemSwap_Weave)
}
func (action *APLActionMetaGemSwap) String() string {
	return fmt.Sprintf("Meta Gem Swap(%s)", action.target)
}

type APLActionCustomRotation struct {
	defaultAPLActionImpl
	unit  *Unit
	agent Agent

	lastExecutedAt time.Duration
}

func (rot *APLRotation) newActionCustomRotation(config *proto.APLActionCustomRotation) APLActionImpl {
	agent := rot.unit.Env.GetAgentFromUnit(rot.unit)
	if agent == nil {
		panic("Agent not found for custom rotation")
	}

	return &APLActionCustomRotation{
		unit:  rot.unit,
		agent: agent,
	}
}
func (action *APLActionCustomRotation) Reset(sim *Simulation) {
	action.lastExecutedAt = -1
}
func (action *APLActionCustomRotation) IsReady(sim *Simulation) bool {
	// Prevent infinite loops by only allowing this action to be performed once at each timestamp.
	return action.lastExecutedAt != sim.CurrentTime
}
func (action *APLActionCustomRotation) Execute(sim *Simulation) {
	action.lastExecutedAt = sim.CurrentTime
	action.agent.ExecuteCustomRotation(sim)
}
func (action *APLActionCustomRotation) String() string {
	return "Custom Rotation()"
}
