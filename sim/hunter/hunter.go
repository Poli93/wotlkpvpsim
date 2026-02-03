package hunter

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

var TalentTreeSizes = [3]int{26, 27, 28}

const ThoridalTheStarsFuryItemID = 34334

const WeaveDelay = time.Millisecond * 150

//const WeaveDelay = time.Millisecond * time.Duration(hunter.Options.TimeToTrapWeaveMs)
// const WeaveDelay = time.Millisecond * (reactionTime * latency)

func RegisterHunter() {
	core.RegisterAgentFactory(
		proto.Player_Hunter{},
		proto.Spec_SpecHunter,
		func(character *core.Character, options *proto.Player) core.Agent {
			return NewHunter(character, options)
		},
		func(player *proto.Player, spec interface{}) {
			playerSpec, ok := spec.(*proto.Player_Hunter)
			if !ok {
				panic("Invalid spec value for Hunter!")
			}
			player.Spec = playerSpec
		},
	)
}

type Hunter struct {
	core.Character

	Talents *proto.HunterTalents
	Options *proto.Hunter_Options

	pet *HunterPet

	AmmoDPS                   float64
	AmmoDamageBonus           float64
	NormalizedAmmoDamageBonus float64

	// The most recent time at which moving could have started, for trap weaving.
	mayMoveAt time.Duration

	AspectOfTheDragonhawk *core.Spell
	AspectOfTheViper      *core.Spell

	AimedShot       *core.Spell
	ArcaneShot      *core.Spell
	BlackArrow      *core.Spell
	ChimeraShot     *core.Spell
	ExplosiveShotR4 *core.Spell
	ExplosiveShotR3 *core.Spell
	ExplosiveTrap   *core.Spell
	KillCommand     *core.Spell
	KillShot        *core.Spell
	MultiShot       *core.Spell
	RapidFire       *core.Spell
	RaptorStrike    *core.Spell
	ScorpidSting    *core.Spell
	SerpentSting    *core.Spell
	SilencingShot   *core.Spell
	ScatterShot     *core.Spell
	SteadyShot      *core.Spell
	Volley          *core.Spell

	// Fake spells to encapsulate weaving logic.
	TrapWeaveSpell *core.Spell
	//MeleeWeaveSpell *core.Spell //??
	raptorStrikeQueueAura   *core.Aura
	raptorStrikeQueuedSpell *core.Spell

	AspectOfTheDragonhawkAura *core.Aura
	AspectOfTheViperAura      *core.Aura
	ImprovedSteadyShotAura    *core.Aura
	LockAndLoadAura           *core.Aura
	RapidFireAura             *core.Aura
	ScorpidStingAuras         core.AuraArray
	TalonOfAlarAura           *core.Aura
}

func (hunter *Hunter) GetCharacter() *core.Character {
	return &hunter.Character
}

func (hunter *Hunter) HasMajorGlyph(glyph proto.HunterMajorGlyph) bool {
	return hunter.HasGlyph(int32(glyph))
}
func (hunter *Hunter) HasMinorGlyph(glyph proto.HunterMinorGlyph) bool {
	return hunter.HasGlyph(int32(glyph))
}

func (hunter *Hunter) GetHunter() *Hunter {
	return hunter
}

func (hunter *Hunter) AddRaidBuffs(raidBuffs *proto.RaidBuffs) {
	if hunter.Talents.TrueshotAura {
		raidBuffs.TrueshotAura = true
	}
	if hunter.Talents.FerociousInspiration == 3 && hunter.pet != nil {
		raidBuffs.FerociousInspiration = true
	}
}
func (hunter *Hunter) AddPartyBuffs(_ *proto.PartyBuffs) {
}

