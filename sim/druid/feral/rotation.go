package feral

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/druid"
)

// OnGCDReady runs the AoE rotation, which schedules its own decisions. The single target
// rotation runs on the APL's evaluations instead (singleTargetStep).
func (cat *FeralDruid) OnGCDReady(sim *core.Simulation) {
	if !cat.usingHardcodedAPL || cat.Rotation.RotationType == proto.FeralDruid_Rotation_SingleTarget {
		return
	}

	if !cat.GCD.IsReady(sim) {
		return
	}

	// An APL Wait holds the whole rotation. Our own pending decision would otherwise still
	// fire and cast during it; the APL runs us again when the Wait ends.
	if cat.Unit.Rotation.IsWaiting() {
		return
	}

	cat.missChance = cat.MissChance()
	cat.bleedAura = cat.CurrentTarget.GetExclusiveEffectCategory(core.BleedEffectCategory).GetActiveAura()

	if cat.preRotationCleanup(sim) {
		valid := false
		nextAction := time.Duration(0)
		if cat.Rotation.RotationType == proto.FeralDruid_Rotation_SingleTarget {
			valid, nextAction = cat.doRotation(sim)
		} else {
			valid, nextAction = cat.doAoeRotation(sim)
		}
		if valid {
			cat.postRotation(sim, nextAction)
		}
	}

	// Replace gcd event with our own if we casted a spell
	if !cat.GCD.IsReady(sim) {
		nextGcd := cat.NextGCDAt()
		cat.CancelGCDTimer(sim)

		cat.NextRotationAction(sim, nextGcd)
	}
}

func (cat *FeralDruid) NextRotationAction(sim *core.Simulation, kickAt time.Duration) {
	if cat.rotationAction != nil {
		cat.rotationAction.Cancel(sim)
	}

	cat.rotationAction = &core.PendingAction{
		Priority:     core.ActionPriorityGCD,
		OnAction:     cat.OnGCDReady,
		NextActionAt: kickAt,
	}

	sim.AddPendingAction(cat.rotationAction)
}

/*
func (cat *FeralDruid) checkReplaceMaul(sim *core.Simulation, mhSwingSpell *core.Spell) *core.Spell {
	curRage := cat.CurrentRage()
	mangleOnCD := !cat.MangleBear.IsReady(sim)
	//if cat.CurrentRage() >= 20 && cat.MaulQueueSpell.CanCast(sim, cat.CurrentTarget) {
	//	cat.MaulQueueSpell.Cast(sim, cat.CurrentTarget)
	//}
	if (curRage >= 20 || (curRage >= 15 && mangleOnCD)) && cat.MaulQueueSpell.CanCast(sim, cat.CurrentTarget) {
		cat.MaulQueueSpell.Cast(sim, cat.CurrentTarget)
	}

	return cat.TryMaul(sim, mhSwingSpell)
} */

// Ported from https://github.com/NerdEgghead/WOTLK_cat_sim
func (cat *FeralDruid) checkReplaceMaul(sim *core.Simulation, mhSwingSpell *core.Spell) *core.Spell {
	if testHookMaulSwing != nil {
		testHookMaulSwing(cat, sim)
	}

	// Custom APLs decide Maul themselves via the Maul (Queue) action.
	if !cat.usingHardcodedAPL || !cat.MaulQueueSpell.CanCast(sim, cat.CurrentTarget) {
		return cat.TryMaul(sim, mhSwingSpell)
	}

	if cat.wantMaul(sim) {
		cat.MaulQueueSpell.Cast(sim, cat.CurrentTarget)
	}

	return cat.TryMaul(sim, mhSwingSpell)
}

// wantMaul reports whether the Optimal Rotation Mauls on the bear swing going out now.
// It doesn't check whether Maul can be queued.
func (cat *FeralDruid) wantMaul(sim *core.Simulation) bool {
	// If we will have enough time and Energy leeway to stay in
	// Dire Bear Form once the GCD expires, then only Maul if we
	// will be left with enough Rage to cast Mangle or Lacerate
	// on that global.
	curRage := cat.CurrentRage()

	isLacerateWeaving := cat.Rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate

	// When Lacerateweaving, don't spend a Clearcasting proc on Maul: save it for
	// a Shred (or a Lacerate) instead. Later versions of NerdEgghead's sim block
	// Maul during Omen procs too. Sims ~+0.05% for Lacerateweave, but it's a
	// loss for Mangleweave, so it's limited to Lacerateweave.
	if isLacerateWeaving && cat.clearcastingNoticed(sim) {
		return false
	}

	maulRageThresh := 10.0
	gcdTimeToRdy := cat.GCD.TimeToReady(sim)

	// Energy regenerated until we act (exact: dividing the Durations would truncate to whole ticks).
	energyLeeway := cat.bearShiftCap() - 15.0 - float64(gcdTimeToRdy+cat.latency)/float64(core.EnergyTickDuration)
	shiftNext := cat.CurrentEnergy() > energyLeeway

	ripDot := cat.Rip.CurDot()
	ripRefreshPending := ripDot != nil && ripDot.IsActive() && (ripDot.RemainingDuration(sim) < sim.GetRemainingDuration()-time.Second*10)
	if ripRefreshPending {
		shiftNext = shiftNext || (ripDot.RemainingDuration(sim) < (gcdTimeToRdy + time.Second*3))
	}

	// A Lacerate cast a moment ago is still on its way to the hostile batch step: count it as
	// landed (active, with the duration it will have) so we don't keep holding Rage for it.
	lacerateDot := cat.Lacerate.CurDot()
	lacActive := lacerateDot.IsActiveOrPending()
	lacRemain := lacerateDot.RemainingDurationOrPending(sim)
	lacerateNext := false
	mangleNext := false

	if isLacerateWeaving {
		// Time since we shifted into Dire Bear Form.
		sinceShift := sim.CurrentTime - cat.BearFormAura.StartedAt()
		lacerateLeeway := cat.Rotation.LacerateTime + gcdTimeToRdy
		lacerateNext = !lacActive || (lacerateDot.GetStacks() < 5) || (lacRemain <= lacerateLeeway)
		mangleNext = cat.MangleBear.IsReady(sim) && !lacerateNext && (!cat.bleedAura.IsActive() || (cat.bleedAura.RemainingDuration(sim) < gcdTimeToRdy+time.Second*3) || (sinceShift < time.Duration(1500*time.Millisecond)))
	} else {
		mangleNext = cat.MangleBear.TimeToReady(sim) < gcdTimeToRdy
		lacerateNext = lacActive && (lacerateDot.GetStacks() < 5 || lacRemain < gcdTimeToRdy+(time.Second*4))
	}

	// The rotation refreshes Lacerate *before* shifting when it's about to
	// fall off (emergencyLacerate beats shiftNow in doRotation), so we must
	// reserve Rage for it even when shiftNext says we'd otherwise leave Bear.
	// Otherwise a Maul here can drain the Rage needed to save the stack.
	lacerateUrgent := isLacerateWeaving && lacActive &&
		(lacRemain < gcdTimeToRdy+3*time.Second+2*cat.latency) &&
		(lacRemain < sim.GetRemainingDuration())

	if lacerateUrgent {
		maulRageThresh = 10.0 + cat.Lacerate.DefaultCast.Cost
	} else if shiftNext {
		maulRageThresh = 10.0
	} else if mangleNext {
		maulRageThresh += cat.MangleBear.DefaultCast.Cost
	} else if lacerateNext {
		maulRageThresh += cat.Lacerate.DefaultCast.Cost
	}

	return curRage >= maulRageThresh
}

