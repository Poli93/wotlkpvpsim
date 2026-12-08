import { Spec } from '../core/proto/common.js';
import { Sim } from '../core/sim.js';
import { Player } from '../core/player.js';
import { TypedEvent } from '../core/typed_event.js';

import { RestorationShamanSimUI } from './sim.js';
import { installCoHealers } from '../core/healer_roster.js';

const sim = new Sim();
const player = new Player<Spec.SpecRestorationShaman>(Spec.SpecRestorationShaman, sim);
sim.raid.setPlayer(TypedEvent.nextEventID(), 0, player);
installCoHealers(sim, Spec.SpecRestorationShaman);

const simUI = new RestorationShamanSimUI(document.body, player);
