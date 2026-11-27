package mage

import (
	"math"
	"time"

	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
	"github.com/wowsims/wotlk/sim/core/stats"
)

// Mirror Image, modeled from Warmane combat logs and packet sniffs (2026-11).
//
// Each image is its own guardian with its own position, cast timing, damage rolls and
// Fire Blast timer:
//   - Spell power = 0.33 x owner spell power, snapshotted at summon.
//   - The images spawn 3 yd from the mage at 90 degree steps of the mage's facing: one in
//     front (3 yd closer to the target), one on each side; the glyph's 4th image is assumed
//     to stand behind (untested). They stay where they spawned.
//   - Frostbolt: 3.0 s cast, no GCD. The first one starts ~40 ms after summon; after every
//     cast the next Frostbolt starts a random 205-520 ms later (no spell queue).
//   - Fire Blast: instant, no GCD, fires the moment a cast finishes once its 6.5 s timer is
//     up, so it costs no Frostbolt time. Only within 23 yd centre-to-centre (20 + both combat
//     reaches, + owner's Flame Throwing).
//   - A Frostbolt still in flight when the images despawn deals no damage.
const (
	mirrorImageDuration        = time.Second * 30
	mirrorImageFirstCastDelay  = time.Millisecond * 40
	mirrorImageCastDelayMin    = 205 * time.Millisecond
	mirrorImageCastDelaySpread = 315 * time.Millisecond
	mirrorImageFireBlastTimer  = time.Millisecond * 6500
	// First Fire Blast lands at the end of the 2nd Frostbolt: the initial timer is somewhere
	// in (3.04 s, 6.25 s] after summon, and every value in that range gives the same casts.
	mirrorImageFirstFireBlast = time.Second * 6
	mirrorImageSpawnOffset    = 3.0
	// Side images take one small step toward the target ~0.1 s after spawning (sniff: 0.13-0.22 yd).
	mirrorImageSideStep = 0.175
	// Fire Blast's 20 yd plus both combat reaches (image 1.5 + target, at least 1.5), measured
	// in-game as a 23 yd centre-to-centre limit.
	mirrorImageFireBlastRange = 20.0 + 1.5 + 1.5
)

func (mage *Mage) registerMirrorImageCD() {
	var t10Aura *core.Aura
	if mage.HasSetBonus(ItemSetBloodmagesRegalia, 4) {
		t10Aura = mage.RegisterAura(core.Aura{
			Label:    "Mirror Image Bonus Damage T10 4PC",
			ActionID: core.ActionID{SpellID: 70748},
			Duration: time.Second * 30,
			OnGain: func(aura *core.Aura, sim *core.Simulation) {
				mage.PseudoStats.DamageDealtMultiplier *= 1.18
			},
			OnExpire: func(aura *core.Aura, sim *core.Simulation) {
				mage.PseudoStats.DamageDealtMultiplier /= 1.18
			},
		})
	}

	// The owner's spell modifiers apply to the images' Fire Blast (it is a Mage-family spell),
	// so Arcane Power's +20% damage reaches it while active. Predicted from the same rule that
	// carries Fire Power / Spell Impact / Burnout / Flame Throwing over; not tested in-game.
	if mage.ArcanePowerAura != nil {
		mage.ArcanePowerAura.ApplyOnGain(func(aura *core.Aura, sim *core.Simulation) {
			for _, mi := range mage.mirrorImages {
				mi.Fireblast.DamageMultiplierAdditive += 0.2
			}
		})
		mage.ArcanePowerAura.ApplyOnExpire(func(aura *core.Aura, sim *core.Simulation) {
			for _, mi := range mage.mirrorImages {
				mi.Fireblast.DamageMultiplierAdditive -= 0.2
			}
		})
	}

	mage.MirrorImage = mage.RegisterSpell(core.SpellConfig{
		ActionID: core.ActionID{SpellID: 55342},
		Flags:    core.SpellFlagAPL,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.1,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				GCD: core.GCDDefault,
			},
			CD: core.Cooldown{
				Timer:    mage.NewTimer(),
				Duration: time.Minute * 3,
			},
		},

		ApplyEffects: func(sim *core.Simulation, _ *core.Unit, _ *core.Spell) {
			for _, mi := range mage.mirrorImages {
				mi.summon(sim)
			}
			if t10Aura != nil {
				t10Aura.Activate(sim)
			}
		},
	})

	mage.AddMajorCooldown(core.MajorCooldown{
		Spell:    mage.MirrorImage,
		Priority: core.CooldownPriorityDrums + 1000, // Always prefer to cast before drums or lust so the ele gets their benefits.
		Type:     core.CooldownTypeDPS,
	})
}

