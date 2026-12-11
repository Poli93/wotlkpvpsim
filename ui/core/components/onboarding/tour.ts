// A guided tour over the page, ported from the wowsims/forever onboarding (React) to plain DOM.
// The page dims except for a ring around the part a card explains, and the card sits beside it.

/** Where a simulation started from the page is, for a step that waits for one to finish. */
export type SimulationState = 'idle' | 'running' | 'done';

/**
 * One card of a tour. A step with no target sits in the middle of the page (the welcome and the last
 * card). `Context` is what the page tells the tour about itself, for `applies`.
 */
export interface TourStep<Context = unknown> {
	id: string;
	title: string;
	/** HTML: the tour's own text, never user input. */
	body: string;
	/**
	 * The part of the page the card explains: a CSS selector (a selector list rings the first match the page
	 * shows), or a function that finds it, for a part only the page's data can pick (the first APL action with
	 * a condition).
	 */
	target?: string | (() => Element | null);
	/** The tab to open before the target is looked for. */
	tab?: string;
	/** A control the tour presses once the page shows it, before it looks for the target: a sub-tab only the page can open. */
	press?: string;
	/** The page may not have this step's part at all (a setting only some specs have): passed over after a short look. */
	optional?: boolean;
	/** Done by the tour as the step opens, from either direction, before its target is looked for. */
	enter?: () => void;
	/** Undoes `enter` when the player goes back from this step. */
	leave?: () => void;
	/**
	 * The card waits for the player to act on the page, which keeps its clicks, then moves on by itself: once a
	 * simulation it saw start is done, or once the condition holds (checked a few times a second).
	 */
	waitFor?: 'simulation' | (() => boolean);
	/** No dim over the page: the player works in menus that open outside the ring. */
	undimmed?: boolean;
	/**
	 * On a step that waits for the player to change something: does it for them, in place of skipping the step,
	 * for anyone stuck in the page's menus. The wait then moves on as usual.
	 */
	assist?: { label: string; run: () => void };
	/** Buttons that end the tour in place of Done, each then doing its own thing (start the next tour). */
	choices?: ReadonlyArray<TourChoice>;
	/** False leaves the step out of the tour and its count. */
	applies?: (context: Context) => boolean;
}

export interface TourChoice {
	label: string;
	/** Drawn as the primary button; the others are outlined. */
	primary?: boolean;
	/** Runs once the tour has ended and cleaned up. */
	then?: () => void;
}

export const applicableSteps = <Context>(steps: ReadonlyArray<TourStep<Context>>, context: Context): Array<TourStep<Context>> =>
	steps.filter(step => !step.applies || step.applies(context));

/** The card's place in the tour: the first and last centred cards open and close it and are not counted. */
export type TourCardKind = 'welcome' | 'step' | 'finish';

export const cardKindAt = (steps: ReadonlyArray<TourStep<any>>, index: number): TourCardKind => {
	const step = steps[index];
	if (step.target) return 'step';
	if (index === 0) return 'welcome';
	if (index === steps.length - 1) return 'finish';
	return 'step';
};

/** "3 / 12": the counted steps, those between the welcome and the last card. */
export const stepCount = (steps: ReadonlyArray<TourStep<any>>, index: number): { position: number; total: number } => {
	const counted = steps.map((_, i) => i).filter(i => cardKindAt(steps, i) === 'step');
	return { position: counted.indexOf(index) + 1, total: counted.length };
};

/** How a tour ended: every card seen, or left early. Either way it does not open by itself again. */
export type TourOutcome = 'done' | 'skipped';

export const readTourOutcome = (key: string): TourOutcome | null => {
	try {
		const value = window.localStorage.getItem(key);
		return value === 'done' || value === 'skipped' ? value : null;
	} catch {
		// Storage blocked: count the tour as seen, so it does not open on every page.
		return 'skipped';
	}
};

export const writeTourOutcome = (key: string, outcome: TourOutcome): void => {
	try {
		window.localStorage.setItem(key, outcome);
	} catch {
		// Storage blocked: readTourOutcome already treats the tour as seen.
	}
};

interface Box {
	left: number;
	top: number;
	width: number;
	height: number;
}

interface Size {
	width: number;
	height: number;
}

