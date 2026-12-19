package feral

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/wowsims/wotlk/sim/common"
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/druid"
	googleProto "google.golang.org/protobuf/proto"
)

// The oracle checks an APL against the Optimal Rotation (rotation.go) decision by decision.
// It runs a sim with the APL, and every time the APL acts (or finds nothing to do) it asks
// the Optimal Rotation what it would do in that exact state:
//   - GCD actions: decideRotation (cast X / shift / wait),
//   - Tiger's Fury: wantTigersFury,
//   - Maul: wantMaul, checked on each bear swing.
//
// Both look at the same state, so any disagreement is a difference in rotation logic, not
// timing or RNG. The Optimal Rotation's own scheduling (when it looks, its input delay
// before shifts) is not part of this check.
//
// Run: FERAL_ORACLE=lacerateweaving (or mangleweaving) go test --tags=with_db -run TestAplOracle ./sim/druid/feral/
// Options: FERAL_ORACLE_ITERS (default 200), FERAL_ORACLE_SECS (300), FERAL_ORACLE_LATENCY (ms: a fixed
// Input Delay; default the 50-150 ms range),
// FERAL_ORACLE_EXAMPLES (examples shown per kind, 3), FERAL_ORACLE_GEAR (gear set, p4).

type oracleReport struct {
	checks     map[string]int
	mismatches map[string]int
	sigs       map[string]int
	examples   map[string][]string
	maxExample int
}

// check counts one decision of the given kind. A mismatch is grouped by its signature
// ("coded X, apl Y"), with a few examples (signature | state) kept per group.
func (r *oracleReport) check(kind string, ok bool, detail func() string) {
	r.checks[kind]++
	if ok {
		return
	}
	r.mismatches[kind]++
	text := detail()
	sig, _, _ := strings.Cut(text, " | ")
	key := kind + ": " + sig
	r.sigs[key]++
	if len(r.examples[key]) < r.maxExample {
		r.examples[key] = append(r.examples[key], text)
	}
}

func catDecisionString(cat *FeralDruid, d catDecision) string {
	switch d.kind {
	case catWait:
		return "wait"
	case catCast:
		return d.spell.ActionID.String()
	case catShift, catPowershift:
		if cat.InForm(druid.Cat) {
			return "shift bear"
		}
		return "shift cat"
	case catGift, catFlowerCast:
		return "gift"
	case catShiftAfterSwing:
		return "wait (shift after swing)"
	}
	return "?"
}

// catStateString describes the state a decision was made in.
func catStateString(cat *FeralDruid, sim *core.Simulation) string {
	form := "caster"
	if cat.InForm(druid.Cat) {
		form = "cat"
	} else if cat.InForm(druid.Bear) {
		form = "bear"
	}
	dur := func(t time.Duration) string { return strconv.FormatFloat(t.Seconds(), 'f', 2, 64) }
	lac := cat.Lacerate.CurDot()
	rip := cat.Rip.CurDot()
	rake := cat.Rake.CurDot()
	s := fmt.Sprintf("t=%s left=%s %s E=%.1f R=%.0f CP=%d gcd=%s swing=%s",
		dur(sim.CurrentTime), dur(sim.GetRemainingDuration()), form, cat.CurrentEnergy(), cat.CurrentRage(), cat.ComboPoints(),
		dur(cat.GCD.TimeToReady(sim)), dur(cat.AutoAttacks.NextAttackAt()-sim.CurrentTime))
	if cat.ClearcastingAura.IsActive() {
		s += fmt.Sprintf(" CC(%s old, bite castable %t)", dur(cat.ClearcastingAura.TimeActive(sim)), cat.FerociousBite.CanCast(sim, cat.CurrentTarget))
	}
	if cat.TigersFuryAura.IsActive() {
		s += " TF"
	}
	if cat.BerserkAura.IsActive() {
		s += " Berserk"
	}
	if lac.IsActive() {
		s += fmt.Sprintf(" lac=%dx%s", lac.GetStacks(), dur(lac.RemainingDuration(sim)))
	}
	if rip.IsActive() {
		s += " rip=" + dur(rip.RemainingDuration(sim))
	}
	if rake.IsActive() {
		s += " rake=" + dur(rake.RemainingDuration(sim))
	}
	if cat.SavageRoarAura.IsActive() {
		s += " roar=" + dur(cat.SavageRoarAura.RemainingDuration(sim))
	}
	if cat.bleedAura != nil && cat.bleedAura.IsActive() {
		s += " mangle=" + dur(cat.bleedAura.RemainingDuration(sim))
	}
	s += fmt.Sprintf(" tfcd=%s bersUsed=%t xsE=%.1f", dur(cat.TigersFury.TimeToReady(sim)), cat.berserkUsed, (&APLValueCatExcessEnergy{cat: cat}).GetFloat(sim))
	return s
}

