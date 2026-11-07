package warrior

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

var TalentTreeSizes = [3]int{31, 27, 27}

type WarriorInputs struct {
	StanceSnapshot bool
	// When true, disables the Heroic Strike / Cleave off-hand "special miss"
	// mechanic. See heroic_strike_cleave.go for details.
	DisableHSOffhandMissBug bool
	// Average uptime (0-1) of the Enrage talent buff, supplied manually since
	// the warrior taking damage isn't modeled.
	EnrageUptime float64
	// When true (the default, from proto disable_deep_wounds_munch_vomit = false), use the Warmane DW model
	// (batch-step read, delayed write, munch + vomit). When false, DW applies instantly on crit with plain
	// rollover -- no delay, munch, or vomit. See deep_wounds.go.
	EnableDeepWoundsMunchVomit bool
	// Tunables for that model (UI "Other" section); nil / zero fields = built-in defaults.
	DeepWoundsMechanism *proto.DeepWoundsMechanism
}

const (
	SpellFlagBloodsurge  = core.SpellFlagAgentReserved1
	SpellFlagWhirlwindOH = core.SpellFlagAgentReserved2
	ArmsTree             = 0
	FuryTree             = 1
	ProtTree             = 2
)

type Warrior struct {
	core.Character

	Talents *proto.WarriorTalents

	WarriorInputs

	// Current state
	Stance                      Stance
	RendValidUntil              time.Duration
	BloodsurgeValidUntil        time.Duration
	revengeProcAura             *core.Aura
	Ymirjar4pcProcAura          *core.Aura
	Ymirjar4pcBloodsurgeAura    *core.Aura
	Ymirjar4pcSuddenDeathAura   *core.Aura
	Ymirjar4pcSlamHiddenAura    *core.Aura
	Ymirjar4pcExecuteHiddenAura *core.Aura

	// Reaction time values
	reactionTime       time.Duration
	lastBloodsurgeProc time.Duration
	lastOverpowerProc  time.Duration
	LastAMTick         time.Duration

	// Warmane Deep Wounds model state (deep_wounds.go, deep_wounds_warmane.go).
	dw           dwConfig        // resolved timings: defaults + UI overrides (resolveDWConfig)
	dwCritSeq    int64           // crit order within the iteration; the last write of an update wins
	dwBatchPhase time.Duration   // random phase of the batch clock this iteration
	dwSteps      []time.Duration // generated batch-clock steps (drifting clock), see dwNextStep
	dwQueues     []dwTargetQueue // per-target pending writes

	BattleShout     *core.Spell
	CommandingShout *core.Spell
	BattleStance    *core.Spell
	DefensiveStance *core.Spell
	BerserkerStance *core.Spell

	BerserkerRage        *core.Spell
	Bloodthirst          *core.Spell
	DemoralizingShout    *core.Spell
	Hamstring            *core.Spell
	Devastate            *core.Spell
	Execute              *core.Spell
	MortalStrike         *core.Spell
	Overpower            *core.Spell
	Rend                 *core.Spell
	Retaliation          *core.Spell
	Recklessness         *core.Spell
	Intercept            *core.Spell
	Charge               *core.Spell
	Revenge              *core.Spell
	ShieldBlock          *core.Spell
	ShieldSlam           *core.Spell
	Slam                 *core.Spell
	SunderArmor          *core.Spell
	SunderArmorDevastate *core.Spell
	ThunderClap          *core.Spell
	Whirlwind            *core.Spell
	WhirlwindOH          *core.Spell
	DeepWounds           *core.Spell
	Shockwave            *core.Spell
	ConcussionBlow       *core.Spell
	Bladestorm           *core.Spell
	BladestormOH         *core.Spell

	// Item swap support (item_swap.go): weapon-dependent talent state, so a swap can update it.
	weaponSpecMultiplier float64          // physical damage multiplier applied from TG / 1H / 2H spec
	poleaxeMH, poleaxeOH bool             // weapon types Poleaxe Specialization is currently applied for
	swordSpecMask        core.ProcMask    // hands Sword Specialization can currently proc from
	swordSpecSpell       *core.Spell      // the extra swing Sword Specialization procs (a MH auto copy)
	handCritSpells       [3][]*core.Spell // spells whose crit multiplier came from critMultiplier(hand)
	pendingCritHand      hand             // last critMultiplier(hand) call, matched in OnSpellRegistered
	pendingCritValue     float64

	HeroicStrike       *core.Spell
	Cleave             *core.Spell
	curQueueAura       *core.Aura
	curQueuedAutoSpell *core.Spell

	OverpowerAura *core.Aura

	BattleStanceAura    *core.Aura
	DefensiveStanceAura *core.Aura
	BerserkerStanceAura *core.Aura

	BloodsurgeAura  *core.Aura
	SuddenDeathAura *core.Aura
	ShieldBlockAura *core.Aura
	EnrageAura      *core.Aura

	DemoralizingShoutAuras core.AuraArray
	ChargeAuras            core.AuraArray
	HamstringAuras         core.AuraArray
	InterceptAuras         core.AuraArray
	SunderArmorAuras       core.AuraArray
	ThunderClapAuras       core.AuraArray
}

