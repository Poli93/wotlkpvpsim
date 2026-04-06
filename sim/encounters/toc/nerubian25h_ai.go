package toc

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

func addNerubian25H(bossPrefix string) {
	core.AddPresetTarget(&core.PresetTarget{
		PathPrefix: bossPrefix,
		Config: &proto.Target{
			Id:        34607,
			Name:      "Nerubian Burrower",
			Level:     83,
			MobType:   proto.MobType_MobTypeUndead,
			TankIndex: 0,

			Stats: stats.Stats{
				stats.Health:      727_974,
				stats.Armor:       9730,
				stats.AttackPower: 805,
				stats.BlockValue:  76,
			}.ToFloatArray(),

			SpellSchool:      proto.SpellSchool_SpellSchoolPhysical,
			SwingSpeed:       1.50,
			MinBaseDamage:    10206, // Est 10k minimum
			SuppressDodge:    false,
			ParryHaste:       false,
			DualWield:        false,
			DualWieldPenalty: false,
			DamageSpread:     0.3333,
			TargetInputs:     make([]*proto.TargetInput, 0),
		},
		AI: NewNerubian25HAI(),
	})
	core.AddPresetEncounter("Nerubian Burrowers (x4)", []string{
		bossPrefix + "/Nerubian Burrower",
		bossPrefix + "/Nerubian Burrower",
		bossPrefix + "/Nerubian Burrower",
		bossPrefix + "/Nerubian Burrower",
	})
}

type Nerubian25HAI struct {
	Target *core.Target

	ShadowStrike     *core.Spell
	SpiderFrenzyAura *core.Aura
}

func NewNerubian25HAI() core.AIFactory {
	return func() core.TargetAI {
		return &Nerubian25HAI{}
	}
}

func (ai *Nerubian25HAI) Initialize(target *core.Target, _ *proto.Target) {
	ai.Target = target

	ai.registerSpiderFrenzy()
	ai.registerExposeWeakness()
	ai.registerShadowStrike()
}

/*
func (ai *Nerubian25HAI) Reset(sim *core.Simulation) {
	// Dynamically calculate Spider Frenzy based on how many Nerubians are present
	nerubianCount := int32(0)
	for _, encounterTarget := range sim.Encounter.Targets {
		if encounterTarget.Config.Id == 34607 {
			nerubianCount++
		}
	}

	// Apply Frenzy aura stacks (Count - 1)
	if nerubianCount > 1 {
		ai.SpiderFrenzyAura.Activate(sim)
		ai.SpiderFrenzyAura.SetStacks(sim, nerubianCount-1)
	}

	// Start Shadow Strike on its 30s timer
	ai.ShadowStrike.CD.Set(time.Second * 30)
} */

func (ai *Nerubian25HAI) Reset(sim *core.Simulation) {
	// Since this encounter specifically loads the Nerubians, we can count the total targets.
	nerubianCount := int32(len(sim.Encounter.Targets))

	// Apply Frenzy aura stacks (Count - 1)
	if nerubianCount > 1 {
		ai.SpiderFrenzyAura.Activate(sim)
		ai.SpiderFrenzyAura.SetStacks(sim, nerubianCount-1)
	}

	// Start Shadow Strike on its 30s timer
	ai.ShadowStrike.CD.Set(time.Second * 30)
}

func (ai *Nerubian25HAI) registerSpiderFrenzy() {
	ai.SpiderFrenzyAura = ai.Target.GetOrRegisterAura(core.Aura{
		Label:     "Spider Frenzy",
		ActionID:  core.ActionID{SpellID: 66333},
		MaxStacks: 10,
		Duration:  core.NeverExpires,
		OnStacksChange: func(aura *core.Aura, sim *core.Simulation, oldStacks int32, newStacks int32) {
			// Remove the old speed multiplier and apply the new one.
			// 1 stack = +100% speed (2.0 mult), 3 stacks = +300% speed (4.0 mult)
			oldMult := 1.0 + 1.0*float64(oldStacks)
			newMult := 1.0 + 1.0*float64(newStacks)

			aura.Unit.MultiplyAttackSpeed(sim, newMult/oldMult)

			// MultiplyCastSpeed ONLY takes the float64 modifier in this version of the core
			aura.Unit.MultiplyCastSpeed(newMult / oldMult)
		},
	})
}

func (ai *Nerubian25HAI) registerExposeWeakness() {
	// Invisible tracker aura on the boss that listens for successful melee hits
	ai.Target.RegisterAura(core.Aura{
		Label:    "Expose Weakness Caster Tracker",
		Duration: core.NeverExpires,
		OnReset: func(aura *core.Aura, sim *core.Simulation) {
			aura.Activate(sim)
		},
		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			// Only trigger on auto-attacks that successfully land
			if !spell.ProcMask.Matches(core.ProcMaskMelee) || !result.Landed() {
				return
			}

			// Apply/Add Stack to target (usually the tank)
			debuff := result.Target.GetAura("Expose Weakness")
			if debuff == nil {
				debuff = result.Target.GetOrRegisterAura(core.Aura{
					Label:     "Expose Weakness",
					ActionID:  core.ActionID{SpellID: 66620},
					MaxStacks: 9,
					Duration:  time.Second * 10, // Assuming a 10s fallback duration
					OnStacksChange: func(targetAura *core.Aura, sim *core.Simulation, oldStacks int32, newStacks int32) {
						// +/- 25% Physical Damage taken per stack
						targetAura.Unit.PseudoStats.SchoolDamageTakenMultiplier[stats.SchoolIndexPhysical] /= 1.0 + 0.25*float64(oldStacks)
						targetAura.Unit.PseudoStats.SchoolDamageTakenMultiplier[stats.SchoolIndexPhysical] *= 1.0 + 0.25*float64(newStacks)
					},
				})
			}

			debuff.Activate(sim)
			debuff.AddStack(sim)
		},
	})
}

func (ai *Nerubian25HAI) registerShadowStrike() {
	ai.ShadowStrike = ai.Target.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 66134},
		SpellSchool: core.SpellSchoolShadow,
		ProcMask:    core.ProcMaskSpellDamage,
		Flags:       core.SpellFlagNone,

		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    ai.Target.NewTimer(),
				Duration: time.Second * 30,
			},
			DefaultCast: core.Cast{
				CastTime: time.Second * 8, // Cast speed pseudo-stats from Frenzy will reduce this natively
				GCD:      core.GCDDefault,
			},
		},

		DamageMultiplier: 1,
		CritMultiplier:   1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// Hit the exact target passed into the spell cast from the rotation logic
			baseDamage := sim.Roll(38000, 42000)
			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeAlwaysHit)
		},
	})
}

func (ai *Nerubian25HAI) ExecuteCustomRotation(sim *core.Simulation) {
	if !ai.Target.GCD.IsReady(sim) {
		return
	}

	if ai.ShadowStrike.IsReady(sim) {
		// Grab all active players in the raid
		activeTargets := sim.Raid.GetActiveUnits()

		if len(activeTargets) > 0 {
			// Roll a random index based on how many players are alive
			targetIndex := int(sim.RandomFloat("Shadow Strike") * float64(len(activeTargets)))
			randomTarget := activeTargets[targetIndex]

			// Cast the spell at the chosen target
			ai.ShadowStrike.Cast(sim, randomTarget)
			return
		}
	}

	// Nerubian follows standard boss tick behavior
	// disable boss tick behavior for Warmane?
	ai.Target.WaitUntil(sim, sim.CurrentTime+time.Millisecond*1620)
}
