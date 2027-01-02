package core

import (
	"math"
	"testing"
	"time"
)

// The automatic swaps pay the Ping on top of the reaction time while the Warmane Input Delay runs.
func TestMetaGemWeaveSwapDelay(t *testing.T) {
	character := &Character{Unit: Unit{inputDelayPlayer: true, InputDelayMax: 200 * time.Millisecond}}
	character.MetaGemWeave = MetaGemWeave{character: character, reactionTime: 30 * time.Millisecond}
	mgw := &character.MetaGemWeave

	on := &Simulation{ping: 50 * time.Millisecond, inputDelayEnabled: true}
	if got := mgw.swapDelay(on); got != 80*time.Millisecond {
		t.Fatalf("Input Delay on: got %v, want 80ms (reaction + Ping)", got)
	}
	off := &Simulation{ping: 50 * time.Millisecond, inputDelayEnabled: false}
	if got := mgw.swapDelay(off); got != 30*time.Millisecond {
		t.Fatalf("Input Delay off: got %v, want 30ms (reaction only)", got)
	}
}

func TestMetaGemWeaveCritMultiplier(t *testing.T) {
	character := &Character{}
	character.MetaGemWeave = MetaGemWeave{
		enabled:          true,
		mainGem:          Gem{ID: 41398}, // Relentless Earthsiege
		weaveGem:         Gem{ID: 41400}, // Thundering Skyflare
		critAlts:         map[float64]metaCritAlt{},
		critDamageActive: true,
	}
	mgw := &character.MetaGemWeave

	expect := func(label string, got float64, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-12 {
			t.Fatalf("%s: got %v, want %v", label, got, want)
		}
	}

	melee := character.MeleeCritMultiplier(1, 0.3)
	spell := character.DefaultSpellCritMultiplier()
	healing := character.DefaultHealingCritMultiplier()

	// Spells are built with the crit meta's bonus...
	expect("melee", melee, 1+(2*1.03-1)*1.3)
	expect("spell", spell, 1+(1.5*1.03-1))
	expect("healing (no crit-healing meta involved)", healing, 1.5)

	// ...which stays while Relentless is socketed...
	expect("melee, Relentless in", mgw.adjustCritMultiplier(melee), melee)

	// ...and is dropped while Thundering is.
	mgw.critDamageActive = false
	expect("melee, Thundering in", mgw.adjustCritMultiplier(melee), 1+(2-1)*1.3)
	expect("spell, Thundering in", mgw.adjustCritMultiplier(spell), 1.5)
	expect("healing, Thundering in", mgw.adjustCritMultiplier(healing), 1.5)

	// Values that didn't come from the crit formulas are left alone.
	expect("unknown value", mgw.adjustCritMultiplier(2.35), 2.35)
}
