package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Holy sets, librams and glyphs.

// T7 holy
var ItemSetRedemptionRegalia = core.NewItemSet(core.ItemSet{
	Name: "Redemption Regalia",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Holy Shock crit, in holy_shock.go
		},
		4: func(agent core.Agent) {
			// Holy Light cost, in heals.go
		},
	},
})

// T8 holy
var ItemSetAegisRegalia = core.NewItemSet(core.ItemSet{
	Name: "Aegis Regalia",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Holy Mending, in holy_items.go
		},
		4: func(agent core.Agent) {
			// Sacred Shield's cooldown, in sacred_shield.go
		},
	},
})

// T9 holy (Alliance/Horde)
var ItemSetTuralyonsGarb = core.NewItemSet(core.ItemSet{
	Name:            "Turalyon's Garb",
	AlternativeName: "Liadrin's Garb",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// +10 s on the paladin's judgement debuffs: not modelled, the raid's debuffs are set in the UI
		},
		4: func(agent core.Agent) {
			// Infusion of Light's Flash of Light hot, in holy_talents.go
		},
	},
})

// T10 holy
var ItemSetLightswornGarb = core.NewItemSet(core.ItemSet{
	Name: "Lightsworn Garb",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Divine Illumination's healing, in heals.go
		},
		4: func(agent core.Agent) {
			// Holiness, in holy_items.go
		},
	},
})

const (
	libramOfMostlyHolyDeeds = 38364
	libramOfRenewal         = 40705
	libramOfTolerance       = 40268
	libramOfTheResolute     = 45436
	libramOfVeracity        = 47662
	libramOfBlindingLight   = 50460
	// Holy Light rank 13's base points plus die sides
	holyLightMaxBasePoints = 4887 + 557
)

// holyItems is the holy glyphs', sets' and librams' state.
type holyItems struct {
	// the librams' flat healing (SPELLMOD_DAMAGE)
	flatHolyLight, flatHolyShock float64

	t8SacredShield, t9InfusionHot, t10DivineIllumination bool

	glyphHeal       *core.Spell
	glyphHealAmount float64
	glyphTargets    []*core.Unit

	holyMending       *core.Spell
	holyMendingAmount float64

	holiness *core.Aura
	// the Holy Light being cast had its cast time cut by Holiness
	holinessUsed bool

	veracityAura *core.Aura
	veracityIcd  core.Cooldown
	blessedAura  *core.Aura
}

// libramEffects reads the set bonuses the casts check (HasSetBonus can't run once the sim is built) and the
// libram's flat heals.
func (paladin *Paladin) libramEffects() {
	items := &paladin.holyItems
	items.t8SacredShield = paladin.HasSetBonus(ItemSetAegisRegalia, 4)
	items.t9InfusionHot = paladin.HasSetBonus(ItemSetTuralyonsGarb, 4)
	items.t10DivineIllumination = paladin.HasSetBonus(ItemSetLightswornGarb, 2)
	switch paladin.Ranged().ID {
	case libramOfTolerance:
		items.flatHolyLight = 141
	case libramOfTheResolute:
		items.flatHolyLight = 160
	case libramOfMostlyHolyDeeds:
		items.flatHolyShock = 69
	}
}

// flatHealing is the libram's flat heal on a direct heal.
func (paladin *Paladin) flatHealing(spell *core.Spell) float64 {
	switch spell {
	case paladin.HolyLight:
		return paladin.holyItems.flatHolyLight
	case paladin.HolyShockHeal:
		return paladin.holyItems.flatHolyShock
	}
	return 0
}

func (paladin *Paladin) registerHolyItems() {
	paladin.registerGlyphEffects()
	paladin.registerHolyMending()
	paladin.registerHoliness()
	paladin.registerLibramProcs()
}

