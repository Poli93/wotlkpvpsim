import { JsonObject } from '@protobuf-ts/runtime';
import pako from 'pako';

import { IndividualSimUI } from '../individual_sim_ui';
import {
	Class,
	EquipmentSpec,
	Glyphs,
	ItemSlot,
	ItemSpec,
	Profession,
	Race,
	Spec,
} from '../proto/common';
import { IndividualSimSettings } from '../proto/ui';
import { Database } from '../proto_utils/database';
import { classNames, nameToClass, nameToProfession,nameToRace } from '../proto_utils/names';
import { getTalentPoints, getTalentTree } from '../proto_utils/utils';
import { SimSettingCategories } from '../sim';
import { SimUI } from '../sim_ui';
import { classGlyphsConfig, talentSpellIdsToTalentString } from '../talents/factory';
import { GlyphConfig } from '../talents/glyphs_picker';
import { TypedEvent } from '../typed_event';
import { buf2hex, getEnumValues } from '../utils';
import { BaseModal } from './base_modal';
import { addImportExportTitleIcon, IMPORT_EXPORT_ICONS, ImportExportIcon } from './import_export_icons';
import { WARMANE_GEM_MAP } from '../constants/warmane_gems.js';

export abstract class Importer extends BaseModal {
	protected readonly textElem: HTMLTextAreaElement;
	protected readonly descriptionElem: HTMLElement;
	protected readonly importButton: HTMLButtonElement;
	private readonly includeFile: boolean;

	constructor(parent: HTMLElement, simUI: SimUI, title: string, includeFile: boolean, icon?: ImportExportIcon) {
		super(parent, 'importer', { title: title, footer: true });
		if (icon) addImportExportTitleIcon(this.header, icon);
		this.includeFile = includeFile;
		const uploadInputId = 'upload-input-' + title.toLowerCase().replaceAll(' ', '-');

		this.body.innerHTML = `
			<div class="import-description"></div>
			<textarea spellCheck="false" class="importer-textarea form-control"></textarea>
		`;
		this.footer!.innerHTML = `
			${
				this.includeFile
					? `
				<label for="${uploadInputId}" class="importer-button btn btn-primary upload-button me-2">
					<i class="fas fa-file-arrow-up"></i>
					Upload File
				</label>
				<input type="file" id="${uploadInputId}" class="importer-upload-input d-none" hidden>
			`
					: ''
			}
			<button class="importer-button btn btn-primary import-button">
				<i class="fa fa-download"></i>
				Import
			</button>
		`;

		this.textElem = this.rootElem.getElementsByClassName('importer-textarea')[0] as HTMLTextAreaElement;
		this.descriptionElem = this.rootElem.getElementsByClassName('import-description')[0] as HTMLElement;

		if (this.includeFile) {
			const uploadInput = this.rootElem.getElementsByClassName('importer-upload-input')[0] as HTMLButtonElement;
			uploadInput.addEventListener('change', async event => {
				const data: string = await (event as any).target.files[0].text();
				this.textElem.textContent = data;
			});
		}

		this.importButton = this.rootElem.getElementsByClassName('import-button')[0] as HTMLButtonElement;
		this.importButton.addEventListener('click', async () => {
			try {
				await this.onImport(this.textElem.value || '');
			} catch (error: any) {
				alert(`Import error:
${error?.message}`);
			}
		});
	}

	abstract onImport(data: string): Promise<void>;

	protected async finishIndividualImport<SpecType extends Spec>(
		simUI: IndividualSimUI<SpecType>,
		charClass: Class,
		race: Race,
		equipmentSpec: EquipmentSpec,
		talentsStr: string,
		glyphs: Glyphs | null,
		// null = this source doesn't carry professions, leave them alone; [] = the character has none.
		professions: Array<Profession> | null,
	): Promise<void> {
		const playerClass = simUI.player.getClass();
		if (charClass != playerClass) {
			throw new Error(`Wrong Class! Expected ${classNames.get(playerClass)} but found ${classNames.get(charClass)}!`);
		}

		await Database.loadLeftoversIfNecessary(equipmentSpec);

		const gear = simUI.sim.db.lookupEquipmentSpec(equipmentSpec);

		const expectedEnchantIds = equipmentSpec.items.map(item => item.enchant);
		const foundEnchantIds = gear.asSpec().items.map(item => item.enchant);
		const missingEnchants = expectedEnchantIds.filter(expectedId => expectedId != 0 && !foundEnchantIds.includes(expectedId));

		const expectedItemIds = equipmentSpec.items.map(item => item.id);
		const foundItemIds = gear.asSpec().items.map(item => item.id);
		const missingItems = expectedItemIds.filter(expectedId => expectedId != 0 && !foundItemIds.includes(expectedId));
		const foundGemIds = gear.asSpec().items.flatMap(item => item.gems);
		const missingGems = equipmentSpec.items.flatMap(item => item.gems).filter(id => id != 0 && !foundGemIds.includes(id));

		// Now update settings using the parsed values.
		const eventID = TypedEvent.nextEventID();
		TypedEvent.freezeAllAndDo(() => {
			simUI.player.setRace(eventID, race);
			simUI.player.setGear(eventID, gear);
			if (talentsStr && talentsStr != '--') {
				simUI.player.setTalentsString(eventID, talentsStr);
			}
			if (glyphs) {
				simUI.player.setGlyphs(eventID, glyphs);
			}
			if (professions) {
				simUI.player.setProfessions(eventID, professions);
			}
		});

		this.close();

		if (missingItems.length == 0 && missingEnchants.length == 0 && missingGems.length == 0) {
			alert('Import successful!');
		} else {
			alert(
				'Import successful, but the following IDs were not found in the sim database:' +
					(missingItems.length == 0 ? '' : '\n\nItems: ' + missingItems.join(', ')) +
					(missingEnchants.length == 0 ? '' : '\n\nEnchants: ' + missingEnchants.join(', ')) +
					(missingGems.length == 0 ? '' : '\n\nGems: ' + [...new Set(missingGems)].join(', ')),
			);
		}
	}
}

interface UrlParseData {
	settings: IndividualSimSettings;
	categories: Array<SimSettingCategories>;
}

// For now this just holds static helpers to match the exporter, so it doesn't extend Importer.
export class IndividualLinkImporter {
	// Exclude UISettings by default, since most users don't intend to export those.
	static readonly DEFAULT_CATEGORIES = getEnumValues(SimSettingCategories).filter(c => c != SimSettingCategories.UISettings) as Array<SimSettingCategories>;

	static readonly CATEGORY_PARAM = 'i';
	static readonly CATEGORY_KEYS: Map<SimSettingCategories, string> = (() => {
		const map = new Map();
		// Use single-letter abbreviations since these will be included in sim links.
		map.set(SimSettingCategories.Gear, 'g');
		map.set(SimSettingCategories.Talents, 't');
		map.set(SimSettingCategories.Rotation, 'r');
		map.set(SimSettingCategories.Consumes, 'c');
		map.set(SimSettingCategories.Miscellaneous, 'm');
		map.set(SimSettingCategories.External, 'x');
		map.set(SimSettingCategories.Encounter, 'e');
		map.set(SimSettingCategories.UISettings, 'u');
		return map;
	})();

	static tryParseUrlLocation(location: Location): UrlParseData | null {
		let hash = location.hash;
		if (hash.length <= 1) {
			return null;
		}

		// Remove leading '#'
		hash = hash.substring(1);
		const settings = IndividualLinkImporter.decodeSettings(hash);

		let exportCategories = IndividualLinkImporter.DEFAULT_CATEGORIES;
		const urlParams = new URLSearchParams(window.location.search);
		if (urlParams.has(IndividualLinkImporter.CATEGORY_PARAM)) {
			const categoryChars = urlParams.get(IndividualLinkImporter.CATEGORY_PARAM)!.split('');
			exportCategories = categoryChars
				.map(char => [...IndividualLinkImporter.CATEGORY_KEYS.entries()].find(e => e[1] == char))
				.filter(e => e)
				.map(e => e![0]);
		}

		return {
			settings: settings,
			categories: exportCategories,
		};
	}

	// Inverse of IndividualLinkExporter.encodeSettings.
	static decodeSettings(encoded: string): IndividualSimSettings {
		const binary = atob(encoded);
		const bytes = new Uint8Array(binary.length);
		for (let i = 0; i < bytes.length; i++) {
			bytes[i] = binary.charCodeAt(i);
		}

		const settingsBytes = pako.inflate(bytes);
		return IndividualSimSettings.fromBinary(settingsBytes);
	}
}

export class IndividualJsonImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;
	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		super(parent, simUI, 'JSON Import', true, IMPORT_EXPORT_ICONS.json);
		this.simUI = simUI;

		this.descriptionElem.innerHTML = `
			<p>Import settings from a JSON file, which can be created using the JSON Export feature.</p>
			<p>To import, upload the file or paste the text below, then click, 'Import'.</p>
		`;
	}

	async onImport(data: string) {
		const proto = IndividualSimSettings.fromJsonString(data, { ignoreUnknownFields: true });
		if (proto.player?.equipment) {
			await Database.loadLeftoversIfNecessary(proto.player.equipment);
		}
		if (this.simUI.isWithinRaidSim) {
			if (proto.player) {
				this.simUI.player.fromProto(TypedEvent.nextEventID(), proto.player);
			}
		} else {
			this.simUI.fromProto(TypedEvent.nextEventID(), proto);
		}
		this.close();
	}
}