func (warrior *Warrior) GetCharacter() *core.Character {
	return &warrior.Character
}

func (warrior *Warrior) AddRaidBuffs(raidBuffs *proto.RaidBuffs) {
	if warrior.Talents.Rampage {
		raidBuffs.Rampage = true
		warrior.Env.Raid.RegisterRampageProvider(&warrior.Unit)
	}
}

func (warrior *Warrior) AddPartyBuffs(_ *proto.PartyBuffs) {
}

func (warrior *Warrior) Initialize() {
	warrior.AutoAttacks.MHConfig().CritMultiplier = warrior.autoCritMultiplier(mh)
	warrior.AutoAttacks.OHConfig().CritMultiplier = warrior.autoCritMultiplier(oh)

	primaryTimer := warrior.NewTimer()
	overpowerRevengeTimer := warrior.NewTimer()

	warrior.reactionTime = time.Millisecond * 500

	warrior.registerShouts()
	warrior.registerStances()
	warrior.registerBerserkerRageSpell()
	warrior.registerBloodthirstSpell(primaryTimer)
	warrior.registerCleaveSpell()
	warrior.registerDemoralizingShoutSpell()
	warrior.registerDevastateSpell()
	warrior.registerExecuteSpell()
	warrior.registerHeroicStrikeSpell()
	warrior.registerMortalStrikeSpell(primaryTimer)
	warrior.registerOverpowerSpell(overpowerRevengeTimer)
	warrior.registerRevengeSpell(overpowerRevengeTimer)
	warrior.registerShieldSlamSpell()
	warrior.registerSlamSpell()
	warrior.registerThunderClapSpell()
	warrior.registerWhirlwindSpell()
	warrior.registerShockwaveSpell()
	warrior.registerConcussionBlowSpell()
	warrior.RegisterHeroicThrow()
	warrior.RegisterRendSpell()
	warrior.registerHamstringSpell()
	warrior.registerInterceptSpell()
	warrior.registerChargeSpell()

	warrior.SunderArmor = warrior.newSunderArmorSpell(false)
	warrior.SunderArmorDevastate = warrior.newSunderArmorSpell(true)

	warrior.registerBloodrageCD()
	//warrior.registerRecklessnessCD()
}

func (warrior *Warrior) Reset(_ *core.Simulation) {
	warrior.RendValidUntil = 0
	warrior.curQueueAura = nil
	warrior.curQueuedAutoSpell = nil
}

