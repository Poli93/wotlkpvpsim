// The Replay tab's data, built from the first iteration's logs, and what it looks like at a given time. No DOM here.

import { ResourceType } from '../../proto/api.js';
import { OtherAction, Stat } from '../../proto/common.js';
import { ActionId, defaultTargetIcon } from '../../proto_utils/action_id.js';
import { AuraUptimeLog, CastLog, DamageDealtLog, Entity, ResourceChangedLog, SimLog, SwingTimerLog } from '../../proto_utils/logs_parser.js';
import { SimResult, SimResultFilter, UnitMetrics } from '../../proto_utils/sim_result.js';
import { isHealingSpec } from '../../proto_utils/utils.js';

// gcd: a cast that used the GCD. press: a button press off the GCD. auto: auto attacks and procs.
export type ReplayLane = 'gcd' | 'press' | 'auto';

export interface ReplayCast {
	readonly actionId: ActionId;
	readonly lane: ReplayLane;
	readonly start: number;
	// Seconds until the player can act again, and the part of it spent casting. Both 0 off the GCD.
	readonly busy: number;
	readonly castTime: number;
	// False for a hard cast that was cut short.
	readonly completed: boolean;
	// Damage of its direct hits, on every target and with the hits of the spells it triggers (Mutilate's two hands).
	// For a healer, healing and shielding.
	amount: number;
	// The part of a heal that was over the targets' missing health.
	overheal: number;
	isHeal: boolean;
	crit: boolean;
	// 'Miss', 'Dodge' or 'Parry' when no hit landed.
	avoided: string;
	// When the first hit landed, null when the cast hits nothing.
	landedAt: number | null;
	// The first unit it hit.
	target: Entity | null;
	// The line of its lane the icon stands on, so presses at the same moment don't cover each other.
	row: number;
}

interface Sample {
	readonly time: number;
	readonly value: number;
}

export interface ReplayResource {
	readonly type: ResourceType;
	readonly initial: number;
	readonly max: number;
	readonly samples: ReadonlyArray<Sample>;
}

export interface ReplayAura {
	readonly actionId: ActionId;
	readonly start: number;
	end: number;
	readonly stacks: Array<Sample>;
	// Each time the expiry was set: from `time` on the aura runs out at `expiresAt`, out of `duration` seconds in all.
	// Empty for an aura that never runs out by itself.
	readonly expiries: Array<{ readonly time: number; readonly expiresAt: number; readonly duration: number }>;
}

// Auras in places: slots[i] holds the auras shown in place i, in time order, never two at once.
export interface ReplayAuraRow {
	readonly slots: ReadonlyArray<ReadonlyArray<ReplayAura>>;
}

// A hit dealt by a pet or taken by the player.
export interface ReplayHit {
	readonly time: number;
	readonly actionId: ActionId;
	readonly amount: number;
	readonly crit: boolean;
	// 'Miss', 'Dodge', 'Parry', 'Block' or 'Absorb' when it did no damage.
	readonly avoided: string;
}

export interface ReplayHealth {
	readonly initial: number;
	readonly samples: ReadonlyArray<Sample>;
	// The log has no maximum health: it is what the unit starts with, then what heals fill it up to.
	readonly max: ReadonlyArray<Sample>;
}

// Someone the player has targeted: an enemy, or for a healer also a unit of the raid.
export interface ReplayTarget {
	readonly name: string;
	readonly iconUrl: string;
	readonly isEnemy: boolean;
	// Null for an enemy, see ReplayRun.targetHealth, and for a unit that takes no damage.
	readonly health: ReplayHealth | null;
	readonly ownAuras: ReplayAuraRow;
	readonly otherAuras: ReplayAuraRow;
}

// Pets of one kind, e.g. the three Mirror Images.
export interface ReplayPet {
	readonly name: string;
	readonly iconUrl: string;
	readonly start: number;
	readonly end: number;
	// How many are out.
	readonly count: ReadonlyArray<Sample>;
	// Null when more than one is out at a time, as same-name pets share their log.
	readonly resource: ReplayResource | null;
	readonly hits: ReadonlyArray<ReplayHit>;
}

// One of the player's own buffs, or its debuff on an enemy, as a bar on the strip.
export interface ReplayAuraBar {
	readonly actionId: ActionId;
	readonly name: string;
	readonly isDebuff: boolean;
	readonly start: number;
	readonly end: number;
	// When it was applied again or extended while up.
	readonly refreshes: ReadonlyArray<number>;
	readonly row: number;
}

// The swing timer of one of the player's weapons.
export interface ReplaySwingTimer {
	readonly name: string;
	// Each time the timer moved: from `time` on the next swing is due at `nextAt`, out of `duration` seconds between swings.
	readonly changes: ReadonlyArray<{ readonly time: number; readonly nextAt: number; readonly duration: number }>;
}

export interface ReplayMark {
	readonly actionId: ActionId;
	readonly time: number;
}

// A damage over time effect of the player, with its ticks in time order.
export interface ReplayDot {
	readonly actionId: ActionId;
	readonly ticks: ReadonlyArray<{ readonly time: number; readonly amount: number; readonly crit: boolean }>;
}

