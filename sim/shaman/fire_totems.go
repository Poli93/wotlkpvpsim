package shaman

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Warmane (SearingTotem sniff + combat logs): the totem's attack (58702) is a 2.2 s cast, finished every 2.212 s on
// average (the server rounds each cast up to its update tick). Its missile flies at 19 yd/s with targets closer than
// 5 yd counting as 5 yd (TrinityCore), so it lands ~263 ms after the cast in melee, and the next cast doesn't wait for
// it. A missile only lands while its totem is up: 26-27 hits per 60 s totem, the first ~2.5 s after the drop.
const (
	searingTotemAttackCycle    = 2210 * time.Millisecond
	searingTotemMinMissileTime = time.Second * 5 / 19
)

func (shaman *Shaman) registerSearingTotemSpell() {
	var dropID int32               // the totem a missile was fired by
	var liveUntil time.Duration    // when the current totem disappears
	var lastAttackAt time.Duration // when the current totem's last attack finishes (its dot's natural end)

	shaman.SearingTotem = shaman.RegisterSpell(core.SpellConfig{
		ActionID:     core.ActionID{SpellID: 58704},
		SpellSchool:  core.SpellSchoolFire,
		ProcMask:     core.ProcMaskEmpty,
		Flags:        SpellFlagTotem | core.SpellFlagAPL,
		MissileSpeed: 19,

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

		BonusHitRating:   float64(shaman.Talents.ElementalPrecision) * core.SpellHitRatingPerHitChance,
		DamageMultiplier: 1 + float64(shaman.Talents.CallOfFlame)*0.05,
		CritMultiplier:   shaman.ElementalCritMultiplier(0),

		Dot: core.DotConfig{
			Aura: core.Aura{
				Label: "SearingTotem",
				OnExpire: func(aura *core.Aura, sim *core.Simulation) {
					// Replaced (Magma Totem, Totem of Wrath, Fire Elemental) before its last attack: the totem is
					// gone, and so are its missiles still in flight. (At the natural end the last tick runs after
					// this, and its missile lands before the totem's 60 s are up.)
					if sim.CurrentTime < lastAttackAt {
						liveUntil = min(liveUntil, sim.CurrentTime)
					}
				},
			},
			// Each tick is an attack cast finishing (27 fit in the totem's 60 s); its damage lands with the missile.
			NumberOfTicks: 27,
			TickLength:    searingTotemAttackCycle,
			StartsAtCast:  true, // the totem's attack timer, not a debuff

			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				// Uses the shaman's spell power at each cast (Warmane: fits per cast, not at the drop).
				baseDamage := sim.Roll(90, 120) + 0.167*dot.Spell.SpellPower()
				result := dot.Spell.CalcDamage(sim, target, baseDamage, dot.Spell.OutcomeMagicHitAndCrit)
				firedBy := dropID
				core.StartDelayedAction(sim, core.DelayedActionOptions{
					DoAt: sim.CurrentTime + max(dot.Spell.TravelTime(), searingTotemMinMissileTime),
					OnAction: func(sim *core.Simulation) {
						if firedBy != dropID || sim.CurrentTime > liveUntil {
							dot.Spell.DisposeResult(result) // its totem is gone
							return
						}
						dot.Spell.DealDamage(sim, result)
					},
				})
			},
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			shaman.MagmaTotem.AOEDot().Cancel(sim)
			shaman.FireElemental.Disable(sim)
			shaman.setTotemOfWrathActive(sim, false)
			dropID++ // a re-dropped totem's predecessor and its missiles are gone
			dot := spell.Dot(sim.GetTargetUnit(0))
			dot.Apply(sim)
			liveUntil = sim.CurrentTime + time.Second*60
			lastAttackAt = sim.CurrentTime + dot.TickLength*time.Duration(dot.NumberOfTicks)
			// +1 needed because of rounding issues with totem tick time.
			shaman.TotemExpirations[FireTotem] = sim.CurrentTime + time.Second*60 + 1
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
