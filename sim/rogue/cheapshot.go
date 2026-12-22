package rogue

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (rogue *Rogue) registerCheapShotSpell() {
	actionID := core.ActionID{SpellID: 1833}

	/*
		rogue.cheapShotDebuffAuras = rogue.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
			return target.GetOrRegisterAura(core.Aura{
				Label:    "Cheap Shot" + rogue.Label,
				ActionID: actionID,
				Duration: time.Second * 4,
				OnGain: func(aura *core.Aura, sim *core.Simulation) {
					target.PseudoStats.Stunned = true
				},
				OnExpire: func(aura *core.Aura, sim *core.Simulation) {
					target.PseudoStats.Stunned = false
				},
			})
		}) */
	// changed to DoT functionality instead

	rogue.CheapShot = rogue.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		Flags:       core.SpellFlagMeleeMetrics | SpellFlagBuilder | core.SpellFlagAPL,

		EnergyCost: core.EnergyCostOptions{
			Cost:   rogue.costModifier(60 - 10*float64(rogue.Talents.DirtyDeeds)),
			Refund: 0,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: time.Second,
			},
			IgnoreHaste: true,
		},

		ThreatMultiplier: 1,

		Dot: core.DotConfig{
			Aura: core.Aura{
				Label:    "Cheap Shot",
				Duration: time.Second * 4,
			},
			NumberOfTicks: 1,
			TickLength:    time.Second * 4,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, isRollover bool) {
				dot.SnapshotBaseDamage = 0 // hackfix
				//attackTable := dot.Spell.Unit.AttackTables[target.UnitIndex]
				dot.SnapshotAttackerMultiplier = 1 // hackfix
				target.PseudoStats.Stunned = true
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.Spell.OutcomeAlwaysHit)
				target.PseudoStats.Stunned = false
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			rogue.BreakStealth(sim)

			result := spell.CalcAndDealOutcome(sim, target, spell.OutcomeMeleeSpecialHit)

			if result.Landed() {
				rogue.AddComboPoints(sim, target, 3, spell.ComboPointMetrics())
				//rogue.cheapShotDebuffAuras.Get(target).Activate(sim) // Changed to DoT functionality instead
				//dot := spell.Dot(target)
				spell.Dot(target).Apply(sim)
				//dot.Apply(sim)
			} else {
				spell.IssueRefund(sim)
			}
		},
	})
}
