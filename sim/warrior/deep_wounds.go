package warrior

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Deep Wounds on Warmane (see deep_wounds_warmane.go for the model): a crit's Deep Wounds proc waits for the
// server's next batch step, READS the bank there, and WRITES the new total a fixed delay later. A tick that lands
// between the read and the write is dealt but never subtracted (vomit); crits that read on the same batch step
// overwrite each other (munch). Every timing below was measured from Warmane combat logs.
//
// These are the DEFAULTS: they apply to every sim whose DeepWoundsMechanism field is left at 0 (UI untouched,
// tests, older saved settings). A player's non-zero UI value overrides them per sim (resolveDWConfig). The UI
// shows the same numbers (DW_DEFAULTS in ui/warrior/deep_wounds_inputs.ts) -- keep the two in sync.
const (
	// Batch step (READ) -> Deep Wounds refresh (WRITE). Measured: Trauma, which lands on the batch step, to the
	// Deep Wounds refresh = 160 +/- 16ms (2,210 crits); step -> refresh averaged ~155-157ms in the controlled tests.
	dwDefaultDelayMoment = 150 * time.Millisecond

	// Spacing of the batch steps that proc effects wait for. Measured: refresh-to-refresh intervals line up on
	// multiples of 157.5-161.5ms in three logs (not a client-frame artifact; unrelated intervals show no rhythm).
	dwDefaultBatchPeriod = 200 * time.Millisecond

	// SD of each step's length around the period, so the clock's phase wanders. Measured: the ~160ms rhythm fades
	// exponentially with distance (0.83 under 0.5s, ~0.5 at 1-1.5s, ~0.2 at 2-3s) => ~10-11ms per step; replays
	// of real crit streams fit 11-15. 0 = an exact grid, which phase-locks the 1s ticks and makes results jump.
	dwDefaultBatchDrift = 10 * time.Millisecond
)

// dwConfig is the resolved Deep Wounds mechanism for one warrior: the defaults above, overridden by the UI.
type dwConfig struct {
	D time.Duration // delay moment: READ -> WRITE
	T time.Duration // batch period (<= 0 disables batching)
	S time.Duration // batch drift per step (0 = exact grid)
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
	cfg := dwConfig{D: dwDefaultDelayMoment, T: dwDefaultBatchPeriod, S: dwDefaultBatchDrift}
	// UI overrides only apply with the model enabled, so the vanilla path is untouched by them.
	if m := warrior.DeepWoundsMechanism; m != nil && warrior.EnableDeepWoundsMunchVomit {
		cfg.D = dwMs(m.DelayMomentMs, cfg.D)
		if m.BatchPeriodMs < 0 {
			cfg.T = 0 // explicit 0 = no batching (no munch)
		} else {
			cfg.T = dwMs(m.BatchPeriodMs, cfg.T)
		}
		cfg.S = dwMs(m.BatchDriftMs, cfg.S)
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
		Flags:       core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreModifiers,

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
			// Random phase for the batch clock this iteration, so the steps are not locked to t=0.
			if warrior.dw.T > 0 {
				warrior.dwBatchPhase = time.Duration(sim.RandomFloat("Deep Wounds Batch Phase") * float64(warrior.dw.T))
			} else {
				warrior.dwBatchPhase = 0
			}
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

// dwBatchTick rounds x UP to the next step of an exact batch grid (period T, phase dwBatchPhase); used when the
// batch drift is 0. A time already exactly on a step resolves on that step. T<=0 disables the grid (returns x).
func (warrior *Warrior) dwBatchTick(x time.Duration) time.Duration {
	T := warrior.dw.T
	if T <= 0 {
		return x
	}
	ph := warrior.dwBatchPhase
	k := math.Ceil(float64(x-ph) / float64(T))
	r := ph + time.Duration(k)*T
	if r < x {
		r += T
	}
	return r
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

	if warrior.EnableDeepWoundsMunchVomit {
		warrior.procDeepWoundsWarmane(sim, target, newDamage)
		return
	}

	// Vanilla ("Enable DW Munch/Vomit" unticked): apply instantly on the crit with plain rollover.
	outstanding := core.TernaryFloat64(dot.IsActive(), dot.SnapshotBaseDamage*float64(dot.NumberOfTicks-dot.TickCount), 0)
	dot.SnapshotBaseDamage = (outstanding + newDamage) / float64(dot.NumberOfTicks)
	dot.SnapshotAttackerMultiplier = 1
	warrior.DeepWounds.Cast(sim, target)
}
