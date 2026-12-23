import ApexCharts from 'apexcharts';
import { Tooltip } from 'bootstrap';
// eslint-disable-next-line @typescript-eslint/no-unused-vars
import { element, fragment } from 'tsx-vanilla';

import { ResourceType } from '../../proto/api.js';
import { OtherAction } from '../../proto/common.js';
import { ActionId, resourceTypeToIcon } from '../../proto_utils/action_id.js';
import { AuraUptimeLog, CastLog, DpsLog, ResourceChangedLogGroup, SimLog, ThreatLogGroup } from '../../proto_utils/logs_parser.js';
import { resourceColors, resourceNames } from '../../proto_utils/names.js';
import { UnitMetrics } from '../../proto_utils/sim_result.js';
import { orderedResourceTypes } from '../../proto_utils/utils.js';
import { TypedEvent } from '../../typed_event.js';
import { bucket, htmlDecode, maxIndex, stringComparator } from '../../utils.js';
import { actionColors } from './color_settings.js';
import { fmtTime } from './replay.js';
import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';

type TooltipHandler = (dataPointIndex: number) => string;

const dpsColor = '#ed5653';
const manaColor = '#2E93fA';
const threatColor = '#b56d07';

// Brighter colors for buff bands that are not major cooldowns, so they stay
// readable over the dark chart background.
const buffBandColors = ['#2e93fa', '#66da26', '#e91e63', '#ff9800', '#00e5ff', '#ffeb3b', '#ab47bc', '#8bc34a', '#f06292', '#4db6ac'];

const auraBandsStorageKey = '__timeline_aura_bands__';

const seriesStorageKey = '__timeline_series__';

// Resources drawn as faint dashed lines on the single player DPS chart, each
// against its own hidden 0..max axis. Health and runes are left out: health
// stays full for DPS specs, and rune counts would bury the chart. No Focus:
// only pets use it, and the timeline only shows players.
const traceResourceTypes: Array<ResourceType> = [
	ResourceType.ResourceTypeEnergy,
	ResourceType.ResourceTypeRage,
	ResourceType.ResourceTypeComboPoints,
	ResourceType.ResourceTypeRunicPower,
];

// DPS chart toolbar steps, the same as WoWSims Forever's.
const chartZoomStep = 1.2;
const chartPanStepPx = 60;
const chartMinRange = 0.5; // Seconds.

// The most a mouse can move while pressed for it to be a click and not a drag, in pixels.
const maxClickMove = 4;
// The room a "Watch from" button takes above and beside the click.
const watchButtonHeight = 34;
const watchButtonWidth = 170;

// One entry in the buff legend under the DPS chart: every uptime window of
// one aura, drawn as a shaded band when enabled.
interface AuraBand {
	key: string;
	actionId: ActionId;
	logs: Array<AuraUptimeLog>;
	isCooldown: boolean;
	color: string;
	uptime: number; // Fraction of the fight.
}

function generatedBandColor(index: number): string {
	return `hsl(${Math.round((index * 137.508) % 360)}, 70%, 55%)`;
}

export class Timeline extends ResultComponent {
	private readonly dpsResourcesPlotElem: HTMLElement;
	private dpsResourcesPlot: any;

	private readonly rotationPlotElem: HTMLElement;
	private readonly rotationLabels: HTMLElement;
	private readonly rotationTimeline: HTMLElement;
	private readonly rotationHiddenIdsContainer: HTMLElement;
	private readonly chartPicker: HTMLSelectElement;

	private resultData: SimResultData | null;
	private rendered: boolean;

	private hiddenIds: Array<ActionId>;
	private hiddenIdsChangeEmitter;

	private readonly auraLegendElem: HTMLElement;
	private auraBands: Array<AuraBand>;
	private auraBandsUnit: UnitMetrics | null;
	// Explicit show/hide choices by aura key; auras without one fall back to
	// "shown if it is a major cooldown", or to hidden after Clear. Kept in
	// localStorage across sims.
	private auraBandChoices: Record<string, boolean>;
	private auraBandsCleared: boolean;

	private readonly chartToolbar: HTMLElement;
	private chartDuration: number;

	// Legend show/hide choices for the single player DPS chart's lines, by
	// series name. Unset means shown, except Threat. Kept in localStorage.
	private seriesChoices: Record<string, boolean>;

	// The line at the clicked moment, with the button that opens it in the Replay tab.
	private watchMarker: HTMLElement | null = null;
	private readonly onWatch: (time: number) => void;

	constructor(config: ResultComponentConfig, onWatch: (time: number) => void) {
		config.rootCssClass = 'timeline-root';
		super(config);
		this.onWatch = onWatch;
		this.resultData = null;
		this.rendered = false;
		this.hiddenIds = [];
		this.hiddenIdsChangeEmitter = new TypedEvent<void>();
		this.auraBands = [];
		this.auraBandsUnit = null;
		this.auraBandChoices = {};
		this.auraBandsCleared = false;
		this.chartDuration = 1;
		this.seriesChoices = {};
		this.loadAuraBandSettings();
		this.loadSeriesChoices();

		this.rootElem.appendChild(
			<div className="timeline-disclaimer">
				<div className="d-flex flex-column">
					<p>
						<i className="warning fa fa-exclamation-triangle fa-xl me-2"></i>
						Timeline data visualizes only 1 sim iteration.
					</p>
					<p>
						Note: You can move the timeline by holding <kbd>Shift</kbd> while scrolling, or by clicking and dragging. Click a moment to watch it in the
						Replay tab.
					</p>
				</div>
				<div className="timeline-chart-toolbar btn-group hide" attributes={{ role: 'group' }}></div>
				<select className="timeline-chart-picker form-select">
					<option className="rotation-option" value="rotation">
						Rotation
					</option>
					<option className="dps-option" value="dps">
						DPS
					</option>
					<option className="threat-option" value="threat">
						Threat
					</option>
				</select>
			</div>,
		);
		this.rootElem.appendChild(
			<div className="timeline-plots-container">
				<div className="timeline-plot dps-resources-plot hide"></div>
				<div className="timeline-plot rotation-plot">
					<div className="rotation-container">
						<div className="rotation-labels"></div>
						<div className="rotation-timeline" draggable={true}></div>
					</div>
					<div className="rotation-hidden-ids"></div>
				</div>
			</div>,
		);
		// Outside the plots container: ApexCharts sizes the chart to that
		// container's height, so a legend inside it would be drawn over.
		this.rootElem.appendChild(<div className="timeline-aura-legend hide"></div>);

		this.chartToolbar = this.rootElem.getElementsByClassName('timeline-chart-toolbar')[0] as HTMLElement;
		const toolbarButtons: Array<{ label: string; icon: string; run: () => void }> = [
			{ label: 'Reset zoom', icon: 'fa-arrows-rotate', run: () => this.setChartRange(0, this.chartDuration) },
			{ label: 'Zoom out', icon: 'fa-magnifying-glass-minus', run: () => this.zoomChartBy(1 / chartZoomStep) },
			{ label: 'Zoom in', icon: 'fa-magnifying-glass-plus', run: () => this.zoomChartBy(chartZoomStep) },
			{ label: 'Pan left', icon: 'fa-chevron-left', run: () => this.panChartBy(-chartPanStepPx) },
			{ label: 'Pan right', icon: 'fa-chevron-right', run: () => this.panChartBy(chartPanStepPx) },
		];
		toolbarButtons.forEach(button => {
			const elem = (
				<button type="button" className="btn btn-sm btn-outline-primary" title={button.label} attributes={{ 'aria-label': button.label }}>
					<i className={`fas ${button.icon}`}></i>
				</button>
			) as HTMLButtonElement;
			elem.addEventListener('click', button.run);
			this.chartToolbar.appendChild(elem);
		});

		this.chartPicker = this.rootElem.getElementsByClassName('timeline-chart-picker')[0] as HTMLSelectElement;
		this.chartPicker.addEventListener('change', () => {
			this.chartToolbar.classList.toggle('hide', this.chartPicker.value == 'rotation');
			if (this.chartPicker.value == 'rotation') {
				this.dpsResourcesPlotElem.classList.add('hide');
				this.rotationPlotElem.classList.remove('hide');
			} else {
				this.dpsResourcesPlotElem.classList.remove('hide');
				this.rotationPlotElem.classList.add('hide');
			}
			this.updatePlot();
		});

		this.auraLegendElem = this.rootElem.getElementsByClassName('timeline-aura-legend')[0] as HTMLElement;
		this.dpsResourcesPlotElem = this.rootElem.getElementsByClassName('dps-resources-plot')[0] as HTMLElement;
		this.dpsResourcesPlot = new ApexCharts(this.dpsResourcesPlotElem, {
			chart: {
				animations: {
					enabled: false,
				},
				background: 'transparent',
				foreColor: 'white',
				height: '100%',
				id: 'dpsResources',
				type: 'line',
				zoom: {
					enabled: true,
					allowMouseWheelZoom: false,
				},
			},
			series: [], // Set dynamically
			xaxis: {
				type: 'numeric',
				title: {
					text: 'Time (s)',
				},
			},
			noData: {
				text: 'Waiting for data...',
			},
			stroke: {
				width: 2,
				curve: 'straight',
			},
		});

		this.rotationPlotElem = this.rootElem.getElementsByClassName('rotation-plot')[0] as HTMLElement;
		this.rotationLabels = this.rootElem.getElementsByClassName('rotation-labels')[0] as HTMLElement;
		this.rotationTimeline = this.rootElem.getElementsByClassName('rotation-timeline')[0] as HTMLElement;
		this.rotationHiddenIdsContainer = this.rootElem.getElementsByClassName('rotation-hidden-ids')[0] as HTMLElement;

		let isMouseDown = false;
		let startX = 0;
		let scrollLeft = 0;
		this.rotationTimeline.ondragstart = event => {
			event.preventDefault();
		};
		this.rotationTimeline.onmousedown = event => {
			isMouseDown = true;
			startX = event.pageX - this.rotationTimeline.offsetLeft;
			scrollLeft = this.rotationTimeline.scrollLeft;
		};
		this.rotationTimeline.onmouseleave = () => {
			isMouseDown = false;
			this.rotationTimeline.classList.remove('active');
		};
		this.rotationTimeline.onmouseup = () => {
			isMouseDown = false;
			this.rotationTimeline.classList.remove('active');
		};
		this.rotationTimeline.onmousemove = e => {
			if (!isMouseDown) return;
			e.preventDefault();
			const x = e.pageX - this.rotationTimeline.offsetLeft;
			const walk = (x - startX) * 3; //scroll-fast
			this.rotationTimeline.scrollLeft = scrollLeft - walk;
		};

		this.addWatchClicks(this.rotationTimeline, event => {
			const x = event.clientX - this.rotationTimeline.getBoundingClientRect().left + this.rotationTimeline.scrollLeft;
			return { x, time: x / this.timeToPxValue(1) };
		});
		this.addWatchClicks(this.dpsResourcesPlotElem, event => {
			const globals = this.dpsResourcesPlot?.w?.globals;
			if (!globals?.gridWidth) return null;
			const x = event.clientX - this.dpsResourcesPlotElem.getBoundingClientRect().left;
			const part = (x - globals.translateX) / globals.gridWidth;
			const [min, max] = this.getChartRange();
			return part < 0 || part > 1 ? null : { x, time: min + part * (max - min) };
		});
	}