// bearShiftCap is the highest Energy we let a bearweave run to before shifting
// back into Cat Form, so the Cat Form GCD doesn't overflow the Energy cap.
func (cat *FeralDruid) bearShiftCap() float64 {
	furorCap := min(20.0*float64(cat.Talents.Furor), 85.0)
	// When Lacerateweaving with idolweave, leave Bear 5 Energy earlier: the idol
	// swap adds to the Cat Form GCD and the shift is often delayed for one more
	// bear swing, both of which push Energy toward the cap. Sims +0.12% for
	// Lacerateweave; it's a loss for Mangleweave and without idolweave.
	if cat.Rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate && cat.autoIdolWeave() {
		furorCap -= 5
	}
	return furorCap
}

func (cat *FeralDruid) shiftBearCat(sim *core.Simulation, powershift bool) bool {
	cat.waitingForTick = false

	// If we have just now decided to shift, then we do not execute the
	// shift immediately, but instead trigger an input delay for realism.
	if !cat.readyToShift {
		cat.readyToShift = true
		return false
	}
	cat.readyToShift = false

	toCat := !cat.InForm(druid.Cat)
	if powershift {
		toCat = !toCat
	}

	cat.lastShift = sim.CurrentTime
	if toCat {
		return cat.CatForm.Cast(sim, nil)
	} else {
		cat.BearForm.Cast(sim, nil)
		// Bundle Enrage if available
		if cat.Enrage.IsReady(sim) {
			cat.Enrage.Cast(sim, nil)
		}
		return true
	}
}

func (cat *FeralDruid) flowerCast(sim *core.Simulation) {
	cat.readyToGift = false
	cat.LeaveFormWithThreat(sim)

	if !cat.GiftOfTheWild.Cast(sim, &cat.Unit) {
		panic("gotw cast failed")
	}
	// With /stopattack: no caster melee swings, and the held cat swing goes
	// out on returning to Cat Form.
	// Without it: the pending cat swing lands in caster form (weapon + caster
	// stats, keeping the cat timer). Shifts keep the swing timer, so returning
	// to Cat Form carries the weapon's timer unless idolweaving resets it.
	if cat.FlowerWeaveStopAttack {
		cat.AutoAttacks.CancelAutoSwing(sim)
	}
}

// Delay a Warmane idol swap adds on top of the shift GCD it rides.
const idolWeaveSwapDelay = 200 * time.Millisecond

// autoIdolWeave reports whether the rotation idolweaves by itself. An APL with a Ranged Slot
// Swap action swaps idols manually, which turns the automatic idolweave off.
func (cat *FeralDruid) autoIdolWeave() bool {
	return cat.Rotation.IdolWeave && (!cat.RelicSwap.IsAPLControlled() || cat.decideAsIdolWeaving)
}

// idolWeave swaps idols alongside the shift back into Cat Form, resetting the
// swing timer. Like a mid-GCD relic swap, it costs the swap delay on the GCD.
//
// With a weave idol configured (the Relic Swap set, set by the Idolweave Idol
// picker or the Relic Swap widget), the idols are really exchanged: each weave
// toggles between the gear idol and the weave idol, so the outgoing idol's effect
// listener is removed and the incoming one applied. Proc buffs already running
// keep running, e.g. an Idol of Mutilation Agility proc stays up after swapping
// to Idol of the Ravenous Beast for its Shred bonus. Without a weave idol it
// models swapping between two copies of the same idol: a swing reset only.
func (cat *FeralDruid) idolWeave(sim *core.Simulation) {
	if !cat.autoIdolWeave() {
		return
	}

	// Without a weave idol, swap with a copy of the equipped idol (a swing reset only).
	if !cat.RelicSwap.IsEnabled() && !cat.RelicSwap.EnableCopySwap(&cat.Character) {
		// No idol equipped: just reset the swing.
		cat.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime, false)
		if !cat.GCD.IsReady(sim) {
			cat.SetGCDTimer(sim, cat.NextGCDAt()+cat.RelicSwapMidGCDDelay())
		}
		return
	}

	if sim.Log != nil {
		cat.Log(sim, "Idol weave: swapped to %s (lands on the next batch step)", cat.RelicSwap.GetUnequippedRelic().Name)
	}
	// The same swap as an APL Ranged Slot Swap: it rides the shift's GCD (adding 200ms, or the
	// Swap Reaction Time if higher), and the idol changes, resetting the swing timer, on the
	// next hostile batch step, like an /equipset on Warmane.
	cat.RelicSwap.SwapRelicAfterBatch(sim)
}

// clearcastingNoticed reports whether Clearcasting is up and has been for the reaction time:
// the rotation doesn't react to a proc before then.
func (cat *FeralDruid) clearcastingNoticed(sim *core.Simulation) bool {
	return cat.ClearcastingAura.IsActive() && cat.ClearcastingAura.TimeActive(sim) >= cat.ReactionTime
}

// lookAfterClearcastingProc has the rotation look again once a Clearcasting proc has been up
// for the reaction time, like an APL using Aura Active With Reaction Time does.
func (cat *FeralDruid) lookAfterClearcastingProc() {
	cat.ClearcastingAura.ApplyOnGain(func(aura *core.Aura, sim *core.Simulation) {
		if !cat.usingHardcodedAPL || sim.CurrentTime < 0 {
			return
		}
		core.StartDelayedAction(sim, core.DelayedActionOptions{
			DoAt:     sim.CurrentTime + cat.ReactionTime,
			Priority: core.ActionPriorityGCD,
			OnAction: func(sim *core.Simulation) {
				if aura.IsActive() && !sim.Options.Interactive {
					cat.Unit.Rotation.DoNextAction(sim)
				}
			},
		})
	})
}

