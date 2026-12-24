package shaman

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (shaman *Shaman) newTotemSpellConfig(baseCost float64, spellID int32) core.SpellConfig {
	return core.SpellConfig{
		ActionID: core.ActionID{SpellID: spellID},
		Flags:    SpellFlagTotem | core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: baseCost,
			Multiplier: 1 -
				0.05*float64(shaman.Talents.TotemicFocus) -
				0.02*float64(shaman.Talents.MentalQuickness),
		},
	}
}

func (shaman *Shaman) registerWrathOfAirTotemSpell() {
	config := shaman.newTotemSpellConfig(0.11, 3738)
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		shaman.TotemExpirations[AirTotem] = sim.CurrentTime + time.Second*300
	}
	shaman.WrathOfAirTotem = shaman.RegisterSpell(config)
}

func (shaman *Shaman) registerWindfuryTotemSpell() {
	config := shaman.newTotemSpellConfig(0.11, 8512)
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		shaman.TotemExpirations[AirTotem] = sim.CurrentTime + time.Second*300
	}
	shaman.WindfuryTotem = shaman.RegisterSpell(config)
}

func (shaman *Shaman) registerManaSpringTotemSpell() {
	config := shaman.newTotemSpellConfig(0.04, 58774)
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		shaman.TotemExpirations[WaterTotem] = sim.CurrentTime + time.Second*300
	}
	shaman.ManaSpringTotem = shaman.RegisterSpell(config)
}

func (shaman *Shaman) registerHealingStreamTotemSpell() {
	config := shaman.newTotemSpellConfig(0.03, 58757)
	// Warmane: Restorative Totems' 15% a point and the glyph's 20% add up and scale the whole tick, healing power
	// included: (25 + 0.0827 SP) x (1 + RT + glyph). In-game at 655 spell power: 79-80 bare, 130-131 with 3/3 and
	// the glyph (additive 130.6; multiplied would be 137.8). TrinityCore puts them on the 25 only, AzerothCore
	// multiplies them on the whole tick.
	bonus := 1 + 0.15*float64(shaman.Talents.RestorativeTotems)
	if shaman.HasMajorGlyph(proto.ShamanMajorGlyph_GlyphOfHealingStreamTotem) {
		bonus += 0.2
	}
	hsHeal := shaman.RegisterSpell(core.SpellConfig{
		ActionID:         core.ActionID{SpellID: 52042},
		SpellSchool:      core.SpellSchoolNature,
		ProcMask:         core.ProcMaskEmpty,
		Flags:            core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,
		DamageMultiplier: shaman.healingMultiplier(),
		CritMultiplier:   1,
		ThreatMultiplier: shaman.healingThreat(),
		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			healing := (25 + 0.0827*shaman.healingPower(spell, target)) * bonus
			spell.CalcAndDealHealing(sim, target, healing, spell.OutcomeHealing)
		},
	})
	config.Hot = core.DotConfig{
		Aura: core.Aura{
			Label: "HealingStreamHot",
		},
		NumberOfTicks: 150,
		TickLength:    time.Second * 2,
		OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
			hsHeal.Cast(sim, target)
		},
	}
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
		shaman.TotemExpirations[WaterTotem] = sim.CurrentTime + time.Second*300
		for _, unit := range shaman.healingStreamTargets() {
			spell.Hot(unit).Activate(sim)
		}
	}
	shaman.HealingStreamTotem = shaman.RegisterSpell(config)
}

// healingStreamTargets are the totem's party: the shaman's party members and, in a healing encounter, their pets
// (TC TARGET_CHECK_PARTY takes a member's pet).
func (shaman *Shaman) healingStreamTargets() []*core.Unit {
	var units []*core.Unit
	for _, agent := range shaman.Party.Players {
		units = append(units, &agent.GetCharacter().Unit)
	}
	for _, pet := range shaman.Party.Pets {
		if unit := &pet.GetPet().Unit; unit.IsHealerRaidPet() {
			units = append(units, unit)
		}
	}
	return units
}