/** Around the ringed element. */
const RING_PADDING = 6;
/** Between the ring and the viewport's edge. */
const VIEWPORT_INSET = 3;
/** Between the ring and the card. */
const CARD_GAP = 16;
/** Between the card and the viewport's edge. */
const VIEWPORT_MARGIN = 12;
/** How long a step looks for its part of the page (a tab's pane, a result) before it is passed over. */
const TARGET_WAIT_MS = 1500;
/** The same, for a step whose part the page may not have at all. */
const OPTIONAL_WAIT_MS = 300;
const TARGET_POLL_MS = 100;

/** The ring around an element's box, padded and kept inside the viewport so an edge-hugging element keeps its whole ring. */
const ringAround = (box: Box, viewport: Size): Box => {
	const left = Math.max(box.left - RING_PADDING, VIEWPORT_INSET);
	const top = Math.max(box.top - RING_PADDING, VIEWPORT_INSET);
	const right = Math.min(box.left + box.width + RING_PADDING, viewport.width - VIEWPORT_INSET);
	const bottom = Math.min(box.top + box.height + RING_PADDING, viewport.height - VIEWPORT_INSET);
	return { left, top, width: Math.max(right - left, 0), height: Math.max(bottom - top, 0) };
};

/** The dimmed page as one SVG path: the viewport, less a square hole for the ring (drawn with an even-odd fill). */
const dimPath = (hole: Box | null, viewport: Size): string => {
	const page = `M0 0H${viewport.width}V${viewport.height}H0Z`;
	if (!hole) return page;
	const { left: x, top: y, width: w, height: h } = hole;
	return `${page}M${x} ${y}H${x + w}V${y + h}H${x}Z`;
};

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(value, max));

/**
 * The card beside the ring: right of it, else left, below or above. When no side has room (a chart taller and
 * wider than the window), in the bottom-right corner, over the part of the ring read last.
 */
const placeCard = (card: Size, ring: Box | null, viewport: Size): { left: number; top: number } => {
	const centred = { left: (viewport.width - card.width) / 2, top: (viewport.height - card.height) / 2 };
	if (!ring) return centred;
	const right = ring.left + ring.width;
	const bottom = ring.top + ring.height;
	const alignTop = clamp(ring.top, VIEWPORT_MARGIN, viewport.height - card.height - VIEWPORT_MARGIN);
	const alignLeft = clamp(ring.left, VIEWPORT_MARGIN, viewport.width - card.width - VIEWPORT_MARGIN);
	if (right + CARD_GAP + card.width <= viewport.width - VIEWPORT_MARGIN) return { left: right + CARD_GAP, top: alignTop };
	if (ring.left - CARD_GAP - card.width >= VIEWPORT_MARGIN) return { left: ring.left - CARD_GAP - card.width, top: alignTop };
	if (bottom + CARD_GAP + card.height <= viewport.height - VIEWPORT_MARGIN) return { left: alignLeft, top: bottom + CARD_GAP };
	if (ring.top - CARD_GAP - card.height >= VIEWPORT_MARGIN) return { left: alignLeft, top: ring.top - CARD_GAP - card.height };
	return {
		left: Math.max(viewport.width - card.width - VIEWPORT_MARGIN, VIEWPORT_MARGIN),
		top: Math.max(viewport.height - card.height - VIEWPORT_MARGIN, VIEWPORT_MARGIN),
	};
};

const isShown = (element: Element): boolean => {
	const rect = element.getBoundingClientRect();
	return rect.width > 0 && rect.height > 0;
};

const inViewport = (element: Element): boolean => {
	const rect = element.getBoundingClientRect();
	return rect.right > 0 && rect.bottom > 0 && rect.left < window.innerWidth && rect.top < window.innerHeight;
};

// A hidden element still matches its selector, with an empty box. A selector list rings the first of its matches the page shows.
const findTarget = (target: string | (() => Element | null)): Element | null => {
	if (typeof target === 'function') {
		const element = target();
		return element && isShown(element) ? element : null;
	}
	return [...document.querySelectorAll(target)].find(isShown) ?? null;
};

