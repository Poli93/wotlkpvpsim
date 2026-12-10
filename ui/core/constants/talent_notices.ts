// Notes on how the sim models a talent, shown behind an icon on the talent in the talent trees, like the
// gear tab's notices: research findings as info, and warnings for what the sim leaves out or gets wrong.
// The proc rates are generated (TALENT_PROC_RATES, from tools/procrates); the rest is kept by hand.
// tools/procrates' report lists every talent the sim's code never reads, as leads for this file.
import { Class } from '../proto/common';
import { differsFromWarmane, formatPercent, formatSeconds, GearNotice, info, notImplemented, partlyImplemented, untested } from './item_notices';
import { GeneratedTalentRate, TALENT_PROC_RATES } from './proc_rates_auto_gen';

// By class, then the talent's field name as the talent trees name it. Hunter pet talents go under Hunter.
export const TALENT_NOTICES: Partial<Record<Class, Record<string, GearNotice[]>>> = {
	[Class.ClassDeathknight]: {
		annihilation: [partlyImplemented("The sim doesn't add its crit chance to Scourge Strike.")],
		magicSuppression: [notImplemented('You take 6% less damage from all magic, and your Anti-Magic Shell absorbs an additional 25% of spell damage.')],
		viciousStrikes: [partlyImplemented("The sim doesn't add its crit chance to Death Strike.")],
		wanderingPlague: [differsFromWarmane('On Warmane, Wandering Plague deals about 0.944× the disease tick; the sim deals the full tick.')],
	},
	[Class.ClassDruid]: {
		improvedBarkskin: [notImplemented('Increases the damage reduction granted by your Barkskin spell by 10%.')],
		leaderOfThePack: [
			info(
				"On Warmane, Leader of the Pack and Rampage don't stack: while Leader of the Pack is up, a warrior's Rampage waits, and takes over at that warrior's next aura rescan, every 3 sec.",
			),
		],
		omenOfClarity: [
			info(
				'Clearcasting also procs from missed, dodged and parried white swings and spells. Of the bear and cat abilities only Maul procs it, at 8.75% per target hit, like a 1.5 sec cast at 3.5 PPM.',
			),
		],
	},
	[Class.ClassHunter]: {
		improvedArcaneShot: [differsFromWarmane("The sim also shortens Arcane Shot's cooldown by 0.2 sec per rank; the talent only adds 5% damage per rank.")],
		piercingShots: [
			differsFromWarmane(
				"On Warmane, its damage also gets Improved Tracking's bonus against the tracked creature type (5% at 5/5); the sim's ignores it.",
			),
		],
		sniperTraining: [info('It ticks on a fixed 1 sec grid, so it fires 5 to 6 sec after you stop moving.')],
	},
	[Class.ClassMage]: {
		arcaneFocus: [differsFromWarmane('The talent gives Arcane Explosion 1% hit per rank; the sim gives 2%.')],
		tormentTheWeak: [partlyImplemented("The sim doesn't apply it to Frostbolt.")],
		wintersChill: [partlyImplemented("The sim leaves out the talent's own Frostbolt crit chance and models only the debuff.")],
		worldInFlames: [partlyImplemented("The sim doesn't add its crit chance to Blizzard.")],
	},
	[Class.ClassPaladin]: {
		blessedLife: [notImplemented('All attacks against you have a 4% chance to cause half damage.')],
		judgementsOfThePure: [partlyImplemented('The sim models only the haste, not the 5% per rank bonus to Seal and Judgement damage.')],
		purifyingPower: [
			notImplemented(
				'Reduces the mana cost of your Cleanse, Purify and Consecration spells by 5% and reduces the cooldown of your Exorcism and Holy Wrath spells by 17%.',
			),
		],
		righteousVengeance: [
			differsFromWarmane("On Warmane, its damage also gets Crusade's 3% bonus against humanoids, demons, undead and elementals; the sim's ignores it."),
		],
	},
	[Class.ClassPriest]: {
		testOfFaith: [notImplemented('Increases healing by 12% on friendly targets at or below 50% health.')],
		twinDisciplines: [
			info("Ranks 1 to 4 increase Mind Sear's damage by 1% per rank, but rank 5 doesn't: at 5/5 Mind Sear gets no bonus."),
			partlyImplemented("The sim gives Mind Sear no bonus at any rank, so at ranks 1 to 4 it's 1% to 4% low."),
		],
	},
	[Class.ClassShaman]: {
		ancestralHealing: [
			notImplemented("Reduces your target's physical damage taken by 10% for 15 sec after getting a critical effect from one of your healing spells."),
		],
	},
	[Class.ClassWarlock]: {
		conflagrate: [differsFromWarmane('On Warmane, its damage over time is 0.714× the Immolate tick it consumes; the sim uses 0.667×.')],
		improvedSearingPain: [differsFromWarmane('The talent gives 4% / 7% / 10% extra crit chance; the sim gives 0.04% / 0.07% / 0.1%.')],
	},
	[Class.ClassWarrior]: {
		focusedRage: [partlyImplemented("The sim doesn't lower Mortal Strike's and Bloodthirst's rage cost.")],
		improvedDisciplines: [partlyImplemented("The sim shortens only Shield Wall's cooldown; Recklessness keeps its full cooldown.")],
		rampage: [
			info(
				"On Warmane, Rampage and Leader of the Pack don't stack: while Leader of the Pack is up, Rampage waits, and takes over at the warrior's next aura rescan, every 3 sec.",
			),
		],
	},
};

const formatPpm = (ppm: number) => String(Math.round(ppm * 100) / 100);

// A generated talent rate, its value at each rank ("3% / 6% / 9%"), or one value when every rank has it.
const talentRateNotice = ({ ppm, chance, icdMs, label, unconfirmed }: GeneratedTalentRate): GearNotice => {
	const values = ppm ?? chance ?? [];
	const shown = (values.every(v => v === values[0]) ? values.slice(0, 1) : values).map(v => (ppm ? formatPpm(v) : formatPercent(v))).join(' / ');
	const amount = ppm ? `${shown} PPM` : shown;
	const on = label ? ` ${label}` : '';
	if (!unconfirmed) {
		return info(`${ppm ? 'Proc rate' : 'Proc chance'}: ${amount}${on}${icdMs ? ` (${formatSeconds(icdMs)} cooldown)` : ''}`);
	}
	return untested(`The sim uses ${ppm ? amount : `a ${amount} chance`}${on}${icdMs ? ` with a ${formatSeconds(icdMs)} cooldown` : ''}.`);
};

// The talent's generated rates, then its notes; only the notes if one of them states the rate.
export const talentNotices = (klass: Class, fieldName: string): GearNotice[] => {
	const notes = TALENT_NOTICES[klass]?.[fieldName] ?? [];
	const rates = TALENT_PROC_RATES[klass]?.[fieldName];
	return !rates || notes.some(n => n.statesRate) ? notes : [...rates.map(talentRateNotice), ...notes];
};
