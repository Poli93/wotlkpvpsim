package cmd

import _ "embed"

// Two embedded specreport snapshots, so the released binary can show either source (see --source):
//   - presets: built from the UI presets in sim/specreport_presets/ via 'make spec-report-presets'
//     (matches what players run in the sim UI). This is the default.
//   - tests:   built from the Go test-suite profiles via 'make spec-report-tests'
//     (standardized full-buff configs; useful for dev/regression comparison).

//go:embed embedded_presets.json
var embeddedPresetsJSON []byte

//go:embed embedded_tests.json
var embeddedTestsJSON []byte
