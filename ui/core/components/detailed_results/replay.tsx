// eslint-disable-next-line @typescript-eslint/no-unused-vars
import { element, fragment } from 'tsx-vanilla';

import { ResourceType } from '../../proto/api.js';
import { resourceColors, resourceNames } from '../../proto_utils/names.js';
import { PlaybackControls } from './playback_controls.js';
import {
	auraAt,
	buildReplayRun,
	busyCastAt,
	castRange,
	healthAt,
	latestHits,
	petAt,
	ReplayAura,
	ReplayAuraBar,
	ReplayAuraRow,
	ReplayCast,
	ReplayDot,
	ReplayHit,
	ReplayLane,
	ReplayPet,
	ReplayResource,
	ReplayRun,
	ReplaySwingTimer,
	ReplayTarget,
	resourceAt,
	stacksAt,
	stepCast,
	swingAt,
	targetAt,
	targetHealthAt,
	tickAt,
	timerAt,
	totalAt,
} from './replay_model.js';
import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';

const SPEEDS = [0.25, 0.5, 1, 2, 4];

// The strip: pixels a second takes up, and the room right of the "now" line, where the next casts show.
const PX_PER_SECOND = 70;
const aheadWidth = (width: number) => Math.min(300, width * 0.3);
// Icons off the GCD, in pixels with their gap, the height of a line of them with their numbers, and the most lines in a lane.
const SMALL_ICON = 30;
const SMALL_ROW = 38;
const MAX_ROWS = 4;
// The longest cast that can still show with its icon already out of the strip.
const MAX_BUSY = 4;

// Seconds before an aura runs out in which its icon blinks and its timer shows tenths.
const AURA_ENDING = 3;

// Damage over time effects beside the target, and the seconds a tick takes to fade.
const MAX_DOTS = 4;
const TICK_FADE = 2;
// Hits taken beside the player, and the seconds one takes to fade.
const MAX_HITS_TAKEN = 4;
const HIT_TAKEN_FADE = 4;

// Small frames under the player's and the target's.
const MAX_PETS = 4;
const MAX_OTHER_TARGETS = 4;

const MAX_RUNES = 6;
const RUNE_CLASSES: Partial<Record<ResourceType, string>> = {
	[ResourceType.ResourceTypeBloodRune]: 'replay-rune-blood',
	[ResourceType.ResourceTypeFrostRune]: 'replay-rune-frost',
	[ResourceType.ResourceTypeUnholyRune]: 'replay-rune-unholy',
	[ResourceType.ResourceTypeDeathRune]: 'replay-rune-death',
};

// Cooldown marks over the time slider: the most rows of them, and their size with the gap.
const MAX_MARK_ROWS = 4;
const MARK_ICON = 20;

// The height of a line of aura bars, with the gap.
const AURA_BAR_ROW = 20;

const LANES: Array<ReplayLane> = ['gcd', 'press', 'auto'];

export const fmtTime = (time: number) => {
	const abs = Math.abs(time);
	const minutes = Math.floor(abs / 60);
	return `${time < 0 ? '-' : ''}${minutes}:${(Math.floor((abs - minutes * 60) * 10) / 10).toFixed(1).padStart(4, '0')}`;
};
const fmtTimer = (left: number) => {
	if (left < AURA_ENDING) return left.toFixed(1);
	const seconds = Math.ceil(left);
	return seconds < 60 ? String(seconds) : `${Math.floor(seconds / 60)}m`;
};
const fmtDamage = (damage: number) => (damage >= 10000 ? `${(damage / 1000).toFixed(1)}k` : String(Math.round(damage)));

// Writes only what changed, as every frame goes through here.
const setText = (elem: HTMLElement, text: string) => {
	if (elem.textContent != text) elem.textContent = text;
};

interface AuraPlace {
	readonly icon: HTMLAnchorElement;
	readonly swipe: HTMLElement;
	readonly timer: HTMLElement;
	readonly stacks: HTMLElement;
	shown: ReplayAura | null;
	// How far around the swipe is, in whole degrees.
	degrees: number;
}

interface Bar {
	readonly root: HTMLElement;
	readonly fill: HTMLElement;
	readonly text: HTMLElement;
}

function makeBar(color: string): Bar {
	const fill = (<div className="replay-bar-fill" style={{ background: color }}></div>) as HTMLElement;
	const text = (<span className="replay-bar-text"></span>) as HTMLElement;
	const root = (
		<div className="replay-bar">
			{fill}
			{text}
		</div>
	) as HTMLElement;
	return { root, fill, text };
}

