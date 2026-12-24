package hunter

import (
	"math"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Hunter's Mark (53338): 5 min debuff, 2% base mana (Improved Hunter's Mark takes
// 33/66/100% off), 1.5 sec GCD. "Use Hunter's Mark" has it up from the start without
// spending a GCD; the rotation recasts it once it fades on fights longer than 5 min.
func (hunter *Hunter) registerHuntersMarkSpell() {
	hunter.HuntersMarkAura = core.HuntersMarkAura(hunter.CurrentTarget, hunter.Talents.ImprovedHuntersMark,
		hunter.HasMajorGlyph(proto.HunterMajorGlyph_GlyphOfHuntersMark))

	hunter.HuntersMark = hunter.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 53338},
		SpellSchool: core.SpellSchoolArcane,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.02,
			Multiplier: 1 - []float64{0, .33, .66, 1}[hunter.Talents.ImprovedHuntersMark],
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true, // Hunter GCD is locked at 1.5s
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
			hunter.HuntersMarkAura.Activate(sim)
		},
	})

	if hunter.Options.UseHuntersMark {
		// Marked before the pull: up from the start of the iteration, before any prepull
		// action or the pet's first attack.
		onReset := hunter.HuntersMarkAura.OnReset
		hunter.HuntersMarkAura.OnReset = func(aura *core.Aura, sim *core.Simulation) {
			if onReset != nil {
				onReset(aura, sim)
			}
			aura.Activate(sim)
		}
	}
}

// unmarkedRangedAttackPower is the hunter's own ranged attack power, without the target's
// Hunter's Mark. Weapon shots use it and add the mark through huntersMarkWeaponDamage.
func (hunter *Hunter) unmarkedRangedAttackPower() float64 {
	return hunter.GetStat(stats.RangedAttackPower) + hunter.PseudoStats.MobTypeAttackPower
}

// huntersMarkWeaponDamage is what Hunter's Mark adds to a weapon shot: a flat
// int(mark / 14 * weaponSpeed), 2.8 for normalized shots. On Warmane (sniffed, and Auto Shot
// under Aspect of the Viper in game: 547) it is added after the hunter's % damage done, Ranged
// Weapon Specialization and the shot's own weapon %, so those are divided out here. Marked for
// Death, Barrage, Improved Steady Shot, armor and crit do multiply it.
//
// weaponPercent is the part of spell.DamageMultiplier that is the shot's weapon %. Add the result
// to the base damage of the CalcDamage call made at the same moment.
func (hunter *Hunter) huntersMarkWeaponDamage(spell *core.Spell, target *core.Unit, weaponSpeed float64, weaponPercent float64) float64 {
	// The epsilon keeps whole results (500 * 2.8 / 14 = 100) from rounding down to 99.
	flat := math.Floor(target.PseudoStats.BonusRangedAttackPowerTaken*weaponSpeed/14 + 1e-6)
	return flat / (hunter.PseudoStats.DamageDealtMultiplier *
		hunter.PseudoStats.SchoolDamageDealtMultiplier[spell.SchoolIndex] *
		hunter.rangedWeaponSpecializationMultiplier() *
		weaponPercent)
}
