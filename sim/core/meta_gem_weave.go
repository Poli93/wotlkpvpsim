package core

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// MetaGemWeave models "meta gem weaving": the helm's meta gem (the main meta, e.g. Relentless
// Earthsiege) is replaced by a proc meta (the weave gem, e.g. Thundering Skyflare) whenever the
// proc's ICD is ready, and re-socketed as soon as the weave gem procs.
//
// Warmane behavior this relies on:
//   - socketing destroys the old gem, costs no GCD and doesn't reset the swing timer,
//   - the proc buff survives the gem being removed,
//   - the proc ICD is bound to the player, so it persists across re-sockets.
//
// Swapping back to the main meta on proc is always automatic (addon driven). Without a Meta Gem
// Swap APL action, weaving is fully automatic: the weave gem is socketed just before the pull (no
// earlier than its proc buff would still last into combat, see reset) and goes back in whenever
// its ICD is ready. Once the APL uses that action, the APL owns the
// swap-in: the fight starts with the main meta (a prepull swap pulls with the weave gem), and
// the weave gem only goes in via the action, which lets players weave only in the opener,
// during Bloodlust, in execute, etc.
type MetaGemWeave struct {
	character *Character

	enabled   bool
	socketIdx int
	mainGem   Gem
	weaveGem  Gem

	// Delay before each automatic swap (0 == addon-automated weaving).
	reactionTime time.Duration

	// Set when the APL contains a Meta Gem Swap action; disables the automatic swap-in and the
	// automatic pull with the weave gem.
	aplControlled bool

	weaveSocketed bool

	procs map[int32]*metaGemProc

	// Crit multipliers are baked into every spell at construction with the crit-damage meta
	// active. critAlts maps each such value to its value without the meta, so crits can drop
	// the bonus while the crit meta isn't socketed (see Spell.EffectiveCritMultiplier).
	critAlts          map[float64]metaCritAlt
	critDamageActive  bool
	critHealingActive bool

	swapInAction   *PendingAction
	swapBackAction *PendingAction
}

type metaGemProc struct {
	passiveAura *Aura
	icd         *Cooldown
	// How long the proc's buff lasts (0 for instant effects like mana or heals).
	buffDuration time.Duration
}

type metaCritAlt struct {
	off     float64
	healing bool
}

// Meta gems whose effect is +3% crit damage, applied in calculateCritMultiplier.
func isCritDamageMeta(gemID int32) bool {
	switch gemID {
	case 34220, 32409, 41285, 41398:
		return true
	}
	return false
}

// Meta gems whose effect is +3% crit healing, applied in calculateHealingCritMultiplier.
func isCritHealingMeta(gemID int32) bool {
	return gemID == 41376
}

// Proc meta gems that support weaving (they call RegisterMetaGemProc / OnMetaGemProc).
func isWeaveableProcMeta(gemID int32) bool {
	switch gemID {
	case 25893, 25901, 32410, 41385, 41400, 41401:
		return true
	}
	return false
}

// A main meta can only be woven out if its effect can be toggled mid-fight: plain stats, a crit
// meta, or a proc meta. Static multipliers (e.g. Ember's +2% Int) are applied once at setup.
func isWeaveableMainMeta(gemID int32) bool {
	if _, hasEffect := itemEffects[gemID]; !hasEffect {
		return true
	}
	return isCritDamageMeta(gemID) || isCritHealingMeta(gemID) || isWeaveableProcMeta(gemID)
}

