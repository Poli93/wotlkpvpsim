package paladin

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

const (
	SpellFlagSecondaryJudgement = core.SpellFlagAgentReserved1
	SpellFlagPrimaryJudgement   = core.SpellFlagAgentReserved2
)

var TalentTreeSizes = [3]int{26, 26, 26}

type Paladin struct {
	core.Character

	PaladinAura proto.PaladinAura

	Talents *proto.PaladinTalents

	CurrentSeal      *core.Aura
	CurrentJudgement *core.Aura

	DivinePlea            *core.Spell
	DivineStorm           *core.Spell
	HolyWrath             *core.Spell
	Consecration          *core.Spell
	CrusaderStrike        *core.Spell
	Exorcism              *core.Spell
	HolyShield            *core.Spell
	HammerOfTheRighteous  *core.Spell
	HandOfReckoning       *core.Spell
	ShieldOfRighteousness *core.Spell
	AvengersShield        *core.Spell
	JudgementOfWisdom     *core.Spell
	JudgementOfLight      *core.Spell
	HammerOfWrath         *core.Spell
	SealOfVengeance       *core.Spell
	SealOfRighteousness   *core.Spell
	SealOfCommand         *core.Spell
	AvengingWrath         *core.Spell
	DivineProtection      *core.Spell
	SovDotSpell           *core.Spell
	HammerOfJustice       *core.Spell
	HolyLight             *core.Spell
	FlashOfLight          *core.Spell
	HolyShock             *core.Spell // 48825, casts HolyShockHeal or HolyShockDamage
	HolyShockHeal         *core.Spell
	HolyShockDamage       *core.Spell
	BeaconOfLight         *core.Spell
	SacredShield          *core.Spell
	SacredShieldAbsorb    *core.Spell
	DivineFavor           *core.Spell
	DivineIllumination    *core.Spell
	LayOnHands            *core.Spell
	SealOfWisdom          *core.Spell
	// SealOfLight         *core.Spell

	HolyShieldAura          *core.Aura
	RighteousFuryAura       *core.Aura
	DivinePleaAura          *core.Aura
	JudgementOfWisdomAura   *core.Aura
	JudgementOfLightAura    *core.Aura
	SealOfVengeanceAura     *core.Aura
	SealOfCommandAura       *core.Aura
	SealOfRighteousnessAura *core.Aura
	AvengingWrathAura       *core.Aura
	DivineProtectionAura    *core.Aura
	ForbearanceAura         *core.Aura
	VengeanceAura           *core.Aura
	SealOfWisdomAura        *core.Aura
	DivineFavorAura         *core.Aura
	DivineIlluminationAura  *core.Aura

	// SealOfLightAura         *core.Aura

	BeaconOfLightAuras core.AuraArray
	SacredShieldAuras  core.AuraArray

	// Holy state, see heals.go, holy_talents.go and holy_items.go.
	beacon          beaconOfLight
	sacredShield    sacredShieldState
	lightsGrace     lightsGrace
	infusionOfLight infusionOfLight
	illumination    illumination
	holyItems       holyItems
	// Icecrown Citadel's buff, which Sacred Shield's script adds to the absorb.
	strengthOfWrynn bool

	ArtOfWarInstantCast *core.Aura

	HoJAuras core.AuraArray

	SpiritualAttunementMetrics *core.ResourceMetrics

	HasTuralyonsOrLiadrinsBattlegear2Pc bool

	DemonAndUndeadTargetCount int32

	//rangedDistance    float64

	mutualLockoutDPAW *core.Timer

	GlyphOfHolyLightTargets int32
}

// Implemented by each Paladin spec.
type PaladinAgent interface {
	GetPaladin() *Paladin
}

func (paladin *Paladin) GetCharacter() *core.Character {
	return &paladin.Character
}

func (paladin *Paladin) HasMajorGlyph(glyph proto.PaladinMajorGlyph) bool {
	return paladin.HasGlyph(int32(glyph))
}
func (paladin *Paladin) HasMinorGlyph(glyph proto.PaladinMinorGlyph) bool {
	return paladin.HasGlyph(int32(glyph))
}

func (paladin *Paladin) GetPaladin() *Paladin {
	return paladin
}

