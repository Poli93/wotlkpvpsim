package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	"google.golang.org/protobuf/encoding/prototext"
)

// ProfileAction is one ability's contribution in a spec performance profile.
type ProfileAction struct {
	Label    string  `json:"label"`
	DPS      float64 `json:"dps"`
	TPS      float64 `json:"tps"`
	TPH      float64 `json:"tph"`      // threat per hit/tick (single-instance threat, not a rate)
	TPHFull  float64 `json:"tphFull"`  // threat per full application (periodic abilities only)
	Periodic bool    `json:"periodic"` // DoT/channel: TPH is one tick, TPHFull one full application
	DPET     float64 `json:"dpet"`
	HPS      float64 `json:"hps"`
	HPCT     float64 `json:"hpct"`
}

// SpecProfile is the cross-spec performance summary written to "<SuiteName>.report" alongside
// the regression ".results" file. Sustain comes from the long "Average" encounter; burst from the
// short cooldowns-on-pull "Burst" encounter. Actions holds every meaningful ability from the sustain
// run, so the "specreport" CLI can derive any top-N (by DPS/TPS/DPET/HPCT) view across specs.
type SpecProfile struct {
	Spec       string          `json:"spec"`
	Phase      int             `json:"phase"`
	SustainDPS float64         `json:"sustainDPS"`
	SustainTPS float64         `json:"sustainTPS"`
	SustainHPS float64         `json:"sustainHPS"`
	BurstDPS   float64         `json:"burstDPS"`
	BurstTPS   float64         `json:"burstTPS"`
	BurstHPS   float64         `json:"burstHPS"`
	APM        float64         `json:"apm"`             // sustain actions per minute
	Downtime   float64         `json:"downtimePercent"` // sustain % of the fight the GCD is idle
	Actions    []ProfileAction `json:"actions"`
}

// Precise enough to detect very small changes to test results, but truncated
// enough that we don't have flaky tests due to different OS/Go versions with
// different float rounding behavior.
const storagePrecision = 5

type IndividualTestSuite struct {
	Name string

	// Names of all the tests, in the order they are tested.
	testNames []string

	testResults *proto.TestSuiteResult

	// Performance profile aggregated from the "Average" (sustain) and "Burst" tests, if they run.
	profile *SpecProfile

	// Content phase of this suite's gear set (set from the generator), recorded into the profile.
	phase int
}

func NewIndividualTestSuite(suiteName string) *IndividualTestSuite {
	return &IndividualTestSuite{
		Name:        suiteName,
		testResults: newTestSuiteResult(),
	}
}

func (testSuite *IndividualTestSuite) TestCharacterStats(testName string, csr *proto.ComputeStatsRequest) {
	testSuite.testNames = append(testSuite.testNames, testName)

	result := ComputeStats(csr)
	finalStats := stats.FromFloatArray(result.RaidStats.Parties[0].Players[0].FinalStats.Stats)

	testSuite.testResults.CharacterStatsResults[testName] = &proto.CharacterStatsTestResult{
		FinalStats: toFixedStats(finalStats[:], storagePrecision),
	}
}

func (testSuite *IndividualTestSuite) TestStatWeights(testName string, swr *proto.StatWeightsRequest) {
	testSuite.testNames = append(testSuite.testNames, testName)

	result := StatWeights(swr)
	weights := stats.FromFloatArray(result.Dps.Weights.Stats)

	testSuite.testResults.StatWeightsResults[testName] = &proto.StatWeightsTestResult{
		Weights: toFixedStats(weights[:], storagePrecision),
	}
}

func (testSuite *IndividualTestSuite) TestDPS(testName string, rsr *proto.RaidSimRequest) {
	testSuite.testNames = append(testSuite.testNames, testName)

	result := RunRaidSim(rsr)
	if result.Logs != "" {
		fmt.Printf("LOGS: %s\n", result.Logs)
	}
	if result.ErrorResult != "" {
		panic("simulation failed to run: " + result.ErrorResult)
	}
	testSuite.testResults.DpsResults[testName] = &proto.DpsTestResult{
		Dps:  toFixed(result.RaidMetrics.Dps.Avg, storagePrecision),
		Tps:  toFixed(result.RaidMetrics.Parties[0].Players[0].Threat.Avg, storagePrecision),
		Dtps: toFixed(result.RaidMetrics.Parties[0].Players[0].Dtps.Avg, storagePrecision),
		Hps:  toFixed(result.RaidMetrics.Parties[0].Players[0].Hps.Avg, storagePrecision),
	}

	testSuite.recordProfile(testName, rsr, result)
}

