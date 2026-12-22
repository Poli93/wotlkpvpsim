package core

import (
	"github.com/wowsims/wotlk/sim/core/proto"
)

// Struct for handling unit references, to account for values that can
// change dynamically (e.g. CurrentTarget).
type UnitReference struct {
	fixedUnit       *Unit
	curTargetSource *Unit
	mostHurtSource  *Unit // healing encounters: the raid's most hurt unit, looked up on each Get
	mostHurtScope   proto.UnitReference_Type
}

func (ur UnitReference) Get() *Unit {
	if ur.fixedUnit != nil {
		return ur.fixedUnit
	} else if ur.curTargetSource != nil {
		return ur.curTargetSource.CurrentTarget
	} else if ur.mostHurtSource != nil {
		return ur.mostHurtSource.MostHurtUnitIn(ur.mostHurtScope)
	} else {
		return nil
	}
}

func (ur *UnitReference) String() string {
	return ur.Get().Label
}

func NewUnitReference(ref *proto.UnitReference, contextUnit *Unit) UnitReference {
	if ref == nil || ref.Type == proto.UnitReference_Unknown {
		return UnitReference{}
	} else if ref.Type == proto.UnitReference_CurrentTarget {
		return UnitReference{
			curTargetSource: contextUnit,
		}
	} else if IsMostHurtReference(ref.Type) && contextUnit.Env.Raid.healingEncounter != nil {
		return UnitReference{
			mostHurtSource: contextUnit,
			mostHurtScope:  ref.Type,
		}
	} else {
		return UnitReference{
			fixedUnit: contextUnit.GetUnit(ref),
		}
	}
}

func (rot *APLRotation) getUnit(ref *proto.UnitReference, defaultRef *proto.UnitReference) UnitReference {
	if ref == nil || ref.Type == proto.UnitReference_Unknown {
		return NewUnitReference(defaultRef, rot.unit)
	} else {
		unitRef := NewUnitReference(ref, rot.unit)
		if unitRef.Get() == nil {
			rot.ValidationWarning("No unit found matching reference: %s", ref)
		}
		return unitRef
	}
}
func (rot *APLRotation) GetSourceUnit(ref *proto.UnitReference) UnitReference {
	return rot.getUnit(ref, &proto.UnitReference{Type: proto.UnitReference_Self})
}
func (rot *APLRotation) GetTargetUnit(ref *proto.UnitReference) UnitReference {
	return rot.getUnit(ref, &proto.UnitReference{Type: proto.UnitReference_CurrentTarget})
}

type AuraReference struct {
	fixedAura *Aura

	curTargetSource *Unit
	curTargetAuras  AuraArray
}

func (ar *AuraReference) Get() *Aura {
	if ar.fixedAura != nil {
		return ar.fixedAura
	} else if ar.curTargetSource != nil {
		return ar.curTargetAuras.Get(ar.curTargetSource.CurrentTarget)
	} else {
		return nil
	}
}

func (ar *AuraReference) String() string {
	return ar.Get().ActionID.String()
}

func newAuraReferenceHelper(sourceUnit UnitReference, auraId *proto.ActionID, auraGetter func(*Unit, ActionID) *Aura) AuraReference {
	if sourceUnit.Get() == nil {
		return AuraReference{}
	} else if sourceUnit.fixedUnit != nil {
		return AuraReference{
			fixedAura: auraGetter(sourceUnit.fixedUnit, ProtoToActionID(auraId)),
		}
	} else {
		auras := make([]*Aura, len(sourceUnit.Get().Env.AllUnits))
		for _, unit := range sourceUnit.Get().Env.AllUnits {
			auras[unit.UnitIndex] = auraGetter(unit, ProtoToActionID(auraId))
		}
		return AuraReference{
			curTargetSource: sourceUnit.curTargetSource,
			curTargetAuras:  auras,
		}
	}
}
func NewAuraReference(sourceUnit UnitReference, auraId *proto.ActionID) AuraReference {
	return newAuraReferenceHelper(sourceUnit, auraId, func(unit *Unit, actionID ActionID) *Aura { return unit.GetAuraByID(actionID) })
}
func NewIcdAuraReference(sourceUnit UnitReference, auraId *proto.ActionID) AuraReference {
	return newAuraReferenceHelper(sourceUnit, auraId, func(unit *Unit, actionID ActionID) *Aura { return unit.GetIcdAuraByID(actionID) })
}

func (rot *APLRotation) GetAPLAura(sourceUnit UnitReference, auraId *proto.ActionID) AuraReference {
	if sourceUnit.Get() == nil {
		return AuraReference{}
	}

	aura := NewAuraReference(sourceUnit, auraId)
	if aura.Get() == nil {
		rot.ValidationWarning("No aura found on %s for: %s", sourceUnit.Get().Label, ProtoToActionID(auraId))
	}
	return aura
}