func (shaman *Shaman) registerTotemOfWrathSpell() {
	config := shaman.newTotemSpellConfig(0.05, 57722)
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		// Totem of Wrath takes the fire slot: it replaces any other fire totem, Fire Elemental included.
		shaman.MagmaTotem.AOEDot().Cancel(sim)
		if searingTotemDot := shaman.SearingTotem.Dot(sim.GetTargetUnit(0)); searingTotemDot != nil {
			searingTotemDot.Cancel(sim)
		}
		shaman.FireElemental.Disable(sim)

		shaman.TotemExpirations[FireTotem] = sim.CurrentTime + time.Second*300
		shaman.setTotemOfWrathActive(sim, true)
	}
	shaman.TotemOfWrath = shaman.RegisterSpell(config)

	shaman.Env.RegisterOnTargetAppear(func(sim *core.Simulation, target *core.Unit) {
		if shaman.totemOfWrathActive {
			core.TotemOfWrathDebuff(target).Activate(sim)
		}
	})
}

// setTotemOfWrathActive turns this shaman's Totem of Wrath effects (the raid spell power buff and
// the 3% crit debuff) on or off. Any other fire totem (Fire Elemental, Searing, Magma, Flametongue)
// replaces Totem of Wrath, so its effects must go away until Totem of Wrath is dropped again.
func (shaman *Shaman) setTotemOfWrathActive(sim *core.Simulation, active bool) {
	if shaman.Totems.Fire != proto.FireTotem_TotemOfWrath {
		return
	}
	shaman.totemOfWrathActive = active

	if active {
		for _, target := range sim.Encounter.TargetUnits {
			core.TotemOfWrathDebuff(target).Activate(sim)
		}
		for _, unit := range sim.Raid.AllUnits {
			if aura := unit.GetAura("Totem of Wrath"); aura != nil {
				aura.Activate(sim)
			}
		}
		return
	}

	for _, target := range sim.Encounter.TargetUnits {
		// A permanent debuff comes from the Debuffs settings (another shaman's totem), so leave it.
		if aura := target.GetAura("Totem of Wrath Debuff"); aura != nil && aura.Duration != core.NeverExpires {
			aura.Deactivate(sim)
		}
	}

	// The spell power buff is one shared raid buff, so keep it while another shaman's Totem of Wrath is still down.
	for _, party := range sim.Raid.Parties {
		for _, agent := range party.Players {
			if other, ok := agent.(ShamanAgent); ok && other.GetShaman() != shaman && other.GetShaman().totemOfWrathActive {
				return
			}
		}
	}
	for _, unit := range sim.Raid.AllUnits {
		if aura := unit.GetAura("Totem of Wrath"); aura != nil {
			aura.Deactivate(sim)
		}
	}
}

func (shaman *Shaman) registerFlametongueTotemSpell() {
	config := shaman.newTotemSpellConfig(0.11, 58656)
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		shaman.TotemExpirations[FireTotem] = sim.CurrentTime + time.Second*300
		shaman.setTotemOfWrathActive(sim, false)
	}
	shaman.FlametongueTotem = shaman.RegisterSpell(config)
}

func (shaman *Shaman) registerStrengthOfEarthTotemSpell() {
	config := shaman.newTotemSpellConfig(0.1, 58643)
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		shaman.TotemExpirations[EarthTotem] = sim.CurrentTime + time.Second*300
	}
	shaman.StrengthOfEarthTotem = shaman.RegisterSpell(config)
}

func (shaman *Shaman) registerTremorTotemSpell() {
	config := shaman.newTotemSpellConfig(0.02, 8143)
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		shaman.TotemExpirations[EarthTotem] = sim.CurrentTime + time.Second*300
	}
	shaman.TremorTotem = shaman.RegisterSpell(config)
}

