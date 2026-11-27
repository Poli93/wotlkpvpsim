// add more poisons to these parts
// https://github.com/wowsims/wotlk/blob/02a97c1f348d2e1ab0b4a30dd65014fe67fdfa93/ui/core/components/detailed_results/timeline.tsx#L1210
// https://github.com/wowsims/wotlk/blob/02a97c1f348d2e1ab0b4a30dd65014fe67fdfa93/sim/rogue/poisons.go#L169
// https://github.com/wowsims/wotlk/blob/02a97c1f348d2e1ab0b4a30dd65014fe67fdfa93/ui/core/proto_utils/action_id.ts#L302
// https://github.com/wowsims/wotlk/blob/02a97c1f348d2e1ab0b4a30dd65014fe67fdfa93/sim/rogue/poisons.go#L196
package rogue

import (
	"strconv"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

func (rogue *Rogue) applyPoisons() {
	rogue.applyDeadlyPoison()
	rogue.applyInstantPoison()
	rogue.applyWoundPoison()
	rogue.applyAnestheticPoison()
}

func (rogue *Rogue) registerPoisonAuras() {
	if rogue.Talents.SavageCombat > 0 {
		rogue.savageCombatDebuffAuras = rogue.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
			return core.SavageCombatAura(target, rogue.Talents.SavageCombat)
		})
	}
	if rogue.Talents.MasterPoisoner > 0 {
		rogue.masterPoisonerDebuffAuras = rogue.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
			aura := core.MasterPoisonerDebuff(target, rogue.Talents.MasterPoisoner)
			aura.Duration = core.NeverExpires
			return aura
		})
	}
}

func (rogue *Rogue) getMHWeaponImbue() proto.Rogue_Options_PoisonImbue {
	if rogue.ItemSwap.IsSwapped() {
		return rogue.Options.SwapMhImbue
	}
	return rogue.Options.MhImbue
}

func (rogue *Rogue) getOHWeaponImbue() proto.Rogue_Options_PoisonImbue {
	if rogue.ItemSwap.IsSwapped() {
		return rogue.Options.SwapOhImbue
	}
	return rogue.Options.OhImbue
}

func (rogue *Rogue) getPoisonProcMask(imbue proto.Rogue_Options_PoisonImbue) core.ProcMask {
	var mask core.ProcMask
	if rogue.getMHWeaponImbue() == imbue {
		mask |= core.ProcMaskMeleeMH
	}
	if rogue.getOHWeaponImbue() == imbue {
		mask |= core.ProcMaskMeleeOH
	}
	return mask
}

