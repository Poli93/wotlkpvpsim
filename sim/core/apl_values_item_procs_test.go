package core

import (
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// A big attack power proc, a small one, a haste proc with a shorter cooldown and an agility proc without a cooldown.
func setupItemProcs(t *testing.T) (*Simulation, *APLRotation, map[string]*Aura) {
	sim := SetupFakeSim()
	character := sim.Raid.Parties[0].Players[0].GetCharacter()
	auras := map[string]*Aura{}
	for i, proc := range []struct {
		name  string
		bonus stats.Stats
		icd   time.Duration
	}{
		{"big", stats.Stats{stats.AttackPower: 1400, stats.RangedAttackPower: 1400}, time.Second * 45},
		{"small", stats.Stats{stats.AttackPower: 480, stats.RangedAttackPower: 480}, time.Second * 60},
		{"haste", stats.Stats{stats.MeleeHaste: 250}, time.Second * 35},
		{"no icd", stats.Stats{stats.Agility: 700}, 0},
	} {
		aura := character.NewTemporaryStatsAura("Test proc "+proc.name, ActionID{SpellID: int32(900000 + i)}, proc.bonus, time.Second*15)
		if proc.icd != 0 {
			aura.Icd = &Cooldown{Timer: character.NewTimer(), Duration: proc.icd}
		}
		auras[proc.name] = aura
	}
	return sim, &APLRotation{unit: &character.Unit}, auras
}

func TestItemStatProcValues(t *testing.T) {
	sim, rot, auras := setupItemProcs(t)
	ap, agi, haste, none := int32(stats.AttackPower), int32(stats.Agility), int32(stats.MeleeHaste), int32(-1)

	type filter struct {
		stat1, stat2     int32
		minIcd, minBonus float64
	}
	active := func(f filter) bool {
		return rot.newValueAnyItemStatProcsActive(&proto.APLValueAnyItemStatProcsActive{StatType1: f.stat1, StatType2: f.stat2, StatType3: none, MinIcdSeconds: f.minIcd, MinBonus: f.minBonus}).GetBool(sim)
	}
	next := func(f filter) time.Duration {
		return rot.newValueItemProcsMinRemainingICD(&proto.APLValueItemProcsMinRemainingICD{StatType1: f.stat1, StatType2: f.stat2, StatType3: none, MinIcdSeconds: f.minIcd, MinBonus: f.minBonus}).GetDuration(sim)
	}
	check := func(step string, f filter, expectActive bool, expectNext time.Duration) {
		t.Helper()
		if got := active(f); got != expectActive {
			t.Errorf("%s: expected active %v but was %v", step, expectActive, got)
		}
		if got := next(f); got != expectNext {
			t.Errorf("%s: expected next proc in %s but was %s", step, expectNext, got)
		}
	}
	proc := func(name string) {
		auras[name].Icd.Use(sim)
		auras[name].Activate(sim)
	}

	bigOnly := filter{ap, none, 0, 300}
	check("nothing up", bigOnly, false, 0)
	check("no agility proc has a cooldown", filter{agi, none, 0, 0}, false, NeverExpires)
	check("no stat matches", filter{int32(stats.SpellPower), none, 0, 0}, false, NeverExpires)

	proc("small")
	check("small proc up, only big ones count", bigOnly, false, 0)
	check("small proc up, every size counts", filter{ap, none, 0, 0}, true, 0)
	check("attack power counts for half", filter{ap, none, 0, 240}, true, 0)
	check("attack power counts for half, just above", filter{ap, none, 0, 241}, false, 0)

	proc("big")
	check("big proc up", bigOnly, true, time.Second*45)
	check("the soonest proc counts", filter{ap, none, 0, 0}, true, time.Second*45)
	check("cooldown too short", filter{ap, none, 50, 0}, true, time.Second*60)

	proc("haste")
	check("either stat", filter{ap, haste, 0, 0}, true, time.Second*35)
	check("haste filtered by cooldown", filter{ap, haste, 40, 0}, true, time.Second*45)

	auras["big"].Deactivate(sim)
	sim.CurrentTime += time.Second * 20
	check("20s later", bigOnly, false, time.Second*25)
}

// A proc on a swapped-out weapon can't happen, but its buff still counts while it lasts.
func TestItemStatProcsSwappedOut(t *testing.T) {
	sim, rot, auras := setupItemProcs(t)
	source := auras["haste"].Unit.RegisterAura(Aura{Label: "Test proc source", Duration: NeverExpires})
	auras["haste"].ProcSource = source

	next := rot.newValueItemProcsMinRemainingICD(&proto.APLValueItemProcsMinRemainingICD{StatType1: int32(stats.MeleeHaste), StatType2: -1, StatType3: -1})
	active := rot.newValueAnyItemStatProcsActive(&proto.APLValueAnyItemStatProcsActive{StatType1: int32(stats.MeleeHaste), StatType2: -1, StatType3: -1})
	if got := next.GetDuration(sim); got != NeverExpires {
		t.Errorf("swapped out: expected no next proc but was %s", got)
	}
	auras["haste"].Activate(sim)
	if !active.GetBool(sim) {
		t.Errorf("swapped out: the running buff should count")
	}
	source.Activate(sim)
	if got := next.GetDuration(sim); got != 0 {
		t.Errorf("equipped: expected a proc now but was %s", got)
	}
}

func TestSpellFullCooldownValue(t *testing.T) {
	sim := SetupFakeSim()
	character := sim.Raid.Parties[0].Players[0].GetCharacter()
	actionID := ActionID{SpellID: 900010}
	spell := character.RegisterSpell(SpellConfig{
		ActionID: actionID,
		Flags:    SpellFlagAPL,
		Cast:     CastConfig{CD: Cooldown{Timer: character.NewTimer(), Duration: time.Second * 75}},
	})
	rot := &APLRotation{unit: &character.Unit}
	value := rot.newValueSpellFullCooldown(&proto.APLValueSpellFullCooldown{SpellId: actionID.ToProto()})
	for _, onCooldown := range []bool{false, true} {
		if onCooldown {
			spell.CD.Use(sim)
		}
		if got := value.GetDuration(sim); got != time.Second*75 {
			t.Errorf("on cooldown %v: expected 1m15s but was %s", onCooldown, got)
		}
	}
	if rot.newValueSpellFullCooldown(&proto.APLValueSpellFullCooldown{SpellId: ActionID{SpellID: 900011}.ToProto()}) != nil {
		t.Errorf("a spell the character doesn't have should give no value")
	}
}