function setBar(bar: Bar, fraction: number, text: string) {
	bar.fill.style.transform = `scaleX(${Math.max(0, Math.min(1, fraction))})`;
	setText(bar.text, text);
}

// How visible something that happened at `then` still is, from 1 to 0.
const fade = (now: number, then: number, seconds: number) => Math.max(0, Math.min(1, 1 - (now - then) / seconds));

// Aura icons in the order they went up, closing the gap when one drops off. Empty places stay at the
// end, so the row keeps its height.
class AuraRow {
	readonly root = (<div className="replay-auras"></div>) as HTMLElement;
	private readonly places: Array<AuraPlace> = [];
	private row: ReplayAuraRow = { slots: [] };

	// With room for at least `minPlaces`, so rows that take turns here have the same height.
	setRow(row: ReplayAuraRow, minPlaces = 0) {
		this.row = row;
		this.places.length = 0;
		for (let i = 0; i < Math.max(row.slots.length, minPlaces); i++) {
			const swipe = (<span className="replay-aura-swipe"></span>) as HTMLElement;
			const timer = (<span className="replay-aura-timer"></span>) as HTMLElement;
			const stacks = (<span className="replay-aura-stacks"></span>) as HTMLElement;
			const icon = (
				<a className="replay-icon replay-aura" target="_blank">
					{swipe}
					{timer}
					{stacks}
				</a>
			) as HTMLAnchorElement;
			this.places.push({ icon, swipe, timer, stacks, shown: null, degrees: 0 });
		}
		this.root.replaceChildren(...this.places.map(place => place.icon));
	}

	paint(time: number) {
		let changed = false;
		this.places.forEach((place, i) => {
			const aura = auraAt(this.row.slots[i] ?? [], time);
			if (aura != place.shown) {
				place.shown = aura;
				changed = true;
				place.icon.classList.toggle('replay-aura-empty', aura == null);
				if (aura) {
					aura.actionId.setBackgroundAndHref(place.icon);
					place.icon.title = aura.actionId.name;
				}
			}
			if (!aura) {
				place.icon.classList.toggle('replay-aura-empty', true);
				return;
			}
			const stacks = stacksAt(aura, time);
			setText(place.stacks, stacks > 1 ? String(stacks) : '');

			const timer = timerAt(aura, time);
			setText(place.timer, timer ? fmtTimer(timer.left) : '');
			place.icon.classList.toggle('replay-aura-ending', timer != null && timer.left < AURA_ENDING);
			const degrees = timer ? Math.round((1 - timer.fraction) * 360) : 0;
			if (degrees != place.degrees) {
				place.degrees = degrees;
				place.swipe.style.setProperty('--elapsed', `${degrees}deg`);
			}
		});
		if (changed) this.sortPlaces();
	}

	private sortPlaces() {
		const startOf = (place: AuraPlace) => place.shown?.start ?? Number.MAX_VALUE;
		[...this.places].sort((a, b) => startOf(a) - startOf(b)).forEach((place, i) => (place.icon.style.order = String(i)));
	}
}

// The latest hits, newest first, each fading out.
class HitList {
	readonly root = (<div className="replay-hits"></div>) as HTMLElement;
	private readonly lines: Array<{ root: HTMLElement; icon: HTMLElement; text: HTMLElement; shown: ReplayHit | null }> = [];

	constructor(count: number, private readonly fadeSeconds: number) {
		for (let i = 0; i < count; i++) {
			const icon = (<div className="replay-icon"></div>) as HTMLElement;
			const text = (<span></span>) as HTMLElement;
			const root = (
				<div className="replay-dot">
					{icon}
					{text}
				</div>
			) as HTMLElement;
			this.lines.push({ root, icon, text, shown: null });
		}
		this.root.append(...this.lines.map(line => line.root));
	}

	paint(hits: ReadonlyArray<ReplayHit>, time: number) {
		const latest = latestHits(hits, time, this.lines.length);
		this.lines.forEach((line, i) => {
			const hit = latest[i] ?? null;
			line.root.style.opacity = String(hit ? fade(time, hit.time, this.fadeSeconds) : 0);
			if (hit == line.shown) return;
			line.shown = hit;
			if (!hit) return;
			hit.actionId.setBackground(line.icon);
			line.root.title = hit.actionId.name;
			setText(line.text, hit.avoided || fmtDamage(hit.amount));
			line.root.classList.toggle('replay-crit', hit.crit);
		});
	}
}

// A small frame with the pet that is in its place at the time.
class PetFrame {
	readonly root: HTMLElement;
	private readonly icon = (<div className="replay-icon"></div>) as HTMLElement;
	private readonly name = (<div className="replay-frame-name"></div>) as HTMLElement;
	private readonly bar = makeBar('');
	private readonly hits = new HitList(1, TICK_FADE);
	private shown: ReplayPet | null = null;

