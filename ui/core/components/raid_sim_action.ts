import { Encounter as EncounterProto } from '../proto/common.js';
import { DistributionMetrics as DistributionMetricsProto } from '../proto/api.js';
import { Raid as RaidProto } from '../proto/api.js';
import { RaidSimRequest, RaidSimResult, ProgressMetrics } from '../proto/api.js';
import { SimRunData } from '../proto/ui.js';
import { ActionMetrics, SimResult, SimResultFilter } from '../proto_utils/sim_result.js';
import { SimUI } from '../sim_ui.js';
import { EventID, TypedEvent } from '../typed_event.js';
import { formatDeltaTextElem } from '../utils.js';
import { Tooltip } from 'bootstrap';
import tippy from 'tippy.js';

export function addRaidSimAction(simUI: SimUI): RaidSimResultsManager {
	// While a sim runs, Simulate turns into Stop (like the Forever sims), in the browser and the local app.
	let state: 'idle' | 'running' | 'stopping' = 'idle';
	const setState = (newState: typeof state) => {
		const wasStopping = state == 'stopping';
		state = newState;
		button.classList.toggle('btn-primary', state == 'idle');
		button.classList.toggle('btn-danger', state != 'idle');
		if (state == 'idle') {
			button.textContent = 'Simulate';
		} else {
			button.innerHTML = `<i class="fas fa-times me-1"></i>${state == 'stopping' ? 'Stopping...' : 'Stop'}`;
		}
		// Only undo our own disabling: Suggest Gems disables every action while it runs.
		if (state == 'stopping') {
			button.disabled = true;
		} else if (wasStopping) {
			button.disabled = false;
		}
	};

	const button = simUI.addAction('Simulate', 'dps-action', async () => {
		if (state == 'running') {
			setState('stopping');
			simUI.sim.cancelRaidSim();
			return;
		} else if (state == 'stopping') {
			return;
		}

		setState('running');
		try {
			await simUI.runSim((progress: ProgressMetrics) => {
				resultsManager.setSimProgress(progress);
			});
		} finally {
			setState('idle');
		}
	});

	const resultsManager = new RaidSimResultsManager(simUI);
	simUI.sim.simResultEmitter.on((eventID, simResult) => {
		resultsManager.setSimResult(eventID, simResult);
	});
	return resultsManager;
}

export type ReferenceData = {
	simResult: SimResult,
	settings: any,
	raidProto: RaidProto,
	encounterProto: EncounterProto,
};

export interface ResultMetrics {
	cod: string,
	dps: string,
	dpasp: string,
	dtps: string,
	tmi: string,
	dur: string,
	hps: string,
	tps: string,
	apm: string,
	tto: string,
}

export interface ResultMetricCategories {
	damage: string,
	demo: string,
	healing: string,
	threat: string,
}

export interface ResultsLineArgs {
	average: Number,
	stdev?: Number,
	classes?: string,
	// Informative only, like APM: no "vs reference" line.
	noReference?: boolean,
	// Metric name for the ± explanation on hover. Only for metrics that vary evenly around their average.
	spreadName?: string,
}

export class RaidSimResultsManager {
	static resultMetricCategories: { [ResultMetrics: string]: keyof ResultMetricCategories } = {
		dps: 'damage',
		dpasp: 'demo',
		tps: 'threat',
		dtps: 'threat',
		tmi: 'threat',
		cod: 'threat',
		tto: 'healing',
		hps: 'healing',
	}

	static resultMetricClasses: { [ResultMetrics: string]: string } = {
		cod: 'results-sim-cod',
		dps: 'results-sim-dps',
		dpasp: 'results-sim-dpasp',
		dtps: 'results-sim-dtps',
		tmi: 'results-sim-tmi',
		dur: 'results-sim-dur',
		hps: 'results-sim-hps',
		tps: 'results-sim-tps',
		apm: 'results-sim-apm',
		tto: 'results-sim-tto',
	}

	static metricsClasses: { [ResultMetricCategories: string]: string } = {
		damage: 'damage-metrics',
		demo: 'demo-metrics',
		healing: 'healing-metrics',
		threat: 'threat-metrics',
	}