const missingHere = (candidate: TourStep<any>, from: TourStep<any>): boolean => {
	if (!candidate.optional || !candidate.target || candidate.tab !== from.tab) return false;
	return !findTarget(candidate.press ?? candidate.target);
};

/** How often a step that waits on a condition checks it. */
const CONDITION_POLL_MS = 250;

const viewport = (): Size => ({ width: window.innerWidth, height: window.innerHeight });

// A control that moves its own value or selection with the arrow keys. An arrow pressed in one of them
// belongs to the page, not the tour.
const ARROW_KEY_CONTROLS =
	'input, textarea, select, [contenteditable=""], [contenteditable="true"], [role="listbox"], [role="menu"], [role="menubar"], [role="radiogroup"], [role="slider"], [role="grid"], [role="tree"]';
const takesArrowKeys = (target: EventTarget | null): boolean => target instanceof Element && !!target.closest(ARROW_KEY_CONTROLS);

const scroller = (element: Element): Element | null => {
	for (let parent = element.parentElement; parent; parent = parent.parentElement) {
		const { overflowY } = getComputedStyle(parent);
		if ((overflowY === 'auto' || overflowY === 'scroll') && parent.scrollHeight > parent.clientHeight) return parent;
	}
	return document.scrollingElement;
};

// At once: a smooth scroll is cut short when a tab's pane re-renders. A part taller than most of the page
// goes near the top, with room left for the sticky header.
const bringIntoView = (element: Element) => {
	const tall = element.getBoundingClientRect().height > window.innerHeight * 0.7;
	element.scrollIntoView({ block: tall ? 'start' : 'center', inline: 'nearest' });
	if (tall) scroller(element)?.scrollBy(0, -window.innerHeight * 0.15);
};

export interface TourEnd {
	outcome: TourOutcome;
	/** The card the tour ended on, and where it was. */
	stepId: string;
	index: number;
	total: number;
}

export interface OnboardingTourConfig<Context> {
	/** Where the overlay and card are mounted: the sim's root, which carries the class colour theme. */
	container: HTMLElement;
	/** Every step the page can have, in order; `applies` picks those it has. */
	steps: ReadonlyArray<TourStep<Context>>;
	context: () => Context;
	/** Opens what a step needs before its target is looked for, such as its tab. */
	prepare?: (step: TourStep<Context>) => void;
	/** A picture above the card's title (the welcome's logo). */
	media?: (step: TourStep<Context>) => HTMLElement | null;
	onEnd: (end: TourEnd) => void;
}

const LABELS = {
	label: 'Tour',
	start: 'Show me around',
	next: 'Next',
	previous: 'Back',
	skip: 'Skip tour',
	skipStep: 'Skip this step',
	finish: 'Done',
};

/**
 * The page cannot be clicked while a card explains it, except on a step that waits for the player to act (run
 * a simulation, change something). A step whose part the page does not show is passed over in the direction
 * of travel. The right and left arrows move on and back, and Escape leaves. On a step that waits, the page
 * keeps the focus and the clicks, and the card's primary button passes the step over.
 */
export class OnboardingTour<Context> {
	private readonly config: OnboardingTourConfig<Context>;
	private steps: Array<TourStep<Context>>;
	// By id: the steps change under the tour. When the current one drops out, the tour stays where it was in the list.
	private current: { id: string; index: number; direction: 1 | -1 };
	// The steps passed over for want of their part, left out of the count.
	private readonly passed = new Set<string>();
	// The step a simulation was seen running on: a run counts only once the waiting step has seen it start.
	private sawRun: string | null = null;
	// The element a step rings, kept with the step it was found for.
	private located: { id: string; element: Element } | null = null;

	private readonly overlay: HTMLElement;
	private readonly dim: SVGPathElement;
	private readonly ring: HTMLElement;
	private readonly card: HTMLElement;

	private lookTimer = 0;
	private conditionTimer = 0;
	private frame = 0;
	private lastRing = '';
	private lastCard = '';
	private ended = false;
	private readonly previousFocus: Element | null;

