package druid

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/stats"
)

var ItemSetThunderheartRegalia = core.NewItemSet(core.ItemSet{
	Name: "Thunderheart Regalia",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Implemented in moonfire.go
		},
		4: func(agent core.Agent) {
			// Implemented in starfire.go
		},
	},
})

var ItemSetThunderheartHarness = core.NewItemSet(core.ItemSet{
	Name: "Thunderheart Harness",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Implemented in mangle.go.
		},
		4: func(agent core.Agent) {
			// Implemented in swipe.go.
		},
	},
})

// T7 Balance
var ItemSetDreamwalkerGarb = core.NewItemSet(core.ItemSet{
	Name: "Dreamwalker Garb",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			//Your Insect Swarm deals an additional 10% damage.
			// Implemented in insect_swarm.go.
		},
		4: func(agent core.Agent) {
			// Your Wrath and Starfire spells gain an additional 5% critical strike chance.
			// Implemented in spell files.
		},
	},
})

// T8 Balance
var ItemSetNightsongGarb = core.NewItemSet(core.ItemSet{
	Name: "Nightsong Garb",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Increases the bonus granted by Eclipse for Starfire and Wrath by 7%.
			// Implemented in spell files.
		},
		4: func(agent core.Agent) {
			core.RecordProcRate(core.ProcRate{Chance: 0.08})
			// Each time your Insect Swarm deals damage, it has a chance to make your next Starfire cast within 10 sec instant.
			// Implemented in spell files.
		},
	},
})

// T9 Balance
var ItemSetMalfurionsRegalia = core.NewItemSet(core.ItemSet{
	Name:            "Malfurion's Regalia",
	AlternativeName: "Runetotem's Regalia",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// Your Moonfire ability now has a chance for its periodic damage to be critical strikes.
			// Implemented in moonfire.go
		},
		4: func(agent core.Agent) {
			// Increases the damage done by your Starfire and Wrath spells by 4%.
			// Implemented in starfire.go and wrath.go
		},
	},
})

// T10 Balance
var ItemSetLasherweaveRegalia = core.NewItemSet(core.ItemSet{
	Name: "Lasherweave Regalia",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// When you gain Clearcasting from your Omen of Clarity talent, you deal 15% additional Nature and Arcane damage for 6 sec.
			// Implemented in talents.go
		},
		4: func(agent core.Agent) {
			// Your critical strikes from Starfire and Wrath cause the target to languish for an additional 7% of your spell's damage over 4 sec.
			druid := agent.(DruidAgent).GetDruid()

			druid.Languish = druid.RegisterSpell(Any, core.SpellConfig{
				ActionID:         core.ActionID{SpellID: 71023},
				SpellSchool:      core.SpellSchoolNature,
				ProcMask:         core.ProcMaskProc | core.ProcMaskNotInSpellbook,
				Flags:            core.SpellFlagIgnoreModifiers,
				DamageMultiplier: 1,
				ThreatMultiplier: 1,

				Dot: core.DotConfig{
					Aura: core.Aura{
						Label: "Languish",
					},
					NumberOfTicks: 2,
					TickLength:    time.Second * 2,

					OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
						dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeTick)
					},
				},
				ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
					spell.SpellMetrics[target.UnitIndex].Hits++
					spell.Dot(target).ApplyOrReset(sim)
				},
			})

			druid.RegisterAura(core.Aura{
				Label:    "Languish proc",
				Duration: core.NeverExpires,
				OnReset: func(aura *core.Aura, sim *core.Simulation) {
					aura.Activate(sim)
				},
				OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
					if !druid.Starfire.IsEqual(spell) && !druid.Wrath.IsEqual(spell) {
						return
					}
					if result.DidCrit() {
						dot := druid.Languish.Dot(result.Target)

						newDamage := result.Damage * 0.07
						outstandingDamage := core.TernaryFloat64(dot.IsActive(), dot.SnapshotBaseDamage*float64(dot.NumberOfTicks-dot.TickCount), 0)

						dot.SnapshotAttackerMultiplier = 1
						dot.SnapshotBaseDamage = (outstandingDamage + newDamage) / 2.0
						druid.Languish.Cast(sim, result.Target)
					}
				},
			})
		},
	},
})