export class Individual80UImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;
	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		super(parent, simUI, '80 Upgrades Import', true, IMPORT_EXPORT_ICONS.eightyUpgrades);
		this.simUI = simUI;

		this.descriptionElem.innerHTML = `
			<p>
				Import settings from <a href="https://eightyupgrades.com" target="_blank">Eighty Upgrades</a>.
			</p>
			<p>
				This feature imports gear, race, and (optionally) talents. It does NOT import buffs, debuffs, consumes, rotation, or custom stats.
			</p>
			<p>
				To import, paste the output from the site's export option below and click, 'Import'.
			</p>
		`;
	}

	async onImport(data: string) {
		const importJson = JSON.parse(data);

		// Parse all the settings.
		const charLevel = importJson?.character?.level;
		const hasReforge = importJson?.items?.some((item: any) => !!item?.reforge);
		const hasMastery = importJson?.stats?.masteryRating > 0;

		if ((charLevel && charLevel > 80) || hasReforge || hasMastery) {
			throwCataError();
		}

		const charClass = nameToClass((importJson?.character?.gameClass as string) || '');
		if (charClass == Class.ClassUnknown) {
			throw new Error('Could not parse Class!');
		}

		const race = nameToRace((importJson?.character?.race as string) || '');
		if (race == Race.RaceUnknown) {
			throw new Error('Could not parse Race!');
		}

		let talentsStr = '';
		if (importJson?.talents?.length > 0) {
			const talentIds = (importJson.talents as Array<any>).map(talentJson => talentJson.spellId);
			talentsStr = talentSpellIdsToTalentString(charClass, talentIds);
		}

		const equipmentSpec = EquipmentSpec.create();
		(importJson.items as Array<any>).forEach(itemJson => {
			const itemSpec = ItemSpec.create();
			itemSpec.id = itemJson.id;
			if (itemJson.enchant?.id) {
				itemSpec.enchant = itemJson.enchant.id;
			}
			if (itemJson.gems) {
				itemSpec.gems = (itemJson.gems as Array<any>).map(gemJson => gemJson?.id || 0);
			}
			equipmentSpec.items.push(itemSpec);
		});

		const gear = this.simUI.sim.db.lookupEquipmentSpec(equipmentSpec);

		await this.finishIndividualImport(this.simUI, charClass, race, equipmentSpec, talentsStr, null, null);
	}
}

export class IndividualWowheadGearPlannerImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;
	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		super(parent, simUI, 'Wowhead Import', true, IMPORT_EXPORT_ICONS.wowhead);
		this.simUI = simUI;

		this.descriptionElem.innerHTML = `
			<p>
				Import settings from <a href="https://www.wowhead.com/wotlk/gear-planner" target="_blank">Wowhead Gear Planner</a>.
			</p>
			<p>
				This feature imports gear, race, and (optionally) talents. It does NOT import buffs, debuffs, consumes, rotation, or custom stats.
			</p>
			<p>
				To import, paste the gear planner link below and click, 'Import'.
			</p>
		`;
	}

	async onImport(url: string) {
		const isCataUrl = url.includes('wowhead.com/cata');
		if (isCataUrl) {
			throwCataError();
		}

		const match = url.match(/www\.wowhead\.com\/wotlk\/gear-planner\/([a-z\-]+)\/([a-z\-]+)\/([a-zA-Z0-9_\-]+)/);
		if (!match) {
			throw new Error(`Invalid WowHead URL ${url}, must look like "https://www.wowhead.com/wotlk/gear-planner/CLASS/RACE/XXXX"`);
		}

		// Parse all the settings.
		const charClass = nameToClass(match[1].replaceAll('-', ''));
		if (charClass == Class.ClassUnknown) {
			throw new Error('Could not parse Class: ' + match[1]);
		}

		const race = nameToRace(match[2].replaceAll('-', ''));
		if (race == Race.RaceUnknown) {
			throw new Error('Could not parse Race: ' + match[2]);
		}

		const base64Data = match[3].replaceAll('_', '/').replaceAll('-', '+');
		//console.log('Base64: ' + base64Data);
		const data = Uint8Array.from(atob(base64Data), c => c.charCodeAt(0));
		//console.log('Hex: ' + buf2hex(data));

		// Binary schema
		// Byte 00: ??
		// Byte 01: ?? Seems related to aesthetics (e.g. body type)
		// Byte 02: 8-bit Player Level
		// Byte 03: 8-bit length of talents bytes
		// Next N Bytes: Talents in hex string format

		// Talent hex string looks like '230005232100330150323102505321f03f023203001f'
		// Just like regular wowhead talents string except 'f' instead of '-'.
		const numTalentBytes = data[3];
		const talentBytes = data.subarray(4, 4 + numTalentBytes);
		const talentsHexStr = buf2hex(talentBytes);
		//console.log('Talents hex: ' + talentsHexStr);
		const talentsStr = talentsHexStr.split('f').slice(0, 3).join('-');
		//console.log('Talents: ' + talentsStr);

		let cur = 4 + numTalentBytes;
		const numGlyphBytes = data[cur];
		cur++;
		const glyphBytes = data.subarray(cur, cur + numGlyphBytes);
		const gearBytes = data.subarray(cur + numGlyphBytes);
		//console.log(`Glyphs have ${numGlyphBytes} bytes: ${buf2hex(glyphBytes)}`);
		//console.log(`Remaining ${gearBytes.length} bytes: ${buf2hex(gearBytes)}`);

		// First byte in glyphs section seems to always be 0x30
		cur = 1;
		let hasGlyphs = false;
		const d = '0123456789abcdefghjkmnpqrstvwxyz';
		const glyphStr = String.fromCharCode(...glyphBytes);
		const glyphIds = [0, 0, 0, 0, 0, 0];
		while (cur < glyphBytes.length) {
			// First byte for each glyph is 0x3z, where z is the glyph position.
			// 0, 1, 2 are major glyphs, 3, 4, 5 are minor glyphs.
			const glyphPosition = d.indexOf(glyphStr[cur]);
			cur++;

			// For some reason, wowhead uses the spell IDs for the glyphs and
			// applies a ridiculous hashing scheme.
			const spellId =
				0 +
				(d.indexOf(glyphStr[cur + 0]) << 15) +
				(d.indexOf(glyphStr[cur + 1]) << 10) +
				(d.indexOf(glyphStr[cur + 2]) << 5) +
				(d.indexOf(glyphStr[cur + 3]) << 0);
			const itemId = this.simUI.sim.db.glyphSpellToItemId(spellId);
			//console.log(`Glyph position: ${glyphPosition}, spellID: ${spellId}`);

			hasGlyphs = true;
			glyphIds[glyphPosition] = itemId;
			cur += 4;
		}
		const glyphs = Glyphs.create({
			major1: glyphIds[0],
			major2: glyphIds[1],
			major3: glyphIds[2],
			minor1: glyphIds[3],
			minor2: glyphIds[4],
			minor3: glyphIds[5],
		});

		// Binary schema for each item:
		// 8-bit slotNumber, high bit = is enchanted
		// 8-bit upper 3 bits for gem count
		// 16-bit item id
		// if enchant bit is set:
		//   8-bit ??, possibly enchant position for multiple enchants?
		//   16-bit enchant id
		// for each gem:
		//   8-bit upper 3 bits for gem position
		//   16-bit gem item id
		const equipmentSpec = EquipmentSpec.create();
		cur = 0;
		while (cur < gearBytes.length) {
			const itemSpec = ItemSpec.create();
			const slotId = gearBytes[cur] & 0b00111111;
			const isEnchanted = Boolean(gearBytes[cur] & 0b10000000);
			const randomEnchant = Boolean(gearBytes[cur] & 0b01000000);
			cur++;

			const numGems = (gearBytes[cur] & 0b11100000) >> 5;
			const highid = gearBytes[cur] & 0b00011111;
			cur++;

			itemSpec.id = (highid << 16) + (gearBytes[cur] << 8) + gearBytes[cur + 1];
			cur += 2;
			//console.log(`Slot ID: ${slotId}, isEnchanted: ${isEnchanted}, numGems: ${numGems}, itemID: ${itemSpec.id}`);

			if (isEnchanted) {
				// Note: this is the enchant SPELL id, not the effect ID.
				const enchantSpellId = (gearBytes[cur] << 16) + (gearBytes[cur + 1] << 8) + gearBytes[cur + 2];
				itemSpec.enchant = this.simUI.sim.db.enchantSpellIdToEffectId(enchantSpellId);
				cur += 3;
				//console.log(`Enchant ID: ${itemSpec.enchant}. Spellid: ${enchantSpellId}`);
			}

			for (let gemIdx = 0; gemIdx < numGems; gemIdx++) {
				const gemPosition = (gearBytes[cur] & 0b11100000) >> 5;
				const highgemid = gearBytes[cur] & 0b00011111;
				cur++;

				const gemId = (highgemid << 16) + (gearBytes[cur] << 8) + gearBytes[cur + 1];
				cur += 2;
				//console.log(`Gem position: ${gemPosition}, gemID: ${gemId}`);

				if (!itemSpec.gems) {
					itemSpec.gems = [];
				}
				while (itemSpec.gems.length < gemPosition) {
					itemSpec.gems.push(0);
				}
				itemSpec.gems[gemPosition] = gemId;
			}

			// Ignore tabard / shirt slots
			const itemSlotEntry = Object.entries(IndividualWowheadGearPlannerImporter.slotIDs).find(e => e[1] == slotId);
			if (itemSlotEntry != null) {
				equipmentSpec.items.push(itemSpec);
			}
		}
		const gear = this.simUI.sim.db.lookupEquipmentSpec(equipmentSpec);

		await this.finishIndividualImport(this.simUI, charClass, race, equipmentSpec, talentsStr, hasGlyphs ? glyphs : null, null);
	}

	static slotIDs: Record<ItemSlot, number> = {
		[ItemSlot.ItemSlotHead]: 1,
		[ItemSlot.ItemSlotNeck]: 2,
		[ItemSlot.ItemSlotShoulder]: 3,
		[ItemSlot.ItemSlotBack]: 15,
		[ItemSlot.ItemSlotChest]: 5,
		[ItemSlot.ItemSlotWrist]: 9,
		[ItemSlot.ItemSlotHands]: 10,
		[ItemSlot.ItemSlotWaist]: 6,
		[ItemSlot.ItemSlotLegs]: 7,
		[ItemSlot.ItemSlotFeet]: 8,
		[ItemSlot.ItemSlotFinger1]: 11,
		[ItemSlot.ItemSlotFinger2]: 12,
		[ItemSlot.ItemSlotTrinket1]: 13,
		[ItemSlot.ItemSlotTrinket2]: 14,
		[ItemSlot.ItemSlotMainHand]: 16,
		[ItemSlot.ItemSlotOffHand]: 17,
		[ItemSlot.ItemSlotRanged]: 18,
	};
}