export interface ReplayRun {
	// The first event of the run in seconds from the pull: before 0 with a prepull.
	readonly start: number;
	// The end of the fight.
	readonly end: number;
	readonly isHealer: boolean;
	readonly lanes: Record<ReplayLane, ReadonlyArray<ReplayCast>>;
	// Health is only logged for units that take damage.
	readonly health: ReplayHealth | null;
	readonly resources: ReadonlyArray<ReplayResource>;
	// Ready runes by type (blood, frost, unholy, death), empty for other classes. The log doesn't tell a type's runes apart.
	readonly runes: ReadonlyArray<ReplayResource>;
	// The points on the current target, null for classes without them.
	readonly comboPoints: ReadonlyArray<Sample> | null;
	readonly buffs: ReplayAuraRow;
	// By start time.
	readonly auraBars: ReadonlyArray<ReplayAuraBar>;
	// One for each weapon that swings.
	readonly swingTimers: ReadonlyArray<ReplaySwingTimer>;
	// Pets that aren't out at the same time share a place.
	readonly pets: ReadonlyArray<ReadonlyArray<ReplayPet>>;
	readonly targets: ReadonlyArray<ReplayTarget>;
	// Which of the targets the player has, as an index. The first one before any change.
	readonly targetChanges: ReadonlyArray<Sample>;
	// Most damage first.
	readonly dots: ReadonlyArray<ReplayDot>;
	// Damage done so far by the player and its pets. For a healer the healing that counted, without overheal.
	readonly done: ReadonlyArray<Sample>;
	// Hits on the player, and the damage of them so far.
	readonly hitsTaken: ReadonlyArray<ReplayHit>;
	readonly damageTaken: ReadonlyArray<Sample>;
	readonly diedAt: number | null;
	// The enemies' health from 1 to 0, straight lines between the points.
	readonly targetHealth: ReadonlyArray<Sample>;
	// Major cooldowns, for the marks on the time slider.
	readonly cooldowns: ReadonlyArray<ReplayMark>;
	// When the enemies get to 35% and 20%.
	readonly executes: ReadonlyArray<{ readonly percent: number; readonly time: number }>;
}

// Log timestamps are rounded to 10 ms.
const LOG_STEP = 0.011;
// Sated, Exhaustion and Weakened Soul: they come with what others in the raid cast.
const RAID_DEBUFFS = [57723, 57724, 57725, 57726, 6788];
// The least time between two auras that share a row of bars, so each has room for its name.
const BAR_GAP = 1;
// The longest a hit is still matched to the cast it came from, for missiles.
const MAX_TRAVEL = 4;

const BAR_RESOURCES: Array<ResourceType> = [
	ResourceType.ResourceTypeMana,
	ResourceType.ResourceTypeEnergy,
	ResourceType.ResourceTypeRage,
	ResourceType.ResourceTypeFocus,
	ResourceType.ResourceTypeRunicPower,
];

const RUNES: Array<ResourceType> = [
	ResourceType.ResourceTypeBloodRune,
	ResourceType.ResourceTypeFrostRune,
	ResourceType.ResourceTypeUnholyRune,
	ResourceType.ResourceTypeDeathRune,
];

// The scale of a bar that never fills up in the run.
const DEFAULT_MAX: Partial<Record<ResourceType, number>> = {
	[ResourceType.ResourceTypeEnergy]: 100,
	[ResourceType.ResourceTypeRage]: 100,
	[ResourceType.ResourceTypeFocus]: 100,
	[ResourceType.ResourceTypeRunicPower]: 100,
};

// The number of items with a time at or before `time`, for items in time order.
export function countUntil<T>(items: ReadonlyArray<T>, time: number, timeOf: (item: T) => number): number {
	let lo = 0;
	let hi = items.length;
	while (lo < hi) {
		const mid = (lo + hi) >> 1;
		if (timeOf(items[mid]) <= time) lo = mid + 1;
		else hi = mid;
	}
	return lo;
}

const sampleTime = (sample: Sample) => sample.time;
const castStart = (cast: ReplayCast) => cast.start;
const auraStart = (aura: ReplayAura) => aura.start;
const lastValue = (samples: ReadonlyArray<Sample>, initial: number) => (samples.length ? samples[samples.length - 1].value : initial);

function valueAt(samples: ReadonlyArray<Sample>, time: number, initial: number): number {
	const count = countUntil(samples, time, sampleTime);
	return count ? samples[count - 1].value : initial;
}

// Puts items that last a while in places: each keeps the first one that is free when it starts.
function assignPlaces<T extends { readonly start: number; readonly end: number }>(items: ReadonlyArray<T>): Array<Array<T>> {
	const places: Array<Array<T>> = [];
	for (const item of items) {
		const free = places.find(place => place[place.length - 1].end <= item.start);
		if (free) free.push(item);
		else places.push([item]);
	}
	return places;
}

function buildResource(unit: UnitMetrics, type: ResourceType): ReplayResource | null {
	const logs = unit.groupedResourceLogs[type];
	if (!logs?.length) return null;
	const samples = logs.map(log => ({ time: log.timestamp, value: log.valueAfter }));
	const seen = logs.reduce((max, log) => Math.max(max, log.valueBefore, log.valueAfter), 0);
	return { type, initial: logs[0].valueBefore, max: Math.max(seen, DEFAULT_MAX[type] ?? 0), samples };
}

// A death knight starts with all six runes and no death runes.
function buildRunes(player: UnitMetrics): Array<ReplayResource> {
	const runes = RUNES.map(type => buildResource(player, type));
	if (runes.every(rune => rune == null)) return [];
	return runes.map((rune, i) => rune ?? { type: RUNES[i], initial: RUNES[i] == ResourceType.ResourceTypeDeathRune ? 0 : 2, max: 2, samples: [] });
}

function buildHealth(logs: ReadonlyArray<SimLog>): ReplayHealth | null {
	const changes = logs.filter((log): log is ResourceChangedLog => log.isResourceChanged() && log.resourceType == ResourceType.ResourceTypeHealth);
	if (!changes.length) return null;
	const initial = changes[0].valueBefore;
	const max: Array<Sample> = [{ time: -Infinity, value: initial }];
	for (const log of changes) {
		const isFilledUp = !log.isSpend && log.valueAfter < log.valueBefore + log.amount - 0.01;
		const known = lastValue(max, initial);
		const value = isFilledUp ? log.valueAfter : Math.max(known, log.valueAfter);
		if (value != known) max.push({ time: log.timestamp, value });
	}
	return { initial, samples: changes.map(log => ({ time: log.timestamp, value: log.valueAfter })), max };
}

