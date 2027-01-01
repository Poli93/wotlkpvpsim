import { FieldInfo, IMessageType } from '@protobuf-ts/runtime';
import tippy from 'tippy.js';
import { element } from 'tsx-vanilla';

import { Player, Raid, RaidSimRequest, SimOptions } from '../../proto/api.js';
import { APLListItem, APLPrepullAction, APLRotation } from '../../proto/apl.js';
import { Class, Debuffs, Encounter, EquipmentSpec, Glyphs, ItemSlot, ItemSpec, PartyBuffs, PseudoStat, RaidBuffs, Stat } from '../../proto/common.js';
import { Database } from '../../proto_utils/database.js';
import { SimResult } from '../../proto_utils/sim_result.js';
import { classGlyphsConfig, classTalentsConfig } from '../../talents/factory.js';

import { ResultComponent, ResultComponentConfig, SimResultData } from './result_component.js';

// One setting that differs between the reference run and the current run.
export interface SettingChange {
	section: string,
	name: string,
	before: string,
	after: string,
}

// Fields nobody needs to read: labels, data derived from other settings, and internal switches.
const skippedFields = new Set([
	'name',
	'database',
	'talents', // A spec's talents message; the talent string is compared instead.
	'random_seed', // New every run unless fixed.
	'debug',
	'debug_first_iteration',
	'is_test',
	'save_all_values',
	'interactive',
]);

const fieldLabels: Record<string, string> = {
	duration_variation: 'Duration ±',
	targets: 'Target',
	parties: 'Party',
	num_active_parties: 'Active parties',
	reaction_time_ms: 'Reaction time (ms)',
	channel_clip_delay_ms: 'Channel clip delay (ms)',
	ping_ms: 'Ping (ms)',
	batch_period_ms: 'Batch period (ms)',
	batch_drift_ms: 'Batch drift (ms)',
	spell_queue_window_ms: 'Spell queue window (ms)',
	disable_hostile_batching: 'Hostile batching off',
	disable_spell_queue_window: 'Spell queue window off',
	profession1: 'Profession 1',
	profession2: 'Profession 2',
};

// Player fields that read best as a section of their own, so their inner fields need no prefix.
const playerSections: Record<string, string> = {
	equipment: 'Gear',
	consumes: 'Consumables',
	bonus_stats: 'Bonus stats',
	buffs: 'Buffs',
	talents_string: 'Talents',
	glyphs: 'Glyphs',
	rotation: 'Rotation',
	cooldowns: 'Cooldowns',
	item_swap: 'Item swap',
	enable_item_swap: 'Item swap',
	relic_swap: 'Relic swap',
	enable_relic_swap: 'Relic swap',
	meta_gem_weave: 'Meta gem weave',
	healing_model: 'Healing model',
	profession1: 'Professions',
	profession2: 'Professions',
};

// "execute_proportion_20" -> "Execute proportion 20"
function humanizeField(name: string): string {
	if (fieldLabels[name]) {
		return fieldLabels[name];
	}
	const words = name.replace(/_/g, ' ').trim();
	return words.charAt(0).toUpperCase() + words.slice(1);
}

// "MainHand1" -> "Main Hand 1", "improvedEviscerate" -> "Improved Eviscerate"
function humanizeCamel(name: string): string {
	const words = name
		.replace(/([a-z])([A-Z0-9])/g, '$1 $2')
		.replace(/([0-9])([A-Za-z])/g, '$1 $2')
		.trim();
	return words.charAt(0).toUpperCase() + words.slice(1);
}

function enumName(field: FieldInfo & { kind: 'enum' }, value: number): string {
	const [typeName, enumObj, prefix] = field.T();
	const raw = (enumObj as any)[value];
	if (typeof raw != 'string') {
		return String(value);
	}
	const stripPrefix = prefix || typeName.split('.').pop() || '';
	const name = stripPrefix && raw.startsWith(stripPrefix) && raw.length > stripPrefix.length ? raw.slice(stripPrefix.length) : raw;
	return humanizeCamel(name);
}

