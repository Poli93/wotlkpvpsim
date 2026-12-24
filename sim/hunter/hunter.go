package hunter

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

var TalentTreeSizes = [3]int{26, 27, 28}

const ThoridalTheStarsFuryItemID = 34334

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

	// True while a Steady Shot cast has paused the melee auto swing (meleeweave).
	// Used to keep CancelMeleeSwing/EnableMeleeSwing balanced so the swing is not
	// added back twice (which would leave a duplicate that fires mid-cast).
	meleeWeavePaused bool

	AspectOfTheBeast      *core.Spell
	AspectOfTheDragonhawk *core.Spell
	AspectOfTheViper      *core.Spell

	AimedShot       *core.Spell
	ArcaneShot      *core.Spell
	BlackArrow      *core.Spell
	ChimeraShot     *core.Spell
	ExplosiveShotR4 *core.Spell
	ExplosiveShotR3 *core.Spell
	ExplosiveTrap   *core.Spell
	HuntersMark     *core.Spell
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
	curQueueAura       *core.Aura
	curQueuedAutoSpell *core.Spell

	AspectOfTheBeastAura      *core.Aura
	AspectOfTheDragonhawkAura *core.Aura
	AspectOfTheViperAura      *core.Aura
	HuntersMarkAura           *core.Aura
	ImprovedSteadyShotAura    *core.Aura
	LockAndLoadAura           *core.Aura
	RapidFireAura             *core.Aura
	RapidKillingRank1Aura     *core.Aura
	RapidKillingRank2Aura     *core.Aura
	ScorpidStingAuras         core.AuraArray
	TalonOfAlarAura           *core.Aura

	rangedDistance float64
	// Execution cost of stepping in/out of melee (reaction + latency + movement).
	// Drives the per-swing spacing and the walk-in/walk-out delays.
	WeaveReactionTime time.Duration
	// Look-ahead window: how close an incoming melee must be for a ranged ability to
	// be held back to weave it in. This is a decision threshold ("is stalling the GCD
	// worth catching this swing"), not a reaction time. Defaults to WeaveReactionTime.
	WeaveHoldThreshold time.Duration

	markedForDeathMultiplier float64
	markedForDeathMarks      int // Hunter's Marks currently on the target
	markedForDeathSpells     []*core.Spell
	markedForDeathPetSpells  []*core.Spell
}

// Shots and pet specials that Marked for Death covers (see applyMarkedForDeath).
const SpellFlagMarkedForDeath = core.SpellFlagAgentReserved1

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
	hunter.registerAspectOfTheBeastSpell()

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

	// Wire the meleeweave threshold-hold + walk-in delays onto the range-required
	// shots (must run after they're all registered).
	hunter.applyMeleeWeaveToSpecials()

	hunter.registerHuntersMarkSpell()
}

func (hunter *Hunter) Reset(sim *core.Simulation) {
	hunter.reapplyMarkedForDeath(hunter.markedForDeathSpells)
	hunter.mayMoveAt = 0
	hunter.meleeWeavePaused = false
	hunter.DistanceFromTarget = hunter.rangedDistance

	// disable/enable on Reset. With APL movement, melee stays armed and simply only
	// lands while within melee range (core range gating).
	hunter.AutoAttacks.AutoSwingMelee = hunter.DistanceFromTarget <= 5 || hunter.UsesMovement()
	hunter.AutoAttacks.AutoSwingRanged = true
	// hunter.AutoAttacks.AutoSwingRanged = true
	hunter.curQueueAura = nil
	hunter.curQueuedAutoSpell = nil

	// Seed the FIRST melee swing with the walk-in reaction delay. The melee timer
	// starts at swingAt=0, so without this the opening melee would land at t=0
	// together with the opening shot; the player actually has to run into melee
	// range first. AutoAttacks.reset already set swingAt=0 and startPull (which
	// schedules the swing) runs after this, so bumping swingAt here offsets the
	// first swing to t=reaction. Later swings get the delay via applyMeleeWeaveDelay.
	if hunter.AutoAttacks.AutoSwingMelee && hunter.WeaveReactionTime > 0 && !hunter.UsesMovement() {
		hunter.AutoAttacks.DelayMeleeBy(sim, hunter.WeaveReactionTime)
	}

	// With APL movement, Auto Shot obeys the ranged minimum range: it can't be fired from
	// melee range (5 yards). Without movement the legacy weave fires it from any distance.
	// Set every reset since a ranged item swap rebuilds the weapon.
	hunter.AutoAttacks.Ranged().MinRange = core.TernaryFloat64(hunter.UsesMovement(), core.MaxMeleeRange, 0)
}

