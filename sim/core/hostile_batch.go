package core

import (
	"math"
	"sort"
	"time"
)

// Warmane hostile batching.
//
// Warmane runs one batch timer per map: a hostile action (a player or pet spell hitting an enemy) does not land
// when it is cast but on the timer's next step, optionally a per-spell DelayMoment later. TrinityCore splits a
// hit into a launch and a hit phase (Spell::HandleLaunchPhase / Unit::CalculateSpellDamageTaken):
//
//	launch (cast or swing): base damage, attacker and target % modifiers, the hit/crit roll, and
//	                        weapon-enchant procs (Aura.ProcsAtLaunch: poisons, imbues, DK runes, Berserking, ...)
//	hit (the batch step):   armor (with the attacker's armor penetration at that moment), the crit bonus,
//	                        threat, and all other procs (talents, relics, trinkets)
//
// Item and equipment-set swaps are applied on the batch step too, after the hits landing on it (see
// Simulation.AfterHostileBatchLanding), so a swap macro's strike never procs the swapped-in gear.
//
// In stock TrinityCore an instant spell runs both phases in the same update. On Warmane the batch puts 0-200 ms
// between them, so whatever changes in that window applies to the hit. Measured on Warmane:
//   - Maul swung in Dire Bear Form that lands after a shift to Cat Form crits x2.2 (Predatory Instincts),
//     while the hit value stays the bear one.
//   - Heroic Strike swung in Berserker Stance that lands after a swap to Battle Stance gets Battle's armor
//     penetration; Defensive Stance's damage penalty is taken at the swing.
//   - Hostile hits land 0-200 ms after the cast, roughly uniform.
//   - Rogue poisons and Razorice proc at the strike's launch (a poison from Killing Spree's last tick keeps its
//     +20%), Blade Twisting and Sigil of Virulence at the landing; an /equipset swap pressed with a strike is
//     applied in the strike's landing packet, after its damage.
//
// White swings are computed and dealt at once (CalculateMeleeDamage), periodic ticks keep their own timer, and
// friendly actions are not batched. Spells with a travel time keep their travel delay.
//
// On by default; SimOptions.disable_hostile_batching turns it off (servers without Warmane's batching, or to
// see its impact).
const (
	DefaultHostileBatchPeriod = 200 * time.Millisecond
	DefaultHostileBatchDrift  = 10 * time.Millisecond
)

type hostileBatch struct {
	period time.Duration // <= 0: batching disabled
	drift  time.Duration // SD of each step's length; 0 = an exact grid

	rand  Rand // own stream, so turning batching on/off leaves every other roll unchanged
	phase time.Duration
	steps []time.Duration

	queue map[time.Duration]*batchStepWork

	hitSeq        int64 // counts direct hits in launch order (batched or not)
	currentHitSeq int64 // launch order of the hit being dealt right now

	landingResult *SpellResult // the batched hit being landed right now (its launch-phase procs already ran)

	dotLanding  int    // > 0 while a deferred DoT application runs on its step (so it applies, not defers again)
	pendingDots []*Dot // dots that had an application deferred this iteration (pending counts reset with the clock)
}

// isBatchedLanding reports whether result is a batched hit landing now, whose launch-phase procs
// (Aura.ProcsAtLaunch) already ran when it was launched.
func (sim *Simulation) isBatchedLanding(result *SpellResult) bool {
	return sim.hostileBatch != nil && result != nil && sim.hostileBatch.landingResult == result
}

// nextHitSeq numbers a direct hit in launch order.
func (sim *Simulation) nextHitSeq() int64 {
	if sim.hostileBatch == nil {
		return 0
	}
	sim.hostileBatch.hitSeq++
	return sim.hostileBatch.hitSeq
}

func (sim *Simulation) setCurrentHitSeq(seq int64) {
	if sim.hostileBatch != nil {
		sim.hostileBatch.currentHitSeq = seq
	}
}

// HitSequence is the launch order of the direct hit whose effects and procs are running right now. A batched hit
// keeps the number it got when it was launched, so procs that queue work on the server (Deep Wounds' munch) are
// ordered as the hits were launched, not as they landed. 0 when unknown.
func (sim *Simulation) HitSequence() int64 {
	if sim.hostileBatch == nil {
		return 0
	}
	return sim.hostileBatch.currentHitSeq
}

