package shaman

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Variables that control the Fire Elemental.
const (
	// 7.5 CPM
	maxFireBlastCasts = 15
	maxFireNovaCasts  = 15
)

type FireElemental struct {
	core.Pet

	FireBlast *core.Spell
	FireNova  *core.Spell

	FireShieldAura *core.Aura

	shamanOwner *Shaman
}

func (shaman *Shaman) NewFireElemental(bonusSpellPower float64) *FireElemental {
	fireElemental := &FireElemental{
		Pet:         core.NewPet("Greater Fire Elemental", &shaman.Character, fireElementalPetBaseStats, shaman.fireElementalStatInheritance(), false, true),
		shamanOwner: shaman,
	}
	fireElemental.EnableManaBar()
	fireElemental.EnableAutoAttacks(fireElemental, core.AutoAttackOptions{
		MainHand: core.Weapon{
			// base on Warmane is 180-200, used UnitDamage API with 0 AP on fire ele
			BaseDamageMin:  180,
			BaseDamageMax:  200,
			SwingSpeed:     2,
			CritMultiplier: 2, // Pretty sure this is right. (this is right for Warmane, spells on spell crit multiplier and melee on melee, even tho fire)
			SpellSchool:    core.SpellSchoolFire,
		},
		AutoSwingMelee: true,
	})
	fireElemental.AddStatDependency(stats.Intellect, stats.SpellCrit, core.CritRatingPerCritChance/212)

	if bonusSpellPower > 0 {
		// fit for Warmane
		// owner SP -> pet SP at 0.30 (was 0.5218)
		fireElemental.AddStat(stats.SpellPower, float64(bonusSpellPower)*0.30)
		// owner AP -> pet AP at 4.2 (was 4.45).
		fireElemental.AddStat(stats.AttackPower, float64(bonusSpellPower)*4.2)
	}

	if shaman.hasHeroicPresence || shaman.Race == proto.Race_RaceDraenei {
		fireElemental.AddStats(stats.Stats{
			stats.MeleeHit:  -core.MeleeHitRatingPerHitChance,
			stats.SpellHit:  -core.SpellHitRatingPerHitChance,
			stats.Expertise: math.Floor(-core.SpellHitRatingPerHitChance * 0.79),
		})
	}

	fireElemental.OnPetEnable = fireElemental.enable
	fireElemental.OnPetDisable = fireElemental.disable

	shaman.AddPet(fireElemental)

	return fireElemental
}

func (fireElemental *FireElemental) enable(sim *core.Simulation) {
	fireElemental.FireShieldAura.Activate(sim)

	if flameCap := fireElemental.shamanOwner.GetAuraByID(core.ActionID{ItemID: 22788}); flameCap != nil && flameCap.IsActive() {
		flameCapInherited := fireElemental.shamanOwner.fireElementalStatInheritance()(stats.Stats{stats.SpellPower: 80})
		fireElemental.AddStatsDynamic(sim, flameCapInherited)
	}
}

func (fireElemental *FireElemental) disable(sim *core.Simulation) {
	fireElemental.FireShieldAura.Deactivate(sim)
	// The elemental can be replaced early by another fire totem; drop the owner's marker aura with it.
	if totemAura := fireElemental.shamanOwner.GetAuraByID(core.ActionID{SpellID: 2894}); totemAura != nil {
		totemAura.Deactivate(sim)
	}
}

func (fireElemental *FireElemental) GetPet() *core.Pet {
	return &fireElemental.Pet
}

func (fireElemental *FireElemental) Initialize() {

	fireElemental.registerFireBlast()
	fireElemental.registerFireNova()
	fireElemental.registerFireShieldAura()
}

func (fireElemental *FireElemental) Reset(_ *core.Simulation) {

}

