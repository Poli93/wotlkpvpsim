// eslint-disable-next-line @typescript-eslint/no-unused-vars
import { element, fragment } from 'tsx-vanilla';

import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';
import {
	buildMovementRun,
	CastKind,
	castsGoneOff,
	castsUnderWay,
	inMeleeRange,
	isMovingAt,
	MELEE_RANGE,
	MovementCast,
	MovementRun,
	pathOf,
	positionAt,
	walkSummary,
	yardsRange,
} from './movement_model.js';

const SPEEDS = [0.5, 1, 2, 4];
// Seconds of the fight the strip shows around the playhead; 0 = the whole fight.
const WINDOWS = [5, 15, 60, 0];
const DEFAULT_WINDOW = 0;
// The circle view's zoom steps, centred on the target. 1 fits the farthest anyone stands in the run.
const ZOOMS = [1, 1.5, 2, 3, 4, 6, 8];

// Seconds a cast's icon stays beside the player after it went off, fading out, and the most icons shown at once.
const ICON_FADE = 1.5;
const MAX_ICONS = 6;

const FIELD_HEIGHT = 300;
const STRIP_HEIGHT = 150;

const KIND_COLORS: Record<CastKind, string> = {
	melee: '#ed5653',
	autoShot: '#66da26',
	other: '#2e93fa',
};
const KIND_LABELS: Record<CastKind, string> = {
	melee: 'Melee swing',
	autoShot: 'Auto Shot',
	other: 'Other cast',
};
const PLAYER_COLOR = '#e8eef2';
const PET_COLOR = '#ffd166';
const TARGET_COLOR = '#e0283a';
const MELEE_FILL = 'rgba(224, 40, 58, 0.18)';

const fmtYards = (yards: number) => `${yards.toFixed(yards < 10 ? 2 : 1)} yd`;
const fmtTime = (time: number) => `${time.toFixed(2)}s`;

// Each unit gets a bearing of its own around the target, alternating left and right of straight up.
const bearing = (index: number): number => -Math.PI / 2 + (index % 2 == 1 ? 1 : -1) * Math.ceil(index / 2) * (Math.PI / 5);

export class MovementTab extends ResultComponent {
	private readonly emptyElem: HTMLElement;
	private readonly bodyElem: HTMLElement;
	private readonly fieldWrap: HTMLElement;
	private readonly zoomInButton: HTMLButtonElement;
	private readonly zoomOutButton: HTMLButtonElement;
	private readonly zoomLabel: HTMLElement;
	private readonly fieldCanvas: HTMLCanvasElement;
	private readonly iconsElem: HTMLElement;
	private readonly stripCanvas: HTMLCanvasElement;
	private readonly stripTip: HTMLElement;
	private readonly playButton: HTMLButtonElement;
	private readonly speedButtons: Array<HTMLButtonElement>;
	private readonly windowButtons: Array<HTMLButtonElement>;
	private readonly slider: HTMLInputElement;
	private readonly timeElem: HTMLElement;
	private readonly distanceElem: HTMLElement;
	private readonly zoneElem: HTMLElement;
	private readonly summaryElem: HTMLElement;

	private run: MovementRun | null = null;
	private targetName = 'Target';
	private time = 0;
	private playing = false;
	private speed = 1;
	private windowSeconds = DEFAULT_WINDOW;
	private zoomIndex = 0;
	private frame: number | null = null;
	private dragging = false;

