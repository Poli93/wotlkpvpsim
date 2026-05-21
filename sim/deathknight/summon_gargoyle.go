package deathknight

import (
	//"math/rand"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func (dk *Deathknight) registerSummonGargoyleCD() {
	if !dk.Talents.SummonGargoyle {
		return
	}

	dk.SummonGargoyleAura = dk.RegisterAura(core.Aura{
		Label:    "Summon Gargoyle",
		ActionID: core.ActionID{SpellID: 49206},
		Duration: time.Second * 30,
	})

	dk.SummonGargoyle = dk.RegisterSpell(core.SpellConfig{
		ActionID: core.ActionID{SpellID: 49206},
		Flags:    core.SpellFlagAPL,

		RuneCost: core.RuneCostOptions{
			RunicPowerCost: 60,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    dk.NewTimer(),
				Duration: time.Minute * 3,
			},
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
			dk.Gargoyle.EnableWithTimeout(sim, dk.Gargoyle, time.Second*30)
			dk.Gargoyle.CancelGCDTimer(sim)

			// Add a dummy aura to show in metrics
			dk.SummonGargoyleAura.Activate(sim)

			// Start casting after a 2.5s delay to simulate the summon animation
			pa := core.PendingAction{
				NextActionAt: sim.CurrentTime + dk.GargoyleSummonDelay,
				Priority:     core.ActionPriorityAuto,
				OnAction: func(s *core.Simulation) {
					dk.OnGargoyleStartFirstCast()
					dk.Gargoyle.nextUpdate = s.CurrentTime
					dk.Gargoyle.ExecuteCustomRotation(s)
					//dk.Gargoyle.GargoyleStrike.Cast(sim, dk.CurrentTarget)
				},
			}
			sim.AddPendingAction(&pa)
		},
	})

	dk.AddMajorCooldown(core.MajorCooldown{
		Spell: dk.SummonGargoyle,
		Type:  core.CooldownTypeDPS,
	})
	if dk.Inputs.IsDps {
		// We use this for defining the min cast time of gargoyle,
		// but we don't cast it with the MCD system in the dps sim
		dk.GetMajorCooldown(dk.SummonGargoyle.ActionID).Disable()
	}
}

type GargoylePet struct {
	core.Pet

	dkOwner *Deathknight

	GargoyleStrike *core.Spell
	nextUpdate     time.Duration
}

func (dk *Deathknight) NewGargoyle() *GargoylePet {
	// Remove any hit that would be given by NocS as it does not translate to pets
	var nocsHit float64
	if dk.nervesOfColdSteelActive() {
		nocsHit = float64(dk.Talents.NervesOfColdSteel) * core.MeleeHitRatingPerHitChance
	}
	if dk.HasDraeneiHitAura {
		nocsHit += 1 * core.MeleeHitRatingPerHitChance
	}

	gargoyle := &GargoylePet{
		Pet: core.NewPet("Gargoyle", &dk.Character, stats.Stats{
			stats.Stamina:  1000,
			stats.SpellHit: -nocsHit * PetSpellHitScale,
		}, func(ownerStats stats.Stats) stats.Stats {
			return stats.Stats{
				stats.AttackPower: ownerStats[stats.AttackPower],
				stats.SpellHit:    ownerStats[stats.MeleeHit] * PetSpellHitScale,
				stats.SpellHaste:  ownerStats[stats.MeleeHaste] * PetSpellHasteScale,
			}
		}, false, true),
		dkOwner: dk,
	}

	// NightOfTheDead
	gargoyle.PseudoStats.DamageTakenMultiplier *= 1.0 - float64(dk.Talents.NightOfTheDead)*0.45

	gargoyle.OnPetEnable = func(sim *core.Simulation) {
		gargoyle.PseudoStats.CastSpeedMultiplier = 1 // guardians are not affected by raid buffs
		gargoyle.MultiplyCastSpeed(dk.PseudoStats.MeleeSpeedMultiplier)
	}

	dk.AddPet(gargoyle)

	return gargoyle
}

func (garg *GargoylePet) GetPet() *core.Pet {
	return &garg.Pet
}

func (garg *GargoylePet) Initialize() {
	garg.registerGargoyleStrikeSpell()
}

func (garg *GargoylePet) Reset(_ *core.Simulation) {
	garg.nextUpdate = 0
}

/*
func (garg *GargoylePet) ExecuteCustomRotation(sim *core.Simulation) {
	// If the current time hasn't reached our scheduled next update, it means the cast finished and we are currently simulating server lag.
	if sim.CurrentTime < garg.nextUpdate {
		garg.WaitUntil(sim, garg.nextUpdate)
		return
	}

	success := garg.GargoyleStrike.Cast(sim, garg.CurrentTarget)
	if success {
		// triangular distribution based on empirical histogram percentages.
		chance := sim.RandomFloat("Gargoyle Delay")
		var delay float64

		if chance <= 0.01 {
			delay = sim.Roll(0, 200)

		} else {
			delay = sim.Roll(100, 300) + sim.Roll(100, 300)
		}

		warmaneDelay := time.Duration(delay) * time.Millisecond

		garg.nextUpdate = sim.CurrentTime + garg.GargoyleStrike.CurCast.CastTime + warmaneDelay

	} else {
		garg.WaitUntil(sim, sim.CurrentTime+time.Millisecond*100)
	}
} */

