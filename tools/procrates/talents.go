package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wowsims/wotlk/sim/core/proto"
)

var treesDir = flag.String("trees", "ui/core/talents/trees", "The UI's talent trees, for each talent's place in a talent string")

// talentGear is gear a class's talent runs wear, for talents that need a weapon type or a shield.
var talentGear map[proto.Class]*proto.EquipmentSpec

// TalentRates is the proc rolls a talent sets up, at each of its ranks.
type TalentRates struct {
	Class string   `json:"class"` // The proto Class, such as "ClassWarrior".
	Field string   `json:"field"` // As the UI's talent trees name it.
	Spec  string   `json:"spec"`
	Ranks [][]Rate `json:"ranks"` // Ranks[0] is rank 1.
}

var talentTreeFiles = map[proto.Class]string{
	proto.Class_ClassDeathknight: "deathknight",
	proto.Class_ClassDruid:       "druid",
	proto.Class_ClassHunter:      "hunter",
	proto.Class_ClassMage:        "mage",
	proto.Class_ClassPaladin:     "paladin",
	proto.Class_ClassPriest:      "priest",
	proto.Class_ClassRogue:       "rogue",
	proto.Class_ClassShaman:      "shaman",
	proto.Class_ClassWarlock:     "warlock",
	proto.Class_ClassWarrior:     "warrior",
}

type talentTree struct {
	Talents []struct {
		FieldName string `json:"fieldName"`
		MaxPoints int    `json:"maxPoints"`
	} `json:"talents"`
}

// talentString is a talent string with points in one talent only: a digit per talent, in tree order.
func talentString(trees []talentTree, tree, talent, points int) string {
	parts := make([]string, len(trees))
	for t := range trees {
		if t == tree {
			parts[t] = strings.Repeat("0", talent) + fmt.Sprint(points)
		}
	}
	return strings.Join(parts, "-")
}

// talentProcRates takes each talent at each rank, alone, against no talents at all: the first spec of
// the class the talent sets proc rolls up for is the one recorded.
func talentProcRates() ([]TalentRates, []string, error) {
	var out []TalentRates
	var errs []string
	classes := make([]proto.Class, 0, len(talentTreeFiles))
	for class := range talentTreeFiles {
		classes = append(classes, class)
	}
	slices.Sort(classes)
	for _, class := range classes {
		file := talentTreeFiles[class]
		data, err := os.ReadFile(filepath.Join(*treesDir, file+".json"))
		if err != nil {
			return nil, nil, err
		}
		var trees []talentTree
		if err := json.Unmarshal(data, &trees); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", file, err)
		}
		tries := specsFor([]proto.Class{class})
		for t, tree := range trees {
			for i, talent := range tree.Talents {
				at := func(points int) func(with, without *proto.Player) {
					return func(with, without *proto.Player) {
						with.TalentsString = talentString(trees, t, i, points)
						without.TalentsString = ""
						if gear := talentGear[class]; gear != nil {
							with.Equipment, without.Equipment = gear, gear
						}
					}
				}
				entry, e := firstRatesWith(talent.FieldName, tries, at(talent.MaxPoints))
				errs = append(errs, e...)
				if len(entry.Rates) == 0 {
					continue
				}
				var s spec
				for _, candidate := range tries {
					if candidate.name == entry.Spec {
						s = candidate
					}
				}
				ranks := make([][]Rate, talent.MaxPoints)
				ranks[talent.MaxPoints-1] = entry.Rates
				for points := 1; points < talent.MaxPoints; points++ {
					with, without := s.player(), s.player()
					at(points)(with, without)
					if ranks[points-1], err = gearRates(with, without); err != nil {
						errs = append(errs, fmt.Sprintf("%s rank %d: %v", talent.FieldName, points, err))
					}
				}
				out = append(out, TalentRates{Class: class.String(), Field: talent.FieldName, Spec: entry.Spec, Ranks: ranks})
			}
		}
	}
	return out, errs, nil
}

// firstRatesWith is firstRates for any change to the player, such as its talents.
func firstRatesWith(name string, tries []spec, set func(with, without *proto.Player)) (Entry, []string) {
	var errs []string
	for _, s := range tries {
		with, without := s.player(), s.player()
		set(with, without)
		rates, err := gearRates(with, without)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s as %s: %v", name, s.name, err))
			continue
		}
		if len(rates) > 0 {
			return Entry{Name: name, Spec: s.name, Rates: rates}, nil
		}
	}
	if len(errs) < len(tries) {
		errs = nil
	}
	return Entry{Name: name}, errs
}
