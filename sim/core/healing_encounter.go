package core

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
	googleProto "google.golang.org/protobuf/proto"
)

// A healer sim's raid: a 10 or 25-man raid of tank and DPS dummies plus the healers (the player and any
// co-healers), taking damage from a list of DamageEvents (proto.HealingEncounter). Heals count only up to a
// unit's missing health and shields absorb the damage, so the healer's HPS is what really landed.

type HealerRole int32

const (
	HealerRoleTank HealerRole = iota
	HealerRoleMelee
	HealerRoleRanged
	HealerRoleHealer
	HealerRolePet // healing_encounter_pets.go
)

func (role HealerRole) String() string {
	switch role {
	case HealerRoleTank:
		return "Tank"
	case HealerRoleMelee:
		return "Melee"
	case HealerRoleRanged:
		return "Ranged"
	case HealerRolePet:
		return "Pet"
	default:
		return "Healer"
	}
}

const (
	// Phase 1 max health of the dummies, and what each later phase adds (DummyHealthForPhase).
	DefaultDummyTankHealth  = 40000
	DefaultDummyDPSHealth   = 20000
	dummyTankHealthPerPhase = 5000
	dummyDPSHealthPerPhase  = 2500

	healingEncounterRandLabel = "Healing Encounter"

	// Below this share of max health a unit counts as in danger (HealingEncounterMetrics.seconds_below_35).
	healerDangerHealthPercent = 0.35
)

// DummyHealthForPhase is the max health of a tank and of a DPS dummy at a content phase (1 to 5).
func DummyHealthForPhase(phase int32) (tank int32, dps int32) {
	phase = max(phase, 1)
	return DefaultDummyTankHealth + dummyTankHealthPerPhase*(phase-1), DefaultDummyDPSHealth + dummyDPSHealthPerPhase*(phase-1)
}

// Party slot layouts. Healer slots hold the player and the co-healers (real players the request puts there);
// a healer slot nobody holds stays empty and scales the damage down (HealingEncounter.damageScale).
var healerRaidLayout25 = [5][5]HealerRole{
	{HealerRoleHealer, HealerRoleTank, HealerRoleTank, HealerRoleMelee, HealerRoleMelee},
	{HealerRoleHealer, HealerRoleMelee, HealerRoleMelee, HealerRoleMelee, HealerRoleMelee},
	{HealerRoleHealer, HealerRoleRanged, HealerRoleRanged, HealerRoleRanged, HealerRoleRanged},
	{HealerRoleHealer, HealerRoleRanged, HealerRoleRanged, HealerRoleRanged, HealerRoleRanged},
	{HealerRoleHealer, HealerRoleRanged, HealerRoleRanged, HealerRoleRanged, HealerRoleRanged},
}

// 10-man: 2 tanks, a tank healer and a raid healer, 2 melee and 4 ranged.
var healerRaidLayout10 = [2][5]HealerRole{
	{HealerRoleHealer, HealerRoleTank, HealerRoleTank, HealerRoleMelee, HealerRoleMelee},
	{HealerRoleHealer, HealerRoleRanged, HealerRoleRanged, HealerRoleRanged, HealerRoleRanged},
}

func healerRaidLayout(size proto.HealingEncounter_RaidSize) [][5]HealerRole {
	if size == proto.HealingEncounter_RaidSize10 {
		return healerRaidLayout10[:]
	}
	return healerRaidLayout25[:]
}

type healingEncounterUnit struct {
	unit  *Unit
	role  HealerRole
	pos   healerPosition // healing_encounter_positions.go
	party int32          // raid group; a pet's is its owner's

	// this iteration
	damageTaken  float64
	healingTaken float64
	deaths       int32
	dead         bool          // took a lethal hit and hasn't been healed back above the danger threshold
	belowSince   time.Duration // -1 while above the danger threshold
	secondsBelow float64

	// totals over all iterations
	damageTakenSum  float64
	healingTakenSum float64
	deathsSum       int64
	secondsBelowSum float64
}