// recordProfile captures sustain/burst metrics and the top abilities from the long "Average" and
// short "Burst" encounters, so they can be written to the spec report. Other tests are ignored.
func (testSuite *IndividualTestSuite) recordProfile(testName string, rsr *proto.RaidSimRequest, result *proto.RaidSimResult) {
	isAverage := strings.Contains(testName, "Average")
	isBurst := strings.Contains(testName, "Burst")
	if !isAverage && !isBurst {
		return
	}
	if testSuite.profile == nil {
		testSuite.profile = &SpecProfile{Spec: testSuite.Name, Phase: testSuite.phase}
	}

	player := result.RaidMetrics.Parties[0].Players[0]
	dps := result.RaidMetrics.Dps.Avg
	tps := player.Threat.Avg
	hps := player.Hps.Avg

	if isBurst {
		testSuite.profile.BurstDPS = toFixed(dps, storagePrecision)
		testSuite.profile.BurstTPS = toFixed(tps, storagePrecision)
		testSuite.profile.BurstHPS = toFixed(hps, storagePrecision)
		return
	}

	// Average == sustain. Use it for the headline sustain numbers and the per-ability breakdown.
	testSuite.profile.SustainDPS = toFixed(dps, storagePrecision)
	testSuite.profile.SustainTPS = toFixed(tps, storagePrecision)
	testSuite.profile.SustainHPS = toFixed(hps, storagePrecision)

	duration := result.GetAvgIterationDuration()
	apm, downtime := SummarizeUnitActivity(player, rsr.SimOptions.GetIterations(), duration)
	testSuite.profile.APM = toFixed(apm, storagePrecision)
	testSuite.profile.Downtime = toFixed(downtime, storagePrecision)
	rows := SummarizeActions(player, rsr.SimOptions.GetIterations(), duration)
	testSuite.profile.Actions = profileActions(rows)
}

func profileActions(rows []ActionSummary) []ProfileAction {
	out := make([]ProfileAction, 0, len(rows))
	for _, r := range rows {
		out = append(out, ProfileAction{
			Label:    r.Label,
			DPS:      toFixed(r.DPS, storagePrecision),
			TPS:      toFixed(r.TPS, storagePrecision),
			TPH:      toFixed(r.TPH, storagePrecision),
			TPHFull:  toFixed(r.TPHFull, storagePrecision),
			Periodic: r.Periodic,
			DPET:     toFixed(r.DPET, storagePrecision),
			HPS:      toFixed(r.HPS, storagePrecision),
			HPCT:     toFixed(r.HPCT, storagePrecision),
		})
	}
	return out
}

func (testSuite *IndividualTestSuite) TestCasts(testName string, rsr *proto.RaidSimRequest) {
	testSuite.testNames = append(testSuite.testNames, testName)
	result := RunRaidSim(rsr)
	if result.Logs != "" {
		fmt.Printf("LOGS: %s\n", result.Logs)
	}
	if result.ErrorResult != "" {
		panic("simulation failed to run: " + result.ErrorResult)
	}
	castsByAction := make(map[string]float64, 0)
	for _, metric := range result.RaidMetrics.Parties[0].Players[0].Actions {
		name := metric.Id.String()
		name = strings.ReplaceAll(name, "  ", " ")
		for _, targetMetrics := range metric.Targets {
			if val, ok := castsByAction[name]; ok {
				castsByAction[name] = val + float64(targetMetrics.Casts)
			} else {
				castsByAction[name] = float64(targetMetrics.Casts)
			}
		}
		castsByAction[name] /= float64(rsr.SimOptions.Iterations)
		castsByAction[name] *= 10
		castsByAction[name] = math.Round(castsByAction[name]) / 10.0
	}
	casts := &proto.CastsTestResult{Casts: castsByAction}
	testSuite.testResults.CastsResults[testName] = casts
}

func (testSuite *IndividualTestSuite) Done(t *testing.T) {
	testSuite.writeToFile()
}

const tolerance = 0.00001

