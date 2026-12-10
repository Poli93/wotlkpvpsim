package paladin

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

// Holy talents that work on the heals.

// lightsGrace is 31834, Light's Grace's buff: 0.5 s off the next Holy Light.
type lightsGrace struct {
	aura   *core.Aura
	chance float64
	// the Holy Light being cast had its cast time cut by the buff
	used bool
}

// infusionOfLight is 53672 or 54149, Infusion of Light's buff, and 66922, its Flash of Light hot.
type infusionOfLight struct {
	aura          *core.Aura
	holyLightCrit float64
	flashCut      time.Duration
	// the Flash of Light being cast had its cast time cut by the buff
	flashUsed bool

	hot       *core.Spell
	hotPct    int32
	hotAmount float64
}

// illumination is Illumination's chance and the mana its 20272 gives.
type illumination struct {
	chance  float64
	metrics *core.ResourceMetrics
}

// healingLightMultiplier is Healing Light's spell mod, 4% a point on Holy Light, Flash of Light and Holy Shock.
func (paladin *Paladin) healingLightMultiplier() float64 {
	return 1 + 0.04*float64(paladin.Talents.HealingLight)
}

// sanctifiedLightCrit is Sanctified Light's 2% crit a point on Holy Light and Holy Shock.
func (paladin *Paladin) sanctifiedLightCrit() float64 {
	return 2 * float64(paladin.Talents.SanctifiedLight) * core.CritRatingPerCritChance
}

func (paladin *Paladin) registerHolyTalentProcs() {
	paladin.registerLightsGrace()
	paladin.registerInfusionOfLight()
	paladin.registerIllumination()
}

// registerLightsGrace: a Holy Light procs 31834 at 33% a point, 0.5 s off the next Holy Light's cast for 15 s. The
// buff's one charge goes when the Holy Light it sped up lands, unless that Holy Light's own proc refreshed it.
func (paladin *Paladin) registerLightsGrace() {
	points := paladin.Talents.LightsGrace
	if points == 0 {
		return
	}
	lg := &paladin.lightsGrace
	lg.chance = []float64{0, 0.33, 0.66, 1}[points]
	core.RecordProcRate(core.ProcRate{Chance: lg.chance})
	lg.aura = paladin.RegisterAura(core.Aura{
		Label:    "Light's Grace",
		ActionID: core.ActionID{SpellID: 31834},
		Duration: time.Second * 15,
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			lg.used = false
		},
	})
}

// lightsGraceCastTime is the buff's cut on a Holy Light starting its cast now.
func (paladin *Paladin) lightsGraceCastTime(cast *core.Cast) {
	lg := &paladin.lightsGrace
	lg.used = lg.aura != nil && lg.aura.IsActive()
	if lg.used {
		cast.CastTime -= 500 * time.Millisecond
	}
}

func (paladin *Paladin) lightsGraceOnHolyLight(sim *core.Simulation) {
	lg := &paladin.lightsGrace
	if lg.aura == nil {
		return
	}
	if sim.RandomFloat("Light's Grace") < lg.chance {
		lg.aura.Activate(sim)
		lg.used = false
	}
	if lg.used {
		lg.used = false
		lg.aura.Deactivate(sim)
	}
}

