package warrior

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// --- Deep Wounds "vomiting" and "munching"  ---
// https://github.com/ForgeGit/ignite_wotlk
// The sim normally subtracts every tick via TickCount and can't produce this, so a refresh landing within the window retains the tick.
// https://web.archive.org/web/20100722122439/http://elitistjerks.com/f81/t37680-depth_fury_dps_discussion/p128/#post1672984
var DeepWoundsVomitWindow = 250 * time.Millisecond

// models DeepWoundsMunchChance a probability that ramps down with the gap
var DeepWoundsMunchChance = []struct {
	UpToMs int64
	Chance float64
}{
	{25, 0.87},
	{50, 0.55},
	{75, 0.25},
	{85, 0.00},
}

/*
var DeepWoundsMunchChance = []struct {
	UpToMs int64
	Chance float64
}{
	{25, 0.87},
	{50, 0.77},
	{75, 0.63},
	{100, 0.43},
	{150, 0.24},
	{200, 0.09},
	{300, 0.07},
	{500, 0.00},
} */

func deepWoundsMunchChance(gap time.Duration) float64 {
	if gap < 0 {
		return 0
	}
	ms := gap.Milliseconds()
	for _, b := range DeepWoundsMunchChance {
		if ms < b.UpToMs {
			return b.Chance
		}
	}
	return 0
}

// Sentinel "no refresh yet this iteration"; far enough negative that the munch gap is never small before the first proc.
const dwNoRefresh = time.Duration(-1 << 60)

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
			if len(warrior.dwLastRefreshAt) != n {
				warrior.dwLastRefreshAt = make([]time.Duration, n)
				warrior.dwLastOutstanding = make([]float64, n)
			}
			for i := range warrior.dwLastRefreshAt {
				warrior.dwLastRefreshAt[i] = dwNoRefresh
				warrior.dwLastOutstanding[i] = 0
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

	// if a tick fired within the collision window before this refresh, retain it
	// AKA stays in the buffer instead of being subtracted.
	ticksElapsed := dot.TickCount
	if dot.IsActive() && ticksElapsed > 0 {
		lastTickAt := dot.NextTickAt() - dot.TickPeriod()
		if sim.CurrentTime-lastTickAt <= DeepWoundsVomitWindow {
			ticksElapsed--
		}
	}

	outstandingDamage := core.TernaryFloat64(dot.IsActive(), dot.SnapshotBaseDamage*float64(dot.NumberOfTicks-ticksElapsed), 0)

	idx := target.UnitIndex
	gap := sim.CurrentTime - warrior.dwLastRefreshAt[idx]
	if chance := deepWoundsMunchChance(gap); chance > 0 && sim.RandomFloat("Deep Wounds Munch") < chance {
		outstandingDamage = warrior.dwLastOutstanding[idx]
	}
	warrior.dwLastRefreshAt[idx] = sim.CurrentTime
	warrior.dwLastOutstanding[idx] = outstandingDamage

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

	dot.SnapshotBaseDamage = (outstandingDamage + newDamage) / float64(dot.NumberOfTicks)
	dot.SnapshotAttackerMultiplier = 1
	warrior.DeepWounds.Cast(sim, target)
}