	readonly currentChangeEmitter: TypedEvent<void> = new TypedEvent<void>();
	readonly referenceChangeEmitter: TypedEvent<void> = new TypedEvent<void>();

	readonly changeEmitter: TypedEvent<void> = new TypedEvent<void>();

	private readonly simUI: SimUI;

	private currentData: ReferenceData | null = null;
	private referenceData: ReferenceData | null = null;

	constructor(simUI: SimUI) {
		this.simUI = simUI;

		[
			this.currentChangeEmitter,
			this.referenceChangeEmitter,
		].forEach(emitter => emitter.on(eventID => this.changeEmitter.emit(eventID)));
	}

	clearReference() {
		if (!this.referenceData) {
			return;
		}
		this.referenceData = null;
		this.referenceChangeEmitter.emit(TypedEvent.nextEventID());
		this.updateReference();
	}

	setSimProgress(progress: ProgressMetrics) {
		this.simUI.resultsViewer.setContent(`
			<div class="results-sim">
				<div class="results-sim-dps damage-metrics">
					<span class="topline-result-avg">${progress.dps.toFixed(2)}</span>
				</div>
				${!this.simUI.isIndividualSim() ? '' : `<div class="results-sim-hps healing-metrics">
					<span class="topline-result-avg">${progress.hps.toFixed(2)}</span>
				</div>`}
				<div class="">
					${progress.presimRunning ? 'presimulations running' : `${progress.completedIterations} / ${progress.totalIterations}<br>iterations complete`}
				</div>
			</div>
		`);
	}

	// Replays the iteration that ran on seed, from the current full run (or the full run the current
	// replay came from), so the detailed results show how that iteration played out.
	async replaySeed(seed: bigint) {
		const current = this.currentData?.simResult;
		const fullRun = current?.replayOf ?? current;
		if (!fullRun) {
			return;
		}
		this.simUI.resultsViewer.setPending();
		try {
			await this.simUI.sim.runRaidSimReplay(TypedEvent.nextEventID(), fullRun, seed);
		} catch (e) {
			this.simUI.resultsViewer.hideAll();
			this.simUI.handleCrash(e);
		}
	}

	// Leaves a replay and shows its full run again.
	showFullRun() {
		const fullRun = this.currentData?.simResult.replayOf;
		if (fullRun) {
			this.setSimResult(TypedEvent.nextEventID(), fullRun);
		}
	}

