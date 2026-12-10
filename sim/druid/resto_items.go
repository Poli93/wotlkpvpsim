package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Restoration sets, idols and glyphs. The numbers are inlined from Spell.dbc.

// T7 restoration
var ItemSetDreamwalkerRegalia = core.NewItemSet(core.ItemSet{
	Name: "Dreamwalker Regalia",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Lifebloom's cost, in lifebloom.go
		},
		4: func(agent core.Agent) {
			// Nourish +5% per hot (class script 8477), in heals.go
		},
	},
})

// T8 restoration
var ItemSetNightsongRegalia = core.NewItemSet(core.ItemSet{
	Name: "Nightsong Regalia",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Swiftmend's healing, in heals.go
		},
		4: func(agent core.Agent) {
			// Rejuvenation's instant heal, in rejuvenationAppliedT8
		},
	},
})

// T9 restoration (Alliance/Horde)
var ItemSetMalfurionsGarb = core.NewItemSet(core.ItemSet{
	Name:            "Malfurion's Garb",
	AlternativeName: "Runetotem's Garb",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Nourish's crit chance, in heals.go
		},
		4: func(agent core.Agent) {
			// Rejuvenation's ticks can crit, in heals.go
		},
	},
})

// T10 restoration
var ItemSetLasherweaveGarb = core.NewItemSet(core.ItemSet{
	Name: "Lasherweave Garb",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Wild Growth's slower decay, in wild_growth.go
		},
		4: func(agent core.Agent) {
			core.RecordProcRate(core.ProcRate{Chance: 0.02})
			// Blessing of the Eternal, in registerRejuvenationProcs
		},
	},
})

const (
	idolOfBuddingLife       = 33508 // -36 Rejuvenation cost (43736)
	idolOfAwakening         = 40342 // -106 Rejuvenation cost (60780)
	idolOfPureThoughts      = 38366 // +33 Rejuvenation periodic (57918)
	idolOfLushMoss          = 40711 // +125 spell power on Lifebloom's ticks (60779), a seventh of it a tick
	idolOfFlaringGrowth     = 47671 // 70% on a Rejuvenation tick: 234 spell power for 9 s (67356, 67358)
	idolOfTheBlackWillow    = 50454 // every Rejuvenation tick: 32 spell power for 15 s, up to 8 (71178, 71184)
	idolOfTheFlourishingLfe = 46138 // "spell power of Nourish +187" (64949): no TrinityCore code reads it
)

func (druid *Druid) rejuvenationFlatCost() float64 {
	switch druid.Ranged().ID {
	case idolOfBuddingLife:
		return -36
	case idolOfAwakening:
		return -106
	}
	return 0
}

func (druid *Druid) rejuvenationFlatHealing() float64 {
	return core.TernaryFloat64(druid.Ranged().ID == idolOfPureThoughts, 33, 0)
}

// lifebloomFlatHealing is spell_dru_idol_lifebloom's flat SPELLMOD_DOT: a seventh of the relic's 125.
func (druid *Druid) lifebloomFlatHealing() float64 {
	return core.TernaryFloat64(druid.Ranged().ID == idolOfLushMoss, float64(125/7), 0)
}

// lifebloomBloomBonus is the Idols of Tenacity's flat on the bloom's base, a stack.
func (druid *Druid) lifebloomBloomBonus() int32 {
	switch druid.Ranged().ID {
	case 33841:
		return 116
	case 35021:
		return 131
	case 42576:
		return 188
	case 42577:
		return 217
	case 42578:
		return 246
	case 42579:
		return 294
	case 42580:
		return 376
	case 51423:
		return 448
	}
	return 0
}

// registerRejuvenationT8 is T8's 4 piece (64760): every Rejuvenation that goes on or refreshes heals at once (64801)
// for half the unmodified tick plus Rejuvenation's coefficient. It can't crit.
func (druid *Druid) registerRejuvenationT8() {
	if !druid.HasSetBonus(ItemSetNightsongRegalia, 4) {
		return
	}
	er := druid.empoweredRejuvenation()
	druid.t8RejuvenationHeal = druid.RegisterSpell(Any, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 64801},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

		DamageMultiplier: 1,
		ThreatMultiplier: druid.healThreatMultiplier(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			base := float64(rejuvenationTickBase / 2)
			spell.CalcAndDealHealing(sim, target, (base+0.188*er*spell.HealingPower(target))*druid.healingDonePct(), spell.OutcomeAlwaysHit)
		},
	})
}

func (druid *Druid) rejuvenationAppliedT8(sim *core.Simulation, target *core.Unit) {
	if druid.t8RejuvenationHeal != nil {
		druid.t8RejuvenationHeal.Cast(sim, target)
	}
}

// registerBlessingOfTheEternal is T10's 4 piece hot (70691): the Rejuvenation tick that procced it, as base points,
// for Rejuvenation's duration. It takes none of the druid's modifiers.
func (druid *Druid) registerBlessingOfTheEternal() {
	if !druid.HasSetBonus(ItemSetLasherweaveGarb, 4) {
		return
	}
	druid.BlessingOfTheEternal = druid.RegisterSpell(Any, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 70691},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

		DamageMultiplier: 1,
		ThreatMultiplier: druid.healThreatMultiplier(),

		Hot: core.DotConfig{
			Aura:                core.Aura{Label: "Blessing of the Eternal"},
			NumberOfTicks:       5 + core.TernaryInt32(druid.Talents.NaturesSplendor, 1, 0),
			TickLength:          time.Second * 3,
			AffectedByCastSpeed: druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfRapidRejuvenation),
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = druid.blessingHeal
				dot.SnapshotAttackerMultiplier = 1
			},
			OnTick: tickHot,
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.Hot(target).Apply(sim)
		},
	})
}

