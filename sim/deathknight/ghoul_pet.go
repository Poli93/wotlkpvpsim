package deathknight

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

type GhoulPet struct {
	core.Pet

	dkOwner *Deathknight

	GhoulFrenzyAura *core.Aura
	Claw            *core.Spell

	uptimePercent float64
}

func (dk *Deathknight) NewArmyGhoulPet(_ int) *GhoulPet {
	// Remove any hit that would be given by NocS as it does not translate to pets
	// reverted to 3.3.5 (Idan) -- hackfix meantime
	/*
		var nocsHit float64
		if dk.nervesOfColdSteelActive() {
			nocsHit = float64(dk.Talents.NervesOfColdSteel) * core.MeleeHitRatingPerHitChance
		}
		if dk.HasDraeneiHitAura {
			nocsHit += 1 * core.MeleeHitRatingPerHitChance
		} */
	nocsHit := 0.0
	if dk.nervesOfColdSteelActive() {
		nocsHit = float64(dk.Talents.NervesOfColdSteel)
	}
	if dk.HasDraeneiHitAura {
		nocsHit += 1
	}

	armyGhoulPetBaseStats := stats.Stats{
		stats.Stamina:     159,
		stats.Agility:     22,
		stats.Strength:    22,
		stats.AttackPower: -20,
		// Flat placeholder crit. In-game the Army ghoul crits ~5% at low gear (counted
		// from combat logs) but scales up with the master's gear by an unknown mechanism
		// -- NOT 1:1 master crit (that was a GetCritChance artifact, a player-only API).
		// 9.98% is the pre-rework value (the old 856-Agi crit). It over-states low-gear
		// crit but is a better middle-ground for raid gear, where no one sits at 5%.
		// Replace with the real scaling model once the crit sweep is done.
		stats.MeleeCrit: 9.98 * core.CritRatingPerCritChance,

		stats.MeleeHit:  -nocsHit * core.MeleeHitRatingPerHitChance,
		stats.Expertise: -nocsHit * PetExpertiseScale * core.ExpertisePerQuarterPercentReduction,
	}

	ghoulPet := &GhoulPet{
		Pet:     core.NewPet("Army of the Dead", &dk.Character, armyGhoulPetBaseStats, dk.armyGhoulStatInheritance(), false, true),
		dkOwner: dk,
	}

	ghoulPet.PseudoStats.DamageTakenMultiplier *= 0.1
	ghoulPet.PseudoStats.DamageDealtMultiplier *= 0.85 // server's ~0.85 pet-damage modifier
	ghoulPet.PseudoStats.MeleeHasteRatingPerHastePercent = dk.PseudoStats.MeleeHasteRatingPerHastePercent

	dk.SetupGhoul(ghoulPet)

	ghoulPet.EnableAutoAttacks(ghoulPet, core.AutoAttackOptions{
		MainHand: core.Weapon{
			// Real in-game weapon, reverse-engineered from UnitDamage. The server applies
			// its ~0.85 pet-damage modifier (DamageDealtMultiplier above), so:
			//   UnitDamage = (roll(153.93,200.99) + AP*2/14) * 0.85, with real AP ~24.
			BaseDamageMin:  153.93,
			BaseDamageMax:  200.99,
			SwingSpeed:     2,
			CritMultiplier: 2,
		},
		AutoSwingMelee: true,
	})

	ghoulPet.AddStatDependency(stats.Strength, stats.AttackPower, 1)
	ghoulPet.AddStatDependency(stats.Agility, stats.AttackPower, 1)
	// No Agility->crit: at the real 22 Agi it's only ~0.26%, so crit comes from the
	// flat base above (placeholder) rather than the pet's Agility.

	// command doesn't apply to army ghoul
	if dk.Race == proto.Race_RaceOrc {
		ghoulPet.PseudoStats.DamageDealtMultiplier /= 1.05
	}

	return ghoulPet
}

