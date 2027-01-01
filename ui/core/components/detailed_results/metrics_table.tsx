import { ActionMetrics, UnitMetrics, SimResult, SimResultFilter } from '../../proto_utils/sim_result.js';
import { ActionId } from '../../proto_utils/action_id.js';
import { EventID, TypedEvent } from '../../typed_event.js';
import { formatDeltaTextElem } from '../../utils.js';

import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';
import tippy from 'tippy.js'
import { element, fragment, ref } from 'tsx-vanilla'

declare var $: any;

export enum ColumnSortType {
	None,
	Ascending,
	Descending,
}

// How a column shows its change against the reference run.
export interface MetricsColumnDiff {
	// Decimals of the change; match the column's own display.
	precision: number,
	// The column shows a percentage, so the change gets a '%' too.
	percent?: boolean,
	// A drop is good (miss %, overheal, wasted gain): color it green.
	lowerIsBetter?: boolean,
	// The column shows only the change, and only while a reference is set (give it
	// columnClass 'metrics-reference-only' to hide it otherwise).
	only?: boolean,
	// A row missing from the reference counts as 0 there (DPS of a new ability), instead of showing nothing.
	missingAsZero?: boolean,
}

export interface MetricsColumnConfig<T> {
	name: string,
	tooltip?: string,
	headerCellClass?: string,
	columnClass?: string,
	sort?: ColumnSortType,

	getValue?: (metric: T) => number,

	// Shows the change against the reference run in front of the value. Needs getValue.
	diff?: MetricsColumnDiff,

	// Either getDisplayString or fillCell must be specified.
	getDisplayString?: (metric: T) => string,
	fillCell?: (metric: T, cellElem: HTMLElement, rowElem: HTMLElement) => void,
};

interface KeyedGroup<T> {
	key: string,
	merged: T,
	rows: Array<{ key: string, metric: T }>,
}

export abstract class MetricsTable<T> extends ResultComponent {
	private readonly columnConfigs: Array<MetricsColumnConfig<T>>;

	protected readonly tableElem: HTMLElement;
	protected readonly bodyElem: HTMLElement;

	readonly onUpdate = new TypedEvent<void>('MetricsTableUpdate');

	// Rows of the reference run by row key; null when no reference is set.
	private referenceMetrics: Map<string, T> | null = null;

	constructor(config: ResultComponentConfig, columnConfigs: Array<MetricsColumnConfig<T>>) {
		super(config);
		this.columnConfigs = columnConfigs;

		this.rootElem.appendChild(
			<table className="metrics-table tablesorter">
				<thead className="metrics-table-header">
					<tr className="metrics-table-header-row"></tr>
				</thead>
				<tbody className="metrics-table-body">
				</tbody>
			</table>
		);

		this.tableElem = this.rootElem.getElementsByClassName('metrics-table')[0] as HTMLTableSectionElement;
		this.bodyElem = this.rootElem.getElementsByClassName('metrics-table-body')[0] as HTMLElement;

		const headerRowElem = this.rootElem.getElementsByClassName('metrics-table-header-row')[0] as HTMLElement;
		this.columnConfigs.forEach(columnConfig => {
			const headerCell = document.createElement('th');
			headerCell.classList.add('metrics-table-header-cell');
			if (columnConfig.headerCellClass) {
				headerCell.classList.add(columnConfig.headerCellClass);
			}
			if (columnConfig.columnClass) {
				headerCell.classList.add(columnConfig.columnClass);
			}
			headerCell.appendChild(<span>{columnConfig.name}</span>);
			if (columnConfig.tooltip) {
				tippy(headerCell, {
					content: columnConfig.tooltip,
					ignoreAttributes: true,
				});
			}
			headerRowElem.appendChild(headerCell);
		});

		const sortList = this.columnConfigs
			.map((config, i) => [i, config.sort == ColumnSortType.Ascending ? 0 : 1])
			.filter(sortData => this.columnConfigs[sortData[0]].sort);
		$(this.tableElem).tablesorter({
			sortList: sortList,
			cssChildRow: 'child-metric',
		});
	}

	protected sortMetrics(metrics: Array<T>) {
		this.columnConfigs.filter(config => config.sort).forEach(config => {
			if (!config.getValue) {
				throw new Error('Can\' apply group sorting without getValue');
			}
			if (config.sort == ColumnSortType.Ascending) {
				metrics.sort((a, b) => config.getValue!(a) - config.getValue!(b));
			} else {
				metrics.sort((a, b) => config.getValue!(b) - config.getValue!(a));
			}
		});
	}

