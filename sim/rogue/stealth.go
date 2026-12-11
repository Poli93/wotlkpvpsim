package rogue

import (
	"github.com/wowsims/wotlk/sim/core"
)

func (rogue *Rogue) registerStealthAura() {
	rogue.StealthAura = rogue.RegisterAura(core.Aura{
		Label:    "Stealth",
		ActionID: core.ActionID{SpellID: 1787},
		Duration: core.NeverExpires,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			// Stealth triggered auras
			if rogue.Talents.Overkill {
				rogue.OverkillAura.Activate(sim)
			}
			if rogue.Talents.MasterOfSubtlety > 0 {
				rogue.MasterOfSubtletyAura.Activate(sim)
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			// Refresh them so they last their full duration after Stealth fades
			if rogue.Talents.Overkill {
				rogue.OverkillAura.Deactivate(sim)
				rogue.OverkillAura.Activate(sim)
			}
			if rogue.Talents.MasterOfSubtlety > 0 {
				rogue.MasterOfSubtletyAura.Deactivate(sim)
				rogue.MasterOfSubtletyAura.Activate(sim)
			}
		},
		// Stealth breaks on damage taken (if not absorbed)
		// This may be desirable later, but not applicable currently
	})
}

// Stealth can only be entered out of combat, so the spell is a prepull action: it lets the
// rotation open with Garrote, Ambush, Cheap Shot or Premeditation at the pull. While the rogue
// is still stealthed at the pull, auto attacks stay off until the first ability breaks Stealth.
func (rogue *Rogue) registerStealthSpell() {
	rogue.Stealth = rogue.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 1784},
		SpellSchool: core.SpellSchoolPhysical,
		Flags:       core.SpellFlagAPL | core.SpellFlagNoOnCastComplete,

		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: 0,
			},
			IgnoreHaste: true,
		},
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return sim.CurrentTime < 0 && !rogue.StealthAura.IsActive()
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			rogue.AutoAttacks.HoldAtPull()
			rogue.StealthAura.Activate(sim)
		},
	})
}