	constructor(config: ResultComponentConfig) {
		config.rootCssClass = 'movement-root';
		super(config);

		this.emptyElem = (
			<div className="movement-empty">
				Nobody walked in this run. Rotations with a Move or Move Duration action (for example the hunter Meleeweave rotations) show their
				movement here.
			</div>
		) as HTMLElement;

		this.playButton = (
			<button className="btn btn-sm btn-outline-primary movement-play" title="Play / pause">
				<i className="fas fa-play"></i>
			</button>
		) as HTMLButtonElement;
		this.speedButtons = SPEEDS.map(
			speed => (<button className="btn btn-sm btn-outline-primary">{`${speed}x`}</button>) as HTMLButtonElement,
		);
		this.windowButtons = WINDOWS.map(
			seconds => (<button className="btn btn-sm btn-outline-primary">{seconds ? `${seconds}s` : 'Full'}</button>) as HTMLButtonElement,
		);
		this.slider = (<input type="range" className="form-range movement-slider" min="0" max="1" step="0.01" />) as HTMLInputElement;
		this.timeElem = (<span className="movement-time"></span>) as HTMLElement;
		this.distanceElem = (<span className="movement-distance"></span>) as HTMLElement;
		this.zoneElem = (<span className="movement-zone"></span>) as HTMLElement;
		this.summaryElem = (<span className="movement-summary"></span>) as HTMLElement;
		this.fieldCanvas = (<canvas className="movement-field-canvas"></canvas>) as HTMLCanvasElement;
		this.iconsElem = (<div className="movement-icons"></div>) as HTMLElement;
		this.zoomInButton = (
			<button className="btn btn-sm btn-outline-primary" title="Zoom in">
				<i className="fas fa-plus"></i>
			</button>
		) as HTMLButtonElement;
		this.zoomOutButton = (
			<button className="btn btn-sm btn-outline-primary" title="Zoom out">
				<i className="fas fa-minus"></i>
			</button>
		) as HTMLButtonElement;
		this.zoomLabel = (<span className="movement-zoom-label"></span>) as HTMLElement;
		this.fieldWrap = (
			<div className="movement-field">
				{this.fieldCanvas}
				{this.iconsElem}
				<div className="movement-zoom">
					{this.zoomInButton}
					{this.zoomOutButton}
					{this.zoomLabel}
				</div>
			</div>
		) as HTMLElement;
		this.stripCanvas = (<canvas className="movement-strip-canvas"></canvas>) as HTMLCanvasElement;
		this.stripTip = (<div className="movement-strip-tip hide"></div>) as HTMLElement;

		this.bodyElem = (
			<div className="movement-body">
				<p className="movement-intro">
					Shows the same single iteration as the timeline. Distances are to the target; each unit has a bearing of its own so the dots stay
					apart.
				</p>
				{this.fieldWrap}
				<div className="movement-controls">
					{this.playButton}
					<div className="btn-group">{this.speedButtons}</div>
					{this.timeElem}
					{this.distanceElem}
					{this.zoneElem}
					{this.summaryElem}
				</div>
				{this.slider}
				<div className="movement-strip-controls">
					<span className="movement-legend">
						{(['melee', 'autoShot', 'other'] as Array<CastKind>).map(kind => (
							<span className="movement-legend-item">
								<span className="movement-legend-dot" style={{ background: KIND_COLORS[kind] }}></span>
								{KIND_LABELS[kind]}
							</span>
						))}
						<span className="movement-legend-item">
							<span className="movement-legend-dot movement-legend-hollow"></span>Cancelled cast
						</span>
					</span>
					<span className="movement-window-label">Window</span>
					<div className="btn-group">{this.windowButtons}</div>
				</div>
				<div className="movement-strip">
					{this.stripCanvas}
					{this.stripTip}
				</div>
				<div className="movement-hint">Click or drag on the strip to move the playhead; hover a dot to see what it is.</div>
			</div>
		) as HTMLElement;

		this.rootElem.appendChild(this.emptyElem);
		this.rootElem.appendChild(this.bodyElem);

		this.playButton.addEventListener('click', () => this.togglePlaying());
		this.speedButtons.forEach((button, i) =>
			button.addEventListener('click', () => {
				this.speed = SPEEDS[i];
				this.updateButtons();
			}),
		);
		this.windowButtons.forEach((button, i) =>
			button.addEventListener('click', () => {
				this.windowSeconds = WINDOWS[i];
				this.stripTip.classList.add('hide');
				this.updateButtons();
				this.paint();
			}),
		);
		this.slider.addEventListener('input', () => this.setTime(parseFloat(this.slider.value)));
		this.zoomInButton.addEventListener('click', () => this.setZoom(this.zoomIndex + 1));
		this.zoomOutButton.addEventListener('click', () => this.setZoom(this.zoomIndex - 1));

		this.stripCanvas.addEventListener('pointerdown', event => {
			this.dragging = true;
			this.stripCanvas.setPointerCapture(event.pointerId);
			this.seekFromStrip(event);
		});
		this.stripCanvas.addEventListener('pointermove', event => {
			if (this.dragging) this.seekFromStrip(event);
			this.showStripTip(event);
		});
		this.stripCanvas.addEventListener('pointerleave', () => this.stripTip.classList.add('hide'));
		this.stripCanvas.addEventListener('pointerup', () => (this.dragging = false));
		this.stripCanvas.addEventListener('pointercancel', () => (this.dragging = false));

		// Also repaints when the tab is shown, as its size goes from 0 to the real one.
		new ResizeObserver(() => this.paint()).observe(this.rootElem);

		this.updateButtons();
		this.showRun();
	}

