package core

// Targets that come and go during the fight, e.g. the Val'kyrs of the Lich King's Phase 2.
//
// Encounter.Targets and TargetUnits always hold every target of the encounter: use them to register
// something per target. ActiveTargetUnits holds the ones that can be hit right now: use it in the effect
// of anything that hits or counts enemies. A target is off that list in one of two ways:
//
//   - Gone (Leave, StartAbsent): dead, flown away or not there yet. Nothing hits it, its debuffs are
//     dropped, and casts and channels on it stop.
//   - Out of reach (SetInReach): still fighting, only too far away. AoE and cleaves miss it, but debuffs
//     and DoTs on it keep going, and what was already flying at it still lands.
//
// Whoever had it as current target moves to the first active one.

// GetNumActiveTargets returns how many targets can be hit right now.
func (env *Environment) GetNumActiveTargets() int32 {
	return int32(len(env.Encounter.ActiveTargetUnits))
}

// RegisterOnTargetAppear adds an effect to run each time a target appears during the fight, for effects
// that cover every enemy nearby (e.g. a totem's debuff).
func (env *Environment) RegisterOnTargetAppear(onAppear func(sim *Simulation, target *Unit)) {
	env.Encounter.onTargetAppear = append(env.Encounter.onTargetAppear, onAppear)
}

// isGoneTarget reports whether the unit is a target that is dead or not there. Out of reach is not gone.
func (unit *Unit) isGoneTarget() bool {
	return unit.Type == EnemyUnit && !unit.enabled
}

// isInactiveTarget reports whether the unit is a target that can't be hit right now.
func (sim *Simulation) isInactiveTarget(unit *Unit) bool {
	return unit.Type == EnemyUnit && !sim.Encounter.Targets[unit.Index].IsActive()
}

// IsActive reports whether the target can be hit right now.
func (target *Target) IsActive() bool {
	return target.enabled && !target.outOfReach
}

func (encounter *Encounter) updateActiveTargets() {
	encounter.ActiveTargetUnits = encounter.ActiveTargetUnits[:0]
	for _, target := range encounter.Targets {
		if target.IsActive() {
			encounter.ActiveTargetUnits = append(encounter.ActiveTargetUnits, &target.Unit)
		}
	}
	encounter.updateAOECapMultiplier()
}

// StartAbsent makes a target not there when the fight starts. Only for the Reset of its AI.
func (target *Target) StartAbsent(sim *Simulation) {
	target.enabled = false
	target.CancelGCDTimer(sim)
	target.Env.Encounter.updateActiveTargets()
}

// Appear brings in a target that was gone, without any debuffs but the permanent ones of the raid settings.
func (target *Target) Appear(sim *Simulation) {
	if target.enabled {
		return
	}
	encounter := &sim.Encounter
	target.expireDebuffs(sim) // whatever landed on it since it left
	target.enabled = true
	target.outOfReach = false
	encounter.updateActiveTargets()

	if sim.Log != nil {
		target.Log(sim, "Appeared")
	}
	target.AutoAttacks.EnableAutoSwing(sim)
	target.SetGCDTimer(sim, sim.CurrentTime)
	for _, onAppear := range encounter.onTargetAppear {
		onAppear(sim, &target.Unit)
	}
}

// Leave takes a target out of the fight. The last active target can't leave.
func (target *Target) Leave(sim *Simulation) {
	if !target.enabled {
		return
	}
	target.checkNotLastActive()
	encounter := &sim.Encounter

	// First, so that nothing the debuffs do when they fall off can hit it.
	target.enabled = false
	target.outOfReach = false
	encounter.updateActiveTargets()

	if sim.Log != nil {
		target.Log(sim, "Left")
	}
	target.AutoAttacks.CancelAutoSwing(sim)
	target.CancelGCDTimer(sim)

	for _, unit := range sim.Raid.AllUnits {
		if channel := unit.ChanneledDot; channel != nil && channel.Unit == &target.Unit {
			channel.Cancel(sim)
			if unit.GCD.IsReady(sim) {
				unit.WaitUntil(sim, sim.CurrentTime+unit.channelClipDelay(sim))
			}
		}
		if unit.Hardcast.Target == &target.Unit {
			unit.cancelHardcast(sim)
		}
		unit.loseComboPointsOn(sim, &target.Unit)
	}
	target.expireDebuffs(sim)
	encounter.moveRaidOff(sim, target)
}

