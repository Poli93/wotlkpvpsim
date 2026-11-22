package warrior

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Deep Wounds on Warmane (see deep_wounds_warmane.go for the model): a crit's Deep Wounds proc waits for the
// server's next batch step, READS the bank there, and WRITES the new total a fixed delay later. A tick that lands
// between the read and the write is dealt but never subtracted (vomit); crits that read on the same batch step
// overwrite each other (munch). Every timing below was measured from Warmane combat logs.
//
// The batch steps are the sim-wide Warmane hostile batch clock (core/hostile_batch.go: period 200ms, drift 10ms,
// set in the sim options); only Deep Wounds' own DelayMoment lives here. The model is tied to that clock: with
// hostile batching turned off (servers without Warmane's batching) Deep Wounds applies instantly on the crit with a
// plain rollover -- no delay, munch or vomit.
//
// This is the DEFAULT: it applies to every sim whose DeepWoundsMechanism field is left at 0 (UI untouched, tests,
// older saved settings). A player's non-zero UI value overrides it per sim (resolveDWConfig). The UI shows the
// same number (DW_DEFAULTS in ui/warrior/deep_wounds_inputs.ts) -- keep the two in sync.
const (
	// Batch step (READ) -> Deep Wounds refresh (WRITE). Measured: Trauma, which lands on the batch step, to the
	// Deep Wounds refresh = 160 +/- 16ms (2,210 crits); step -> refresh averaged ~155-157ms in the controlled tests.
	dwDefaultDelayMoment = 150 * time.Millisecond
)

// dwConfig is the resolved Deep Wounds mechanism for one warrior: the default above, overridden by the UI.
type dwConfig struct {
	D time.Duration // delay moment: READ -> WRITE
}

// dwMs maps a UI millisecond field: 0 = use the default, negative = an explicit 0 (the UI stores a typed 0 as -1
// so it stays distinguishable from "unset").
func dwMs(ms int32, def time.Duration) time.Duration {
	switch {
	case ms == 0:
		return def
	case ms < 0:
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func (warrior *Warrior) resolveDWConfig() {
	cfg := dwConfig{D: dwDefaultDelayMoment}
	// The UI override only matters with the Warmane model, i.e. with hostile batching on.
	if m := warrior.DeepWoundsMechanism; m != nil {
		cfg.D = dwMs(m.DelayMomentMs, cfg.D)
	}
	warrior.dw = cfg
}

func (warrior *Warrior) applyDeepWounds() {
	if warrior.Talents.DeepWounds == 0 {
		return
	}
	warrior.resolveDWConfig()

	warrior.DeepWounds = warrior.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 12867},
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskEmpty,
		// NoHostileBatch: the read/write race below already places the application on the batch clock.
		Flags: core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreModifiers | core.SpellFlagNoHostileBatch,

		DamageMultiplier: 1,
		ThreatMultiplier: 1,

		Dot: core.DotConfig{
			IsBleed: true,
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
			spell.Dot(target).ApplyOrReset(sim) // restarts the 1s tick timer (measured: next tick 1011 +/- 18ms)
			spell.CalcAndDealOutcome(sim, target, spell.OutcomeAlwaysHit)
		},
	})

	warrior.RegisterAura(core.Aura{
		Label:    "Deep Wounds Talent",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			warrior.dwCritSeq = 0
			warrior.resetDWQueues()
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell.ProcMask.Matches(core.ProcMaskEmpty) || !spell.SpellSchool.Matches(core.SpellSchoolPhysical) {
				return
			}
			if result.Outcome.Matches(core.OutcomeCrit) {
				warrior.procDeepWounds(sim, result.Target, spell)
			}
		},
	})
}

func (warrior *Warrior) procDeepWounds(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
	dot := warrior.DeepWounds.Dot(target)

	// Chunk added by this crit (weapon-based, AP-inclusive), shared by the vanilla and Warmane paths.
	attackTable := warrior.AttackTables[target.UnitIndex]
	var awd float64
	if spell.IsOH() {
		adm := warrior.AutoAttacks.OHAuto().AttackerDamageMultiplier(attackTable)
		tdm := warrior.AutoAttacks.OHAuto().TargetDamageMultiplier(attackTable, false)
		awd = ((warrior.AutoAttacks.OH().CalculateAverageWeaponDamage(dot.Spell.MeleeAttackPower()) * 0.5) + dot.Spell.BonusWeaponDamage()) * adm * tdm
	} else { // MH, Ranged (e.g. Thunder Clap)
		adm := warrior.AutoAttacks.MHAuto().AttackerDamageMultiplier(attackTable)
		tdm := warrior.AutoAttacks.MHAuto().TargetDamageMultiplier(attackTable, false)
		awd = (warrior.AutoAttacks.MH().CalculateAverageWeaponDamage(dot.Spell.MeleeAttackPower()) + dot.Spell.BonusWeaponDamage()) * adm * tdm
	}
	newDamage := awd * 0.16 * float64(warrior.Talents.DeepWounds)

	if sim.HostileBatchingEnabled() {
		warrior.procDeepWoundsWarmane(sim, target, newDamage)
		return
	}

	// Without Warmane hit batching: apply instantly on the crit with plain rollover.
	outstanding := core.TernaryFloat64(dot.IsActive(), dot.SnapshotBaseDamage*float64(dot.NumberOfTicks-dot.TickCount), 0)
	dot.SnapshotBaseDamage = (outstanding + newDamage) / float64(dot.NumberOfTicks)
	dot.SnapshotAttackerMultiplier = 1
	warrior.DeepWounds.Cast(sim, target)
}