function formatNumber(value: number): string {
	return Number.isInteger(value) ? String(value) : String(Number(value.toFixed(3)));
}

function formatScalar(value: any): string {
	if (typeof value == 'boolean') {
		return value ? 'on' : 'off';
	}
	if (typeof value == 'number') {
		return formatNumber(value);
	}
	if (value === undefined || value === null || value === '') {
		return 'none';
	}
	const str = String(value);
	return str.length > 40 ? str.slice(0, 37) + '…' : str;
}

function sameScalar(a: any, b: any): boolean {
	if (typeof a == 'number' && typeof b == 'number') {
		return Math.abs(a - b) < 1e-9;
	}
	return String(a ?? '') == String(b ?? '');
}

class RequestDiff {
	readonly changes: Array<SettingChange> = [];

	constructor(private readonly db: Database | null) { }

	private add(section: string, name: string, before: string, after: string) {
		this.changes.push({ section, name, before, after });
	}

	// Compares two messages of one type field by field. prefix names the path inside the section.
	diffMessage(type: IMessageType<any>, a: any, b: any, section: string, prefix: string) {
		// Stops at equal parts, which also ends recursion through self-nesting types (APL values).
		if (a == null && b == null) {
			return;
		}
		if (type.equals(a || type.create(), b || type.create())) {
			return;
		}
		const seenOneofs = new Set<string>();
		type.fields.forEach(field => {
			if (skippedFields.has(field.name)) {
				return;
			}
			if (field.oneof) {
				if (seenOneofs.has(field.oneof)) {
					return;
				}
				seenOneofs.add(field.oneof);
				const oa = a?.[field.oneof] || { oneofKind: undefined };
				const ob = b?.[field.oneof] || { oneofKind: undefined };
				if (oa.oneofKind != ob.oneofKind) {
					this.add(section, prefix + humanizeField(field.oneof), humanizeCamel(oa.oneofKind || 'none'), humanizeCamel(ob.oneofKind || 'none'));
				} else if (oa.oneofKind) {
					const chosen = type.fields.find(f => f.oneof == field.oneof && f.localName == oa.oneofKind)!;
					this.diffField(chosen, oa[oa.oneofKind], ob[ob.oneofKind], section, prefix);
				}
				return;
			}
			this.diffField(field, a?.[field.localName], b?.[field.localName], section, prefix);
		});
	}

	diffField(field: FieldInfo, a: any, b: any, section: string, prefix: string) {
		const label = prefix + humanizeField(field.name);

		if (field.kind == 'map') {
			if (JSON.stringify(a || {}) != JSON.stringify(b || {})) {
				this.add(section, label, 'set', 'changed');
			}
			return;
		}

		if (field.repeat) {
			const la: Array<any> = a || [];
			const lb: Array<any> = b || [];
			if (field.kind == 'message') {
				const T = field.T();
				if (la.length != lb.length) {
					this.add(section, label, `${la.length} entries`, `${lb.length} entries`);
				}
				for (let i = 0; i < Math.min(la.length, lb.length); i++) {
					this.diffMessage(T, la[i], lb[i], section, `${label} ${i + 1} › `);
				}
				return;
			}
			// Stat arrays are indexed by the Stat / PseudoStat enums: name the stat that moved.
			const statEnum = field.name == 'stats' ? Stat : field.name == 'pseudo_stats' ? PseudoStat : null;
			if (statEnum) {
				for (let i = 0; i < Math.max(la.length, lb.length); i++) {
					if (!sameScalar(la[i] || 0, lb[i] || 0)) {
						const statName = humanizeCamel(String((statEnum as any)[i] || i).replace(/^(Stat|PseudoStat)/, ''));
						this.add(section, `${label} › ${statName}`, formatScalar(la[i] || 0), formatScalar(lb[i] || 0));
					}
				}
				return;
			}
			const fmt = (list: Array<any>) => list.length ? list.map(v => field.kind == 'enum' ? enumName(field, v) : formatScalar(v)).join(', ') : 'none';
			if (fmt(la) != fmt(lb)) {
				this.add(section, label, fmt(la), fmt(lb));
			}
			return;
		}

		if (field.kind == 'message') {
			this.diffMessage(field.T(), a, b, section, label + ' › ');
			return;
		}

		if (field.kind == 'enum') {
			if ((a || 0) != (b || 0)) {
				this.add(section, label, enumName(field, a || 0), enumName(field, b || 0));
			}
			return;
		}

		if (!sameScalar(a, b)) {
			this.add(section, label, formatScalar(a), formatScalar(b));
		}
	}

