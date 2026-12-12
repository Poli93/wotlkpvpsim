package restoration

import (
	"math"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// newRestoEncounterSim builds a 25-man healer raid with the shaman and no damage events, reset and ready for spells
// to be cast by hand.
func newRestoEncounterSim(t *testing.T) (*core.Simulation, *RestorationShaman) {
	raid := core.SinglePlayerRaidProto(&proto.Player{
		Race: proto.Race_RaceTroll, Class: proto.Class_ClassShaman,
		Equipment: core.GetGearSet("../../../ui/restoration_shaman/gear_sets", "p1").GearSet,
		Spec:      PlayerOptionsStandard, TalentsString: StandardTalents, Glyphs: StandardGlyphs,
	}, nil, nil, nil)
	raid.HealingEncounter = &proto.HealingEncounter{RaidSize: proto.HealingEncounter_RaidSize25,
		// one hit a minute on the main tank, only to register the damage spell
		Events: []*proto.DamageEvent{{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000}}}
	sim := core.NewSim(&proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  &proto.Encounter{Duration: 600, Targets: []*proto.Target{core.NewDefaultTarget()}},
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 3, IsTest: true},
	})
	sim.Reset()
	return sim, sim.Raid.Parties[0].Players[0].(*RestorationShaman)
}

func healingUnit(sim *core.Simulation, name string) *core.Unit {
	for _, unit := range sim.Raid.HealingTargets() {
		if unit.Label == name {
			return unit
		}
	}
	return nil
}

// Healing Stream Totem's tick is (25 + 0.0827 x healing power) x (1 + Restorative Totems + glyph), the percents added
// (in-game: 655 spell power ticks 79-80 bare and 130-131 with 3/3 and the glyph).
func TestHealingStreamTotemTick(t *testing.T) {
	sim, resto := newRestoEncounterSim(t)
	tick := resto.GetSpell(core.ActionID{SpellID: 52042})
	if tick == nil {
		t.Fatal("no Healing Stream Totem heal")
	}
	unit := healingUnit(sim, "Ranged 1 (#12)")
	unit.RemoveHealth(sim, 10000)
	tick.Cast(sim, unit)
	got := tick.SpellMetrics[unit.UnitIndex].TotalHealing

	power := tick.HealingPower(unit) + 0.05*float64(resto.Talents.NaturesBlessing)*resto.GetStat(stats.Intellect)
	bonus := 1 + 0.15*float64(resto.Talents.RestorativeTotems)
	if resto.HasMajorGlyph(proto.ShamanMajorGlyph_GlyphOfHealingStreamTotem) {
		bonus += 0.2
	}
	want := (25 + 0.0827*power) * bonus * tick.DamageMultiplier * unit.PseudoStats.HealingTakenMultiplier
	if math.Abs(got-want) > 1 {
		t.Errorf("Healing Stream Totem ticked %0.1f, want %0.1f (healing power %0.0f, talent and glyph x%0.2f)", got, want, power, bonus)
	}
}

// Chain Heal walks down the ranged arc: each jump reaches 12.5 yd from the unit it last healed, to the biggest
// deficit there, so it never reaches a melee standing out of jump range of all of them.
func TestChainHealJumpsToTheMostHurt(t *testing.T) {
	sim, resto := newRestoEncounterSim(t)
	target := healingUnit(sim, "Ranged 1 (#12)")
	melee := healingUnit(sim, "Melee 1 (#4)")
	// near stands within a jump of the target; far within a jump of near but not of the target
	var near, far *core.Unit
	units := sim.Raid.HealingTargets()
	for _, a := range units {
		if a == target || sim.Raid.Yards(target, a) > 12.5 || far != nil {
			continue
		}
		for _, b := range units {
			if b != target && b != a && sim.Raid.Yards(target, b) > 12.5 && sim.Raid.Yards(a, b) <= 12.5 {
				near, far = a, b
				break
			}
		}
	}
	if near == nil {
		t.Fatal("no ranged within two jumps of Ranged 1")
	}
	for _, unit := range []*core.Unit{target, near, far} {
		if d := sim.Raid.Yards(unit, melee); d <= 12.5 {
			t.Fatalf("%s stands %0.1f yd from %s, within a jump", unit.Label, d, melee.Label)
		}
	}
	target.RemoveHealth(sim, 15000)
	far.RemoveHealth(sim, 12000)
	near.RemoveHealth(sim, 3000)
	melee.RemoveHealth(sim, 14000)
	resto.ChainHeal.SkipCastAndApplyEffects(sim, target)
	if m := resto.ChainHeal.SpellMetrics[melee.UnitIndex]; m.TotalHealing+m.TotalOverheal > 0 {
		t.Errorf("Chain Heal reached %s, out of reach of the ranged", melee.Label)
	}
	for _, unit := range []*core.Unit{target, near, far} {
		m := resto.ChainHeal.SpellMetrics[unit.UnitIndex]
		if m.TotalHealing+m.TotalOverheal <= 0 {
			t.Errorf("Chain Heal didn't reach %s", unit.Label)
		}
	}
	// nobody else is hurt: no fourth jump even with the glyph
	healed := 0
	for _, unit := range sim.Raid.HealingTargets() {
		m := resto.ChainHeal.SpellMetrics[unit.UnitIndex]
		if m.TotalHealing+m.TotalOverheal > 0 {
			healed++
		}
	}
	if healed != 3 {
		t.Errorf("Chain Heal healed %d units, want 3", healed)
	}
}

func TestEarthShieldHealsOnEveryCharge(t *testing.T) {
	sim, resto := newRestoEncounterSim(t)
	tank := healingUnit(sim, "Main Tank (#2)")
	resto.EarthShield.SkipCastAndApplyEffects(sim, tank)
	hot := resto.EarthShield.Hot(tank)
	charges := hot.NumTicksRemaining(sim)
	boss := sim.Encounter.TargetUnits[0]
	spell := boss.GetSpell(core.ActionID{OtherID: proto.OtherAction_OtherActionIncomingDamage})
	if spell == nil {
		t.Fatal("no incoming damage spell")
	}
	heals := 0
	for i := 0; i < 20 && hot.IsActive(); i++ {
		sim.CurrentTime += 4 * 1e9 // past the 3.5 s cooldown
		m := &resto.EarthShield.SpellMetrics[tank.UnitIndex]
		before := m.TotalHealing + m.TotalOverheal
		tank.RemoveHealth(sim, 10000)
		spell.CalcAndDealDamage(sim, tank, 1, spell.OutcomeAlwaysHit)
		if m.TotalHealing+m.TotalOverheal > before {
			heals++
		}
	}
	if heals != int(charges) || hot.IsActive() {
		t.Errorf("%d heals from %d charges, still up %v", heals, charges, hot.IsActive())
	}
}
