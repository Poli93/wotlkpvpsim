package core

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// Where a healing encounter's raid stands, so smart heals only reach the units near their target (Chain Heal
// jumps 12.5 yd, Wild Growth and Circle of Healing 15 yd, Prayer of Mending 20 yd, ...). The boss stands at the
// origin:
//   - the main tank in front of it and the melee in a pack behind it, all within 8 yd of the main tank, so
//     Glyph of Holy Light's splash on the main tank reaches the melee;
//   - the off tank 18 yd away from the pack, holding an add (the tank healers Beacon it);
//   - the ranged DPS and healers on an arc 25 yd behind the boss, ranged_spacing yd apart (8 by default), so a
//     ranged has a neighbour or two close enough for an AoE heal and a Chain Heal walks down the line.

const (
	healerDefaultRangedSpacing = 8.0
	healerRangedArcRadius      = 25.0
	healerMeleePackRadius      = 3.0
	healerOffTankDistance      = 18.0

	// The radius MostHurtCluster and NearbyHurtCount look around a unit by default (Wild Growth, Circle of
	// Healing).
	HealerClusterRadius = 15.0
)

type healerPosition struct {
	x, y float64
}

// placeUnits gives every raid unit its spot. Runs once the role lists are built.
func (enc *HealingEncounter) placeUnits() {
	place := func(unit *Unit, x, y float64) {
		enc.units[unit.healthBar.encounterSlot-1].pos = healerPosition{x, y}
	}

	// Main tank in front of the boss, the melee behind it.
	if enc.mainTank != nil {
		place(enc.mainTank, 0, -2)
	}
	for i, unit := range enc.melee {
		angle := math.Pi/4 + math.Pi/2*float64(i)/math.Max(1, float64(len(enc.melee)-1))
		if len(enc.melee) == 1 {
			angle = math.Pi / 2
		}
		place(unit, healerMeleePackRadius*math.Cos(angle), healerMeleePackRadius*math.Sin(angle))
	}
	for _, tank := range enc.tanks {
		if tank != enc.mainTank {
			place(tank, 0, -2-healerOffTankDistance)
		}
	}

	// The ranged arc behind the boss, centred straight behind it. A wide spacing grows the arc rather than
	// wrapping it around onto the tanks.
	spacing := enc.config.RangedSpacing
	if spacing <= 0 {
		spacing = healerDefaultRangedSpacing
	}
	n := len(enc.ranged)
	radius := math.Max(healerRangedArcRadius, float64(n-1)*spacing/(1.4*math.Pi))
	step := spacing / radius
	for i, unit := range enc.ranged {
		angle := math.Pi/2 + (float64(i)-float64(n-1)/2)*step
		place(unit, radius*math.Cos(angle), radius*math.Sin(angle))
	}

	enc.placePets()

	// Nobody moves, so the distances are worked out once: the APL asks for them on every evaluation. The
	// clusters only hold players: healers don't count the pets.
	enc.yards = make([][]float64, len(enc.units))
	enc.clusterUnits = make([][]int, len(enc.all))
	for i, a := range enc.units {
		enc.yards[i] = make([]float64, len(enc.units))
		for j, b := range enc.units {
			enc.yards[i][j] = math.Hypot(a.pos.x-b.pos.x, a.pos.y-b.pos.y)
			if i < len(enc.all) && j < len(enc.all) && (i == j || enc.yards[i][j] <= HealerClusterRadius) {
				enc.clusterUnits[i] = append(enc.clusterUnits[i], j)
			}
		}
	}
}

// slotOf is a unit's index in enc.units (and enc.allWithPets), or -1 for a unit the encounter doesn't place.
func (enc *HealingEncounter) slotOf(unit *Unit) int {
	if unit == nil || !unit.HasHealthBar() || unit.healthBar.encounterSlot <= 0 {
		return -1
	}
	return unit.healthBar.encounterSlot - 1
}