// Combo points stay on the target they were built on, so they are 0 while the player has another one.
// `shown` is the target the frame is pinned to, null when it follows the player's.
function buildComboPoints(player: UnitMetrics, shown: number | null): Array<Sample> | null {
	const samples: Array<Sample> = [];
	let points = 0;
	let owner = -1;
	let current = 0;
	let hasPoints = false;
	for (const log of player.logs) {
		if (log.isResourceChanged() && log.resourceType == ResourceType.ResourceTypeComboPoints) {
			hasPoints = true;
			points = log.valueAfter;
			if (!log.isSpend) owner = current;
		} else if (log.isTargetChanged()) {
			current = log.targetIndex;
		} else {
			continue;
		}
		samples.push({ time: log.timestamp, value: owner == (shown ?? current) ? points : 0 });
	}
	return hasPoints ? samples : null;
}

// Damage that isn't on an enemy, e.g. what a Sapper Charge does to its user.
const isSelfDamage = (log: DamageDealtLog) => log.isDamage() && !log.target?.isTarget;
const avoidedAs = (log: DamageDealtLog) => (log.miss ? 'Miss' : log.dodge ? 'Dodge' : log.parry ? 'Parry' : '');
const toHit = (log: DamageDealtLog): ReplayHit => ({
	time: log.timestamp,
	actionId: log.actionId!,
	amount: log.amount,
	crit: log.crit,
	avoided: avoidedAs(log) || (log.amount > 0 ? '' : log.block ? 'Block' : 'Absorb'),
});

function buildPets(player: UnitMetrics, runStart: number, runEnd: number, firstPrepullLog: number): Array<Array<ReplayPet>> {
	// By kind, and one of each name, as pets with the same name have the same logs.
	const kinds = new Map<string, Map<string, UnitMetrics>>();
	player.pets.forEach(pet => {
		const kind = pet.name.replace(/ (\d+|Front|Back|Left|Right)$/, '');
		if (!kinds.has(kind)) kinds.set(kind, new Map());
		if (!kinds.get(kind)!.has(pet.name)) kinds.get(kind)!.set(pet.name, pet);
	});

	const pets: Array<ReplayPet> = [];
	kinds.forEach((unitsByName, name) => {
		const units = [...unitsByName.values()];
		const logs = units.flatMap(unit => unit.logs).sort((a, b) => a.logIndex - b.logIndex);
		const hits = logs.filter((log): log is DamageDealtLog => log.isDamageDealt() && log.isDamage() && log.amount > 0 && !!log.actionId?.iconUrl).map(toHit);
		const isSingle = units.length == 1 && player.pets.filter(pet => pet.name == units[0].name).length == 1;
		const resource = isSingle ? BAR_RESOURCES.map(type => buildResource(units[0], type)).find(resource => resource != null) ?? null : null;

		// One ReplayPet for each stretch of time in which at least one is out.
		let out = 0;
		let start = 0;
		let count: Array<Sample> = [];
		const close = (end: number) => {
			if (end > start) pets.push({ name, iconUrl: units[0].petActionId?.iconUrl ?? '', start, end, count, resource, hits });
			count = [];
		};
		for (const log of logs) {
			if (!log.isPetSummon() || (!log.isSummon && out == 0)) continue;
			// As with auras, the setup is logged at 0.00.
			const time = log.logIndex < firstPrepullLog ? runStart : log.timestamp;
			if (out == 0) start = time;
			out += log.isSummon ? 1 : -1;
			count.push({ time, value: out });
			if (out == 0) close(time);
		}
		if (out > 0) close(runEnd);
	});
	return assignPlaces(pets.sort((a, b) => a.start - b.start));
}

// The healing of each heal that wasn't overheal, by log index. The log has the change in health right before the heal.
function effectiveHeals(result: SimResult): (log: DamageDealtLog) => number {
	if (!result.request.raid?.healingEncounter) return log => log.amount;
	return log => {
		const change = log.isHealing() ? result.logs[log.logIndex - 1] : null;
		return change?.isResourceChanged() && change.resourceType == ResourceType.ResourceTypeHealth ? change.valueAfter - change.valueBefore : log.amount;
	};
}

// The healing done so far by the player, as the sim counts it: no overheal, and shields once they absorb.
function buildHealing(result: SimResult, player: UnitMetrics, effective: (log: DamageDealtLog) => number): Array<Sample> {
	const shieldsAbsorb = result.request.raid?.healingEncounter != null;
	const isPlayer = (entity: Entity | null) => entity != null && !entity.isTarget && !entity.isPet && entity.index == player.index;
	// The shields on each unit and what they hold: the log of an absorb has only the shield's id, and two healers can
	// have the same one on a unit.
	const shields = new Map<string, Map<string, { left: number; isMine: boolean }>>();
	const samples: Array<Sample> = [];
	const add = (time: number, amount: number) => amount > 0 && samples.push({ time, value: lastValue(samples, 0) + amount });
	for (const log of result.logs) {
		if (log.isDamageDealt()) {
			if (log.isShielding() && shieldsAbsorb) {
				const key = `${log.target}${log.actionId}`;
				if (!shields.has(key)) shields.set(key, new Map());
				shields.get(key)!.set(String(log.source), { left: log.amount, isMine: isPlayer(log.source) });
			} else if (!log.isDamage() && isPlayer(log.source)) add(log.timestamp, effective(log));
		} else if (log.isAbsorb()) {
			const before = log.amount + log.left;
			const misses = ({ left }: { left: number }) => Math.abs(left - before);
			const [shield] = [...(shields.get(`${log.source}${log.actionId}`)?.values() ?? [])].sort((a, b) => misses(a) - misses(b));
			if (!shield) continue;
			shield.left = log.left;
			if (shield.isMine) add(log.timestamp, log.amount);
		}
	}
	return samples;
}

