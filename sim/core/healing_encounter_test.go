package core

import (
	"math"
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

func healingEncounterRequest(size proto.HealingEncounter_RaidSize, events ...*proto.DamageEvent) *proto.RaidSimRequest {
	return &proto.RaidSimRequest{
		Raid: &proto.Raid{
			HealingEncounter: &proto.HealingEncounter{
				RaidSize: size,
				Events:   events,
			},
		},
		Encounter: &proto.Encounter{
			Duration: 60,
			Targets:  []*proto.Target{NewDefaultTarget()},
		},
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 101, IsTest: true},
	}
}

func TestHealingEncounterLayout(t *testing.T) {
	for _, tc := range []struct {
		size                          proto.HealingEncounter_RaidSize
		tanks, melee, ranged, parties int
		scale                         float64
	}{
		{proto.HealingEncounter_RaidSize25, 2, 6, 12, 5, 1},
		{proto.HealingEncounter_RaidSize10, 2, 2, 4, 2, 1},
	} {
		sim := NewSim(healingEncounterRequest(tc.size))
		enc := sim.Raid.HealingEncounter()
		if enc == nil {
			t.Fatal("no healing encounter")
		}
		if len(sim.Raid.Parties) != tc.parties {
			t.Errorf("%v: %d parties, want %d", tc.size, len(sim.Raid.Parties), tc.parties)
		}
		if len(enc.tanks) != tc.tanks || len(enc.melee) != tc.melee || len(enc.ranged) != tc.ranged {
			t.Errorf("%v: tanks/melee/ranged %d/%d/%d, want %d/%d/%d", tc.size, len(enc.tanks), len(enc.melee), len(enc.ranged), tc.tanks, tc.melee, tc.ranged)
		}
		if enc.mainTank == nil || enc.mainTank.Index != 1 || enc.offTank.Index != 2 {
			t.Errorf("%v: tanks not in party 1 slots 2 and 3", tc.size)
		}
		if math.Abs(enc.damageScale-tc.scale) > 1e-9 {
			t.Errorf("%v: damage scale %f, want %f", tc.size, enc.damageScale, tc.scale)
		}
		if got := sim.Raid.GetFirstTargetDummy(); got == nil || &got.Unit != enc.mainTank {
			t.Errorf("%v: first target dummy isn't the main tank", tc.size)
		}
		for _, u := range enc.all {
			if !u.HasHealthBar() || u.healthBar.encounterSlot == 0 {
				t.Errorf("%v: %s has no encounter health bar", tc.size, u.Label)
			}
		}
		if tank, dps := DummyHealthForPhase(1); enc.mainTank.MaxHealth() != float64(tank) || enc.melee[0].MaxHealth() != float64(dps) {
			t.Errorf("%v: health %0.f/%0.f, want %d/%d", tc.size, enc.mainTank.MaxHealth(), enc.melee[0].MaxHealth(), tank, dps)
		}
	}
}

// A healer alone heals the whole raid's damage: empty healer slots don't scale it down. Only the damage multiplier
// does, and HealerShareHealingEncounter sets it to one healer's share.
func TestHealingEncounterDamageScaleOptions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		size       proto.HealingEncounter_RaidSize
		multiplier float64
		scale      float64
	}{
		{"solo 25-man", proto.HealingEncounter_RaidSize25, 0, 1},
		{"solo 10-man", proto.HealingEncounter_RaidSize10, 0, 1},
		{"multiplier", proto.HealingEncounter_RaidSize25, 1.5, 1.5},
		{"healer share 25-man", proto.HealingEncounter_RaidSize25, HealerShareHealingEncounter(&proto.HealingEncounter{}).DamageMultiplier, 1.0 / 5},
		{"healer share 10-man", proto.HealingEncounter_RaidSize10, HealerShareHealingEncounter(&proto.HealingEncounter{RaidSize: proto.HealingEncounter_RaidSize10}).DamageMultiplier, 1.0 / 2},
	} {
		request := healingEncounterRequest(tc.size)
		request.Raid.HealingEncounter.DamageMultiplier = tc.multiplier
		enc := NewSim(request).Raid.HealingEncounter()
		if math.Abs(enc.damageScale-tc.scale) > 1e-9 {
			t.Errorf("%s: damage scale %f, want %f", tc.name, enc.damageScale, tc.scale)
		}
	}
}

