# Feral Druid — Lacerateweave Rotation Flowchart

Derived from `sim/druid/feral/rotation.go` (the `BearweaveType == Lacerate` paths).
Lacerateweaving = periodically shapeshift Cat → Dire Bear to keep a 5-stack
Lacerate DoT rolling and squeeze in a Mangle (Bear), then shift back to Cat,
all while pooling Energy so the weave costs no Cat GCDs.

---

## 1. Top-level GCD loop

The true entry point is `APLActionCatOptimalRotationAction.Execute` (in
`apl_values.go`), which fires on every action opportunity: (a) if a melee swing just
procced **Omen of Clarity**, it reschedules the next decision for `latency` later;
(b) if the GCD is ready it runs `OnGCDReady` (below); and (c) it **always** runs
`doTigersFury` (see §5) regardless of GCD state.

```mermaid
flowchart TD
    A["OnGCDReady"] --> B{"usingHardcodedAPL<br/>and GCD ready?"}
    B -- no --> Z["return"]
    B -- yes --> C["cache missChance + bleedAura"]
    C --> D["preRotationCleanup"]

    D --> D1{"readyToGift?"}
    D1 -- yes --> D1a["flowerCast / GotW"] --> Z
    D1 -- no --> D2{"readyToShift?"}
    D2 -- yes --> D2a["shiftBearCat — execute pending shift<br/>input-delay realism"] --> Z
    D2 -- no --> E{"RotationType"}

    E -- SingleTarget --> F["doRotation"]
    E -- AoE --> G["doAoeRotation"]
    F --> H["postRotation:<br/>schedule next action,<br/>clamp to energy-cap time + latency"]
    G --> H
    H --> Z
```

`shiftBearCat` is deliberately two-pass: the first call just sets
`readyToShift = true` (simulating human input delay); the actual form change
happens on the next `preRotationCleanup`. Also note `preRotationCleanup` sets
`berserkUsed = true` whenever Berserk is active (feeds the §6 end-of-fight rule),
and on shifting into Cat with SnekWeave it resets the swing timer.

---

## 1b. Maul on every bear swing (`checkReplaceMaul`)

This is **not** part of the GCD loop — it runs on every main-hand auto-attack
while in Bear Form (wired via `ReplaceMHSwing` in `feral.go`). It decides whether
to replace the auto with a **Maul**, reserving enough Rage for the next Mangle or
Lacerate.

```mermaid
flowchart TD
    M0["Bear main-hand swing lands"] --> M1{"Maul queued/castable?"}
    M1 -- no --> Mauto["Just auto-attack (TryMaul)"]
    M1 -- yes --> M2["Compute energy/time leeway:<br/>will we stay in Bear after this GCD?<br/>(shiftNext)"]
    M2 --> M3{"What's coming next?"}
    M3 -- "shiftNext (leaving Bear)" --> Mr1["maulRageThresh = 10"]
    M3 -- "mangleNext" --> Mr2["maulRageThresh = 10 + Mangle cost"]
    M3 -- "lacerateNext" --> Mr3["maulRageThresh = 10 + Lacerate cost"]
    Mr1 --> M4
    Mr2 --> M4
    Mr3 --> M4
    M4{"current Rage at or above<br/>maulRageThresh?"}
    M4 -- yes --> M5["Queue Maul"] --> Mauto
    M4 -- no --> Mauto
```

**Lacerate-specific bit:** when Lacerateweaving, `lacerateNext` is true if Lacerate
is missing, under 5 stacks, or within `LacerateTime + GCD` of expiring; `mangleNext`
only fires if Mangle(Bear) is ready, Lacerate is *not* due, and the Mangle bleed
debuff needs refreshing (or we just shifted). This makes sure a Maul never starves
the Rage you need to keep Lacerate rolling.

---

## 2. doRotation — gather state & compute the weave gate