// Whether `child` is a hit of the ability `parent`: the same spell under another tag, or named after it.
const isPartOf = (child: ActionId, parent: ActionId): boolean =>
	(child.spellId != 0 && child.spellId == parent.spellId) || (parent.baseName != '' && child.name.startsWith(parent.baseName));

// The keys of the player's actions pressed off the GCD, and the spells that are a queued strike (Heroic Strike,
// Maul). Those log both the press that queues them and the strike that lands; the strike is the one shown.
function offGcdPresses(player: UnitMetrics, castLogs: ReadonlyArray<CastLog>): { presses: Set<string>; queuedStrikes: Set<number> } {
	const presses = new Set<string>();
	player.actions.filter(action => action.manualCasts > 0).forEach(action => presses.add(action.actionId.toString()));
	player.majorCooldownLogs.forEach(log => presses.add(log.actionId!.toString()));

	const queuedStrikes = new Set<number>();
	const instantIds = new Map<string, ActionId>();
	castLogs.filter(log => log.castBeganLog.effectiveTime == 0).forEach(log => instantIds.set(log.actionId!.toString(), log.actionId!));
	instantIds.forEach((actionId, key) => {
		if (!actionId.spellId || !actionId.tag || !presses.has(key)) return;
		const strike = actionId.withoutTag().toString();
		if (!instantIds.has(strike)) return;
		presses.delete(key);
		presses.add(strike);
		queuedStrikes.add(actionId.spellId);
	});
	return { presses, queuedStrikes };
}

const makeCast = (actionId: ActionId, lane: ReplayLane, start: number, busy: number, castTime: number, completed: boolean): ReplayCast => ({
	actionId,
	lane,
	start,
	busy,
	castTime,
	completed,
	amount: 0,
	overheal: 0,
	isHeal: false,
	crit: false,
	avoided: '',
	landedAt: null,
	target: null,
	row: 0,
});

function buildCasts(
	player: UnitMetrics,
	castLogs: ReadonlyArray<CastLog>,
	presses: Set<string>,
	queuedStrikes: Set<number>,
	effectiveHeal: ((log: DamageDealtLog) => number) | null,
): Array<ReplayCast> {
	interface Pending {
		readonly cast: ReplayCast;
		readonly logIndex: number;
		readonly doneAt: number;
		readonly targetsHit: Set<string>;
	}
	const pendingByKey = new Map<string, Array<Pending>>();
	const gcdPending: Array<Pending> = [];
	const casts: Array<ReplayCast> = [];
	// Casts that are a hit of another one, shown as part of it.
	const parts = new Set<ReplayCast>();

	for (const log of castLogs) {
		const actionId = log.actionId!;
		// Walks are the Movement tab's.
		if (actionId.otherId == OtherAction.OtherActionMove || !actionId.iconUrl) continue;
		if (actionId.tag && queuedStrikes.has(actionId.spellId)) continue;
		const key = actionId.toString();
		// CastLog's own effectiveTime is the time to the completed line, 0 for instants. The began line has the GCD.
		const busy = log.castBeganLog.effectiveTime;
		const isPress = presses.has(key) || actionId.otherId == OtherAction.OtherActionRestartAttack;
		const lane = busy > 0 ? 'gcd' : isPress ? 'press' : 'auto';
		const cast = makeCast(actionId, lane, log.timestamp, busy, log.castBeganLog.castTime, log.castCompletedLog != null);
		casts.push(cast);
		if (!cast.completed) continue;
		const pending = { cast, logIndex: log.logIndex, doneAt: log.castCompletedLog!.timestamp, targetsHit: new Set<string>() };
		if (!pendingByKey.has(key)) pendingByKey.set(key, []);
		pendingByKey.get(key)!.push(pending);
		if (cast.lane == 'gcd') gcdPending.push(pending);
	}

	const addHit = ({ cast, targetsHit }: Pending, log: DamageDealtLog) => {
		targetsHit.add(String(log.target));
		cast.amount += log.amount;
		cast.landedAt ??= log.timestamp;
		cast.target ??= log.target;
		if (effectiveHeal && !log.isDamage()) {
			cast.isHeal = true;
			cast.overheal += log.amount - effectiveHeal(log);
		}
		const avoided = avoidedAs(log);
		if (avoided) {
			if (cast.amount == 0) cast.avoided = avoided;
		} else {
			cast.avoided = '';
			cast.crit ||= log.crit;
		}
	};
	const canHaveHit = (pending: Pending, log: DamageDealtLog, window: number) =>
		pending.logIndex < log.logIndex && pending.doneAt <= log.timestamp + LOG_STEP && log.timestamp - pending.doneAt <= window;

	for (const log of player.damageDealtLogs) {
		if (log.tick || (!effectiveHeal && (log.isHealing() || log.isShielding())) || !log.actionId || isSelfDamage(log)) continue;
		const own = pendingByKey.get(log.actionId.toString());
		// A hit belongs with the ones its cast has on other targets at the same moment, or else to the oldest cast that has
		// none yet, as missiles land in the order they left.
		const candidates = own?.filter(pending => canHaveHit(pending, log, MAX_TRAVEL)) ?? [];
		const isNew = (pending: Pending) => !pending.targetsHit.has(String(log.target));
		const empty = candidates.find(pending => pending.targetsHit.size == 0);
		// A cast that is only just done has its own hit to come: some spells are cast once for each target.
		const hasOwnCast = candidates.some(pending => pending.targetsHit.size == 0 && log.timestamp - pending.doneAt < LOG_STEP);
		const volley = candidates.find(pending => isNew(pending) && pending.cast.landedAt != null && log.timestamp - pending.cast.landedAt < LOG_STEP);
		const match =
			(hasOwnCast ? empty : volley) ??
			empty ??
			candidates.find(isNew) ??
			candidates[candidates.length - 1];
		if (match) addHit(match, log);
		if (match?.cast.lane == 'gcd') continue;

		let isPart = false;
		// The hit of a spell the cast triggered.
		for (let i = gcdPending.length - 1; i >= 0; i--) {
			const parent = gcdPending[i];
			if (parent.logIndex > log.logIndex) continue;
			if (log.timestamp - parent.doneAt > MAX_TRAVEL) break;
			if (isPartOf(log.actionId, parent.cast.actionId) && canHaveHit(parent, log, Math.max(0.5, parent.cast.busy))) {
				addHit(parent, log);
				if (match?.cast.lane == 'auto') parts.add(match.cast);
				isPart = true;
				break;
			}
		}
		// A proc that logs its hit but no cast.
		if (!match && !isPart && log.actionId.iconUrl && log.amount > 0) {
			const cast = makeCast(log.actionId, 'auto', log.timestamp, 0, 0, true);
			casts.push(cast);
			addHit({ cast, logIndex: log.logIndex, doneAt: log.timestamp, targetsHit: new Set() }, log);
		}
	}
	return casts.filter(cast => !parts.has(cast)).sort((a, b) => a.start - b.start);
}