	constructor(config: OnboardingTourConfig<Context>) {
		this.config = config;
		this.steps = applicableSteps(config.steps, config.context());
		this.current = { id: this.steps[0].id, index: 0, direction: 1 };
		this.previousFocus = document.activeElement;

		this.overlay = document.createElement('div');
		this.overlay.className = 'onboarding-tour';
		this.overlay.innerHTML = `
			<div class="onboarding-tour-shield" aria-hidden="true"></div>
			<svg class="onboarding-tour-dim" aria-hidden="true" width="100%" height="100%"><path fill-rule="evenodd"></path></svg>
			<div class="onboarding-tour-ring hide" aria-hidden="true"></div>
		`;
		this.dim = this.overlay.querySelector('path') as SVGPathElement;
		this.ring = this.overlay.querySelector('.onboarding-tour-ring') as HTMLElement;

		this.card = document.createElement('div');
		this.card.className = 'onboarding-tour-card';
		this.card.tabIndex = -1;
		this.card.setAttribute('role', 'dialog');
		this.card.setAttribute('aria-labelledby', 'onboarding-tour-card-title');
		this.card.setAttribute('aria-describedby', 'onboarding-tour-card-body');

		config.container.appendChild(this.overlay);
		config.container.appendChild(this.card);
		document.addEventListener('keydown', this.onKeyDown);
		this.frame = requestAnimationFrame(this.track);
		this.enterStep();
	}

	private get index(): number {
		const found = this.steps.findIndex(entry => entry.id === this.current.id);
		return found >= 0 ? found : Math.min(this.current.index, this.steps.length - 1);
	}

	private get step(): TourStep<Context> {
		return this.steps[this.index];
	}

	private get waiting(): boolean {
		return !!this.step.waitFor;
	}

	private get target(): Element | null {
		return this.located?.id === this.step.id ? this.located.element : null;
	}

	/** The page changed what it offers (a result came in): the steps are picked again and the card redrawn. */
	refresh() {
		if (this.ended) return;
		const before = this.step;
		this.steps = applicableSteps(this.config.steps, this.config.context());
		if (this.step !== before) {
			this.enterStep();
		} else {
			this.renderCard();
		}
	}

	/** For a step that waits for a simulation: it moves on once one it saw running is done. */
	setSimulation(state: SimulationState) {
		if (this.ended || this.step.waitFor !== 'simulation') return;
		if (state === 'running') this.sawRun = this.step.id;
		else if (state === 'done' && this.sawRun === this.step.id) this.go(1);
	}

	/** Ends the tour as skipped, as if the player had left it: it puts back what it changed. */
	cancel() {
		this.finish('skipped');
	}

	/** Takes the tour off the page without ending it: nothing it changed is put back. */
	dispose() {
		if (this.ended) return;
		this.ended = true;
		clearTimeout(this.lookTimer);
		clearInterval(this.conditionTimer);
		cancelAnimationFrame(this.frame);
		document.removeEventListener('keydown', this.onKeyDown);
		this.overlay.remove();
		this.card.remove();
		if (this.previousFocus instanceof HTMLElement && this.previousFocus.isConnected) {
			this.previousFocus.focus({ preventScroll: true });
		}
	}

	private finish(outcome: TourOutcome) {
		if (this.ended) return;
		const end: TourEnd = { outcome, stepId: this.step.id, index: this.index, total: this.steps.length };
		this.dispose();
		this.config.onEnd(end);
	}

	private leave() {
		this.finish(cardKindAt(this.steps, this.index) === 'finish' ? 'done' : 'skipped');
	}

	private choose(choice: TourChoice) {
		this.finish('done');
		choice.then?.();
	}

	private go(delta: 1 | -1) {
		// An optional step on the tab already open is passed over at once when the page lacks its part: a run of
		// them would otherwise each wait out its short look.
		const index = this.index;
		const from = this.step;
		if (delta === -1) from.leave?.();
		let to = index + delta;
		while (this.steps[to] && missingHere(this.steps[to], from)) {
			this.passed.add(this.steps[to].id);
			to += delta;
		}
		const next = this.steps[to];
		if (!next) {
			if (delta === 1) this.finish('done');
			return;
		}
		this.current = { id: next.id, index: to, direction: delta };
		this.sawRun = null;
		this.enterStep();
	}

	private passOver() {
		this.passed.add(this.step.id);
		this.go(this.current.direction);
	}

