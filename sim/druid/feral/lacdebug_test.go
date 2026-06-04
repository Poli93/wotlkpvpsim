package feral

import (
	"fmt"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func TestLacerateDebug(t *testing.T) {
	for seed := int64(1); seed <= 30; seed++ {
		rsr := &proto.RaidSimRequest{
			Raid: core.SinglePlayerRaidProto(
				&proto.Player{
					Race:          proto.Race_RaceTauren,
					Class:         proto.Class_ClassDruid,
					Equipment:     core.GetGearSet("../../../ui/feral_druid/gear_sets", "p1").GearSet,
					Consumes:      FullConsumes,
					Spec:          PlayerOptionsBearweave,
					Buffs:         core.FullIndividualBuffs,
					Glyphs:        StandardGlyphs,
					TalentsString: BearweaveTalents,
					Rotation:      core.GetAplRotation("../../../ui/feral_druid/apls", "default").Rotation,
				},
				core.FullPartyBuffs,
				core.FullRaidBuffs,
				core.FullDebuffs),
			Encounter: &proto.Encounter{
				Duration:          300,
				DurationVariation: 0,
				Targets: []*proto.Target{
					core.NewDefaultTarget(),
				},
			},
			SimOptions: &proto.SimOptions{
				Iterations: 1,
				IsTest:     true,
				Debug:      true,
				RandomSeed: seed,
			},
		}

		res := core.RunSim(rsr, nil)
		lines := strings.Split(res.Logs, "\n")
		berserkActive := false
		var bad []string
		for _, ln := range lines {
			if strings.Contains(ln, "50334") {
				if strings.Contains(ln, "Aura gained") {
					berserkActive = true
				} else if strings.Contains(ln, "Aura faded") {
					berserkActive = false
				}
			}
			if strings.Contains(ln, "48568") && strings.Contains(ln, "Aura faded") {
				// parse time from "[123.45] ..."
				ts := ln
				if i := strings.Index(ts, "]"); i > 1 {
					ts = ts[1:i]
				}
				var tsec float64
				fmt.Sscanf(ts, "%f", &tsec)
				if !berserkActive && tsec < 299.0 {
					bad = append(bad, fmt.Sprintf("  BAD DROP at %.2fs (berserk=false)", tsec))
				}
			}
		}
		if len(bad) > 0 {
			fmt.Printf("===== SEED %d (dps=%.0f) =====\n", seed, res.RaidMetrics.Dps.Avg)
			for _, b := range bad {
				fmt.Println(b)
			}
		}
	}
}
