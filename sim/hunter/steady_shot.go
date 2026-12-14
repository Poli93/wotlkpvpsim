package hunter

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (hunter *Hunter) registerSteadyShotSpell() {
	impSSProcChance := 0.05 * float64(hunter.Talents.ImprovedSteadyShot)
	core.RecordProcRate(core.ProcRate{Chance: impSSProcChance})
	if hunter.Talents.ImprovedSteadyShot > 0 {
		hunter.ImprovedSteadyShotAura = hunter.RegisterAura(core.Aura{
			Label:    "Improved Steady Shot",
			ActionID: core.ActionID{SpellID: 53220},
			Duration: time.Second * 12,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				hunter.ArcaneShot.DamageMultiplierAdditive += .15
				hunter.ArcaneShot.CostMultiplier -= 0.2
				if hunter.AimedShot != nil {
					hunter.AimedShot.DamageMultiplierAdditive += .15
					hunter.AimedShot.CostMultiplier -= 0.2
				}
				if hunter.ChimeraShot != nil {
					hunter.ChimeraShot.DamageMultiplierAdditive += .15
					hunter.ChimeraShot.CostMultiplier -= 0.2
				}
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				hunter.ArcaneShot.DamageMultiplierAdditive -= .15
				hunter.ArcaneShot.CostMultiplier += 0.2
				if hunter.AimedShot != nil {
					hunter.AimedShot.DamageMultiplierAdditive -= .15
					hunter.AimedShot.CostMultiplier += 0.2
				}
				if hunter.ChimeraShot != nil {
					hunter.ChimeraShot.DamageMultiplierAdditive -= .15
					hunter.ChimeraShot.CostMultiplier += 0.2
				}
			},
			OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if spell == hunter.AimedShot || spell == hunter.ArcaneShot || spell == hunter.ChimeraShot {
					aura.Deactivate(sim)
				}
			},
		})
	}

	hunter.SteadyShot = hunter.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 49052},
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskRangedSpecial,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagIncludeTargetBonusDamage | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.05,
			Multiplier: 1 -
				0.03*float64(hunter.Talents.Efficiency) -
				0.05*float64(hunter.Talents.MasterMarksman),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: time.Second * 2,
			},
			IgnoreHaste: true, // Hunter GCD is locked at 1.5s
			ModifyCast: func(sim *core.Simulation, spell *core.Spell, cast *core.Cast) {
				cast.CastTime = spell.CastTime()
				// Pause the melee swing for the duration of the cast, but only if auto
				// attacks are actually running. Guarding on IsEnabled() (and recording
				// it) keeps this balanced with the EnableMeleeSwing in ApplyEffects: a
				// prepull cast (autos disabled) must not later re-enable, or it adds a
				// duplicate swing to the queue that then fires mid-cast.
				if cast.CastTime > 0 && hunter.AutoAttacks.IsEnabled() {
					hunter.meleeWeavePaused = true
					hunter.AutoAttacks.CancelMeleeSwing(sim)
				}
			},

			CastTime: func(spell *core.Spell) time.Duration {
				return time.Duration(float64(spell.DefaultCast.CastTime) / hunter.RangedSwingSpeed())
			},
		},

		BonusCritRating: 0 +
			2*core.CritRatingPerCritChance*float64(hunter.Talents.SurvivalInstincts),
		DamageMultiplierAdditive: 1 +
			.03*float64(hunter.Talents.FerociousInspiration) +
			core.TernaryFloat64(hunter.HasSetBonus(ItemSetGronnstalker, 4), .1, 0),
		// No Marked for Death: its class mask (53241) leaves Steady Shot out, confirmed in game.
		DamageMultiplier: 1,
		CritMultiplier:   hunter.critMultiplier(true, true, false),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// 2. The exact millisecond the cast finishes, re-enable auto swings, but
			// only if this cast actually paused them (see ModifyCast). Any swing that
			// finished its background timer during the cast fires instantly now.
			if hunter.meleeWeavePaused {
				hunter.meleeWeavePaused = false
				hunter.AutoAttacks.EnableMeleeSwing(sim)
				// The player has to react and step in to weave a melee after finishing a
				// cast, so NO melee auto (nor a Raptor Strike, which replaces it) may land
				// within the weave reaction time of the cast ending. Floor the next swing
				// to now+reaction. This adds only the shortfall (a max, not a fixed +delay):
				// a swing already scheduled beyond now+reaction is left alone, and it never
				// compounds with the per-swing delay in applyMeleeWeaveDelay.
				if hunter.usesLegacyMeleeWeave() {
					if shortfall := sim.CurrentTime + hunter.WeaveReactionTime - hunter.AutoAttacks.NextAttackAt(); shortfall > 0 {
						hunter.AutoAttacks.DelayMeleeBy(sim, shortfall)
					}
				}
			}

			// Warmane (sniffed, Fine Light Crossbow): Steady Shot uses the raw weapon roll
			// and ammo DPS x the bow's own speed - neither is normalized to 2.8.
			baseDamage := 0.1*spell.RangedAttackPower(target) +
				hunter.AutoAttacks.Ranged().BaseDamage(sim) +
				hunter.AmmoDamageBonus +
				252

			result := spell.CalcDamage(sim, target, baseDamage, spell.OutcomeRangedHitAndCrit)
			if result.Landed() && impSSProcChance > 0 && sim.RandomFloat("Imp Steady Shot") < impSSProcChance {
				hunter.ImprovedSteadyShotAura.Activate(sim)
			}
			spell.DealDamage(sim, result)
		},
	})
}
