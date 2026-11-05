package core

import (
	"time"

	"github.com/wowsims/wotlk/sim/core/stats"
)

// Warmane only re-checks an area aura's targets when the aura owner's rescan timer
// fires (TrinityCore's Aura::UpdateTargetMap, but every ~3 s instead of 500 ms).
// Measured with a packet capture: a 3000 ms timer that restarts without carrying the
// server-update overshoot, ~12 ms on average. A var so tools can compare: 0 turns
// the model off (the old always-on Rampage for everyone).
var WarmaneAreaAuraRescanPeriod = 3012 * time.Millisecond

// lotpRampageRace models the +5% melee crit of every raid member while a
// LotP-providing druid and Rampage are both in the raid. Measured on Warmane
// (three-client packet capture):
//
//   - Each buff rescans the whole raid on its owner's ~3 s clock. Rampage's clock is
//     the warrior's and runs all fight; LotP's restarts every time the druid enters
//     cat/bear, because that creates a new LotP that scans at once.
//   - On anyone but the owners, the last rescan wins: LotP takes players from
//     Rampage and Rampage takes them back, so a player's buff flips while the druid
//     stays in form.
//   - The owners never flip: an in-form druid keeps his own LotP and the warrior
//     keeps his own Rampage.
//   - Leaving form removes LotP from everyone at once. Whoever held it has no crit
//     buff until the next rescan of a buff that's still up, usually Rampage, 0-3 s
//     later. Whoever held Rampage loses nothing.
//
// Without a Rampage warrior in the raid (Rampage ticked as a raid buff, or the
// individual sim) one virtual warrior clock is used.
type lotpRampageRace struct {
	druids        []*raceDruid
	members       []*raceMember
	memberByUnit  map[*Unit]*raceMember
	rampageOwners []*Unit
	rampageTicks  []*PendingAction // one clock per Rampage warrior
}

type raceDruid struct {
	index  int
	unit   *Unit
	inForm int32          // cat/bear form count; a cat->bear shift passes through 0 at one timestamp
	tick   *PendingAction // this druid's LotP rescan clock, restarted at each shift-in
	member *raceMember    // the druid's own crit, nil if it isn't a raid member here
}

const (
	holderNone    = -1
	holderRampage = -2
	// holder >= 0: Leader of the Pack from druids[holder]
)

type raceMember struct {
	unit        *Unit
	lotpAura    *Aura
	rampageAura *Aura
	holder      int
	ownDruid    *raceDruid // set when this member is a LotP druid
	ownsRampage bool
}

func (raid *Raid) getOrCreateLotpRampageRace() *lotpRampageRace {
	if raid.lotpRampageRace == nil {
		race := &lotpRampageRace{memberByUnit: map[*Unit]*raceMember{}}
		for i, unit := range raid.lotpProviderUnits {
			race.druids = append(race.druids, &raceDruid{index: i, unit: unit})
		}
		race.rampageOwners = raid.rampageProviderUnits
		raid.lotpRampageRace = race
	}
	return raid.lotpRampageRace
}

func registerLotpRampageRaceMember(character *Character) {
	race := character.Env.Raid.getOrCreateLotpRampageRace()
	unit := &character.Unit

	m := &raceMember{unit: unit, holder: holderNone}
	for _, d := range race.druids {
		if d.unit == unit {
			m.ownDruid = d
			d.member = m
		}
	}
	for _, owner := range race.rampageOwners {
		if owner == unit {
			m.ownsRampage = true
		}
	}

	critAura := func(label string, spellID int32, buildPhase CharacterBuildPhase) *Aura {
		return character.GetOrRegisterAura(Aura{
			Label:      label,
			ActionID:   ActionID{SpellID: spellID},
			Duration:   NeverExpires,
			BuildPhase: buildPhase,
			OnGain: func(_ *Aura, sim *Simulation) {
				character.AddStatDynamic(sim, stats.MeleeCrit, 5*CritRatingPerCritChance)
			},
			OnExpire: func(_ *Aura, sim *Simulation) {
				character.AddStatDynamic(sim, stats.MeleeCrit, -5*CritRatingPerCritChance)
			},
		})
	}
	// Exactly one of the two counts in the character-stats snapshot.
	m.lotpAura = critAura(LeaderOfThePackAuraLabel, 24932, Ternary(m.ownsRampage, CharacterBuildPhaseNone, CharacterBuildPhaseBuffs))
	m.rampageAura = critAura("Rampage", 29801, Ternary(m.ownsRampage, CharacterBuildPhaseBuffs, CharacterBuildPhaseNone))

	race.members = append(race.members, m)
	race.memberByUnit[unit] = m
}

// An owner keeps its own buff: an in-form druid its LotP, the warrior his Rampage.
func (m *raceMember) locked() bool {
	return m.ownsRampage || (m.ownDruid != nil && m.ownDruid.inForm > 0)
}

func (m *raceMember) setHolder(sim *Simulation, holder int) {
	m.holder = holder
	m.apply(sim)
}

