package core

import (
	"strconv"
	"time"
)

type OnSnapshot func(sim *Simulation, target *Unit, dot *Dot, isRollover bool)
type OnTick func(sim *Simulation, target *Unit, dot *Dot)

type DotConfig struct {
	IsAOE    bool // Set to true for AOE dots (Blizzard, Hurricane, Consecrate, etc)
	SelfOnly bool // Set to true to only create the self-hot.
	IsBleed  bool // Set to true for bleed effects (Rend, Rip, Rupture, etc), tracked per target by Unit.IsBleeding().

	// Optional, will default to the corresponding spell.
	Spell *Spell

	Aura Aura

	NumberOfTicks int32         // number of ticks over the whole duration
	TickLength    time.Duration // time between each tick

	// If true, tick length will be shortened based on casting speed.
	AffectedByCastSpeed bool

	// Set for "DoTs" that are not a debuff landed by a hit but a timer started by the cast (a totem's attacks,
	// Starfall's stars), so Warmane hostile batching does not move their start to the batch step.
	StartsAtCast bool

	OnSnapshot OnSnapshot
	OnTick     OnTick
}

type Dot struct {
	Spell *Spell

	// Embed Aura, so we can use IsActive/Refresh/etc directly.
	*Aura

	NumberOfTicks int32         // number of ticks over the whole duration
	TickLength    time.Duration // time between each tick

	// If true, tick length will be shortened based on casting speed.
	AffectedByCastSpeed bool

	OnSnapshot OnSnapshot
	OnTick     OnTick

	SnapshotBaseDamage         float64
	SnapshotCritChance         float64
	SnapshotAttackerMultiplier float64

	tickAction *PendingAction
	tickPeriod time.Duration

	// Number of ticks since last call to Apply().
	TickCount int32

	lastTickTime time.Duration
	isChanneled  bool
	isAOE        bool // AOE or self-only dot (on the caster)
	startsAtCast bool // DotConfig.StartsAtCast

	pendingApplies int32         // applications cast but still waiting for their hostile batch step
	pendingLandAt  time.Duration // when the latest of them lands
}

// IsPending reports whether an application of this dot was cast and is waiting for its hostile batch step.
func (dot *Dot) IsPending() bool {
	return dot.pendingApplies > 0
}

// IsActiveOrPending is IsActive, also counting an application on its way (hostile batching): rotation checks use
// it so a DoT cast a moment ago is not cast again before it lands.
func (dot *Dot) IsActiveOrPending() bool {
	return dot.IsActive() || dot.IsPending()
}

// RemainingDurationOrPending is the remaining duration, or for a pending application the duration it will have
// when it lands. 0 when neither active nor pending.
func (dot *Dot) RemainingDurationOrPending(sim *Simulation) time.Duration {
	if dot.IsPending() {
		period := dot.TickLength
		if dot.AffectedByCastSpeed {
			period = dot.Spell.Unit.ApplyCastSpeedForSpell(dot.TickLength, dot.Spell)
		}
		return dot.pendingLandAt - sim.CurrentTime + period*time.Duration(dot.NumberOfTicks)
	}
	if !dot.IsActive() {
		return 0
	}
	return dot.RemainingDuration(sim)
}

// TickPeriod is how fast the snapshot dot ticks.
func (dot *Dot) TickPeriod() time.Duration {
	return dot.tickPeriod
}

func (dot *Dot) NextTickAt() time.Duration {
	return dot.lastTickTime + dot.tickPeriod
}

func (dot *Dot) TimeUntilNextTick(sim *Simulation) time.Duration {
	return dot.NextTickAt() - sim.CurrentTime
}

func (dot *Dot) MaxTicksRemaining() int32 {
	return dot.NumberOfTicks - dot.TickCount
}

func (dot *Dot) NumTicksRemaining(sim *Simulation) int {
	maxTicksRemaining := dot.MaxTicksRemaining()
	finalTickAt := dot.lastTickTime + dot.tickPeriod*time.Duration(maxTicksRemaining)
	return max(0, int((finalTickAt-sim.CurrentTime)/dot.tickPeriod)+1)
}

// Roll over = gets carried over with everlasting refresh and doesn't get applied if triggered when the spell is already up.
// - Example: critical strike rating, internal % damage modifiers: buffs or debuffs on player
// Nevermelting Ice, Shadow Mastery (ISB), Trick of the Trades, Deaths Embrace, Thaddius Polarity, Hera Spores, Crit on weapons from swapping

// Snapshot = calculation happens at refresh and application (stays up even if buff falls of, until new refresh or application)
// - Example: Spell power, Haste rating
// Blood Fury, Lightweave Embroid, Eradication, Bloodlust

// Dynamic = realtime update
// - Example: external % damage modifier debuffs on target
// Haunt, Curse of Shadow, Shadow Embrace

