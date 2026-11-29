package shaman

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// The Searing Totem itself, as a pet, so its attack shows up as a cast in the timeline (like Mirror Image).
//
// Warmane (SearingTotem / SearingTotemNew sniffs + combat logs): the totem's attack (58702) is a 2.2 s cast that
// haste doesn't change, started ~20-30 ms after the drop and again right after each cast finishes, on the server's
// next map update (2.21 s per attack). Its missile flies at 19 yd/s with targets closer than 5 yd counting as 5 yd
// (TrinityCore), so it lands ~263 ms after the cast in melee, and the next cast doesn't wait for it. A missile only
// lands while its totem is up: 26-27 hits per 60 s totem, the first ~2.5 s after the drop.
//
// The attack uses the shaman's spell power (at each cast), spell hit, spell crit and damage modifiers, like the
// shaman's own spell did before. The pet's own stats (pets get their own copy of raid buffs) are ignored.
const (
	searingTotemDuration       = time.Second * 60
	searingTotemAttacks        = 27 // attack casts that finish within the 60 s
	searingTotemCastTime       = time.Millisecond * 2200
	searingTotemCastRounding   = time.Millisecond * 10 // next map update after a cast finishes
	searingTotemMinMissileTime = time.Second * 5 / 19
)

type SearingTotemPet struct {
	core.Pet

	shamanOwner *Shaman
	Attack      *core.Spell

	dropID int32 // which drop this totem is; missiles and queued casts of an earlier drop are discarded
}

func (shaman *Shaman) NewSearingTotemPet() *SearingTotemPet {
	totem := &SearingTotemPet{
		Pet:         core.NewPet("Searing Totem", &shaman.Character, stats.Stats{}, searingTotemNoInheritance, false, true),
		shamanOwner: shaman,
	}
	shaman.AddPet(totem)
	return totem
}

func searingTotemNoInheritance(_ stats.Stats) stats.Stats {
	return stats.Stats{}
}

func (totem *SearingTotemPet) GetPet() *core.Pet {
	return &totem.Pet
}

func (totem *SearingTotemPet) Initialize() {
	totem.registerAttack()
}

func (totem *SearingTotemPet) Reset(_ *core.Simulation) {
}

// The totem's casts are chained from the previous cast's completion (see queueAttack), which also works before the
// pull, so there is no rotation: park the GCD for the totem's lifetime (dismissing the pet cancels it).
func (totem *SearingTotemPet) ExecuteCustomRotation(sim *core.Simulation) {
	totem.WaitUntil(sim, sim.CurrentTime+searingTotemDuration)
}

// summon drops a fresh totem, replacing the current one (and its missiles in flight). No-op without the pet (see
// NewShaman).
func (totem *SearingTotemPet) summon(sim *core.Simulation) {
	if totem == nil {
		return
	}
	if totem.IsEnabled() {
		totem.Disable(sim)
	}
	totem.dropID++
	totem.EnableWithTimeout(sim, totem, searingTotemDuration)
	// The totem stands where the shaman dropped it.
	totem.DistanceFromTarget = totem.shamanOwner.DistanceFromTarget
	totem.queueAttack(sim)
}

func (totem *SearingTotemPet) dismiss(sim *core.Simulation) {
	if totem != nil && totem.IsEnabled() {
		totem.Disable(sim)
	}
}

// queueAttack starts the next attack on the next map update.
func (totem *SearingTotemPet) queueAttack(sim *core.Simulation) {
	dropID := totem.dropID
	core.StartDelayedAction(sim, core.DelayedActionOptions{
		DoAt: sim.CurrentTime + searingTotemCastRounding,
		OnAction: func(sim *core.Simulation) {
			if totem.IsEnabled() && totem.dropID == dropID {
				totem.Attack.Cast(sim, totem.CurrentTarget)
			}
		},
	})
}

func (totem *SearingTotemPet) registerAttack() {
	shaman := totem.shamanOwner
	bonusHit := float64(shaman.Talents.ElementalPrecision) * core.SpellHitRatingPerHitChance
	callOfFlame := 1 + float64(shaman.Talents.CallOfFlame)*0.05

	totem.Attack = totem.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 58702},
		SpellSchool: core.SpellSchoolFire,
		ProcMask:    core.ProcMaskEmpty,
		// The shaman's damage modifiers are applied below, and on-hit effects see the hit as the shaman's (below).
		Flags:        core.SpellFlagIgnoreAttackerModifiers | core.SpellFlagNoOnDamageDealt,
		MissileSpeed: 19,

		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				CastTime: searingTotemCastTime,
			},
			IgnoreHaste: true,
		},

		DamageMultiplier: callOfFlame,
		CritMultiplier:   shaman.ElementalCritMultiplier(0),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			totem.queueAttack(sim)

			// The shaman's hit, crit and damage modifiers at this cast, in place of the pet's own.
			spell.BonusHitRating = shaman.GetStat(stats.SpellHit) - totem.GetStat(stats.SpellHit) + bonusHit
			spell.BonusCritRating = shaman.GetStat(stats.SpellCrit) - totem.GetStat(stats.SpellCrit)
			spell.DamageMultiplier = callOfFlame *
				shaman.PseudoStats.DamageDealtMultiplier *
				shaman.PseudoStats.SchoolDamageDealtMultiplier[spell.SchoolIndex] *
				shaman.AttackTables[target.UnitIndex].DamageDealtMultiplier

			// The shaman's spell power at each cast (Warmane: fits per cast, not at the drop).
			spellPower := shaman.GetStat(stats.SpellPower) + shaman.PseudoStats.MobTypeSpellPower
			baseDamage := sim.Roll(90, 120) + 0.167*spellPower
			result := spell.CalcDamage(sim, target, baseDamage, spell.OutcomeMagicHitAndCrit)

			dropID := totem.dropID
			core.StartDelayedAction(sim, core.DelayedActionOptions{
				DoAt: sim.CurrentTime + max(spell.TravelTime(), searingTotemMinMissileTime),
				OnAction: func(sim *core.Simulation) {
					if !totem.IsEnabled() || totem.dropID != dropID {
						spell.DisposeResult(result) // its totem is gone
						return
					}
					spell.DealDamage(sim, result) // logs and metrics on the totem
					// On-hit effects (the shaman's Lightweave and trinkets, the target's Judgement of Wisdom, ...)
					// see the hit as the shaman's Searing Totem, as before the totem was a pet: dealer, then target.
					shaman.OnSpellHitDealt(sim, shaman.SearingTotem, result)
					result.Target.OnSpellHitTaken(sim, shaman.SearingTotem, result)
				},
			})
		},
	})
}