type HealingEncounter struct {
	config *proto.HealingEncounter
	raid   *Raid

	units    []*healingEncounterUnit // raid order
	mainTank *Unit
	offTank  *Unit

	tanks, melee, ranged, healers, nonTanks, all []*Unit

	// The raid's pets (healing_encounter_pets.go), after the players in enc.units; allWithPets is all and pets.
	pets, meleePets, rangedPets, allWithPets []*Unit
	petConfigs                               map[*Unit]healerRaidPetConfig
	petOwners                                map[*Unit]*TargetDummy
	dpsHealth                                float64

	// Positions (healing_encounter_positions.go): the distance between two units by enc.units index, and the
	// units within HealerClusterRadius of each (itself included, raid order).
	yards          [][]float64
	clusterUnits   [][]int
	clusterMissing []float64 // MostHurtCluster's scratch

	// Damage is scaled by present healers / healer slots, so a healer without co-healers heals their share
	// (unless the encounter asks for full damage), then by the encounter's damage multiplier.
	damageScale float64

	spells  map[proto.SpellSchool]*Spell
	runners []*damageEventRunner
	rand    Rand
	picks   []*Unit

	// this iteration
	damageDealt float64
	absorbed    float64
	deaths      int32

	// over all iterations
	damageTakenMetrics DistributionMetrics
	deathsMetrics      DistributionMetrics
	absorbedSum        float64
	unhealedSum        float64
	secondsBelowSum    float64
	durationSum        float64
	iterations         int32
}

// HealingEncounter is the raid's healing encounter, nil outside healer sims.
func (raid *Raid) HealingEncounter() *HealingEncounter {
	return raid.healingEncounter
}

// placeCoHealers seats the request's co-healers in the encounter's healer slots that no player holds, in
// raid order, before the parties are built. A co-healer's party without buffs of its own gets the first
// party's: in an individual sim those stand in for the party around every healer. The request is changed in
// place, and Raid.co_healers is emptied so reading it again doesn't seat them twice.
func placeCoHealers(raidConfig *proto.Raid) {
	healers := raidConfig.CoHealers
	raidConfig.CoHealers = nil
	if len(healers) == 0 || raidConfig.HealingEncounter == nil {
		return
	}

	layout := healerRaidLayout(raidConfig.HealingEncounter.RaidSize)
	for len(raidConfig.Parties) < len(layout) {
		raidConfig.Parties = append(raidConfig.Parties, &proto.Party{})
	}
	for i, partyConfig := range raidConfig.Parties {
		if partyConfig == nil {
			raidConfig.Parties[i] = &proto.Party{}
		}
	}
	firstBuffs := raidConfig.Parties[0].Buffs

	for partyIndex, roles := range layout {
		party := raidConfig.Parties[partyIndex]
		for index, role := range roles {
			if role != HealerRoleHealer || len(healers) == 0 {
				continue
			}
			if index < len(party.Players) && party.Players[index] != nil && party.Players[index].Class != proto.Class_ClassUnknown {
				continue
			}
			for len(party.Players) <= index {
				party.Players = append(party.Players, &proto.Player{})
			}
			party.Players[index] = healers[0]
			healers = healers[1:]

			if partyIndex > 0 && firstBuffs != nil && (party.Buffs == nil || googleProto.Equal(party.Buffs, &proto.PartyBuffs{})) {
				party.Buffs = googleProto.Clone(firstBuffs).(*proto.PartyBuffs)
			}
		}
	}
}

