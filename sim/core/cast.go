package core

import (
	"fmt"
	"math"
	"time"
)

// A cast corresponds to any action which causes the in-game castbar to be
// shown, and activates the GCD. Note that a cast can also be instant, i.e.
// the effects are applied immediately even though the GCD is still activated.

// Callback for when a cast is finished, i.e. when the in-game castbar reaches full.
type OnCastComplete func(aura *Aura, sim *Simulation, spell *Spell)

type Hardcast struct {
	Expires    time.Duration
	ActionID   ActionID
	Spell      *Spell // nil for casts that aren't a spell's
	OnComplete func(*Simulation, *Unit)
	Target     *Unit
	CanMove    bool // The unit may start moving without interrupting this cast.
}

// canCastWhileMoving reports whether a cast with the given cast time may be started
// while the unit is moving. Instants always can; hardcasts and channels need
// SpellFlagCanCastWhileMoving.
func (spell *Spell) canCastWhileMoving(castTime time.Duration) bool {
	if spell.Flags.Matches(SpellFlagCanCastWhileMoving) {
		return true
	}
	return castTime == 0 && !spell.Flags.Matches(SpellFlagChanneled)
}

// Input for constructing the CastSpell function for a spell.
type CastConfig struct {
	// Default cast values with all static effects applied.
	DefaultCast Cast

	// Dynamic modifications for each cast.
	ModifyCast func(*Simulation, *Spell, *Cast)

	// Ignores haste when calculating the GCD and cast time for this cast.
	// Automatically set if GCD and cast times are all 0, e.g. for empty casts.
	IgnoreHaste bool

	CD       Cooldown
	SharedCD Cooldown

	CastTime func(spell *Spell) time.Duration
}

type Cast struct {
	// Amount of resource that will be consumed by this cast.
	Cost float64

	// The length of time the GCD will be on CD as a result of this cast.
	GCD time.Duration

	// The amount of time between the call to spell.Cast() and when the spell
	// effects are invoked.
	CastTime time.Duration
}

func (cast *Cast) EffectiveTime() time.Duration {
	gcd := cast.GCD
	if cast.GCD != 0 {
		// TODO: isn't this wrong for spells like shadowfury, that have a reduced GCD?
		gcd = max(GCDMin, gcd)
	}
	return max(gcd, cast.CastTime)
}

// queueOverhang returns how far a cast's cast time extends past its GCD. On
// Warmane this "overhang" is the window the *next* cast can queue into to start
// its GCD early (see SpellQueueWindow). Instants and casts at/under the GCD have
// no overhang, so they pass nothing forward.
func queueOverhang(castTime, gcd time.Duration) time.Duration {
	if gcd == 0 {
		return 0
	}
	return max(0, castTime-max(GCDMin, gcd))
}

// effectiveTimeWithQueue returns the effective time a cast occupies (i.e. when
// the next action may begin), applying the Warmane spell-queue shave from the
// previous cast's overhang, capped by the queue window. prevOverhang should be
// 0 when the shave does not apply (non-player unit, or a gap since the
// previous cast). The result is never reduced below the cast's own cast time.
func effectiveTimeWithQueue(gcd, castTime, prevOverhang, window time.Duration) time.Duration {
	if gcd != 0 {
		gcd = max(GCDMin, gcd)
		gcd = max(gcd-min(window, prevOverhang), castTime)
	}
	return max(gcd, castTime)
}

// SimOptionsQueueLike is the part of proto.SimOptions the spell queue window reads.
type SimOptionsQueueLike interface {
	GetDisableSpellQueueWindow() bool
	GetSpellQueueWindowMs() int32
}

// spellQueueWindowFromOptions maps the options to the sim's queue window: 0 when disabled, else the window in ms
// (0 = DefaultSpellQueueWindow, negative = an explicit 0).
func spellQueueWindowFromOptions(options SimOptionsQueueLike) time.Duration {
	if options.GetDisableSpellQueueWindow() {
		return 0
	}
	return batchMs(options.GetSpellQueueWindowMs(), DefaultSpellQueueWindow)
}

// SpellQueueWindow returns how far a queued GCD spell may start its GCD before the previous hard cast ends in this
// sim (0 = no spell queue shave).
func (sim *Simulation) SpellQueueWindow() time.Duration {
	return sim.spellQueueWindow
}

type CastFunc func(*Simulation, *Unit)
type CastSuccessFunc func(*Simulation, *Unit) bool

func (spell *Spell) castFailureHelper(sim *Simulation, message string, vals ...any) bool {
	if sim.CurrentTime < 0 && spell.Unit.Rotation != nil {
		spell.Unit.Rotation.ValidationWarning(fmt.Sprintf(spell.ActionID.String()+" failed to cast: "+message, vals...))
	} else {
		if sim.Log != nil && !spell.Flags.Matches(SpellFlagNoLogs) {
			spell.Unit.Log(sim, fmt.Sprintf(spell.ActionID.String()+" failed to cast: "+message, vals...))
		}
	}
	return false
}

