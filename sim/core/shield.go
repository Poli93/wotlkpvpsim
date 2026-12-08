package core

import "strconv"

type ShieldConfig struct {
	SelfOnly bool // Set to true to only create the self-shield.

	Spell *Spell

	// Healing encounters: shields with a higher priority absorb first, as in TrinityCore's
	// AbsorbAuraOrderPred (Sacred Shield, then Divine Aegis, then the rest oldest first).
	AbsorbPriority int32

	Aura
}

// Absorb priorities, highest first (TC 3.3.5 Unit::CalcAbsorbResist's AbsorbAuraOrderPred).
const (
	AbsorbPriorityDefault      int32 = 0
	AbsorbPriorityDivineAegis  int32 = 1
	AbsorbPrioritySacredShield int32 = 2
)

// Rerpresents an absorption effect, e.g. Power Word: Shield.
type Shield struct {
	Spell *Spell

	// Embed Aura so we can use IsActive/Refresh/etc directly.
	*Aura

	priority int32

	// Healing encounters: what the shield can still absorb.
	remaining float64
}

// Remaining is what the shield can still absorb in a healing encounter, 0 elsewhere.
func (shield *Shield) Remaining() float64 {
	return shield.remaining
}

func (shield *Shield) Apply(sim *Simulation, shieldAmount float64) {
	caster := shield.Spell.Unit
	target := shield.Aura.Unit
	//attackTable := caster.AttackTables[target.UnitIndex]

	// Shields are not affected by healing pseudostats the same way heals are.
	// So we only apply the spell-specific multiplier.
	shieldAmount *= shield.Spell.DamageMultiplier

	// Deactivating settles what the old shield still held.
	shield.Aura.Deactivate(sim)
	shield.Aura.Activate(sim)

	threat := 0.0 // TODO
	shield.Spell.SpellMetrics[target.UnitIndex].TotalThreat += threat
	shield.Spell.SpellMetrics[target.UnitIndex].Hits++

	if target.absorbsDamage() {
		// Counted as shielding only as it absorbs (Unit.absorbDamage).
		shield.remaining = shieldAmount
		target.addActiveShield(shield)
	} else {
		shield.Spell.SpellMetrics[target.UnitIndex].TotalShielding += shieldAmount
	}

	if sim.Log != nil {
		caster.Log(sim, "%s %s Hit for %0.3f shielding. (Threat: %0.3f)", target.LogLabel(), shield.Spell.ActionID, shieldAmount, threat)
	}
}

// Grow adds to a shield that is up, up to maxAmount in all (Divine Aegis stacking, Val'anyr). Outside a
// healing encounter only the added amount is recorded.
func (shield *Shield) Grow(sim *Simulation, amount float64, maxAmount float64) {
	target := shield.Aura.Unit
	if !shield.Aura.IsActive() || !target.absorbsDamage() {
		if shield.Aura.IsActive() {
			shield.Spell.SpellMetrics[target.UnitIndex].TotalShielding += amount * shield.Spell.DamageMultiplier
			shield.Aura.Refresh(sim)
			return
		}
		if maxAmount > 0 && shield.Spell.DamageMultiplier > 0 {
			amount = min(amount, maxAmount/shield.Spell.DamageMultiplier)
		}
		shield.Apply(sim, amount)
		return
	}
	newAmount := shield.remaining + amount*shield.Spell.DamageMultiplier
	if maxAmount > 0 {
		newAmount = min(newAmount, maxAmount)
	}
	shield.remaining = newAmount
	shield.Aura.Refresh(sim)
	if sim.Log != nil {
		shield.Spell.Unit.Log(sim, "%s %s grows to %0.3f shielding.", target.LogLabel(), shield.Spell.ActionID, newAmount)
	}
}

// settle counts what the shield still holds as overheal: it expired, was overwritten or the fight ended.
func (shield *Shield) settle() {
	if shield.remaining > 0 {
		shield.Spell.SpellMetrics[shield.Aura.Unit.UnitIndex].TotalOverheal += shield.remaining
		shield.remaining = 0
	}
}

func newShield(config Shield) *Shield {
	shield := &Shield{}
	*shield = config

	return shield
}

type ShieldArray []*Shield

func (shields ShieldArray) Get(target *Unit) *Shield {
	return shields[target.UnitIndex]
}

func (spell *Spell) createShields(config ShieldConfig) {
	if config.Aura.Label == "" {
		return
	}

	if config.Spell == nil {
		config.Spell = spell
	}

	auraConfig := config.Aura
	if auraConfig.ActionID.IsEmptyAction() {
		auraConfig.ActionID = config.Spell.ActionID
	}

	caster := config.Spell.Unit
	register := func(target *Unit, auraConfig Aura) *Shield {
		shield := &Shield{
			Spell:    config.Spell,
			priority: config.AbsorbPriority,
		}
		onExpire := auraConfig.OnExpire
		auraConfig.OnExpire = func(aura *Aura, sim *Simulation) {
			shield.settle()
			aura.Unit.removeActiveShield(shield)
			if onExpire != nil {
				onExpire(aura, sim)
			}
		}
		shield.Aura = target.GetOrRegisterAura(auraConfig)
		return shield
	}

	if config.SelfOnly {
		spell.selfShield = register(caster, auraConfig)
	} else {
		auraConfig.Label += "-" + strconv.Itoa(int(caster.UnitIndex))
		if spell.shields == nil {
			spell.shields = make([]*Shield, len(caster.Env.AllUnits))
		}
		for _, target := range caster.Env.AllUnits {
			if !caster.IsOpponent(target) {
				spell.shields[target.UnitIndex] = register(target, auraConfig)
			}
		}
	}
}

// absorbsDamage is whether the unit's shields absorb a healing encounter's damage.
func (unit *Unit) absorbsDamage() bool {
	return unit.healthBar.encounterSlot > 0
}

// addActiveShield puts the shield last among the unit's shields of its priority: TrinityCore keeps absorb
// auras in application order, and a recast moves to the back.
func (unit *Unit) addActiveShield(shield *Shield) {
	unit.removeActiveShield(shield)
	i := len(unit.activeShields)
	for i > 0 && unit.activeShields[i-1].priority < shield.priority {
		i--
	}
	unit.activeShields = append(unit.activeShields, nil)
	copy(unit.activeShields[i+1:], unit.activeShields[i:])
	unit.activeShields[i] = shield
}

func (unit *Unit) removeActiveShield(shield *Shield) {
	for i, s := range unit.activeShields {
		if s == shield {
			unit.activeShields = append(unit.activeShields[:i], unit.activeShields[i+1:]...)
			return
		}
	}
}

// absorbDamage takes damage off the unit's shields in order and returns what they absorbed. A shield that is
// used up falls off.
func (unit *Unit) absorbDamage(sim *Simulation, damage float64) float64 {
	absorbed := 0.0
	for len(unit.activeShields) > 0 && damage > 0 {
		shield := unit.activeShields[0]
		take := min(damage, shield.remaining)
		shield.remaining -= take
		damage -= take
		absorbed += take
		shield.Spell.SpellMetrics[unit.UnitIndex].TotalShielding += take
		if sim.Log != nil {
			unit.Log(sim, "%s absorbed %0.3f (%0.3f left).", shield.Spell.ActionID, take, shield.remaining)
		}
		if shield.remaining > 0 {
			break
		}
		shield.remaining = 0
		unit.removeActiveShield(shield)
		shield.Aura.Deactivate(sim)
	}
	return absorbed
}