func (druid *Druid) registerGlyphOfRejuvenationHeal() {
	// 54755: no healing power or done percents, only the target's healing taken; it can't crit
	druid.glyphOfRejuvenationHeal = druid.RegisterSpell(Any, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 54755},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreAttackerModifiers,

		DamageMultiplier: 1,
		ThreatMultiplier: druid.healThreatMultiplier(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.CalcAndDealHealing(sim, target, druid.glyphHealAmount, spell.OutcomeAlwaysHit)
		},
	})
}

// registerRejuvenationProcs hangs what Rejuvenation's ticks proc on one aura: Glyph of Rejuvenation (50% of the tick
// on a target under 50%), T10's 4 piece (2%, the tick as a hot on a random raid member: TrinityCore's pick;
// AzerothCore takes the lowest in health without a Rejuvenation) and the Idols of Flaring Growth and the
// Black Willow.
func (druid *Druid) registerRejuvenationProcs() {
	glyph := druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfRejuvenation)
	t10 := druid.BlessingOfTheEternal != nil
	flaring := druid.Ranged().ID == idolOfFlaringGrowth
	willow := druid.Ranged().ID == idolOfTheBlackWillow
	if !glyph && !t10 && !flaring && !willow {
		return
	}
	if glyph {
		druid.registerGlyphOfRejuvenationHeal()
	}

	var flaringAura *core.Aura
	var flaringIcd core.Cooldown
	if flaring {
		core.RecordProcRate(core.ProcRate{Chance: 0.7, ICD: time.Second * 5})
		// the 5 s cooldown is AzerothCore's spell_proc row; TrinityCore's wasn't checked
		flaringIcd = core.Cooldown{Timer: druid.NewTimer(), Duration: 5 * time.Second}
		flaringAura = druid.NewTemporaryStatsAura("Rejuvenating", core.ActionID{SpellID: 67358}, stats.Stats{stats.SpellPower: 234}, 9*time.Second)
	}
	var willowAura *core.Aura
	if willow {
		willowAura = druid.RegisterAura(core.Aura{
			Label:     "Soothing",
			ActionID:  core.ActionID{SpellID: 71184},
			Duration:  15 * time.Second,
			MaxStacks: 8,
			OnStacksChange: func(aura *core.Aura, sim *core.Simulation, oldStacks int32, newStacks int32) {
				aura.Unit.AddStatDynamic(sim, stats.SpellPower, 32*float64(newStacks-oldStacks))
			},
		})
	}

	druid.RegisterAura(core.Aura{
		Label:    "Rejuvenation procs",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnPeriodicHealDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			isBlessing := druid.BlessingOfTheEternal != nil && druid.BlessingOfTheEternal.IsEqual(spell)
			if !isBlessing && !druid.Rejuvenation.IsEqual(spell) {
				return
			}
			target, heal := result.Target, result.Damage
			if heal <= 0 {
				return
			}
			if glyph && target.HasHealthBar() && target.CurrentHealthPercent() < 0.5 {
				druid.glyphHealAmount = float64(int32(heal * 0.5))
				druid.glyphOfRejuvenationHeal.Cast(sim, target)
			}
			if t10 && !isBlessing && sim.RandomFloat("Druid T10 Restoration 4P Bonus") < 0.02 {
				units := druid.Env.Raid.AllUnits
				pick := units[int(sim.RandomFloat("Druid T10 Restoration 4P Target")*float64(len(units)))%len(units)]
				druid.blessingHeal = heal
				druid.BlessingOfTheEternal.Cast(sim, pick)
			}
			if flaring && flaringIcd.IsReady(sim) && sim.RandomFloat("Idol of Flaring Growth") < 0.7 {
				flaringIcd.Use(sim)
				flaringAura.Activate(sim)
			}
			if willow {
				willowAura.Activate(sim)
				willowAura.AddStack(sim)
			}
		},
	})
}

// registerGlyphOfInnervate is spell_dru_glyph_of_innervate: each Innervate gives the druid 45% of their base mana
// over 10 s, whoever it targets.
func (druid *Druid) registerGlyphOfInnervate() *core.Aura {
	manaMetrics := druid.NewManaMetrics(core.ActionID{SpellID: 54833})
	perTick := float64(int32(druid.BaseMana) * 45 / 100 / 10)
	return druid.RegisterAura(core.Aura{
		Label:    "Glyph of Innervate",
		ActionID: core.ActionID{SpellID: 54833},
		Duration: 10 * time.Second,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			core.StartPeriodicAction(sim, core.PeriodicActionOptions{
				Period:   time.Second,
				NumTicks: 10,
				OnAction: func(sim *core.Simulation) {
					druid.AddMana(sim, perTick, manaMetrics)
				},
			})
		},
	})
}
