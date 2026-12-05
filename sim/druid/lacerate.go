package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (druid *Druid) registerLacerateSpell() {
	initialDamageMul := 1 *
		core.TernaryFloat64(druid.HasSetBonus(ItemSetLasherweaveBattlegear, 2), 1.2, 1) *
		core.TernaryFloat64(druid.HasSetBonus(ItemSetDreamwalkerBattlegear, 2), 1.05, 1)

	tickDamageMul := 1 *
		core.TernaryFloat64(druid.HasSetBonus(ItemSetLasherweaveBattlegear, 2), 1.2, 1) *
		core.TernaryFloat64(druid.HasSetBonus(ItemSetMalfurionsBattlegear, 2), 1.05, 1)

	druid.Lacerate = druid.RegisterSpell(Bear, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48568},
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagAPL,

		RageCost: core.RageCostOptions{
			Cost:         15 - float64(druid.Talents.ShreddingAttacks),
			RollFailCost: true,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true,
		},

		DamageMultiplier: initialDamageMul,
		CritMultiplier:   druid.MeleeCritMultiplier(Bear),
		ThreatMultiplier: 0.5,
		// FlatThreatBonus:  257.5, // Handled below

		Dot: core.DotConfig{
			IsBleed: true,
			Aura: core.Aura{
				Label:     "Lacerate",
				MaxStacks: 5,
				Duration:  time.Second * 15,
			},
			NumberOfTicks: 5,
			TickLength:    time.Second * 3,

			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, isRollover bool) {
				dot.SnapshotBaseDamage = druid.lacerateTickDamage() + 0.01*dot.Spell.MeleeAttackPower()
				dot.SnapshotBaseDamage *= float64(dot.Aura.GetStacks())

				// Every application (including stack-ups) re-snapshots the bleed with the
				// current modifiers, so e.g. King of the Jungle from the first cast doesn't persist.
				attackTable := dot.Spell.Unit.AttackTables[target.UnitIndex]
				dot.Spell.DamageMultiplier = tickDamageMul
				dot.SnapshotCritChance = dot.Spell.PhysicalCritChance(attackTable)
				dot.SnapshotAttackerMultiplier = dot.Spell.AttackerDamageMultiplier(attackTable)
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				if druid.Talents.PrimalGore {
					dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeSnapshotCrit)
				} else {
					dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.Spell.OutcomeAlwaysHit)
				}
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := druid.lacerateInitialDamage() + 0.01*spell.MeleeAttackPower()
			if druid.BleedCategories.Get(target).AnyActive() {
				baseDamage *= 1.3
			}

			// Hack so that FlatThreatBonus only applies to the initial portion.
			// Warmane: 0.5 x damage + 257.5 (the TankSpot/retail value was 515.5).
			spell.FlatThreatBonus = 257.5
			spell.DamageMultiplier = initialDamageMul
			result := spell.CalcDamage(sim, target, baseDamage, spell.OutcomeMeleeSpecialHitAndCrit)
			spell.FlatThreatBonus = 0

			if result.Landed() {
				dot := spell.Dot(target)
				// The stack-up lands with the hit (hostile batching), so it snapshots then.
				dot.AtHostileLanding(sim, func(sim *core.Simulation) {
					if dot.IsActive() {
						dot.Refresh(sim)
						dot.AddStack(sim)
						dot.TakeSnapshot(sim, true)
					} else {
						dot.Apply(sim)
						dot.SetStacks(sim, 1)
						dot.TakeSnapshot(sim, true)
					}
				})
			} else {
				spell.IssueRefund(sim)
			}

			spell.DealDamage(sim, result)
		},
	})
}