	diffRequest(a: RaidSimRequest, b: RaidSimRequest) {
		this.diffRaid(a.raid || Raid.create(), b.raid || Raid.create());
		this.diffMessage(Encounter, a.encounter || Encounter.create(), b.encounter || Encounter.create(), 'Encounter', '');
		this.diffMessage(SimOptions, a.simOptions || SimOptions.create(), b.simOptions || SimOptions.create(), 'Sim options', '');
	}

	private diffRaid(a: Raid, b: Raid) {
		this.diffField(Raid.fields.find(f => f.name == 'num_active_parties')!, a.numActiveParties, b.numActiveParties, 'Raid', '');
		this.diffMessage(RaidBuffs, a.buffs, b.buffs, 'Raid buffs', '');
		this.diffMessage(Debuffs, a.debuffs, b.debuffs, 'Debuffs', '');

		// Players are matched by their raid slot; an empty slot holds a player of unknown class.
		const slots = (raid: Raid) => {
			const players = new Map<string, Player>();
			raid.parties.forEach((party, p) => party.players.forEach((player, i) => {
				if (player.class != Class.ClassUnknown) {
					players.set(`${p}.${i}`, player);
				}
			}));
			return players;
		};
		const pa = slots(a);
		const pb = slots(b);
		const multiPlayer = Math.max(pa.size, pb.size) > 1;
		new Set([...pa.keys(), ...pb.keys()]).forEach(slot => {
			const playerA = pa.get(slot);
			const playerB = pb.get(slot);
			const [p, i] = slot.split('.').map(Number);
			const who = multiPlayer ? `${(playerB || playerA)!.name || 'Player'} (party ${p + 1}) · ` : '';
			if (!playerA || !playerB) {
				this.add('Raid', `Party ${p + 1} slot ${i + 1}`, playerA?.name || 'empty', playerB?.name || 'empty');
				return;
			}
			this.diffPlayer(playerA, playerB, who);
		});

		for (let p = 0; p < Math.min(a.parties.length, b.parties.length); p++) {
			this.diffMessage(PartyBuffs, a.parties[p].buffs, b.parties[p].buffs, multiPlayer ? `Party ${p + 1} buffs` : 'Party buffs', '');
		}
	}

