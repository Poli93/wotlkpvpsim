import { Chart } from 'chart.js';

import { DistributionMetrics as DistributionMetricsProto } from '../../proto/api.js';
import { SimResult } from '../../proto_utils/sim_result.js';
import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';

const IN_STDEV_COLOR = '#1E87F0';
const OUT_STDEV_COLOR = '#FF6961';
const REPLAYED_COLOR = '#FFD166';

// Iteration i of a run uses seed randomSeed + i, and the sim reports a seed for the best and worst
// iteration and for every bar, so each of them can be replayed with its timeline and log.
export class DpsHistogram extends ResultComponent {
	private readonly onReplay: (seed: bigint | null) => void;

	constructor(config: ResultComponentConfig, onReplay: (seed: bigint | null) => void) {
		config.rootCssClass = 'dps-histogram-root';
		super(config);
		this.onReplay = onReplay;
	}

	onSimResult(resultData: SimResultData) {
		this.rootElem.textContent = '';

		// While replaying, keep showing the full run's histogram, with the replayed bar marked.
		const replay = resultData.result.replayOf ? resultData.result : null;
		const fullRun = resultData.result.replayOf ?? resultData.result;
		const damageMetrics = fullRun.getDamageMetrics(resultData.filter);
		const canReplay = fullRun.iterations > 1;

		if (canReplay) {
			this.rootElem.appendChild(this.makeControls(damageMetrics));
		}
		if (replay) {
			this.rootElem.appendChild(this.makeReplayCard(replay, fullRun, resultData));
		}

		const chartContainer = document.createElement('div');
		chartContainer.classList.add('dps-histogram-chart');
		this.rootElem.appendChild(chartContainer);
		// Sized by its container: results often arrive while this tab is hidden (0 x 0).
		const chartCanvas = document.createElement('canvas');
		chartContainer.appendChild(chartCanvas);

		const min = damageMetrics.avg - damageMetrics.stdev;
		const max = damageMetrics.avg + damageMetrics.stdev;
		const replayedBucket = replay ? Math.round(replay.getDamageMetrics(resultData.filter).avg / 10) * 10 : null;
		const vals: Array<number> = [];
		const colors: Array<string> = [];

		const labels = Object.keys(damageMetrics.hist);
		labels.forEach(k => {
			vals.push(damageMetrics.hist[Number(k)]);
			const val = parseInt(k);
			if (val === replayedBucket) {
				colors.push(REPLAYED_COLOR);
			} else if (val > min && val < max) {
				colors.push(IN_STDEV_COLOR);
			} else {
				colors.push(OUT_STDEV_COLOR);
			}
		});

		const bucketSeed = (index: number): bigint | undefined => damageMetrics.histSeeds[Number(labels[index])];

		const ctx = chartCanvas.getContext('2d')!;
		const chart = new Chart(ctx, {
			type: 'bar',
			data: {
				labels: labels,
				datasets: [
					{
						data: vals,
						backgroundColor: colors,
					},
				],
			},
			options: {
				maintainAspectRatio: false,
				onClick: (_event, elements) => {
					const seed = elements.length ? bucketSeed(elements[0].index) : undefined;
					if (canReplay && seed !== undefined) {
						this.onReplay(seed);
					}
				},
				onHover: (_event, elements) => {
					chartCanvas.style.cursor = canReplay && elements.length && bucketSeed(elements[0].index) !== undefined ? 'pointer' : 'default';
				},
				plugins: {
					title: {
						display: true,
						text: 'DPS Histogram',
					},
					legend: {
						display: false,
						labels: {},
					},
					tooltip: {
						callbacks: {
							title: items => `${items[0].label} DPS`,
							label: item => {
								const bucket = Number(labels[item.dataIndex]);
								const count = damageMetrics.hist[bucket];
								const lines = [`${count} ${count == 1 ? 'iteration' : 'iterations'}`];
								const duration = damageMetrics.histDurations[bucket];
								if (duration) {
									lines.push(`Average fight length: ${(duration / count).toFixed(1)} s`);
								}
								return lines;
							},
							footer: items => (canReplay && bucketSeed(items[0].dataIndex) !== undefined ? 'Click to replay one of these iterations' : ''),
						},
					},
				},
				scales: {
					y: {
						beginAtZero: true,
						ticks: {
							display: false,
						},
					},
				},
			},
		});
		this.addOnDisposeCallback(() => chart.destroy());
	}

	private makeControls(damageMetrics: DistributionMetricsProto): HTMLElement {
		const controls = document.createElement('div');
		controls.classList.add('dps-histogram-controls');
		controls.innerHTML = `
			<span class="dps-histogram-hint">Click a bar to replay one of its iterations in the timeline and log.</span>
			<button class="btn btn-sm btn-outline-primary dps-histogram-worst">
				<i class="fas fa-arrow-down me-1"></i>Replay worst (${damageMetrics.min.toFixed(0)})
			</button>
			<button class="btn btn-sm btn-outline-primary dps-histogram-best">
				<i class="fas fa-arrow-up me-1"></i>Replay best (${damageMetrics.max.toFixed(0)})
			</button>
		`;
		controls.querySelector('.dps-histogram-worst')!.addEventListener('click', () => this.onReplay(damageMetrics.minSeed));
		controls.querySelector('.dps-histogram-best')!.addEventListener('click', () => this.onReplay(damageMetrics.maxSeed));
		return controls;
	}

	private makeReplayCard(replay: SimResult, fullRun: SimResult, resultData: SimResultData): HTMLElement {
		const fullMetrics = fullRun.getDamageMetrics(resultData.filter);
		const seed = replay.request.simOptions!.randomSeed;
		const iteration = seed - fullRun.request.simOptions!.randomSeed;
		const dps = replay.getDamageMetrics(resultData.filter).avg;

		let title = 'Replayed iteration';
		if (seed === fullMetrics.maxSeed) {
			title = 'Best iteration';
		} else if (seed === fullMetrics.minSeed) {
			title = 'Worst iteration';
		}

		const card = document.createElement('div');
		card.classList.add('dps-histogram-replay');
		card.innerHTML = `
			<div class="dps-histogram-replay-header">
				<div>
					<div class="dps-histogram-replay-title">${title}: ${dps.toFixed(0)} DPS</div>
					<div class="dps-histogram-replay-subtitle">
						Iteration ${(iteration + 1n).toString()} of ${fullRun.iterations} · seed ${seed.toString()} · the timeline, log and tables now show this iteration
					</div>
				</div>
				<div class="dps-histogram-replay-buttons">
					<button class="btn btn-sm btn-outline-primary dps-histogram-copy-seed"><i class="fas fa-copy me-1"></i>Copy seed</button>
					<button class="btn btn-sm btn-primary dps-histogram-back"><i class="fas fa-arrow-left me-1"></i>Back to full results</button>
				</div>
			</div>
			<table class="dps-histogram-replay-table">
				<tbody>
					<tr>
						<td>Fight length</td>
						<td>${replay.firstIterationDuration.toFixed(1)} s <span class="dps-histogram-replay-avg">(avg ${fullRun.duration.toFixed(1)} s)</span></td>
					</tr>
				</tbody>
			</table>
		`;

		const copyButton = card.querySelector('.dps-histogram-copy-seed') as HTMLButtonElement;
		copyButton.addEventListener('click', async () => {
			await navigator.clipboard.writeText(seed.toString());
			copyButton.innerHTML = '<i class="fas fa-check me-1"></i>Copied';
		});
		card.querySelector('.dps-histogram-back')!.addEventListener('click', () => this.onReplay(null));
		return card;
	}
}