// newHealingEncounter fills the raid's parties up to its size with tank and DPS dummies. The request is
// changed in place to hold the parties the raid needs (Environment.finalize reads them by index).
func newHealingEncounter(raid *Raid, raidConfig *proto.Raid) *HealingEncounter {
	config := raidConfig.HealingEncounter
	layout := healerRaidLayout(config.RaidSize)
	for len(raidConfig.Parties) < len(layout) {
		raidConfig.Parties = append(raidConfig.Parties, &proto.Party{})
	}
	for i, partyConfig := range raidConfig.Parties {
		if partyConfig == nil {
			raidConfig.Parties[i] = &proto.Party{}
		}
	}
	raidConfig.NumActiveParties = int32(len(layout))

	tankHealth, dpsHealth := DummyHealthForPhase(1)
	if config.TankHealth > 0 {
		tankHealth = config.TankHealth
	}
	if config.DpsHealth > 0 {
		dpsHealth = config.DpsHealth
	}

	enc := &HealingEncounter{
		config:             config,
		raid:               raid,
		spells:             make(map[proto.SpellSchool]*Spell),
		rand:               NewSplitMix(0),
		damageTakenMetrics: NewDistributionMetrics(),
		deathsMetrics:      NewDistributionMetrics(),
		dpsHealth:          float64(dpsHealth),
	}

	type slot struct {
		party *Party
		index int
	}
	var free []slot
	healerSlots, presentHealers := 0, 0
	isTaken := func(party *Party, index int) bool {
		return slices.ContainsFunc(party.Players, func(agent Agent) bool { return agent.GetCharacter().PartyIndex == index })
	}
	for partyIndex, roles := range layout {
		party := raid.Parties[partyIndex]
		for index, role := range roles {
			if role == HealerRoleHealer {
				healerSlots++
			}
			if !isTaken(party, index) {
				free = append(free, slot{party, index})
			}
		}
		// Before the dummies go in, every unit in a party is a healer (the player or a co-healer).
		presentHealers += len(party.Players)
	}

	counts := map[HealerRole]int{}
	dummies := map[string]*TargetDummy{}
	addDummy := func(s slot, role HealerRole) {
		counts[role]++
		name := healerDummyName(role, counts[role])
		health := dpsHealth
		if role == HealerRoleTank {
			health = tankHealth
		}
		dummy := NewTargetDummy(len(raid.encounterDummies), s.party, s.index)
		dummies[name] = dummy
		dummy.Name = name
		dummy.Label = fmt.Sprintf("%s (#%d)", name, dummy.Index+1)
		dummy.baseStats[stats.Health] = float64(health)
		dummy.healerRole = role
		s.party.Players = append(s.party.Players, dummy)
		raid.encounterDummies = append(raid.encounterDummies, dummy)
	}

	// Tanks first, so they keep their slots (or the first free ones) whatever the players took.
	taken := map[slot]bool{}
	for _, wantTank := range []int{1, 2} {
		s := slot{raid.Parties[0], wantTank}
		if isTaken(s.party, s.index) {
			for _, f := range free {
				if !taken[f] && layout[f.party.Index][f.index] != HealerRoleHealer {
					s = f
					break
				}
			}
		}
		if !isTaken(s.party, s.index) && !taken[s] {
			taken[s] = true
			addDummy(s, HealerRoleTank)
		}
	}
	for _, f := range free {
		role := layout[f.party.Index][f.index]
		if taken[f] || role == HealerRoleHealer || role == HealerRoleTank {
			continue
		}
		addDummy(f, role)
	}

	for _, party := range raid.Parties {
		slices.SortFunc(party.Players, func(a, b Agent) int {
			return a.GetCharacter().PartyIndex - b.GetCharacter().PartyIndex
		})
	}

	if !config.NoPets {
		if config.RaidSize == proto.HealingEncounter_RaidSize10 {
			addHealerRaidPets(healerRaidPets10, dummies)
		} else {
			addHealerRaidPets(healerRaidPets25, dummies)
		}
	}

	enc.damageScale = 1
	if healerSlots > 0 && presentHealers < healerSlots && !enc.config.FullDamage {
		enc.damageScale = float64(max(presentHealers, 1)) / float64(healerSlots)
	}
	if enc.config.DamageMultiplier > 0 {
		enc.damageScale *= enc.config.DamageMultiplier
	}
	return enc
}

// healerDummyName is the name of the number-th dummy of a role: Main Tank and Off Tank, Melee 1, Ranged 1, ...
func healerDummyName(role HealerRole, number int) string {
	switch role {
	case HealerRoleTank:
		return []string{"Main Tank", "Off Tank"}[min(number-1, 1)]
	case HealerRoleMelee:
		return fmt.Sprintf("Melee %d", number)
	}
	return fmt.Sprintf("Ranged %d", number)
}

