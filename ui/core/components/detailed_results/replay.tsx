// eslint-disable-next-line @typescript-eslint/no-unused-vars
import { element, fragment } from 'tsx-vanilla';

import { ResourceType } from '../../proto/api.js';
import { defaultTargetIcon } from '../../proto_utils/action_id.js';
import { resourceColors, resourceNames } from '../../proto_utils/names.js';
import { PlaybackControls } from './playback_controls.js';
import {
	auraAt,
	buildReplayRun,
	busyCastAt,
	castRange,
	damageAt,
	ReplayAura,
	ReplayAuraRow,
	ReplayCast,
	ReplayDot,
	ReplayLane,
	ReplayResource,
	ReplayRun,
	resourceAt,
	stacksAt,
	stepCast,
	targetHealthAt,
	tickAt,
	timerAt,
} from './replay_model.js';
import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';

const SPEEDS = [0.25, 0.5, 1, 2, 4];

// The strip: pixels a second takes up, and the room right of the "now" line, where a new icon appears.
const PX_PER_SECOND = 70;
const NOW_MARGIN = 64;
// Icons off the GCD, in pixels with their gap, and the most lines of them in a lane.
const SMALL_ICON = 30;
const MAX_ROWS = 4;
// The longest cast that can still show with its icon already out of the strip.
const MAX_BUSY = 4;

const MAX_AURAS = 10;
// Seconds before an aura runs out in which its icon blinks and its timer shows tenths.
const AURA_ENDING = 3;

// Damage over time effects beside the target, and the seconds a tick takes to fade.
const MAX_DOTS = 4;
const TICK_FADE = 2;

// Cooldown marks over the time slider: the most rows of them, and their size with the gap.
const MAX_MARK_ROWS = 4;
const MARK_ICON = 20;

const LANES: Array<ReplayLane> = ['gcd', 'press', 'auto'];