	// Opens what the step needs and finds the part of the page it rings.
	private enterStep() {
		clearTimeout(this.lookTimer);
		clearInterval(this.conditionTimer);
		const step = this.step;
		this.overlay.toggleAttribute('data-waiting', this.waiting);
		this.overlay.toggleAttribute('data-undimmed', !!step.undimmed);
		this.config.prepare?.(step);
		step.enter?.();
		this.renderCard();

		const condition = step.waitFor;
		if (typeof condition === 'function') {
			this.conditionTimer = window.setInterval(() => {
				if (!this.ended && this.step === step && condition()) this.go(1);
			}, CONDITION_POLL_MS);
		}
		if (!step.target) return;

		const selector = step.target;
		const giveUpAt = Math.ceil((step.optional ? OPTIONAL_WAIT_MS : TARGET_WAIT_MS) / TARGET_POLL_MS);
		let tries = 0;
		let pressed = !step.press;
		const look = () => {
			if (this.ended || this.step !== step) return;
			if (!pressed && step.press) {
				const control = document.querySelector<HTMLElement>(step.press);
				control?.click();
				pressed = !!control;
			}
			let element = pressed ? findTarget(selector) : null;
			if (element) {
				bringIntoView(element);
				// Clipped off the page, such as the header's toolbar in a narrow window: there is nothing to ring.
				if (!inViewport(element)) element = null;
			}
			if (element) {
				this.located = { id: step.id, element };
				this.renderCard();
			} else if (++tries > giveUpAt) {
				this.passOver();
			} else {
				this.lookTimer = window.setTimeout(look, TARGET_POLL_MS);
			}
		};
		// After the tab's pane has rendered.
		this.lookTimer = window.setTimeout(look, TARGET_POLL_MS / 2);
	}

	private renderCard() {
		const step = this.step;
		const index = this.index;
		const kind = cardKindAt(this.steps, index);
		const shown = !step.target || !!this.target;
		this.card.classList.toggle('hide', !shown);
		this.lastCard = '';
		if (!shown) return;

		const counted = this.steps.filter(entry => entry === step || !this.passed.has(entry.id));
		const { position, total } = stepCount(counted, counted.indexOf(step));
		const assist = this.waiting ? step.assist : undefined;
		const primary = kind === 'welcome' ? LABELS.start : kind === 'finish' ? LABELS.finish : assist ? assist.label : this.waiting ? LABELS.skipStep : LABELS.next;

		this.card.setAttribute('data-step', step.id);
		this.card.innerHTML = `
			${kind === 'step' ? `
				<div class="onboarding-tour-card-progress">
					<span class="onboarding-tour-card-label">${LABELS.label}</span>
					<span>${position} / ${total}</span>
				</div>
			` : ''}
			<h5 class="onboarding-tour-card-title" id="onboarding-tour-card-title"></h5>
			<div class="onboarding-tour-card-body" id="onboarding-tour-card-body">${step.body}</div>
			${kind === 'step' && total > 0 ? `
				<div class="onboarding-tour-card-bar" aria-hidden="true"><div style="width: ${(position / total) * 100}%"></div></div>
			` : ''}
			<div class="onboarding-tour-card-actions">
				${kind !== 'finish' && !step.choices ? `<button type="button" class="btn btn-link onboarding-tour-skip">${LABELS.skip}</button>` : ''}
				${index > 0 ? `<button type="button" class="btn btn-outline-primary btn-sm onboarding-tour-previous">${LABELS.previous}</button>` : ''}
				${step.choices ? '' : `<button type="button" class="btn btn-primary btn-sm onboarding-tour-next">${primary}</button>`}
			</div>
		`;
		(this.card.querySelector('.onboarding-tour-card-title') as HTMLElement).textContent = step.title;
		const media = this.config.media?.(step);
		if (media) this.card.prepend(media);

		this.card.querySelector('.onboarding-tour-skip')?.addEventListener('click', () => this.leave());
		this.card.querySelector('.onboarding-tour-previous')?.addEventListener('click', () => this.go(-1));
		this.card.querySelector('.onboarding-tour-next')?.addEventListener('click', () => {
			if (kind === 'finish') this.leave();
			else if (assist) assist.run();
			else this.go(1);
		});
		const actions = this.card.querySelector('.onboarding-tour-card-actions') as HTMLElement;
		step.choices?.forEach(choice => {
			const button = document.createElement('button');
			button.type = 'button';
			button.className = `btn btn-sm onboarding-tour-choice ${choice.primary ? 'btn-primary' : 'btn-outline-primary'}`;
			button.textContent = choice.label;
			button.addEventListener('click', () => this.choose(choice));
			actions.appendChild(button);
		});

		this.track();
		// The card takes the focus, not its primary button: a script focus on a button shows its keyboard ring
		// under the mouse. On a step that waits, the page keeps the focus.
		if (!this.waiting) this.card.focus({ preventScroll: true });
	}

