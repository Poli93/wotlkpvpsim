package icc

import (
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Phase 2 of the Lich King: the boss, and waves of three Val'kyr Shadowguards that carry players to the edge.
//
// The default times are the averages of 13 heroic 25-man Classic kills on Warcraft Logs. A phase took 148-214s,
// with waves about 24, 72 and 120s in (a late fourth in the longest ones), and a Val'kyr let go of its player at
// 50% health after 14-22s. The Lich King stood within 8 yards of a Val'kyr for a bit more than half of that time.
// He goes from 70% to 40% here, so there is no execute phase.
//
// Where everyone stands is simplified to in or out of reach: for the first seconds of a wave AoE and cleaves hit
// the boss and all the Val'kyrs, after that only the ones the raid is attacking.

func addLichKingPhase225H(bossPrefix string) {
	core.AddPresetTarget(&core.PresetTarget{
		PathPrefix: bossPrefix,
		Config: &proto.Target{
			Id:        39168, // the 25-man heroic entry of 36597, which the Lich King without phases has
			Name:      "Lich King Phase 2 (Heroic)",
			Level:     83,
			MobType:   proto.MobType_MobTypeUndead,
			TankIndex: 0,

			Stats: stats.Stats{
				stats.Health:      103_151_165,
				stats.Armor:       10643,
				stats.AttackPower: 805,
				stats.BlockValue:  76,
			}.ToFloatArray(),

			SpellSchool:   proto.SpellSchool_SpellSchoolPhysical,
			SwingSpeed:    1.50,
			MinBaseDamage: 146497,
			SuppressDodge: true,
			DamageSpread:  0.1557,
			TargetInputs:  lichKingPhase2Inputs(),
		},
		AI: func() core.TargetAI { return &LichKingPhase225HAI{} },
	})
	core.AddPresetTarget(&core.PresetTarget{
		PathPrefix: bossPrefix,
		Config: &proto.Target{
			Id:        36609,
			Name:      "Val'kyr Shadowguard (Heroic)",
			Level:     83,
			MobType:   proto.MobType_MobTypeUndead,
			TankIndex: -1, // it only carries players around

			Stats: stats.Stats{
				stats.Health: 2_992_500,
				stats.Armor:  10643, // the usual boss armor, not measured
			}.ToFloatArray(),
			TargetInputs: make([]*proto.TargetInput, 0),
		},
		AI: func() core.TargetAI { return &ValkyrShadowguard25HAI{} },
	})

	encounter := core.AddPresetEncounter("Lich King Phase 2 (Heroic)", []string{
		bossPrefix + "/Lich King Phase 2 (Heroic)",
		bossPrefix + "/Val'kyr Shadowguard (Heroic)",
		bossPrefix + "/Val'kyr Shadowguard (Heroic)",
		bossPrefix + "/Val'kyr Shadowguard (Heroic)",
	})
	encounter.Duration = 165
	encounter.NoExecutePhase = true
}

func lichKingPhase2Inputs() []*proto.TargetInput {
	seconds := func(label string, tooltip string, value float64) *proto.TargetInput {
		return &proto.TargetInput{Label: label, Tooltip: tooltip, InputType: proto.InputType_Number, NumberValue: value}
	}
	return []*proto.TargetInput{
		seconds("First Val'kyrs (s)", "When the first wave of Val'kyrs appears.", 24),
		seconds("Time between waves (s)", "From one wave of Val'kyrs to the next. 0 for a single wave.", 48),
		seconds("Val'kyr lifetime (s)", "How long until the Val'kyrs reach 50% health and let go.", 18),
		seconds("Near the Lich King (s)", "How long AoE and cleaves hit both the Lich King and the Val'kyrs, from the start of each wave. After that they only hit the ones you are attacking.", 10),
		{
			Label:     "Attack the Val'kyrs",
			Tooltip:   "On: everyone but the tank switches to the Val'kyrs until they let go. Off: everyone stays on the Lich King, and the Val'kyrs are only hit by AoE and cleaves while they are near him.",
			InputType: proto.InputType_Bool,
			BoolValue: true,
		},
	}
}

type LichKingPhase225HAI struct {
	LichKing25HAI

	firstWave     time.Duration
	waveInterval  time.Duration
	valkyrTime    time.Duration
	nearBossTime  time.Duration
	attackValkyrs bool

	valkyrs []*core.Target
}

func (ai *LichKingPhase225HAI) Initialize(target *core.Target, config *proto.Target) {
	ai.LichKing25HAI.Initialize(target, config)

	inputs := config.TargetInputs
	if defaults := lichKingPhase2Inputs(); len(inputs) != len(defaults) {
		inputs = defaults
	}
	seconds := func(index int) time.Duration {
		return core.DurationFromSeconds(max(inputs[index].NumberValue, 0))
	}
	ai.firstWave = seconds(0)
	ai.waveInterval = seconds(1)
	ai.valkyrTime = max(seconds(2), time.Second)
	ai.nearBossTime = seconds(3)
	ai.attackValkyrs = inputs[4].BoolValue
	if ai.waveInterval > 0 {
		// A wave ends before the next one starts.
		ai.waveInterval = max(ai.waveInterval, ai.valkyrTime+time.Second)
	}

	ai.valkyrs = nil
	for _, other := range target.Env.Encounter.Targets {
		if _, ok := other.AI.(*ValkyrShadowguard25HAI); ok {
			ai.valkyrs = append(ai.valkyrs, other)
		}
	}
}

func (ai *LichKingPhase225HAI) Reset(sim *core.Simulation) {
	ai.LichKing25HAI.Reset(sim)
	if len(ai.valkyrs) > 0 {
		ai.schedule(sim, ai.firstWave, ai.startWave)
	}
}

func (ai *LichKingPhase225HAI) schedule(sim *core.Simulation, at time.Duration, action func(*core.Simulation)) {
	core.StartDelayedAction(sim, core.DelayedActionOptions{
		DoAt:     at,
		Priority: core.ActionPriorityDOT, // before anyone acts in that moment
		OnAction: action,
	})
}

func (ai *LichKingPhase225HAI) startWave(sim *core.Simulation) {
	for _, valkyr := range ai.valkyrs {
		valkyr.Appear(sim)
	}

	attack := ai.attackValkyrs && ai.hasAttackers(sim)
	if attack {
		sim.Encounter.FocusRaid(sim, ai.valkyrs[0])
	}
	if ai.nearBossTime < ai.valkyrTime {
		ai.schedule(sim, sim.CurrentTime+ai.nearBossTime, func(sim *core.Simulation) {
			if attack {
				ai.Target.SetInReach(sim, false)
				return
			}
			for _, valkyr := range ai.valkyrs {
				valkyr.SetInReach(sim, false)
			}
		})
	}
	ai.schedule(sim, sim.CurrentTime+ai.valkyrTime, ai.endWave)
	if ai.waveInterval > 0 {
		ai.schedule(sim, sim.CurrentTime+ai.waveInterval, ai.startWave)
	}
}

func (ai *LichKingPhase225HAI) endWave(sim *core.Simulation) {
	ai.Target.SetInReach(sim, true)
	for _, valkyr := range ai.valkyrs {
		valkyr.Leave(sim)
	}
}

// hasAttackers is false when the tank is alone in the sim: tanks stay on the Lich King.
func (ai *LichKingPhase225HAI) hasAttackers(sim *core.Simulation) bool {
	for _, unit := range sim.Raid.AllPlayerUnits {
		if unit != ai.Target.CurrentTarget {
			return true
		}
	}
	return false
}

// ValkyrShadowguard25HAI does nothing by itself: the Lich King brings it in. Without him in the encounter it is
// a target like any other.
type ValkyrShadowguard25HAI struct {
	Target *core.Target
}

func (ai *ValkyrShadowguard25HAI) Initialize(target *core.Target, _ *proto.Target) {
	ai.Target = target
}

func (ai *ValkyrShadowguard25HAI) Reset(sim *core.Simulation) {
	for _, other := range sim.Encounter.Targets {
		if _, ok := other.AI.(*LichKingPhase225HAI); ok {
			ai.Target.StartAbsent(sim)
			return
		}
	}
}

func (ai *ValkyrShadowguard25HAI) ExecuteCustomRotation(sim *core.Simulation) {
	ai.Target.SetGCDTimer(sim, core.NeverExpires)
}
