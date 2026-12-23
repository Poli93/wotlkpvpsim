// The Replay tab's data, built from the first iteration's logs, and what it looks like at a given time. No DOM here.

import { ResourceType } from '../../proto/api.js';
import { OtherAction, Stat } from '../../proto/common.js';
import { ActionId } from '../../proto_utils/action_id.js';
import { AuraUptimeLog, CastLog, DamageDealtLog } from '../../proto_utils/logs_parser.js';
import { SimResult, SimResultFilter, UnitMetrics } from '../../proto_utils/sim_result.js';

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
	damage: number;
	crit: boolean;
	// 'Miss', 'Dodge' or 'Parry' when no hit landed.
	avoided: string;
	// When the first hit landed, null when the cast hits nothing.
	landedAt: number | null;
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

// Auras in columns: slots[i] holds the auras shown in place i, in time order, never two at once.
export interface ReplayAuraRow {
	readonly slots: ReadonlyArray<ReadonlyArray<ReplayAura>>;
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
	readonly targetName: string;
	readonly lanes: Record<ReplayLane, ReadonlyArray<ReplayCast>>;
	// Health is only logged for units that take damage.
	readonly health: ReplayResource | null;
	readonly resources: ReadonlyArray<ReplayResource>;
	readonly comboPoints: ReplayResource | null;
	readonly buffs: ReplayAuraRow;
	readonly ownDebuffs: ReplayAuraRow;
	readonly raidDebuffs: ReplayAuraRow;
	// Most damage first.
	readonly dots: ReadonlyArray<ReplayDot>;
	// Damage done so far by the player and its pets.
	readonly damage: ReadonlyArray<Sample>;
	// The target's health from 1 to 0, straight lines between the points.
	readonly targetHealth: ReadonlyArray<Sample>;
	// Major cooldowns, for the marks on the time slider.
	readonly cooldowns: ReadonlyArray<ReplayMark>;
	// When the target gets to 35% and 20%.
	readonly executes: ReadonlyArray<{ readonly percent: number; readonly time: number }>;
}

// Log timestamps are rounded to 10 ms.
const LOG_STEP = 0.011;
// The longest a hit is still matched to the cast it came from, for missiles.
const MAX_TRAVEL = 4;

const BAR_RESOURCES: Array<ResourceType> = [
	ResourceType.ResourceTypeMana,
	ResourceType.ResourceTypeEnergy,
	ResourceType.ResourceTypeRage,
	ResourceType.ResourceTypeFocus,
	ResourceType.ResourceTypeRunicPower,
];

