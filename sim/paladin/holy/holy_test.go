package holy

import (
	"testing"

	_ "github.com/wowsims/wotlk/sim/common" // imported to get item effects included.
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func init() {
	RegisterHolyPaladin()
}

func TestHoly(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		DistanceFromTarget: core.Ptr(0.0), // melee range (suite default is 30 yards)
		Class:              proto.Class_ClassPaladin,
		Race:               proto.Race_RaceBloodElf,
		OtherRaces:         []proto.Race{proto.Race_RaceHuman},

		GearSet:        core.GetGearSet("../../../ui/holy_paladin/gear_sets", "p1"),
		Talents:        StandardTalents,
		Glyphs:         StandardGlyphs,
		Consumes:       FullConsumes,
		SpecOptions:    core.SpecOptionsCombo{Label: "Basic", SpecOptions: BasicOptions},
		Rotation:       core.GetAplRotation("../../../ui/holy_paladin/apls", "raid25"),
		OtherRotations: []core.RotationCombo{core.GetAplRotation("../../../ui/holy_paladin/apls", "default")},

		IsHealer:         true,
		HealingEncounter: core.HealerShareHealingEncounter(core.MixedHealingEncounter(proto.HealingEncounter_RaidSize25, 1)),
		InFrontOfTarget:  true,

		ItemFilter: core.ItemFilter{
			WeaponTypes: []proto.WeaponType{
				proto.WeaponType_WeaponTypeSword,
				proto.WeaponType_WeaponTypePolearm,
				proto.WeaponType_WeaponTypeMace,
				proto.WeaponType_WeaponTypeShield,
			},
			ArmorType: proto.ArmorType_ArmorTypePlate,
			RangedWeaponTypes: []proto.RangedWeaponType{
				proto.RangedWeaponType_RangedWeaponTypeLibram,
			},
		},
	}))
}

func TestHolyPhase4(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		DistanceFromTarget: core.Ptr(0.0), // melee range (suite default is 30 yards)
		Class:              proto.Class_ClassPaladin,
		Race:               proto.Race_RaceBloodElf,
		OtherRaces:         []proto.Race{proto.Race_RaceHuman},

		GearSet:        core.GetGearSet("../../../ui/holy_paladin/gear_sets", "p4"),
		Talents:        StandardTalents,
		Glyphs:         StandardGlyphs,
		Consumes:       FullConsumes,
		SpecOptions:    core.SpecOptionsCombo{Label: "Basic", SpecOptions: BasicOptions},
		Rotation:       core.GetAplRotation("../../../ui/holy_paladin/apls", "raid25"),
		OtherRotations: []core.RotationCombo{core.GetAplRotation("../../../ui/holy_paladin/apls", "default")},

		IsHealer:         true,
		HealingEncounter: core.HealerShareHealingEncounter(core.MixedHealingEncounter(proto.HealingEncounter_RaidSize25, 4)),
		InFrontOfTarget:  true,

		ItemFilter: core.ItemFilter{
			WeaponTypes: []proto.WeaponType{
				proto.WeaponType_WeaponTypeSword,
				proto.WeaponType_WeaponTypePolearm,
				proto.WeaponType_WeaponTypeMace,
				proto.WeaponType_WeaponTypeShield,
			},
			ArmorType: proto.ArmorType_ArmorTypePlate,
			RangedWeaponTypes: []proto.RangedWeaponType{
				proto.RangedWeaponType_RangedWeaponTypeLibram,
			},
		},
	}))
}

func BenchmarkSimulate(b *testing.B) {
	rsr := &proto.RaidSimRequest{
		Raid: core.SinglePlayerRaidProto(
			&proto.Player{
				Race:          proto.Race_RaceBloodElf,
				Class:         proto.Class_ClassPaladin,
				Equipment:     core.GetGearSet("../../../ui/holy_paladin/gear_sets", "p1").GearSet,
				Consumes:      FullConsumes,
				Spec:          BasicOptions,
				TalentsString: StandardTalents,
				Glyphs:        StandardGlyphs,
				Buffs:         core.FullIndividualBuffs,
			},
			core.FullPartyBuffs,
			core.FullRaidBuffs,
			core.FullDebuffs),
		Encounter: &proto.Encounter{
			Duration: 300,
			Targets: []*proto.Target{
				core.NewDefaultTarget(),
			},
		},
		SimOptions: core.AverageDefaultSimTestOptions,
	}

	core.RaidBenchmark(b, rsr)
}

var StandardTalents = "50350151020013053100515221-50023131203"
var StandardGlyphs = &proto.Glyphs{
	Major1: int32(proto.PaladinMajorGlyph_GlyphOfHolyLight),
	Major2: int32(proto.PaladinMajorGlyph_GlyphOfSealOfWisdom),
	Major3: int32(proto.PaladinMajorGlyph_GlyphOfBeaconOfLight),
	Minor1: int32(proto.PaladinMinorGlyph_GlyphOfLayOnHands),
	Minor2: int32(proto.PaladinMinorGlyph_GlyphOfSenseUndead),
}

var defaultProtOptions = &proto.HolyPaladin_Options{
	Judgement: proto.PaladinJudgement_JudgementOfWisdom,
	Aura:      proto.PaladinAura_DevotionAura,
}

var BasicOptions = &proto.Player_HolyPaladin{
	HolyPaladin: &proto.HolyPaladin{
		Options: defaultProtOptions,
	},
}

var FullConsumes = &proto.Consumes{
	Flask:           proto.Flask_FlaskOfStoneblood,
	Food:            proto.Food_FoodDragonfinFilet,
	DefaultPotion:   proto.Potions_IndestructiblePotion,
	PrepopPotion:    proto.Potions_IndestructiblePotion,
	DefaultConjured: proto.Conjured_ConjuredDarkRune,
}
