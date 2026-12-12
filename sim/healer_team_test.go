package sim

import (
	"fmt"
	"testing"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// The healer team the UI puts around a healer (ui/core/healer_roster.ts), built here from the healer suites'
// settings and default APLs, in P4 gear.
func teamHealer(name string, spec proto.Spec) *proto.Player {
	return teamHealerAt(name, spec, 4)
}

// teamHealerAt is a team healer in the spec's preset gear for a content phase (0 = pre-raid).
func teamHealerAt(name string, spec proto.Spec, phase int) *proto.Player {
	gear := func(dir string, suffix string) *proto.EquipmentSpec {
		file := fmt.Sprintf("p%d%s", phase, suffix)
		if phase == 0 {
			file = "preraid" + suffix
		}
		return core.GetGearSet("../ui/"+dir+"/gear_sets", file).GearSet
	}
	player := &proto.Player{
		Name:     name,
		Consumes: &proto.Consumes{Flask: proto.Flask_FlaskOfTheFrostWyrm, Food: proto.Food_FoodFishFeast, DefaultPotion: proto.Potions_RunicManaPotion},
		// The healer pages' individual buffs: Kings, Wisdom and Replenishment.
		Buffs: &proto.IndividualBuffs{BlessingOfKings: true, BlessingOfWisdom: proto.TristateEffect_TristateEffectImproved, VampiricTouch: true},
	}
	switch spec {
	case proto.Spec_SpecHolyPaladin:
		player.Class, player.Race = proto.Class_ClassPaladin, proto.Race_RaceBloodElf
		player.Equipment = gear("holy_paladin", "")
		player.TalentsString = "50350151020013053100515221-50023131203"
		// the Holy Paladin page's default glyphs
		player.Glyphs = &proto.Glyphs{
			Major1: int32(proto.PaladinMajorGlyph_GlyphOfHolyLight),
			Major2: int32(proto.PaladinMajorGlyph_GlyphOfSealOfWisdom),
			Major3: int32(proto.PaladinMajorGlyph_GlyphOfBeaconOfLight),
		}
		player.Spec = &proto.Player_HolyPaladin{HolyPaladin: &proto.HolyPaladin{Options: &proto.HolyPaladin_Options{
			Aura: proto.PaladinAura_DevotionAura,
		}}}
		player.Rotation = core.GetAplRotation("../ui/holy_paladin/apls", "default").Rotation
	case proto.Spec_SpecRestorationShaman:
		player.Class, player.Race = proto.Class_ClassShaman, proto.Race_RaceTroll
		player.Equipment = gear("restoration_shaman", "")
		player.TalentsString = "-3020503-50005331335310501122331251"
		player.Glyphs = &proto.Glyphs{
			Major1: int32(proto.ShamanMajorGlyph_GlyphOfChainHeal),
			Major2: int32(proto.ShamanMajorGlyph_GlyphOfEarthShield),
			Major3: int32(proto.ShamanMajorGlyph_GlyphOfEarthlivingWeapon),
		}
		player.Spec = &proto.Player_RestorationShaman{RestorationShaman: &proto.RestorationShaman{Options: &proto.RestorationShaman_Options{
			Shield: proto.ShamanShield_WaterShield,
		}}}
		player.Rotation = core.GetAplRotation("../ui/restoration_shaman/apls", "default").Rotation
	case proto.Spec_SpecHealingPriest:
		player.Class, player.Race = proto.Class_ClassPriest, proto.Race_RaceUndead
		player.Equipment = gear("healing_priest", "_disc")
		player.TalentsString = "0503203130300512301313231251-2351010303"
		player.Glyphs = &proto.Glyphs{
			Major1: int32(proto.PriestMajorGlyph_GlyphOfPowerWordShield),
			Major2: int32(proto.PriestMajorGlyph_GlyphOfFlashHeal),
			Major3: int32(proto.PriestMajorGlyph_GlyphOfPenance),
		}
		player.Spec = &proto.Player_HealingPriest{HealingPriest: &proto.HealingPriest{Options: &proto.HealingPriest_Options{
			UseInnerFire: true, UseShadowfiend: true, RapturesPerMinute: 5,
		}}}
		player.Rotation = core.GetAplRotation("../ui/healing_priest/apls", "disc").Rotation
	case proto.Spec_SpecRestorationDruid:
		player.Class, player.Race = proto.Class_ClassDruid, proto.Race_RaceTauren
		player.Equipment = gear("restoration_druid", "")
		player.TalentsString = "05320031103--230023312131502331050313051"
		player.Glyphs = &proto.Glyphs{
			Major1: int32(proto.DruidMajorGlyph_GlyphOfWildGrowth),
			Major2: int32(proto.DruidMajorGlyph_GlyphOfSwiftmend),
			Major3: int32(proto.DruidMajorGlyph_GlyphOfNourish),
		}
		player.Spec = &proto.Player_RestorationDruid{RestorationDruid: &proto.RestorationDruid{Options: &proto.RestorationDruid_Options{
			InnervateTarget: &proto.UnitReference{}, // the druid page's default: no Innervate
		}}}
		player.Rotation = core.GetAplRotation("../ui/restoration_druid/apls", "default").Rotation
	}
	return player
}

// useSizeRotations gives each healer the rotation for the raid size, as the healer pages' Auto rotation does: 10-man
// healers cover the tanks and the raid, 25-man ones keep to their assignment.
func useSizeRotations(size proto.HealingEncounter_RaidSize, players ...*proto.Player) {
	tenMan := size == proto.HealingEncounter_RaidSize10
	for _, player := range players {
		dir, ten, twentyFive := "", "", ""
		switch player.Class {
		case proto.Class_ClassPaladin:
			dir, ten, twentyFive = "holy_paladin", "default", "raid25"
		case proto.Class_ClassShaman:
			dir, ten, twentyFive = "restoration_shaman", "default", "raid25"
		case proto.Class_ClassPriest:
			dir, ten, twentyFive = "healing_priest", "disc", "disc25"
		case proto.Class_ClassDruid:
			dir, ten, twentyFive = "restoration_druid", "default", "raid25"
		default:
			continue
		}
		name := twentyFive
		if tenMan {
			name = ten
		}
		player.Rotation = core.GetAplRotation("../ui/"+dir+"/apls", name).Rotation
	}
}

func runHealerTeam(t *testing.T, size proto.HealingEncounter_RaidSize, player *proto.Player, coHealers []*proto.Player) *proto.RaidSimResult {
	useSizeRotations(size, append([]*proto.Player{player}, coHealers...)...)
	raid := core.SinglePlayerRaidProto(player, &proto.PartyBuffs{ManaTideTotems: 1}, &proto.RaidBuffs{
		GiftOfTheWild:      proto.TristateEffect_TristateEffectImproved,
		PowerWordFortitude: proto.TristateEffect_TristateEffectImproved,
		ArcaneBrilliance:   true,
		DivineSpirit:       true,
		Bloodlust:          true,
	}, &proto.Debuffs{})
	raid.HealingEncounter = core.MixedHealingEncounter(size, 4)
	raid.CoHealers = coHealers
	result := core.RunRaidSim(&proto.RaidSimRequest{
		Raid:       raid,
		Encounter:  STEncounter,
		SimOptions: &proto.SimOptions{Iterations: 20, RandomSeed: 4242, IsTest: true},
	})
	if result.ErrorResult != "" {
		t.Fatal(result.ErrorResult)
	}
	return result
}

// Every co-healer gets a healer slot, the player keeps theirs, and the whole team heals.
func TestHealerTeam25(t *testing.T) {
	player := teamHealer("Player", proto.Spec_SpecHolyPaladin)
	coHealers := []*proto.Player{
		teamHealer("Paladin 2", proto.Spec_SpecHolyPaladin),
		teamHealer("Shaman", proto.Spec_SpecRestorationShaman),
		teamHealer("Disc", proto.Spec_SpecHealingPriest),
		teamHealer("Druid", proto.Spec_SpecRestorationDruid),
	}
	result := runHealerTeam(t, proto.HealingEncounter_RaidSize25, player, coHealers)

	parties := result.RaidMetrics.Parties
	if len(parties) != 5 {
		t.Fatalf("parties = %d, want 5", len(parties))
	}
	want := []string{"Player", "Paladin 2", "Shaman", "Disc", "Druid"}
	for i, name := range want {
		healer := parties[i].Players[0]
		if healer.Name != name {
			t.Errorf("party %d slot 0 = %q, want %q", i+1, healer.Name, name)
		}
		if healer.Hps.Avg < 1000 {
			t.Errorf("%s HPS = %.0f, want a healer that heals", healer.Name, healer.Hps.Avg)
		}
	}
	units := 0
	for _, party := range parties {
		units += len(party.Players)
	}
	if units != 25 {
		t.Errorf("raid units = %d, want 25", units)
	}
}

// 10-man: a druid player takes the shaman's place; the co-healers fill the second party's healer slots.
func TestHealerTeam10(t *testing.T) {
	// 10-man is a tank healer and a raid healer: a druid player raid heals beside the paladin.
	player := teamHealer("Player", proto.Spec_SpecRestorationDruid)
	coHealers := []*proto.Player{
		teamHealer("Paladin", proto.Spec_SpecHolyPaladin),
	}
	result := runHealerTeam(t, proto.HealingEncounter_RaidSize10, player, coHealers)

	parties := result.RaidMetrics.Parties
	if len(parties) != 2 {
		t.Fatalf("parties = %d, want 2", len(parties))
	}
	got := []string{parties[0].Players[0].Name, parties[1].Players[0].Name}
	want := []string{"Player", "Paladin"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("healer %d = %q, want %q", i+1, got[i], want[i])
		}
	}
	for i, party := range parties {
		if len(party.Players) != 5 {
			t.Errorf("party %d has %d units, want 5", i+1, len(party.Players))
		}
	}
}

