package sim

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	googleProto "google.golang.org/protobuf/proto"
)

func lichKingPhase2Encounter(t *testing.T, attackValkyrs bool) *proto.Encounter {
	for _, preset := range core.PresetEncounters {
		if preset.Path != "ICC 25/Lich King Phase 2 (Heroic)" {
			continue
		}
		encounter := &proto.Encounter{Duration: preset.Duration}
		for _, target := range preset.Targets {
			encounter.Targets = append(encounter.Targets, googleProto.Clone(target.Target).(*proto.Target))
		}
		encounter.Targets[0].TargetInputs[4].BoolValue = attackValkyrs
		return encounter
	}
	t.Fatal("no Lich King Phase 2 encounter")
	return nil
}

var (
	targetStateRegex = regexp.MustCompile(`^\[(-?[\d.]+)\] \[Target (\d)\] (Appeared|Left|Out of reach|Back in reach)$`)
	targetHitRegex   = regexp.MustCompile(`^\[(-?[\d.]+)\] \[[^\]]+\] \[Target (\d)\] \{.*\} (tick )?(Hit|Crit|Glance|Block|CritBlock)`)
)

// Runs one fight of every spec against the Val'kyr waves, and checks in the log that nothing ever hits a
// Val'kyr that is not there and that the player never stops attacking.
func TestLichKingPhase2AllSpecs(t *testing.T) {
	files, err := filepath.Glob("specreport_presets/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no presets: %v", err)
	}
	for _, attack := range []bool{true, false} {
		for _, file := range files {
			name := strings.TrimSuffix(filepath.Base(file), ".json")
			t.Run(fmt.Sprintf("%s/attack=%t", name, attack), func(t *testing.T) {
				checkLichKingPhase2(t, name, attack)
			})
		}
	}
}

func checkLichKingPhase2(t *testing.T, name string, attack bool) {
	request := presetRaidSimRequest(t, name, 1)
	request.Encounter = lichKingPhase2Encounter(t, attack)
	request.SimOptions.Debug = true
	result := core.RunRaidSim(request)
	if result.ErrorResult != "" {
		t.Fatalf("sim error: %s", result.ErrorResult)
	}

	gone := map[string]bool{"2": true, "3": true, "4": true}
	appeared, left := []float64{}, 0
	var hits [4]int
	lastHit := 0.0
	for _, line := range strings.Split(result.Logs, "\n") {
		if m := targetStateRegex.FindStringSubmatch(line); m != nil {
			at, _ := strconv.ParseFloat(m[1], 64)
			switch m[3] {
			case "Appeared":
				gone[m[2]] = false
				if m[2] == "2" {
					appeared = append(appeared, at)
				}
			case "Left":
				gone[m[2]] = true
				left++
			}
			continue
		}
		if m := targetHitRegex.FindStringSubmatch(line); m != nil {
			if gone[m[2]] {
				t.Fatalf("hit a Val'kyr that is not there: %s", line)
			}
			index, _ := strconv.Atoi(m[2])
			hits[index-1]++
			at, _ := strconv.ParseFloat(m[1], 64)
			if at-lastHit > 15 && !strings.Contains(name, "Priest_") && !strings.Contains(name, "Holy") && !strings.Contains(name, "Resto") {
				t.Errorf("no damage from %.2f to %.2f", lastHit, at)
			}
			lastHit = at
		}
	}
	if want := []float64{24, 72, 120}; fmt.Sprint(appeared) != fmt.Sprint(want) {
		t.Errorf("waves at %v, expected %v", appeared, want)
	}
	if left != 9 {
		t.Errorf("%d Val'kyrs left, expected 9", left)
	}
	t.Logf("hits per target: %v", hits)
}

// The fight can be split over several workers, so nothing of a wave may be left for the next iteration.
func TestLichKingPhase2Split(t *testing.T) {
	for _, name := range []string{"FuryWarrior_p4", "FireMage_p4", "UnholyDK_p4", "AfflictionWarlock_p4"} {
		t.Run(name, func(t *testing.T) {
			request := presetRaidSimRequest(t, name, 40)
			request.Encounter = lichKingPhase2Encounter(t, true)
			request.Encounter.DurationVariation = 20 // so that fights also end in the middle of a wave
			single := core.RunRaidSim(googleProto.Clone(request).(*proto.RaidSimRequest))
			if single.ErrorResult != "" {
				t.Fatalf("sim error: %s", single.ErrorResult)
			}
			merged := runSplitAndCombine(t, request, 4)
			if a, b := single.RaidMetrics.Dps.Avg, merged.RaidMetrics.Dps.Avg; !closeEnough(a, b) {
				t.Fatalf("%f DPS in one run, %f split", a, b)
			}
		})
	}
}