// Yards is the distance between two raid units of a healing encounter; 0 outside one or for a unit it doesn't
// place.
func (raid *Raid) Yards(a, b *Unit) float64 {
	enc := raid.healingEncounter
	if enc == nil || a == b {
		return 0
	}
	sa, sb := enc.slotOf(a), enc.slotOf(b)
	if sa < 0 || sb < 0 {
		return 0
	}
	return enc.yards[sa][sb]
}

// WithinYards reports whether b stands within yards of a. Without a healing encounter there are no positions
// and everyone is in range; in one, a unit it doesn't place (a healer's own pet) is out of reach of everyone else.
func (raid *Raid) WithinYards(a, b *Unit, yards float64) bool {
	enc := raid.healingEncounter
	if enc == nil || a == b {
		return true
	}
	sa, sb := enc.slotOf(a), enc.slotOf(b)
	if sa < 0 || sb < 0 {
		return false
	}
	return enc.yards[sa][sb] <= yards
}

// MostHurtCluster is the unit whose 15 yd surroundings (itself included) miss the most predicted health; while
// nobody is hurt, the one with the most raid members around it. A tie keeps raid order.
func (unit *Unit) MostHurtCluster() *Unit {
	enc := unit.Env.Raid.healingEncounter
	if enc == nil {
		return unit.CurrentTarget
	}
	if len(enc.clusterMissing) != len(enc.all) {
		enc.clusterMissing = make([]float64, len(enc.all))
	}
	for i, other := range enc.all {
		enc.clusterMissing[i] = other.PredictedMissingHealth()
	}
	var best *Unit
	bestMissing, bestCount := 0.0, 0
	for i, center := range enc.all {
		// The units within 15 yd of center, center included, in raid order.
		missing := 0.0
		for _, j := range enc.clusterUnits[i] {
			missing += enc.clusterMissing[j]
		}
		count := len(enc.clusterUnits[i])
		if best == nil || missing > bestMissing || (missing == bestMissing && count > bestCount) {
			best, bestMissing, bestCount = center, missing, count
		}
	}
	return best
}

// NearbyHurtCount is how many raid units within radius of the unit, itself included, are below healthPercent
// (1 or more: any missing health), heals being cast at them counted.
func (unit *Unit) NearbyHurtCount(radius float64, healthPercent float64) int32 {
	enc := unit.Env.Raid.healingEncounter
	if enc == nil {
		return 0
	}
	count := int32(0)
	for _, other := range enc.all {
		if other != unit && !enc.raid.WithinYards(unit, other, radius) {
			continue
		}
		if healthPercent >= 1 {
			if other.PredictedMissingHealth() > 0 {
				count++
			}
		} else if other.PredictedHealthPercent() < healthPercent {
			count++
		}
	}
	return count
}

// damageEventHits reports whether an event's hits land on a TimeToNextDamage group. Random-target events never
// count: a raid can't know who they'll hit.
func damageEventHits(target proto.DamageEvent_Target, group proto.APLValueTimeToNextDamage_Group) bool {
	switch target {
	case proto.DamageEvent_Raid:
		return true
	case proto.DamageEvent_MainTank, proto.DamageEvent_OffTank, proto.DamageEvent_Tanks:
		return group == proto.APLValueTimeToNextDamage_Tanks
	case proto.DamageEvent_Melee:
		return group == proto.APLValueTimeToNextDamage_Melee
	case proto.DamageEvent_Ranged, proto.DamageEvent_Healers:
		return group == proto.APLValueTimeToNextDamage_Ranged
	}
	return false
}

// TimeToNextDamage is how long until the next scheduled hit on a group; NeverExpires when none is coming.
func (enc *HealingEncounter) TimeToNextDamage(sim *Simulation, group proto.APLValueTimeToNextDamage_Group) time.Duration {
	next := NeverExpires
	for _, runner := range enc.runners {
		if runner.nextAt < sim.CurrentTime || !damageEventHits(runner.config.Target, group) {
			continue
		}
		next = min(next, runner.nextAt-sim.CurrentTime)
	}
	return next
}
