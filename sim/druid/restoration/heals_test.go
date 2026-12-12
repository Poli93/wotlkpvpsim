package restoration

import (
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// newRestoEncounterSim builds a 25-man healer raid with the druid and one far-off damage event (to register the
// damage spell), reset and ready for spells to be cast by hand.
func newRestoEncounterSim(t *testing.T, talents string) (*core.Simulation, *RestorationDruid) {
	raid := core.SinglePlayerRaidProto(&proto.Player{
		Race: proto.Race_RaceTauren, Class: proto.Class_ClassDruid,
		Equipment: core.GetGearSet("../../../ui/restoration_druid/gear_sets", "p1").GearSet,
		Spec:      PlayerOptionsStandard, TalentsString: talents, Glyphs: &proto.Glyphs{},
	}, nil, nil, nil)
	raid.HealingEncounter = &proto.HealingEncounter{RaidSize: proto.HealingEncounter_RaidSize25,
		Events: []*proto.DamageEvent{{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000}}}
	sim := core.NewSim(&proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  &proto.Encounter{Duration: 600, Targets: []*proto.Target{core.NewDefaultTarget()}},
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 3, IsTest: true},
	})
	sim.Reset()
	return sim, sim.Raid.Parties[0].Players[0].(*RestorationDruid)
}

func healingUnit(sim *core.Simulation, name string) *core.Unit {
	for _, unit := range sim.Raid.HealingTargets() {
		if unit.Label == name {
			return unit
		}
	}
	return nil
}

func healed(spell *core.Spell, unit *core.Unit) float64 {
	m := spell.SpellMetrics[unit.UnitIndex]
	return m.TotalHealing + m.TotalOverheal
}

func TestTreeOfLifeAndImprovedDevotionDontStack(t *testing.T) {
	for _, devotion := range []bool{false, true} {
		raid := core.SinglePlayerRaidProto(&proto.Player{
			Race: proto.Race_RaceTauren, Class: proto.Class_ClassDruid,
			Equipment: core.GetGearSet("../../../ui/restoration_druid/gear_sets", "p1").GearSet,
			Spec:      PlayerOptionsStandard, TalentsString: StandardTalents, Glyphs: &proto.Glyphs{},
		}, nil, &proto.RaidBuffs{ImprovedDevotionAura: devotion}, nil)
		raid.HealingEncounter = &proto.HealingEncounter{RaidSize: proto.HealingEncounter_RaidSize25,
			Events: []*proto.DamageEvent{{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000}}}
		sim := core.NewSim(&proto.RaidSimRequest{
			Raid:       raid,
			Encounter:  &proto.Encounter{Duration: 600, Targets: []*proto.Target{core.NewDefaultTarget()}},
			SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 3, IsTest: true},
		})
		sim.Reset()
		resto := sim.Raid.Parties[0].Players[0].(*RestorationDruid)
		if resto.TreeOfLife == nil {
			t.Skip("no Tree of Life in the talents")
		}
		tank := sim.Raid.HealingTargets()[1]
		check := func(when string, want float64) {
			if got := tank.PseudoStats.HealingTakenMultiplier; got < want-1e-9 || got > want+1e-9 {
				t.Errorf("Improved Devotion Aura %v, %s: healing taken x%0.4f, want x%0.2f", devotion, when, got, want)
			}
		}
		base := 1.0
		if devotion {
			base = 1.06
		}
		// the standard build starts in Tree of Life
		resto.TreeOfLifeAura.Deactivate(sim)
		check("before Tree of Life", base)
		resto.TreeOfLife.SkipCastAndApplyEffects(sim, tank)
		check("in Tree of Life", 1.06)
		resto.TreeOfLifeAura.Deactivate(sim)
		check("after Tree of Life", base)
	}
}

func TestSwiftmendEatsRejuvenation(t *testing.T) {
	sim, resto := newRestoEncounterSim(t, StandardTalents)
	tank := healingUnit(sim, "Main Tank (#2)")
	tank.RemoveHealth(sim, 30000)
	if resto.Swiftmend.CanCast(sim, tank) {
		t.Fatal("Swiftmend castable with no hot on the target")
	}
	resto.Rejuvenation.SkipCastAndApplyEffects(sim, tank)
	tick := resto.Rejuvenation.Hot(tank).SnapshotBaseDamage
	resto.Swiftmend.SkipCastAndApplyEffects(sim, tank)
	if resto.Rejuvenation.Hot(tank).IsActive() {
		t.Error("Swiftmend left the Rejuvenation up without the glyph")
	}
	if got, low := healed(resto.Swiftmend.Spell, tank), 4*tick; got < low {
		t.Errorf("Swiftmend healed %0.0f, want at least 4 ticks of %0.0f", got, tick)
	}
}