func (cat *FeralDruid) canBite(sim *core.Simulation) bool {
	return cat.Rip.CurDot().RemainingDuration(sim) >= cat.Rotation.BiteTime &&
		cat.SavageRoarAura.RemainingDuration(sim) >= cat.Rotation.BiteTime
}

func (cat *FeralDruid) berserkExpectedAt(sim *core.Simulation, futureTime time.Duration) bool {
	if cat.BerserkAura.IsActive() {
		return futureTime < cat.BerserkAura.ExpiresAt() || futureTime > cat.Berserk.ReadyAt()
	}
	if cat.Berserk.IsReady(sim) {
		return futureTime > sim.CurrentTime+cat.Berserk.CD.Duration
	}
	if cat.TigersFuryAura.IsActive() && cat.Talents.Berserk {
		return futureTime > cat.TigersFuryAura.ExpiresAt()
	}
	return false
}

func (cat *FeralDruid) calcBuilderDpe(sim *core.Simulation) (float64, float64) {
	// Calculate current damage-per-Energy of Rake vs. Shred. Used to
	// determine whether Rake is worth casting when player stats change upon a
	// dynamic proc occurring
	shredDpc := cat.Shred.ExpectedCastDamage(sim, cat.CurrentTarget)
	rakeDpc := cat.Rake.ExpectedCastDamage(sim, cat.CurrentTarget)
	return rakeDpc / cat.Rake.DefaultCast.Cost, shredDpc / cat.Shred.DefaultCast.Cost
}

func (cat *FeralDruid) clipRoar(sim *core.Simulation) bool {
	ripDot := cat.Rip.CurDot()
	ripdotRemaining := ripDot.RemainingDuration(sim)
	if !ripDot.IsActive() || (sim.GetRemainingDuration()-ripdotRemaining < 10*time.Second) {
		return false
	}

	// Project Rip end time assuming full Glyph of Shred extensions
	maxRipDur := time.Duration(cat.maxRipTicks) * ripDot.TickLength
	ripDur := ripDot.Aura.StartedAt() + maxRipDur - sim.CurrentTime
	roarDur := cat.SavageRoarAura.RemainingDuration(sim)

	if roarDur > (ripDur + cat.Rotation.RipLeeway) {
		return false
	}

	if roarDur > sim.GetRemainingDuration() {
		return false
	}

	// Calculate when roar would end if casted now
	newRoarDur := cat.SavageRoarDurationTable[cat.ComboPoints()]

	// Clip as soon as we have enough CPs for the new roar to expire well
	// after the current rip
	return newRoarDur >= (ripDur + cat.Rotation.MinRoarOffset)
}

func (cat *FeralDruid) tfExpectedBefore(sim *core.Simulation, futureTime time.Duration) bool {
	if !cat.TigersFury.IsReady(sim) {
		return cat.TigersFury.ReadyAt() < futureTime
	}
	if cat.BerserkAura.IsActive() {
		return cat.BerserkAura.ExpiresAt() < futureTime
	}
	return true
}

func (cat *FeralDruid) doTigersFury(sim *core.Simulation) {
	if !cat.wantTigersFury(sim) {
		return
	}

	leewayTime := max(cat.GCD.TimeToReady(sim), cat.latency)
	cat.TigersFury.Cast(sim, nil)
	if cat.Rotation.RotationType != proto.FeralDruid_Rotation_SingleTarget {
		// Kick gcd loop, also need to account for any gcd 'left'
		// otherwise it breaks gcd logic
		cat.NextRotationAction(sim, sim.CurrentTime+leewayTime)
	}
}

// singleTargetStep makes one decision of the single target rotation and carries it out. It
// runs whenever the APL evaluates (GCD end, Energy ticks, swings, procs, the idle poll),
// like an APL would, so it has no scheduling of its own.
func (cat *FeralDruid) singleTargetStep(sim *core.Simulation) {
	if !cat.GCD.IsReady(sim) || cat.Unit.Rotation.IsWaiting() {
		return
	}
	cat.missChance = cat.MissChance()
	cat.bleedAura = cat.CurrentTarget.GetExclusiveEffectCategory(core.BleedEffectCategory).GetActiveAura()
	if cat.BerserkAura.IsActive() {
		cat.berserkUsed = true
	}
	cat.doRotation(sim)
}

// wantTigersFury reports whether the Optimal Rotation casts Tiger's Fury now.
func (cat *FeralDruid) wantTigersFury(sim *core.Simulation) bool {
	// Handle tigers fury
	if !cat.TigersFury.IsReady(sim) {
		return false
	}

	// Don't Tiger's Fury once the rotation has decided to leave Cat Form: the
	// Energy would be carried into the weave and the buff dropped on the shift.
	// Ported from NerdEgghead's sim (fbeb5f8), which the original port missed.
	if cat.readyToShift || cat.readyToGift || !cat.InForm(druid.Cat) {
		return false
	}

	gcdTimeToRdy := cat.GCD.TimeToReady(sim)
	leewayTime := max(gcdTimeToRdy, cat.latency)
	tfEnergyThresh := 40.0 - 10.0*(leewayTime+core.Ternary(cat.clearcastingNoticed(sim), 1*time.Second, 0)).Seconds()
	tfNow := (cat.CurrentEnergy() < tfEnergyThresh) && !cat.BerserkAura.IsActive()

	// If Lacerateweaving, then delay Tiger's Fury if Lacerate is due to
	// expire within 3 GCDs (two cat specials + shapeshift), since we
	// won't be able to spend down our Energy fast enough to avoid
	// Energy capping otherwise.
	lacerateDot := cat.Lacerate.CurDot()
	if cat.Rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate {
		nextPossibleLac := sim.CurrentTime + leewayTime + cat.latency + time.Duration(3.5*float64(time.Second))
		tfNow = tfNow && (!lacerateDot.IsActive() || (lacerateDot.ExpiresAt() > nextPossibleLac) || (lacerateDot.RemainingDuration(sim) > sim.GetRemainingDuration()))
	}

	return tfNow
}