func (character *Character) enableMetaGemWeave(config *proto.MetaGemWeave) {
	if config == nil || !config.Enabled || config.GemId == 0 || !isWeaveableProcMeta(config.GemId) {
		return
	}

	weaveGem, ok := GemsByID()[config.GemId]
	if !ok {
		return
	}

	head := character.Equipment[proto.ItemSlot_ItemSlotHead]
	socketIdx := slices.Index(head.GemSockets, proto.GemColor_GemColorMeta)
	if socketIdx == -1 {
		return
	}

	var mainGem Gem
	if socketIdx < len(head.Gems) {
		mainGem = head.Gems[socketIdx]
	}
	// An empty meta socket has nothing to swap back to.
	if mainGem.ID == 0 || mainGem.ID == weaveGem.ID || !isWeaveableMainMeta(mainGem.ID) {
		return
	}

	character.MetaGemWeave = MetaGemWeave{
		character:         character,
		enabled:           true,
		socketIdx:         socketIdx,
		mainGem:           mainGem,
		weaveGem:          weaveGem,
		reactionTime:      max(0, time.Duration(config.ReactionTimeMs)*time.Millisecond),
		procs:             map[int32]*metaGemProc{},
		critAlts:          map[float64]metaCritAlt{},
		critDamageActive:  isCritDamageMeta(mainGem.ID),
		critHealingActive: isCritHealingMeta(mainGem.ID),
	}
}

func (mgw *MetaGemWeave) initialize(character *Character) {
	mgw.character = character
	if mgw.enabled {
		character.Unit.metaGemWeave = mgw
	}
}

// finalizeSetup runs after all item effects are applied. The weave gem must have registered its
// proc, otherwise there is nothing to time the swaps around.
func (mgw *MetaGemWeave) finalizeSetup() {
	if mgw.enabled && mgw.procs[mgw.weaveGem.ID] == nil {
		mgw.enabled = false
		mgw.character.Unit.metaGemWeave = nil
	}
}

func (mgw *MetaGemWeave) IsEnabled() bool {
	return mgw.enabled
}

func (mgw *MetaGemWeave) IsWeaveSocketed() bool {
	return mgw.weaveSocketed
}

// swapDelay is how long after the proc (or the ICD running out) an automatic swap goes through: the
// reaction time, plus the Ping while the Warmane Input Delay runs. The addon only learns about the
// proc from the server's packet, and its ICD timer starts from the proc it saw, so both swaps come
// one round trip late, like an idol swap with a shapeshift.
// TODO (input-delay-plan.md section 8): measure meta gem weaving in game (sniff a Relentless <->
// Thundering weave) to learn how the ping affects its timing, if at all.
func (mgw *MetaGemWeave) swapDelay(sim *Simulation) time.Duration {
	if mgw.character != nil && mgw.character.InputDelayOn(sim) {
		return mgw.reactionTime + sim.Ping()
	}
	return mgw.reactionTime
}

// weaveReadyAt is when the weave gem may be socketed again: its proc ICD plus the swap delay.
// Before the first proc of the iteration it is ready right away.
func (mgw *MetaGemWeave) weaveReadyAt(sim *Simulation) time.Duration {
	proc := mgw.procs[mgw.weaveGem.ID]
	if proc == nil || proc.icd == nil || proc.icd.ReadyAt() <= 0 {
		return -NeverExpires
	}
	return proc.icd.ReadyAt() + mgw.swapDelay(sim)
}

// WeaveReady reports whether the weave gem may be socketed now.
func (mgw *MetaGemWeave) WeaveReady(sim *Simulation) bool {
	return mgw.weaveReadyAt(sim) <= sim.CurrentTime
}

// involvesCritMeta reports whether weaving moves a crit-damage (or crit-healing) meta in and out
// of the helm, i.e. whether crit multipliers need a toggleable value.
func (mgw *MetaGemWeave) involvesCritMeta(isCritMeta func(int32) bool) bool {
	return mgw.enabled && (isCritMeta(mgw.mainGem.ID) || isCritMeta(mgw.weaveGem.ID))
}

func (mgw *MetaGemWeave) recordCritAlt(on float64, off float64, healing bool) {
	if prev, ok := mgw.critAlts[on]; ok && (prev.off != off || prev.healing != healing) {
		// Two different crit formulas produced the same value; we can't tell them apart, so
		// leave that value alone rather than guess.
		mgw.critAlts[on] = metaCritAlt{off: on, healing: healing}
		return
	}
	mgw.critAlts[on] = metaCritAlt{off: off, healing: healing}
}