// SetInReach moves a target that is still fighting in or out of reach of the raid. The last active target
// can't get out of reach. Its tank stays on it.
func (target *Target) SetInReach(sim *Simulation, inReach bool) {
	if !target.enabled || target.outOfReach == !inReach {
		return
	}
	if !inReach {
		target.checkNotLastActive()
	}
	target.outOfReach = !inReach
	sim.Encounter.updateActiveTargets()

	if inReach {
		if sim.Log != nil {
			target.Log(sim, "Back in reach")
		}
		return
	}
	if sim.Log != nil {
		target.Log(sim, "Out of reach")
	}
	sim.Encounter.moveRaidOff(sim, target)
}

func (target *Target) checkNotLastActive() {
	if target.IsActive() && len(target.Env.Encounter.ActiveTargetUnits) == 1 {
		panic(target.Label + " is the last active target, so it can't leave the fight")
	}
}

// FocusRaid makes the whole raid attack a target, except for the tank of another one.
func (encounter *Encounter) FocusRaid(sim *Simulation, target *Target) {
	for _, current := range encounter.Targets {
		if current != target {
			encounter.moveRaid(sim, current, &target.Unit)
		}
	}
}

// moveRaidOff sends the units attacking a target that is not active any more to the first active one.
func (encounter *Encounter) moveRaidOff(sim *Simulation, target *Target) {
	encounter.moveRaid(sim, target, encounter.ActiveTargetUnits[0])
}

func (encounter *Encounter) moveRaid(sim *Simulation, from *Target, to *Unit) {
	for _, unit := range sim.Raid.AllUnits {
		if unit.CurrentTarget != &from.Unit || (from.enabled && from.CurrentTarget == unit) {
			continue
		}
		unit.CurrentTarget = to
		if sim.Log != nil && unit.enabled {
			unit.Log(sim, "Changing target to %s", to.Label)
		}
	}
}

// moveRaidOffInactive is for the start of an iteration: units start on their default target, which may be
// one that is not there yet.
func (encounter *Encounter) moveRaidOffInactive(sim *Simulation) {
	if len(encounter.ActiveTargetUnits) == len(encounter.Targets) {
		return
	}
	for _, target := range encounter.Targets {
		if !target.IsActive() {
			encounter.moveRaidOff(sim, target)
		}
	}
}

// expireDebuffs removes every aura but the permanent ones (raid settings, the target's own mechanics).
func (target *Target) expireDebuffs(sim *Simulation) {
restart:
	for _, aura := range target.activeAuras {
		if aura.Duration != NeverExpires {
			aura.Deactivate(sim)
			goto restart // activeAuras have changed
		}
	}
}

// cancelHardcast interrupts the cast in progress: it costs nothing and does nothing.
func (unit *Unit) cancelHardcast(sim *Simulation) {
	hc := &unit.Hardcast
	castEnd := hc.Expires
	if castEnd <= sim.CurrentTime {
		return // done, or lands in this same moment
	}
	spell := hc.Spell
	if sim.Log != nil && !spell.Flags.Matches(SpellFlagNoLogs) {
		unit.Log(sim, "Interrupted cast %s", spell.ActionID)
	}

	hc.Expires = startingCDTime
	if unit.hardcastAction != nil && !unit.hardcastAction.consumed {
		unit.hardcastAction.Cancel(sim)
		unit.hardcastAction = nil
	}
	for _, cd := range []Cooldown{spell.CD, spell.SharedCD} {
		if cd.Timer != nil && cd.ReadyAt() == castEnd+cd.Duration {
			cd.Reset() // the cast committed it, and it only starts once the cast is done
		}
	}
	castStart := castEnd - spell.CurCast.CastTime
	unit.SetGCDTimer(sim, max(sim.CurrentTime, castStart+spell.CurCast.GCD))
}

func (eb *energyBar) loseComboPointsOn(sim *Simulation, target *Unit) {
	if eb.unit == nil || eb.comboTarget != target {
		return
	}
	if sim.Log != nil && eb.comboPoints > 0 {
		eb.unit.Log(sim, "Lost %d combo points on %s", eb.comboPoints, target.Label)
	}
	eb.comboPoints = 0
	eb.comboTarget = nil
}