func (cat *FeralDruid) preRotationCleanup(sim *core.Simulation) bool {
	if cat.BerserkAura.IsActive() {
		cat.berserkUsed = true
	}

	// If previously decided to gift, then gift
	if cat.readyToGift {
		cat.flowerCast(sim)
		return false
	}

	// If we previously decided to shift, then execute the shift now once
	// the input delay is over.
	if cat.readyToShift {
		cat.shiftBearCat(sim, false)
		// Reset swing timer with an idol swap when going into cat, after
		// either a bearweave or a flowerweave
		if cat.InForm(druid.Cat) && cat.autoIdolWeave() {
			cat.idolWeave(sim)
		}
		return false
	}

	return true
}

func (cat *FeralDruid) postRotation(sim *core.Simulation, nextAction time.Duration) {
	// Also schedule an action right at Energy cap to make sure we never
	// accidentally over-cap while waiting on other timers.
	timeToCap := time.Duration(((100.0 - cat.CurrentEnergy()) / 10.0) * float64(time.Second))
	nextAction = min(nextAction, sim.CurrentTime+timeToCap)

	// removed FaerieFire from rotation (3.3.5a)
	// REMOVED: Schedule an action when Faerie Fire (Feral) is off cooldown next
	//nextAction = min(nextAction, sim.CurrentTime+cat.FaerieFire.TimeToReady(sim))

	nextAction += cat.latency

	if nextAction < sim.CurrentTime {
		panic("nextaction in the past")
	}
	// Waiting on something that is due right now (e.g. a refresh time): look again a moment later.
	cat.NextRotationAction(sim, max(nextAction, sim.CurrentTime+time.Millisecond))
}

// catActionKind is what the rotation decided to do at one decision point.
type catActionKind uint8

const (
	catWait            catActionKind = iota // nothing to do now: check again at nextAction
	catCast                                 // cast spell now
	catShift                                // shift forms after the input delay
	catPowershift                           // powerbear: shift into the current form again after the input delay
	catGift                                 // flowershift (GotW) after the input delay
	catFlowerCast                           // in caster form: cast GotW again right away
	catShiftAfterSwing                      // wait for the next bear swing (swingAt), then shift
)

// catDecision is one decision of the Optimal Rotation. decideRotation only looks at the
// sim; doRotation carries the decision out. Keeping them apart lets other code ask what
// the rotation would do in the current state without doing it (e.g. to check an APL
// against it).
type catDecision struct {
	kind     catActionKind
	spell    *druid.DruidSpell // catCast
	noTarget bool              // catCast: cast with no target (Berserk, Savage Roar)
	swingAt  time.Duration

	// When to check again (not for catCast), before postRotation adds the
	// Energy cap check and the input delay.
	nextAction time.Duration

	markOOM bool // the weave was skipped because of mana
}

func (cat *FeralDruid) doRotation(sim *core.Simulation) (bool, time.Duration) {
	d := cat.decideRotation(sim)

	if d.markOOM {
		cat.Metrics.MarkOOM(sim)
	}

	switch d.kind {
	case catCast:
		if d.noTarget {
			d.spell.Cast(sim, nil)
		} else {
			d.spell.Cast(sim, cat.CurrentTarget)
		}
		if d.spell == cat.Berserk {
			cat.UpdateMajorCooldowns()
		}
		return false, 0
	case catShift:
		// No input delay: shift right away.
		cat.readyToShift = true
		cat.preRotationCleanup(sim)
		return false, 0
	case catPowershift:
		cat.shiftBearCat(sim, true) // decide ...
		cat.shiftBearCat(sim, true) // ... and shift
		return false, 0
	case catGift:
		cat.readyToGift = true
		cat.preRotationCleanup(sim)
		return false, 0
	case catFlowerCast:
		cat.flowerCast(sim)
		return false, 0
	case catShiftAfterSwing:
		// Nothing to do: the bear swing going out runs the rotation again.
	}

	return true, d.nextAction
}