	constructor(private readonly place: ReadonlyArray<ReplayPet>) {
		this.root = (
			<div className="replay-pet replay-pet-empty">
				{this.icon}
				<div className="replay-pet-bars">
					{this.name}
					{this.bar.root}
				</div>
				{this.hits.root}
			</div>
		) as HTMLElement;
	}

	paint(time: number) {
		const pet = petAt(this.place, time);
		if (pet != this.shown) {
			this.shown = pet;
			this.root.classList.toggle('replay-pet-empty', pet == null);
			if (pet) {
				this.icon.style.backgroundImage = pet.iconUrl ? `url('${pet.iconUrl}')` : '';
				this.bar.root.classList.toggle('hide', pet.resource == null);
				if (pet.resource) {
					this.bar.fill.style.background = resourceColors.get(pet.resource.type)!;
					this.bar.root.title = resourceNames.get(pet.resource.type)!;
				}
			}
		}
		if (!pet) return;
		const count = totalAt(pet.count, time);
		setText(this.name, count > 1 ? `${pet.name} ×${count}` : pet.name);
		if (pet.resource) {
			const value = resourceAt(pet.resource, time);
			setBar(this.bar, value / pet.resource.max, `${Math.round(value)} / ${Math.round(pet.resource.max)}`);
		}
		this.hits.paint(pet.hits, time);
	}
}

// A small frame of an enemy that isn't the current target, with the player's debuffs on it.
class OtherTargetFrame {
	readonly root: HTMLElement;
	private readonly name = (<div className="replay-frame-name"></div>) as HTMLElement;
	private readonly auras = new AuraRow();
	private shown: ReplayTarget | null = null;

	constructor(private readonly minPlaces: number) {
		this.root = (
			<div className="replay-other-target">
				{this.name}
				{this.auras.root}
			</div>
		) as HTMLElement;
	}

	paint(target: ReplayTarget, time: number) {
		if (target != this.shown) {
			this.shown = target;
			setText(this.name, target.name);
			this.auras.setRow(target.ownAuras, this.minPlaces);
		}
		this.auras.paint(time);
	}
}

interface CastItem {
	readonly cast: ReplayCast;
	readonly root: HTMLElement;
	landed: boolean;
	upcoming: boolean;
}

// One line of the strip. Its icons stand still on a track that slides left, and only those in view exist.
class CastLane {
	readonly root: HTMLElement;
	private readonly track = (<div className="replay-track"></div>) as HTMLElement;
	private readonly items = new Map<number, CastItem>();
	private casts: ReadonlyArray<ReplayCast> = [];
	// Procs aren't planned, so autos and procs only show once they happen.
	private readonly showsUpcoming: boolean;

	constructor(lane: ReplayLane) {
		this.showsUpcoming = lane != 'auto';
		this.root = (<div className={`replay-lane replay-lane-${lane}`}>{this.track}</div>) as HTMLElement;
	}

	setCasts(casts: ReadonlyArray<ReplayCast>, isGcd: boolean) {
		this.casts = casts;
		this.items.clear();
		this.track.replaceChildren();
		if (!isGcd) {
			const rows = casts.reduce((max, cast) => Math.max(max, cast.row + 1), 1);
			this.root.style.height = `${rows * SMALL_ROW}px`;
		}
	}

	paint(time: number, width: number) {
		const ahead = aheadWidth(width);
		const nowX = width - ahead;
		const until = this.showsUpcoming ? time + ahead / PX_PER_SECOND : time;
		const [first, last] = castRange(this.casts, time - nowX / PX_PER_SECOND - MAX_BUSY, until);
		this.items.forEach((item, index) => {
			if (index < first || index >= last) {
				item.root.remove();
				this.items.delete(index);
			}
		});
		for (let i = first; i < last; i++) {
			let item = this.items.get(i);
			if (!item) {
				item = this.makeItem(this.casts[i]);
				this.items.set(i, item);
				this.track.appendChild(item.root);
			}
			const landed = item.cast.landedAt != null && time >= item.cast.landedAt;
			if (landed != item.landed) {
				item.landed = landed;
				item.root.classList.toggle('replay-landed', landed);
			}
			const upcoming = item.cast.start > time;
			if (upcoming != item.upcoming) {
				item.upcoming = upcoming;
				item.root.classList.toggle('replay-upcoming', upcoming);
			}
		}
		this.track.style.transform = `translateX(${nowX - time * PX_PER_SECOND}px)`;
	}

