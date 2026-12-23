package core

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// DisableMeleeDesyncForTesting, when true, skips the off-hand desync that
// StopMeleeUntil applies when called with desyncOH (only the shaman Fire Elemental's
// Fire Nova now). Investigation/QA knob only.
var DisableMeleeDesyncForTesting = false

// ReplaceMHSwing is called right before a main hand auto attack fires.
// It must never return nil, but either a replacement spell or the passed in regular mhSwingSpell.
// This allows for abilities that convert a white attack into a yellow attack.
type ReplaceMHSwing func(sim *Simulation, mhSwingSpell *Spell) *Spell

// Represents a generic weapon. Pets / unarmed / various other cases don't use
// actual weapon items so this is an abstraction of a Weapon.
type Weapon struct {
	BaseDamageMin        float64
	BaseDamageMax        float64
	AttackPowerPerDPS    float64
	SwingSpeed           float64
	NormalizedSwingSpeed float64
	CritMultiplier       float64
	SpellSchool          SpellSchool

	// Range constraints for auto attacks, in yards. 0 means unconstrained.
	MinRange float64
	MaxRange float64
}

func (weapon *Weapon) DPS() float64 {
	if weapon.SwingSpeed == 0 {
		return 0
	}
	return (weapon.BaseDamageMin + weapon.BaseDamageMax) / 2.0 / weapon.SwingSpeed
}

func newWeaponFromUnarmed(critMultiplier float64) Weapon {
	// These numbers are probably wrong but nobody cares.
	return Weapon{
		BaseDamageMin:        0,
		BaseDamageMax:        0,
		SwingSpeed:           1,
		NormalizedSwingSpeed: 1,
		CritMultiplier:       critMultiplier,
		AttackPowerPerDPS:    DefaultAttackPowerPerDPS,
		MaxRange:             MaxMeleeRange,
	}
}

func getWeaponMaxRange(item *Item) float64 {
	if item.RangedWeaponType == proto.RangedWeaponType_RangedWeaponTypeUnknown {
		return MaxMeleeRange
	}

	// TODO: Ranged weapons are left unconstrained (no 5yd minimum, no 30/35yd maximum)
	// for now: the hunter melee-weave implementation fires Auto Shot from inside 5 yards
	// (it fakes stepping in by setting DistanceFromTarget = 5), and nothing caps the
	// configured distance. Add the real ranges (+ Hawk Eye) when hunter weaving moves to
	// the APL Move() actions.
	return 0
}

func newWeaponFromItem(item *Item, critMultiplier float64, bonusDps float64) Weapon {
	normalizedWeaponSpeed := 2.4
	if item.WeaponType == proto.WeaponType_WeaponTypeDagger {
		normalizedWeaponSpeed = 1.7
	} else if item.HandType == proto.HandType_HandTypeTwoHand {
		normalizedWeaponSpeed = 3.3
	} else if item.RangedWeaponType != proto.RangedWeaponType_RangedWeaponTypeUnknown {
		normalizedWeaponSpeed = 2.8
	}

	return Weapon{
		BaseDamageMin:        item.WeaponDamageMin + bonusDps*item.SwingSpeed,
		BaseDamageMax:        item.WeaponDamageMax + bonusDps*item.SwingSpeed,
		SwingSpeed:           item.SwingSpeed,
		NormalizedSwingSpeed: normalizedWeaponSpeed,
		CritMultiplier:       critMultiplier,
		AttackPowerPerDPS:    DefaultAttackPowerPerDPS,
		MaxRange:             getWeaponMaxRange(item),
	}
}

// Returns weapon stats using the main hand equipped weapon.
func (character *Character) WeaponFromMainHand(critMultiplier float64) Weapon {
	if weapon := character.GetMHWeapon(); weapon != nil {
		return newWeaponFromItem(weapon, critMultiplier, character.PseudoStats.BonusMHDps)
	} else {
		return newWeaponFromUnarmed(critMultiplier)
	}
}

// Returns weapon stats using the off-hand equipped weapon.
func (character *Character) WeaponFromOffHand(critMultiplier float64) Weapon {
	if weapon := character.GetOHWeapon(); weapon != nil {
		return newWeaponFromItem(weapon, critMultiplier, character.PseudoStats.BonusOHDps)
	} else {
		return Weapon{}
	}
}

// Returns weapon stats using the ranged equipped weapon.
func (character *Character) WeaponFromRanged(critMultiplier float64) Weapon {
	if weapon := character.GetRangedWeapon(); weapon != nil {
		return newWeaponFromItem(weapon, critMultiplier, character.PseudoStats.BonusRangedDps)
	} else {
		return Weapon{}
	}
}

func (weapon *Weapon) GetSpellSchool() SpellSchool {
	if weapon.SpellSchool == SpellSchoolNone {
		return SpellSchoolPhysical
	} else {
		return weapon.SpellSchool
	}
}

func (weapon *Weapon) EnemyWeaponDamage(sim *Simulation, attackPower float64, damageSpread float64) float64 {
	// Maximum damage range is 133% of minimum damage; AP contribution is % of minimum damage roll.
	// Patchwerk follows special damage range rules.
	// TODO: Scrape more logs to determine these values more accurately. AP defined in constants.go

	rand := 1 + damageSpread*sim.RandomFloat("Enemy Weapon Damage")

	return weapon.BaseDamageMin * (rand + attackPower*EnemyAutoAttackAPCoefficient)
}

func (weapon *Weapon) BaseDamage(sim *Simulation) float64 {
	return weapon.BaseDamageMin + (weapon.BaseDamageMax-weapon.BaseDamageMin)*sim.RandomFloat("Weapon Base Damage")
}

func (weapon *Weapon) AverageDamage() float64 {
	return (weapon.BaseDamageMin + weapon.BaseDamageMax) / 2
}