func (hunter *Hunter) Initialize() {
	// Update auto crit multipliers now that we have the targets.
	hunter.AutoAttacks.MHConfig().CritMultiplier = hunter.critMultiplier(false, false, false)
	hunter.AutoAttacks.OHConfig().CritMultiplier = hunter.critMultiplier(false, false, false)
	hunter.AutoAttacks.RangedConfig().CritMultiplier = hunter.critMultiplier(false, false, false)

	hunter.registerAspectOfTheDragonhawkSpell()
	hunter.registerAspectOfTheViperSpell()

	multiShotTimer := hunter.NewTimer()
	arcaneShotTimer := hunter.NewTimer()
	fireTrapTimer := hunter.NewTimer()

	hunter.registerAimedShotSpell(multiShotTimer)
	hunter.registerArcaneShotSpell(arcaneShotTimer)
	hunter.registerBlackArrowSpell(fireTrapTimer)
	hunter.registerChimeraShotSpell()
	hunter.registerExplosiveShotSpell(arcaneShotTimer)
	hunter.registerExplosiveTrapSpell(fireTrapTimer)
	hunter.registerKillShotSpell()
	hunter.registerMultiShotSpell(multiShotTimer)
	hunter.registerRaptorStrikeSpell()
	hunter.registerScorpidStingSpell()
	hunter.registerSerpentStingSpell()
	hunter.registerSilencingShotSpell()
	hunter.registerScatterShotSpell()
	hunter.registerSteadyShotSpell()
	hunter.registerVolleySpell()

	hunter.registerKillCommandCD()
	hunter.registerRapidFireCD()

	if hunter.Options.UseHuntersMark {
		hunter.RegisterPrepullAction(0, func(sim *core.Simulation) {
			huntersMarkAura := core.HuntersMarkAura(hunter.CurrentTarget, hunter.Talents.ImprovedHuntersMark, hunter.HasMajorGlyph(proto.HunterMajorGlyph_GlyphOfHuntersMark))
			huntersMarkAura.Activate(sim)
		})
	}
}

func (hunter *Hunter) Reset(_ *core.Simulation) {
	hunter.mayMoveAt = 0

	// disable/enable on Reset
	hunter.AutoAttacks.AutoSwingMelee = true
	hunter.AutoAttacks.AutoSwingRanged = true
	hunter.raptorStrikeQueueAura = nil
	hunter.raptorStrikeQueuedSpell = nil
}

func NewHunter(character *core.Character, options *proto.Player) *Hunter {
	hunterOptions := options.GetHunter()

	hunter := &Hunter{
		Character: *character,
		Talents:   &proto.HunterTalents{},
		Options:   hunterOptions.Options,
	}
	core.FillTalentsProto(hunter.Talents.ProtoReflect(), options.TalentsString, TalentTreeSizes)
	hunter.EnableManaBar()

	hunter.PseudoStats.CanParry = true

	rangedWeapon := hunter.WeaponFromRanged(0)

	// Passive bonus (used to be from quiver).
	hunter.PseudoStats.RangedSpeedMultiplier *= 1.15

	if hunter.HasRangedWeapon() && hunter.GetRangedWeapon().ID != ThoridalTheStarsFuryItemID {
		switch hunter.Options.Ammo {
		case proto.Hunter_Options_IcebladeArrow:
			hunter.AmmoDPS = 91.5
		case proto.Hunter_Options_SaroniteRazorheads:
			hunter.AmmoDPS = 67.5
		case proto.Hunter_Options_TerrorshaftArrow:
			hunter.AmmoDPS = 46.5
		case proto.Hunter_Options_TimelessArrow:
			hunter.AmmoDPS = 53
		case proto.Hunter_Options_MysteriousArrow:
			hunter.AmmoDPS = 46.5
		case proto.Hunter_Options_AdamantiteStinger:
			hunter.AmmoDPS = 43
		case proto.Hunter_Options_BlackflightArrow:
			hunter.AmmoDPS = 32
		}
		hunter.AmmoDamageBonus = hunter.AmmoDPS * rangedWeapon.SwingSpeed
		hunter.NormalizedAmmoDamageBonus = hunter.AmmoDPS * 2.8
	}

	hunter.EnableAutoAttacks(hunter, core.AutoAttackOptions{
		// We don't know crit multiplier until later when we see the target so just
		// use 0 for now.
		MainHand:        hunter.WeaponFromMainHand(0),
		OffHand:         hunter.WeaponFromOffHand(0),
		Ranged:          rangedWeapon,
		ReplaceMHSwing:  hunter.TryRaptorStrike,
		AutoSwingRanged: true,
		AutoSwingMelee:  true, // meleeweaving support
	})
	// Ensure melee auto-attacks are initialized in reset, so that they can be enabled later.
	hunter.RegisterResetEffect(func(sim *core.Simulation) {
		hunter.AutoAttacks.AutoSwingMelee = true
	})
	hunter.AutoAttacks.RangedConfig().ApplyEffects = func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
		baseDamage := hunter.RangedWeaponDamage(sim, spell.RangedAttackPower(target)) +
			hunter.AmmoDamageBonus +
			spell.BonusWeaponDamage()
		spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeRangedHitAndCrit)
	}

	hunter.pet = hunter.NewHunterPet()

	// disabling melee weaving on init

	hunter.AddStatDependency(stats.Strength, stats.AttackPower, 1)
	hunter.AddStatDependency(stats.Agility, stats.AttackPower, 1)
	hunter.AddStatDependency(stats.Agility, stats.RangedAttackPower, 1)
	hunter.AddStatDependency(stats.Agility, stats.MeleeCrit, core.CritPerAgiMaxLevel[character.Class]*core.CritRatingPerCritChance)

	return hunter
}

