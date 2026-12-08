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
