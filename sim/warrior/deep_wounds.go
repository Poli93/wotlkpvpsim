package warrior

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// --- Deep Wounds "vomiting" and "munching"  ---
// https://github.com/ForgeGit/ignite_wotlk
// https://web.archive.org/web/20100722122439/http://elitistjerks.com/f81/t37680-depth_fury_dps_discussion/p128/#post1672984
var (
	DeepWoundsApplicationDelay = 200 * time.Millisecond
	DeepWoundsMunchWindow      = 0 * time.Millisecond
)

// Sentinel "nothing yet this iteration"; far enough negative that no window check
// matches before the first proc.
const dwNever = time.Duration(-1 << 60)

func (warrior *Warrior) applyDeepWounds() {
	if warrior.Talents.DeepWounds == 0 {
		return
	}

	warrior.DeepWounds = warrior.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 12867},
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreModifiers,

		DamageMultiplier: 1,
		ThreatMultiplier: 1,

		Dot: core.DotConfig{
			Aura: core.Aura{
				Label: "DeepWounds",
			},
			NumberOfTicks: 6,
			TickLength:    time.Second * 1,

			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.SnapshotAttackerMultiplier = target.PseudoStats.PeriodicPhysicalDamageTakenMultiplier
				dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeTick)
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.Dot(target).ApplyOrReset(sim)
			spell.CalcAndDealOutcome(sim, target, spell.OutcomeAlwaysHit)
		},
	})

	warrior.RegisterAura(core.Aura{
		Label:    "Deep Wounds Talent",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			n := len(warrior.Env.AllUnits)
			if len(warrior.dwLastCritTime) != n {
				warrior.dwLastCritTime = make([]time.Duration, n)
				warrior.dwLastChunk = make([]float64, n)
				warrior.dwLastRetainedTick = make([]time.Duration, n)
			}
			for i := range warrior.dwLastCritTime {
				warrior.dwLastCritTime[i] = dwNever
				warrior.dwLastChunk[i] = 0
				warrior.dwLastRetainedTick[i] = dwNever
			}
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell.ProcMask.Matches(core.ProcMaskEmpty) || !spell.SpellSchool.Matches(core.SpellSchoolPhysical) {
				return
			}
			if result.Outcome.Matches(core.OutcomeCrit) {
				warrior.procDeepWounds(sim, result.Target, spell.IsOH())
			}
		},
	})
}

func (warrior *Warrior) procDeepWounds(sim *core.Simulation, target *core.Unit, isOh bool) {
	dot := warrior.DeepWounds.Dot(target)
	idx := target.UnitIndex

	critTime := sim.CurrentTime
	baseAtCrit := core.TernaryFloat64(dot.IsActive(), dot.SnapshotBaseDamage, 0)

	attackTable := warrior.AttackTables[target.UnitIndex]
	var awd float64
	if isOh {
		adm := warrior.AutoAttacks.OHAuto().AttackerDamageMultiplier(attackTable)
		tdm := warrior.AutoAttacks.OHAuto().TargetDamageMultiplier(attackTable, false)
		awd = ((warrior.AutoAttacks.OH().CalculateAverageWeaponDamage(dot.Spell.MeleeAttackPower()) * 0.5) + dot.Spell.BonusWeaponDamage()) * adm * tdm
	} else { // MH, Ranged (e.g. Thunder Clap)
		adm := warrior.AutoAttacks.MHAuto().AttackerDamageMultiplier(attackTable)
		tdm := warrior.AutoAttacks.MHAuto().TargetDamageMultiplier(attackTable, false)
		awd = (warrior.AutoAttacks.MH().CalculateAverageWeaponDamage(dot.Spell.MeleeAttackPower()) + dot.Spell.BonusWeaponDamage()) * adm * tdm
	}
	newDamage := awd * 0.16 * float64(warrior.Talents.DeepWounds)

	core.StartDelayedAction(sim, core.DelayedActionOptions{
		DoAt: critTime + DeepWoundsApplicationDelay,
		OnAction: func(sim *core.Simulation) {
			outstanding := core.TernaryFloat64(dot.IsActive(), dot.SnapshotBaseDamage*float64(dot.NumberOfTicks-dot.TickCount), 0)

			// if the previous DW crit landed within the munch window
			if critTime-warrior.dwLastCritTime[idx] <= DeepWoundsMunchWindow {
				outstanding -= warrior.dwLastChunk[idx]
				if outstanding < 0 {
					outstanding = 0
				}
			}

			// a tick that fired during the gap is retained
			if dot.IsActive() {
				lastTick := dot.NextTickAt() - dot.TickPeriod()
				if lastTick > critTime && lastTick > warrior.dwLastRetainedTick[idx] {
					outstanding += baseAtCrit
					warrior.dwLastRetainedTick[idx] = lastTick
				}
			}

			dot.SnapshotBaseDamage = (outstanding + newDamage) / float64(dot.NumberOfTicks)
			dot.SnapshotAttackerMultiplier = 1
			warrior.dwLastCritTime[idx] = critTime
			warrior.dwLastChunk[idx] = newDamage
			warrior.DeepWounds.Cast(sim, target)
		},
	})
}
