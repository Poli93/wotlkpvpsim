package druid

import (
	"github.com/wowsims/wotlk/sim/core"
	"time"
)

// This is 'fake' because it doesnt actually account for any actual buff updating
// this is only used as a 'clearcast fisher' spell
func (druid *Druid) registerFakeNG() {
	baseCost := 0.0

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
			CD: core.Cooldown{
				Timer:    druid.NewTimer(),
				Duration: time.Second * 60.0,
			},
		},
		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealOutcome(sim, target, spell.OutcomeAlwaysHit)
			//spell.CalcOutcome(sim, target, spell.OutcomeAlwaysHit)
			spell.ApplySplitThreat(sim, 78) // Warmane, x form multiplier

		},
	})
}