export class IndividualAddonImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;
	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		super(parent, simUI, 'Addon Import', true, IMPORT_EXPORT_ICONS.addon);
		this.simUI = simUI;

		this.descriptionElem.innerHTML = `
			<p>
				Import settings from the <a href="https://github.com/napnapnapnap/wowsimsexporter-wotlk-335" target="_blank">WoWSims Importer In-Game Addon Backport</a>.
			</p>
			<p>
				This feature imports gear, race, talents, glyphs, and professions. It does NOT import buffs, debuffs, consumes, rotation, or custom stats.
			</p>
			<p>
				To import, paste the output from the addon below and click, 'Import'.
			</p>
		`;
	}

	async onImport(data: string) {
		const importJson = JSON.parse(data);

		// Parse all the settings.
		const charClass = nameToClass((importJson['class'] as string) || '');
		if (charClass == Class.ClassUnknown) {
			throw new Error('Could not parse Class!');
		}

		const race = nameToRace((importJson['race'] as string) || '');
		if (race == Race.RaceUnknown) {
			throw new Error('Could not parse Race!');
		}

		const professions = (importJson['professions'] as Array<{ name: string; level: number }>).map(profData => nameToProfession(profData.name));
		professions.forEach((prof, i) => {
			if (prof == Profession.ProfessionUnknown) {
				throw new Error(`Could not parse profession '${importJson['professions'][i]}'`);
			}
		});

		if (importJson['glyphs']['prime']) {
			throwCataError();
		}

		const talentsStr = (importJson['talents'] as string) || '';
		const glyphsConfig = classGlyphsConfig[charClass];

		const db = await Database.get();
		const majorGlyphIDs = (importJson['glyphs']['major'] as Array<string | JsonObject>).map(g => glyphToID(g, db, glyphsConfig.majorGlyphs));
		const minorGlyphIDs = (importJson['glyphs']['minor'] as Array<string | JsonObject>).map(g => glyphToID(g, db, glyphsConfig.minorGlyphs));

		const glyphs = Glyphs.create({
			major1: majorGlyphIDs[0] || 0,
			major2: majorGlyphIDs[1] || 0,
			major3: majorGlyphIDs[2] || 0,
			minor1: minorGlyphIDs[0] || 0,
			minor2: minorGlyphIDs[1] || 0,
			minor3: minorGlyphIDs[2] || 0,
		});

		const gearJson = importJson['gear'];
		gearJson.items = (gearJson.items as Array<any>).filter(item => item != null);
		delete gearJson.version;
		(gearJson.items as Array<any>).forEach(item => {
			if (item.gems) {
				item.gems = (item.gems as Array<any>).map(gem => gem || 0);
			}
		});
		const equipmentSpec = EquipmentSpec.fromJson(gearJson);

		this.finishIndividualImport(this.simUI, charClass, race, equipmentSpec, talentsStr, glyphs, professions);
	}
}

export class IndividualWowheadTalentImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;

	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		super(parent, simUI, 'Wowhead Talent Import', false, IMPORT_EXPORT_ICONS.wowhead);
		this.simUI = simUI;

		this.descriptionElem.innerHTML = `
			<p>Import talents and glyphs directly from a <a href="https://www.wowhead.com/wotlk/talent-calc" target="_blank">Wowhead Talent Calculator</a> link.</p>
			<p>Paste the full URL below and click 'Import'.</p>
		`;

		this.textElem.classList.remove('importer-textarea');
		this.textElem.classList.add('form-control');
		this.textElem.setAttribute('placeholder', 'https://www.wowhead.com/wotlk/talent-calc/rogue/005320...1251_001xrr...');
		this.textElem.style.height = '40px';
	}

	async onImport(url: string) {
		const isCataUrl = url.includes('wowhead.com/cata');
		if (isCataUrl) {
			throwCataError();
		}

		const match = url.match(/wowhead\.com\/wotlk\/talent-calc\/([a-z\-]+)\/([0-9\-]+)(?:_([a-zA-Z0-9]+))?/);
		if (!match) {
			throw new Error(`Invalid WowHead Talent URL. Must look like:\n"https://www.wowhead.com/wotlk/talent-calc/CLASS/XXXXXXXXXX"`);
		}

		const parsedClassName = match[1].replaceAll('-', '');
		const charClass = nameToClass(parsedClassName);
		if (charClass == Class.ClassUnknown) {
			throw new Error('Could not parse Class from URL: ' + match[1]);
		}

		const playerClass = this.simUI.player.getClass();
		if (charClass != playerClass) {
			throw new Error(`Wrong Class! Expected ${classNames.get(playerClass)} but found ${classNames.get(charClass)}!`);
		}

		const talentsStr = match[2];
		const glyphStr = match[3];

		let glyphs: Glyphs | null = null;

		if (glyphStr) {
			const d = '0123456789abcdefghjkmnpqrstvwxyz';
			const glyphIds = [0, 0, 0, 0, 0, 0];
			let hasGlyphs = false;
			
			let cur = 1; 

			while (cur + 4 <= glyphStr.length) {
				const glyphPosition = d.indexOf(glyphStr[cur]);
				cur++;

				const spellId =
					(d.indexOf(glyphStr[cur + 0]) << 15) +
					(d.indexOf(glyphStr[cur + 1]) << 10) +
					(d.indexOf(glyphStr[cur + 2]) << 5) +
					(d.indexOf(glyphStr[cur + 3]) << 0);
				
				const itemId = this.simUI.sim.db.glyphSpellToItemId(spellId);
				
				if (glyphPosition >= 0 && glyphPosition < 6) {
					glyphIds[glyphPosition] = itemId;
					hasGlyphs = true;
				}
				
				cur += 4;
			}

			if (hasGlyphs) {
				glyphs = Glyphs.create({
					major1: glyphIds[0],
					major2: glyphIds[1],
					major3: glyphIds[2],
					minor1: glyphIds[3],
					minor2: glyphIds[4],
					minor3: glyphIds[5],
				});
			}
		}

		const eventID = TypedEvent.nextEventID();
		TypedEvent.freezeAllAndDo(() => {
			if (talentsStr && talentsStr != '--') {
				this.simUI.player.setTalentsString(eventID, talentsStr);
			}
			if (glyphs) {
				this.simUI.player.setGlyphs(eventID, glyphs);
			}
		});

		this.close();
		alert('Talents and Glyphs imported successfully!');
	}
}