// construct runs once the raid's units have their indexes: it lists the units by role, gives everyone a
// health bar and registers the damage spells on the first target.
func (enc *HealingEncounter) construct(env *Environment) {
	for _, party := range env.Raid.Parties {
		for _, agent := range party.Players {
			char := agent.GetCharacter()
			role := HealerRoleHealer
			unit := &char.Unit
			if dummy, ok := agent.(*TargetDummy); ok {
				role = dummy.healerRole
				// Dummies skip the character effects, which would add their base stats.
				unit.AddStats(stats.Stats{stats.Health: dummy.baseStats[stats.Health]})
			}
			if !unit.HasHealthBar() {
				unit.EnableHealthBar()
			}
			unit.healthBar.encounterSlot = len(enc.units) + 1
			enc.units = append(enc.units, &healingEncounterUnit{unit: unit, role: role, party: int32(party.Index), belowSince: -1})

			enc.all = append(enc.all, unit)
			switch role {
			case HealerRoleTank:
				enc.tanks = append(enc.tanks, unit)
			case HealerRoleMelee:
				enc.melee = append(enc.melee, unit)
			case HealerRoleRanged:
				enc.ranged = append(enc.ranged, unit)
			case HealerRoleHealer:
				enc.ranged = append(enc.ranged, unit)
				enc.healers = append(enc.healers, unit)
			}
			if role != HealerRoleTank {
				enc.nonTanks = append(enc.nonTanks, unit)
			}
		}
	}
	if len(enc.tanks) > 0 {
		enc.mainTank = enc.tanks[0]
		enc.offTank = enc.tanks[len(enc.tanks)-1]
	}

	// The pets come after every player, so a player's index in enc.units is its index in enc.all.
	enc.petConfigs = map[*Unit]healerRaidPetConfig{}
	enc.petOwners = map[*Unit]*TargetDummy{}
	for _, party := range env.Raid.Parties {
		for _, petAgent := range party.Pets {
			pet, ok := petAgent.(*healerRaidPet)
			if !ok {
				continue
			}
			unit := &pet.Unit
			// A pet starts at 20-10x20 = -180 health (Character.addUniversalStatDependencies; it has no stamina).
			unit.AddStats(stats.Stats{stats.Health: math.Round(pet.config.health*enc.dpsHealth) - unit.GetStat(stats.Health)})
			if !unit.HasHealthBar() {
				unit.EnableHealthBar()
			}
			unit.healthBar.encounterSlot = len(enc.units) + 1
			enc.units = append(enc.units, &healingEncounterUnit{unit: unit, role: HealerRolePet, party: int32(party.Index), belowSince: -1})
			enc.pets = append(enc.pets, unit)
			if pet.config.melee {
				enc.meleePets = append(enc.meleePets, unit)
			} else {
				enc.rangedPets = append(enc.rangedPets, unit)
			}
			enc.petConfigs[unit] = pet.config
			enc.petOwners[unit] = pet.owner
		}
	}
	enc.allWithPets = append(slices.Clone(enc.all), enc.pets...)
	enc.placeUnits()

	if len(env.Encounter.TargetUnits) == 0 {
		return
	}
	boss := env.Encounter.TargetUnits[0]
	for _, event := range enc.config.Events {
		if event.Disabled || event.Amount <= 0 {
			continue
		}
		school := event.School
		if _, ok := enc.spells[school]; !ok {
			enc.spells[school] = boss.RegisterSpell(SpellConfig{
				ActionID:    ActionID{OtherID: proto.OtherAction_OtherActionIncomingDamage, Tag: int32(school)},
				SpellSchool: SpellSchoolFromProto(school),
				ProcMask:    ProcMaskSpellDamage,
				Flags: SpellFlagNoMetrics | SpellFlagNoOnCastComplete | SpellFlagIgnoreResists |
					SpellFlagIgnoreAttackerModifiers | SpellFlagNoHostileBatch,

				DamageMultiplier: 1,
				CritMultiplier:   1,
				ThreatMultiplier: 0,
			})
		}
		enc.runners = append(enc.runners, &damageEventRunner{enc: enc, config: event, spell: enc.spells[school]})
	}
}

func (enc *HealingEncounter) reseed(rseed int64) {
	enc.rand.Seed(makeTestRandSeed(rseed, healingEncounterRandLabel))
}

