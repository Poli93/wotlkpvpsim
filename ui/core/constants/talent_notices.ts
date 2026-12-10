// Notes on how the sim models a talent, shown behind an icon on the talent in the talent trees, like the
// gear tab's notices. Kept by hand: tools/procrates lists in its report every talent the sim's code never
// reads, most of which (range, crowd control, movement, PvP) a sim has nothing to model with.
import { Class } from '../proto/common';
import { GearNotice, notImplemented } from './item_notices';

// By class, then the talent's field name as the talent trees name it. Hunter pet talents go under Hunter.
export const TALENT_NOTICES: Partial<Record<Class, Record<string, GearNotice[]>>> = {
	[Class.ClassDeathknight]: {
		magicSuppression: [notImplemented('You take 6% less damage from all magic, and your Anti-Magic Shell absorbs an additional 25% of spell damage.')],
	},
	[Class.ClassDruid]: {
		improvedBarkskin: [notImplemented('Increases the damage reduction granted by your Barkskin spell by 10%.')],
	},
	[Class.ClassPaladin]: {
		blessedLife: [notImplemented('All attacks against you have a 4% chance to cause half damage.')],
		purifyingPower: [
			notImplemented(
				'Reduces the mana cost of your Cleanse, Purify and Consecration spells by 5% and reduces the cooldown of your Exorcism and Holy Wrath spells by 17%.',
			),
		],
	},
	[Class.ClassPriest]: {
		testOfFaith: [notImplemented('Increases healing by 12% on friendly targets at or below 50% health.')],
	},
	[Class.ClassShaman]: {
		ancestralHealing: [
			notImplemented("Reduces your target's physical damage taken by 10% for 15 sec after getting a critical effect from one of your healing spells."),
		],
	},
};

export const talentNotices = (klass: Class, fieldName: string): GearNotice[] => TALENT_NOTICES[klass]?.[fieldName] ?? [];