	onSimResult(resultData: SimResultData) {
		this.stop();
		this.stripTip.classList.add('hide');
		const players = resultData.result.getPlayers(resultData.filter);
		const player = players[0];
		this.run = null;
		if (player && players.length == 1) {
			this.run = buildMovementRun(player, resultData.result.firstIterationDuration);
		}
		const targets = resultData.result.getTargets(resultData.filter);
		this.targetName = (targets[0] || resultData.result.getTargets()[0])?.name || 'Target';

		if (this.run) {
			this.time = this.run.start;
			this.slider.min = String(this.run.start);
			this.slider.max = String(this.run.end);
			const { walks, seconds } = walkSummary(this.run.tracks[0]);
			this.summaryElem.textContent = `${walks} walks, ${seconds.toFixed(1)}s moving (${((seconds / this.run.end) * 100).toFixed(1)}%)`;
		}
		this.showRun();
	}

	private showRun() {
		this.emptyElem.classList.toggle('hide', this.run != null);
		this.bodyElem.classList.toggle('hide', this.run == null);
		this.paint();
	}

	private setZoom(index: number) {
		this.zoomIndex = Math.max(0, Math.min(ZOOMS.length - 1, index));
		this.updateButtons();
		this.paint();
	}

	private updateButtons() {
		this.zoomInButton.disabled = this.zoomIndex == ZOOMS.length - 1;
		this.zoomOutButton.disabled = this.zoomIndex == 0;
		this.zoomLabel.textContent = `${ZOOMS[this.zoomIndex]}x`;
		this.speedButtons.forEach((button, i) => button.classList.toggle('active', SPEEDS[i] == this.speed));
		this.windowButtons.forEach((button, i) => button.classList.toggle('active', WINDOWS[i] == this.windowSeconds));
		this.playButton.innerHTML = `<i class="fas fa-${this.playing ? 'pause' : 'play'}"></i>`;
	}

	private togglePlaying() {
		if (!this.run) return;
		if (this.playing) {
			this.stop();
			return;
		}
		if (this.time >= this.run.end) this.time = this.run.start;
		this.playing = true;
		this.updateButtons();
		let last: number | null = null;
		const step = (now: number) => {
			if (!this.playing || !this.run) return;
			// A hidden tab (another tab picked) holds the time where it was.
			if (this.rootElem.offsetParent == null) {
				this.stop();
				return;
			}
			if (last != null) this.time = Math.min(this.run.end, this.time + ((now - last) / 1000) * this.speed);
			last = now;
			this.paint();
			if (this.time >= this.run.end) {
				this.stop();
				return;
			}
			this.frame = requestAnimationFrame(step);
		};
		this.frame = requestAnimationFrame(step);
	}

	private stop() {
		this.playing = false;
		if (this.frame != null) cancelAnimationFrame(this.frame);
		this.frame = null;
		this.updateButtons();
	}

	private setTime(time: number) {
		if (!this.run) return;
		this.time = Math.max(this.run.start, Math.min(this.run.end, time));
		this.paint();
	}

	// The seconds the strip shows, around the playhead and inside the run.
	private stripWindow(): [number, number] {
		const run = this.run!;
		const length = run.end - run.start;
		if (!this.windowSeconds || this.windowSeconds >= length) return [run.start, run.end];
		let from = this.time - this.windowSeconds / 2;
		from = Math.max(run.start, Math.min(run.end - this.windowSeconds, from));
		return [from, from + this.windowSeconds];
	}

	private seekFromStrip(event: PointerEvent) {
		if (!this.run) return;
		const rect = this.stripCanvas.getBoundingClientRect();
		const [from, to] = this.stripWindow();
		const fraction = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
		this.setTime(from + fraction * (to - from));
	}