func (enc *HealingEncounter) reset(sim *Simulation) {
	enc.damageDealt, enc.absorbed, enc.deaths = 0, 0, 0
	for _, u := range enc.units {
		u.damageTaken, u.healingTaken, u.deaths, u.secondsBelow = 0, 0, 0, 0
		u.dead = false
		u.belowSince = -1
	}
	for _, runner := range enc.runners {
		runner.reset(sim)
	}
}

// settleShields counts what every shield still holds as overheal. It runs before any unit's iteration ends,
// so the shields' spells haven't folded their metrics in yet.
func (enc *HealingEncounter) settleShields(sim *Simulation) {
	for _, u := range enc.units {
		for _, shield := range u.unit.activeShields {
			shield.settle()
		}
		u.unit.activeShields = u.unit.activeShields[:0]
	}
}

func (enc *HealingEncounter) doneIteration(sim *Simulation) {
	duration := sim.Duration.Seconds()
	unhealed := 0.0
	secondsBelow := 0.0
	for _, u := range enc.units {
		if u.belowSince >= 0 {
			u.secondsBelow += (sim.CurrentTime - u.belowSince).Seconds()
			u.belowSince = -1
		}
		// Damage nobody healed or absorbed, the part lost past the 1 health floor included.
		unhealed += max(0, u.damageTaken-u.healingTaken)
		if u.role != HealerRolePet {
			secondsBelow += u.secondsBelow
		}

		u.damageTakenSum += u.damageTaken
		u.healingTakenSum += u.healingTaken
		u.deathsSum += int64(u.deaths)
		u.secondsBelowSum += u.secondsBelow
	}

	enc.damageTakenMetrics.Total = enc.damageDealt
	enc.damageTakenMetrics.doneIteration(sim)
	// DistributionMetrics divides by the duration; deaths are per iteration.
	enc.deathsMetrics.Total = float64(enc.deaths) * duration
	enc.deathsMetrics.doneIteration(sim)

	enc.absorbedSum += enc.absorbed
	enc.unhealedSum += unhealed
	enc.secondsBelowSum += secondsBelow
	enc.durationSum += duration
	enc.iterations++
}

func (enc *HealingEncounter) GetMetrics() *proto.HealingEncounterMetrics {
	n := float64(max(enc.iterations, 1))
	duration := max(enc.durationSum, 1)
	metrics := &proto.HealingEncounterMetrics{
		DamageTaken:       enc.damageTakenMetrics.ToProto(),
		AbsorbedPerSecond: enc.absorbedSum / duration,
		UnhealedPerSecond: enc.unhealedSum / duration,
		Deaths:            enc.deathsMetrics.ToProto(),
		SecondsBelow_35:   enc.secondsBelowSum / n,
		Units:             make([]*proto.HealingEncounterUnitMetrics, 0, len(enc.units)),
	}
	for _, u := range enc.units {
		metrics.Units = append(metrics.Units, &proto.HealingEncounterUnitMetrics{
			UnitIndex:             u.unit.Index,
			Name:                  u.unit.Label,
			Role:                  u.role.String(),
			DamageTakenPerSecond:  u.damageTakenSum / duration,
			HealingTakenPerSecond: u.healingTakenSum / duration,
			Deaths:                float64(u.deathsSum) / n,
			SecondsBelow_35:       u.secondsBelowSum / n,
		})
	}
	return metrics
}

// onHealthChanged keeps the time each unit spends below the danger threshold.
func (enc *HealingEncounter) onHealthChanged(sim *Simulation, slot int, oldHealth, newHealth float64) {
	u := enc.units[slot-1]
	threshold := u.unit.MaxHealth() * healerDangerHealthPercent
	if oldHealth >= threshold && newHealth < threshold {
		u.belowSince = sim.CurrentTime
	} else if newHealth >= threshold && u.belowSince >= 0 {
		u.secondsBelow += (sim.CurrentTime - u.belowSince).Seconds()
		u.belowSince = -1
	}
	if newHealth >= threshold {
		// Healed back up: the next lethal hit is another death.
		u.dead = false
	}
}

