// The healer teams of the healer sims, as HealingEncounter settings. Kept apart from healer_roster.ts (which
// builds the players and imports every healer spec's sim) so the encounter picker can use it without an
// import cycle.
import { HealingEncounter, HealingEncounter_CoHealer as CoHealer, HealingEncounter_RaidSize as RaidSize, Spec } from './proto/common.js';

export { CoHealer };

export const CO_HEALER_CHOICES: Array<{ coHealer: CoHealer; name: string; spec: Spec }> = [
	{ coHealer: CoHealer.CoHealerHolyPaladin, name: 'Holy Paladin', spec: Spec.SpecHolyPaladin },
	{ coHealer: CoHealer.CoHealerRestoShaman, name: 'Resto Shaman', spec: Spec.SpecRestorationShaman },
	{ coHealer: CoHealer.CoHealerDiscPriest, name: 'Disc Priest', spec: Spec.SpecHealingPriest },
	{ coHealer: CoHealer.CoHealerHolyPriest, name: 'Holy Priest', spec: Spec.SpecHealingPriest },
	{ coHealer: CoHealer.CoHealerRestoDruid, name: 'Resto Druid', spec: Spec.SpecRestorationDruid },
];

export function coHealerName(coHealer: CoHealer): string {
	return CO_HEALER_CHOICES.find(c => c.coHealer == coHealer)?.name || 'Healer';
}

// The standard teams, the player included:
//   25-man: Holy Paladin x2, Restoration Shaman, Discipline Priest, Restoration Druid.
//   10-man: a tank healer and a raid healer, Holy Paladin and Discipline Priest.
const TEAM_25: Array<CoHealer> = [
	CoHealer.CoHealerHolyPaladin,
	CoHealer.CoHealerHolyPaladin,
	CoHealer.CoHealerRestoShaman,
	CoHealer.CoHealerDiscPriest,
	CoHealer.CoHealerRestoDruid,
];
const TEAM_10: Array<CoHealer> = [CoHealer.CoHealerHolyPaladin, CoHealer.CoHealerDiscPriest];

// Healer slots in the raid (healing_encounter.go healerRaidLayout); the player takes one.
export function healerSlots(size: RaidSize): number {
	return size == RaidSize.RaidSize10 ? 2 : 5;
}

// The standard team around a player of `playerSpec`: the player takes the slot of their own spec. In 10-man a
// Restoration Shaman takes the tank healer's (the Paladin's) and a Restoration Druid the raid healer's (the
// Priest's).
export function standardCoHealers(size: RaidSize, playerSpec: Spec): Array<CoHealer> {
	const team = size == RaidSize.RaidSize10 ? [...TEAM_10] : [...TEAM_25];
	let own = team.findIndex(c => CO_HEALER_CHOICES.find(choice => choice.coHealer == c)!.spec == playerSpec);
	if (own == -1 && size == RaidSize.RaidSize10) {
		if (playerSpec == Spec.SpecRestorationShaman) {
			own = team.indexOf(CoHealer.CoHealerHolyPaladin);
		} else if (playerSpec == Spec.SpecRestorationDruid) {
			own = team.indexOf(CoHealer.CoHealerDiscPriest);
		}
	}
	team.splice(own == -1 ? team.length - 1 : own, 1);
	return team;
}

export enum HealerTeamMode {
	Standard,
	Solo,
	Custom,
}

export function healerTeamMode(encounter: HealingEncounter): HealerTeamMode {
	if (encounter.customCoHealers) {
		return HealerTeamMode.Custom;
	}
	return encounter.withoutCoHealers ? HealerTeamMode.Solo : HealerTeamMode.Standard;
}

// The co-healers an encounter asks for, in seating order: at most the free healer slots.
export function encounterCoHealers(encounter: HealingEncounter, playerSpec: Spec): Array<CoHealer> {
	switch (healerTeamMode(encounter)) {
		case HealerTeamMode.Solo:
			return [];
		case HealerTeamMode.Custom:
			return encounter.coHealerTeam.filter(c => c != CoHealer.CoHealerUnknown).slice(0, healerSlots(encounter.raidSize) - 1);
		default:
			return standardCoHealers(encounter.raidSize, playerSpec);
	}
}