	// Follows the ringed element as the page scrolls, resizes or re-renders.
	private readonly track = () => {
		if (this.ended) return;
		cancelAnimationFrame(this.frame);
		this.frame = requestAnimationFrame(this.track);

		const step = this.step;
		let target = this.target;
		if (target && !target.isConnected && step.target) {
			// The pane re-rendered: ring its new copy.
			target = findTarget(step.target);
			this.located = target ? { id: step.id, element: target } : null;
		}
		const view = viewport();
		const box = target && isShown(target) ? target.getBoundingClientRect() : null;
		const ring = box && ringAround(box, view);

		const ringKey = ring ? `${ring.left},${ring.top},${ring.width},${ring.height},${view.width},${view.height}` : `none,${view.width},${view.height}`;
		if (ringKey !== this.lastRing) {
			this.lastRing = ringKey;
			this.dim.setAttribute('d', dimPath(ring, view));
			this.ring.classList.toggle('hide', !ring);
			if (ring) {
				this.ring.style.transform = `translate(${ring.left}px, ${ring.top}px)`;
				this.ring.style.width = `${ring.width}px`;
				this.ring.style.height = `${ring.height}px`;
			}
			this.lastCard = '';
		}

		// On a step where the player works in the page's menus, the card steps aside while one is open: the page
		// sits in a stacking layer of its own, so its menus cannot be lifted over the card.
		this.card.classList.toggle('menu-open', !!step.undimmed && !!this.config.container.querySelector('.dropdown-menu.show'));

		if (this.card.classList.contains('hide')) return;
		const card = { width: this.card.offsetWidth, height: this.card.offsetHeight };
		const cardKey = `${ringKey},${card.width},${card.height}`;
		if (cardKey === this.lastCard) return;
		this.lastCard = cardKey;
		const { left, top } = placeCard(card, step.target ? ring : null, view);
		this.card.style.transform = `translate(${Math.round(left)}px, ${Math.round(top)}px)`;
	};

	private readonly onKeyDown = (event: KeyboardEvent) => {
		if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
		const inCard = event.target instanceof Element && this.card.contains(event.target);
		// A dialog the page opened over the tour (a modal) keeps its own keys, and so does an open menu: Escape
		// closes it, the arrows move in it.
		if (!inCard && document.querySelector('.modal.show, .dropdown-menu.show')) return;

		if (event.key === 'Tab' && !this.waiting) {
			this.trapFocus(event);
			return;
		}
		if (event.shiftKey) return;
		if (event.key === 'Escape') {
			event.preventDefault();
			this.leave();
		} else if (event.key === 'ArrowRight' && !this.waiting && (inCard || !takesArrowKeys(event.target))) {
			event.preventDefault();
			this.go(1);
		} else if (event.key === 'ArrowLeft' && this.index > 0 && (inCard || !takesArrowKeys(event.target))) {
			event.preventDefault();
			this.go(-1);
		}
	};

	// While a card explains, the focus stays in it.
	private trapFocus(event: KeyboardEvent) {
		const buttons = [...this.card.querySelectorAll<HTMLElement>('button')];
		if (!buttons.length) return;
		const first = buttons[0];
		const last = buttons[buttons.length - 1];
		const active = document.activeElement;
		if (!this.card.contains(active)) {
			event.preventDefault();
			(event.shiftKey ? last : first).focus();
		} else if (event.shiftKey && (active === first || active === this.card)) {
			event.preventDefault();
			last.focus();
		} else if (!event.shiftKey && active === last) {
			event.preventDefault();
			first.focus();
		}
	}
}
