package holy

import (
	"math"
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// newHolyEncounterSim builds a 25-man healer raid with the holy paladin and no damage events, reset and ready for
// spells to be cast by hand.
func newHolyEncounterSim(t *testing.T, gear string) (*core.Simulation, *HolyPaladin, *core.HealingEncounter) {
	raid := core.SinglePlayerRaidProto(&proto.Player{
		Race: proto.Race_RaceBloodElf, Class: proto.Class_ClassPaladin,
		Equipment: core.GetGearSet("../../../ui/holy_paladin/gear_sets", gear).GearSet,
		Spec:      BasicOptions, TalentsString: StandardTalents, Glyphs: StandardGlyphs,
	}, nil, nil, nil)
	raid.HealingEncounter = &proto.HealingEncounter{RaidSize: proto.HealingEncounter_RaidSize25}
	sim := core.NewSim(&proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  &proto.Encounter{Duration: 60, Targets: []*proto.Target{core.NewDefaultTarget()}},
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 3, IsTest: true},
	})
	sim.Reset()
	holy := sim.Raid.Parties[0].Players[0].(*HolyPaladin)
	return sim, holy, sim.Raid.HealingEncounter()
}

func healingUnit(sim *core.Simulation, name string) *core.Unit {
	for _, unit := range sim.Raid.HealingTargets() {
		if unit.Label == name {
			return unit
		}
	}
	return nil
}

func spellHeal(spell *core.Spell, target *core.Unit) float64 {
	m := spell.SpellMetrics[target.UnitIndex]
	return m.TotalHealing + m.TotalOverheal
}

func TestBeaconCopiesHealsOnOthersOnly(t *testing.T) {
	sim, holy, _ := newHolyEncounterSim(t, "p1")
	mainTank := healingUnit(sim, "Main Tank (#2)")
	offTank := healingUnit(sim, "Off Tank (#3)")
	if mainTank == nil || offTank == nil {
		t.Fatal("no tanks")
	}
	holy.GlyphOfHolyLightTargets = 0 // no splash on the tanks
	holy.BeaconOfLight.SkipCastAndApplyEffects(sim, mainTank)

	mainTank.RemoveHealth(sim, 30000)
	offTank.RemoveHealth(sim, 30000)
	holy.HolyLight.SkipCastAndApplyEffects(sim, offTank)
	heal := spellHeal(holy.HolyLight, offTank)
	// the copy takes the beacon target's healing received again (TC SpellHealingBonusTaken)
	want := heal * mainTank.PseudoStats.HealingTakenMultiplier
	if got := mainTank.MaxHealth() - mainTank.CurrentHealth(); math.Abs((30000-got)-want) > 1e-6 {
		t.Errorf("beacon target healed %0.1f, want the Holy Light's %0.1f x its healing received", 30000-got, want)
	}

	before := mainTank.CurrentHealth()
	offBefore := offTank.CurrentHealth()
	holy.HolyLight.SkipCastAndApplyEffects(sim, mainTank)
	if offTank.CurrentHealth() != offBefore {
		t.Errorf("a heal on the beacon target healed the off tank")
	}
	if mainTank.CurrentHealth() <= before {
		t.Errorf("the Holy Light on the beacon target didn't heal it")
	}
}

func TestGlyphOfHolyLightAmount(t *testing.T) {
	sim, holy, _ := newHolyEncounterSim(t, "p1")
	target := healingUnit(sim, "Ranged 1 (#12)")
	splashed := healingUnit(sim, "Ranged 2 (#13)")
	if target == nil || splashed == nil {
		t.Fatal("no ranged dummies")
	}

	// a little missing: the glyph takes 10% of the whole heal
	target.RemoveHealth(sim, 1000)
	splashed.RemoveHealth(sim, 15000)
	holy.HolyLight.SkipCastAndApplyEffects(sim, target)
	heal := spellHeal(holy.HolyLight, target)
	glyph := holy.GetSpell(core.ActionID{SpellID: 54968})
	taken := splashed.PseudoStats.HealingTakenMultiplier
	if got, want := spellHeal(glyph, splashed), float64(int32(heal*0.1))*taken; math.Abs(got-want) > 1 {
		t.Errorf("glyph healed %0.0f for a %0.0f heal on a unit missing 1000, want %0.0f", got, heal, want)
	}
	if spellHeal(glyph, target) != 0 {
		t.Errorf("the glyph splashed the Holy Light's own target")
	}

	// a lot missing: 10% of the effective heal
	target.RemoveHealth(sim, 7000)
	before := spellHeal(glyph, splashed)
	missing := target.MaxHealth() - target.CurrentHealth()
	heal0 := spellHeal(holy.HolyLight, target)
	holy.HolyLight.SkipCastAndApplyEffects(sim, target)
	heal = spellHeal(holy.HolyLight, target) - heal0
	if heal < missing {
		t.Fatalf("heal %0.0f below missing health %0.0f", heal, missing)
	}
	if got, want := spellHeal(glyph, splashed)-before, float64(int32(missing*0.1))*taken; math.Abs(got-want) > 1 {
		t.Errorf("glyph healed %0.0f with %0.0f missing, want %0.0f", got, missing, want)
	}
}

func TestSacredShieldCooldown(t *testing.T) {
	_, holy, _ := newHolyEncounterSim(t, "p1")
	for points, want := range []time.Duration{6 * time.Second, 6 * time.Second, 7 * time.Second} {
		holy.Talents.DivineGuardian = int32(points)
		if got := holy.SacredShieldCooldown(); got != want {
			t.Errorf("Divine Guardian %d: cooldown %v, want %v", points, got, want)
		}
	}
}

func TestSacredShieldAbsorbsFirst(t *testing.T) {
	sim, holy, _ := newHolyEncounterSim(t, "p1")
	offTank := healingUnit(sim, "Off Tank (#3)")
	holy.SacredShield.SkipCastAndApplyEffects(sim, offTank)
	if holy.SacredShieldAbsorb.Shield(offTank).IsActive() {
		t.Fatal("the absorb went on before a hit")
	}
	holy.SacredShieldAbsorb.SkipCastAndApplyEffects(sim, offTank)
	shield := holy.SacredShieldAbsorb.Shield(offTank)
	if !shield.IsActive() || shield.Remaining() <= 0 {
		t.Fatalf("no absorb up: active %v, %0.0f", shield.IsActive(), shield.Remaining())
	}
}
