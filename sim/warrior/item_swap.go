package warrior

import (
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Item swap support. Several warrior talents depend on the equipped weapons (weapon speed for
// rage, Titan's Grip / One-Handed / Two-Handed Weapon Specialization, Poleaxe and Sword
// Specialization, the Whirlwind / Bladestorm off-hand hits). They are set up once from the main
// set, so a mid-fight weapon swap has to update them.

// trackHandCritSpells records which spells got their crit multiplier from critMultiplier(mh/oh),
// so a swap can recompute it when Poleaxe Specialization's weapon-type bonus changes. The config
// is built (calling critMultiplier) right before RegisterSpell, so the last call identifies it.
func (warrior *Warrior) trackHandCritSpells() {
	if !warrior.ItemSwap.IsEnabled() || warrior.Talents.PoleaxeSpecialization == 0 {
		return
	}
	warrior.OnSpellRegistered(func(spell *core.Spell) {
		if warrior.pendingCritHand != none && spell.CritMultiplier == warrior.pendingCritValue {
			warrior.handCritSpells[warrior.pendingCritHand] = append(warrior.handCritSpells[warrior.pendingCritHand], spell)
		}
		warrior.pendingCritHand = none
	})
}

// swapCanDualWield reports whether any item swap set puts a weapon in the off hand, in which case
// the off-hand hits of Whirlwind / Bladestorm have to exist even if the main set is a 2H.
func (warrior *Warrior) swapCanDualWield() bool {
	if !warrior.ItemSwap.IsEnabled() {
		return false
	}
	for _, set := range warrior.ItemSwap.SwapSets() {
		if oh := set[proto.ItemSlot_ItemSlotOffHand-proto.ItemSlot_ItemSlotMainHand]; oh.ID != 0 && oh.SwingSpeed != 0 {
			return true
		}
	}
	return false
}

// canWhirlwindOH: Whirlwind hits with the off hand too, unless it's a staff or polearm (Titan's Grip).
func (warrior *Warrior) canWhirlwindOH() bool {
	if !warrior.AutoAttacks.IsDualWielding {
		return false
	}
	oh := warrior.GetOHWeapon()
	return oh != nil && oh.WeaponType != proto.WeaponType_WeaponTypeStaff && oh.WeaponType != proto.WeaponType_WeaponTypePolearm
}

func (warrior *Warrior) registerItemSwapHandler() {
	if !warrior.ItemSwap.IsEnabled() {
		return
	}

	if warrior.Talents.TitansGrip {
		warrior.ItemSwap.AllowTwoHandedOffHand()
	}

	warrior.RegisterOnItemSwap(func(sim *core.Simulation) {
		// At the start-of-iteration swap back to the main set, Unit.reset already restored the
		// pseudo-stats, stats and spell values below; only the tracked state is brought back.
		restoring := warrior.ItemSwap.IsRestoring()

		// Rage from white hits scales with the weapon speed.
		mhSpeed, ohSpeed := 0.0, 0.0
		if mh := warrior.GetMHWeapon(); mh != nil {
			mhSpeed = mh.SwingSpeed
		}
		if oh := warrior.GetOHWeapon(); oh != nil {
			ohSpeed = oh.SwingSpeed
		}
		warrior.SetRageSwingSpeeds(mhSpeed, ohSpeed)

		// Titan's Grip penalty and One-/Two-Handed Weapon Specialization.
		newMultiplier := warrior.titansGripMultiplier() * warrior.oneHandedWeaponSpecializationMultiplier() * warrior.twoHandedWeaponSpecializationMultiplier()
		if newMultiplier != warrior.weaponSpecMultiplier {
			if !restoring {
				warrior.PseudoStats.SchoolDamageDealtMultiplier[stats.SchoolIndexPhysical] *= newMultiplier / warrior.weaponSpecMultiplier
			}
			warrior.weaponSpecMultiplier = newMultiplier
		}

		if warrior.Talents.SwordSpecialization > 0 {
			warrior.swordSpecMask = warrior.GetProcMaskForTypes(proto.WeaponType_WeaponTypeSword)
		}

		warrior.updatePoleaxeSpecialization(sim)
	})
}

// updatePoleaxeSpecialization moves Poleaxe Specialization's crit chance and crit damage to the
// hands that hold an axe/polearm now. Its crit chance is applied like at setup: a MH axe/polearm
// adds crit rating to the character, and off-hand spells are corrected to their own weapon.
func (warrior *Warrior) updatePoleaxeSpecialization(sim *core.Simulation) {
	newMH := isPoleaxe(warrior.MainHand())
	newOH := isPoleaxe(warrior.OffHand())
	oldMH, oldOH := warrior.poleaxeMH, warrior.poleaxeOH
	warrior.poleaxeMH, warrior.poleaxeOH = newMH, newOH

	pas := warrior.Talents.PoleaxeSpecialization
	if pas == 0 || (newMH == oldMH && newOH == oldOH) || warrior.ItemSwap.IsRestoring() {
		return
	}

	b2f := func(b bool) float64 {
		if b {
			return 1
		}
		return 0
	}
	critRating := core.CritRatingPerCritChance * float64(pas)

	if statDelta := critRating * (b2f(newMH) - b2f(oldMH)); statDelta != 0 {
		warrior.AddStatDynamic(sim, stats.MeleeCrit, statDelta)
	}
	if ohDelta := critRating * ((b2f(newOH) - b2f(newMH)) - (b2f(oldOH) - b2f(oldMH))); ohDelta != 0 {
		for _, spell := range warrior.Spellbook {
			if spell.ProcMask.Matches(core.ProcMaskMeleeOH) {
				spell.BonusCritRating += ohDelta
			}
		}
	}

	for _, h := range []hand{mh, oh} {
		for _, spell := range warrior.handCritSpells[h] {
			spell.CritMultiplier = warrior.handCritMultiplier(h)
		}
	}
	if spell := warrior.AutoAttacks.MHAuto(); spell != nil {
		spell.CritMultiplier = warrior.autoCritMultiplier(mh)
	}
	if spell := warrior.AutoAttacks.OHAuto(); spell != nil {
		spell.CritMultiplier = warrior.autoCritMultiplier(oh)
	}
	if warrior.swordSpecSpell != nil {
		warrior.swordSpecSpell.CritMultiplier = warrior.autoCritMultiplier(mh)
	}
}
