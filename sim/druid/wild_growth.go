package druid

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// Wild Growth. spell_dru_wild_growth and spell_dru_wild_growth_aura are the same in both cores.

func (druid *Druid) registerWildGrowthSpell() {
	if !druid.Talents.WildGrowth {
		return
	}
	er := druid.empoweredRejuvenation()
	periodic := druid.periodicHealMultiplier()
	maxTargets := 5 + core.TernaryInt(druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfWildGrowth), 1, 0)
	// T10's 2 piece: the bonus drops 30% slower. The script takes the cut off each time the amount is worked out,
	// a refresh included.
	t10Cut := core.TernaryFloat64(druid.HasSetBonus(ItemSetLasherweaveGarb, 2), 0.3, 0)
	decays := make([]float64, len(druid.Env.AllUnits))
	var targets []*core.Unit

	druid.WildGrowth = druid.RegisterSpell(healForms, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 53251},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | SpellFlagOmenTrigger,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.23,
			Multiplier: 1 - druid.hotCostReduction(),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    druid.NewTimer(),
				Duration: time.Second * 6,
			},
		},

		DamageMultiplier: 1,
		ThreatMultiplier: druid.healThreatMultiplier(),

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Wild Growth",
			},
			NumberOfTicks: 7,
			TickLength:    time.Second,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = float64(int32(druid.hotTick(dot.Spell, target, 206, 0.115*er, 0, periodic, druid.healingDonePct())))
				dot.SnapshotAttackerMultiplier = 1
				decay := 2.0
				if dot.IsActive() {
					decay = decays[target.UnitIndex]
				}
				decays[target.UnitIndex] = decay * (1 - t10Cut)
			},
			// the first tick gets 6% more, then decay% less each tick after
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				base := dot.SnapshotBaseDamage
				bonus := 6 - decays[target.UnitIndex]*float64(dot.TickCount-1)
				dot.SnapshotBaseDamage = float64(int32(base + base*bonus/100))
				dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeTick)
				dot.SnapshotBaseDamage = base
			},
		},

		ApplyEffects: func(sim *core.Simulation, center *core.Unit, spell *core.Spell) {
			targets = wildGrowthPick(targets[:0], druid.Env.Raid, center, maxTargets)
			for _, target := range targets {
				spell.Hot(target).Apply(sim)
				druid.landHot(sim, spell, target)
			}
		},
	})
}

// wildGrowthPick is the script's pick: the living raid members within the spell's 15 yd of the target and, past
// maxTargets, the ones lowest in health percent, a tie keeping raid order. A unit without a health bar counts as
// full. Without a healing encounter everyone is in range.
func wildGrowthPick(targets []*core.Unit, raid *core.Raid, center *core.Unit, maxTargets int) []*core.Unit {
	for _, unit := range raid.AllUnits {
		if unit.HasHealthBar() && unit.CurrentHealth() <= 0 {
			continue
		}
		if !raid.WithinYards(center, unit, 15) {
			continue
		}
		targets = append(targets, unit)
	}
	if len(targets) > maxTargets {
		slices.SortStableFunc(targets, func(a, b *core.Unit) int {
			pa, pb := healthPercent(a), healthPercent(b)
			if pa < pb {
				return -1
			} else if pa > pb {
				return 1
			}
			return 0
		})
		targets = targets[:maxTargets]
	}
	return targets
}

func healthPercent(unit *core.Unit) float64 {
	if !unit.HasHealthBar() {
		return 1
	}
	return unit.CurrentHealthPercent()
}