// syncOracleState updates what the Optimal Rotation reads at the start of each decision.
func syncOracleState(cat *FeralDruid, sim *core.Simulation) {
	cat.missChance = cat.MissChance()
	cat.bleedAura = cat.CurrentTarget.GetExclusiveEffectCategory(core.BleedEffectCategory).GetActiveAura()
	if cat.BerserkAura.IsActive() {
		cat.berserkUsed = true
	}
}

// State when the APL last queued Maul, for Maul mismatch examples.
var maulQueuedState string
var dumpedMaul bool

func installAplOracle(report *oracleReport) {
	testHookNew = func(cat *FeralDruid) {
		// The Optimal Rotation's settings, as in the default APL.
		cat.setupRotation(&proto.FeralDruid_Rotation{
			RotationType:       proto.FeralDruid_Rotation_SingleTarget,
			MaintainFaerieFire: true,
			UseRake:            true,
			UseBite:            true,
			BiteTime:           4,
			MaxFfDelay:         0.1,
			MinRoarOffset:      25,
			RipLeeway:          4,
		})
	}
	testHookReset = func(cat *FeralDruid, sim *core.Simulation) {
		cat.decideAsIdolWeaving = cat.RelicSwap.IsAPLControlled()
		if cat.decideAsIdolWeaving {
			cat.Rotation.IdolWeave = true
		}

		cat.Unit.Rotation.DecisionObserver = func(sim *core.Simulation, action *core.APLAction) {
			if sim.CurrentTime < 0 {
				return
			}
			syncOracleState(cat, sim)

			if action == nil {
				// The APL has nothing (more) to do now.
				if cat.TigersFury.IsReady(sim) {
					report.check("tigers fury", !cat.wantTigersFury(sim), func() string {
						return "coded TF, apl nothing | " + catStateString(cat, sim)
					})
				}
				if cat.GCD.IsReady(sim) && sim.CurrentTime < sim.Duration {
					d := cat.decideRotation(sim)
					acts := d.kind != catWait && d.kind != catShiftAfterSwing
					rot := cat.Unit.Rotation
					if endsAt := rot.InputDelayEndsAt(); endsAt > sim.CurrentTime {
						// The APL is waiting out an Input Delay. If it started it just now, the
						// Optimal Rotation must want to act too (it decides again when it ends).
						if rot.InputDelayStartedAt() == sim.CurrentTime {
							report.check("gcd", acts, func() string {
								return fmt.Sprintf("coded %s, apl starts the input delay | %s", catDecisionString(cat, d), catStateString(cat, sim))
							})
						}
					} else {
						report.check("gcd", !acts, func() string {
							return fmt.Sprintf("coded %s, apl nothing | %s", catDecisionString(cat, d), catStateString(cat, sim))
						})
					}
				}
				return
			}

			spell := action.CastSpell()
			if spell == nil {
				return
			}
			if spell == cat.MaulQueueSpell.Spell {
				maulQueuedState = catStateString(cat, sim)
				if os.Getenv("FERAL_ORACLE_DUMP") != "" && !dumpedMaul {
					dumpedMaul = true
					fmt.Println(action.String())
				}
				return
			}
			if spell == cat.TigersFury.Spell {
				report.check("tigers fury", cat.wantTigersFury(sim), func() string {
					return "apl TF, coded not | " + catStateString(cat, sim)
				})
				return
			}
			if spell.DefaultCast.GCD == 0 || !cat.GCD.IsReady(sim) {
				return
			}

			d := cat.decideRotation(sim)
			var ok bool
			switch d.kind {
			case catCast:
				ok = d.spell.Spell == spell
			case catShift, catPowershift:
				ok = spell == cat.CatForm.Spell || spell == cat.BearForm.Spell
			case catGift, catFlowerCast:
				ok = spell == cat.GiftOfTheWild.Spell
			}
			report.check("gcd", ok, func() string {
				return fmt.Sprintf("coded %s, apl %s | %s", catDecisionString(cat, d), spell.ActionID, catStateString(cat, sim))
			})
		}
	}

	testHookMaulSwing = func(cat *FeralDruid, sim *core.Simulation) {
		if cat.usingHardcodedAPL || !cat.InForm(druid.Bear) {
			return
		}
		syncOracleState(cat, sim)
		aplMauls := cat.MaulQueueAura.IsActive() && cat.Maul.Spell.CanCast(sim, cat.CurrentTarget)
		codedMauls := cat.CurrentRage() >= cat.Maul.DefaultCast.Cost && cat.wantMaul(sim)
		report.check("maul", aplMauls == codedMauls, func() string {
			return fmt.Sprintf("apl maul=%t coded maul=%t | %s\n           queued at: %s", aplMauls, codedMauls, catStateString(cat, sim), maulQueuedState)
		})
	}
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return def
}