// Where an image stands relative to the mage (who faces the target).
type mirrorImageSlot int

const (
	mirrorImageFront mirrorImageSlot = iota
	mirrorImageLeft
	mirrorImageRight
	mirrorImageBack // Glyph of Mirror Image only; position assumed.
)

// Each image needs its own name: the UI parses logs and draws timeline rows by pet name, so
// same-named pets collapse into one row. Names must match the UI log regex ([a-zA-Z0-9 ]).
var mirrorImageSlotNames = [...]string{"Front", "Left", "Right", "Back"}

type MirrorImage struct {
	core.Pet

	mageOwner *Mage
	slot      mirrorImageSlot

	Frostbolt *core.Spell
	Fireblast *core.Spell

	// Earliest time the next Frostbolt may start.
	nextBoltAt       time.Duration
	fireBlastInRange bool
}

func (mage *Mage) NewMirrorImages() []*MirrorImage {
	numImages := core.TernaryInt(mage.HasMajorGlyph(proto.MageMajorGlyph_GlyphOfMirrorImage), 4, 3)
	images := make([]*MirrorImage, numImages)
	for i := range images {
		images[i] = mage.newMirrorImage(mirrorImageSlot(i))
	}
	return images
}

func (mage *Mage) newMirrorImage(slot mirrorImageSlot) *MirrorImage {
	mirrorImage := &MirrorImage{
		Pet:       core.NewPet("Mirror Image "+mirrorImageSlotNames[slot], &mage.Character, mirrorImageBaseStats, createMirrorImageInheritance(mage), false, true),
		mageOwner: mage,
		slot:      slot,
	}
	mirrorImage.EnableManaBar()

	mage.AddPet(mirrorImage)

	return mirrorImage
}

func (mi *MirrorImage) GetPet() *core.Pet {
	return &mi.Pet
}

func (mi *MirrorImage) Initialize() {
	mi.registerFireblastSpell()
	mi.registerFrostboltSpell()
}

func (mi *MirrorImage) Reset(_ *core.Simulation) {
}

// Centre-to-centre distance from this image to the target, given the mage's. The sim's
// distance is centre-to-centre (its melee limit of 5 yd is TC's melee range for two 1.5-reach
// units). Images spawn 3 yd from the mage, square to its facing (which is the target).
func (mi *MirrorImage) distanceFromTarget(mageDistance float64) float64 {
	switch mi.slot {
	case mirrorImageFront:
		return max(0, mageDistance-mirrorImageSpawnOffset)
	case mirrorImageBack:
		return mageDistance + mirrorImageSpawnOffset
	default:
		return math.Hypot(max(0, mageDistance-mirrorImageSideStep), mirrorImageSpawnOffset)
	}
}

func (mi *MirrorImage) summon(sim *core.Simulation) {
	mage := mi.mageOwner

	// Enable first: it resets the pet on its first summon of the iteration.
	mi.EnableWithTimeout(sim, mi, mirrorImageDuration)

	// Images stay where they spawned, so their distance is fixed for the whole summon.
	// TODO: images more than 35 yd from the target chase it (TC CHASE_DISTANCE); untested.
	mi.DistanceFromTarget = mi.distanceFromTarget(mage.DistanceFromTarget)
	mi.fireBlastInRange = mi.DistanceFromTarget <= mirrorImageFireBlastRange+3*float64(mage.Talents.FlameThrowing)

	// Images only start casting once the mage is in combat, so a pre-pull summon waits for
	// the pull, while its lifetime and Fire Blast timer already run.
	mi.nextBoltAt = max(0, sim.CurrentTime) + mirrorImageFirstCastDelay
	mi.SetGCDTimer(sim, mi.nextBoltAt)
	mi.Fireblast.CD.Set(sim.CurrentTime + mirrorImageFirstFireBlast)
}

// Delay between an image finishing a cast and starting its next Frostbolt.
func (mi *MirrorImage) castDelay(sim *core.Simulation) time.Duration {
	return mirrorImageCastDelayMin + time.Duration(sim.RandomFloat("Mirror Image Cast Delay")*float64(mirrorImageCastDelaySpread))
}