// usesLegacyMeleeWeave reports whether the reaction-time based meleeweave model is in
// effect (TimeToMeleeWeaveMs + Weave APL action). It is bypassed when the rotation
// uses real movement (Move / Move Duration), which models the walking itself.
func (hunter *Hunter) usesLegacyMeleeWeave() bool {
	return hunter.WeaveReactionTime > 0 && !hunter.UsesMovement()
}

func NewHunter(character *core.Character, options *proto.Player) *Hunter {
	hunterOptions := options.GetHunter()

	hunter := &Hunter{
		Character: *character,
		Talents:   &proto.HunterTalents{},
		Options:   hunterOptions.Options,
	}
	hunter.rangedDistance = character.DistanceFromTarget
	hunter.WeaveReactionTime = time.Duration(hunter.Options.TimeToMeleeWeaveMs) * time.Millisecond
	// 0 means "unset": fall back to the reaction time, so behaviour is unchanged unless
	// a user deliberately decouples the look-ahead window from the step-in/out cost.
	hunter.WeaveHoldThreshold = time.Duration(hunter.Options.MeleeWeaveHoldThresholdMs) * time.Millisecond
	if hunter.WeaveHoldThreshold <= 0 {
		hunter.WeaveHoldThreshold = hunter.WeaveReactionTime
	}
	core.FillTalentsProto(hunter.Talents.ProtoReflect(), options.TalentsString, TalentTreeSizes)
	hunter.EnableManaBar()

	hunter.PseudoStats.CanParry = true

	rangedWeapon := hunter.WeaponFromRanged(0)

	// Passive bonus (used to be from quiver).
	hunter.PseudoStats.RangedSpeedMultiplier *= 1.15

	hunter.updateAmmoDamage()
	// The ammo bonus scales with the ranged weapon's speed (and Thori'dal uses no ammo), so it
	// has to follow the bow/gun when an item swap changes the ranged weapon.
	hunter.RegisterOnItemSwap(func(_ *core.Simulation) {
		hunter.updateAmmoDamage()
	})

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
		hunter.AutoAttacks.AutoSwingMelee = hunter.DistanceFromTarget <= 5 || hunter.UsesMovement()
	})
	hunter.AutoAttacks.MHConfig().ExtraCastCondition = func(sim *core.Simulation, target *core.Unit) bool {
		return hunter.DistanceFromTarget <= 5
	}
	hunter.AutoAttacks.MHConfig().ApplyEffects = func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
		baseDamage := spell.Unit.MHWeaponDamage(sim, spell.MeleeAttackPower()) +
			spell.BonusWeaponDamage()

		spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeWhite)
		// Independent timers: a melee swing must NOT touch the ranged timer. Instead,
		// push the NEXT melee swing back by the reaction time, so melee swings end up
		// spaced by weaponSpeed + reaction (matching logged meleeweave behaviour).
		hunter.applyMeleeWeaveDelay(sim)
	}
	hunter.AutoAttacks.OHConfig().ExtraCastCondition = func(sim *core.Simulation, target *core.Unit) bool {
		return hunter.DistanceFromTarget <= 5
	}
	hunter.AutoAttacks.RangedConfig().ApplyEffects = func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
		baseDamage := hunter.RangedWeaponDamage(sim, hunter.unmarkedRangedAttackPower()) +
			hunter.AmmoDamageBonus +
			spell.BonusWeaponDamage() +
			hunter.huntersMarkWeaponDamage(spell, target, hunter.AutoAttacks.Ranged().SwingSpeed, 1)
		spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeRangedHitAndCrit)
		// Independent timers: a ranged shot landing must NOT delay the melee swing.
		// Ranged fires on its clean cooldown (observed ~0 added delay between shots).
	}

	hunter.pet = hunter.NewHunterPet()

	// disabling melee weaving on init

	hunter.AddStatDependency(stats.Strength, stats.AttackPower, 1)
	hunter.AddStatDependency(stats.Agility, stats.AttackPower, 1)
	hunter.AddStatDependency(stats.Agility, stats.RangedAttackPower, 1)
	hunter.AddStatDependency(stats.Agility, stats.MeleeCrit, core.CritPerAgiMaxLevel[character.Class]*core.CritRatingPerCritChance)

	return hunter
}

