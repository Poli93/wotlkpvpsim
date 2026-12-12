package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// beaconOfLight is the unit wearing the paladin's Beacon of Light and the heals that copy onto it.
type beaconOfLight struct {
	target *core.Unit
	amount float64

	holyLight *core.Spell // 53652, Holy Light's copy
	other     *core.Spell // 53654, every other heal's (TrinityCore has no Flash of Light copy of its own)
}

// registerBeaconOfLightSpell is 53563, on one target at a time. Light's Beacon (53651) covers the whole raid here.
func (paladin *Paladin) registerBeaconOfLightSpell() {
	if !paladin.Talents.BeaconOfLight {
		return
	}
	actionID := core.ActionID{SpellID: 53563}
	duration := time.Minute + core.TernaryDuration(paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfBeaconOfLight), 30*time.Second, 0)

	paladin.beacon.holyLight = paladin.registerBeaconHeal(53652)
	paladin.beacon.other = paladin.registerBeaconHeal(53654)

	paladin.BeaconOfLightAuras = paladin.NewAllyAuraArray(func(unit *core.Unit) *core.Aura {
		return unit.GetOrRegisterAura(core.Aura{
			Label:    "Beacon of Light-" + paladin.Label,
			ActionID: actionID,
			Duration: duration,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				paladin.beacon.target = aura.Unit
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				if paladin.beacon.target == aura.Unit {
					paladin.beacon.target = nil
				}
			},
		})
	})

	paladin.BeaconOfLight = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    actionID,
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL,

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
			if old := paladin.beacon.target; old != nil && old != target {
				paladin.BeaconOfLightAuras.Get(old).Deactivate(sim)
			}
			paladin.BeaconOfLightAuras.Get(target).Activate(sim)
		},
	})
}

// registerBeaconHeal is one of the copies, cast for the amount given. It can't crit and ignores the paladin's
// modifiers, so only the beacon target's healing taken reaches it.
func (paladin *Paladin) registerBeaconHeal(spellID int32) *core.Spell {
	return paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: spellID},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagIgnoreAttackerModifiers | core.SpellFlagNoOnCastComplete,

		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: 0.5,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealHealing(sim, target, paladin.beacon.amount, spell.OutcomeAlwaysHit)
		},
	})
}

// copyToBeacon is spell_pal_light_s_beacon: a heal on anyone but the beacon target casts the copy on the beacon
// target for 100% of the heal (amount: beforeHealingTaken), overheal included, so only the beacon target's own
// healing taken reaches the copy. Warmane's raid logs (27 logs, 46k heal/copy pairs: Vampiric Blood, Guardian
// Spirit, Mutated Infection on the healed unit don't change the copy) and WotLK Classic copy the heal before the
// healed unit's healing taken, as AzerothCore does; TrinityCore copies HealInfo::GetHeal, after it.
func (paladin *Paladin) copyToBeacon(sim *core.Simulation, healed *core.Unit, copySpell *core.Spell, amount float64) {
	target := paladin.beacon.target
	if target == nil || target == healed || copySpell == nil || amount <= 0 {
		return
	}
	paladin.beacon.amount = amount
	copySpell.Cast(sim, target)
}

// beforeHealingTaken is a heal of spell that landed on target for heal, without target's healing taken
// (Spell.applyTargetHealingModifiers): the paladin's side of the heal, crit included.
func beforeHealingTaken(spell *core.Spell, target *core.Unit, heal float64) float64 {
	if spell.Flags.Matches(core.SpellFlagIgnoreTargetModifiers) {
		return heal
	}
	taken := target.PseudoStats.HealingTakenMultiplier
	if spell.Flags.Matches(core.SpellFlagCasterHealingReceived) {
		taken *= spell.Unit.AttackTables[target.UnitIndex].HealingDealtMultiplier
	}
	if taken <= 0 {
		return 0
	}
	return heal / taken
}