// registerGlyphEffects: Glyph of Holy Light's splash, and Glyph of Seal of Wisdom (54940), 5% off Holy Light, Flash
// of Light, Holy Shock and Beacon of Light while Seal of Wisdom is up.
func (paladin *Paladin) registerGlyphEffects() {
	if paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfHolyLight) {
		paladin.registerGlyphOfHolyLightHeal()
	}
	if paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfSealOfWisdom) && paladin.SealOfWisdomAura != nil {
		var spells []*core.Spell
		for _, spell := range []*core.Spell{paladin.HolyLight, paladin.FlashOfLight, paladin.HolyShock, paladin.BeaconOfLight} {
			if spell != nil {
				spells = append(spells, spell)
			}
		}
		paladin.SealOfWisdomAura.ApplyOnGain(func(aura *core.Aura, sim *core.Simulation) {
			for _, spell := range spells {
				spell.CostMultiplier -= 0.05
			}
		})
		paladin.SealOfWisdomAura.ApplyOnExpire(func(aura *core.Aura, sim *core.Simulation) {
			for _, spell := range spells {
				spell.CostMultiplier += 0.05
			}
		})
	}
}

// setHolyShockCrit is T7's 2 piece, 10% crit on both of Holy Shock's.
func (paladin *Paladin) setHolyShockCrit() float64 {
	return core.TernaryFloat64(paladin.HasSetBonus(ItemSetRedemptionRegalia, 2), 10*core.CritRatingPerCritChance, 0)
}

func (paladin *Paladin) glyphOfFlashOfLightCrit() float64 {
	return core.TernaryFloat64(paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfFlashOfLight), 5*core.CritRatingPerCritChance, 0)
}

// glyphOfHolyShockCooldown is 63224's -1 s.
func (paladin *Paladin) glyphOfHolyShockCooldown() time.Duration {
	return core.TernaryDuration(paladin.HasMajorGlyph(proto.PaladinMajorGlyph_GlyphOfHolyShock), time.Second, 0)
}

// registerGlyphOfHolyLightHeal is 54968, 10% of a Holy Light on the GlyphOfHolyLightTargets (5 by default) lowest
// in health percent around its target. The user's rules: the Holy Light's own target is left out (AzerothCore's
// filter; TrinityCore's drops the paladin instead), and it doesn't count as a cast (Meteorite Crystal). It can't
// crit and takes none of Holy Light's spell mods, but the paladin's healing done percents apply to it again
// (healingDonePct: Avenging Wrath x1.2 in 330 Warmane splashes, Divinity, T10's Divine Illumination; WotLK
// Classic the same; in both cores it's an ordinary heal), then the splash target's healing taken.
func (paladin *Paladin) registerGlyphOfHolyLightHeal() {
	items := &paladin.holyItems
	items.glyphHeal = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 54968},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreAttackerModifiers,

		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: 0.5,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealHealing(sim, target, items.glyphHealAmount*paladin.healingDonePct(), spell.OutcomeAlwaysHit)
		},
	})
}

// glyphOfHolyLight is spell_pal_glyph_of_holy_light_dummy for a Holy Light that landed: 10% of the effective heal
// when that's at least Holy Light's base points plus die sides, else of the whole heal (same in both cores).
func (paladin *Paladin) glyphOfHolyLight(sim *core.Simulation, target *core.Unit, heal, effective float64) {
	items := &paladin.holyItems
	if items.glyphHeal == nil || heal <= 0 {
		return
	}
	amount := heal
	if effective >= holyLightMaxBasePoints {
		amount = effective
	}
	items.glyphHealAmount = float64(int32(amount * 0.1))
	items.glyphTargets = lowestHealthUnits(items.glyphTargets[:0], paladin.Env.Raid, target, 8, int(paladin.GlyphOfHolyLightTargets))
	for _, unit := range items.glyphTargets {
		items.glyphHeal.Cast(sim, unit)
	}
}