func (shaman *Shaman) registerStoneskinTotemSpell() {
	config := shaman.newTotemSpellConfig(0.1, 58753)
	config.ApplyEffects = func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		shaman.TotemExpirations[EarthTotem] = sim.CurrentTime + time.Second*300
	}
	shaman.StoneskinTotem = shaman.RegisterSpell(config)
}

func (shaman *Shaman) registerCallOfTheElements() {
	airTotem := shaman.getAirTotemSpell(shaman.Totems.Air)
	earthTotem := shaman.getEarthTotemSpell(shaman.Totems.Earth)
	fireTotem := shaman.getFireTotemSpell(shaman.Totems.Fire)
	waterTotem := shaman.getWaterTotemSpell(shaman.Totems.Water)

	totalManaCost := 0.0
	anyTotems := false
	if airTotem != nil {
		totalManaCost += airTotem.DefaultCast.Cost
		anyTotems = true
	}
	if earthTotem != nil {
		totalManaCost += earthTotem.DefaultCast.Cost
		anyTotems = true
	}
	if fireTotem != nil {
		totalManaCost += fireTotem.DefaultCast.Cost
		anyTotems = true
	}
	if waterTotem != nil {
		totalManaCost += waterTotem.DefaultCast.Cost
		anyTotems = true
	}

	shaman.RegisterSpell(core.SpellConfig{
		ActionID: core.ActionID{SpellID: 66842},
		Flags:    core.SpellFlagAPL,

		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return anyTotems && shaman.CurrentMana() >= totalManaCost
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// Save GCD timer value, so we can safely reset it between each totem cast.
			nextGcdAt := shaman.GCD.ReadyAt()

			if airTotem != nil {
				shaman.GCD.Set(sim.CurrentTime)
				airTotem.Cast(sim, target)
			}
			if earthTotem != nil {
				shaman.GCD.Set(sim.CurrentTime)
				earthTotem.Cast(sim, target)
			}
			if fireTotem != nil {
				shaman.GCD.Set(sim.CurrentTime)
				fireTotem.Cast(sim, target)
			}
			if waterTotem != nil {
				shaman.GCD.Set(sim.CurrentTime)
				waterTotem.Cast(sim, target)
			}

			shaman.GCD.Set(nextGcdAt)
		},
	})
}

func (shaman *Shaman) getAirTotemSpell(totemType proto.AirTotem) *core.Spell {
	switch totemType {
	case proto.AirTotem_WrathOfAirTotem:
		return shaman.WrathOfAirTotem
	case proto.AirTotem_WindfuryTotem:
		return shaman.WindfuryTotem
	}
	return nil
}

func (shaman *Shaman) getEarthTotemSpell(totemType proto.EarthTotem) *core.Spell {
	switch totemType {
	case proto.EarthTotem_StrengthOfEarthTotem:
		return shaman.StrengthOfEarthTotem
	case proto.EarthTotem_TremorTotem:
		return shaman.TremorTotem
	case proto.EarthTotem_StoneskinTotem:
		return shaman.StoneskinTotem
	}
	return nil
}

func (shaman *Shaman) getFireTotemSpell(totemType proto.FireTotem) *core.Spell {
	switch totemType {
	case proto.FireTotem_TotemOfWrath:
		return shaman.TotemOfWrath
	case proto.FireTotem_SearingTotem:
		return shaman.SearingTotem
	case proto.FireTotem_MagmaTotem:
		return shaman.MagmaTotem
	case proto.FireTotem_FlametongueTotem:
		return shaman.FlametongueTotem
	}
	return nil
}

func (shaman *Shaman) getWaterTotemSpell(totemType proto.WaterTotem) *core.Spell {
	switch totemType {
	case proto.WaterTotem_ManaSpringTotem:
		return shaman.ManaSpringTotem
	case proto.WaterTotem_HealingStreamTotem:
		return shaman.HealingStreamTotem
	}
	return nil
}