func (enc *HealingEncounter) onHealed(target *Unit, amount float64) {
	if slot := target.healthBar.encounterSlot; slot > 0 {
		enc.units[slot-1].healingTaken += amount
	}
}

// hit deals one hit of an event: the target's damage taken modifiers, then its shields, then its health,
// which stops at 1. The hit that would have killed it counts a death; while it stays below the danger
// threshold further lethal hits don't count again. Effects waiting on a hit taken see the hit.
func (enc *HealingEncounter) hit(sim *Simulation, spell *Spell, target *Unit, amount float64) {
	result := spell.calcDamageInternal(sim, target, amount, 1, false, spell.OutcomeAlwaysHit)
	damage := result.Damage
	enc.damageDealt += damage

	slot := target.healthBar.encounterSlot
	if slot > 0 {
		enc.units[slot-1].damageTaken += damage
	}

	absorbed := target.absorbDamage(sim, damage)
	enc.absorbed += absorbed
	if slot > 0 {
		enc.units[slot-1].healingTaken += absorbed
	}
	damage -= absorbed

	// Guardian Spirit takes the whole lethal hit (TC spell_pri_guardian_spirit: an unlimited absorb that only
	// acts when the damage would kill)
	if damage > 0 && target.HasHealthBar() && damage >= target.CurrentHealth() && target.trySaveFromDeath(sim) {
		enc.absorbed += damage
		if slot > 0 {
			enc.units[slot-1].healingTaken += damage
		}
		damage = 0
	}

	if damage > 0 && target.HasHealthBar() {
		if damage >= target.CurrentHealth() && slot > 0 && !enc.units[slot-1].dead {
			if enc.units[slot-1].role != HealerRolePet {
				enc.deaths++
			}
			enc.units[slot-1].deaths++
			enc.units[slot-1].dead = true
			if sim.Log != nil {
				target.Log(sim, "Would have died to %0.0f %s damage.", damage, spell.SpellSchool)
			}
		}
		if lost := min(damage, target.CurrentHealth()-1); lost > 0 {
			target.RemoveHealth(sim, lost)
		}
	}

	result.Damage = damage
	sim.setCurrentHitSeq(sim.nextHitSeq()) // as Spell.DealDamage
	spell.dealDamageInternal(sim, false, result)
}

// targets fills enc.picks with who an event hits now.
func (enc *HealingEncounter) targets(config *proto.DamageEvent) []*Unit {
	enc.picks = enc.picks[:0]
	switch config.Target {
	case proto.DamageEvent_MainTank:
		if enc.mainTank != nil {
			enc.picks = append(enc.picks, enc.mainTank)
		}
	case proto.DamageEvent_OffTank:
		if enc.offTank != nil {
			enc.picks = append(enc.picks, enc.offTank)
		}
	case proto.DamageEvent_Tanks:
		enc.picks = append(enc.picks, enc.tanks...)
	case proto.DamageEvent_Raid:
		enc.picks = append(enc.picks, enc.all...)
		enc.picks = append(enc.picks, enc.pets...)
	case proto.DamageEvent_Melee:
		enc.picks = append(enc.picks, enc.melee...)
		enc.picks = append(enc.picks, enc.meleePets...)
	case proto.DamageEvent_Ranged:
		enc.picks = append(enc.picks, enc.ranged...)
		enc.picks = append(enc.picks, enc.rangedPets...)
	case proto.DamageEvent_Healers:
		enc.picks = append(enc.picks, enc.healers...)
	case proto.DamageEvent_RandomRaid:
		enc.picks = append(enc.picks, enc.nonTanks...)
		n := min(int(max(config.NumTargets, 1)), len(enc.picks))
		for i := 0; i < n; i++ {
			j := i + int(enc.rand.NextFloat64()*float64(len(enc.picks)-i))
			enc.picks[i], enc.picks[j] = enc.picks[j], enc.picks[i]
		}
		enc.picks = enc.picks[:n]
	}
	return enc.picks
}

