package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

const (
	SpellFlagNaturesGrace = core.SpellFlagAgentReserved1
	SpellFlagOmenTrigger  = core.SpellFlagAgentReserved2
)

var TalentTreeSizes = [3]int{28, 30, 27}

type Druid struct {
	core.Character
	SelfBuffs
	Talents *proto.DruidTalents

	StartingForm DruidForm

	RebirthUsed              bool
	RebirthTiming            float64
	InFlightPredatoryStrikes int32
	PredatoryStrikesApplier  func(sim *core.Simulation, numPoints int32)
	AssumeBleedActive        bool
	BearWeaveType            proto.FeralDruid_Rotation_BearweaveType
	IdolWeaveActive          bool
	FlowerWeaveActive        bool
	FlowerWeaveStopAttack    bool
	// Number of targets to assume hit by Gift of the Wild when computing its
	// Omen of Clarity proc chance. Defaults to 30 (25-man raid + pets).
	GiftOfTheWildTargets int32

	// Proc buffs of every registered idol, tagged with their idol, so a new idol proc
	// can replace another idol's still-running proc (see registerIdolProc).
	idolProcAuras []idolProcAura

	ReplaceBearMHFunc core.ReplaceMHSwing

	Barkskin             *DruidSpell
	Berserk              *DruidSpell
	DemoralizingRoar     *DruidSpell
	Enrage               *DruidSpell
	FaerieFire           *DruidSpell
	FerociousBite        *DruidSpell
	Maim                 *DruidSpell
	Pounce               *DruidSpell
	ForceOfNature        *DruidSpell
	FrenziedRegeneration *DruidSpell
	Hurricane            *DruidSpell
	HurricaneTickSpell   *DruidSpell
	InsectSwarm          *DruidSpell
	GiftOfTheWild        *DruidSpell
	NaturesGrasp         *DruidSpell
	Lacerate             *DruidSpell
	Languish             *DruidSpell
	MangleBear           *DruidSpell
	MangleCat            *DruidSpell
	Maul                 *DruidSpell
	MaulQueueSpell       *DruidSpell
	Moonfire             *DruidSpell
	Rebirth              *DruidSpell
	Rake                 *DruidSpell
	Rip                  *DruidSpell
	SavageRoar           *DruidSpell
	Shred                *DruidSpell
	Starfire             *DruidSpell
	Starfall             *DruidSpell
	StarfallSplash       *DruidSpell
	SurvivalInstincts    *DruidSpell
	SwipeBear            *DruidSpell
	SwipeCat             *DruidSpell
	TigersFury           *DruidSpell
	Typhoon              *DruidSpell
	Wrath                *DruidSpell

	// Restoration, see heals.go, lifebloom.go, wild_growth.go, tree_of_life.go, resto_talents.go, resto_items.go
	HealingTouch            *DruidSpell
	Regrowth                *DruidSpell
	Rejuvenation            *DruidSpell
	Nourish                 *DruidSpell
	Swiftmend               *DruidSpell
	Lifebloom               *DruidSpell
	LifebloomBloom          *DruidSpell
	WildGrowth              *DruidSpell
	TreeOfLife              *DruidSpell
	TreeOfLifeAura          *core.Aura
	LivingSeedHeal          *DruidSpell
	BlessingOfTheEternal    *DruidSpell
	t8RejuvenationHeal      *DruidSpell
	glyphOfRejuvenationHeal *DruidSpell
	lifeblooms              []lifebloomState
	livingSeeds             core.AuraArray
	livingSeedAmounts       []float64
	livingSeedChance        float64
	glyphHealAmount         float64
	blessingHeal            float64

	CatForm  *DruidSpell
	BearForm *DruidSpell

	BarkskinAura             *core.Aura
	BearFormAura             *core.Aura
	BerserkAura              *core.Aura
	CatFormAura              *core.Aura
	ClearcastingAura         *core.Aura
	DemoralizingRoarAuras    core.AuraArray
	EnrageAura               *core.Aura
	FaerieFireAuras          core.AuraArray
	FrenziedRegenerationAura *core.Aura
	FurorAura                *core.Aura
	FurorRank1Aura           *core.Aura
	FurorRank2Aura           *core.Aura
	FurorRank3Aura           *core.Aura
	FurorRank4Aura           *core.Aura
	FurorRank5Aura           *core.Aura
	MaulQueueAura            *core.Aura
	MoonkinT84PCAura         *core.Aura
	NaturesGraceProcAura     *core.Aura
	naturesGraceProcChance   float64
	PredatoryInstinctsAura   *core.Aura
	PredatoryStrikesProcAura *core.Aura
	SavageDefenseAura        *core.Aura
	SurvivalInstinctsAura    *core.Aura
	TigersFuryAura           *core.Aura
	SavageRoarAura           *core.Aura
	SolarEclipseProcAura     *core.Aura
	LunarEclipseProcAura     *core.Aura
	OwlkinFrenzyAura         *core.Aura

	BleedCategories core.ExclusiveCategoryArray

	PrimalPrecisionRecoveryMetrics *core.ResourceMetrics
	SavageRoarDurationTable        [6]time.Duration

	ProcOoc func(sim *core.Simulation)

	ExtendingMoonfireStacks int
	LunarICD                core.Cooldown
	SolarICD                core.Cooldown
	Treant1                 *TreantPet
	Treant2                 *TreantPet
	Treant3                 *TreantPet

	form         DruidForm
	disabledMCDs []*core.MajorCooldown
}