func (weapon *Weapon) CalculateWeaponDamage(sim *Simulation, attackPower float64) float64 {
	return weapon.BaseDamage(sim) + (weapon.SwingSpeed*attackPower)/weapon.AttackPowerPerDPS
}

func (weapon *Weapon) CalculateAverageWeaponDamage(attackPower float64) float64 {
	return weapon.AverageDamage() + (weapon.SwingSpeed*attackPower)/weapon.AttackPowerPerDPS
}

func (weapon *Weapon) CalculateNormalizedWeaponDamage(sim *Simulation, attackPower float64) float64 {
	return weapon.BaseDamage(sim) + (weapon.NormalizedSwingSpeed*attackPower)/weapon.AttackPowerPerDPS
}

func (unit *Unit) MHWeaponDamage(sim *Simulation, attackPower float64) float64 {
	return unit.AutoAttacks.mh.CalculateWeaponDamage(sim, attackPower)
}
func (unit *Unit) MHNormalizedWeaponDamage(sim *Simulation, attackPower float64) float64 {
	return unit.AutoAttacks.mh.CalculateNormalizedWeaponDamage(sim, attackPower)
}

func (unit *Unit) OHWeaponDamage(sim *Simulation, attackPower float64) float64 {
	return 0.5 * unit.AutoAttacks.oh.CalculateWeaponDamage(sim, attackPower)
}
func (unit *Unit) OHNormalizedWeaponDamage(sim *Simulation, attackPower float64) float64 {
	return 0.5 * unit.AutoAttacks.oh.CalculateNormalizedWeaponDamage(sim, attackPower)
}

func (unit *Unit) RangedWeaponDamage(sim *Simulation, attackPower float64) float64 {
	return unit.AutoAttacks.ranged.CalculateWeaponDamage(sim, attackPower)
}

type MeleeDamageCalculator func(attackPower float64, bonusWeaponDamage float64) float64

// Returns whether this hit effect is associated with the main-hand weapon.
func (spell *Spell) IsMH() bool {
	return spell.ProcMask.Matches(ProcMaskMeleeMH)
}

// Returns whether this hit effect is associated with the off-hand weapon.
func (spell *Spell) IsOH() bool {
	return spell.ProcMask.Matches(ProcMaskMeleeOH)
}

// Returns whether this hit effect is associated with either melee weapon.
func (spell *Spell) IsMelee() bool {
	return spell.ProcMask.Matches(ProcMaskMelee)
}

func (aa *AutoAttacks) MH() *Weapon {
	return aa.mh.getWeapon()
}

func (aa *AutoAttacks) SetMH(weapon Weapon) {
	aa.mh.setWeapon(weapon)
}

func (aa *AutoAttacks) OH() *Weapon {
	return aa.oh.getWeapon()
}

func (aa *AutoAttacks) SetOH(weapon Weapon) {
	aa.oh.setWeapon(weapon)
}

func (aa *AutoAttacks) Ranged() *Weapon {
	return aa.ranged.getWeapon()
}

func (aa *AutoAttacks) SetRanged(weapon Weapon) {
	aa.ranged.setWeapon(weapon)
}

func (aa *AutoAttacks) MHAuto() *Spell {
	return aa.mh.spell
}

func (aa *AutoAttacks) OHAuto() *Spell {
	return aa.oh.spell
}

func (aa *AutoAttacks) RangedAuto() *Spell {
	return aa.ranged.spell
}

func (aa *AutoAttacks) OffhandSwingAt() time.Duration {
	return aa.oh.swingAt
}

func (aa *AutoAttacks) SetOffhandSwingAt(offhandSwingAt time.Duration) {
	aa.oh.swingAt = offhandSwingAt
}

func (aa *AutoAttacks) SetReplaceMHSwing(replaceSwing ReplaceMHSwing) {
	aa.mh.replaceSwing = replaceSwing
}

func (aa *AutoAttacks) MHConfig() *SpellConfig {
	return &aa.mh.config
}

func (aa *AutoAttacks) OHConfig() *SpellConfig {
	return &aa.oh.config
}

func (aa *AutoAttacks) RangedConfig() *SpellConfig {
	return &aa.ranged.config
}

type WeaponAttack struct {
	Weapon

	agent  Agent
	unit   *Unit
	target *Unit

	config SpellConfig
	spell  *Spell

	replaceSwing ReplaceMHSwing

	swingAt time.Duration

	curSwingSpeed    float64
	curSwingDuration time.Duration

	loggedTimer loggedSwingTimer

	// Whether this weapon is currently scheduled in sim.weaponAttacks. A weapon can be
	// unscheduled while AutoAttacks are enabled, e.g. when out of range.
	enabled bool
}

func (wa *WeaponAttack) getWeapon() *Weapon {
	return &wa.Weapon
}

func (wa *WeaponAttack) setWeapon(weapon Weapon) {
	wa.Weapon = weapon
	wa.spell.CritMultiplier = weapon.CritMultiplier
	wa.updateSwingDuration(wa.curSwingSpeed)
}

// inlineable stub for swing
func (wa *WeaponAttack) trySwing(sim *Simulation) time.Duration {
	if !wa.enabled {
		return NeverExpires
	}
	// No weapon in this slot (zero base swing speed) means a zero swing duration.
	// Auto-swinging it would reschedule at the current instant forever and stall
	// advanceWeaponAttacks in an infinite loop, so skip it entirely. This happens
	// e.g. for a hunter with no ranged weapon equipped.
	if wa.curSwingDuration <= 0 {
		return NeverExpires
	}
	if sim.CurrentTime < wa.swingAt {
		return wa.swingAt
	}
	if aa := &wa.unit.AutoAttacks; aa.castsBlockSwings && wa != &aa.ranged && wa.unit.Hardcast.Expires > sim.CurrentTime {
		return wa.loseSwingToCast(sim)
	}
	return wa.swing(sim)
}