// decideRotation picks the next action of the single target Optimal Rotation. It does not
// change the sim (apart from the derived cat.ripRefreshPending flag).
func (cat *FeralDruid) decideRotation(sim *core.Simulation) catDecision {
	rotation := &cat.Rotation
	var d catDecision
	cast := func(spell *druid.DruidSpell) catDecision {
		d.kind = catCast
		d.spell = spell
		return d
	}
	castNoTarget := func(spell *druid.DruidSpell) catDecision {
		d.kind = catCast
		d.spell = spell
		d.noTarget = true
		return d
	}

	curEnergy := cat.CurrentEnergy()
	curRage := cat.CurrentRage()
	curCp := cat.ComboPoints()
	isClearcast := cat.clearcastingNoticed(sim)
	simTimeRemain := sim.GetRemainingDuration()
	shiftCost := cat.CatForm.DefaultCast.Cost
	rakeDot := cat.Rake.CurDot()
	ripDot := cat.Rip.CurDot()
	lacerateDot := cat.Lacerate.CurDot()
	isBleedActive := cat.IsRendAndTearActive(cat.CurrentTarget)

	// Prioritize using rake/rip with omen procs if bleed isnt active
	// But less priority then mangle aura
	ripCcCheck := core.Ternary(isBleedActive, !isClearcast, true)
	rakeCcCheck := core.Ternary(isBleedActive, !isClearcast, cat.bleedAura.IsActive())

	endThresh := time.Second * 10

	ripNow := (curCp >= rotation.MinCombosForRip) && !ripDot.IsActive() && (simTimeRemain >= endThresh) && ripCcCheck
	biteAtEnd := (curCp >= rotation.MinCombosForBite) && ((simTimeRemain < endThresh) || (ripDot.IsActive() && (simTimeRemain-ripDot.RemainingDuration(sim) < endThresh)))

	// Clip Mangle if it won't change the total number of Mangles we have to
	// cast before the fight ends.
	mangleRefreshNow := !cat.bleedAura.IsActive() && simTimeRemain > time.Second
	mangleRefreshPending := cat.bleedAura.IsActive() && cat.bleedAura.RemainingDuration(sim) < (simTimeRemain-time.Second)
	clipMangle := false

	if mangleRefreshPending {
		numManglesRemaining := int((time.Second + (simTimeRemain - cat.bleedAura.RemainingDuration(sim) - time.Second)).Minutes())
		earliestMangle := (sim.GetRemainingDuration() + sim.CurrentTime) - time.Duration(numManglesRemaining)*time.Minute
		clipMangle = sim.CurrentTime >= earliestMangle
	}

	mangleNow := !ripNow && cat.MangleCat != nil && (mangleRefreshNow || clipMangle)

	biteBeforeRip := (curCp >= rotation.MinCombosForBite) && ripDot.IsActive() && cat.SavageRoarAura.IsActive() && rotation.UseBite && cat.canBite(sim)
	biteNow := (biteBeforeRip || biteAtEnd) && !isClearcast && curEnergy < 67

	// During Berserk, we additionally add an Energy constraint on Bite
	// usage to maximize the total Energy expenditure we can get.
	if biteNow && cat.BerserkAura.IsActive() {
		biteNow = curEnergy <= rotation.BerserkBiteThresh
	}

	rakeNow := rotation.UseRake && !rakeDot.IsActive() && (simTimeRemain > rakeDot.Duration) && rakeCcCheck

	// Additionally, don't Rake if the current Shred DPE is higher due to
	// trinket procs etc.
	if cat.rakeDpeCheck() && rakeNow {
		rakeDpe, shredDpe := cat.calcBuilderDpe(sim)
		rakeNow = (rakeDpe > shredDpe)
	}

	// Additionally, don't Rake if there is insufficient time to max out
	// our available glyph of shred extensions before rip falls off
	if rakeNow && ripDot.IsActive() {
		maxRipDur := time.Duration(cat.maxRipTicks) * ripDot.TickLength
		remainingExt := cat.maxRipTicks - ripDot.NumberOfTicks
		energyForShreds := curEnergy - cat.CurrentRakeCost() - cat.Rip.DefaultCast.Cost + float64(ripDot.StartedAt()+maxRipDur-sim.CurrentTime)/float64(core.EnergyTickDuration) + core.Ternary(cat.tfExpectedBefore(sim, ripDot.StartedAt()+maxRipDur), 60.0, 0.0)
		maxShredsPossible := min(energyForShreds/cat.Shred.DefaultCast.Cost, (ripDot.ExpiresAt() - (sim.CurrentTime + time.Second)).Seconds())
		rakeNow = remainingExt == 0 || (maxShredsPossible > float64(remainingExt))
	}

	// Disable Energy pooling for Rake in weaving rotations, since these
	// rotations prioritize weave cpm over Rake uptime.
	poolForRake := !(rotation.FlowerWeave || (rotation.BearweaveType != proto.FeralDruid_Rotation_None))

	// Berserk algorithm: time Berserk for just after a Tiger's Fury
	// *unless* we'll lose Berserk uptime by waiting for Tiger's Fury to
	// come off cooldown. The latter exception is necessary for
	// Lacerateweave rotation since TF timings can drift over time.
	tfIn := cat.TigersFury.TimeToReady(sim)
	waitForTf := cat.Talents.Berserk && (tfIn <= cat.BerserkAura.Duration) && (tfIn+time.Second < simTimeRemain-cat.BerserkAura.Duration)
	berserkNow := cat.Berserk.IsReady(sim) && !waitForTf && ripDot.IsActive() && !isClearcast

	// Additionally, for Lacerateweave rotation, postpone the final Berserk
	// of the fight to as late as possible so as to minimize the impact of
	// dropping Lacerate stacks during the Berserk window. Rationale for the
	// 3 second additional leeway given beyond just berserk_dur in the below
	// expression is to be able to fit in a final TF and dump the Energy
	// from it in cases where Berserk and TF CDs are desynced due to drift.
	if berserkNow && rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate && cat.berserkUsed && simTimeRemain < cat.Berserk.CD.Duration {
		berserkNow = simTimeRemain < cat.BerserkAura.Duration+(3*time.Second)
	}

	roarNow := curCp >= 1 && (!cat.SavageRoarAura.IsActive() || cat.clipRoar(sim))

	// Faerie Fire (Feral) is not part of the rotation on 3.3.5a: there is no Glyph of
	// Omen of Clarity, so it can't proc Clearcasting.

	cat.ripRefreshPending = false

	pendingPool := PoolingActions{}
	pendingPool.create(4)

	if ripDot.IsActive() && (ripDot.RemainingDuration(sim) < simTimeRemain-endThresh) && curCp == 5 {
		ripCost := core.Ternary(cat.berserkExpectedAt(sim, ripDot.ExpiresAt()), druid.BerserkCost(cat.Rip.DefaultCast.Cost), cat.Rip.DefaultCast.Cost)
		pendingPool.addAction(ripDot.ExpiresAt(), ripCost)
		cat.ripRefreshPending = true
	}
	if poolForRake && rakeDot.IsActive() && (rakeDot.RemainingDuration(sim) < simTimeRemain-rakeDot.Duration) {
		rakeCost := core.Ternary(cat.berserkExpectedAt(sim, rakeDot.ExpiresAt()), druid.BerserkCost(cat.Rake.DefaultCast.Cost), cat.Rake.DefaultCast.Cost)
		pendingPool.addAction(rakeDot.ExpiresAt(), rakeCost)
	}
	if mangleRefreshPending {
		mangleCost := core.Ternary(cat.berserkExpectedAt(sim, cat.bleedAura.ExpiresAt()), druid.BerserkCost(cat.MangleCat.DefaultCast.Cost), cat.MangleCat.DefaultCast.Cost)
		pendingPool.addAction(cat.bleedAura.ExpiresAt(), mangleCost)
	}
	if cat.SavageRoarAura.IsActive() {
		roarCost := core.Ternary(cat.berserkExpectedAt(sim, cat.SavageRoarAura.ExpiresAt()), druid.BerserkCost(cat.SavageRoar.DefaultCast.Cost), cat.SavageRoar.DefaultCast.Cost)
		pendingPool.addAction(cat.SavageRoarAura.ExpiresAt(), roarCost)
	}

	pendingPool.sort()

	latencySecs := cat.latency.Seconds()
	// Allow for bearweaving if the next pending action is >= 4.5s away
	furorCap := min(20.0*float64(cat.Talents.Furor), 85)
	weaveEnergy := furorCap - 30 - 20*latencySecs

	// With 4/5 or 5/5 Furor, force 2-GCD bearweaves whenever possible
	if cat.Talents.Furor > 3 {
		weaveEnergy -= 15.0

		// Force a 3-GCD weave when stacking Lacerates for the first time
		if rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate && !lacerateDot.IsActive() {
			weaveEnergy -= 15.0
		}
	}

	weaveEnd := time.Duration(float64(sim.CurrentTime) + (4.5+2*latencySecs)*float64(time.Second))
	bearweaveNow := rotation.BearweaveType != proto.FeralDruid_Rotation_None && curEnergy <= weaveEnergy && !isClearcast && (!cat.ripRefreshPending || ripDot.ExpiresAt() >= weaveEnd) && !cat.BerserkAura.IsActive()

	if bearweaveNow && rotation.BearweaveType != proto.FeralDruid_Rotation_Lacerate {
		bearweaveNow = !cat.tfExpectedBefore(sim, weaveEnd)
	}

	// Also add an end of fight condition to make sure we can spend down our
	// Energy post-bearweave before the encounter ends. Time to spend is
	// given by weave_end plus 1 second per Shred (42 Energy) that we have at
	// weave_end.
	if bearweaveNow {
		energyToDump := curEnergy + ((weaveEnd - sim.CurrentTime).Seconds() * 10)
		bearweaveNow = weaveEnd+time.Duration(math.Floor(energyToDump/cat.Shred.DefaultCast.Cost)*float64(time.Second)) < sim.CurrentTime+simTimeRemain
	}

	// If we're maintaining Lacerate, then allow for emergency bearweaves
	// if Lacerate is about to fall off even if the above conditions do not
	// apply.
	lacRemain := core.Ternary(lacerateDot.IsActive(), lacerateDot.RemainingDuration(sim), time.Duration(0))
	// A Lacerate refresh lands on the next hostile batch step, not at the cast, so leave up to a
	// batch period for it to land before the stack drops (NerdEgghead's timings assume it's instant).
	lacLanding := sim.HostileBatchPeriod()
	emergencyBearweave := rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate && lacerateDot.IsActive() && (float64(lacRemain) < (2.5+latencySecs)*float64(time.Second)) && (lacRemain < simTimeRemain) && !cat.BerserkAura.IsActive()
	// Only shift if the Lacerate can still land in time: the shift input delay, the bear GCD
	// and the landing delay. The check scheduled at lacRefreshTime below normally fires before
	// that, but an APL Wait (or a busy GCD) can skip it; shifting later loses the stack anyway
	// and costs a bear GCD, often at capped Energy.
	emergencyBearweave = emergencyBearweave && lacRemain > core.GCDDefault+cat.latency+lacLanding

	// As an alternative to bearweaving, cast GotW on the raid under
	// analagous conditions to the above. Only difference is that there is
	// more available time/Energy leeway for the technique, since
	// flowershifts take only 3 seconds to execute.
	flowershiftEnergy := min(furorCap, 75) - 10*cat.SpellGCD().Seconds() - 20*latencySecs

	// flowerEnd: GotW GCD + Cat Form GCD + 1s for the Clearcast Shred (+ input delays).
	flowerEnd := time.Duration(float64(sim.CurrentTime) + float64(cat.SpellGCD()) + (2.5+2*latencySecs)*float64(time.Second))
	// flowerCatReturn: back in Cat Form, before the Clearcast Shred. Rip only has to
	// last until then, as in NerdEgghead's pre-Faerie-Fire (3.3.5a-era) sim; also
	// requiring the Shred second skipped flowershifts for little gain (+0.06%).
	flowerCatReturn := flowerEnd - time.Second
	// Tiger's Fury only blocks a flowershift when it's castable right now, so it goes
	// first. The old check also skipped the flowershift whenever TF would come off
	// cooldown before the Clearcast Shred; but after a flowershift TF waits for Energy
	// to drop below 40 anyway, so delaying it a little costs far less than skipping a
	// near-guaranteed Clearcast (sims +0.3-0.4%).
	flowershiftNow := rotation.FlowerWeave && (curEnergy <= flowershiftEnergy) && !isClearcast && (!cat.ripRefreshPending || ripDot.ExpiresAt() >= flowerCatReturn) && !cat.BerserkAura.IsActive() && !cat.TigersFury.IsReady(sim)

	if bearweaveNow || emergencyBearweave {
		// oom check, if we arent able to shift into bear and back
		// then abandon bearweave
		if cat.CurrentMana() < shiftCost*2.0 {
			bearweaveNow = false
			emergencyBearweave = false
			d.markOOM = true
		}
	}

	if flowershiftNow {
		// if we cant cast and get back then abandon flowershift
		if cat.CurrentMana() <= shiftCost+cat.GiftOfTheWild.DefaultCast.Cost {
			flowershiftNow = false
			d.markOOM = true
		}
	}

	// Also add an end of fight condition to make sure we can spend down our
	// Energy post-flowershift before the encounter ends. Time to spend is
	// given by flower_end plus 1 second for Clearcast Shred plus 1 second
	// per 42 Energy that we have after that Clearcast Shred.
	if flowershiftNow {
		energyToDump := curEnergy + ((flowerEnd - sim.CurrentTime).Seconds() * 10)
		flowershiftNow = flowerEnd+time.Duration(math.Floor(energyToDump/cat.Shred.DefaultCast.Cost)*float64(time.Second)) < sim.CurrentTime+simTimeRemain
	}

	floatingEnergy := pendingPool.calcFloatingEnergy(cat, sim)
	excessE := curEnergy - floatingEnergy

	timeToNextAction := time.Duration(0)

	if !cat.CatFormAura.IsActive() && rotation.FlowerWeave {
		// If the previous GotW cast was unsuccessful and we still have
		// leeway available, then try again. Otherwise, shift back into Cat
		// Form.
		if flowershiftNow {
			d.kind = catFlowerCast
		} else {
			d.kind = catShift
		}
	} else if !cat.CatFormAura.IsActive() {
		// Shift back into Cat Form if (a) our first bear auto procced
		// Clearcasting, or (b) our first bear auto didn't generate enough
		// Rage to Mangle or Maul, or (c) we don't have enough time or
		// Energy leeway to spend an additional GCD in Dire Bear Form.
		shiftCap := cat.bearShiftCap()
		shiftNow := (curEnergy+15.0+(10.0*latencySecs) > shiftCap) || (cat.ripRefreshPending && (ripDot.RemainingDuration(sim) < (3.0 * time.Second))) || cat.BerserkAura.IsActive()

		var powerbearNow bool
		if rotation.Powerbear {
			powerbearNow = !shiftNow && curRage < 10
		} else {
			powerbearNow = false
			shiftNow = shiftNow || curRage < 10
		}

		// Refresh a full Lacerate stack whenever it has LacerateTime or less
		// left, as in the Wowhead Lacerateweave priority. The port only did
		// so below 38 Rage (or when shifting next), which left refreshes to the
		// Lacerate filler below; sims +0.6% together with dropping the filler.
		buildLacerate := !lacerateDot.IsActive() || lacerateDot.GetStacks() < 5
		maintainLacerate := !buildLacerate && (lacRemain <= rotation.LacerateTime) && (lacRemain < simTimeRemain)

		lacerateNow := rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate && (buildLacerate || maintainLacerate)
		emergencyLacerate := rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate && lacerateDot.IsActive() && (lacRemain < 3*time.Second+2*cat.latency) && lacRemain < simTimeRemain

		if (rotation.BearweaveType != proto.FeralDruid_Rotation_Lacerate) || !lacerateNow {
			shiftNow = shiftNow || isClearcast
		}

		// Also add an end of fight condition to prevent extending a weave
		// if we don't have enough time to spend the pooled Energy thus far.
		if !shiftNow {
			energyToDump := curEnergy + 30 + 10*latencySecs
			timeToDump := (3 * time.Second) + cat.latency + time.Duration(math.Floor(energyToDump/cat.Shred.DefaultCast.Cost)*float64(time.Second))
			shiftNow = timeToDump >= simTimeRemain
		}

		nextSwing := cat.AutoAttacks.NextAttackAt()
		// While auto attacks are stopped (APL Stop Attack) the swing timer is kept, but a swing
		// that comes due is held until they restart, so there is no bear swing to wait for.
		swingComing := cat.AutoAttacks.IsEnabled()

		if emergencyLacerate && cat.Lacerate.CanCast(sim, cat.CurrentTarget) {
			return cast(cat.Lacerate)
		} else if shiftNow {
			// If we are resetting our swing timer with an idol swap, then
			// do an additional check here to
			// see whether we can delay the shift until the next bear swing
			// goes out in order to maximize the gains from the reset.
			projectedDelay := nextSwing + cat.latency - sim.CurrentTime
			ripConflict := cat.ripRefreshPending && (ripDot.ExpiresAt() < sim.CurrentTime+projectedDelay+(1500*time.Millisecond))
			// A cat swing takes the bear swing time / 2.5. (This used to divide a
			// Duration by a Duration, which truncated to 0 and all but disabled
			// the delayed shift; fixing it sims +0.5%.)
			nextCatSwing := sim.CurrentTime + cat.latency + time.Duration(float64(cat.AutoAttacks.MainhandSwingSpeed())/2.5)
			canDelayShift := swingComing && !ripConflict && cat.autoIdolWeave() && (curEnergy+10*projectedDelay.Seconds() <= furorCap) && (nextSwing < nextCatSwing)

			if canDelayShift {
				d.kind = catShiftAfterSwing
				d.swingAt = nextSwing
				timeToNextAction = nextSwing - sim.CurrentTime
			} else {
				d.kind = catShift
			}
		} else if powerbearNow {
			d.kind = catPowershift
		} else if lacerateNow && cat.Lacerate.CanCast(sim, cat.CurrentTarget) {
			return cast(cat.Lacerate)
		} else if cat.MangleBear.CanCast(sim, cat.CurrentTarget) {
			return cast(cat.MangleBear)
		} else if rotation.BearweaveType != proto.FeralDruid_Rotation_Lacerate && cat.Lacerate.CanCast(sim, cat.CurrentTarget) {
			// Filler Lacerate for Mangleweave only. Lacerateweave refreshes
			// Lacerate through maintainLacerate above and otherwise saves the
			// Rage for Maul, like the Wowhead Lacerateweave priority.
			return cast(cat.Lacerate)
		} else if swingComing {
			timeToNextAction = nextSwing - sim.CurrentTime
		} else {
			// No swing coming: check again on the next Energy tick.
			timeToNextAction = core.EnergyTickDuration
		}
	} else if emergencyBearweave {
		d.kind = catShift
	} else if berserkNow {
		return castNoTarget(cat.Berserk)
	} else if roarNow {
		if cat.SavageRoar.CanCast(sim, cat.CurrentTarget) {
			return castNoTarget(cat.SavageRoar)
		}
		timeToNextAction = time.Duration((cat.CurrentSavageRoarCost() - curEnergy) * float64(core.EnergyTickDuration))
	} else if ripNow {
		if cat.Rip.CanCast(sim, cat.CurrentTarget) {
			return cast(cat.Rip)
		}
		timeToNextAction = time.Duration((cat.CurrentRipCost() - curEnergy) * float64(core.EnergyTickDuration))
	} else if biteNow {
		if cat.FerociousBite.CanCast(sim, cat.CurrentTarget) {
			return cast(cat.FerociousBite)
		}
		timeToNextAction = time.Duration((cat.CurrentFerociousBiteCost() - curEnergy) * float64(core.EnergyTickDuration))
	} else if mangleNow {
		if cat.MangleCat.CanCast(sim, cat.CurrentTarget) {
			return cast(cat.MangleCat)
		}
		timeToNextAction = time.Duration((cat.CurrentMangleCatCost() - curEnergy) * float64(core.EnergyTickDuration))
	} else if rakeNow {
		if cat.Rake.CanCast(sim, cat.CurrentTarget) {
			return cast(cat.Rake)
		}
		timeToNextAction = time.Duration((cat.CurrentRakeCost() - curEnergy) * float64(core.EnergyTickDuration))
	} else if bearweaveNow {
		d.kind = catShift
	} else if flowershiftNow && curEnergy < cat.Shred.DefaultCast.Cost {
		d.kind = catGift
	} else if (rotation.MangleSpam && !isClearcast) || cat.PseudoStats.InFrontOfTarget {
		if cat.MangleCat != nil && excessE >= cat.CurrentMangleCatCost() {
			return cast(cat.MangleCat)
		}
		timeToNextAction = time.Duration((cat.CurrentMangleCatCost() - excessE) * float64(core.EnergyTickDuration))
	} else {
		if excessE >= cat.CurrentShredCost() || isClearcast {
			return cast(cat.Shred)
		}
		// Also Shred if we're about to cap on Energy. Catches some edge
		// cases where floating_energy > 100 due to too many synced timers.
		if curEnergy > 100-(10*latencySecs) {
			return cast(cat.Shred)
		}

		timeToNextAction = time.Duration((cat.CurrentShredCost() - excessE) * float64(core.EnergyTickDuration))

		// When Lacerateweaving, there are scenarios where Lacerate is
		// synced with other pending actions. When this happens, pooling for
		// the pending action will inevitably lead to capping on Energy,
		// since we will be forced to shift into Dire Bear Form immediately
		// after pooling in order to save the Lacerate. Instead, it is
		// preferable to just Shred and bearweave early.
		nextCastEnd := sim.CurrentTime + timeToNextAction + cat.latency + time.Second*2
		ignorePooling := cat.BerserkAura.IsActive() || (rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate && lacerateDot.IsActive() && (lacerateDot.ExpiresAt().Seconds()-1.5-latencySecs-lacLanding.Seconds() <= nextCastEnd.Seconds()))

		if ignorePooling {
			if curEnergy >= cat.CurrentShredCost() {
				return cast(cat.Shred)
			}
			timeToNextAction = time.Duration((cat.CurrentShredCost() - curEnergy) * float64(core.EnergyTickDuration))
		}
	}

	// Model in latency when waiting on Energy for our next action
	nextAction := sim.CurrentTime + timeToNextAction
	paValid, rt := pendingPool.nextRefreshTime()
	if paValid {
		nextAction = min(nextAction, rt)
	}

	// If Lacerateweaving, then also schedule an action just before Lacerate
	// expires to ensure we can save it in time.
	lacRefreshTime := lacerateDot.ExpiresAt() - (1500 * time.Millisecond) - (3 * cat.latency) - lacLanding
	if rotation.BearweaveType == proto.FeralDruid_Rotation_Lacerate && lacerateDot.IsActive() && lacerateDot.RemainingDuration(sim) < simTimeRemain && (sim.CurrentTime < lacRefreshTime) {
		nextAction = min(nextAction, lacRefreshTime)
	}

	d.nextAction = nextAction
	return d
}