type SelfBuffs struct {
	InnervateTarget *proto.UnitReference
}

func (druid *Druid) GetCharacter() *core.Character {
	return &druid.Character
}

func (druid *Druid) AddRaidBuffs(raidBuffs *proto.RaidBuffs) {
	if druid.Env.Raid.IsMultiPlayer() {
		raidBuffs.GiftOfTheWild = max(raidBuffs.GiftOfTheWild, proto.TristateEffect_TristateEffectRegular)
		if druid.Talents.ImprovedMarkOfTheWild == 2 {
			raidBuffs.GiftOfTheWild = proto.TristateEffect_TristateEffectImproved
		}

		raidBuffs.Thorns = max(raidBuffs.Thorns, proto.TristateEffect_TristateEffectRegular)
		if druid.Talents.Brambles == 3 {
			raidBuffs.Thorns = proto.TristateEffect_TristateEffectImproved
		}
	}

	if druid.InForm(Moonkin) && druid.Talents.MoonkinForm {
		raidBuffs.MoonkinAura = max(raidBuffs.MoonkinAura, proto.TristateEffect_TristateEffectRegular)
		if druid.Talents.ImprovedMoonkinForm > 0 {
			// For now, we assume Improved Moonkin Form is maxed-out
			raidBuffs.MoonkinAura = proto.TristateEffect_TristateEffectImproved
		}
	}
	if druid.InForm(Cat|Bear) && druid.Talents.LeaderOfThePack {
		raidBuffs.LeaderOfThePack = max(raidBuffs.LeaderOfThePack, proto.TristateEffect_TristateEffectRegular)
		if druid.Talents.ImprovedLeaderOfThePack > 0 {
			raidBuffs.LeaderOfThePack = proto.TristateEffect_TristateEffectImproved
		}
		// Mark this druid as an actual provider so the buff can be modeled as a
		// form-dependent aura instead of a static stat (see core.applyBuffEffects).
		druid.Env.Raid.RegisterLeaderOfThePackProvider(&druid.Unit)
	}
}

func (druid *Druid) BalanceCritMultiplier() float64 {
	return druid.SpellCritMultiplier(1, 0.2*float64(druid.Talents.Vengeance))
}

func (druid *Druid) MeleeCritMultiplier(castedForm DruidForm) float64 {
	// Assumes that Predatory Instincts is a primary rather than secondary modifier for now, but this needs to confirmed!
	primaryModifier := 1.0
	if castedForm.Matches(Cat) {
		primaryModifier = []float64{1, 1.03, 1.07, 1.10}[druid.Talents.PredatoryInstincts]
	}
	return druid.Character.MeleeCritMultiplier(primaryModifier, 0)
}

func (druid *Druid) HasMajorGlyph(glyph proto.DruidMajorGlyph) bool {
	return druid.HasGlyph(int32(glyph))
}
func (druid *Druid) HasMinorGlyph(glyph proto.DruidMinorGlyph) bool {
	return druid.HasGlyph(int32(glyph))
}

