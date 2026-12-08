package druid

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// registerTreeOfLife is the form (33891) and its raid aura (34123): +6% healing taken for every raid member. In the
// form Master Shapeshifter gives 2% healing done a point (48422, healingDonePct) and Improved Tree of Life 5% of
// spirit a point as healing power. The item armor part of Improved Tree of Life isn't modelled.
func (druid *Druid) registerTreeOfLife() {
	if !druid.Talents.TreeOfLife {
		return
	}
	startsInTree := druid.StartingForm.Matches(Tree)
	actionID := core.ActionID{SpellID: 33891}

	var raidAuras []*core.Aura
	for _, unit := range druid.Env.Raid.AllUnits {
		raidAuras = append(raidAuras, unit.RegisterAura(core.Aura{
			Label:    "Tree of Life " + druid.Label,
			ActionID: core.ActionID{SpellID: 34123},
			Duration: core.NeverExpires,
			OnReset: func(aura *core.Aura, sim *core.Simulation) {
				if startsInTree {
					aura.Activate(sim)
				}
			},
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				aura.Unit.PseudoStats.HealingTakenMultiplier *= 1.06
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				aura.Unit.PseudoStats.HealingTakenMultiplier /= 1.06
			},
		}))
	}

	var spiritDep *stats.StatDependency
	if druid.Talents.ImprovedTreeOfLife > 0 {
		spiritDep = druid.NewDynamicStatDependency(stats.Spirit, stats.SpellPower, 0.05*float64(druid.Talents.ImprovedTreeOfLife))
	}

	druid.TreeOfLifeAura = druid.RegisterAura(core.Aura{
		Label:    "Tree of Life",
		ActionID: actionID,
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			if startsInTree {
				aura.Activate(sim)
			}
		},
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			druid.form = Tree
			if spiritDep != nil {
				druid.EnableDynamicStatDep(sim, spiritDep)
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			if druid.form == Tree {
				druid.form = Humanoid
			}
			for _, raidAura := range raidAuras {
				raidAura.Deactivate(sim)
			}
			if spiritDep != nil {
				druid.DisableDynamicStatDep(sim, spiritDep)
			}
		},
	})

	druid.TreeOfLife = druid.RegisterSpell(Humanoid|Tree, core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagNoOnCastComplete | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.13,
			Multiplier: 1 - 0.1*float64(druid.Talents.NaturalShapeshifter),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		ExtraCastCondition: func(_ *core.Simulation, _ *core.Unit) bool {
			return !druid.TreeOfLifeAura.IsActive()
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
			druid.TreeOfLifeAura.Activate(sim)
			for _, raidAura := range raidAuras {
				raidAura.Activate(sim)
			}
		},
	})
}