// registerHolyMending is T8's 2 piece, spell_pal_t8_2p_bonus: a Holy Shock crit puts 64891 on its target, 15% of the
// heal over 3 ticks. Each tick takes the healing done percents and the target's healing taken.
func (paladin *Paladin) registerHolyMending() {
	if !paladin.HasSetBonus(ItemSetAegisRegalia, 2) {
		return
	}
	items := &paladin.holyItems
	items.holyMending = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 64891},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: 0.5,

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Holy Mending",
			},
			NumberOfTicks: 3,
			TickLength:    time.Second * 3,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = items.holyMendingAmount
				dot.SnapshotAttackerMultiplier = paladin.healingDonePct()
			},
			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				dot.CalcAndDealPeriodicSnapshotHealing(sim, target, dot.OutcomeTick)
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.SpellMetrics[target.UnitIndex].Hits++
			spell.Hot(target).Apply(sim)
		},
	})
}

// registerHoliness is T10's 4 piece: a Holy Shock heal puts 70757 on the paladin, 0.3 s off the next Holy Light
// within 10 s. Its one charge goes with the Holy Light it sped up.
func (paladin *Paladin) registerHoliness() {
	if !paladin.HasSetBonus(ItemSetLightswornGarb, 4) {
		return
	}
	items := &paladin.holyItems
	items.holiness = paladin.RegisterAura(core.Aura{
		Label:    "Holiness",
		ActionID: core.ActionID{SpellID: 70757},
		Duration: time.Second * 10,
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			items.holinessUsed = false
		},
	})
}

func (paladin *Paladin) holinessCastTime(cast *core.Cast) {
	items := &paladin.holyItems
	items.holinessUsed = items.holiness != nil && items.holiness.IsActive()
	if items.holinessUsed {
		cast.CastTime = max(0, cast.CastTime-300*time.Millisecond)
	}
}

// registerLibramProcs: Libram of Veracity gives 234 spell power for 15 s (67364) at 70% off a Holy Light, 8 s apart,
// and Libram of Blinding Light a stack of 85 spell power for 15 s, up to 3 (71192), off every Holy Shock heal.
func (paladin *Paladin) registerLibramProcs() {
	items := &paladin.holyItems
	switch paladin.Ranged().ID {
	case libramOfVeracity:
		items.veracityAura = paladin.NewTemporaryStatsAura("Holy Judgement", core.ActionID{SpellID: 67364}, stats.Stats{stats.SpellPower: 234}, time.Second*15)
		items.veracityIcd = core.Cooldown{Timer: paladin.NewTimer(), Duration: time.Second * 8}
		core.RecordProcRate(core.ProcRate{Chance: 0.7, ICD: time.Second * 8})
	case libramOfBlindingLight:
		items.blessedAura = paladin.RegisterAura(core.Aura{
			Label:     "Blessed",
			ActionID:  core.ActionID{SpellID: 71192},
			Duration:  time.Second * 15,
			MaxStacks: 3,
			OnStacksChange: func(aura *core.Aura, sim *core.Simulation, oldStacks int32, newStacks int32) {
				aura.Unit.AddStatDynamic(sim, stats.SpellPower, 85*float64(newStacks-oldStacks))
			},
		})
	}
}

// onHolyLight is what a Holy Light that landed sets off beyond the talents.
func (paladin *Paladin) onHolyLight(sim *core.Simulation, target *core.Unit, heal, effective float64) {
	items := &paladin.holyItems
	paladin.glyphOfHolyLight(sim, target, heal, effective)
	if items.holinessUsed {
		items.holinessUsed = false
		items.holiness.Deactivate(sim)
	}
	if items.veracityAura != nil && items.veracityIcd.IsReady(sim) && sim.RandomFloat("Libram of Veracity") < 0.7 {
		items.veracityIcd.Use(sim)
		items.veracityAura.Activate(sim)
	}
}

// onHolyShockHeal is what a Holy Shock heal that landed sets off beyond the talents.
func (paladin *Paladin) onHolyShockHeal(sim *core.Simulation, target *core.Unit, crit bool, heal float64) {
	items := &paladin.holyItems
	if items.holiness != nil {
		items.holiness.Activate(sim)
	}
	if items.blessedAura != nil {
		items.blessedAura.Activate(sim)
		items.blessedAura.AddStack(sim)
	}
	if crit && items.holyMending != nil && heal > 0 {
		items.holyMendingAmount = float64(int32(heal*0.15) / 3)
		items.holyMending.Cast(sim, target)
	}
}