func TestHealingEncounterDamageAndDeaths(t *testing.T) {
	request := healingEncounterRequest(proto.HealingEncounter_RaidSize10,
		&proto.DamageEvent{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Periodic, Amount: 3000, PeriodSeconds: 2},
		&proto.DamageEvent{Target: proto.DamageEvent_Raid, Pattern: proto.DamageEvent_Once, Amount: 300000, StartSeconds: 5},
	)
	request.Raid.HealingEncounter.NoPets = true // TestHealingEncounterPets
	result := RunRaidSim(request)
	if result.ErrorResult != "" {
		t.Fatal(result.ErrorResult)
	}
	metrics := result.HealingEncounterMetrics
	if metrics == nil {
		t.Fatal("no healing encounter metrics")
	}
	if len(metrics.Units) != 8 {
		t.Fatalf("%d units, want 8 dummies", len(metrics.Units))
	}
	// The one-shot kills everyone once. Nobody heals the main tank back up, so its swings at 1 health
	// after that don't count again.
	if got := metrics.Deaths.Avg; got != 8 {
		t.Errorf("deaths %f, want 8", got)
	}
	for _, u := range metrics.Units {
		if u.Deaths != 1 {
			t.Errorf("%s: %f deaths, want 1", u.Name, u.Deaths)
		}
	}
	// Nobody heals or absorbs, so all the damage goes unhealed.
	if math.Abs(metrics.UnhealedPerSecond-metrics.DamageTaken.Avg) > 1e-6 {
		t.Errorf("unhealed %f/s, want the damage taken %f/s", metrics.UnhealedPerSecond, metrics.DamageTaken.Avg)
	}
	if metrics.SecondsBelow_35 < 7*50 {
		t.Errorf("%f seconds below 35%%, want everyone below from 5 s on", metrics.SecondsBelow_35)
	}
}

func TestHealingEncounterRandomTargets(t *testing.T) {
	request := healingEncounterRequest(proto.HealingEncounter_RaidSize25,
		&proto.DamageEvent{Target: proto.DamageEvent_RandomRaid, NumTargets: 3, Pattern: proto.DamageEvent_Periodic, Amount: 500, PeriodSeconds: 1},
	)
	request.SimOptions.Iterations = 20
	result := RunRaidSim(request)
	metrics := result.HealingEncounterMetrics
	// 59 or 60 hits a fight on 3 random non-tanks.
	perSecond := 3 * 500.0
	if got := metrics.DamageTaken.Avg; got < perSecond*0.95 || got > perSecond*1.01 {
		t.Errorf("damage taken %f/s, want about %f/s", got, perSecond)
	}
	hitTanks, hitOthers := 0.0, 0
	for _, u := range metrics.Units {
		if u.Role == "Tank" {
			hitTanks += u.DamageTakenPerSecond
		} else if u.DamageTakenPerSecond > 0 {
			hitOthers++
		}
	}
	if hitTanks != 0 {
		t.Errorf("tanks took %f/s from a random raid event", hitTanks)
	}
	if hitOthers != 18 {
		t.Errorf("%d of 18 non-tanks were hit", hitOthers)
	}
}

