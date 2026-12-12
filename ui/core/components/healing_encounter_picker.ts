import {
	DamageEvent,
	DamageEvent_Pattern as Pattern,
	DamageEvent_Target as Target,
	HealingEncounter,
	HealingEncounter_Preset as Preset,
	HealingEncounter_RaidSize as RaidSize,
	Spec,
	SpellSchool,
} from '../proto/common.js';
import { HEALING_ENCOUNTER_PRESETS, defaultHealingEncounter, healingEncounterPreset } from '../healing_encounter_presets.js';
import {
	CO_HEALER_CHOICES,
	CoHealer,
	HealerTeamMode,
	encounterCoHealers,
	healerSlots,
	healerTeamMode,
	standardCoHealers,
} from '../healer_team.js';
import { Raid } from '../raid.js';
import { SimUI } from '../sim_ui.js';
import { EventID } from '../typed_event.js';
import { BaseModal } from './base_modal.js';
import { BooleanPicker } from './boolean_picker.js';
import { EnumPicker } from './enum_picker.js';
import { Input } from './input.js';
import { ListItemPickerConfig, ListPicker } from './list_picker.js';
import { NumberPicker } from './number_picker.js';
import { StringPicker } from './string_picker.js';

const TARGET_VALUES = [
	{ name: 'Main Tank', value: Target.MainTank },
	{ name: 'Off Tank', value: Target.OffTank },
	{ name: 'Both Tanks', value: Target.Tanks },
	{ name: 'Whole Raid', value: Target.Raid },
	{ name: 'Random Raid Members', value: Target.RandomRaid },
	{ name: 'Melee', value: Target.Melee },
	{ name: 'Ranged + Healers', value: Target.Ranged },
	{ name: 'Healers', value: Target.Healers },
];

const PATTERN_VALUES = [
	{ name: 'Repeating hit', value: Pattern.Periodic },
	{ name: 'Single hit', value: Pattern.Once },
	{ name: 'Repeating DoT', value: Pattern.Dot },
];

const SCHOOL_VALUES = [
	{ name: 'Physical', value: SpellSchool.SpellSchoolPhysical },
	{ name: 'Arcane', value: SpellSchool.SpellSchoolArcane },
	{ name: 'Fire', value: SpellSchool.SpellSchoolFire },
	{ name: 'Frost', value: SpellSchool.SpellSchoolFrost },
	{ name: 'Holy', value: SpellSchool.SpellSchoolHoly },
	{ name: 'Nature', value: SpellSchool.SpellSchoolNature },
	{ name: 'Shadow', value: SpellSchool.SpellSchoolShadow },
];

const CUSTOM_PRESET_TOOLTIP = 'Your own damage events, edited in Raid Setup.';

function currentEncounter(raid: Raid): HealingEncounter {
	return raid.getHealingEncounter() || defaultHealingEncounter(raid.sim.getPhase());
}

// A preset in place of `encounter`, keeping the settings presets don't set (healer team, damage scaling).
function presetKeepingSettings(encounter: HealingEncounter, preset: Preset, raidSize: RaidSize, phase: number): HealingEncounter {
	const newEncounter = healingEncounterPreset(preset, raidSize, phase);
	newEncounter.withoutCoHealers = encounter.withoutCoHealers;
	newEncounter.customCoHealers = encounter.customCoHealers;
	newEncounter.coHealerTeam = encounter.coHealerTeam.slice();
	newEncounter.damageMultiplier = encounter.damageMultiplier;
	newEncounter.fullDamage = encounter.fullDamage;
	newEncounter.rangedSpacing = encounter.rangedSpacing;
	newEncounter.noPets = encounter.noPets;
	return newEncounter;
}

// Applies a change to the raid's healing encounter. Hand edits turn the preset into Custom.
function editEncounter(eventID: EventID, raid: Raid, edit: (encounter: HealingEncounter) => void, keepPreset?: boolean) {
	const encounter = currentEncounter(raid);
	edit(encounter);
	if (!keepPreset) {
		encounter.preset = Preset.PresetCustom;
	}
	raid.setHealingEncounter(eventID, encounter);
}