	setSimResult(eventID: EventID, simResult: SimResult) {
		this.currentData = {
			simResult: simResult,
			settings: {
				'raid': RaidProto.toJson(this.simUI.sim.raid.toProto()),
				'encounter': EncounterProto.toJson(this.simUI.sim.encounter.toProto()),
			},
			raidProto: RaidProto.clone(simResult.request.raid || RaidProto.create()),
			encounterProto: EncounterProto.clone(simResult.request.encounter || EncounterProto.create()),
		};
		this.currentChangeEmitter.emit(eventID);

		const dpsMetrics = simResult.raidMetrics.dps;
		this.simUI.resultsViewer.setContent(`
      <div class="results-sim">
				${RaidSimResultsManager.makeToplineResultsContent(simResult)}
				${simResult.replayOf ? `<div class="results-sim-replay">Replay of one iteration (seed ${simResult.request.simOptions?.randomSeed})</div>` : ''}
				<div class="results-sim-reference">
					<a
						href="javascript:void(0)"
						class="results-sim-set-reference"
						role="button"
					>
						<i class="fa fa-map-pin fa-lg text-${this.simUI.cssScheme} me-2"></i>Save as Reference
					</a>
					<div class="results-sim-reference-bar">
						<a href="javascript:void(0)" class="results-sim-reference-swap me-3" role="button">
							<i class="fas fa-arrows-rotate me-1"></i>Swap
						</a>
						<a href="javascript:void(0)" class="results-sim-reference-delete" role="button">
							<i class="fa fa-times fa-lg me-1"></i>Cancel
						</a>
					</div>
				</div>
				<a href="javascript:void(0)" class="results-open-breakdown" role="button">
					Results<i class="fas fa-arrow-right"></i>
				</a>
      </div>
    `);

		const setResultTooltip = (cssClass: string, tooltip: string) => {
			const resultDivElem = this.simUI.resultsViewer.contentElem.getElementsByClassName(cssClass)[0] as HTMLElement | undefined;
			if (resultDivElem) {
				Tooltip.getOrCreateInstance(resultDivElem, {title: tooltip, html: true, placement: 'right'});
			}
		};
		setResultTooltip('results-sim-dps', 'Damage Per Second');
		RaidSimResultsManager.addSpreadTooltips(this.simUI.resultsViewer.contentElem);
		setResultTooltip('results-sim-dpasp', 'Demonic Pact Average Spell Power');
		setResultTooltip('results-sim-tto', 'Time To OOM');
		setResultTooltip('results-sim-hps', 'Healing+Shielding Per Second. In a healer sim only the healing that landed (up to missing health) and the shielding that absorbed damage; elsewhere including overhealing.');
		setResultTooltip('results-sim-rawhps', 'Raw HPS: all healing and shielding cast, overheal and unused shields included.');
		setResultTooltip('results-sim-overheal', 'Overheal: share of raw healing that landed on full health or shields that absorbed nothing.');
		setResultTooltip('results-sim-deaths', 'Raid deaths per fight: hits that would have killed a raid member (their health stops at 1 instead). Shared with the other healers.');
		setResultTooltip('results-sim-raiddtps', 'Damage the raid takes per second from the incoming damage events, after damage taken reductions, absorbs included.');
		const team = healerTeam(simResult);
		setResultTooltip('results-sim-teamshare', `<p>Your share of the healer team's HPS.</p>${team.map(healer =>
			`<div>${healer.name}: ${healer.hps.toFixed(0)} HPS (${(healer.rawHps > 0 ? (1 - healer.hps / healer.rawHps) * 100 : 0).toFixed(0)}% overheal)</div>`).join('')}`);
		setResultTooltip('results-sim-tps', 'Threat Per Second');
		setResultTooltip('results-sim-apm', 'Actions Per Minute: the spells, abilities and items the rotation uses by hand per minute, plus the walks it starts. Abilities that queue for the next swing, such as Heroic Strike or Maul, count once when pressed. Procs, auto attacks, item swaps, raid cooldowns cast on you (such as Bloodlust or Power Infusion) and pets are not counted.');
		setResultTooltip('results-sim-dtps', 'Damage Taken Per Second');
		setResultTooltip('results-sim-tmi', `
			<p>Theck-Meloree Index (TMI)</p>
			<p>A measure of incoming damage smoothness which combines the benefits of avoidance with effective health.</p>
			<p><b>Lower is better.</b> This represents the % of your HP to expect in a 6-second burst window based on the encounter settings.</p>
		`);
		setResultTooltip('results-sim-cod', `
			<p>Chance of Death</p>
			<p>The percentage of iterations in which the player died, based on incoming damage from the enemies and incoming healing (see the <b>Incoming HPS</b> and <b>Healing Cadence</b> options).</p>
			<p>DTPS alone is not a good measure of tankiness because it is not affected by health and ignores damage spikes. Chance of Death attempts to capture overall tankiness.</p>
		`);

		if (!this.simUI.isIndividualSim()) {
			Array.from(this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-reference-diff-separator')).forEach(e => e.remove());
			Array.from(this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-dpasp')).forEach(e => e.remove());
			Array.from(this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-tto')).forEach(e => e.remove());
			Array.from(this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-hps')).forEach(e => e.remove());
			Array.from(this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-tps')).forEach(e => e.remove());
			Array.from(this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-dtps')).forEach(e => e.remove());
			Array.from(this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-tmi')).forEach(e => e.remove());
			Array.from(this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-cod')).forEach(e => e.remove());
		}

		const simReferenceElem = this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-reference')[0] as HTMLDivElement;
		const simReferenceDiffElem = this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-reference-diff')[0] as HTMLSpanElement;

		const simReferenceSetButton = this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-set-reference')[0] as HTMLSpanElement;
		simReferenceSetButton.addEventListener('click', event => {
			this.referenceData = this.currentData;
			this.referenceChangeEmitter.emit(TypedEvent.nextEventID());
			this.updateReference();
		});
		Tooltip.getOrCreateInstance(simReferenceSetButton, {title: "Use as reference"});

		const simReferenceSwapButton = this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-reference-swap')[0] as HTMLSpanElement;
		simReferenceSwapButton.addEventListener('click', event => {
			TypedEvent.freezeAllAndDo(() => {
				if (this.currentData && this.referenceData) {
					const swapEventID = TypedEvent.nextEventID();
					const tmpData = this.currentData;
					this.currentData = this.referenceData;
					this.referenceData = tmpData;

					this.simUI.sim.raid.fromProto(swapEventID, this.currentData.raidProto);
					this.simUI.sim.encounter.fromProto(swapEventID, this.currentData.encounterProto);
					this.setSimResult(swapEventID, this.currentData.simResult);

					this.referenceChangeEmitter.emit(swapEventID);
					this.updateReference();
				}
			});
		});
		tippy(simReferenceSwapButton, {
			'content': 'Swap reference with current',
			ignoreAttributes: true,
		});

		const simReferenceDeleteButton = this.simUI.resultsViewer.contentElem.getElementsByClassName('results-sim-reference-delete')[0] as HTMLSpanElement;
		simReferenceDeleteButton.addEventListener('click', event => this.clearReference());
		tippy(simReferenceDeleteButton, {
			'content': 'Remove reference',
			ignoreAttributes: true,
		});

		this.simUI.resultsViewer.contentElem.querySelector('.results-open-breakdown')!.addEventListener('click', () =>
			this.simUI.rootElem.querySelector<HTMLElement>('.sim-tabs .nav-link[data-bs-target="#detailed-results-tab-tab"]')?.click(),
		);

		this.updateReference();
	}

	private updateReference() {
		if (!this.referenceData || !this.currentData) {
			// Remove references
			this.simUI.resultsViewer.contentElem.querySelector('.results-sim-reference')?.classList.remove('has-reference');
			this.simUI.resultsViewer.contentElem.querySelectorAll('.results-reference').forEach((e) => e.classList.add('hide'));
			return;
		} else {
			// Add references references
			this.simUI.resultsViewer.contentElem.querySelector('.results-sim-reference')?.classList.add('has-reference');
			this.simUI.resultsViewer.contentElem.querySelectorAll('.results-reference').forEach((e) => e.classList.remove('hide'));
		}

		this.formatToplineResult(`.${RaidSimResultsManager.resultMetricClasses['dps']} .results-reference-diff`, res => res.raidMetrics.dps, 2);
		if (this.simUI.isIndividualSim()) {
			this.formatToplineResult(`.${RaidSimResultsManager.resultMetricClasses['hps']} .results-reference-diff`, res => res.getPlayers()[0]!.hps, 2);
			this.formatToplineResult(`.${RaidSimResultsManager.resultMetricClasses['dpasp']} .results-reference-diff`, res => res.getPlayers()[0]!.dpasp, 2);
			this.formatToplineResult(`.${RaidSimResultsManager.resultMetricClasses['tto']} .results-reference-diff`, res => res.getPlayers()[0]!.tto, 2);
			this.formatToplineResult(`.${RaidSimResultsManager.resultMetricClasses['tps']} .results-reference-diff`, res => res.getPlayers()[0]!.tps, 2);
			this.formatToplineResult(`.${RaidSimResultsManager.resultMetricClasses['dtps']} .results-reference-diff`, res => res.getPlayers()[0]!.dtps, 2, true);
			this.formatToplineResult(`.${RaidSimResultsManager.resultMetricClasses['tmi']} .results-reference-diff`, res => res.getPlayers()[0]!.tmi, 2, true);
			this.formatToplineResult(`.${RaidSimResultsManager.resultMetricClasses['cod']} .results-reference-diff`, res => res.getPlayers()[0]!.chanceOfDeath, 1, true);
		}
	}

	private formatToplineResult(querySelector: string, getMetrics: (result: SimResult) => DistributionMetricsProto | number, precision: number, lowerIsBetter?: boolean) {
		const elem = this.simUI.resultsViewer.contentElem.querySelector(querySelector) as HTMLSpanElement;
		if (!elem) {
			return;
		}

		const cur = this.currentData!.simResult;
		const ref = this.referenceData!.simResult;
		const curMetricsTemp = getMetrics(cur);
		const refMetricsTemp = getMetrics(ref);
		if (typeof curMetricsTemp === 'number') {
			const curMetrics = curMetricsTemp as number;
			const refMetrics = refMetricsTemp as number;
			// added percentages
			formatDeltaTextElem(elem, refMetrics, curMetrics, precision, lowerIsBetter, undefined, true);
		} else {
			const curMetrics = curMetricsTemp as DistributionMetricsProto;
			const refMetrics = refMetricsTemp as DistributionMetricsProto;
			const isDiff = this.applyZTestTooltip(elem, ref.iterations, refMetrics.avg, refMetrics.stdev, cur.iterations, curMetrics.avg, curMetrics.stdev);
			// isdiff for color 
			formatDeltaTextElem(elem, refMetrics.avg, curMetrics.avg, precision, lowerIsBetter, !isDiff, true);
		}
	}

	private applyZTestTooltip(elem: HTMLElement, n1: number, avg1: number, stdev1: number, n2: number, avg2: number, stdev2: number): boolean {
		const delta = avg1 - avg2;
		const err1 = stdev1 / Math.sqrt(n1);
		const err2 = stdev2 / Math.sqrt(n2);
		const denom = Math.sqrt(Math.pow(err1, 2) + Math.pow(err2, 2));
		const z = Math.abs(delta / denom);
		const isDiff = z > 1.96;

		let significance_str = '';
		if (isDiff) {
			significance_str = `Difference is significantly different (Z = ${z.toFixed(3)}).`;
		} else {
			significance_str = `Difference is not significantly different (Z = ${z.toFixed(3)}).`;
		}
		tippy(elem, {
			'content': significance_str,
			ignoreAttributes: true,
		});

		return isDiff;
	}

	getReferenceResult(): SimResult | null {
		return this.referenceData?.simResult ?? null;
	}

	getRunData(): SimRunData | null {
		if (this.currentData == null) {
			return null;
		}

		return SimRunData.create({
			run: this.currentData.simResult.toProto(),
			referenceRun: this.referenceData?.simResult.toProto(),
			replayOf: this.currentData.simResult.replayOf?.toProto(),
		});
	}

	getCurrentData(): ReferenceData | null {
		if (this.currentData == null) {
			return null;
		}

		// Defensive copy.
		return {
			simResult: this.currentData.simResult,
			settings: JSON.parse(JSON.stringify(this.currentData.settings)),
			raidProto: this.currentData.raidProto,
			encounterProto: this.currentData.encounterProto,
		};
	}

	getReferenceData(): ReferenceData | null {
		if (this.referenceData == null) {
			return null;
		}

		// Defensive copy.
		return {
			simResult: this.referenceData.simResult,
			settings: JSON.parse(JSON.stringify(this.referenceData.settings)),
			raidProto: this.referenceData.raidProto,
			encounterProto: this.referenceData.encounterProto,
		};
	}

	static makeToplineResultsContent(simResult: SimResult, filter?: SimResultFilter): string {
		const players = simResult.getPlayers(filter);
		let content = '';

		if (players.length == 1) {
			const playerMetrics = players[0];
			if (playerMetrics.getTargetIndex(filter) == null) {
				const dpsMetrics = playerMetrics.dps;
				const dpaspMetrics = playerMetrics.dpasp;
				const tpsMetrics = playerMetrics.tps;
				const dtpsMetrics = playerMetrics.dtps;
				const tmiMetrics = playerMetrics.tmi;
				content += this.buildResultsLine({
					average: dpsMetrics.avg,
					stdev: dpsMetrics.stdev,
					spreadName: 'DPS',
					classes: this.getResultsLineClasses('dps'),
				}).outerHTML;

				// Hide dpasp if it's zero.
				let dpaspContent = this.buildResultsLine({
					average: dpaspMetrics.avg,
					stdev: dpaspMetrics.stdev,
					spreadName: 'DPASP',
					classes: this.getResultsLineClasses('dpasp'),
				});
				if (dpaspMetrics.avg == 0) {
					dpaspContent.classList.add('hide');
				}
				content += dpaspContent.outerHTML;

				content += this.buildResultsLine({
					average: tpsMetrics.avg,
					stdev: tpsMetrics.stdev,
					spreadName: 'TPS',
					classes: this.getResultsLineClasses('tps'),
				}).outerHTML;
				content += this.buildResultsLine({
					average: playerMetrics.actionsPerMinute(),
					classes: this.getResultsLineClasses('apm'),
					noReference: true,
				}).outerHTML;
				content += this.buildResultsLine({
					average: dtpsMetrics.avg,
					stdev: dtpsMetrics.stdev,
					classes: this.getResultsLineClasses('dtps'),
				}).outerHTML;
				content += this.buildResultsLine({
					average: tmiMetrics.avg,
					stdev: tmiMetrics.stdev,
					classes: this.getResultsLineClasses('tmi'),
				}).outerHTML;
				content += this.buildResultsLine({
					average: playerMetrics.chanceOfDeath,
					classes: this.getResultsLineClasses('cod'),
				}).outerHTML;
			} else {
				const actions = simResult.getActionMetrics(filter);
				if (actions.length > 0) {
					const mergedActions = ActionMetrics.merge(actions);
					content += this.buildResultsLine({
						average: mergedActions.dps,
						classes: this.getResultsLineClasses('dps'),
					}).outerHTML;
					content += this.buildResultsLine({
						average: mergedActions.tps,
						classes: this.getResultsLineClasses('tps'),
					}).outerHTML;
				}
				content += this.buildResultsLine({
					average: playerMetrics.actionsPerMinute(filter),
					classes: this.getResultsLineClasses('apm'),
					noReference: true,
				}).outerHTML;

				const targetActions = simResult.getTargets(filter)[0].actions.map(action => action.forTarget(filter));
				if (targetActions.length > 0) {
					const mergedTargetActions = ActionMetrics.merge(targetActions);
					content += this.buildResultsLine({
						average: mergedTargetActions.dps,
						classes: this.getResultsLineClasses('dtps'),
					}).outerHTML;
				}
			}

			content += this.buildResultsLine({
				average: playerMetrics.tto.avg,
				stdev: playerMetrics.tto.stdev,
				classes: this.getResultsLineClasses('tto'),
			}).outerHTML;
			content += this.buildResultsLine({
				average: playerMetrics.hps.avg,
				stdev: playerMetrics.hps.stdev,
				spreadName: 'HPS',
				classes: this.getResultsLineClasses('hps'),
			}).outerHTML;

			const encounterMetrics = simResult.result.healingEncounterMetrics;
			if (encounterMetrics) {
				const rawHps = playerMetrics.rawHps?.avg || 0;
				content += this.buildResultsLine({
					average: rawHps,
					stdev: playerMetrics.rawHps?.stdev,
					spreadName: 'raw HPS',
					classes: 'results-sim-rawhps healing-metrics',
				}).outerHTML;
				content += this.buildResultsLine({
					average: rawHps > 0 ? (1 - playerMetrics.hps.avg / rawHps) * 100 : 0,
					classes: 'results-sim-overheal healing-metrics',
				}).outerHTML;
				content += this.buildResultsLine({
					average: encounterMetrics.deaths?.avg || 0,
					classes: 'results-sim-deaths healing-metrics',
				}).outerHTML;
				content += this.buildResultsLine({
					average: encounterMetrics.damageTaken?.avg || 0,
					classes: 'results-sim-raiddtps healing-metrics',
				}).outerHTML;

				const team = healerTeam(simResult);
				if (team.length > 1) {
					const teamHps = team.reduce((sum, healer) => sum + healer.hps, 0);
					content += this.buildResultsLine({
						average: teamHps > 0 ? playerMetrics.hps.avg / teamHps * 100 : 0,
						classes: 'results-sim-teamshare healing-metrics',
					}).outerHTML;
				}
			}
		} else {
			const dpsMetrics = simResult.raidMetrics.dps;
			content += this.buildResultsLine({
				average: dpsMetrics.avg,
				stdev: dpsMetrics.stdev,
				spreadName: 'DPS',
				classes: this.getResultsLineClasses('dps'),
			}).outerHTML;
			//const hpsMetrics = simResult.raidMetrics.hps;
			//content += this.buildResultsLine({
			//	average: hpsMetrics.avg,
			//	stdev: hpsMetrics.stdev,
			//	classes: this.getResultsLineClasses('hps'),
			//}).outerHTML;
		}

		if (simResult.request.encounter?.useHealth) {
			content += this.buildResultsLine({
				average: simResult.result.avgIterationDuration,
				classes: this.getResultsLineClasses('dur'),
			}).outerHTML;
		}

		return content;
	}

	private static getResultsLineClasses(metric: keyof ResultMetrics): string {
		let classes = [this.resultMetricClasses[metric]];
		if (this.resultMetricCategories[metric])
			classes.push(this.metricsClasses[this.resultMetricCategories[metric]]);

		return classes.join(' ');
	}

	private static buildResultsLine(args: ResultsLineArgs): HTMLElement {
		let resultsFragment = document.createElement('fragment');
		resultsFragment.innerHTML = `
			<div class="results-metric ${args.classes}">
				<span class="topline-result-avg">${args.average.toFixed(2)}</span>
				${args.stdev ? `
					<span class="topline-result-stdev">
						(<i class="fas fa-plus-minus fa-xs"></i>${args.stdev.toFixed()})
					</span>` : ''
			}
				${args.noReference ? '' : `<div class="results-reference hide">
					<span class="results-reference-diff"></span> vs reference
				</div>`}
			</div>
		`;

		const line = resultsFragment.children[0] as HTMLElement;
		if (args.stdev && args.spreadName) {
			line.querySelector('.topline-result-stdev')!.setAttribute('data-bs-title',
				this.spreadTooltip(Number(args.average), Number(args.stdev), args.spreadName));
		}
		return line;
	}

	private static spreadTooltip(average: number, stdev: number, name: string): string {
		return `
			<p><b>±${stdev.toFixed()} is the standard deviation of ${name} between iterations.</b> About 68% of iterations fall between ${Math.max(0, average - stdev).toFixed()} and ${(average + stdev).toFixed()} ${name}.</p>
			<p class="mb-0">It is not the margin of error of the average. To test whether a change is statistically significant, use Save as Reference.</p>
		`;
	}

	// Turns on the ± tooltips of a makeToplineResultsContent() that was added to the page.
	static addSpreadTooltips(parent: HTMLElement) {
		parent.querySelectorAll<HTMLElement>('.topline-result-stdev[data-bs-title]').forEach(elem => {
			Tooltip.getOrCreateInstance(elem, { html: true, placement: 'right' });
			// The whole line can have a tooltip too (e.g. 'Damage Per Second'). It's off over the ±, as
			// showing it would remove this one (see bootstrap_overrides.ts).
			const line = elem.parentElement!;
			elem.addEventListener('mouseenter', () => Tooltip.getInstance(line)?.disable());
			elem.addEventListener('mouseleave', event => {
				const lineTooltip = Tooltip.getInstance(line);
				lineTooltip?.enable();
				if (line.contains(event.relatedTarget as Node | null)) {
					lineTooltip?.show();
				}
			});
		});
	}

}

// A healer sim's healers (the player and the co-healers), in raid order: every unit that cast heals.
function healerTeam(simResult: SimResult): Array<{ name: string, hps: number, rawHps: number }> {
	if (!simResult.result.healingEncounterMetrics) {
		return [];
	}
	return (simResult.result.raidMetrics?.parties || [])
		.flatMap(party => party.players)
		.filter(player => (player.rawHps?.avg || 0) > 0)
		.map(player => ({ name: player.name, hps: player.hps?.avg || 0, rawHps: player.rawHps?.avg || 0 }));
}
