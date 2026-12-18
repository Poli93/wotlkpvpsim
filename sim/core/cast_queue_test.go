package core

import (
	"testing"
	"time"

	"github.com/wowsims/wotlk/sim/core/proto"
)

// These tests pin down the Warmane spell-queue mechanic (DefaultSpellQueueWindow).
// References:
//   - a cast that overhangs its GCD by O lets the next
//     spell's GCD start min(400ms, O) early. 1.4s cast -> next GCD 0.6s;
//     1.2s cast -> 0.8s; 1.0s cast -> no benefit.
//   - In-game logs: Wrath 0.94s -> Moonfire shows no shave (cast <= GCD has
//     no overhang); a >1s cast into an instant shaves the instant's GCD.

func ms(d int) time.Duration { return time.Duration(d) * time.Millisecond }

func TestQueueOverhang(t *testing.T) {
	cases := []struct {
		name     string
		castTime time.Duration
		gcd      time.Duration
		want     time.Duration
	}{
		{"1.4s cast over 1.0 GCD", ms(1400), ms(1000), ms(400)},
		{"1.2s cast over 1.0 GCD", ms(1200), ms(1000), ms(200)},
		{"1.0s cast, no overhang", ms(1000), ms(1000), 0},
		{"0.94s cast (Wrath), under GCD", ms(940), ms(1000), 0},
		{"instant, no cast time", 0, ms(1000), 0},
		{"GCD floored before overhang", ms(1100), ms(850), ms(100)}, // gcd floored to 1000
		{"off-GCD cast has no overhang", ms(1400), 0, 0},
		{"very long cast, uncapped overhang", ms(3500), ms(1000), ms(2500)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := queueOverhang(c.castTime, c.gcd); got != c.want {
				t.Errorf("queueOverhang(%v, %v) = %v, want %v", c.castTime, c.gcd, got, c.want)
			}
		})
	}
}

func TestEffectiveTimeWithQueue(t *testing.T) {
	cases := []struct {
		name         string
		gcd          time.Duration
		castTime     time.Duration
		prevOverhang time.Duration
		window       time.Duration
		want         time.Duration
	}{
		// instant after a cast with the given overhang.
		{"instant after 1.4s cast (overhang 0.4)", ms(1000), 0, ms(400), ms(400), ms(600)},
		{"instant after 1.2s cast (overhang 0.2)", ms(1000), 0, ms(200), ms(400), ms(800)},
		{"instant after 1.0s cast (no overhang)", ms(1000), 0, 0, ms(400), ms(1000)},
		// Cap: overhang larger than the 400ms window only ever shaves 400ms.
		{"instant after very long cast (cap at 400ms)", ms(1000), 0, ms(2500), ms(400), ms(600)},
		// Threshold log: Moonfire after Wrath 0.94s -> no shave.
		{"instant after sub-GCD cast (no shave)", ms(1000), 0, 0, ms(400), ms(1000)},
		// Short *cast* B: shave floors at B's own cast time, never below.
		{"0.8s cast after 1.4s cast", ms(1000), ms(800), ms(400), ms(400), ms(800)},
		{"0.7s cast after 1.4s cast", ms(1000), ms(700), ms(400), ms(400), ms(700)},
		// Long cast B is cast-bound: the early GCD is invisible.
		{"1.99s cast after long cast", ms(1000), ms(1990), ms(400), ms(400), ms(1990)},
		// Hasted GCD floored to 1.0s, then shaved (can dip below the floor).
		{"high-haste GCD floored then shaved", ms(850), 0, ms(400), ms(400), ms(600)},
		// Off-GCD casts are untouched.
		{"off-GCD cast", 0, 0, ms(400), ms(400), 0},
		// The window is a user option: a smaller window caps the shave lower, a larger one higher (still capped
		// by the overhang), 0 turns the queue off.
		{"200ms window caps a long overhang", ms(1000), 0, ms(2500), ms(200), ms(800)},
		{"200ms window, smaller overhang wins", ms(1000), 0, ms(150), ms(200), ms(850)},
		{"480ms window", ms(1000), 0, ms(2500), ms(480), ms(520)},
		{"480ms window capped by overhang", ms(1000), 0, ms(400), ms(480), ms(600)},
		{"window off", ms(1000), 0, ms(2500), 0, ms(1000)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := effectiveTimeWithQueue(c.gcd, c.castTime, c.prevOverhang, c.window)
			if got != c.want {
				t.Errorf("effectiveTimeWithQueue(gcd=%v, cast=%v, prevOverhang=%v, window=%v) = %v, want %v",
					c.gcd, c.castTime, c.prevOverhang, c.window, got, c.want)
			}
		})
	}
}

// TestSpellQueueWindowOptions pins down how SimOptions map to the sim's queue window.
func TestSpellQueueWindowOptions(t *testing.T) {
	cases := []struct {
		name string
		opts *proto.SimOptions
		want time.Duration
	}{
		{"unset = default 400ms", &proto.SimOptions{}, ms(400)},
		{"custom 200ms", &proto.SimOptions{SpellQueueWindowMs: 200}, ms(200)},
		{"custom 480ms", &proto.SimOptions{SpellQueueWindowMs: 480}, ms(480)},
		{"negative = explicit 0", &proto.SimOptions{SpellQueueWindowMs: -1}, 0},
		{"disabled", &proto.SimOptions{DisableSpellQueueWindow: true}, 0},
		{"disabled wins over a window", &proto.SimOptions{DisableSpellQueueWindow: true, SpellQueueWindowMs: 300}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := spellQueueWindowFromOptions(c.opts); got != c.want {
				t.Errorf("spellQueueWindowFromOptions(%v) = %v, want %v", c.opts, got, c.want)
			}
		})
	}
}

// TestSpellQueueConstants guards the values the mechanic depends on.
func TestSpellQueueConstants(t *testing.T) {
	if DefaultSpellQueueWindow != ms(400) {
		t.Errorf("DefaultSpellQueueWindow = %v, want 400ms", DefaultSpellQueueWindow)
	}
	if GCDMin != ms(1000) {
		t.Errorf("GCDMin = %v, want 1000ms (Warmane GCD floor)", GCDMin)
	}
}