// loseSwingToCast drops a melee swing that came due while its unit is hard casting (AutoAttackOptions.CastsBlockSwings).
// Warmane packet captures of shaman Lightning Bolts: the swing never lands, not even once the cast ends or is
// cancelled, and the swing timer keeps running from the moment it came due.
func (wa *WeaponAttack) loseSwingToCast(sim *Simulation) time.Duration {
	aa := &wa.unit.AutoAttacks
	if sim.Log != nil {
		hand := "Off-hand"
		if wa == &aa.mh {
			hand = "Main-hand"
		}
		wa.unit.Log(sim, "%s swing lost to the %s cast", hand, wa.unit.Hardcast.ActionID)
	}
	wa.swingAt += wa.curSwingDuration
	if wa == &aa.mh && aa.beforeMeleeSwing != nil {
		aa.scheduleMidSwingCheck(sim)
	}
	return wa.swingAt
}

func (wa *WeaponAttack) swing(sim *Simulation) time.Duration {
	attackSpell := wa.spell

	aa := &wa.unit.AutoAttacks
	if aa.beforeMeleeSwing != nil && wa != &aa.ranged {
		// Sync/Desync Macro presses timed against this swing. They run before the HS queue check below: a press
		// cancels a queued Heroic Strike / Cleave (OnMeleeAttackStop), and that check lets the rotation's
		// Heroic Strike / Cleave lines queue it again for this swing if their conditions allow.
		aa.beforeMeleeSwing(sim)
		if wa == &aa.oh && sim.CurrentTime < wa.swingAt {
			return wa.swingAt // the press pushed this off-hand swing back
		}
	}

	if wa.replaceSwing != nil {
		// Need to check APL here to allow last-moment HS queue casts.
		wa.unit.Rotation.DoNextAction(sim)
	}

	// Need to check this again in case the DoNextAction call swapped items.
	if wa.replaceSwing != nil {
		// Allow MH swing to be overridden for abilities like Heroic Strike.
		attackSpell = wa.replaceSwing(sim, attackSpell)
	}

	// Update swing timer BEFORE the cast, so that APL checks for TimeToNextAuto behave correctly
	// if the attack causes APL evaluations (e.g. from rage gain).
	wa.swingAt = sim.CurrentTime + wa.curSwingDuration
	if wa == &aa.mh && aa.beforeMeleeSwing != nil {
		aa.scheduleMidSwingCheck(sim)
	}
	target := wa.unit.CurrentTarget
	if wa.target != nil {
		target = wa.target
	}
	attackSpell.Cast(sim, target)

	if !sim.Options.Interactive && wa.unit.Rotation != nil {
		wa.unit.Rotation.DoNextAction(sim)
	}

	return wa.swingAt
}

func (wa *WeaponAttack) updateSwingDuration(curSwingSpeed float64) {
	wa.curSwingSpeed = curSwingSpeed
	wa.curSwingDuration = DurationFromSeconds(wa.SwingSpeed / wa.curSwingSpeed)
}

// Schedules this weapon's auto attacks if it is in range. Safe to call when already
// scheduled (only refreshes the swing duration and next swing time).
func (wa *WeaponAttack) addWeaponAttack(sim *Simulation, swingSpeed float64) {
	wa.updateSwingDuration(swingSpeed)
	if !wa.enabled {
		if !wa.IsInRange() {
			return
		}
		wa.enabled = true
		sim.addWeaponAttack(wa)
	}
	sim.rescheduleWeaponAttack(wa.swingAt)
}

func (wa *WeaponAttack) removeWeaponAttack(sim *Simulation) {
	if wa.enabled {
		wa.enabled = false
		sim.removeWeaponAttack(wa)
	}
}

func (wa *WeaponAttack) IsInRange() bool {
	return wa.isInRangeAt(wa.unit.DistanceFromTarget)
}

func (wa *WeaponAttack) isInRangeAt(distance float64) bool {
	return (wa.MinRange == 0 || wa.MinRange < distance) && (wa.MaxRange == 0 || distance <= wa.MaxRange)
}

type AutoAttacks struct {
	AutoSwingMelee  bool
	AutoSwingRanged bool

	IsDualWielding bool

	mh     WeaponAttack
	oh     WeaponAttack
	ranged WeaponAttack

	enabled bool

	// Set by HoldAtPull: the pull starts without auto attacks (see HoldAtPull).
	holdAtPull bool

	// When the latest APL Stop Attack ends. Until then auto attacks stay off even if something
	// else turns them back on (a druid entering a form, or an earlier Stop Attack's own restart):
	// the APL decides when they resume, and only its Start Attack ends the stop early.
	stopAttackUntil time.Duration

	// Called when the melee attack is stopped and restarted (RestartMeleeAttack), so a queued
	// on-next-swing ability can be dropped the way the server drops it.
	onMeleeAttackStop func(sim *Simulation)

	// See AutoAttackOptions.CastsBlockSwings.
	castsBlockSwings    bool
	keepSwingsAfterCast func(spell *Spell) bool

	// Runs right before every melee swing and at the halfway point of every main-hand swing: the
	// rotation's Sync/Desync Macro lines, so a press can be timed against the swings (right before a swing
	// to desync, at the main hand's halfway point to sync). Nil when the rotation has none.
	beforeMeleeSwing func(sim *Simulation)

	// The pending halfway-point check of the current main-hand swing (see scheduleMidSwingCheck).
	midSwingCheck *PendingAction
}

// Options for initializing auto attacks.
type AutoAttackOptions struct {
	MainHand        Weapon
	OffHand         Weapon
	Ranged          Weapon
	AutoSwingMelee  bool // If true, core engine will handle calling SwingMelee() for you.
	AutoSwingRanged bool // If true, core engine will handle calling SwingRanged() for you.
	ReplaceMHSwing  ReplaceMHSwing
	// Called on every Sync/Desync Macro press (RestartMeleeAttack), e.g. to cancel a queued Heroic Strike.
	OnMeleeAttackStop func(sim *Simulation)
	// Hard casts block melee the way they do for shamans on Warmane (packet captures): a swing that comes due while
	// casting is lost and the swing timer keeps running, and a completed hard cast restarts both swing timers unless
	// KeepSwingsAfterCast returns true for it. Cancelled casts restart nothing.
	CastsBlockSwings    bool
	KeepSwingsAfterCast func(spell *Spell) bool
}