	private makeItem(cast: ReplayCast): CastItem {
		const icon = (<a className="replay-icon" target="_blank"></a>) as HTMLAnchorElement;
		cast.actionId.setBackgroundAndHref(icon);
		const resultText = cast.avoided || (cast.amount > 0 ? fmtDamage(cast.amount) : '');
		const result = (<span className="replay-cast-result">{resultText}</span>) as HTMLElement;
		icon.title = [
			fmtTime(cast.start),
			cast.actionId.name,
			cast.completed ? '' : 'cancelled',
			resultText,
			cast.crit ? 'crit' : '',
			cast.overheal >= 1 ? `${fmtDamage(cast.overheal)} overheal` : '',
		]
			.filter(Boolean)
			.join(' · ');
		const root = (
			<div className="replay-cast" style={{ left: `${cast.start * PX_PER_SECOND}px`, top: cast.lane == 'gcd' ? '' : `${cast.row * SMALL_ROW}px` }}>
				{icon}
				{cast.busy > 0 ? (
					<div className="replay-cast-busy" style={{ width: `${Math.max(2, cast.busy * PX_PER_SECOND - 3)}px` }}>
						<div className="replay-cast-casting" style={{ width: `${Math.min(1, cast.castTime / cast.busy) * 100}%` }}></div>
					</div>
				) : null}
				{result}
			</div>
		) as HTMLElement;
		root.classList.toggle('replay-crit', cast.crit);
		root.classList.toggle('replay-heal', cast.isHeal);
		root.classList.toggle('replay-avoided', cast.avoided != '');
		root.classList.toggle('replay-cancelled', !cast.completed);
		return { cast, root, landed: false, upcoming: false };
	}
}

interface AuraBarItem {
	readonly bar: ReplayAuraBar;
	readonly root: HTMLElement;
	readonly label: HTMLElement;
	readonly time: HTMLElement;
}

// Bars that grow while an aura is up, on the same track as the casts. The name stays in view.
class AuraBarLane {
	readonly root: HTMLElement;
	private readonly track = (<div className="replay-track"></div>) as HTMLElement;
	private readonly items = new Map<number, AuraBarItem>();
	private bars: ReadonlyArray<ReplayAuraBar> = [];

	constructor() {
		this.root = (<div className="replay-lane replay-lane-auras">{this.track}</div>) as HTMLElement;
	}

	setBars(bars: ReadonlyArray<ReplayAuraBar>) {
		this.bars = bars;
		this.items.clear();
		this.track.replaceChildren();
		this.root.style.height = `${bars.reduce((max, bar) => Math.max(max, bar.row + 1), 0) * AURA_BAR_ROW}px`;
	}

	paint(time: number, width: number) {
		const nowX = width - aheadWidth(width);
		const from = time - nowX / PX_PER_SECOND;
		this.bars.forEach((bar, i) => {
			let item = this.items.get(i);
			if (bar.start > time || bar.end < from) {
				if (item) {
					item.root.remove();
					this.items.delete(i);
				}
				return;
			}
			if (!item) {
				item = this.makeItem(bar);
				this.items.set(i, item);
				this.track.appendChild(item.root);
			}
			const until = Math.min(bar.end, time);
			item.root.style.width = `${(until - bar.start) * PX_PER_SECOND}px`;
			item.label.style.transform = `translateX(${Math.max(0, from - bar.start) * PX_PER_SECOND}px)`;
			setText(item.time, `${(until - bar.start).toFixed(1)}s`);
		});
		this.track.style.transform = `translateX(${nowX - time * PX_PER_SECOND}px)`;
	}

	private makeItem(bar: ReplayAuraBar): AuraBarItem {
		const icon = (<span className="replay-icon"></span>) as HTMLElement;
		bar.actionId.setBackground(icon);
		const time = (<span></span>) as HTMLElement;
		const label = (
			<div className="replay-aura-bar-label">
				{icon}
				<span>{bar.name}</span>
				{time}
			</div>
		) as HTMLElement;
		const root = (
			<div
				className={`replay-aura-bar ${bar.isDebuff ? 'replay-aura-bar-debuff' : ''}`}
				title={`${bar.name} · ${(bar.end - bar.start).toFixed(1)}s from ${fmtTime(bar.start)}`}
				style={{ left: `${bar.start * PX_PER_SECOND}px`, top: `${bar.row * AURA_BAR_ROW}px` }}>
				{bar.refreshes.map(refresh => (
					<div className="replay-aura-refresh" style={{ left: `${(refresh - bar.start) * PX_PER_SECOND}px` }}></div>
				))}
				{label}
			</div>
		) as HTMLElement;
		return { bar, root, label, time };
	}
}