	// Names the cast nearest the pointer on the strip, with when it went off and where the player stood.
	private showStripTip(event: PointerEvent) {
		const run = this.run;
		if (!run) return;
		const rect = this.stripCanvas.getBoundingClientRect();
		const [from, to] = this.stripWindow();
		const pointerX = event.clientX - rect.left;
		let best: MovementCast | null = null;
		let bestDistance = 8;
		for (const cast of run.casts) {
			if (cast.end < from || cast.end > to) continue;
			const distance = Math.abs(((cast.end - from) / (to - from)) * rect.width - pointerX);
			if (distance < bestDistance) {
				best = cast;
				bestDistance = distance;
			}
		}
		if (!best) {
			this.stripTip.classList.add('hide');
			return;
		}
		const player = run.tracks[0];
		const yards = positionAt(player, best.end);
		const parts = [`${fmtTime(best.end)}`, best.actionId.name || KIND_LABELS[best.kind], fmtYards(yards)];
		if (isMovingAt(player, best.end, true)) parts.push('while walking');
		if (best.castTime > 0) parts.push(`${best.castTime.toFixed(2)}s cast`);
		if (!best.completed) parts.push('cancelled');
		this.stripTip.textContent = parts.join(' · ');
		this.stripTip.classList.remove('hide');
		const tipWidth = this.stripTip.offsetWidth;
		this.stripTip.style.left = `${Math.max(0, Math.min(rect.width - tipWidth, pointerX - tipWidth / 2))}px`;
	}

	private paint() {
		const run = this.run;
		if (!run || this.rootElem.offsetParent == null) return;

		const yards = run.tracks.map(track => positionAt(track, this.time));
		const player = run.tracks[0];
		const moving = isMovingAt(player, this.time);
		this.slider.value = String(this.time);
		this.timeElem.textContent = fmtTime(this.time);
		this.distanceElem.textContent = `${player.name}: ${fmtYards(yards[0])}`;
		this.zoneElem.textContent = `${inMeleeRange(yards[0]) ? 'In melee range' : 'At range'}${moving ? ', walking' : ''}`;
		this.zoneElem.classList.toggle('in-melee', inMeleeRange(yards[0]));

		const textColor = getComputedStyle(this.rootElem).color || '#ddd';
		this.paintField(run, yards, textColor);
		this.paintStrip(run, textColor);
	}

	// Sizes the canvas to its box at the screen's pixel ratio and returns a context drawing in CSS pixels.
	private prepare(canvas: HTMLCanvasElement, height: number): [CanvasRenderingContext2D, number, number] {
		const width = canvas.parentElement!.clientWidth;
		const ratio = window.devicePixelRatio || 1;
		canvas.style.width = `${width}px`;
		canvas.style.height = `${height}px`;
		if (canvas.width != Math.round(width * ratio) || canvas.height != Math.round(height * ratio)) {
			canvas.width = Math.round(width * ratio);
			canvas.height = Math.round(height * ratio);
		}
		const ctx = canvas.getContext('2d')!;
		ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
		ctx.clearRect(0, 0, width, height);
		return [ctx, width, height];
	}

	private paintField(run: MovementRun, yards: Array<number>, textColor: string) {
		const [ctx, width, height] = this.prepare(this.fieldCanvas, FIELD_HEIGHT);
		const cx = width / 2;
		const cy = height / 2;
		// One scale for the whole run: the farthest anyone stands in it.
		const reach = run.reach;
		const scale = ((Math.min(width, height) / 2 - 28) / (reach * 1.12)) * ZOOMS[this.zoomIndex];
		ctx.font = '12px sans-serif';
		ctx.textBaseline = 'middle';

		// Melee range.
		ctx.beginPath();
		ctx.arc(cx, cy, MELEE_RANGE * scale, 0, Math.PI * 2);
		ctx.fillStyle = MELEE_FILL;
		ctx.fill();
		ctx.setLineDash([4, 4]);
		ctx.strokeStyle = 'rgba(255,255,255,0.55)';
		ctx.stroke();
		// The farthest anyone stands.
		if (reach > MELEE_RANGE + 0.05) {
			ctx.beginPath();
			ctx.arc(cx, cy, reach * scale, 0, Math.PI * 2);
			ctx.strokeStyle = 'rgba(255,255,255,0.25)';
			ctx.stroke();
		}
		ctx.setLineDash([]);
		ctx.fillStyle = textColor;
		ctx.globalAlpha = 0.7;
		// Melee range labelled below the right of its ring, the farthest ring above it, so close rings keep apart.
		const meleeAngle = Math.PI / 8;
		const reachAngle = -Math.PI / 8;
		ctx.fillText(`melee ${MELEE_RANGE} yd`, cx + Math.cos(meleeAngle) * MELEE_RANGE * scale + 4, cy + Math.sin(meleeAngle) * MELEE_RANGE * scale + 6);
		if (reach > MELEE_RANGE + 0.05) {
			ctx.fillText(fmtYards(reach), cx + Math.cos(reachAngle) * reach * scale + 4, cy + Math.sin(reachAngle) * reach * scale - 6);
		}
		ctx.globalAlpha = 1;

		// Target.
		ctx.beginPath();
		ctx.arc(cx, cy, 6, 0, Math.PI * 2);
		ctx.fillStyle = TARGET_COLOR;
		ctx.fill();
		ctx.fillStyle = textColor;
		ctx.textAlign = 'center';
		ctx.fillText(this.targetName, cx, cy + 16);
		ctx.textAlign = 'left';

		let playerX = cx;
		let playerY = cy;
		run.tracks.forEach((track, i) => {
			const angle = bearing(i);
			const x = cx + Math.cos(angle) * yards[i] * scale;
			const y = cy + Math.sin(angle) * yards[i] * scale;
			ctx.beginPath();
			ctx.moveTo(cx, cy);
			ctx.lineTo(x, y);
			ctx.strokeStyle = 'rgba(255,255,255,0.3)';
			ctx.stroke();
			ctx.beginPath();
			ctx.arc(x, y, 5, 0, Math.PI * 2);
			ctx.fillStyle = track.isPet ? PET_COLOR : PLAYER_COLOR;
			ctx.fill();
			ctx.fillStyle = textColor;
			ctx.fillText(`${track.name}: ${fmtYards(yards[i])}`, x + 9, y);
			if (i == 0) {
				playerX = x;
				playerY = y;
			}
		});

		this.placeIcons(run, playerX, playerY);
	}