	// Has a click on `plot` mark that moment. `momentAt` gives its time, and its place from the plot's left edge.
	private addWatchClicks(plot: HTMLElement, momentAt: (event: MouseEvent) => { x: number; time: number } | null) {
		plot.classList.add('timeline-watchable');
		let downX = 0;
		let downY = 0;
		// Captured, as the chart keeps its mouse events to itself.
		plot.addEventListener(
			'mousedown',
			event => {
				downX = event.pageX;
				downY = event.pageY;
				if (!this.watchMarker?.contains(event.target as Node)) this.removeWatchMarker();
			},
			true,
		);
		plot.addEventListener(
			'click',
			event => {
				if (this.watchMarker?.contains(event.target as Node)) return;
				if (Math.abs(event.pageX - downX) > maxClickMove || Math.abs(event.pageY - downY) > maxClickMove) return;
				// The Replay tab shows one player at a time.
				if (this.resultData?.result.getPlayers(this.resultData.filter).length != 1) return;
				const moment = momentAt(event);
				if (!moment || moment.time > this.chartDuration) return;
				this.showWatchMarker(plot, moment.x, event.clientY - plot.getBoundingClientRect().top, moment.time);
			},
			true,
		);
	}

	private showWatchMarker(plot: HTMLElement, x: number, y: number, time: number) {
		this.removeWatchMarker();
		const button = (
			<button type="button" className="btn btn-sm btn-primary timeline-watch-button" style={{ top: `${Math.max(0, y - watchButtonHeight)}px` }}>
				<i className="fas fa-play me-1"></i>
				{`Watch from ${fmtTime(time)}`}
			</button>
		) as HTMLElement;
		button.addEventListener('click', () => this.onWatch(time));
		this.watchMarker = (
			<div className="timeline-watch" style={{ left: `${x}px` }}>
				{button}
			</div>
		) as HTMLElement;
		// On the line's left side when there is no room on its right.
		this.watchMarker.classList.toggle('timeline-watch-left', x - plot.scrollLeft + watchButtonWidth > plot.clientWidth);
		plot.appendChild(this.watchMarker);
	}

	private removeWatchMarker() {
		this.watchMarker?.remove();
		this.watchMarker = null;
	}

	onSimResult(resultData: SimResultData) {
		this.resultData = resultData;

		if (this.rendered) {
			this.updatePlot();
		}
	}

	private updatePlot() {
		if (this.resultData == null) {
			return;
		}

		this.removeWatchMarker();
		const duration = this.resultData!.result.result.firstIterationDuration || 1;
		this.chartDuration = duration;
		const options: any = {
			series: [],
			colors: [],
			// The single player chart sets one per series, see addSeriesStrokes().
			stroke: {
				curve: 'straight',
				width: 2,
				dashArray: 0,
			},
			xaxis: {
				// Numeric, not ApexCharts' default category axis: zoomX() on a
				// category axis turns a range starting below 1 into data point
				// indices.
				type: 'numeric',
				min: 0,
				max: duration,
				tickAmount: 10,
				decimalsInFloat: 1,
				labels: {
					show: true,
				},
				title: {
					text: 'Time (s)',
				},
			},
			yaxis: [],
			chart: {
				events: {
					beforeResetZoom: () => {
						return {
							xaxis: {
								min: 0,
								max: duration,
							},
						};
					},
				},
				toolbar: {
					show: false,
				},
			},
		};

		let tooltipHandlers: Array<TooltipHandler | null> = [];
		options.tooltip = {
			enabled: true,
			custom: (data: { series: any; seriesIndex: number; dataPointIndex: number; w: any }) => {
				if (tooltipHandlers[data.seriesIndex]) {
					return tooltipHandlers[data.seriesIndex]!(data.dataPointIndex);
				} else {
					throw new Error('No tooltip handler for series ' + data.seriesIndex);
				}
			},
		};

		const players = this.resultData!.result.getPlayers(this.resultData!.filter);
		if (players.length == 1) {
			const player = players[0];

			const rotationOption = this.rootElem.getElementsByClassName('rotation-option')[0] as HTMLElement;
			rotationOption.classList.remove('hide');
			const threatOption = this.rootElem.getElementsByClassName('threat-option')[0] as HTMLElement;
			threatOption.classList.add('hide');

			try {
				this.updateRotationChart(player, duration);
			} catch (e) {
				console.log('Failed to update rotation chart: ', e);
			}

			const dpsData = this.addDpsSeries(player, options, '');
			this.addDpsYAxis(dpsData.maxDps, options);
			tooltipHandlers.push(dpsData.tooltipHandler);
			const threatHandler = this.addThreatSeries(player, options, '');
			if (threatHandler) {
				// Its own axis, or it would be scaled against the last axis given.
				this.addThreatYAxis(player.maxThreat, options, true);
			}
			tooltipHandlers.push(threatHandler);
			tooltipHandlers.push(this.addManaSeries(player, options));
			tooltipHandlers.push(...this.addResourceTraceSeries(player, options));
			tooltipHandlers = tooltipHandlers.filter(handler => handler != null);
			this.addSeriesStrokes(options);
			options.chart.events.legendClick = (chart: any, seriesIndex: number) => {
				const name = chart.w.config.series[seriesIndex]?.name;
				if (name) {
					// Called before the toggle: a collapsed series is about to show.
					this.seriesChoices[name] = chart.w.globals.collapsedSeriesIndices.includes(seriesIndex);
					this.saveSeriesChoices();
				}
			};

			this.auraBands = this.buildAuraBands(player, duration);
			this.auraBandsUnit = player;
			options.annotations = this.buildAnnotations(player);
			this.renderAuraLegend();
			this.auraLegendElem.classList.toggle('hide', this.chartPicker.value == 'rotation');
		} else {
			this.auraBands = [];
			this.auraBandsUnit = null;
			this.auraLegendElem.classList.add('hide');

			if (this.chartPicker.value == 'rotation') {
				this.chartPicker.value = 'dps';
				return;
			}
			const rotationOption = this.rootElem.getElementsByClassName('rotation-option')[0] as HTMLElement;
			rotationOption.classList.add('hide');
			const threatOption = this.rootElem.getElementsByClassName('threat-option')[0] as HTMLElement;
			threatOption.classList.remove('hide');

			this.clearRotationChart();

			if (this.chartPicker.value == 'dps') {
				options.chart.events.legendClick = undefined;
				let maxDps = 0;
				players.forEach(player => {
					const dpsData = this.addDpsSeries(player, options, `var(--bs-${player.classColor}`);
					maxDps = Math.max(maxDps, dpsData.maxDps);
					tooltipHandlers.push(dpsData.tooltipHandler);
				});
				this.addDpsYAxis(maxDps, options);
			} else {
				// threat
				let maxThreat = 0;
				options.chart.events.legendClick = undefined;
				players.forEach(player => {
					tooltipHandlers.push(this.addThreatSeries(player, options, player.classColor));
					maxThreat = Math.max(maxThreat, player.maxThreat);
				});
				this.addThreatYAxis(maxThreat, options);
			}
		}

		this.chartToolbar.classList.toggle('hide', this.chartPicker.value == 'rotation');
		const updated = this.dpsResourcesPlot.updateOptions(options);
		if (players.length == 1) {
			Promise.resolve(updated).then(() => this.applySeriesChoices(options.series.map((series: any) => series.name)));
		}
	}

	private loadSeriesChoices() {
		try {
			const saved = JSON.parse(window.localStorage.getItem(seriesStorageKey) || '{}');
			if (saved && typeof saved == 'object') {
				this.seriesChoices = saved;
			}
		} catch (e) {
			console.warn('Failed to load timeline series settings: ', e);
		}
	}

	private saveSeriesChoices() {
		try {
			window.localStorage.setItem(seriesStorageKey, JSON.stringify(this.seriesChoices));
		} catch (e) {
			console.warn('Failed to save timeline series settings: ', e);
		}
	}

	private isSeriesShown(name: string): boolean {
		return this.seriesChoices[name] ?? name != 'Threat';
	}