// Syncs the two auras with the holder. Unsummoned pets get theirs back on Pet.Enable.
func (m *raceMember) apply(sim *Simulation) {
	wantLotp, wantRampage := m.holder >= 0, m.holder == holderRampage
	if !m.unit.IsEnabled() {
		wantLotp, wantRampage = false, false
	}
	if !wantLotp {
		m.lotpAura.Deactivate(sim)
	}
	if !wantRampage {
		m.rampageAura.Deactivate(sim)
	}
	if wantLotp && !m.lotpAura.IsActive() {
		m.lotpAura.Activate(sim)
	}
	if wantRampage && !m.rampageAura.IsActive() {
		m.rampageAura.Activate(sim)
	}
}

func (race *lotpRampageRace) reset(sim *Simulation) {
	period := WarmaneAreaAuraRescanPeriod
	numClocks := max(len(race.rampageOwners), 1)
	race.rampageTicks = make([]*PendingAction, numClocks)

	// Fight start is somewhere in the middle of both clocks: every druid starts in
	// cat/bear long enough ago that its LotP clock is at a random phase too. Each
	// member holds whichever buff rescanned most recently before the pull.
	lastRampage, lastLotp, lastLotpDruid := -period, -period, holderNone
	for i := range race.rampageTicks {
		next := DurationFromSeconds(sim.RandomFloat("Rampage Rescan") * period.Seconds())
		lastRampage = max(lastRampage, next-period)
		race.scheduleRampage(sim, i, next)
	}
	// A LotP clock only matters to players who aren't owners (or with two druids); skip
	// the roll otherwise so the individual sim keeps its random stream.
	needLotpPhase := len(race.druids) > 1
	for _, m := range race.members {
		if m.ownDruid == nil && !m.ownsRampage {
			needLotpPhase = true
		}
	}
	for _, d := range race.druids {
		d.inForm = 1
		next := period
		if needLotpPhase {
			next = DurationFromSeconds(sim.RandomFloat("Leader of the Pack Rescan") * period.Seconds())
		}
		if next-period > lastLotp {
			lastLotp, lastLotpDruid = next-period, d.index
		}
		race.scheduleLotp(sim, d, next)
	}
	start := Ternary(lastLotpDruid != holderNone && lastLotp > lastRampage, lastLotpDruid, holderRampage)

	for _, m := range race.members {
		switch {
		case m.ownsRampage:
			m.holder = holderRampage
		case m.ownDruid != nil:
			m.holder = m.ownDruid.index
		default:
			m.holder = start
		}
		m.apply(sim)
	}
}

func (race *lotpRampageRace) scheduleRampage(sim *Simulation, i int, at time.Duration) {
	race.rampageTicks[i] = StartDelayedAction(sim, DelayedActionOptions{
		DoAt: at,
		OnAction: func(sim *Simulation) {
			race.rescan(sim, holderRampage)
			race.scheduleRampage(sim, i, at+WarmaneAreaAuraRescanPeriod)
		},
	})
}

func (race *lotpRampageRace) scheduleLotp(sim *Simulation, d *raceDruid, at time.Duration) {
	d.tick = StartDelayedAction(sim, DelayedActionOptions{
		DoAt: at,
		OnAction: func(sim *Simulation) {
			d.tick = nil
			race.rescan(sim, d.index)
			race.scheduleLotp(sim, d, at+WarmaneAreaAuraRescanPeriod)
		},
	})
}

// A rescan of one buff takes every member it can: the last rescan wins.
func (race *lotpRampageRace) rescan(sim *Simulation, holder int) {
	for _, m := range race.members {
		if !m.locked() && m.holder != holder {
			m.setHolder(sim, holder)
		}
	}
}

func (race *lotpRampageRace) formChange(sim *Simulation, unit *Unit, delta int32) {
	for _, d := range race.druids {
		if d.unit != unit {
			continue
		}
		wasInForm := d.inForm > 0
		d.inForm = max(d.inForm+delta, 0)

		if !wasInForm && d.inForm > 0 {
			// A new LotP: it lands on the druid and scans the raid at once, and its
			// rescan clock starts over.
			if d.member != nil {
				d.member.setHolder(sim, d.index)
			}
			race.rescan(sim, d.index)
			race.scheduleLotp(sim, d, sim.CurrentTime+WarmaneAreaAuraRescanPeriod)
		} else if wasInForm && d.inForm == 0 {
			// LotP is removed from everyone at once; nothing replaces it until the
			// next rescan of another buff.
			if d.tick != nil {
				d.tick.Cancel(sim)
				d.tick = nil
			}
			for _, m := range race.members {
				if m.holder == d.index {
					m.setHolder(sim, holderNone)
				}
			}
		}
	}
}

// onPetEnabled re-applies a summoned pet's crit buff. Dismissing a pet expires its
// auras; the pet is treated as having stayed in the raid, keeping its holder.
func (race *lotpRampageRace) onPetEnabled(sim *Simulation, unit *Unit) bool {
	m := race.memberByUnit[unit]
	if m == nil {
		return false
	}
	m.apply(sim)
	return true
}
