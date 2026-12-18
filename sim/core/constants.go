package core

import (
	"time"
)

const CharacterLevel = 80

const GCDMin = time.Second * 1
const GCDDefault = time.Millisecond * 1500

// DefaultSpellQueueWindow is the default Warmane spell-queue window. When a
// cast follows another GCD cast back-to-back, the previous cast's "overhang"
// (the part of its cast time that extends past its GCD) lets this cast's GCD
// begin early, by up to the window. This is a non-Blizzlike client/server
// interaction unique to Warmane; it does not exist on Blizzlike realms.
// SimOptions.disable_spell_queue_window / spell_queue_window_ms override it
// per sim (Simulation.SpellQueueWindow).
const DefaultSpellQueueWindow = time.Millisecond * 400

const MaxMeleeRange = 5.0 // in yards

const DefaultAttackPowerPerDPS = 14.0
const ArmorPenPerPercentArmor = 13.99

const MissDodgeParryBlockCritChancePerDefense = 0.04

const DefenseRatingToChanceReduction = (1.0 / DefenseRatingPerDefense) * MissDodgeParryBlockCritChancePerDefense / 100

const ResilienceRatingPerCritDamageReductionPercent = ResilienceRatingPerCritReductionChance / 2.2
const ResilienceRatingPerDamageReductionPercent = ResilienceRatingPerCritReductionChance / 2

// Updated based on formulas supplied by InDebt on WoWSims Discord
const EnemyAutoAttackAPCoefficient = 1.0 / (14.0 * 177.0)

const AverageMagicPartialResistMultiplier = 0.94

// IDs for items used in core
const (
	ItemIDAtieshMage            = 22589
	ItemIDAtieshWarlock         = 22630
	ItemIDBraidedEterniumChain  = 24114
	ItemIDChainOfTheTwilightOwl = 24121
	ItemIDEyeOfTheNight         = 24116
	ItemIDJadePendantOfBlasting = 20966
	ItemIDTheLightningCapacitor = 28785
)

type Hand bool

const MainHand Hand = true
const OffHand Hand = false
