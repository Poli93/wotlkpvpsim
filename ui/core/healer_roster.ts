// The healer team around the player in a healer sim. Every healer page fills Raid.co_healers with the
// co-healers the healing encounter asks for (healer_team.ts): the standard team, nobody (solo) or a custom
// team, so the player competes for heals like in a real raid. The co-healers are each spec's build
// (talents, glyphs, spec options, consumes, default APL) in the spec's preset gear for the sim's phase and the
// player's faction, so everyone heals on the same footing. The sim seats them in the healing encounter's
// free healer slots (healing_encounter.go placeCoHealers).

// Importing a spec's sim registers its config (getSpecConfig). This module is imported by the healer
// pages' index.ts, after their own sim, so the imports here never cycle back into individual_sim_ui.
import '../holy_paladin/sim.js';
import '../restoration_shaman/sim.js';
import '../healing_priest/sim.js';
import '../restoration_druid/sim.js';

import { CO_HEALER_CHOICES, CoHealer, coHealerName, encounterCoHealers } from './healer_team.js';
import { IndividualSimUIConfig, PresetBuild, applyBuild, applyOtherDefaults } from './individual_sim_ui.js';
import { Player, getSpecConfig } from './player.js';
import { findPresetGearForPhase } from './preset_utils.js';
import { Player as PlayerProto } from './proto/api.js';
import { Spec } from './proto/common.js';
import { Sim } from './sim.js';
import { TypedEvent } from './typed_event.js';

function coHealerBuild(config: IndividualSimUIConfig<any>, coHealer: CoHealer): PresetBuild<any> {
	if (coHealer == CoHealer.CoHealerHolyPriest) {
		const holy = config.builds.find(build => build.defaultName == 'Holy');
		if (holy) {
			return holy;
		}
	}
	return config.builds.find(build => build.isDefault) || config.builds[0];
}

// One co-healer, as the sim gets it.
function makeCoHealer(sim: Sim, coHealer: CoHealer, name: string): PlayerProto {
	const spec = CO_HEALER_CHOICES.find(c => c.coHealer == coHealer)!.spec;
	const config = getSpecConfig(spec) as IndividualSimUIConfig<any>;
	const build = coHealerBuild(config, coHealer);
	const phase = sim.getPhase();
	const eventID = TypedEvent.nextEventID();

	const player = new Player<any>(spec, sim);
	TypedEvent.freezeAllAndDo(() => {
		player.applySharedDefaults(eventID);
		player.setName(eventID, name);
		player.setRace(eventID, build.defaultFactionRaces[sim.getFaction()]);
		applyBuild(eventID, player, build, phase);
		applyOtherDefaults(eventID, player, { ...config.defaults.other, ...build.otherDefaults });
		player.setBuffs(eventID, config.defaults.individualBuffs);
		const gearPresets = config.presets.gear.filter(gear => !(build.excludeGear || []).includes(gear));
		const gear = findPresetGearForPhase(gearPresets, player, phase);
		player.setGear(eventID, sim.db.lookupEquipmentSpec(gear ? gear.gear : config.defaults.gear));
	});
	return player.toProto(false, true);
}

// Fills the sim's co-healers for a player of `playerSpec`. They're rebuilt when the team, phase, faction or
// raid size changes, and the sim gets copies (it edits gear in requests).
export function installCoHealers(sim: Sim, playerSpec: Spec) {
	let cacheKey = '';
	let cached: Array<PlayerProto> = [];
	sim.setCoHealers(() => {
		const encounter = sim.raid.getHealingEncounter();
		if (!encounter) {
			return [];
		}
		const team = encounterCoHealers(encounter, playerSpec);
		const key = `${team.join(',')}|${sim.getPhase()}|${sim.getFaction()}`;
		if (key != cacheKey) {
			cached = team.map((coHealer, i) => {
				const sameKind = team.filter(c => c == coHealer).length;
				const index = team.slice(0, i + 1).filter(c => c == coHealer).length;
				return makeCoHealer(sim, coHealer, coHealerName(coHealer) + (sameKind > 1 ? ` ${index}` : ''));
			});
			cacheKey = key;
		}
		return cached.map(player => PlayerProto.clone(player));
	});
}
