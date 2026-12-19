package core

import (
	"fmt"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// APLActionGroupReference runs the first ready action of an action group, as if the group's
// actions were written out at this spot of the priority list. Each reference builds its own
// copy of the group's actions, with the reference's values for the group's variables.
type APLActionGroupReference struct {
	defaultAPLActionImpl
	rot     *APLRotation
	name    string
	actions []*APLAction

	// The pick of the current rotation look: IsReady and Execute both ask for it.
	pickGen uint64
	picked  bool
	pick    *APLAction
}

func (rot *APLRotation) newActionGroupReference(config *proto.APLActionGroupReference) APLActionImpl {
	if config.GroupName == "" {
		rot.ValidationWarning("Group Reference must name an action group")
		return nil
	}
	var group *proto.APLGroup
	for _, g := range rot.groups {
		if g.Name == config.GroupName {
			group = g
			break
		}
	}
	if group == nil {
		rot.ValidationWarning("No action group named '%s'", config.GroupName)
		return nil
	}
	if rot.buildingGroups[group.Name] {
		rot.ValidationWarning("Action group '%s' refers to itself", group.Name)
		return nil
	}
	if rot.buildingGroups == nil {
		rot.buildingGroups = make(map[string]bool)
	}

	// While the group's actions are built, its variables (and this reference's values for
	// them, which win) shadow the rotation's variables.
	rot.buildingGroups[group.Name] = true
	rot.variableScopes = append(rot.variableScopes, group.Variables, config.Variables)
	var actions []*APLAction
	for _, item := range group.Actions {
		if item.Hide {
			continue
		}
		if action := rot.newAPLAction(item.Action); action != nil {
			actions = append(actions, action)
		}
	}
	rot.variableScopes = rot.variableScopes[:len(rot.variableScopes)-2]
	delete(rot.buildingGroups, group.Name)

	if len(actions) == 0 {
		rot.ValidationWarning("Action group '%s' has no valid actions", group.Name)
		return nil
	}
	return &APLActionGroupReference{
		rot:     rot,
		name:    group.Name,
		actions: actions,
	}
}
func (action *APLActionGroupReference) GetInnerActions() []*APLAction {
	return Flatten(MapSlice(action.actions, func(action *APLAction) []*APLAction { return action.GetAllActions() }))
}
func (action *APLActionGroupReference) Finalize(rot *APLRotation) {
	for _, inner := range action.actions {
		inner.impl.Finalize(rot)
	}
}
func (action *APLActionGroupReference) IsReady(sim *Simulation) bool {
	return action.NextAction(sim) != nil
}
func (action *APLActionGroupReference) Execute(sim *Simulation) {
	if next := action.NextAction(sim); next != nil {
		next.Execute(sim)
	}
}

// NextAction is the group action that runs now: the first ready one, or nil. It's worked out
// once per rotation look.
func (action *APLActionGroupReference) NextAction(sim *Simulation) *APLAction {
	rot := action.rot
	if rot.inLoop && action.picked && action.pickGen == rot.evalGeneration {
		return action.pick
	}
	var pick *APLAction
	for _, inner := range action.actions {
		if inner.IsReady(sim) {
			pick = inner
			break
		}
	}
	action.pick, action.picked, action.pickGen = pick, rot.inLoop, rot.evalGeneration
	return pick
}
func (action *APLActionGroupReference) Reset(*Simulation) {
	action.picked, action.pick = false, nil
}
func (action *APLActionGroupReference) String() string {
	return fmt.Sprintf("Group(%s)", action.name)
}