	// A result that arrives while the timeline is hidden (another results tab is open) draws no
	// series, and ApexCharts' showSeries/hideSeries throw on a series it hasn't drawn. Opening the
	// timeline tab calls render(), which applies the choices again.
	private applySeriesChoices(names: Array<string>) {
		names.forEach(name => {
			// The selector ApexCharts uses to find the series (Series.getSeriesByName).
			const elemName = name.replace(/[` ~!@#$%^&*()|+\=?;:'",.<>{}[\]\\/]/g, 'x');
			if (!this.dpsResourcesPlotElem.querySelector(`.apexcharts-inner .apexcharts-series[seriesName='${elemName}']`)) {
				return;
			}
			if (this.isSeriesShown(name)) {
				this.dpsResourcesPlot.showSeries(name);
			} else {
				this.dpsResourcesPlot.hideSeries(name);
			}
		});
	}

	// DPS, Threat and Mana keep the solid line; resource traces are thin and
	// dashed so they read as context behind the DPS line, as in WoWSims Forever.
	private addSeriesStrokes(options: any) {
		const isTrace = (series: any) => series.isResourceTrace === true;
		options.stroke = {
			curve: 'straight',
			width: options.series.map((series: any) => (isTrace(series) ? 1 : 2)),
			dashArray: options.series.map((series: any) => (isTrace(series) ? 4 : 0)),
		};
	}

	// Returns one tooltip handler per series added.
	private addResourceTraceSeries(unit: UnitMetrics, options: any): Array<TooltipHandler> {
		const handlers: Array<TooltipHandler> = [];
		traceResourceTypes.forEach(resourceType => {
			const logs = unit.groupedResourceLogs[resourceType].filter(log => log.timestamp >= 0);
			const maxValue = logs.reduce((max, log) => Math.max(max, log.valueBefore, log.valueAfter), 0);
			if (logs.length == 0 || maxValue <= 0) {
				return;
			}
			const name = resourceNames.get(resourceType)!;

			options.colors.push(resourceColors.get(resourceType));
			options.series.push({
				name,
				type: 'line',
				isResourceTrace: true,
				data: logs.map(log => {
					return {
						x: log.timestamp,
						y: log.valueAfter,
					};
				}),
			});
			// Hidden: an energy bar and a combo point count share no scale.
			options.yaxis.push({
				seriesName: name,
				show: false,
				min: 0,
				max: maxValue,
			});

			handlers.push((dataPointIndex: number) => this.resourceTooltip(logs[dataPointIndex], maxValue, false));
		});
		return handlers;
	}

	// The x range the DPS chart shows now, zoomed or not.
	private getChartRange(): [number, number] {
		const globals = this.dpsResourcesPlot?.w?.globals;
		const min = typeof globals?.minX == 'number' ? globals.minX : 0;
		const max = typeof globals?.maxX == 'number' ? globals.maxX : this.chartDuration;
		return [min, max];
	}

	// Clamped to the fight, keeping at least chartMinRange seconds on screen.
	private setChartRange(min: number, max: number) {
		this.removeWatchMarker();
		const width = Math.min(Math.max(max - min, chartMinRange), this.chartDuration);
		const start = Math.min(Math.max(min, 0), this.chartDuration - width);
		this.dpsResourcesPlot.zoomX(start, start + width);
	}

	private zoomChartBy(factor: number) {
		const [min, max] = this.getChartRange();
		const center = (min + max) / 2;
		const width = (max - min) / factor;
		this.setChartRange(center - width / 2, center + width / 2);
	}

	private panChartBy(deltaPx: number) {
		const [min, max] = this.getChartRange();
		const gridWidth = this.dpsResourcesPlot?.w?.globals?.gridWidth;
		if (!gridWidth) {
			return;
		}
		const seconds = (deltaPx * (max - min)) / gridWidth;
		this.setChartRange(min + seconds, max + seconds);
	}

	private addDpsYAxis(maxDps: number, options: any) {
		const dpsAxisMax = Math.ceil(maxDps / 100) * 100;
		options.yaxis.push({
			color: dpsColor,
			seriesName: 'DPS',
			min: 0,
			max: dpsAxisMax,
			tickAmount: 10,
			decimalsInFloat: 0,
			title: {
				text: 'DPS',
				style: {
					color: dpsColor,
				},
			},
			axisBorder: {
				show: true,
				color: dpsColor,
			},
			axisTicks: {
				color: dpsColor,
			},
			labels: {
				minWidth: 30,
				style: {
					colors: [dpsColor],
				},
			},
		});
	}

	private addThreatYAxis(maxThreat: number, options: any, opposite = false) {
		const axisMax = Math.max(10000, Math.ceil(maxThreat / 10000) * 10000);
		options.yaxis.push({
			color: threatColor,
			seriesName: 'Threat',
			opposite,
			min: 0,
			max: axisMax,
			tickAmount: 10,
			decimalsInFloat: 0,
			title: {
				text: 'Threat',
				style: {
					color: threatColor,
				},
			},
			axisBorder: {
				show: true,
				color: threatColor,
			},
			axisTicks: {
				color: threatColor,
			},
			labels: {
				minWidth: 30,
				style: {
					colors: [threatColor],
				},
			},
		});
	}

	// Returns a function for drawing the tooltip, or null if no series was added.
	private addDpsSeries(unit: UnitMetrics, options: any, colorOverride: string): { maxDps: number; tooltipHandler: TooltipHandler } {
		const dpsLogs = unit.dpsLogs.filter(log => log.timestamp >= 0);

		options.colors.push(colorOverride || dpsColor);
		options.series.push({
			name: 'DPS',
			type: 'line',
			data: dpsLogs.map(log => {
				return {
					x: log.timestamp,
					y: log.dps,
				};
			}),
		});

		return {
			maxDps: dpsLogs[maxIndex(dpsLogs.map(l => l.dps))!].dps,
			tooltipHandler: (dataPointIndex: number) => {
				const log = dpsLogs[dataPointIndex];
				return this.dpsTooltip(log, true, unit, colorOverride);
			},
		};
	}

	// Returns a function for drawing the tooltip, or null if no series was added.
	private addManaSeries(unit: UnitMetrics, options: any): TooltipHandler | null {
		const manaLogs = unit.groupedResourceLogs[ResourceType.ResourceTypeMana].filter(log => log.timestamp >= 0);
		if (manaLogs.length == 0) {
			return null;
		}
		const maxMana = manaLogs[0].valueBefore;

		options.colors.push(manaColor);
		options.series.push({
			name: 'Mana',
			type: 'line',
			data: manaLogs.map(log => {
				return {
					x: log.timestamp,
					y: log.valueAfter,
				};
			}),
		});
		options.yaxis.push({
			seriesName: 'Mana',
			opposite: true, // Appear on right side
			min: 0,
			max: maxMana,
			tickAmount: 10,
			title: {
				text: 'Mana',
				style: {
					color: manaColor,
				},
			},
			axisBorder: {
				show: true,
				color: manaColor,
			},
			axisTicks: {
				color: manaColor,
			},
			labels: {
				minWidth: 30,
				style: {
					colors: [manaColor],
				},
				formatter: (val: string) => {
					const v = parseFloat(val);
					return `${v.toFixed(0)} (${((v / maxMana) * 100).toFixed(0)}%)`;
				},
			},
		} as any);

		return (dataPointIndex: number) => {
			const log = manaLogs[dataPointIndex];
			return this.resourceTooltip(log, maxMana, true);
		};
	}

	// Returns a function for drawing the tooltip, or null if no series was added.
	private addThreatSeries(unit: UnitMetrics, options: any, colorOverride: string): TooltipHandler | null {
		const threatLogs = unit.threatLogs.filter(log => log.timestamp >= 0);
		if (threatLogs.length == 0) {
			return null;
		}
		options.colors.push(colorOverride || threatColor);
		options.series.push({
			name: 'Threat',
			type: 'line',
			data: threatLogs.map(log => {
				return {
					x: log.timestamp,
					y: log.threatAfter,
				};
			}),
		});

		return (dataPointIndex: number) => {
			const log = threatLogs[dataPointIndex];
			return this.threatTooltip(log, true, unit, colorOverride);
		};
	}

	private loadAuraBandSettings() {
		try {
			const saved = JSON.parse(window.localStorage.getItem(auraBandsStorageKey) || '{}');
			if (saved && typeof saved.choices == 'object') {
				this.auraBandChoices = saved.choices;
			}
			this.auraBandsCleared = !!saved?.cleared;
		} catch (e) {
			console.warn('Failed to load timeline buff band settings: ', e);
		}
	}

	private saveAuraBandSettings() {
		try {
			window.localStorage.setItem(auraBandsStorageKey, JSON.stringify({ choices: this.auraBandChoices, cleared: this.auraBandsCleared }));
		} catch (e) {
			console.warn('Failed to save timeline buff band settings: ', e);
		}
	}

	private isAuraBandShown(band: AuraBand): boolean {
		return this.auraBandChoices[band.key] ?? (band.isCooldown && !this.auraBandsCleared);
	}

	// Groups the unit's aura uptimes into one band per aura. Major cooldown
	// auras come first and keep the colors they always had (sorted by name);
	// auras that are up the whole fight (or almost never) are left out, such a
	// band shows nothing.
	private buildAuraBands(unit: UnitMetrics, duration: number): Array<AuraBand> {
		const cooldownKeys = new Set(unit.majorCooldownAuraUptimeLogs.map(log => log.actionId!.toString()));

		const logsByKey = new Map<string, Array<AuraUptimeLog>>();
		unit.auraUptimeLogs.forEach(log => {
			const key = log.actionId!.toString();
			if (!logsByKey.has(key)) {
				logsByKey.set(key, []);
			}
			logsByKey.get(key)!.push(log);
		});

		const bands: Array<Omit<AuraBand, 'color'>> = [];
		logsByKey.forEach((logs, key) => {
			const isCooldown = cooldownKeys.has(key);
			const upSeconds = logs.reduce((sum, log) => sum + Math.max(0, Math.min(log.fadedAt, duration) - Math.max(log.gainedAt, 0)), 0);
			const uptime = Math.min(1, upSeconds / duration);
			if (!isCooldown && (uptime < 0.005 || uptime >= 0.999)) {
				return;
			}
			bands.push({ key, actionId: logs[0].actionId!, logs, isCooldown, uptime });
		});

		const byName = (a: Omit<AuraBand, 'color'>, b: Omit<AuraBand, 'color'>) => stringComparator(a.actionId.name, b.actionId.name);
		const cooldowns = bands.filter(band => band.isCooldown).sort(byName);
		const buffs = bands.filter(band => !band.isCooldown).sort(byName);
		return [
			...cooldowns.map((band, i) => ({ ...band, color: actionColors[i] ?? generatedBandColor(i) })),
			...buffs.map((band, i) => ({ ...band, color: buffBandColors[i] ?? generatedBandColor(i) })),
		];
	}

	private buildAnnotations(unit: UnitMetrics): any {
		const mcdLogs = unit.majorCooldownLogs;

		// Figure out how much to vertically offset cooldown icons, for cooldowns
		// used very close to each other. This is so the icons don't overlap.
		const MAX_ALLOWED_DIST = 10;
		const cooldownIconOffsets = mcdLogs.map(
			(mcdLog, mcdIdx) => mcdLogs.filter((cdLog, cdIdx) => cdIdx < mcdIdx && cdLog.timestamp > mcdLog.timestamp - MAX_ALLOWED_DIST).length,
		);

		return {
			position: 'back',
			xaxis: this.auraBands
				.filter(band => this.isAuraBandShown(band))
				.flatMap(band =>
					band.logs.map(log => {
						return {
							x: log.gainedAt,
							x2: log.fadedAt,
							fillColor: band.color,
						};
					}),
				),
			points: mcdLogs.map((log, i) => {
				return {
					x: log.timestamp,
					y: 0,
					image: {
						path: log.actionId!.iconUrl,
						width: 20,
						height: 20,
						offsetY: cooldownIconOffsets[i] * -25,
					},
				};
			}),
		};
	}

	private toggleAuraBand(band: AuraBand) {
		this.auraBandChoices[band.key] = !this.isAuraBandShown(band);
		this.saveAuraBandSettings();
		this.renderAuraLegend();
		this.redrawAuraBands();
	}

	// Reset (cleared = false): back to cooldowns only. Clear (cleared = true):
	// nothing shown, including auras of later sims until picked.
	private resetAuraBands(cleared: boolean) {
		this.auraBandChoices = {};
		this.auraBandsCleared = cleared;
		this.saveAuraBandSettings();
		this.renderAuraLegend();
		this.redrawAuraBands();
	}

	// Only the annotations change, so the zoom stays where it is. The redraw
	// also re-measures the chart, which matters when the legend grew or shrank.
	private redrawAuraBands() {
		if (this.auraBandsUnit) {
			this.dpsResourcesPlot.updateOptions({ annotations: this.buildAnnotations(this.auraBandsUnit) }, false, false);
		}
	}

	private renderAuraLegend() {
		this.auraLegendElem.innerText = '';
		if (this.auraBands.length == 0) {
			return;
		}

		// Different auras can share a name (e.g. Tricks of the Trade's application
		// and threat transfer auras); add the id to tell those apart.
		const nameCounts = new Map<string, number>();
		this.auraBands.forEach(band => nameCounts.set(band.actionId.name, (nameCounts.get(band.actionId.name) || 0) + 1));
		const bandLabel = (band: AuraBand) => {
			const name = band.actionId.name || band.key;
			if ((nameCounts.get(band.actionId.name) || 0) < 2) {
				return name;
			}
			const id = band.actionId.spellId || band.actionId.itemId || band.actionId.otherId;
			return `${name} (${id})`;
		};

		const makeChip = (band: AuraBand) => {
			const shown = this.isAuraBandShown(band);
			const chip = (
				<button
					type="button"
					className={`timeline-aura-chip ${shown ? 'active' : ''}`}
					title={`${shown ? 'Hide' : 'Show'} ${bandLabel(band)} on the chart`}>
					<span className="timeline-aura-swatch" style={{ backgroundColor: band.color }}></span>
					<img className="timeline-aura-icon" src={band.actionId.iconUrl} />
					<span className="timeline-aura-name">{bandLabel(band)}</span>
					<span className="timeline-aura-uptime">{`${Math.round(band.uptime * 100)}%`}</span>
				</button>
			) as HTMLButtonElement;
			chip.addEventListener('click', () => this.toggleAuraBand(band));
			return chip;
		};

		const cooldowns = this.auraBands.filter(band => band.isCooldown);
		const buffs = this.auraBands.filter(band => !band.isCooldown);

		const resetButton = (
			<button type="button" className="btn btn-link btn-sm timeline-aura-action" title="Show only the cooldown bands">
				Reset to default
			</button>
		) as HTMLButtonElement;
		resetButton.addEventListener('click', () => this.resetAuraBands(false));
		const clearButton = (
			<button type="button" className="btn btn-link btn-sm timeline-aura-action" title="Hide every band">
				Clear
			</button>
		) as HTMLButtonElement;
		clearButton.addEventListener('click', () => this.resetAuraBands(true));

		this.auraLegendElem.appendChild(
			<div className="timeline-aura-legend-header">
				<span className="timeline-aura-legend-title">Buff bands</span>
				<span className="timeline-aura-legend-hint">Click a buff to show or hide its band. The % is its uptime in this iteration.</span>
				<span className="timeline-aura-actions">
					{resetButton}
					{clearButton}
				</span>
			</div>,
		);
		if (cooldowns.length > 0) {
			this.auraLegendElem.appendChild(
				<div className="timeline-aura-group">
					<span className="timeline-aura-group-label">Cooldowns</span>
					{cooldowns.map(makeChip)}
				</div>,
			);
		}
		if (buffs.length > 0) {
			this.auraLegendElem.appendChild(
				<div className="timeline-aura-group">
					<span className="timeline-aura-group-label">Buffs</span>
					{buffs.map(makeChip)}
				</div>,
			);
		}
	}

	private clearRotationChart() {
		this.rotationLabels.innerText = '';
		this.rotationLabels.appendChild(<div className="rotation-label-header"></div>);

		this.rotationTimeline.innerText = '';
		this.rotationTimeline.appendChild(
			<div className="rotation-timeline-header">
				<canvas className="rotation-timeline-canvas"></canvas>
			</div>,
		);
		this.rotationHiddenIdsContainer.innerText = '';
		this.hiddenIdsChangeEmitter = new TypedEvent<void>();
	}

	private updateRotationChart(player: UnitMetrics, duration: number) {
		const targets = this.resultData!.result.getTargets(this.resultData!.filter);
		if (targets.length == 0) {
			return;
		}
		const target = targets[0];

		this.clearRotationChart();

		try {
			this.drawRotationTimeRuler(this.rotationTimeline.getElementsByClassName('rotation-timeline-canvas')[0] as HTMLCanvasElement, duration);
		} catch (e) {
			console.log('Failed to draw rotation: ', e);
		}

		orderedResourceTypes.forEach(resourceType => this.addResourceRow(resourceType, player.groupedResourceLogs[resourceType], duration));

		const buffsById = Object.values(bucket(player.auraUptimeLogs, log => log.actionId!.toString()));
		buffsById.sort((a, b) => stringComparator(a[0].actionId!.name, b[0].actionId!.name));
		const debuffsById = Object.values(bucket(target.auraUptimeLogs, log => log.actionId!.toString()));
		debuffsById.sort((a, b) => stringComparator(a[0].actionId!.name, b[0].actionId!.name));
		const buffsAndDebuffsById = buffsById.concat(debuffsById);

		const playerCastsByAbility = this.getSortedCastsByAbility(player);
		playerCastsByAbility.forEach(castLogs => this.addCastRow(castLogs, buffsAndDebuffsById, duration));

		if (player.pets.length > 0) {
			const playerPets = new Map<string, UnitMetrics>();
			player.pets.forEach(petsLog => {
				const petCastsByAbility = this.getSortedCastsByAbility(petsLog);
				if (petCastsByAbility.length > 0) {
					// Because multiple pets can have the same name and we parse cast logs
					// by pet name each individual pet ends up with all the casts of pets
					// with the same name. Because of this we can just grab the first pet
					// of each name and visualize only that.
					if (!playerPets.has(petsLog.name)) {
						playerPets.set(petsLog.name, petsLog);
					}
				}
			});

			playerPets.forEach(pet => {
				this.addSeparatorRow(duration);
				this.addPetRow(pet.name, duration);
				orderedResourceTypes.forEach(resourceType => this.addResourceRow(resourceType, pet.groupedResourceLogs[resourceType], duration));
				const petCastsByAbility = this.getSortedCastsByAbility(pet);
				petCastsByAbility.forEach(castLogs => this.addCastRow(castLogs, buffsAndDebuffsById, duration));
			});
		}

		// Don't add a row for buffs that were already visualized in a cast row.
		const buffsToShow = buffsById.filter(auraUptimeLogs =>
			playerCastsByAbility.findIndex(casts => casts[0].actionId!.equalsIgnoringTag(auraUptimeLogs[0].actionId!)),
		);
		if (buffsToShow.length > 0) {
			this.addSeparatorRow(duration);
			buffsToShow.forEach(auraUptimeLogs => this.addAuraRow(auraUptimeLogs, duration));
		}

		const targetCastsByAbility = this.getSortedCastsByAbility(target);
		if (targetCastsByAbility.length > 0) {
			this.addSeparatorRow(duration);
			targetCastsByAbility.forEach(castLogs => this.addCastRow(castLogs, buffsAndDebuffsById, duration));
		}

		// Add a row for all debuffs, even those which have already been visualized in a cast row.
		const debuffsToShow = debuffsById;
		if (debuffsToShow.length > 0) {
			this.addSeparatorRow(duration);
			debuffsToShow.forEach(auraUptimeLogs => this.addAuraRow(auraUptimeLogs, duration));
		}
	}

	private getSortedCastsByAbility(player: UnitMetrics): Array<Array<CastLog>> {
		const meleeActionIds = player.getMeleeActions().map(action => action.actionId);
		const spellActionIds = player.getSpellActions().map(action => action.actionId);
		const getActionCategory = (actionId: ActionId): number => {
			const fixedCategory = idToCategoryMap[actionId.anyId()];
			if (fixedCategory != null) {
				return fixedCategory;
			} else if (meleeActionIds.find(meleeActionId => meleeActionId.equals(actionId))) {
				return MELEE_ACTION_CATEGORY;
			} else if (spellActionIds.find(spellActionId => spellActionId.equals(actionId))) {
				return SPELL_ACTION_CATEGORY;
			} else {
				return DEFAULT_ACTION_CATEGORY;
			}
		};

		const castsByAbility = Object.values(
			bucket(player.castLogs, log => {
				if (idsToGroupForRotation.includes(log.actionId!.spellId)) {
					return log.actionId!.toStringIgnoringTag();
				} else {
					return log.actionId!.toString();
				}
			}),
		);

		castsByAbility.sort((a, b) => {
			const categoryA = getActionCategory(a[0].actionId!);
			const categoryB = getActionCategory(b[0].actionId!);
			if (categoryA != categoryB) {
				return categoryA - categoryB;
			} else if (a[0].actionId!.anyId() == b[0].actionId!.anyId()) {
				return a[0].actionId!.tag - b[0].actionId!.tag;
			} else {
				return stringComparator(a[0].actionId!.name, b[0].actionId!.name);
			}
		});

		return castsByAbility;
	}

	private makeLabelElem(actionId: ActionId, isHiddenLabel: boolean): JSX.Element {
		const labelText = idsToGroupForRotation.includes(actionId.spellId) ? actionId.baseName : actionId.name;

		const labelElem = (
			<div className={`rotation-label rotation-row ${isHiddenLabel ? 'rotation-label-hidden' : ''}`}>
				<span className={`fas fa-eye${isHiddenLabel ? '' : '-slash'}`}></span>
				<a className="rotation-label-icon"></a>
				<span className="rotation-label-text">{labelText}</span>
			</div>
		);
		const hideElem = labelElem.getElementsByClassName('fas')[0] as HTMLElement;
		hideElem.addEventListener('click', () => {
			if (isHiddenLabel) {
				const index = this.hiddenIds.findIndex(hiddenId => hiddenId.equals(actionId));
				if (index != -1) {
					this.hiddenIds.splice(index, 1);
				}
			} else {
				this.hiddenIds.push(actionId);
			}
			this.hiddenIdsChangeEmitter.emit(TypedEvent.nextEventID());
		});
		Tooltip.getOrCreateInstance(hideElem, {
			customClass: 'timeline-tooltip',
			html: true,
			placement: 'bottom',
			title: isHiddenLabel ? 'Show Row' : 'Hide Row',
		});
		const updateHidden = () => {
			if (isHiddenLabel == Boolean(this.hiddenIds.find(hiddenId => hiddenId.equals(actionId)))) {
				labelElem.classList.remove('hide');
			} else {
				labelElem.classList.add('hide');
			}
		};
		this.hiddenIdsChangeEmitter.on(updateHidden);
		updateHidden();
		const labelIcon = labelElem.getElementsByClassName('rotation-label-icon')[0] as HTMLAnchorElement;
		actionId.setBackgroundAndHref(labelIcon);
		return labelElem;
	}

	private makeRowElem(actionId: ActionId, duration: number): JSX.Element {
		const rowElem = (
			<div
				className="rotation-timeline-row rotation-row"
				style={{
					width: this.timeToPx(duration),
				}}></div>
		);

		const updateHidden = () => {
			if (this.hiddenIds.find(hiddenId => hiddenId.equals(actionId))) {
				rowElem.classList.add('hide');
			} else {
				rowElem.classList.remove('hide');
			}
		};
		this.hiddenIdsChangeEmitter.on(updateHidden);
		updateHidden();
		return rowElem;
	}

	private addPetRow(petName: string, duration: number) {
		const actionId = ActionId.fromPetName(petName);
		const rowElem = this.makeRowElem(actionId, duration);

		const iconElem = document.createElement('div');
		this.rotationLabels.appendChild(iconElem);

		actionId.fill().then(filledActionId => {
			const labelElem = document.createElement('div');
			labelElem.classList.add('rotation-label', 'rotation-row');
			const labelText = idsToGroupForRotation.includes(filledActionId.spellId) ? filledActionId.baseName : filledActionId.name;
			labelElem.appendChild(<a className="rotation-label-icon"></a>);
			labelElem.appendChild(<span className="rotation-label-text">{labelText}</span>);
			const labelIcon = labelElem.getElementsByClassName('rotation-label-icon')[0] as HTMLAnchorElement;
			filledActionId.setBackgroundAndHref(labelIcon);
			iconElem.appendChild(labelElem);
		});

		this.rotationTimeline.appendChild(rowElem);
	}

	private addSeparatorRow(duration: number) {
		let separatorElem = document.createElement('div');
		separatorElem.classList.add('rotation-timeline-separator');
		this.rotationLabels.appendChild(separatorElem);
		separatorElem = document.createElement('div');
		separatorElem.classList.add('rotation-timeline-separator');
		separatorElem.style.width = this.timeToPx(duration);
		this.rotationTimeline.appendChild(separatorElem);
	}

	private addResourceRow(resourceType: ResourceType, resourceLogs: Array<ResourceChangedLogGroup>, duration: number) {
		if (resourceLogs.length == 0) {
			return;
		}
		const startValue = resourceLogs[0].valueBefore;
		const labelElem = (
			<div className="rotation-label rotation-row">
				<a
					className="rotation-label-icon"
					style={{
						backgroundImage: `url('${resourceTypeToIcon[resourceType]}')`,
					}}></a>
				<span className="rotation-label-text">{resourceNames.get(resourceType)}</span>
			</div>
		);

		this.rotationLabels.appendChild(labelElem);

		const rowElem = (
			<div
				className="rotation-timeline-row rotation-row"
				style={{
					width: this.timeToPx(duration),
				}}></div>
		);

		resourceLogs.forEach((resourceLogGroup, i) => {
			const cNames = resourceNames.get(resourceType)!.toLowerCase().replaceAll(' ', '-');
			const resourceElem = (
				<div
					className={`rotation-timeline-resource series-color ${cNames}`}
					style={{
						left: this.timeToPx(resourceLogGroup.timestamp),
						width: this.timeToPx((resourceLogs[i + 1]?.timestamp || duration) - resourceLogGroup.timestamp),
					}}></div>
			);

			if (percentageResources.includes(resourceType)) {
				resourceElem.textContent = ((resourceLogGroup.valueAfter / startValue) * 100).toFixed(0) + '%';
			} else {
				if (resourceType == ResourceType.ResourceTypeEnergy) {
					const bgElem = document.createElement('div');
					bgElem.classList.add('rotation-timeline-resource-fill');
					bgElem.style.height = ((resourceLogGroup.valueAfter / startValue) * 100).toFixed(0) + '%';
					resourceElem.appendChild(bgElem);
				} else {
					resourceElem.textContent = Math.floor(resourceLogGroup.valueAfter).toFixed(0);
				}
			}
			rowElem.appendChild(resourceElem);

			Tooltip.getOrCreateInstance(resourceElem, {
				html: true,
				placement: 'bottom',
				title: this.resourceTooltipElem(resourceLogGroup, startValue, false),
			});
		});
		this.rotationTimeline.appendChild(rowElem);
	}

	private addCastRow(castLogs: Array<CastLog>, aurasById: Array<Array<AuraUptimeLog>>, duration: number) {
		const actionId = castLogs[0].actionId!;

		this.rotationLabels.appendChild(this.makeLabelElem(actionId, false));
		this.rotationHiddenIdsContainer.appendChild(this.makeLabelElem(actionId, true));

		const rowElem = this.makeRowElem(actionId, duration);
		castLogs.forEach(castLog => {
			const castElem = document.createElement('div');
			castElem.classList.add('rotation-timeline-cast');
			castElem.style.left = this.timeToPx(castLog.timestamp);
			castElem.style.minWidth = this.timeToPx(castLog.castTime + castLog.travelTime);
			rowElem.appendChild(castElem);

			if (castLog.travelTime != 0) {
				const travelTimeElem = document.createElement('div');
				travelTimeElem.classList.add('rotation-timeline-travel-time');
				travelTimeElem.style.left = this.timeToPx(castLog.castTime);
				travelTimeElem.style.minWidth = this.timeToPx(castLog.travelTime);
				castElem.appendChild(travelTimeElem);
			}

			if (castLog.damageDealtLogs.length > 0) {
				const ddl = castLog.damageDealtLogs[0];
				if (ddl.miss || ddl.dodge || ddl.parry) {
					castElem.classList.add('outcome-miss');
				} else if (ddl.glance || ddl.block || ddl.partialResist1_4 || ddl.partialResist2_4 || ddl.partialResist3_4) {
					castElem.classList.add('outcome-partial');
				} else if (ddl.crit) {
					castElem.classList.add('outcome-crit');
				} else {
					castElem.classList.add('outcome-hit');
				}
			}

			const iconElem = document.createElement('a');
			iconElem.classList.add('rotation-timeline-cast-icon');
			actionId.setBackground(iconElem);
			castElem.appendChild(iconElem);
			const travelTimeStr = castLog.travelTime == 0 ? '' : ` + ${castLog.travelTime.toFixed(2)}s travel time`;
			const totalDamage = castLog.totalDamage();

			const tt = (
				<div className="timeline-tooltip">
					<span>
						{castLog.actionId!.name} from {castLog.timestamp.toFixed(2)}s to {(castLog.timestamp + castLog.castTime).toFixed(2)}s (
						{castLog.castTime > 0 && `${castLog.castTime.toFixed(2)}s, `} {castLog.effectiveTime.toFixed(2)}s GCD Time)
						{travelTimeStr.length > 0 && travelTimeStr}
					</span>
					{castLog.damageDealtLogs.length > 0 && (
						<ul className="rotation-timeline-cast-damage-list">
							{castLog.damageDealtLogs.map(ddl => (
								<li>
									<span>
										{ddl.timestamp.toFixed(2)}s - {htmlDecode(ddl.resultString())}
									</span>
									{ddl.source?.isTarget && <span className="threat-metrics"> ({ddl.threat.toFixed(1)} Threat)</span>}
								</li>
							))}
						</ul>
					)}
					{totalDamage > 0 && (
						<span>
							Total: {totalDamage.toFixed(2)} ({(totalDamage / Math.max(castLog.effectiveTime, 1)).toFixed(2)} DPET)
						</span>
					)}
				</div>
			);

			Tooltip.getOrCreateInstance(castElem, {
				html: true,
				placement: 'bottom',
				title: tt.outerHTML,
			});

			castLog.damageDealtLogs
				.filter(ddl => ddl.tick)
				.forEach(ddl => {
					const tickElem = document.createElement('div');
					tickElem.classList.add('rotation-timeline-tick');
					tickElem.style.left = this.timeToPx(ddl.timestamp);
					rowElem.appendChild(tickElem);

					const tt = (
						<div className="timeline-tooltip">
							<span>
								{ddl.timestamp.toFixed(2)}s - {ddl.actionId!.name} {htmlDecode(ddl.resultString())}
							</span>
							{ddl.source?.isTarget && <span className="threat-metrics"> ({ddl.threat.toFixed(1)} Threat)</span>}
						</div>
					);

					Tooltip.getOrCreateInstance(tickElem, {
						html: true,
						placement: 'bottom',
						title: tt.outerHTML,
					});
				});
		});

		// If there are any auras that correspond to this cast, visualize them in the same row.
		aurasById
			.filter(auraUptimeLogs => auraUptimeLogs[0].actionId!.equalsIgnoringTag(actionId))
			.forEach(auraUptimeLogs => this.applyAuraUptimeLogsToRow(auraUptimeLogs, rowElem));

		this.rotationTimeline.appendChild(rowElem);
	}

	private addAuraRow(auraUptimeLogs: Array<AuraUptimeLog>, duration: number) {
		const actionId = auraUptimeLogs[0].actionId!;

		const rowElem = this.makeRowElem(actionId, duration);
		this.rotationLabels.appendChild(this.makeLabelElem(actionId, false));
		this.rotationHiddenIdsContainer.appendChild(this.makeLabelElem(actionId, true));
		this.rotationTimeline.appendChild(rowElem);

		this.applyAuraUptimeLogsToRow(auraUptimeLogs, rowElem);
	}

	private applyAuraUptimeLogsToRow(auraUptimeLogs: Array<AuraUptimeLog>, rowElem: JSX.Element) {
		auraUptimeLogs.forEach(aul => {
			const auraElem = document.createElement('div');
			auraElem.classList.add('rotation-timeline-aura');
			auraElem.style.left = this.timeToPx(aul.gainedAt);
			auraElem.style.minWidth = this.timeToPx(aul.fadedAt === aul.gainedAt ? 0.001 : aul.fadedAt - aul.gainedAt);
			rowElem.appendChild(auraElem);

			const tt = (
				<div className="timeline-tooltip">
					<span>
						{aul.actionId!.name}: {aul.gainedAt.toFixed(2)}s - {aul.fadedAt.toFixed(2)}s
					</span>
				</div>
			);

			Tooltip.getOrCreateInstance(auraElem, {
				html: true,
				placement: 'bottom',
				title: tt.outerHTML,
			});

			aul.stacksChange.forEach((scl, i) => {
				if (scl.timestamp == aul.fadedAt) {
					return;
				}

				const stacksChangeElem = document.createElement('div');
				stacksChangeElem.classList.add('rotation-timeline-stacks-change');
				stacksChangeElem.style.left = this.timeToPx(scl.timestamp - aul.timestamp);
				stacksChangeElem.style.width = this.timeToPx(
					aul.stacksChange[i + 1] ? aul.stacksChange[i + 1].timestamp - scl.timestamp : aul.fadedAt - scl.timestamp,
				);
				stacksChangeElem.textContent = String(scl.newStacks);
				auraElem.appendChild(stacksChangeElem);
			});
		});
	}

	private timeToPxValue(time: number): number {
		return time * 100;
	}
	private timeToPx(time: number): string {
		return this.timeToPxValue(time) + 'px';
	}

	private drawRotationTimeRuler(canvas: HTMLCanvasElement, duration: number) {
		const height = 30;
		canvas.width = this.timeToPxValue(duration);
		canvas.height = height;

		const ctx = canvas.getContext('2d')!;
		ctx.strokeStyle = 'white';

		ctx.font = 'bold 14px SimDefaultFont';
		ctx.fillStyle = 'white';
		ctx.lineWidth = 2;
		ctx.beginPath();

		// Bottom border line
		ctx.moveTo(0, height);
		ctx.lineTo(canvas.width, height);

		// Tick lines
		const numTicks = 1 + Math.floor(duration * 10);
		for (let i = 0; i <= numTicks; i++) {
			const time = i * 0.1;
			let x = this.timeToPxValue(time);
			if (i == 0) {
				ctx.textAlign = 'left';
				x++;
			} else if (i % 10 == 0 && time + 1 > duration) {
				ctx.textAlign = 'right';
				x--;
			} else {
				ctx.textAlign = 'center';
			}

			let lineHeight = 0;
			if (i % 10 == 0) {
				lineHeight = height * 0.5;
				ctx.fillText(time + 's', x, height - height * 0.6);
			} else if (i % 5 == 0) {
				lineHeight = height * 0.25;
			} else {
				lineHeight = height * 0.125;
			}
			ctx.moveTo(x, height);
			ctx.lineTo(x, height - lineHeight);
		}
		ctx.stroke();
	}

	private dpsTooltip(log: DpsLog, includeAuras: boolean, player: UnitMetrics, colorOverride: string): string {
		const showPlayerLabel = colorOverride != '';
		return `
			<div class="timeline-tooltip dps">
				<div class="timeline-tooltip-header">
					${
						showPlayerLabel
							? `
					<img class="timeline-tooltip-icon" src="${player.iconUrl}">
					<span class="" style="color: ${colorOverride}">${player.label}</span><span> - </span>
					`
							: ''
					}
					<span class="bold">${log.timestamp.toFixed(2)}s</span>
				</div>
				<div class="timeline-tooltip-body">
					<ul class="timeline-dps-events">
						${log.damageLogs.map(damageLog => this.tooltipLogItem(damageLog, damageLog.resultString())).join('')}
					</ul>
					<div class="timeline-tooltip-body-row">
						<span class="series-color">DPS: ${log.dps.toFixed(2)}</span>
					</div>
				</div>
				${this.tooltipAurasSection(log)}
			</div>
		`;
	}

	private threatTooltip(log: ThreatLogGroup, includeAuras: boolean, player: UnitMetrics, colorOverride: string): string {
		const showPlayerLabel = colorOverride != '';
		return `<div class="timeline-tooltip threat">
			<div class="timeline-tooltip-header">
				${
					showPlayerLabel
						? `
				<img class="timeline-tooltip-icon" src="${player.iconUrl}">
				<span class="" style="color: ${colorOverride}">${player.label}</span></span> - </span>
				`
						: ''
				}
				<span class="bold">${log.timestamp.toFixed(2)}s</span>
			</div>
			<div class="timeline-tooltip-body">
				<div class="timeline-tooltip-body-row">
					<span class="series-color">Before: ${log.threatBefore.toFixed(1)}</span>
				</div>
				<ul class="timeline-threat-events">
					${log.logs.map(log => this.tooltipLogItem(log, `${log.threat.toFixed(1)} Threat`)).join('')}
				</ul>
				<div class="timeline-tooltip-body-row">
					<span class="series-color">After: ${log.threatAfter.toFixed(1)}</span>
				</div>
			</div>
			${includeAuras ? this.tooltipAurasSection(log) : ''}
		</div>`;
	}

	private resourceTooltipElem(log: ResourceChangedLogGroup, maxValue: number, includeAuras: boolean): JSX.Element {
		const valToDisplayString = percentageResources.includes(log.resourceType)
			? (val: number) => `${val.toFixed(1)} (${((val / maxValue) * 100).toFixed(0)}%)`
			: (val: number) => `${val.toFixed(1)}`;

		return (
			<div className={`timeline-tooltip ${resourceNames.get(log.resourceType)!.toLowerCase().replaceAll(' ', '-')}`}>
				<div className="timeline-tooltip-header">
					<span className="bold">{log.timestamp.toFixed(2)}s</span>
				</div>
				<div className="timeline-tooltip-body">
					<div className="timeline-tooltip-body-row">
						<span className="series-color">Before: {valToDisplayString(log.valueBefore)}</span>
					</div>
					<ul className="timeline-mana-events">
						{log.logs.map(manaChangedLog => this.tooltipLogItemElem(manaChangedLog, manaChangedLog.resultString()))}
					</ul>
					<div className="timeline-tooltip-body-row">
						<span className="series-color">After: {valToDisplayString(log.valueAfter)}</span>
					</div>
				</div>
				{includeAuras && this.tooltipAurasSectionElem(log)}
			</div>
		);
	}

	private resourceTooltip(log: ResourceChangedLogGroup, maxValue: number, includeAuras: boolean): string {
		return this.resourceTooltipElem(log, maxValue, includeAuras).outerHTML;
	}

	private tooltipLogItem(log: SimLog, value: string): string {
		return this.tooltipLogItemElem(log, value).outerHTML;
	}

	private tooltipLogItemElem(log: SimLog, value: string): JSX.Element {
		return (
			<li>
				{log.actionId && log.actionId.iconUrl && <img className="timeline-tooltip-icon" src={log.actionId.iconUrl}></img>}
				{log.actionId && <span>{log.actionId.name}</span>}
				<span className="series-color">{htmlDecode(value)}</span>
			</li>
		);
	}

	private tooltipAurasSection(log: SimLog): string {
		if (log.activeAuras.length == 0) {
			return '';
		}
		return this.tooltipAurasSectionElem(log).outerHTML;
	}

	private tooltipAurasSectionElem(log: SimLog): JSX.Element {
		if (log.activeAuras.length == 0) {
			return <></>;
		}

		return (
			<div className="timeline-tooltip-auras">
				<div className="timeline-tooltip-body-row">
					<span className="bold">Active Auras</span>
				</div>
				<ul className="timeline-active-auras">
					{log.activeAuras.map(auraLog => {
						return (
							<li>
								{auraLog.actionId!.iconUrl && <img className="timeline-tooltip-icon" src={auraLog.actionId!.iconUrl}></img>}
								<span>{auraLog.actionId!.name}</span>
							</li>
						);
					})}
				</ul>
			</div>
		);
	}

	render() {
		setTimeout(() => {
			this.dpsResourcesPlot.render();
			this.rendered = true;
			this.updatePlot();
		}, 300);
	}
}

const MELEE_ACTION_CATEGORY = 1;
const SPELL_ACTION_CATEGORY = 2;
const DEFAULT_ACTION_CATEGORY = 3;

// Hard-coded spell categories for controlling rotation ordering.
const idToCategoryMap: Record<number, number> = {
	[OtherAction.OtherActionAttack]: 0,
	[OtherAction.OtherActionShoot]: 0.5,
	[OtherAction.OtherActionMove]: 0.6,

	// Druid
	[48480]: 0.1, // Maul
	[48564]: MELEE_ACTION_CATEGORY + 0.1, // Mangle (Bear)
	[48568]: MELEE_ACTION_CATEGORY + 0.2, // Lacerate
	[48562]: MELEE_ACTION_CATEGORY + 0.3, // Swipe (Bear)

	[48566]: MELEE_ACTION_CATEGORY + 0.1, // Mangle (Cat)
	[48572]: MELEE_ACTION_CATEGORY + 0.2, // Shred
	[49800]: MELEE_ACTION_CATEGORY + 0.51, // Rip
	[52610]: MELEE_ACTION_CATEGORY + 0.52, // Savage Roar
	[48577]: MELEE_ACTION_CATEGORY + 0.53, // Ferocious Bite

	[48465]: SPELL_ACTION_CATEGORY + 0.1, // Starfire
	[48461]: SPELL_ACTION_CATEGORY + 0.2, // Wrath
	[53201]: SPELL_ACTION_CATEGORY + 0.3, // Starfall
	[48468]: SPELL_ACTION_CATEGORY + 0.4, // Insect Swarm
	[48463]: SPELL_ACTION_CATEGORY + 0.5, // Moonfire

	// Hunter
	[48996]: 0.1, // Raptor Strike
	[53217]: 0.6, // Wild Quiver
	[53209]: MELEE_ACTION_CATEGORY + 0.1, // Chimera Shot
	[53353]: MELEE_ACTION_CATEGORY + 0.11, // Chimera Shot Serpent
	[60053]: MELEE_ACTION_CATEGORY + 0.1, // Explosive Shot
	[49050]: MELEE_ACTION_CATEGORY + 0.2, // Aimed Shot
	[49048]: MELEE_ACTION_CATEGORY + 0.21, // Multi Shot
	[49045]: MELEE_ACTION_CATEGORY + 0.22, // Arcane Shot
	[49052]: MELEE_ACTION_CATEGORY + 0.27, // Steady Shot
	[61006]: MELEE_ACTION_CATEGORY + 0.28, // Kill Shot
	[34490]: MELEE_ACTION_CATEGORY + 0.29, // Silencing Shot
	[49001]: MELEE_ACTION_CATEGORY + 0.3, // Serpent Sting
	[3043]: MELEE_ACTION_CATEGORY + 0.3, // Scorpid Sting
	[53238]: MELEE_ACTION_CATEGORY + 0.31, // Piercing Shots
	[63672]: MELEE_ACTION_CATEGORY + 0.32, // Black Arrow
	[49067]: MELEE_ACTION_CATEGORY + 0.33, // Explosive Trap
	[58434]: MELEE_ACTION_CATEGORY + 0.34, // Volley

	// Paladin
	[35395]: MELEE_ACTION_CATEGORY + 0.1, // Crusader Strike
	[53385]: MELEE_ACTION_CATEGORY + 0.2, // Divine Storm
	[42463]: MELEE_ACTION_CATEGORY + 0.3, // Seal of Vengeance
	[61840]: MELEE_ACTION_CATEGORY + 0.4, // Righteous Vengeance
	[61411]: MELEE_ACTION_CATEGORY + 0.5, // Shield of Righteousness
	[53595]: MELEE_ACTION_CATEGORY + 0.51, // Hammer of Righteousness
	[20182]: MELEE_ACTION_CATEGORY + 0.6, // Reckoning
	[48952]: SPELL_ACTION_CATEGORY + 0.1, // Holy Shield
	[31803]: SPELL_ACTION_CATEGORY + 0.2, // Holy Vengeance
	[48801]: SPELL_ACTION_CATEGORY + 0.3, // Exorcism
	[48819]: SPELL_ACTION_CATEGORY + 0.4, // Consecration
	[53408]: SPELL_ACTION_CATEGORY + 0.51, // Judgement of Wisdom
	[20271]: SPELL_ACTION_CATEGORY + 0.52, // Judgement of Light
	[31804]: SPELL_ACTION_CATEGORY + 0.53, // Judgement of Vengeance
	[20467]: SPELL_ACTION_CATEGORY + 0.54, // Judgement of Command
	[20187]: SPELL_ACTION_CATEGORY + 0.55, // Judgement of Righteousness
	[31878]: SPELL_ACTION_CATEGORY + 0.56, // Judgements of the Wise
	[48817]: SPELL_ACTION_CATEGORY + 0.5, // Holy Wrath
	[48806]: SPELL_ACTION_CATEGORY + 0.6, // Hammer of Wrath
	[54428]: SPELL_ACTION_CATEGORY + 0.7, // Divine Plea
	[66233]: SPELL_ACTION_CATEGORY + 0.8, // Ardent Defender

	// Priest
	[48300]: SPELL_ACTION_CATEGORY + 0.11, // Devouring Plague
	[48125]: SPELL_ACTION_CATEGORY + 0.12, // Shadow Word: Pain
	[48160]: SPELL_ACTION_CATEGORY + 0.13, // Vampiric Touch
	[48135]: SPELL_ACTION_CATEGORY + 0.14, // Holy Fire
	[48123]: SPELL_ACTION_CATEGORY + 0.19, // Smite
	[48127]: SPELL_ACTION_CATEGORY + 0.2, // Mind Blast
	[48158]: SPELL_ACTION_CATEGORY + 0.3, // Shadow Word: Death
	[48156]: SPELL_ACTION_CATEGORY + 0.4, // Mind Flay

	// Rogue
	[6774]: MELEE_ACTION_CATEGORY + 0.1, // Slice and Dice
	[8647]: MELEE_ACTION_CATEGORY + 0.2, // Expose Armor
	[48672]: MELEE_ACTION_CATEGORY + 0.3, // Rupture
	[57993]: MELEE_ACTION_CATEGORY + 0.3, // Envenom
	[48668]: MELEE_ACTION_CATEGORY + 0.4, // Eviscerate
	[48666]: MELEE_ACTION_CATEGORY + 0.5, // Mutilate
	[48665]: MELEE_ACTION_CATEGORY + 0.6, // Mutilate (MH)
	[48664]: MELEE_ACTION_CATEGORY + 0.7, // Mutilate (OH)
	[48638]: MELEE_ACTION_CATEGORY + 0.5, // Sinister Strike
	[51723]: MELEE_ACTION_CATEGORY + 0.8, // Fan of Knives
	[57973]: SPELL_ACTION_CATEGORY + 0.1, // Deadly Poison
	[57968]: SPELL_ACTION_CATEGORY + 0.2, // Instant Poison

	// Shaman
	[58804]: 0.11, // Windfury Weapon
	[58790]: 0.12, // Flametongue Weapon
	[58796]: 0.12, // Frostbrand Weapon
	[17364]: MELEE_ACTION_CATEGORY + 0.1, // Stormstrike
	[60103]: MELEE_ACTION_CATEGORY + 0.2, // Lava Lash
	[49233]: SPELL_ACTION_CATEGORY + 0.21, // Flame Shock
	[49231]: SPELL_ACTION_CATEGORY + 0.22, // Earth Shock
	[49236]: SPELL_ACTION_CATEGORY + 0.23, // Frost Shock
	[60043]: SPELL_ACTION_CATEGORY + 0.31, // Lava Burst
	[49238]: SPELL_ACTION_CATEGORY + 0.32, // Lightning Bolt
	[49271]: SPELL_ACTION_CATEGORY + 0.33, // Chain Lightning
	[61657]: SPELL_ACTION_CATEGORY + 0.41, // Fire Nova
	[58734]: SPELL_ACTION_CATEGORY + 0.42, // Magma Totem
	[58704]: SPELL_ACTION_CATEGORY + 0.43, // Searing Totem
	[49281]: SPELL_ACTION_CATEGORY + 0.51, // Lightning Shield
	[49279]: SPELL_ACTION_CATEGORY + 0.52, // Lightning Shield (Proc)
	[2825]: DEFAULT_ACTION_CATEGORY + 0.1, // Bloodlust

	// Warlock
	[47867]: SPELL_ACTION_CATEGORY + 0.01, // Curse of Doom
	[47864]: SPELL_ACTION_CATEGORY + 0.02, // Curse of Agony
	[47813]: SPELL_ACTION_CATEGORY + 0.1, // Corruption
	[59164]: SPELL_ACTION_CATEGORY + 0.2, // Haunt
	[47843]: SPELL_ACTION_CATEGORY + 0.3, // Unstable Affliction
	[47811]: SPELL_ACTION_CATEGORY + 0.31, // Immolate
	[17962]: SPELL_ACTION_CATEGORY + 0.32, // Conflagrate
	[59172]: SPELL_ACTION_CATEGORY + 0.49, // Chaos Bolt
	[47809]: SPELL_ACTION_CATEGORY + 0.5, // Shadow Bolt
	[47838]: SPELL_ACTION_CATEGORY + 0.51, // Incinerate
	[47825]: SPELL_ACTION_CATEGORY + 0.52, // Soul Fire
	[47855]: SPELL_ACTION_CATEGORY + 0.6, // Drain Soul
	[57946]: SPELL_ACTION_CATEGORY + 0.7, // Life Tap
	[47241]: SPELL_ACTION_CATEGORY + 0.8, // Metamorphosis
	[50589]: SPELL_ACTION_CATEGORY + 0.81, // Immolation Aura
	[47193]: SPELL_ACTION_CATEGORY + 0.82, // Demonic Empowerment

	// Mage
	[42842]: SPELL_ACTION_CATEGORY + 0.01, // Frostbolt
	[47610]: SPELL_ACTION_CATEGORY + 0.02, // Frostfire Bolt
	[42897]: SPELL_ACTION_CATEGORY + 0.02, // Arcane Blast
	[42833]: SPELL_ACTION_CATEGORY + 0.02, // Fireball
	[42859]: SPELL_ACTION_CATEGORY + 0.03, // Scorch
	[42891]: SPELL_ACTION_CATEGORY + 0.1, // Pyroblast
	[42846]: SPELL_ACTION_CATEGORY + 0.1, // Arcane Missiles
	[44572]: SPELL_ACTION_CATEGORY + 0.1, // Deep Freeze
	[44781]: SPELL_ACTION_CATEGORY + 0.2, // Arcane Barrage
	[42914]: SPELL_ACTION_CATEGORY + 0.2, // Ice Lance
	[55360]: SPELL_ACTION_CATEGORY + 0.2, // Living Bomb
	[55362]: SPELL_ACTION_CATEGORY + 0.21, // Living Bomb (Explosion)
	[12654]: SPELL_ACTION_CATEGORY + 0.3, // Ignite
	[12472]: SPELL_ACTION_CATEGORY + 0.4, // Icy Veins
	[11129]: SPELL_ACTION_CATEGORY + 0.4, // Combustion
	[12042]: SPELL_ACTION_CATEGORY + 0.4, // Arcane Power
	[11958]: SPELL_ACTION_CATEGORY + 0.41, // Cold Snap
	[12043]: SPELL_ACTION_CATEGORY + 0.41, // Presence of Mind
	[31687]: SPELL_ACTION_CATEGORY + 0.41, // Water Elemental
	[55342]: SPELL_ACTION_CATEGORY + 0.5, // Mirror Image
	[33312]: SPELL_ACTION_CATEGORY + 0.51, // Mana Gems
	[12051]: SPELL_ACTION_CATEGORY + 0.52, // Evocate
	[44401]: SPELL_ACTION_CATEGORY + 0.6, // Missile Barrage
	[44448]: SPELL_ACTION_CATEGORY + 0.6, // Hot Streak
	[44545]: SPELL_ACTION_CATEGORY + 0.6, // Fingers of Frost
	[44549]: SPELL_ACTION_CATEGORY + 0.61, // Brain Freeze
	[12536]: SPELL_ACTION_CATEGORY + 0.61, // Clearcasting

	// Warrior
	[47520]: 0.1, // Cleave
	[47450]: 0.1, // Heroic Strike
	[47475]: MELEE_ACTION_CATEGORY + 0.05, // Slam
	[23881]: MELEE_ACTION_CATEGORY + 0.1, // Bloodthirst
	[47486]: MELEE_ACTION_CATEGORY + 0.1, // Mortal Strike
	[30356]: MELEE_ACTION_CATEGORY + 0.1, // Shield Slam
	[47498]: MELEE_ACTION_CATEGORY + 0.21, // Devastate
	[47467]: MELEE_ACTION_CATEGORY + 0.22, // Sunder Armor
	[57823]: MELEE_ACTION_CATEGORY + 0.23, // Revenge
	[1680]: MELEE_ACTION_CATEGORY + 0.24, // Whirlwind
	[7384]: MELEE_ACTION_CATEGORY + 0.25, // Overpower
	[47471]: MELEE_ACTION_CATEGORY + 0.42, // Execute
	[12867]: SPELL_ACTION_CATEGORY + 0.51, // Deep Wounds
	[58874]: SPELL_ACTION_CATEGORY + 0.52, // Damage Shield
	[47296]: SPELL_ACTION_CATEGORY + 0.53, // Critical Block
	[46924]: SPELL_ACTION_CATEGORY + 0.61, // Bladestorm
	[2565]: SPELL_ACTION_CATEGORY + 0.62, // Shield Block
	[64382]: SPELL_ACTION_CATEGORY + 0.65, // Shattering Throw
	[71]: DEFAULT_ACTION_CATEGORY + 0.1, // Defensive Stance
	[2457]: DEFAULT_ACTION_CATEGORY + 0.1, // Battle Stance
	[2458]: DEFAULT_ACTION_CATEGORY + 0.1, // Berserker Stance

	// Deathknight
	[51425]: MELEE_ACTION_CATEGORY + 0.05, // Obliterate
	[55268]: MELEE_ACTION_CATEGORY + 0.1, // Frost strike
	[49930]: MELEE_ACTION_CATEGORY + 0.15, // Blood strike
	[50842]: MELEE_ACTION_CATEGORY + 0.2, // Pestilence
	[51411]: MELEE_ACTION_CATEGORY + 0.25, // Howling Blast
	[49895]: MELEE_ACTION_CATEGORY + 0.25, // Death Coil
	[49938]: MELEE_ACTION_CATEGORY + 0.25, // Death and Decay
	[63560]: MELEE_ACTION_CATEGORY + 0.25, // Ghoul Frenzy
	[50536]: MELEE_ACTION_CATEGORY + 0.25, // Unholy Blight
	[57623]: MELEE_ACTION_CATEGORY + 0.25, // HoW
	[59131]: MELEE_ACTION_CATEGORY + 0.3, // Icy touch
	[49921]: MELEE_ACTION_CATEGORY + 0.3, // Plague strike
	[51271]: MELEE_ACTION_CATEGORY + 0.35, // UA
	[45529]: MELEE_ACTION_CATEGORY + 0.35, // BT
	[47568]: MELEE_ACTION_CATEGORY + 0.35, // ERW
	[49206]: MELEE_ACTION_CATEGORY + 0.35, // Summon Gargoyle
	[46584]: MELEE_ACTION_CATEGORY + 0.35, // Raise Dead
	[55095]: MELEE_ACTION_CATEGORY + 0.4, // Frost Fever
	[55078]: MELEE_ACTION_CATEGORY + 0.4, // Blood Plague
	[49655]: MELEE_ACTION_CATEGORY + 0.4, // Wandering Plague
	[50401]: MELEE_ACTION_CATEGORY + 0.5, // Razor Frost
	[51460]: MELEE_ACTION_CATEGORY + 0.5, // Necrosis
	[50463]: MELEE_ACTION_CATEGORY + 0.5, // BCB
	[50689]: DEFAULT_ACTION_CATEGORY + 0.1, // Blood Presence
	[48263]: DEFAULT_ACTION_CATEGORY + 0.1, // Frost Presence
	[48265]: DEFAULT_ACTION_CATEGORY + 0.1, // Unholy Presence

	// Generic
	[53307]: SPELL_ACTION_CATEGORY + 0.931, // Thorns
	[54043]: SPELL_ACTION_CATEGORY + 0.932, // Retribution Aura
	[54758]: SPELL_ACTION_CATEGORY + 0.933, // Hyperspeed Acceleration
	[42641]: SPELL_ACTION_CATEGORY + 0.941, // Sapper
	[40536]: SPELL_ACTION_CATEGORY + 0.942, // Explosive Decoy
	[41119]: SPELL_ACTION_CATEGORY + 0.943, // Saronite Bomb
	[40771]: SPELL_ACTION_CATEGORY + 0.944, // Cobalt Frag Bomb
};

const idsToGroupForRotation: Array<number> = [
	6774, // Slice and Dice
	8647, // Expose Armor
	48668, // Eviscerate
	48672, // Rupture
	51690, // Killing Spree
	57993, // Envenom
];

const percentageResources: Array<ResourceType> = [ResourceType.ResourceTypeHealth, ResourceType.ResourceTypeMana];
