// eslint-disable-next-line @typescript-eslint/no-unused-vars
import { element } from 'tsx-vanilla';

export interface PlaybackConfig {
	// The element the playback draws in. Playback stops when it is hidden (another results tab picked).
	host: HTMLElement;
	speeds: Array<number>;
	// Draws the view at `time`.
	paint: () => void;
}

// A clock over one run of a fight, with its play button, speed buttons and slider. The view places those elements
// and draws itself at `time` whenever paint is called.
export class PlaybackControls {
	readonly playButton: HTMLButtonElement;
	readonly speedButtons: Array<HTMLButtonElement>;
	readonly slider: HTMLInputElement;

	private readonly config: PlaybackConfig;
	private start = 0;
	private end = 0;
	private currentTime = 0;
	private playing = false;
	private speed = 1;
	private frame: number | null = null;

	constructor(config: PlaybackConfig) {
		this.config = config;
		this.playButton = (<button className="btn btn-sm btn-outline-primary" title="Play / pause"></button>) as HTMLButtonElement;
		this.speedButtons = config.speeds.map(speed => (<button className="btn btn-sm btn-outline-primary">{`${speed}x`}</button>) as HTMLButtonElement);
		this.slider = (<input type="range" className="form-range" min="0" max="1" step="0.01" />) as HTMLInputElement;

		this.playButton.addEventListener('click', () => (this.playing ? this.stop() : this.play()));
		this.speedButtons.forEach((button, i) =>
			button.addEventListener('click', () => {
				this.speed = config.speeds[i];
				this.updateButtons();
			}),
		);
		this.slider.addEventListener('input', () => this.setTime(parseFloat(this.slider.value)));
		this.updateButtons();
	}

	get time(): number {
		return this.currentTime;
	}

	// Loads a run of `start` to `end` seconds and goes to its start, without painting.
	setRun(start: number, end: number) {
		this.stop();
		this.start = start;
		this.end = end;
		this.currentTime = start;
		this.slider.min = String(start);
		this.slider.max = String(end);
		this.slider.value = String(start);
	}

	setTime(time: number) {
		this.moveTo(time);
		this.config.paint();
	}

	// The host has to be on screen.
	playFrom(time: number) {
		this.stop();
		this.moveTo(time);
		this.play();
	}

	stop() {
		this.playing = false;
		if (this.frame != null) cancelAnimationFrame(this.frame);
		this.frame = null;
		this.updateButtons();
	}

	private play() {
		if (this.end <= this.start) return;
		if (this.currentTime >= this.end) this.moveTo(this.start);
		this.playing = true;
		this.updateButtons();
		let last: number | null = null;
		const step = (now: number) => {
			if (!this.playing) return;
			if (this.config.host.offsetParent == null) {
				this.stop();
				return;
			}
			if (last != null) this.moveTo(this.currentTime + ((now - last) / 1000) * this.speed);
			last = now;
			this.config.paint();
			if (this.currentTime >= this.end) {
				this.stop();
				return;
			}
			this.frame = requestAnimationFrame(step);
		};
		this.frame = requestAnimationFrame(step);
	}

	private moveTo(time: number) {
		this.currentTime = Math.max(this.start, Math.min(this.end, time));
		this.slider.value = String(this.currentTime);
	}

	private updateButtons() {
		this.speedButtons.forEach((button, i) => button.classList.toggle('active', this.config.speeds[i] == this.speed));
		this.playButton.innerHTML = `<i class="fas fa-${this.playing ? 'pause' : 'play'}"></i>`;
	}
}