// The scale of a bar that never fills up in the run.
const DEFAULT_MAX: Partial<Record<ResourceType, number>> = {
	[ResourceType.ResourceTypeEnergy]: 100,
	[ResourceType.ResourceTypeRage]: 100,
	[ResourceType.ResourceTypeFocus]: 100,
	[ResourceType.ResourceTypeRunicPower]: 100,
	[ResourceType.ResourceTypeComboPoints]: 5,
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

function buildResource(unit: UnitMetrics, type: ResourceType): ReplayResource | null {
	const logs = unit.groupedResourceLogs[type];
	if (!logs?.length) return null;
	const samples = logs.map(log => ({ time: log.timestamp, value: log.valueAfter }));
	const seen = logs.reduce((max, log) => Math.max(max, log.valueBefore, log.valueAfter), 0);
	return { type, initial: logs[0].valueBefore, max: Math.max(seen, DEFAULT_MAX[type] ?? 0), samples };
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

function buildCasts(player: UnitMetrics, castLogs: ReadonlyArray<CastLog>, presses: Set<string>, queuedStrikes: Set<number>): Array<ReplayCast> {
	interface Pending {
		readonly cast: ReplayCast;
		readonly logIndex: number;
		readonly doneAt: number;
		readonly targetsHit: Set<number>;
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
		const cast: ReplayCast = {
			actionId,
			lane: busy > 0 ? 'gcd' : isPress ? 'press' : 'auto',
			start: log.timestamp,
			busy,
			castTime: log.castBeganLog.castTime,
			completed: log.castCompletedLog != null,
			damage: 0,
			crit: false,
			avoided: '',
			landedAt: null,
			row: 0,
		};
		casts.push(cast);
		if (!cast.completed) continue;
		const pending = { cast, logIndex: log.logIndex, doneAt: log.castCompletedLog!.timestamp, targetsHit: new Set<number>() };
		if (!pendingByKey.has(key)) pendingByKey.set(key, []);
		pendingByKey.get(key)!.push(pending);
		if (cast.lane == 'gcd') gcdPending.push(pending);
	}

	const addHit = ({ cast, targetsHit }: Pending, log: DamageDealtLog) => {
		targetsHit.add(log.target?.index ?? 0);
		cast.damage += log.amount;
		cast.landedAt ??= log.timestamp;
		if (log.miss || log.dodge || log.parry) {
			if (cast.damage == 0) cast.avoided = log.miss ? 'Miss' : log.dodge ? 'Dodge' : 'Parry';
		} else {
			cast.avoided = '';
			cast.crit ||= log.crit;
		}
	};
	const canHaveHit = (pending: Pending, log: DamageDealtLog, window: number) =>
		pending.logIndex < log.logIndex && pending.doneAt <= log.timestamp + LOG_STEP && log.timestamp - pending.doneAt <= window;

	for (const log of player.damageDealtLogs) {
		if (log.tick || log.isHealing() || log.isShielding() || !log.actionId) continue;
		const own = pendingByKey.get(log.actionId.toString());
		// A hit belongs to the oldest cast that hasn't hit this target yet, as missiles land in the order they left.
		const candidates = own?.filter(pending => canHaveHit(pending, log, MAX_TRAVEL)) ?? [];
		const match = candidates.find(pending => !pending.targetsHit.has(log.target?.index ?? 0)) ?? candidates[candidates.length - 1];
		if (match) addHit(match, log);
		if (match?.cast.lane == 'gcd') continue;

		// The hit of a spell the cast triggered.
		for (let i = gcdPending.length - 1; i >= 0; i--) {
			const parent = gcdPending[i];
			if (parent.logIndex > log.logIndex) continue;
			if (log.timestamp - parent.doneAt > MAX_TRAVEL) break;
			if (isPartOf(log.actionId, parent.cast.actionId) && canHaveHit(parent, log, Math.max(0.5, parent.cast.busy))) {
				addHit(parent, log);
				if (match?.cast.lane == 'auto') parts.add(match.cast);
				break;
			}
		}
	}
	return casts.filter(cast => !parts.has(cast));
}

function buildDots(player: UnitMetrics): Array<ReplayDot> {
	const dots = new Map<string, { actionId: ActionId; ticks: Array<{ time: number; amount: number; crit: boolean }>; total: number }>();
	for (const log of player.damageDealtLogs) {
		if (!log.tick || !log.isDamage() || log.amount == 0 || !log.actionId?.iconUrl) continue;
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

// An aura keeps its place while it is up, the first one that is free when it is gained.
function buildAuraRow(auras: Array<ReplayAura>): ReplayAuraRow {
	const slots: Array<Array<ReplayAura>> = [];
	for (const aura of auras) {
		const free = slots.find(slot => slot[slot.length - 1].end <= aura.start);
		if (free) free.push(aura);
		else slots.push([aura]);
	}
	return { slots };
}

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
	const target = result.getTargets(filter)[0] || result.getTargets()[0];
	const end = result.firstIterationDuration;

	const start = result.logs.reduce((min, log) => Math.min(min, log.timestamp), 0);
	const firstPrepullLog = result.logs.find(log => log.timestamp < 0)?.logIndex ?? -1;

	const castLogs = [...player.castLogs].sort((a, b) => a.logIndex - b.logIndex);
	const { presses, queuedStrikes } = offGcdPresses(player, castLogs);
	const casts = buildCasts(player, castLogs, presses, queuedStrikes);
	const lanes: Record<ReplayLane, Array<ReplayCast>> = { gcd: [], press: [], auto: [] };
	casts.forEach(cast => lanes[cast.lane].push(cast));
	assignRows(lanes.press, rowSeconds, maxRows);
	assignRows(lanes.auto, rowSeconds, maxRows);

	// Buffs and raid debuffs that are up all fight long are scenery, not events.
	const isPermanent = (aura: ReplayAura) => aura.start <= 0 && aura.end >= end - 0.1;
	const buffs = buildAuras(player.auraUptimeLogs, start, firstPrepullLog).filter(
		aura => !isPermanent(aura) && !queuedStrikes.has(aura.actionId.spellId),
	);

	// The log doesn't say who applied a debuff: it is the player's when one of the player's spells has its id.
	const ownSpells = new Set<number>();
	player.castLogs.forEach(log => ownSpells.add(log.actionId!.spellId));
	player.damageDealtLogs.forEach(log => ownSpells.add(log.actionId!.spellId));
	const debuffs = target ? buildAuras(target.auraUptimeLogs, start, firstPrepullLog) : [];
	const isOwn = (aura: ReplayAura) => aura.actionId.spellId != 0 && ownSpells.has(aura.actionId.spellId);

	let total = 0;
	const damage: Array<Sample> = [];
	for (const log of result.logs) {
		if (!log.isDamageDealt() || !log.isDamage() || !log.source || log.source.isTarget || log.source.index != player.index) continue;
		total += log.amount;
		damage.push({ time: log.timestamp, value: total });
	}

	const targetHealth = buildTargetHealth(result, end);
	const executes = [35, 20].flatMap(percent => {
		const reached = targetHealth.find(sample => sample.value <= percent / 100 + 1e-9);
		return reached && reached.time < end ? [{ percent, time: reached.time }] : [];
	});

	return {
		start,
		end,
		targetName: result.request.encounter?.targets[target?.index ?? 0]?.name || target?.name || 'Target',
		lanes,
		health: buildResource(player, ResourceType.ResourceTypeHealth),
		resources: BAR_RESOURCES.map(type => buildResource(player, type)).filter((resource): resource is ReplayResource => resource != null),
		comboPoints: buildResource(player, ResourceType.ResourceTypeComboPoints),
		buffs: buildAuraRow(buffs),
		ownDebuffs: buildAuraRow(debuffs.filter(isOwn)),
		raidDebuffs: buildAuraRow(debuffs.filter(aura => !isOwn(aura) && !isPermanent(aura))),
		dots: buildDots(player),
		damage,
		targetHealth,
		cooldowns: player.majorCooldownLogs.filter(log => log.actionId!.iconUrl).map(log => ({ actionId: log.actionId!, time: log.timestamp })),
		executes,
	};
}

export function resourceAt(resource: ReplayResource, time: number): number {
	const count = countUntil(resource.samples, time, sampleTime);
	return count ? resource.samples[count - 1].value : resource.initial;
}

export function damageAt(run: ReplayRun, time: number): number {
	const count = countUntil(run.damage, time, sampleTime);
	return count ? run.damage[count - 1].value : 0;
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
	const count = countUntil(aura.stacks, time, sampleTime);
	return count ? aura.stacks[count - 1].value : 0;
}

// The seconds left on an aura as the game would show them at `time`, not knowing of later refreshes, and the part of
// its duration that is left. Null for an aura that never runs out by itself.
export function timerAt(aura: ReplayAura, time: number): { left: number; fraction: number } | null {
	const expiry = aura.expiries[countUntil(aura.expiries, time, change => change.time) - 1];
	if (!expiry) return null;
	const left = Math.max(0, expiry.expiresAt - time);
	return { left, fraction: Math.min(1, left / expiry.duration) };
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
