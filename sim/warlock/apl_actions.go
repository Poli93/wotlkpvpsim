package warlock

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// NewAPLAction handles warlock-specific APL actions.
func (warlock *Warlock) NewAPLAction(rot *core.APLRotation, config *proto.APLAction) core.APLActionImpl {
	if procDP := config.GetWarlockProcDemonicPact(); procDP != nil {
		return warlock.newActionProcDemonicPact(rot, procDP)
	}

	warlockAction := config.GetWarlockAction()
	if warlockAction == nil {
		return nil
	}

	switch warlockAction.Action.(type) {
	case *proto.WarlockAction_PetAttack:
		return warlock.newActionPetAttack(rot, warlockAction.GetPetAttack())
	case *proto.WarlockAction_PetPassive:
		return warlock.newActionPetPassive(rot, warlockAction.GetPetPassive())
	}
	return nil
}

func (warlock *Warlock) newActionProcDemonicPact(_ *core.APLRotation, _ *proto.WarlockProcDemonicPact) core.APLActionImpl {
	// Unlike the pet-control actions, this one must NOT hold the pet.
	if warlock.Talents.DemonicPact == 0 || warlock.Pet == nil {
		return nil
	}
	return &APLActionProcDemonicPact{warlock: warlock}
}

func (warlock *Warlock) newActionPetAttack(_ *core.APLRotation, _ *proto.WarlockActionPetAttack) core.APLActionImpl {
	if warlock.Pet == nil {
		return nil
	}

	// Auto-detect: simply having a pet-control action in the rotation makes the
	// pet start held at reset. This factory runs at APL-construction time, before
	// the first sim reset, so the flag is set in time.
	warlock.petStartsHeld = true

	return &APLActionPetAttack{warlock: warlock}
}

func (warlock *Warlock) newActionPetPassive(_ *core.APLRotation, _ *proto.WarlockActionPetPassive) core.APLActionImpl {
	if warlock.Pet == nil {
		return nil
	}

	warlock.petStartsHeld = true

	return &APLActionPetPassive{warlock: warlock}
}

type APLActionPetAttack struct {
	warlock        *Warlock
	lastExecutedAt time.Duration
}

func (a *APLActionPetAttack) GetInnerActions() []*core.APLAction                 { return nil }
func (a *APLActionPetAttack) GetAPLValues() []core.APLValue                      { return nil }
func (a *APLActionPetAttack) Finalize(*core.APLRotation)                         {}
func (a *APLActionPetAttack) Reset(*core.Simulation)                             { a.lastExecutedAt = -1 }
func (a *APLActionPetAttack) GetNextAction(sim *core.Simulation) *core.APLAction { return nil }

// IsReady returns true only while the pet is holding, so the action fires when
// the warlock decides to (re-)engage. The per-timestamp guard prevents an
// infinite loop if a Pet Attack and Pet Passive have overlapping conditions.
func (a *APLActionPetAttack) IsReady(sim *core.Simulation) bool {
	return a.warlock.Pet != nil && a.warlock.Pet.holdingFire && a.lastExecutedAt != sim.CurrentTime
}

func (a *APLActionPetAttack) Execute(sim *core.Simulation) {
	a.lastExecutedAt = sim.CurrentTime
	a.warlock.Pet.sendToAttack(sim)
}

func (a *APLActionPetAttack) String() string {
	return "Pet Attack()"
}

type APLActionPetPassive struct {
	warlock        *Warlock
	lastExecutedAt time.Duration
}

func (a *APLActionPetPassive) GetInnerActions() []*core.APLAction                 { return nil }
func (a *APLActionPetPassive) GetAPLValues() []core.APLValue                      { return nil }
func (a *APLActionPetPassive) Finalize(*core.APLRotation)                         {}
func (a *APLActionPetPassive) Reset(*core.Simulation)                             { a.lastExecutedAt = -1 }
func (a *APLActionPetPassive) GetNextAction(sim *core.Simulation) *core.APLAction { return nil }

// IsReady returns true only while the pet is attacking, so the action fires when
// the warlock decides to stop attacking. The per-timestamp guard prevents an
// infinite loop if a Pet Attack and Pet Passive have overlapping conditions.
func (a *APLActionPetPassive) IsReady(sim *core.Simulation) bool {
	return a.warlock.Pet != nil && !a.warlock.Pet.holdingFire && a.lastExecutedAt != sim.CurrentTime
}

func (a *APLActionPetPassive) Execute(sim *core.Simulation) {
	a.lastExecutedAt = sim.CurrentTime
	a.warlock.Pet.sendToPassive(sim)
}

func (a *APLActionPetPassive) String() string {
	return "Pet Passive()"
}

type APLActionProcDemonicPact struct {
	warlock *Warlock
}

func (a *APLActionProcDemonicPact) GetInnerActions() []*core.APLAction                 { return nil }
func (a *APLActionProcDemonicPact) GetAPLValues() []core.APLValue                      { return nil }
func (a *APLActionProcDemonicPact) Finalize(*core.APLRotation)                         {}
func (a *APLActionProcDemonicPact) Reset(*core.Simulation)                             {}
func (a *APLActionProcDemonicPact) GetNextAction(sim *core.Simulation) *core.APLAction { return nil }

// IsReady gates on the Demonic Pact proc ICD (attached to the DP aura), so this
// fires like a real proc and won't bypass the 20s cooldown or loop.
func (a *APLActionProcDemonicPact) IsReady(sim *core.Simulation) bool {
	dp := a.warlock.DemonicPactAura
	return a.warlock.procDemonicPact != nil && dp != nil && dp.Icd != nil && dp.Icd.IsReady(sim)
}

func (a *APLActionProcDemonicPact) Execute(sim *core.Simulation) {
	a.warlock.procDemonicPact(sim)
}

func (a *APLActionProcDemonicPact) String() string {
	return "Proc Demonic Pact()"
}
