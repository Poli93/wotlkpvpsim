import "./index-6d46f689.chunk.js";
import { S as Spec, T as TypedEvent } from "./detailed_results-fcf3fb9e.chunk.js";
import { S as Sim, P as Player } from "./preset_utils-5bbc9a37.chunk.js";
import { E as EnhancementShamanSimUI } from "./sim-efa45308.chunk.js";
import "./totem_inputs-e765fe89.chunk.js";
const index = "";
const sim = new Sim();
const player = new Player(Spec.SpecEnhancementShaman, sim);
sim.raid.setPlayer(TypedEvent.nextEventID(), 0, player);
new EnhancementShamanSimUI(document.body, player);
//# sourceMappingURL=index-6fcb9274.entry.js.map