func (rogue *Rogue) registerDeadlyPoisonSpell() {
	var energyMetrics *core.ResourceMetrics
	if rogue.HasSetBonus(Tier8, 2) {
		energyMetrics = rogue.NewEnergyMetrics(core.ActionID{SpellID: 64913})
	}

	rogue.DeadlyPoison = rogue.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 57970},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskWeaponProc,
		// Warmane applies Deadly Poison (application, stack-up, refresh) at the proc itself, not on the batch step:
		// same ms as the proccing swing or Sinister Strike cast, before that strike's own damage lands (2026-11-27
		// log and old raid logs, ~20k applications, 85-95% at 0 ms). Instant/Wound Poison damage is batched.
		Flags: core.SpellFlagNoHostileBatch,

		DamageMultiplier: []float64{1, 1.07, 1.14, 1.20}[rogue.Talents.VilePoisons],
		ThreatMultiplier: 1,

		Dot: core.DotConfig{
			Aura: core.Aura{
				Label:     "DeadlyPoison",
				MaxStacks: 5,
				Duration:  time.Second * 12,
				OnGain: func(aura *core.Aura, sim *core.Simulation) {
					if rogue.Talents.SavageCombat > 0 {
						rogue.savageCombatDebuffAuras.Get(aura.Unit).Activate(sim)
					}
					if rogue.Talents.MasterPoisoner > 0 {
						rogue.masterPoisonerDebuffAuras.Get(aura.Unit).Activate(sim)
					}
				},
				OnExpire: func(aura *core.Aura, sim *core.Simulation) {
					if rogue.Talents.SavageCombat > 0 {
						rogue.savageCombatDebuffAuras.Get(aura.Unit).Deactivate(sim)
					}
					if rogue.Talents.MasterPoisoner > 0 {
						rogue.masterPoisonerDebuffAuras.Get(aura.Unit).Deactivate(sim)
					}
				},
			},
			NumberOfTicks: 4,
			TickLength:    time.Second * 3,

			OnSnapshot: func(_ *core.Simulation, target *core.Unit, dot *core.Dot, _ bool) {
				if stacks := dot.GetStacks(); stacks > 0 {
					dot.SnapshotBaseDamage = (74 + 0.027*dot.Spell.MeleeAttackPower()) * float64(stacks)
					attackTable := dot.Spell.Unit.AttackTables[target.UnitIndex]
					dot.SnapshotAttackerMultiplier = dot.Spell.AttackerDamageMultiplier(attackTable)
				}
			},

			OnTick: func(sim *core.Simulation, target *core.Unit, dot *core.Dot) {
				result := dot.CalcAndDealPeriodicSnapshotDamage(sim, target, dot.OutcomeTick)
				if energyMetrics != nil && result.Landed() {
					rogue.AddEnergy(sim, 1, energyMetrics)
				}
			},
		},

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			result := spell.CalcAndDealOutcome(sim, target, spell.OutcomeMagicHit)
			if !result.Landed() {
				return
			}

			// The application or stack-up happens at the proc (not batched, see Flags) and snapshots then, so a second
			// proc right after sees the new stack count and overflows at 5.
			dot := spell.Dot(target)
			if !dot.IsActive() || dot.GetStacks() < 5 {
				if !dot.IsActive() {
					dot.Apply(sim)
					dot.SetStacks(sim, 1)
				} else {
					dot.Refresh(sim)
					dot.AddStack(sim)
				}
				dot.TakeSnapshot(sim, false)
				return
			}

			if rogue.lastDeadlyPoisonProcMask.Matches(core.ProcMaskMeleeMH) {
				switch rogue.getOHWeaponImbue() {
				case proto.Rogue_Options_InstantPoison:
					rogue.InstantPoison[DeadlyProc].Cast(sim, target)
				case proto.Rogue_Options_WoundPoison:
					rogue.WoundPoison[DeadlyProc].Cast(sim, target)
				}
			}
			if rogue.lastDeadlyPoisonProcMask.Matches(core.ProcMaskMeleeOH) {
				switch rogue.getMHWeaponImbue() {
				case proto.Rogue_Options_InstantPoison:
					rogue.InstantPoison[DeadlyProc].Cast(sim, target)
				case proto.Rogue_Options_WoundPoison:
					rogue.WoundPoison[DeadlyProc].Cast(sim, target)
				}
			}
			dot.Refresh(sim)
			dot.TakeSnapshot(sim, false)
		},
	})
}

func (rogue *Rogue) procDeadlyPoison(sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
	rogue.lastDeadlyPoisonProcMask = spell.ProcMask
	rogue.DeadlyPoison.Cast(sim, result.Target)
}

func (rogue *Rogue) procAnestheticPoison(sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
	rogue.lastAnestheticPoisonProcMask = spell.ProcMask
	rogue.AnestheticPoison[NormalProc].Cast(sim, result.Target)
}

