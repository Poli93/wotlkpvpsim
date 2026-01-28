package warrior

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
)

func (warrior *Warrior) RegisterRetaliationCD() {
	actionID := core.ActionID{SpellID: 20230}

	// The hits will proc in any stance
	//attackSpell := warrior.RegisterSpell(AnyStance, core.SpellConfig{
	attackSpell := warrior.RegisterSpell(core.SpellConfig{
		//ClassSpellMask: ClassSpellMask_WarriorRetaliation,
		ActionID:    core.ActionID{SpellID: 20240},
		SpellSchool: core.SpellSchoolPhysical,
		//DefenseType:    core.DefenseTypeMelee,
		ProcMask: core.ProcMaskMeleeMH,
		Flags:    core.SpellFlagMeleeMetrics,

		DamageMultiplier: 1,
		CritMultiplier:   1,
		ThreatMultiplier: 1,
		//BonusCoefficient: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			baseDamage := warrior.MHWeaponDamage(sim, spell.MeleeAttackPower())
			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeSpecialHitAndCrit)
		},
	})

	buffAura := warrior.RegisterAura(core.Aura{
		ActionID:  actionID,
		Label:     "Retaliation",
		Duration:  time.Second * 12,
		MaxStacks: 20,
		OnSpellHitTaken: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			if spell.ProcMask.Matches(core.ProcMaskMelee) && result.Landed() && result.Damage > 0 {
				attackSpell.Cast(sim, spell.Unit)
				aura.RemoveStack(sim)
			}

		},
	})

	//warrior.Retaliation = warrior.RegisterSpell(BattleStance, core.SpellConfig{
	warrior.Retaliation = warrior.RegisterSpell(core.SpellConfig{
		ActionID: actionID,
		//ClassSpellMask: ClassSpellMask_WarriorRetaliation,
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    warrior.NewTimer(),
				Duration: time.Minute * 5,
			},
		},
		ExtraCastCondition: func(sim *core.Simulation, target *core.Unit) bool {
			return warrior.StanceMatches(BattleStance) || warrior.BattleStance.IsReady(sim)
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			if !warrior.StanceMatches(BattleStance) {
				warrior.BattleStance.Cast(sim, nil)
			}
			// hackfix to force stance swap like in Recklessness?
			// meanwhile requires manual stance swap
			/*if !warrior.StanceMatches(BerserkerStance) {
				warrior.BerserkerStance.Cast(sim, nil)
			}*/

			buffAura.Activate(sim)
			buffAura.SetStacks(sim, 20)
		},

		//RelatedSelfBuff: buffAura,
	})

	warrior.AddMajorCooldown(core.MajorCooldown{
		//Spell: warrior.Retaliation.Spell,
		//Spell: warrior.Retaliation,
		Spell: warrior.Retaliation,
		Type:  core.CooldownTypeDPS,
		// Require manual CD usage
		/*
			ShouldActivate: func(sim *core.Simulation, character *core.Character) bool {
				return false
			}, */
	})
}
