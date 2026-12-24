package hunter

import (
	"fmt"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

// The trap lands 2 yd in front of the hunter. On Warmane it goes off when the target's centre is inside
// the trap model's box (1.0 x 0.9 yd) grown by 2.5 + 0.389 + the target's combat reach on every side,
// turned by a bug in GameObject::IsInRange so that the reach straight ahead depends on the compass facing
// (packet captures, 92/92 traps predicted). For a reach-1.5 boss it ranges from 4.81 yd (flat side
// ahead) to 6.9 yd (corner ahead). The sim doesn't know the facing, so it uses the reach that fires at
// every facing for any boss with reach 1.5 or more: 2 + 4.81 = 6.8 yd.
const explosiveTrapReach = 2.0 + 4.8

// A laid trap can't go off for its first second (packet captures; earliest seen at 0.991 s).
const explosiveTrapArmTime = time.Second

func (hunter *Hunter) registerExplosiveTrapSpell(timer *core.Timer) {
	hasGlyph := hunter.HasMajorGlyph(proto.HunterMajorGlyph_GlyphOfExplosiveTrap)
	bonusPeriodicDamageMultiplier := .10 * float64(hunter.Talents.TrapMastery)

	// The legacy trap weave models its own run-in, so it lays the trap regardless of distance.
	trapWeaveRunIn := false
	castTrapWeave := func(sim *core.Simulation, target *core.Unit) {
		trapWeaveRunIn = true
		hunter.ExplosiveTrap.Cast(sim, target)
		trapWeaveRunIn = false
	}

	// created 2 hidden "shadow" spells for traps 2 and 3.
	explosiveTrapDots := make([]*core.Spell, 2)
	for i := 0; i < 2; i++ {
		explosiveTrapDots[i] = hunter.RegisterSpell(core.SpellConfig{
			ActionID:    core.ActionID{SpellID: 49067, Tag: int32(i + 2)},
			SpellSchool: core.SpellSchoolFire,
			ProcMask:    core.ProcMaskSpellDamage,
			Flags:       core.SpellFlagNoOnCastComplete | core.SpellFlagNoMetrics | core.SpellFlagNoLogs,

			DamageMultiplierAdditive: 1 + .02*float64(hunter.Talents.TNT),
			CritMultiplier:           hunter.SpellCritMultiplier(1.0, 0.0),
			ThreatMultiplier:         1,

			Dot: core.DotConfig{
				IsAOE: true,
				Aura: core.Aura{
					Label: fmt.Sprintf("Explosive Trap Shadow DoT %d", i+1),
				},
				NumberOfTicks: 10,
				TickLength:    time.Second * 2,

				OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
					baseDamage := 90 + 0.1*dot.Spell.RangedAttackPower(target)

					hunter.ExplosiveTrap.DamageMultiplierAdditive += bonusPeriodicDamageMultiplier
					for _, aoeTarget := range sim.Encounter.ActiveTargetUnits {
						// 49065 has "Cannot miss" + "No Avoidance": ticks never miss.
						if hasGlyph {
							hunter.ExplosiveTrap.CalcAndDealPeriodicDamage(sim, aoeTarget, baseDamage, hunter.ExplosiveTrap.OutcomeMeleeSpecialCritOnly)
						} else {
							hunter.ExplosiveTrap.CalcAndDealPeriodicDamage(sim, aoeTarget, baseDamage, hunter.ExplosiveTrap.OutcomeAlwaysHit)
						}
					}
					hunter.ExplosiveTrap.DamageMultiplierAdditive -= bonusPeriodicDamageMultiplier
				},
			},
			ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
				spell.AOEDot().Apply(sim)
			},
		})
	}

	hunter.ExplosiveTrap = hunter.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 49067},
		SpellSchool: core.SpellSchoolFire,
		ProcMask:    core.ProcMaskSpellDamage,
		Flags:       core.SpellFlagAPL | core.SpellFlagNoJoWProc, // trap hit never procs JoW in-game (0/110)

		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			// With APL movement, a trap laid out of reach would never go off (targets don't move).
			// Prepull traps are laid where the boss gets pulled to.
			return sim.CurrentTime < 0 || trapWeaveRunIn || !hunter.UsesMovement() ||
				hunter.DistanceFromTarget < explosiveTrapReach
		},

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.19,
			Multiplier: 1 - 0.2*float64(hunter.Talents.Resourcefulness),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    timer,
				Duration: time.Second*30 - time.Second*2*time.Duration(hunter.Talents.Resourcefulness),
			},
		},

		DamageMultiplierAdditive: 1 + .02*float64(hunter.Talents.TNT),
		CritMultiplier:           hunter.SpellCritMultiplier(1.0, 0.0),
		ThreatMultiplier:         1,

		// Restore the real dot so the timeline shows actual ticks
		Dot: core.DotConfig{
			IsAOE: true,
			Aura: core.Aura{
				Label: "Explosive Trap",
			},
			NumberOfTicks: 10,
			TickLength:    time.Second * 2,

			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				baseDamage := 90 + 0.1*dot.Spell.RangedAttackPower(target)
				dot.Spell.DamageMultiplierAdditive += bonusPeriodicDamageMultiplier
				for _, aoeTarget := range sim.Encounter.ActiveTargetUnits {
					// 49065 has "Cannot miss" + "No Avoidance": ticks never miss.
					if hasGlyph {
						dot.Spell.CalcAndDealPeriodicDamage(sim, aoeTarget, baseDamage, dot.Spell.OutcomeMeleeSpecialCritOnly)
					} else {
						dot.Spell.CalcAndDealPeriodicDamage(sim, aoeTarget, baseDamage, dot.Spell.OutcomeAlwaysHit)
					}
				}
				dot.Spell.DamageMultiplierAdditive -= bonusPeriodicDamageMultiplier
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			triggerTrap := func() {
				for _, aoeTarget := range sim.Encounter.ActiveTargetUnits {
					baseDamage := sim.Roll(523, 671) + 0.1*spell.RangedAttackPower(aoeTarget)
					baseDamage *= sim.Encounter.AOECapMultiplier()
					// Initial hit is also 49065 ("Cannot miss"): crit roll only, no miss/block.
					spell.CalcAndDealDamage(sim, aoeTarget, baseDamage, spell.OutcomeMeleeSpecialCritOnly)
				}

				mainAoe := spell.AOEDot()

				if !mainAoe.IsActive() {
					mainAoe.Apply(sim)
					return
				}

				var dotToApply *core.Spell
				earliestExpiresAt := mainAoe.ExpiresAt()
				dotToApply = spell

				for _, dummySpell := range explosiveTrapDots {
					dummyAoe := dummySpell.AOEDot()
					if dummyAoe != nil {
						if !dummyAoe.IsActive() {
							dummySpell.Cast(sim, target)
							return
						}
						if dummyAoe.ExpiresAt() < earliestExpiresAt {
							earliestExpiresAt = dummyAoe.ExpiresAt()
							dotToApply = dummySpell
						}
					}
				}

				if dotToApply == spell {
					mainAoe.Apply(sim)
				} else {
					dotToApply.Cast(sim, target)
				}
			}

			if sim.CurrentTime < 0 {
				// Traps only last 30s.
				if sim.CurrentTime < -time.Second*30 {
					return
				}
			}

			// The trap goes off once it's armed, or when the fight starts for a prepull trap armed before then.
			core.StartDelayedAction(sim, core.DelayedActionOptions{
				DoAt: max(0, sim.CurrentTime+explosiveTrapArmTime),
				OnAction: func(sim *core.Simulation) {
					triggerTrap()
				},
			})
		},
	})

	timeToTrapWeave := time.Millisecond * time.Duration(hunter.Options.TimeToTrapWeaveMs)
	halfWeaveTime := timeToTrapWeave / 2
	hunter.TrapWeaveSpell = hunter.RegisterSpell(core.SpellConfig{
		ActionID: hunter.ExplosiveTrap.ActionID.WithTag(1),
		Flags:    core.SpellFlagNoOnCastComplete | core.SpellFlagNoMetrics | core.SpellFlagNoLogs | core.SpellFlagAPL,

		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			trapWeaveRunIn = true
			defer func() { trapWeaveRunIn = false }()
			return hunter.ExplosiveTrap.CanCast(sim, target)
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// Already within reach: lay it in place, no run-in.
			if hunter.UsesMovement() && hunter.DistanceFromTarget < explosiveTrapReach {
				hunter.ExplosiveTrap.Cast(sim, target)
				return
			}

			if sim.CurrentTime < 0 {
				hunter.mayMoveAt = sim.CurrentTime
			}
			// The run to the trap spot and back: two walks.
			hunter.CountWalksByHand(2)

			// Assume we started running after the most recent ranged auto, so that time
			// can be subtracted from the run in.
			reachLocationAt := hunter.mayMoveAt + halfWeaveTime
			layTrapAt := max(reachLocationAt, sim.CurrentTime)
			doneAt := layTrapAt + halfWeaveTime

			hunter.AutoAttacks.DelayRangedUntil(sim, doneAt+time.Millisecond*500)

			if layTrapAt == sim.CurrentTime {
				castTrapWeave(sim, target)
				if doneAt > hunter.GCD.ReadyAt() {
					hunter.GCD.Set(doneAt)
				}
			} else {
				// Make sure the GCD doesn't get used while we're waiting.
				hunter.WaitUntil(sim, doneAt)

				core.StartDelayedAction(sim, core.DelayedActionOptions{
					DoAt: layTrapAt,
					OnAction: func(sim *core.Simulation) {
						hunter.GCD.Reset()
						castTrapWeave(sim, target)
						if doneAt > hunter.GCD.ReadyAt() {
							hunter.GCD.Set(doneAt)
						}
					},
				})
			}
		},
	})
	// The weave keeps no metrics: its press shows on Explosive Trap, the trap it lays.
	hunter.TrapWeaveSpell.CreditPressesTo(hunter.ExplosiveTrap)
}