// The raid takes the same damage alone or with the team (empty healer slots don't scale it), the co-healer takes a
// share of the healing, and two healers lose fewer raid members than one.
func TestHealerTeamSharesHealing(t *testing.T) {
	alone := runHealerTeam(t, proto.HealingEncounter_RaidSize10, teamHealer("Player", proto.Spec_SpecHolyPaladin), nil)
	team := runHealerTeam(t, proto.HealingEncounter_RaidSize10, teamHealer("Player", proto.Spec_SpecHolyPaladin), []*proto.Player{
		teamHealer("Disc", proto.Spec_SpecHealingPriest),
	})
	aloneHps := alone.RaidMetrics.Parties[0].Players[0].Hps.Avg
	teamHps := team.RaidMetrics.Parties[0].Players[0].Hps.Avg
	aloneDtps := alone.HealingEncounterMetrics.DamageTaken.Avg
	teamDtps := team.HealingEncounterMetrics.DamageTaken.Avg
	if r := teamDtps / aloneDtps; r < 0.95 || r > 1.05 {
		t.Errorf("raid DTPS with the team = %.0f, alone = %.0f: want the same raid damage (x%.2f)", teamDtps, aloneDtps, r)
	}
	if coHps := team.RaidMetrics.Parties[1].Players[0].Hps.Avg; coHps <= 0 {
		t.Errorf("co-healer HPS = %.0f, want a share of the healing", coHps)
	}
	if aloneDeaths, teamDeaths := alone.HealingEncounterMetrics.Deaths.Avg, team.HealingEncounterMetrics.Deaths.Avg; teamDeaths >= aloneDeaths {
		t.Errorf("deaths with the team %.2f, alone %.2f: want fewer with two healers", teamDeaths, aloneDeaths)
	}
	t.Logf("player HPS alone %.0f, with the team %.0f; deaths alone %.2f, with the team %.2f",
		aloneHps, teamHps, alone.HealingEncounterMetrics.Deaths.Avg, team.HealingEncounterMetrics.Deaths.Avg)
}