// WeaveReactionTime is the delay seen when switching states (reactionTime + latency).
// seen delay of ~187ms from a user testing with 23ms
//const WeaveReactionTime = time.Millisecond * 150

//const WeaveReactionTime = time.Millisecond * hunter.Options.TimeToMeleeWeaveMs

func (hunter *Hunter) SwitchToMelee(sim *core.Simulation) {
	// If already in melee mode or auto attacks are disabled, do nothing.
	if hunter.AutoAttacks.AutoSwingMelee {
		return
	}

	// 1. Stop the current Auto Shot (Ranged) timer
	hunter.AutoAttacks.CancelAutoSwing(sim)

	// 2. Flip the flags to enable Melee and disable Ranged
	hunter.AutoAttacks.AutoSwingRanged = false
	hunter.AutoAttacks.AutoSwingMelee = true

	// 3. Restart the swing timer.
	// This registers the Melee swing to happen ASAP based on weapon speed.
	hunter.AutoAttacks.EnableAutoSwing(sim)

	WeaveReactionTime := time.Duration(hunter.Options.TimeToMeleeWeaveMs) * time.Millisecond
	// 4. Apply the weaving delay (reaction time + latency).
	// This pushes the "next attack" time forward, simulating the human delay.
	hunter.AutoAttacks.DelayMeleeBy(sim, WeaveReactionTime)
}

func (hunter *Hunter) SwitchToRanged(sim *core.Simulation) {
	// If already in ranged mode...
	if hunter.AutoAttacks.AutoSwingRanged {
		// FIX: Force a tiny delay to break the infinite APL loop.
		// This consumes time so the APL doesn't fire 1000 times in 0 seconds.
		if sim.CurrentTime >= hunter.Hardcast.Expires {
			hunter.Hardcast.Expires = sim.CurrentTime + time.Millisecond
			hunter.Hardcast.Actor = hunter.GetCharacter().UnitIndex
		}
		return
	}

	// 1. Stop the current Melee swing timer
	hunter.AutoAttacks.CancelAutoSwing(sim)
	hunter.AutoAttacks.AutoSwingMelee = false
	hunter.AutoAttacks.AutoSwingRanged = true

	// 3. Restart the swing timer for Auto Shot.
	hunter.AutoAttacks.EnableAutoSwing(sim)

	// Optional: You can also apply a delay to Ranged here if you want to simulate
	// the time it takes to run out of melee range.
	// hunter.AutoAttacks.DelayRangedUntil(sim, sim.CurrentTime + WeaveReactionTime)
}

/*
func (hunter *Hunter) SwitchToRanged(sim *core.Simulation) {
	// If already in ranged mode, do nothing.
	if hunter.AutoAttacks.AutoSwingRanged {
		return
	}

	// 1. Stop the current Melee swing timer
	hunter.AutoAttacks.CancelAutoSwing(sim)

	// 2. Flip the flags to enable Ranged and disable Melee
	hunter.AutoAttacks.AutoSwingMelee = false
	hunter.AutoAttacks.AutoSwingRanged = true

	// 3. Restart the swing timer for Auto Shot.
	hunter.AutoAttacks.EnableAutoSwing(sim)

	// Optional: You can also apply a delay to Ranged here if you want to simulate
	// the time it takes to run out of melee range.
	// hunter.AutoAttacks.DelayRangedUntil(sim, sim.CurrentTime + WeaveReactionTime)
}
*/

// Agent is a generic way to access underlying hunter on any of the agents.
type HunterAgent interface {
	GetHunter() *Hunter
}
