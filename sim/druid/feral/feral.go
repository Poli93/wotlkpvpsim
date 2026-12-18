package feral

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/druid"
)

func RegisterFeralDruid() {
	core.RegisterAgentFactory(
		proto.Player_FeralDruid{},
		proto.Spec_SpecFeralDruid,
		func(character *core.Character, options *proto.Player) core.Agent {
			return NewFeralDruid(character, options)
		},
		func(player *proto.Player, spec interface{}) {
			playerSpec, ok := spec.(*proto.Player_FeralDruid)
			if !ok {
				panic("Invalid spec value for Feral Druid!")
			}
			player.Spec = playerSpec
		},
	)
}

func NewFeralDruid(character *core.Character, options *proto.Player) *FeralDruid {
	feralOptions := options.GetFeralDruid()
	selfBuffs := druid.SelfBuffs{}

	cat := &FeralDruid{
		Druid: druid.New(character, druid.Cat, selfBuffs, options.TalentsString),
		// The Optimal Rotation acts without an input delay, like APLs. It only waits out the
		// reaction time on Clearcasting procs (clearcastingNoticed). NerdEgghead's formulas
		// keep their latency terms, at 0.
		latency: 0,
	}

	// The feral Latency setting is the reaction time to procs (Clearcasting), for the
	// Optimal Rotation and for APL conditions with reaction time.
	if feralOptions.Options.LatencyMs > 0 {
		cat.ReactionTime = time.Duration(feralOptions.Options.LatencyMs) * time.Millisecond
	}

	cat.SelfBuffs.InnervateTarget = &proto.UnitReference{}
	if feralOptions.Options.InnervateTarget != nil {
		cat.SelfBuffs.InnervateTarget = feralOptions.Options.InnervateTarget
	}

	cat.AssumeBleedActive = feralOptions.Options.AssumeBleedActive
	cat.BearWeaveType = feralOptions.Options.BearWeaveType
	cat.IdolWeaveActive = feralOptions.Options.IdolWeaveActive
	cat.FlowerWeaveActive = feralOptions.Options.FlowerWeaveActive
	cat.FlowerWeaveStopAttack = !feralOptions.Options.FlowerWeaveNoStopAttack

	// With no Idolweave Idol picked, APL idol swaps swap to a copy of the equipped idol.
	cat.RelicSwap.SwapToCopyWhenUnset = true
	// Idol swaps riding the shift GCD (automatic or APL idolweave) cost at least 200ms.
	cat.RelicSwap.MinMidGCDDelay = idolWeaveSwapDelay

	// "GotW Raid Targets" setting drives the Gift of the Wild Omen of Clarity
	// proc chance. 0 (unset) keeps the default of 30 from druid.New().
	if feralOptions.Options.GiftOfTheWildTargets > 0 {
		cat.GiftOfTheWildTargets = feralOptions.Options.GiftOfTheWildTargets
	}
	cat.maxRipTicks = cat.MaxRipTicks()

	cat.EnableEnergyBar(100.0)

	cat.EnableRageBar(core.RageBarOptions{RageMultiplier: 1, MHSwingSpeed: 2.5})

	//cat.ReplaceBearMHFunc = cat.TryMaul
	//cat.ReplaceBearMHFunc = bear.TryMaul // test
	cat.EnableAutoAttacks(cat, core.AutoAttackOptions{
		// Base paw weapon.
		MainHand:       cat.GetCatWeapon(),
		AutoSwingMelee: true,
		ReplaceMHSwing: cat.ReplaceBearMHFunc,
	})

	cat.ReplaceBearMHFunc = func(sim *core.Simulation, mhSwingSpell *core.Spell) *core.Spell {
		return cat.checkReplaceMaul(sim, mhSwingSpell)
	}

	if testHookNew != nil {
		testHookNew(cat)
	}

	return cat
}

type FeralDruid struct {
	*druid.Druid

	Rotation FeralDruidRotation

	prepopOoc         bool
	missChance        float64
	readyToShift      bool
	shiftAfterSwingAt time.Duration // bear swing the rotation is waiting for before shifting to Cat (0 = none)
	readyToGift       bool
	waitingForTick    bool
	latency           time.Duration
	maxRipTicks       int32
	berserkUsed       bool
	bleedAura         *core.Aura
	lastShift         time.Duration
	ripRefreshPending bool
	usingHardcodedAPL bool

	// Set by tests that check an APL's idol swaps against the Optimal Rotation's
	// idolweave: the rotation's decisions then assume idolweaving even though the APL
	// does the swaps.
	decideAsIdolWeaving bool

	rotationAction *core.PendingAction
}

func (cat *FeralDruid) GetDruid() *druid.Druid {
	return cat.Druid
}

func (cat *FeralDruid) MissChance() float64 {
	at := cat.AttackTables[cat.CurrentTarget.UnitIndex]
	miss := at.BaseMissChance - cat.Shred.PhysicalHitChance(at)
	dodge := at.BaseDodgeChance - cat.Shred.ExpertisePercentage() - cat.CurrentTarget.PseudoStats.DodgeReduction
	return miss + dodge
}

func (cat *FeralDruid) Initialize() {
	cat.Druid.Initialize()
	cat.RegisterFeralCatSpells()
	if cat.ClearcastingAura != nil {
		cat.lookAfterClearcastingProc()
	}

	originalBearApply := cat.BearForm.ApplyEffects

	cat.BearForm.ApplyEffects = func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {

		originalBearApply(sim, target, spell)

		// Instantly cast Enrage in the exact same microsecond if it's ready
		if cat.Enrage != nil && cat.Enrage.IsReady(sim) {
			cat.Enrage.Cast(sim, nil)
		}
	}
}

func (cat *FeralDruid) Reset(sim *core.Simulation) {
	cat.Druid.Reset(sim)
	cat.Druid.ClearForm(sim)
	cat.CatFormAura.Activate(sim)
	cat.readyToShift = false
	cat.shiftAfterSwingAt = 0
	cat.waitingForTick = false
	cat.berserkUsed = false
	cat.rotationAction = nil

	if testHookReset != nil {
		testHookReset(cat, sim)
	}
}

// Hooks for tests that check an APL against the Optimal Rotation's decisions (see
// apl_oracle_test.go); nil otherwise.
var (
	testHookNew       func(cat *FeralDruid)
	testHookReset     func(cat *FeralDruid, sim *core.Simulation)
	testHookMaulSwing func(cat *FeralDruid, sim *core.Simulation)
)
