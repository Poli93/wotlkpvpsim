import { TypedEvent } from '../../core/typed_event';
import { REPO_NAME } from '../constants/other';
import { DetailedResultsUpdate, SimRun, SimRunData } from '../proto/ui';
import { SimResult } from '../proto_utils/sim_result';
import { SimUI } from '../sim_ui';
import { Component } from './component';
import { AuraMetricsTable } from './detailed_results/aura_metrics';
import { CastMetricsTable } from './detailed_results/cast_metrics';
import { DamageMetricsTable } from './detailed_results/damage_metrics';
import { DamageTakenMetricsTable } from './detailed_results/damage_taken_metrics';
import { DpsHistogram } from './detailed_results/dps_histogram';
import { HealingMetricsTable } from './detailed_results/healing_metrics';
import { LogRunner } from './detailed_results/log_runner';
import { MovementTab } from './detailed_results/movement';
import { PlayerDamageMetricsTable } from './detailed_results/player_damage';
import { ReplayTab } from './detailed_results/replay';
import { ResourceMetricsTable } from './detailed_results/resource_metrics';
import { SimResultData } from './detailed_results/result_component';
import { ResultsFilter } from './detailed_results/results_filter';
import { Timeline } from './detailed_results/timeline';
import { ToplineResults } from './detailed_results/topline_results';
import { RaidSimResultsManager } from './raid_sim_action';