	private addRow(metric: T, key: string): HTMLElement {
		const rowElem = document.createElement('tr');
		this.bodyElem.appendChild(rowElem);
		const refMetric = this.referenceMetrics?.get(key);

		this.columnConfigs.forEach(columnConfig => {
			const cellElem = document.createElement('td');
			if (columnConfig.columnClass) {
				cellElem.classList.add(columnConfig.columnClass);
			}
			if (columnConfig.diff?.only) {
				this.fillChangeCell(cellElem, columnConfig, metric, refMetric);
				rowElem.appendChild(cellElem);
				return;
			}
			if (columnConfig.fillCell) {
				columnConfig.fillCell(metric, cellElem, rowElem);
			} else if (columnConfig.getDisplayString) {
				cellElem.textContent = columnConfig.getDisplayString(metric);
			} else {
				throw new Error('Metrics column config does not provide content function: ' + columnConfig.name);
			}
			if (columnConfig.getValue) {
				// Tablesorter reads this instead of the cell text, so the change in front of the value doesn't break sorting.
				cellElem.dataset.text = String(columnConfig.getValue(metric));
				if (columnConfig.diff && refMetric !== undefined) {
					MetricsTable.prependDiff(cellElem, columnConfig.diff, columnConfig.getValue(refMetric), columnConfig.getValue(metric));
				}
			}
			rowElem.appendChild(cellElem);
		});

		if (this.referenceMetrics && refMetric === undefined) {
			const nameCell = rowElem.firstElementChild as HTMLElement | null;
			const badge = document.createElement('span');
			badge.className = 'metrics-table-new';
			badge.textContent = 'new';
			nameCell?.appendChild(badge);
			tippy(badge, { content: 'Not in the reference run', ignoreAttributes: true });
		}

		this.customizeRowElem(metric, rowElem);
		return rowElem;
	}

	private fillChangeCell(cellElem: HTMLElement, columnConfig: MetricsColumnConfig<T>, metric: T, refMetric: T | undefined) {
		const diff = columnConfig.diff!;
		if (!this.referenceMetrics || !columnConfig.getValue) {
			return;
		}
		const before = refMetric !== undefined ? columnConfig.getValue(refMetric) : diff.missingAsZero ? 0 : NaN;
		const after = columnConfig.getValue(metric);
		if (!isFinite(before) || !isFinite(after)) {
			cellElem.dataset.text = '0';
			return;
		}
		// Rounded like the values the other columns show, so the changes add up the way they read.
		const roundedBefore = Number(before.toFixed(diff.precision));
		const roundedAfter = Number(after.toFixed(diff.precision));
		const delta = roundedAfter - roundedBefore;
		cellElem.dataset.text = String(delta);
		if (Number(delta.toFixed(diff.precision)) == 0) {
			cellElem.textContent = (0).toFixed(diff.precision);
			cellElem.classList.add('metrics-table-change-none');
			return;
		}
		formatDeltaTextElem(cellElem, roundedBefore, roundedAfter, diff.precision, diff.lowerIsBetter, false, false);
		if (diff.percent) {
			cellElem.textContent += '%';
		}
	}

	private static prependDiff(cellElem: HTMLElement, diff: MetricsColumnDiff, before: number, after: number) {
		// Compare the values as displayed, so the change always matches the two shown numbers
		// and a change that rounds away shows nothing instead of [+0.00] or [-0.00].
		before = Number(before.toFixed(diff.precision));
		after = Number(after.toFixed(diff.precision));
		if (!isFinite(before) || !isFinite(after) || before == after) {
			return;
		}
		const diffElem = document.createElement('span');
		diffElem.className = 'metrics-table-diff';
		formatDeltaTextElem(diffElem, before, after, diff.precision, diff.lowerIsBetter, false, false);
		// Non-breaking space keeps the change and the value apart when the table is copied.
		diffElem.textContent = `[${diffElem.textContent}${diff.percent ? '%' : ''}]\u00A0`;
		cellElem.prepend(diffElem);
	}

	// Keys each group so the same row can be found in another run: a parent row by its group,
	// a child row by its group and its own key. A counter splits repeats (two pets with one name,
	// or a healer's buff with one aura per raid member). It follows the order of the sim result,
	// which is the same in every run, so the keys have to be made before the rows are sorted.
	private keyGroups(groups: Array<Array<T>>): Array<KeyedGroup<T>> {
		const numbered = (seen: Map<string, number>, key: string) => {
			const n = seen.get(key) || 0;
			seen.set(key, n + 1);
			return `${key}#${n}`;
		};
		const seenGroups = new Map<string, number>();
		return groups.map(metrics => {
			const merged = this.mergeMetrics(metrics);
			const key = numbered(seenGroups, this.metricKey(merged));
			const seenRows = new Map<string, number>();
			const rows = metrics.map(metric => ({ key: `${key}>${numbered(seenRows, this.metricKey(metric))}`, metric }));
			return { key, merged, rows };
		});
	}

