import "./index-6d46f689.chunk.js";
import { S as Spec, T as TypedEvent } from "./detailed_results-fcf3fb9e.chunk.js";
import { S as Sim, P as Player } from "./preset_utils-5bbc9a37.chunk.js";
import { M as MageSimUI } from "./sim-b6f3b8a4.chunk.js";
import "./apl_utils-1d3b5bde.chunk.js";
const index = "";
const sim = new Sim();
const player = new Player(Spec.SpecMage, sim);
sim.raid.setPlayer(TypedEvent.nextEventID(), 0, player);
new MageSimUI(document.body, player);
//# sourceMappingURL=index-0520859a.entry.js.map