func (paladin *Paladin) AddRaidBuffs(raidBuffs *proto.RaidBuffs) {
	paladin.strengthOfWrynn = raidBuffs.StrengthOfWrynn

	raidBuffs.DevotionAura = max(raidBuffs.DevotionAura, core.MakeTristateValue(
		paladin.PaladinAura == proto.PaladinAura_DevotionAura,
		paladin.Talents.ImprovedDevotionAura == 3))

	// Improved Devotion Aura's 6% healing received works with any of the paladin's auras
	if paladin.Talents.ImprovedDevotionAura == 3 && paladin.PaladinAura != proto.PaladinAura_NoPaladinAura {
		raidBuffs.ImprovedDevotionAura = true
	}

	if paladin.PaladinAura == proto.PaladinAura_RetributionAura {
		raidBuffs.RetributionAura = true
	}

	if paladin.Talents.SanctifiedRetribution {
		raidBuffs.SanctifiedRetribution = true
	}

	if paladin.Talents.SwiftRetribution == 3 {
		raidBuffs.SwiftRetribution = paladin.Talents.SwiftRetribution == 3 // TODO: Fix-- though having something between 0/3 and 3/3 is unlikely
	}

	// TODO: Figure out a way to just start with 1 DG cooldown available without making a redundant Spell
	//if paladin.Talents.DivineGuardian == 2 {
	//	raidBuffs.divineGuardians++
	//}
}

func (paladin *Paladin) AddPartyBuffs(_ *proto.PartyBuffs) {
}

func (paladin *Paladin) Initialize() {
	// Update auto crit multipliers now that we have the targets.
	paladin.AutoAttacks.MHConfig().CritMultiplier = paladin.MeleeCritMultiplier()

	paladin.registerSealOfVengeanceSpellAndAura()
	paladin.registerSealOfRighteousnessSpellAndAura()
	paladin.registerSealOfCommandSpellAndAura()
	paladin.registerSealOfWisdomSpellAndAura()
	// paladin.setupSealOfTheCrusader()
	// paladin.setupSealOfWisdom()
	// paladin.setupSealOfLight()
	// paladin.setupSealOfRighteousness()
	// paladin.setupJudgementRefresh()

	paladin.registerCrusaderStrikeSpell()
	paladin.registerDivineStormSpell()
	paladin.registerConsecrationSpell()
	paladin.registerHammerOfWrathSpell()
	paladin.registerHolyWrathSpell()

	paladin.registerExorcismSpell()
	paladin.registerHolyShieldSpell()
	paladin.registerHammerOfTheRighteousSpell()
	paladin.registerHandOfReckoningSpell()
	paladin.registerShieldOfRighteousnessSpell()
	paladin.registerAvengersShieldSpell()
	paladin.registerJudgements()

	paladin.registerSpiritualAttunement()
	paladin.registerDivinePleaSpell()
	paladin.registerDivineProtectionSpell()
	paladin.registerForbearanceDebuff()
	paladin.registerHammerOfJusticeSpell()

	for i := int32(0); i < paladin.Env.GetNumTargets(); i++ {
		unit := paladin.Env.GetTargetUnit(i)
		if unit.MobType == proto.MobType_MobTypeDemon || unit.MobType == proto.MobType_MobTypeUndead {
			paladin.DemonAndUndeadTargetCount += 1
		}
	}
}

// RegisterHealingSpells registers the holy spells, talents and items (see heals.go).
func (paladin *Paladin) RegisterHealingSpells() {
	paladin.libramEffects()
	paladin.registerBeaconOfLightSpell()
	paladin.registerHolyLightSpell()
	paladin.registerFlashOfLightSpell()
	paladin.registerHolyShockSpell()
	paladin.registerSacredShieldSpell()
	paladin.registerDivineFavorSpell()
	paladin.registerDivineIlluminationSpell()
	paladin.registerLayOnHandsSpell()
	paladin.registerHolyTalentProcs()
	paladin.registerHolyItems()
}

func (paladin *Paladin) Reset(_ *core.Simulation) {
	paladin.CurrentSeal = nil
	paladin.CurrentJudgement = nil
	paladin.beacon.target = nil
	paladin.sacredShield.target = nil
	paladin.sacredShield.cooldownEnd = 0
	paladin.lightsGrace.used = false
	paladin.infusionOfLight.flashUsed = false
	paladin.holyItems.holinessUsed = false
	//paladin.DistanceFromTarget = paladin.rangedDistance
}