func (unit *Unit) EnableAutoAttacks(agent Agent, options AutoAttackOptions) {
	if character := agent.GetCharacter(); character != nil {
		if character.DisableAutoAttacks {
			options.AutoSwingMelee = false
		}
	}

	if options.MainHand.AttackPowerPerDPS == 0 {
		options.MainHand.AttackPowerPerDPS = DefaultAttackPowerPerDPS
	}
	if options.OffHand.AttackPowerPerDPS == 0 {
		options.OffHand.AttackPowerPerDPS = DefaultAttackPowerPerDPS
	}

	unit.AutoAttacks = AutoAttacks{
		AutoSwingMelee:  options.AutoSwingMelee,
		AutoSwingRanged: options.AutoSwingRanged,

		IsDualWielding: options.OffHand.SwingSpeed != 0,

		onMeleeAttackStop: options.OnMeleeAttackStop,

		castsBlockSwings:    options.CastsBlockSwings,
		keepSwingsAfterCast: options.KeepSwingsAfterCast,

		mh: WeaponAttack{
			agent:        agent,
			unit:         unit,
			Weapon:       options.MainHand,
			replaceSwing: options.ReplaceMHSwing,
		},
		oh: WeaponAttack{
			agent:  agent,
			unit:   unit,
			Weapon: options.OffHand,
		},
		ranged: WeaponAttack{
			agent:  agent,
			unit:   unit,
			Weapon: options.Ranged,
		},
	}

	unit.AutoAttacks.mh.config = SpellConfig{
		ActionID:    ActionID{OtherID: proto.OtherAction_OtherActionAttack, Tag: 1},
		SpellSchool: options.MainHand.GetSpellSchool(),
		ProcMask:    ProcMaskMeleeMHAuto,
		Flags:       SpellFlagMeleeMetrics | SpellFlagIncludeTargetBonusDamage | SpellFlagNoOnCastComplete,

		DamageMultiplier: 1,
		CritMultiplier:   options.MainHand.CritMultiplier,
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *Simulation, target *Unit, spell *Spell) {
			baseDamage := spell.Unit.MHWeaponDamage(sim, spell.MeleeAttackPower()) +
				spell.BonusWeaponDamage()

			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeWhite)
		},
	}

	unit.AutoAttacks.oh.config = SpellConfig{
		ActionID:    ActionID{OtherID: proto.OtherAction_OtherActionAttack, Tag: 2},
		SpellSchool: options.OffHand.GetSpellSchool(),
		ProcMask:    ProcMaskMeleeOHAuto,
		Flags:       SpellFlagMeleeMetrics | SpellFlagIncludeTargetBonusDamage | SpellFlagNoOnCastComplete,

		DamageMultiplier: 1,
		CritMultiplier:   options.OffHand.CritMultiplier,
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *Simulation, target *Unit, spell *Spell) {
			baseDamage := spell.Unit.OHWeaponDamage(sim, spell.MeleeAttackPower()) +
				spell.BonusWeaponDamage()

			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeWhite)
		},
	}

	unit.AutoAttacks.ranged.config = SpellConfig{
		ActionID:    ActionID{OtherID: proto.OtherAction_OtherActionShoot},
		SpellSchool: options.Ranged.GetSpellSchool(),
		ProcMask:    ProcMaskRangedAuto,
		Flags:       SpellFlagMeleeMetrics | SpellFlagIncludeTargetBonusDamage,

		DamageMultiplier: 1,
		CritMultiplier:   options.Ranged.CritMultiplier,
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *Simulation, target *Unit, spell *Spell) {
			baseDamage := spell.Unit.RangedWeaponDamage(sim, spell.RangedAttackPower(target)) +
				spell.BonusWeaponDamage()
			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeRangedHitAndCrit)
		},
	}

	if unit.Type == EnemyUnit {
		unit.AutoAttacks.mh.config.ApplyEffects = func(sim *Simulation, target *Unit, spell *Spell) {
			ap := max(0, spell.Unit.stats[stats.AttackPower])
			baseDamage := spell.Unit.AutoAttacks.mh.EnemyWeaponDamage(sim, ap, spell.Unit.PseudoStats.DamageSpread)

			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeEnemyMeleeWhite)
		}
		unit.AutoAttacks.oh.config.ApplyEffects = func(sim *Simulation, target *Unit, spell *Spell) {
			ap := max(0, spell.Unit.stats[stats.AttackPower])
			baseDamage := spell.Unit.AutoAttacks.mh.EnemyWeaponDamage(sim, ap, spell.Unit.PseudoStats.DamageSpread) * 0.5

			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeEnemyMeleeWhite)
		}
	}
}

func (aa *AutoAttacks) finalize() {
	if aa.AutoSwingMelee {
		aa.mh.spell = aa.mh.unit.GetOrRegisterSpell(aa.mh.config)

		// Will keep keep the OH spell registered for Item swapping
		aa.oh.spell = aa.oh.unit.GetOrRegisterSpell(aa.oh.config)
	}
	if aa.AutoSwingRanged {
		aa.ranged.spell = aa.ranged.unit.GetOrRegisterSpell(aa.ranged.config)
	}
}

