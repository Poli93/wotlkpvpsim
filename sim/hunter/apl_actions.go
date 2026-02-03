package hunter

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// 1. THE HOOK
func (hunter *Hunter) NewAPLAction(rot *core.APLRotation, config *proto.APLAction) core.APLActionImpl {
	hunterAction := config.GetHunterAction()
	if hunterAction == nil {
		return nil
	}

	switch hunterAction.Action.(type) {
	case *proto.HunterAction_Weave:
		return hunter.newActionWeave(rot, hunterAction.GetWeave())
	}
	return nil
}

// 2. THE FACTORY
func (hunter *Hunter) newActionWeave(rot *core.APLRotation, config *proto.HunterActionWeave) core.APLActionImpl {
	return &APLActionWeave{
		hunter:      hunter,
		moveToMelee: config.Melee,
	}
}

// 3. THE IMPLEMENTATION
type APLActionWeave struct {
	hunter      *Hunter
	moveToMelee bool
}

func (a *APLActionWeave) GetInnerActions() []*core.APLAction                 { return nil }
func (a *APLActionWeave) GetAPLValues() []core.APLValue                      { return nil }
func (a *APLActionWeave) Finalize(*core.APLRotation)                         {}
func (a *APLActionWeave) Reset(*core.Simulation)                             {}
func (a *APLActionWeave) GetNextAction(sim *core.Simulation) *core.APLAction { return nil }

// IsReady prevents the Infinite Loop.
// It returns FALSE if we are already in the requested state.
func (a *APLActionWeave) IsReady(sim *core.Simulation) bool {
	return a.moveToMelee != a.hunter.AutoAttacks.AutoSwingMelee
}

func (a *APLActionWeave) String() string {
	if a.moveToMelee {
		return "Weave (Melee)"
	}
	return "Weave (Ranged)"
}

func (a *APLActionWeave) Execute(sim *core.Simulation) {
	if a.moveToMelee {
		a.hunter.SwitchToMelee(sim)
	} else {
		a.hunter.SwitchToRanged(sim)
	}
}