func (mgw *MetaGemWeave) adjustCritMultiplier(critMultiplier float64) float64 {
	alt, ok := mgw.critAlts[critMultiplier]
	if !ok {
		return critMultiplier
	}
	if alt.healing {
		if mgw.critHealingActive {
			return critMultiplier
		}
	} else if mgw.critDamageActive {
		return critMultiplier
	}
	return alt.off
}

// RegisterMetaGemProc registers a proc meta's always-on trigger aura and ICD, so weaving can turn
// the trigger on/off as the gem is socketed/removed and time its swaps around the ICD. Proc metas
// must also call OnMetaGemProc from their proc handler. procAura is the buff the proc grants, or
// nil for an instant effect.
func (character *Character) RegisterMetaGemProc(gemID int32, passiveAura *Aura, icd *Cooldown, procAura *Aura) {
	mgw := &character.MetaGemWeave
	if !mgw.enabled || (gemID != mgw.mainGem.ID && gemID != mgw.weaveGem.ID) {
		return
	}
	proc := &metaGemProc{passiveAura: passiveAura, icd: icd}
	if procAura != nil {
		proc.buffDuration = procAura.Duration
	}
	mgw.procs[gemID] = proc
}

// OnMetaGemProc schedules the swap back to the main meta (and, unless the APL controls weaving,
// the next swap-in once the ICD is ready again) when the woven-in gem procs.
func (character *Character) OnMetaGemProc(sim *Simulation, gemID int32) {
	mgw := &character.MetaGemWeave
	if !mgw.enabled || !mgw.weaveSocketed || gemID != mgw.weaveGem.ID {
		return
	}

	// Always go through a pending action (even with no delay): we're inside the trigger aura's
	// own callback, which shouldn't be deactivated mid-dispatch.
	mgw.swapBackAction = mgw.scheduleSwap(sim, sim.CurrentTime+mgw.swapDelay(sim), false, mgw.swapBackAction)

	swapInAt := max(mgw.weaveReadyAt(sim), sim.CurrentTime+mgw.swapDelay(sim))
	if !mgw.aplControlled {
		mgw.swapInAction = mgw.scheduleSwap(sim, swapInAt, true, mgw.swapInAction)
		return
	}

	// The APL decides, but re-run it the moment weaving is possible again instead of waiting
	// for the next GCD, so a ready Meta Gem Swap(Weave) isn't delayed by up to a GCD.
	if mgw.swapInAction != nil {
		mgw.swapInAction.Cancel(sim)
	}
	mgw.swapInAction = &PendingAction{
		NextActionAt: swapInAt,
		Priority:     ActionPriorityLow,
		OnAction: func(sim *Simulation) {
			if rotation := mgw.character.Rotation; rotation != nil && !sim.Options.Interactive {
				rotation.DoNextAction(sim)
			}
		},
	}
	sim.AddPendingAction(mgw.swapInAction)
}

func (mgw *MetaGemWeave) scheduleSwap(sim *Simulation, at time.Duration, weave bool, previous *PendingAction) *PendingAction {
	if previous != nil {
		previous.Cancel(sim)
	}
	pa := &PendingAction{
		NextActionAt: at,
		Priority:     ActionPriorityAuto,
		OnAction: func(sim *Simulation) {
			mgw.socket(sim, weave)
		},
	}
	sim.AddPendingAction(pa)
	return pa
}