func (testSuite *IndividualTestSuite) writeToFile() {
	str := prototext.Format(testSuite.testResults)
	// For some reason the formatter sometimes outputs 2 spaces instead of one.
	// Replace so we get consistent output.
	str = strings.ReplaceAll(str, "  ", " ")
	data := []byte(str)

	err := os.WriteFile(testSuite.Name+".results.tmp", data, 0644)
	if err != nil {
		panic(err)
	}

	testSuite.writeReport()
}

// writeReport writes the performance profile (sustain/burst DPS and top abilities) to
// "<SuiteName>.report" as JSON, for the "specreport" CLI to aggregate across all specs.
func (testSuite *IndividualTestSuite) writeReport() {
	if testSuite.profile == nil {
		return
	}
	data, err := json.MarshalIndent(testSuite.profile, "", "  ")
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(testSuite.Name+".report", data, 0644); err != nil {
		panic(err)
	}
}

func (testSuite *IndividualTestSuite) readExpectedResults() (*proto.TestSuiteResult, error) {
	data, err := os.ReadFile(testSuite.Name + ".results")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return newTestSuiteResult(), nil
		}
		return nil, err
	}

	results := &proto.TestSuiteResult{}
	if err = prototext.Unmarshal(data, results); err != nil {
		return nil, err
	}
	return results, err
}

func newTestSuiteResult() *proto.TestSuiteResult {
	return &proto.TestSuiteResult{
		CharacterStatsResults: make(map[string]*proto.CharacterStatsTestResult),
		StatWeightsResults:    make(map[string]*proto.StatWeightsTestResult),
		DpsResults:            make(map[string]*proto.DpsTestResult),
		CastsResults:          make(map[string]*proto.CastsTestResult),
	}
}

type TestGenerator interface {
	// The total number of tests that this generator can generate.
	NumTests() int

	// The name and API request for the test with the given index.
	GetTest(testIdx int) (string, *proto.ComputeStatsRequest, *proto.StatWeightsRequest, *proto.RaidSimRequest)
}