```mermaid
flowchart TD
    S["doRotation start"] --> S1["Read energy, rage, CPs,<br/>clearcast, rip/rake/lacerate DoTs"]
    S1 --> S2["Build PoolingActions:<br/>rip / rake / mangle / roar refresh costs"]

    S2 --> W1["furorCap = min(20 x Furor points, 85)<br/>weaveEnergy = furorCap - 30 - 20*latency"]
    W1 --> W2{"Furor greater than 3?"}
    W2 -- yes --> W3["weaveEnergy -= 15<br/>force 2-GCD weaves"]
    W3 --> W3a{"Lacerate not active yet?<br/>first-time stacking"}
    W3a -- yes --> W3b["weaveEnergy -= 15<br/>force 3-GCD weave"]
    W3a -- no --> W4
    W2 -- no --> W4

    W4["weaveEnd = now + 4.5s + 2*latency"]
    W4 --> BW{"bearweaveNow?<br/>energy at or below weaveEnergy<br/>AND not clearcast<br/>AND rip safe past weaveEnd<br/>AND not Berserk"}

    BW --> EOF{"End-of-fight check:<br/>can we still dump the pooled<br/>Energy before the fight ends?"}
    EOF -- no --> EOFx["cancel bearweave"]
    EOF -- yes --> EB
    EOFx --> EB

    EB["emergencyBearweave?<br/>Lacerate active AND<br/>remaining under 2.5s+latency"]
    EB --> OOM{"mana under 2x shiftCost?"}
    OOM -- yes --> OOMx["cancel weave, MarkOOM"]
    OOM -- no --> NEXT["proceed to form dispatch"]
    OOMx --> NEXT
```

Notes:
- **Concrete threshold (5/5 Furor → `furorCap` = 85):** you shift to Bear at
  `curEnergy <= ~38` while maintaining Lacerate (`85 − 30 − 15 − 20×latency`, ≈38 at
  100 ms), and at `~23` while first stacking Lacerate (`85 − 30 − 15 − 15 − 20×latency`).
  With 4/5 Furor (`furorCap` = 80) subtract 5 from each (~33 / ~18).
- The `tfExpectedBefore` extra-gate that normal bearweave applies is **skipped** for
  Lacerate weaving (`if bearweaveNow && BearweaveType != Lacerate`).
- **End-of-fight bearweave check** (493–496): even if energy/rip/Berserk all say
  "weave," it's cancelled if you couldn't spend the resulting pooled Energy before the
  fight ends (`weaveEnd + floor(energyToDump/42)s` must land before the end).
- **`emergencyBearweave`** ignores the energy gate entirely — if Lacerate is about to
  fall off, you weave anyway (subject only to the mana/OOM check).
- The parallel **Flowerweave** branches (`flowershiftNow`, GotW) in this function are
  **inactive during Lacerateweaving** (`FlowerWeave` is false) and are omitted here.

---

## 3. Form dispatch — the heart of the weave

```mermaid
flowchart TD
    NEXT{"In Cat Form?"}

    NEXT -- "NO, in Bear Form" --> B0
    NEXT -- "YES, in Cat Form" --> C_EB

    %% ---------- BEAR FORM BRANCH ----------
    B0["buildLacerate = stacks under 5 or not active"]
    B0 --> B1["maintainLacerate = built AND<br/>remain at or below LacerateTime AND<br/>rage under 38 or shiftNext"]
    B1 --> B2["lacerateNow = buildLacerate or maintainLacerate"]
    B2 --> B3["emergencyLacerate = active AND<br/>remain under 3s + 2*latency"]

    B3 --> B4["shiftNow / shiftNext from<br/>energy leeway, rip pending, Berserk"]
    B4 --> B4a{"powerbear talent?"}
    B4a -- no --> B4b["shiftNow OR-EQUALS rage under 10"]
    B4a -- yes --> B4c["powerbearNow = not shiftNow AND rage under 10"]

    B4b --> B4d
    B4c --> B4d
    B4d["If NOT casting Lacerate this GCD:<br/>shiftNow OR-EQUALS clearcast active<br/>(don't waste an OOC proc in Bear)"]
    B4d --> B4e["End-of-fight: if not already shifting,<br/>shift now if there's no time left<br/>to dump the pooled Energy"]
    B4e --> DEC

    DEC{"priority"}
    DEC -- "emergencyLacerate AND castable" --> DL["Cast Lacerate"] --> RET0["return"]
    DEC -- "shiftNow" --> SH{"canDelayShift?<br/>snekweave swing sync"}
    SH -- yes --> SHd["wait for next bear swing"]
    SH -- no --> SHr["readyToShift = true → Cat"]
    DEC -- "powerbearNow" --> PB["shiftBearCat powershift"]
    DEC -- "lacerateNow AND castable" --> CL["Cast Lacerate"] --> RET0
    DEC -- "MangleBear castable" --> MB["Cast Mangle Bear"] --> RET0
    DEC -- "Lacerate castable" --> CL2["Cast Lacerate"] --> RET0
    DEC -- "else" --> WS["wait for next swing"]

    %% ---------- CAT FORM BRANCH ----------
    C_EB{"emergencyBearweave?"}
    C_EB -- yes --> C_EBs["readyToShift = true → Bear"] --> RET1["return"]
    C_EB -- no --> CAT2["Cat ability priority list (section 4)"]
```

