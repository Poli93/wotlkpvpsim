package shaman

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Totem IDs
const (
	VentureCoFlameSlicer                      = 38367
	SavageGladiatorsTotemOfIndomitability     = 42593
	HatefulGladiatorsTotemOfIndomitability    = 42606
	DeadlyGladiatorsTotemOfIndomitability     = 42607
	FuriousGladiatorsTotemOfIndomitability    = 42608
	RelentlessGladiatorsTotemOfIndomitability = 42609
	WrathfulGladiatorsTotemOfIndomitability   = 51507
)

func (shaman *Shaman) registerLavaLashSpell() {
	if !shaman.Talents.LavaLash {
		return
	}

	flatDamageBonus := core.TernaryFloat64(shaman.Ranged().ID == VentureCoFlameSlicer, 25, 0)

	imbueMultiplier := 1.0
	if shaman.SelfBuffs.ImbueOH == proto.ShamanImbue_FlametongueWeapon || shaman.SelfBuffs.ImbueOH == proto.ShamanImbue_FlametongueWeaponDownrank {
		imbueMultiplier = 1.25
		if shaman.HasMajorGlyph(proto.ShamanMajorGlyph_GlyphOfLavaLash) {
			imbueMultiplier = 1.35
		}
	}

	// Warmane: the Savage..Relentless buffs (60544/60547/60549/60551/60553) have two MOD_ATTACK_POWER effects in
	// Spell.dbc and both apply, so they grant 2x the tooltip AP (measured in game). Wrathful's second effect is
	// ranged AP, so it stays at 204.
	var indomitabilityAura *core.Aura
	switch shaman.Ranged().ID {
	case SavageGladiatorsTotemOfIndomitability:
		indomitabilityAura = shaman.NewTemporaryStatsAura("Savage Aggression", core.ActionID{SpellID: 60544}, stats.Stats{stats.AttackPower: 188}, time.Second*6)
	case HatefulGladiatorsTotemOfIndomitability:
		indomitabilityAura = shaman.NewTemporaryStatsAura("Hateful Aggression", core.ActionID{SpellID: 60547}, stats.Stats{stats.AttackPower: 212}, time.Second*6)
	case DeadlyGladiatorsTotemOfIndomitability:
		indomitabilityAura = shaman.NewTemporaryStatsAura("Deadly Aggression", core.ActionID{SpellID: 60549}, stats.Stats{stats.AttackPower: 240}, time.Second*10)
	case FuriousGladiatorsTotemOfIndomitability:
		indomitabilityAura = shaman.NewTemporaryStatsAura("Furious Gladiator's Libram of Fortitute", core.ActionID{SpellID: 60551}, stats.Stats{stats.AttackPower: 288}, time.Second*10)
	case RelentlessGladiatorsTotemOfIndomitability:
		indomitabilityAura = shaman.NewTemporaryStatsAura("Relentless Aggression", core.ActionID{SpellID: 60553}, stats.Stats{stats.AttackPower: 344}, time.Second*10)
	case WrathfulGladiatorsTotemOfIndomitability:
		indomitabilityAura = shaman.NewTemporaryStatsAura("Fury of the Gladiator", core.ActionID{SpellID: 60555}, stats.Stats{stats.AttackPower: 204}, time.Second*10)
	}

	shaman.LavaLash = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 60103},
		SpellSchool: core.SpellSchoolFire,
		ProcMask:    core.ProcMaskMeleeOHSpecial,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.04,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			IgnoreHaste: true,
			CD: core.Cooldown{
				Timer:    shaman.NewTimer(),
				Duration: time.Second * 6,
			},
		},

		// Weapon Mastery raises every weapon attack, not just physical ones (ApplyTalents only covers the physical
		// school), so it applies to this fire strike too: 1.25 * 1.10 with an off-hand Flametongue at 3/3.
		DamageMultiplier: imbueMultiplier *
			[]float64{1, 1.04, 1.07, 1.1}[shaman.Talents.WeaponMastery] *
			core.TernaryFloat64(shaman.HasSetBonus(ItemSetWorldbreakerBattlegear, 2), 1.2, 1),
		// A melee strike despite its fire school: crits for 200% (Warmane raid logs: crit/hit 2.02-2.16 for 6 shamans).
		CritMultiplier:   shaman.DefaultMeleeCritMultiplier(),
		ThreatMultiplier: shaman.spellThreatMultiplier(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := flatDamageBonus +
				spell.Unit.OHWeaponDamage(sim, spell.MeleeAttackPower()) +
				spell.BonusWeaponDamage()

			result := spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeSpecialHitAndCrit)

			if result.Landed() { //TODO: verify that it actually needs to hit
				if indomitabilityAura != nil {
					indomitabilityAura.Activate(sim)
				}
			}
		},
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return shaman.HasOHWeapon()
		},
	})
}

func (shaman *Shaman) IsLavaLashCastable(sim *core.Simulation) bool {
	return shaman.LavaLash.IsReady(sim)
}