function presetTooltip(preset: Preset): string {
	return HEALING_ENCOUNTER_PRESETS.find(p => p.preset == preset)?.tooltip || CUSTOM_PRESET_TOOLTIP;
}

// "You, Holy Paladin x2, Resto Shaman, ..." for the team an encounter asks for.
function teamSummary(encounter: HealingEncounter, playerSpec: Spec): string {
	const team = encounterCoHealers(encounter, playerSpec);
	const parts = ['You'];
	CO_HEALER_CHOICES.forEach(choice => {
		const count = team.filter(c => c == choice.coHealer).length;
		if (count > 0) {
			parts.push(count > 1 ? `${choice.name} x${count}` : choice.name);
		}
	});
	return parts.join(', ');
}

function scalingNote(encounter: HealingEncounter, playerSpec: Spec): string {
	const present = encounterCoHealers(encounter, playerSpec).length + 1;
	const slots = healerSlots(encounter.raidSize);
	if (present >= slots) {
		return '';
	}
	return encounter.fullDamage
		? `${present > 1 ? `The ${present} healers take` : 'You take'} the full raid's damage (${slots} healer slots).`
		: `Damage is scaled to ${present} of ${slots} healer slots (x${(present / slots).toFixed(2)}).`;
}

// The healer sims' raid settings. The Encounter panel has the quick ones; Raid Setup has them all.
export class HealingEncounterPicker {
	constructor(parent: HTMLElement, simUI: SimUI, playerSpec: Spec) {
		const raid = simUI.sim.raid;

		// A preset follows the phase picker; Custom events stay as they are. Loading saved settings fires this
		// too, so an encounter already at the phase (with hand-edited health) is left alone.
		simUI.sim.phaseChangeEmitter.on(eventID => {
			const encounter = raid.getHealingEncounter();
			if (encounter && encounter.preset != Preset.PresetCustom && encounter.phase != simUI.sim.getPhase()) {
				raid.setHealingEncounter(eventID, presetKeepingSettings(encounter, encounter.preset, encounter.raidSize, simUI.sim.getPhase()));
			}
		});

		raidSizePicker(parent, simUI);
		healerTeamPicker(parent, raid, playerSpec);
		damagePresetPicker(parent, simUI);
		damagePercentPicker(parent, raid);

		const setupButton = document.createElement('button');
		setupButton.classList.add('btn', 'btn-primary', 'healing-encounter-edit-button');
		setupButton.textContent = 'Raid Setup';
		setupButton.addEventListener('click', () => new RaidSetupModal(simUI.rootElem, simUI, playerSpec));
		parent.appendChild(setupButton);
	}
}

function raidSizePicker(parent: HTMLElement, simUI: SimUI) {
	new EnumPicker<Raid>(parent, simUI.sim.raid, {
		label: 'Raid Size',
		labelTooltip: 'The raid you heal: 2 tanks, DPS and the healers. 25-man has 5 healer slots, 10-man 2 (a tank healer and a raid healer).',
		values: [
			{ name: '25-man', value: RaidSize.RaidSize25 },
			{ name: '10-man', value: RaidSize.RaidSize10 },
		],
		changedEvent: raid => raid.healingEncounterChangeEmitter,
		getValue: raid => currentEncounter(raid).raidSize,
		setValue: (eventID, raid, newValue) => {
			const encounter = currentEncounter(raid);
			if (encounter.preset != Preset.PresetCustom) {
				raid.setHealingEncounter(eventID, presetKeepingSettings(encounter, encounter.preset, newValue, simUI.sim.getPhase()));
			} else {
				editEncounter(eventID, raid, e => (e.raidSize = newValue), true);
			}
		},
	});
}

