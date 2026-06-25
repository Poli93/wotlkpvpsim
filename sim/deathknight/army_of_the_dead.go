package deathknight

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// On the server, army ghouls burrow up and path to their target before they
// engage. Measured at ~5s from combat logs, during which the ghoul deals no
// damage. This delay counts against the ghoul's 40s lifetime (so each ghoul is
// only active for ~35s). Without it the sim front-loads ~5s of ghoul damage per
// ghoul that doesn't happen in-game.
const armyGhoulSpawnDelay = time.Second * 5

func (dk *Deathknight) registerArmyOfTheDeadCD() {
	var ghoulIndex = 0
	aotdAura := dk.RegisterAura(core.Aura{
		Label:    "Army of the Dead",
		ActionID: core.ActionID{SpellID: 42650},
		Duration: time.Millisecond * 500 * 8,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if sim.CurrentTime >= 0 {
				dk.AutoAttacks.CancelAutoSwing(sim)
			}
			dk.CancelGCDTimer(sim)

			ghoulIndex = 0
			core.StartPeriodicAction(sim, core.PeriodicActionOptions{
				NumTicks: 8,
				Period:   time.Millisecond * 500,
				OnAction: func(sim *core.Simulation) {
					ghoul := dk.ArmyGhoul[ghoulIndex]
					ghoul.EnableWithTimeout(sim, ghoul, time.Second*40)

					// Hold off auto-attacks and Claw until the ghoul has emerged
					// and pathed to the target (see armyGhoulSpawnDelay).
					ghoul.SetGCDTimer(sim, sim.CurrentTime+armyGhoulSpawnDelay)
					ghoul.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime+armyGhoulSpawnDelay, false)

					ghoulIndex++
				},
				CleanUp: func(sim *core.Simulation) {
					aura.Deactivate(sim)
				},
			})
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			if sim.CurrentTime >= 0 {
				dk.AutoAttacks.EnableAutoSwing(sim)
			}
			dk.SetGCDTimer(sim, sim.CurrentTime)
		},
	})

	dk.ArmyOfTheDead = dk.RegisterSpell(core.SpellConfig{
		ActionID: core.ActionID{SpellID: 42650},
		Flags:    core.SpellFlagAPL,

		RuneCost: core.RuneCostOptions{
			BloodRuneCost:  1,
			FrostRuneCost:  1,
			UnholyRuneCost: 1,
			RunicPowerGain: 15,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    dk.NewTimer(),
				Duration: time.Minute*10 - time.Minute*2*time.Duration(dk.Talents.NightOfTheDead),
			},
		},

		ApplyEffects: func(sim *core.Simulation, unit *core.Unit, spell *core.Spell) {
			aotdAura.Activate(sim)
		},
	})
}
