package shaman

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (shaman *Shaman) registerSearingTotemSpell() {
	shaman.SearingTotem = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 58704},
		SpellSchool: core.SpellSchoolFire,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       SpellFlagTotem | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.07,
			Multiplier: 1 -
				0.05*float64(shaman.Talents.TotemicFocus) -
				0.02*float64(shaman.Talents.MentalQuickness),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: time.Second,
			},
		},

		// The totem's 60 s on the target, so APLs can check it (dotIsActive / dotRemainingTime). It deals no damage:
		// the totem pet casts the attacks (searing_totem_pet.go).
		Dot: core.DotConfig{
			Aura: core.Aura{
				Label: "SearingTotem",
				OnExpire: func(aura *core.Aura, sim *core.Simulation) {
					// Expired or replaced (Magma Totem, Totem of Wrath, Fire Elemental): the totem is gone, and so
					// are its missiles still in flight.
					shaman.SearingTotemPet.dismiss(sim)
				},
			},
			NumberOfTicks: 1,
			TickLength:    searingTotemDuration,
			StartsAtCast:  true, // the totem's timer, not a debuff
			OnTick:        func(_ *core.Simulation, _ *core.Unit, _ *core.Dot) {},
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			shaman.MagmaTotem.AOEDot().Cancel(sim)
			shaman.FireElemental.Disable(sim)
			shaman.setTotemOfWrathActive(sim, false)
			spell.Dot(sim.GetTargetUnit(0)).Apply(sim)
			shaman.SearingTotemPet.summon(sim) // after the Apply: a re-drop expires the previous totem first
			// +1 needed because of rounding issues with totem tick time.
			shaman.TotemExpirations[FireTotem] = sim.CurrentTime + searingTotemDuration + 1
		},
	})
}

func (shaman *Shaman) registerMagmaTotemSpell() {
	shaman.MagmaTotem = shaman.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 58734},
		SpellSchool: core.SpellSchoolFire,
		ProcMask:    core.ProcMaskEmpty,
		// Warmane (SearingTotemNew sniff): each pulse's damage arrives in the same ms as the pulse, on a fixed 2 s
		// grid, so the pulses aren't batched.
		Flags: SpellFlagTotem | core.SpellFlagAPL | core.SpellFlagNoHostileBatch,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.27,
			Multiplier: 1 -
				0.05*float64(shaman.Talents.TotemicFocus) -
				0.02*float64(shaman.Talents.MentalQuickness),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: time.Second,
			},
		},

		BonusHitRating:   float64(shaman.Talents.ElementalPrecision) * core.SpellHitRatingPerHitChance,
		DamageMultiplier: 1 + float64(shaman.Talents.CallOfFlame)*0.05,
		CritMultiplier:   shaman.ElementalCritMultiplier(0),

		Dot: core.DotConfig{
			IsAOE: true,
			Aura: core.Aura{
				Label: "MagmaTotem",
			},
			NumberOfTicks: 10,
			TickLength:    time.Second * 2,

			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				baseDamage := 371 + 0.1*dot.Spell.SpellPower()
				baseDamage *= sim.Encounter.AOECapMultiplier()
				for _, aoeTarget := range sim.Encounter.TargetUnits {
					dot.Spell.CalcAndDealDamage(sim, aoeTarget, baseDamage, dot.Spell.OutcomeMagicHitAndCrit)
				}
			},
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			shaman.SearingTotem.Dot(shaman.CurrentTarget).Cancel(sim)
			shaman.FireElemental.Disable(sim)
			shaman.setTotemOfWrathActive(sim, false)
			spell.AOEDot().Apply(sim)
			// +1 needed because of rounding issues with totem tick time.
			shaman.TotemExpirations[FireTotem] = sim.CurrentTime + time.Second*20 + 1
		},
	})
}