func RunTestSuite(t *testing.T, suiteName string, generator TestGenerator) {
	testSuite := NewIndividualTestSuite(suiteName)
	if pp, ok := generator.(interface{ ProfilePhase() int }); ok {
		testSuite.phase = pp.ProfilePhase()
	}
	var currentTestName string

	defer func() {
		if p := recover(); p != nil {
			panic(fmt.Sprintf("Panic during test %s: %v", currentTestName, p))
		}
	}()

	expectedResults, err := testSuite.readExpectedResults()
	if err != nil {
		t.Logf("\n\n----- FAILURE LOADING RESULTS FILE TESTS WILL FAIL-----\n%s\n-----\n\n", err)
		t.Fail()
	}

	numTests := generator.NumTests()
	for i := 0; i < numTests; i++ {
		testName, csr, swr, rsr := generator.GetTest(i)
		if strings.Contains(testName, "Average") && testing.Short() {
			continue
		}
		currentTestName = testName

		t.Run(currentTestName, func(t *testing.T) {
			fullTestName := suiteName + "-" + testName
			if csr != nil {
				testSuite.TestCharacterStats(fullTestName, csr)
				if actualCharacterStats, ok := testSuite.testResults.CharacterStatsResults[fullTestName]; ok {
					actualStats := stats.FromFloatArray(actualCharacterStats.FinalStats)
					if expectedCharacterStats, ok := expectedResults.CharacterStatsResults[fullTestName]; ok {
						expectedStats := stats.FromFloatArray(expectedCharacterStats.FinalStats)
						if !actualStats.EqualsWithTolerance(expectedStats, tolerance) {
							t.Logf("Stats expected %v but was %v", expectedStats, actualStats)
							t.Fail()
						}
					} else {
						t.Logf("Unexpected test %s with stats: %v", fullTestName, actualStats)
						t.Fail()
					}
				} else if !ok {
					t.Logf("Missing Result for test %s", fullTestName)
					t.Fail()
				}
			} else if swr != nil {
				testSuite.TestStatWeights(fullTestName, swr)
				if actualStatWeights, ok := testSuite.testResults.StatWeightsResults[fullTestName]; ok {
					actualWeights := stats.FromFloatArray(actualStatWeights.Weights)
					if expectedStatWeights, ok := expectedResults.StatWeightsResults[fullTestName]; ok {
						expectedWeights := stats.FromFloatArray(expectedStatWeights.Weights)
						if !actualWeights.EqualsWithTolerance(expectedWeights, tolerance) {
							t.Logf("Weights expected %v but was %v", expectedWeights, actualWeights)
							t.Fail()
						}
					} else {
						t.Logf("Unexpected test %s with stat weights: %v", fullTestName, actualWeights)
						t.Fail()
					}
				} else if !ok {
					t.Logf("Missing Result for test %s", fullTestName)
					t.Fail()
				}
			} else if rsr != nil && !strings.Contains(testName, "Casts") {
				testSuite.TestDPS(fullTestName, rsr)
				if actualDpsResult, ok := testSuite.testResults.DpsResults[fullTestName]; ok {
					if expectedDpsResult, ok := expectedResults.DpsResults[fullTestName]; ok {
						// Check whichever of DPS/HPS is larger first, so we get better test diff printouts.
						if actualDpsResult.Dps < actualDpsResult.Hps {
							if actualDpsResult.Hps < expectedDpsResult.Hps-tolerance || actualDpsResult.Hps > expectedDpsResult.Hps+tolerance {
								t.Logf("HPS expected %0.03f but was %0.03f!.", expectedDpsResult.Hps, actualDpsResult.Hps)
								t.Fail()
							}
						}
						if actualDpsResult.Dps < expectedDpsResult.Dps-tolerance || actualDpsResult.Dps > expectedDpsResult.Dps+tolerance {
							t.Logf("DPS expected %0.03f but was %0.03f!.", expectedDpsResult.Dps, actualDpsResult.Dps)
							t.Fail()
						}
						if actualDpsResult.Dps >= actualDpsResult.Hps {
							if actualDpsResult.Hps < expectedDpsResult.Hps-tolerance || actualDpsResult.Hps > expectedDpsResult.Hps+tolerance {
								t.Logf("HPS expected %0.03f but was %0.03f!.", expectedDpsResult.Hps, actualDpsResult.Hps)
								t.Fail()
							}
						}

						if actualDpsResult.Tps < expectedDpsResult.Tps-tolerance || actualDpsResult.Tps > expectedDpsResult.Tps+tolerance {
							t.Logf("TPS expected %0.03f but was %0.03f!.", expectedDpsResult.Tps, actualDpsResult.Tps)
							t.Fail()
						}
						if actualDpsResult.Dtps < expectedDpsResult.Dtps-tolerance || actualDpsResult.Dtps > expectedDpsResult.Dtps+tolerance {
							t.Logf("DTPS expected %0.03f but was %0.03f!.", expectedDpsResult.Dtps, actualDpsResult.Dtps)
							t.Fail()
						}
					} else {
						t.Logf("Unexpected test %s with %0.03f DPS!", fullTestName, actualDpsResult.Dps)
						t.Fail()
					}
				} else if !ok {
					t.Logf("Missing Result for test %s", fullTestName)
					t.Fail()
				}
			} else if rsr != nil && strings.Contains(testName, "Casts") {
				testSuite.TestCasts(fullTestName, rsr)
				if actualCastsResult, ok := testSuite.testResults.CastsResults[fullTestName]; ok {
					if expectedCastsResult, ok := expectedResults.CastsResults[fullTestName]; ok {
						for action, casts := range actualCastsResult.Casts {
							if casts < expectedCastsResult.Casts[action]-tolerance || casts > expectedCastsResult.Casts[action]+tolerance {
								t.Logf("Expected %0.03f casts of %s but was %0.03f!.", expectedCastsResult.Casts[action], action, casts)
								t.Fail()
							}
						}
					} else {
						t.Logf("Unexpected test %s", fullTestName)
						t.Fail()
					}
				} else if !ok {
					t.Logf("Missing Result for test %s", fullTestName)
					t.Fail()
				}
			} else {
				panic("No test request provided")
			}
		})
	}

	testSuite.Done(t)

	if t.Failed() {
		t.Log("One or more tests failed! If the changes are intentional, update the expected results with 'make test && make update-tests'. Otherwise go fix your bugs!")
	}
}

func round(num float64) int {
	return int(num + math.Copysign(0.5, num))
}

func toFixed(num float64, precision int) float64 {
	output := math.Pow(10, float64(precision))
	return float64(round(num*output)) / output
}

func toFixedStats(s []float64, precision int) []float64 {
	for i, val := range s {
		s[i] = toFixed(val, precision)
	}
	return s
}