	// Every row of the reference run, keyed like the rows of the current run. Each group
	// registers its merged row even when it has one member, so a parent row still finds its
	// match when the reference had fewer members (only the OH Berserk, say).
	private buildReferenceMetrics(resultData: SimResultData): Map<string, T> | null {
		if (!resultData.referenceResult) {
			return null;
		}
		const refMetrics = new Map<string, T>();
		try {
			const refGroups = this.getGroupedMetrics({ ...resultData, result: resultData.referenceResult, referenceResult: null })
				.filter(group => group.length > 0);
			this.keyGroups(refGroups).forEach(group => {
				refMetrics.set(group.key, group.merged);
				group.rows.forEach(row => refMetrics.set(row.key, row.metric));
			});
		} catch (e) {
			// A reference that doesn't fit the current filter (another raid layout) shows no changes.
			console.warn('Could not read the reference run for the detailed results', e);
			return null;
		}
		return refMetrics;
	}

	private addGroup(group: KeyedGroup<T>) {
		if (group.rows.length == 1 && this.shouldCollapse(group.rows[0].metric)) {
			this.addRow(group.rows[0].metric, group.rows[0].key);
			return;
		}

		// Manually sort because tablesorter doesn't let us apply sorting to child rows.
		const keys = new Map(group.rows.map(row => [row.metric, row.key]));
		const metrics = group.rows.map(row => row.metric);
		this.sortMetrics(metrics);

		const parentRow = this.addRow(group.merged, group.key);
		const childRows = metrics.map(metric => this.addRow(metric, keys.get(metric)!));
		childRows.forEach(childRow => childRow.classList.add('child-metric'));

		let expand = true;
		parentRow.classList.add('parent-metric', 'expand');
		parentRow.addEventListener('click', event => {
			expand = !expand;
			if (expand) {
				childRows.forEach(row => row.classList.remove('hide'));
				parentRow.classList.add('expand');
			} else {
				childRows.forEach(row => row.classList.add('hide'));
				parentRow.classList.remove('expand');
			}
		});
	}

	protected usesReference(): boolean {
		return true;
	}

	onSimResult(resultData: SimResultData) {
		this.bodyElem.textContent = '';
		// Reference first: getGroupedMetrics may cache values for the run it last saw.
		this.referenceMetrics = this.buildReferenceMetrics(resultData);
		this.rootElem.classList.toggle('metrics-has-reference', this.referenceMetrics != null);
		const groupedMetrics = this.getGroupedMetrics(resultData).filter(group => group.length > 0);
		if (groupedMetrics.length == 0) {
			this.rootElem.classList.add('hide');
			this.onUpdate.emit(resultData.eventID);
			return;
		} else {
			this.rootElem.classList.remove('hide');
		}

		this.keyGroups(groupedMetrics).forEach(group => this.addGroup(group));
		$(this.tableElem).trigger('update');
		this.onUpdate.emit(resultData.eventID);
	}

	// Whether a single-element group should have its parent row removed.
	// Override this to add custom behavior.
	protected shouldCollapse(metric: T): boolean {
		return true;
	}

	// Override this to customize rowElem after it has been populated.
	protected customizeRowElem(metric: T, rowElem: HTMLElement) { }

	// Override this to provide custom merge behavior.
	protected mergeMetrics(metrics: Array<T>): T {
		return metrics[0];
	}

	// Names a row so the same row can be found in the reference run. Action, aura and
	// resource rows go by unit and action id (tag included); player rows by unit index.
	protected metricKey(metric: T): string {
		const m = metric as any;
		if (m.actionId instanceof ActionId) {
			const unit = m.unit?.isPet ? m.unit.name : '';
			const type = m.type !== undefined ? `|${m.type}` : '';
			return `${unit}|${m.actionId.toString()}${type}`;
		}
		if (typeof m.unitIndex == 'number') {
			return `unit|${m.unitIndex}`;
		}
		return '';
	}

	// Returns grouped metrics to display.
	abstract getGroupedMetrics(resultData: SimResultData): Array<Array<T>>;

	static nameCellConfig<T>(getData: (metric: T) => { name: string, actionId: ActionId }): MetricsColumnConfig<T> {
		return {
			name: 'Name',
			fillCell: (metric: T, cellElem: HTMLElement, rowElem: HTMLElement) => {
				const data = getData(metric);
				const iconElem = ref<HTMLAnchorElement>();
				cellElem.appendChild(
					<>
						<a ref={iconElem} className="metrics-action-icon"></a>
						<span className="metrics-action-name">{data.name}</span>
						<span className="expand-toggle fa fa-caret-down"></span>
						<span className="expand-toggle fa fa-caret-right"></span>
					</>
				);
				data.actionId.setBackgroundAndHref(iconElem.value!);
			},
		};
	}

	static playerNameCellConfig(): MetricsColumnConfig<UnitMetrics> {
		return {
			name: 'Name',
			fillCell: (player: UnitMetrics, cellElem: HTMLElement, rowElem: HTMLElement) => {
				cellElem.appendChild(
					<>
						<img className="metrics-action-icon" src={player.iconUrl}></img>
						<span className={`metrics-action-name text-${player.classColor}`}>{player.label}</span>
					</>
				);
			},
		};
	}
}