func TestLifebloomBloomsWithStacks(t *testing.T) {
	sim, resto := newRestoEncounterSim(t, StandardTalents)
	tank := healingUnit(sim, "Main Tank (#2)")
	for i := 0; i < 3; i++ {
		resto.Lifebloom.SkipCastAndApplyEffects(sim, tank)
	}
	if got := resto.Lifebloom.Hot(tank).GetStacks(); got != 3 {
		t.Fatalf("%d stacks, want 3", got)
	}
	// from full mana the refund would be capped away
	resto.SpendMana(sim, 10000, resto.Lifebloom.Cost.(*core.ManaCost).ResourceMetrics)
	manaBefore := resto.CurrentMana()
	sim.AddPendingAction(&core.PendingAction{NextActionAt: 30 * time.Second, OnAction: func(*core.Simulation) {}})
	for sim.CurrentTime < 20*time.Second {
		sim.Step()
	}
	if resto.Lifebloom.Hot(tank).IsActive() {
		t.Fatal("Lifebloom still up after its duration")
	}
	if healed(resto.LifebloomBloom.Spell, tank) <= 3*776 {
		t.Errorf("bloom healed %0.0f, want more than 3 stacks' base", healed(resto.LifebloomBloom.Spell, tank))
	}
	if resto.CurrentMana() <= manaBefore {
		t.Error("the bloom gave no mana back")
	}
}

// The bloom heals a stack's worth for each stack, healing power included (Warmane raid logs).
func TestLifebloomBloomScalesWithStacks(t *testing.T) {
	bloom := func(stacks int) float64 {
		sim, resto := newRestoEncounterSim(t, StandardTalents)
		resto.LifebloomBloom.CritMultiplier = 1 // a crit would double one of the two
		tank := healingUnit(sim, "Main Tank (#2)")
		for i := 0; i < stacks; i++ {
			resto.Lifebloom.SkipCastAndApplyEffects(sim, tank)
		}
		sim.AddPendingAction(&core.PendingAction{NextActionAt: 30 * time.Second, OnAction: func(*core.Simulation) {}})
		for sim.CurrentTime < 20*time.Second {
			sim.Step()
		}
		return healed(resto.LifebloomBloom.Spell, tank)
	}
	one, three := bloom(1), bloom(3)
	if one <= 776 {
		t.Fatalf("1-stack bloom healed %0.0f, want its base and healing power", one)
	}
	if got := three / one; got < 2.99 || got > 3.01 {
		t.Errorf("3-stack bloom is %.3f x a 1-stack one, want 3", got)
	}
}

func TestLivingSeedBloomsOnHit(t *testing.T) {
	// the standard build with 3 points moved into Living Seed
	sim, resto := newRestoEncounterSim(t, "05320031103--230023312131502331053313051")
	if resto.Talents.LivingSeed == 0 {
		t.Skip("talent string has no Living Seed")
	}
	tank := healingUnit(sim, "Main Tank (#2)")
	resto.Regrowth.BonusCritRating += 100 * core.CritRatingPerCritChance
	tank.RemoveHealth(sim, 30000)
	resto.Regrowth.SkipCastAndApplyEffects(sim, tank)
	seed := tank.GetAuraByID(core.ActionID{SpellID: 48504})
	if seed == nil || !seed.IsActive() {
		t.Fatal("no Living Seed after a crit Regrowth")
	}
	boss := sim.Encounter.TargetUnits[0]
	spell := boss.GetSpell(core.ActionID{OtherID: proto.OtherAction_OtherActionIncomingDamage})
	spell.CalcAndDealDamage(sim, tank, 1, spell.OutcomeAlwaysHit)
	if seed.IsActive() || healed(resto.LivingSeedHeal.Spell, tank) <= 0 {
		t.Errorf("seed still up %v, bloomed for %0.0f", seed.IsActive(), healed(resto.LivingSeedHeal.Spell, tank))
	}
}

// Wild Growth heals a raid member's pet when it's lower in health percent than the players around its target
// (TC spell_dru_wild_growth: RaidCheck takes pets, then HealthPctOrderPred), and leaves a full one alone.
func TestWildGrowthPicksAHurtPet(t *testing.T) {
	sim, resto := newRestoEncounterSim(t, StandardTalents)
	var ghoul *core.Unit
	for _, unit := range sim.Raid.SmartHealTargets() {
		if unit.IsHealerRaidPet() && unit.Label == "Melee 3 (#7) - Ghoul" {
			ghoul = unit
		}
	}
	if ghoul == nil {
		t.Fatal("no Ghoul in the 25-man raid")
	}
	melee := healingUnit(sim, "Melee 1 (#4)")
	hurtMelee := func() {
		for _, unit := range sim.Raid.HealingTargets() {
			if len(unit.Label) > 5 && unit.Label[:5] == "Melee" {
				unit.RemoveHealth(sim, unit.MaxHealth()*0.10)
			}
		}
	}

	hurtMelee()
	resto.WildGrowth.SkipCastAndApplyEffects(sim, melee)
	if resto.WildGrowth.Hot(ghoul).IsActive() {
		t.Error("Wild Growth picked the full-health Ghoul over hurt melee")
	}

	sim, resto = newRestoEncounterSim(t, StandardTalents)
	melee = healingUnit(sim, "Melee 1 (#4)")
	for _, unit := range sim.Raid.SmartHealTargets() {
		if unit.Label == "Melee 3 (#7) - Ghoul" {
			ghoul = unit
		}
	}
	hurtMelee()
	ghoul.RemoveHealth(sim, ghoul.MaxHealth()*0.15)
	resto.WildGrowth.SkipCastAndApplyEffects(sim, melee)
	if !resto.WildGrowth.Hot(ghoul).IsActive() {
		t.Error("Wild Growth skipped the Ghoul at 85% for melee at 90%")
	}
}