export class IndividualWarmaneImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;
	private serverSelect: HTMLSelectElement | null = null;
	private nameInput: HTMLInputElement | null = null;

	// Cloudflare Worker that fetches the Warmane armory page server-side and
	// re-serves it with CORS headers (a direct browser fetch to warmane.com is
	// blocked by CORS). Source lives in tools/warmane_armory_worker.js.
	private static readonly WORKER_BASE = 'https://idansim.tjyeee.workers.dev/';
	// Gap between the profile and talents requests, and before a retry, to stay under
	// Warmane's rate limiter.
	private static readonly REQUEST_GAP_MS = 1000;
	private static readonly RETRY_GAP_MS = 3000;
	// Give up on a request that hasn't answered by then, so a network that silently drops
	// the connection shows an error instead of hanging on "Fetching gear...". Longer than
	// the worker's own 10 s timeout on Warmane, so a slow Warmane reports as HTTP 504.
	private static readonly FETCH_TIMEOUT_MS = 15000;

	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		// includeFile=false: we replace the textarea/upload UI with our own form.
		super(parent, simUI, 'Warmane Armory Import', false, IMPORT_EXPORT_ICONS.warmane);
		this.simUI = simUI;

		const servers = ['Onyxia', 'Icecrown', 'Lordaeron', 'Blackrock']; 

		this.descriptionElem.innerHTML = `
			<p>Import gear directly from the <a href="https://armory.warmane.com/" target="_blank">Warmane Armory</a>.</p>
			<p>Select your <b>Realm</b> and enter your <b>Character Name</b>, then click Import.</p>
			<p>This feature imports gear (with gems and enchants), talents, glyphs, race, and professions. It does <b>NOT</b> import buffs, debuffs, consumes, or rotation.</p>
			<p>With dual spec, the spec whose main talent tree matches this sim is imported. If both specs match, the one active in game is used.</p>
		`;

		this.body.innerHTML = `
			<div class="import-description">${this.descriptionElem.innerHTML}</div>
			<div class="mb-3">
				<label class="form-label">Realm</label>
				<select class="form-select warmane-server-select">
					${servers.map(s => `<option value="${s}">${s}</option>`).join('')}
				</select>
			</div>
			<div class="mb-3">
				<label class="form-label">Character Name</label>
				<input type="text" class="form-control warmane-name-input" placeholder="Roguealah">
			</div>
		`;

		this.serverSelect = this.body.querySelector('.warmane-server-select');
		this.nameInput = this.body.querySelector('.warmane-name-input');
	}

	async onImport() {
		const charName = this.nameInput?.value.trim();
		const realm = this.serverSelect?.value;

		if (!charName) {
			alert('Please enter a character name.');
			return;
		}

		this.importButton.disabled = true;
		this.importButton.innerText = 'Fetching gear...';

		try {
			const profileHtml = await this.fetchPage(charName, realm || '', 'profile');
			if (!profileHtml) {
				throw new Error('Could not fetch character: Warmane is rate limiting requests. Wait a few seconds and retry.');
			}
			if (profileHtml.length < 100) {
				throw new Error("Could not find character. Verify the name and realm (names are case-sensitive).");
			}

			// Talents are a second request, so a failure here still imports the gear.
			this.importButton.innerText = 'Fetching talents...';
			await sleep(IndividualWarmaneImporter.REQUEST_GAP_MS);
			let talentsHtml: string | null = null;
			try {
				talentsHtml = await this.fetchPage(charName, realm || '', 'talents');
			} catch (e) {
				console.warn('[Warmane Importer] Talents fetch failed:', e);
			}

			await this.processWarmaneHtml(profileHtml, talentsHtml);
		} catch (e: any) {
			alert(`Import error: ${e.message}`);
		} finally {
			this.importButton.disabled = false;
			this.importButton.innerHTML = '<i class="fa fa-download"></i> Import';
		}
	}

	// Returns the page HTML, or null if Warmane is still rate limiting after one retry.
	private async fetchPage(charName: string, realm: string, page: 'profile' | 'talents'): Promise<string | null> {
		const url = `${IndividualWarmaneImporter.WORKER_BASE}?character=${encodeURIComponent(charName)}&server=${encodeURIComponent(realm)}&page=${page}`;
		for (let attempt = 0; attempt < 2; attempt++) {
			if (attempt > 0) {
				await sleep(IndividualWarmaneImporter.RETRY_GAP_MS);
			}
			const controller = new AbortController();
			const timeout = setTimeout(() => controller.abort(), IndividualWarmaneImporter.FETCH_TIMEOUT_MS);
			try {
				const response = await fetch(url, { signal: controller.signal });
				if (response.status == 429) {
					continue;
				}
				if (response.status == 504) {
					throw new Error(`Warmane didn't answer in time while fetching the ${page}. Wait a few seconds and retry.`);
				}
				if (!response.ok) {
					throw new Error(`Could not fetch character ${page} (HTTP ${response.status}). Verify the name and realm.`);
				}
				return await response.text();
			} catch (e: any) {
				if (e?.name == 'AbortError') {
					throw new Error(`No response after ${IndividualWarmaneImporter.FETCH_TIMEOUT_MS / 1000} seconds while fetching the ${page}. Check your connection, or try another network (e.g. Wi-Fi instead of mobile data).`);
				}
				if (e instanceof TypeError) {
					// fetch() rejects with a TypeError when the request never reaches the server.
					throw new Error(`Could not reach the importer server while fetching the ${page}. Check your connection, or try another network (e.g. Wi-Fi instead of mobile data).`);
				}
				throw e;
			} finally {
				clearTimeout(timeout);
			}
		}
		return null;
	}

	private async processWarmaneHtml(html: string, talentsHtml: string | null) {
		const parser = new DOMParser();
		const doc = parser.parseFromString(html, 'text/html');

		const charClass = parseWarmaneCharacterClass(doc);
		if (charClass != this.simUI.player.getClass()) {
			throw new Error(`Wrong Class! Expected ${classNames.get(this.simUI.player.getClass())} but found ${classNames.get(charClass)}!`);
		}
		const unmappedGemEnchants = new Set<number>();

		// Race is shown in the ".level-race-class" line of the profile page.
		let parsedRace: Race | null = null;
		const levelRaceClassText = doc.querySelector('.level-race-class')?.textContent?.trim() || '';
		const possibleRaces = ['Blood Elf', 'Draenei', 'Dwarf', 'Gnome', 'Human', 'Night Elf', 'Orc', 'Tauren', 'Troll', 'Undead'];
		for (const pr of possibleRaces) {
			if (levelRaceClassText.includes(pr)) {
				parsedRace = nameToRace(pr.replace(/\s+/g, ''));
				break;
			}
		}
		const race = parsedRace != null && parsedRace != Race.RaceUnknown ? parsedRace : this.simUI.player.getRace();

		// Professions are listed under ".profskills .stub"; only keep max-level ones (2 at most).
		const parsedProfessions: Profession[] = [];
		const profStubs = Array.from(doc.querySelectorAll('.profskills .stub'));
		for (const stub of profStubs) {
			const textDiv = stub.querySelector('.text');
			if (!textDiv) continue;

			const textClone = textDiv.cloneNode(true) as HTMLElement;
			const valueSpan = textClone.querySelector('.value');
			if (valueSpan) valueSpan.remove();
			const profNameRaw = textClone.textContent?.trim() || '';

			const valText = textDiv.querySelector('.value')?.textContent?.trim() || '';
			const levelMatch = valText.match(/(\d+)\s*\//);
			const level = levelMatch ? parseInt(levelMatch[1], 10) : 0;

			if (level >= 350) {
				const profEnum = nameToProfession(profNameRaw);
				if (profEnum !== Profession.ProfessionUnknown) {
					parsedProfessions.push(profEnum);
				}
			}
		}
		const professions = parsedProfessions.slice(0, 2);

		const equipmentSpec = EquipmentSpec.create();
		const itemNodes = Array.from(doc.querySelectorAll('a[rel^="item="]'));

		if (itemNodes.length === 0) {
			throw new Error("No gear found. The character doesn't exist, or the page failed to load. (case sensitive)");
		}

		itemNodes.forEach(node => {
			const rel = node.getAttribute('rel') || '';
			const itemSpec = ItemSpec.create();

			const itemMatch = rel.match(/item=(\d+)/);
			if (itemMatch) itemSpec.id = parseInt(itemMatch[1], 10);

			const enchMatch = rel.match(/ench=(\d+)/);
			if (enchMatch) itemSpec.enchant = parseInt(enchMatch[1], 10);

			const gemsMatch = rel.match(/gems=([\d:]+)/);
			if (gemsMatch) {
				const gemIds = gemsMatch[1].split(':').map(id => parseInt(id, 10));
				itemSpec.gems = [];
				gemIds.forEach((gemEnchantId, index) => {
					if (gemEnchantId > 0) {
						const mappedItemId = WARMANE_GEM_MAP[gemEnchantId];
						if (mappedItemId) {
							itemSpec.gems[index] = mappedItemId;
						} else {
							console.warn(`[Warmane Importer] Missing Gem Enchant ID: ${gemEnchantId}. Please map this in warmane_gems.ts!`);
							unmappedGemEnchants.add(gemEnchantId);
							itemSpec.gems[index] = 0; 
						}
					} else {
						itemSpec.gems[index] = 0;
					}
				});
			}

			if (itemSpec.id) {
				const itemSlotDiv = node.closest('.item-slot');
				const parentColumn = itemSlotDiv?.parentElement;
				let detectedSlot: ItemSlot | null = null;

				if (itemSlotDiv && parentColumn) {
					const slotIndex = Array.from(parentColumn.children).indexOf(itemSlotDiv);

					if (parentColumn.classList.contains('item-left')) {
						switch (slotIndex) {
							case 0: detectedSlot = ItemSlot.ItemSlotHead; break;
							case 1: detectedSlot = ItemSlot.ItemSlotNeck; break;
							case 2: detectedSlot = ItemSlot.ItemSlotShoulder; break;
							case 3: detectedSlot = ItemSlot.ItemSlotBack; break;
							case 4: detectedSlot = ItemSlot.ItemSlotChest; break;
							case 7: detectedSlot = ItemSlot.ItemSlotWrist; break;
						}
					} else if (parentColumn.classList.contains('item-right')) {
						switch (slotIndex) {
							case 0: detectedSlot = ItemSlot.ItemSlotHands; break;
							case 1: detectedSlot = ItemSlot.ItemSlotWaist; break;
							case 2: detectedSlot = ItemSlot.ItemSlotLegs; break;
							case 3: detectedSlot = ItemSlot.ItemSlotFeet; break;
							case 4: detectedSlot = ItemSlot.ItemSlotFinger1; break;
							case 5: detectedSlot = ItemSlot.ItemSlotFinger2; break;
							case 6: detectedSlot = ItemSlot.ItemSlotTrinket1; break;
							case 7: detectedSlot = ItemSlot.ItemSlotTrinket2; break;
						}
					} else if (parentColumn.classList.contains('item-bottom')) {
						switch (slotIndex) {
							case 0: detectedSlot = ItemSlot.ItemSlotMainHand; break;
							case 1: detectedSlot = ItemSlot.ItemSlotOffHand; break;
							case 2: detectedSlot = ItemSlot.ItemSlotRanged; break;
						}
					}
				}

				if (detectedSlot !== null) {
					while (equipmentSpec.items.length <= detectedSlot) {
						equipmentSpec.items.push(ItemSpec.create());
					}
					equipmentSpec.items[detectedSlot] = itemSpec;
				}
			}
		});

		if (!equipmentSpec.items.some(item => item.id != 0)) {
			throw new Error('No equipped item slots were recognized. Warmane may have changed the armory page. Your current gear was kept.');
		}
		equipmentSpec.items = equipmentSpec.items.map(item => !item.id ? ItemSpec.create() : item);

		const { talentsStr, glyphs } = talentsHtml
			? parseWarmaneTalentsPage(talentsHtml, this.simUI.sim.db, warmanePreferredTree(this.simUI.player.getTalentsString()))
			: { talentsStr: '', glyphs: null };

		await this.finishIndividualImport(this.simUI, charClass, race, equipmentSpec, talentsStr, glyphs, professions);
		if (unmappedGemEnchants.size > 0) {
			alert(`Some gems could not be recognized and were left empty. Check these Warmane gem enchant IDs manually: ${[...unmappedGemEnchants].join(', ')}`);
		}

		if (!talentsStr) {
			alert('Gear, race and professions were imported, but talents and glyphs could not be loaded from Warmane. Please set them manually, or retry in a few seconds.');
		}
	}
}

