# wowsims/wotlk — Architecture Guide

A learning-oriented tour of the codebase, focused on the **Go simulation engine** and the **TypeScript UI** and how they talk to each other.

All diagrams below are [Mermaid](https://mermaid.js.org/) — they render automatically on GitHub and in VS Code (with the Mermaid extension).

---

## Table of contents

1. [High-level architecture](#1-high-level-architecture)
2. [Repository layout](#2-repository-layout)
3. [The proto interface (the contract)](#3-the-proto-interface-the-contract)
4. [Sim engine — class/struct UML](#4-sim-engine--classstruct-uml)
5. [End-to-end sequence: "user clicks Simulate"](#5-end-to-end-sequence-user-clicks-simulate)
6. [Inside `runOnce` — the event loop](#6-inside-runonce--the-event-loop)
7. [UI structure](#7-ui-structure)
8. [Adding a new spec — flow](#8-adding-a-new-spec--flow)

---

## 1. High-level architecture

The project is one repo with three cooperating layers: a **Go simulation engine**, a **protobuf interface**, and a **TypeScript browser UI**. The engine is compiled to **WebAssembly** and runs inside Web Workers in the user's browser — there is no real backend during simulation.

```mermaid
flowchart TB
    subgraph Browser["Browser (the user)"]
        UI["TypeScript UI<br/>(ui/, per-spec sites)"]
        WP["WorkerPool<br/>(ui/core/worker_pool.ts)"]
        subgraph Worker["Web Worker (ui/worker/sim_worker.js)"]
            WASM["lib.wasm<br/>(compiled Go sim)"]
        end
    end

    subgraph Source["Source"]
        Proto[".proto files<br/>(proto/)"]
        GoCore["Go sim/core<br/>+ sim/<spec>/"]
        TSCore["TS ui/core<br/>+ ui/<spec>/"]
    end

    Proto -. "protoc-gen-go" .-> GoCore
    Proto -. "protobuf-ts" .-> TSCore
    GoCore -. "GOOS=js GOARCH=wasm build" .-> WASM

    UI -- "RaidSimRequest (protobuf bytes)" --> WP
    WP -- "postMessage" --> Worker
    Worker -- "js.Global() callback" --> WASM
    WASM -- "RaidSimResult (bytes)" --> Worker
    Worker -- "postMessage" --> WP
    WP -- "RaidSimResult" --> UI

    NativeBin["wowsimwotlk binary<br/>(sim/web/main.go)<br/>optional native host"]
    NativeBin -. "embeds + serves" .-> UI
    NativeBin -- "in-process API call" --> GoCore
```

Two important properties of this setup:

- **The sim runs client-side.** The same Go code can also run as a native binary (`sim/web/main.go`) that hosts the UI over HTTP, but in normal use no server simulates anything — your browser does it via WASM.
- **Protobufs are the source of truth.** The `.proto` files generate both Go types (`sim/core/proto/*.pb.go`) and TS types (`ui/core/proto/*.ts`). Neither side can drift from the contract.

There's also a CLI ([cmd/wowsimcli/](cmd/wowsimcli/cli_main.go)) for running sims from the terminal, sharing the same engine.

---

## 2. Repository layout

```
wotlk/
├── proto/                 # .proto files — the contract between sim and UI
├── sim/                   # Go simulation engine
│   ├── core/              # The engine itself: Simulation, Unit, Spell, Aura, …
│   │   ├── proto/         # Generated Go protobuf types
│   │   └── stats/         # Stats math
│   ├── common/            # Shared item / set bonus / consumable code
│   ├── encounters/        # Pre-built bosses
│   ├── mage/  warrior/  rogue/  …   # One package per class (spec subpackages inside)
│   ├── wasm/main.go       # WASM entry point — exposes Go funcs to JS
│   ├── web/main.go        # Native binary entry point
│   └── register_all.go    # Wires every spec's RegisterX() into the engine
├── ui/                    # TypeScript browser frontend
│   ├── core/              # Shared UI: Sim, Player, Raid, WorkerPool, components
│   │   ├── components/    # Reusable widgets (gear picker, talent tree, …)
│   │   ├── proto/         # Generated TS protobuf types
│   │   └── proto_utils/   # Helpers on top of proto types
│   ├── worker/sim_worker.js   # Web Worker that hosts the WASM blob
│   ├── raid/              # The raid-sim site
│   ├── mage/  warrior/  … # One folder per individual spec site
│   └── detailed_results/  # The results popup window
├── cmd/wowsimcli/         # Terminal CLI front-end to the sim
├── assets/                # Item data, talent trees, icons, …
└── makefile               # All build commands
```

A useful mental rule: **`sim/` is the engine, `ui/` is the presentation, `proto/` is the contract.**

---

## 3. The proto interface (the contract)

Everything the UI sends to the sim, and everything the sim sends back, is a protobuf message defined under [proto/](proto/).

The four "RPCs" exposed by the WASM module ([sim/core/api.go](sim/core/api.go)):

| Function | Request | Result | Purpose |
|---|---|---|---|
| `ComputeStats` | `ComputeStatsRequest` | `ComputeStatsResult` | Snapshot of stats with current gear/buffs (no sim run) |
| `RunRaidSim` | `RaidSimRequest` | `RaidSimResult` | Run N iterations, return DPS/HPS/logs |
| `StatWeights` | `StatWeightsRequest` | `StatWeightsResult` | Compute EP/stat weights via repeated sims |
| `BulkSim` | `BulkSimRequest` | `BulkSimResult` | Compare many gear permutations |

The shapes themselves nest like this:

```mermaid
classDiagram
    class RaidSimRequest {
        +Raid raid
        +Encounter encounter
        +SimOptions sim_options
    }
    class Raid {
        +Party[] parties
        +RaidBuffs buffs
        +Debuffs debuffs
        +UnitReference[] tanks
    }
    class Party {
        +Player[] players
        +PartyBuffs buffs
    }
    class Player {
        +string name
        +Race race
        +Class class
        +EquipmentSpec equipment
        +Consumes consumes
        +oneof spec  // Mage | Warrior | ...
        +string talents_string
        +Glyphs glyphs
        +APLRotation rotation
    }
    class Encounter {
        +double duration
        +Target[] targets
        +ExecuteProportions
    }
    class SimOptions {
        +int32 iterations
        +int64 random_seed
        +bool debug
        +bool is_test
    }
    class RaidSimResult {
        +RaidMetrics raid_metrics
        +EncounterMetrics encounter_metrics
        +string logs
        +string error_result
    }
    class ProgressMetrics {
        +int32 completed_iterations
        +int32 total_iterations
        +double dps
        +RaidSimResult final_raid_result
    }

    RaidSimRequest --> Raid
    RaidSimRequest --> Encounter
    RaidSimRequest --> SimOptions
    Raid "1" *-- "*" Party
    Party "1" *-- "*" Player
    ProgressMetrics --> RaidSimResult : final
```

`Player.spec` is a protobuf **`oneof`** — one field per class/spec ([proto/api.proto:35-57](proto/api.proto#L35)). That's the mechanism that lets a single `Player` message carry class-specific options (talents, glyph choices, rotation knobs) without losing type safety.

---

## 4. Sim engine — class/struct UML

The engine lives in [sim/core/](sim/core/). Three concepts you must internalize:

- **`Simulation`** — one in-progress run. Owns the clock, RNG, and the queue of pending actions.
- **`Environment`** — the static world the Simulation runs in: the Raid (players), the Encounter (bosses), all units.
- **`Agent`** — the brain controlling a `Character`. Each spec implements this interface.

```mermaid
classDiagram
    class Simulation {
        +Environment env  (embedded)
        +SimOptions Options
        +Duration CurrentTime
        +Duration Duration
        -pendingActions []*PendingAction
        -rand Rand
        +RunOnce()
        +Step() bool
        +AddPendingAction(pa)
        +RandomFloat(label) float64
    }

    class Environment {
        +State EnvironmentState
        +Raid* Raid
        +Encounter Encounter
        +AllUnits []*Unit
        +BaseDuration Duration
        +construct()
        +initialize()
        +finalize()
    }

    class Raid {
        +Parties []*Party
        +AllUnits []*Unit
        +AllPlayerUnits []*Unit
        +GetMetrics() RaidMetrics
    }

    class Party {
        +Raid* Raid
        +int Index
        +Players []Agent
        +Pets []PetAgent
    }

    class Encounter {
        +Targets []*Target
        +TargetUnits []*Unit
        +Duration Duration
        +ExecuteProportion_35
    }

    class Agent {
        <<interface>>
        +GetCharacter() *Character
        +Initialize()
        +AddRaidBuffs(*RaidBuffs)
        +AddPartyBuffs(*PartyBuffs)
        +ApplyTalents()
        +Reset(*Simulation)
        +ExecuteCustomRotation(*Simulation)
    }

    class Character {
        +Unit  (embedded)
        +string Name
        +Race Race
        +Class Class
        +Spec Spec
        +Equipment
        +Consumes* Consumes
        +Party* Party
        +Pets []*Pet
    }

    class Unit {
        +UnitType Type
        +int32 Index
        +string Label
        +int32 Level
        +Env* Environment
        +Stats stats
        +Auras []*Aura
        +Spellbook []*Spell
        +AutoAttacks
        +Metrics
    }

    class Spell {
        +ActionID
        +Unit* Unit
        +SpellSchool SpellSchool
        +Cost SpellCost
        +DefaultCast Cast
        +CD Cooldown
        +ApplyEffects ApplySpellResults
        +Cast(sim, target) bool
    }

    class Aura {
        +string Label
        +Duration Duration
        +Unit* Unit
        +OnGain / OnExpire
        +OnSpellHit
        +OnPeriodicDamage
        +Activate(sim)
        +Deactivate(sim)
        +SetStacks(sim, n)
    }

    class PendingAction {
        +Duration NextActionAt
        +ActionPriority Priority
        +OnAction func(*Simulation)
        +CleanUp func(*Simulation)
    }

    Simulation --> Environment : embeds
    Environment "1" *-- "1" Raid
    Environment "1" *-- "1" Encounter
    Environment "1" o-- "*" Unit : AllUnits
    Raid "1" *-- "*" Party
    Party "1" o-- "*" Agent : Players
    Agent ..> Character : controls
    Character --|> Unit : embeds
    Unit "1" o-- "*" Spell
    Unit "1" o-- "*" Aura
    Simulation "1" o-- "*" PendingAction
    Spell ..> Aura : may apply
    Aura ..> Spell : reacts to
```

A few things worth highlighting:

- **`Character` embeds `Unit`** (Go's struct embedding). Bosses and pets are also `Unit`s — a lot of behavior is unified by that.
- **An `Agent` is *not* the player** — it's the *controller* of a `Character`. Each spec package (e.g. [sim/mage/mage.go](sim/mage/mage.go)) defines a struct that embeds `core.Character` and implements `Agent`.
- **`Spell` and `Aura` are the two main "verbs."** A spell does something at the moment it's cast; an aura is a persistent effect with lifecycle hooks (`OnGain`, `OnExpire`, `OnSpellHit`, `OnPeriodicDamage`, …) — every proc, every buff, every DoT tick is an Aura callback firing.
- **`PendingAction` is the unit of work** that the event loop consumes. The sim is fundamentally a priority queue of these.

---

## 5. End-to-end sequence: "user clicks Simulate"

What actually happens between pressing the button and seeing the DPS chart:

```mermaid
sequenceDiagram
    autonumber
    actor U as User
    participant UI as IndividualSimUI<br/>(ui/<spec>)
    participant SIM as Sim<br/>(ui/core/sim.ts)
    participant WP as WorkerPool<br/>(ui/core/worker_pool.ts)
    participant W as Web Worker<br/>(ui/worker/sim_worker.js)
    participant WASM as lib.wasm<br/>(Go sim, compiled)
    participant CORE as core.RunSim<br/>(sim/core/sim.go)

    U->>UI: Click "Simulate"
    UI->>SIM: runRaidSim()
    SIM->>SIM: build RaidSimRequest from<br/>Raid + Encounter + SimOptions
    SIM->>WP: raidSimAsync(request, onProgress)
    WP->>WP: pick least-busy worker,<br/>generate task id
    WP->>W: postMessage({msg:'raidSimAsync',<br/>id, inputData: bytes})

    W->>WASM: raidSimAsync(bytes, progressCallback)
    WASM->>WASM: googleProto.Unmarshal → RaidSimRequest
    WASM->>CORE: go core.RunRaidSimAsync(req, reporter)

    Note over CORE: NewSim() builds Environment<br/>(Raid + Encounter + Units)
    loop For each iteration (default 3000)
        CORE->>CORE: reseed RNG
        CORE->>CORE: runOnce() — full combat
        CORE-->>WASM: progress on reporter channel<br/>(throttled to ~100ms)
        WASM-->>W: progressCallback(bytes)
        W-->>WP: postMessage({msg:'progress', ...})
        WP-->>SIM: onProgress(ProgressMetrics)
        SIM-->>UI: emit progress event
    end

    CORE-->>WASM: final RaidSimResult on channel
    WASM-->>W: progressCallback with FinalRaidResult
    W-->>WP: postMessage(final result)
    WP-->>SIM: resolve raidSimAsync()
    SIM-->>UI: emit completion
    UI->>UI: open detailed_results window<br/>render charts, timeline, logs
```

Things to notice:

- The UI sends **binary protobuf bytes**, not JSON, across `postMessage`. JSON variants (`raidSimJson`, `computeStatsJson`) exist only for debugging.
- Progress is reported by the Go side over a **Go channel** (`chan *proto.ProgressMetrics`). The WASM wrapper drains that channel and invokes a JS callback the worker exposed to it. See [sim/wasm/main.go:232 `processAsyncProgress`](sim/wasm/main.go#L232).
- One real Web Worker per pool slot, **one WASM instance per worker.** WASM in browsers is single-threaded, so the only way to parallelize is more workers. Most users have 1.
- Each "task" carries a random 16-char id so multiple in-flight requests don't collide ([ui/core/worker_pool.ts:146](ui/core/worker_pool.ts#L146)).

---

## 6. Inside `runOnce` — the event loop

Once `core.RunSim` is in a single iteration, this is what's actually executing. The key entry is [`Simulation.runOnce`](sim/core/sim.go#L348) → `runPendingActions` → `Step`.

```mermaid
flowchart TD
    Start([runOnce begins]) --> Reset[reset:<br/>clear auras, reseed RNG,<br/>set Duration, CurrentTime=0]
    Reset --> Prepull[PrePull:<br/>schedule pre-combat actions<br/>e.g. pre-pot, pre-cast]
    Prepull --> Loop{Step}

    Loop --> CheckTime{What's the<br/>next event?}

    CheckTime -->|"weapon swing<br/>(earliest)"| WA[advanceWeaponAttacks:<br/>walk WeaponAttacks,<br/>fire trySwing]
    CheckTime -->|"recurring task<br/>(earliest)"| TASK[advanceTasks:<br/>RunTask on each Task<br/>e.g. mana ticks]
    CheckTime -->|"PendingAction<br/>(earliest)"| PA[Pop highest-priority PA<br/>from sorted slice]

    WA --> CheckEnd
    TASK --> CheckEnd
    PA --> Advance[advance:<br/>CurrentTime = NextActionAt,<br/>trigger execute-phase callbacks,<br/>tick aura trackers]
    Advance --> OnAction[pa.OnAction sim<br/>e.g. Agent picks a spell,<br/>casts it, applies result,<br/>auras react]
    OnAction --> CheckEnd

    CheckEnd{"CurrentTime >= Duration<br/>OR boss dead?"}
    CheckEnd -->|no| Loop
    CheckEnd -->|yes| Cleanup[Cleanup:<br/>CurrentTime = Duration,<br/>Raid.doneIteration,<br/>collect Metrics]
    Cleanup --> End([iteration done])
```

A few subtleties:

- **Pending actions are kept sorted descending by time** in a single slice, with the next event at the tail — `Step` pops from the end ([sim.go:466-505](sim/core/sim.go#L466)). New actions get inserted with `AddPendingAction`.
- **Weapon swings and Tasks are kept separate** from the main PA queue and merged in at `Step` time, because they reschedule themselves on each fire (autoattacks come back every swing timer) and would otherwise churn the queue.
- **`advance` is where time passes.** When time crosses certain thresholds (35% / 25% / 20% remaining), execute-phase callbacks fire; aura expirations are checked there too.
- **Agents act inside `OnAction`.** A typical player PA is a "GCD action" — when fired, the spec's `Rotation`/APL picks the next spell, the spell casts, the result calls back to any auras that subscribed via `OnSpellHit`, and a new PA is scheduled for the next GCD.

---

## 7. UI structure

The UI is **plain TypeScript + Vite, no framework.** Components are classes that render into the DOM directly. State change is propagated through a custom event system ([ui/core/typed_event.ts](ui/core/typed_event.ts)).

```mermaid
flowchart TB
    subgraph UICore["ui/core/ — shared"]
        SimUI["SimUI<br/>(sim_ui.ts)<br/>base for all sites"]
        ISU["IndividualSimUI<br/>(individual_sim_ui.ts)<br/>single-spec sites"]
        RSU["RaidSimUI<br/>(ui/raid/raid_sim_ui.ts)<br/>full-raid site"]

        Sim["Sim<br/>(sim.ts)<br/>top-level state container"]
        Raid["Raid<br/>(raid.ts)"]
        Party["Party<br/>(party.ts)"]
        Player["Player&lt;Spec&gt;<br/>(player.ts)"]
        Encounter["Encounter<br/>(encounter.ts)"]

        WP["WorkerPool<br/>(worker_pool.ts)"]
        Events["TypedEvent&lt;T&gt;<br/>(typed_event.ts)"]

        subgraph Components["components/"]
            GearPicker["gear_picker.tsx"]
            TalentPicker["talents/*"]
            EncounterPicker["encounter_picker.ts"]
            RotationTab["individual_sim_ui/rotation_tab.ts"]
            ResultsView["results_viewer.tsx<br/>detailed_results.ts"]
            RaidAction["raid_sim_action.ts"]
        end
    end

    subgraph Specs["ui/&lt;spec&gt;/ — per-spec sites"]
        MageUI["ui/mage/<br/>sim.ts, presets.ts, inputs.ts"]
        WarriorUI["ui/warrior/"]
        Etc["… 23 spec folders"]
    end

    subgraph Worker["ui/worker/"]
        SimWorker["sim_worker.js<br/>+ lib.wasm"]
    end

    ISU -->|extends| SimUI
    RSU -->|extends| SimUI

    Sim -->|owns| Raid
    Sim -->|owns| Encounter
    Sim -->|owns| WP
    Raid -->|"parties *"| Party
    Party -->|"players *"| Player

    SimUI --> Sim
    SimUI --> Components

    MageUI -->|instantiates| ISU
    WarriorUI -->|instantiates| ISU
    Etc -->|instantiates| ISU
    RSU --> Sim

    WP -->|postMessage| SimWorker

    Player -.emits.-> Events
    Raid -.emits.-> Events
    Sim -.emits.-> Events
    Events -.subscribed.-> Components
```

Key files and their roles:

| File | Role |
|---|---|
| [ui/core/sim.ts](ui/core/sim.ts) | The top-level state object. Owns `Raid`, `Encounter`, `WorkerPool`, settings. Builds `RaidSimRequest` and calls into `WorkerPool`. |
| [ui/core/player.ts](ui/core/player.ts) | One player's state (gear, talents, rotation, consumes, spec-specific options). Generic on `<SpecType>`. |
| [ui/core/raid.ts](ui/core/raid.ts), [party.ts](ui/core/party.ts) | Group containers, mirror the proto structure. |
| [ui/core/sim_ui.ts](ui/core/sim_ui.ts) | Base UI shell — tabs, header, footer, sim-action button. |
| [ui/core/individual_sim_ui.ts](ui/core/individual_sim_ui.ts) | Single-spec page. Sets up Gear/Rotation/Talents/Settings/Bulk tabs. |
| [ui/raid/raid_sim_ui.ts](ui/raid/raid_sim_ui.ts) | Multi-player raid page. |
| [ui/core/worker_pool.ts](ui/core/worker_pool.ts) | The bridge — wraps `RaidSimRequest` → `Uint8Array`, dispatches to a worker, decodes the result. |
| [ui/worker/sim_worker.js](ui/worker/sim_worker.js) | Hosts the WASM module, routes `postMessage` calls to Go-exposed functions. |
| [ui/core/typed_event.ts](ui/core/typed_event.ts) | The pub/sub primitive used everywhere instead of React state. |
| [ui/&lt;spec&gt;/](ui/mage/) | Per-spec sites — small files (presets, inputs, sim entry) that instantiate `IndividualSimUI` with spec-specific configuration. |

### How the UI talks to the engine (the bridge)

The whole "frontend ↔ backend" boundary is essentially this:

```mermaid
sequenceDiagram
    participant UI as IndividualSimUI / SimUI
    participant Sim as Sim (ui/core/sim.ts)
    participant Pool as WorkerPool
    participant Worker as SimWorker (1 per slot)
    participant JS as sim_worker.js
    participant WASM as lib.wasm (Go)

    Note over UI,Sim: User clicked Simulate
    UI->>Sim: runRaidSim()
    Sim->>Sim: assemble RaidSimRequest<br/>from Raid + Encounter
    Sim->>Pool: raidSimAsync(req, onProgress)
    Pool->>Worker: doApiCall("raidSimAsync", bytes, id)
    Worker->>JS: postMessage({msg, id, inputData})

    JS->>WASM: raidSimAsync(Uint8Array, progressFn)
    WASM->>WASM: Unmarshal proto bytes
    Note over WASM: core.RunRaidSimAsync runs<br/>in a goroutine
    loop progress reports
        WASM->>JS: progressFn(Uint8Array)
        JS->>Worker: postMessage({msg:'progress', id+'progress', outputData})
        Worker->>Pool: deliver to progress handler
        Pool->>Sim: onProgress(ProgressMetrics)
        Sim->>UI: emit (live DPS updates)
    end
    WASM->>JS: final ProgressMetrics with FinalRaidResult
    JS->>Worker: postMessage(final)
    Worker->>Pool: resolve promise
    Pool->>Sim: RaidSimResult
    Sim->>UI: emit complete → render results
```

The contract here is intentionally narrow: `(name, requestBytes, id) → resultBytes`. Everything else — types, validation, defaults — is on either side of the wire.

---

## 8. Adding a new spec — flow

If you ever want to add or modify a spec, the touch points form this pattern (see also the README's "Adding a Sim" section):

```mermaid
flowchart LR
    subgraph Proto["1. proto/"]
        Common[common.proto:<br/>add to Spec enum]
        SpecProto[YOUR_CLASS.proto:<br/>options, talents, rotation]
        Api[api.proto:<br/>add to Player.spec oneof]
    end

    subgraph Sim["2. sim/&lt;spec&gt;/"]
        SpecGo[spec.go: struct embedding<br/>core.Character + Agent impl]
        Talents[talents.go]
        Spells[spell_name.go × N]
        Register[RegisterX → RegisterAgentFactory]
    end

    subgraph SimReg["3. sim/register_all.go"]
        Reg[add RegisterX call]
    end

    subgraph UI["4. ui/&lt;spec&gt;/"]
        Index[index.ts: entry]
        SimTs[sim.ts: IndividualSimUI subclass]
        Presets[presets.ts: gear/talent presets]
        Inputs[inputs.ts: spec-specific inputs]
        Html[index.html]
    end

    subgraph UIReg["5. ui/core/"]
        Utils[proto_utils/utils.ts:<br/>spec metadata]
        Make[makefile: site target]
    end

    Common --> SpecProto --> Api
    Api -. generates .-> SpecGo
    Api -. generates .-> SimTs

    SpecGo --> Register --> Reg
    Index --> SimTs --> Presets
    SimTs --> Inputs
    Make --> Index
    Utils --> SimTs
```

The spec is "discovered" at runtime through the registry pattern in [sim/core/agent.go](sim/core/agent.go#L142): each spec calls `core.RegisterAgentFactory` at init, and `NewAgent` looks up the right factory by inspecting the proto `oneof` type via reflection.

---

## Further reading inside the repo

- **Spec implementation example:** [sim/mage/mage.go](sim/mage/mage.go) — see how `Mage` embeds `core.Character` and how spells are registered on it
- **A single spell:** [sim/mage/fireball.go](sim/mage/fireball.go) — typical structure: `SpellConfig` → `RegisterSpell`
- **APL (the modern rotation system):** [proto/apl.proto](proto/apl.proto) and `sim/core/apl_*.go`
- **The native server alternative:** [sim/web/main.go](sim/web/main.go) — same engine, served over HTTP
- **CLI front-end:** [cmd/wowsimcli/cli_main.go](cmd/wowsimcli/cli_main.go)
- **Original walkthrough:** the [README](README.md)'s "Adding a Sim" section is concise and accurate

When in doubt about *what runs when*, set `SimOptions.debug = true` and inspect `RaidSimResult.logs` — it's the engine's own annotated trace, formatted by [sim.go:283-287](sim/core/sim.go#L283).