// A hit waiting for its batch step, with the attacker state at launch that the landing compares against.
type batchedLanding struct {
	spell        *Spell
	result       SpellResult
	launchedAt   time.Duration
	seq          int64             // launch order (HitSequence)
	critMult     float64           // spell.EffectiveCritMultiplier() at launch
	unitThreatMu float64           // caster's PseudoStats.ThreatMultiplier at launch
	procMask     ProcMask          // spell.ProcMask at launch: some spells switch it between hits (Stormstrike MH -> OH)
	then         func(*Simulation) // optional: runs right after the hit lands (DealDamageThen)
}

// DealDamageThen deals a hit like DealDamage, then runs then right after it lands: on the batch step when the
// hit is batched, immediately otherwise. For a spell's own effects that Warmane applies after its hit, in the
// same batch (e.g. Envenom's buff, which its own hit's poison procs don't get).
func (spell *Spell) DealDamageThen(sim *Simulation, result *SpellResult, then func(*Simulation)) {
	if spell.batchesHostileLanding(sim, result) && spell.deferToHostileBatchThen(sim, result, then) {
		return
	}
	sim.setCurrentHitSeq(sim.nextHitSeq())
	spell.dealDamageInternal(sim, false, result)
	then(sim)
}

const hostileBatchRandLabel = "Hostile Batch Clock"

// SimOptionsLike is the part of proto.SimOptions the batch clock reads.
type SimOptionsLike interface {
	GetDisableHostileBatching() bool
	GetBatchPeriodMs() int32
	GetBatchDriftMs() int32
}

