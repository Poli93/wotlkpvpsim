package core

import "time"

// What the log last said about a weapon's swing timer.
type loggedSwingTimer struct {
	isLogged bool
	swingAt  time.Duration
	duration time.Duration
}

// logSwingTimers writes the players' swing timers that moved since the last call to the log. A timer moves for many
// reasons (a swing, haste, a reset, a weapon swap, parry haste), so this looks at the timers after each step of the sim
// instead of at each of those places. The Replay tab reads these lines.
func (sim *Simulation) logSwingTimers() {
	for _, unit := range sim.Raid.AllPlayerUnits {
		aa := &unit.AutoAttacks
		aa.mh.logSwingTimer(sim, "Main-hand")
		aa.oh.logSwingTimer(sim, "Off-hand")
		aa.ranged.logSwingTimer(sim, "Ranged")
	}
}

func (wa *WeaponAttack) logSwingTimer(sim *Simulation, name string) {
	// A weapon that never gets to swing (a hunter's melee weapon at range) has no timer worth showing.
	if (!wa.enabled && !wa.loggedTimer.isLogged) || wa.swingAt == NeverExpires {
		return
	}
	timer := loggedSwingTimer{isLogged: true, swingAt: wa.swingAt, duration: wa.curSwingDuration}
	if timer == wa.loggedTimer {
		return
	}
	wa.loggedTimer = timer
	wa.unit.Log(sim, "[DEBUG] %s swing timer: next at %0.3f, every %0.3fs", name, timer.swingAt.Seconds(), timer.duration.Seconds())
}