	private diffPlayer(a: Player, b: Player, who: string) {
		const seenOneofs = new Set<string>();
		Player.fields.forEach(field => {
			if (skippedFields.has(field.name)) {
				return;
			}
			const ownSection = playerSections[field.name];
			const section = who + (ownSection || (field.oneof ? 'Spec options' : 'Character'));
			switch (field.name) {
				case 'equipment':
					this.diffEquipment(a.equipment || EquipmentSpec.create(), b.equipment || EquipmentSpec.create(), section);
					return;
				case 'talents_string':
					this.diffTalents(b.class, a.talentsString, b.talentsString, section);
					return;
				case 'glyphs':
					this.diffGlyphs(b.class, a.glyphs || Glyphs.create(), b.glyphs || Glyphs.create(), section);
					return;
				case 'rotation':
					this.diffRotation(a.rotation || APLRotation.create(), b.rotation || APLRotation.create(), section);
					return;
			}
			if (field.oneof) {
				if (seenOneofs.has(field.oneof)) {
					return;
				}
				seenOneofs.add(field.oneof);
				const oa = (a as any)[field.oneof];
				const ob = (b as any)[field.oneof];
				if (oa.oneofKind != ob.oneofKind) {
					this.add(who + 'Character', 'Spec', humanizeCamel(oa.oneofKind || 'none'), humanizeCamel(ob.oneofKind || 'none'));
				} else if (oa.oneofKind) {
					const chosen = Player.fields.find(f => f.oneof == field.oneof && f.localName == oa.oneofKind)!;
					this.diffMessage((chosen as any).T(), oa[oa.oneofKind], ob[ob.oneofKind], section, '');
				}
				return;
			}
			const value = (p: Player) => (p as any)[field.localName];
			if (ownSection && field.kind == 'message') {
				this.diffMessage(field.T(), value(a), value(b), section, '');
			} else {
				this.diffField(field, value(a), value(b), section, '');
			}
		});
	}

	private itemName(spec: ItemSpec): string {
		if (!spec.id) {
			return 'empty';
		}
		return this.db?.lookupItemSpec(spec)?.item.name || `item ${spec.id}`;
	}

	private enchantName(spec: ItemSpec): string {
		if (!spec.enchant) {
			return 'none';
		}
		return this.db?.lookupItemSpec(spec)?.enchant?.name || `enchant ${spec.enchant}`;
	}

	private gemName(gemId: number): string {
		if (!gemId) {
			return 'empty';
		}
		return this.db?.lookupGem(gemId)?.name || `gem ${gemId}`;
	}

	private diffEquipment(a: EquipmentSpec, b: EquipmentSpec, section: string) {
		for (let i = 0; i < Math.max(a.items.length, b.items.length); i++) {
			const ia = a.items[i] || ItemSpec.create();
			const ib = b.items[i] || ItemSpec.create();
			const slot = humanizeCamel(String(ItemSlot[i] || `Slot ${i}`).replace(/^ItemSlot/, ''));
			if (ia.id != ib.id) {
				this.add(section, slot, this.itemName(ia), this.itemName(ib));
				continue;
			}
			if (ia.enchant != ib.enchant) {
				this.add(section, `${slot} enchant`, this.enchantName(ia), this.enchantName(ib));
			}
			for (let g = 0; g < Math.max(ia.gems.length, ib.gems.length); g++) {
				if ((ia.gems[g] || 0) != (ib.gems[g] || 0)) {
					this.add(section, `${slot} socket ${g + 1}`, this.gemName(ia.gems[g] || 0), this.gemName(ib.gems[g] || 0));
				}
			}
		}
	}

	private diffTalents(playerClass: Class, a: string, b: string, section: string) {
		if ((a || '') == (b || '')) {
			return;
		}
		const trees = classTalentsConfig[playerClass] || [];
		const points = (str: string) => trees.map((_, t) => [...((str || '').split('-')[t] || '')].map(c => parseInt(c) || 0));
		const pa = points(a);
		const pb = points(b);
		const split = (pts: Array<Array<number>>) => pts.map(tree => tree.reduce((sum, p) => sum + p, 0)).join('/');
		if (split(pa) != split(pb)) {
			this.add(section, 'Points', split(pa), split(pb));
		}
		trees.forEach((tree, t) => tree.talents.forEach((talent, i) => {
			const before = pa[t][i] || 0;
			const after = pb[t][i] || 0;
			if (before != after) {
				this.add(section, humanizeCamel(String(talent.fieldName || `${tree.name} ${i + 1}`)), `${before}/${talent.maxPoints}`, `${after}/${talent.maxPoints}`);
			}
		}));
		if (!trees.length) {
			this.add(section, 'Talents', a || 'none', b || 'none');
		}
	}

