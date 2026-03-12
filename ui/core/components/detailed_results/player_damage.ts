import { UnitMetrics, SimResult, SimResultFilter } from '../../proto_utils/sim_result.js';
import { maxIndex } from '../../utils.js';
import { formatDeltaTextElem } from '../../utils.js';

import { ColumnSortType, MetricsTable } from './metrics_table.js';
import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';
import { ResultsFilter } from './results_filter.js';
import { SourceChart } from './source_chart.js';
import tippy from 'tippy.js';

export class PlayerDamageMetricsTable extends MetricsTable<UnitMetrics> {
	private readonly resultsFilter: ResultsFilter;

	// Cached values from most recent result.
	private raidDps: number;
	private maxDps: number;

	constructor(config: ResultComponentConfig, resultsFilter: ResultsFilter) {
		config.rootCssClass = 'player-damage-metrics-root';
		
		// Capture the latest result data in a closure so we can access it inside super()
		let lastSimResult: SimResultData | null = null;
		config.resultsEmitter.on((eventID, resultData) => {
			lastSimResult = resultData;
		});

		// Helper to render the base value and the diff span
		const renderDiffCell = (player: UnitMetrics, cellElem: HTMLElement, getValue: (m: UnitMetrics) => number, precision: number) => {
			const val = getValue(player);
			cellElem.textContent = val.toFixed(precision);

			if (lastSimResult && lastSimResult.referenceResult) {
				const refPlayers = lastSimResult.referenceResult.getPlayers(lastSimResult.filter);
				const refPlayer = refPlayers.find(p => p.unitIndex === player.unitIndex);
				if (refPlayer) {
					const refVal = getValue(refPlayer);
					if (val !== refVal) {
						const deltaSpan = document.createElement('span');
						formatDeltaTextElem(deltaSpan, refVal, val, precision, false, false, false);
						deltaSpan.style.marginLeft = '4px';
						deltaSpan.style.fontSize = '0.9em'; // Keeps the diff visually distinct
						cellElem.appendChild(deltaSpan);
					}
				}
			}
		};
		
		super(config, [
			MetricsTable.playerNameCellConfig(),
			{
				name: 'Amount',
				tooltip: 'Player Damage / Raid Damage',
				headerCellClass: 'amount-header-cell',
				fillCell: (player: UnitMetrics, cellElem: HTMLElement, rowElem: HTMLElement) => {
					cellElem.classList.add('amount-cell');

					let chart: HTMLElement | null = null;
					const makeChart = () => {
						const chartContainer = document.createElement('div');
						rowElem.appendChild(chartContainer);
						const sourceChart = new SourceChart(chartContainer, player.actions);
						return chartContainer;
					};

					tippy(rowElem, {
						content: 'Loading...',
						placement: 'bottom',
						ignoreAttributes: true,
						onShow(instance: any) {
							if (!chart) {
								chart = makeChart();
								instance.setContent(chart);
							}
						},
					});

					cellElem.innerHTML = `
						<div class="player-damage-percent">
							<span>${(player.dps.avg / this.raidDps * 100).toFixed(2)}%</span>
						</div>
						<div class="player-damage-bar-container">
							<div class="player-damage-bar bg-${player.classColor}" style="width:${player.dps.avg / this.maxDps * 100}%"></div>
						</div>
						<div class="player-damage-total">
							<span>${(player.totalDamage / 1000).toFixed(1)}k</span>
						</div>
					`;
				},
			},
			{
				name: 'DPS',
				tooltip: 'Damage / Encounter Duration',
				sort: ColumnSortType.Descending,
				getValue: (metric: UnitMetrics) => metric.dps.avg,
				//getDisplayString: (metric: UnitMetrics) => metric.dps.avg.toFixed(1),
				fillCell: (metric: UnitMetrics, cellElem: HTMLElement, rowElem: HTMLElement) => {
					renderDiffCell(metric, cellElem, m => m.dps.avg, 1);
				},
			},
		]);
		this.resultsFilter = resultsFilter;
		this.raidDps = 0;
		this.maxDps = 0;
	}

	customizeRowElem(player: UnitMetrics, rowElem: HTMLElement) {
		rowElem.classList.add('player-damage-row');
		rowElem.addEventListener('click', event => {
			this.resultsFilter.setPlayer(this.getLastSimResult().eventID, player.unitIndex);
		});
	}

	getGroupedMetrics(resultData: SimResultData): Array<Array<UnitMetrics>> {
		const players = resultData.result.getPlayers(resultData.filter);

		this.raidDps = resultData.result.raidMetrics.dps.avg;
		const maxDpsIndex = maxIndex(players.map(player => player.dps.avg))!;
		this.maxDps = players[maxDpsIndex].dps.avg;

		return players.map(player => [player]);
	}
}
