package cmd

import _ "embed"

// embeddedReportsJSON is a snapshot of every spec's performance profile, merged into a single JSON
// array at build time via `make embed-reports`. It lets the standalone wowsimcli binary print the
// full cross-spec report without a checkout present. Regenerate it whenever cutting a release.
//
//go:embed embedded_reports.json
var embeddedReportsJSON []byte
