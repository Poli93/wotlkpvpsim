// Port of the GearScoreLite 3x04 addon (Mirrikat45) item and player scores.
// Follows the addon's formulas, quirks included, so the number matches what
// players see in game.

import { Class, HandType, ItemQuality, ItemSlot, ItemType, RangedWeaponType, WeaponType } from '../proto/common';
import { UIItem as Item } from '../proto/ui';
import { EquippedItem } from './equipped_item';
import { Gear } from './gear';

interface SlotType {
	slotMod: number;
	enchantable: boolean;
}

// GS_ItemTypes, keyed by the in-game INVTYPE_* names.
const SLOT_TYPES: Record<string, SlotType> = {
	RELIC: { slotMod: 0.3164, enchantable: false },
	TRINKET: { slotMod: 0.5625, enchantable: false },
	'2HWEAPON': { slotMod: 2.0, enchantable: true },
	WEAPONMAINHAND: { slotMod: 1.0, enchantable: true },
	WEAPONOFFHAND: { slotMod: 1.0, enchantable: true },
	RANGED: { slotMod: 0.3164, enchantable: true },
	THROWN: { slotMod: 0.3164, enchantable: false },
	RANGEDRIGHT: { slotMod: 0.3164, enchantable: false },
	SHIELD: { slotMod: 1.0, enchantable: true },
	WEAPON: { slotMod: 1.0, enchantable: true },
	HOLDABLE: { slotMod: 1.0, enchantable: false },
	HEAD: { slotMod: 1.0, enchantable: true },
	NECK: { slotMod: 0.5625, enchantable: false },
	SHOULDER: { slotMod: 0.75, enchantable: true },
	CHEST: { slotMod: 1.0, enchantable: true },
	WAIST: { slotMod: 0.75, enchantable: false },
	LEGS: { slotMod: 1.0, enchantable: true },
	FEET: { slotMod: 0.75, enchantable: true },
	WRIST: { slotMod: 0.5625, enchantable: true },
	HAND: { slotMod: 0.75, enchantable: true },
	FINGER: { slotMod: 0.5625, enchantable: false },
	CLOAK: { slotMod: 0.5625, enchantable: true },
};

// GS_Formula: A for ilvl > 120, B otherwise. Indexed by quality 2..4.
const FORMULA: Record<'A' | 'B', Record<number, { a: number; b: number }>> = {
	A: {
		4: { a: 91.45, b: 0.65 },
		3: { a: 81.375, b: 0.8125 },
		2: { a: 73.0, b: 1.0 },
	},
	B: {
		4: { a: 26.0, b: 1.2 },
		3: { a: 0.75, b: 1.8 },
		2: { a: 8.0, b: 2.0 },
	},
};

const SCALE = 1.8618;
const HUNTER_MELEE_MOD = 0.3164;
const HUNTER_RANGED_MOD = 5.3224;

// Maps a sim item to the INVTYPE_* the game reports for it.
function getEquipLoc(item: Item): string | null {
	switch (item.type) {
		case ItemType.ItemTypeHead:
			return 'HEAD';
		case ItemType.ItemTypeNeck:
			return 'NECK';
		case ItemType.ItemTypeShoulder:
			return 'SHOULDER';
		case ItemType.ItemTypeBack:
			return 'CLOAK';
		case ItemType.ItemTypeChest:
			return 'CHEST';
		case ItemType.ItemTypeWrist:
			return 'WRIST';
		case ItemType.ItemTypeHands:
			return 'HAND';
		case ItemType.ItemTypeWaist:
			return 'WAIST';
		case ItemType.ItemTypeLegs:
			return 'LEGS';
		case ItemType.ItemTypeFeet:
			return 'FEET';
		case ItemType.ItemTypeFinger:
			return 'FINGER';
		case ItemType.ItemTypeTrinket:
			return 'TRINKET';
		case ItemType.ItemTypeWeapon:
			switch (item.handType) {
				case HandType.HandTypeTwoHand:
					return '2HWEAPON';
				case HandType.HandTypeMainHand:
					return 'WEAPONMAINHAND';
				case HandType.HandTypeOffHand:
					if (item.weaponType == WeaponType.WeaponTypeShield) return 'SHIELD';
					if (item.weaponType == WeaponType.WeaponTypeOffHand) return 'HOLDABLE';
					return 'WEAPONOFFHAND';
				default:
					return 'WEAPON';
			}
		case ItemType.ItemTypeRanged:
			switch (item.rangedWeaponType) {
				case RangedWeaponType.RangedWeaponTypeBow:
					return 'RANGED';
				case RangedWeaponType.RangedWeaponTypeThrown:
					return 'THROWN';
				case RangedWeaponType.RangedWeaponTypeIdol:
				case RangedWeaponType.RangedWeaponTypeLibram:
				case RangedWeaponType.RangedWeaponTypeTotem:
				case RangedWeaponType.RangedWeaponTypeSigil:
					return 'RELIC';
				default:
					// Guns, crossbows and wands.
					return 'RANGEDRIGHT';
			}
		default:
			return null;
	}
}