var ItemSetGladiatorsWildhide = core.NewItemSet(core.ItemSet{
	Name: "Gladiator's Wildhide",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			druid := agent.(DruidAgent).GetDruid()
			druid.AddStat(stats.SpellPower, 29)
			druid.AddStat(stats.Resilience, 100)
		},
		4: func(agent core.Agent) {
			core.RecordProcRate(core.ProcRate{Chance: 0.15})
			druid := agent.(DruidAgent).GetDruid()
			druid.AddStat(stats.SpellPower, 88)

			percentReduction := float64(time.Millisecond*1500) / float64(druid.starfireCastTime())
			swiftStarfireAura := druid.RegisterAura(core.Aura{
				Label:    "Swift Starfire",
				ActionID: core.ActionID{SpellID: 46832},
				Duration: time.Second * 15,
				OnGain: func(aura *core.Aura, sim *core.Simulation) {
					druid.Starfire.CastTimeMultiplier -= percentReduction
				},
				OnExpire: func(aura *core.Aura, sim *core.Simulation) {
					druid.Starfire.CastTimeMultiplier += percentReduction
				},
				OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
					if druid.Starfire.IsEqual(spell) {
						aura.Deactivate(sim)
					}
				},
			})

			druid.RegisterAura(core.Aura{
				Label:    "Swift Starfire trigger",
				Duration: core.NeverExpires,
				OnReset: func(aura *core.Aura, sim *core.Simulation) {
					aura.Activate(sim)
				},
				OnCastComplete: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell) {
					if druid.Wrath.IsEqual(spell) && sim.RandomFloat("Swift Starfire proc") > 0.85 {
						swiftStarfireAura.Activate(sim)
					}
				},
			})
		},
	},
})

var ItemSetGladiatorsSanctuary = core.NewItemSet(core.ItemSet{
	Name: "Gladiator's Sanctuary",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			agent.GetCharacter().AddStat(stats.Resilience, 100)
			agent.GetCharacter().AddStat(stats.AttackPower, 50)
		},
		4: func(agent core.Agent) {
			agent.GetCharacter().AddStat(stats.AttackPower, 150)
		},
	},
})

var ItemSetNightsongBattlegear = core.NewItemSet(core.ItemSet{
	Name: "Nightsong Battlegear",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			core.RecordProcRate(core.ProcRate{Chance: 0.02, ICD: time.Second * 15})
			druid := agent.(DruidAgent).GetDruid()
			// The periodic damage dealt by your Rake, Rip, and Lacerate abilities
			// has a chance to cause you to enter a Clearcasting state.
			// (Proc chance: 2%, 15s cooldown)

			// APL Indicator
			core.MakePermanent(druid.RegisterAura(core.Aura{
				Label:    "Feral T8 2P",
				ActionID: core.ActionID{SpellID: 64752},
			}))

			procChance := 0.02

			cca := druid.GetAura("Clearcasting")

			icd := core.Cooldown{
				Timer:    druid.NewTimer(),
				Duration: time.Second * 15,
			}

			druid.RegisterAura(core.Aura{
				Label:    "Nightsong 2pc",
				Duration: core.NeverExpires,
				OnReset: func(aura *core.Aura, sim *core.Simulation) {
					aura.Activate(sim)
					cca = druid.GetAura("Clearcasting")
					cca.Icd = &icd
					if cca == nil {
						panic("no valid clearcasting aura")
					}
				},
				OnPeriodicDamageDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
					if !druid.Rake.IsEqual(spell) && !druid.Rip.IsEqual(spell) && !druid.Lacerate.IsEqual(spell) {
						return
					}
					if !icd.IsReady(sim) {
						return
					}
					if sim.RandomFloat("Nightsong 2pc") < procChance {
						icd.Use(sim)
						cca.Activate(sim)
					}
				},
			})
		},
		4: func(agent core.Agent) {
			druid := agent.(DruidAgent).GetDruid()

			// APL Indicator
			core.MakePermanent(druid.RegisterAura(core.Aura{
				Label:    "Feral T8 4P",
				ActionID: core.ActionID{SpellID: 64754},
			}))
			// Implemented in savage roar
		},
	},
})

var ItemSetLasherweaveBattlegear = core.NewItemSet(core.ItemSet{
	Name: "Lasherweave Battlegear",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// implemented in skills
		},
		4: func(agent core.Agent) {
			// implemented in skills
		},
	},
})