// A heal being cast at a unit counts toward its health, so other healers pick someone else.
func TestHealingEncounterIncomingHeals(t *testing.T) {
	request := healingEncounterRequest(proto.HealingEncounter_RaidSize10,
		&proto.DamageEvent{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000},
	)
	sim := NewSim(request)
	sim.reset()
	enc := sim.Raid.HealingEncounter()
	tank, melee := enc.mainTank, enc.melee[0]
	spell := enc.spells[proto.SpellSchool_SpellSchoolPhysical]

	enc.hit(sim, spell, tank, tank.MaxHealth()*0.5)
	enc.hit(sim, spell, melee, melee.MaxHealth()*0.6)
	if got := tank.MostHurtUnit(); got != melee {
		t.Fatalf("most hurt is %s, want the melee at 40%%", got.Label)
	}

	// A stand-in healer casting a heal worth 40% of the melee's health at it.
	healer := enc.ranged[0]
	enc.healers = append(enc.healers, healer)
	spell.directHealSum, spell.directHealCount = melee.MaxHealth()*0.8, 2
	healer.Hardcast = Hardcast{Expires: sim.CurrentTime + time.Second, Spell: spell, Target: melee}

	if got, want := melee.IncomingHeals(), melee.MaxHealth()*0.4; math.Abs(got-want) > 1e-6 {
		t.Errorf("incoming heals %.0f, want %.0f", got, want)
	}
	if got, want := melee.PredictedMissingHealth(), melee.MaxHealth()*0.2; math.Abs(got-want) > 1e-6 {
		t.Errorf("predicted missing health %.0f, want %.0f", got, want)
	}
	if got := tank.MostHurtUnit(); got != tank {
		t.Errorf("most hurt with a heal on its way to the melee is %s, want the main tank at 50%%", got.Label)
	}

	healer.Hardcast.Expires = startingCDTime // the cast finished
	if got := tank.MostHurtUnit(); got != melee {
		t.Errorf("most hurt after the cast is %s, want the melee again", got.Label)
	}
}

// Role-scoped MostHurt references only look at their role.
func TestHealingEncounterMostHurtScopes(t *testing.T) {
	request := healingEncounterRequest(proto.HealingEncounter_RaidSize25,
		&proto.DamageEvent{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000},
	)
	sim := NewSim(request)
	sim.reset()
	enc := sim.Raid.HealingEncounter()
	spell := enc.spells[proto.SpellSchool_SpellSchoolPhysical]
	caster := enc.melee[0]

	if got := caster.MostHurtUnitIn(proto.UnitReference_MostHurtMelee); got != enc.melee[0] {
		t.Errorf("most hurt melee with nobody hurt is %s, want the first melee", got.Label)
	}
	enc.hit(sim, spell, enc.offTank, enc.offTank.MaxHealth()*0.7)
	enc.hit(sim, spell, enc.melee[2], enc.melee[2].MaxHealth()*0.5)
	enc.hit(sim, spell, enc.ranged[3], enc.ranged[3].MaxHealth()*0.4)

	for _, tc := range []struct {
		scope proto.UnitReference_Type
		want  *Unit
	}{
		{proto.UnitReference_MostHurt, enc.offTank},
		{proto.UnitReference_MostHurtTank, enc.offTank},
		{proto.UnitReference_MostHurtMelee, enc.melee[2]},
		{proto.UnitReference_MostHurtRanged, enc.ranged[3]},
		{proto.UnitReference_MostHurtNonTank, enc.melee[2]}, // 50% beats the ranged's 60%
	} {
		if got := caster.MostHurtUnitIn(tc.scope); got != tc.want {
			t.Errorf("%v: %s, want %s", tc.scope, got.Label, tc.want.Label)
		}
		if got := NewUnitReference(&proto.UnitReference{Type: tc.scope}, caster).Get(); got != tc.want {
			t.Errorf("%v reference: %s, want %s", tc.scope, got.Label, tc.want.Label)
		}
	}
}