	private diffGlyphs(playerClass: Class, a: Glyphs, b: Glyphs, section: string) {
		const config = classGlyphsConfig[playerClass];
		const compare = (kind: 'major' | 'minor', names: Record<number, { name: string }> | undefined) => {
			const ids = (g: Glyphs) => [1, 2, 3].map(n => (g as any)[`${kind}${n}`] as number).filter(id => id);
			const before = ids(a);
			const after = ids(b);
			const removed = before.filter(id => !after.includes(id));
			const added = after.filter(id => !before.includes(id));
			if (!removed.length && !added.length) {
				return;
			}
			const name = (id: number) => names?.[id]?.name || `glyph ${id}`;
			this.add(section, kind == 'major' ? 'Major' : 'Minor', removed.map(name).join(', ') || 'none', added.map(name).join(', ') || 'none');
		};
		compare('major', config?.majorGlyphs);
		compare('minor', config?.minorGlyphs);
	}

	// An APL is a list of nested actions; naming each changed action is beyond a one-line summary,
	// so lists report how many actions were added and removed.
	private diffRotation(a: APLRotation, b: APLRotation, section: string) {
		if (APLRotation.equals(a, b)) {
			return;
		}
		this.diffField(APLRotation.fields.find(f => f.name == 'type')!, a.type, b.type, section, '');

		const diffList = <T extends object>(name: string, type: IMessageType<T>, la: Array<T>, lb: Array<T>) => {
			const ja = la.map(item => type.toJsonString(item));
			const jb = lb.map(item => type.toJsonString(item));
			if (ja.join('\n') == jb.join('\n')) {
				return;
			}
			const remaining = [...jb];
			let removed = 0;
			ja.forEach(item => {
				const idx = remaining.indexOf(item);
				if (idx == -1) {
					removed++;
				} else {
					remaining.splice(idx, 1);
				}
			});
			const added = remaining.length;
			const parts = [];
			if (added) parts.push(`${added} added`);
			if (removed) parts.push(`${removed} removed or edited`);
			if (!parts.length) parts.push('reordered');
			this.add(section, name, `${la.length} actions`, `${lb.length} actions (${parts.join(', ')})`);
		};
		diffList('Prepull actions', APLPrepullAction, a.prepullActions, b.prepullActions);
		diffList('Priority list', APLListItem, a.priorityList, b.priorityList);

		const other = (name: string, va: any, vb: any) => {
			if (JSON.stringify(va) != JSON.stringify(vb)) {
				this.add(section, name, 'set', 'changed');
			}
		};
		other('Variables', a.valueVariables, b.valueVariables);
		other('Groups', a.groups, b.groups);
		const simple = APLRotation.fields.find(f => f.name == 'simple')!;
		this.diffField(simple, a.simple, b.simple, section, 'Simple › ');
	}
}

// Lists the settings that differ between the reference run and the current run.
export async function diffSimRequests(reference: RaidSimRequest, current: RaidSimRequest): Promise<Array<SettingChange>> {
	let db: Database | null = null;
	try {
		db = await Database.get();
	} catch (e) {
		// Without the item database, gear shows item ids instead of names.
	}
	const diff = new RequestDiff(db);
	diff.diffRequest(reference, current);
	return diff.changes;
}

// The same two-sample z-test WoWSims runs on the topline DPS difference (raid_sim_action.ts):
// the difference counts as significant when it is more than 1.96 standard errors.
function zTest(resultData: SimResultData): { z: number, isDiff: boolean } | null {
	const ref = resultData.referenceResult!;
	const cur = resultData.result;
	const dps = (result: SimResult) => {
		const players = result.getPlayers(resultData.filter);
		return players.length == 1 ? players[0].dps : result.raidMetrics.dps;
	};
	const a = dps(ref);
	const b = dps(cur);
	if (!ref.iterations || !cur.iterations || !a || !b) {
		return null;
	}
	const denom = Math.sqrt(a.stdev ** 2 / ref.iterations + b.stdev ** 2 / cur.iterations);
	if (!denom) {
		return null;
	}
	const z = Math.abs((b.avg - a.avg) / denom);
	return { z, isDiff: z > 1.96 };
}

