# Feral Druid Lacerateweaving — Quick Visual Guide

Lacerateweaving means you spend most of your time in **Cat Form** doing your normal
damage, but whenever your Energy runs low you briefly pop into **Bear Form** to keep a
stacking bleed (**Lacerate**) at 5 stacks and throw a free **Mangle**, then hop back to
Cat. While in Bear, your Energy regenerates "for free" so you never sit idle.

> **The one-line idea:** Cat until you're low on Energy → jump to Bear, keep Lacerate at
> 5 stacks + Mangle → jump back to Cat → repeat. **Don't let Lacerate fall off.**

---

## 1. The core loop

```mermaid
flowchart TD
    START(["You're in Cat Form"]) --> CAT["Do your normal Cat rotation<br/>(see priority below)"]
    CAT --> Q1{"Is your Energy low?<br/>(roughly under 25-40)"}
    Q1 -- "No, still have Energy" --> CAT
    Q1 -- "Yes, running low" --> SHIFT1["Shift into Bear Form"]

    SHIFT1 --> BEAR["In Bear Form"]
    BEAR --> Q2{"Is Lacerate at 5 stacks<br/>and not about to expire?"}
    Q2 -- "No — needs work" --> LAC["Cast Lacerate<br/>(build/refresh to 5 stacks)"]
    LAC --> Q3
    Q2 -- "Yes — it's healthy" --> MANGLE["Cast Mangle (Bear)<br/>for a free bleed + damage"]
    MANGLE --> Q3

    BEAR -.->|"on each bear melee swing"| MAUL["Maul ONLY if you have spare Rage<br/>left over after the next<br/>Mangle/Lacerate"]

    Q3{"Has your Energy<br/>refilled enough?<br/>(or out of things to do in Bear)"}
    Q3 -- "Not yet" --> BEAR
    Q3 -- "Yes, topped up" --> SHIFT2["Shift back into Cat Form"]
    SHIFT2 --> START
```

*Shift to Bear when Energy gets low (~25-40), keep Lacerate at 5 stacks, shift back when topped up. Emergency-shift any time Lacerate is about to drop.*

---

## 2. Your Cat Form priority (do the first thing that applies)

```mermaid
flowchart TD
    P1{"Can you use Berserk?<br/>(and Rip is up)"} -- yes --> A1["Use Berserk"]
    P1 -- no --> P2{"Savage Roar down<br/>(or about to expire)?"}
    P2 -- yes --> A2["Refresh Savage Roar<br/>(needs 1+ combo point)"]
    P2 -- no --> P3{"5 combo points<br/>and Rip not on target?"}
    P3 -- yes --> A3["Cast Rip"]
    P3 -- no --> P4{"5 combo points<br/>and Rip + Roar have time left?"}
    P4 -- yes --> A4["Ferocious Bite"]
    P4 -- no --> P5{"Mangle debuff missing?"}
    P5 -- yes --> A5["Mangle (Cat)"]
    P5 -- no --> P6{"Rake not on target?"}
    P6 -- yes --> A6["Cast Rake"]
    P6 -- no --> P7{"Energy low?"}
    P7 -- yes --> A7["Weave into Bear<br/>(the loop above)"]
    P7 -- no --> P8{"Are you behind the target?"}
    P8 -- yes --> A8["Shred<br/>(your filler / combo builder)"]
    P8 -- "no (in front)" --> A9["Mangle (Cat) as filler<br/>(Shred needs to be behind)"]
```

*Berserk → keep Savage Roar up → keep Rip up → Bite (only with Rip+Roar safe) → keep Mangle debuff → keep Rake → weave → Shred filler.*

---

## 3. When to use Berserk (it's smarter than "on cooldown")

```mermaid
flowchart TD
    K1{"Is Rip up and you're<br/>not in a clearcast proc?"} -- no --> KNO["Wait"]
    K1 -- yes --> K2{"Is Tiger's Fury about to<br/>come off cooldown?"}
    K2 -- "yes, and there's plenty<br/>of fight left" --> KWAIT["Hold Berserk a moment<br/>so it lines up with Tiger's Fury"]
    K2 -- "no / waiting would<br/>waste Berserk uptime" --> K3{"Is this your LAST Berserk<br/>of the fight?<br/>(not enough time for another)"}
    K3 -- "No (early/mid fight)" --> KGO["Use Berserk now"]
    K3 -- "Yes, the last one" --> K4{"Is the fight nearly over<br/>(only ~18s left, or ~23s with Glyph)?"}
    K4 -- "Not yet" --> KWAIT2["Keep weaving Lacerate,<br/>save Berserk for the very end"]
    K4 -- "Yes, almost done" --> KGO
```

*Pair Berserk with Tiger's Fury. Since Berserk forces Cat form and drops Lacerate stacks, delay the fight's final Berserk to the last ~18s (~23s with Glyph of Berserk).*
