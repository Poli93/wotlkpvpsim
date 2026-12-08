package priest

import "github.com/wowsims/wotlk/sim/core"

// Healing multipliers as TrinityCore 3.3.5 stacks them (checked against Spell.dbc with tools/_dbcaudit): a heal's
// SPELLMOD_DAMAGE (or, for a hot's ticks, SPELLMOD_DOT) percents add up (Player::ApplySpellMod), and the healing
// done auras (aura 136: Blessed Resilience, Focused Power) multiply on top. AzerothCore
// multiplies the spell mods too.

// healingDoneMultiplier is Blessed Resilience's 1% and Focused Power's 2% a point of healing done.
func (priest *Priest) healingDoneMultiplier() float64 {
	return (1 + .01*float64(priest.Talents.BlessedResilience)) * (1 + .02*float64(priest.Talents.FocusedPower))
}

// healMultiplier is a heal's spell mods, added up, times the healing done auras.
func (priest *Priest) healMultiplier(spellMods ...float64) float64 {
	sum := 1.0
	for _, mod := range spellMods {
		sum += mod
	}
	return sum * priest.healingDoneMultiplier()
}

// healthPct is a unit's health percent, full for a unit without a health bar.
func healthPct(unit *core.Unit) float64 {
	if !unit.HasHealthBar() {
		return 1
	}
	return unit.CurrentHealthPercent()
}
