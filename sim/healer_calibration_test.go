package sim

// The healing encounter presets' calibration (healingEncounterScale in sim/core/healing_encounter_presets.go and
// PRESET_SCALE in ui/core/healing_encounter_presets.ts). Re-run it after changing a healer's model or APL:
//
//	HEALER_CALIBRATE=1 go test --tags=with_db ./sim/ -run TestHealerPresetCalibration -v -timeout 60m
//
// For each preset, raid size and phase it finds the highest damage scale the standard healer team survives with at
// most one death a fight (a binary search, ~9 sims) and prints 90% of it times the current scale: the new table
// entry. TestHealerPresetCheck prints how the current presets play (team effective/raw HPS, overheal, deaths).

import (
	"fmt"
	"os"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func calibrationTeam(size proto.HealingEncounter_RaidSize, phase int) (*proto.Player, []*proto.Player) {
	player := teamHealerAt("Pala", proto.Spec_SpecHolyPaladin, phase)
	var co []*proto.Player
	if size == proto.HealingEncounter_RaidSize10 {
		co = []*proto.Player{
			teamHealerAt("Sham", proto.Spec_SpecRestorationShaman, phase),
			teamHealerAt("Disc", proto.Spec_SpecHealingPriest, phase),
		}
	} else {
		co = []*proto.Player{
			teamHealerAt("Sham1", proto.Spec_SpecRestorationShaman, phase),
			teamHealerAt("Sham2", proto.Spec_SpecRestorationShaman, phase),
			teamHealerAt("Disc", proto.Spec_SpecHealingPriest, phase),
			teamHealerAt("Druid", proto.Spec_SpecRestorationDruid, phase),
		}
	}
	useSizeRotations(size, append([]*proto.Player{player}, co...)...)
	return player, co
}

// The healer pages' default raid buffs.
func calibrationRaidBuffs() *proto.RaidBuffs {
	return &proto.RaidBuffs{
		GiftOfTheWild:         proto.TristateEffect_TristateEffectImproved,
		PowerWordFortitude:    proto.TristateEffect_TristateEffectImproved,
		StrengthOfEarthTotem:  proto.TristateEffect_TristateEffectImproved,
		ArcaneBrilliance:      true,
		DivineSpirit:          true,
		ShadowProtection:      true,
		TrueshotAura:          true,
		LeaderOfThePack:       proto.TristateEffect_TristateEffectImproved,
		IcyTalons:             true,
		TotemOfWrath:          true,
		MoonkinAura:           proto.TristateEffect_TristateEffectImproved,
		WrathOfAirTotem:       true,
		SanctifiedRetribution: true,
		Bloodlust:             true,
		DemonicPactSp:         500,
		ManaSpringTotem:       proto.TristateEffect_TristateEffectRegular,
	}
}

type calibrationResult struct {
	dtps, teamHps, teamRaw, deaths, below float64
	per                                   []string
}

func calibrationRun(t *testing.T, preset proto.HealingEncounter_Preset, size proto.HealingEncounter_RaidSize, phase int, scale float64) calibrationResult {
	player, co := calibrationTeam(size, phase)
	raid := core.SinglePlayerRaidProto(player, &proto.PartyBuffs{}, calibrationRaidBuffs(), &proto.Debuffs{})
	raid.HealingEncounter = core.HealingEncounterPreset(preset, size, int32(phase), scale)
	raid.CoHealers = co
	result := core.RunRaidSim(&proto.RaidSimRequest{
		Raid: raid,
		Encounter: &proto.Encounter{Duration: 180, DurationVariation: 5, Targets: []*proto.Target{{
			Stats: stats.Stats{stats.Armor: 10643}.ToFloatArray(), MobType: proto.MobType_MobTypeUndead, Level: 83,
		}}},
		SimOptions: &proto.SimOptions{Iterations: 40, RandomSeed: 4242, IsTest: true},
	})
	if result.ErrorResult != "" {
		t.Fatal(result.ErrorResult)
	}
	var r calibrationResult
	r.dtps = result.HealingEncounterMetrics.DamageTaken.Avg
	r.deaths = result.HealingEncounterMetrics.Deaths.Avg
	r.below = result.HealingEncounterMetrics.SecondsBelow_35
	for _, party := range result.RaidMetrics.Parties {
		for _, p := range party.Players {
			if p.GetRawHps().GetAvg() > 0 {
				r.teamHps += p.Hps.Avg
				r.teamRaw += p.RawHps.Avg
				r.per = append(r.per, fmt.Sprintf("%s %.0f/%.0f", p.Name, p.Hps.Avg, p.RawHps.Avg))
			}
		}
	}
	return r
}

func TestHealerPresetCalibration(t *testing.T) {
	if os.Getenv("HEALER_CALIBRATE") == "" {
		t.Skip("set HEALER_CALIBRATE=1 to run")
	}
	presets := []proto.HealingEncounter_Preset{proto.HealingEncounter_PresetMixed, proto.HealingEncounter_PresetTankBurst, proto.HealingEncounter_PresetRaidAoe, proto.HealingEncounter_PresetAoePulses}
	for _, size := range []proto.HealingEncounter_RaidSize{proto.HealingEncounter_RaidSize25, proto.HealingEncounter_RaidSize10} {
		for _, preset := range presets {
			for phase := 0; phase <= 5; phase++ {
				// Capacity: the highest damage scale the team survives with at most one death a fight.
				// (A multiple of the current preset: 1 = the table entry as it is.)
				lo, hi := 0.25, 4.0
				for step := 0; step < 9; step++ {
					mid := (lo + hi) / 2
					if calibrationRun(t, preset, size, phase, mid).deaths <= 1 {
						lo = mid
					} else {
						hi = mid
					}
				}
				at := calibrationRun(t, preset, size, phase, 0.9*lo)
				current := core.HealingEncounterPresetScale(preset, size, int32(phase))
				fmt.Printf("CAL %s %s P%d scale %.2f -> %.2f | at it: dtps=%.0f eff=%.0f oh=%.0f%% deaths=%.2f below35=%.0f | %v\n",
					size, preset, phase, current, 0.9*lo*current, at.dtps, at.teamHps, 100*(1-at.teamHps/at.teamRaw), at.deaths, at.below, at.per)
			}
		}
	}
}

func TestHealerPresetCheck(t *testing.T) {
	if os.Getenv("HEALER_CALIBRATE") == "" {
		t.Skip("set HEALER_CALIBRATE=1 to run")
	}
	presets := []proto.HealingEncounter_Preset{proto.HealingEncounter_PresetMixed, proto.HealingEncounter_PresetTankBurst, proto.HealingEncounter_PresetRaidAoe, proto.HealingEncounter_PresetAoePulses}
	for _, size := range []proto.HealingEncounter_RaidSize{proto.HealingEncounter_RaidSize25, proto.HealingEncounter_RaidSize10} {
		for _, preset := range presets {
			for phase := 0; phase <= 5; phase++ {
				at := calibrationRun(t, preset, size, phase, 1)
				fmt.Printf("VER %s %s P%d | dtps=%.0f eff=%.0f oh=%.0f%% deaths=%.2f | %v\n",
					size, preset, phase, at.dtps, at.teamHps, 100*(1-at.teamHps/at.teamRaw), at.deaths, at.per)
			}
		}
	}
}

// The default preset stays where the calibration put it: contested (the team overheals a fair share) but survivable.
func TestHealerPresetMixedContested(t *testing.T) {
	for _, size := range []proto.HealingEncounter_RaidSize{proto.HealingEncounter_RaidSize25, proto.HealingEncounter_RaidSize10} {
		r := calibrationRun(t, proto.HealingEncounter_PresetMixed, size, 4, 1)
		overheal := 1 - r.teamHps/r.teamRaw
		if r.deaths > 1 || overheal < 0.3 || overheal > 0.65 {
			t.Errorf("%s Mixed P4: %.2f deaths a fight, %.0f%% team overheal; want at most 1 and 30-65%% (re-run TestHealerPresetCalibration)",
				size, r.deaths, 100*overheal)
		}
	}
}