func (aa *AutoAttacks) reset(sim *Simulation) {
	aa.mh.loggedTimer = loggedSwingTimer{}
	aa.oh.loggedTimer = loggedSwingTimer{}
	aa.ranged.loggedTimer = loggedSwingTimer{}

	if !aa.AutoSwingMelee && !aa.AutoSwingRanged {
		return
	}

	aa.enabled = false
	aa.holdAtPull = false
	aa.stopAttackUntil = 0
	// sim.weaponAttacks is cleared on reset, so nothing is scheduled anymore.
	aa.mh.enabled = false
	aa.oh.enabled = false
	aa.ranged.enabled = false

	aa.mh.swingAt = NeverExpires
	aa.oh.swingAt = NeverExpires
	aa.midSwingCheck = nil // the pending action queue is cleared on reset

	if aa.AutoSwingMelee {
		aa.mh.updateSwingDuration(aa.mh.unit.SwingSpeed())
		aa.mh.swingAt = 0

		if aa.IsDualWielding {
			aa.oh.updateSwingDuration(aa.mh.curSwingSpeed)
			aa.oh.swingAt = 0

			// Apply random delay of 0 - 50% swing time, to one of the weapons if dual wielding
			if aa.oh.unit.Type == EnemyUnit {
				aa.oh.swingAt = DurationFromSeconds(aa.mh.SwingSpeed / 2)
			} else {
				if sim.RandomFloat("SwingResetWeapon") < 0.5 {
					aa.mh.swingAt = DurationFromSeconds(sim.RandomFloat("SwingResetDelay") * aa.mh.SwingSpeed / 2)
				} else {
					aa.oh.swingAt = DurationFromSeconds(sim.RandomFloat("SwingResetDelay") * aa.mh.SwingSpeed / 2)
				}
			}
		}

	}

	aa.ranged.swingAt = NeverExpires

	if aa.AutoSwingRanged {
		aa.ranged.updateSwingDuration(aa.ranged.unit.RangedSwingSpeed())
		aa.ranged.swingAt = 0
	}
}

func (aa *AutoAttacks) startPull(sim *Simulation) {
	if !aa.AutoSwingMelee && !aa.AutoSwingRanged {
		return
	}

	if aa.enabled || aa.holdAtPull {
		return
	}

	aa.enabled = true

	if aa.AutoSwingMelee {
		aa.mh.addWeaponAttack(sim, aa.mh.unit.SwingSpeed())
		if aa.IsDualWielding {
			aa.oh.addWeaponAttack(sim, aa.mh.curSwingSpeed)
		}
		if aa.beforeMeleeSwing != nil {
			aa.scheduleMidSwingCheck(sim) // the first main-hand swing gets its halfway check too
		}
	}

	if aa.AutoSwingRanged {
		aa.ranged.addWeaponAttack(sim, aa.ranged.unit.RangedSwingSpeed())
	}
}

func (aa *AutoAttacks) SetTarget(target *Unit) {
	aa.mh.target = target
	aa.oh.target = target
	aa.ranged.target = target
}

// Keeps auto attacks off when the pull starts, for a unit that enters combat without swinging (a
// rogue still in Stealth). The class turns them on later with EnableAutoSwing. Call it before the
// pull; it lasts for the current iteration.
func (aa *AutoAttacks) HoldAtPull() {
	aa.holdAtPull = true
}

func (aa *AutoAttacks) IsEnabled() bool {
	return aa.enabled
}

// Stops the auto swing action for the rest of the iteration. Used for pets
// after being disabled.
func (aa *AutoAttacks) CancelAutoSwing(sim *Simulation) {
	if !aa.AutoSwingMelee && !aa.AutoSwingRanged {
		return
	}

	if !aa.enabled {
		return
	}

	aa.enabled = false

	if aa.AutoSwingMelee {
		aa.mh.removeWeaponAttack(sim)
		aa.oh.removeWeaponAttack(sim)
	}

	if aa.AutoSwingRanged {
		aa.ranged.removeWeaponAttack(sim)
	}
}

// Re-enables the auto swing action for the iteration
func (aa *AutoAttacks) EnableAutoSwing(sim *Simulation) {
	if !aa.AutoSwingMelee && !aa.AutoSwingRanged {
		return
	}

	if aa.enabled || sim.CurrentTime < aa.stopAttackUntil {
		return
	}

	aa.enabled = true

	if aa.AutoSwingMelee {
		aa.mh.swingAt = max(aa.mh.swingAt, sim.CurrentTime, 0)
		aa.mh.addWeaponAttack(sim, aa.mh.unit.SwingSpeed())
		if aa.IsDualWielding {
			aa.oh.swingAt = max(aa.oh.swingAt, sim.CurrentTime, 0)
			aa.oh.addWeaponAttack(sim, aa.mh.unit.SwingSpeed())
		}
	}

	if aa.AutoSwingRanged {
		aa.ranged.swingAt = max(aa.ranged.swingAt, sim.CurrentTime, 0)
		aa.ranged.addWeaponAttack(sim, aa.ranged.unit.RangedSwingSpeed())
	}
}

// The amount of time between two MH swings.
func (aa *AutoAttacks) MainhandSwingSpeed() time.Duration {
	return aa.mh.curSwingDuration
}

// The amount of time between two OH swings.
func (aa *AutoAttacks) OffhandSwingSpeed() time.Duration {
	return aa.oh.curSwingDuration
}

// The amount of time between two ranged auto attacks.
func (aa *AutoAttacks) RangedSwingDuration() time.Duration {
	return aa.ranged.curSwingDuration
}

// Optionally replaces the given swing spell with an Agent-specified MH Swing replacer.
// This is for effects like Heroic Strike or Raptor Strike.
func (aa *AutoAttacks) MaybeReplaceMHSwing(sim *Simulation, mhSwingSpell *Spell) *Spell {
	if aa.mh.replaceSwing == nil {
		return mhSwingSpell
	}

	// Allow MH swing to be overridden for abilities like Heroic Strike.
	return aa.mh.replaceSwing(sim, mhSwingSpell)
}