func (spell *Spell) makeCastFunc(config CastConfig) CastSuccessFunc {
	return func(sim *Simulation, target *Unit) bool {
		spell.CurCast = spell.DefaultCast

		if config.ModifyCast != nil {
			config.ModifyCast(sim, spell, &spell.CurCast)
			if spell.CurCast.Cost != spell.DefaultCast.Cost {
				// Costs need to be modified using the unit and spell multipliers, so that
				// their affects are also visible in the spell.CanCast() function, which
				// does not invoke ModifyCast.
				panic("May not modify cost in ModifyCast!")
			}
		}

		if spell.ExtraCastCondition != nil {
			if !spell.ExtraCastCondition(sim, target) {
				return spell.castFailureHelper(sim, "extra spell condition")
			}
		}

		if spell.Cost != nil {
			if !spell.Cost.MeetsRequirement(sim, spell) {
				return spell.castFailureHelper(sim, spell.Cost.CostFailureReason(sim, spell))
			}
		}

		if !config.IgnoreHaste {
			spell.CurCast.GCD = spell.Unit.ApplyCastSpeed(spell.CurCast.GCD)
			spell.CurCast.CastTime = spell.Unit.ApplyCastSpeedForSpell(spell.CurCast.CastTime, spell)
		}

		// Checked before any CD / GCD is committed, so a refused cast costs nothing.
		if spell.Unit.Moving && !spell.canCastWhileMoving(spell.CurCast.CastTime) {
			return spell.castFailureHelper(sim, "casting/channeling while moving not allowed!")
		}

		if config.CD.Timer != nil {
			// By panicking if spell is on CD, we force each sim to properly check for their own CDs.
			if !spell.CD.IsReady(sim) {
				return spell.castFailureHelper(sim, "still on cooldown for %s, curTime = %s", spell.CD.TimeToReady(sim), sim.CurrentTime)
			}
			spell.CD.Set(sim.CurrentTime + spell.CurCast.CastTime + spell.CD.Duration)
		}

		if config.SharedCD.Timer != nil {
			// By panicking if spell is on CD, we force each sim to properly check for their own CDs.
			if !spell.SharedCD.IsReady(sim) {
				return spell.castFailureHelper(sim, "still on shared cooldown for %s, curTime = %s", spell.SharedCD.TimeToReady(sim), sim.CurrentTime)
			}
			spell.SharedCD.Set(sim.CurrentTime + spell.CurCast.CastTime + spell.SharedCD.Duration)
		}

		// By panicking if spell is on CD, we force each sim to properly check for their own CDs.
		if spell.CurCast.GCD != 0 && !spell.Unit.GCD.IsReady(sim) {
			return spell.castFailureHelper(sim, "GCD on cooldown for %s, curTime = %s", spell.Unit.GCD.TimeToReady(sim), sim.CurrentTime)
		}

		if hc := spell.Unit.Hardcast; hc.Expires > sim.CurrentTime {
			return spell.castFailureHelper(sim, "casting/channeling %v for %s, curTime = %s", hc.ActionID, hc.Expires-sim.CurrentTime, sim.CurrentTime)
		}

		// Compute this cast's effective time (when the next action can begin).
		// On Warmane, the previous cast's overhang lets this spell's GCD start
		// early (see SpellQueueWindow). The shave applies only to player casts
		// that follow the previous GCD cast back-to-back (no idle gap).
		var prevOverhang time.Duration
		if spell.Unit.Type == PlayerUnit && sim.CurrentTime == spell.Unit.prevCastEndTime {
			prevOverhang = spell.Unit.prevCastOverhang
		}
		effectiveTime := effectiveTimeWithQueue(spell.CurCast.GCD, spell.CurCast.CastTime, prevOverhang, sim.spellQueueWindow)

		// Record state for the next cast's spell-queue shave. Overhang uses the
		// nominal (unshaved) GCD so the effect never compounds across 3+ spells.
		if spell.CurCast.GCD != 0 && spell.Unit.Type == PlayerUnit {
			spell.Unit.prevCastEndTime = sim.CurrentTime + effectiveTime
			spell.Unit.prevCastOverhang = queueOverhang(spell.CurCast.CastTime, spell.CurCast.GCD)
		}

		if effectiveTime != 0 {
			spell.SpellMetrics[target.UnitIndex].TotalCastTime += effectiveTime
			spell.Unit.SetGCDTimer(sim, sim.CurrentTime+effectiveTime)
		}

		// Hardcasts
		if spell.CurCast.CastTime > 0 {
			if sim.Log != nil && !spell.Flags.Matches(SpellFlagNoLogs) {
				spell.Unit.Log(sim, "Casting %s (Cost = %0.03f, Cast Time = %s, Effective Time = %s)",
					spell.ActionID, max(0, spell.CurCast.Cost), spell.CurCast.CastTime, effectiveTime)
			}

			spell.Unit.Hardcast = Hardcast{
				Expires:  sim.CurrentTime + spell.CurCast.CastTime,
				ActionID: spell.ActionID,
				Spell:    spell,
				OnComplete: func(sim *Simulation, target *Unit) {
					if sim.Log != nil && !spell.Flags.Matches(SpellFlagNoLogs) {
						spell.Unit.Log(sim, "Completed cast %s", spell.ActionID)
					}

					if spell.Cost != nil {
						spell.recalcManaCostAtCompletion()
						spell.Cost.SpendCost(sim, spell)
					}

					spell.applyEffects(sim, target)

					if !spell.Flags.Matches(SpellFlagNoOnCastComplete) {
						spell.Unit.OnCastComplete(sim, spell)
					}

					spell.Unit.AutoAttacks.onHardcastComplete(sim, spell)
				},
				Target:  target,
				CanMove: spell.Flags.Matches(SpellFlagCanCastWhileMoving),
			}

			if spell.Unit.Hardcast.Expires != spell.Unit.NextGCDAt() {
				spell.Unit.newHardcastAction(sim)
			}

			return true
		}

		if sim.Log != nil && !spell.Flags.Matches(SpellFlagNoLogs) {
			spell.Unit.Log(sim, "Casting %s (Cost = %0.03f, Cast Time = %s, Effective Time = %s)",
				spell.ActionID, max(0, spell.CurCast.Cost), spell.CurCast.CastTime, effectiveTime)
			spell.Unit.Log(sim, "Completed cast %s", spell.ActionID)
		}

		if spell.Cost != nil {
			spell.Cost.SpendCost(sim, spell)
		}

		spell.applyEffects(sim, target)

		if !spell.Flags.Matches(SpellFlagNoOnCastComplete) {
			spell.Unit.OnCastComplete(sim, spell)
		}

		return true
	}
}