var ItemSetDreamwalkerBattlegear = core.NewItemSet(core.ItemSet{
	Name: "Dreamwalker Battlegear",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// implemented in skills
			druid := agent.(DruidAgent).GetDruid()
			// fake buff as APL Indicator
			core.MakePermanent(druid.RegisterAura(core.Aura{
				Label:    "Feral T7 2P",
				ActionID: core.ActionID{SpellID: 60141},
			}))
		},
		4: func(agent core.Agent) {
			// implemented in skills
			druid := agent.(DruidAgent).GetDruid()
			// fake buff as APL Indicator
			// APL Indicator
			core.MakePermanent(druid.RegisterAura(core.Aura{
				Label:    "Feral T7 4P",
				ActionID: core.ActionID{SpellID: 60142},
			}))
		},
	},
})

var ItemSetMalfurionsBattlegear = core.NewItemSet(core.ItemSet{
	Name:            "Malfurion's Battlegear",
	AlternativeName: "Runetotem's Battlegear",
	Bonuses: map[int32]core.ApplyEffect{
		2: func(agent core.Agent) {
			// implemented in skills
		},
		4: func(agent core.Agent) {
			// implemented in skills
		},
	},
})

// registerRelicEffect makes an idol's proc/buff aura active only while that idol is
// equipped in the ranged (relic) slot. It replaces core.MakePermanent for relic effects:
//   - When relic swapping is unused, the idol is always equipped, so the aura activates on
//     every reset exactly like a permanent aura.
//   - When the idol is swapped in/out via the Relic Swap widget, the buff is added/removed
//     as it enters/leaves the slot (the previous idol's buff is removed, the new one applied).
//
// Reset ordering is handled by RelicSwap.reset: the per-iteration un-swap re-fires the swap
// callbacks after auras have reset, leaving the correct idol active.
func (druid *Druid) registerRelicEffect(itemID int32, aura *core.Aura) *core.Aura {
	aura.Duration = core.NeverExpires

	// A relic held in the swap set must not contribute to the gear-phase stat snapshot
	// (e.g. Idol of the Raven Goddess's flat crit) - it only applies once swapped in.
	if druid.Ranged().ID != itemID {
		aura.BuildPhase = core.CharacterBuildPhaseNone
	}

	aura.OnReset = func(aura *core.Aura, sim *core.Simulation) {
		if druid.Ranged().ID == itemID {
			aura.Activate(sim)
		}
	}
	druid.RegisterOnRelicSwap(func(sim *core.Simulation) {
		if druid.Ranged().ID == itemID {
			aura.Activate(sim)
		} else {
			aura.Deactivate(sim)
		}
	})
	return aura
}

type idolProcAura struct {
	itemID int32
	aura   *core.Aura
}

// registerIdolProc marks auras as the proc buff(s) of an idol. Only one idol's proc buff
// can be up at a time: when an idol procs, it replaces any proc buff still running from
// a different idol (e.g. idolweaving Idol of Mutilation with Idol of the Crying Moon).
// Passive idol effects (flat Shred/Rip/etc bonuses, Idol of the Raven Goddess crit) are
// not proc buffs, so they coexist with any active proc - e.g. an Idol of Mutilation
// Agility proc keeps running after swapping to Idol of the Ravenous Beast for Shred.
// A refresh of an already-active proc doesn't count as a new proc.
func (druid *Druid) registerIdolProc(itemID int32, auras ...*core.Aura) {
	for _, aura := range auras {
		druid.idolProcAuras = append(druid.idolProcAuras, idolProcAura{itemID: itemID, aura: aura})
		aura.ApplyOnGain(func(_ *core.Aura, sim *core.Simulation) {
			for _, other := range druid.idolProcAuras {
				if other.itemID != itemID && other.aura.IsActive() {
					other.aura.Deactivate(sim)
				}
			}
		})
	}
}

// Idol-dependent flat spell bonuses, read live from the relic slot so they react to a
// mid-fight relic swap instead of being snapshotted once at spell registration. Each spell's
// ApplyEffects / Dot snapshot calls these instead of capturing the value in a closure.