export class ReplayTab extends ResultComponent {
	private readonly emptyElem: HTMLElement;
	private readonly bodyElem: HTMLElement;

	private readonly playerName = (<div className="replay-frame-name"></div>) as HTMLElement;
	private readonly playerPortrait = (<div className="replay-portrait"></div>) as HTMLElement;
	private readonly playerHealth = makeBar(resourceColors.get(ResourceType.ResourceTypeHealth)!);
	private readonly resourceElem = (<div></div>) as HTMLElement;
	private resourceBars: Array<{ resource: ReplayResource; bar: Bar }> = [];
	private readonly runesElem = (<div className="replay-runes"></div>) as HTMLElement;
	private runes: Array<{ resource: ReplayResource; pips: Array<HTMLElement> }> = [];
	private readonly buffs = new AuraRow();
	private readonly petsElem = (<div className="replay-pets"></div>) as HTMLElement;
	private pets: Array<PetFrame> = [];
	private readonly hitsTaken = new HitList(MAX_HITS_TAKEN, HIT_TAKEN_FADE);

	private readonly targetPortrait = (<div className="replay-portrait"></div>) as HTMLElement;
	private readonly targetName = (<div className="replay-frame-name"></div>) as HTMLElement;
	private readonly targetHealth = makeBar(resourceColors.get(ResourceType.ResourceTypeHealth)!);
	private readonly comboElem = (<div className="replay-combo"></div>) as HTMLElement;
	private readonly comboPoints: Array<HTMLElement>;
	private readonly ownAuras = new AuraRow();
	private readonly otherAuras = new AuraRow();
	private readonly otherTargetsElem = (<div className="replay-other-targets"></div>) as HTMLElement;
	private readonly moreTargets = (<div className="replay-more-targets"></div>) as HTMLElement;
	private otherTargets: Array<OtherTargetFrame> = [];
	private shownTarget: ReplayTarget | null = null;

	private readonly dotsElem = (<div className="replay-dots"></div>) as HTMLElement;
	private dots: Array<{ dot: ReplayDot; root: HTMLElement; amount: HTMLElement }> = [];

	private readonly timeElem = (<div className="replay-time"></div>) as HTMLElement;
	private readonly dpsElem = (<div className="replay-dps"></div>) as HTMLElement;
	private readonly dtpsElem = (<div className="replay-dps"></div>) as HTMLElement;
	private readonly stripElem: HTMLElement;
	private readonly lanes: Record<ReplayLane, CastLane> = { gcd: new CastLane('gcd'), press: new CastLane('press'), auto: new CastLane('auto') };
	private readonly auraBars = new AuraBarLane();
	private readonly nowElem = (<div className="replay-now"></div>) as HTMLElement;
	private readonly castBar = makeBar('');
	private readonly swingsElem = (<div className="replay-swings"></div>) as HTMLElement;
	private swings: Array<{ timer: ReplaySwingTimer; bar: Bar }> = [];
	private readonly marksElem = (<div className="replay-marks"></div>) as HTMLElement;
	private readonly playback: PlaybackControls;

	private run: ReplayRun | null = null;

