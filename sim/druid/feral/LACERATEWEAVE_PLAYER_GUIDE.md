# Feral Druid Lacerateweaving — Player's Guide

A plain-language version of the sim's rotation. Lacerateweaving means you spend
most of your time in **Cat Form** doing your normal damage, but whenever your
Energy runs low you briefly pop into **Bear Form** to refresh a stacking bleed
(**Lacerate**) and throw a free **Mangle**, then hop back to Cat. While you're in
Bear, your Energy regenerates "for free" so you never sit around waiting.

> **The one-line idea:** Cat until you're low on Energy → jump to Bear, keep
> Lacerate at 5 stacks + Mangle → jump back to Cat → repeat. Don't let Lacerate
> fall off.

---

## The core loop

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

---

## Your Cat Form priority (top to bottom — do the first thing that applies)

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

**Plain reading of the priority:**
1. **Berserk** when it's the right time (once Rip is ticking — see the Berserk section below; it's not just "on cooldown").
2. **Keep Savage Roar up** — never let it drop.
3. **Keep Rip up** at 5 combo points.
4. **Ferocious Bite** only when Rip and Roar both have plenty of time left.
5. **Keep the Mangle debuff** up (bleed damage bonus).
6. **Keep Rake up**.
7. When Energy is low → **weave into Bear**.
8. Otherwise → **Shred** to build combo points.

---

## When to use Berserk (it's smarter than "on cooldown")

Berserk is great damage, but during Berserk you **stay in Cat and stop weaving**,
which means your **Lacerate stacks fall off**. So the sim is careful about *when*
to press it:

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

**In plain terms:**

- **Pair Berserk with Tiger's Fury** when you can — pop TF, then Berserk, so both
  buffs overlap. (But don't sit waiting for TF if it would clip your Berserk uptime —
  TF timing drifts around when you're weaving.)
- **The last Berserk of the fight is special.** Since you'll drop Lacerate stacks
  during any Berserk, and you won't get another one anyway, **delay your final
  Berserk to the last ~18 seconds (~23 with Glyph of Berserk).** That way the Lacerate
  downtime happens right at the end where it costs you the least, and you can still
  squeeze in one final Tiger's Fury to dump Energy.

---

## Golden rules for doing it right

- **Never let Lacerate drop.** It takes a few seconds to rebuild 5 stacks, so if
  it's about to expire, do an *emergency* shift to Bear and refresh it — even if
  your Energy isn't low yet.
- **Time your weaves to when Energy is low,** not randomly. Shifting wastes a tiny
  bit of mana, so you only want to do it when you'd otherwise be starved for
  Energy in Cat.
- **Use the Bear time to regenerate Energy.** That's the whole point — you come
  back to Cat with a full(er) Energy bar.
- **Don't weave during Berserk.** Berserk halves your Cat ability costs, so you
  want to stay in Cat and dump Energy the whole time.
- **Tiger's Fury:** use it when your Energy is low to refill instantly — but if
  Lacerate is about to fall off, refresh Lacerate first, *then* Tiger's Fury,
  so you don't overflow your Energy bar.
- **Watch your mana.** Shifting costs mana. If you're too low to shift to Bear
  and back, skip the weave and just stay in Cat.
- **Maul is rage-permitting only.** While in Bear, only Maul if you'll still have
  enough Rage left for your next Mangle or Lacerate. Keeping the bleed up beats an
  extra Maul.
- **Don't start a weave at the very end of the fight.** If the boss will die before
  you'd have time to spend the Energy you're about to pool, just stay in Cat and keep
  pressing buttons. (The sim explicitly cancels weaves that can't "pay off" in time.)
- **Shred needs to be behind the target.** If you're stuck in front, use Mangle (Cat)
  as your filler instead.
- **Stagger Savage Roar and Rip.** Try not to let Roar and Rip expire at the same
  moment — it's fine (and good) to refresh Roar a little early at 5 combo points so it
  outlasts your current Rip, so you're never scrambling to reapply both at once.
- **During a big stat proc, favor Shred over re-Raking.** When a trinket/proc spikes
  your stats, Shred can do more damage *per Energy* than refreshing Rake. So if Rake
  would otherwise be due during a strong proc window, just Shred instead and refresh
  Rake once the proc ends. (This depends on your idol; the sim toggles it automatically.)

---

## Quick mental checklist while playing

| When you see... | Do this |
|---|---|
| Energy getting low in Cat | Shift to Bear |
| In Bear, Lacerate under 5 stacks or expiring soon | Cast Lacerate |
| In Bear, Lacerate healthy at 5 stacks | Cast Mangle (Bear) |
| In Bear, Energy refilled | Shift back to Cat |
| Lacerate about to fall off (any time) | Emergency shift to Bear, refresh it |
| Savage Roar / Rip / Rake / Mangle debuff fading | Refresh it (in Cat) |
| Berserk available + Rip up | Pop Berserk (see Berserk timing), stay in Cat |
| In Bear with spare Rage after Mangle/Lacerate | Maul |
| Nothing else to do, have Energy, behind target | Shred |
| Nothing else to do, have Energy, in front of target | Mangle (Cat) |
| Boss about to die | Stop weaving, dump Energy in Cat |
```