function healerTeamPicker(parent: HTMLElement, raid: Raid, playerSpec: Spec) {
	new EnumPicker<Raid>(parent, raid, {
		label: 'Healers',
		labelTooltip: `<p>Who heals beside you. Co-healers are real sim players, so heals are contested like in a raid.</p>
			<p><b>Standard team:</b> 25-man 2 Holy Paladins, Restoration Shaman, Discipline Priest and Restoration Druid; 10-man a tank healer
			and a raid healer, Holy Paladin and Discipline Priest. You take your spec's place (in 10-man a Restoration Shaman takes the
			Paladin's, a Restoration Druid the Priest's).</p>
			<p><b>Solo:</b> only you.</p>
			<p><b>Custom team:</b> pick the co-healers in Raid Setup.</p>
			<p>Co-healers use their spec's default build, APL and preset gear for the selected phase. With fewer healers than healer slots
			the damage is scaled down to the healers present, unless Raid Setup asks for full damage.</p>`,
		values: [
			{ name: 'Standard team', value: HealerTeamMode.Standard },
			{ name: 'Solo', value: HealerTeamMode.Solo },
			{ name: 'Custom team', value: HealerTeamMode.Custom },
		],
		changedEvent: raid => raid.healingEncounterChangeEmitter,
		getValue: raid => healerTeamMode(currentEncounter(raid)),
		setValue: (eventID, raid, newValue) =>
			editEncounter(
				eventID,
				raid,
				e => {
					e.customCoHealers = newValue == HealerTeamMode.Custom;
					e.withoutCoHealers = newValue == HealerTeamMode.Solo;
					if (e.customCoHealers && e.coHealerTeam.length == 0) {
						e.coHealerTeam = standardCoHealers(e.raidSize, playerSpec);
					}
				},
				true,
			),
	});
}

function damagePresetPicker(parent: HTMLElement, simUI: SimUI) {
	new EnumPicker<Raid>(parent, simUI.sim.raid, {
		label: 'Incoming Damage',
		labelTooltip: `<p>What the raid takes. A preset is a set of damage events whose amounts follow the phase picker and raid size. Each is set to
			90% of the most damage the standard healer team (in that phase's preset gear) heals with at most one death a fight, so heals
			are contested but the raid survives. Raid Setup shows and edits its events.</p>${HEALING_ENCOUNTER_PRESETS.map(p => `<p><b>${p.name}:</b> ${p.tooltip}</p>`).join('')}<p><b>Custom:</b> ${CUSTOM_PRESET_TOOLTIP}</p>`,
		values: [{ name: 'Custom', value: Preset.PresetCustom }].concat(HEALING_ENCOUNTER_PRESETS.map(p => ({ name: p.name, value: p.preset }))),
		changedEvent: raid => raid.healingEncounterChangeEmitter,
		getValue: raid => currentEncounter(raid).preset,
		setValue: (eventID, raid, newValue) => {
			if (newValue == Preset.PresetCustom) {
				editEncounter(eventID, raid, () => {});
			} else {
				const encounter = currentEncounter(raid);
				raid.setHealingEncounter(eventID, presetKeepingSettings(encounter, newValue, encounter.raidSize, simUI.sim.getPhase()));
			}
		},
	});
}

function damagePercentPicker(parent: HTMLElement, raid: Raid) {
	new NumberPicker<Raid>(parent, raid, {
		label: 'Damage %',
		labelTooltip: 'Scales every damage event, e.g. 120 for 20% more incoming damage than the preset. Keeps working when you change the preset or phase.',
		positive: true,
		changedEvent: raid => raid.healingEncounterChangeEmitter,
		getValue: raid => Math.round((currentEncounter(raid).damageMultiplier || 1) * 100),
		setValue: (eventID, raid, newValue) => editEncounter(eventID, raid, e => (e.damageMultiplier = Math.max(newValue, 1) / 100), true),
	});
}

function section(parent: HTMLElement, title: string): HTMLElement {
	const elem = document.createElement('div');
	elem.classList.add('raid-setup-section');
	const header = document.createElement('h6');
	header.classList.add('raid-setup-title');
	header.textContent = title;
	elem.appendChild(header);
	parent.appendChild(elem);
	return elem;
}

// A note that follows the encounter while `modal` is open.
function liveText(parent: HTMLElement, modal: BaseModal, raid: Raid, text: () => string): HTMLElement {
	const elem = document.createElement('p');
	elem.classList.add('raid-setup-note');
	const update = () => (elem.innerHTML = text());
	update();
	const listener = raid.healingEncounterChangeEmitter.on(update);
	modal.rootElem.addEventListener('hidden.bs.modal', () => listener.dispose());
	parent.appendChild(elem);
	return elem;
}

