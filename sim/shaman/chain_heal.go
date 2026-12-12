package shaman

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// chainHealJumpYards is SearchChainTargets' jump radius for a chain heal (12.5 yd since 3.2).
const chainHealJumpYards = 12.5

// chainHealJumps is Spell::SearchChainTargets for a chain heal: each jump goes from the last unit healed to the
// unit within 12.5 yd of it with the largest health deficit the chain hasn't healed yet, all within 12.5 yd per
// jump of the first target, and the chain stops when nobody in reach is hurt. Without a healing encounter there
// are no positions and everyone is in reach.
func (shaman *Shaman) chainHealJumps(sim *core.Simulation, target *core.Unit, jumps []*core.Unit, maxJumps int) []*core.Unit {
	searchYards := chainHealJumpYards * float64(maxJumps)
	from := target
	for len(jumps) < maxJumps {
		var next *core.Unit
		maxDeficit := 0.0
		for _, unit := range sim.Raid.AllUnits {
			if unit == target || !unit.HasHealthBar() || slices.Contains(jumps, unit) {
				continue
			}
			if !sim.Raid.WithinYards(from, unit, chainHealJumpYards) || !sim.Raid.WithinYards(target, unit, searchYards) {
				continue
			}
			cur, most := unit.CurrentHealth(), unit.MaxHealth()
			if cur >= most || cur <= 0 {
				continue
			}
			// a tie keeps the unit found first
			if deficit := float64(int32(most) - int32(cur)); deficit > maxDeficit {
				next, maxDeficit = unit, deficit
			}
		}
		if next == nil {
			break
		}
		jumps = append(jumps, next)
		from = next
	}
	return jumps
}

func (shaman *Shaman) registerChainHealSpell() {
	impShieldChance := shaman.impWaterShieldChance(30)
	hasGlyph := shaman.HasMajorGlyph(proto.ShamanMajorGlyph_GlyphOfChainHeal)
	numHits := core.TernaryInt32(hasGlyph, 4, 3)
	bounceTargets := make([]*core.Unit, 0, numHits)
	results := make([]*core.SpellResult, 0, numHits)

	bonusHeal := 0 +
		core.TernaryFloat64(shaman.Ranged().ID == 28523, 87, 0) +
		core.TernaryFloat64(shaman.Ranged().ID == 38368, 102, 0) +
		core.TernaryFloat64(shaman.Ranged().ID == 45114, 243, 0)
	manaDiscount := core.TernaryFloat64(shaman.Ranged().ID == 40709, 78, 0)

	// T7's 4 piece is a spell mod (+5%), T8's takes 0.2 s off the cast and T9's adds 5% crit
	setHealing := core.TernaryFloat64(shaman.HasSetBonus(ItemSetEarthshatterRegalia, 4), .05, 0)
	castTime := time.Millisecond * time.Duration(core.TernaryInt32(shaman.HasSetBonus(ItemSetWorldbreakerRegalia, 4), 2300, 2500))
	setCrit := core.TernaryFloat64(shaman.HasSetBonus(ItemSetThrallsGarb, 4), 5, 0)
	hasT10 := shaman.HasSetBonus(ItemSetFrostWitchGarb, 4)

	shaman.ChainHeal = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 55459},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			FlatCost:   0.19*shaman.BaseMana - manaDiscount,
			Multiplier: 1 - .01*float64(shaman.Talents.TidalFocus),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD:      core.GCDDefault,
				CastTime: castTime,
			},
		},
		BonusCritRating:  (float64(shaman.Talents.TidalMastery) + setCrit) * core.CritRatingPerCritChance,
		DamageMultiplier: shaman.healingMultiplier(0.1*float64(shaman.Talents.ImprovedChainHeal), setHealing),
		CritMultiplier:   shaman.DefaultHealingCritMultiplier(),
		ThreatMultiplier: shaman.healingThreat(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			if shaman.onChainHealCast != nil {
				shaman.onChainHealCast(sim)
			}

			// all jumps are picked before the first heal lands
			bounceTargets = shaman.chainHealJumps(sim, target, bounceTargets[:0], int(numHits-1))

			// spell_sha_chain_heal (same in both cores) looks for the shaman's Riptide on the first target only,
			// consumes it, and raises every heal of the cast by 25%
			riptideBonus := 1.0
			if shaman.Riptide != nil {
				if riptide := shaman.Riptide.Hot(target); riptide.IsActive() {
					riptide.Deactivate(sim)
					riptideBonus = 1.25
				}
			}

			// every crit is rolled at launch, before any heal lands and spends a Tidal Force charge
			results = results[:0]
			bounceCoeff := 1.0
			curTarget := target
			for hitIndex := 0; hitIndex <= len(bounceTargets); hitIndex++ {
				if hitIndex > 0 {
					curTarget = bounceTargets[hitIndex-1]
				}
				baseHealing := sim.Roll(1055, 1205) + 1.3428*shaman.healingPower(spell, curTarget) + bonusHeal
				baseHealing *= bounceCoeff * riptideBonus
				results = append(results, spell.CalcHealing(sim, curTarget, baseHealing, spell.OutcomeHealingCrit))
				bounceCoeff *= 0.6
			}

			for _, result := range results {
				crit, heal, healed := result.DidCrit(), result.Damage, result.Target
				shaman.dealEarthlivingHeal(sim, spell, result)
				if crit {
					shaman.procImpWaterShield(sim, impShieldChance)
					if hasT10 {
						shaman.chainHealHeals(sim, healed, heal)
					}
				}
				shaman.refreshTidalWaves(sim)
			}
		},
	})
}