// maybe need to add stat dependencies
func NewPaladin(character *core.Character, talentsStr string) *Paladin {
	paladin := &Paladin{
		Character: *character,
		Talents:   &proto.PaladinTalents{},
	}
	if paladin.Class == proto.Class_ClassUnknown {
		paladin.Class = proto.Class_ClassPaladin
	}

	core.FillTalentsProto(paladin.Talents.ProtoReflect(), talentsStr, TalentTreeSizes)

	// This is used to cache its effect in talents.go
	paladin.HasTuralyonsOrLiadrinsBattlegear2Pc = paladin.HasSetBonus(ItemSetTuralyonsBattlegear, 2)

	paladin.PseudoStats.CanParry = true
	// Base dodge is unaffected by Diminishing Returns
	paladin.PseudoStats.BaseDodge += 0.034943
	paladin.PseudoStats.BaseParry += 0.05

	paladin.EnableManaBar()
	paladin.AddStatDependency(stats.Strength, stats.AttackPower, 2.0)
	paladin.AddStatDependency(stats.Agility, stats.MeleeCrit, core.CritPerAgiMaxLevel[character.Class]*core.CritRatingPerCritChance)

	// NEW SHIT
	baseAgi := paladin.GetBaseStats()[stats.Agility]
	paladin.PseudoStats.BaseAgility = baseAgi

	// Paladins get 1% dodge per 59.88023952 Agility
	const dodgePerAgility = (1.0 / 59.88023952) / 100.0
	paladin.PseudoStats.DodgePerAgility = dodgePerAgility

	// Add Base Agility's undiminished dodge directly to BaseDodge
	paladin.PseudoStats.BaseDodge += baseAgi * dodgePerAgility

	// OLD SHIT

	// Paladins get 0.0167 dodge per agi. ~1% per 59.88
	//const dodgePerAgility = (1.0 / 59.88023952) / 100.0 // 0.000167
	//const BaseAgility = 0
	//const agiToRating = (1.0 / 59.88023952) * core.DodgeRatingPerDodgeChance

	//baseAgi := paladin.GetBaseStats()[stats.Agility]

	//paladin.PseudoStats.BaseDodge += baseAgi * dodgePerAgility

	// how much Rating to exempt from DR
	//paladin.Unit.PseudoStatsDodgeRatingExempt = baseAgi * agiToRating

	//paladin.AddStatDependency(stats.Agility, stats.Dodge, agiToRating)

	// Paladins get more melee haste from haste than other classes
	paladin.PseudoStats.MeleeHasteRatingPerHastePercent /= 1.3

	// Paladins get 1 block value per 2 str
	//paladin.AddStatDependency(stats.Strength, stats.BlockValue, .5)
	// hackfix in the meantime to force (-20/2) reduction in block value for Humans
	paladin.AddStatDependency(stats.Strength, stats.BlockValue, 0.5)
	baseStr := 20.0
	//RaceAgi := 90.0
	switch paladin.Race {
	case proto.Race_RaceHuman:
		baseStr = 20
	case proto.Race_RaceDwarf:
		baseStr = 22
		//RaceAgi -= 4
	case proto.Race_RaceNightElf:
		baseStr = 17
		//RaceAgi += 4
	case proto.Race_RaceGnome:
		baseStr = 15
		//RaceAgi += 2
	case proto.Race_RaceOrc:
		baseStr = 23
		//RaceAgi -= 3
	case proto.Race_RaceUndead:
		baseStr = 19
		//RaceAgi -= 2
	case proto.Race_RaceTauren:
		baseStr = 25
		//RaceAgi -= 4
	case proto.Race_RaceTroll:
		baseStr = 21
		//RaceAgi += 2
	}

	paladin.AddStat(stats.BlockValue, -0.5*baseStr)
	//paladin.PseudoStatsDodgeRatingExempt = RaceAgi * (1.0/59.88) * core.DodgeRatingPerDodgeChance

	// Bonus Armor and Armor are treated identically for Paladins
	paladin.AddStatDependency(stats.BonusArmor, stats.Armor, 1)

	paladin.GlyphOfHolyLightTargets = 5

	return paladin
}

// Shared 30sec cooldown for Divine Protection and Avenging Wrath
func (paladin *Paladin) GetMutualLockoutDPAW() *core.Timer {
	return paladin.Character.GetOrInitTimer(&paladin.mutualLockoutDPAW)
}
