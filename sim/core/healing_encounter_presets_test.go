package core

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// The UI's presets (ui/core/healing_encounter_presets.ts) and these must stay in step: the healer test suites and
// the calibration use these, the healer pages the UI's. Compares the scale table, the 10-man shape and every
// preset's hit amounts.
func TestHealingEncounterPresetsMatchUI(t *testing.T) {
	data, err := os.ReadFile("../../ui/core/healing_encounter_presets.ts")
	if err != nil {
		t.Fatal(err)
	}
	// Git checkouts on Windows may use CRLF. Normalize before matching source
	// block delimiters so the parity check verifies presets on either platform.
	ts := strings.ReplaceAll(string(data), "\r\n", "\n")

	floats := func(list string) []float64 {
		var values []float64
		for _, field := range strings.Split(list, ",") {
			if field = strings.TrimSpace(field); field != "" {
				v, err := strconv.ParseFloat(field, 64)
				if err != nil {
					t.Fatalf("parsing %q: %v", field, err)
				}
				values = append(values, v)
			}
		}
		return values
	}
	equal := func(a, b []float64) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	// The scale table.
	table := ts[strings.Index(ts, "const PRESET_SCALE"):]
	table = table[:strings.Index(table, "\n};")]
	presetBlock := regexp.MustCompile(`(?s)\[Preset\.(\w+)\]: \{(.*?)\n\t\}`)
	sizeLine := regexp.MustCompile(`\[RaidSize\.(\w+)\]: \[([^\]]*)\]`)
	seen := 0
	for _, block := range presetBlock.FindAllStringSubmatch(table, -1) {
		preset := proto.HealingEncounter_Preset(proto.HealingEncounter_Preset_value[block[1]])
		for _, line := range sizeLine.FindAllStringSubmatch(block[2], -1) {
			size := proto.HealingEncounter_RaidSize(proto.HealingEncounter_RaidSize_value[line[1]])
			if ui, sim := floats(line[2]), healingEncounterScale[preset][size]; !equal(ui, sim) {
				t.Errorf("%s %s scale: UI %v, sim %v", block[1], line[1], ui, sim)
			}
			seen++
		}
	}
	if want := 2 * len(healingEncounterScale); seen != want {
		t.Errorf("found %d scale rows in the UI, want %d", seen, want)
	}

	if m := regexp.MustCompile(`const RAID_SCALE_10 = ([\d.]+);`).FindStringSubmatch(ts); m == nil || floats(m[1])[0] != healingEncounterRaidScale10 {
		t.Errorf("RAID_SCALE_10 differs from healingEncounterRaidScale10 (%v)", healingEncounterRaidScale10)
	}

	// Each preset's hits, in order.
	events := ts[strings.Index(ts, "function presetEvents"):]
	events = events[:strings.Index(events, "\n}\n")]
	amount := regexp.MustCompile(`amount: ([\d.]+)`)
	for _, part := range strings.Split(events, "case Preset.")[1:] {
		name := part[:strings.Index(part, ":")]
		amounts := amount.FindAllStringSubmatch(part, -1)
		if len(amounts) == 0 {
			continue // a case that falls through to the next (Mixed into default)
		}
		var ui []float64
		for _, a := range amounts {
			ui = append(ui, floats(a[1])...)
		}
		var sim []float64
		for _, e := range healingEncounterPresetEvents(proto.HealingEncounter_Preset(proto.HealingEncounter_Preset_value[name])) {
			sim = append(sim, e.Amount)
		}
		if !equal(ui, sim) {
			t.Errorf("%s hits: UI %v, sim %v", name, ui, sim)
		}
	}
}
