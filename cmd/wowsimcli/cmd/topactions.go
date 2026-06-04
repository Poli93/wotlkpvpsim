package cmd

import (
	"fmt"
	"log"
	"os"
	"sort"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"google.golang.org/protobuf/encoding/protojson"
)

var (
	taSortBy string
	taTop    int
)

var topActionsCmd = &cobra.Command{
	Use:   "topactions",
	Short: "Run a sim and rank each player's abilities by DPS / TPS / DPET / casts",
	Run:   topActionsMain,
}

func init() {
	topActionsCmd.Flags().StringVar(&infile, "infile", "input.json", "location of input file (RaidSimRequest in protojson format)")
	topActionsCmd.Flags().StringVar(&taSortBy, "sort", "dps", "metric to sort by: dps | tps | dpet | casts")
	topActionsCmd.Flags().IntVar(&taTop, "top", 10, "number of top abilities to print per player (0 = all)")
	topActionsCmd.Flags().BoolVar(&verbose, "verbose", false, "print progress during runtime")
	topActionsCmd.MarkFlagRequired("infile")
}

// actionRow holds the per-iteration, duration-normalized metrics for one ability,
// combined across all of its targets. The formulas mirror the detailed-results UI
// (see ui/core/proto_utils/sim_result.ts TargetedActionMetrics).
type actionRow struct {
	label string
	dps   float64
	tps   float64
	dpet  float64
	casts float64
}

func topActionsMain(cmd *cobra.Command, args []string) {
	data, err := os.ReadFile(infile)
	if err != nil {
		log.Fatalf("failed to load input json file %q: %v", infile, err)
	}
	input := &proto.RaidSimRequest{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(data, input); err != nil {
		log.Fatalf("failed to load input json file: %s", err)
	}

	reporter := make(chan *proto.ProgressMetrics, 10)
	core.RunRaidSimAsync(input, reporter)

	var result *proto.RaidSimResult
	for v := range reporter {
		if v.FinalRaidResult != nil {
			result = v.FinalRaidResult
			break
		}
		if verbose {
			fmt.Printf("Sim Progress: %d / %d\n", v.CompletedIterations, v.TotalIterations)
		}
	}

	if result == nil || result.ErrorResult != "" {
		log.Fatalf("sim failed: %s", result.GetErrorResult())
	}

	iterations := input.SimOptions.GetIterations()
	if iterations <= 0 {
		iterations = 1
	}
	duration := result.GetAvgIterationDuration()
	if duration <= 0 {
		duration = 1
	}

	for _, party := range result.GetRaidMetrics().GetParties() {
		for _, player := range party.GetPlayers() {
			printUnitActions(player, iterations, duration, "")
			for _, pet := range player.GetPets() {
				printUnitActions(pet, iterations, duration, player.GetName()+" - ")
			}
		}
	}
}

func printUnitActions(unit *proto.UnitMetrics, iterations int32, duration float64, prefix string) {
	rows := make([]actionRow, 0, len(unit.GetActions()))
	for _, action := range unit.GetActions() {
		row := combineAction(action, iterations, duration)
		if row.casts == 0 && row.dps == 0 && row.tps == 0 {
			continue
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return sortKey(rows[i]) > sortKey(rows[j])
	})

	limit := len(rows)
	if taTop > 0 && taTop < limit {
		limit = taTop
	}

	fmt.Printf("\n=== %s%s — top %d abilities by %s (%.1fs, %d iterations) ===\n",
		prefix, unit.GetName(), limit, taSortBy, duration, iterations)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "Ability\tDPS\tTPS\tDPET\tCasts")
	for _, r := range rows[:limit] {
		fmt.Fprintf(w, "%s\t%.1f\t%.1f\t%.1f\t%.1f\n", r.label, r.dps, r.tps, r.dpet, r.casts)
	}
	w.Flush()
}

func combineAction(action *proto.ActionMetrics, iterations int32, duration float64) actionRow {
	var damage, threat, castTimeMs float64
	var casts, hitAttempts int32
	for _, t := range action.GetTargets() {
		damage += t.GetDamage()
		threat += t.GetThreat()
		castTimeMs += t.GetCastTimeMs()
		casts += t.GetCasts()
		hitAttempts += t.GetMisses() + t.GetDodges() + t.GetParries() +
			t.GetBlocks() + t.GetGlances() + t.GetCrits() + t.GetHits()
	}

	iter := float64(iterations)
	effectiveCasts := float64(casts)
	if effectiveCasts == 0 {
		effectiveCasts = float64(hitAttempts)
	}
	castsPerIter := effectiveCasts / iter

	row := actionRow{
		label: actionLabel(action.GetId()),
		dps:   damage / iter / duration,
		tps:   threat / iter / duration,
		casts: castsPerIter,
	}

	// DPET = avg damage per cast / avg cast time (falling back to a 1.5s GCD).
	avgCast := (damage / iter) / max(castsPerIter, 1)
	if castsPerIter > 0 {
		avgCastTimeMs := castTimeMs / iter / castsPerIter
		if avgCastTimeMs > 0 {
			row.dpet = avgCast / (avgCastTimeMs / 1000)
		} else {
			row.dpet = avgCast / 1.5
		}
	}
	return row
}

func sortKey(r actionRow) float64 {
	switch taSortBy {
	case "tps":
		return r.tps
	case "dpet":
		return r.dpet
	case "casts":
		return r.casts
	default:
		return r.dps
	}
}

func actionLabel(id *proto.ActionID) string {
	if id == nil {
		return "(unknown)"
	}
	var base string
	switch {
	case id.GetSpellId() != 0:
		base = fmt.Sprintf("Spell %d", id.GetSpellId())
	case id.GetItemId() != 0:
		base = fmt.Sprintf("Item %d", id.GetItemId())
	case id.GetOtherId() != proto.OtherAction_OtherActionNone:
		base = id.GetOtherId().String()
	default:
		base = "(none)"
	}
	if id.GetTag() != 0 {
		base = fmt.Sprintf("%s [tag %d]", base, id.GetTag())
	}
	return base
}
