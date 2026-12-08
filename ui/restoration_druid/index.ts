import { Spec } from '../core/proto/common';
import { Sim } from '../core/sim';
import { Player } from '../core/player';
import { TypedEvent } from '../core/typed_event';
import { RestorationDruidSimUI } from './sim';
import { installCoHealers } from '../core/healer_roster';

const sim = new Sim();
const player = new Player<Spec.SpecRestorationDruid>(Spec.SpecRestorationDruid, sim);
sim.raid.setPlayer(TypedEvent.nextEventID(), 0, player);
installCoHealers(sim, Spec.SpecRestorationDruid);
export const simUI = new RestorationDruidSimUI(document.body, player);