func (druid *Druid) TryMaul(sim *core.Simulation, mhSwingSpell *core.Spell) *core.Spell {
	return druid.MaulReplaceMH(sim, mhSwingSpell)
}

func (druid *Druid) RegisterSpell(formMask DruidForm, config core.SpellConfig) *DruidSpell {
	prev := config.ExtraCastCondition
	prevModify := config.Cast.ModifyCast

	ds := &DruidSpell{FormMask: formMask}
	config.ExtraCastCondition = func(sim *core.Simulation, target *core.Unit) bool {
		// Check if we're in allowed form to cast
		// Allow 'humanoid' auto unshift casts
		if (ds.FormMask != Any && !druid.InForm(ds.FormMask)) && !ds.FormMask.Matches(Humanoid) {
			if sim.Log != nil {
				sim.Log("Failed cast to spell %s, wrong form", ds.ActionID)
			}
			return false
		}
		return prev == nil || prev(sim, target)
	}
	config.Cast.ModifyCast = func(sim *core.Simulation, s *core.Spell, c *core.Cast) {
		if !druid.InForm(ds.FormMask) && ds.FormMask.Matches(Humanoid) {
			druid.LeaveFormWithThreat(sim)
		}
		if prevModify != nil {
			prevModify(sim, s, c)
		}
	}

	ds.Spell = druid.Unit.RegisterSpell(config)

	return ds
}

// newSelfBuffThreat registers a metrics-only spell for a self buff proc that Warmane gives flat
// threat for, and returns a func to call on every application and refresh. Like all self buffs
// the threat is split over the mobs in combat and scaled by the current threat multiplier
// (form, Vigilance). Measured with ThreatLog 2026-11-16/17.
func (druid *Druid) newSelfBuffThreat(actionID core.ActionID, threat float64) func(sim *core.Simulation) {
	spell := druid.Unit.RegisterSpell(core.SpellConfig{
		ActionID: actionID,
		ProcMask: core.ProcMaskEmpty,
	})
	return func(sim *core.Simulation) {
		spell.ApplySplitThreat(sim, threat)
	}
}

func (druid *Druid) Initialize() {
	druid.BleedCategories = druid.GetEnemyExclusiveCategories(core.BleedEffectCategory)

	if druid.Talents.PrimalPrecision > 0 {
		druid.PrimalPrecisionRecoveryMetrics = druid.NewEnergyMetrics(core.ActionID{SpellID: 48410})
	}
	druid.registerFaerieFireSpell()
	druid.registerRebirthSpell()
	druid.registerInnervateCD()
	druid.registerFakeGotw()
	druid.registerFakeNG()
}

func (druid *Druid) RegisterBalanceSpells() {
	druid.registerHurricaneSpell()
	druid.registerInsectSwarmSpell()
	druid.registerMoonfireSpell()
	druid.registerStarfireSpell()
	druid.registerWrathSpell()
	druid.registerStarfallSpell()
	druid.registerTyphoonSpell()
	druid.registerForceOfNatureCD()
}

// RegisterRestorationSpells registers the Restoration heals. The order matters: Tree of Life and
// the talents look up the heals.
func (druid *Druid) RegisterRestorationSpells() {
	druid.registerHealingTouchSpell()
	druid.registerRegrowthSpell()
	druid.registerRejuvenationSpell()
	druid.registerNourishSpell()
	druid.registerSwiftmendSpell()
	druid.registerLifebloomSpell()
	druid.registerWildGrowthSpell()
	druid.registerRejuvenationT8()
	druid.registerTreeOfLife()
	druid.registerLivingSeed()
	druid.registerBlessingOfTheEternal()
	druid.registerRejuvenationProcs()
	druid.applyRevitalize()
}