`maintainLacerate` only refreshes when rage is low (`< 38`) or a shift is coming
anyway — otherwise it lets stacks ride to avoid wasting a Bear GCD.

---

## 4. Cat-form ability priority (with Lacerate-aware tweaks)

```mermaid
flowchart TD
    P0["Cat Form priority"] --> P1{"berserkNow?"}
    P1 -- yes --> P1a["Cast Berserk"]
    P1 -- no --> P2{"roarNow?<br/>SR down or clipRoar"}
    P2 -- yes --> P2a["Cast Savage Roar"]
    P2 -- no --> P3{"ripNow?<br/>5 CP, no rip, over 10s left"}
    P3 -- yes --> P3a["Cast Rip"]
    P3 -- no --> P4{"biteNow?<br/>biteBeforeRip / biteAtEnd"}
    P4 -- yes --> P4a["Cast Ferocious Bite"]
    P4 -- no --> P5{"mangleNow?<br/>refresh bleed debuff"}
    P5 -- yes --> P5a["Cast Mangle Cat"]
    P5 -- no --> P6{"rakeNow?"}
    P6 -- yes --> P6a["Cast Rake"]
    P6 -- no --> P7{"bearweaveNow?"}
    P7 -- yes --> P7a["readyToShift = true → Bear"]
    P7 -- no --> P7b{"MangleSpam setting on,<br/>OR in front of target<br/>(can't Shred)?"}
    P7b -- yes --> P7c["Mangle (Cat) as filler<br/>(when excess Energy allows)"]
    P7b -- no --> P8["Shred / pool Energy"]

    P8 --> P8a{"ignorePooling?<br/>Berserk OR Lacerate about<br/>to expire and synced"}
    P8a -- yes --> P8b["Shred now if energy at or above cost,<br/>do not pool"]
    P8a -- no --> P8c["Shred if excessE at or above cost<br/>or clearcast or near energy cap"]
```

The condition gates feeding this list carry a few weave-relevant details the boxes
abbreviate:
- **Rip/Rake with Omen procs:** when no bleed is up yet, Rip and Rake are allowed
  *during* a Clearcast proc (and prioritized) to get the bleed started.
