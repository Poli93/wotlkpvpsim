package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// Lifebloom.

const (
	lifebloomCostPct   = 28
	lifebloomMaxStacks = 3
	// effect 1 of 48451, the dummy the bloom reads its base from
	lifebloomBloomBase = 776
)

// lifebloomState is a target's Lifebloom as its bloom reads it: when it runs out, and its stacks.
type lifebloomState struct {
	expires time.Duration
	stacks  int32
}

func (druid *Druid) registerLifebloomSpell() {
	druid.lifeblooms = make([]lifebloomState, len(druid.Env.AllUnits))
	manaMetrics := druid.NewManaMetrics(core.ActionID{SpellID: 64372})
	er := druid.empoweredRejuvenation()
	periodic := druid.periodicHealMultiplier()
	tickFlat := druid.lifebloomFlatHealing()
	// Glyph of Lifebloom: +1 s, one more tick
	glyphTicks := core.TernaryInt32(druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfLifebloom), 1, 0)
	// the Idols of Tenacity's flat SPELLMOD_EFFECT2 on the bloom's base, a stack
	bloomPerStack := lifebloomBloomBase + druid.lifebloomBloomBonus()
	// T7's 2 piece: -5% cost
	setCost := core.TernaryFloat64(druid.HasSetBonus(ItemSetDreamwalkerRegalia, 2), 0.05, 0)

	// 33778, the bloom: (776 + 0.516 x Empowered Rejuvenation x healing power) a stack, with Gift of Nature. Fitted
	// from Warmane raid logs (179 blooms, 1-3 stacks): the healing power counts once a stack, as in AzerothCore, at
	// retail's 0.516 (AzerothCore's spell_bonus_data has 0.655; TrinityCore adds the healing power once).
	druid.LifebloomBloom = druid.RegisterSpell(Any, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 33778},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagNoOnCastComplete,

		DamageMultiplier: druid.directHealMultiplier(),
		CritMultiplier:   druid.DefaultHealingCritMultiplier(),
		ThreatMultiplier: druid.healThreatMultiplier(),

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			stacks := druid.lifeblooms[target.UnitIndex].stacks
			baseHealing := (float64(bloomPerStack) + 0.516*er*spell.HealingPower(target)) * float64(stacks) * druid.healingDonePct()
			spell.CalcAndDealHealing(sim, target, baseHealing, spell.OutcomeHealingCrit)
		},
	})

	bloom := func(sim *core.Simulation, target *core.Unit) {
		stacks := druid.lifeblooms[target.UnitIndex].stacks
		// the script gives back half the base cost a stack, before the heal
		druid.AddMana(sim, float64(lifebloomCostPct*int32(druid.BaseMana)/100*stacks/2), manaMetrics)
		druid.LifebloomBloom.Cast(sim, target)
	}

	druid.Lifebloom = druid.RegisterSpell(healForms, core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 48451},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskSpellHealing,
		Flags:       core.SpellFlagHelpful | core.SpellFlagAPL | SpellFlagOmenTrigger,

		ManaCost: core.ManaCostOptions{
			BaseCost:   lifebloomCostPct / 100.0,
			Multiplier: 1 - druid.hotCostReduction() - setCost,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				// Gift of the Earthmother: -30 ms a point off the GCD (SPELLMOD_GLOBAL_COOLDOWN), before haste
				GCD: core.GCDDefault - 30*time.Millisecond*time.Duration(druid.Talents.GiftOfTheEarthmother),
			},
		},

		DamageMultiplier: 1,
		ThreatMultiplier: druid.healThreatMultiplier(),

		Hot: core.DotConfig{
			Aura: core.Aura{
				Label:     "Lifebloom",
				MaxStacks: lifebloomMaxStacks,
				// blooms only when it runs out (AURA_REMOVE_BY_EXPIRE), not when the fight ends first
				OnExpire: func(aura *core.Aura, sim *core.Simulation) {
					if sim.CurrentTime >= druid.lifeblooms[aura.Unit.UnitIndex].expires {
						bloom(sim, aura.Unit)
					}
				},
			},
			// Nature's Splendor adds 2 s
			NumberOfTicks: 7 + glyphTicks + core.TernaryInt32(druid.Talents.NaturesSplendor, 2, 0),
			TickLength:    time.Second,
			// AuraEffect::CalculateAmount works one stack out, then multiplies it by the stacks
			OnSnapshot: func(sim *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				tick := druid.hotTick(dot.Spell, target, 53, 0.09518*er, tickFlat, periodic, druid.healingDonePct())
				dot.SnapshotBaseDamage = float64(int32(tick)) * float64(druid.lifeblooms[target.UnitIndex].stacks)
				dot.SnapshotAttackerMultiplier = 1
			},
			OnTick: tickHot,
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			hot := spell.Hot(target)
			state := &druid.lifeblooms[target.UnitIndex]
			if hot.IsActive() {
				// Aura::ModStackAmount: the timers restart, then the amount is worked out again for the new stacks
				state.stacks = min(state.stacks+1, lifebloomMaxStacks)
				hot.SetStacks(sim, state.stacks)
				hot.ApplyOrReset(sim)
			} else {
				state.stacks = 1
				hot.Apply(sim)
				hot.SetStacks(sim, 1)
			}
			state.expires = hot.ExpiresAt()
			druid.landHot(sim, spell, target)
		},
	})
}