const collapsedLimit = 8;

// "What changed" panel: the settings that differ from the reference run and whether the DPS
// difference is significant.
export class ReferenceChanges extends ResultComponent {
	// The current/reference pair the user closed the panel for; shared by the panels on each tab.
	private static dismissedPair: string | null = null;

	private renderToken = 0;

	constructor(config: ResultComponentConfig) {
		config.rootCssClass = 'reference-changes-root';
		super(config);
		this.rootElem.classList.add('hide');
	}

	protected usesReference(): boolean {
		return true;
	}

	async onSimResult(resultData: SimResultData) {
		const token = ++this.renderToken;
		if (!resultData.referenceResult) {
			this.rootElem.classList.add('hide');
			this.rootElem.textContent = '';
			return;
		}

		const ref = resultData.referenceResult;
		const cur = resultData.result;
		const pair = `${ref.raidMetrics.dps.avg}|${ref.raidMetrics.dps.stdev}|${cur.raidMetrics.dps.avg}|${cur.raidMetrics.dps.stdev}`;
		// Right after "Use as reference" both are the same run: nothing to compare yet.
		const sameRun = ref.raidMetrics.dps.avg == cur.raidMetrics.dps.avg && RaidSimRequest.equals(ref.request, cur.request);
		if (sameRun || pair == ReferenceChanges.dismissedPair) {
			this.rootElem.classList.add('hide');
			this.rootElem.textContent = '';
			return;
		}

		const changes = await diffSimRequests(ref.request, cur.request);
		if (token != this.renderToken) {
			return;
		}
		this.render(changes, zTest(resultData));

		const close = (
			<a href="javascript:void(0)" className="reference-changes-close" aria-label="Hide">
				<i className="fas fa-times"></i>
			</a>
		) as HTMLElement;
		close.addEventListener('click', () => {
			ReferenceChanges.dismissedPair = pair;
			this.rootElem.classList.add('hide');
		});
		tippy(close, { content: 'Hide until the next sim', ignoreAttributes: true });
		this.rootElem.prepend(close);
	}

	private render(changes: Array<SettingChange>, test: { z: number, isDiff: boolean } | null) {
		this.rootElem.textContent = '';
		this.rootElem.classList.remove('hide');

		const list = (<ul className="reference-changes-list"></ul>) as HTMLElement;
		changes.forEach((change, i) => {
			list.appendChild(
				<li className={i >= collapsedLimit ? 'reference-changes-extra hide' : ''}>
					<span className="reference-changes-section">{change.section}</span>
					<span className="reference-changes-name">{change.name}:</span>
					<span className="reference-changes-before">{change.before}</span>
					<span className="reference-changes-arrow">→</span>
					<span className="reference-changes-after">{change.after}</span>
				</li>,
			);
		});

		const title = changes.length
			? `What changed vs the reference (${changes.length})`
			: 'No setting changes vs the reference';
		this.rootElem.appendChild(<div className="reference-changes-title">{title}</div>);
		if (changes.length) {
			this.rootElem.appendChild(list);
		}
		if (changes.length > collapsedLimit) {
			const more = (<a href="javascript:void(0)" className="reference-changes-more">{`Show ${changes.length - collapsedLimit} more`}</a>) as HTMLElement;
			more.addEventListener('click', () => {
				list.querySelectorAll('.reference-changes-extra').forEach(e => e.classList.remove('hide'));
				more.remove();
			});
			this.rootElem.appendChild(more);
		}

		if (test) {
			const verdict = test.isDiff ? 'significantly different' : 'not significantly different';
			this.rootElem.appendChild(
				<div className="reference-changes-noise">{`Difference is ${verdict} (Z = ${test.z.toFixed(3)}).`}</div>,
			);
		}
	}
}