func TestAplOracle(t *testing.T) {
	aplName := os.Getenv("FERAL_ORACLE")
	if aplName == "" {
		t.Skip("set FERAL_ORACLE=<apl name> to check an APL against the Optimal Rotation")
	}

	report := &oracleReport{
		checks:     map[string]int{},
		mismatches: map[string]int{},
		sigs:       map[string]int{},
		examples:   map[string][]string{},
		maxExample: envInt("FERAL_ORACLE_EXAMPLES", 3),
	}
	installAplOracle(report)
	defer func() {
		testHookNew = nil
		testHookReset = nil
		testHookMaulSwing = nil
	}()

	gearSet := os.Getenv("FERAL_ORACLE_GEAR")
	if gearSet == "" {
		gearSet = "p4"
	}
	options := oracleOptions(aplName)

	player := &proto.Player{
		Race:          proto.Race_RaceTauren,
		Class:         proto.Class_ClassDruid,
		Equipment:     core.GetGearSet("../../../ui/feral_druid/gear_sets", gearSet).GearSet,
		Consumes:      FullConsumes,
		Spec:          &proto.Player_FeralDruid{FeralDruid: options},
		Buffs:         core.FullIndividualBuffs,
		Glyphs:        StandardGlyphs,
		TalentsString: BearweaveTalents,
		Rotation:      core.GetAplRotation("../../../ui/feral_druid/apls", aplName).Rotation,
	}
	res := core.RunRaidSim(&proto.RaidSimRequest{
		Raid: core.SinglePlayerRaidProto(player, core.FullPartyBuffs, core.FullRaidBuffs, core.FullDebuffs),
		Encounter: &proto.Encounter{
			Duration: float64(envInt("FERAL_ORACLE_SECS", 300)),
			Targets:  []*proto.Target{core.NewDefaultTarget()},
		},
		SimOptions: &proto.SimOptions{Iterations: int32(envInt("FERAL_ORACLE_ITERS", 200)), RandomSeed: 1},
	})
	if res.ErrorResult != "" {
		t.Fatalf("sim failed: %s", res.ErrorResult)
	}

	kinds := make([]string, 0, len(report.checks))
	for k := range report.checks {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)

	var out strings.Builder
	fmt.Fprintf(&out, "\n=== APL oracle: %s vs Optimal Rotation (DPS %.1f) ===\n", aplName, res.RaidMetrics.Dps.Avg)
	for _, k := range kinds {
		n, bad := report.checks[k], report.mismatches[k]
		fmt.Fprintf(&out, "%-12s %8d checks %7d mismatches (%.3f%%)\n", k, n, bad, 100*float64(bad)/float64(max(n, 1)))
	}
	sigs := make([]string, 0, len(report.sigs))
	for k := range report.sigs {
		sigs = append(sigs, k)
	}
	sort.Slice(sigs, func(i, j int) bool { return report.sigs[sigs[i]] > report.sigs[sigs[j]] })
	for _, k := range sigs {
		fmt.Fprintf(&out, "\n%6d x %s\n", report.sigs[k], k)
		for _, e := range report.examples[k] {
			_, state, _ := strings.Cut(e, " | ")
			fmt.Fprintf(&out, "         %s\n", state)
		}
	}
	fmt.Print(out.String())
}