func (aa *AutoAttacks) UpdateSwingTimers(sim *Simulation) {
	if !aa.enabled {
		return
	}

	if aa.AutoSwingRanged {
		aa.ranged.updateSwingDuration(aa.ranged.unit.RangedSwingSpeed())
		// ranged attack speed changes aren't applied mid-"swing"
	}

	if aa.AutoSwingMelee {
		oldSwingSpeed := aa.mh.curSwingSpeed
		aa.mh.updateSwingDuration(aa.mh.unit.SwingSpeed())
		f := oldSwingSpeed / aa.mh.curSwingSpeed

		if remainingSwingTime := aa.mh.swingAt - sim.CurrentTime; remainingSwingTime > 0 {
			aa.mh.swingAt = sim.CurrentTime + time.Duration(float64(remainingSwingTime)*f)
		}

		sim.rescheduleWeaponAttack(aa.mh.swingAt)
		if aa.midSwingCheck != nil {
			aa.scheduleMidSwingCheck(sim) // the halfway point moved with the new speed
		}

		if aa.IsDualWielding {
			aa.oh.updateSwingDuration(aa.mh.curSwingSpeed)

			if remainingSwingTime := aa.oh.swingAt - sim.CurrentTime; remainingSwingTime > 0 {
				aa.oh.swingAt = sim.CurrentTime + time.Duration(float64(remainingSwingTime)*f)
			}

			sim.rescheduleWeaponAttack(aa.oh.swingAt)
		}
	}
}

// Cancels ONLY the melee auto swings.
// Leaves ranged auto attacks completely untouched.
func (aa *AutoAttacks) CancelMeleeSwing(sim *Simulation) {
	if !aa.AutoSwingMelee || !aa.enabled {
		return
	}

	aa.mh.removeWeaponAttack(sim)
	aa.oh.removeWeaponAttack(sim)
}

// Re-enables ONLY the melee auto swings.
// If the background timer finished during the pause, they will instantly fire.
func (aa *AutoAttacks) EnableMeleeSwing(sim *Simulation) {
	if !aa.AutoSwingMelee || !aa.enabled {
		return
	}

	aa.mh.swingAt = max(aa.mh.swingAt, sim.CurrentTime, 0)
	aa.mh.addWeaponAttack(sim, aa.mh.unit.SwingSpeed())
	if aa.IsDualWielding {
		aa.oh.swingAt = max(aa.oh.swingAt, sim.CurrentTime, 0)
		aa.oh.addWeaponAttack(sim, aa.mh.unit.SwingSpeed())
	}
}

// StopMeleeUntil should be used whenever a non-melee spell is cast. It stops melee, then restarts it
// at end of cast, but with a reset swing timer (as if swings had just landed).
func (aa *AutoAttacks) StopMeleeUntil(sim *Simulation, readyAt time.Duration, desyncOH bool) {
	if !aa.AutoSwingMelee { // if not auto swinging, don't auto restart.
		return
	}

	aa.mh.swingAt = readyAt + aa.mh.curSwingDuration
	sim.rescheduleWeaponAttack(aa.mh.swingAt)

	if aa.IsDualWielding {
		aa.oh.swingAt = readyAt + aa.oh.curSwingDuration
		if desyncOH && !DisableMeleeDesyncForTesting {
			aa.oh.swingAt += aa.oh.curSwingDuration / 2
		}
		sim.rescheduleWeaponAttack(aa.oh.swingAt)
	}
}

// StopMainhandUntil restarts only the main-hand swing: the next one comes a full swing after readyAt,
// and the off hand keeps its timer. Heroic Throw does this on Warmane (combat logs, 6 of 6 casts).
func (aa *AutoAttacks) StopMainhandUntil(sim *Simulation, readyAt time.Duration) {
	if !aa.AutoSwingMelee {
		return
	}

	aa.mh.swingAt = readyAt + aa.mh.curSwingDuration
	sim.rescheduleWeaponAttack(aa.mh.swingAt)
}

// RestartMeleeAttack stops and restarts the melee attack, like the /tar player, /targetlasttarget,
// /startattack macro. Measured on Warmane with packet captures: the main hand is untouched, the off
// hand's next swing moves to half an off-hand swing from now unless it is already due later, and a
// queued Heroic Strike / Cleave is cancelled (OnMeleeAttackStop). The rotation decides whether to queue it
// again: presses made right before a swing are followed by the usual pre-swing Heroic Strike check.
func (aa *AutoAttacks) RestartMeleeAttack(sim *Simulation) {
	if !aa.AutoSwingMelee {
		return
	}

	if aa.onMeleeAttackStop != nil {
		aa.onMeleeAttackStop(sim)
	}

	if aa.IsDualWielding {
		aa.oh.swingAt = max(aa.oh.swingAt, sim.CurrentTime+aa.oh.curSwingDuration/2)
		sim.rescheduleWeaponAttack(aa.oh.swingAt)
	}
}

func (unit *Unit) initRestartAttack() {
	// A macro press is not a real cast: it must not fire "on cast" procs.
	flags := SpellFlagMeleeMetrics | SpellFlagNoOnCastComplete
	if unit.Type == EnemyUnit {
		// A target with no opponents (sparse raid) has no attack tables for its spell metrics to index into.
		flags |= SpellFlagNoMetrics
	}

	unit.restartAttackSpell = unit.GetOrRegisterSpell(SpellConfig{
		ActionID: ActionID{OtherID: proto.OtherAction_OtherActionRestartAttack},
		Flags:    flags,

		ApplyEffects: func(sim *Simulation, _ *Unit, _ *Spell) {
			unit.AutoAttacks.RestartMeleeAttack(sim)
		},
	})
}