// Rollover is used to reset the duration of a dot from an external spell (not casting the dot itself)
// This keeps the snapshot crit and %dmg modifiers.
// However, sp and haste are recalculated.
func (dot *Dot) Rollover(sim *Simulation) {
	if dot.deferToHostileBatch(sim, func(sim *Simulation) {
		// A refresh of a debuff that ran out before the refresh landed does nothing.
		if dot.IsActive() {
			dot.Rollover(sim)
		}
	}) {
		return
	}
	dot.TakeSnapshot(sim, true)

	dot.RecomputeAuraDuration() // recalculate haste
	dot.Aura.Refresh(sim)       // update aura's duration

	oldNextTick := dot.tickAction.NextActionAt
	dot.tickAction.Cancel(sim) // remove old PA ticker

	// recreate with new period, resetting the next tick.
	periodicOptions := dot.basePeriodicOptions()
	periodicOptions.Period = dot.tickPeriod
	dot.tickAction = NewPeriodicAction(sim, periodicOptions)
	dot.tickAction.NextActionAt = oldNextTick
	sim.AddPendingAction(dot.tickAction)
}

func (dot *Dot) RescheduleNextTick(sim *Simulation) {
	dot.RecomputeAuraDuration()

	dot.tickAction.Cancel(sim) // remove old PA ticker

	// recreate with new period, resetting the next tick.
	periodicOptions := dot.basePeriodicOptions()
	periodicOptions.Period = dot.tickPeriod
	dot.tickAction = NewPeriodicAction(sim, periodicOptions)
	dot.tickAction.NextActionAt = dot.lastTickTime + dot.tickPeriod
	sim.AddPendingAction(dot.tickAction)
}

func (dot *Dot) Apply(sim *Simulation) {
	if dot.deferToHostileBatch(sim, dot.apply) {
		return
	}
	dot.apply(sim)
}

func (dot *Dot) apply(sim *Simulation) {
	dot.TakeSnapshot(sim, false)

	dot.Cancel(sim)
	dot.TickCount = 0
	dot.RecomputeAuraDuration()
	dot.Aura.Activate(sim)
}

// ApplyOrReset is used for rolling dots that reset the tick timer on reapplication.
// This is more efficient than Apply(), and works around tickAction.CleanUp() wrongly generating
// an extra ticks if (re-)application and tick happen at the same time.
func (dot *Dot) ApplyOrReset(sim *Simulation) {
	if !dot.IsActive() {
		dot.apply(sim) // rolling dots keep their own timing (not moved to the hostile batch)
		return
	}

	dot.TakeSnapshot(sim, true)

	dot.RecomputeAuraDuration() // recalculate haste
	dot.Aura.Refresh(sim)       // update aura's duration

	dot.TickCount = 0

	oldTickAction := dot.tickAction
	dot.tickAction = nil      // prevent tickAction.CleanUp() from adding an extra tick
	oldTickAction.Cancel(sim) // remove old PA ticker

	// recreate with new period, resetting the next tick.
	periodicOptions := dot.basePeriodicOptions()
	periodicOptions.Period = dot.tickPeriod
	dot.tickAction = NewPeriodicAction(sim, periodicOptions)
	sim.AddPendingAction(dot.tickAction)
}

// Like Apply(), but does not reset the tick timer.
func (dot *Dot) ApplyOrRefresh(sim *Simulation) {
	if dot.deferToHostileBatch(sim, dot.ApplyOrRefresh) {
		return
	}
	dot.TakeSnapshot(sim, false)

	dot.TickCount = 0
	dot.RecomputeAuraDuration()
	dot.Aura.Activate(sim)
}

func (dot *Dot) Cancel(sim *Simulation) {
	if dot.Aura.IsActive() {
		dot.Aura.Deactivate(sim)
	}
}

// Call this after manually changing NumberOfTicks or TickLength.
func (dot *Dot) RecomputeAuraDuration() {
	if dot.AffectedByCastSpeed {
		dot.tickPeriod = dot.Spell.Unit.ApplyCastSpeedForSpell(dot.TickLength, dot.Spell)
		dot.Aura.Duration = dot.tickPeriod * time.Duration(dot.NumberOfTicks)
	} else {
		dot.tickPeriod = dot.TickLength
		dot.Aura.Duration = dot.tickPeriod * time.Duration(dot.NumberOfTicks)
	}
}

// Takes a new snapshot of this Dot's effects.
//
// In most cases this will be called automatically, and should only be called
// to force a new snapshot to be taken.
//
//	doRollover will apply previously snapshotted crit/%dmg instead of recalculating.
func (dot *Dot) TakeSnapshot(sim *Simulation, doRollover bool) {
	if dot.OnSnapshot != nil {
		dot.OnSnapshot(sim, dot.Unit, dot, doRollover)
	}
}

// Forces an instant tick. Does not reset the tick timer or aura duration,
// the tick is simply an extra tick.
func (dot *Dot) TickOnce(sim *Simulation) {
	dot.lastTickTime = sim.CurrentTime
	dot.OnTick(sim, dot.Unit, dot)

	if dot.isChanneled {
		// Note: even if the clip delay is 0ms, need a WaitUntil so that APL is called after the channel aura fully fades.
		if dot.MaxTicksRemaining() == 0 {
			if dot.Spell.Unit.GCD.IsReady(sim) {
				dot.Spell.Unit.WaitUntil(sim, sim.CurrentTime+dot.Spell.Unit.channelClipDelay(sim))
			}
		} else if dot.Spell.Unit.Rotation.shouldInterruptChannel(sim) {
			dot.Cancel(sim)
			if dot.Spell.Unit.GCD.IsReady(sim) {
				dot.Spell.Unit.WaitUntil(sim, sim.CurrentTime+dot.Spell.Unit.channelClipDelay(sim))
			}
		}
	}
}