// The melee weapons first, main hand on top.
const SWING_ORDER = ['Main-hand', 'Off-hand', 'Ranged'];

function buildSwingTimers(player: UnitMetrics): Array<ReplaySwingTimer> {
	const logs = player.logs.filter((log): log is SwingTimerLog => log.isSwingTimer());
	return SWING_ORDER.map(name => ({
		name,
		changes: logs.filter(log => log.weapon == name).map(log => ({ time: log.timestamp, nextAt: log.nextAt, duration: log.duration })),
	})).filter(({ changes }) => changes.length > 0);
}

function buildDots(player: UnitMetrics, isHealer: boolean): Array<ReplayDot> {
	const dots = new Map<string, { actionId: ActionId; ticks: Array<{ time: number; amount: number; crit: boolean }>; total: number }>();
	for (const log of player.damageDealtLogs) {
		if (!log.tick || (isHealer ? !log.isHealing() : !log.isDamage() || isSelfDamage(log)) || log.amount == 0 || !log.actionId?.iconUrl) continue;
		// By name, so an ability used at several ranks is one line.
		const key = log.actionId.baseName;
		if (!dots.has(key)) dots.set(key, { actionId: log.actionId, ticks: [], total: 0 });
		const dot = dots.get(key)!;
		dot.ticks.push({ time: log.timestamp, amount: log.amount, crit: log.crit });
		dot.total += log.amount;
	}
	return [...dots.values()].sort((a, b) => b.total - a.total);
}

// Gives each cast the first row that is free for `width` seconds around it.
function assignRows(casts: Array<ReplayCast>, width: number, maxRows: number) {
	const freeAt: Array<number> = [];
	for (const cast of casts) {
		let row = freeAt.findIndex(time => time <= cast.start);
		if (row == -1) row = Math.min(freeAt.length, maxRows - 1);
		freeAt[row] = cast.start + width;
		cast.row = row;
	}
}

function buildAuras(logs: ReadonlyArray<AuraUptimeLog>, runStart: number, firstPrepullLog: number): Array<ReplayAura> {
	const auras: Array<ReplayAura> = [];
	const latest = new Map<string, ReplayAura>();
	[...logs]
		.sort((a, b) => a.logIndex - b.logIndex)
		.forEach(log => {
			if (!log.actionId?.name || !log.actionId.iconUrl) return;
			const key = log.actionId.toString();
			// Auras of the setup are logged at 0.00, ahead of the prepull's negative times.
			const start = log.logIndex < firstPrepullLog ? runStart : log.gainedAt;
			const stacks = log.stacksChange.map(change => ({ time: change.timestamp, value: change.newStacks }));
			const expiries: ReplayAura['expiries'] = [];
			for (const change of log.expiryChange) {
				const time = change == log.expiryChange[0] ? start : change.timestamp;
				// An extension late in the aura leaves less than the full time, so it keeps the longer one.
				const duration = Math.max(change.expiresAt! - change.timestamp, expiries[expiries.length - 1]?.duration ?? 0);
				expiries.push({ time, expiresAt: change.expiresAt!, duration });
			}
			// The sim takes an aura off at its next event, so the log can have it fade a little after it ran out.
			const end = Math.min(log.fadedAt, expiries[expiries.length - 1]?.expiresAt ?? Infinity);
			// A refresh ends one uptime log and starts the next at the same time.
			const previous = latest.get(key);
			if (previous && log.gainedAt - previous.end < LOG_STEP) {
				previous.end = Math.max(previous.end, end);
				previous.stacks.push(...stacks);
				previous.expiries.push(...expiries);
				return;
			}
			const aura = { actionId: log.actionId, start, end, stacks, expiries };
			auras.push(aura);
			latest.set(key, aura);
		});
	return auras.filter(aura => aura.end > aura.start).sort((a, b) => a.start - b.start);
}