// PressRestartAttack presses the /startattack macro once (see RestartMeleeAttack), logged as a cast so it shows
// in the timeline. It skips the cast checks: the macro works mid-cast and off the GCD.
func (unit *Unit) PressRestartAttack(sim *Simulation) {
	spell := unit.restartAttackSpell
	if sim.Log != nil {
		// The timeline only picks up casts logged with an Effective Time (SkipCastAndApplyEffects leaves it out).
		unit.Log(sim, "Casting %s (Cost = %0.03f, Cast Time = %s, Effective Time = %s)", spell.ActionID, 0.0, time.Duration(0), time.Duration(0))
		unit.Log(sim, "Completed cast %s", spell.ActionID)
	}
	spell.applyEffects(sim, unit.CurrentTarget)
}

// SetBeforeMeleeSwing registers a check that runs right before every melee swing and at the halfway
// point of every main-hand swing (the rotation's Sync/Desync Macro lines).
func (aa *AutoAttacks) SetBeforeMeleeSwing(beforeMeleeSwing func(sim *Simulation)) {
	aa.beforeMeleeSwing = beforeMeleeSwing
}

// scheduleMidSwingCheck runs the Sync/Desync Macro lines again at the halfway point of the current main-hand
// swing. A press there puts an off hand that is due before the main hand onto the main-hand swing (it
// lands half a swing after the press), which is how same-speed weapons are synced in game. The check
// follows the main hand: it moves with haste changes and with anything that reschedules the swing.
func (aa *AutoAttacks) scheduleMidSwingCheck(sim *Simulation) {
	if aa.midSwingCheck != nil {
		aa.midSwingCheck.Cancel(sim)
		aa.midSwingCheck = nil
	}
	if !aa.mh.enabled || aa.mh.swingAt == NeverExpires {
		return
	}

	aa.midSwingCheck = StartDelayedAction(sim, DelayedActionOptions{
		DoAt: max(sim.CurrentTime, aa.mh.swingAt-aa.mh.curSwingDuration/2),
		OnAction: func(sim *Simulation) {
			aa.midSwingCheck = nil
			if !aa.mh.enabled {
				return
			}
			if halfway := aa.mh.swingAt - aa.mh.curSwingDuration/2; halfway > sim.CurrentTime {
				aa.scheduleMidSwingCheck(sim) // the main hand was pushed back since this was scheduled
				return
			}
			aa.beforeMeleeSwing(sim)
		},
	})
}

// onHardcastComplete restarts both melee swing timers when a hard cast finishes (AutoAttackOptions.CastsBlockSwings).
func (aa *AutoAttacks) onHardcastComplete(sim *Simulation, spell *Spell) {
	if !aa.castsBlockSwings || !aa.enabled || (aa.keepSwingsAfterCast != nil && aa.keepSwingsAfterCast(spell)) {
		return
	}
	aa.StopMeleeUntil(sim, sim.CurrentTime, false)
}

// Delays all swing timers for the specified amount. Only used by Slam.
func (aa *AutoAttacks) DelayMeleeBy(sim *Simulation, delay time.Duration) {
	if delay <= 0 {
		return
	}

	aa.mh.swingAt += delay
	sim.rescheduleWeaponAttack(aa.mh.swingAt)

	if aa.IsDualWielding {
		aa.oh.swingAt += delay
		sim.rescheduleWeaponAttack(aa.oh.swingAt)
	}
}

func (aa *AutoAttacks) DelayRangedUntil(sim *Simulation, readyAt time.Duration) {
	if readyAt <= aa.ranged.swingAt {
		return
	}

	aa.ranged.swingAt = readyAt
	sim.rescheduleWeaponAttack(aa.ranged.swingAt)
}

// ResetRangedSwing restarts the ranged auto attack timer: the next shot comes a full (hasted)
// ranged swing from now. Used when the ranged weapon is swapped.
func (aa *AutoAttacks) ResetRangedSwing(sim *Simulation) {
	if !aa.AutoSwingRanged {
		return
	}

	aa.ranged.swingAt = sim.CurrentTime + aa.ranged.curSwingDuration
	sim.rescheduleWeaponAttack(aa.ranged.swingAt)
}

// Returns the time at which the next main-hand attack is due.
func (aa *AutoAttacks) MainhandSwingAt() time.Duration {
	return aa.mh.swingAt
}

// Returns the time at which the next attack will occur.
func (aa *AutoAttacks) NextAttackAt() time.Duration {
	return min(aa.mh.swingAt, aa.oh.swingAt)
}

// Returns the time at which the next ranged auto attack is due. The ranged timer keeps
// running while the shot can't be fired (moving / out of range).
func (aa *AutoAttacks) NextRangedAttackAt() time.Duration {
	return aa.ranged.swingAt
}

type PPMManager struct {
	procMasks   []ProcMask
	procChances []float64
}

// Returns whether the effect procced.
func (ppmm *PPMManager) Proc(sim *Simulation, procMask ProcMask, label string) bool {
	for i, m := range ppmm.procMasks {
		if m.Matches(procMask) {
			return sim.RandomFloat(label) < ppmm.procChances[i]
		}
	}
	return false
}

func (ppmm *PPMManager) Chance(procMask ProcMask) float64 {
	for i, m := range ppmm.procMasks {
		if m.Matches(procMask) {
			return ppmm.procChances[i]
		}
	}
	return 0
}

func (aa *AutoAttacks) NewPPMManager(ppm float64, procMask ProcMask) PPMManager {
	RecordProcRate(ProcRate{PPM: ppm})
	return aa.newPPMManager(ppm, procMask)
}