const layoutHTML = `
<div class="dr-root dr-no-results">
	<div class="dr-toolbar">
		<div class="results-filter"></div>
		<div class="tabs-filler"></div>
		<ul class="nav nav-tabs" role="tablist">
			<li class="nav-item dr-tab-tab damage-metrics" role="presentation">
				<a
					class="nav-link active"
					data-bs-toggle="tab"
					data-bs-target="#damageTab"
					type="button"
					role="tab"
					aria-controls="damageTab"
					aria-selected="true"
				>Damage</a>
			</li>
			<li class="nav-item dr-tab-tab healing-metrics" role="presentation">
				<a
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#healingTab"
					type="button"
					role="tab"
					aria-controls="healingTab"
					aria-selected="false"
				>Healing</a>
			</li>
			<li class="nav-item dr-tab-tab threat-metrics" role="presentation">
				<a
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#damageTakenTab"
					type="button"
					role="tab"
					aria-controls="damageTakenTab"
					aria-selected="false"
				>Damage Taken</a>
			</li>
			<li class="nav-item dr-tab-tab" role="presentation">
				<a
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#buffsTab"
					type="button"
					role="tab"
					aria-controls="buffsTab"
					aria-selected="false"
				>Buffs</a>
			</li>
			<li class="nav-item dr-tab-tab" role="presentation">
				<a
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#debuffsTab"
					type="button"
					role="tab"
					aria-controls="debuffsTab"
					aria-selected="false"
				>Debuffs</a>
			</li>
			<li class="nav-item dr-tab-tab" role="presentation">
				<a
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#castsTab"
					type="button"
					role="tab"
					aria-controls="castsTab"
					aria-selected="false"
				>Casts</a>
			</li>
			<li class="nav-item dr-tab-tab" role="presentation">
				<a
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#resourcesTab"
					type="button"
					role="tab"
					aria-controls="resourcesTab"
					aria-selected="false"
				>Resources</a>
			</li>
			<li class="nav-item dr-tab-tab" role="presentation">
				<a
					id="timelineTabTab"
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#timelineTab"
					type="button"
					role="tab"
					aria-controls="timelineTab"
					aria-selected="false"
				>Timeline</a>
			</li>
			<li class="nav-item dr-tab-tab" role="presentation">
				<a
					id="replayTabTab"
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#replayTab"
					type="button"
					role="tab"
					aria-controls="replayTab"
					aria-selected="false"
				>Replay</a>
			</li>
			<li class="nav-item dr-tab-tab" role="presentation">
				<a
					id="movementTabTab"
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#movementTab"
					type="button"
					role="tab"
					aria-controls="movementTab"
					aria-selected="false"
				>Movement</a>
			</li>
			<li class="nav-item dr-tab-tab" role="presentation">
				<a
					id="logTabTab"
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#logTab"
					type="button"
					role="tab"
					aria-controls="logTab"
					aria-selected="false"
				>Log</a>
			</li>
			<li class="nav-item dr-tab-tab sim-history-tab-tab hide" role="presentation">
				<a
					class="nav-link"
					data-bs-toggle="tab"
					data-bs-target="#historyTab"
					type="button"
					role="tab"
					aria-controls="historyTab"
					aria-selected="false"
				>History</a>
			</li>
		</ul>
	</div>
	<div class="tab-content">
		<div id="noResultsTab" class="tab-pane dr-tab-content fade active show">
			Run a simulation to view results
		</div>
		<div id="damageTab" class="tab-pane dr-tab-content damage-content fade active show">
			<div class="dr-row topline-results">
			</div>
			<div class="dr-row all-players-only">
				<div class="player-damage-metrics">
				</div>
			</div>
			<div class="dr-row single-player-only">
				<div class="combined-damage-metrics">
				</div>
			</div>
			<div class="dr-row dps-histogram">
			</div>
		</div>
		<div id="healingTab" class="tab-pane dr-tab-content healing-content fade">
			<div class="dr-row topline-results">
			</div>
			<div class="dr-row single-player-only">
				<div class="healing-spell-metrics">
				</div>
			</div>
			<div class="dr-row hps-histogram">
			</div>
		</div>
		<div id="damageTakenTab" class="tab-pane dr-tab-content damage-taken-content fade">
			<div class="dr-row single-player-only">
				<div class="combined-damage-taken-metrics">
				</div>
			</div>
			<div class="dr-row damage-taken-histogram single-player-only">
			</div>
		</div>
		<div id="buffsTab" class="tab-pane dr-tab-content buffs-content fade">
			<div class="dr-row">
				<div class="buff-aura-metrics">
				</div>
			</div>
		</div>
		<div id="debuffsTab" class="tab-pane dr-tab-content debuffs-content fade">
			<div class="dr-row">
				<div class="debuff-aura-metrics">
				</div>
			</div>
		</div>
		<div id="castsTab" class="tab-pane dr-tab-content casts-content fade">
			<div class="dr-row">
				<div class="cast-metrics">
				</div>
			</div>
		</div>
		<div id="resourcesTab" class="tab-pane dr-tab-content resources-content fade">
			<div class="dr-row">
				<div class="resource-metrics">
				</div>
			</div>
		</div>
		<div id="timelineTab" class="tab-pane dr-tab-content timeline-content fade">
			<div class="dr-row">
				<div class="timeline">
				</div>
			</div>
		</div>
		<div id="replayTab" class="tab-pane dr-tab-content replay-content fade">
			<div class="dr-row">
				<div class="replay">
				</div>
			</div>
		</div>
		<div id="movementTab" class="tab-pane dr-tab-content movement-content fade">
			<div class="dr-row">
				<div class="movement">
				</div>
			</div>
		</div>
		<div id="logTab" class="tab-pane dr-tab-content log-content fade">
			<div class="dr-row">
				<div class="log">
				</div>
			</div>
		</div>
		<div id="historyTab" class="tab-pane dr-tab-content history-content fade">
			<div class="sim-history">
			</div>
		</div>
	</div>
</div>
`;

export abstract class DetailedResults extends Component {
	protected readonly simUI: SimUI | null;
	protected latestRun: SimRunData | null = null;

	private currentSimResult: SimResult | null = null;
	private referenceSimResult: SimResult | null = null;
	private resultsEmitter: TypedEvent<SimResultData | null> = new TypedEvent<SimResultData | null>();
	private resultsFilter: ResultsFilter;

