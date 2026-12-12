package healing

import (
	"strings"
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// newPriestEncounterSim builds a 25-man healer raid with the priest and the given damage events (by default one
// far-off event, to register the damage spell), reset and ready for spells to be cast by hand.
func newPriestEncounterSim(t *testing.T, gear, talents string, glyphs *proto.Glyphs, opts *proto.Player_HealingPriest, events ...*proto.DamageEvent) (*core.Simulation, *HealingPriest) {
	if len(events) == 0 {
		events = []*proto.DamageEvent{{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000}}
	}
	raid := core.SinglePlayerRaidProto(&proto.Player{
		Race: proto.Race_RaceUndead, Class: proto.Class_ClassPriest,
		Equipment: core.GetGearSet("../../../ui/healing_priest/gear_sets", gear).GearSet,
		Spec:      opts, TalentsString: talents, Glyphs: glyphs,
		// channels ask the rotation whether to stop
		Rotation: core.GetAplRotation("../../../ui/healing_priest/apls", "holy").Rotation,
	}, nil, nil, nil)
	raid.HealingEncounter = &proto.HealingEncounter{RaidSize: proto.HealingEncounter_RaidSize25, Events: events}
	sim := core.NewSim(&proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  &proto.Encounter{Duration: 600, Targets: []*proto.Target{core.NewDefaultTarget()}},
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 3, IsTest: true},
	})
	sim.Reset()
	return sim, sim.Raid.Parties[0].Players[0].(*HealingPriest)
}

// runUntil runs the sim's pending actions (the priest's rotation included) up to the given time.
func runUntil(sim *core.Simulation, until time.Duration) {
	sim.AddPendingAction(&core.PendingAction{NextActionAt: until + time.Second, OnAction: func(*core.Simulation) {}})
	for sim.CurrentTime < until {
		sim.Step()
	}
}

func hitWith(sim *core.Simulation, target *core.Unit, damage float64) {
	boss := sim.Encounter.TargetUnits[0]
	spell := boss.GetSpell(core.ActionID{OtherID: proto.OtherAction_OtherActionIncomingDamage})
	target.RemoveHealth(sim, damage)
	spell.CalcAndDealDamage(sim, target, damage, spell.OutcomeAlwaysHit)
}

func TestPrayerOfMendingCharges(t *testing.T) {
	// the gear has T7's 2 piece (Regalia of Faith): one more jump
	sim, priest := newPriestEncounterSim(t, "preraid_holy", HolyTalents, HolyGlyphs, PlayerOptionsHoly)
	units := sim.Raid.HealingTargets()
	// everyone is already hurt, so each jump finds someone missing health
	for _, unit := range units {
		unit.RemoveHealth(sim, 5000)
	}
	priest.PrayerOfMending.SkipCastAndApplyEffects(sim, units[1])
	for i := 0; i < 20; i++ {
		sim.CurrentTime += time.Second
		for _, unit := range units {
			hitWith(sim, unit, 2000)
		}
	}
	heals := int32(0)
	for _, unit := range units {
		m := priest.PrayerOfMending.SpellMetrics[unit.UnitIndex]
		heals += m.Hits + m.Crits
	}
	if heals != 6 {
		t.Errorf("Prayer of Mending healed %d times, want 6 (5 charges, 4 jumps, +1 from T7)", heals)
	}
}

// Prayer of Mending jumps only to someone hurt within 20 yd (TC MostHPMissingGroupInRange): with the whole raid
// at full health its charges are lost after the first heal.
func TestPrayerOfMendingNeedsSomeoneHurt(t *testing.T) {
	sim, priest := newPriestEncounterSim(t, "preraid_holy", HolyTalents, HolyGlyphs, PlayerOptionsHoly)
	units := sim.Raid.HealingTargets()
	priest.PrayerOfMending.SkipCastAndApplyEffects(sim, units[1])
	for i := 0; i < 20; i++ {
		sim.CurrentTime += time.Second
		hitWith(sim, units[1], 2000)
	}
	heals := int32(0)
	for _, unit := range units {
		m := priest.PrayerOfMending.SpellMetrics[unit.UnitIndex]
		heals += m.Hits + m.Crits
	}
	if heals != 1 {
		t.Errorf("Prayer of Mending healed %d times with nobody else hurt, want 1", heals)
	}
}

func TestGraceListAndSingleTarget(t *testing.T) {
	sim, priest := newPriestEncounterSim(t, "p1_disc", DiscTalents, DiscGlyphs, PlayerOptionsDisc)
	if priest.Talents.Grace < 2 {
		t.Skip("no 2/2 Grace in the talents")
	}
	units := sim.Raid.HealingTargets()
	tank, offTank := units[1], units[2]
	heal := func(spell *core.Spell, target *core.Unit) float64 {
		return spell.CalcHealing(sim, target, 1000, spell.OutcomeAlwaysHit).Damage
	}
	glyph := priest.GetSpell(core.ActionID{ItemID: 42408})
	if glyph == nil {
		t.Fatal("no Glyph of Power Word: Shield heal")
	}
	flashBefore, glyphBefore := heal(priest.FlashHeal, tank), heal(glyph, tank)

	for i := 0; i < 3; i++ {
		priest.FlashHeal.SkipCastAndApplyEffects(sim, tank)
	}
	if got, want := heal(priest.FlashHeal, tank)/flashBefore, 1.09; got < want-1e-9 || got > want+1e-9 {
		t.Errorf("Flash Heal with 3 Grace stacks: x%0.4f, want x%0.2f", got, want)
	}
	if got := heal(glyph, tank) / glyphBefore; got != 1 {
		t.Errorf("Glyph of Power Word: Shield heal with Grace: x%0.4f, want x1 (not on Grace's list)", got)
	}

	// Grace is single target: on the off tank it leaves the tank
	priest.FlashHeal.SkipCastAndApplyEffects(sim, offTank)
	if got := heal(priest.FlashHeal, tank) / flashBefore; got != 1 {
		t.Errorf("Flash Heal on the tank after Grace moved: x%0.4f, want x1", got)
	}
	if got, want := heal(priest.FlashHeal, offTank)/heal(glyph, offTank)*glyphBefore/flashBefore, 1.03; got < want-1e-9 || got > want+1e-9 {
		t.Errorf("Flash Heal on the off tank with 1 Grace stack: x%0.4f, want x%0.2f", got, want)
	}
}

