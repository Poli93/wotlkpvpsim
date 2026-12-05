package priest

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

const shadowfiendFirstSwingDelay = time.Millisecond * 25

func (priest *Priest) registerShadowfiendSpell() {
	if !priest.UseShadowfiend {
		return
	}

	actionID := core.ActionID{SpellID: 34433}

	// For timeline only
	priest.ShadowfiendAura = priest.RegisterAura(core.Aura{
		ActionID: actionID,
		Label:    "Shadowfiend",
		Duration: time.Second * 15.0,
	})

	priest.Shadowfiend = priest.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolShadow,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagAPL,

		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    priest.NewTimer(),
				Duration: time.Minute * time.Duration(5-priest.Talents.VeiledShadows),
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			pet := priest.ShadowfiendPet
			pet.EnableWithTimeout(sim, pet, time.Second*15.0)
			priest.ShadowfiendAura.Activate(sim)

			// On Warmane the first swing comes ~25 ms after the summon (logs: 23-29 ms, sniff: 16-32 ms), so the
			// 11th swing (+15.025 s) falls after the 15 s despawn: 10 swings per summon. Shadowcrawl is cast in the
			// same ms as that first swing, after it, so the first swing is unbuffed.
			pet.AutoAttacks.DelayMeleeBy(sim, shadowfiendFirstSwingDelay)
			pet.SetGCDTimer(sim, sim.CurrentTime+shadowfiendFirstSwingDelay)
		},
	})
}
