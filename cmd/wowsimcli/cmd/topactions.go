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
	rows := core.SummarizeActions(unit, iterations, duration)
	if len(rows) == 0 {
		return
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].Metric(taSortBy) > rows[j].Metric(taSortBy)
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
		fmt.Fprintf(w, "%s\t%.1f\t%.1f\t%.1f\t%.1f\n", r.Label, r.DPS, r.TPS, r.DPET, r.Casts)
	}
	w.Flush()
}
