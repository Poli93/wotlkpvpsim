// The Movement tab's data, built from the first iteration's logs. Ported from wowsims/forever
// (ui/features/results/model/movement). A unit's position is one number, its distance from its target in yards,
// the same as in the sim (Unit.DistanceFromTarget).

import { OtherAction } from '../../proto/common.js';
import { ActionId } from '../../proto_utils/action_id.js';
import { CastLog, MovementLog, SimLog } from '../../proto_utils/logs_parser.js';

// Melee range in the sim (core MaxMeleeRange). WotLK has no hunter dead zone: Auto Shot fires from just past it.
export const MELEE_RANGE = 5;

const RAPTOR_STRIKE_ID = 48996;

// One stretch of a walk, in seconds from the pull and in yards from the unit's target.
export interface Leg {
	readonly start: number;
	readonly end: number;
	readonly from: number;
	readonly to: number;
}

export interface MovementTrack {
	readonly name: string;
	readonly isPet: boolean;
	// Where the unit stands before its first leg.
	readonly startYards: number;
	// In time order. Each ends at or before the next one starts.
	readonly legs: ReadonlyArray<Leg>;
}

export type CastKind = 'melee' | 'autoShot' | 'other';

export interface MovementCast {
	readonly actionId: ActionId;
	readonly kind: CastKind;
	readonly start: number;
	// When it went off, or when a cancelled cast stopped.
	readonly end: number;
	// Seconds the cast takes, 0 for an instant.
	readonly castTime: number;
	readonly completed: boolean;
}

export interface MovementRun {
	// The first event of the run in seconds from the pull: before 0 with a prepull.
	readonly start: number;
	// The end of the fight.
	readonly end: number;
	// The player's track first, then each pet that walked.
	readonly tracks: ReadonlyArray<MovementTrack>;
	// The distance a view has to fit: the farthest any unit stands, and at least melee range.
	readonly reach: number;
	// The player's casts and auto attacks but its walks, in the order they began.
	readonly casts: ReadonlyArray<MovementCast>;
}

export interface MovementUnit {
	readonly name: string;
	readonly logs: ReadonlyArray<SimLog>;
}

export interface MovementPlayer extends MovementUnit {
	readonly castLogs: ReadonlyArray<CastLog>;
	readonly pets: ReadonlyArray<MovementUnit>;
}

function legsOf(logs: ReadonlyArray<SimLog>): Array<Leg> {
	const legs: Array<Leg> = [];
	for (const log of logs) {
		if (!log.isMovement()) continue;
		const move = log as MovementLog;
		const previous = legs[legs.length - 1];
		// A line that comes while the walk before it is under way ends that walk where the line starts.
		if (previous && previous.end > move.timestamp) {
			legs[legs.length - 1] = { ...previous, end: move.timestamp, to: move.fromYards };
		}
		if (move.isStop) continue;
		legs.push({ start: move.timestamp, end: move.timestamp + move.duration, from: move.fromYards, to: move.toYards });
	}
	return legs;
}

export function castKind(actionId: ActionId): CastKind {
	if (actionId.otherId == OtherAction.OtherActionAttack || actionId.spellId == RAPTOR_STRIKE_ID) return 'melee';
	if (actionId.otherId == OtherAction.OtherActionShoot) return 'autoShot';
	return 'other';
}

// The run's movement, or null when no unit walked in it.
export function buildMovementRun(player: MovementPlayer, duration: number): MovementRun | null {
	const playerLegs = legsOf(player.logs);
	const pets = player.pets.map(pet => ({ name: pet.name, legs: legsOf(pet.logs) })).filter(pet => pet.legs.length > 0);
	if (playerLegs.length == 0 && pets.length == 0) return null;

	const tracks: Array<MovementTrack> = [
		{ name: player.name, isPet: false, startYards: playerLegs[0]?.from ?? 0, legs: playerLegs },
		...pets.map(pet => ({ name: pet.name, isPet: true, startYards: pet.legs[0].from, legs: pet.legs })),
	];

	const casts = player.castLogs.flatMap((log): Array<MovementCast> => {
		const actionId = log.actionId;
		if (!actionId || actionId.otherId == OtherAction.OtherActionMove) return [];
		const completed = log.castCompletedLog != null;
		const end = completed ? log.castCompletedLog!.timestamp : log.timestamp;
		return [{ actionId, kind: castKind(actionId), start: log.timestamp, end, castTime: completed ? log.castTime : 0, completed }];
	});

	let start = 0;
	for (const track of tracks) if (track.legs.length) start = Math.min(start, track.legs[0].start);
	for (const cast of casts) start = Math.min(start, cast.start);

	let reach = MELEE_RANGE;
	for (const track of tracks) {
		reach = Math.max(reach, track.startYards);
		for (const leg of track.legs) reach = Math.max(reach, leg.from, leg.to);
	}

	return { start, end: duration, tracks, reach, casts };
}