// Each aura has a row of its own, or shares one with auras that are never up around the same time.
function buildAuraBars(auras: ReadonlyArray<{ readonly aura: ReplayAura; readonly unit: string; readonly isDebuff: boolean }>): Array<ReplayAuraBar> {
	const byName = new Map<string, Array<(typeof auras)[number]>>();
	auras.forEach(entry => {
		const name = [entry.aura.actionId.name, entry.unit].filter(Boolean).join(' · ');
		if (!byName.has(name)) byName.set(name, []);
		byName.get(name)!.push(entry);
	});
	const rows: Array<Array<ReplayAura>> = [];
	const bars: Array<ReplayAuraBar> = [];
	byName.forEach((entries, name) => {
		const overlaps = (row: Array<ReplayAura>) =>
			entries.some(({ aura }) => row.some(other => aura.start < other.end + BAR_GAP && other.start < aura.end + BAR_GAP));
		let row = rows.findIndex(row => !overlaps(row));
		if (row == -1) row = rows.push([]) - 1;
		entries.forEach(({ aura, isDebuff }) => {
			rows[row].push(aura);
			bars.push({
				actionId: aura.actionId,
				name,
				isDebuff,
				start: aura.start,
				end: aura.end,
				refreshes: aura.expiries.slice(1).map(change => change.time),
				row,
			});
		});
	});
	return bars.sort((a, b) => a.start - b.start);
}

// The units a healer casts on, and when it turns to each: as it starts the cast.
function buildHealerTargets(player: UnitMetrics, result: SimResult, casts: ReadonlyArray<ReplayCast>): { units: Array<Entity>; changes: Array<Sample> } {
	const healIds = new Set(player.damageDealtLogs.filter(log => !log.isDamage()).map(log => log.actionId!.spellId));
	const gains = result.logs.filter(log => log.isAuraEvent() && (log.isGained || log.isRefreshed));
	const isPlayer = (entity: Entity) => !entity.isTarget && !entity.isPet && entity.index == player.index;
	const units: Array<Entity> = [];
	const changes: Array<Sample> = [];
	for (const cast of casts) {
		let target = cast.target;
		if (!target && cast.completed && cast.actionId.spellId) {
			// It has no hit, so it's the first one to get its aura (Rejuvenation, Beacon of Light). The player's own auras
			// count only for heals, as others are buffs (Divine Plea).
			const doneAt = cast.start + cast.castTime;
			for (let i = countUntil(gains, doneAt - LOG_STEP, log => log.timestamp); i < gains.length && gains[i].timestamp <= doneAt + 0.3; i++) {
				const { source, actionId } = gains[i];
				if (!source || actionId?.spellId != cast.actionId.spellId || (isPlayer(source) && !healIds.has(cast.actionId.spellId))) continue;
				target = source;
				break;
			}
			cast.target = target;
		}
		if (!target) continue;
		let index = units.findIndex(unit => unit.equals(target!));
		if (index == -1) index = units.push(target) - 1;
		if (index != lastValue(changes, -1)) changes.push({ time: cast.start, value: index });
	}
	return { units, changes };
}

// Whether an aura on a unit came from the player. The log doesn't say who applied it: it is the player's when one of the
// player's spells has its id. If someone else has that spell too, the player has to have used it on the unit just then.
function auraOwnership(result: SimResult, player: UnitMetrics, casts: ReadonlyArray<ReplayCast>) {
	const own = new Set([...player.castLogs, ...player.damageDealtLogs].map(log => log.actionId!.spellId).filter(id => id != 0));
	// From the log, as a healer's raid isn't among the result's players.
	const others = new Set<number>();
	for (const log of result.logs) {
		const isUse = log.isCastBegan() || log.isDamageDealt();
		if (isUse && log.actionId?.spellId && log.source && !log.source.isTarget && log.source.index != player.index) others.add(log.actionId.spellId);
	}
	const uses = casts.filter(cast => cast.target).map(cast => ({ spellId: cast.actionId.spellId, unit: cast.target!, from: cast.start, to: (cast.landedAt ?? cast.start + cast.castTime) + 0.3 }));
	player.damageDealtLogs
		.filter(log => !log.tick && log.target && others.has(log.actionId!.spellId))
		.forEach(log => uses.push({ spellId: log.actionId!.spellId, unit: log.target!, from: log.timestamp - 0.3, to: log.timestamp + 0.3 }));
	// An aura of a spell that only others in the raid have.
	const isOthers = ({ actionId }: ReplayAura) => others.has(actionId.spellId) && !own.has(actionId.spellId);
	const isOwn = (aura: ReplayAura, unit: Entity) => {
		const { spellId } = aura.actionId;
		if (!spellId || !own.has(spellId)) return false;
		return !others.has(spellId) || uses.some(use => use.spellId == spellId && use.unit.equals(unit) && use.from <= aura.start && aura.start <= use.to);
	};
	return { isOwn, isOthers };
}

// The look of a raid member that isn't a player of its own, by its name in the healing encounter.
const RAID_MEMBER_ICONS: Array<[RegExp, string]> = [
	[/Tank/, 'ability_warrior_defensivestance'],
	[/^Melee/, 'ability_dualwield'],
	[/^Ranged/, 'ability_marksmanship'],
];

function raidMemberIcon(result: SimResult, unit: Entity): string {
	if (unit.isPet) return ActionId.fromPetName(unit.name).iconUrl || iconUrl('ability_hunter_beastcall');
	const player = result.getPlayers().find(player => player.index == unit.index && player.name == unit.name);
	if (player?.iconUrl) return player.iconUrl;
	return iconUrl(RAID_MEMBER_ICONS.find(([name]) => name.test(unit.name))?.[1] ?? 'spell_holy_greaterheal');
}

const iconUrl = (name: string) => `https://wow.zamimg.com/images/wow/icons/large/${name}.jpg`;

