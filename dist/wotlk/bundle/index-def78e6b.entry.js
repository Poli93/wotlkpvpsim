import "./index-6d46f689.chunk.js";
import { S as Spec, T as TypedEvent } from "./detailed_results-fcf3fb9e.chunk.js";
import { S as Sim, P as Player } from "./preset_utils-5bbc9a37.chunk.js";
import { H as HealingPriestSimUI } from "./sim-f776b458.chunk.js";
const index = "";
const sim = new Sim();
const player = new Player(Spec.SpecHealingPriest, sim);
sim.raid.setPlayer(TypedEvent.nextEventID(), 0, player);
new HealingPriestSimUI(document.body, player);
//# sourceMappingURL=index-def78e6b.entry.js.map
