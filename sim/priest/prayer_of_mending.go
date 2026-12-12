package priest

import (
	"strconv"
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (priest *Priest) registerPrayerOfMendingSpell() {
	actionID := core.ActionID{SpellID: 48113}

	pomAuras := make([]*core.Aura, len(priest.Env.AllUnits))
	for _, unit := range priest.Env.AllUnits {
		if !priest.IsOpponent(unit) {
			pomAuras[unit.UnitIndex] = priest.makePrayerOfMendingAura(unit)
		}
	}

	// 48111's 5 charges, each heal taking one before the jump: a cast heals 5 times and jumps 4
	maxJumps := 4 + core.TernaryInt(priest.HasSetBonus(ItemSetRegaliaOfFaith, 2), 1, 0)
	// spell_pri_prayer_of_mending_heal (TrinityCore) puts T9's 2 piece, Twin Disciplines, Spiritual Healing and
	// Divine Providence on the base points only, each its own percent; their class masks don't reach the heal
	basePoints := 1043 *
		core.TernaryFloat64(priest.HasSetBonus(ItemSetZabrasRaiment, 2), 1.2, 1) *
		(1 + .01*float64(priest.Talents.TwinDisciplines)) *
		(1 + .02*float64(priest.Talents.SpiritualHealing)) *
		(1 + .02*float64(priest.Talents.DivineProvidence))

	var curTarget *core.Unit
	var remainingJumps int
	priest.ProcPrayerOfMending = func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
		baseHealing := float64(int32(basePoints)) + 0.8057*spell.HealingPower(target)
		priest.PrayerOfMending.CalcAndDealHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)

		pomAuras[target.UnitIndex].Deactivate(sim)
		curTarget = nil

		// Bounce to new ally.
		if remainingJumps == 0 {
			return
		}

		if newTarget := prayerOfMendingJump(priest.Env.Raid, target); newTarget != nil {
			pomAuras[newTarget.UnitIndex].Activate(sim)
			curTarget = newTarget
			remainingJumps--
		}
	}

	priest.PrayerOfMending = priest.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | core.SpellFlagCasterHealingReceived,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.15,
			// cost percents add up
			Multiplier: 1 -
				.1*float64(priest.Talents.HealingPrayers) -
				[]float64{0, .04, .07, .10}[priest.Talents.MentalAgility],
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    priest.NewTimer(),
				Duration: time.Duration(float64(time.Second*10) * (1 - .06*float64(priest.Talents.DivineProvidence))),
			},
		},

		BonusCritRating: float64(priest.Talents.HolySpecialization) * 1 * core.CritRatingPerCritChance,
		// the talents and T9 are in basePoints; only the healing done auras on the whole heal
		DamageMultiplier: priest.healingDoneMultiplier(),
		CritMultiplier:   priest.DefaultHealingCritMultiplier(),
		ThreatMultiplier: 0.5 - []float64{0, .07, .14, .20}[priest.Talents.SilentResolve],

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			if curTarget != nil {
				pomAuras[curTarget.UnitIndex].Deactivate(sim)
			}

			pomAuras[target.UnitIndex].Activate(sim)
			curTarget = target
			remainingJumps = maxJumps
		},
	})
}

func (priest *Priest) makePrayerOfMendingAura(target *core.Unit) *core.Aura {
	// without a healing encounter's damage the aura procs on a 5 s timer, standing in for the hit it waits on
	autoProc := priest.Env.Raid.HealingEncounter() == nil

	return target.RegisterAura(core.Aura{
		Label:    "PrayerOfMending" + strconv.Itoa(int(priest.Index)),
		Duration: time.Second * 30,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if autoProc {
				core.StartDelayedAction(sim, core.DelayedActionOptions{
					DoAt: sim.CurrentTime + time.Second*5,
					OnAction: func(sim *core.Simulation) {
						priest.ProcPrayerOfMending(sim, aura.Unit, priest.PrayerOfMending)
					},
				})
			}
		},
		OnSpellHitTaken: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			// a hit a shield took whole still procs
			if !autoProc && result.Landed() && spell.Unit.Type == core.EnemyUnit {
				priest.ProcPrayerOfMending(sim, aura.Unit, priest.PrayerOfMending)
			}
		},
	})
}

// prayerOfMendingJump is the living raid member within the aura's 20 yd of the holder missing the most health,
// other than the holder (TC MostHPMissingGroupInRange). A tie keeps raid order. A unit with a health bar must miss
// some health, so with nobody hurt in range the mending's charges are lost (AC jumps to a random raid member
// instead). A unit without a health bar misses none and can always be picked. Without a healing encounter everyone
// is in range.
func prayerOfMendingJump(raid *core.Raid, holder *core.Unit) *core.Unit {
	var next *core.Unit
	mostMissing := -1.0
	for _, unit := range raid.AllUnits {
		if unit == holder || !raid.WithinYards(holder, unit, 20) {
			continue
		}
		missing := 0.0
		if unit.HasHealthBar() {
			if unit.CurrentHealth() <= 0 {
				continue
			}
			missing = unit.MaxHealth() - unit.CurrentHealth()
			if missing <= 0 {
				continue
			}
		}
		if missing > mostMissing {
			next, mostMissing = unit, missing
		}
	}
	return next
}