	constructor(config: ResultComponentConfig) {
		config.rootCssClass = 'replay-root';
		super(config);

		this.playback = new PlaybackControls({ host: this.rootElem, speeds: SPEEDS, paint: () => this.paint() });
		this.comboPoints = [1, 2, 3, 4, 5].map(() => (<span className="replay-combo-point"></span>) as HTMLElement);
		this.comboElem.append(...this.comboPoints);
		this.castBar.root.classList.add('replay-cast-bar');

		const previousButton = this.makeStepButton('fa-step-backward', 'Previous cast', -1);
		const nextButton = this.makeStepButton('fa-step-forward', 'Next cast', 1);
		const autosButton = this.makeToggle('Autos and Auras', 'Show auto attacks, procs and how long your buffs and debuffs last on the strip', 'show-autos');

		this.stripElem = (
			<div className="replay-strip">
				{LANES.map(lane => this.lanes[lane].root)}
				{this.auraBars.root}
				{this.nowElem}
			</div>
		) as HTMLElement;

		this.emptyElem = (<div className="replay-empty">Pick one player in the filter above to watch its fight.</div>) as HTMLElement;
		this.bodyElem = (
			<div className="replay-body">
				<div className="replay-frames">
					<div className="replay-side replay-player">
						{this.buffs.root}
						<div className="replay-frame">
							{this.playerPortrait}
							<div className="replay-frame-bars">
								{this.playerName}
								{this.playerHealth.root}
								{this.resourceElem}
								{this.runesElem}
							</div>
						</div>
						{this.petsElem}
					</div>
					<div className="replay-middle">
						<div className="replay-clock">
							{this.timeElem}
							{this.dpsElem}
							{this.dtpsElem}
						</div>
						{this.hitsTaken.root}
						{this.dotsElem}
					</div>
					<div className="replay-side replay-target">
						{this.ownAuras.root}
						<div className="replay-frame">
							{this.targetPortrait}
							<div className="replay-frame-bars">
								{this.targetName}
								{this.targetHealth.root}
								{this.comboElem}
							</div>
						</div>
						<div className="replay-under-target">
							<div className="replay-other-auras">{this.otherAuras.root}</div>
							{this.otherTargetsElem}
						</div>
					</div>
				</div>
				{this.stripElem}
				{this.castBar.root}
				{this.swingsElem}
				<div className="replay-slider">
					{this.marksElem}
					{this.playback.slider}
				</div>
				<div className="replay-controls">
					{previousButton}
					{this.playback.playButton}
					{nextButton}
					<div className="btn-group">{this.playback.speedButtons}</div>
					{autosButton}
				</div>
				<p className="replay-hint">
					Shows the same single iteration as the timeline. Casts slide left at a steady pace: the bar under an icon is its cast and GCD. The
					dimmed ones right of the line come next. Smaller icons are off the GCD. The bars below the strip are the GCD and the swing timers. The
					bars under Autos and Auras are your buffs, and in red your debuffs on enemies: a white line is a refresh. Ticks of damage and healing
					over time effects show beside the target, and hits you take beside the player.
				</p>
			</div>
		) as HTMLElement;

		this.rootElem.appendChild(this.emptyElem);
		this.rootElem.appendChild(this.bodyElem);

		// Also repaints when the tab is shown, as its size goes from 0 to the real one.
		new ResizeObserver(() => this.paint()).observe(this.rootElem);
		this.showRun();
	}

	// Plays the fight on from `time`. The tab has to be on screen.
	playFrom(time: number) {
		// The page can be scrolled far down from the tab it was on. The row of tabs stays on top of it.
		const tabs = this.rootElem.closest('.dr-root')?.querySelector('.dr-toolbar');
		this.rootElem.style.scrollMarginTop = `${tabs?.getBoundingClientRect().bottom ?? 0}px`;
		this.rootElem.scrollIntoView();
		this.playback.playFrom(time);
	}

	private makeStepButton(icon: string, title: string, direction: 1 | -1): HTMLElement {
		const button = (
			<button className="btn btn-sm btn-outline-primary" title={title}>
				<i className={`fas ${icon}`}></i>
			</button>
		) as HTMLElement;
		button.addEventListener('click', () => {
			const time = this.run && stepCast(this.run, this.playback.time, direction);
			if (time == null) return;
			this.playback.stop();
			this.playback.setTime(time);
		});
		return button;
	}

	private makeToggle(label: string, title: string, rootClass: string): HTMLElement {
		const button = (
			<button className="btn btn-sm btn-outline-primary replay-toggle" title={title}>
				{label}
			</button>
		) as HTMLElement;
		button.addEventListener('click', () => {
			button.classList.toggle('active', this.rootElem.classList.toggle(rootClass));
			this.paint();
		});
		return button;
	}