func NewWarrior(character *core.Character, talents string, inputs WarriorInputs) *Warrior {
	warrior := &Warrior{
		Character:     *character,
		Talents:       &proto.WarriorTalents{},
		WarriorInputs: inputs,
	}
	core.FillTalentsProto(warrior.Talents.ProtoReflect(), talents, TalentTreeSizes)

	warrior.PseudoStats.CanParry = true

	warrior.AddStatDependency(stats.Agility, stats.MeleeCrit, core.CritPerAgiMaxLevel[character.Class]*core.CritRatingPerCritChance)
	//warrior.AddStatDependency(stats.Agility, stats.Dodge, core.DodgeRatingPerDodgeChance/84.746)

	// Base dodge unaffected by Diminishing Returns
	warrior.PseudoStats.BaseDodge += 0.03664
	warrior.PseudoStats.BaseParry += 0.05

	// Warriors get 0.0118 dodge per agi. ~1% per 84.74
	const dodgePerAgility = (1.0 / 84.74576271) / 100.0
	const agiToRating = (1.0 / 84.74576271) * core.DodgeRatingPerDodgeChance

	baseAgi := warrior.GetBaseStats()[stats.Agility]

	warrior.PseudoStats.BaseDodge += baseAgi * dodgePerAgility

	// how much Rating to exempt from DR
	warrior.Unit.PseudoStatsDodgeRatingExempt = baseAgi * agiToRating

	warrior.AddStatDependency(stats.Agility, stats.Dodge, agiToRating)

	warrior.AddStatDependency(stats.Strength, stats.AttackPower, 2)

	warrior.trackHandCritSpells()
	warrior.AddStatDependency(stats.Strength, stats.BlockValue, .5) // 50% block from str
	baseStr := 20.0
	switch warrior.Race {
	case proto.Race_RaceHuman:
		baseStr = 20
	case proto.Race_RaceDwarf:
		baseStr = 22
	case proto.Race_RaceNightElf:
		baseStr = 17
	case proto.Race_RaceGnome:
		baseStr = 15
	case proto.Race_RaceOrc:
		baseStr = 23
	case proto.Race_RaceUndead:
		baseStr = 19
	case proto.Race_RaceTauren:
		baseStr = 25
	case proto.Race_RaceTroll:
		baseStr = 21
	}

	warrior.AddStat(stats.BlockValue, -0.5*baseStr) // hackfix to deduce blackValue from racial
	warrior.AddStatDependency(stats.BonusArmor, stats.Armor, 1)

	return warrior
}

type hand int8

const (
	none hand = 0
	mh   hand = 1
	oh   hand = 2
)

func (warrior *Warrior) autoCritMultiplier(hand hand) float64 {
	return warrior.MeleeCritMultiplier(primary(warrior, hand), 0)
}

func primary(warrior *Warrior, hand hand) float64 {
	if warrior.Talents.PoleaxeSpecialization > 0 {
		if (hand == mh && isPoleaxe(warrior.MainHand())) || (hand == oh && isPoleaxe(warrior.OffHand())) {
			return 1 + 0.01*float64(warrior.Talents.PoleaxeSpecialization)
		}
	}
	return 1
}

func isPoleaxe(weapon *core.Item) bool {
	return weapon.WeaponType == proto.WeaponType_WeaponTypeAxe || weapon.WeaponType == proto.WeaponType_WeaponTypePolearm
}

func (warrior *Warrior) critMultiplier(hand hand) float64 {
	value := warrior.handCritMultiplier(hand)
	// Remember which hand this spell's crit multiplier depends on (see trackHandCritSpells).
	warrior.pendingCritHand = hand
	warrior.pendingCritValue = value
	return value
}

func (warrior *Warrior) handCritMultiplier(hand hand) float64 {
	return warrior.MeleeCritMultiplier(primary(warrior, hand), 0.1*float64(warrior.Talents.Impale))
}

func (warrior *Warrior) HasMajorGlyph(glyph proto.WarriorMajorGlyph) bool {
	return warrior.HasGlyph(int32(glyph))
}

func (warrior *Warrior) HasMinorGlyph(glyph proto.WarriorMinorGlyph) bool {
	return warrior.HasGlyph(int32(glyph))
}

func (warrior *Warrior) intensifyRageCooldown(baseCd time.Duration) time.Duration {
	baseCd /= 100
	return []time.Duration{baseCd * 100, baseCd * 89, baseCd * 78, baseCd * 67}[warrior.Talents.IntensifyRage]
}

// Agent is a generic way to access underlying warrior on any of the agents.
type WarriorAgent interface {
	GetWarrior() *Warrior
}