// rollAmount is one hit of an event on target: a pet takes a tenth (Avoidance, healing_encounter_pets.go).
func (enc *HealingEncounter) rollAmount(config *proto.DamageEvent, target *Unit) float64 {
	amount := config.Amount * enc.damageScale
	if config.Variance > 0 {
		amount *= 1 + config.Variance*(2*enc.rand.NextFloat64()-1)
	}
	if slot := enc.slotOf(target); slot >= 0 && enc.units[slot].role == HealerRolePet {
		amount *= healerPetAoeDamageTaken
	}
	return math.Max(0, amount)
}

// IncomingHeals is what the heals being hard cast at the unit are expected to heal, like a healing addon shows
// it: each cast counts its spell's average direct heal so far this iteration (nothing before its first heal).
func (unit *Unit) IncomingHeals() float64 {
	enc := unit.Env.Raid.healingEncounter
	if enc == nil {
		return 0
	}
	incoming := 0.0
	for _, healer := range enc.healers {
		// A finished or interrupted cast has Expires reset (gcd.go newHardcastAction, unit reset).
		if hc := &healer.Hardcast; hc.Target == unit && hc.Spell != nil && hc.Expires > 0 && hc.Spell.directHealCount > 0 {
			incoming += hc.Spell.directHealSum / float64(hc.Spell.directHealCount)
		}
	}
	return incoming
}

// PredictedMissingHealth is the unit's missing health less the heals on their way to it.
func (unit *Unit) PredictedMissingHealth() float64 {
	if !unit.HasHealthBar() {
		return 0
	}
	return max(0, unit.MaxHealth()-unit.CurrentHealth()-unit.IncomingHeals())
}

// PredictedHealthPercent is the unit's health percent once the heals on their way to it land.
func (unit *Unit) PredictedHealthPercent() float64 {
	if !unit.HasHealthBar() || unit.MaxHealth() <= 0 {
		return unit.CurrentHealthPercent()
	}
	return 1 - unit.PredictedMissingHealth()/unit.MaxHealth()
}

// MostHurtUnit is the raid unit with the lowest predicted health percent (heals being cast at it count, so
// healers don't all pile onto one target), a tie to the first in raid order, and the main tank while nobody is
// hurt; the unit's current target outside a healing encounter.
func (unit *Unit) MostHurtUnit() *Unit {
	return unit.MostHurtUnitIn(proto.UnitReference_MostHurt)
}

// ScopeUnits are the raid units a MostHurt reference of the given type picks from.
func (enc *HealingEncounter) ScopeUnits(scope proto.UnitReference_Type) []*Unit {
	switch scope {
	case proto.UnitReference_MostHurtTank:
		return enc.tanks
	case proto.UnitReference_MostHurtMelee:
		return enc.melee
	case proto.UnitReference_MostHurtRanged:
		return enc.ranged
	case proto.UnitReference_MostHurtNonTank:
		return enc.nonTanks
	}
	return enc.all
}

// IsMostHurtReference reports whether a unit reference type picks the most hurt unit of (part of) the raid.
func IsMostHurtReference(t proto.UnitReference_Type) bool {
	switch t {
	case proto.UnitReference_MostHurt, proto.UnitReference_MostHurtTank, proto.UnitReference_MostHurtMelee,
		proto.UnitReference_MostHurtRanged, proto.UnitReference_MostHurtNonTank, proto.UnitReference_MostHurtCluster:
		return true
	}
	return false
}

// MostHurtUnitIn is MostHurtUnit within a role (scope is a MostHurt reference type). While nobody there is hurt
// it's the main tank for the whole raid or the tanks, else the role's first unit. MostHurtCluster picks the best
// AoE heal target instead (healing_encounter_positions.go).
func (unit *Unit) MostHurtUnitIn(scope proto.UnitReference_Type) *Unit {
	enc := unit.Env.Raid.healingEncounter
	if enc == nil {
		return unit.CurrentTarget
	}
	if scope == proto.UnitReference_MostHurtCluster {
		return unit.MostHurtCluster()
	}
	var best *Unit
	bestPercent := 0.0
	for _, other := range enc.ScopeUnits(scope) {
		if percent := other.PredictedHealthPercent(); best == nil || percent < bestPercent {
			best, bestPercent = other, percent
		}
	}
	if bestPercent >= 1 && enc.mainTank != nil && (scope == proto.UnitReference_MostHurt || scope == proto.UnitReference_MostHurtTank) {
		return enc.mainTank
	}
	return best
}