func TestHealingEncounterDeathRearmsAndMostHurt(t *testing.T) {
	request := healingEncounterRequest(proto.HealingEncounter_RaidSize10,
		// Never fires inside the fight; it only registers the damage spell.
		&proto.DamageEvent{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000},
	)
	sim := NewSim(request)
	sim.reset()
	enc := sim.Raid.HealingEncounter()
	tank := enc.mainTank
	spell := enc.spells[proto.SpellSchool_SpellSchoolPhysical]

	if got := sim.Raid.Parties[0].Players[0].GetCharacter().MostHurtUnit(); got != tank {
		t.Errorf("most hurt with nobody hurt is %s, want the main tank", got.Label)
	}

	enc.hit(sim, spell, tank, 1e6)
	enc.hit(sim, spell, tank, 1e6) // still at 1 health: not another death
	if tank.CurrentHealth() != 1 || enc.units[tank.healthBar.encounterSlot-1].deaths != 1 {
		t.Fatalf("health %f, deaths %d after two lethal hits, want 1 and 1", tank.CurrentHealth(), enc.units[tank.healthBar.encounterSlot-1].deaths)
	}
	if got := enc.melee[0].MostHurtUnit(); got != tank {
		t.Errorf("most hurt is %s, want the main tank at 1 health", got.Label)
	}

	tank.GainHealth(sim, tank.MaxHealth()*0.2, tank.DamageTakenHealthMetrics) // still below 35%
	enc.hit(sim, spell, tank, 1e6)
	if got := enc.deaths; got != 1 {
		t.Errorf("deaths %d after a heal to 20%%, want 1", got)
	}
	tank.GainHealth(sim, tank.MaxHealth(), tank.DamageTakenHealthMetrics)
	enc.hit(sim, spell, tank, 1e6)
	if got := enc.deaths; got != 2 {
		t.Errorf("deaths %d after a heal to full, want 2", got)
	}
}

// Where the raid stands: the melee pack within 8 yd of the main tank (Glyph of Holy Light), the off tank away from
// it, the ranged spread out on their arc.
func TestHealingEncounterPositions(t *testing.T) {
	sim := NewSim(healingEncounterRequest(proto.HealingEncounter_RaidSize25))
	enc := sim.Raid.HealingEncounter()
	raid := sim.Raid

	for _, melee := range enc.melee {
		if d := raid.Yards(enc.mainTank, melee); d > 8 {
			t.Errorf("%s stands %.1f yd from the main tank, want within 8", melee.Label, d)
		}
		if d := raid.Yards(enc.offTank, melee); d <= 15 {
			t.Errorf("%s stands %.1f yd from the off tank, want beyond 15", melee.Label, d)
		}
	}
	for i := 1; i < len(enc.ranged); i++ {
		if d := raid.Yards(enc.ranged[i-1], enc.ranged[i]); math.Abs(d-8) > 0.1 {
			t.Errorf("ranged %d and %d stand %.2f yd apart, want 8", i-1, i, d)
		}
	}
	if d := raid.Yards(enc.ranged[0], enc.melee[0]); d <= 15 {
		t.Errorf("the ranged stand %.1f yd from the melee, want beyond 15", d)
	}

	request := healingEncounterRequest(proto.HealingEncounter_RaidSize25)
	request.Raid.HealingEncounter.RangedSpacing = 3
	wide := NewSim(request).Raid
	if d := wide.Yards(wide.HealingEncounter().ranged[0], wide.HealingEncounter().ranged[1]); math.Abs(d-3) > 0.1 {
		t.Errorf("ranged spacing 3: neighbours %.2f yd apart", d)
	}

	// No healing encounter: no positions, everyone in range.
	if !(&Raid{}).WithinYards(enc.mainTank, enc.ranged[0], 0) {
		t.Error("without a healing encounter everyone should be in range")
	}
}

// MostHurtCluster and NearbyHurtCount see who stands together: three hurt melee beat one ranged missing more alone.
func TestHealingEncounterClusters(t *testing.T) {
	request := healingEncounterRequest(proto.HealingEncounter_RaidSize25,
		&proto.DamageEvent{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000},
	)
	sim := NewSim(request)
	sim.reset()
	enc := sim.Raid.HealingEncounter()
	spell := enc.spells[proto.SpellSchool_SpellSchoolPhysical]
	caster := enc.ranged[5]

	// Nobody hurt: the most crowded spot, the melee pack.
	if got := caster.MostHurtCluster(); enc.units[got.healthBar.encounterSlot-1].role == HealerRoleRanged || got == enc.offTank {
		t.Errorf("cluster with nobody hurt is %s, want someone in the melee pack", got.Label)
	}

	for _, melee := range enc.melee[:3] {
		enc.hit(sim, spell, melee, 6000)
	}
	lone := enc.ranged[len(enc.ranged)-1]
	enc.hit(sim, spell, lone, 10000)

	got := caster.MostHurtCluster()
	if enc.units[got.healthBar.encounterSlot-1].role != HealerRoleMelee && got != enc.mainTank {
		t.Errorf("cluster is %s, want the hurt melee pack", got.Label)
	}
	if n := enc.melee[0].NearbyHurtCount(HealerClusterRadius, 1); n != 3 {
		t.Errorf("hurt around the melee: %d, want 3", n)
	}
	if n := lone.NearbyHurtCount(HealerClusterRadius, 1); n != 1 {
		t.Errorf("hurt around the lone ranged: %d, want 1 (only itself)", n)
	}
	if n := enc.melee[0].NearbyHurtCount(HealerClusterRadius, 0.5); n != 0 {
		t.Errorf("melee below 50%%: %d, want 0", n)
	}
	if ref := NewUnitReference(&proto.UnitReference{Type: proto.UnitReference_MostHurtCluster}, caster).Get(); ref != got {
		t.Errorf("MostHurtCluster reference: %s, want %s", ref.Label, got.Label)
	}
}

