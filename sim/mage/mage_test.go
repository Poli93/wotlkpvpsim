package mage

import (
	"testing"

	_ "github.com/wowsims/wotlk/sim/common"
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func init() {
	RegisterMage()
}

func TestArcane(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p3_arcane_horde"),
		Talents:     ArcaneTalents,
		Glyphs:      ArcaneGlyphs,
		Consumes:    FullArcaneConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Arcane", SpecOptions: PlayerOptionsArcane},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "arcane"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "arcane_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestArcanePhase1(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p1_arcane"),
		Talents:     ArcaneTalents,
		Glyphs:      ArcaneGlyphs,
		Consumes:    FullArcaneConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Arcane", SpecOptions: PlayerOptionsArcane},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "arcane"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "arcane_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestArcanePhase2(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p2_arcane"),
		Talents:     ArcaneTalents,
		Glyphs:      ArcaneGlyphs,
		Consumes:    FullArcaneConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Arcane", SpecOptions: PlayerOptionsArcane},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "arcane"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "arcane_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

// TestArcane (above) covers phase 3 (p3_arcane_horde).

func TestArcanePhase4(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p4_arcane_horde"),
		Talents:     ArcaneTalents,
		Glyphs:      ArcaneGlyphs,
		Consumes:    FullArcaneConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Arcane", SpecOptions: PlayerOptionsArcane},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "arcane"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "arcane_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestFire(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p3_fire_horde"),
		Talents:     FireTalents,
		Glyphs:      FireGlyphs,
		Consumes:    FullFireConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Fire", SpecOptions: PlayerOptionsFire},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "fire"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "fire_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestFirePhase1(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p1_fire"),
		Talents:     FireTalents,
		Glyphs:      FireGlyphs,
		Consumes:    FullFireConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Fire", SpecOptions: PlayerOptionsFire},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "fire"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "fire_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestFirePhase2(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p2_fire"),
		Talents:     FireTalents,
		Glyphs:      FireGlyphs,
		Consumes:    FullFireConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Fire", SpecOptions: PlayerOptionsFire},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "fire"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "fire_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

// TestFire (above) covers phase 3 (p3_fire_horde).

func TestFirePhase4(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p4_fire_horde"),
		Talents:     FireTalents,
		Glyphs:      FireGlyphs,
		Consumes:    FullFireConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Fire", SpecOptions: PlayerOptionsFire},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "fire"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "fire_aoe"),
			core.GetAplRotation("../../ui/mage/apls", "fire_t10"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestFirePhase5(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p5_fire_horde"),
		Talents:     FireTalents,
		Glyphs:      FireGlyphs,
		Consumes:    FullFireConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Fire", SpecOptions: PlayerOptionsFire},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "fire"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "fire_aoe"),
			core.GetAplRotation("../../ui/mage/apls", "fire_t10"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestFrostFire(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p3_ffb_horde"),
		Talents:     FrostFireTalents,
		Glyphs:      FrostFireGlyphs,
		Consumes:    FullFireConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Fire", SpecOptions: PlayerOptionsFire},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "frostfire"),

		ItemFilter: ItemFilter,
	}))
}

// Note: there is no p1_ffb gear set, so FrostFire only has phase 2-4 coverage.

func TestFrostFirePhase2(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p2_ffb"),
		Talents:     FrostFireTalents,
		Glyphs:      FrostFireGlyphs,
		Consumes:    FullFireConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Fire", SpecOptions: PlayerOptionsFire},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "frostfire"),

		ItemFilter: ItemFilter,
	}))
}

// TestFrostFire (above) covers phase 3 (p3_ffb_horde).

func TestFrostFirePhase4(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p4_ffb_horde"),
		Talents:     FrostFireTalents,
		Glyphs:      FrostFireGlyphs,
		Consumes:    FullFireConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Fire", SpecOptions: PlayerOptionsFire},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "frostfire"),

		ItemFilter: ItemFilter,
	}))
}

func TestFrost(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p3_frost_horde"),
		Talents:     FrostTalents,
		Glyphs:      FrostGlyphs,
		Consumes:    FullFrostConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Frost", SpecOptions: PlayerOptionsFrost},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "frost"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "frost_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestFrostPhase1(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p1_frost"),
		Talents:     FrostTalents,
		Glyphs:      FrostGlyphs,
		Consumes:    FullFrostConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Frost", SpecOptions: PlayerOptionsFrost},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "frost"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "frost_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

func TestFrostPhase2(t *testing.T) {
	core.RunTestSuite(t, t.Name(), core.FullCharacterTestSuiteGenerator(core.CharacterSuiteConfig{
		Class: proto.Class_ClassMage,
		Race:  proto.Race_RaceTroll,

		IndividualBuffs: FocusMagicBuffs,

		GearSet:     core.GetGearSet("../../ui/mage/gear_sets", "p2_frost"),
		Talents:     FrostTalents,
		Glyphs:      FrostGlyphs,
		Consumes:    FullFrostConsumes,
		SpecOptions: core.SpecOptionsCombo{Label: "Frost", SpecOptions: PlayerOptionsFrost},
		Rotation:    core.GetAplRotation("../../ui/mage/apls", "frost"),
		OtherRotations: []core.RotationCombo{
			core.GetAplRotation("../../ui/mage/apls", "frost_aoe"),
		},

		ItemFilter: ItemFilter,
	}))
}

// TestFrost (above) covers phase 3 (p3_frost_horde). There is no p4_frost gear set
// (frost is not a phase-4 spec), so frost has no phase-4 test.

// FocusMagicBuffs adds Focus Magic (3% spell crit) on top of the standard raid buffs. Every mage
// runs Focus Magic, and the test framework's FullIndividualBuffs omits it, which understated mage DPS.
var FocusMagicBuffs = core.FullIndividualBuffsWithFocusMagic()

var ItemFilter = core.ItemFilter{
	WeaponTypes: []proto.WeaponType{
		proto.WeaponType_WeaponTypeDagger,
		proto.WeaponType_WeaponTypeSword,
		proto.WeaponType_WeaponTypeOffHand,
		proto.WeaponType_WeaponTypeStaff,
	},
	ArmorType: proto.ArmorType_ArmorTypeCloth,
	RangedWeaponTypes: []proto.RangedWeaponType{
		proto.RangedWeaponType_RangedWeaponTypeWand,
	},
}

var ArcaneTalents = "23000513310033015032310250532-03-023303001"
var FireTalents = "23002303310003-0055030012303330053120300351"
var FrostFireTalents = "23000503110003-0055030012303331053120301351"
var FrostTalents = "23000503110003--0533030310233100030152231351"
var ArcaneGlyphs = &proto.Glyphs{
	Major1: int32(proto.MageMajorGlyph_GlyphOfArcaneBlast),
	Major2: int32(proto.MageMajorGlyph_GlyphOfArcaneMissiles),
	Major3: int32(proto.MageMajorGlyph_GlyphOfMoltenArmor),
}
var FireGlyphs = &proto.Glyphs{
	Major1: int32(proto.MageMajorGlyph_GlyphOfFireball),
	Major2: int32(proto.MageMajorGlyph_GlyphOfMoltenArmor),
	Major3: int32(proto.MageMajorGlyph_GlyphOfLivingBomb),
}
var FrostFireGlyphs = &proto.Glyphs{
	Major1: int32(proto.MageMajorGlyph_GlyphOfFrostfire),
	Major2: int32(proto.MageMajorGlyph_GlyphOfMoltenArmor),
	Major3: int32(proto.MageMajorGlyph_GlyphOfLivingBomb),
}
var FrostGlyphs = &proto.Glyphs{
	Major1: int32(proto.MageMajorGlyph_GlyphOfFrostbolt),
	Major3: int32(proto.MageMajorGlyph_GlyphOfEternalWater),
	Major2: int32(proto.MageMajorGlyph_GlyphOfMoltenArmor),
}

var PlayerOptionsFire = &proto.Player_Mage{
	Mage: &proto.Mage{
		Options: &proto.Mage_Options{
			Armor: proto.Mage_Options_MoltenArmor,
		},
	},
}

var PlayerOptionsFrost = &proto.Player_Mage{
	Mage: &proto.Mage{
		Options: &proto.Mage_Options{
			Armor: proto.Mage_Options_MageArmor,
		},
	},
}

var PlayerOptionsArcane = &proto.Player_Mage{
	Mage: &proto.Mage{
		Options: &proto.Mage_Options{
			Armor: proto.Mage_Options_MoltenArmor,
		},
	},
}

var FullFireConsumes = &proto.Consumes{
	Flask:           proto.Flask_FlaskOfTheFrostWyrm,
	Food:            proto.Food_FoodFirecrackerSalmon,
	DefaultPotion:   proto.Potions_PotionOfSpeed,
	PrepopPotion:    proto.Potions_PotionOfSpeed,     // pre-pot at -1s, matching the default UI profile
	DefaultConjured: proto.Conjured_ConjuredFlameCap, // +80 fire spell power on CD; popped via autocastOtherCooldowns
}

// Flame Cap only buffs fire-school spells, so Frost/Arcane use the same flask/food/potion without it.
var FullFrostConsumes = &proto.Consumes{
	Flask:         proto.Flask_FlaskOfTheFrostWyrm,
	Food:          proto.Food_FoodFirecrackerSalmon,
	DefaultPotion: proto.Potions_PotionOfSpeed,
}

var FullArcaneConsumes = FullFrostConsumes