// temporarily disabled due to Warmane adding anti-bot protection to their armory.
// apparently they have an API https://armory.warmane.com/api/character/Name/Realm/summary
// reverting to use their API temporarily as it doesn't include full talent string or gems & enchants in gear
/*
export class IndividualWarmaneAutoImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;
	private serverSelect: HTMLSelectElement | null = null;
	private nameInput: HTMLInputElement | null = null;

	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		super(parent, simUI, 'Warmane Armory Import', false);
		this.simUI = simUI;

		const servers = ['Onyxia', 'Icecrown', 'Lordaeron', 'Blackrock']; 

		this.descriptionElem.innerHTML = `
			<p>Import gear, talents, glyphs, race, and professions directly from Warmane Armory.</p>
			<p>Select your <b>Realm</b> and enter your <b>Character Name</b>.</p>
			<p>This feature does <b>NOT</b> import buffs, debuffs, consumes, or rotation.</p>
		`;

		this.body.innerHTML = `
			<div class="import-description">${this.descriptionElem.innerHTML}</div>
			<div class="mb-3">
				<label class="form-label">Realm</label>
				<select class="form-select warmane-server-select">
					${servers.map(s => `<option value="${s}">${s}</option>`).join('')}
				</select>
			</div>
			<div class="mb-3">
				<label class="form-label">Character Name</label>
				<input type="text" class="form-control warmane-name-input" placeholder="Roguealah">
			</div>
		`;

		this.serverSelect = this.body.querySelector('.warmane-server-select');
		this.nameInput = this.body.querySelector('.warmane-name-input');
	}

	async onImport() {
		const charName = this.nameInput?.value.trim();
		const realm = this.serverSelect?.value;

		if (!charName) {
			alert("Please enter a character name.");
			return;
		}

		const apiGearUrl = `https://idansim.tjyeee.workers.dev/?character=${charName}&server=${realm}&page=profile`;
		const apiTalentsUrl = `https://idansim.tjyeee.workers.dev/?character=${charName}&server=${realm}&page=talents`;

		this.importButton.disabled = true;
		this.importButton.innerText = 'Fetching...';

		try {
			const [gearResponse, talentsResponse] = await Promise.all([
				fetch(apiGearUrl),
				fetch(apiTalentsUrl)
			]);

			if (!gearResponse.ok || !talentsResponse.ok) {
				throw new Error("Could not fetch data from Warmane.");
			}
			
			const gearHtml = await gearResponse.text();
			const talentsHtml = await talentsResponse.text();

			if (!gearHtml || gearHtml.length < 100) {
				throw new Error("Could not find character. Verify the name and realm.");
			}

			const { equipmentSpec, parsedRace, parsedProfessions } = this.parseWarmaneProfileHtml(gearHtml);
			
			const { talentsStr, glyphs } = this.parseWarmaneTalentsHtml(talentsHtml);

			const charClass = this.simUI.player.getClass();
			const finalRace = parsedRace ? parsedRace : this.simUI.player.getRace();

			await this.finishIndividualImport(this.simUI, charClass, finalRace, equipmentSpec, talentsStr, glyphs, parsedProfessions);
		} catch (e: any) {
			alert(`Import error: ${e.message}`);
		} finally {
			this.importButton.disabled = false;
			this.importButton.innerHTML = '<i class="fa fa-download"></i> Import';
		}
	}

	private parseWarmaneProfileHtml(html: string): { equipmentSpec: EquipmentSpec, parsedRace: Race | null, parsedProfessions: Profession[] } {
		const parser = new DOMParser();
		const doc = parser.parseFromString(html, 'text/html');

		let parsedRace: Race | null = null;
		const levelRaceClassText = doc.querySelector('.level-race-class')?.textContent?.trim() || '';
		
		const possibleRaces = ['Blood Elf', 'Draenei', 'Dwarf', 'Gnome', 'Human', 'Night Elf', 'Orc', 'Tauren', 'Troll', 'Undead'];
		for (const pr of possibleRaces) {
			if (levelRaceClassText.includes(pr)) {
				parsedRace = nameToRace(pr.replace(/\s+/g, ''));
				break;
			}
		}

		const parsedProfessions: Profession[] = [];
		const profStubs = Array.from(doc.querySelectorAll('.profskills .stub'));

		for (const stub of profStubs) {
			const textDiv = stub.querySelector('.text');
			if (!textDiv) continue;

			const textClone = textDiv.cloneNode(true) as HTMLElement;
			const span = textClone.querySelector('.value');
			if (span) span.remove();

			const profNameRaw = textClone.textContent?.trim() || '';

			const valSpan = textDiv.querySelector('.value');
			const valText = valSpan?.textContent?.trim() || '';
			const match = valText.match(/(\d+)\s*\//);
			const level = match ? parseInt(match[1], 10) : 0;

			if (level >= 400) {
				const profEnum = nameToProfession(profNameRaw);
				if (profEnum !== Profession.ProfessionUnknown) {
					parsedProfessions.push(profEnum);
				}
			}
		}

		const finalProfessions = parsedProfessions.slice(0, 2);

		const equipmentSpec = EquipmentSpec.create();
		const itemsBySlot: (ItemSpec | null)[] = new Array(19).fill(null);

		const itemNodes = Array.from(doc.querySelectorAll('a[rel^="item="]'));
		if (itemNodes.length === 0) {
			throw new Error("No gear found. The character doesn't exist(?) (case sensitive)");
		}

		itemNodes.forEach(node => {
			const rel = node.getAttribute('rel') || '';
			const itemSpec = ItemSpec.create();

			const itemMatch = rel.match(/item=(\d+)/);
			if (itemMatch) itemSpec.id = parseInt(itemMatch[1], 10);

			const enchMatch = rel.match(/ench=(\d+)/);
			if (enchMatch) itemSpec.enchant = parseInt(enchMatch[1], 10);

			const gemsMatch = rel.match(/gems=([\d:]+)/);
			if (gemsMatch) {
				itemSpec.gems = gemsMatch[1]
					.split(':')
					.map(id => parseInt(id, 10))
					.filter(id => id > 0)
					.map(gemEnchantId => WARMANE_GEM_MAP[gemEnchantId as keyof typeof WARMANE_GEM_MAP] || 0); 
			}

			if (itemSpec.id) {
				const itemSlotDiv = node.closest('.item-slot');
				const parentColumn = itemSlotDiv?.parentElement;
				let detectedSlot: ItemSlot | null = null;

				if (itemSlotDiv && parentColumn) {
					const slotIndex = Array.from(parentColumn.children).indexOf(itemSlotDiv);

					if (parentColumn.classList.contains('item-left')) {
						const leftSlots = [ItemSlot.ItemSlotHead, ItemSlot.ItemSlotNeck, ItemSlot.ItemSlotShoulder, ItemSlot.ItemSlotBack, ItemSlot.ItemSlotChest, null, null, ItemSlot.ItemSlotWrist];
						detectedSlot = leftSlots[slotIndex];
					} else if (parentColumn.classList.contains('item-right')) {
						const rightSlots = [ItemSlot.ItemSlotHands, ItemSlot.ItemSlotWaist, ItemSlot.ItemSlotLegs, ItemSlot.ItemSlotFeet, ItemSlot.ItemSlotFinger1, ItemSlot.ItemSlotFinger2, ItemSlot.ItemSlotTrinket1, ItemSlot.ItemSlotTrinket2];
						detectedSlot = rightSlots[slotIndex];
					} else if (parentColumn.classList.contains('item-bottom')) {
						const bottomSlots = [ItemSlot.ItemSlotMainHand, ItemSlot.ItemSlotOffHand, ItemSlot.ItemSlotRanged];
						detectedSlot = bottomSlots[slotIndex];
					}
				}

				if (detectedSlot !== null) {
					itemsBySlot[detectedSlot] = itemSpec;
				}
			}
		});

		equipmentSpec.items = itemsBySlot.map(item => item || ItemSpec.create());
		
		return { equipmentSpec, parsedRace, parsedProfessions: finalProfessions };
	}

	private parseWarmaneTalentsHtml(html: string): { talentsStr: string, glyphs: Glyphs | null } {
		const parser = new DOMParser();
		const doc = parser.parseFromString(html, 'text/html');
		
		let talentsStr = '';
		let glyphs: Glyphs | null = null;

		const activeSpecTd = doc.querySelector('td.selected[data-spec]');
		if (!activeSpecTd) return { talentsStr, glyphs };
		
		const activeSpecId = activeSpecTd.getAttribute('data-spec');

		const activeTalentContainer = doc.querySelector(`#spec-${activeSpecId}`);
		if (activeTalentContainer) {
			const trees = Array.from(activeTalentContainer.querySelectorAll('.talent-frame'));
			
			talentsStr = trees.map(tree => {
				const points = Array.from(tree.querySelectorAll('.talent-points'))
					.map(pt => pt.textContent?.trim().charAt(0) || '0');
				
				let treeStr = points.join('');
				while (treeStr.endsWith('0')) {
					treeStr = treeStr.slice(0, -1);
				}
				return treeStr;
			}).join('-');
		}

		const activeGlyphsContainer = doc.querySelector(`div[data-glyphs="${activeSpecId}"]`);
		if (activeGlyphsContainer) {
			const getSpellId = (node: Element) => {
				const match = (node as HTMLAnchorElement).href.match(/spell=(\d+)/);
				return match ? parseInt(match[1], 10) : 0;
			};

			const majorNodes = Array.from(activeGlyphsContainer.querySelectorAll('.glyph.major a'));
			const minorNodes = Array.from(activeGlyphsContainer.querySelectorAll('.glyph.minor a'));

			const majorIds = majorNodes.map(getSpellId);
			const minorIds = minorNodes.map(getSpellId);

			glyphs = Glyphs.create({
				major1: majorIds[0] ? this.simUI.sim.db.glyphSpellToItemId(majorIds[0]) : 0,
				major2: majorIds[1] ? this.simUI.sim.db.glyphSpellToItemId(majorIds[1]) : 0,
				major3: majorIds[2] ? this.simUI.sim.db.glyphSpellToItemId(majorIds[2]) : 0,
				minor1: minorIds[0] ? this.simUI.sim.db.glyphSpellToItemId(minorIds[0]) : 0,
				minor2: minorIds[1] ? this.simUI.sim.db.glyphSpellToItemId(minorIds[1]) : 0,
				minor3: minorIds[2] ? this.simUI.sim.db.glyphSpellToItemId(minorIds[2]) : 0,
			});
		}

		return { talentsStr, glyphs };
	}
} */ 

