import { SimUI } from '../sim_ui.js';
import { Sim } from '../sim.js';
import { EventID, TypedEvent } from '../typed_event.js';
import { wowheadSupportedLanguages } from '../constants/lang.js';
import { BooleanPicker } from '../components/boolean_picker.js';
import { EnumPicker } from '../components/enum_picker.js';
import { NumberPicker } from '../components/number_picker.js';
import { BaseModal } from './base_modal.js';
import { Tooltip } from 'bootstrap';
import { Player } from '../player.js';
import type { IndividualSimUI } from '../individual_sim_ui.js';
import { startAdvancedTour } from './onboarding/advanced_tour.js';
import { startAplLesson } from './onboarding/apl_lesson.js';
import { startSimTour } from './onboarding/sim_tour.js';

export class SettingsMenu extends BaseModal {
	private readonly simUI: SimUI;

	constructor(parent: HTMLElement, simUI: SimUI) {
		super(parent, 'settings-menu', { title: "Options", footer: true });
		this.simUI = simUI;

		this.body.innerHTML = `
			<div class="picker-group">
				<div class="fixed-rng-seed-container">
					<div class="fixed-rng-seed"></div>
					<div class="form-text">
						<span>Last used RNG seed:</span>&nbsp;<span class="last-used-rng-seed">0</span>
					</div>
				</div>
				<div class="language-picker within-raid-sim-hide"></div>
			</div>
			<div class="show-threat-metrics-picker w-50 pe-2"></div>
			<div class="show-experimental-picker w-50 pe-2"></div>
			<div class="disable-auto-attacks-picker w-50 pe-2"></div>
			<div class="cpu-cores-picker w-50 pe-2"></div>
			<div class="hostile-batching-picker w-50 pe-2"></div>
			<div class="batch-period-picker w-50 pe-2"></div>
			<div class="batch-drift-picker w-50 pe-2"></div>
			<div class="spell-queue-window-picker w-50 pe-2"></div>
			<div class="spell-queue-window-ms-picker w-50 pe-2"></div>
			<div class="ping-ms-picker w-50 pe-2"></div>
			<div class="input-delay-picker w-50 pe-2"></div>
		`;
		this.footer!.innerHTML = `
			<button
				class="restart-tour-button btn btn-outline-primary"
			>Restart Tour</button>
			<button
				class="advanced-tour-button btn btn-outline-primary"
			>Advanced Tour</button>
			<button
				class="apl-lesson-button btn btn-outline-primary"
			>APL Course</button>
			<button
				class="restore-defaults-button btn btn-primary"
			>Restore Defaults</button>
		`

		// The guided tours live on spec pages only, not the raid sim or its player editor.
		const tourButtons: Array<[string, (simUI: IndividualSimUI<any>) => void]> = [
			['restart-tour-button', startSimTour],
			['advanced-tour-button', startAdvancedTour],
			['apl-lesson-button', startAplLesson],
		];
		tourButtons.forEach(([cssClass, start]) => {
			const button = this.rootElem.getElementsByClassName(cssClass)[0] as HTMLElement;
			if (!this.simUI.isIndividualSim() || this.simUI.isWithinRaidSim) {
				button.remove();
				return;
			}
			button.addEventListener('click', () => {
				// Once the dialog is gone, so it does not take the focus back from the tour's card.
				this.rootElem.addEventListener('hidden.bs.modal', () => start(this.simUI as IndividualSimUI<any>), { once: true });
				this.close();
			});
		});

		const restoreDefaultsButton = this.rootElem.getElementsByClassName('restore-defaults-button')[0] as HTMLElement;
		Tooltip.getOrCreateInstance(restoreDefaultsButton, {
			title: "Restores all default settings (gear, consumes, buffs, talents, EP weights, etc). Saved settings are preserved."
		});
		restoreDefaultsButton.addEventListener('click', event => {
			this.simUI.applyDefaults(TypedEvent.nextEventID());
		});

		const fixedRngSeed = this.rootElem.getElementsByClassName('fixed-rng-seed')[0] as HTMLElement;
		new NumberPicker(fixedRngSeed, this.simUI.sim, {
			label: 'Fixed RNG Seed',
			labelTooltip: 'Seed value for the random number generator used during sims, or 0 to use different randomness each run. Use this to share exact sim results or for debugging.',
			extraCssClasses: ['mb-0'],
			changedEvent: (sim: Sim) => sim.fixedRngSeedChangeEmitter,
			getValue: (sim: Sim) => sim.getFixedRngSeed(),
			setValue: (eventID: EventID, sim: Sim, newValue: number) => {
				sim.setFixedRngSeed(eventID, newValue);
			},
		});

		const lastUsedRngSeed = this.rootElem.getElementsByClassName('last-used-rng-seed')[0] as HTMLElement;
		lastUsedRngSeed.textContent = String(this.simUI.sim.getLastUsedRngSeed());
		this.simUI.sim.lastUsedRngSeedChangeEmitter.on(() => lastUsedRngSeed.textContent = String(this.simUI.sim.getLastUsedRngSeed()));

		const language = this.rootElem.getElementsByClassName('language-picker')[0] as HTMLElement;
		const langs = Object.keys(wowheadSupportedLanguages);
		const defaultLang = langs.indexOf('en');
		const languagePicker = new EnumPicker(language, this.simUI.sim, {
			label: 'Language',
			labelTooltip: 'Controls the language for Wowhead tooltips.',
			values: langs.map((lang, i) => {
				return {
					name: wowheadSupportedLanguages[lang],
					value: i,
				};
			}),
			changedEvent: (sim: Sim) => sim.languageChangeEmitter,
			getValue: (sim: Sim) => {
				const idx = langs.indexOf(sim.getLanguage());
				return idx == -1 ? defaultLang : idx;
			},
			setValue: (eventID: EventID, sim: Sim, newValue: number) => {
				sim.setLanguage(eventID, langs[newValue] || 'en');
			},
		});
		// Refresh page after language change, to apply the changes.
		languagePicker.changeEmitter.on(() => setTimeout(() => location.reload(), 100));

		const showThreatMetrics = this.rootElem.getElementsByClassName('show-threat-metrics-picker')[0] as HTMLElement;
		new BooleanPicker(showThreatMetrics, this.simUI.sim, {
			label: 'Show Threat/Tank Options',
			labelTooltip: 'Shows all options and metrics relevant to tanks (like TPS/DTPS/TMI/CoD).',
			inline: true,
			changedEvent: (sim: Sim) => sim.showThreatMetricsChangeEmitter,
			getValue: (sim: Sim) => sim.getShowThreatMetrics(),
			setValue: (eventID: EventID, sim: Sim, newValue: boolean) => {
				sim.setShowThreatMetrics(eventID, newValue);
			},
		});

		const showExperimental = this.rootElem.getElementsByClassName('show-experimental-picker')[0] as HTMLElement;
		new BooleanPicker(showExperimental, this.simUI.sim, {
			label: 'Show Experimental',
			labelTooltip: 'Shows experimental options, if there are any active experiments.',
			inline: true,
			changedEvent: (sim: Sim) => sim.showExperimentalChangeEmitter,
			getValue: (sim: Sim) => sim.getShowExperimental(),
			setValue: (eventID: EventID, sim: Sim, newValue: boolean) => {
				sim.setShowExperimental(eventID, newValue);
			},
		});

		const cpuCores = this.rootElem.getElementsByClassName('cpu-cores-picker')[0] as HTMLElement;
		const maxCores = navigator.hardwareConcurrency || 1;
		const coreValues = [{ name: 'Off', value: 0 }];
		for (let i = 2; i <= maxCores; i++) {
			coreValues.push({ name: String(i), value: i });
		}
		new EnumPicker(cpuCores, this.simUI.sim, {
			label: 'Use Multiple CPU Cores',
			labelTooltip: 'Splits each sim over several CPU cores (web workers) so it finishes faster. Results are the same as on one core. Each core uses about 100 MB of extra memory while open.',
			values: coreValues,
			changedEvent: (sim: Sim) => sim.wasmConcurrencyChangeEmitter,
			getValue: (sim: Sim) => sim.getWasmConcurrency(),
			setValue: (eventID: EventID, sim: Sim, newValue: number) => {
				sim.setWasmConcurrency(eventID, newValue);
			},
		});
		// The local app runs sims natively and already uses every core.
		if (maxCores < 2) {
			cpuCores.style.display = 'none';
		}
		this.simUI.sim.isWasm().then(isWasm => {
			if (!isWasm) {
				cpuCores.style.display = 'none';
			}
		});

		const hostileBatching = this.rootElem.getElementsByClassName('hostile-batching-picker')[0] as HTMLElement;
		new BooleanPicker(hostileBatching, this.simUI.sim, {
			label: 'Warmane Spell Batching',
			labelTooltip: 'Warmane lands every hit on an enemy (except white swings) on its next server batch, 0-200 ms after the cast. '
				+ 'Armor, crit damage, threat and procs are applied when the hit lands, so e.g. a Maul that lands after shifting to Cat Form '
				+ 'crits for the cat multiplier, and Deep Wounds munches/vomits. Turn off for servers without this batching, or to see its impact.',
			inline: true,
			changedEvent: (sim: Sim) => sim.hostileBatchingChangeEmitter,
			getValue: (sim: Sim) => sim.getHostileBatching(),
			setValue: (eventID: EventID, sim: Sim, newValue: boolean) => {
				sim.setHostileBatching(eventID, newValue);
			},
		});

		// Batch clock tunables; the stored 0 means "the sim's default", a typed 0 is stored as -1.
		const batchMsPicker = (className: string, label: string, tooltip: string, defaultMs: number,
			get: (sim: Sim) => number, set: (eventID: EventID, sim: Sim, v: number) => void) => {
			new NumberPicker(this.rootElem.getElementsByClassName(className)[0] as HTMLElement, this.simUI.sim, {
				label: label,
				labelTooltip: `${tooltip} Default: ${defaultMs} ms.`,
				changedEvent: (sim: Sim) => sim.hostileBatchingChangeEmitter,
				showWhen: (sim: Sim) => sim.getHostileBatching(),
				getValue: (sim: Sim) => {
					const v = get(sim);
					return v === 0 ? defaultMs : Math.max(v, 0);
				},
				setValue: (eventID: EventID, sim: Sim, newValue: number) => {
					const v = Math.max(Math.round(newValue), 0);
					set(eventID, sim, v === defaultMs ? 0 : v === 0 ? -1 : v);
				},
			});
		};
		batchMsPicker('batch-period-picker', 'Batch Period (ms)', 'Time between the server batch steps that hits land on.', 200,
			sim => sim.getBatchPeriodMs(), (eventID, sim, v) => sim.setBatchPeriodMs(eventID, v));
		batchMsPicker('batch-drift-picker', 'Map Update (ms)', 'Variation of each batch step\'s length from the server\'s map update, so the batch clock\'s phase wanders.', 10,
			sim => sim.getBatchDriftMs(), (eventID, sim, v) => sim.setBatchDriftMs(eventID, v));

		const spellQueueWindow = this.rootElem.getElementsByClassName('spell-queue-window-picker')[0] as HTMLElement;
		new BooleanPicker(spellQueueWindow, this.simUI.sim, {
			label: 'Warmane Spell Queue Window',
			labelTooltip: 'Warmane accepts your next spell while a hard cast is still finishing and starts its GCD early, '
				+ 'so a spell queued behind a hard cast (e.g. Living Bomb or Pyroblast after Fireball) loses up to the queue window off its GCD. '
				+ 'The shave is capped by how far the hard cast runs past its own GCD. Turn off for servers without this queue, or to see its impact.',
			inline: true,
			changedEvent: (sim: Sim) => sim.spellQueueWindowChangeEmitter,
			getValue: (sim: Sim) => sim.getSpellQueueWindow(),
			setValue: (eventID: EventID, sim: Sim, newValue: boolean) => {
				sim.setSpellQueueWindow(eventID, newValue);
			},
		});

		// The stored 0 means "the sim's default", a typed 0 is stored as -1 (same as the batch pickers).
		const defaultQueueWindowMs = 400;
		new NumberPicker(this.rootElem.getElementsByClassName('spell-queue-window-ms-picker')[0] as HTMLElement, this.simUI.sim, {
			label: 'Queue Window (ms)',
			labelTooltip: 'How early the sim queues the next spell before a hard cast ends: the most it shaves off the queued spell\'s GCD. '
				+ 'Players who spam their keys (or use a key spammer) get close to the server\'s full window. '
				+ `Default: ${defaultQueueWindowMs} ms.`,
			changedEvent: (sim: Sim) => sim.spellQueueWindowChangeEmitter,
			showWhen: (sim: Sim) => sim.getSpellQueueWindow(),
			getValue: (sim: Sim) => {
				const v = sim.getSpellQueueWindowMs();
				return v === 0 ? defaultQueueWindowMs : Math.max(v, 0);
			},
			setValue: (eventID: EventID, sim: Sim, newValue: number) => {
				const v = Math.max(Math.round(newValue), 0);
				sim.setSpellQueueWindowMs(eventID, v === defaultQueueWindowMs ? 0 : v === 0 ? -1 : v);
			},
		});

		// Same storage as the queue window: 0 = the sim's default, a typed 0 is stored as -1.
		const defaultPingMs = 50;
		new NumberPicker(this.rootElem.getElementsByClassName('ping-ms-picker')[0] as HTMLElement, this.simUI.sim, {
			label: 'Ping (ms)',
			labelTooltip: 'Your round trip to the server. A weapon or relic swap made during a GCD (e.g. an idol swap with the shift into Cat Form) '
				+ 'starts its own 1.5s GCD when the server\'s answer reaches you, so a higher ping makes it cost more time. '
				+ 'With Warmane Input Delay on, a spell you could only press after the server told you something (a proc, rage from a hit, '
				+ 'Tiger\'s Fury\'s Energy, Runic Power) also goes off one ping later. '
				+ `Default: ${defaultPingMs} ms.`,
			changedEvent: (sim: Sim) => sim.pingChangeEmitter,
			getValue: (sim: Sim) => {
				const v = sim.getPingMs();
				return v === 0 ? defaultPingMs : Math.max(v, 0);
			},
			setValue: (eventID: EventID, sim: Sim, newValue: number) => {
				const v = Math.max(Math.round(newValue), 0);
				sim.setPingMs(eventID, v === defaultPingMs ? 0 : v === 0 ? -1 : v);
			},
		});

		new BooleanPicker(this.rootElem.getElementsByClassName('input-delay-picker')[0] as HTMLElement, this.simUI.sim, {
			label: 'Warmane Input Delay',
			labelTooltip: 'Warmane queues nothing at the end of a GCD: the client holds your key presses back during the GCD and the server rejects early ones. '
				+ 'So every GCD spell goes off your Input Delay (Other settings) after it becomes possible, and your Ping later still when it waited for '
				+ 'something only the server tells you (a proc, rage, Energy from Tiger\'s Fury, Runic Power). A spell queued behind a hard cast goes off on time, '
				+ 'and spells off the GCD are never held. Turn off for perfect play, or to see its impact.',
			inline: true,
			changedEvent: (sim: Sim) => sim.inputDelayChangeEmitter,
			getValue: (sim: Sim) => sim.getInputDelay(),
			setValue: (eventID: EventID, sim: Sim, newValue: boolean) => {
				sim.setInputDelay(eventID, newValue);
			},
		});

		const players = this.simUI.sim.raid.getPlayers();
		if (players.length > 0 && players[0] != null) {
			const player = players[0];
			const disableAutoAttacks = this.rootElem.getElementsByClassName('disable-auto-attacks-picker')[0] as HTMLElement;
			new BooleanPicker(disableAutoAttacks, player, {
				label: '70-Degree Angle (No Auto-Attacks)',
				labelTooltip: 'Simulates attacking from a 70-degree angle. Disables melee auto-attacks, allowing you to isolate proc testing from abilities only.',
				inline: true,
				changedEvent: (player: Player<any>) => player.miscOptionsChangeEmitter,
				getValue: (player: Player<any>) => player.getDisableAutoAttacks(),
				setValue: (eventID: EventID, player: Player<any>, newValue: boolean) => {
					player.setDisableAutoAttacks(eventID, newValue);
				},
			});
		}
	}
}
