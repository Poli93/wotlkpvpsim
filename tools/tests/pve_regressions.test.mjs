import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import vm from 'node:vm';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import { build } from 'esbuild';
const require = createRequire(import.meta.url);
const __dirname = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(__dirname, '../..');
// Test real model/importer/edit methods without constructing Bootstrap panels.
// Private editor classes are exposed only in this test bundle.
const bundle = await build({
	stdin: { contents: `
		export { Encounter } from './ui/core/encounter.ts';
		export { TargetPicker, TargetInputPicker, ALL_TARGET_STATS } from './ui/core/components/encounter_picker.ts';
		export { Individual80UImporter, IndividualWarmaneImporter, IndividualWarmaneAutoImporter, parseWarmaneCharacterClass } from './ui/core/components/importers.ts';
		export { TypedEvent } from './ui/core/typed_event.ts';
		export { Class, Encounter as EncounterProto, Target, TargetInput, InputType, Stat, PresetEncounter, PresetTarget } from './ui/core/proto/common.ts';
	`, resolveDir: root, loader: 'ts' },
	bundle: true, platform: 'node', format: 'cjs', jsx: 'transform',
	tsconfig: path.join(__dirname, 'tsconfig.json'), external: ['bootstrap'], write: false,
	plugins: [{ name: 'expose-editor-methods', setup(build) {
		build.onLoad({ filter: /[\\/]encounter_picker\.ts$/ }, args => ({ contents: readFileSync(args.path, 'utf8') + '\nexport { TargetPicker, TargetInputPicker, ALL_TARGET_STATS };', loader: 'ts' }));
		build.onLoad({ filter: /[\\/]importers\.ts$/ }, args => ({ contents: readFileSync(args.path, 'utf8') + '\nexport { parseWarmaneCharacterClass };', loader: 'ts' }));
	} }],
});
let documentFixture;
const compiled = { exports: {} };
vm.runInNewContext(bundle.outputFiles[0].text, {
	module: compiled, exports: compiled.exports, require: name => name === 'bootstrap' ? {} : require(name),
	console, URL, TextEncoder, TextDecoder,
	window: { location: new URL('http://localhost:3333/wotlk/rogue/') },
	DOMParser: class { parseFromString() { return documentFixture; } },
});
const api = compiled.exports;
const plain = value => JSON.parse(JSON.stringify(value));

test('explicit PvE preset is atomic, detached, and clears timed health/script settings', () => {
	const encounter = new api.Encounter({});
	assert.equal(encounter.getDuration(), 180);
	assert.equal(encounter.primaryTarget.level, 83);
	encounter.setDuration(api.TypedEvent.nextEventID(), 125);
	encounter.setUseHealth(api.TypedEvent.nextEventID(), true);
	encounter.targets[0].stats[api.Stat.StatHealth] = 100000;
	encounter.applyPreset(api.TypedEvent.nextEventID(), api.PresetEncounter.create({ duration: 45, noExecutePhase: true,
		targets: [api.PresetTarget.create({ target: api.Target.create({ id: 123, level: 83, minBaseDamage: 65000,
			targetInputs: [api.TargetInput.create({ label: 'Scripted input', numberValue: 3 })] }) })] }));
	const seen = [];
	encounter.changeEmitter.on(() => seen.push([encounter.getDuration(), encounter.getUseHealth(), encounter.primaryTarget.level]));
	encounter.applyWarmanePvePreset(api.TypedEvent.nextEventID());
	assert.ok(seen.length > 0);
	assert.ok(seen.every(row => row[0] === 300 && row[1] === false && row[2] === 83));
	assert.equal(encounter.getDurationVariation(), 0);
	assert.equal(encounter.getExecuteProportion20(), 0.2);
	assert.equal(encounter.getExecuteProportion25(), 0.25);
	assert.equal(encounter.getExecuteProportion35(), 0.35);
	assert.equal(encounter.hasHealthLimit(), false);
	const target = encounter.primaryTarget;
	assert.equal(target.stats[api.Stat.StatArmor], 10643);
	assert.equal(target.stats[api.Stat.StatHealth], 0);
	assert.equal(target.stats[api.Stat.StatResilience], 0);
	assert.equal(target.id, 0);
	assert.equal(target.minBaseDamage, 0);
	assert.equal(target.tankIndex, -1);
	assert.deepEqual(plain(target.targetInputs), []);
	const other = api.Encounter.warmanePveTargetProto();
	other.stats[api.Stat.StatArmor] = 1;
	assert.equal(encounter.primaryTarget.stats[api.Stat.StatArmor], 10643);
	encounter.applyPreset(api.TypedEvent.nextEventID(), api.PresetEncounter.create({ targets: [api.PresetTarget.create({ target })] }));
	assert.equal(encounter.getDuration(), 300, 'old timed preset must not restore its previous duration');
	const restored = new api.Encounter({});
	restored.fromProto(api.TypedEvent.nextEventID(), api.EncounterProto.fromBinary(api.EncounterProto.toBinary(encounter.toProto())));
	assert.equal(restored.getDuration(), 300);
	assert.equal(restored.getUseHealth(), false);
});