/* 
export class IndividualWarmaneAutoImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;
	private serverSelect: HTMLSelectElement | null = null;
	private nameInput: HTMLInputElement | null = null;
	private apiLink: HTMLAnchorElement | null = null;
	private jsonInput: HTMLTextAreaElement | null = null;

	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		super(parent, simUI, 'Warmane Character Import', false);
		this.simUI = simUI;

		const servers = ['Onyxia', 'Icecrown', 'Lordaeron', 'Blackrock']; 

		this.descriptionElem.innerHTML = `
			<p>Import gear, race, and professions directly from Warmane.</p>
			<ol>
				<li>Select your <b>Realm</b> and enter your <b>Character Name</b>.</li>
				<li>Click the <b>Get Character Data</b> link that appears.</li>
				<li>A new tab will open with raw text. <b>Select All (Ctrl+A)</b>, copy the text, and paste it into the box below.</li>
			</ol>
			<p><i>Note: Warmane's API does not provide Gems, Enchants, or exact Talents. You must set these manually after importing.</i></p>
		`;

		this.body.innerHTML = `
			<div class="import-description">${this.descriptionElem.innerHTML}</div>
			<div class="row mb-3">
				<div class="col-md-4">
					<label class="form-label">Realm</label>
					<select class="form-select warmane-server-select">
						${servers.map(s => `<option value="${s}">${s}</option>`).join('')}
					</select>
				</div>
				<div class="col-md-8">
					<label class="form-label">Character Name</label>
					<input type="text" class="form-control warmane-name-input" placeholder="Roguealah">
				</div>
			</div>
			<div class="mb-3 text-center">
				<a href="#" target="_blank" class="btn btn-outline-info warmane-api-link disabled" style="width: 100%;">
					<i class="fas fa-external-link-alt"></i> Get Character Data
				</a>
			</div>
			<div class="mb-3">
				<label class="form-label">Paste Data Here</label>
				<textarea class="form-control warmane-json-input" rows="4" placeholder='{"name":"Roguealah","realm":"Blackrock"...}'></textarea>
			</div>
		`;

		this.serverSelect = this.body.querySelector('.warmane-server-select');
		this.nameInput = this.body.querySelector('.warmane-name-input');
		this.apiLink = this.body.querySelector('.warmane-api-link');
		this.jsonInput = this.body.querySelector('.warmane-json-input');

		// Dynamically update the link when the user types their name/server
		const updateLink = () => {
			const charName = this.nameInput?.value.trim();
			const realm = this.serverSelect?.value;
			if (charName && realm && this.apiLink) {
				this.apiLink.href = `https://armory.warmane.com/api/character/${charName}/${realm}/summary`;
				this.apiLink.classList.remove('disabled');
				this.apiLink.classList.replace('btn-outline-info', 'btn-info');
			} else if (this.apiLink) {
				this.apiLink.removeAttribute('href');
				this.apiLink.classList.add('disabled');
				this.apiLink.classList.replace('btn-info', 'btn-outline-info');
			}
		};

		this.nameInput?.addEventListener('input', updateLink);
		this.serverSelect?.addEventListener('change', updateLink);
	}

	async onImport() {
		const rawJson = this.jsonInput?.value.trim();

		if (!rawJson) {
			alert("Please paste the JSON data into the text box.");
			return;
		}

		try {
			const jsonData = JSON.parse(rawJson);

			if (!jsonData || !jsonData.name) {
				throw new Error("Invalid data format. Please make sure you copied the entire text from the Warmane API page.");
			}

			const { equipmentSpec, parsedRace, parsedProfessions, guessedSpec } = this.parseWarmaneJson(jsonData);

			const charClass = this.simUI.player.getClass();
			const finalRace = parsedRace ? parsedRace : this.simUI.player.getRace();

			// --- NEW: DYNAMIC PRESET MATCHING ---
			let finalTalentsStr = '';
			let finalGlyphs: Glyphs | null = null;
			let appliedPresetName = 'None';

			if (guessedSpec !== 'Unknown' && this.simUI.individualConfig.presets.talents) {
				// Grab the first 3 letters of the spec (e.g. "Subtlety" -> "sub", "Assassination" -> "ass")
				const searchStr = guessedSpec.toLowerCase().substring(0, 3);
				const presets = this.simUI.individualConfig.presets.talents;

				// Find the first preset name that contains those 3 letters
				const matchedPreset = presets.find(p => p.name.toLowerCase().includes(searchStr));

				if (matchedPreset) {
					finalTalentsStr = matchedPreset.data.talentsString;
					finalGlyphs = matchedPreset.data.glyphs || null;
					appliedPresetName = matchedPreset.name;
				}
			}
			// ------------------------------------

			// Pass our newly matched preset talents and glyphs!
			await this.finishIndividualImport(this.simUI, charClass, finalRace, equipmentSpec, finalTalentsStr, finalGlyphs, parsedProfessions);

			// Update the alert to tell the user which preset we guessed
			setTimeout(() => {
				alert(`⚠️ Action Required: Incomplete Data\n\nBecause of Warmane API limitations, the following data could not be imported exactly:\n- Gems\n- Enchants\n- Exact Talents\n\nEstimated Spec: ${guessedSpec}\nApplied Default Preset: ${appliedPresetName}\n\nPlease double-check your setup and adjust your gems, enchants, and talents manually.`);
			}, 200);

			if (this.jsonInput) this.jsonInput.value = '';

		} catch (e: any) {
			alert(`Import error: ${e.message}. \n\nMake sure you copied the raw JSON text correctly.`);
		}
	}

	private parseWarmaneJson(data: any): { equipmentSpec: EquipmentSpec, parsedRace: Race | null, parsedProfessions: Profession[], guessedSpec: string } {
		// 1. Parse Race
		const parsedRace = data.race ? nameToRace(data.race.replace(/\s+/g, '')) : null;

		// 2. Parse Professions
		const parsedProfessions = (data.professions || [])
			.filter((p: any) => parseInt(p.skill) >= 400)
			.map((p: any) => nameToProfession(p.name))
			.filter((p: Profession) => p !== Profession.ProfessionUnknown)
			.slice(0, 2);

		// 3. Estimate Spec
		let guessedSpec = "Unknown";
		if (data.talents && data.talents.length > 0) {
			// Usually the first tree listed in the JSON is their primary active one
			guessedSpec = data.talents[0].tree || "Unknown";
		}

		// 4. Parse Equipment 
		const equipmentSpec = EquipmentSpec.create();
		
		// Warmane API returns the equipment array in this exact strict order
		const warmaneApiSlotOrder = [
			ItemSlot.ItemSlotHead,      // 0
			ItemSlot.ItemSlotNeck,      // 1
			ItemSlot.ItemSlotShoulder,  // 2
			ItemSlot.ItemSlotBack,      // 3
			ItemSlot.ItemSlotChest,     // 4
			ItemSlot.ItemSlotWrist,     // 5
			ItemSlot.ItemSlotHands,     // 6
			ItemSlot.ItemSlotWaist,     // 7
			ItemSlot.ItemSlotLegs,      // 8
			ItemSlot.ItemSlotFeet,      // 9
			ItemSlot.ItemSlotFinger1,   // 10
			ItemSlot.ItemSlotFinger2,   // 11
			ItemSlot.ItemSlotTrinket1,  // 12
			ItemSlot.ItemSlotTrinket2,  // 13
			ItemSlot.ItemSlotMainHand,  // 14
			ItemSlot.ItemSlotOffHand,   // 15
			ItemSlot.ItemSlotRanged     // 16
		];

		const itemsBySlot: (ItemSpec | null)[] = new Array(19).fill(null);

		if (data.equipment && Array.isArray(data.equipment)) {
			data.equipment.forEach((eq: any, index: number) => {
				if (index < warmaneApiSlotOrder.length && eq.item) {
					const itemSpec = ItemSpec.create();
					itemSpec.id = parseInt(eq.item, 10);
					
					const detectedSlot = warmaneApiSlotOrder[index];
					itemsBySlot[detectedSlot] = itemSpec;
				}
			});
		}

		equipmentSpec.items = itemsBySlot.map(item => item || ItemSpec.create());

		return { equipmentSpec, parsedRace, parsedProfessions, guessedSpec };
	}
}
*/ 

