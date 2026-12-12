package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// registerLayOnHandsSpell is rank 5 (48788), opened to any friendly target: it
// heals for the paladin's max health through the target's healing taken only, can't crit, and gives 1950 mana
// (twice with Glyph of Divinity). On the paladin himself it puts up Forbearance and the Avenging Wrath marker,
// the same lockouts Divine Protection checks.
func (paladin *Paladin) registerLayOnHandsSpell() {
	actionID := core.ActionID{SpellID: 48788}
	manaMetrics := paladin.NewManaMetrics(actionID)
	mana := 1950 * core.TernaryFloat64(paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfDivinity), 2, 1)

	// Divine Protection's and Avenging Wrath's shared cooldown stands in for the 30 s Avenging Wrath marker
	marker := paladin.GetMutualLockoutDPAW()

	cd := time.Minute*20 -
		core.TernaryDuration(paladin.HasMinorGlyph(proto.PaladinMinorGlyph_GlyphOfLayOnHands), time.Minute*5, 0) -
		time.Minute*2*time.Duration(paladin.Talents.ImprovedLayOnHands)

	// Improved Lay on Hands: 10% less physical damage taken a point for 15 s on the healed unit
	var physicalCut core.AuraArray
	if rank := paladin.Talents.ImprovedLayOnHands; rank > 0 {
		multiplier := []float64{1, 0.9, 0.8}[rank]
		physicalCut = paladin.NewAllyAuraArray(func(unit *core.Unit) *core.Aura {
			return unit.GetOrRegisterAura(core.Aura{
				Label:    "Improved Lay on Hands-" + paladin.Label,
				ActionID: core.ActionID{SpellID: []int32{0, 20233, 20236}[rank]},
				Duration: time.Second * 15,
				OnGain: func(aura *core.Aura, sim *core.Simulation) {
					aura.Unit.PseudoStats.SchoolDamageTakenMultiplier[stats.SchoolIndexPhysical] *= multiplier
				},
				OnExpire: func(aura *core.Aura, sim *core.Simulation) {
					aura.Unit.PseudoStats.SchoolDamageTakenMultiplier[stats.SchoolIndexPhysical] /= multiplier
				},
			})
		})
	}

	paladin.LayOnHands = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagAPL | core.SpellFlagHelpful | core.SpellFlagIgnoreAttackerModifiers,

		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    paladin.NewTimer(),
				Duration: cd,
			},
		},
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return target != &paladin.Unit || (!paladin.ForbearanceAura.IsActive() && marker.IsReady(sim))
		},

		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: 0.5,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			result := spell.CalcHealing(sim, target, paladin.MaxHealth(), spell.OutcomeAlwaysHit)
			heal := beforeHealingTaken(spell, target, result.Damage)
			spell.DealHealing(sim, result)
			if target == &paladin.Unit {
				// the mana another target gets isn't modelled
				paladin.AddMana(sim, mana, manaMetrics)
			}
			paladin.copyToBeacon(sim, target, paladin.beacon.other, heal)
			if physicalCut != nil {
				physicalCut.Get(target).Activate(sim)
			}
			if target == &paladin.Unit {
				paladin.ForbearanceAura.Activate(sim)
				marker.Set(sim.CurrentTime + 30*time.Second)
			}
		},
	})
}