	constructor(parent: HTMLElement, simUI: SimUI | null, cssScheme: string) {
		super(parent, 'detailed-results-manager-root');
		this.rootElem.innerHTML = layoutHTML;
		this.simUI = simUI;

		this.simUI?.sim.settingsChangeEmitter.on(async () => await this.updateSettings());

		// Allow styling the sticky toolbar
		const toolbar = document.querySelector('.dr-toolbar') as HTMLElement;
		new IntersectionObserver(
			([e]) => {
				//console.log(e.intersectionRatio)
				e.target.classList.toggle('stuck', e.intersectionRatio < 1);
			},
			{
				// Intersect with the sim header or top of the separate tab
				rootMargin: this.simUI ? `-${this.simUI.simHeader.rootElem.offsetHeight + 1}px 0px 0px 0px` : '0px',
				threshold: [1],
			},
		).observe(toolbar);

		this.resultsFilter = new ResultsFilter({
			parent: this.rootElem.getElementsByClassName('results-filter')[0] as HTMLElement,
			resultsEmitter: this.resultsEmitter,
		});

		(Array.from(this.rootElem.getElementsByClassName('topline-results')) as Array<HTMLElement>).forEach(toplineResultsDiv => {
			new ToplineResults({ parent: toplineResultsDiv, resultsEmitter: this.resultsEmitter });
		});

		const castMetrics = new CastMetricsTable({
			parent: this.rootElem.getElementsByClassName('cast-metrics')[0] as HTMLElement,
			resultsEmitter: this.resultsEmitter,
		});
		const damageMetrics = new DamageMetricsTable({
			parent: this.rootElem.getElementsByClassName('combined-damage-metrics')[0] as HTMLElement,
			resultsEmitter: this.resultsEmitter,
		});
		const healingMetrics = new HealingMetricsTable({
			parent: this.rootElem.getElementsByClassName('healing-spell-metrics')[0] as HTMLElement,
			resultsEmitter: this.resultsEmitter,
		});
		const resourceMetrics = new ResourceMetricsTable({
			parent: this.rootElem.getElementsByClassName('resource-metrics')[0] as HTMLElement,
			resultsEmitter: this.resultsEmitter,
		});
		const playerDamageMetrics = new PlayerDamageMetricsTable(
			{ parent: this.rootElem.getElementsByClassName('player-damage-metrics')[0] as HTMLElement, resultsEmitter: this.resultsEmitter },
			this.resultsFilter,
		);
		const buffAuraMetrics = new AuraMetricsTable(
			{
				parent: this.rootElem.getElementsByClassName('buff-aura-metrics')[0] as HTMLElement,
				resultsEmitter: this.resultsEmitter,
			},
			false,
		);
		const debuffAuraMetrics = new AuraMetricsTable(
			{
				parent: this.rootElem.getElementsByClassName('debuff-aura-metrics')[0] as HTMLElement,
				resultsEmitter: this.resultsEmitter,
			},
			true,
		);
		const dpsHistogram = new DpsHistogram(
			{
				parent: this.rootElem.getElementsByClassName('dps-histogram')[0] as HTMLElement,
				resultsEmitter: this.resultsEmitter,
			},
			seed => this.requestReplay(seed),
		);

		const damageTakenMetrics = new DamageTakenMetricsTable({
			parent: this.rootElem.getElementsByClassName('combined-damage-taken-metrics')[0] as HTMLElement,
			resultsEmitter: this.resultsEmitter,
		});

		const timeline = new Timeline(
			{
				parent: this.rootElem.getElementsByClassName('timeline')[0] as HTMLElement,
				cssScheme: cssScheme,
				resultsEmitter: this.resultsEmitter,
			},
			time => {
				const replayTabTab = document.getElementById('replayTabTab')!;
				replayTabTab.addEventListener('shown.bs.tab', () => replayTab.playFrom(time), { once: true });
				replayTabTab.click();
			},
		);
		document.getElementById('timelineTabTab')?.addEventListener('click', event => timeline.render());

		const replayTab = new ReplayTab({
			parent: this.rootElem.getElementsByClassName('replay')[0] as HTMLElement,
			resultsEmitter: this.resultsEmitter,
		});

		new MovementTab({
			parent: this.rootElem.getElementsByClassName('movement')[0] as HTMLElement,
			resultsEmitter: this.resultsEmitter,
		});

		const log = new LogRunner({
			parent: this.rootElem.getElementsByClassName('log')[0] as HTMLElement,
			cssScheme: cssScheme,
			resultsEmitter: this.resultsEmitter,
		});

		this.rootElem.classList.add('hide-threat-metrics');
		this.rootElem.classList.add('hide-healing-metrics');

		this.resultsFilter.changeEmitter.on(() => this.updateResults());

		const rootDiv = this.rootElem.getElementsByClassName('dr-root')[0] as HTMLElement;
		this.resultsEmitter.on((eventID, resultData) => {
			if (resultData?.filter.player || resultData?.filter.player === 0) {
				rootDiv.classList.remove('all-players');
				rootDiv.classList.add('single-player');
			} else {
				rootDiv.classList.add('all-players');
				rootDiv.classList.remove('single-player');
			}
		});
	}

