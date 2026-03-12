package core

import (
	"github.com/wowsims/wotlk/sim/core/stats"
	"math"
)

// Could be in constants.go, but they won't be used anywhere else
// C values are divided by 100 so that we are working with 1% = 0.01
const Diminish_k_Druid = 0.972
const Diminish_k_Nondruid = 0.956
const Diminish_Cd_Druid = 116.890707 / 100
const Diminish_Cd_Nondruid = 88.129021 / 100
const Diminish_Cp = 47.003525 / 100
const Diminish_Cm = 16.000 / 100
const Diminish_kCd_Druid = (Diminish_k_Druid * Diminish_Cd_Druid)
const Diminish_kCd_Nondruid = (Diminish_k_Nondruid * Diminish_Cd_Nondruid)
const Diminish_kCp = (Diminish_k_Nondruid * Diminish_Cp)
const Diminish_kCm_Druid = (Diminish_k_Druid * Diminish_Cm)
const Diminish_kCm_Nondruid = (Diminish_k_Nondruid * Diminish_Cm)

// Diminishing Returns for tank avoidance
// Non-diminishing sources are added separately in spell outcome funcs

/*
func (unit *Unit) GetDiminishedDodgeChance() float64 {

	// undiminished Dodge % = D
	// diminished Dodge % = (D * Cd)/((k*Cd) + D)

	dodgeChance :=
		unit.stats[stats.Dodge]/DodgeRatingPerDodgeChance/100 +
			unit.stats[stats.Defense]*DefenseRatingToChanceReduction

	if unit.PseudoStats.CanParry {
		return (dodgeChance * Diminish_Cd_Nondruid) / (Diminish_kCd_Nondruid + dodgeChance)
	} else {
		return (dodgeChance * Diminish_Cd_Druid) / (Diminish_kCd_Druid + dodgeChance)
	}
}
*/

// a whim at fixing dodge order of operations
// refactor DR formula to support undiminished base stats
/*
func (unit *Unit) GetDiminishedDodgeChance() float64 {

	// undiminished Dodge % = D
	// diminished Dodge % = (D * Cd)/((k*Cd) + D)

	totalRating := unit.stats[stats.Dodge]

	// subtract the exempt rating no subject to DR, hackfix to handle it here so UI still gets default stats.Dodge
	diminishableRating := totalRating - unit.PseudoStatsDodgeRatingExempt

	if diminishableRating < 0 {
		diminishableRating = 0
	}

	dodgeChance := diminishableRating/DodgeRatingPerDodgeChance/100 +
		unit.stats[stats.Defense]*DefenseRatingToChanceReduction

	if unit.PseudoStats.CanParry {
		return (dodgeChance * Diminish_Cd_Nondruid) / (Diminish_kCd_Nondruid + dodgeChance)
	} else {
		return (dodgeChance * Diminish_Cd_Druid) / (Diminish_kCd_Druid + dodgeChance)
	}
}
*/

/*
func (unit *Unit) GetDiminishedDodgeChance() float64 {
	// 1. Calculate undiminished dodge from raw Gear/Enchant Rating
	// Since we removed AddStatDependency, this pool is now mathematically pure
	gearDodgeChance := unit.stats[stats.Dodge] / DodgeRatingPerDodgeChance / 100

	// 2. Floor the Total Agility to perfectly mirror the WoW Client's integer truncation
	flooredAgi := math.Floor(unit.stats[stats.Agility])

	// 3. Isolate the Bonus Agility (from Kings, totems, etc.) and convert directly to %
	bonusAgi := math.Max(0, flooredAgi-unit.PseudoStats.BaseAgility)
	bonusAgiDodgeChance := bonusAgi * unit.PseudoStats.DodgePerAgility

	// 4. Calculate Defense contribution
	defenseDodgeChance := unit.stats[stats.Defense] * DefenseRatingToChanceReduction

	// 5. Total Diminishable Dodge Chance (D)
	dodgeChance := gearDodgeChance + bonusAgiDodgeChance + defenseDodgeChance

	fmt.Printf("DEBUG AVOIDANCE: Diminished: %.6f | \n", ((unit.PseudoStats.BaseDodge + (dodgeChance*Diminish_Cd_Druid)/(Diminish_kCd_Druid+dodgeChance)) * 100))
	// 6. Apply Diminishing Returns formula
	if unit.PseudoStats.CanParry {
		return (dodgeChance * Diminish_Cd_Nondruid) / (Diminish_kCd_Nondruid + dodgeChance)
	} else {
		return (dodgeChance * Diminish_Cd_Druid) / (Diminish_kCd_Druid + dodgeChance)
	}
} */

