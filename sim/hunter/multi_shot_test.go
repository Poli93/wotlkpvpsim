package hunter

import (
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Multi-Shot's cast time follows cast speed (haste rating, Bloodlust), Steady Shot's follows ranged attack speed
// (haste rating, Rapid Fire, the 15% quiver bonus). Sniffed on Warmane: Multi-Shot 488 ms at 2.46% haste rating,
// with and without Rapid Fire.
func TestMultiShotCastTimeUsesCastSpeed(t *testing.T) {
	sim := core.NewSim(&proto.RaidSimRequest{
		Raid: core.SinglePlayerRaidProto(&proto.Player{
			Race:          proto.Race_RaceOrc,
			Class:         proto.Class_ClassHunter,
			Equipment:     core.GetGearSet("../../ui/hunter/gear_sets", "p1_sv").GearSet,
			Spec:          PlayerOptionsBasic,
			Glyphs:        SVGlyphs,
			TalentsString: SVTalents,
		}, nil, nil, nil),
		Encounter:  &proto.Encounter{Duration: 60, Targets: []*proto.Target{core.NewDefaultTarget()}},
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 1, IsTest: true},
	})
	sim.Reset()
	hunter := sim.Raid.Parties[0].Players[0].(HunterAgent).GetHunter()

	check := func(when string, castHaste float64) {
		t.Helper()
		want := time.Duration(500 / castHaste * float64(time.Millisecond))
		if got := hunter.MultiShot.CastTime(); (got - want).Abs() > time.Millisecond/10 {
			t.Errorf("%s: Multi-Shot casts in %s, want %s", when, got, want)
		}
	}

	// exactly 2.46% haste from rating, whatever the gear set has
	const haste = 1.0246
	rating := (haste-1)*100*core.HasteRatingPerHastePercent - hunter.GetStat(stats.SpellHaste)
	hunter.AddStatsDynamic(sim, stats.Stats{stats.SpellHaste: rating, stats.MeleeHaste: rating})
	check("haste rating", haste)

	steady := hunter.SteadyShot.CastTime()
	hunter.RapidFireAura.Activate(sim)
	check("Rapid Fire", haste)
	if hunter.SteadyShot.CastTime() >= steady {
		t.Errorf("Rapid Fire didn't shorten Steady Shot")
	}
	hunter.RapidFireAura.Deactivate(sim)

	core.BloodlustAura(&hunter.Character, -1).Activate(sim)
	check("Bloodlust", haste*1.3)
}
