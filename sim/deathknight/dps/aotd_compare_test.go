package dps

import (
	"fmt"
	"os"
	"testing"

	_ "github.com/wowsims/wotlk/sim/common"
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
	googleProto "google.golang.org/protobuf/proto"
)

// TestAoTDDamageCompare runs the naked-DK + Horn of Winter config with the target
// armor zeroed, so the Army ghoul's average non-crit hit equals its pre-mitigation
// UnitDamage. That can be compared directly to the in-game dumps:
//
//	master 880 AP (naked+HoW): UnitDamage 139.69-179.69  (avg 159.69)
//	master 2688 AP:            UnitDamage 152.23-192.23  (avg 172.23)
//
// Throwaway investigation harness; delete when done.
func TestAoTDDamageCompare(t *testing.T) {
	raw, err := os.ReadFile("testdata/aotd_how.json")
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	s := &proto.IndividualSimSettings{}
	if err := protojson.Unmarshal(raw, s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	const iters = 30000

	// Returns the Army ghoul's average non-crit white hit (= avg pre-armor UnitDamage),
	// with target armor zeroed and `bonusAP` added to the master's attack power.
	armyAvgHit := func(bonusAP float64) (float64, float64) {
		player := googleProto.Clone(s.GetPlayer()).(*proto.Player)
		player.TalentsString = ""              // match the in-game naked *untalented* dumps
		player.BonusStats.Stats[11] += bonusAP // index 11 = AttackPower
		raid := core.SinglePlayerRaidProto(player, s.GetPartyBuffs(), s.GetRaidBuffs(), s.GetDebuffs())
		enc := googleProto.Clone(s.GetEncounter()).(*proto.Encounter)
		enc.DurationVariation = 0
		enc.Targets[0].Stats[20] = 0 // index 20 = Armor -> 0 so the hit is pre-mitigation

		res := core.RunRaidSim(&proto.RaidSimRequest{
			Raid: raid, Encounter: enc,
			SimOptions: &proto.SimOptions{Iterations: iters, RandomSeed: 1},
		})
		if res.ErrorResult != "" {
			t.Fatalf("sim error: %s", res.ErrorResult)
		}

		// Measure via Claw (special -> never glances): UnitDamage = clawNoncrit/1.5,
		// and crit% = crits/landed.
		var dmg float64
		var hits, crits int32
		for _, pet := range res.RaidMetrics.Parties[0].Players[0].Pets {
			if pet.Name != "Army of the Dead" {
				continue
			}
			for _, a := range pet.Actions {
				if a.Id.GetSpellId() == 47468 {
					for _, tt := range a.Targets {
						dmg += tt.Damage
						hits += tt.Hits
						crits += tt.Crits
					}
				}
			}
			break
		}
		clawNoncrit := dmg / float64(hits+2*crits)
		critPct := 100 * float64(crits) / float64(hits+crits)
		return clawNoncrit / 1.5, critPct
	}

	// naked+HoW untalented DK = master ~880 AP (verified); in-game Army at 880 AP:
	// UnitDamage avg 159.69, crit ~5% (combat-log counted at 175 STR / 570 AP).
	avg, crit := armyAvgHit(0)
	fmt.Printf("naked+HoW (master ~880 AP): sim army avg UnitDamage=%.2f (in-game 159.69) | claw crit=%.2f%% (in-game ~5%%)\n", avg, crit)
}