	// The player's casts under way and the ones that just went off, as icons left of its dot.
	private placeIcons(run: MovementRun, x: number, y: number) {
		const shown: Array<{ cast: MovementCast; opacity: number; progress: number | null }> = [
			...castsUnderWay(run, this.time).map(cast => ({ cast, opacity: 1, progress: (this.time - cast.start) / (cast.end - cast.start) })),
			...castsGoneOff(run, this.time, ICON_FADE).map(cast => ({ cast, opacity: 1 - (this.time - cast.end) / ICON_FADE, progress: null })),
		].slice(0, MAX_ICONS);

		this.iconsElem.replaceChildren(
			...shown.map(({ cast, opacity, progress }, i) => {
				const icon = (
					<span
						className="icon icon-sm movement-icon"
						title={cast.actionId.name}
						style={{ left: `${x - 12 - (i + 1) * 22}px`, top: `${y - 10}px`, opacity: String(Math.max(0.15, opacity)), borderColor: KIND_COLORS[cast.kind] }}>
						{progress != null ? <span className="movement-icon-progress" style={{ width: `${progress * 100}%` }}></span> : null}
					</span>
				) as HTMLElement;
				cast.actionId.setBackground(icon);
				return icon;
			}),
		);
	}

	private paintStrip(run: MovementRun, textColor: string) {
		const [ctx, width, height] = this.prepare(this.stripCanvas, STRIP_HEIGHT);
		const [from, to] = this.stripWindow();
		const top = 8;
		const bottom = height - 20;
		// Fit the distances in the window, from a little inside melee range (or 0) to a little past the farthest. When the
		// units spend most of the window close in but stand far off now and then (a walk in from 20 yd at the pull), the
		// axis breaks: the bottom part fits where they stand 85% of the fight, and the rest is squeezed into the top band.
		const [windowMin, windowMax] = yardsRange(run, from, to);
		const lowYards = Math.max(0, Math.min(windowMin, MELEE_RANGE) - 1.5);
		// The usual distance leaves the prepull out (standing off before the pull is not where the fight is spent).
		const sampleFrom = to > 0 ? Math.max(from, 0) : from;
		const samples: Array<number> = [];
		for (const track of run.tracks) for (let i = 0; i <= 400; i++) samples.push(positionAt(track, sampleFrom + ((to - sampleFrom) * i) / 400));
		samples.sort((a, b) => a - b);
		const usual = Math.max(samples[Math.floor(samples.length * 0.85)], MELEE_RANGE);
		const focusYards = usual + Math.max(0.5, (usual - lowYards) * 0.12);
		const broken = windowMax > focusYards + 1 && windowMax > focusYards * 1.3;
		const highYards = broken ? windowMax * 1.04 : Math.max(windowMax, MELEE_RANGE) + Math.max(0.5, (Math.max(windowMax, MELEE_RANGE) - lowYards) * 0.12);
		const xOf = (time: number) => ((time - from) / (to - from)) * width;
		const plotHeight = bottom - top;
		const breakY = bottom - plotHeight * 0.8;
		const yOf = (yards: number) => {
			if (!broken) return bottom - ((yards - lowYards) / (highYards - lowYards)) * plotHeight;
			if (yards <= focusYards) return bottom - ((yards - lowYards) / (focusYards - lowYards)) * plotHeight * 0.8;
			return breakY - ((yards - focusYards) / (highYards - focusYards)) * plotHeight * 0.2;
		};

		// Melee range band and its edge.
		ctx.fillStyle = MELEE_FILL;
		ctx.fillRect(0, yOf(MELEE_RANGE), width, bottom - yOf(MELEE_RANGE));
		ctx.setLineDash([4, 4]);
		ctx.strokeStyle = 'rgba(255,255,255,0.45)';
		ctx.beginPath();
		ctx.moveTo(0, yOf(MELEE_RANGE));
		ctx.lineTo(width, yOf(MELEE_RANGE));
		ctx.stroke();
		ctx.setLineDash([]);

		// Time axis.
		ctx.font = '11px sans-serif';
		ctx.fillStyle = textColor;
		ctx.globalAlpha = 0.7;
		ctx.textBaseline = 'top';
		ctx.textAlign = 'center';
		const span = to - from;
		const tick = [0.5, 1, 2, 5, 10, 15, 30, 60].find(t => span / t <= 12) || 120;
		for (let t = Math.ceil(from / tick) * tick; t <= to; t += tick) {
			const x = xOf(t);
			if (x < 16 || x > width - 16) continue; // a label cut off by the edge
			ctx.fillText(`${+t.toFixed(1)}s`, x, bottom + 4);
		}
		ctx.textAlign = 'left';
		ctx.textBaseline = 'middle';
		ctx.fillText(`${MELEE_RANGE} yd`, 4, yOf(MELEE_RANGE) + 8);
		if (windowMax > MELEE_RANGE + 0.05) ctx.fillText(fmtYards(windowMax), 4, yOf(windowMax) - 8);
		if (broken) {
			// Mark the break, and label the usual distance under it.
			ctx.setLineDash([2, 6]);
			ctx.strokeStyle = 'rgba(255,255,255,0.3)';
			ctx.beginPath();
			ctx.moveTo(0, breakY);
			ctx.lineTo(width, breakY);
			ctx.stroke();
			ctx.setLineDash([]);
			if (usual > MELEE_RANGE + 0.05) ctx.fillText(fmtYards(usual), 4, yOf(usual) - 8);
		}
		ctx.globalAlpha = 1;

		// Each unit's distance.
		run.tracks.forEach(track => {
			const points = pathOf(track, run.start, run.end);
			ctx.beginPath();
			points.forEach((point, i) => (i ? ctx.lineTo(xOf(point.time), yOf(point.yards)) : ctx.moveTo(xOf(point.time), yOf(point.yards))));
			ctx.strokeStyle = track.isPet ? PET_COLOR : PLAYER_COLOR;
			ctx.lineWidth = 1.5;
			ctx.stroke();
			ctx.lineWidth = 1;
		});

		// The player's casts, on its line where they went off. Auto attacks last, so they stay on top.
		const player = run.tracks[0];
		const order: Array<CastKind> = ['other', 'autoShot', 'melee'];
		const radius = span <= 20 ? 3.5 : 2.5;
		for (const kind of order) {
			for (const cast of run.casts) {
				if (cast.kind != kind || cast.end < from || cast.start > to) continue;
				const x = xOf(cast.end);
				const y = yOf(positionAt(player, cast.end));
				if (cast.castTime > 0 && span <= 60) {
					// A hardcast as a bar along the line from start to finish.
					ctx.strokeStyle = KIND_COLORS[kind];
					ctx.globalAlpha = 0.5;
					ctx.lineWidth = 3;
					ctx.beginPath();
					ctx.moveTo(xOf(cast.start), yOf(positionAt(player, cast.start)));
					ctx.lineTo(x, y);
					ctx.stroke();
					ctx.lineWidth = 1;
					ctx.globalAlpha = 1;
				}
				ctx.beginPath();
				ctx.arc(x, y, radius, 0, Math.PI * 2);
				if (cast.completed) {
					ctx.fillStyle = KIND_COLORS[kind];
					ctx.fill();
				} else {
					ctx.strokeStyle = KIND_COLORS[kind];
					ctx.stroke();
				}
			}
		}

		// Playhead.
		const px = xOf(this.time);
		ctx.strokeStyle = textColor;
		ctx.beginPath();
		ctx.moveTo(px, top - 4);
		ctx.lineTo(px, bottom);
		ctx.stroke();
	}
}