func (mi *MirrorImage) ExecuteCustomRotation(sim *core.Simulation) {
	if mi.fireBlastInRange && mi.Fireblast.CD.IsReady(sim) {
		mi.Fireblast.Cast(sim, mi.CurrentTarget)
		mi.nextBoltAt = sim.CurrentTime + mi.castDelay(sim)
	}

	if sim.CurrentTime < mi.nextBoltAt {
		mi.WaitUntil(sim, mi.nextBoltAt)
		return
	}

	if success := mi.Frostbolt.Cast(sim, mi.CurrentTarget); !success {
		mi.Disable(sim)
	}
}

var mirrorImageBaseStats = stats.Stats{
	stats.Mana: 3000, // Unknown
}

var createMirrorImageInheritance = func(mage *Mage) func(stats.Stats) stats.Stats {
	return func(ownerStats stats.Stats) stats.Stats {
		return stats.Stats{
			stats.SpellHit: ownerStats[stats.SpellHit] - float64(mage.Talents.Precision),
			// Warmane logs: 7.9% (17/216 Frostbolts).
			stats.SpellCrit:  8 * core.CritRatingPerCritChance,
			stats.SpellPower: ownerStats[stats.SpellPower] * 0.33,
		}
	}
}

// Frostbolt 59638 is a generic-family spell, so no owner talents apply to it.
func (mi *MirrorImage) registerFrostboltSpell() {
	mi.Frostbolt = mi.RegisterSpell(core.SpellConfig{
		ActionID:     core.ActionID{SpellID: 59638},
		SpellSchool:  core.SpellSchoolFrost,
		ProcMask:     core.ProcMaskSpellDamage,
		MissileSpeed: 24,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.01,
		},
		Cast: core.CastConfig{
			DefaultCast: core.Cast{
				CastTime: time.Second * 3,
			},
		},

		DamageMultiplier: 1,
		CritMultiplier:   mi.DefaultSpellCritMultiplier(),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			mi.nextBoltAt = sim.CurrentTime + mi.castDelay(sim)

			// DBC 162 + 1d7, but Warmane hits one point wider (340-347 at 591 SP).
			baseDamage := sim.Roll(163, 170) + 0.3*spell.SpellPower()
			result := spell.CalcDamage(sim, target, baseDamage, spell.OutcomeMagicHitAndCrit)
			spell.WaitTravelTime(sim, func(sim *core.Simulation) {
				// The missile vanishes with the image.
				if mi.IsEnabled() {
					spell.DealDamage(sim, result)
				}
			})
		},
	})
}

// Fire Blast 59637 is a Mage-family spell that shares Fire Blast's family flag, so the owner's
// spell modifiers apply to it: Fire Power, Spell Impact, Incineration, the Spell Power and
// Burnout crit damage talents, Flame Throwing's range (and Arcane Power, see above).
// Owner auras that aren't spell modifiers (Playing with Fire, Critical Mass, Molten Fury,
// Arcane Instability, Torment the Weak) don't apply.
// TODO: Combustion's crit chance / crit damage likely applies too; untested.
func (mi *MirrorImage) registerFireblastSpell() {
	mage := mi.mageOwner

	mi.Fireblast = mi.RegisterSpell(core.SpellConfig{
		ActionID:    core.ActionID{SpellID: 59637},
		SpellSchool: core.SpellSchoolFire,
		ProcMask:    core.ProcMaskSpellDamage,

		ManaCost: core.ManaCostOptions{
			BaseCost: 0.01,
		},
		Cast: core.CastConfig{
			CD: core.Cooldown{
				Timer:    mi.NewTimer(),
				Duration: mirrorImageFireBlastTimer,
			},
		},

		BonusCritRating: float64(mage.Talents.Incineration) * 2 * core.CritRatingPerCritChance,
		DamageMultiplierAdditive: 1 +
			.02*float64(mage.Talents.SpellImpact) +
			.02*float64(mage.Talents.FirePower),
		DamageMultiplier: 1,
		CritMultiplier:   mi.SpellCritMultiplier(1, mage.bonusCritDamage),
		ThreatMultiplier: 1,

		ApplyEffects: func(sim *core.Simulation, target *core.Unit, spell *core.Spell) {
			// DBC 87 + 1d11, one point wider on Warmane like Frostbolt.
			baseDamage := sim.Roll(88, 99) + 0.15*spell.SpellPower()
			spell.CalcAndDealDamage(sim, target, baseDamage, spell.OutcomeMagicHitAndCrit)
		},
	})
}