func (dk *Deathknight) NewGhoulPet(permanent bool) *GhoulPet {
	// Remove any hit that would be given by NocS as it does not translate to pets
	var nocsHit float64
	if dk.nervesOfColdSteelActive() {
		nocsHit = float64(dk.Talents.NervesOfColdSteel) * core.MeleeHitRatingPerHitChance
	}
	if dk.HasDraeneiHitAura {
		nocsHit += 1 * core.MeleeHitRatingPerHitChance
	}

	ghoulPetBaseStats := stats.Stats{
		stats.Agility:     856,
		stats.Strength:    331,
		stats.AttackPower: -20,

		stats.MeleeHit:  -nocsHit,
		stats.Expertise: -nocsHit * PetExpertiseScale,
	}

	ghoulPet := &GhoulPet{
		Pet:     core.NewPet("Ghoul", &dk.Character, ghoulPetBaseStats, dk.ghoulStatInheritance(permanent), permanent, !permanent),
		dkOwner: dk,
	}

	// NightOfTheDead
	ghoulPet.PseudoStats.DamageTakenMultiplier *= 1.0 - float64(dk.Talents.NightOfTheDead)*0.45
	ghoulPet.PseudoStats.DamageDealtMultiplier *= 0.85 // server's ~0.85 pet-damage modifier
	ghoulPet.PseudoStats.MeleeHasteRatingPerHastePercent = dk.PseudoStats.MeleeHasteRatingPerHastePercent

	dk.SetupGhoul(ghoulPet)

	ghoulPet.EnableAutoAttacks(ghoulPet, core.AutoAttackOptions{
		MainHand: core.Weapon{
			// Raw weapon reverse-engineered from in-game UnitDamage. The server then
			// applies its ~0.85 pet-damage modifier (DamageDealtMultiplier below), so:
			//   UnitDamage = (roll(92.4,140.0) + AP*2/14) * 0.85.
			// With the 0.70 STR inheritance (+ 0.22 AP for the temporary ghoul; see
			// ghoulStatInheritance), this matches in-game UnitDamage across the full
			// range tested (verified to 826 STR / 2588 AP).
			BaseDamageMin:  92.4,
			BaseDamageMax:  140.0,
			SwingSpeed:     2,
			CritMultiplier: 2,
		},
		AutoSwingMelee: true,
	})

	ghoulPet.AddStatDependency(stats.Strength, stats.AttackPower, 1)
	ghoulPet.AddStatDependency(stats.Agility, stats.AttackPower, 1)
	ghoulPet.AddStatDependency(stats.Agility, stats.MeleeCrit, core.CritRatingPerCritChance/85.5)

	if permanent {
		core.ApplyPetConsumeEffects(&ghoulPet.Character, dk.Consumes)
	}

	return ghoulPet
}

func (dk *Deathknight) SetupGhoul(ghoulPet *GhoulPet) {
	ghoulPet.Pet.OnPetEnable = ghoulPet.enable

	ghoulPet.Unit.EnableFocusBar(2, func(sim *core.Simulation) {
		if ghoulPet.GCD.IsReady(sim) {
			ghoulPet.OnGCDReady(sim)
		}
	})

	dk.AddPet(ghoulPet)
}

func (ghoulPet *GhoulPet) GetPet() *core.Pet {
	return &ghoulPet.Pet
}

func (ghoulPet *GhoulPet) Initialize() {
	ghoulPet.Claw = ghoulPet.registerClaw()
}

func (ghoulPet *GhoulPet) Reset(_ *core.Simulation) {
	if !ghoulPet.IsGuardian() {
		ghoulPet.uptimePercent = min(1, max(0, ghoulPet.dkOwner.Inputs.PetUptime))
	} else {
		ghoulPet.uptimePercent = 1.0
	}
}

func (ghoulPet *GhoulPet) ExecuteCustomRotation(sim *core.Simulation) {
	if ghoulPet.uptimePercent < 1.0 { // Apply uptime for permanent pet ghoul
		if sim.GetRemainingDurationPercent() < 1.0-ghoulPet.uptimePercent { // once fight is % completed, disable pet.
			ghoulPet.Pet.Disable(sim)
			return
		}
	}

	if ghoulPet.CurrentFocus() < ghoulPet.Claw.DefaultCast.Cost {
		return
	}

	ghoulPet.Claw.Cast(sim, ghoulPet.CurrentTarget)
}

func (ghoulPet *GhoulPet) enable(sim *core.Simulation) {
	if ghoulPet.IsGuardian() {
		// Army ghouls swing at a clean 2.0s; their startup delay is modeled via
		// armyGhoulSpawnDelay on summon, not by slowing their attacks.
		ghoulPet.PseudoStats.MeleeSpeedMultiplier = 1 // guardians are not affected by raid buffs
		ghoulPet.MultiplyMeleeSpeed(sim, ghoulPet.dkOwner.PseudoStats.MeleeSpeedMultiplier)

		if sim.Log != nil {
			sim.Log("Army MeleeSpeedMultiplier: %f, ownerMeleeMultiplier: %f\n", ghoulPet.Character.PseudoStats.MeleeSpeedMultiplier, ghoulPet.dkOwner.PseudoStats.MeleeSpeedMultiplier)
		}
		return
	}

	ghoulPet.MultiplyMeleeSpeed(sim, ghoulPet.dkOwner.PseudoStats.MeleeSpeedMultiplier)

	ghoulPet.EnableDynamicMeleeSpeed(func(amount float64) {
		ghoulPet.MultiplyMeleeSpeed(sim, amount)

		if sim.Log != nil {
			sim.Log("Ghoul MeleeSpeedMultiplier: %f, ownerMeleeMultiplier: %f\n", ghoulPet.Character.PseudoStats.MeleeSpeedMultiplier, ghoulPet.dkOwner.PseudoStats.MeleeSpeedMultiplier)
		}
	})
}