// Shred: Idol of the Wild (29390, +88) and Idol of the Ravenous Beast (40713, +203).
func (druid *Druid) shredFlatDamageBonus() float64 {
	return (666 +
		core.TernaryFloat64(druid.Ranged().ID == 29390, 88, 0) +
		core.TernaryFloat64(druid.Ranged().ID == 40713, 203, 0)) / 2.25
}

// Rip combo-point coefficient: Idol of Feral Shadows (28372, +7) and Idol of Worship (39757, +21).
func (druid *Druid) ripComboPointCoeff() float64 {
	coeff := 93.0
	switch druid.Ranged().ID {
	case 28372: // Idol of Feral Shadows
		coeff += 7
	case 39757: // Idol of Worship
		coeff += 21
	}
	return coeff
}

// Ferocious Bite damage per combo point: Idol of the Corruptor... (25667, +14).
func (druid *Druid) ferociousBiteDmgPerComboPoint() float64 {
	return 290.0 + core.TernaryFloat64(druid.Ranged().ID == 25667, 14, 0)
}

// Lacerate initial + tick damage: Idol of Ursoc (27744, +8 to each).
func (druid *Druid) lacerateInitialDamage() float64 {
	return 88.0 + core.TernaryFloat64(druid.Ranged().ID == 27744, 8, 0)
}

func (druid *Druid) lacerateTickDamage() float64 {
	return 320.0/5 + core.TernaryFloat64(druid.Ranged().ID == 27744, 8, 0)
}

// Maul flat base damage: Idol of Brutality (23198, +50) and Idol of Perspicacious Attacks (38365, +120).
func (druid *Druid) maulFlatBaseDamage() float64 {
	dmg := 578.0
	switch druid.Ranged().ID {
	case 23198: // Idol of Brutality
		dmg += 50
	case 38365: // Idol of Perspicacious Attacks
		dmg += 120
	}
	return dmg
}

// Swipe (Bear) flat base damage: Idol of Brutality (23198, +10) and Idol of Perspicacious Attacks (38365, +24).
func (druid *Druid) swipeBearFlatBaseDamage() float64 {
	dmg := 108.0
	switch druid.Ranged().ID {
	case 23198: // Idol of Brutality
		dmg += 10
	case 38365: // Idol of Perspicacious Attacks
		dmg += 24
	}
	return dmg
}

// Wrath flat damage: Idol of the Avenger (31025, +25) and Idol of Steadfast Renewal (40712, +70).
func (druid *Druid) wrathIdolFlatDamage() float64 {
	return core.TernaryFloat64(druid.Ranged().ID == IdolAvenger, 25, 0) +
		core.TernaryFloat64(druid.Ranged().ID == IdolSteadfastRenewal, 70, 0)
}

// Starfire idol spell power: Ivory Moongoddess (27518, +55) and Shooting Star (40321, +165).
func (druid *Druid) starfireIdolSpellPower() float64 {
	return core.TernaryFloat64(druid.Ranged().ID == 27518, 55, 0) +
		core.TernaryFloat64(druid.Ranged().ID == 40321, 165, 0)
}

// Insect Swarm idol spell power: Idol of the Crying Wind (45270, +374).
func (druid *Druid) insectSwarmIdolSpellPower() float64 {
	return core.TernaryFloat64(druid.Ranged().ID == CryingWind, 374, 0)
}