// TestAplVsOptimalRotation sims an APL and the Optimal Rotation (default APL) on the same
// setup and seed and prints DPS and casts per iteration side by side. Unlike the oracle this
// includes each one's own timing (when it looks, input delays).
//
// Run: FERAL_COMPARE=lacerateweaving go test --tags=with_db -v -run TestAplVsOptimalRotation ./sim/druid/feral/
// (same FERAL_ORACLE_* options as the oracle)
func TestAplVsOptimalRotation(t *testing.T) {
	aplName := os.Getenv("FERAL_COMPARE")
	if aplName == "" {
		t.Skip("set FERAL_COMPARE=<apl name> to compare an APL with the Optimal Rotation")
	}
	gearSet := os.Getenv("FERAL_ORACLE_GEAR")
	if gearSet == "" {
		gearSet = "p4"
	}
	iters := int32(envInt("FERAL_ORACLE_ITERS", 2000))

	run := func(apl string) (*proto.UnitMetrics, float64) {
		options := oracleOptions(aplName)
		player := &proto.Player{
			Race:          proto.Race_RaceTauren,
			Class:         proto.Class_ClassDruid,
			Equipment:     core.GetGearSet("../../../ui/feral_druid/gear_sets", gearSet).GearSet,
			Consumes:      FullConsumes,
			Spec:          &proto.Player_FeralDruid{FeralDruid: options},
			Buffs:         core.FullIndividualBuffs,
			Glyphs:        StandardGlyphs,
			TalentsString: BearweaveTalents,
			Rotation:      core.GetAplRotation("../../../ui/feral_druid/apls", apl).Rotation,
		}
		res := core.RunRaidSim(&proto.RaidSimRequest{
			Raid: core.SinglePlayerRaidProto(player, core.FullPartyBuffs, core.FullRaidBuffs, core.FullDebuffs),
			Encounter: &proto.Encounter{
				Duration: float64(envInt("FERAL_ORACLE_SECS", 300)),
				Targets:  []*proto.Target{core.NewDefaultTarget()},
			},
			SimOptions: &proto.SimOptions{Iterations: iters, RandomSeed: 1},
		})
		if res.ErrorResult != "" {
			t.Fatalf("%s: sim failed: %s", apl, res.ErrorResult)
		}
		unit := res.RaidMetrics.Parties[0].Players[0]
		return unit, unit.Dps.Avg
	}

	casts := func(unit *proto.UnitMetrics) map[string]float64 {
		out := map[string]float64{}
		for _, a := range unit.Actions {
			var n int32
			for _, tgt := range a.Targets {
				n += tgt.Casts
			}
			out[core.ProtoToActionID(a.Id).String()] += float64(n) / float64(iters)
		}
		return out
	}

	start := time.Now()
	optUnit, optDps := run("default")
	optTime := time.Since(start)
	start = time.Now()
	aplUnit, aplDps := run(aplName)
	aplTime := time.Since(start)
	optCasts, aplCasts := casts(optUnit), casts(aplUnit)
	names := map[string]bool{}
	for n := range optCasts {
		names[n] = true
	}
	for n := range aplCasts {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)

	var out strings.Builder
	fmt.Fprintf(&out, "\n=== %s vs Optimal Rotation, %s, %ds, %d iterations ===\n", aplName, gearSet, envInt("FERAL_ORACLE_SECS", 300), iters)
	fmt.Fprintf(&out, "DPS  optimal %.6f (+-%.3f)  apl %.6f (+-%.3f)  diff %+.4f%%\n", optDps, optUnit.Dps.Stdev/math.Sqrt(float64(iters)),
		aplDps, aplUnit.Dps.Stdev/math.Sqrt(float64(iters)), 100*(aplDps/optDps-1))
	fmt.Fprintf(&out, "time optimal %s  apl %s  (x%.2f)\n", optTime.Round(time.Millisecond), aplTime.Round(time.Millisecond), aplTime.Seconds()/optTime.Seconds())
	fmt.Fprintf(&out, "%-36s %9s %9s %8s\n", "casts/iteration", "optimal", "apl", "diff")
	for _, n := range sorted {
		if d := aplCasts[n] - optCasts[n]; math.Abs(d) >= 0.05 {
			fmt.Fprintf(&out, "%-36s %9.2f %9.2f %+8.2f\n", n, optCasts[n], aplCasts[n], d)
		}
	}
	fmt.Print(out.String())
}