// HurtUnitCount is how many raid units (only the unit's party with partyOnly) are below healthPercent, heals
// being cast at them counted.
func (unit *Unit) HurtUnitCount(healthPercent float64, partyOnly bool) int32 {
	enc := unit.Env.Raid.healingEncounter
	if enc == nil {
		return 0
	}
	count := int32(0)
	for _, other := range enc.all {
		if partyOnly && other.PartyIndexOf() != unit.PartyIndexOf() {
			continue
		}
		if other.PredictedHealthPercent() < healthPercent {
			count++
		}
	}
	return count
}

// HealingTargets are the raid units a healer can heal in a healing encounter, in raid order.
func (raid *Raid) HealingTargets() []*Unit {
	if raid.healingEncounter == nil {
		return nil
	}
	return raid.healingEncounter.all
}

// PartyIndexOf is the unit's raid group (Index / 5); a healing encounter pet's is its owner's.
func (unit *Unit) PartyIndexOf() int32 {
	if enc := unit.Env.Raid.healingEncounter; enc != nil {
		if slot := enc.slotOf(unit); slot >= 0 {
			return enc.units[slot].party
		}
	}
	return unit.Index / 5
}

type damageEventRunner struct {
	enc    *HealingEncounter
	config *proto.DamageEvent
	spell  *Spell

	nextAt time.Duration // when it next fires (TimeToNextDamage); in the past once it's done
}

func (runner *damageEventRunner) period() time.Duration {
	return DurationFromSeconds(math.Max(runner.config.PeriodSeconds, 0.1))
}

func (runner *damageEventRunner) ended(sim *Simulation) bool {
	return runner.config.EndSeconds > 0 && sim.CurrentTime > DurationFromSeconds(runner.config.EndSeconds)
}

func (runner *damageEventRunner) reset(sim *Simulation) {
	config := runner.config
	start := DurationFromSeconds(config.StartSeconds)
	runner.nextAt = -1
	switch config.Pattern {
	case proto.DamageEvent_Once:
		runner.nextAt = start
		sim.AddPendingAction(&PendingAction{
			NextActionAt: start,
			OnAction:     runner.fire,
		})
	default:
		if config.PeriodSeconds <= 0 {
			return
		}
		pa := &PendingAction{NextActionAt: start + runner.period()}
		runner.nextAt = pa.NextActionAt
		pa.OnAction = func(sim *Simulation) {
			if runner.ended(sim) {
				runner.nextAt = -1
				return
			}
			runner.fire(sim)
			pa.NextActionAt = sim.CurrentTime + runner.period()
			runner.nextAt = pa.NextActionAt
			if end := runner.config.EndSeconds; end > 0 && pa.NextActionAt > DurationFromSeconds(end) {
				runner.nextAt = -1
			}
			sim.AddPendingAction(pa)
		}
		sim.AddPendingAction(pa)
	}
}

func (runner *damageEventRunner) fire(sim *Simulation) {
	enc := runner.enc
	config := runner.config
	targets := enc.targets(config)

	if config.Pattern == proto.DamageEvent_Dot {
		if config.Ticks <= 0 || config.TickSeconds <= 0 || len(targets) == 0 {
			return
		}
		dotTargets := slices.Clone(targets)
		StartPeriodicAction(sim, PeriodicActionOptions{
			Period:   DurationFromSeconds(config.TickSeconds),
			NumTicks: int(config.Ticks),
			OnAction: func(sim *Simulation) {
				for _, target := range dotTargets {
					enc.hit(sim, runner.spell, target, enc.rollAmount(config, target))
				}
			},
		})
		return
	}

	for _, target := range targets {
		if config.AvoidChance > 0 && enc.rand.NextFloat64() < config.AvoidChance {
			if sim.Log != nil {
				target.Log(sim, "Avoided %s.", config.Label)
			}
			continue
		}
		enc.hit(sim, runner.spell, target, enc.rollAmount(config, target))
	}
}
