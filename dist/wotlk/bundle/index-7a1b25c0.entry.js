import "./index-6d46f689.chunk.js";
import { S as Spec, T as TypedEvent } from "./detailed_results-fcf3fb9e.chunk.js";
import { S as Sim, P as Player } from "./preset_utils-5bbc9a37.chunk.js";
import { P as ProtectionPaladinSimUI } from "./sim-c045984f.chunk.js";
import "./apl_utils-1d3b5bde.chunk.js";
const index = "";
const sim = new Sim();
const player = new Player(Spec.SpecProtectionPaladin, sim);
player.enableHealing();
sim.raid.setPlayer(TypedEvent.nextEventID(), 0, player);
new ProtectionPaladinSimUI(document.body, player);
//# sourceMappingURL=index-7a1b25c0.entry.js.map
