package deathknight

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// The temporary ghoul spawns with the same 4.5s self stun as army ghouls (Risen
// Ghoul Self Stun, 47466, see armyGhoulSpawnDelay). It counts against the ghoul's
// duration, so a ghoul raised at least this long before the pull is ready at 0s.
const raiseDeadGhoulSpawnDelay = 4500 * time.Millisecond

func (dk *Deathknight) registerRaiseDeadCD() {
	// If talented as permanent pet skip this spell
	if dk.Talents.MasterOfGhouls {
		return
	}

	// raise dead on Warmane does not start it's CD on cast, it is started when the Ghoul dies or despawns
	// https://github.com/ClassicWoWCommunity/mop-classic-bugs/issues/402
	raiseDeadCD := time.Minute*3 - time.Second*45*time.Duration(dk.Talents.NightOfTheDead)

	raiseDeadAura := dk.RegisterAura(core.Aura{
		Label:    "Raise Dead",
		ActionID: core.ActionID{SpellID: 46584},
		Duration: time.Minute * 1,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			dk.Ghoul.Pet.Enable(sim, dk.Ghoul)

			// Hold off auto-attacks and Claw until the ghoul has emerged.
			if readyAt := sim.CurrentTime + raiseDeadGhoulSpawnDelay; readyAt > 0 {
				dk.Ghoul.SetGCDTimer(sim, readyAt)
				dk.Ghoul.AutoAttacks.StopMeleeUntil(sim, readyAt, false)
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			dk.Ghoul.Pet.Disable(sim)
		},
	})

	// Start the cooldown when the ghoul is disabled. This fires on both despawn and Death pact sacrifice
	dk.Ghoul.OnPetDisable = func(sim *core.Simulation) {
		dk.RaiseDead.CD.Set(sim.CurrentTime + raiseDeadCD)
	}

	dk.RaiseDead = dk.RegisterSpell(core.SpellConfig{
		ActionID: core.ActionID{SpellID: 46584},
		Flags:    core.SpellFlagAPL,

		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    dk.NewTimer(),
				Duration: raiseDeadCD,
			},
		},

		ApplyEffects: func(sim *core.Simulation, unit *core.Unit, spell *core.Spell) {
			raiseDeadAura.Activate(sim)
		},
	})

	// TODO: Raise Dead should be used from the rotation in a smart way
	// adding it as a survival MCD with GCDs messes with rotation more then it helps
	// if !dk.Inputs.IsDps {
	// 	dk.AddMajorCooldown(core.MajorCooldown{
	// 		Spell: dk.RaiseDead,
	// 		Type:  core.CooldownTypeSurvival,
	// 		ShouldActivate: func(sim *core.Simulation, character *core.Character) bool {
	// 			return dk.CurrentHealthPercent() < 0.5 && sim.GetRemainingDuration() > 5*time.Second
	// 		},
	// 	})
	// }
}