// registerInfusionOfLight is spell_pal_infusion_of_light. A Holy Shock crit, heal or damage, puts up 53672 or 54149
// for 15 s: +10% crit a point on the next Holy Light, or 0.75 s a point off the next Flash of Light. A Flash of Light
// on a target with anyone's Sacred Shield also puts 66922 on it: 50% of the heal a point over 12 one-second ticks.
func (paladin *Paladin) registerInfusionOfLight() {
	points := paladin.Talents.InfusionOfLight
	if points == 0 {
		return
	}
	infusion := &paladin.infusionOfLight
	infusion.holyLightCrit = 10 * float64(points) * core.CritRatingPerCritChance
	infusion.flashCut = 750 * time.Millisecond * time.Duration(points)
	infusion.hotPct = 50 * points

	infusion.aura = paladin.RegisterAura(core.Aura{
		Label:    "Infusion of Light",
		ActionID: core.ActionID{SpellID: []int32{0, 53672, 54149}[points]},
		Duration: time.Second * 15,
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			infusion.flashUsed = false
		},
	})

	infusion.hot = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 66922},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete | core.SpellFlagIgnoreAttackerModifiers,

		// family 0 and no damage class: no spell mod, spell power or healing done
		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: 0.5,

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label: "Infusion of Light Hot",
			},
			NumberOfTicks: 12,
			TickLength:    time.Second,
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				dot.SnapshotBaseDamage = infusion.hotAmount
				dot.SnapshotAttackerMultiplier = 1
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

// infusionFlashCastTime is the buff's cut on a Flash of Light starting its cast now.
func (paladin *Paladin) infusionFlashCastTime(cast *core.Cast) {
	infusion := &paladin.infusionOfLight
	infusion.flashUsed = infusion.aura != nil && infusion.aura.IsActive()
	if infusion.flashUsed {
		cast.CastTime = max(0, cast.CastTime-infusion.flashCut)
	}
}

// infusionHolyLightCrit is the crit the buff gives a Holy Light landing now, which then uses it up.
func (paladin *Paladin) infusionHolyLightCrit() float64 {
	if infusion := &paladin.infusionOfLight; infusion.aura != nil && infusion.aura.IsActive() {
		return infusion.holyLightCrit
	}
	return 0
}

func (paladin *Paladin) infusionOnHolyShockCrit(sim *core.Simulation) {
	if infusion := &paladin.infusionOfLight; infusion.aura != nil {
		infusion.aura.Activate(sim)
	}
}

// infusionOnFlashOfLight takes the buff a Flash of Light used, and puts the hot on a target under Sacred Shield:
// CalculatePct(heal / 12, 50% a point) a tick, doubled by T9's 4 piece.
func (paladin *Paladin) infusionOnFlashOfLight(sim *core.Simulation, target *core.Unit, heal float64) {
	infusion := &paladin.infusionOfLight
	if infusion.hot == nil {
		return
	}
	if infusion.flashUsed {
		infusion.flashUsed = false
		infusion.aura.Deactivate(sim)
	}
	if heal <= 0 || !target.HasActiveAuraWithTag(sacredShieldTag) {
		return
	}
	infusion.hotAmount = float64(int32(heal) / 12 * infusion.hotPct / 100)
	if paladin.holyItems.t9InfusionHot {
		infusion.hotAmount *= 2
	}
	infusion.hot.Cast(sim, target)
}

// registerIllumination is spell_pal_illumination: a crit of Holy Light, Flash of Light or Holy Shock's heal gives,
// at 20% a point, 30% of the spell's cost back. TrinityCore takes the cost as it is now (CalcPowerCost, so after
// Divine Illumination, the librams and the glyphs); AzerothCore takes the base cost.
func (paladin *Paladin) registerIllumination() {
	points := paladin.Talents.Illumination
	if points == 0 {
		return
	}
	paladin.illumination.chance = 0.2 * float64(points)
	core.RecordProcRate(core.ProcRate{Chance: paladin.illumination.chance})
	paladin.illumination.metrics = paladin.NewManaMetrics(core.ActionID{SpellID: 20272})
}

// illuminate rolls Illumination for a heal crit whose cost comes from costSpell.
func (paladin *Paladin) illuminate(sim *core.Simulation, costSpell *core.Spell) {
	il := &paladin.illumination
	if il.chance == 0 || costSpell == nil || sim.RandomFloat("Illumination") >= il.chance {
		return
	}
	paladin.AddMana(sim, float64(int32(costSpell.CurCast.Cost*0.3)), il.metrics)
}