func TestDivineHymnHealsLowestThree(t *testing.T) {
	sim, priest := newPriestEncounterSim(t, "p1_holy", HolyTalents, HolyGlyphs, PlayerOptionsHoly)
	units := sim.Raid.HealingTargets()
	hurt := []*core.Unit{units[3], units[7], units[12]}
	for _, unit := range hurt {
		unit.RemoveHealth(sim, unit.MaxHealth()*0.8)
	}
	heal := priest.GetSpell(core.ActionID{SpellID: 64844})
	priest.DivineHymn.Cast(sim, &priest.Unit)
	// the first tick lands 2 s in (8 s / 4, hasted)
	runUntil(sim, time.Second*3)
	for _, unit := range hurt {
		m := heal.SpellMetrics[unit.UnitIndex]
		if m.Hits+m.Crits == 0 {
			t.Errorf("Divine Hymn's first tick missed %s, one of the 3 lowest health units", unit.Label)
		}
		if got := unit.PseudoStats.HealingTakenMultiplier; got < 1.1-1e-9 || got > 1.1+1e-9 {
			t.Errorf("%s after a Divine Hymn heal: healing taken x%0.3f, want x1.1 (the largest bonus only)", unit.Label, got)
		}
	}
}

func TestGuardianSpiritSavesFromLethalHit(t *testing.T) {
	// two hits far above a tank's health, at 2 s and 4 s
	lethal := &proto.DamageEvent{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Periodic, Amount: 500000,
		StartSeconds: 0, PeriodSeconds: 2, EndSeconds: 5}
	sim, priest := newPriestEncounterSim(t, "p1_holy", HolyTalents, HolyGlyphs, PlayerOptionsHoly, lethal)
	if priest.GuardianSpirit == nil {
		t.Skip("no Guardian Spirit in the talents")
	}
	var tank *core.Unit
	for _, unit := range sim.Raid.HealingTargets() {
		if strings.HasPrefix(unit.Label, "Main Tank") {
			tank = unit
		}
	}
	priest.GuardianSpirit.SkipCastAndApplyEffects(sim, tank)
	if got := tank.PseudoStats.HealingTakenMultiplier; got < 1.4-1e-9 || got > 1.4+1e-9 {
		t.Errorf("healing taken under Guardian Spirit x%0.3f, want x1.4 (the largest bonus only)", got)
	}
	// checked between the hits
	runUntil(sim, time.Second*3)
	if got, want := tank.CurrentHealth(), tank.MaxHealth()*0.5; got < want {
		t.Errorf("tank after a lethal hit under Guardian Spirit at %0.0f health, want at least half (%0.0f)", got, want)
	}
	if got := tank.PseudoStats.HealingTakenMultiplier; got >= 1.4 {
		t.Errorf("Guardian Spirit's 40%% still up after it saved the tank (healing taken x%0.3f)", got)
	}
	runUntil(sim, time.Second*5)
	if tank.CurrentHealth() > 1 {
		t.Errorf("Guardian Spirit saved twice")
	}
}

func TestLightwellClickedBelowHalfHealth(t *testing.T) {
	// the holy build with Lightwell
	sim, priest := newPriestEncounterSim(t, "p1_holy", "05032031103-234051032002152531004311051", HolyGlyphs, PlayerOptionsHoly)
	if priest.Lightwell == nil {
		t.Skip("no Lightwell in the talents")
	}
	renew := priest.GetSpell(core.ActionID{SpellID: 48085})
	units := sim.Raid.HealingTargets()
	low := units[5]
	priest.Lightwell.SkipCastAndApplyEffects(sim, &priest.Unit)
	runUntil(sim, time.Second*2)
	if renew.Hot(low).IsActive() {
		t.Errorf("Lightwell Renew on a full health unit")
	}
	low.RemoveHealth(sim, low.MaxHealth()*0.7)
	runUntil(sim, time.Second*4)
	if !renew.Hot(low).IsActive() {
		t.Fatalf("nobody clicked the Lightwell for a unit at 30%% health")
	}
	// 30% of its maximum health in damage cancels it
	hitWith(sim, low, low.MaxHealth()*0.1)
	hitWith(sim, low, low.MaxHealth()*0.25)
	if renew.Hot(low).IsActive() {
		t.Errorf("Lightwell Renew still up after 35%% of maximum health in damage")
	}
}

func TestDivineAegisCap(t *testing.T) {
	sim, priest := newPriestEncounterSim(t, "p1_disc", DiscTalents, DiscGlyphs, PlayerOptionsDisc)
	tank := sim.Raid.HealingTargets()[1]
	aegis := priest.GetSpell(core.ActionID{SpellID: 47515})
	if aegis == nil {
		t.Skip("no Divine Aegis in the talents")
	}
	for i := 0; i < 10; i++ {
		aegis.Shield(tank).Grow(sim, 20000, 125*core.CharacterLevel)
	}
	if got := aegis.Shield(tank).Remaining(); got != 125*core.CharacterLevel {
		t.Errorf("Divine Aegis holds %0.0f, want the %d cap", got, 125*core.CharacterLevel)
	}
}