// applyMeleeWeaveDelay pushes the next melee auto swing back by the player's
// configured reaction time. Called every time a melee swing lands (white swing
// or Raptor Strike replacement), so that consecutive melee swings are spaced by
// weaponSpeed + reaction time. This is the "meleeweaving" lag: the ranged timer
// is never touched (Auto Shot fires on its clean cooldown), only melee carries
// the human reaction delay. Adding it once per landed swing means it does not
// compound across the many ranged events that happen between two melee swings.
func (hunter *Hunter) applyMeleeWeaveDelay(sim *core.Simulation) {
	if !hunter.usesLegacyMeleeWeave() {
		return
	}
	// The hunter stands at melee range and the weave is implied: every swing stands for a step in and a step
	// back out, the two walks a rotation with Move actions presses. (A hunter set at range steps through
	// SwitchToMelee / SwitchToRanged, which count their own walks.)
	if hunter.rangedDistance <= 5 {
		hunter.CountWalksByHand(2)
	}
	// Per-swing spacing: the next melee is weaponSpeed + reaction after this one.
	hunter.AutoAttacks.DelayMeleeBy(sim, hunter.WeaveReactionTime)
	// Walk-out: after a melee the player has to step back to range, so the next
	// ranged special can't fire until reaction later. Push the GCD (only ever later,
	// so it never shortens an in-progress GCD) — SetGCDTimer/WaitUntil schedules a
	// precise rotation wake at that time instead of the coarse 50ms poll.
	if readyAt := sim.CurrentTime + hunter.WeaveReactionTime; readyAt > hunter.GCD.ReadyAt() {
		hunter.WaitUntil(sim, readyAt)
	}
}

// holdForMeleeWeave reports whether a melee is imminent enough (within WeaveHoldThreshold)
// that the player would weave it in BEFORE casting a ranged special. Used as an extra cast
// condition on range-required shots: when true the shot is held so the melee slots in
// first, rather than the shot shoving the melee past it.
//
// The threshold is a look-ahead/decision window, deliberately separate from the
// reaction+latency execution cost (WeaveReactionTime) — waiting for a swing costs no
// latency, you just don't press the button. It defaults to WeaveReactionTime.
//
// Which melee events are worth holding a shot for is configurable, so the community
// can test whether delaying a big shot for a low-value white swing is actually a gain:
//   - WeaveAllMelee (default): hold for any imminent melee (auto or Raptor).
//   - WeaveRaptorOnly: hold only for an imminent queued Raptor Strike.
//   - ShotsFirst: never hold; melee still weaves around shots via the walk-out/floor.
func (hunter *Hunter) holdForMeleeWeave(sim *core.Simulation) bool {
	if !hunter.usesLegacyMeleeWeave() || !hunter.AutoAttacks.AutoSwingMelee {
		return false
	}
	switch hunter.Options.MeleeWeaveShotPriority {
	case proto.Hunter_Options_ShotsFirst:
		return false
	case proto.Hunter_Options_WeaveRaptorOnly:
		// Only a queued Raptor Strike is worth holding a shot for; a plain auto gets
		// pushed past the shot instead. IsActive() is nil-safe.
		if !hunter.curQueueAura.IsActive() {
			return false
		}
	}
	untilAuto := hunter.AutoAttacks.NextAttackAt() - sim.CurrentTime
	return untilAuto >= 0 && untilAuto <= hunter.WeaveHoldThreshold
}

// applyMeleeWeaveFloor floors the next melee swing to now+reaction, modelling the
// player stepping back into melee range after a ranged special ("walk-in"). Max-based
// (adds only the shortfall), so a swing already scheduled later is untouched and it
// never compounds.
func (hunter *Hunter) applyMeleeWeaveFloor(sim *core.Simulation) {
	if !hunter.usesLegacyMeleeWeave() || !hunter.AutoAttacks.AutoSwingMelee {
		return
	}
	if shortfall := sim.CurrentTime + hunter.WeaveReactionTime - hunter.AutoAttacks.NextAttackAt(); shortfall > 0 {
		hunter.AutoAttacks.DelayMeleeBy(sim, shortfall)
	}
}

