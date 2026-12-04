package core

import (
	"fmt"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// ActionSummary holds the per-iteration, duration-normalized metrics for one ability,
// combined across all of its targets. The formulas mirror the detailed-results UI
// (see ui/core/proto_utils/sim_result.ts TargetedActionMetrics).
type ActionSummary struct {
	Label    string
	DPS      float64
	TPS      float64
	TPH      float64 // threat per hit/tick (total threat / landed hits) — single-instance threat
	TPHFull  float64 // threat per full application (total threat / casts) — only set for periodic abilities
	Periodic bool    // true for DoTs/channels (>1.5 landed hits per cast); TPH is a tick, TPHFull a full application
	DPET     float64 // damage per execute time (damage per cast / cast time)
	HPS      float64 // healing + shielding per second
	HPCT     float64 // healing per cast time (healing per cast / cast time)
	Casts    float64
}

// Metric returns the named metric (dps|tps|tph|dpet|hps|hpct|casts) from a summary, defaulting to DPS.
func (a ActionSummary) Metric(name string) float64 {
	switch name {
	case "tps":
		return a.TPS
	case "tph":
		return a.TPH
	case "dpet":
		return a.DPET
	case "hps":
		return a.HPS
	case "hpct":
		return a.HPCT
	case "casts":
		return a.Casts
	default:
		return a.DPS
	}
}

// SummarizeActions combines and normalizes every action on the given unit. Actions with no
// casts, damage, or threat are filtered out. The result is unsorted; callers sort by whichever
// metric they care about (see ActionSummary.Metric).
func SummarizeActions(unit *proto.UnitMetrics, iterations int32, duration float64) []ActionSummary {
	if iterations <= 0 {
		iterations = 1
	}
	if duration <= 0 {
		duration = 1
	}

	rows := make([]ActionSummary, 0, len(unit.GetActions()))
	for _, action := range unit.GetActions() {
		row := summarizeAction(action, iterations, duration)
		if row.Casts == 0 && row.DPS == 0 && row.TPS == 0 && row.HPS == 0 {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

// SummarizeUnitActivity computes rotation-level activity for a unit:
//   - apm: agent-initiated actions per minute — the buttons the rotation actually presses.
//     Sourced from the unit's agent_casts counter, which the sim increments only for
//     APL-castable spells (SpellFlagAPL). This correctly includes off-GCD player abilities
//     like Heroic Strike, Cleave, and Maul, while excluding procs (Elemental Overload,
//     Deep Wounds, poisons), auto-attacks, and resource events.
//   - downtimePercent: % of the fight the GCD sat idle (not casting/on-GCD/channeling).
//     Derived from cast_time_ms, the spell "effective time" (max of GCD and cast time);
//     off-GCD effects record zero, so they don't affect it. Note: channeled fillers only
//     record their GCD, not the full channel, so channel-heavy casters read high here.
func SummarizeUnitActivity(unit *proto.UnitMetrics, iterations int32, duration float64) (apm, downtimePercent float64) {
	if iterations <= 0 {
		iterations = 1
	}
	if duration <= 0 {
		duration = 1
	}

	var totalCastMs float64
	for _, action := range unit.GetActions() {
		for _, t := range action.GetTargets() {
			totalCastMs += t.GetCastTimeMs()
		}
	}

	iter := float64(iterations)
	apm = (float64(unit.GetAgentCasts()) / iter) / duration * 60.0

	activeSeconds := (totalCastMs / iter) / 1000.0
	downtimePercent = (1 - activeSeconds/duration) * 100
	if downtimePercent < 0 {
		downtimePercent = 0
	}
	return apm, downtimePercent
}

func summarizeAction(action *proto.ActionMetrics, iterations int32, duration float64) ActionSummary {
	var damage, threat, healing, castTimeMs float64
	var casts, hitAttempts, landedHits int32
	for _, t := range action.GetTargets() {
		damage += t.GetDamage()
		threat += t.GetThreat()
		healing += t.GetHealing() + t.GetShielding()
		castTimeMs += t.GetCastTimeMs()
		casts += t.GetCasts()
		hitAttempts += t.GetMisses() + t.GetDodges() + t.GetParries() +
			t.GetBlocks() + t.GetGlances() + t.GetCrits() + t.GetHits()
		// Landed = events that actually dealt damage/threat. Each DoT tick counts as a hit,
		// so dividing threat by this gives per-instance threat rather than a whole-DoT total.
		landedHits += t.GetBlocks() + t.GetGlances() + t.GetCrits() + t.GetHits()
	}

	iter := float64(iterations)
	effectiveCasts := float64(casts)
	if effectiveCasts == 0 {
		effectiveCasts = float64(hitAttempts)
	}
	castsPerIter := effectiveCasts / iter

	row := ActionSummary{
		Label: ActionLabel(action.GetId()),
		DPS:   damage / iter / duration,
		TPS:   threat / iter / duration,
		HPS:   healing / iter / duration,
		Casts: castsPerIter,
	}

	if landedHits > 0 {
		// Threat per hit = total threat / landed hits (a single-instance figure, not a rate),
		// so high-threat-per-hit abilities like Icy Touch rank above spammy low-threat ones.
		// Using landed hits (incl. each DoT tick) keeps long DoTs from inflating to a full-fight total.
		row.TPH = threat / float64(landedHits)
	}
	// Periodic abilities (DoTs/channels) land many hits per cast. For these we also expose the
	// per-application total (threat / casts) so a single Corruption/Mind Flay cast can be compared
	// to a direct hit. Detection by landed-hits-per-cast is reliable in the single-target sim.
	// Caveat: DoTs kept up by refresh mechanics (e.g. Affliction Corruption) recast rarely, so their
	// per-application figure can read high — it spans more than one nominal duration.
	if casts > 0 && float64(landedHits)/float64(casts) > 1.5 {
		row.Periodic = true
		row.TPHFull = threat / float64(casts)
	}

	if castsPerIter > 0 {
		// Per-execute throughput = avg amount per cast / avg cast time (falling back to a 1.5s GCD).
		avgCastTimeSec := 1.5
		if avgCastTimeMs := castTimeMs / iter / castsPerIter; avgCastTimeMs > 0 {
			avgCastTimeSec = avgCastTimeMs / 1000
		}
		row.DPET = (damage / iter / castsPerIter) / avgCastTimeSec
		row.HPCT = (healing / iter / castsPerIter) / avgCastTimeSec
	}
	return row
}

// spellNames maps spell ID -> display name. It is populated from the UI database's spell icons
// in the 'with_db' build (see database_load.go); without that tag it stays empty and labels fall
// back to the raw "Spell <id>" form.
var spellNames = map[int32]string{}

// ActionLabel renders a human-readable label for an ActionID, e.g. "Living Bomb (42833) [tag 1]".
// Spell and item IDs are resolved to their names when the database is available.
func ActionLabel(id *proto.ActionID) string {
	if id == nil {
		return "(unknown)"
	}
	var base string
	switch {
	case id.GetSpellId() != 0:
		if name := spellNames[id.GetSpellId()]; name != "" {
			base = fmt.Sprintf("%s (%d)", name, id.GetSpellId())
		} else {
			base = fmt.Sprintf("Spell %d", id.GetSpellId())
		}
	case id.GetItemId() != 0:
		if item, ok := ItemsByID()[id.GetItemId()]; ok && item.Name != "" {
			base = fmt.Sprintf("%s (%d)", item.Name, id.GetItemId())
		} else {
			base = fmt.Sprintf("Item %d", id.GetItemId())
		}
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
