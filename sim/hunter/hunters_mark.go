package hunter

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// Hunter's Mark (53338): 5 min debuff, 2% base mana (Improved Hunter's Mark takes
// 33/66/100% off), 1.5 sec GCD. "Use Hunter's Mark" has it up from the start without
// spending a GCD; the rotation recasts it once it fades on fights longer than 5 min.
func (hunter *Hunter) registerHuntersMarkSpell() {
	hunter.HuntersMarkAura = core.HuntersMarkAura(hunter.CurrentTarget, hunter.Talents.ImprovedHuntersMark,
		hunter.HasMajorGlyph(proto.HunterMajorGlyph_GlyphOfHuntersMark))

	hunter.HuntersMark = hunter.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 53338},
		SpellSchool: core.SpellSchoolArcane,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.02,
			Multiplier: 1 - []float64{0, .33, .66, 1}[hunter.Talents.ImprovedHuntersMark],
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true, // Hunter GCD is locked at 1.5s
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
			hunter.HuntersMarkAura.Activate(sim)
		},
	})

	if hunter.Options.UseHuntersMark {
		// Marked before the pull: up from the start of the iteration, before any prepull
		// action or the pet's first attack.
		onReset := hunter.HuntersMarkAura.OnReset
		hunter.HuntersMarkAura.OnReset = func(aura *core.Aura, sim *core.Simulation) {
			if onReset != nil {
				onReset(aura, sim)
			}
			aura.Activate(sim)
		}
	}
}
