package paladin

import (
	"github.com/wowsims/wotlk/sim/core"
)

func (paladin *Paladin) registerSealOfWisdomSpellAndAura() {
	/*
	 * Seal of Wisdom is an Spell/Aura that when active makes the paladin capable of procing
	 * 2 different SpellIDs depending on a paladin's casted spell or melee swing.
	 *
	 * SpellID 53408 (Judgement of Wisdom):
	 * - Procs off of any "Primary" Judgement (JoL, JoW, JoJ).
	 * - Cannot miss or be dodged/parried.
	 * - Deals hybrid AP/SP damage: (1 + 0.25 * SP + 0.16 * AP).
	 * - Crits off of a melee modifier.

	 * SpellID 20166 (Seal of Wisdom):
	 *   - Procs off of any melee special ability, or white hit.
	 *   - Procs off of melee swings (15 PPM).
	 *   - Crits off of a melee modifier.
	 *   - Restores 4% of Maximum Mana.
	 *   - CAN MISS(?)
	 */

	// Judgement of Wisdom Damage Spell
	onJudgementProc := paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 53408},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskMeleeSpecial,
		Flags:       core.SpellFlagMeleeMetrics | SpellFlagSecondaryJudgement,

		BonusCritRating: (6 * float64(paladin.Talents.Fanaticism) * core.CritRatingPerCritChance) +
			(core.TernaryFloat64(paladin.HasSetBonus(ItemSetTuralyonsBattlegear, 4), 5, 0) * core.CritRatingPerCritChance),

		DamageMultiplier: 1 *
			(1 + paladin.getItemSetLightswornBattlegearBonus4() + paladin.getTalentSealsOfThePureBonus() +
				paladin.getMajorGlyphOfJudgementBonus() + paladin.getTalentTheArtOfWarBonus()) *
			(1 + paladin.getTalentTwoHandedWeaponSpecializationBonus()),
		CritMultiplier:   paladin.MeleeCritMultiplier(),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// Formula: (1 + 0.25 * SP + 0.16 * AP)
			baseDamage := 1 +
				0.16*spell.MeleeAttackPower() +
				0.25*spell.SpellPower()

			// Secondary Judgements cannot miss if the Primary Judgement hit, only roll for crit.
			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMeleeSpecialCritOnly)
		},
	})

	// Seal of Wisdom Mana Proc (Self)
	// Restores 4% of Max Mana.
	manaMetrics := paladin.NewManaMetrics(core.ActionID{SpellID: 20166})

	onSpecialOrSwingProc := paladin.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 20166},
		SpellSchool: core.SpellSchoolHoly,
		ProcMask:    core.ProcMaskEmpty,
		Flags:       core.SpellFlagMeleeMetrics | core.SpellFlagHelpful,

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			manaGain := 0.04 * paladin.MaxMana()
			paladin.AddMana(sim, manaGain, manaMetrics)
		},
	})

	// Seal of Wisdom Aura
	auraActionID := core.ActionID{SpellID: 20166}
	paladin.SealOfWisdomAura = paladin.RegisterAura(core.Aura{
		Label:    "Seal of Wisdom",
		Tag:      "Seal",
		ActionID: auraActionID,
		Duration: SealDuration,

		OnSpellHitDealt: func(aura *core.Aura, sim *core.Simulation, spell *core.Spell, result *core.SpellResult) {
			// Don't proc on misses or our own procs.
			if !result.Landed() || spell == onJudgementProc || spell == onSpecialOrSwingProc {
				return
			}

			// Differ between judgements and other melee abilities.
			if spell.Flags.Matches(SpellFlagPrimaryJudgement) {
				onJudgementProc.Cast(sim, result.Target)
				if paladin.Talents.JudgementsOfTheJust > 0 {
					// Special JoJ talent behavior: procs swing seal on judgements.
					onSpecialOrSwingProc.Cast(sim, result.Target)
				}
			} else {
				// changed to 12 PPM instead of 15 PPM to fit Warmane
				// Seal of Wisdom Proc Logic (15 PPM)
				// Applied strictly to melee swings/abilities as this is the Seal self-buff.
				if spell.IsMelee() {
					if paladin.AutoAttacks.PPMProc(sim, 12, core.ProcMaskMelee, "Seal of Wisdom", spell) {
						onSpecialOrSwingProc.Cast(sim, result.Target)
					}
				}
			}
		},
	})

	aura := paladin.SealOfWisdomAura
	paladin.SealOfWisdom = paladin.RegisterSpell(core.SpellConfig{
		ActionID:    auraActionID, // Seal of Wisdom self buff.
		SpellSchool: core.SpellSchoolHoly,
		Flags:       core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost:   0.14,
			Multiplier: 1 - 0.02*float64(paladin.Talents.Benediction),
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, spell *core.Spell) {
			if paladin.CurrentSeal != nil {
				paladin.CurrentSeal.Deactivate(sim)
			}
			paladin.CurrentSeal = aura
			paladin.CurrentSeal.Activate(sim)
		},
	})
}
