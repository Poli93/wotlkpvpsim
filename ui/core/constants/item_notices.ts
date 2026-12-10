// Notes on how the sim models a piece of gear: what it leaves out, what no Warmane test backs yet, and
// what it rolls. The gear tab shows them behind an icon beside the item or enchant, ported from the gear
// notices of wowsims/forever. The proc rates and the procs the sim lacks are generated
// (proc_rates_auto_gen.ts, from tools/procrates); everything else here is kept by hand.
import { Spec } from '../proto/common';
import { ENCHANT_PROC_RATES, GeneratedProcRate, ITEM_PROC_RATES, SET_BONUS_PROC_RATES, UNIMPLEMENTED_ITEM_PROCS } from './proc_rates_auto_gen';

export enum GearNoticeKind {
	// The effect is not in the sim.
	NotImplemented,
	// The sim models part of the effect.
	PartlyImplemented,
	// Implemented, but no Warmane test backs it yet.
	Untested,
	// Warmane showed something the sim does not use yet.
	DiffersFromWarmane,
	// Neutral information, such as a proc rate measured on Warmane. The only kind that is not a warning.
	Info,
}

export interface GearNotice {
	kind: GearNoticeKind;
	text: string;
	// Shown to these specs only; to every spec when unset.
	specs?: Spec[];
	// The notice states the gear's proc rate, so the generated rate is left out.
	statesRate?: boolean;
}

export interface SetBonusNotices {
	// The set's name and its other faction's name, as the items carry them in setName.
	names: string[];
	// By piece count.
	bonuses: Record<number, GearNotice[]>;
}

export const isWarning = (notice: GearNotice): boolean => notice.kind !== GearNoticeKind.Info;

const notImplemented = (text: string): GearNotice => ({ kind: GearNoticeKind.NotImplemented, text });
const partlyImplemented = (text: string): GearNotice => ({ kind: GearNoticeKind.PartlyImplemented, text });
const untested = (text: string): GearNotice => ({ kind: GearNoticeKind.Untested, text });
const differsFromWarmane = (text: string): GearNotice => ({ kind: GearNoticeKind.DiffersFromWarmane, text });
const info = (text: string): GearNotice => ({ kind: GearNoticeKind.Info, text });
// A proc rate kept by hand, shown in place of the generated one.
const rate = (notice: GearNotice): GearNotice => ({ ...notice, statesRate: true });

const formatPercent = (chance: number) => `${Math.round(chance * 10000) / 100}%`;
const formatSeconds = (ms: number) => `${Math.round(ms / 10) / 100} sec`;

// A generated rate: a line when the game data states it, a warning when it does not.
const procRateNotice = ({ ppm, chance = 0, icdMs, label, unconfirmed }: GeneratedProcRate): GearNotice => {
	const amount = ppm ? `${ppm.toFixed(2)} PPM` : formatPercent(chance);
	const on = label ? ` ${label}` : '';
	if (!unconfirmed) {
		return info(`${ppm ? 'Proc rate' : 'Proc chance'}: ${amount}${on}${icdMs ? ` (${formatSeconds(icdMs)} cooldown)` : ''}`);
	}
	return untested(`The sim uses ${ppm ? amount : `a ${amount} chance`}${on}${icdMs ? ` with a ${formatSeconds(icdMs)} cooldown` : ''}.`);
};

// The gear's generated rates, then its notices; only the notices if one of them states the rate.
const withRates = (notices: GearNotice[], rates?: GeneratedProcRate[]): GearNotice[] =>
	!rates || notices.some(n => n.statesRate) ? notices : [...rates.map(procRateNotice), ...notices];

const tinyAbominationNotices: GearNotice[] = [
	untested("Whether Manifest Anger's own seal proc keeps its mote, and whether procs such as Seal of Vengeance grant motes at all."),
];

// By item id. Gems are items, so a gem's notices go here too.
export const ITEM_NOTICES = new Map<number, GearNotice[]>([
	[12590, [rate(info('Proc rate: 1.00 PPM'))]], // Felstriker
	[29996, [rate(info('Proc rate: 1.00 PPM'))]], // Rod of the Sun King
	[
		32486, // Ashtongue Talisman of Equilibrium
		[untested('Assumes the Starfire that procs it does not benefit, and that any finished cast can proc it, not only hits.')],
	],
	[
		40321, // Idol of the Shooting Star
		[
			differsFromWarmane(
				"On Warmane, Wrath of Cenarius also scales the idol's 165 spell power on Starfire ((SP + 165) × 1.2); the sim scales only your own spell power.",
			),
		],
	],
	[45522, [untested('The sim uses a 10% chance on crits.')]], // Blood of the Old God
	[46017, [partlyImplemented('The Blessing of Ancient Kings shield does not stack with itself up to 20,000.')]], // Val'anyr, Hammer of Ancient Kings
	[50351, tinyAbominationNotices], // Tiny Abomination in a Jar
	[50706, tinyAbominationNotices], // Tiny Abomination in a Jar (heroic)
]);

// By enchant effect id, which every enchant sharing the effect carries. Lifeward's 3 PPM shows as a
// generated "Warmane validation needed" line, like the other unconfirmed rates.
export const ENCHANT_NOTICES = new Map<number, GearNotice[]>([]);

export const SET_BONUS_NOTICES: SetBonusNotices[] = [
	{
		names: ['Lightsworn Plate'],
		bonuses: {
			4: [notImplemented('When you activate Divine Plea, you gain 12% dodge for 10 sec.')],
		},
	},
	{
		names: ['Malefic Raiment'],
		bonuses: {
			2: [notImplemented('Each time one of your Corruption or Immolate spells deals periodic damage, you heal 70 health.')],
		},
	},
];

const appliesTo = (spec: Spec) => (notice: GearNotice) => !notice.specs || notice.specs.includes(spec);

export const itemNotices = (itemId: number, spec: Spec): GearNotice[] => {
	const missing = UNIMPLEMENTED_ITEM_PROCS[itemId];
	const notices = [...(missing ? [notImplemented(missing)] : []), ...(ITEM_NOTICES.get(itemId) ?? [])];
	return withRates(notices, ITEM_PROC_RATES[itemId]).filter(appliesTo(spec));
};

export const enchantNotices = (effectId: number, spec: Spec): GearNotice[] =>
	withRates(ENCHANT_NOTICES.get(effectId) ?? [], ENCHANT_PROC_RATES[effectId]).filter(appliesTo(spec));

// The set's notices by piece count, in piece order, leaving out piece counts with none for the spec.
export const setBonusNotices = (setName: string, spec: Spec): Array<[number, GearNotice[]]> => {
	if (!setName) return [];
	const kept = SET_BONUS_NOTICES.find(s => s.names.includes(setName))?.bonuses ?? {};
	const rates = SET_BONUS_PROC_RATES[setName] ?? {};
	const pieces = [...new Set([...Object.keys(kept), ...Object.keys(rates)].map(Number))].sort((a, b) => a - b);
	return pieces
		.map((n): [number, GearNotice[]] => [n, withRates(kept[n] ?? [], rates[n]).filter(appliesTo(spec))])
		.filter(([, notices]) => notices.length > 0);
};
