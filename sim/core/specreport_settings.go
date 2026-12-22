package core

import (
	"fmt"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	googleProto "google.golang.org/protobuf/proto"
)

// specReportIterations is the iteration count used when profiling a preset for the spec report.
const specReportIterations = 3000

// ProfileFromSettings runs a UI preset (exported as IndividualSimSettings) and produces a SpecProfile
// for the cross-spec report. It mirrors the UI exactly: the player's own gear/buffs/talents/rotation
// plus the preset's raid/party buffs, debuffs, and encounter. Sustain uses the preset's own encounter;
// burst re-runs it on a short (cooldowns-on-pull) encounter.
func ProfileFromSettings(label string, phase int, s *proto.IndividualSimSettings) (*SpecProfile, error) {
	if s.GetPlayer() == nil {
		return nil, fmt.Errorf("preset %q has no player", label)
	}
	if s.GetEncounter() == nil {
		return nil, fmt.Errorf("preset %q has no encounter", label)
	}

	iterations := int32(specReportIterations)

	buildRaid := func() *proto.Raid {
		raid := SinglePlayerRaidProto(
			googleProto.Clone(s.GetPlayer()).(*proto.Player),
			s.GetPartyBuffs(),
			s.GetRaidBuffs(),
			s.GetDebuffs(),
		)
		raid.Tanks = s.GetTanks()
		raid.TargetDummies = s.GetTargetDummies()
		// Target dummies (e.g. the allies a healer heals) are placed into raid party slots.
		// SinglePlayerRaidProto only creates one party (5 slots), so a healer preset that
		// requests more dummies than fit panics NewRaid with "Raid is full". Pad with empty
		// parties so the player + dummies fit, mirroring the UI's multi-party raid.
		ensurePartyCapacity(raid, 1+int(raid.TargetDummies))
		return raid
	}

	runSim := func(encounter *proto.Encounter) (*proto.RaidSimResult, error) {
		result := RunRaidSim(&proto.RaidSimRequest{
			Raid:      buildRaid(),
			Encounter: encounter,
			SimOptions: &proto.SimOptions{
				Iterations: iterations,
				RandomSeed: 1,
			},
		})
		if result.ErrorResult != "" {
			return nil, fmt.Errorf("preset %q sim failed: %s", label, result.ErrorResult)
		}
		return result, nil
	}

	profile := &SpecProfile{Spec: label, Phase: phase}

	// Sustain — the preset's own encounter, so the number matches the UI.
	sustain, err := runSim(s.GetEncounter())
	if err != nil {
		return nil, err
	}
	sPlayer := sustain.RaidMetrics.Parties[0].Players[0]
	profile.SustainDPS = toFixed(sustain.RaidMetrics.Dps.Avg, storagePrecision)
	profile.SustainTPS = toFixed(sPlayer.Threat.Avg, storagePrecision)
	profile.SustainHPS = toFixed(sPlayer.Hps.Avg, storagePrecision)
	apm, downtime := SummarizeUnitActivity(sPlayer, iterations, sustain.GetAvgIterationDuration())
	profile.APM = toFixed(apm, storagePrecision)
	profile.Downtime = toFixed(downtime, storagePrecision)
	profile.Actions = profileActions(SummarizeActions(sPlayer, iterations, sustain.GetAvgIterationDuration()))

	// Burst — same setup on a short cooldowns-on-pull window.
	burstEnc := googleProto.Clone(s.GetEncounter()).(*proto.Encounter)
	burstEnc.Duration = BurstDuration
	burstEnc.DurationVariation = 0
	burst, err := runSim(burstEnc)
	if err != nil {
		return nil, err
	}
	bPlayer := burst.RaidMetrics.Parties[0].Players[0]
	profile.BurstDPS = toFixed(burst.RaidMetrics.Dps.Avg, storagePrecision)
	profile.BurstTPS = toFixed(bPlayer.Threat.Avg, storagePrecision)
	profile.BurstHPS = toFixed(bPlayer.Hps.Avg, storagePrecision)

	return profile, nil
}

// MultiplierFromSettings reports a spec's always-on damage multipliers — the global one and the
// per-school array — read off the character after advancing a real sim to settleTime.
//
// A sim is required, not just a built character: permanent auras apply their bonus in Aura.OnGain,
// and some are only gained by the APL casting a spell. The DK's Blood Presence is the motivating
// case — ChangePresence is reachable only from the presence spells' ApplyEffects, so a character
// that has never acted reports 1.00 instead of 1.15 for it.
//
// Not captured: per-spell DamageMultiplier / DamageMultiplierAdditive. Notably the mage's Fire
// Power is an additive term repeated on each fire spell rather than a school multiplier, so it is
// invisible here. This is a slice of a spec's multiplier stack, not the whole of it.
func MultiplierFromSettings(label string, s *proto.IndividualSimSettings, settleTime time.Duration) (float64, [stats.SchoolLen]float64, error) {
	var schools [stats.SchoolLen]float64

	if s.GetPlayer() == nil {
		return 0, schools, fmt.Errorf("preset %q has no player", label)
	}
	if s.GetEncounter() == nil {
		return 0, schools, fmt.Errorf("preset %q has no encounter", label)
	}

	raid := SinglePlayerRaidProto(
		googleProto.Clone(s.GetPlayer()).(*proto.Player),
		s.GetPartyBuffs(),
		s.GetRaidBuffs(),
		s.GetDebuffs(),
	)
	raid.Tanks = s.GetTanks()
	raid.TargetDummies = s.GetTargetDummies()
	ensurePartyCapacity(raid, 1+int(raid.TargetDummies))

	sim := NewSim(&proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  s.GetEncounter(),
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 1},
	})
	if len(sim.Raid.Parties) == 0 || len(sim.Raid.Parties[0].Players) == 0 {
		return 0, schools, fmt.Errorf("preset %q produced no player", label)
	}

	sim.Reset()
	sim.PrePull()
	for sim.CurrentTime < settleTime {
		if finished := sim.Step(); finished {
			break
		}
	}

	ps := &sim.Raid.Parties[0].Players[0].GetCharacter().PseudoStats
	return ps.DamageDealtMultiplier, ps.SchoolDamageDealtMultiplier, nil
}

// ensurePartyCapacity pads raid.Parties with empty parties so it can hold neededSlots units
// (5 slots per party, capped at 5 parties / 25 slots, matching NewRaid's dummy limit). The
// player's own party (party 0) and its buffs are left untouched; the extra parties only
// provide slots for target dummies. NumActiveParties is synced so NewRaid sees them all.
func ensurePartyCapacity(raid *proto.Raid, neededSlots int) {
	wantParties := (neededSlots + 4) / 5 // ceil(neededSlots / 5)
	if wantParties > 5 {
		wantParties = 5
	}
	for len(raid.Parties) < wantParties {
		raid.Parties = append(raid.Parties, &proto.Party{})
	}
	raid.NumActiveParties = int32(len(raid.Parties))
}