func (rot *APLRotation) GetAPLICDAura(sourceUnit UnitReference, auraId *proto.ActionID) AuraReference {
	if sourceUnit.Get() == nil {
		return AuraReference{}
	}

	aura := NewIcdAuraReference(sourceUnit, auraId)
	if aura.Get() == nil {
		rot.ValidationWarning("No aura found on %s for: %s", sourceUnit.Get().Label, ProtoToActionID(auraId))
	}
	return aura
}

func (rot *APLRotation) GetAPLSpell(spellId *proto.ActionID) *Spell {
	actionID := ProtoToActionID(spellId)
	var spell *Spell

	if actionID.IsOtherAction(proto.OtherAction_OtherActionPotion) {
		if rot.parsingPrepull {
			for _, s := range rot.unit.Spellbook {
				if s.Flags.Matches(SpellFlagPrepullPotion) {
					spell = s
					break
				}
			}
		} else {
			for _, s := range rot.unit.Spellbook {
				if s.Flags.Matches(SpellFlagCombatPotion) {
					spell = s
					break
				}
			}
		}
	} else {
		// Prefer spells marked with APL, but fallback to unmarked spells.
		var aplSpell *Spell
		for _, s := range rot.unit.Spellbook {
			if s.ActionID.SameAction(actionID) && s.Flags.Matches(SpellFlagAPL) {
				aplSpell = s
				break
			}
		}
		if aplSpell == nil {
			spell = rot.unit.GetSpell(actionID)
		} else {
			spell = aplSpell
		}
	}

	if spell == nil {
		rot.ValidationWarning("%s does not know spell %s", rot.unit.Label, actionID)
	}
	return spell
}

// A spell known by a target. Looked up on each Get unless the target is fixed, because the
// current target can change mid-fight (Change Target).
type TargetSpellReference struct {
	fixedSpell *Spell

	target   UnitReference
	actionID ActionID
}

// Get returns nil if the target doesn't know the spell.
func (sr *TargetSpellReference) Get() *Spell {
	if sr.fixedSpell != nil {
		return sr.fixedSpell
	}
	target := sr.target.Get()
	if target == nil {
		return nil
	}
	return target.GetSpell(sr.actionID)
}

func (rot *APLRotation) GetTargetAPLSpell(spellId *proto.ActionID, targetUnit UnitReference) TargetSpellReference {
	ref := TargetSpellReference{target: targetUnit, actionID: ProtoToActionID(spellId)}
	target := targetUnit.Get()
	if target == nil {
		return ref
	}

	spell := ref.Get()
	if spell == nil {
		rot.ValidationWarning("%s does not know spell %s", target.Label, ref.actionID)
	}
	if targetUnit.fixedUnit != nil {
		ref.fixedSpell = spell
	}
	return ref
}

// A DoT on a target. Looked up on each Get unless the target is fixed, because the current
// target can change mid-fight (Change Target).
type DotReference struct {
	fixedDot *Dot

	spell  *Spell
	target UnitReference
}

// Get returns nil if the spell can't put its DoT on the target.
func (dr *DotReference) Get() *Dot {
	if dr.fixedDot != nil {
		return dr.fixedDot
	} else if dr.spell == nil {
		return nil
	}
	target := dr.target.Get()
	if target == nil {
		return dr.spell.CurDot()
	}
	return dr.spell.Dot(target)
}

func (rot *APLRotation) GetAPLDot(targetUnit UnitReference, spellId *proto.ActionID) DotReference {
	spell := rot.GetAPLSpell(spellId)

	if spell == nil {
		return DotReference{}
	} else if spell.AOEDot() != nil {
		return DotReference{fixedDot: spell.AOEDot(), spell: spell}
	} else if spell.dots == nil {
		return DotReference{}
	} else if targetUnit.fixedUnit != nil {
		return DotReference{fixedDot: spell.Dot(targetUnit.fixedUnit), spell: spell, target: targetUnit}
	}
	return DotReference{spell: spell, target: targetUnit}
}

func (rot *APLRotation) GetAPLMultidotSpell(spellId *proto.ActionID) *Spell {
	spell := rot.GetAPLSpell(spellId)
	if spell == nil {
		return nil
	} else if spell.CurDot() == nil {
		rot.ValidationWarning("Spell %s does not have an associated DoT", ProtoToActionID(spellId))
		return nil
	}
	return spell
}

func (rot *APLRotation) GetAPLMultishieldSpell(spellId *proto.ActionID) *Spell {
	spell := rot.GetAPLSpell(spellId)
	if spell == nil {
		return nil
	} else if spell.Shield(spell.Unit) == nil {
		rot.ValidationWarning("Spell %s does not have an associated Shield", ProtoToActionID(spellId))
		return nil
	}
	return spell
}