	onSimResult(resultData: SimResultData) {
		this.playback.stop();
		const { result, filter } = resultData;
		const run = buildReplayRun(result, filter, SMALL_ICON / PX_PER_SECOND, MAX_ROWS);
		this.run = run;
		if (run) {
			const player = result.getPlayers(filter)[0];
			this.playerName.className = `replay-frame-name text-${player.classColor}`;
			this.playerName.textContent = player.name;
			this.playerPortrait.style.backgroundImage = `url('${player.iconUrl}')`;

			this.resourceBars = run.resources.map(resource => ({ resource, bar: makeBar(resourceColors.get(resource.type)!) }));
			this.resourceBars.forEach(({ resource, bar }) => (bar.root.title = resourceNames.get(resource.type)!));
			this.resourceElem.replaceChildren(...this.resourceBars.map(({ bar }) => bar.root));
			this.comboElem.classList.toggle('hide', run.comboPoints == null);

			this.runes = run.runes.map(resource => {
				// Two places for each type, and death runes only as they are ready.
				const isDeath = resource.type == ResourceType.ResourceTypeDeathRune;
				const pips = [...new Array(isDeath ? MAX_RUNES : 2)].map(() => (<span className={`replay-rune ${RUNE_CLASSES[resource.type]}`}></span>) as HTMLElement);
				return { resource, pips };
			});
			this.runesElem.replaceChildren(
				...this.runes.map(({ resource, pips }) => (<div title={`${resourceNames.get(resource.type)}s ready`}>{pips}</div>) as HTMLElement),
			);
			this.runesElem.classList.toggle('hide', this.runes.length == 0);

			this.buffs.setRow(run.buffs);
			this.pets = run.pets.slice(0, MAX_PETS).map(place => new PetFrame(place));
			this.petsElem.replaceChildren(...this.pets.map(pet => pet.root));

			this.shownTarget = null;
			const otherCount = run.isHealer ? 0 : run.targets.length - 1;
			const minPlaces = Math.max(...run.targets.map(target => target.ownAuras.slots.length));
			this.otherTargets = [...new Array(Math.min(otherCount, MAX_OTHER_TARGETS))].map(() => new OtherTargetFrame(minPlaces));
			const hiddenCount = otherCount - this.otherTargets.length;
			setText(this.moreTargets, hiddenCount ? `${hiddenCount} more target${hiddenCount > 1 ? 's' : ''}` : '');
			this.otherTargetsElem.replaceChildren(...this.otherTargets.map(target => target.root), this.moreTargets);

			this.dots = run.dots.slice(0, MAX_DOTS).map(dot => {
				const icon = (<div className="replay-icon"></div>) as HTMLElement;
				dot.actionId.setBackground(icon);
				const amount = (<span></span>) as HTMLElement;
				const root = (
					<div className="replay-dot" title={dot.actionId.baseName}>
						{amount}
						{icon}
					</div>
				) as HTMLElement;
				return { dot, root, amount };
			});
			this.dotsElem.replaceChildren(...this.dots.map(({ root }) => root));
			LANES.forEach(lane => this.lanes[lane].setCasts(run.lanes[lane], lane == 'gcd'));
			this.auraBars.setBars(run.auraBars);
			this.swings = run.swingTimers.map(timer => ({ timer, bar: makeBar('#8a9bb0') }));
			this.swingsElem.replaceChildren(...this.swings.map(({ bar }) => bar.root));
			this.buildMarks(run);
			this.playback.setRun(run.start, run.end);
		}
		this.showRun();
	}

	// The major cooldowns and the execute phases, over the time slider.
	private buildMarks(run: ReplayRun) {
		const leftOf = (time: number) => {
			const fraction = (time - run.start) / (run.end - run.start);
			// The slider's knob is 1rem wide and stays inside the track.
			return `calc(0.5rem + (100% - 1rem) * ${fraction})`;
		};
		// Marks closer than an icon's width go on the next row up, and to the right once the rows are full.
		const closest = (run.end - run.start) / 45;
		const lastInRow: Array<number> = [];
		const cooldowns = [...run.cooldowns]
			.sort((a, b) => a.time - b.time)
			.map(mark => {
				let row = lastInRow.findIndex(time => mark.time - time >= closest);
				if (row == -1) row = lastInRow.length < MAX_MARK_ROWS ? lastInRow.length : lastInRow.indexOf(Math.min(...lastInRow));
				const shownAt = Math.max(mark.time, (lastInRow[row] ?? -Infinity) + closest);
				lastInRow[row] = shownAt;
				const icon = (
					<button
						className="replay-icon replay-mark"
						title={`${fmtTime(mark.time)} · ${mark.actionId.name}`}
						style={{ left: leftOf(shownAt), bottom: `${row * MARK_ICON}px` }}></button>
				) as HTMLElement;
				mark.actionId.setBackground(icon);
				// A little early, so the press is seen.
				icon.addEventListener('click', () => this.playback.setTime(mark.time - 1));
				return icon;
			});
		const executes = run.executes.map(
			({ percent, time }) =>
				(
					<div className="replay-execute" style={{ left: leftOf(time) }}>
						<span>{`${percent}%`}</span>
					</div>
				) as HTMLElement,
		);
		const died =
			run.diedAt == null
				? []
				: [
						(
							<div className="replay-execute replay-died" style={{ left: leftOf(run.diedAt) }}>
								<span>Died</span>
							</div>
						) as HTMLElement,
				  ];
		this.marksElem.style.height = `${Math.max(1, lastInRow.length) * MARK_ICON}px`;
		this.marksElem.replaceChildren(...executes, ...died, ...cooldowns);
	}

	private showRun() {
		this.emptyElem.classList.toggle('hide', this.run != null);
		this.bodyElem.classList.toggle('hide', this.run == null);
		this.paint();
	}