func (aa *AutoAttacks) newPPMManager(ppm float64, procMask ProcMask) PPMManager {
	// removed so ppm calculates even for the 70 degree angle mode
	//if !aa.AutoSwingMelee && !aa.AutoSwingRanged {
	//	return PPMManager{}
	//}

	ppmm := PPMManager{procMasks: make([]ProcMask, 0, 2), procChances: make([]float64, 0, 2)}

	mergeOrAppend := func(speed float64, mask ProcMask) {
		if speed == 0 || mask == 0 {
			return
		}

		if i := slices.Index(ppmm.procChances, speed); i != -1 {
			ppmm.procMasks[i] |= mask
			return
		}

		ppmm.procMasks = append(ppmm.procMasks, mask)
		ppmm.procChances = append(ppmm.procChances, speed)
	}

	mergeOrAppend(aa.mh.SwingSpeed, procMask&^ProcMaskRanged&^ProcMaskMeleeOH) // "everything else", even if not explicitly flagged MH
	mergeOrAppend(aa.oh.SwingSpeed, procMask&ProcMaskMeleeOH)
	mergeOrAppend(aa.ranged.SwingSpeed, procMask&ProcMaskRanged)

	for i := range ppmm.procChances {
		ppmm.procChances[i] *= ppm / 60
	}

	return ppmm
}

// Returns whether a PPM-based effect procced.
// Using NewPPMManager() is preferred; this function should only be used when
// the attacker is not known at initialization time.
func (aa *AutoAttacks) PPMProc(sim *Simulation, ppm float64, procMask ProcMask, label string, spell *Spell) bool {

	// removed so ppm calculates even for the 70 degree angle mode
	//if !aa.AutoSwingMelee && !aa.AutoSwingRanged {
	//	return false
	//}

	switch {
	case spell.ProcMask.Matches(procMask &^ ProcMaskMeleeOH &^ ProcMaskRanged):
		return sim.RandomFloat(label) < ppm*aa.mh.SwingSpeed/60.0
	case spell.ProcMask.Matches(procMask & ProcMaskMeleeOH):
		return sim.RandomFloat(label) < ppm*aa.oh.SwingSpeed/60.0
	case spell.ProcMask.Matches(procMask & ProcMaskRanged):
		return sim.RandomFloat(label) < ppm*aa.ranged.SwingSpeed/60.0
	}
	return false
}

func (unit *Unit) applyParryHaste() {
	if !unit.PseudoStats.ParryHaste || !unit.AutoAttacks.AutoSwingMelee {
		return
	}

	unit.RegisterAura(Aura{
		Label:    "Parry Haste",
		Duration: NeverExpires,
		OnReset: func(aura *Aura, sim *Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitTaken: func(aura *Aura, sim *Simulation, spell *Spell, result *SpellResult) {
			if !result.Outcome.Matches(OutcomeParry) {
				return
			}

			remainingTime := aura.Unit.AutoAttacks.mh.swingAt - sim.CurrentTime
			swingSpeed := aura.Unit.AutoAttacks.mh.curSwingDuration
			minRemainingTime := time.Duration(float64(swingSpeed) * 0.2) // 20% of Swing Speed
			defaultReduction := minRemainingTime * 2                     // 40% of Swing Speed

			if remainingTime <= minRemainingTime {
				return
			}

			parryHasteReduction := min(defaultReduction, remainingTime-minRemainingTime)
			newReadyAt := aura.Unit.AutoAttacks.mh.swingAt - parryHasteReduction
			if sim.Log != nil {
				aura.Unit.Log(sim, "MH Swing reduced by %s due to parry haste, will now occur at %s", parryHasteReduction, newReadyAt)
			}

			aura.Unit.AutoAttacks.mh.swingAt = newReadyAt
			sim.rescheduleWeaponAttack(newReadyAt)
		},
	})
}

// onDistanceChanged starts / stops auto attacks as weapons enter or leave their range
// after the unit moved (see movement.go). Only range *transitions* act, so a swing that
// was cancelled for another reason (e.g. a hunter casting Steady Shot) is never
// re-enabled just because the unit moved within range.
func (aa *AutoAttacks) onDistanceChanged(sim *Simulation, oldDistance float64) {
	if !aa.enabled {
		return
	}

	if aa.AutoSwingMelee {
		if wasInRange, inRange := aa.mh.isInRangeAt(oldDistance), aa.mh.IsInRange(); wasInRange != inRange {
			if inRange {
				aa.EnableMeleeSwing(sim)
			} else {
				aa.CancelMeleeSwing(sim)
			}
		}
	}

	if aa.AutoSwingRanged {
		if wasInRange, inRange := aa.ranged.isInRangeAt(oldDistance), aa.ranged.IsInRange(); wasInRange != inRange {
			if inRange && !aa.ranged.unit.Moving { // while moving, onMovementEnd resumes it
				aa.ranged.swingAt = max(aa.ranged.swingAt, sim.CurrentTime)
				aa.ranged.addWeaponAttack(sim, aa.ranged.unit.RangedSwingSpeed())
			} else {
				aa.ranged.removeWeaponAttack(sim)
			}
		}
	}
}

// Ranged auto attacks (Auto Shot, wands) can't be fired while moving. The swing timer keeps
// running, and a shot that came due during the movement fires as soon as the unit stops.
func (aa *AutoAttacks) onMovementStart(sim *Simulation) {
	if aa.enabled && aa.AutoSwingRanged {
		aa.ranged.removeWeaponAttack(sim)
	}
}

func (aa *AutoAttacks) onMovementEnd(sim *Simulation) {
	if aa.enabled && aa.AutoSwingRanged && !aa.ranged.enabled && aa.ranged.IsInRange() {
		aa.ranged.swingAt = max(aa.ranged.swingAt, sim.CurrentTime)
		aa.ranged.addWeaponAttack(sim, aa.ranged.unit.RangedSwingSpeed())
	}
}

// rangeBoundaries returns the distances at which an auto attack can enter or leave
// its range, used to schedule exact position updates during movement.
func (aa *AutoAttacks) rangeBoundaries() []float64 {
	var boundaries []float64
	for _, wa := range []*WeaponAttack{&aa.mh, &aa.oh, &aa.ranged} {
		if wa.MinRange != 0 {
			boundaries = append(boundaries, wa.MinRange)
		}
		if wa.MaxRange != 0 {
			boundaries = append(boundaries, wa.MaxRange)
		}
	}
	return boundaries
}
