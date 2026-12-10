package core

import "slices"

// NewHealingPctAura registers an aura that changes the healing its unit receives by pct (aura 118,
// SPELL_AURA_MOD_HEALING_PCT). These don't stack with each other: TrinityCore's and AzerothCore's
// SpellHealingBonusTaken apply only the largest positive one (GetMaxPositiveAuraModifier) and the largest negative
// one. So Tree of Life (34123, 6%) and a Paladin's Improved Devotion Aura (63514, 6%) give 6% together, and under
// Guardian Spirit (40%) or Divine Hymn (10%) only the biggest bonus counts.
// TODO: Vampiric Blood, Spirit Bond and Mind Trauma are aura 118 too but still multiply on their own.
func (unit *Unit) NewHealingPctAura(config Aura, pct float64) *Aura {
	aura := unit.GetOrRegisterAura(config)
	aura.ApplyOnGain(func(aura *Aura, sim *Simulation) {
		unit.healingPctAuras = append(unit.healingPctAuras, pct)
		unit.updateHealingPctMult()
	})
	aura.ApplyOnExpire(func(aura *Aura, sim *Simulation) {
		if i := slices.Index(unit.healingPctAuras, pct); i >= 0 {
			unit.healingPctAuras = slices.Delete(unit.healingPctAuras, i, i+1)
		}
		unit.updateHealingPctMult()
	})
	return aura
}

func (unit *Unit) updateHealingPctMult() {
	best, worst := 0.0, 0.0
	for _, pct := range unit.healingPctAuras {
		best, worst = max(best, pct), min(worst, pct)
	}
	newMult := (1 + best) * (1 + worst)
	oldMult := unit.healingPctMult
	if oldMult == 0 {
		oldMult = 1
	}
	unit.PseudoStats.HealingTakenMultiplier *= newMult / oldMult
	unit.healingPctMult = newMult
}

// RegisterDeathSave adds an effect that can keep the unit alive through a lethal hit in a healing encounter
// (Guardian Spirit). It returns true when it saved the unit; the hit then deals no damage.
func (unit *Unit) RegisterDeathSave(save func(sim *Simulation) bool) {
	unit.deathSaves = append(unit.deathSaves, save)
}

func (unit *Unit) trySaveFromDeath(sim *Simulation) bool {
	for _, save := range unit.deathSaves {
		if save(sim) {
			return true
		}
	}
	return false
}