// TimeToNextDamage counts down to the next scheduled hit on each group; random hits don't count.
func TestHealingEncounterTimeToNextDamage(t *testing.T) {
	request := healingEncounterRequest(proto.HealingEncounter_RaidSize25,
		&proto.DamageEvent{Target: proto.DamageEvent_Raid, Amount: 100, PeriodSeconds: 10},
		&proto.DamageEvent{Target: proto.DamageEvent_MainTank, Amount: 100, PeriodSeconds: 2},
		&proto.DamageEvent{Target: proto.DamageEvent_Melee, Pattern: proto.DamageEvent_Once, Amount: 100, StartSeconds: 4},
		&proto.DamageEvent{Target: proto.DamageEvent_RandomRaid, NumTargets: 3, Amount: 100, PeriodSeconds: 1},
	)
	sim := NewSim(request)
	sim.reset()
	enc := sim.Raid.HealingEncounter()

	for _, tc := range []struct {
		group proto.APLValueTimeToNextDamage_Group
		want  time.Duration
	}{
		{proto.APLValueTimeToNextDamage_RaidWide, 10 * time.Second},
		{proto.APLValueTimeToNextDamage_Tanks, 2 * time.Second},
		{proto.APLValueTimeToNextDamage_Melee, 4 * time.Second},
		{proto.APLValueTimeToNextDamage_Ranged, 10 * time.Second},
	} {
		if got := enc.TimeToNextDamage(sim, tc.group); got != tc.want {
			t.Errorf("%v at the pull: %s, want %s", tc.group, got, tc.want)
		}
	}

	// Run the fight to 5 s: the melee hit at 4 s is done; the raid AoE is at 10 s.
	for sim.CurrentTime < 5*time.Second && !sim.Step() {
	}
	if got := enc.TimeToNextDamage(sim, proto.APLValueTimeToNextDamage_Melee); got != 5*time.Second {
		t.Errorf("melee after its one-off hit: %s, want the raid AoE's 5s", got)
	}
}

