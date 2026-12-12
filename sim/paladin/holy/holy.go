package holy

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/paladin"
)

func RegisterHolyPaladin() {
	core.RegisterAgentFactory(
		proto.Player_HolyPaladin{},
		proto.Spec_SpecHolyPaladin,

		func(character *core.Character, options *proto.Player) core.Agent {
			return NewHolyPaladin(character, options)
		},
		func(player *proto.Player, spec interface{}) {
			playerSpec, ok := spec.(*proto.Player_HolyPaladin) // I don't really understand this line
			if !ok {
				panic("Invalid spec value for Holy Paladin!")
			}
			player.Spec = playerSpec
		},
	)
}

type HolyPaladin struct {
	*paladin.Paladin

	Options *proto.HolyPaladin_Options

	Judgement proto.PaladinJudgement
}

func NewHolyPaladin(character *core.Character, options *proto.Player) *HolyPaladin {
	holyOptions := options.GetHolyPaladin()

	/*holy := &HolyPaladin{
		Paladin: paladin.NewPaladin(character, options.TalentsString),
		Options: holyOptions.Options,
	}*/

	basePaladin := paladin.NewPaladin(character, options.TalentsString)
	holy := &HolyPaladin{
		Paladin: basePaladin,
		Options: holyOptions.Options,
	}

	holy.PaladinAura = holyOptions.Options.Aura
	//holy.rangedDistance = character.DistanceFromTarget

	holy.EnableAutoAttacks(holy, core.AutoAttackOptions{
		MainHand:       holy.WeaponFromMainHand(0), // Set crit multiplier later when we have targets.
		AutoSwingMelee: true,
		// Warmane's hard cast rule (sniffed on Lightning Bolt): a swing due mid-cast is lost and a finished cast
		// restarts the swing timer, by the real (hasted) cast time.
		CastsBlockSwings: true,
	})

	return holy
}

func (holy *HolyPaladin) GetPaladin() *paladin.Paladin {
	return holy.Paladin
}

func (holy *HolyPaladin) GetMainTarget() *core.Unit {
	target := holy.Env.Raid.GetFirstTargetDummy()
	if target == nil {
		return &holy.Unit
	} else {
		return &target.Unit
	}
}

func (holy *HolyPaladin) Initialize() {
	holy.CurrentTarget = holy.GetMainTarget()
	holy.Paladin.Initialize()
	holy.Paladin.RegisterHealingSpells()
	// Avenging Wrath (31884): +20% damage and healing done for 20 s, a 3 min cooldown shared 30 s with Divine
	// Protection. The APLs' Autocast Other Cooldowns uses it on cooldown, with Divine Illumination's (T10 2 piece).
	holy.RegisterAvengingWrathCD()

	if len(holy.Env.Encounter.TargetUnits) > 0 {
		holy.AutoAttacks.SetTarget(holy.Env.Encounter.TargetUnits[0])
	}

	//hpriest.ApplyRapture(hpriest.Options.RapturesPerMinute) // apply seal
	// priest.RegisterHymnOfHopeCD() // ??
	// register beacon
}

func (holy *HolyPaladin) Reset(sim *core.Simulation) {
	holy.Paladin.Reset(sim)

	// init distance on reset
	//holy.AutoAttacks.AutoSwingMelee = holy.DistanceFromTarget <= 5

	/*	switch holy.Seal {
		case proto.PaladinSeal_Vengeance:
			holy.CurrentSeal = holy.SealOfVengeanceAura
			holy.SealOfVengeanceAura.Activate(sim)
		case proto.PaladinSeal_Command:
			holy.CurrentSeal = holy.SealOfCommandAura
			holy.SealOfCommandAura.Activate(sim)
		case proto.PaladinSeal_Righteousness:
			holy.CurrentSeal = holy.SealOfRighteousnessAura
			holy.SealOfRighteousnessAura.Activate(sim)
		/*case proto.PaladinSeal_Wisdom:
			holy.CurrentSeal = holy.SealOfWisdomAura
			holy.SealOfWisdomAura.Activate(sim)
		case proto.PaladinSeal_Light:
			holy.CurrentSeal = holy.SealOfLightAura
			holy.SealOfLightAura.Activate(sim)
		}*/
}
