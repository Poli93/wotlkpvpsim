package core

import (
	"math"

	"github.com/wowsims/wotlk/sim/core/stats"
)

// The pets of a healing encounter's raid. On 3.3.5 a raid member's pet is in the raid for every smart heal (TC
// Unit::IsInRaidWith and IsInPartyWith resolve a pet to its owner), so Wild Growth, Circle of Healing and Divine
// Hymn (RaidCheck, lowest health percent first), Chain Heal (Spell::SearchChainTargets, biggest deficit), Prayer
// of Mending (MostHPMissingGroupInRange counts a pet by its owner's group), Prayer of Healing and Healing Stream
// Totem (the party) and the Glyph of Holy Light's splash all heal a pet that is lower than the players around
// it. Blizzard kept Wild Growth healing pets in Wrath Classic for that reason: it worked so on 3.3.5.
//
// Healers don't target pets on purpose: the MostHurt references, Best AoE Target, the hurt counts and the blanket
// HoTs and shields look at the players only.
//
// Every pet has Avoidance (65220 hunter pets, 32233 demons; the ghoul gets it from Night of the Dead): -90% damage
// from creature area of effect attacks (aura 310). So a pet takes a tenth of the raid and group events it stands
// in, and the random-target events, which pick players, never hit it.

const healerPetAoeDamageTaken = 0.1

type healerRaidPetConfig struct {
	name        string
	ownerRole   HealerRole
	ownerNumber int     // the owner is the dummy named "<role> <ownerNumber>"
	health      float64 // max health as a share of a DPS dummy's
	melee       bool    // stands in the melee pack; else next to its owner
}

// Health shares from TC Guardian::UpdateStats and UpdateMaxHealth with AC's pet_levelstats level 80 rows: create
// health + multiplier x (stamina above the create stamina), the pet's stamina being its own raid-buffed stamina
// (Fortitude, Mark of the Wild, Kings) plus a share of its owner's. Against the owner's raid-buffed stamina and
// health in the sim's P1 to P5 presets the pet's share of its owner's health hardly moves:
//   - hunter pet (SV/MM, no Wild Hunt): 5161 + 10 x (... + 0.45 owner stamina) = 0.68 (P1) to 0.62 (P5);
//   - Felhunter (Affliction): 4787 + 9.5 x (... + 0.75 owner stamina) = 0.85 to 0.82;
//   - Felguard (Demonology, Fel Vitality): 5428 + 11 x (... + 0.75 owner stamina) = 0.98 to 0.95;
//   - Ghoul (Ravenous Dead, Glyph of the Ghoul): 4665 + 10 x (... + 0.88 owner stamina) = 0.92 to 0.91.
var healerRaidPets25 = []healerRaidPetConfig{
	{name: "Hunter Pet", ownerRole: HealerRoleRanged, ownerNumber: 1, health: 0.64, melee: true},
	{name: "Felguard", ownerRole: HealerRoleRanged, ownerNumber: 2, health: 0.96, melee: true},
	{name: "Hunter Pet", ownerRole: HealerRoleRanged, ownerNumber: 5, health: 0.64, melee: true},
	{name: "Felhunter", ownerRole: HealerRoleRanged, ownerNumber: 9, health: 0.83, melee: true},
	{name: "Ghoul", ownerRole: HealerRoleMelee, ownerNumber: 3, health: 0.91, melee: true},
}

var healerRaidPets10 = []healerRaidPetConfig{
	{name: "Hunter Pet", ownerRole: HealerRoleRanged, ownerNumber: 1, health: 0.64, melee: true},
	{name: "Felhunter", ownerRole: HealerRoleRanged, ownerNumber: 2, health: 0.83, melee: true},
}

// healerRaidPet is a raid pet: it stands, takes damage and gets healed, and does nothing else.
type healerRaidPet struct {
	Pet
	config healerRaidPetConfig
	owner  *TargetDummy
}

func (pet *healerRaidPet) GetPet() *Pet                          { return &pet.Pet }
func (pet *healerRaidPet) Initialize()                           {}
func (pet *healerRaidPet) Reset(_ *Simulation)                   {}
func (pet *healerRaidPet) ExecuteCustomRotation(sim *Simulation) { pet.WaitUntil(sim, NeverExpires) }

// addHealerRaidPets gives the owners among the dummies their pets (construction phase: Character.AddPet).
func addHealerRaidPets(configs []healerRaidPetConfig, dummies map[string]*TargetDummy) {
	for _, config := range configs {
		owner := dummies[healerDummyName(config.ownerRole, config.ownerNumber)]
		if owner == nil {
			continue
		}
		pet := &healerRaidPet{config: config, owner: owner}
		pet.Pet = NewPet(config.name, &owner.Character, stats.Stats{}, func(stats.Stats) stats.Stats { return stats.Stats{} }, true, false)
		owner.AddPet(pet)
	}
}

// placePets puts the melee pets in a pack behind the melee, within the Glyph of Holy Light's 8 yd of the main
// tank like them, and every other pet 2 yd in front of its owner.
func (enc *HealingEncounter) placePets() {
	var melee []*Unit
	for _, unit := range enc.pets {
		if enc.petConfigOf(unit).melee {
			melee = append(melee, unit)
		}
	}
	for _, unit := range enc.pets {
		u := enc.units[enc.slotOf(unit)]
		config := enc.petConfigOf(unit)
		if !config.melee {
			owner := enc.units[enc.slotOf(&enc.petOwners[unit].Unit)].pos
			dist := math.Hypot(owner.x, owner.y)
			scale := math.Max(dist-2, 0) / math.Max(dist, 1)
			u.pos = healerPosition{owner.x * scale, owner.y * scale}
			continue
		}
		i := 0
		for i < len(melee) && melee[i] != unit {
			i++
		}
		angle := math.Pi / 2
		if len(melee) > 1 {
			angle = math.Pi/3 + math.Pi/3*float64(i)/float64(len(melee)-1)
		}
		u.pos = healerPosition{healerPetPackRadius * math.Cos(angle), healerPetPackRadius * math.Sin(angle)}
	}
}

const healerPetPackRadius = 4.5

func (enc *HealingEncounter) petConfigOf(unit *Unit) healerRaidPetConfig {
	return enc.petConfigs[unit]
}

// IsHealerRaidPet reports whether the unit is one of the healing encounter raid's pets.
func (unit *Unit) IsHealerRaidPet() bool {
	enc := unit.Env.Raid.healingEncounter
	if enc == nil {
		return false
	}
	slot := enc.slotOf(unit)
	return slot >= 0 && enc.units[slot].role == HealerRolePet
}

// SmartHealTargets are the units a raid-wide smart heal picks from in a healing encounter: the players and their
// pets, in raid order (pets last).
func (raid *Raid) SmartHealTargets() []*Unit {
	if raid.healingEncounter == nil {
		return nil
	}
	return raid.healingEncounter.allWithPets
}