export class IndividualWarmaneAutoImporter<SpecType extends Spec> extends Importer {
	private readonly simUI: IndividualSimUI<SpecType>;
	private serverSelect: HTMLSelectElement | null = null;
	private nameInput: HTMLInputElement | null = null;
	private profileLink: HTMLAnchorElement | null = null;
	private talentsLink: HTMLAnchorElement | null = null;
	private profileInput: HTMLTextAreaElement | null = null;
	private talentsInput: HTMLTextAreaElement | null = null;

	constructor(parent: HTMLElement, simUI: IndividualSimUI<SpecType>) {
		super(parent, simUI, 'Warmane Character Import', false, IMPORT_EXPORT_ICONS.warmane);
		this.simUI = simUI;

		const servers = ['Onyxia', 'Icecrown', 'Lordaeron', 'Blackrock']; 

		this.descriptionElem.innerHTML = `
			<p>Import gear, gems, enchants, talents, glyphs, race, and professions directly from Warmane.</p>
			<ol>
				<li>Select your <b>Realm</b> and enter your <b>Character Name</b>.</li>
				<li>Click the <b>Profile</b> link. Right-click the page, click <b>View Page Source (Ctrl+U)</b>, copy all text (Ctrl+A, Ctrl+C), and paste it in the first box.</li>
				<li>Click the <b>Talents</b> link. Do the same thing, and paste the source code in the second box.</li>
			</ol>
		`;

		this.body.innerHTML = `
			<div class="import-description">${this.descriptionElem.innerHTML}</div>
			<div class="row mb-3">
				<div class="col-md-4">
					<label class="form-label">Realm</label>
					<select class="form-select warmane-server-select">
						${servers.map(s => `<option value="${s}">${s}</option>`).join('')}
					</select>
				</div>
				<div class="col-md-8">
					<label class="form-label">Character Name</label>
					<input type="text" class="form-control warmane-name-input" placeholder="Roguealah">
				</div>
			</div>
			
			<hr>

			<div class="row mb-3">
				<div class="col-md-3 d-flex align-items-center">
					<a href="#" target="_blank" class="btn btn-outline-primary warmane-profile-link disabled w-100">
						<i class="fas fa-external-link-alt"></i> Profile
					</a>
				</div>
				<div class="col-md-9">
					<textarea class="form-control warmane-profile-input" rows="2" placeholder="Paste Profile HTML Source here..."></textarea>
				</div>
			</div>

			<div class="row mb-3">
				<div class="col-md-3 d-flex align-items-center">
					<a href="#" target="_blank" class="btn btn-outline-success warmane-talents-link disabled w-100">
						<i class="fas fa-external-link-alt"></i> Talents
					</a>
				</div>
				<div class="col-md-9">
					<textarea class="form-control warmane-talents-input" rows="2" placeholder="Paste Talents HTML Source here..."></textarea>
				</div>
			</div>
		`;

		this.serverSelect = this.body.querySelector('.warmane-server-select');
		this.nameInput = this.body.querySelector('.warmane-name-input');
		this.profileLink = this.body.querySelector('.warmane-profile-link');
		this.talentsLink = this.body.querySelector('.warmane-talents-link');
		this.profileInput = this.body.querySelector('.warmane-profile-input');
		this.talentsInput = this.body.querySelector('.warmane-talents-input');

		// Dynamically update the links when the user types their name/server
		const updateLinks = () => {
			const charName = this.nameInput?.value.trim();
			const realm = this.serverSelect?.value;
			if (charName && realm) {
				if (this.profileLink) {
					this.profileLink.href = `https://armory.warmane.com/character/${encodeURIComponent(charName)}/${encodeURIComponent(realm)}/profile`;
					this.profileLink.classList.remove('disabled', 'btn-outline-primary');
					this.profileLink.classList.add('btn-primary');
				}
				if (this.talentsLink) {
					this.talentsLink.href = `https://armory.warmane.com/character/${encodeURIComponent(charName)}/${encodeURIComponent(realm)}/talents`;
					this.talentsLink.classList.remove('disabled', 'btn-outline-success');
					this.talentsLink.classList.add('btn-success');
				}
			} else {
				if (this.profileLink) {
					this.profileLink.removeAttribute('href');
					this.profileLink.classList.add('disabled', 'btn-outline-primary');
					this.profileLink.classList.remove('btn-primary');
				}
				if (this.talentsLink) {
					this.talentsLink.removeAttribute('href');
					this.talentsLink.classList.add('disabled', 'btn-outline-success');
					this.talentsLink.classList.remove('btn-success');
				}
			}
		};

		this.nameInput?.addEventListener('input', updateLinks);
		this.serverSelect?.addEventListener('change', updateLinks);
	}

	async onImport() {
		const profileHtml = this.profileInput?.value.trim();
		const talentsHtml = this.talentsInput?.value.trim();

		if (!profileHtml || profileHtml.length < 100) {
			alert("Please paste the valid HTML source code from your Warmane Profile page into the first box.");
			return;
		}

		this.importButton.disabled = true;
		this.importButton.innerText = 'Parsing...';

		try {
			// Parse the gear, race, and professions from the pasted Profile HTML
			const { equipmentSpec, parsedRace, parsedProfessions, unmappedGemEnchants } = this.parseWarmaneProfileHtml(profileHtml);
			
			// Parse the talents and glyphs from the pasted Talents HTML (if provided)
			let talentsStr = '';
			let glyphs: Glyphs | null = null;
			
			if (talentsHtml && talentsHtml.length > 100) {
				const parsed = this.parseWarmaneTalentsHtml(talentsHtml);
				talentsStr = parsed.talentsStr;
				glyphs = parsed.glyphs;
			}

			const charClass = parseWarmaneCharacterClass(new DOMParser().parseFromString(profileHtml, 'text/html'));
			const finalRace = parsedRace ? parsedRace : this.simUI.player.getRace();

			await this.finishIndividualImport(this.simUI, charClass, finalRace, equipmentSpec, talentsStr, glyphs, parsedProfessions);
			if (unmappedGemEnchants.length > 0) {
				alert(`Some gems could not be recognized and were left empty. Check these Warmane gem enchant IDs manually: ${unmappedGemEnchants.join(', ')}`);
			}
			
			// Clear the boxes after successful import
			if (this.profileInput) this.profileInput.value = '';
			if (this.talentsInput) this.talentsInput.value = '';

		} catch (e: any) {
			alert(`Import error: ${e.message}\n\nMake sure you copied the "Page Source" (HTML code) and not just the text on the screen.`);
		} finally {
			this.importButton.disabled = false;
			this.importButton.innerHTML = '<i class="fa fa-download"></i> Import';
		}
	}