// ManualTick forces the dot forward one tick
// Will cancel the dot if it is out of ticks.
func (dot *Dot) ManualTick(sim *Simulation) {
	if dot.lastTickTime != sim.CurrentTime {
		dot.TickCount++
		if dot.NumTicksRemaining(sim) <= 0 {
			dot.Cancel(sim)
		} else {
			dot.TickOnce(sim)
		}
	}
}

func (dot *Dot) basePeriodicOptions() PeriodicActionOptions {
	return PeriodicActionOptions{
		//Priority: ActionPriorityDOT,
		OnAction: func(sim *Simulation) {
			if dot.Unit.isGoneTarget() { // applied by something that was on its way when the target left
				dot.Cancel(sim)
				return
			}
			if dot.lastTickTime != sim.CurrentTime {
				dot.TickCount++
				dot.TickOnce(sim)
			}
		},
		CleanUp: func(sim *Simulation) {
			// In certain cases, the last tick and the dot aura expiration can happen in
			// different orders, so we might need to apply the last tick.
			if dot.tickAction != nil && dot.tickAction.NextActionAt == sim.CurrentTime && !dot.Unit.isGoneTarget() {
				if dot.lastTickTime != sim.CurrentTime {
					dot.TickCount++
					dot.TickOnce(sim)
				}
			}
		},
	}
}

func newDot(config Dot) *Dot {
	dot := &Dot{}
	*dot = config

	dot.tickPeriod = dot.TickLength
	dot.Aura.Duration = dot.TickLength * time.Duration(dot.NumberOfTicks)

	dot.Aura.ApplyOnGain(func(aura *Aura, sim *Simulation) {
		dot.lastTickTime = sim.CurrentTime
		periodicOptions := dot.basePeriodicOptions()
		periodicOptions.Period = dot.tickPeriod
		dot.tickAction = NewPeriodicAction(sim, periodicOptions)
		sim.AddPendingAction(dot.tickAction)
		if dot.isChanneled {
			dot.Spell.Unit.ChanneledDot = dot
		}
	})
	dot.Aura.ApplyOnExpire(func(aura *Aura, sim *Simulation) {
		if dot.tickAction != nil {
			dot.tickAction.Cancel(sim)
			dot.tickAction = nil
		}
		if dot.isChanneled {
			dot.Spell.Unit.ChanneledDot = nil
			dot.Spell.Unit.Rotation.interruptChannelIf = nil
			dot.Spell.Unit.Rotation.allowChannelRecastOnInterrupt = false
		}
	})

	return dot
}

type DotArray []*Dot

func (dots DotArray) Get(target *Unit) *Dot {
	return dots[target.UnitIndex]
}

func (spell *Spell) createDots(config DotConfig, isHot bool) {
	if config.NumberOfTicks == 0 && config.TickLength == 0 {
		return
	}

	if config.Spell == nil {
		config.Spell = spell
	}
	dot := Dot{
		Spell: config.Spell,

		NumberOfTicks:       config.NumberOfTicks,
		TickLength:          config.TickLength,
		AffectedByCastSpeed: config.AffectedByCastSpeed,

		OnSnapshot: config.OnSnapshot,
		OnTick:     config.OnTick,

		isChanneled:  config.Spell.Flags.Matches(SpellFlagChanneled),
		isAOE:        config.IsAOE || config.SelfOnly,
		startsAtCast: config.StartsAtCast,
	}

	auraConfig := config.Aura
	if auraConfig.ActionID.IsEmptyAction() {
		auraConfig.ActionID = dot.Spell.ActionID
	}

	caster := dot.Spell.Unit
	if config.IsAOE || config.SelfOnly {
		dot.Aura = caster.GetOrRegisterAura(auraConfig)
		spell.aoeDot = newDot(dot)
	} else {
		auraConfig.Label += "-" + strconv.Itoa(int(caster.UnitIndex))
		if spell.dots == nil {
			spell.dots = make([]*Dot, len(caster.Env.AllUnits))
		}
		for _, target := range caster.Env.AllUnits {
			if isHot != caster.IsOpponent(target) {
				dot.Aura = target.GetOrRegisterAura(auraConfig)
				spell.dots[target.UnitIndex] = newDot(dot)
				if config.IsBleed {
					dot.Aura.ApplyOnGain(func(aura *Aura, sim *Simulation) {
						aura.Unit.activeBleeds++
					})
					dot.Aura.ApplyOnExpire(func(aura *Aura, sim *Simulation) {
						aura.Unit.activeBleeds--
					})
				}
			}
		}
	}
}

// IsBleeding returns true if any bleed effect, from any caster, is active on this unit.
func (unit *Unit) IsBleeding() bool {
	return unit.activeBleeds > 0
}