function buildTargetHealth(result: SimResult, duration: number): Array<Sample> {
	const encounter = result.request.encounter;
	const health = encounter?.useHealth ? encounter.targets.reduce((sum, target) => sum + (target.stats[Stat.StatHealth] || 0), 0) : 0;
	if (health > 0) {
		// As in the sim, one pool of all targets' health.
		let left = health;
		const samples: Array<Sample> = [{ time: 0, value: 1 }];
		for (const log of result.logs) {
			if (!log.isDamageDealt() || !log.isDamage() || log.source?.isTarget || log.amount == 0) continue;
			samples.push({ time: log.timestamp, value: Math.max(0, left / health) });
			left -= log.amount;
			samples.push({ time: log.timestamp, value: Math.max(0, left / health) });
		}
		return samples;
	}

	// Without health the sim opens the execute phases by time, so the bar gets to 35, 25 and 20% when they open.
	const at20 = Math.max(encounter?.executeProportion20 ?? 0.2, 0);
	const at25 = Math.max(encounter?.executeProportion25 ?? 0.25, at20);
	const at35 = Math.max(encounter?.executeProportion35 ?? 0.35, at25);
	const timeOf = (proportion: number) => Math.max(0, 1 - proportion) * duration;
	return [
		{ time: 0, value: 1 },
		{ time: timeOf(at35), value: 0.35 },
		{ time: timeOf(at25), value: 0.25 },
		{ time: timeOf(at20), value: 0.2 },
		{ time: duration, value: 0 },
	];
}

// `rowSeconds` is how much of the strip an icon off the GCD covers.
export function buildReplayRun(result: SimResult, filter: SimResultFilter, rowSeconds: number, maxRows: number): ReplayRun | null {
	const players = result.getPlayers(filter);
	if (players.length != 1 || result.logs.length < 2) return null;
	const player = players[0];
	const isHealer = isHealingSpec(player.spec);
	const end = result.firstIterationDuration;

	const start = result.logs.reduce((min, log) => Math.min(min, log.timestamp), 0);
	const firstPrepullLog = result.logs.find(log => log.timestamp < 0)?.logIndex ?? -1;

	const castLogs = [...player.castLogs].sort((a, b) => a.logIndex - b.logIndex);
	const { presses, queuedStrikes } = offGcdPresses(player, castLogs);
	const effective = effectiveHeals(result);
	const casts = buildCasts(player, castLogs, presses, queuedStrikes, isHealer ? effective : null);
	const lanes: Record<ReplayLane, Array<ReplayCast>> = { gcd: [], press: [], auto: [] };
	casts.forEach(cast => lanes[cast.lane].push(cast));
	assignRows(lanes.press, rowSeconds, maxRows);
	assignRows(lanes.auto, rowSeconds, maxRows);

	// Auras without a timer that are up all fight long, like most raid buffs, are scenery.
	const isPermanent = (aura: ReplayAura) => aura.expiries.length == 0 && aura.start <= 0 && aura.end >= end - 0.1;
	const buffs = buildAuras(player.auraUptimeLogs, start, firstPrepullLog).filter(
		aura => !isPermanent(aura) && !queuedStrikes.has(aura.actionId.spellId),
	);

	const enemies = result.getTargets().map(target => new Entity(target.name, '', target.index, true, false));
	let units = enemies;
	let targetChanges: Array<Sample> = [];
	const pinned = result.getTargets(filter);
	if (isHealer) {
		const healerTargets = buildHealerTargets(player, result, lanes.gcd);
		if (healerTargets.units.length) ({ units, changes: targetChanges } = healerTargets);
	} else if (pinned.length == 1) {
		// The one picked in the filter.
		targetChanges = [{ time: -Infinity, value: pinned[0].index }];
	} else {
		targetChanges = [{ time: -Infinity, value: 0 }];
		player.logs.forEach(log => log.isTargetChanged() && targetChanges.push({ time: log.timestamp, value: log.targetIndex }));
	}
	const { isOwn, isOthers } = auraOwnership(result, player, casts);
	const targets = units.map((unit): ReplayTarget => {
		const auraLogs = unit.isTarget
			? result.getTargetWithEncounterIndex(unit.index)?.auraUptimeLogs ?? []
			: AuraUptimeLog.fromLogs(result.logs, unit, end);
		const auras = buildAuras(auraLogs, start, firstPrepullLog);
		return {
			name: unit.isTarget ? result.request.encounter?.targets[unit.index]?.name || unit.name : unit.name,
			iconUrl: unit.isTarget ? defaultTargetIcon : raidMemberIcon(result, unit),
			isEnemy: unit.isTarget,
			health: unit.isTarget ? null : buildHealth(result.logs.filter(log => log.source?.equals(unit))),
			ownAuras: { slots: assignPlaces(auras.filter(aura => isOwn(aura, unit))) },
			otherAuras: { slots: assignPlaces(auras.filter(aura => !isOwn(aura, unit) && !isPermanent(aura))) },
		};
	});

	// The player's debuffs first, then its buffs. A healer's are on too many units to show.
	const debuffs = targets
		.filter(target => target.isEnemy && !isHealer)
		.flatMap(target => target.ownAuras.slots.flat().map(aura => ({ aura, unit: targets.length > 1 ? target.name : '', isDebuff: true })));
	// The sim tags buffs from others in the raid with -1.
	const ownBuffs = buffs.filter(aura => aura.actionId.tag != -1 && !RAID_DEBUFFS.includes(aura.actionId.spellId) && !isOthers(aura));
	const auraBars = buildAuraBars([...debuffs, ...ownBuffs.map(aura => ({ aura, unit: '', isDebuff: false }))]);

	let done: Array<Sample> = [];
	const hitsTaken: Array<ReplayHit> = [];
	const damageTaken: Array<Sample> = [];
	for (const log of result.logs) {
		if (!log.isDamageDealt() || !log.source || !log.target) continue;
		if (log.source.isTarget) {
			if (log.target.isTarget || log.target.isPet || log.target.index != player.index) continue;
			hitsTaken.push(toHit(log));
			if (log.amount > 0) damageTaken.push({ time: log.timestamp, value: lastValue(damageTaken, 0) + log.amount });
		} else if (!isHealer && log.isDamage() && !isSelfDamage(log) && log.source.index == player.index) {
			done.push({ time: log.timestamp, value: lastValue(done, 0) + log.amount });
		}
	}
	if (isHealer) done = buildHealing(result, player, effective);

	const targetHealth = buildTargetHealth(result, end);
	const executes = [35, 20].flatMap(percent => {
		const reached = targetHealth.find(sample => sample.value <= percent / 100 + 1e-9);
		return reached && reached.time < end ? [{ percent, time: reached.time }] : [];
	});

	return {
		start,
		end,
		isHealer,
		lanes,
		health: buildHealth(player.logs),
		resources: BAR_RESOURCES.map(type => buildResource(player, type)).filter((resource): resource is ReplayResource => resource != null),
		runes: buildRunes(player),
		comboPoints: buildComboPoints(player, pinned.length == 1 ? pinned[0].index : null),
		buffs: { slots: assignPlaces(buffs) },
		auraBars,
		swingTimers: buildSwingTimers(player),
		pets: buildPets(player, start, end, firstPrepullLog),
		targets,
		targetChanges,
		dots: buildDots(player, isHealer),
		done,
		hitsTaken,
		damageTaken,
		diedAt: player.logs.find(log => /] Dead$/.test(log.raw))?.timestamp ?? null,
		targetHealth,
		cooldowns: player.majorCooldownLogs.filter(log => log.actionId!.iconUrl).map(log => ({ actionId: log.actionId!, time: log.timestamp })),
		executes,
	};
}

