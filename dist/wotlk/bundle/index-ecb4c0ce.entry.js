import "./index-6d46f689.chunk.js";
import { S as Spec, T as TypedEvent } from "./detailed_results-fcf3fb9e.chunk.js";
import { S as Sim, P as Player } from "./preset_utils-5bbc9a37.chunk.js";
import { S as SmitePriestSimUI } from "./sim-a695d524.chunk.js";
import "./presets-6519f047.chunk.js";
const index = "";
const sim = new Sim();
const player = new Player(Spec.SpecSmitePriest, sim);
sim.raid.setPlayer(TypedEvent.nextEventID(), 0, player);
new SmitePriestSimUI(document.body, player);
//# sourceMappingURL=index-ecb4c0ce.entry.js.map
