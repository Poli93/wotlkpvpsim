package healing

import (
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// newPriestEncounterSim builds a 25-man healer raid with the priest and one far-off damage event (to register the
// damage spell), reset and ready for spells to be cast by hand.
func newPriestEncounterSim(t *testing.T, gear, talents string, glyphs *proto.Glyphs, opts *proto.Player_HealingPriest) (*core.Simulation, *HealingPriest) {
	raid := core.SinglePlayerRaidProto(&proto.Player{
		Race: proto.Race_RaceUndead, Class: proto.Class_ClassPriest,
		Equipment: core.GetGearSet("../../../ui/healing_priest/gear_sets", gear).GearSet,
		Spec:      opts, TalentsString: talents, Glyphs: glyphs,
	}, nil, nil, nil)
	raid.HealingEncounter = &proto.HealingEncounter{RaidSize: proto.HealingEncounter_RaidSize25,
		Events: []*proto.DamageEvent{{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000}}}
	sim := core.NewSim(&proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  &proto.Encounter{Duration: 600, Targets: []*proto.Target{core.NewDefaultTarget()}},
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 3, IsTest: true},
	})
	sim.Reset()
	return sim, sim.Raid.Parties[0].Players[0].(*HealingPriest)
}

func hitWith(sim *core.Simulation, target *core.Unit, damage float64) {
	boss := sim.Encounter.TargetUnits[0]
	spell := boss.GetSpell(core.ActionID{OtherID: proto.OtherAction_OtherActionIncomingDamage})
	target.RemoveHealth(sim, damage)
	spell.CalcAndDealDamage(sim, target, 1, spell.OutcomeAlwaysHit)
}

func TestPrayerOfMendingCharges(t *testing.T) {
	// the gear has T7's 2 piece (Regalia of Faith): one more jump
	sim, priest := newPriestEncounterSim(t, "preraid_holy", HolyTalents, HolyGlyphs, PlayerOptionsHoly)
	units := sim.Raid.HealingTargets()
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