func (druid *Druid) RegisterFeralCatSpells() {
	druid.registerBerserkCD()
	druid.registerCatFormSpell()
	druid.registerBearFormSpell()
	druid.registerEnrageSpell()
	druid.registerFerociousBiteSpell()
	druid.registerMangleBearSpell()
	druid.registerMangleCatSpell()
	druid.registerMaulSpell()
	druid.registerLacerateSpell()
	druid.registerRakeSpell()
	druid.registerRipSpell()
	druid.registerSavageRoarSpell()
	druid.registerShredSpell()
	druid.registerSwipeBearSpell()
	druid.registerSwipeCatSpell()
	druid.registerTigersFurySpell()
	druid.registerMaimSpell()
	druid.registerPounceSpell()
	druid.registerBarkskinCD()
	druid.registerSurvivalInstinctsCD()
	druid.registerWrathSpell()
}

func (druid *Druid) RegisterFeralTankSpells() {
	druid.registerBarkskinCD()
	druid.registerBerserkCD()
	druid.registerBearFormSpell()
	druid.registerDemoralizingRoarSpell()
	druid.registerEnrageSpell()
	druid.registerFrenziedRegenerationCD()
	druid.registerMangleBearSpell()
	druid.registerMaulSpell()
	druid.registerLacerateSpell()
	druid.registerRakeSpell()
	druid.registerRipSpell()
	druid.registerSavageDefensePassive()
	druid.registerSurvivalInstinctsCD()
	druid.registerSwipeBearSpell()
}

func (druid *Druid) Reset(_ *core.Simulation) {
	druid.form = druid.StartingForm
	druid.disabledMCDs = []*core.MajorCooldown{}
	druid.RebirthUsed = false
	druid.LunarICD.Timer.Reset()
	druid.SolarICD.Timer.Reset()
}

func New(char *core.Character, form DruidForm, selfBuffs SelfBuffs, talents string) *Druid {
	druid := &Druid{
		Character:    *char,
		SelfBuffs:    selfBuffs,
		Talents:      &proto.DruidTalents{},
		StartingForm: form,
		form:         form,
		// Default assumption: 25-man raid + pets. Overridden by spec options
		// (e.g. Feral's "GotW Raid Targets" setting) when provided.
		GiftOfTheWildTargets: 30,
	}
	core.FillTalentsProto(druid.Talents.ProtoReflect(), talents, TalentTreeSizes)
	druid.EnableManaBar()

	druid.AddStatDependency(stats.Strength, stats.AttackPower, 2)
	druid.AddStatDependency(stats.BonusArmor, stats.Armor, 1)
	druid.AddStatDependency(stats.Agility, stats.MeleeCrit, core.CritPerAgiMaxLevel[char.Class]*core.CritRatingPerCritChance)
	// Druid get 0.0209 dodge per agi (before dr), roughly 1 per 47.846
	druid.AddStatDependency(stats.Agility, stats.Dodge, (0.0209)*core.DodgeRatingPerDodgeChance)

	// Druids get extra melee haste
	druid.PseudoStats.MeleeHasteRatingPerHastePercent /= 1.3

	// Base dodge is unaffected by Diminishing Returns
	druid.PseudoStats.BaseDodge += 0.056097

	if druid.Talents.ForceOfNature {
		druid.Treant1 = druid.NewTreant()
		druid.Treant2 = druid.NewTreant()
		druid.Treant3 = druid.NewTreant()
	}

	return druid
}

type DruidSpell struct {
	*core.Spell
	FormMask DruidForm
}

func (ds *DruidSpell) IsReady(sim *core.Simulation) bool {
	if ds == nil {
		return false
	}
	return ds.Spell.IsReady(sim)
}

func (ds *DruidSpell) CanCast(sim *core.Simulation, target *core.Unit) bool {
	if ds == nil {
		return false
	}
	return ds.Spell.CanCast(sim, target)
}

func (ds *DruidSpell) IsEqual(s *core.Spell) bool {
	if ds == nil || s == nil {
		return false
	}
	return ds.Spell == s
}

func (druid *Druid) ApplyFinisher(sim *core.Simulation, spell *core.Spell) {
	numPoints := druid.FinisherComboPoints()
	druid.SpendComboPoints(sim, spell.ComboPointMetrics())

	if druid.PredatoryStrikesApplier != nil {
		druid.PredatoryStrikesApplier(sim, numPoints)
	}
}

// Agent is a generic way to access underlying druid on any of the agents (for example balance druid.)
type DruidAgent interface {
	GetDruid() *Druid
}