	private paint() {
		const run = this.run;
		if (!run || this.rootElem.offsetParent == null) return;
		const time = this.playback.time;

		setText(this.timeElem, fmtTime(time));
		const perSecond = (total: number, unit: string) => `${Math.round(total / time).toLocaleString()} ${unit}`;
		setText(this.dpsElem, time >= 1 ? perSecond(totalAt(run.done, time), run.isHealer ? 'HPS' : 'DPS') : '');
		setText(this.dtpsElem, time >= 1 && run.hitsTaken.length ? perSecond(totalAt(run.damageTaken, time), 'DTPS') : '');

		if (run.health) {
			const { value, max } = healthAt(run.health, time);
			setBar(this.playerHealth, value / max, `${Math.round(value)} / ${Math.round(max)}`);
		} else {
			setBar(this.playerHealth, 1, '');
		}
		this.resourceBars.forEach(({ resource, bar }) => {
			const value = resourceAt(resource, time);
			setBar(bar, value / resource.max, `${Math.round(value)} / ${Math.round(resource.max)}`);
		});
		this.runes.forEach(({ resource, pips }) => {
			const ready = resourceAt(resource, time);
			pips.forEach((pip, i) => pip.classList.toggle('active', i < ready));
		});
		if (run.comboPoints) {
			const points = totalAt(run.comboPoints, time);
			this.comboPoints.forEach((elem, i) => elem.classList.toggle('active', i < points));
		}
		this.pets.forEach(pet => pet.paint(time));
		this.hitsTaken.paint(run.hitsTaken, time);
		this.paintTarget(run, time);

		this.dots.forEach(({ dot, root, amount }) => {
			const tick = tickAt(dot, time);
			const left = tick ? fade(time, tick.time, TICK_FADE) : 0;
			root.style.opacity = String(left);
			if (!tick || left == 0) return;
			setText(amount, fmtDamage(tick.amount));
			root.classList.toggle('replay-crit', tick.crit);
		});

		this.buffs.paint(time);

		const width = this.stripElem.clientWidth;
		this.nowElem.style.right = `${aheadWidth(width)}px`;
		this.lanes.gcd.paint(time, width);
		this.lanes.press.paint(time, width);
		if (this.rootElem.classList.contains('show-autos')) {
			this.lanes.auto.paint(time, width);
			this.auraBars.paint(time, width);
		}

		this.paintCastBar(run, time);
		this.swings.forEach(({ timer, bar }) => {
			const swing = swingAt(timer, time);
			setBar(bar, swing?.fraction ?? 0, swing ? `${timer.name} ${swing.left.toFixed(1)}s` : timer.name);
		});
	}

	private paintTarget(run: ReplayRun, time: number) {
		const current = targetAt(run, time);
		const target = run.targets[current];
		if (!target) return;
		if (target != this.shownTarget) {
			this.shownTarget = target;
			setText(this.targetName, target.name);
			this.targetName.classList.toggle('replay-friend', !target.isEnemy);
			this.targetPortrait.style.backgroundImage = `url('${target.iconUrl}')`;
			const mostPlaces = (rowOf: (target: ReplayTarget) => ReplayAuraRow) => Math.max(...run.targets.map(target => rowOf(target).slots.length));
			this.ownAuras.setRow(target.ownAuras, mostPlaces(target => target.ownAuras));
			this.otherAuras.setRow(target.otherAuras, mostPlaces(target => target.otherAuras));
		}
		if (target.health) {
			const { value, max } = healthAt(target.health, time);
			setBar(this.targetHealth, value / max, `${Math.round(value)} / ${Math.round(max)}`);
		} else if (target.isEnemy) {
			const health = targetHealthAt(run, time);
			setBar(this.targetHealth, health, `${(health * 100).toFixed(1)}%`);
		} else {
			setBar(this.targetHealth, 1, '');
		}
		this.ownAuras.paint(time);
		this.otherAuras.paint(time);

		const others = run.targets.filter((_, i) => i != current);
		this.otherTargets.forEach((frame, i) => frame.paint(others[i], time));
	}

	private paintCastBar(run: ReplayRun, time: number) {
		const cast = busyCastAt(run, time);
		const elapsed = cast ? time - cast.start : 0;
		const casting = cast != null && elapsed < cast.castTime;
		this.castBar.root.classList.toggle('casting', casting);
		if (!cast) {
			setBar(this.castBar, 0, '');
		} else if (casting) {
			setBar(this.castBar, elapsed / cast.castTime, `${cast.actionId.name} ${(cast.castTime - elapsed).toFixed(1)}s`);
		} else {
			// What is left of the GCD.
			setBar(this.castBar, (cast.busy - elapsed) / (cast.busy - cast.castTime), 'GCD');
		}
	}
}