type FeralDruidRotation struct {
	RotationType proto.FeralDruid_Rotation_AplType

	BearweaveType      proto.FeralDruid_Rotation_BearweaveType
	MaintainFaerieFire bool
	MinCombosForRip    int32
	UseRake            bool
	UseBite            bool
	BiteTime           time.Duration
	MinCombosForBite   int32
	MangleSpam         bool
	BerserkBiteThresh  float64
	BerserkFfThresh    float64
	Powerbear          bool
	MinRoarOffset      time.Duration
	RipLeeway          time.Duration
	MaxFfDelay         time.Duration
	RevitFreq          float64
	LacerateTime       time.Duration
	IdolWeave          bool
	FlowerWeave        bool
}

// Idol-dependent rotation behaviour. These read the currently-equipped idol live so they
// stay correct when the idol is swapped mid-fight via the Relic Swap widget, rather than
// being snapshotted once at setup.

// aoeMangleBuilder reports whether the AoE builder should be Mangle instead of Rake, which
// is the case while Idol of the Corruptor (45509) or Idol of Mutilation (47668) is equipped.
func (cat *FeralDruid) aoeMangleBuilder() bool {
	idol := cat.Ranged().ID
	return idol == 45509 || idol == 47668
}

// rakeDpeCheck reports whether to gate Rake behind a DPE check vs Shred. It's skipped while
// Idol of the Crying Moon (50456) is equipped, since that idol favours Rake unconditionally.
func (cat *FeralDruid) rakeDpeCheck() bool {
	return cat.Ranged().ID != 50456
}

