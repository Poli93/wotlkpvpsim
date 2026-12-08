import { Spec } from '../core/proto/common.js';
import { Sim } from '../core/sim.js';
import { Player } from '../core/player.js';
import { TypedEvent } from '../core/typed_event.js';

import { HealingPriestSimUI } from './sim.js';
import { installCoHealers } from '../core/healer_roster.js';

const sim = new Sim();
const player = new Player<Spec.SpecHealingPriest>(Spec.SpecHealingPriest, sim);
sim.raid.setPlayer(TypedEvent.nextEventID(), 0, player);
installCoHealers(sim, Spec.SpecHealingPriest);

const simUI = new HealingPriestSimUI(document.body, player);