func (spell *Spell) makeCastFuncSimple() CastSuccessFunc {
	return func(sim *Simulation, target *Unit) bool {
		if spell.ExtraCastCondition != nil {
			if !spell.ExtraCastCondition(sim, target) {
				return spell.castFailureHelper(sim, "extra spell condition")
			}
		}

		if spell.CD.Timer != nil {
			// By panicking if spell is on CD, we force each sim to properly check for their own CDs.
			if !spell.CD.IsReady(sim) {
				return spell.castFailureHelper(sim, "still on cooldown for %s, curTime = %s", spell.CD.TimeToReady(sim), sim.CurrentTime)
			}

			spell.CD.Set(sim.CurrentTime + spell.CD.Duration)
		}

		if spell.SharedCD.Timer != nil {
			// By panicking if spell is on CD, we force each sim to properly check for their own CDs.
			if !spell.SharedCD.IsReady(sim) {
				return spell.castFailureHelper(sim, "still on shared cooldown for %s, curTime = %s", spell.SharedCD.TimeToReady(sim), sim.CurrentTime)
			}

			spell.SharedCD.Set(sim.CurrentTime + spell.SharedCD.Duration)
		}

		if sim.Log != nil && !spell.Flags.Matches(SpellFlagNoLogs) {
			spell.Unit.Log(sim, "Casting %s (Cost = %0.03f, Cast Time = %s, Effective Time = %s)",
				spell.ActionID, 0.0, "0s", "0s")
			spell.Unit.Log(sim, "Completed cast %s", spell.ActionID)
		}

		spell.applyEffects(sim, target)

		if !spell.Flags.Matches(SpellFlagNoOnCastComplete) {
			spell.Unit.OnCastComplete(sim, spell)
		}

		return true
	}
}

func (spell *Spell) makeCastFuncAutosOrProcs() CastSuccessFunc {
	return func(sim *Simulation, target *Unit) bool {
		if sim.Log != nil && !spell.Flags.Matches(SpellFlagNoLogs) {
			spell.Unit.Log(sim, "Casting %s (Cost = %0.03f, Cast Time = %s, Effective Time = %s)",
				spell.ActionID, 0.0, "0s", "0s")
			spell.Unit.Log(sim, "Completed cast %s", spell.ActionID)
		}

		spell.applyEffects(sim, target)

		if !spell.Flags.Matches(SpellFlagNoOnCastComplete) {
			spell.Unit.OnCastComplete(sim, spell)
		}

		return true
	}
}

// recalcManaCostAtCompletion re-evaluates a hardcast's mana cost when the cast completes. Warmane decides it
// then, not at cast start like stock TrinityCore: a cost reduction gained mid-cast (Clearcasting procced by the
// previous spell's hit landing) makes the cast in progress cheaper and is used up by it (tested in game: a
// Fireball under way when Clearcasting procced cost 0 mana and consumed it). If the cost went up and the mana
// is no longer there, the cost from the cast start stands.
func (spell *Spell) recalcManaCostAtCompletion() {
	if _, isMana := spell.Cost.(*ManaCost); !isMana {
		return
	}
	if cost := spell.ApplyCostModifiers(spell.DefaultCast.Cost); cost <= spell.CurCast.Cost || cost <= spell.Unit.CurrentMana() {
		spell.CurCast.Cost = cost
	}
}

func (spell *Spell) ApplyCostModifiers(cost float64) float64 {
	cost -= spell.Unit.PseudoStats.CostReduction
	cost = max(0, cost*spell.Unit.PseudoStats.CostMultiplier)
	cost = max(0, cost*spell.CostMultiplier)
	if spell.RoundDownCost {
		cost = math.Floor(cost + 1e-9)
	}
	return cost
}