func (cat *FeralDruid) setupRotation(rotation *proto.FeralDruid_Rotation) {
	// Force reset params that aren't customizable, or removed from ui
	rotation.BerserkFfThresh = 15
	rotation.BerserkBiteThresh = 25
	//rotation.BearWeaveType = proto.FeralDruid_Rotation_Lacerate

	rotation.BearWeaveType = cat.BearWeaveType

	// Weaves are enabled by either the Settings options or the APL action's
	// own flags, so APL presets can carry a full weave setup.
	rotation.IdolWeave = rotation.IdolWeave || cat.IdolWeaveActive
	rotation.FlowerWeave = rotation.FlowerWeave || cat.FlowerWeaveActive
	if rotation.FlowerWeaveNoStopAttack {
		cat.FlowerWeaveStopAttack = false
	}

	cat.Rotation = FeralDruidRotation{
		RotationType:       rotation.RotationType,
		BearweaveType:      rotation.BearWeaveType,
		MaintainFaerieFire: rotation.MaintainFaerieFire,
		MinCombosForRip:    5,
		UseRake:            rotation.UseRake,
		UseBite:            rotation.UseBite,
		BiteTime:           time.Duration(float64(rotation.BiteTime) * float64(time.Second)),
		MinCombosForBite:   5,
		MangleSpam:         rotation.MangleSpam,
		BerserkBiteThresh:  float64(rotation.BerserkBiteThresh),
		BerserkFfThresh:    float64(rotation.BerserkFfThresh),
		MaxFfDelay:         time.Duration(float64(rotation.MaxFfDelay) * float64(time.Second)),
		Powerbear:          rotation.Powerbear,
		MinRoarOffset:      time.Duration(float64(rotation.MinRoarOffset) * float64(time.Second)),
		RipLeeway:          time.Duration(float64(rotation.RipLeeway) * float64(time.Second)),
		RevitFreq:          15.0 / (8 * float64(rotation.HotUptime)),
		LacerateTime:       8.0 * time.Second,
		IdolWeave:          rotation.IdolWeave,
		//FlowerWeave: core.Ternary(rotation.RotationType == proto.FeralDruid_Rotation_Aoe, rotation.FlowerWeave, false),
		FlowerWeave: rotation.FlowerWeave,
	}
	cat.prepopOoc = rotation.PrePopOoc

	// Use automatic values unless specified
	if rotation.ManualParams {
		return
	}

	hasT72P := cat.HasSetBonus(druid.ItemSetDreamwalkerBattlegear, 2)
	hasT84P := cat.HasSetBonus(druid.ItemSetNightsongBattlegear, 4)

	cat.Rotation.UseRake = true
	cat.Rotation.UseBite = true

	cat.Rotation.RipLeeway = 4 * time.Second
	cat.Rotation.MaxFfDelay = 100 * time.Millisecond

	if cat.Rotation.RotationType == proto.FeralDruid_Rotation_Aoe {
		cat.Rotation.FlowerWeave = true
	}

	if cat.Rotation.FlowerWeave || (cat.Rotation.BearweaveType == proto.FeralDruid_Rotation_None) {
		if hasT84P {
			cat.Rotation.MinRoarOffset = 34 * time.Second
		} else {
			cat.Rotation.MinRoarOffset = 25 * time.Second
		}
		cat.Rotation.BiteTime = 4 * time.Second
	} else {
		if hasT72P {
			cat.Rotation.MinRoarOffset = 14 * time.Second
		} else if hasT84P {
			cat.Rotation.MinRoarOffset = 27 * time.Second
		} else {
			cat.Rotation.MinRoarOffset = 12 * time.Second
		}
		cat.Rotation.BiteTime = 10 * time.Second
	}
}