func (garg *GargoylePet) ExecuteCustomRotation(sim *core.Simulation) {
	// If the current time hasn't reached our scheduled next update,
	// it means the cast finished and we are currently simulating server lag.
	if sim.CurrentTime < garg.nextUpdate {
		garg.WaitUntil(sim, garg.nextUpdate)
		return
	}

	success := garg.GargoyleStrike.Cast(sim, garg.CurrentTarget)
	if success {
		//triangular distribution strictly bounded between 200ms and 600ms.
		//delay := float64(sim.Roll(100, 300) + sim.Roll(100, 300))

		// triangular distribution based on empirical histogram percentages.
		chance := sim.RandomFloat("Gargoyle Delay")
		var delay float64

		if chance <= 0.01 {
			delay = sim.Roll(0, 200)

		} else {
			delay = sim.Roll(100, 300) + sim.Roll(100, 300)
		}

		warmaneDelay := time.Duration(delay) * time.Millisecond

		garg.nextUpdate = sim.CurrentTime + garg.GargoyleStrike.CurCast.CastTime + warmaneDelay

	} else {
		garg.WaitUntil(sim, sim.CurrentTime+time.Millisecond*100)
	}
}

func (garg *GargoylePet) registerGargoyleStrikeSpell() {
	attackPowerModifier := (1.0 + 0.04*float64(garg.dkOwner.Talents.Impurity)) / 3.0

	garg.GargoyleStrike = garg.RegisterSpell(core.SpellConfig{
		ActionID:     core.ActionID{SpellID: 51963},
		SpellSchool:  core.SpellSchoolNature,
		ProcMask:     core.ProcMaskSpellDamage,
		MissileSpeed: 20,

		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				CastTime: time.Millisecond * 2000,
			},
			// removed static 400ms hackfix
		},

		DamageMultiplier: 1,
		CritMultiplier:   1.5,
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := 2.05*sim.Roll(51, 69) + attackPowerModifier*spell.MeleeAttackPower()
			result := spell.CalcDamage(sim, target, baseDamage, spell.OutcomeMagicHitAndCrit)

			spell.DealDamage(sim, result)

			// implement warmane delay:
			// pets have no spell queue, and thus suffer from servertick
			// afaik trinitycore and azerothcore are using 250-400ms, need further research
			// Based on log analysis in Warmane, the AI delay fluctuates between ~150ms and ~400ms.
			//warmaneDelay := time.Duration(sim.Roll(150, 500)) * time.Millisecond

			//warmaneDelay := time.Duration(sim.Roll(200, 600)) * time.Millisecond
			// triangular distribution random delay
			// triangular distribution centered around 0-600ms
			//delay1 := sim.Roll(0, 300)
			//delay2 := sim.Roll(0, 300)

			// triangular distribution centered around 200-400ms
			//delay1 := sim.Roll(100, 250)
			//delay2 := sim.Roll(100, 250)

			//warmaneDelay := time.Duration(delay1 + delay2) * time.Millisecond
			//totalTurnaround := spell.CurCast.CastTime + warmaneDelay

			// Generate a normally distributed random delay.
			// StdDev: 75ms (Controls the spread. 99% of casts will fall between 164ms and 614ms)
			//delay := rand.NormFloat64() * 75.0 + 389.0

			// Clamp the extreme edge cases exactly to the histogram's bounds
			//if delay < 0 {
			//	delay = 0
			//} else if delay > 600 {
			//	delay = 600
			//}

			// triangular distribution based on empirical histogram percentages.
			/*
				chance := sim.RandomFloat("Gargoyle Delay")
				var delay float64

				if chance <= 0.01 {
					delay = sim.Roll(0, 200)

				} else if chance <= 0.95 {
					delay = sim.Roll(150, 250) + sim.Roll(150, 250)

				} else {
					delay = sim.Roll(500, 650)
				}

				warmaneDelay := time.Duration(delay) * time.Millisecond
			*/

			//warmaneDelay := time.Duration(delay) * time.Millisecond

			// warmane soft cap or DR on casts
			// As cast speed exceeds 1.0s, the server update loop struggles to keep up.
			// This compresses the turnaround time asymptotically, allowing rare 34-35 casts
			// with perfect RNG, but mathematically restricting the average to ~32-33 casts.
			//threshold := time.Millisecond * 1000
			//if totalTurnaround < threshold {
			//	speedExcess := threshold - totalTurnaround
			//	compressedExcess := time.Duration(float64(speedExcess) * 0.50)
			//	totalTurnaround = threshold - compressedExcess

			//	warmaneDelay = totalTurnaround - spell.CurCast.CastTime
			//}

			/*
				core.StartDelayedAction(sim, core.DelayedActionOptions{
					DoAt:     sim.CurrentTime + warmaneDelay,
					Priority: core.ActionPriorityAuto,
					OnAction: func(_ *core.Simulation) {
						if garg.IsEnabled() {
							garg.GargoyleStrike.Cast(sim, garg.CurrentTarget)
						}
					},
				}) */
		},
	})
}