// batchMs maps an option millisecond field: 0 = default, negative = an explicit 0.
func batchMs(ms int32, def time.Duration) time.Duration {
	switch {
	case ms == 0:
		return def
	case ms < 0:
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func newHostileBatch(options SimOptionsLike, rseed int64) *hostileBatch {
	hb := &hostileBatch{
		period: batchMs(options.GetBatchPeriodMs(), DefaultHostileBatchPeriod),
		drift:  batchMs(options.GetBatchDriftMs(), DefaultHostileBatchDrift),
		rand:   NewSplitMix(uint64(makeTestRandSeed(rseed, hostileBatchRandLabel))),
		queue:  make(map[time.Duration]*batchStepWork),
	}
	if options.GetDisableHostileBatching() {
		hb.period = 0
	}
	return hb
}

// reseed and reset are no-ops on a nil clock (bare Simulation{} values in tests and stat computation).
func (hb *hostileBatch) reseed(rseed int64) {
	if hb == nil {
		return
	}
	hb.rand.Seed(makeTestRandSeed(rseed, hostileBatchRandLabel))
}

func (hb *hostileBatch) reset() {
	if hb == nil {
		return
	}
	hb.steps = hb.steps[:0]
	clear(hb.queue)
	hb.hitSeq, hb.currentHitSeq = 0, 0
	hb.landingResult = nil
	hb.dotLanding = 0
	for _, dot := range hb.pendingDots { // applications still queued at the end of the last iteration never ran
		dot.pendingApplies = 0
	}
	hb.pendingDots = hb.pendingDots[:0]
	hb.phase = 0
	if hb.period > 0 {
		// Random phase each iteration, so the steps are not locked to t=0.
		hb.phase = time.Duration(hb.rand.NextFloat64() * float64(hb.period))
	}
}

// HostileBatchingEnabled reports whether hostile hits are batched in this sim.
func (sim *Simulation) HostileBatchingEnabled() bool {
	return sim.hostileBatch != nil && sim.hostileBatch.period > 0
}

// HostileBatchPeriod returns the batch period, or 0 when batching is disabled. Rotations can use it as the
// longest a hit or DoT application waits to land after the cast.
func (sim *Simulation) HostileBatchPeriod() time.Duration {
	if !sim.HostileBatchingEnabled() {
		return 0
	}
	return sim.hostileBatch.period
}

// NextHostileBatchStep returns the first batch step at or after x (x itself when batching is disabled or x is
// before the pull). Each step is the period plus U(-a, a) after the previous one (a = drift*sqrt(3), so the SD
// is the drift); steps are generated lazily and older ones pruned, so only query x >= sim.CurrentTime.
func (sim *Simulation) NextHostileBatchStep(x time.Duration) time.Duration {
	hb := sim.hostileBatch
	if hb == nil || hb.period <= 0 || x < 0 {
		return x
	}
	T := hb.period
	if hb.drift <= 0 {
		k := math.Ceil(float64(x-hb.phase) / float64(T))
		r := hb.phase + time.Duration(k)*T
		if r < x {
			r += T
		}
		return r
	}
	a := float64(hb.drift) * math.Sqrt(3)
	if len(hb.steps) == 0 {
		hb.steps = append(hb.steps, hb.phase)
	}
	for hb.steps[len(hb.steps)-1] < x {
		step := max(time.Duration(float64(T)+(2*hb.rand.NextFloat64()-1)*a), T/2)
		hb.steps = append(hb.steps, hb.steps[len(hb.steps)-1]+step)
	}
	i := sort.Search(len(hb.steps), func(i int) bool { return hb.steps[i] >= x })
	if drop := sort.Search(len(hb.steps), func(i int) bool { return hb.steps[i] >= sim.CurrentTime-T }); drop > 64 {
		hb.steps = append(hb.steps[:0], hb.steps[drop:]...)
		i -= drop
	}
	return hb.steps[i]
}

// batchesHostileLanding reports whether this direct hit waits for the batch: a player or pet spell (not a
// white swing, not a projectile, not a friendly spell) hitting an enemy during combat. Friendly spells that
// deal an outcome on the target only to trigger procs (Omen of Clarity fishing) are not hostile actions.
func (spell *Spell) batchesHostileLanding(sim *Simulation, result *SpellResult) bool {
	return spell.batchesHostileTarget(sim, result.Target)
}

func (spell *Spell) batchesHostileTarget(sim *Simulation, target *Unit) bool {
	return sim.HostileBatchingEnabled() &&
		sim.CurrentTime >= 0 &&
		target.Type == EnemyUnit &&
		spell.Unit.Type != EnemyUnit &&
		!spell.ProcMask.Matches(ProcMaskWhiteHit) &&
		spell.MissileSpeed == 0 &&
		!spell.Flags.Matches(SpellFlagNoHostileBatch|SpellFlagHelpful)
}

// AtHostileLanding runs f on the spell's batch step when its hits on target are batched, right away otherwise.
// For a debuff a spell applies besides (or instead of) a hit: Warmane applies it in the hit phase, so it lands with
// the hit, after it (ICC raid logs: Faerie Fire, curses, Expose Armor land 0-200 ms after the cast; Mangle and
// Stormstrike in the same ms as their damage). Not Sunder Armor or Deadly Poison, which Warmane applies at once.
func (spell *Spell) AtHostileLanding(sim *Simulation, target *Unit, f func(*Simulation)) {
	if spell.batchesHostileTarget(sim, target) {
		if landAt := sim.NextHostileBatchStep(sim.CurrentTime) + spell.DelayMoment; landAt > sim.CurrentTime {
			work := sim.hostileBatch.stepWork(sim, landAt)
			work.items = append(work.items, batchItem{apply: f})
			return
		}
	}
	f(sim)
}

// deferToHostileBatch queues a direct hit for its batch step. Returns false if it lands right now (the cast is
// already on a step), in which case the caller deals it immediately.
func (spell *Spell) deferToHostileBatch(sim *Simulation, result *SpellResult) bool {
	return spell.deferToHostileBatchThen(sim, result, nil)
}

func (spell *Spell) deferToHostileBatchThen(sim *Simulation, result *SpellResult, then func(*Simulation)) bool {
	landAt := sim.NextHostileBatchStep(sim.CurrentTime) + spell.DelayMoment
	if landAt <= sim.CurrentTime {
		return false
	}

	// Copy out of the spell's result cache: the hit may still be in flight when the caster's next cast reuses it.
	landing := &batchedLanding{
		spell:        spell,
		result:       *result,
		launchedAt:   sim.CurrentTime,
		seq:          sim.nextHitSeq(),
		critMult:     spell.EffectiveCritMultiplier(),
		unitThreatMu: spell.Unit.PseudoStats.ThreatMultiplier,
		procMask:     spell.ProcMask,
		then:         then,
	}
	// Weapon-enchant procs (poisons, Razorice, ...) fire at the launch, with the gear and buffs held now.
	if !spell.Flags.Matches(SpellFlagNoOnDamageDealt) {
		spell.Unit.onSpellHitDealtAtLaunch(sim, spell, result)
	}
	spell.DisposeResult(result)

	work := sim.hostileBatch.stepWork(sim, landAt)
	work.items = append(work.items, batchItem{landing: landing})
	return true
}

// A hostile DoT application waits for the batch like a hit: TrinityCore creates the aura in the hit phase, so on
// Warmane the debuff (and its snapshot of the caster's damage, crit and haste) lands on the timer's next step.
// Sniffed (Elemental Shaman, Flame Shock right after a Chain Lightning crit): the DoT gets the Clearcasting
// (Elemental Oath) that the Chain Lightning crit procs on the same step even though Flame Shock was cast before
// it landed, but not the Clearcasting from Flame Shock's own crit, and not a charge Flame Shock used up at its
// cast; its direct hit keeps the launch state. Rolling DoTs (ApplyOrReset: Ignite, Deep Wounds, ...) keep their
// own timing, and so do channels, AOE dots and dots on friendly units.
func (dot *Dot) batchesHostileApply(sim *Simulation) bool {
	return sim.HostileBatchingEnabled() &&
		sim.CurrentTime >= 0 &&
		sim.hostileBatch.dotLanding == 0 &&
		!dot.isAOE && !dot.isChanneled && !dot.startsAtCast &&
		dot.Unit.Type == EnemyUnit &&
		dot.Spell.Unit.Type != EnemyUnit &&
		dot.Spell.MissileSpeed == 0 &&
		!dot.Spell.Flags.Matches(SpellFlagNoHostileBatch|SpellFlagHelpful)
}

// deferToHostileBatch queues apply for the DoT's batch step and returns true, or returns false when it applies now.
// The application keeps the cast's combo points (a finisher spends them at the cast; TrinityCore's spell carries
// them to its hit), and until it lands the DoT counts as pending for rotation checks (IsActiveOrPending).
func (dot *Dot) deferToHostileBatch(sim *Simulation, apply func(*Simulation)) bool {
	if !dot.batchesHostileApply(sim) {
		return false
	}
	landAt := sim.NextHostileBatchStep(sim.CurrentTime) + dot.Spell.DelayMoment
	if landAt <= sim.CurrentTime {
		return false
	}
	work := sim.hostileBatch.stepWork(sim, landAt)
	caster := &dot.Spell.Unit.energyBar
	castComboPoints := caster.comboPoints
	if dot.pendingApplies == 0 {
		sim.hostileBatch.pendingDots = append(sim.hostileBatch.pendingDots, dot)
	}
	dot.pendingApplies++
	dot.pendingLandAt = landAt
	item := batchItem{apply: func(sim *Simulation) {
		dot.pendingApplies--
		comboPoints := caster.comboPoints
		caster.comboPoints = castComboPoints
		apply(sim)
		caster.comboPoints = comboPoints
	}}
	// Before the hit of the same cast (a spell may deal its outcome before applying its DoT): the aura is created
	// before that hit's procs run. Hits of other spells launched at the same moment (the Chain Lightning that just
	// finished) stay ahead of it.
	idx := len(work.items)
	for idx > 0 {
		l := work.items[idx-1].landing
		if l == nil || l.launchedAt != sim.CurrentTime || l.spell != dot.Spell || l.result.Target != dot.Unit {
			break
		}
		idx--
	}
	work.items = append(work.items, batchItem{})
	copy(work.items[idx+1:], work.items[idx:])
	work.items[idx] = item
	return true
}

// AtHostileLanding runs f on the DoT's batch step when its application is batched (see batchesHostileApply), right
// away otherwise. For spells that change a DoT beyond applying it (stacks, refresh, bookkeeping), so the whole
// change lands together; Apply and friends called inside f apply at once.
func (dot *Dot) AtHostileLanding(sim *Simulation, f func(*Simulation)) {
	if !dot.deferToHostileBatch(sim, f) {
		f(sim)
	}
}

// What runs on one batch step: the hits and DoT applications landing on it (in launch order), then the swaps
// pressed before it.
type batchStepWork struct {
	items []batchItem
	after []func(*Simulation)
}

type batchItem struct {
	landing *batchedLanding   // a hit, or
	apply   func(*Simulation) // a DoT application
}

// stepWork returns the work queued for the step at t, scheduling the step on first use.
func (hb *hostileBatch) stepWork(sim *Simulation, t time.Duration) *batchStepWork {
	if work, ok := hb.queue[t]; ok {
		return work
	}
	work := &batchStepWork{}
	hb.queue[t] = work
	StartDelayedAction(sim, DelayedActionOptions{
		DoAt: t,
		OnAction: func(sim *Simulation) {
			delete(hb.queue, t)
			for _, item := range work.items {
				if item.landing != nil {
					item.landing.land(sim)
				} else {
					hb.dotLanding++
					item.apply(sim)
					hb.dotLanding--
				}
			}
			for _, f := range work.after {
				f(sim)
			}
		},
	})
	return work
}

// AfterHostileBatchLanding runs f on the next batch step, after the hits landing on it; right away when
// batching is off, before the pull, or when now is a step. Returns whether f was deferred. Used for item and
// relic swaps: Warmane applies an /equipset pressed with a strike in the strike's landing packet, after its
// damage, so the strike neither procs nor uses the swapped-in gear (sniffed on Warmane).
func (sim *Simulation) AfterHostileBatchLanding(f func(*Simulation)) bool {
	if !sim.HostileBatchingEnabled() || sim.CurrentTime < 0 {
		f(sim)
		return false
	}
	at := sim.NextHostileBatchStep(sim.CurrentTime)
	if at <= sim.CurrentTime {
		f(sim)
		return false
	}
	work := sim.hostileBatch.stepWork(sim, at)
	work.after = append(work.after, f)
	return true
}

// land applies the hit-phase parts with the state at landing, then deals the hit (metrics, threat, procs).
func (l *batchedLanding) land(sim *Simulation) {
	spell, result := l.spell, &l.result
	launchDamage := result.Damage

	if result.Landed() {
		// Armor (target armor and the attacker's armor penetration) is applied at the hit.
		if spell.SpellSchool.Matches(SpellSchoolPhysical) && !spell.Flags.Matches(SpellFlagIgnoreResists) && result.ResistanceMultiplier > 0 {
			armorMult := spell.Unit.AttackTables[result.Target.UnitIndex].GetArmorDamageModifier(spell)
			if armorMult != result.ResistanceMultiplier {
				result.Damage *= armorMult / result.ResistanceMultiplier
				result.ResistanceMultiplier = armorMult
			}
		}
		// So is the crit bonus (e.g. Predatory Instincts only in Cat Form, a meta gem weaved out).
		if result.DidCrit() {
			if critMult := spell.EffectiveCritMultiplier(); critMult != l.critMult {
				result.Damage *= critMult / l.critMult
			}
		}
	}

	// Threat is added at the hit with the caster's threat modifier at that moment (stance/form).
	unitThreatMu := spell.Unit.PseudoStats.ThreatMultiplier
	if result.Damage != launchDamage || unitThreatMu != l.unitThreatMu {
		if l.unitThreatMu != 0 {
			result.Threat *= unitThreatMu / l.unitThreatMu
		}
		if result.Landed() {
			result.Threat += (result.Damage - launchDamage) * spell.ThreatMultiplier * unitThreatMu
		}
	}

	// Procs see the hit as it was launched (e.g. which hand), even if the spell was changed since.
	procMask := spell.ProcMask
	spell.ProcMask = l.procMask
	sim.setCurrentHitSeq(l.seq)
	hb := sim.hostileBatch
	prevLanding := hb.landingResult
	hb.landingResult = result
	spell.dealDamageInternal(sim, false, result)
	hb.landingResult = prevLanding
	spell.ProcMask = procMask

	if l.then != nil {
		l.then(sim)
	}
}