- **Rake DPE check (`calcBuilderDpe`)** — when `RakeDpeCheck` is on (depends on the
  equipped idol), Rake is only cast if it beats Shred on **damage-per-Energy**:
  - `shredDpe = Shred initial damage / Shred cost`
  - `rakeDpe = (Rake initial damage + Rake tick damage x usable ticks) / Rake cost`
    (usable ticks are capped by the fight's remaining time)
  - `rakeNow` stays true only if `rakeDpe > shredDpe`.

  The point: when a **dynamic proc** (trinket, weapon enchant, etc.) temporarily spikes
  your stats, Shred can out-value Rake per Energy, so the rotation skips the Rake
  refresh until the proc fades.
- **Rake** is also skipped if there isn't time to use all Glyph-of-Shred Rip extensions
  before Rip falls off. Energy pooling for Rake is **disabled** in weave rotations
  (weave CPM is valued over Rake uptime).
- **Bite** during Berserk adds an Energy ceiling (`curEnergy <= BerserkBiteThresh`).
  Outside Berserk, Bite (`biteBeforeRip`) also requires both Rip *and* Savage Roar to
  have at least `BiteTime` remaining (`canBite`), so a Bite never shortens them.
- **Mangle** clips only if it won't change the total number of Mangles cast.
- **Savage Roar (`clipRoar`)**: Roar is refreshed *early* (clipped) when you have
  enough combo points for the new Roar to outlast the current Rip by at least
  `MinRoarOffset` — this keeps Roar and Rip from expiring together. It won't clip if
  Roar already extends well past Rip (`> ripDur + RipLeeway`) or past the fight end.

Berserk has a Lacerate-specific tail rule: the **final** Berserk of the fight is
delayed as late as possible (`simTimeRemain < BerserkAura.Duration + 3s`) to
minimize dropping Lacerate stacks during the Berserk window.

---

## 5. Tiger's Fury — Lacerate delay rule (`doTigersFury`)

```mermaid
flowchart TD
    T0["doTigersFury"] --> T1{"TF ready?"}
    T1 -- no --> Tz["return"]
    T1 -- yes --> T2["tfNow = energy under threshold<br/>AND not Berserk"]
    T2 --> T3{"Lacerateweaving?"}
    T3 -- yes --> T4["delay TF if Lacerate expires<br/>within ~3.5s / 3 GCDs<br/>so we do not energy-cap"]
    T3 -- no --> T5
    T4 --> T5{"tfNow still true?"}
    T5 -- yes --> T6["Cast Tiger's Fury<br/>+ kick GCD loop"]
    T5 -- no --> Tz
```

---

## 6. Berserk algorithm (the `berserkNow` decision, Lacerate-aware)

```mermaid
flowchart TD
    BK0["Evaluate Berserk"] --> BK1{"Berserk off cooldown<br/>AND Rip active<br/>AND not clearcast?"}
    BK1 -- no --> BKno["Don't Berserk yet"]
    BK1 -- yes --> BK2{"waitForTf?<br/>TF coming up soon AND<br/>waiting won't cost Berserk uptime<br/>(enough fight left)"}
    BK2 -- "yes — hold for TF" --> BKno
    BK2 -- no --> BK3{"Lacerateweaving<br/>AND already used Berserk once<br/>AND not enough time left<br/>for another full Berserk cycle?"}
    BK3 -- "no (early/mid fight)" --> BKgo["Use Berserk now"]
    BK3 -- "yes — this is the LAST Berserk" --> BK4{"Is the fight almost over?<br/>(time left under<br/>Berserk duration + 3s)"}
    BK4 -- "not yet — keep waiting" --> BKno
    BK4 -- "yes — fit it in at the very end" --> BKgo
```

**Two Lacerate-specific behaviors this captures:**

1. **`waitForTf`** — normally Berserk is timed for *just after* a Tiger's Fury so
   their windows overlap. The exception (`!waitForTf` still allowing Berserk) exists
   because in Lacerateweave, TF timings **drift** over the fight, so blindly waiting
   for TF could waste Berserk uptime.
2. **End-of-fight delay** — the **final** Berserk is postponed as late as possible
   (`simTimeRemain < BerserkAura.Duration + 3s`). Reason: a Berserk window forces you
   to stay in Cat dumping Energy, during which **Lacerate stacks drop**. If you can't
   fit another full Berserk cooldown before the fight ends anyway, you delay this last
   one so the Lacerate downtime lands at the very end where it matters least. The extra
   3s leeway lets you squeeze in a final Tiger's Fury and dump its Energy even if
   Berserk/TF cooldowns are desynced from drift.

---

## 7. Scheduling the next action (end of `doRotation`)

When nothing is cast this GCD (we're pooling Energy), the rotation schedules *when*
to wake up and re-evaluate, so it never sits idle through an important timer.

```mermaid
flowchart TD
    N0["nextAction = now + time-to-afford next ability"] --> N1["Pull earliest pooled-action<br/>refresh time (rip/rake/mangle/roar)"]
    N1 --> N2{"Lacerateweaving AND<br/>Lacerate active?"}
    N2 -- yes --> N3["Also schedule a wake-up just before<br/>Lacerate expires<br/>(expire - 1.5s - 3*latency)<br/>so we can save it in time"]
    N2 -- no --> N4
    N3 --> N4["nextAction = earliest of all the above"]
    N4 --> N5["(postRotation also clamps this to<br/>the Energy-cap time + latency)"]
```

This Lacerate-expiry wake-up is what guarantees an *emergency* bear shift actually
fires in time even when you'd otherwise be pooling Energy quietly in Cat.

---

## Key Lacerateweave knobs (from `FeralDruidRotation` / `setupRotation`)

| Field | Lacerateweave value | Purpose |
|-------|--------------------|---------|
| `BearweaveType` | `Lacerate` (set when `BearWeaveActive`) | enables the weave |
| `LacerateTime` | `8s` | refresh window for `maintainLacerate` |
| `MinRoarOffset` | 12s (14s T7-2P / 27s T8-4P) | Roar clip vs Rip alignment |
| `BiteTime` | `10s` | min Rip+Roar duration before biting |
| `weaveEnergy` | `furorCap − 30 − 20·latency` (−15/−30 with Furor over 3) | energy gate to enter Bear |
| Emergency thresholds | bearweave `< 2.5s+lat`, lacerate `< 3s+2·lat` | save Lacerate from falling off |
```
