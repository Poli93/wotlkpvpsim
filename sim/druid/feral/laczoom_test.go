package feral

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func TestLacerateZoom(t *testing.T) {
	seed := int64(6)
	lo, hi := 124.0, 134.0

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
			Duration: 300,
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
	for _, ln := range strings.Split(res.Logs, "\n") {
		if len(ln) < 3 || ln[0] != '[' {
			continue
		}
		end := strings.Index(ln, "]")
		if end < 2 {
			continue
		}
		tsec, err := strconv.ParseFloat(strings.TrimSpace(ln[1:end]), 64)
		if err != nil {
			continue
		}
		if tsec < lo || tsec > hi {
			continue
		}
		// Skip pure target aura bookkeeping & energy tick spam
		if strings.Contains(ln, "Gained 1.000 energy") {
			continue
		}
		fmt.Println(ln)
	}
}
