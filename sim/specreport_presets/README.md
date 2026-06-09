# specreport presets

These JSON files are the source of the cross-spec `specreport` chart. Each is an
**IndividualSimSettings** export from the sim UI — i.e. a community preset (BiS gear, default rotation,
recommended buffs/consumes, encounter). Running them through the Go sim makes the chart reproduce the
UI's numbers exactly, instead of the (drifted) test-suite configs.

## Adding / updating a preset

1. In the sim UI, load the spec's preset (gear, rotation, buffs, encounter — whatever you want the chart
   to reflect).
2. Export the settings to JSON (the same "export"/share data you'd paste into a link).
3. Save it here as **`<Label>_p<phase>.json`**, e.g. `FireMage_p4.json`, `FuryWarrior_p4.json`,
   `RestoShaman_p4.json`.
   - The filename before `_p<N>` becomes the chart's row label.
   - The trailing `_p<N>` sets the phase used by `specreport --phase N`.
4. Regenerate the embedded chart:

   ```
   make spec-report-presets
   ```

   This runs every JSON here (sustain on the preset's own encounter + a short cooldowns-on-pull burst)
   and writes the profiles into `cmd/wowsimcli/cmd/embedded_presets.json`, which the `specreport`
   command and the released binary read by default (`--source presets`).

> **Note:** `make spec-report-presets` writes the chart from **only** the presets in this folder
> (a full replacement). Export every spec you want on the chart before running it, or those specs
> won't appear.

The other source — the standardized Go test-suite profiles — lives in `embedded_tests.json` (built by
`make spec-report-tests`). View it with `wowsimcli specreport --source tests`.

## Notes

- Sustain DPS/TPS/HPS uses **the preset's own encounter** (duration, execute %, target), so the number
  matches what you see in the UI for that preset.
- Burst re-runs the same setup on a short (~20s) encounter with cooldowns on pull.
- Iterations are fixed (3000) for stable averages regardless of the preset's saved iteration count.
- View with `wowsimcli specreport` (`--phase`, `--state sustain|burst`, `--format csv|tsv`, `--top`).