// GearScore_GetItemScore: the item's score, enchant penalty included.
export function getItemGearScore(equippedItem: EquippedItem): number {
	const item = equippedItem._item;
	const equipLoc = getEquipLoc(item);
	if (!equipLoc) return 0;
	const slotType = SLOT_TYPES[equipLoc];

	let quality: number = item.quality;
	let ilvl = item.ilvl;
	let qualityScale = 1;
	if (quality == ItemQuality.ItemQualityLegendary) {
		qualityScale = 1.3;
		quality = ItemQuality.ItemQualityEpic;
	} else if (quality == ItemQuality.ItemQualityCommon || quality == ItemQuality.ItemQualityJunk) {
		qualityScale = 0.005;
		quality = ItemQuality.ItemQualityUncommon;
	}
	if (quality == ItemQuality.ItemQualityHeirloom) {
		quality = ItemQuality.ItemQualityRare;
		ilvl = 187.05;
	}
	if (quality < ItemQuality.ItemQualityUncommon || quality > ItemQuality.ItemQualityEpic) return 0;

	const formula = FORMULA[ilvl > 120 ? 'A' : 'B'][quality];
	let score = Math.floor(((ilvl - formula.a) / formula.b) * slotType.slotMod * SCALE * qualityScale);
	if (score < 0) score = 0;

	// GearScore_GetEnchantInfo: an enchantable item without an enchant loses 2% x SlotMOD.
	let enchantScale = 1;
	if (slotType.enchantable && !equippedItem._enchant) {
		const percent = Math.floor(-2 * slotType.slotMod * 100) / 100;
		enchantScale = 1 + percent / 100;
	}
	return Math.floor(score * enchantScale);
}

export interface GearScoreResult {
	gearScore: number;
	averageItemLevel: number;
}

// GearScore_GetScore: the player's total score and average item level over the
// equipped items (empty slots are left out of the average).
export function getGearScore(gear: Gear, playerClass: Class): GearScoreResult {
	const isHunter = playerClass == Class.ClassHunter;
	const mainHand = gear.getEquippedItem(ItemSlot.ItemSlotMainHand);
	const offHand = gear.getEquippedItem(ItemSlot.ItemSlotOffHand);

	// Two two-handers (Titan's Grip) count half each.
	let titanGrip = 1;
	if (mainHand && offHand && mainHand._item.handType == HandType.HandTypeTwoHand) titanGrip = 0.5;
	if (offHand && offHand._item.handType == HandType.HandTypeTwoHand) titanGrip = 0.5;

	let gearScore = 0;
	let levelTotal = 0;
	let itemCount = 0;
	gear.getItemSlots().forEach(slot => {
		const equippedItem = gear.getEquippedItem(slot);
		if (!equippedItem) return;

		let score = getItemGearScore(equippedItem);
		if (slot == ItemSlot.ItemSlotMainHand || slot == ItemSlot.ItemSlotOffHand) {
			if (isHunter) score *= HUNTER_MELEE_MOD;
			score *= titanGrip;
		} else if (slot == ItemSlot.ItemSlotRanged && isHunter) {
			score *= HUNTER_RANGED_MOD;
		}
		gearScore += score;
		levelTotal += equippedItem._item.ilvl;
		itemCount++;
	});

	return {
		gearScore: Math.max(0, Math.floor(gearScore)),
		averageItemLevel: itemCount > 0 ? Math.floor(levelTotal / itemCount) : 0,
	};
}

// GS_Quality: the colour the addon gives a score, per 1000-point bracket.
const QUALITY_COLORS: Record<number, [number, number, number, number][]> = {
	// [A, B, C, D] for red, green, blue: A + (score - B) * C * D
	6000: [
		[0.94, 5000, 0.00006, 1],
		[0.47, 5000, 0.00047, -1],
		[0, 0, 0, 0],
	],
	5000: [
		[0.69, 4000, 0.00025, 1],
		[0.28, 4000, 0.00019, 1],
		[0.97, 4000, 0.00096, -1],
	],
	4000: [
		[0.0, 3000, 0.00069, 1],
		[0.5, 3000, 0.00022, -1],
		[1, 3000, 0.00003, -1],
	],
	3000: [
		[0.12, 2000, 0.00012, -1],
		[1, 2000, 0.0005, -1],
		[0, 2000, 0.001, 1],
	],
	2000: [
		[1, 1000, 0.00088, -1],
		[1, 0, 0, 0],
		[1, 1000, 0.001, -1],
	],
	1000: [
		[0.55, 0, 0.00045, 1],
		[0.55, 0, 0.00045, 1],
		[0.55, 0, 0.00045, 1],
	],
};

// GearScore_GetQuality as a CSS colour.
export function getGearScoreColor(gearScore: number): string {
	const score = Math.min(gearScore, 5999);
	for (let i = 0; i <= 5; i++) {
		if (score > i * 1000 && score <= (i + 1) * 1000) {
			const [r, g, b] = QUALITY_COLORS[(i + 1) * 1000].map(([a, base, c, d]) => {
				const value = a + (score - base) * c * d;
				return Math.round(Math.min(1, Math.max(0, value)) * 255);
			});
			return `rgb(${r}, ${g}, ${b})`;
		}
	}
	return 'rgb(26, 26, 26)';
}
