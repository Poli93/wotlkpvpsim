package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// sacredShieldState is the unit wearing the paladin's Sacred Shield and when its next absorb may go on.
type sacredShieldState struct {
	target      *core.Unit
	cooldownEnd time.Duration
}

const sacredShieldTag = "Sacred Shield"

// sacredShieldEffectMultiplier is Divine Guardian's SPELLMOD_EFFECT1, 10% a point on effect 0 of 53601 and 58597.
func (paladin *Paladin) sacredShieldEffectMultiplier() float64 {
	return 1 + 0.1*float64(paladin.Talents.DivineGuardian)
}

// sacredShieldDuration is a duration with Divine Guardian's SPELLMOD_DURATION, 50% a point on 53601 and 58597.
func (paladin *Paladin) sacredShieldDuration(base time.Duration) time.Duration {
	return base * time.Duration(100+50*paladin.Talents.DivineGuardian) / 100
}

// SacredShieldCooldown is spell_pal_sacred_shield_dummy's cooldown: 53601's effect 0 in whole seconds, which
// Divine Guardian's effect mod reaches too (6, 6.6 → 6, 7.2 → 7). T8's 4 piece sets it to 4.
func (paladin *Paladin) SacredShieldCooldown() time.Duration {
	if paladin.holyItems.t8SacredShield {
		return 4 * time.Second
	}
	return time.Duration(int32(6*paladin.sacredShieldEffectMultiplier())) * time.Second
}

// sacredShieldAbsorb is spell_pal_sacred_shield's amount: 500 with the effect mod, plus 75% of the healing spell
// power with the effect mod, and Strength of Wrynn's 30% on the sum. No healing done percents.
func (paladin *Paladin) sacredShieldAbsorb(spell *core.Spell) float64 {
	effectMul := paladin.sacredShieldEffectMultiplier()
	amount := float64(int32(500 * effectMul))
	amount += float64(int32(float64(int32(spell.SpellPower()*0.75)) * effectMul))
	if paladin.strengthOfWrynn {
		amount += float64(int32(amount * 0.3))
	}
	return amount
}

// sacredShieldFlashCrit is 58597's +50% crit for Flash of Light, which only counts when the healed unit cast the
// shield itself: the paladin's Flash of Light on himself under his own absorb.
func (paladin *Paladin) sacredShieldFlashCrit(target *core.Unit) float64 {
	if paladin.SacredShieldAbsorb == nil || target != &paladin.Unit || !paladin.SacredShieldAbsorb.Shield(target).IsActive() {
		return 0
	}
	return 50 * core.CritRatingPerCritChance
}

// registerSacredShieldSpell is 53601, on one target at a time. 58597's absorb goes on at a hit taken, at most once
// a cooldown, which starts then; a refresh of the aura keeps the clock, a new aura has none. The script
// is the same in TrinityCore and AzerothCore.
func (paladin *Paladin) registerSacredShieldSpell() {
	actionID := core.ActionID{SpellID: 53601}
	state := &paladin.sacredShield
	cooldown := paladin.SacredShieldCooldown()

	paladin.SacredShieldAbsorb = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 58597},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

		DamageMultiplier: 1,
		ThreatMultiplier: 0.5,

		Shield: core.ShieldConfig{
			AbsorbPriority: core.AbsorbPrioritySacredShield,
			Aura: core.Aura{
				Label:    "Sacred Shield Absorb",
				Duration: paladin.sacredShieldDuration(time.Second * 6),
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.Shield(target).Apply(sim, paladin.sacredShieldAbsorb(spell))
		},
	})

	paladin.SacredShieldAuras = paladin.NewAllyAuraArray(func(unit *core.Unit) *core.Aura {
		return unit.GetOrRegisterAura(core.Aura{
			Label:    "Sacred Shield-" + paladin.Label,
			Tag:      sacredShieldTag,
			ActionID: actionID,
			Duration: paladin.sacredShieldDuration(time.Second * 30),
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				state.target = aura.Unit
				state.cooldownEnd = sim.CurrentTime
			},
			OnSpellHitTaken: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				// a hit that a shield took whole still procs
				if !result.Landed() || spell.Unit.Type != core.EnemyUnit || sim.CurrentTime < state.cooldownEnd {
					return
				}
				state.cooldownEnd = sim.CurrentTime + cooldown
				paladin.SacredShieldAbsorb.Cast(sim, aura.Unit)
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				if state.target == aura.Unit {
					state.target = nil
				}
			},
		})
	})

	paladin.SacredShield = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.12,
			Multiplier: 1 - 0.02*float64(paladin.Talents.Benediction),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			if old := state.target; old != nil && old != target {
				paladin.SacredShieldAuras.Get(old).Deactivate(sim)
			}
			paladin.SacredShieldAuras.Get(target).Activate(sim)
		},
	})
}
