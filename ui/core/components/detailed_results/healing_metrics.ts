import { ActionMetrics, SimResult, SimResultFilter } from '../../proto_utils/sim_result.js';
import { sum } from '../../utils.js';

import { ColumnSortType, MetricsTable } from './metrics_table.js';
import { MetricsTotalBar } from './metrics_total_bar.js';
import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';

export class HealingMetricsTable extends MetricsTable<ActionMetrics> {
	private maxValue = 0;
	private totalValue = 0;

	constructor(config: ResultComponentConfig) {
		config.rootCssClass = 'healing-metrics-root';

		config.resultsEmitter.on((_, resultData) => {
			const merged = resultData
				? this.getGroupedMetrics(resultData)
						.filter(group => group.length)
						.map(group => this.mergeMetrics(group))
				: [];
			const values = merged.map(metric => metric.healing);
			this.maxValue = values.length ? Math.max(...values) : 0;
			this.totalValue = sum(values);
		});

		super(config, [
			MetricsTable.nameCellConfig((metric: ActionMetrics) => {
				return {
					name: metric.name,
					actionId: metric.actionId,
				};
			}),
			{
				name: 'Healing done',
				tooltip: 'Total Healing Done',
				headerCellClass: 'metrics-table-cell--primary-metric',
				columnClass: 'metrics-table-cell--primary-metric',
				getValue: (metric: ActionMetrics) => metric.healing,
				fillCell: (metric: ActionMetrics, cellElem: HTMLElement) => {
					cellElem.appendChild(
						MetricsTotalBar({
							spellSchool: metric.spellSchool,
							percentage: this.totalValue > 0 ? (metric.healing / this.totalValue) * 100 : 0,
							max: this.maxValue,
							total: metric.healing,
							value: metric.healing,
						}),
					);
				},
			},
			{
				name: 'Casts',
				tooltip: 'Casts',
				getValue: (metric: ActionMetrics) => metric.casts,
				diff: { precision: 1 },
				getDisplayString: (metric: ActionMetrics) => metric.casts.toFixed(1),
			},
			{
				name: 'CPM',
				tooltip: 'Casts / (Encounter Duration / 60 Seconds)',
				getValue: (metric: ActionMetrics) => metric.castsPerMinute,
				diff: { precision: 1 },
				getDisplayString: (metric: ActionMetrics) => metric.castsPerMinute.toFixed(1),
			},
			{
				name: 'Cast Time',
				tooltip: 'Average cast time in seconds',
				getValue: (metric: ActionMetrics) => metric.avgCastTimeMs,
				getDisplayString: (metric: ActionMetrics) => (metric.avgCastTimeMs / 1000).toFixed(2),
			},
			{
				name: 'HPM',
				tooltip: 'Healing / Mana',
				getValue: (metric: ActionMetrics) => metric.hpm,
				diff: { precision: 1 },
				getDisplayString: (metric: ActionMetrics) => metric.hpm.toFixed(1),
			},
			{
				name: 'HPET',
				tooltip: 'Healing / Avg Cast Time',
				getValue: (metric: ActionMetrics) => metric.healingThroughput,
				diff: { precision: 1 },
				getDisplayString: (metric: ActionMetrics) => metric.healingThroughput.toFixed(1),
			},
			{
				name: 'HPS',
				tooltip: 'Healing / Encounter Duration',
				sort: ColumnSortType.Descending,
				getValue: (metric: ActionMetrics) => metric.hps,
				diff: { precision: 1 },
				getDisplayString: (metric: ActionMetrics) => metric.hps.toFixed(1),
			},
			{
				name: 'Overheal',
				tooltip: 'Healer sims: % of the raw healing of this spell that landed on full health, or shielding that absorbed nothing',
				getValue: (metric: ActionMetrics) => metric.overhealPercent,
				diff: { precision: 1, percent: true, lowerIsBetter: true },
				getDisplayString: (metric: ActionMetrics) => metric.overhealPercent.toFixed(1) + '%',
			},
			{
				name: 'Avg Cast',
				tooltip: 'Healing / Casts',
				getValue: (metric: ActionMetrics) => metric.avgCastHealing,
				diff: { precision: 1 },
				getDisplayString: (metric: ActionMetrics) => metric.avgCastHealing.toFixed(1),
			},
			{
				name: 'TPS',
				tooltip: 'Threat / Encounter Duration',
				columnClass: 'threat-metrics',
				getValue: (metric: ActionMetrics) => metric.tps,
				diff: { precision: 1 },
				getDisplayString: (metric: ActionMetrics) => metric.tps.toFixed(1),
			},
			{
				name: 'Avg Cast',
				tooltip: 'Threat / Casts',
				columnClass: 'threat-metrics',
				getValue: (metric: ActionMetrics) => metric.avgCastThreat,
				diff: { precision: 1 },
				getDisplayString: (metric: ActionMetrics) => metric.avgCastThreat.toFixed(1),
			},
			{
				name: 'Crit %',
				tooltip: 'Crits / Hits',
				getValue: (metric: ActionMetrics) => metric.critPercent,
				diff: { precision: 2, percent: true },
				getDisplayString: (metric: ActionMetrics) => metric.critPercent.toFixed(2) + '%',
			},
		]);
	}

	customizeRowElem(action: ActionMetrics, rowElem: HTMLElement) {
		if (action.hitAttempts == 0 && action.hps == 0) {
			rowElem.classList.add('threat-metrics');
		}
	}

	getGroupedMetrics(resultData: SimResultData): Array<Array<ActionMetrics>> {
		const players = resultData.result.getPlayers(resultData.filter);
		if (players.length != 1) {
			return [];
		}
		const player = players[0];

		//const actions = player.getSpellActions().map(action => action.forTarget(resultData.filter));
		const actions = player.getHealingActions();
		const actionGroups = ActionMetrics.groupById(actions);

		return actionGroups;
	}

	mergeMetrics(metrics: Array<ActionMetrics>): ActionMetrics {
		return ActionMetrics.merge(metrics, true, metrics[0].unit?.petActionId || undefined);
	}

	shouldCollapse(metric: ActionMetrics): boolean {
		return !metric.unit?.isPet;
	}
}