func (rogue *Rogue) applyDeadlyPoison() {

	rogue.RegisterOnItemSwap(func(sim *core.Simulation) {
		if sim.Log != nil {
			rogue.Log(sim, "DEBUG SWAP FIRED! Swapped Boolean: %t", rogue.ItemSwap.IsSwapped())
			rogue.Log(sim, "DEBUG OPTIONS -> Main: %s/%s | Swap: %s/%s",
				rogue.Options.MhImbue, rogue.Options.OhImbue,
				rogue.Options.SwapMhImbue, rogue.Options.SwapOhImbue)
		}
	})

	aura := rogue.RegisterAura(core.Aura{
		Label:         "Deadly Poison",
		Duration:      core.NeverExpires,
		ProcsAtLaunch: true, // weapon enchant: procs at the strike's launch on Warmane
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			mask := rogue.getPoisonProcMask(proto.Rogue_Options_DeadlyPoison)
			if mask == core.ProcMaskUnknown {
				aura.Deactivate(sim)
			} else {
				aura.Activate(sim)
			}
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			mask := rogue.getPoisonProcMask(proto.Rogue_Options_DeadlyPoison)
			if spell.ActionID.SpellID == 48665 || spell.ActionID.SpellID == 48664 {
				return
			}
			if !result.Landed() || !spell.ProcMask.Matches(mask) {
				return
			}
			//if sim.Log != nil {
			//	rogue.Log(sim, "DEADLY PROC! Swapped: %t | MH Imbue: %s | OH Imbue: %s | Mask: %d",
			//		rogue.ItemSwap.IsSwapped(),
			//		rogue.getMHWeaponImbue(),
			//		rogue.getOHWeaponImbue(),
			//		mask)
			//}
			if sim.RandomFloat("Deadly Poison") < rogue.GetDeadlyPoisonProcChance() {
				rogue.procDeadlyPoison(sim, spell, result)
			}
		},
	})

	rogue.RegisterOnItemSwap(func(sim *core.Simulation) {
		mask := rogue.getPoisonProcMask(proto.Rogue_Options_DeadlyPoison)
		if mask == core.ProcMaskUnknown {
			aura.Deactivate(sim)
		} else {
			aura.Activate(sim)
		}
	})
}

func (rogue *Rogue) applyAnestheticPoison() {
	aura := rogue.RegisterAura(core.Aura{
		Label:         "Anesthetic Poison",
		Duration:      core.NeverExpires,
		ProcsAtLaunch: true, // weapon enchant: procs at the strike's launch on Warmane
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			mask := rogue.getPoisonProcMask(proto.Rogue_Options_AnestheticPoison)
			if mask == core.ProcMaskUnknown {
				aura.Deactivate(sim)
			} else {
				aura.Activate(sim)
			}
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			mask := rogue.getPoisonProcMask(proto.Rogue_Options_AnestheticPoison)
			if !result.Landed() || !spell.ProcMask.Matches(mask) {
				return
			}
			if sim.RandomFloat("Anesthetic Poison") < 0.5 {
				rogue.procAnestheticPoison(sim, spell, result)
			}
		},
	})

	rogue.RegisterOnItemSwap(func(sim *core.Simulation) {
		mask := rogue.getPoisonProcMask(proto.Rogue_Options_AnestheticPoison)
		if mask == core.ProcMaskUnknown {
			aura.Deactivate(sim)
		} else {
			aura.Activate(sim)
		}
	})
}

func (rogue *Rogue) applyWoundPoison() {
	//procMask := rogue.getPoisonProcMask(proto.Rogue_Options_WoundPoison)
	//if procMask == core.ProcMaskUnknown && !rogue.ItemSwap.IsEnabled() {
	//	return
	//}

	const basePPM = 0.5 / (1.4 / 60) // ~21.43, the former 50% normalized to a 1.4 speed weapon

	mask := rogue.getPoisonProcMask(proto.Rogue_Options_WoundPoison)
	rogue.woundPoisonPPMM = rogue.AutoAttacks.NewPPMManager(basePPM, mask)

	aura := rogue.RegisterAura(core.Aura{
		Label:         "Wound Poison",
		Duration:      core.NeverExpires,
		ProcsAtLaunch: true, // weapon enchant: procs at the strike's launch on Warmane
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			mask := rogue.getPoisonProcMask(proto.Rogue_Options_WoundPoison)
			rogue.woundPoisonPPMM = rogue.AutoAttacks.NewPPMManager(basePPM, mask)

			if mask == core.ProcMaskUnknown {
				aura.Deactivate(sim)
			} else {
				aura.Activate(sim)
			}
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			mask := rogue.getPoisonProcMask(proto.Rogue_Options_WoundPoison)
			if !result.Landed() || !spell.ProcMask.Matches(mask) {
				return
			}

			if rogue.woundPoisonPPMM.Proc(sim, spell.ProcMask, "Wound Poison") {
				rogue.WoundPoison[NormalProc].Cast(sim, result.Target)
			}
		},
	})

	rogue.RegisterOnItemSwap(func(sim *core.Simulation) {
		mask := rogue.getPoisonProcMask(proto.Rogue_Options_WoundPoison)
		rogue.woundPoisonPPMM = rogue.AutoAttacks.NewPPMManager(basePPM, mask)

		if mask == core.ProcMaskUnknown {
			aura.Deactivate(sim)
		} else {
			aura.Activate(sim)
		}
	})
}

