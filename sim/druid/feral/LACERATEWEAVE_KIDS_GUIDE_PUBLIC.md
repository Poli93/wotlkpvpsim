# Idan's Simple Lacerateweave Guide for Kids Who Can't Lacerateweave Good and Want to Learn to Lacerateweave Good

1. [The core Lacerateweaving priority](#1-the-core-lacerateweaving-priority)
2. [Tiger's Fury](#2-tigers-fury)
3. [When to use Berserk](#3-when-to-use-berserk)

---

## 1. The core Lacerateweaving priority

**Energy / Rage**
- `bearweaveNow` (shift to Bear): `Energy ≤ weaveEnergy`, no Omen proc, not in Berserk (≈38; ≈23 first stack)
  - `weaveEnergy = min(20*Furor, 85) − 30 − 20*latencySecs` (−15 if Furor > 3; −15 more if no Lacerate yet)
- `shiftNow` (leave Bear): `Energy + 15 + 10*latencySecs > furorCap`, or `Rage < 10` (without Powerbear), or (Rip refresh pending and `Rip < 3s`), or in Berserk, or Omen proc (unless still building/maintaining Lacerate)
- `powerbearNow`: `Rage < 10` and not shifting (talent) → powershift to build Rage
- Rage costs: Maul ≈ 13 · Lacerate ≈ 13 · Mangle (Bear) ≈ 18
- Maul only with spare Rage (and not already queued): ~13 leaving Bear · ~28 if Mangle next · ~23 if Lacerate next/dropping

**Buff / Debuff timers**
- `emergencyBearweave`: shift to Bear at any Energy if Lacerate `< 2.5s + latency` left (and not in Berserk)
- `emergencyLacerate`: in Bear, Lacerate now if `< 3s + 2*latency` left
- `lacerateNow`: build to 5 stacks, then refresh when `≤ 8s` left (and `Rage < 38` or about to leave Bear)
- Don't weave unless Rip outlasts the weave (`Rip ≥ now + 4.5s + 2*latency`)
- Enrage auto-casts when you shift into Bear (if off cooldown)

```mermaid
flowchart TD
    START(["In Cat Form"]) --> EMG{"emergencyBearweave?"}
    EMG -- "Yes" --> SHIFTIN["Shift to Bear (auto-Enrage)"]
    EMG -- "No" --> CAT["Do your normal Cat rotation"]
    CAT --> Q1{"bearweaveNow?"}
    Q1 -- "Yes" --> SHIFTIN
    Q1 -- "No" --> EMG
    SHIFTIN --> BEAR["In Bear Form"]

    BEAR --> B1{"emergencyLacerate?"}
    B1 -- "Yes" --> CLAC["Cast Lacerate"]
    B1 -- "No" --> B2{"shiftNow?"}
    B2 -- "Yes" --> SHIFTOUT["Shift to Cat"]
    B2 -- "No" --> B3{"powerbearNow?"}
    B3 -- "Yes" --> PB["Powerbear"]
    B3 -- "No" --> B4{"lacerateNow?"}
    B4 -- "Yes" --> CLAC
    B4 -- "No" --> B5{"Mangle (Bear) castable?"}
    B5 -- "Yes" --> CMANGLE["Cast Mangle (Bear)"]
    B5 -- "No" --> B6{"Lacerate castable?"}
    B6 -- "Yes" --> CLAC
    B6 -- "No" --> WAIT["Wait (build Rage from swings)"]

    CLAC --> BEAR
    CMANGLE --> BEAR
    PB --> BEAR
    WAIT --> BEAR
    SHIFTOUT --> START

    BEAR -.->|"each bear swing"| MAUL["Maul (see Maul rule)"]
```

**What Lacerateweave changes in your normal Cat rotation**
- Bite: needs Rip and Savage Roar each `≥ 10s` left (BiteTime = 10s, vs 4s normally)
- Savage Roar: clip/refresh it to outlast Rip by `≥ 12s` (MinRoarOffset = 12s, vs 25s normally)
- Rake: do **not** pool Energy for Rake (weave CPM is valued over Rake uptime)
- Shred early instead of pooling when a Lacerate refresh is synced with a pooled action, then weave early — avoids Energy-capping during the forced shift

---

## 2. Tiger's Fury

**Energy**
- `tfNow`: `Energy < ~40` (lower if you just used a GCD or have an Omen proc); never during Berserk

**Buff / Debuff timers**
- Delay TF if Lacerate would drop within `~3.5s` (refresh Lacerate first)

```mermaid
flowchart TD
    T1{"TF ready?"} -- "no" --> TN["Wait"]
    T1 -- "yes" --> T2{"tfNow?"}
    T2 -- "no" --> TN
    T2 -- "yes" --> T3{"Lacerate dropping soon?"}
    T3 -- "yes" --> T3a["Delay TF, refresh Lacerate"]
    T3 -- "no" --> TGO["Cast Tiger's Fury"]
```

---

## 3. When to use Berserk

#### **The Berserk algorithm**
Time Berserk for just after a Tiger's Fury *unless* we'll lose Berserk uptime by waiting for Tiger's Fury to come off cooldown. The latter exception is necessary for Lacerateweave rotation since TF timings can drift over time.

Additionally, for Lacerateweave rotation, postpone the final Berserk of the fight to as late as possible so as to minimize the impact of dropping Lacerate stacks during the Berserk window. Rationale for the 3 second additional leeway given beyond just berserk_dur (15s Default 20s with Glyph) is to be able to fit in a final TF and dump the Energy from it in cases where Berserk and TF CDs are desynced due to drift.

**Buff / Debuff timer**
- Final Berserk: when `fightRemaining < BerserkDuration + 3s` (~18s left; ~23s with Glyph)

```mermaid
flowchart TD
    K1{"Rip up AND not Omen?"} -- "no" --> KNO["Wait"]
    K1 -- "yes" --> K2{"TF coming up soon, AND fight long<br/>enough to still use this Berserk after waiting?"}
    K2 -- "yes" --> KWAIT["Hold Berserk to pair with TF"]
    K2 -- "no" --> K3{"Last Berserk of fight?"}
    K3 -- "No" --> KGO["Berserk now"]
    K3 -- "Yes" --> K4{"fightRemaining < BerserkDur + 3s?"}
    K4 -- "No" --> KWAIT2["Hold Berserk"]
    K4 -- "Yes" --> KGO
```
