package rogue

import (
	"slices"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (rogue *Rogue) NewAPLValue(rot *core.APLRotation, config *proto.APLValue) core.APLValue {
	switch config.Value.(type) {
	case *proto.APLValue_RogueExcessEnergy:
		return &APLValueRogueExcessEnergy{rogue: rogue}
	default:
		return nil
	}
}

// Energy left after reserving what the upcoming Slice and Dice, 5 CP Rupture and
// Expose Armor refreshes will need, the same way the feral druid's Excess Energy works:
// walk the refreshes in expiry order, and whatever the regen until each one can't cover
// has to come out of the current pool.
type APLValueRogueExcessEnergy struct {
	core.DefaultAPLValueImpl
	rogue *Rogue
}

func (value *APLValueRogueExcessEnergy) Type() proto.APLValueType {
	return proto.APLValueType_ValueTypeFloat
}

// The energy bar only re-runs the APL when energy crosses a threshold; this value also
// moves with time, so the APL has to be re-run on every energy tick.
func (value *APLValueRogueExcessEnergy) NeedsEveryEnergyTick() bool { return true }

type roguePendingRefresh struct {
	at   time.Duration
	cost float64
}

// Base energy regenerated between two times, including Vitality, Adrenaline Rush
// and Overkill but not Combat Potency or other procs.
func (rogue *Rogue) energyRegenBetween(from, to time.Duration) float64 {
	if to <= from {
		return 0
	}
	ticks := func(a, b time.Duration) float64 {
		if b <= a {
			return 0
		}
		return float64(b-a) / float64(core.EnergyTickDuration)
	}
	regen := rogue.EnergyTickMultiplier * core.EnergyPerTick * ticks(from, to)
	if rogue.AdrenalineRushAura != nil && rogue.AdrenalineRushAura.IsActive() {
		regen -= 1.0 * core.EnergyPerTick * ticks(max(from, rogue.AdrenalineRushAura.ExpiresAt()), to)
	}
	if rogue.OverkillAura != nil && rogue.OverkillAura.IsActive() {
		regen -= 0.3 * core.EnergyPerTick * ticks(max(from, rogue.OverkillAura.ExpiresAt()), to)
	}
	return regen
}

func (value *APLValueRogueExcessEnergy) GetFloat(sim *core.Simulation) float64 {
	rogue := value.rogue
	fightEnd := sim.CurrentTime + sim.GetRemainingDuration()
	pending := make([]roguePendingRefresh, 0, 3)

	// Below 3 CP the next Sinister Strikes are needed for the finisher anyway, and holding
	// them for its energy loses DPS (most of all with short low-CP Expose Armors).
	cp := rogue.ComboPoints()
	if aura := rogue.SliceAndDiceAura; aura != nil && aura.IsActive() && aura.ExpiresAt() < fightEnd && cp >= 3 {
		pending = append(pending, roguePendingRefresh{aura.ExpiresAt(), rogue.SliceAndDice.DefaultCast.Cost})
	}
	if rogue.Rupture != nil && cp == 5 {
		if dot := rogue.Rupture.CurDot(); dot.IsActive() && dot.ExpiresAt() < fightEnd-time.Second*10 {
			pending = append(pending, roguePendingRefresh{dot.ExpiresAt(), rogue.Rupture.DefaultCast.Cost})
		}
	}
	if rogue.ExposeArmor != nil && rogue.CurrentTarget != nil && cp >= 3 {
		if aura := rogue.ExposeArmorAuras.Get(rogue.CurrentTarget); aura.IsActive() && aura.ExpiresAt() < fightEnd {
			pending = append(pending, roguePendingRefresh{aura.ExpiresAt(), rogue.ExposeArmor.DefaultCast.Cost})
		}
	}
	slices.SortStableFunc(pending, func(a, b roguePendingRefresh) int {
		return int(a.at - b.at)
	})

	floating := 0.0
	prev := sim.CurrentTime
	for _, p := range pending {
		regen := rogue.energyRegenBetween(prev, p.at)
		if regen < p.cost {
			floating += p.cost - regen
			prev = p.at
		} else {
			// Regen covers it; the time spent regenerating this refresh's cost is
			// no longer available to the next one.
			rate := rogue.EnergyTickMultiplier * core.EnergyPerTick
			prev += time.Duration(p.cost / rate * float64(core.EnergyTickDuration))
		}
	}
	return rogue.CurrentEnergy() - floating
}

func (value *APLValueRogueExcessEnergy) String() string {
	return "Rogue Excess Energy()"
}