// Everything about the healer sims' raid: the healer team, the damage preset and scaling, health and the
// damage events themselves.
class RaidSetupModal extends BaseModal {
	constructor(parent: HTMLElement, simUI: SimUI, playerSpec: Spec) {
		super(parent, 'damage-events-modal', { title: 'Raid Setup', scrollContents: true, size: 'xl' });
		const raid = simUI.sim.raid;
		const changed = (raid: Raid) => raid.healingEncounterChangeEmitter;

		// Healers.
		const healers = section(this.body, 'Healers');
		const healerRow = document.createElement('div');
		healerRow.classList.add('raid-setup-row');
		healers.appendChild(healerRow);
		raidSizePicker(healerRow, simUI);
		healerTeamPicker(healerRow, raid, playerSpec);
		liveText(healers, this, raid, () => `<b>Team:</b> ${teamSummary(currentEncounter(raid), playerSpec)}`);

		const counts = document.createElement('div');
		counts.classList.add('raid-setup-row');
		healers.appendChild(counts);
		const isCustom = (raid: Raid) => healerTeamMode(currentEncounter(raid)) == HealerTeamMode.Custom;
		CO_HEALER_CHOICES.forEach(choice => {
			new NumberPicker<Raid>(counts, raid, {
				label: `${choice.name}s`,
				positive: true,
				changedEvent: changed,
				showWhen: isCustom,
				getValue: raid => encounterCoHealers(currentEncounter(raid), playerSpec).filter(c => c == choice.coHealer).length,
				setValue: (eventID, raid, newValue) =>
					editEncounter(
						eventID,
						raid,
						e => {
							const team = encounterCoHealers(e, playerSpec);
							const others = team.filter(c => c != choice.coHealer);
							const count = Math.max(0, Math.min(Math.round(newValue), healerSlots(e.raidSize) - 1 - others.length));
							// Keep the team in the choices' order, so seating doesn't depend on the order of edits.
							const next: Array<CoHealer> = [];
							CO_HEALER_CHOICES.forEach(c => {
								const n = c.coHealer == choice.coHealer ? count : others.filter(o => o == c.coHealer).length;
								for (let i = 0; i < n; i++) {
									next.push(c.coHealer);
								}
							});
							e.coHealerTeam = next;
						},
						true,
					),
			});
		});
		liveText(healers, this, raid, () => {
			const encounter = currentEncounter(raid);
			const custom = healerTeamMode(encounter) == HealerTeamMode.Custom;
			const used = encounterCoHealers(encounter, playerSpec).length;
			const free = healerSlots(encounter.raidSize) - 1;
			return custom ? `Co-healers: ${used} of ${free} slots. Holy Priests use the Holy build; everyone else their spec's default build.` : '';
		});

		// Damage.
		const damage = section(this.body, 'Incoming Damage');
		const damageRow = document.createElement('div');
		damageRow.classList.add('raid-setup-row');
		damage.appendChild(damageRow);
		damagePresetPicker(damageRow, simUI);
		damagePercentPicker(damageRow, raid);
		new NumberPicker<Raid>(damageRow, raid, {
			label: 'Tank Health',
			labelTooltip: 'Max health of the two tank dummies.',
			positive: true,
			changedEvent: changed,
			getValue: raid => currentEncounter(raid).tankHealth,
			setValue: (eventID, raid, newValue) => editEncounter(eventID, raid, e => (e.tankHealth = newValue), true),
		});
		new NumberPicker<Raid>(damageRow, raid, {
			label: 'DPS Health',
			labelTooltip: 'Max health of the DPS dummies. Healers use their own health.',
			positive: true,
			changedEvent: changed,
			getValue: raid => currentEncounter(raid).dpsHealth,
			setValue: (eventID, raid, newValue) => editEncounter(eventID, raid, e => (e.dpsHealth = newValue), true),
		});
		new NumberPicker<Raid>(damageRow, raid, {
			label: 'Ranged Spacing (yd)',
			labelTooltip: `<p>How far apart the ranged DPS and healers stand on their arc behind the boss. Smart heals only reach units near their
				target: Chain Heal jumps 12.5 yd, Wild Growth and Circle of Healing 15 yd, Prayer of Mending 20 yd, Glyph of Holy Light 8 yd.</p>
				<p>The melee stand in a pack with the main tank (within the glyph's 8 yd); the off tank holds an add 18 yd away.</p>`,
			float: true,
			positive: true,
			changedEvent: changed,
			getValue: raid => currentEncounter(raid).rangedSpacing || 8,
			setValue: (eventID, raid, newValue) => editEncounter(eventID, raid, e => (e.rangedSpacing = newValue), true),
		});
		new BooleanPicker<Raid>(damage, raid, {
			label: 'Raid pets',
			labelTooltip: `<p>The DPS bring pets to the melee pack: 2 hunter pets, a Felhunter, a Felguard and an Unholy Death Knight's Ghoul (25-man; a
				hunter pet and a Felhunter in 10-man). Like on 3.3.5, Wild Growth, Circle of Healing, Chain Heal, Prayer of Mending, Prayer of Healing and the
				Glyph of Holy Light heal a pet when it's lower than the players around it.</p>
				<p>Pets take 10% of the raid and group damage (Avoidance: -90% from creature AoE) and none of the targeted hits. Healers don't target them
				on purpose.</p>`,
			inline: true,
			changedEvent: changed,
			getValue: raid => !currentEncounter(raid).noPets,
			setValue: (eventID, raid, newValue) => editEncounter(eventID, raid, e => (e.noPets = !newValue), true),
		});
		new BooleanPicker<Raid>(damage, raid, {
			label: 'Full raid damage with fewer healers',
			labelTooltip:
				'By default a raid with empty healer slots (solo, or a small custom team) takes damage scaled to the healers present. Tick this to have them heal the whole raid\'s damage.',
			inline: true,
			changedEvent: changed,
			getValue: raid => currentEncounter(raid).fullDamage,
			setValue: (eventID, raid, newValue) => editEncounter(eventID, raid, e => (e.fullDamage = newValue), true),
		});
		liveText(damage, this, raid, () => {
			const encounter = currentEncounter(raid);
			const note = scalingNote(encounter, playerSpec);
			return `<b>${HEALING_ENCOUNTER_PRESETS.find(p => p.preset == encounter.preset)?.name || 'Custom'}:</b> ${presetTooltip(encounter.preset)}${note ? ` ${note}` : ''}`;
		});

		// Events.
		const events = section(this.body, 'Damage Events');
		const intro = document.createElement('p');
		intro.classList.add('raid-setup-note');
		intro.innerHTML = `The events of the preset above, at the selected phase and raid size, before Damage %. Each deals damage to part of the
			raid. Amounts are what lands after armor and resistances; damage taken reductions (Inspiration, Pain Suppression, ...) and shields
			still apply. Editing an event switches the preset to Custom, which keeps your events through phase changes.`;
		events.appendChild(intro);

		new ListPicker<Raid, DamageEvent>(events, raid, {
			extraCssClasses: ['damage-events-picker'],
			itemLabel: 'Damage Event',
			changedEvent: changed,
			getValue: raid => currentEncounter(raid).events,
			setValue: (eventID, raid, newValue) => editEncounter(eventID, raid, e => (e.events = newValue)),
			newItem: () =>
				DamageEvent.create({ label: 'New event', target: Target.Raid, pattern: Pattern.Periodic, amount: 1000, periodSeconds: 5, variance: 0.1 }),
			copyItem: (oldItem: DamageEvent) => DamageEvent.clone(oldItem),
			newItemPicker: (parent: HTMLElement, _: ListPicker<Raid, DamageEvent>, index: number, config: ListItemPickerConfig<Raid, DamageEvent>) =>
				new DamageEventPicker(parent, raid, index, config),
		});
	}
}

