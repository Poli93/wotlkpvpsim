package druid

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// This is 'fake' because it doesnt actually account for any actual buff updating
// this is only used as a 'clearcast fisher' spell
func (druid *Druid) registerFakeNG() {
	baseCost := 0

	druid.NaturesGrasp = druid.RegisterSpell(Humanoid|Moonkin|Tree|Cat|Bear, core.SpellConfig{
		ActionID: core.ActionID{SpellID: 53312},
		Flags:    SpellFlagOmenTrigger | core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   baseCost,
			Multiplier: 1,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},
		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			//druid.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime, false) // GoTW doesn't reset swing on warmane
			spell.CalcAndDealOutcome(sim, target, spell.OutcomeAlwaysHit)
			//spell.CalcOutcome(sim, target, spell.OutcomeAlwaysHit)

		},
	})
}
