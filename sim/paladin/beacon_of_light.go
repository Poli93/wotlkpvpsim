package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (paladin *Paladin) registerBeaconOfLightSpell() {
	if !paladin.Talents.BeaconOfLight {
		return
	}

	BoLDuration := time.Second * time.Duration(60+core.TernaryInt32(paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfBeaconOfLight), 30, 0))

	actionID := core.ActionID{SpellID: 53563}

	var beaconHealAmount float64

	beaconHeal := paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 53652},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful,

		DamageMultiplier: 1,
		ThreatMultiplier: 0.5,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealHealing(sim, target, beaconHealAmount, spell.OutcomeAlwaysHit)
		},
	})

	beaconAura := paladin.RegisterAura(core.Aura{
		Label:    "Beacon of Light",
		ActionID: actionID,
		//Duration: time.Minute,
		Duration: BoLDuration,
		OnHealDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if paladin.BeaconTarget == nil {
				return
			}
			if spell == paladin.HolyLight { // TODO: add other spells
				// TODO: overhealing needs to be included and multiplicativity with modifiers
				amount := result.Damage //+ result.PreOutcomeDamage //+ result.HealingString()// + result.Overkill //
				if amount > 0 {
					beaconHealAmount = amount
					beaconHeal.Cast(sim, paladin.BeaconTarget)
				}
			}
		},
	})

	beaconAuras := paladin.NewAllyAuraArray(func(target *core.Unit) *core.Aura {
		return target.GetOrRegisterAura(core.Aura{
			Label:    "Beacon of Light-" + paladin.Label,
			ActionID: actionID,
			Duration: BoLDuration,
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				if paladin.BeaconTarget == aura.Unit {
					paladin.BeaconTarget = nil
				}
			},
		})
	})

	paladin.BeaconOfLight = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		Flags:       core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.35,
			Multiplier: 1 - 0.02*float64(paladin.Talents.Benediction),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			if paladin.BeaconTarget != nil {
				beaconAuras.Get(paladin.BeaconTarget).Deactivate(sim)
			}
			paladin.BeaconTarget = target
			beaconAuras.Get(target).Activate(sim)
			beaconAura.Activate(sim)
		},
	})
}
