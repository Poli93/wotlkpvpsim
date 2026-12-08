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
		{proto.HealingEncounter_RaidSize25, 2, 6, 12, 5, 1.0 / 5},
		{proto.HealingEncounter_RaidSize10, 2, 2, 3, 2, 1.0 / 3},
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

func TestHealingEncounterDamageScaleOptions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		multiplier float64
		fullDamage bool
		scale      float64
	}{
		{"default", 0, false, 1.0 / 5},
		{"multiplier", 1.5, false, 1.5 / 5},
		{"full damage", 0, true, 1},
		{"full damage and multiplier", 0.5, true, 0.5},
	} {
		request := healingEncounterRequest(proto.HealingEncounter_RaidSize25)
		request.Raid.HealingEncounter.DamageMultiplier = tc.multiplier
		request.Raid.HealingEncounter.FullDamage = tc.fullDamage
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
	result := RunRaidSim(request)
	if result.ErrorResult != "" {
		t.Fatal(result.ErrorResult)
	}
	metrics := result.HealingEncounterMetrics
	if metrics == nil {
		t.Fatal("no healing encounter metrics")
	}
	if len(metrics.Units) != 7 {
		t.Fatalf("%d units, want 7 dummies", len(metrics.Units))
	}
	// The one-shot kills everyone once. Nobody heals the main tank back up, so its swings at 1 health
	// after that don't count again.
	if got := metrics.Deaths.Avg; got != 7 {
		t.Errorf("deaths %f, want 7", got)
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
	// 59 or 60 hits a fight on 3 random non-tanks, scaled to 1 of 5 healers.
	perSecond := 3 * 500.0 / 5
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
