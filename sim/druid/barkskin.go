package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (druid *Druid) registerBarkskinCD() {
	// all druids can use Barkskin to fish to OOC procs as it doesn't reset the swing in warmane as of 4th of Feb 2026
	//if !druid.InForm(Bear) {
	//	return
	//}

	actionId := core.ActionID{SpellID: 22812}

	setBonus := core.TernaryDuration(druid.HasSetBonus(ItemSetDreamwalkerBattlegear, 4), time.Second*3.0, 0.0)
	hasGlyph := druid.HasMajorGlyph(proto.DruidMajorGlyph_GlyphOfBarkskin)
	cdSetBonus := core.TernaryDuration(druid.HasSetBonus(ItemSetMalfurionsBattlegear, 4), time.Second*12.0, 0.0)

	druid.BarkskinAura = druid.RegisterAura(core.Aura{
		Label:    "Barkskin",
		ActionID: actionId,
		Duration: (time.Second * 12) + setBonus,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			druid.PseudoStats.DamageTakenMultiplier *= 0.8
			if hasGlyph {
				druid.PseudoStats.ReducedCritTakenChance += 0.25
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			druid.PseudoStats.DamageTakenMultiplier /= 0.8
			if hasGlyph {
				druid.PseudoStats.ReducedCritTakenChance -= 0.25
			}
		},
	})

	druid.Barkskin = druid.RegisterSpell(Any, core.SpellConfig{
		ActionID: actionId,
		// NoHostileBatch: a self-cast; the outcome on the target below only exists to proc Omen of Clarity.
		Flags: SpellFlagOmenTrigger | core.SpellFlagAPL | core.SpellFlagNoHostileBatch,
		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    druid.NewTimer(),
				Duration: (time.Second * 60.0) - cdSetBonus,
			},
		},
		//ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			spell.ApplySplitThreat(sim, 44) // Warmane
			druid.BarkskinAura.Activate(sim)
			//druid.AutoAttacks.StopMeleeUntil(sim, sim.CurrentTime, false) // barkskin doesn't reset swing in warmane
			spell.CalcAndDealOutcome(sim, target, spell.OutcomeAlwaysHit) // Barkskin can proc OOC in warmane
		},
	})

	druid.AddMajorCooldown(core.MajorCooldown{
		Spell: druid.Barkskin.Spell,
		Type:  core.CooldownTypeSurvival,
	})
}