/*
func (unit *Unit) GetDiminishedDodgeChance() float64 {
	// 1. Calculate undiminished dodge from raw Gear/Enchant Rating (Xdr)
	// Text: Xdr = Gdr / Cr (Rating Constant = 45.25)
	gearDodgeChance := (unit.stats[stats.Dodge] / 45.25) / 100.0

	// 2. Isolate the Green Agility (Xga)
	// Using Floor to mirror client integer truncation for stats
	flooredAgi := math.Floor(unit.stats[stats.Agility])
	greenAgi := math.Max(0, flooredAgi-unit.PseudoStats.BaseAgility)

	// Text: Xga = Ga / Cpa
	bonusAgiDodgeChance := greenAgi * unit.PseudoStats.DodgePerAgility

	// 3. Calculate Defense contribution (Xdef)
	// Text emphasizes: "Dividing your defense rating by the defense constant is ALWAYS rounded"
	// Cdef = 4.92, Cdefm = 0.04
	defenseRating := unit.stats[stats.Defense]
	defenseDodgeChance := (math.Round(defenseRating / 4.92) * 0.04) / 100.0

	// 4. Total Diminishable Dodge Chance (D)
	dodgeChance := gearDodgeChance + bonusAgiDodgeChance + defenseDodgeChance

	// 5. Apply Diminishing Returns formula (Xd)
	// Note: Assumes Diminish_Cd_Nondruid and Diminish_kCd_Nondruid in your core package
	// are already scaled correctly for decimal math (e.g. 0.88129021).
	if unit.PseudoStats.CanParry {
		return (dodgeChance * Diminish_Cd_Nondruid) / (Diminish_kCd_Nondruid + dodgeChance)
	} else {
		return (dodgeChance * Diminish_Cd_Druid) / (Diminish_kCd_Druid + dodgeChance)
	}
} */

func (unit *Unit) GetDiminishedDodgeChance() float64 {
	// 1. Force 32-bit float math and strip fractional rating bugs
	dodgeRating := float32(math.Floor(unit.stats[stats.Dodge]))
	gearDodgeChance := dodgeRating / float32(45.25)

	// 2. Isolate Green Agility (Xga)
	flooredAgi := float32(math.Floor(unit.stats[stats.Agility]))
	baseAgi := float32(unit.PseudoStats.BaseAgility)
	greenAgi := float32(math.Max(0, float64(flooredAgi-baseAgi)))

	// Cpa = 59.88023952
	bonusAgiDodgeChance := greenAgi / float32(59.88023952)

	// 3. Calculate Defense contribution (Xdef)
	defenseRating := float64(math.Floor(unit.stats[stats.Defense]))
	defenseDodgeChance := float32(math.Round(defenseRating/4.92)) * float32(0.04)

	// 4. Total Diminishable Dodge Percentage (Working in whole numbers e.g., 3.75)
	dodgeChanceWhole := gearDodgeChance + bonusAgiDodgeChance + defenseDodgeChance

	// 5. Apply Diminishing Returns formula using explicit 32-bit constants
	var diminishedDodgeWhole float32

	if unit.PseudoStats.CanParry {
		// Non-Druid Dodge Constants
		Cd := float32(88.129021)
		Ck := float32(0.956)
		diminishedDodgeWhole = (dodgeChanceWhole * Cd) / (dodgeChanceWhole + (Ck * Cd))
	} else {
		// Druid Dodge Constants
		Cd := float32(116.890707)
		Ck := float32(0.972)
		diminishedDodgeWhole = (dodgeChanceWhole * Cd) / (dodgeChanceWhole + (Ck * Cd))
	}

	// Convert back to standard decimal float64 for the simulator's core loop
	return float64(diminishedDodgeWhole) / 100.0
}