func (dk *Deathknight) ghoulStatInheritance(permanent bool) core.PetStatInheritance {
	ravenousDead := 1.0 + 0.2*float64(dk.Talents.RavenousDead)
	glyphBonus := 0.0
	if dk.HasMajorGlyph(proto.DeathknightMajorGlyph_GlyphOfTheGhoul) {
		glyphBonus = 0.4
	}

	baseStatsScale := glyphBonus + 0.7*ravenousDead

	return func(ownerStats stats.Stats) stats.Stats {
		ownerHitChance := ownerStats[stats.MeleeHit] / core.MeleeHitRatingPerHitChance

		inherited := stats.Stats{
			stats.Stamina:  ownerStats[stats.Stamina] * baseStatsScale,
			stats.Strength: ownerStats[stats.Strength] * baseStatsScale,

			// revert rounding hit rating to match 3.3.5
			stats.MeleeHit:  math.Floor(ownerHitChance) * core.MeleeHitRatingPerHitChance,
			stats.Expertise: math.Floor((math.Floor(ownerHitChance) * PetExpertiseScale)) * core.ExpertisePerQuarterPercentReduction,

			stats.MeleeHaste: ownerStats[stats.MeleeHaste],
		}

		if !permanent {
			// The temporary Raise Dead ghoul also inherits a flat 0.22 of the master's
			// AP (verified in-game via its UnitAttackPower posBuff, out to 826 STR /
			// 2588 AP). The permanent Master-of-Ghouls ghoul does NOT get this channel.
			inherited[stats.AttackPower] = ownerStats[stats.AttackPower] * 0.22
		}

		return inherited
	}
}

func (dk *Deathknight) armyGhoulStatInheritance() core.PetStatInheritance {
	return func(ownerStats stats.Stats) stats.Stats {
		ownerHitChance := ownerStats[stats.MeleeHit] / core.MeleeHitRatingPerHitChance

		return stats.Stats{
			stats.Stamina: ownerStats[stats.Stamina] * 0.2,
			// AP inheritance reverse-engineered from in-game UnitDamage (Army hides this
			// in a non-displayed buff). Data brackets it ~0.054-0.057; we use 0.05525
			// (= 0.065 * 0.85), which sits inside that range. (Old code used 0.065, which
			// over-scales now that the 0.85 pet modifier is applied separately.)
			// 0.056617 from reversing logs
			stats.AttackPower: ownerStats[stats.AttackPower] * 0.056617,

			// revert rounding hit rating to match 3.3.5
			stats.MeleeHit:  math.Floor(ownerHitChance) * core.MeleeHitRatingPerHitChance,
			stats.Expertise: math.Floor((math.Floor(ownerHitChance) * PetExpertiseScale)) * core.ExpertisePerQuarterPercentReduction,

			stats.MeleeHaste: ownerStats[stats.MeleeHaste],
		}
	}
}

func (ghoulPet *GhoulPet) registerClaw() *core.Spell {
	// Claw is gated only by its 1s GCD and the ghoul's energy (40 cost, 10/s
	// regen). This reproduces the combat-log cadence: an opening burst from the
	// full energy bar, then ~one Claw per 4s once energy-starved. Army ghouls
	// previously used a hard 4s cooldown to fake this, which suppressed the burst.
	gcdDuration := time.Second

	return ghoulPet.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 47468},
		SpellSchool: core.SpellSchoolPhysical,
		ProcMask:    core.ProcMaskMeleeMHSpecial,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagIncludeTargetBonusDamage,

		FocusCost: core.FocusCostOptions{
			Cost:   40,
			Refund: 0.8,
		},

		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: gcdDuration,
			},
			IgnoreHaste: true,
		},

		DamageMultiplier: 1.5,
		CritMultiplier:   2,
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := 0 +
				spell.Unit.MHWeaponDamage(sim, spell.MeleeAttackPower()) +
				spell.BonusWeaponDamage()

			result := spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeSpecialHitAndCrit)
			if !result.Landed() {
				spell.IssueRefund(sim)
			}
		},
	})
}