export function resourceAt(resource: ReplayResource, time: number): number {
	return valueAt(resource.samples, time, resource.initial);
}

export function healthAt(health: ReplayHealth, time: number): { value: number; max: number } {
	const value = valueAt(health.samples, time, health.initial);
	return { value, max: Math.max(value, valueAt(health.max, time, health.initial)) };
}

// A running total, or combo points, at `time`.
export const totalAt = (samples: ReadonlyArray<Sample>, time: number): number => valueAt(samples, time, 0);

export const targetAt = (run: ReplayRun, time: number): number => valueAt(run.targetChanges, time, run.targetChanges[0]?.value ?? 0);

// The pet in one place at `time`, or null when the place is empty.
export function petAt(place: ReadonlyArray<ReplayPet>, time: number): ReplayPet | null {
	const pet = place[countUntil(place, time, pet => pet.start) - 1];
	return pet && time < pet.end ? pet : null;
}

// The latest `count` hits up to `time`, newest first.
export function latestHits(hits: ReadonlyArray<ReplayHit>, time: number, count: number): Array<ReplayHit> {
	const until = countUntil(hits, time, hit => hit.time);
	return hits.slice(Math.max(0, until - count), until).reverse();
}

export function targetHealthAt(run: ReplayRun, time: number): number {
	const { targetHealth } = run;
	const count = countUntil(targetHealth, time, sampleTime);
	if (count == 0) return 1;
	const from = targetHealth[count - 1];
	const to = targetHealth[count];
	if (!to || to.time == from.time) return from.value;
	return from.value + ((to.value - from.value) * (time - from.time)) / (to.time - from.time);
}

// The aura in one place of a row at `time`, or null when the place is empty.
export function auraAt(slot: ReadonlyArray<ReplayAura>, time: number): ReplayAura | null {
	const count = countUntil(slot, time, auraStart);
	const aura = count ? slot[count - 1] : null;
	return aura && time < aura.end ? aura : null;
}

export function stacksAt(aura: ReplayAura, time: number): number {
	return valueAt(aura.stacks, time, 0);
}

// The seconds left on an aura as the game would show them at `time`, not knowing of later refreshes, and the part of
// its duration that is left. Null for an aura that never runs out by itself.
export function timerAt(aura: ReplayAura, time: number): { left: number; fraction: number } | null {
	const expiry = aura.expiries[countUntil(aura.expiries, time, change => change.time) - 1];
	if (!expiry) return null;
	const left = Math.max(0, expiry.expiresAt - time);
	return { left, fraction: Math.min(1, left / expiry.duration) };
}

// The seconds until the next swing at `time`, and how far the timer is, from 0 to 1. A swing that is due but can't land yet
// (out of range, attacks stopped) waits at 1. Null while the weapon has no timer.
export function swingAt(timer: ReplaySwingTimer, time: number): { left: number; fraction: number } | null {
	const change = timer.changes[countUntil(timer.changes, time, change => change.time) - 1];
	if (!change || change.duration <= 0) return null;
	const left = Math.max(0, change.nextAt - time);
	return { left, fraction: Math.max(0, 1 - left / change.duration) };
}

// The latest tick of a damage over time effect at `time`, or null before the first.
export function tickAt(dot: ReplayDot, time: number) {
	return dot.ticks[countUntil(dot.ticks, time, tick => tick.time) - 1] ?? null;
}

// The cast the player is busy with at `time`: casting it or on the GCD it started.
export function busyCastAt(run: ReplayRun, time: number): ReplayCast | null {
	const count = countUntil(run.lanes.gcd, time, castStart);
	const cast = count ? run.lanes.gcd[count - 1] : null;
	return cast && time < cast.start + cast.busy ? cast : null;
}

// The index range of the casts that began in `from` to `to`.
export const castRange = (casts: ReadonlyArray<ReplayCast>, from: number, to: number): [number, number] => [
	countUntil(casts, from, castStart),
	countUntil(casts, to, castStart),
];

// The start of the GCD cast before (-1) or after (1) `time`, or null when there is none.
export function stepCast(run: ReplayRun, time: number, direction: 1 | -1): number | null {
	const casts = run.lanes.gcd;
	if (direction == 1) return casts[countUntil(casts, time + 0.005, castStart)]?.start ?? null;
	return casts[countUntil(casts, time - 0.005, castStart) - 1]?.start ?? null;
}
