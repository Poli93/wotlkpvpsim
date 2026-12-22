package rogue

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	// "github.com/wowsims/wotlk/sim/core/proto"
)

const KidneyEnergyCost = 25.0
const KidneySpellID = 8643

func (rogue *Rogue) registerKidneyShotSpell() {

	rogue.KidneyShot = rogue.RegisterSpell(core.SpellConfig{
		ActionID:     core.ActionID{SpellID: KidneySpellID},
		SpellSchool:  core.SpellSchoolPhysical,
		ProcMask:     core.ProcMaskMeleeMHSpecial,
		Flags:        core.SpellFlagMeleeMetrics | rogue.finisherFlags() | core.SpellFlagAPL,
		MetricSplits: 6,

		EnergyCost: core.EnergyCostOptions{
			Cost:   KidneyEnergyCost,
			Refund: 0,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: time.Second,
			},
			IgnoreHaste: true,
			CD: core.Cooldown{
				Timer:    rogue.NewTimer(),
				Duration: time.Second * 20,
			},
			ModifyCast: func(sim *core.Simulation, spell *core.Spell, cast *core.Cast) {
				spell.SetMetricsSplit(spell.Unit.FinisherComboPoints())
			},
		},
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return rogue.ComboPointsOn(target) > 0
		},

		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: 1,

		Dot: core.DotConfig{
			Aura: core.Aura{
				Label: "Kidney Shot",
			},
			NumberOfTicks: 0, // Set dynamically
			TickLength:    time.Second * 6,

			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = 0
				attackTable := dot.Spell.Unit.AttackTables[target.UnitIndex]
				dot.SnapshotAttackerMultiplier = dot.Spell.AttackerDamageMultiplier(attackTable)
				target.PseudoStats.Stunned = true
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeSnapshotCrit)
				target.PseudoStats.Stunned = false
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			rogue.BreakStealth(sim)
			result := spell.CalcOutcome(sim, target, spell.OutcomeMeleeSpecialHit)
			if result.Landed() {
				numberOfTicks := 1 + rogue.FinisherComboPoints()
				//tickLength := time.Second * rogue.FinisherComboPoints()
				dot := spell.Dot(target)
				dot.Spell = spell
				dot.NumberOfTicks = numberOfTicks
				//dot.TickLength = tickLength // Idan
				dot.Apply(sim)
				rogue.ApplyFinisher(sim, spell)
			} else {
				spell.IssueRefund(sim)
			}
			spell.DealOutcome(sim, result)
		},
	})
}

func (rogue *Rogue) KidneyTicks(comboPoints int32) int32 {
	return 1 + comboPoints
}

/*
func (rogue *Rogue) KidneyDuration(comboPoints int32) time.Duration {
	return time.Duration(rogue.KidneyTicks(comboPoints)) * time.Second * 1
}
*/