// TestAplVsOptimalLogs writes one-iteration debug logs of an APL and of the Optimal Rotation
// on the same seed (FERAL_LOGS=<apl>, FERAL_LOG_SEED, FERAL_LOG_DIR default /tmp), to diff
// where their timing first differs.
func TestAplVsOptimalLogs(t *testing.T) {
	aplName := os.Getenv("FERAL_LOGS")
	if aplName == "" {
		t.Skip("set FERAL_LOGS=<apl name> to write comparison logs")
	}
	dir := os.Getenv("FERAL_LOG_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	gearSet := os.Getenv("FERAL_ORACLE_GEAR")
	if gearSet == "" {
		gearSet = "p4"
	}
	for _, apl := range []string{"default", aplName} {
		options := oracleOptions(aplName)
		player := &proto.Player{
			Race:          proto.Race_RaceTauren,
			Class:         proto.Class_ClassDruid,
			Equipment:     core.GetGearSet("../../../ui/feral_druid/gear_sets", gearSet).GearSet,
			Consumes:      FullConsumes,
			Spec:          &proto.Player_FeralDruid{FeralDruid: options},
			Buffs:         core.FullIndividualBuffs,
			Glyphs:        StandardGlyphs,
			TalentsString: BearweaveTalents,
			Rotation:      core.GetAplRotation("../../../ui/feral_druid/apls", apl).Rotation,
		}
		res := core.RunRaidSim(&proto.RaidSimRequest{
			Raid: core.SinglePlayerRaidProto(player, core.FullPartyBuffs, core.FullRaidBuffs, core.FullDebuffs),
			Encounter: &proto.Encounter{
				Duration: float64(envInt("FERAL_ORACLE_SECS", 300)),
				Targets:  []*proto.Target{core.NewDefaultTarget()},
			},
			SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: int64(envInt("FERAL_LOG_SEED", 1)), Debug: true},
		})
		if res.ErrorResult != "" {
			t.Fatalf("%s: %s", apl, res.ErrorResult)
		}
		if err := os.WriteFile(fmt.Sprintf("%s/feral_%s.log", dir, apl), []byte(res.Logs), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAplWarnings prints the validation warnings of an APL (FERAL_WARNINGS=<apl>): values that
// failed to build are dropped from and/or conditions without failing the sim.
func TestAplWarnings(t *testing.T) {
	aplName := os.Getenv("FERAL_WARNINGS")
	if aplName == "" {
		t.Skip("set FERAL_WARNINGS=<apl name> to print an APL's warnings")
	}
	player := &proto.Player{
		Race:          proto.Race_RaceTauren,
		Class:         proto.Class_ClassDruid,
		Equipment:     core.GetGearSet("../../../ui/feral_druid/gear_sets", "p4").GearSet,
		Consumes:      FullConsumes,
		Spec:          &proto.Player_FeralDruid{FeralDruid: oracleOptions(aplName)},
		Buffs:         core.FullIndividualBuffs,
		Glyphs:        StandardGlyphs,
		TalentsString: BearweaveTalents,
		Rotation:      core.GetAplRotation("../../../ui/feral_druid/apls", aplName).Rotation,
	}
	res := core.ComputeStats(&proto.ComputeStatsRequest{
		Raid: core.SinglePlayerRaidProto(player, core.FullPartyBuffs, core.FullRaidBuffs, core.FullDebuffs),
	})
	stats := res.RaidStats.Parties[0].Players[0].RotationStats
	for i, a := range stats.PrepullActions {
		for _, w := range a.Warnings {
			fmt.Printf("prepull %d: %s\n", i, w)
		}
	}
	for i, a := range stats.PriorityList {
		for _, w := range a.Warnings {
			fmt.Printf("row %d: %s\n", i, w)
		}
	}
}

// oracleOptions returns the spec options an APL is checked with, with idolweave on: Mangleweave
// for an APL named mangleweav..., otherwise Lacerateweave. The Optimal Rotation it's compared
// against plays the same bearweave type.
func oracleOptions(aplName string) *proto.FeralDruid {
	base := PlayerOptionsLacerateweave
	if strings.HasPrefix(aplName, "mangleweav") {
		base = PlayerOptionsMangleweave
	}
	options := googleProto.Clone(base.FeralDruid).(*proto.FeralDruid)
	setOracleInputDelay(options)
	options.Options.IdolWeaveActive = true
	return options
}

// setOracleInputDelay applies FERAL_ORACLE_LATENCY as a fixed Input Delay (min = max); unset keeps
// the default range.
func setOracleInputDelay(options *proto.FeralDruid) {
	if v := envInt("FERAL_ORACLE_LATENCY", 0); v > 0 {
		options.Options.InputDelayMinMs = int32(v)
		options.Options.InputDelayMaxMs = int32(v)
	}
}