func (fireElemental *FireElemental) ExecuteCustomRotation(sim *core.Simulation) {
	/*
		TODO this is a little dirty, can probably clean this up, the rotation might go through some more overhauls,
		the random AI is hard to emulate.
	*/
	target := fireElemental.CurrentTarget
	fireBlastCasts := fireElemental.FireBlast.SpellMetrics[0].Casts
	fireNovaCasts := fireElemental.FireNova.SpellMetrics[0].Casts

	if fireBlastCasts == maxFireBlastCasts && fireNovaCasts == maxFireNovaCasts {
		return
	}

	if fireElemental.FireNova.DefaultCast.Cost > fireElemental.CurrentMana() {
		return
	}

	random := sim.RandomFloat("Fire Elemental Pet Spell")

	//Melee the other 30%
	if random >= .65 {
		if !fireElemental.TryCast(sim, target, fireElemental.FireNova, maxFireNovaCasts) {
			fireElemental.TryCast(sim, target, fireElemental.FireBlast, maxFireBlastCasts)
		}
	} else if random >= .35 {
		if !fireElemental.TryCast(sim, target, fireElemental.FireBlast, maxFireBlastCasts) {
			fireElemental.TryCast(sim, target, fireElemental.FireNova, maxFireNovaCasts)
		}
	}

	if !fireElemental.GCD.IsReady(sim) {
		return
	}

	fireElemental.WaitUntil(sim, sim.CurrentTime+time.Second)
}

func (fireElemental *FireElemental) TryCast(sim *core.Simulation, target *core.Unit, spell *core.Spell, maxCastCount int32) bool {
	if maxCastCount == spell.SpellMetrics[0].Casts {
		return false
	}

	if !spell.Cast(sim, target) {
		return false
	}
	// all spell casts reset the elemental's swing timer
	// In Warmane only fire ele spell casts don't reset the swing timer, only Fire Nova SPELL_CAST_START halts and resets
	//fireElemental.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime+spell.CurCast.CastTime, false)
	if spell == fireElemental.FireNova {
		fireElemental.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime+spell.CurCast.CastTime, true)
	}

	return true
}

var fireElementalPetBaseStats = stats.Stats{
	stats.Mana:        1789,
	stats.Health:      994,
	stats.Intellect:   147,
	stats.Stamina:     327,
	stats.SpellPower:  0,
	stats.AttackPower: 24, // on Warmane pet base AP (22+22-20=24).

	// TODO : Log digging and my own samples this seems to be around the 5% mark.
	stats.MeleeCrit: (5 + 1.8) * core.CritRatingPerCritChance,
	stats.SpellCrit: 2.61 * core.CritRatingPerCritChance,
}

func (shaman *Shaman) fireElementalStatInheritance() core.PetStatInheritance {
	return func(ownerStats stats.Stats) stats.Stats {
		ownerSpellHitChance := math.Floor(ownerStats[stats.SpellHit] / core.SpellHitRatingPerHitChance)
		spellHitRatingFromOwner := ownerSpellHitChance * core.SpellHitRatingPerHitChance

		ownerHitChance := ownerStats[stats.MeleeHit] / core.MeleeHitRatingPerHitChance
		hitRatingFromOwner := math.Floor(ownerHitChance) * core.MeleeHitRatingPerHitChance
		return stats.Stats{
			stats.Stamina:   ownerStats[stats.Stamina] * 0.75,
			stats.Intellect: ownerStats[stats.Intellect] * 0.30,
			// on Warmane pet inherits 30% of owner SP, not 49.7%.
			// also pet scales with owner AP, pet AP = 4.2 per owner SP + 0.1 per owner AP.
			stats.SpellPower: ownerStats[stats.SpellPower] * 0.30,

			stats.AttackPower: ownerStats[stats.SpellPower]*4.2 + ownerStats[stats.AttackPower]*0.1,

			// TODO tested useing pre-patch lvl 70 stats need to confirm in WOTLK at 80.
			stats.MeleeHit: hitRatingFromOwner,
			stats.SpellHit: spellHitRatingFromOwner,

			/*
				TODO working on figuring this out, getting close need more trials. will need to remove specific buffs,
				ie does not gain the benefit from draenei buff.
			*/
			stats.Expertise: math.Floor(spellHitRatingFromOwner * 0.79),
		}
	}
}