func init() {

	core.NewItemEffect(32486, func(agent core.Agent) {
		core.RecordProcRate(core.ProcRate{Chance: 0.25, Label: "on Starfire"})
		core.RecordProcRate(core.ProcRate{Chance: 0.4, Label: "on Mangle"})
		druid := agent.(DruidAgent).GetDruid()

		// Not in the game yet so cant test; this logic assumes that:
		// - does not affect the starfire which procs it
		// - can proc off of any completed cast, not just hits
		actionID := core.ActionID{ItemID: 32486}

		var procAura *core.Aura
		if druid.InForm(Moonkin) {
			procAura = druid.NewTemporaryStatsAura("Ashtongue Talisman Proc", actionID, stats.Stats{stats.SpellPower: 150}, time.Second*8)
		} else if druid.InForm(Bear | Cat) {
			procAura = druid.NewTemporaryStatsAura("Ashtongue Talisman Proc", actionID, stats.Stats{stats.Strength: 140}, time.Second*8)
		} else {
			return
		}

		core.MakePermanent(druid.RegisterAura(core.Aura{
			Label: "Ashtongue Talisman",
			OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !result.Landed() {
					return
				}
				if druid.Starfire.IsEqual(spell) {
					if sim.RandomFloat("Ashtongue Talisman") < 0.25 {
						procAura.Activate(sim)
					}
				} else if druid.IsMangle(spell) {
					if sim.RandomFloat("Ashtongue Talisman") < 0.4 {
						procAura.Activate(sim)
					}
				}
			},
		}))
	})

	core.NewItemEffect(32257, func(agent core.Agent) {
		druid := agent.(DruidAgent).GetDruid()

		procAura := druid.NewTemporaryStatsAura("Idol of the White Stag Proc", core.ActionID{SpellID: 41037}, stats.Stats{stats.AttackPower: 94}, time.Second*20)

		druid.registerIdolProc(32257, procAura)
		druid.registerRelicEffect(32257, druid.RegisterAura(core.Aura{
			Label: "Idol of the White Stag",
			OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if druid.IsMangle(spell) {
					procAura.Activate(sim)
				}
			},
		}))
	})

	core.NewItemEffect(33510, func(agent core.Agent) {
		core.RecordProcRate(core.ProcRate{Chance: 0.5})
		druid := agent.(DruidAgent).GetDruid()

		procAura := druid.NewTemporaryStatsAura("Idol of the Unseen Moon Proc", core.ActionID{SpellID: 43740}, stats.Stats{stats.SpellPower: 140}, time.Second*10)

		druid.registerIdolProc(33510, procAura)
		druid.registerRelicEffect(33510, druid.RegisterAura(core.Aura{
			Label: "Idol of the Unseen Moon",
			OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !result.Landed() {
					return
				}

				if druid.Moonfire.IsEqual(spell) {
					if sim.RandomFloat("Idol of the Unseen Moon") > 0.5 {
						return
					}
					procAura.Activate(sim)
				}
			},
		}))
	})

	// This Idol is badly listed on Wowhead, not accessible from UI
	core.NewItemEffect(50457, func(agent core.Agent) {
		druid := agent.(DruidAgent).GetDruid()

		procAura := core.MakeStackingAura(agent.GetCharacter(), core.StackingStatAura{
			Aura: core.Aura{
				Label:     "Idol of the Lunar Eclipse proc",
				ActionID:  core.ActionID{SpellID: 71177},
				Duration:  time.Second * 15,
				MaxStacks: 5,
			},
			BonusPerStack: stats.Stats{stats.SpellCrit: 44},
		})

		druid.registerIdolProc(50457, procAura)
		druid.registerRelicEffect(50457, druid.RegisterAura(core.Aura{
			Label: "Idol of the Lunar Eclipse",
			OnPeriodicDamageDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !druid.Moonfire.IsEqual(spell) && !druid.InsectSwarm.IsEqual(spell) {
					return
				}

				procAura.Activate(sim)
				procAura.AddStack(sim)
			},
		}))
	})

	core.NewItemEffect(32387, func(agent core.Agent) {
		druid := agent.(DruidAgent).GetDruid()
		druid.registerRelicEffect(32387, druid.RegisterAura(core.Aura{
			Label:      "Idol of the Raven Goddess",
			BuildPhase: core.CharacterBuildPhaseGear,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				// For now this assume we'll never leave main form
				if druid.StartingForm.Matches(Bear | Cat) {
					druid.AddStatDynamic(sim, stats.MeleeCrit, 40.0)
				} else if druid.StartingForm.Matches(Moonkin) {
					druid.AddStatDynamic(sim, stats.SpellCrit, 40.0)
				}
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				if druid.StartingForm.Matches(Bear | Cat) {
					druid.AddStatDynamic(sim, stats.MeleeCrit, -40.0)
				} else if druid.StartingForm.Matches(Moonkin) {
					druid.AddStatDynamic(sim, stats.SpellCrit, -40.0)
				}
			},
		}))
	})

	core.NewItemEffect(45509, func(agent core.Agent) {
		core.RecordProcRate(core.ProcRate{Chance: 0.5, Label: "on Mangle (Bear)"})
		core.RecordProcRate(core.ProcRate{Chance: 1, Label: "on Mangle (Cat)"})
		druid := agent.(DruidAgent).GetDruid()
		procAura := druid.NewTemporaryStatsAura("Idol of the Corruptor Proc", core.ActionID{SpellID: 64951}, stats.Stats{stats.Agility: 162}, time.Second*12)

		// Proc chances based on testing by druid discord
		procChanceBear := 0.50
		procChanceCat := 1.0
		druid.registerIdolProc(45509, procAura)
		druid.registerRelicEffect(45509, druid.RegisterAura(core.Aura{
			Label: "Idol of the Corruptor",
			OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !result.Landed() {
					return
				}

				procChance := 0.0
				if druid.MangleBear.IsEqual(spell) {
					procChance = procChanceBear
				} else if druid.MangleCat.IsEqual(spell) {
					procChance = procChanceCat
				} else {
					return
				}

				if sim.RandomFloat("Idol of the Corruptor") > procChance {
					return
				}
				procAura.Activate(sim)
			},
		}))
	})

	core.NewItemEffect(47668, func(agent core.Agent) {
		core.RecordProcRate(core.ProcRate{Chance: 0.7, ICD: time.Second * 8})
		druid := agent.(DruidAgent).GetDruid()
		bearAura := druid.NewTemporaryStatsAura("Idol of Mutilation Bear Proc", core.ActionID{SpellID: 67354}, stats.Stats{stats.Dodge: 200.0}, time.Second*9)
		catAura := druid.NewTemporaryStatsAura("Idol of Mutilation Cat Proc", core.ActionID{SpellID: 67355}, stats.Stats{stats.Agility: 200.0}, time.Second*16)

		// Based off of wowhead tooltip
		icd := core.Cooldown{
			Timer:    druid.NewTimer(),
			Duration: time.Second * 8,
		}
		bearAura.Icd = &icd
		catAura.Icd = &icd
		procChance := 0.7
		bearThreat := druid.newSelfBuffThreat(core.ActionID{SpellID: 67354}, 80) // Warmane
		catThreat := druid.newSelfBuffThreat(core.ActionID{SpellID: 67355}, 80)

		druid.registerIdolProc(47668, bearAura, catAura)
		druid.registerRelicEffect(47668, druid.RegisterAura(core.Aura{
			Label: "Idol of Mutilation",
			OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !result.Landed() {
					return
				}

				if !icd.IsReady(sim) {
					return
				}

				if sim.RandomFloat("Idol of Mutilation") > procChance {
					return
				}
				if druid.SwipeBear.IsEqual(spell) || druid.Lacerate.IsEqual(spell) {
					icd.Use(sim)
					bearAura.Activate(sim)
					bearThreat(sim)
				}
				if druid.MangleCat.IsEqual(spell) || druid.Shred.IsEqual(spell) {
					icd.Use(sim)
					catAura.Activate(sim)
					catThreat(sim)
				}
			},
		}))
	})

	core.NewItemEffect(50456, func(agent core.Agent) {
		druid := agent.(DruidAgent).GetDruid()
		procAura := core.MakeStackingAura(agent.GetCharacter(), core.StackingStatAura{
			Aura: core.Aura{
				Label:     "Idol of the Crying Moon Proc",
				ActionID:  core.ActionID{SpellID: 71175},
				Duration:  time.Second * 15,
				MaxStacks: 5,
			},
			BonusPerStack: stats.Stats{stats.Agility: 44},
		})

		druid.registerIdolProc(50456, procAura)
		druid.registerRelicEffect(50456, druid.RegisterAura(core.Aura{
			Label: "Idol of the Crying Moon",
			OnPeriodicDamageDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !druid.Rake.IsEqual(spell) && !druid.Lacerate.IsEqual(spell) {
					return
				}
				procAura.Activate(sim)
				procAura.AddStack(sim)
			},
		}))
	})

	core.NewItemEffect(33947, func(agent core.Agent) {
		druid := agent.(DruidAgent).GetDruid()
		procAura := druid.NewTemporaryStatsAura("Vengeful Gladiator's Idol of Resolve Proc", core.ActionID{ItemID: 33947}, stats.Stats{stats.Resilience: 34}, time.Second*6)

		druid.registerIdolProc(33947, procAura)
		druid.registerRelicEffect(33947, druid.RegisterAura(core.Aura{
			Label: "Vengeful Gladiator's Idol of Resolve",
			OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !result.Landed() || !druid.IsMangle(spell) {
					return
				}
				procAura.Activate(sim)
			},
		}))
	})

	core.NewItemEffect(35019, func(agent core.Agent) {
		druid := agent.(DruidAgent).GetDruid()
		procAura := druid.NewTemporaryStatsAura("Brutal Gladiator's Idol of Resolve Proc", core.ActionID{ItemID: 35019}, stats.Stats{stats.Resilience: 39}, time.Second*6)

		druid.registerIdolProc(35019, procAura)
		druid.registerRelicEffect(35019, druid.RegisterAura(core.Aura{
			Label: "Brutal Gladiator's Idol of Resolve",
			OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if !result.Landed() || !druid.IsMangle(spell) {
					return
				}
				procAura.Activate(sim)
			},
		}))
	})

	core.NewItemEffect(47670, func(agent core.Agent) {
		core.RecordProcRate(core.ProcRate{Chance: 0.7, ICD: time.Second * 6})
		druid := agent.(DruidAgent).GetDruid()
		procAura := druid.NewTemporaryStatsAura("Lunar Fire", core.ActionID{SpellID: 67360}, stats.Stats{stats.MeleeCrit: 200, stats.SpellCrit: 200}, time.Second*12)
		icd := core.Cooldown{
			Timer:    druid.NewTimer(),
			Duration: time.Second * 6,
		}
		procAura.Icd = &icd

		druid.registerIdolProc(47670, procAura)
		druid.registerRelicEffect(47670, druid.RegisterAura(core.Aura{
			Label: "Idol of Lunar Fury",
			OnPeriodicDamageDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
				if druid.Moonfire.IsEqual(spell) && icd.IsReady(sim) && sim.RandomFloat("lunar fire") < 0.7 {
					icd.Use(sim)
					procAura.Activate(sim)
				}
			},
		}))
	})

	/*(core.NewItemEffect(51426, func(agent core.Agent) {
		druid := agent.(DruidAgent).GetDruid()

		druid.RegisterAura(core.Aura{
			Label: "Maim Energy Reduction",
			OnInit: func(aura *core.Aura, sim *core.Simulation) {
				druid.Maim.DefaultCast.Cost -= 15
			},
		})
	})*/
	// Wrathful Gladiator's Dragonhide Gloves
	core.NewItemEffect(51426, func(agent core.Agent) {
		// Handled in maim.go
	})

	makeGladiatorIdolEffect := func(itemId int32, spellId int32, atkPwr float64, numSeconds int, label string) {
		core.NewItemEffect(itemId, func(agent core.Agent) {
			druid := agent.(DruidAgent).GetDruid()
			procAura := druid.NewTemporaryStatsAura(label+" Proc", core.ActionID{SpellID: spellId}, stats.Stats{stats.AttackPower: atkPwr}, time.Second*time.Duration(numSeconds))

			druid.registerIdolProc(itemId, procAura)
			druid.registerRelicEffect(itemId, druid.RegisterAura(core.Aura{
				Label: label,
				OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
					if result.Landed() && druid.IsMangle(spell) {
						procAura.Activate(sim)
					}
				},
			}))
		})
	}
	// Warmane: the Savage..Relentless buffs (60544/60547/60549/60551/60553) have two MOD_ATTACK_POWER effects in
	// Spell.dbc and both apply, so they grant 2x the tooltip AP (measured in game). Wrathful's second effect is
	// ranged AP, so it stays at 204.
	makeGladiatorIdolEffect(42574, 60693, 188, 6, "Savage Gladiator's Idol of Resolve")
	makeGladiatorIdolEffect(42587, 60695, 212, 6, "Hateful Gladiator's Idol of Resolve")
	makeGladiatorIdolEffect(42588, 60696, 240, 10, "Deadly Gladiator's Idol of Resolve")
	makeGladiatorIdolEffect(42589, 60698, 288, 10, "Furious Gladiator's Idol of Resolve")
	makeGladiatorIdolEffect(42591, 60700, 344, 10, "Relentless Gladiator's Idol of Resolve")
	makeGladiatorIdolEffect(51429, 60701, 204, 10, "Wrathful Gladiator's Idol of Resolve")
}