type PoisonProcSource int

const (
	NormalProc PoisonProcSource = iota
	DeadlyProc
	ShivProc
)

func (rogue *Rogue) makeInstantPoison(procSource PoisonProcSource) *core.Spell {
	isShivProc := procSource == ShivProc

	return rogue.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 57965, Tag: int32(procSource)},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskWeaponProc,

		DamageMultiplier: []float64{1, 1.07, 1.14, 1.20}[rogue.Talents.VilePoisons],
		CritMultiplier:   rogue.SpellCritMultiplier(),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := sim.Roll(300, 400) + 0.09*spell.MeleeAttackPower()
			if isShivProc {
				spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMagicHit)
			} else {
				spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMagicHitAndCrit)
			}
		},
	})
}

func (rogue *Rogue) makeAnestheticPoison(procSource PoisonProcSource) *core.Spell {
	isShivProc := procSource == ShivProc

	return rogue.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 57981, Tag: int32(procSource)},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskWeaponProc,

		DamageMultiplier: []float64{1, 1.07, 1.14, 1.20}[rogue.Talents.VilePoisons],
		CritMultiplier:   rogue.SpellCritMultiplier(),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := sim.Roll(218, 280)
			if isShivProc {
				spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMagicHit)
			} else {
				spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMagicHitAndCrit)
			}
		},
	})
}

func (rogue *Rogue) makeWoundPoison(procSource PoisonProcSource) *core.Spell {
	isShivProc := procSource == ShivProc

	return rogue.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 57975, Tag: int32(procSource)},
		SpellSchool: core.SpellSchoolNature,
		ProcMask:    core.ProcMaskWeaponProc,

		DamageMultiplier: []float64{1, 1.07, 1.14, 1.20}[rogue.Talents.VilePoisons],
		CritMultiplier:   rogue.SpellCritMultiplier(),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := 231 + 0.036*spell.MeleeAttackPower()

			var result *core.SpellResult
			if isShivProc {
				result = spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMagicHit)
			} else {
				result = spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMagicHitAndCrit)
			}

			if result.Landed() {
				rogue.woundPoisonDebuffAuras.Get(target).Activate(sim)
			}
		},
	})
}

var WoundPoisonActionID = core.ActionID{SpellID: 57975}

func (rogue *Rogue) registerWoundPoisonSpell() {
	woundPoisonDebuffAura := core.Aura{
		Label:    "WoundPoison-" + strconv.Itoa(int(rogue.Index)),
		ActionID: WoundPoisonActionID,
		Duration: time.Second * 15,
		OnGain: func(aura *core.Aura, sim *core.Simulation) {
			if rogue.Talents.SavageCombat > 0 {
				rogue.savageCombatDebuffAuras.Get(aura.Unit).Activate(sim)
			}
			if rogue.Talents.MasterPoisoner > 0 {
				rogue.masterPoisonerDebuffAuras.Get(aura.Unit).Activate(sim)
			}
		},
		OnExpire: func(aura *core.Aura, sim *core.Simulation) {
			if rogue.Talents.SavageCombat > 0 {
				rogue.savageCombatDebuffAuras.Get(aura.Unit).Deactivate(sim)
			}
			if rogue.Talents.MasterPoisoner > 0 {
				rogue.masterPoisonerDebuffAuras.Get(aura.Unit).Deactivate(sim)
			}
		},
	}

	rogue.woundPoisonDebuffAuras = rogue.NewEnemyAuraArray(func(target *core.Unit) *core.Aura {
		return target.RegisterAura(woundPoisonDebuffAura)
	})
	rogue.WoundPoison = [3]*core.Spell{
		rogue.makeWoundPoison(NormalProc),
		rogue.makeWoundPoison(DeadlyProc),
		rogue.makeWoundPoison(ShivProc),
	}
}

