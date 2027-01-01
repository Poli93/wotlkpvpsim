package core

import (
	"math"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func expectedResistanceTestSpell() (*Simulation, *Spell, *Unit) {
	sim := NewSim(&proto.RaidSimRequest{Raid: &proto.Raid{}, Encounter: &proto.Encounter{}, SimOptions: &proto.SimOptions{RandomSeed: 1}})
	attacker := &Unit{Type: PlayerUnit, Level: 80, PseudoStats: stats.NewPseudoStats()}
	target := &Unit{Type: EnemyUnit, Level: 80, PseudoStats: stats.NewPseudoStats()}
	attacker.AttackTables = []*AttackTable{NewAttackTable(attacker, target)}
	spell := &Spell{
		Unit: attacker, SpellSchool: SpellSchoolShadow, SchoolIndex: stats.SchoolIndexShadow,
		CritMultiplier: 2, DamageMultiplier: 1, DamageMultiplierAdditive: 1,
		SpellMetrics: make([]SpellMetrics, 1),
	}
	spell.expectedInitialDamageInternal = func(sim *Simulation, target *Unit, spell *Spell, _ bool) *SpellResult {
		return spell.CalcDamage(sim, target, 1000, spell.OutcomeExpectedMagicAlwaysHit)
	}
	spell.expectedTickDamageInternal = func(sim *Simulation, target *Unit, spell *Spell, useSnapshot bool) *SpellResult {
		if useSnapshot {
			dot := &Dot{Spell: spell, SnapshotBaseDamage: 2000, SnapshotAttackerMultiplier: 1}
			return dot.CalcSnapshotDamage(sim, target, spell.OutcomeExpectedMagicAlwaysHit)
		}
		return spell.CalcPeriodicDamage(sim, target, 1000, spell.OutcomeExpectedMagicAlwaysHit)
	}
	return sim, spell, target
}

func TestExpectedMagicDamageUsesTargetResistance(t *testing.T) {
	for _, tc := range []struct {
		name       string
		level      int32
		resistance float64
		pen        float64
		flags      SpellFlag
		want       float64
	}{
		{"equal level NPC", 80, 0, 0, 0, 1000},
		{"raid boss zero resistance", 83, 0, 0, 0, 940},
		{"NPC resistance", 80, 400, 0, 0, 500},
		{"spell penetration", 80, 400, 200, 0, 1000 * 2.0 / 3.0},
		{"ignore resists", 83, 400, 0, SpellFlagIgnoreResists, 1000},
		{"binary resistance", 80, 400, 0, SpellFlagBinary, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sim, spell, target := expectedResistanceTestSpell()
			target.Level = tc.level
			target.stats[stats.ShadowResistance] = tc.resistance
			spell.Unit.stats[stats.SpellPenetration] = tc.pen
			spell.Flags |= tc.flags
			for query, got := range map[string]float64{
				"direct":   spell.ExpectedInitialDamage(sim, target),
				"periodic": spell.ExpectedTickDamage(sim, target),
				"snapshot": spell.ExpectedTickDamageFromCurrentSnapshot(sim, target) / 2,
			} {
				if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-tc.want) > 1e-9 {
					t.Errorf("%s expected damage = %v, want %v", query, got, tc.want)
				}
			}
		})
	}
}

func TestExpectedBinaryDamageStaysFiniteAndRestoresActualResists(t *testing.T) {
	sim, spell, target := expectedResistanceTestSpell()
	spell.Flags |= SpellFlagBinary
	target.stats[stats.ShadowResistance] = 400
	table := spell.Unit.AttackTables[target.UnitIndex]
	var fullResists, hits int
	for i := 0; i < 64; i++ {
		if got := spell.ExpectedInitialDamage(sim, target); math.IsNaN(got) || math.Abs(got-500) > 1e-9 {
			t.Errorf("query %d: binary expected damage = %v, want finite 500", i, got)
		}
		// Actual damage still rolls either a full resist or a full hit.
		switch got := spell.ResistanceMultiplier(sim, false, table); got {
		case 0:
			fullResists++
		case 1:
			hits++
		default:
			t.Fatalf("actual binary resistance became an average: %v", got)
		}
	}
	if fullResists == 0 || hits == 0 {
		t.Fatalf("fixed seed failed to exercise both outcomes: full resists=%d, hits=%d", fullResists, hits)
	}
	// An explicitly 100% average resist must also remain finite, at zero damage.
	target.Level = 130
	target.stats[stats.ShadowResistance] = 0
	if got := spell.ExpectedInitialDamage(sim, target); got != 0 {
		t.Errorf("fully resisted expected damage = %v, want zero", got)
	}
}