// The raid's pets: 5 in 25-man and 2 in 10-man (none with no_pets), with their share of a DPS dummy's health, in
// their owner's party, standing in the melee pack (within the Glyph of Holy Light's 8 yd of the main tank) or next
// to their owner. They take a tenth of the raid and group events, none of the random ones, and healers' unit
// references and AoE judgements leave them out.
func TestHealingEncounterPets(t *testing.T) {
	for _, tc := range []struct {
		size proto.HealingEncounter_RaidSize
		pets int
	}{
		{proto.HealingEncounter_RaidSize25, 5},
		{proto.HealingEncounter_RaidSize10, 2},
	} {
		request := healingEncounterRequest(tc.size,
			&proto.DamageEvent{Target: proto.DamageEvent_MainTank, Pattern: proto.DamageEvent_Once, Amount: 1, StartSeconds: 1000})
		sim := NewSim(request)
		sim.reset()
		enc := sim.Raid.HealingEncounter()
		if len(enc.pets) != tc.pets || len(enc.allWithPets) != len(enc.all)+tc.pets {
			t.Fatalf("%v: %d pets, want %d", tc.size, len(enc.pets), tc.pets)
		}
		for i, u := range enc.units[:len(enc.all)] {
			if u.unit != enc.all[i] {
				t.Fatalf("%v: enc.units[%d] isn't enc.all[%d]: the pets must come after the players", tc.size, i, i)
			}
		}
		for _, pet := range enc.pets {
			config, owner := enc.petConfigs[pet], &enc.petOwners[pet].Unit
			if want := math.Round(config.health * DefaultDummyDPSHealth); pet.MaxHealth() != want {
				t.Errorf("%v %s: max health %.0f, want %.0f", tc.size, pet.Label, pet.MaxHealth(), want)
			}
			if pet.PartyIndexOf() != owner.PartyIndexOf() {
				t.Errorf("%v %s: party %d, want its owner's %d", tc.size, pet.Label, pet.PartyIndexOf(), owner.PartyIndexOf())
			}
			if !pet.IsHealerRaidPet() || owner.IsHealerRaidPet() {
				t.Errorf("%v %s: IsHealerRaidPet wrong", tc.size, pet.Label)
			}
			if config.melee && !sim.Raid.WithinYards(enc.mainTank, pet, 8) {
				t.Errorf("%v %s: %.1f yd from the main tank, want the melee pack", tc.size, pet.Label, sim.Raid.Yards(enc.mainTank, pet))
			}
			if !config.melee && sim.Raid.Yards(owner, pet) > 2.01 {
				t.Errorf("%v %s: %.1f yd from its owner, want 2", tc.size, pet.Label, sim.Raid.Yards(owner, pet))
			}
		}

		// A hurt pet isn't a healer's pick.
		pet := enc.pets[0]
		pet.RemoveHealth(sim, pet.MaxHealth()*0.9)
		caster := enc.ranged[0]
		if got := caster.MostHurtUnit(); got != enc.mainTank {
			t.Errorf("%v: most hurt with only a pet hurt is %s, want the main tank", tc.size, got.Label)
		}
		if got := caster.HurtUnitCount(1, false); got != 0 {
			t.Errorf("%v: hurt count %d with only a pet hurt, want 0", tc.size, got)
		}
		if got := enc.mainTank.NearbyHurtCount(HealerClusterRadius, 1); got != 0 {
			t.Errorf("%v: nearby hurt count %d with only a pet hurt, want 0", tc.size, got)
		}

		sim = NewSim(healingEncounterRequest(tc.size))
		if got := len(sim.Raid.HealingEncounter().pets); got != tc.pets {
			t.Errorf("%v: %d pets without events", tc.size, got)
		}
		noPets := healingEncounterRequest(tc.size)
		noPets.Raid.HealingEncounter.NoPets = true
		if got := len(NewSim(noPets).Raid.HealingEncounter().pets); got != 0 {
			t.Errorf("%v: %d pets with no_pets", tc.size, got)
		}
	}

	request := healingEncounterRequest(proto.HealingEncounter_RaidSize25,
		&proto.DamageEvent{Target: proto.DamageEvent_Raid, Pattern: proto.DamageEvent_Periodic, Amount: 1000, PeriodSeconds: 1},
		&proto.DamageEvent{Target: proto.DamageEvent_RandomRaid, NumTargets: 5, Pattern: proto.DamageEvent_Periodic, Amount: 500, PeriodSeconds: 1},
	)
	result := RunRaidSim(request)
	if result.ErrorResult != "" {
		t.Fatal(result.ErrorResult)
	}
	var tank, pet float64
	for _, u := range result.HealingEncounterMetrics.Units {
		switch u.Role {
		case "Tank":
			tank = u.DamageTakenPerSecond
		case "Pet":
			pet = u.DamageTakenPerSecond
		}
	}
	// Tanks only take the raid event; a pet takes a tenth of it.
	if tank <= 0 || math.Abs(pet-tank*0.1) > 1e-6*tank {
		t.Errorf("pet took %f/s, want a tenth of the tank's raid event damage %f/s", pet, tank)
	}
}