const fmtTime = (time: number) => {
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

// A row of aura icons with fixed places, so an icon doesn't move while its aura is up.
class AuraRow {
	readonly root = (<div className="replay-auras"></div>) as HTMLElement;
	private readonly more = (<span className="replay-auras-more"></span>) as HTMLElement;
	private readonly places: Array<AuraPlace> = [];
	private row: ReplayAuraRow = { slots: [] };

	setRow(row: ReplayAuraRow) {
		this.row = row;
		this.places.length = 0;
		row.slots.slice(0, MAX_AURAS).forEach(() => {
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
		});
		this.root.replaceChildren(...this.places.map(place => place.icon), this.more);
	}

	paint(time: number) {
		this.places.forEach((place, i) => {
			const aura = auraAt(this.row.slots[i], time);
			if (aura != place.shown) {
				place.shown = aura;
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
		const hidden = this.row.slots.slice(MAX_AURAS).filter(slot => auraAt(slot, time)).length;
		setText(this.more, hidden ? `+${hidden}` : '');
	}
}

interface CastItem {
	readonly cast: ReplayCast;
	readonly root: HTMLElement;
	landed: boolean;
}

// One line of the strip. Its icons stand still on a track that slides left, and only those in view exist.
class CastLane {
	readonly root: HTMLElement;
	private readonly track = (<div className="replay-track"></div>) as HTMLElement;
	private readonly items = new Map<number, CastItem>();
	private casts: ReadonlyArray<ReplayCast> = [];

	constructor(lane: ReplayLane) {
		this.root = (<div className={`replay-lane replay-lane-${lane}`}>{this.track}</div>) as HTMLElement;
	}

	setCasts(casts: ReadonlyArray<ReplayCast>, isGcd: boolean) {
		this.casts = casts;
		this.items.clear();
		this.track.replaceChildren();
		if (!isGcd) {
			const rows = casts.reduce((max, cast) => Math.max(max, cast.row + 1), 1);
			this.root.style.height = `${rows * SMALL_ICON}px`;
		}
	}

	paint(time: number, width: number) {
		const nowX = width - NOW_MARGIN;
		const [first, last] = castRange(this.casts, time - nowX / PX_PER_SECOND - MAX_BUSY, time);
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
		}
		this.track.style.transform = `translateX(${nowX - time * PX_PER_SECOND}px)`;
	}

	private makeItem(cast: ReplayCast): CastItem {
		const icon = (<a className="replay-icon" target="_blank"></a>) as HTMLAnchorElement;
		cast.actionId.setBackgroundAndHref(icon);
		const resultText = cast.avoided || (cast.damage > 0 ? fmtDamage(cast.damage) : '');
		const result = (<span className="replay-cast-result">{resultText}</span>) as HTMLElement;
		icon.title = [fmtTime(cast.start), cast.actionId.name, cast.completed ? '' : 'cancelled', resultText, cast.crit ? 'crit' : ''].filter(Boolean).join(' · ');
		const root = (
			<div className="replay-cast" style={{ left: `${cast.start * PX_PER_SECOND}px`, top: cast.lane == 'gcd' ? '' : `${cast.row * SMALL_ICON}px` }}>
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
		root.classList.toggle('replay-avoided', cast.avoided != '');
		root.classList.toggle('replay-cancelled', !cast.completed);
		return { cast, root, landed: false };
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
	private readonly buffs = new AuraRow();

	private readonly targetName = (<div className="replay-frame-name"></div>) as HTMLElement;
	private readonly targetHealth = makeBar(resourceColors.get(ResourceType.ResourceTypeHealth)!);
	private readonly comboElem = (<div className="replay-combo"></div>) as HTMLElement;
	private readonly comboPoints: Array<HTMLElement>;
	private readonly ownDebuffs = new AuraRow();
	private readonly raidDebuffs = new AuraRow();

	private readonly dotsElem = (<div className="replay-dots"></div>) as HTMLElement;
	private dots: Array<{ dot: ReplayDot; root: HTMLElement; amount: HTMLElement }> = [];

	private readonly timeElem = (<div className="replay-time"></div>) as HTMLElement;
	private readonly dpsElem = (<div className="replay-dps"></div>) as HTMLElement;
	private readonly stripElem: HTMLElement;
	private readonly lanes: Record<ReplayLane, CastLane> = { gcd: new CastLane('gcd'), press: new CastLane('press'), auto: new CastLane('auto') };
	private readonly castBar = makeBar('');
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

		const targetPortrait = (<div className="replay-portrait"></div>) as HTMLElement;
		targetPortrait.style.backgroundImage = `url('${defaultTargetIcon}')`;

		const previousButton = this.makeStepButton('fa-step-backward', 'Previous cast', -1);
		const nextButton = this.makeStepButton('fa-step-forward', 'Next cast', 1);
		const autosButton = this.makeToggle('Autos and procs', 'Show auto attacks and procs on the strip', 'show-autos');
		const debuffsButton = this.makeToggle('Raid debuffs', "Show debuffs that aren't yours", 'show-raid-debuffs');

		this.stripElem = (
			<div className="replay-strip">
				{LANES.map(lane => this.lanes[lane].root)}
				<div className="replay-now" style={{ right: `${NOW_MARGIN}px` }}></div>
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
							</div>
						</div>
					</div>
					<div className="replay-middle">
						<div className="replay-clock">
							{this.timeElem}
							{this.dpsElem}
						</div>
						{this.dotsElem}
					</div>
					<div className="replay-side replay-target">
						{this.ownDebuffs.root}
						<div className="replay-frame">
							{targetPortrait}
							<div className="replay-frame-bars">
								{this.targetName}
								{this.targetHealth.root}
								{this.comboElem}
							</div>
						</div>
						<div className="replay-raid-debuffs">{this.raidDebuffs.root}</div>
					</div>
				</div>
				{this.stripElem}
				{this.castBar.root}
				<div className="replay-slider">
					{this.marksElem}
					{this.playback.slider}
				</div>
				<div className="replay-controls">
					{previousButton}
					{this.playback.playButton}
					{nextButton}
					<div className="btn-group">{this.playback.speedButtons}</div>
					<div className="replay-toggles">
						{autosButton}
						{debuffsButton}
					</div>
				</div>
				<p className="replay-hint">
					Shows the same single iteration as the timeline. Casts slide left at a steady pace: the bar under an icon is its cast and GCD, and
					a gap between bars is time not spent casting. Smaller icons are off the GCD.
					Ticks of damage over time effects show beside the target.
				</p>
			</div>
		) as HTMLElement;

		this.rootElem.appendChild(this.emptyElem);
		this.rootElem.appendChild(this.bodyElem);

		// Also repaints when the tab is shown, as its size goes from 0 to the real one.
		new ResizeObserver(() => this.paint()).observe(this.rootElem);
		this.showRun();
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
			<button className="btn btn-sm btn-outline-primary" title={title}>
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
			this.targetName.textContent = run.targetName;

			this.resourceBars = run.resources.map(resource => ({ resource, bar: makeBar(resourceColors.get(resource.type)!) }));
			this.resourceBars.forEach(({ resource, bar }) => (bar.root.title = resourceNames.get(resource.type)!));
			this.resourceElem.replaceChildren(...this.resourceBars.map(({ bar }) => bar.root));
			this.comboElem.classList.toggle('hide', run.comboPoints == null);

			this.buffs.setRow(run.buffs);
			this.ownDebuffs.setRow(run.ownDebuffs);
			this.raidDebuffs.setRow(run.raidDebuffs);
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
		this.marksElem.style.height = `${Math.max(1, lastInRow.length) * MARK_ICON}px`;
		this.marksElem.replaceChildren(...executes, ...cooldowns);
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
		setText(this.dpsElem, time >= 1 ? `${Math.round(damageAt(run, time) / time).toLocaleString()} DPS` : '');

		if (run.health) {
			const health = resourceAt(run.health, time);
			setBar(this.playerHealth, health / run.health.max, `${Math.round(health)} / ${Math.round(run.health.max)}`);
		} else {
			setBar(this.playerHealth, 1, '');
		}
		this.resourceBars.forEach(({ resource, bar }) => {
			const value = resourceAt(resource, time);
			setBar(bar, value / resource.max, `${Math.round(value)} / ${Math.round(resource.max)}`);
		});
		if (run.comboPoints) {
			const points = resourceAt(run.comboPoints, time);
			this.comboPoints.forEach((elem, i) => elem.classList.toggle('active', i < points));
		}
		const targetHealth = targetHealthAt(run, time);
		setBar(this.targetHealth, targetHealth, `${(targetHealth * 100).toFixed(1)}%`);

		this.dots.forEach(({ dot, root, amount }) => {
			const tick = tickAt(dot, time);
			const left = tick ? 1 - (time - tick.time) / TICK_FADE : 0;
			root.style.opacity = String(Math.max(0, Math.min(1, left)));
			if (!tick || left <= 0) return;
			setText(amount, fmtDamage(tick.amount));
			root.classList.toggle('replay-crit', tick.crit);
		});

		this.buffs.paint(time);
		this.ownDebuffs.paint(time);
		if (this.rootElem.classList.contains('show-raid-debuffs')) this.raidDebuffs.paint(time);

		const width = this.stripElem.clientWidth;
		this.lanes.gcd.paint(time, width);
		this.lanes.press.paint(time, width);
		if (this.rootElem.classList.contains('show-autos')) this.lanes.auto.paint(time, width);

		this.paintCastBar(run, time);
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