// applyMeleeWeaveToSpecials wires the meleeweave delays onto every range-required shot:
// a threshold-hold before the cast (weave an imminent melee first) and a walk-in floor
// after it. Done centrally by wrapping ExtraCastCondition/ApplyEffects so the 11 spell
// files stay untouched. Excludes melee (Raptor Strike), Kill Command, and Silencing
// Shot (macro'd with other abilities — would double-dip the delay).
func (hunter *Hunter) applyMeleeWeaveToSpecials() {
	for _, spell := range []*core.Spell{
		hunter.AimedShot, hunter.ArcaneShot, hunter.BlackArrow, hunter.ChimeraShot,
		hunter.ExplosiveShotR4, hunter.ExplosiveShotR3, hunter.KillShot, hunter.MultiShot,
		hunter.ScorpidSting, hunter.SerpentSting, hunter.ScatterShot, hunter.SteadyShot,
		hunter.Volley,
	} {
		if spell == nil {
			continue
		}
		prevCond := spell.ExtraCastCondition
		spell.ExtraCastCondition = func(sim *core.Simulation, target *core.Unit) bool {
			if hunter.holdForMeleeWeave(sim) {
				return false
			}
			return prevCond == nil || prevCond(sim, target)
		}
		prevEffects := spell.ApplyEffects
		spell.ApplyEffects = func(sim *core.Simulation, target *core.Unit, s *core.Spell) {
			prevEffects(sim, target, s)
			hunter.applyMeleeWeaveFloor(sim)
		}
	}

	// With APL movement, ranged shots obey the ranged minimum range: none of them can be
	// used from melee range (5 yards), same as Auto Shot.
	for _, spell := range []*core.Spell{
		hunter.AimedShot, hunter.ArcaneShot, hunter.BlackArrow, hunter.ChimeraShot,
		hunter.ExplosiveShotR4, hunter.ExplosiveShotR3, hunter.KillShot, hunter.MultiShot,
		hunter.ScorpidSting, hunter.SerpentSting, hunter.ScatterShot, hunter.SteadyShot,
		hunter.Volley, hunter.SilencingShot,
	} {
		if spell == nil {
			continue
		}
		prevCond := spell.ExtraCastCondition
		spell.ExtraCastCondition = func(sim *core.Simulation, target *core.Unit) bool {
			if hunter.UsesMovement() && hunter.DistanceFromTarget <= core.MaxMeleeRange {
				return false
			}
			return prevCond == nil || prevCond(sim, target)
		}
	}
}

func (hunter *Hunter) SwitchToMelee(sim *core.Simulation) {
	// If already in melee mode or auto attacks are disabled, do nothing.
	if hunter.AutoAttacks.AutoSwingMelee && !hunter.AutoAttacks.AutoSwingRanged {
		return
	}

	// 1. Stop the current Auto Shot (Ranged) timer
	hunter.AutoAttacks.CancelAutoSwing(sim)

	// 2. Flip the flags to enable Melee and disable Ranged
	hunter.AutoAttacks.AutoSwingRanged = false
	hunter.AutoAttacks.AutoSwingMelee = true
	if hunter.DistanceFromTarget != 5 {
		hunter.CountWalksByHand(1) // the step into melee range
	}
	hunter.DistanceFromTarget = 5

	// 3. Restart the swing timer.
	// This registers the Melee swing to happen ASAP based on weapon speed.
	hunter.AutoAttacks.EnableAutoSwing(sim)

	// 4. Apply the weaving delay (reaction time + latency).
	// This pushes the "next attack" time forward, simulating the human delay.
	hunter.AutoAttacks.DelayMeleeBy(sim, hunter.WeaveReactionTime)
}

func (hunter *Hunter) SwitchToRanged(sim *core.Simulation) {
	if hunter.rangedDistance <= 5 {
		return
	}

	// If already in ranged mode, do nothing.
	if hunter.AutoAttacks.AutoSwingRanged && !hunter.AutoAttacks.AutoSwingMelee {
		return
	}
	// 1. Stop the current Melee swing timer
	hunter.AutoAttacks.CancelAutoSwing(sim)
	hunter.AutoAttacks.AutoSwingMelee = false
	hunter.AutoAttacks.AutoSwingRanged = true
	if hunter.DistanceFromTarget != hunter.rangedDistance {
		hunter.CountWalksByHand(1) // the step back out to range
	}
	hunter.DistanceFromTarget = hunter.rangedDistance

	// 3. Restart the swing timer for Auto Shot.
	// Ranged is not delayed by the weave reaction time: switching back to ranged
	// lets Auto Shot resume on its clean cooldown. The reaction delay only ever
	// applies to weaving melee in (SwitchToMelee / steady-shot resume).
	hunter.AutoAttacks.EnableAutoSwing(sim)
}

// Agent is a generic way to access underlying hunter on any of the agents.
type HunterAgent interface {
	GetHunter() *Hunter
}

// updateAmmoDamage sets the ammo damage bonuses from the selected ammo and the currently
// equipped ranged weapon.
func (hunter *Hunter) updateAmmoDamage() {
	hunter.AmmoDPS = 0
	hunter.AmmoDamageBonus = 0
	hunter.NormalizedAmmoDamageBonus = 0

	if !hunter.HasRangedWeapon() || hunter.GetRangedWeapon().ID == ThoridalTheStarsFuryItemID {
		return
	}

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
	hunter.AmmoDamageBonus = hunter.AmmoDPS * hunter.GetRangedWeapon().SwingSpeed
	hunter.NormalizedAmmoDamageBonus = hunter.AmmoDPS * 2.8
}