func TestExpectedDamagePreservesPhysicalArmor(t *testing.T) {
	sim, spell, target := expectedResistanceTestSpell()
	spell.SpellSchool, spell.SchoolIndex = SpellSchoolPhysical, stats.SchoolIndexPhysical
	target.stats[stats.Armor] = 10000
	table := spell.Unit.AttackTables[target.UnitIndex]
	want := 1000 * table.GetArmorDamageModifier(spell)
	if got := spell.ExpectedInitialDamage(sim, target); math.Abs(got-want) > 1e-9 {
		t.Errorf("physical expected damage = %v, want %v after armor", got, want)
	}
	// Physical periodic damage still ignores armor when the spell is a bleed.
	if got := spell.ExpectedTickDamage(sim, target); math.Abs(got-1000) > 1e-9 {
		t.Errorf("bleed expected damage = %v, want 1000", got)
	}
}

func TestExpectedDamageRetainsOutcomeAndTargetModifiers(t *testing.T) {
	sim, spell, target := expectedResistanceTestSpell()
	target.stats[stats.ShadowResistance] = 400
	target.PseudoStats.DamageTakenMultiplier = 1.25
	spell.expectedInitialDamageInternal = func(sim *Simulation, target *Unit, spell *Spell, _ bool) *SpellResult {
		return spell.CalcDamage(sim, target, 1000, func(_ *Simulation, result *SpellResult, _ *AttackTable) {
			result.Damage *= 1.5
		})
	}
	want := 1000 * 0.5 * 1.25 * 1.5
	if got := spell.ExpectedInitialDamage(sim, target); math.Abs(got-want) > 1e-9 {
		t.Errorf("expected damage = %v, want %v with resistance, target and outcome multipliers", got, want)
	}
}

func TestExpectedDamageRestoresNestedQueryState(t *testing.T) {
	sim, spell, target := expectedResistanceTestSpell()
	inner := spell.expectedInitialDamageInternal
	spell.expectedInitialDamageInternal = func(sim *Simulation, target *Unit, spell *Spell, useSnapshot bool) *SpellResult {
		if !sim.useAverageResistances || useSnapshot {
			t.Fatal("outer query did not enable mean resistances")
		}
		spell.expectedDamage(sim, target, inner, false)
		if !sim.useAverageResistances {
			t.Fatal("inner query cleared the outer resistance mode")
		}
		return inner(sim, target, spell, false)
	}
	spell.ExpectedInitialDamage(sim, target)
	if sim.useAverageResistances || spell.resultCache.inUse {
		t.Fatal("query did not restore actual resistance mode and release its result")
	}
	// Snapshot requests forward their mode while preserving an already active mean.
	sim.useAverageResistances = true
	seenSnapshot := false
	spell.expectedTickDamageInternal = func(sim *Simulation, target *Unit, spell *Spell, useSnapshot bool) *SpellResult {
		seenSnapshot = useSnapshot
		return inner(sim, target, spell, false)
	}
	spell.ExpectedTickDamageFromCurrentSnapshot(sim, target)
	if !seenSnapshot || !sim.useAverageResistances {
		t.Fatal("snapshot mode or existing resistance mode was not retained")
	}
}

func TestExpectedResistanceRetainsSimulationRandomSequence(t *testing.T) {
	for _, binary := range []bool{false, true} {
		sim, spell, target := expectedResistanceTestSpell()
		control, controlSpell, controlTarget := expectedResistanceTestSpell()
		target.stats[stats.ShadowResistance] = 400
		controlTarget.stats[stats.ShadowResistance] = 400
		if binary {
			spell.Flags |= SpellFlagBinary
			controlSpell.Flags |= SpellFlagBinary
		}
		spell.ExpectedInitialDamage(sim, target)
		result := controlSpell.CalcDamage(control, controlTarget, 1000, controlSpell.OutcomeExpectedMagicAlwaysHit)
		controlSpell.DisposeResult(result)
		if got, want := sim.RandomFloat("next"), control.RandomFloat("next"); got != want {
			t.Errorf("binary=%v: next random value = %v, want unchanged %v", binary, got, want)
		}
	}
}