func (rogue *Rogue) registerInstantPoisonSpell() {
	rogue.InstantPoison = [3]*core.Spell{
		rogue.makeInstantPoison(NormalProc),
		rogue.makeInstantPoison(DeadlyProc),
		rogue.makeInstantPoison(ShivProc),
	}
}

func (rogue *Rogue) registerAnestheticPoisonSpell() {
	rogue.AnestheticPoison = [3]*core.Spell{
		rogue.makeAnestheticPoison(NormalProc),
		rogue.makeAnestheticPoison(DeadlyProc),
		rogue.makeAnestheticPoison(ShivProc),
	}
}

func (rogue *Rogue) GetDeadlyPoisonProcChance() float64 {
	return 0.3 + 0.04*float64(rogue.Talents.ImprovedPoisons) + rogue.deadlyPoisonProcChanceBonus
}

func (rogue *Rogue) UpdateInstantPoisonPPM(bonusChance float64) {
	//procMask := rogue.getPoisonProcMask(proto.Rogue_Options_InstantPoison)
	//if procMask == core.ProcMaskUnknown && !rogue.ItemSwap.IsEnabled() {
	//	return
	//}

	mask := rogue.getPoisonProcMask(proto.Rogue_Options_InstantPoison)
	const basePPM = 0.2 / (1.4 / 60) // ~8.57, the former 20% normalized to a 1.4 speed weapon
	ppm := basePPM * (1 + float64(rogue.Talents.ImprovedPoisons)*0.1 + bonusChance)
	rogue.instantPoisonPPMM = rogue.AutoAttacks.NewPPMManager(ppm, mask)
}

func (rogue *Rogue) applyInstantPoison() {
	//procMask := rogue.getPoisonProcMask(proto.Rogue_Options_InstantPoison)
	//if procMask == core.ProcMaskUnknown && !rogue.ItemSwap.IsEnabled() {
	//	return
	//}
	rogue.UpdateInstantPoisonPPM(0)

	aura := rogue.RegisterAura(core.Aura{
		Label:         "Instant Poison",
		Duration:      core.NeverExpires,
		ProcsAtLaunch: true, // weapon enchant: procs at the strike's launch on Warmane
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			rogue.UpdateInstantPoisonPPM(0)
			mask := rogue.getPoisonProcMask(proto.Rogue_Options_InstantPoison)

			if mask == core.ProcMaskUnknown {
				aura.Deactivate(sim)
			} else {
				aura.Activate(sim)
			}
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			mask := rogue.getPoisonProcMask(proto.Rogue_Options_InstantPoison)
			if !result.Landed() || !spell.ProcMask.Matches(mask) {
				return
			}

			if rogue.instantPoisonPPMM.Proc(sim, spell.ProcMask, "Instant Poison") {
				rogue.InstantPoison[NormalProc].Cast(sim, result.Target)
			}
		},
	})

	//if rogue.ItemSwap.IsEnabled() {
	rogue.RegisterOnItemSwap(func(sim *core.Simulation) {
		mask := rogue.getPoisonProcMask(proto.Rogue_Options_InstantPoison)
		rogue.UpdateInstantPoisonPPM(0)

		if mask == core.ProcMaskUnknown {
			aura.Deactivate(sim)
		} else {
			aura.Activate(sim)
		}
	})
}