/*
func (unit *Unit) GetDiminishedParryChance() float64 {

	// undiminished Parry % = P
	// diminished Parry % = (P * Cp)/((k*Cp) + P)

	parryChance :=
		unit.stats[stats.Parry]/ParryRatingPerParryChance/100 +
			unit.stats[stats.Defense]*DefenseRatingToChanceReduction

	return (parryChance * Diminish_Cp) / (Diminish_kCp + parryChance)

} */

/*
func (unit *Unit) GetDiminishedParryChance() float64 {
	// 1. Calculate Parry from Parry Rating (Xpr)
	// CRITICAL FIX: Must be rounded to 2 decimal places BEFORE DR math
	// Gpr / Cr (Rating Constant = 45.25)
	rawParryPercentage := unit.stats[stats.Parry] / 45.25
	roundedParryPercentage := math.Round(rawParryPercentage*100) / 100.0

	// 2. Calculate Defense contribution (Xdef)
	// Same as Dodge: Round(Defense / 4.92) * 0.04
	defenseRating := unit.stats[stats.Defense]
	defenseParryPercentage := math.Round(defenseRating / 4.92) * 0.04

	// 3. Total Diminishable Parry Percentage
	// Note: We are working in whole numbers (e.g. 7.36 + 6.52) to match the text's DR formula
	parryChanceWhole := roundedParryPercentage + defenseParryPercentage

	// 4. Apply Diminishing Returns formula (Xp)
	// Cp (Parry Constant) = 47.003525
	// Ck (K Constant) = 0.956
	diminishedParryWhole := (parryChanceWhole * 47.003525) / (parryChanceWhole + (0.956 * 47.003525))

	// Convert back to a standard decimal float for the simulator's backend (e.g., 0.1067)
	return diminishedParryWhole / 100.0
} */

/*
func (unit *Unit) GetDiminishedParryChance() float64 {
	// 1. Calculate raw Parry from Parry Rating (Xpr)
	rawParryPercentage := unit.stats[stats.Parry] / 45.25

	// 2. Calculate raw Defense contribution (Xdef)
	// Removed math.Round to let the exact fraction pass through
	defenseRating := unit.stats[stats.Defense]
	defenseParryPercentage := (defenseRating / 4.92) * 0.04

	// 3. Total Diminishable Parry Percentage (D)
	parryChance := rawParryPercentage + defenseParryPercentage

	// 4. Apply Diminishing Returns formula (Xp)
	// Cp (Parry Constant) = 47.003525
	// Ck (K Constant) = 0.956
	diminishedParry := (parryChance * 47.003525) / (parryChance + (0.956 * 47.003525))

	// Return the raw float for the simulator backend
	return diminishedParry / 100.0
} */

func (unit *Unit) GetDiminishedParryChance() float64 {
	// 1. Strip fractional rating bugs and force 32-bit float math
	// We floor the stat first because WoW ratings are strictly whole integers
	parryRating := float32(math.Floor(unit.stats[stats.Parry]))
	rawParryPercentage := parryRating / float32(45.25)

	// 2. Calculate Defense contribution
	defenseRating := float64(math.Floor(unit.stats[stats.Defense]))
	defenseParryPercentage := float32(math.Round(defenseRating/4.92)) * float32(0.04)

	// 3. Total Diminishable Parry Percentage
	parryChanceWhole := rawParryPercentage + defenseParryPercentage

	// 4. Apply Diminishing Returns formula using explicit 32-bit constants
	Cp := float32(47.003525)
	Ck := float32(0.956)

	diminishedParryWhole := (parryChanceWhole * Cp) / (parryChanceWhole + (Ck * Cp))

	// Convert back to float64 for the Go simulator's core loop
	return float64(diminishedParryWhole) / 100.0
}

func (unit *Unit) GetDiminishedMissChance() float64 {

	// undiminished Miss % = M
	// diminished Miss % = (M * Cm)/((k*Cm) + M)

	missChance := unit.stats[stats.Defense] * DefenseRatingToChanceReduction

	if unit.PseudoStats.CanParry {
		return (missChance * Diminish_Cm) / (Diminish_kCm_Nondruid + missChance)
	} else {
		return (missChance * Diminish_Cm) / (Diminish_kCm_Druid + missChance)
	}
}
