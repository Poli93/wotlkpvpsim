# Eclipse Cancelling — Balance Druid Playstyle Guide

> **TL;DR**
> - Cancelling **Solar Eclipse** to force a faster **Lunar Eclipse** is a **DPS loss on sustained single-target** (~2–3% in our sim testing).
> - It *feels* like a gain because it genuinely raises Lunar uptime **and** because a single pull swings wildly in its favor by luck.
> - It is only a **gain in narrow, timing-based cases**: lining a Lunar window up with a burst cooldown (Bloodlust/Heroism, a big on-use trinket, Starfall), or the opener.

---

## 1. How Eclipse actually works (the rules that matter)

Two buffs, mutually exclusive:

| Buff | Buffs | Procced by | Proc chance (3/3 Eclipse) |
|------|-------|-----------|---------------------------|
| **Solar Eclipse** | Wrath damage (+40%, +47% w/ T8 2pc) | **Starfire crit** | **100%** |
| **Lunar Eclipse** | Starfire crit (+40%, +47% w/ T8 2pc) | **Wrath crit** | **60%** |

> For our build, **Lunar is the stronger eclipse** — so the natural temptation is to cut Solar short and get back into Lunar ASAP.

Key timing facts:

- Each eclipse lasts **15 seconds**.
- Each eclipse has a **30 second internal cooldown (ICD)**.
- **The ICD starts when the eclipse *procs*, not when it ends.**
- While one eclipse is active, the other **cannot** proc.

Two consequences fall straight out of these rules:

1. **There is a hard uptime ceiling.** 15s duration ÷ 30s ICD = **50% maximum uptime per eclipse**, and 100% *combined* only if you alternate them perfectly. **You cannot beat this ceiling by cancelling.** Cancelling early can only ever *reduce* buffed time.
2. **Cancelling early does not pull the next proc forward.** Because the ICD is anchored to the *proc*, ending an eclipse early never lets it (or its partner) return any sooner than the ICD already allowed. All cancelling does is **end a buff early and open a "fishing" gap** where you cast unbuffed until the next crit procs the eclipse.

---

## 2. The "fishing gap" formula

After a cancel, you have **no eclipse buff at all** until you fish the next proc. On average that gap is:

```
gap = cast_time / (crit_chance × proc_chance)        (this is an AVERAGE; variance is large)
```

- **Lunar fishing** (you spam Wrath): `gap_L = T_wrath / (crit × 0.60)`
- **Solar fishing** (you spam Starfire): `gap_S = T_starfire / (crit × 1.00)`

**Example** — crit = 40%, Wrath cast = 1.5s, Starfire cast = 3.0s:

```
gap_L = 1.5 / (0.40 × 0.60) = 1.5 / 0.24 ≈ 6.3 s of unbuffed casting
gap_S = 3.0 / (0.40 × 1.00) = 3.0 / 0.40  = 7.5 s of unbuffed casting
```

Plug in your own crit and (haste-adjusted) cast times. The takeaway: **Lunar is the harder proc** (the extra 60% gate), so chasing it leaves you sitting in an unbuffed gap.

> These are *averages*. The number of casts to proc follows a geometric distribution, so the real gap is sometimes 1 cast and sometimes 10. **That variance is exactly why one pull looks like a big gain and the next looks like a big loss.**

---

## 3. Why it's a DPS loss (the data)

Test setup: **P2 gear, full raid buffs, 300s single target, 20,000 iterations.**

| Metric | No cancel | Cancel Solar→Lunar | Δ |
|---|---|---|---|
| **DPS** | **8915.5** | **8673.8** | **−241.7 (−2.7%)** |
| Lunar uptime | 117.3s (39.1%) | 129.6s (43.2%) | **+12.3s** |
| Solar uptime | 107.0s (35.7%) | 69.9s (23.3%) | **−37.1s** |
| **No eclipse (dead time)** | 75.8s (25.3%) | 100.5s (33.5%) | **+24.7s** |

Read the trade directly:

> **You give up 37s of Solar to gain only 12s of Lunar — and the remaining ~25s turns into pure unbuffed downtime.**

Notice the trap: cancelling **does** push Lunar uptime up (39% → 43%), so the strategy "works" at its stated goal. But you pay for those 4 percentage points of Lunar with ~12 points of Solar and a big pile of dead air.

### The value model

Total damage is proportional to time spent in each state × that state's multiplier:

```
Damage  ∝  t_Lunar · M_L  +  t_Solar · M_S  +  t_None · 1
```

(where `M_L`, `M_S` > 1 are your DPS multipliers while in each eclipse, and "None" = no buff = ×1.)

Cancelling moves time **out of a strong state (Solar) mostly into the worst state (no eclipse, ×1)**. Some goes into your best state (Lunar), but the dead time dominates, so the sum drops.

### Per-cancel intuition (why it's *always* negative on sustained damage)

Cancelling `s` seconds of Solar advances your whole rotation by `s` seconds. What fills the `s` seconds you "buy back" at the end of the fight is your *average* output, `M_avg`. So:

```
net per cancel  ≈  s · D · (M_avg − M_S)
```

`M_S` (an eclipse buff) is **always above** `M_avg` (your average includes downtime), so `M_avg − M_S < 0`. In plain words:

> **You're trading a guaranteed above-average buff (Solar) for a below-average mix that's heavy on dead air. That can't win on sustained DPS.**

---

## 4. When cancelling IS a gain

Cancelling buys **timing control** at the cost of **average uptime**. That's only worth it when timing is worth more than uptime:

1. **Burst alignment.** Force a **Lunar** (your strongest) window to line up with **Bloodlust/Heroism, a big on-use trinket, or Starfall.** Front-loading damage into a multiplicative burst window can outvalue a flat rotation — especially on fights with phases, priority-add windows, or an execute push.
2. **The opener.** Manage eclipses so you *start* the pull already in your strongest eclipse, stacked with prepot + Lust.
3. **Hard "damage in the first X seconds" checks** (enrage timers, burn phases). Same logic as burst alignment.

It is **not** a gain for plain sustained single-target, and never as a *reactive* "Lunar is off ICD, so cancel Solar" rule.

---

## 5. The variance warning (why people swear it works)

A single fishing gap is geometric and wildly variable. On one pull you proc Lunar off your first Wrath and the parse looks like **+4–5%**. Our single seeded sim iteration showed exactly that — **+4.5% on that one pull, but −2.7% averaged over 20,000 iterations.**

> **Never trust a single log when comparing this.** Proc luck dominates short samples. Only large samples (or sim averages) tell the truth.

---

## 6. Practical rules of thumb

- **Default: do not cancel.** Let the eclipses alternate naturally.
- **Cancel only to align Lunar with a burst cooldown** (Lust / trinket / Starfall) — and ideally only when Solar has little time left anyway, to minimize the buff you throw away.
- **Never cancel reactively** just because the other eclipse is off ICD.
- Remember the **50% uptime ceiling** on each eclipse: aggressively chasing one starves the other.

---

*Methodology: WoWSims (WotLK), Balance Druid, P2 gear, full raid buffs, 300s single-target Patchwerk, 20,000 iterations per rotation. "Cancel" rotation = cancel Solar Eclipse whenever Solar is active and Lunar's ICD is ready. Mechanics verified against the sim's Eclipse implementation (15s duration / 30s ICD; Solar 100% on Starfire crit, Lunar 60% on Wrath crit).*