test('editing advanced target fields preserves the NPC name and metadata', () => {
	const encounter = new api.Encounter({});
	encounter.targets[0].name = 'Raid encounter NPC';
	const original = encounter.primaryTarget;
	const picker = Object.create(api.TargetPicker.prototype);
	picker.encounter = encounter; picker.targetIndex = 0;
	const fields = { aiPicker: 'id', levelPicker: 'level', mobTypePicker: 'mobType', pvpModePicker: 'pvpMode', tankIndexPicker: 'tankIndex',
		swingSpeedPicker: 'swingSpeed', minBaseDamagePicker: 'minBaseDamage', suppressDodgePicker: 'suppressDodge', dualWieldPicker: 'dualWield',
		dwMissPenaltyPicker: 'dualWieldPenalty', parryHastePicker: 'parryHaste', spellSchoolPicker: 'spellSchool', damageSpreadPicker: 'damageSpread', targetInputPickers: 'targetInputs' };
	for (const [field, protoField] of Object.entries(fields)) picker[field] = { getInputValue: () => protoField === 'level' ? 82 : original[protoField] };
	picker.statPickers = api.ALL_TARGET_STATS.map(({ stat }) => ({ getInputValue: () => original.stats[stat] || 0 }));
	const edited = picker.getInputValue();
	assert.equal(edited.level, 82);
	assert.equal(edited.name, 'Raid encounter NPC');
	assert.equal(encounter.primaryTarget.level, 83, 'editor result must not mutate the source before applying');
});

test('editing scripted target input preserves its label, type and tooltip', () => {
	const encounter = new api.Encounter({});
	encounter.targets[0].targetInputs = [api.TargetInput.create({ label: 'Raid damage', tooltip: 'Boss script scale', inputType: api.InputType.Number, numberValue: 2 })];
	const picker = Object.create(api.TargetInputPicker.prototype);
	picker.encounter = encounter; picker.targetIndex = 0; picker.targetInputIndex = 0;
	picker.numberPicker = { getInputValue: () => 4 }; picker.boolPicker = null;
	const edited = picker.getInputValue();
	assert.equal(edited.numberValue, 4);
	assert.equal(edited.label, 'Raid damage');
	assert.equal(edited.tooltip, 'Boss script scale');
	assert.equal(edited.inputType, api.InputType.Number);
});

test('80 Upgrades retains empty socket positions and awaits import completion', async () => {
	const importer = Object.create(api.Individual80UImporter.prototype);
	importer.simUI = { sim: { db: { lookupEquipmentSpec: () => ({}) } } };
	let equipment, complete;
	importer.finishIndividualImport = async (...args) => { equipment = args[3]; await new Promise(resolve => { complete = resolve; }); };
	let settled = false;
	const pending = importer.onImport(JSON.stringify({ character: { level: 80, gameClass: 'Rogue', race: 'Orc' },
		items: [{ id: 47688, gems: [{ id: 41398 }, null, { id: 49110 }] }] })).then(() => { settled = true; });
	await new Promise(resolve => setImmediate(resolve));
	assert.deepEqual(plain(equipment.items[0].gems), [41398, 0, 49110]);
	assert.equal(settled, false);
	complete(); await pending;
	assert.equal(settled, true);
});

test('Warmane imports reject a different class before changing gear', async () => {
	documentFixture = { querySelector: selector => selector === '.level-race-class' ? { textContent: 'Level 80 Orc Warlock' } : null };
	const importer = Object.create(api.IndividualWarmaneImporter.prototype);
	importer.simUI = { player: { getClass: () => api.Class.ClassRogue } };
	importer.finishIndividualImport = () => { throw new Error('must not change character'); };
	await assert.rejects(importer.processWarmaneHtml('fixture', null), /Wrong Class/);
	assert.throws(() => api.parseWarmaneCharacterClass({ querySelector: () => null }), /Could not read/);
});

test('pasted Armory gems retain holes and report unknown IDs without guessing', () => {
	const column = { classList: { contains: cls => cls === 'item-left' }, children: [] };
	const slot = { parentElement: column }; column.children.push(slot);
	const item = { getAttribute: () => 'item=47688&ench=3817&gems=3628:0:999999:3879', closest: () => slot };
	documentFixture = {
		querySelector: selector => selector === '.level-race-class' ? { textContent: 'Level 80 Orc Rogue' } : null,
		querySelectorAll: selector => selector === 'a[rel^="item="]' ? [item] : [],
	};
	const importer = Object.create(api.IndividualWarmaneAutoImporter.prototype);
	const parsed = importer.parseWarmaneProfileHtml('fixture');
	assert.deepEqual(plain(parsed.equipmentSpec.items[0].gems), [41398, 0, 0, 49110]);
	assert.deepEqual(plain(parsed.unmappedGemEnchants), [999999]);
	column.classList.contains = () => false;
	assert.throws(() => importer.parseWarmaneProfileHtml('fixture'), /No equipped item slots/);
});