	abstract postMessage(update: DetailedResultsUpdate): Promise<void>;

	// Asks the sim page to replay the iteration that ran on seed, or with null to go back to the full run.
	protected abstract requestReplay(seed: bigint | null): void;

	protected async setSimRunData(simRunData: SimRunData) {
		this.latestRun = simRunData;
		await this.postMessage(
			DetailedResultsUpdate.create({
				data: {
					oneofKind: 'runData',
					runData: simRunData,
				},
			}),
		);
	}

	protected async updateSettings() {
		if (!this.simUI) return;
		await this.postMessage(
			DetailedResultsUpdate.create({
				data: {
					oneofKind: 'settings',
					settings: this.simUI.sim.toProto(),
				},
			}),
		);
	}

	// Compares the run on screen with another reference, or with none.
	protected setReference(reference: SimResult | null) {
		this.referenceSimResult = reference;
		this.updateResults(true);
	}

	private updateResults(referenceOnly = false) {
		const eventID = TypedEvent.nextEventID();
		if (this.currentSimResult == null) {
			this.rootElem.querySelector('.dr-root')?.classList.add('dr-no-results');
			this.resultsEmitter.emit(eventID, null);
		} else {
			this.rootElem.querySelector('.dr-root')?.classList.remove('dr-no-results');
			this.resultsEmitter.emit(eventID, {
				eventID: eventID,
				result: this.currentSimResult,
				referenceResult: this.referenceSimResult,
				filter: this.resultsFilter.getFilter(),
				referenceOnly: referenceOnly,
			});
		}
	}

	protected async handleMessage(data: DetailedResultsUpdate) {
		switch (data.data.oneofKind) {
			case 'runData':
				const runData = data.data.runData;
				this.currentSimResult = await SimResult.fromProto(runData.run || SimRun.create());
				this.currentSimResult.replayOf = runData.replayOf ? await SimResult.fromProto(runData.replayOf) : null;
				this.referenceSimResult = runData.referenceRun ? await SimResult.fromProto(runData.referenceRun) : null;
				this.updateResults();
				break;
			case 'settings':
				const settings = data.data.settings;
				if (settings.showDamageMetrics) {
					this.rootElem.classList.remove('hide-damage-metrics');
				} else {
					this.rootElem.classList.add('hide-damage-metrics');
					if (document.getElementById('damageTab')!.classList.contains('active')) {
						document.getElementById('damageTab')!.classList.remove('active', 'show');
						document.getElementById('healingTab')!.classList.add('active', 'show');

						const toolbar = document.getElementsByClassName('dr-toolbar')[0] as HTMLElement;
						(toolbar.getElementsByClassName('damage-metrics')[0] as HTMLElement).children[0]!.classList.remove('active');
						(toolbar.getElementsByClassName('healing-metrics')[0] as HTMLElement).children[0]!.classList.add('active');
					}
				}
				if (settings.showThreatMetrics) {
					this.rootElem.classList.remove('hide-threat-metrics');
				} else {
					this.rootElem.classList.add('hide-threat-metrics');
				}
				if (settings.showHealingMetrics) {
					this.rootElem.classList.remove('hide-healing-metrics');
				} else {
					this.rootElem.classList.add('hide-healing-metrics');
				}
				if (settings.showExperimental) {
					this.rootElem.classList.remove('hide-experimental');
				} else {
					this.rootElem.classList.add('hide-experimental');
				}
				break;
		}
	}
}

export class WindowedDetailedResults extends DetailedResults {
	constructor(parent: HTMLElement) {
		super(parent, null, new URLSearchParams(window.location.search).get('cssScheme') ?? '');

		window.addEventListener('message', async event => await this.handleMessage(DetailedResultsUpdate.fromJson(event.data)));

		this.rootElem.insertAdjacentHTML(
			'beforeend',
			`
			<div class="sim-bg"></div>
		`,
		);
	}