	private parseWarmaneProfileHtml(html: string): { equipmentSpec: EquipmentSpec, parsedRace: Race | null, parsedProfessions: Profession[], unmappedGemEnchants: number[] } {
		const parser = new DOMParser();
		const doc = parser.parseFromString(html, 'text/html');

		let parsedRace: Race | null = null;
		const levelRaceClassText = doc.querySelector('.level-race-class')?.textContent?.trim() || '';
		
		const possibleRaces = ['Blood Elf', 'Draenei', 'Dwarf', 'Gnome', 'Human', 'Night Elf', 'Orc', 'Tauren', 'Troll', 'Undead'];
		for (const pr of possibleRaces) {
			if (levelRaceClassText.includes(pr)) {
				parsedRace = nameToRace(pr.replace(/\s+/g, ''));
				break;
			}
		}

		const parsedProfessions: Profession[] = [];
		const profStubs = Array.from(doc.querySelectorAll('.profskills .stub'));

		for (const stub of profStubs) {
			const textDiv = stub.querySelector('.text');
			if (!textDiv) continue;

			const textClone = textDiv.cloneNode(true) as HTMLElement;
			const span = textClone.querySelector('.value');
			if (span) span.remove();

			const profNameRaw = textClone.textContent?.trim() || '';

			const valSpan = textDiv.querySelector('.value');
			const valText = valSpan?.textContent?.trim() || '';
			const match = valText.match(/(\d+)\s*\//);
			const level = match ? parseInt(match[1], 10) : 0;

			if (level >= 350) {
				const profEnum = nameToProfession(profNameRaw);
				if (profEnum !== Profession.ProfessionUnknown) {
					parsedProfessions.push(profEnum);
				}
			}
		}

		const finalProfessions = parsedProfessions.slice(0, 2);

		const unmappedGemEnchants = new Set<number>();
		const equipmentSpec = EquipmentSpec.create();
		const itemsBySlot: (ItemSpec | null)[] = new Array(19).fill(null);

		const itemNodes = Array.from(doc.querySelectorAll('a[rel^="item="]'));
		if (itemNodes.length === 0) {
			throw new Error("No gear found. Make sure you copied the HTML from the Profile page.");
		}

		itemNodes.forEach(node => {
			const rel = node.getAttribute('rel') || '';
			const itemSpec = ItemSpec.create();

			const itemMatch = rel.match(/item=(\d+)/);
			if (itemMatch) itemSpec.id = parseInt(itemMatch[1], 10);

			const enchMatch = rel.match(/ench=(\d+)/);
			if (enchMatch) itemSpec.enchant = parseInt(enchMatch[1], 10);

			const gemsMatch = rel.match(/gems=([\d:]+)/);
			if (gemsMatch) {
				itemSpec.gems = gemsMatch[1]
					.split(':')
					.map(id => parseInt(id, 10))
					.map(gemEnchantId => {
						const gemId = WARMANE_GEM_MAP[gemEnchantId] || 0;
						if (gemEnchantId > 0 && !gemId) unmappedGemEnchants.add(gemEnchantId);
						return gemId;
					});
			}

			if (itemSpec.id) {
				const itemSlotDiv = node.closest('.item-slot');
				const parentColumn = itemSlotDiv?.parentElement;
				let detectedSlot: ItemSlot | null = null;

				if (itemSlotDiv && parentColumn) {
					const slotIndex = Array.from(parentColumn.children).indexOf(itemSlotDiv);

					if (parentColumn.classList.contains('item-left')) {
						const leftSlots = [ItemSlot.ItemSlotHead, ItemSlot.ItemSlotNeck, ItemSlot.ItemSlotShoulder, ItemSlot.ItemSlotBack, ItemSlot.ItemSlotChest, null, null, ItemSlot.ItemSlotWrist];
						detectedSlot = leftSlots[slotIndex];
					} else if (parentColumn.classList.contains('item-right')) {
						const rightSlots = [ItemSlot.ItemSlotHands, ItemSlot.ItemSlotWaist, ItemSlot.ItemSlotLegs, ItemSlot.ItemSlotFeet, ItemSlot.ItemSlotFinger1, ItemSlot.ItemSlotFinger2, ItemSlot.ItemSlotTrinket1, ItemSlot.ItemSlotTrinket2];
						detectedSlot = rightSlots[slotIndex];
					} else if (parentColumn.classList.contains('item-bottom')) {
						const bottomSlots = [ItemSlot.ItemSlotMainHand, ItemSlot.ItemSlotOffHand, ItemSlot.ItemSlotRanged];
						detectedSlot = bottomSlots[slotIndex];
					}
				}

				if (detectedSlot != null) {
					itemsBySlot[detectedSlot] = itemSpec;
				}
			}
		});

		if (!itemsBySlot.some(item => item?.id)) {
			throw new Error('No equipped item slots were recognized. Your current gear was kept.');
		}
		equipmentSpec.items = itemsBySlot.map(item => item || ItemSpec.create());
		
		return { equipmentSpec, parsedRace, parsedProfessions: finalProfessions, unmappedGemEnchants: [...unmappedGemEnchants] };
	}

	private parseWarmaneTalentsHtml(html: string): { talentsStr: string, glyphs: Glyphs | null } {
		return parseWarmaneTalentsPage(html, this.simUI.sim.db, warmanePreferredTree(this.simUI.player.getTalentsString()));
	}
}

const sleep = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms));

// Read the imported character's identity instead of assuming it matches the open sim.
// This also rejects anti-bot/error pages before any player settings are changed.
function parseWarmaneCharacterClass(doc: Document): Class {
	const identity = doc.querySelector('.level-race-class')?.textContent || '';
	const match = identity.match(/\b(Death\s*Knight|Druid|Hunter|Mage|Paladin|Priest|Rogue|Shaman|Warlock|Warrior)\b/i);
	const charClass = nameToClass((match?.[1] || '').replace(/\s+/g, ''));
	if (charClass == Class.ClassUnknown) {
		throw new Error('Could not read the character class from Warmane. Check that the profile page loaded correctly.');
	}
	return charClass;
}

// The tree the sim is set up for (from its current talents), or -1 when it has no talents yet.
function warmanePreferredTree(currentTalents: string): number {
	return getTalentPoints(currentTalents) > 0 ? getTalentTree(currentTalents) : -1;
}

// Parses a Warmane armory talents page. Warmane lists both dual specs; take the one whose main
// tree matches preferredTree (so a Prot sim gets the Prot spec), else the spec active in game.
export function parseWarmaneTalentsPage(html: string, db: Database, preferredTree: number): { talentsStr: string, glyphs: Glyphs | null } {
	const doc = new DOMParser().parseFromString(html, 'text/html');

	const readTalents = (specId: string): string => {
		const container = doc.querySelector(`#spec-${specId}`);
		if (!container) return '';
		return Array.from(container.querySelectorAll('.talent-frame')).map(tree => {
			// Each talent shows "<spent>/<max>"; a talent string wants the spent digit per talent.
			const points = Array.from(tree.querySelectorAll('.talent-points'))
				.map(pt => pt.textContent?.trim().charAt(0) || '0');
			return points.join('').replace(/0+$/, '');
		}).join('-');
	};

	// The spec tabs (td[data-spec], "selected" = active in game) only exist with dual spec;
	// a single-spec character has just the #spec-0 talents container.
	const selectedId = doc.querySelector('td.selected[data-spec]')?.getAttribute('data-spec');
	const specs = Array.from(doc.querySelectorAll('.talents-container[id^="spec-"]'))
		.map(container => {
			const id = container.id.slice('spec-'.length);
			return { id, active: selectedId == null || id == selectedId, talentsStr: readTalents(id) };
		})
		.filter(spec => getTalentPoints(spec.talentsStr) > 0);

	const matchesSim = (spec: { talentsStr: string }) => getTalentTree(spec.talentsStr) == preferredTree;
	const chosen = specs.find(s => matchesSim(s) && s.active) || specs.find(matchesSim) || specs.find(s => s.active) || specs[0];
	if (!chosen) return { talentsStr: '', glyphs: null };

	let glyphs: Glyphs | null = null;
	const glyphsContainer = doc.querySelector(`div[data-glyphs="${chosen.id}"]`);
	if (glyphsContainer) {
		const glyphItemIds = (selector: string) => Array.from(glyphsContainer.querySelectorAll(selector)).map(node => {
			const match = (node.getAttribute('href') || '').match(/spell=(\d+)/);
			return match ? db.glyphSpellToItemId(parseInt(match[1], 10)) : 0;
		});
		const majors = glyphItemIds('.glyph.major a');
		const minors = glyphItemIds('.glyph.minor a');
		glyphs = Glyphs.create({
			major1: majors[0] || 0,
			major2: majors[1] || 0,
			major3: majors[2] || 0,
			minor1: minors[0] || 0,
			minor2: minors[1] || 0,
			minor3: minors[2] || 0,
		});
	}

	return { talentsStr: chosen.talentsStr, glyphs };
}

const throwCataError = () => {
	throw new Error(`WowSims does not support the Cata Pre-patch.
Please use: https://wowsims.github.io/cata/ instead`);
};

function glyphNameToID(glyphName: string, glyphsConfig: Record<number, GlyphConfig>): number {
	if (!glyphName) {
		return 0;
	}

	for (const glyphIDStr in glyphsConfig) {
		if (glyphsConfig[glyphIDStr].name == glyphName) {
			return parseInt(glyphIDStr);
		}
	}
	throw new Error(`Unknown glyph name '${glyphName}'`);
}

function glyphToID(glyph: string | JsonObject, db: Database, glyphsConfig: Record<number, GlyphConfig>): number {
	if (typeof glyph === 'string') {
		// Legacy version: AddOn exports Glyphs by name (string) only. Names must be in English.
		return glyphNameToID(glyph, glyphsConfig);
	}
	// New version exports glyph information in a table that includes the name and the glyph spell ID.
	return db.glyphSpellToItemId(glyph['spellID'] as number);
}