class DamageEventPicker extends Input<Raid, DamageEvent> {
	private readonly raid: Raid;
	private readonly index: number;

	private get event(): DamageEvent {
		return currentEncounter(this.raid).events[this.index] || DamageEvent.create();
	}

	private field<T>(apply: (e: DamageEvent, value: T) => void) {
		return (eventID: EventID, _: null, newValue: T) =>
			editEncounter(eventID, this.raid, encounter => {
				if (encounter.events[this.index]) {
					apply(encounter.events[this.index], newValue);
				}
			});
	}

	constructor(parent: HTMLElement, raid: Raid, index: number, config: ListItemPickerConfig<Raid, DamageEvent>) {
		super(parent, 'damage-event-picker-root', raid, config);
		this.raid = raid;
		this.index = index;
		this.rootElem.classList.add('d-flex', 'flex-wrap', 'gap-2');

		const changed = () => raid.healingEncounterChangeEmitter;
		const isDot = () => this.event.pattern == Pattern.Dot;
		const isOnce = () => this.event.pattern == Pattern.Once;

		new StringPicker<null>(this.rootElem, null, {
			label: 'Name',
			changedEvent: changed,
			getValue: () => this.event.label,
			setValue: this.field<string>((e, v) => (e.label = v)),
		});
		new EnumPicker<null>(this.rootElem, null, {
			label: 'Hits',
			values: TARGET_VALUES,
			changedEvent: changed,
			getValue: () => this.event.target,
			setValue: this.field<number>((e, v) => (e.target = v)),
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'How Many',
			labelTooltip: 'Raid members hit each time (Random Raid Members only).',
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.numTargets,
			setValue: this.field<number>((e, v) => (e.numTargets = v)),
			showWhen: () => this.event.target == Target.RandomRaid,
		});
		new EnumPicker<null>(this.rootElem, null, {
			label: 'Pattern',
			values: PATTERN_VALUES,
			changedEvent: changed,
			getValue: () => this.event.pattern,
			setValue: this.field<number>((e, v) => (e.pattern = v)),
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'Damage',
			labelTooltip: 'Damage of one hit (one tick for a DoT), before damage taken modifiers.',
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.amount,
			setValue: this.field<number>((e, v) => (e.amount = v)),
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'Variance',
			labelTooltip: 'Each hit is Damage x (1 +/- Variance), e.g. 0.1 for +/-10%.',
			float: true,
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.variance,
			setValue: this.field<number>((e, v) => (e.variance = v)),
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'Every (s)',
			labelTooltip: 'Seconds between hits, or between DoT applications.',
			float: true,
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.periodSeconds,
			setValue: this.field<number>((e, v) => (e.periodSeconds = v)),
			showWhen: () => !isOnce(),
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'Ticks',
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.ticks,
			setValue: this.field<number>((e, v) => (e.ticks = v)),
			showWhen: isDot,
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'Tick Every (s)',
			float: true,
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.tickSeconds,
			setValue: this.field<number>((e, v) => (e.tickSeconds = v)),
			showWhen: isDot,
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'Start (s)',
			labelTooltip: 'When the event begins. A single hit lands then; repeating hits start one period later.',
			float: true,
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.startSeconds,
			setValue: this.field<number>((e, v) => (e.startSeconds = v)),
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'End (s)',
			labelTooltip: 'When it stops; 0 means the end of the fight.',
			float: true,
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.endSeconds,
			setValue: this.field<number>((e, v) => (e.endSeconds = v)),
			showWhen: () => !isOnce(),
		});
		new NumberPicker<null>(this.rootElem, null, {
			label: 'Avoid Chance',
			labelTooltip: 'Chance (0-1) a hit is dodged, parried or missed, e.g. 0.3 for a tank against boss swings.',
			float: true,
			positive: true,
			changedEvent: changed,
			getValue: () => this.event.avoidChance,
			setValue: this.field<number>((e, v) => (e.avoidChance = v)),
			showWhen: () => !isDot(),
		});
		new EnumPicker<null>(this.rootElem, null, {
			label: 'School',
			values: SCHOOL_VALUES,
			changedEvent: changed,
			getValue: () => this.event.school,
			setValue: this.field<number>((e, v) => (e.school = v)),
		});
		new BooleanPicker<null>(this.rootElem, null, {
			label: 'Disabled',
			inline: true,
			changedEvent: changed,
			getValue: () => this.event.disabled,
			setValue: this.field<boolean>((e, v) => (e.disabled = v)),
		});

		this.init();
	}

	getInputElem(): HTMLElement | null {
		return this.rootElem;
	}
	getInputValue(): DamageEvent {
		return DamageEvent.clone(this.event);
	}
	setInputValue(_: DamageEvent) {
		// The sub-pickers read the raid's encounter themselves.
	}
}