	async postMessage(update: DetailedResultsUpdate): Promise<void> {
		await this.handleMessage(update);
	}

	protected requestReplay(seed: bigint | null) {
		window.opener?.postMessage({ replaySeed: seed == null ? null : seed.toString() }, '*');
	}
}

export class EmbeddedDetailedResults extends DetailedResults {
	private tabWindow: Window | null = null;
	private readonly simResultsManager: RaidSimResultsManager;

	constructor(parent: HTMLElement, simUI: SimUI, simResultsManager: RaidSimResultsManager) {
		super(parent, simUI, simUI.cssScheme);

		const newTabBtn = document.createElement('div');
		newTabBtn.classList.add('detailed-results-controls-div');
		newTabBtn.innerHTML = `
			<button class="detailed-results-new-tab-button btn btn-primary">View in Separate Tab</button>
			<button class="detailed-results-1-iteration-button btn btn-primary">Sim 1 Iteration</button>
		`;

		this.rootElem.prepend(newTabBtn);

		const computedStyles = window.getComputedStyle(this.rootElem);

		const url = new URL(`${window.location.protocol}//${window.location.host}/${REPO_NAME}/detailed_results/index.html`);
		url.searchParams.append('cssClass', simUI.cssClass);

		if (simUI.isIndividualSim()) {
			url.searchParams.append('isIndividualSim', '');
			this.rootElem.classList.add('individual-sim');
		}

		const newTabButton = this.rootElem.querySelector('.detailed-results-new-tab-button') as HTMLButtonElement;
		newTabButton.addEventListener('click', event => {
			if (this.tabWindow == null || this.tabWindow.closed) {
				this.tabWindow = window.open(url.href, 'Detailed Results');
				this.tabWindow!.addEventListener('load', async event => {
					if (this.latestRun) {
						await this.updateSettings();
						await this.setSimRunData(this.latestRun);
					}
				});
			} else {
				this.tabWindow.focus();
			}
		});

		const simButton = this.rootElem.querySelector('.detailed-results-1-iteration-button') as HTMLButtonElement;
		simButton.addEventListener('click', () => {
			(window.opener || window.parent)!.postMessage('runOnce', '*');
		});

		this.simResultsManager = simResultsManager;
		// Replay requests from the separate tab.
		window.addEventListener('message', event => {
			if (this.tabWindow && event.source === this.tabWindow && event.data && typeof event.data === 'object' && 'replaySeed' in event.data) {
				const seed = event.data.replaySeed;
				this.requestReplay(typeof seed === 'string' ? BigInt(seed) : null);
			}
		});

		let shownReference: SimResult | null = null;
		let lastRun: Promise<void> = Promise.resolve();
		const sendRunData = async () => {
			const runData = simResultsManager.getRunData();
			if (runData) {
				shownReference = simResultsManager.getReferenceResult();
				await this.updateSettings();
				await this.setSimRunData(runData);
			}
		};
		simResultsManager.currentChangeEmitter.on(() => {
			lastRun = sendRunData();
		});
		// Setting or removing the reference only changes the comparison, so the run is not sent again.
		simResultsManager.referenceChangeEmitter.on(async () => {
			await lastRun;
			const runData = simResultsManager.getRunData();
			const reference = simResultsManager.getReferenceResult();
			// After a swap the run was already sent with its new reference.
			if (!runData || reference == shownReference) {
				return;
			}
			shownReference = reference;
			this.latestRun = runData;
			if (this.tabWindow && !this.tabWindow.closed) {
				this.tabWindow.postMessage(DetailedResultsUpdate.toJson(DetailedResultsUpdate.create({ data: { oneofKind: 'runData', runData: runData } })), '*');
			}
			this.setReference(reference);
		});
	}

	protected requestReplay(seed: bigint | null) {
		if (seed == null) {
			this.simResultsManager.showFullRun();
		} else {
			this.simResultsManager.replaySeed(seed);
		}
	}

	async postMessage(update: DetailedResultsUpdate) {
		if (this.tabWindow) {
			this.tabWindow.postMessage(DetailedResultsUpdate.toJson(update), '*');
		}
		await this.handleMessage(update);
	}
}