// Yards from the target at `time`: along a walk under way, else where the last walk ended.
export function positionAt(track: MovementTrack, time: number): number {
	const { legs } = track;
	// The number of legs that have started by `time`.
	let lo = 0;
	let hi = legs.length;
	while (lo < hi) {
		const mid = (lo + hi) >> 1;
		if (legs[mid].start <= time) lo = mid + 1;
		else hi = mid;
	}
	if (lo == 0) return track.startYards;
	const leg = legs[lo - 1];
	if (time >= leg.end || leg.end == leg.start) return leg.to;
	return leg.from + ((leg.to - leg.from) * (time - leg.start)) / (leg.end - leg.start);
}

// Whether a walk is under way at `time`. `strictly` leaves out a walk's first and last moment, so an event at the very
// moment a walk starts or ends (a melee swing the instant the unit arrives, or as it turns back) doesn't count as on the move.
export function isMovingAt(track: MovementTrack, time: number, strictly = false): boolean {
	const margin = strictly ? 0.0105 : 0; // log timestamps are rounded to 10 ms
	return track.legs.some(leg => leg.start + margin <= time && time < leg.end - margin);
}

export interface PathPoint {
	readonly time: number;
	readonly yards: number;
}

// The corners of a track's distance over `start` to `end`, for a line drawn through them in order.
export function pathOf(track: MovementTrack, start: number, end: number): Array<PathPoint> {
	const points: Array<PathPoint> = [{ time: start, yards: track.startYards }];
	const add = (time: number, yards: number) => {
		const last = points[points.length - 1];
		if (last.time != time || last.yards != yards) points.push({ time, yards });
	};
	for (const leg of track.legs) {
		add(leg.start, points[points.length - 1].yards);
		add(leg.start, leg.from);
		add(leg.end, leg.to);
	}
	add(end, points[points.length - 1].yards);
	return points;
}

export const inMeleeRange = (yards: number): boolean => yards <= MELEE_RANGE;

// Hardcasts under way at `time`, in the order they began.
export const castsUnderWay = (run: MovementRun, time: number): Array<MovementCast> =>
	run.casts.filter(cast => cast.castTime > 0 && cast.start <= time && time < cast.end);

// Casts that went off in the `span` seconds up to `time`, the latest first.
export const castsGoneOff = (run: MovementRun, time: number, span: number): Array<MovementCast> =>
	run.casts.filter(cast => cast.completed && cast.end <= time && time - cast.end < span).sort((a, b) => b.end - a.end);

// Seconds the track spends walking, and how many walks it starts.
export function walkSummary(track: MovementTrack): { walks: number; seconds: number } {
	return { walks: track.legs.length, seconds: track.legs.reduce((sum, leg) => sum + (leg.end - leg.start), 0) };
}

// The nearest and farthest any unit stands over `from` to `to`.
export function yardsRange(run: MovementRun, from: number, to: number): [number, number] {
	let lo = Infinity;
	let hi = -Infinity;
	const take = (yards: number) => {
		lo = Math.min(lo, yards);
		hi = Math.max(hi, yards);
	};
	for (const track of run.tracks) {
		take(positionAt(track, from));
		take(positionAt(track, to));
		for (const leg of track.legs) {
			if (leg.end < from || leg.start > to) continue;
			take(positionAt(track, Math.max(from, leg.start)));
			take(positionAt(track, Math.min(to, leg.end)));
		}
	}
	return [lo, hi];
}
