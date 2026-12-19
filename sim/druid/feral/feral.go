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
	}

	// The feral Input Delay (min / max): the core holds back every GCD spell by a delay drawn
	// between them (see core/apl_input_delay.go), for APLs and the Optimal Rotation alike.
	// NerdEgghead's formulas plan around the average (cat.latency), which is also the reaction
	// time of APL conditions with reaction time (the core adds the Ping to those).
	minDelay := inputDelayMs(feralOptions.Options.InputDelayMinMs, defaultInputDelayMin)
	maxDelay := max(minDelay, inputDelayMs(feralOptions.Options.InputDelayMaxMs, defaultInputDelayMax))
	cat.InputDelayMin, cat.InputDelayMax = minDelay, maxDelay
	cat.InputDelay = (minDelay + maxDelay) / 2
	cat.latency = cat.InputDelay
	cat.ReactionTime = cat.InputDelay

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

// Default Input Delay range: each press goes off 50-150 ms after the spell becomes possible
// (sniffed medians 63-150 ms at a GCD end).
const (
	defaultInputDelayMin = 50 * time.Millisecond
	defaultInputDelayMax = 150 * time.Millisecond
)

// inputDelayMs maps a setting to a duration: 0 = the default, negative = an explicit 0.
func inputDelayMs(ms int32, def time.Duration) time.Duration {
	switch {
	case ms == 0:
		return def
	case ms < 0:
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}