// socket puts the weave gem (weave == true) or the main meta into the helm's meta socket, and
// shows the swap on the timeline.
func (mgw *MetaGemWeave) socket(sim *Simulation, weave bool) {
	if !mgw.enabled || mgw.weaveSocketed == weave {
		return
	}
	newGem := mgw.setSocket(sim, weave)

	// Emit a pseudo-cast with the new gem's icon so each in-combat swap shows on the timeline.
	if sim.Log != nil {
		character := mgw.character
		character.Log(sim, "Meta Gem Swap: socketed %s", newGem.Name)
		markerID := ActionID{ItemID: newGem.ID}
		character.Log(sim, "Casting %s (Cost = %0.03f, Cast Time = %s, Effective Time = %s)", markerID, 0.0, time.Duration(0), time.Duration(0))
		character.Log(sim, "Completed cast %s", markerID)
	}
}

// setSocket swaps the gem, its stats, crit bonus and proc trigger, and returns the new gem.
func (mgw *MetaGemWeave) setSocket(sim *Simulation, weave bool) Gem {
	character := mgw.character
	oldGem, newGem := mgw.mainGem, mgw.weaveGem
	if !weave {
		oldGem, newGem = newGem, oldGem
	}

	// Copy the gems so we never mutate a slice shared with the gear the character was built from.
	head := &character.Equipment[proto.ItemSlot_ItemSlotHead]
	gems := slices.Clone(head.Gems)
	for len(gems) <= mgw.socketIdx {
		gems = append(gems, Gem{})
	}
	gems[mgw.socketIdx] = newGem
	head.Gems = gems
	mgw.weaveSocketed = weave

	character.AddStatsDynamic(sim, newGem.Stats.Subtract(oldGem.Stats))

	mgw.critDamageActive = isCritDamageMeta(newGem.ID)
	mgw.critHealingActive = isCritHealingMeta(newGem.ID)

	// The removed gem's trigger stops; any buff it already granted stays (Warmane).
	if proc := mgw.procs[oldGem.ID]; proc != nil {
		proc.passiveAura.Deactivate(sim)
	}
	if proc := mgw.procs[newGem.ID]; proc != nil {
		proc.passiveAura.Activate(sim)
	}

	return newGem
}

// reset runs after the unit reset its stats to the main-meta gear and re-activated every
// permanent aura. Restore the main meta's state, then socket the weave gem for the pull.
func (mgw *MetaGemWeave) reset(sim *Simulation) {
	if !mgw.enabled {
		return
	}

	mgw.swapInAction = nil
	mgw.swapBackAction = nil

	head := &mgw.character.Equipment[proto.ItemSlot_ItemSlotHead]
	if mgw.weaveSocketed {
		gems := slices.Clone(head.Gems)
		gems[mgw.socketIdx] = mgw.mainGem
		head.Gems = gems
		mgw.weaveSocketed = false
	}
	mgw.critDamageActive = isCritDamageMeta(mgw.mainGem.ID)
	mgw.critHealingActive = isCritHealingMeta(mgw.mainGem.ID)
	if proc := mgw.procs[mgw.weaveGem.ID]; proc != nil {
		proc.passiveAura.Deactivate(sim)
	}

	// An APL that owns weaving pulls with the main meta, unless it swaps the weave gem in during
	// the prepull.
	if mgw.aplControlled {
		return
	}

	// Automatic weaving pulls with the weave gem, socketed only as close to the pull as its proc
	// buff lasts: earlier prepull casts (buffs, Life Tap, ...) can't waste the proc, while a
	// precast right before the pull can still proc it into combat. Instant effects (mana, heals)
	// are socketed at the pull itself.
	socketAt := -mgw.procs[mgw.weaveGem.ID].buffDuration
	if socketAt <= sim.Environment.PrepullStartTime() {
		// Nothing happens before then: start socketed (pre-pull state, no timeline marker).
		mgw.setSocket(sim, true)
		return
	}
	mgw.swapInAction = &PendingAction{
		NextActionAt: socketAt,
		Priority:     ActionPriorityPrePull,
		OnAction: func(sim *Simulation) {
			mgw.socket(sim, true)
		},
	}
	sim.AddPendingAction(mgw.swapInAction)
}
