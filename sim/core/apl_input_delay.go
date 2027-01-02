package core

import (
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// Input Delay models a player pressing keys on Warmane, where nothing is queued at a GCD end
// (sniffed: the client holds back presses during its GCD and the server rejects any that arrive
// early). A GCD spell the rotation picks goes off one Input Delay later (drawn per press between
// the min and max; Warmane raid logs of good players: median ~100 ms after a GCD end, so the
// default is 0-200 ms), whether it waited for the GCD, Energy, a cooldown or a timer: the rotation
// looks again then and acts on what it sees, without a second delay. If the spell only became
// castable through something the client learns from the server (an energize like Tiger's Fury,
// rage from a hit, runic power, a proc like Clearcasting), the client sees it one Ping later, so it
// goes off Ping + Input Delay after that event (sniffed: Tiger's Fury -> Shred ~ round trip +
// 140 ms). At a GCD end the ping cancels (the client starts its GCD when it sends, the server when
// the spell arrives), sniffed for every class. A spell queued behind a hard cast (the Warmane spell
// queue) and the opener go off on time, and off-GCD spells (Tiger's Fury, Maul) are never held
// back. It runs for players only, with the Warmane Input Delay option on (SimOptions
// .disable_input_delay unset), and not at all with an Input Delay of 0 and a Ping of 0.

// Default Input Delay range (Player.input_delay_min_ms / _max_ms at 0).
const (
	DefaultInputDelayMin = 0
	DefaultInputDelayMax = 200 * time.Millisecond
)

// InputDelayFromSettings maps the Player settings to the range: 0 = the default, negative = an
// explicit 0.
func InputDelayFromSettings(minMs, maxMs int32) (time.Duration, time.Duration) {
	return batchMs(minMs, DefaultInputDelayMin), batchMs(maxMs, DefaultInputDelayMax)
}

// SetInputDelay sets the unit's Input Delay range; InputDelay is its average.
func (unit *Unit) SetInputDelay(minDelay, maxDelay time.Duration) {
	maxDelay = max(minDelay, maxDelay)
	unit.InputDelayMin, unit.InputDelayMax = minDelay, maxDelay
	unit.InputDelay = (minDelay + maxDelay) / 2
}

// InputDelayEnabled reports whether the Warmane Input Delay option is on for this sim.
func (sim *Simulation) InputDelayEnabled() bool {
	return sim.inputDelayEnabled
}

// InputDelayOn reports whether the unit's presses follow the Input Delay and Ping model: the
// option is on, and the unit is a player with an Input Delay or a Ping above 0.
func (unit *Unit) InputDelayOn(sim *Simulation) bool {
	return sim.inputDelayEnabled && unit.inputDelayPlayer && (unit.InputDelayMax > 0 || sim.Ping() > 0)
}

// ExpectedChannelClipDelay is how long the player takes to press after a channel ends, for
// rotations to plan with: the average Input Delay while it runs (the wait after a channel is then
// the next press's Input Delay), else the Channel Clip Delay setting.
func (unit *Unit) ExpectedChannelClipDelay(sim *Simulation) time.Duration {
	if unit.InputDelayOn(sim) {
		return unit.InputDelay
	}
	return unit.ChannelClipDelay
}

// channelClipDelay is the wait after a channel: none while the Input Delay runs, since the press
// after the channel is an Input Delay press like any other.
func (unit *Unit) channelClipDelay(sim *Simulation) time.Duration {
	if unit.InputDelayOn(sim) {
		return 0
	}
	return unit.ChannelClipDelay
}

// noteQueuePoint records when a hard cast an action just started ends: the spell the rotation
// picks right then is queued behind it by the server, so it goes off on time.
func (apl *APLRotation) noteQueuePoint(sim *Simulation, castEnd time.Duration) {
	if end := apl.unit.Hardcast.Expires; end != castEnd && end > sim.CurrentTime {
		apl.queueAt = end
	}
}

// atQueuePoint reports whether a hard cast the rotation started ends right now (or the fight
// starts, which the player plans for).
func (apl *APLRotation) atQueuePoint(sim *Simulation) bool {
	return sim.CurrentTime == apl.queueAt || sim.CurrentTime == 0
}

// InputDelayPending reports whether the rotation is waiting out an Input Delay.
func (apl *APLRotation) InputDelayPending(sim *Simulation) bool {
	return apl.reactAt > sim.CurrentTime
}

// InputDelayEndsAt is when the Input Delay the rotation is waiting out ends (0 or the past: none).
func (apl *APLRotation) InputDelayEndsAt() time.Duration {
	return apl.reactAt
}

// InputDelayStartedAt is when the rotation started the Input Delay it is waiting out.
func (apl *APLRotation) InputDelayStartedAt() time.Duration {
	return apl.reactStartedAt
}

// drawInputDelay is the delay of one press: uniform between InputDelayMin and InputDelayMax.
func (unit *Unit) drawInputDelay(sim *Simulation) time.Duration {
	lo, hi := unit.InputDelayMin, unit.InputDelayMax
	if hi <= lo {
		return unit.InputDelay
	}
	return lo + time.Duration(sim.RandomFloat("Input Delay")*float64(hi-lo))
}

// reactionDelay is the reaction time of APL conditions with reaction time. With the Input Delay
// running, the aura reaches the client one Ping after the server applies it and the press then
// draws its own Input Delay, so the reaction here is the Ping alone.
func (unit *Unit) reactionDelay(sim *Simulation) time.Duration {
	if unit.InputDelayOn(sim) {
		return sim.Ping()
	}
	return unit.ReactionTime
}

// InputDelayHolds reports whether the Input Delay holds back the spell the rotation wants to
// cast now, and if so starts the delay. Only spells that trigger the GCD are held. Hardcoded
// rotations call it before casting.
func (apl *APLRotation) InputDelayHolds(sim *Simulation, spell *Spell) bool {
	if sim.CurrentTime < 0 || spell == nil || spell.DefaultCast.GCD <= 0 || !apl.unit.InputDelayOn(sim) {
		return false
	}
	if apl.reactAt > sim.CurrentTime {
		// Already waiting out the delay for a spell above this one.
		return true
	}
	seenAt := apl.unit.clientSeesCastableAt(sim, spell)
	if seenAt <= sim.CurrentTime && (apl.reacting || apl.atQueuePoint(sim)) {
		return false
	}
	reactAt := max(sim.CurrentTime, apl.pressFrom(sim, spell, seenAt)+apl.unit.drawInputDelay(sim))
	if reactAt <= sim.CurrentTime {
		return false // a 0 draw with nothing to wait for
	}
	apl.reactAt = reactAt
	apl.reactStartedAt = sim.CurrentTime
	if sim.Log != nil {
		apl.unit.Log(sim, "Input Delay: acting in %s", apl.reactAt-sim.CurrentTime)
	}
	return true
}

// pressFrom is when the press's Input Delay starts: when the spell became possible. After a
// server event that is when the client sees it (seenAt). Otherwise the rotation noticed the spell
// now, or, when the player sat idle (GCD free, no cast or channel) since the previous look and the
// spell's cooldown ended in between (the idle look is every 50 ms), at that exact moment: the
// client shows its own cooldowns running out.
func (apl *APLRotation) pressFrom(sim *Simulation, spell *Spell, seenAt time.Duration) time.Duration {
	if seenAt > sim.CurrentTime {
		return seenAt
	}
	if ready := spell.ReadyAt(); apl.idleFrom <= apl.prevLookAt && ready > apl.prevLookAt && ready < sim.CurrentTime {
		return ready
	}
	return sim.CurrentTime
}

// noteIdle records, at the end of a look, since when the player has had nothing running: the GCD
// free and no cast or channel (NeverExpires while busy).
func (apl *APLRotation) noteIdle(sim *Simulation, gcdReady bool) {
	if gcdReady && apl.unit.Hardcast.Expires <= sim.CurrentTime && apl.unit.ChanneledDot == nil {
		if apl.idleFrom == NeverExpires {
			apl.idleFrom = sim.CurrentTime
		}
	} else {
		apl.idleFrom = NeverExpires
	}
}

func (apl *APLRotation) inputDelayHoldsAction(sim *Simulation, action *APLAction) bool {
	if !action.delayKnown {
		action.delayKnown = true
		if len(action.impl.GetInnerActions()) == 0 {
			for _, spell := range action.GetAllSpells() {
				if spell.DefaultCast.GCD > 0 {
					action.delaySpell = spell
					break
				}
			}
		}
	}
	if action.delaySpell == nil || !apl.inLoop {
		return false
	}
	return apl.InputDelayHolds(sim, action.delaySpell)
}

// startLook marks a look at or after the end of an Input Delay: it acts without a further delay.
func (apl *APLRotation) startLook(sim *Simulation) {
	apl.reacting = apl.reactAt > 0 && sim.CurrentTime >= apl.reactAt
}

// endLook clears a finished Input Delay, and returns when the rotation should look next while
// the GCD is free: at the end of a delay it started, or 0 for the usual idle poll.
func (apl *APLRotation) endLook(sim *Simulation) time.Duration {
	if apl.reacting {
		apl.reacting = false
		if apl.reactAt <= sim.CurrentTime {
			apl.reactAt = 0
		}
	}
	if apl.reactAt > sim.CurrentTime {
		return apl.reactAt
	}
	return 0
}

// The client's view of auras: an aura gain or stack change reaches the client one Ping after the
// server makes it, so while the Input Delay runs, APL aura reads see it that much later (a proc
// press is then the event + Ping + Input Delay; Warmane raid logs: Death Knights press Howling
// Blast for Rime ~70 ms later than at a GCD end). Changes made by actions of the current look (the
// unit's own casts) are seen at once, so a rotation never casts again what it just cast, and so are
// changes made by the unit's own spell effects rather than by a proc (Arcane Blast's stacks, Slice
// and Dice): the player knows what their own spells do. Fades are seen at once: the client counts
// its own timers down.

// ownEffectsKnownTo is the unit whose client knows an aura change made now without waiting for the
// server: the caster whose own spell effects are running, unless a proc handler made the change.
func (sim *Simulation) ownEffectsKnownTo() *Unit {
	if sim.procDepth > 0 {
		return nil
	}
	return sim.ownEffectsUnit
}

// auraGainHidden reports whether the aura is active but its gain hasn't reached the client yet.
func (rot *APLRotation) auraGainHidden(sim *Simulation, aura *Aura) bool {
	if aura == nil || !aura.IsActive() || aura.gainKnownTo == rot.unit || !rot.unit.InputDelayOn(sim) {
		return false
	}
	// The player starts the fight knowing what they have up (prepull casts, forms and buffs set
	// up before the pull), so only gains after the pull wait for the server.
	ping := sim.Ping()
	return ping > 0 && aura.startTime > 0 && sim.CurrentTime-aura.startTime < ping && aura.gainSerial <= rot.lookSerial
}

// auraSeenActive is Aura Is Active as the client sees it.
func (rot *APLRotation) auraSeenActive(sim *Simulation, aura *Aura) bool {
	return aura.IsActive() && !rot.auraGainHidden(sim, aura)
}

// auraSeenStacks is the aura's stack count as the client sees it.
func (rot *APLRotation) auraSeenStacks(sim *Simulation, aura *Aura) int32 {
	if !aura.IsActive() || rot.auraGainHidden(sim, aura) {
		return 0
	}
	if rot.unit.InputDelayOn(sim) && aura.stacksKnownTo != rot.unit && aura.stacksChangedAt > 0 && aura.stacksChangedAt > aura.startTime && aura.stacksSerial <= rot.lookSerial &&
		sim.CurrentTime-aura.stacksChangedAt < sim.Ping() {
		return aura.stacksBefore
	}
	return aura.GetStacks()
}

// wakeWhenSeen makes the rotation look again once the client sees a gain or stack change of the
// aura (one Ping after it), so a condition waiting for it turns true on time.
func (rot *APLRotation) wakeWhenSeen(aura *Aura) {
	if aura == nil {
		return
	}
	if rot.seenWakeAuras == nil {
		rot.seenWakeAuras = make(map[*Aura]bool)
	}
	if rot.seenWakeAuras[aura] {
		return
	}
	rot.seenWakeAuras[aura] = true
	wake := func(sim *Simulation) {
		if sim.CurrentTime < 0 || sim.Ping() <= 0 || !rot.unit.InputDelayOn(sim) {
			return
		}
		StartDelayedAction(sim, DelayedActionOptions{
			DoAt:     sim.CurrentTime + sim.Ping(),
			Priority: ActionPriorityGCD,
			OnAction: func(sim *Simulation) {
				if aura.IsActive() && !sim.Options.Interactive {
					rot.DoNextAction(sim)
				}
			},
		})
	}
	aura.ApplyOnGain(func(_ *Aura, sim *Simulation) { wake(sim) })
	if aura.MaxStacks > 0 {
		aura.ApplyOnStacksChange(func(_ *Aura, sim *Simulation, oldStacks, newStacks int32) {
			if newStacks > 0 && oldStacks > 0 {
				wake(sim)
			}
		})
	}
}

// A resource gain the client only learns about from the server (not the regen it predicts).
type serverGain struct {
	at     time.Duration
	amount float64
}

// noteServerGain records a gain of Energy, Rage or Runic Power from the server (an energize, rage
// from a hit, runic power from a strike), for the Input Delay. Gains older than one Ping are
// dropped: the client knows them.
func (unit *Unit) noteServerGain(sim *Simulation, gains *[]serverGain, amount float64) {
	if amount <= 0 || sim.CurrentTime < 0 || !unit.InputDelayOn(sim) {
		return
	}
	cut := sim.CurrentTime - sim.Ping()
	kept := (*gains)[:0]
	for _, g := range *gains {
		if g.at > cut {
			kept = append(kept, g)
		}
	}
	*gains = append(kept, serverGain{at: sim.CurrentTime, amount: amount})
}

// clientSeesCastableAt is when the client can know the spell is castable: now, or one Ping after
// the most recent server event it needs (a resource gain the spell couldn't pay for without, or a
// proc checked by ServerEventChecks).
func (unit *Unit) clientSeesCastableAt(sim *Simulation, spell *Spell) time.Duration {
	ping := sim.Ping()
	if ping <= 0 {
		return sim.CurrentTime
	}
	seen := sim.CurrentTime
	cost := spell.ApplyCostModifiers(spell.DefaultCast.Cost)
	switch spell.Cost.(type) {
	case *EnergyCost:
		if at, ok := enablingGain(unit.serverEnergyGains, unit.CurrentEnergy(), cost, sim.CurrentTime-ping); ok {
			seen = max(seen, at+ping)
		}
	case *RageCost:
		if at, ok := enablingGain(unit.serverRageGains, unit.CurrentRage(), cost, sim.CurrentTime-ping); ok {
			seen = max(seen, at+ping)
		}
	case *RuneCostImpl:
		if rp := spell.Cost.(*RuneCostImpl).RunicPowerCost; rp > 0 {
			if at, ok := enablingGain(unit.serverRunicPowerGains, unit.CurrentRunicPower(), rp, sim.CurrentTime-ping); ok {
				seen = max(seen, at+ping)
			}
		}
	}
	for _, check := range unit.ServerEventChecks {
		if at, ok := check(sim, spell); ok && at > sim.CurrentTime-ping {
			seen = max(seen, at+ping)
		}
	}
	return seen
}

// enablingGain finds the gain after `since` that made `cost` affordable: taking the newest gains
// away one by one, the one without which `current` no longer covers the cost.
func enablingGain(gains []serverGain, current float64, cost float64, since time.Duration) (time.Duration, bool) {
	for i := len(gains) - 1; i >= 0 && gains[i].at > since; i-- {
		current -= gains[i].amount
		if current < cost-1e-9 {
			return gains[i].at, true
		}
	}
	return 0, false
}

type APLValueInputDelay struct {
	DefaultAPLValueImpl
	unit *Unit
}

func (rot *APLRotation) newValueInputDelay(_ *proto.APLValueInputDelay) APLValue {
	return &APLValueInputDelay{unit: rot.unit}
}
func (value *APLValueInputDelay) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeDuration
}

// The average Input Delay, or 0 while the Input Delay doesn't run.
func (value *APLValueInputDelay) GetDuration(sim *Simulation) time.Duration {
	if !value.unit.InputDelayOn(sim) {
		return 0
	}
	return value.unit.InputDelay
}
func (value *APLValueInputDelay) String() string {
	return "Input Delay()"
}
