"""Writes ui/core/constants/proc_rates_auto_gen.ts, the gear tab's proc rate notices.

    go run --tags=with_db ./tools/procrates          # the sim's rates -> tools/procrates/rates.json
    python -I tools/procrates/gen_notices.py --dbc "G:/Games/World of Warcraft 3.3.5a/dbc" \
        --ac-spell-proc tools/_dbcaudit/data/ac_spell_proc.sql
    npx prettier --write ui/core/constants/proc_rates_auto_gen.ts

A rate is confirmed when a Warmane test backs it (WARMANE_CONFIRMED) or the client files state
it: a proc chance in Spell.dbc is datamined and holds on Warmane. PPMs live on the server, so
only a Warmane test confirms one; AzerothCore's spell_proc is shown in the report as a lead.
Every other rate shows as a warning.
Gear whose tooltip has a proc the sim doesn't implement gets a not implemented warning.
Also writes tools/procrates/report.md: each unconfirmed rate beside what the game data says.
"""
import argparse
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from gamedata import GameData  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

# Tooltip wording of a proc. Lines a chance to hit or crit, or kills, trigger don't count.
PROC = re.compile(r"chance to|chance on|has a chance|have a chance|% chance|chance of|Chance on hit|[Ee]ach time|When struck|[Ww]henever")
NOT_PROC = re.compile(r"critical (strike|effect) chance|chance to (hit|critically|crit|dodge|parry|block)|chance to be (hit|critically)"
                      r"|your chance|spell critical|hit chance|you kill|yields experience", re.I)

# Rates tested on Warmane. They show as confirmed while the sim rolls the rate that was tested;
# if the sim's rate changes, the gear shows a warning again until it is retested.
WARMANE_CONFIRMED = {
    ("item", 41400): [{"chance": 1, "icdMs": 40000}],  # Thundering Skyflare Diamond
    ("item", 49297): [{"ppm": 1}],  # Empowered Deathbringer
    ("item", 49500): [{"ppm": 1}],  # Raging Deathbringer
    ("item", 50415): [{"ppm": 2}],  # Bryntroll, the Bone Arbiter
    ("item", 50709): [{"ppm": 2}],  # Bryntroll, the Bone Arbiter (heroic)
    ("enchant", 3789): [{"ppm": 1}],  # Berserking
    ("set", "Frost Witch's Battlegear", 4): [{"chance": 0.15}],
    ("set", "Kirin Tor Garb", 4): [{"chance": 0.2}],
    ("set", "Ymirjar Lord's Battlegear", 4): [{"chance": 0.2}],
}

RATE_KEYS = ("ppm", "chance", "icdMs", "label")


def same_rate(a, b):
    return all(a.get(k) == b.get(k) for k in RATE_KEYS)


def classify(rate, sources):
    """'confirmed' or 'unconfirmed': whether the client files state the sim's chance."""
    ppm, chance, icd = rate.get("ppm", 0), rate.get("chance", 0), rate.get("icdMs", 0)
    if ppm:
        return "unconfirmed"  # Server-side: no client file states a PPM.
    # Chances the client files state; "ac" is AzerothCore's own chance in place of the client's.
    # A 100% chance on a dummy aura says nothing about a scripted chance below it.
    known = [s for s in sources if "chance" in s and s["src"] != "ac" and (s["chance"] < 100 or chance >= 1)]
    same = [s for s in known if abs(min(s["chance"], 100) - chance * 100) < 0.05]
    # The client files have no cooldowns: where spell_proc states one, the sim's must agree.
    same = [s for s in same if s["src"] == "dbc" or s["cooldown"] == icd]
    if same:
        return "confirmed"
    if not known and chance >= 1 and not icd:
        return "confirmed"  # Every time: nothing to measure.
    return "unconfirmed"


def ts_str(text):
    """A string literal as Prettier writes it: single quotes unless the text has one."""
    if "'" in text and '"' not in text:
        return json.dumps(text, ensure_ascii=False)
    return "'" + json.dumps(text, ensure_ascii=False)[1:-1].replace('\\"', '"').replace("'", "\\'") + "'"


def ts_rate(rate, status):
    parts = []
    for key in ("ppm", "chance", "icdMs"):
        if rate.get(key):
            parts.append(f"{key}: {rate[key]:g}")
    if rate.get("label"):
        parts.append(f"label: {ts_str(rate['label'])}")
    if status != "confirmed":
        parts.append("unconfirmed: true")
    return "{ " + ", ".join(parts) + " }"


def fmt_rate(rate):
    out = f"{rate['ppm']:g} PPM" if rate.get("ppm") else f"{rate.get('chance', 0) * 100:g}%"
    if rate.get("label"):
        out += " " + rate["label"]
    if rate.get("icdMs"):
        out += f", {rate['icdMs'] / 1000:g} s cooldown"
    return out


def fmt_source(src):
    out = f"{src['ppm']:g} PPM" if "ppm" in src else f"{src['chance']:g}%"
    if src["cooldown"]:
        out += f", {src['cooldown'] / 1000:g} s cooldown"
    where = {"ac": "AzerothCore", "dbc": "client", "dbc+ac": "client chance, AzerothCore cooldown"}[src["src"]]
    return f"{out} (spell {src['spell']}, {where})"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--dbc", required=True, help="3.3.5a client DBC folder")
    ap.add_argument("--ac-spell-proc", required=True, help="AzerothCore spell_proc dump")
    ap.add_argument("--rates", default=f"{ROOT}/tools/procrates/rates.json")
    ap.add_argument("--db", default=f"{ROOT}/assets/database/db.json")
    ap.add_argument("--tooltips", default=f"{ROOT}/assets/db_inputs/wowhead_item_tooltips.csv")
    ap.add_argument("--out", default=f"{ROOT}/ui/core/constants/proc_rates_auto_gen.ts")
    ap.add_argument("--report", default=f"{ROOT}/tools/procrates/report.md")
    args = ap.parse_args()

    rates = json.load(open(args.rates, encoding="utf-8"))
    game = GameData(args.dbc, args.ac_spell_proc, args.tooltips)
    db = json.load(open(args.db, encoding="utf-8"))

    report = ["# Unconfirmed proc rates", "",
              "Rates the gear tab shows as a warning, beside what the game data states for the gear's spells.", ""]
    counts = {"confirmed": 0, "warmane": 0, "unconfirmed": 0}
    unused = set(WARMANE_CONFIRMED)

    def entries(kind, rows, key_of, spells_of, name_of):
        out = []
        report.extend([f"## {kind}", ""])
        for e in rows:
            spells = list(dict.fromkeys(spells_of(e)))
            sources = game.sources(spells)
            tested = WARMANE_CONFIRMED.get(key_of(e))
            unused.discard(key_of(e))
            ts = []
            for rate in e["rates"]:
                if tested and any(same_rate(rate, t) for t in tested):
                    counts["warmane"] += 1
                    ts.append(ts_rate(rate, "confirmed"))
                    continue
                status = classify(rate, sources)
                counts[status] += 1
                ts.append(ts_rate(rate, status))
                if status != "confirmed":
                    seen = "; ".join(fmt_source(s) for s in sources) or "nothing"
                    line = f"- {name_of(e)}: sim {fmt_rate(rate)}. Game data: {seen}."
                    if tested:
                        line += f" Tested on Warmane: {', '.join(fmt_rate(t) for t in tested)}."
                    report.append(line)
            out.append((e, ts))
        report.append("")
        return out

    items = entries("Items", rates["items"], lambda e: ("item", e["id"]), lambda e: game.item_spells(e["id"]),
                    lambda e: f"{e['name']} ({e['id']})")
    enchants = entries("Enchants", rates["enchants"], lambda e: ("enchant", e["id"]), lambda e: game.enchant_spells(e["id"]),
                       lambda e: f"{e['name']} ({e['id']})")
    sets = entries("Set bonuses", rates["sets"], lambda e: ("set", e["name"], e["pieces"]),
                   lambda e: game.set_bonus_spells(e["name"], e["pieces"]), lambda e: f"{e['name']} {e['pieces']}-piece")
    if unused:
        sys.exit(f"WARMANE_CONFIRMED entries with no sim rate: {sorted(unused)}")

    # Procs on gear the sim has no effect for.
    with_effect = {e["id"] for e in rates["items"]} | {int(x.split()[1]) for x in rates["noProc"] if x.startswith("item ")}
    missing = []
    for item in db["items"]:
        if item["id"] in with_effect:
            continue
        lines = [f"Chance on hit: {text}" if kind == "Chance on hit" else text
                 for kind, text in re.findall(r"(Equip|Chance on hit): ([^.]*\.)", game.item_text(item["id"]))
                 if kind == "Chance on hit" or (PROC.search(text) and not NOT_PROC.search(text))]
        if lines:
            missing.append((item["id"], item["name"], " ".join(lines)))
    missing.sort()
    report.extend(["## Not implemented", ""] + [f"- {name} ({iid}): {text}" for iid, name, text in missing] + [""])

    ts = ["// Generated by tools/procrates/gen_notices.py from the sim's proc rates. Do not edit by hand.",
          "// unconfirmed: the game data does not state this rate, or states another one.",
          "",
          "export interface GeneratedProcRate {",
          "\tppm?: number;",
          "\tchance?: number; // From 0 to 1.",
          "\ticdMs?: number;",
          "\tlabel?: string; // What rolls it, such as 'on Starfire'.",
          "\tunconfirmed?: boolean;",
          "}",
          "",
          "export const ITEM_PROC_RATES: Record<number, GeneratedProcRate[]> = {"]
    ts += [f"\t{e['id']}: [{', '.join(r)}], // {e['name']}" for e, r in items]
    ts += ["};", "", "// By enchant effect ID.", "export const ENCHANT_PROC_RATES: Record<number, GeneratedProcRate[]> = {"]
    ts += [f"\t{e['id']}: [{', '.join(r)}], // {e['name']}" for e, r in enchants]
    ts += ["};", "", "// By set name (both factions' names), then pieces.",
           "export const SET_BONUS_PROC_RATES: Record<string, Record<number, GeneratedProcRate[]>> = {"]
    by_set = {}
    for e, r in sets:
        for name in filter(None, (e["name"], e.get("altName"))):
            by_set.setdefault(name, []).append(f"{e['pieces']}: [{', '.join(r)}]")
    ts += [f"\t{ts_str(name)}: {{ {', '.join(v)} }}," for name, v in sorted(by_set.items())]
    ts += ["};", "", "// Procs in an item's tooltip that the sim does not implement.",
           "export const UNIMPLEMENTED_ITEM_PROCS: Record<number, string> = {"]
    ts += [f"\t{iid}: {ts_str(text)}, // {name}" for iid, name, text in missing]
    ts += ["};", ""]

    with open(args.out, "w", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(ts))
    with open(args.report, "w", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(report))
    print(f"{counts['warmane']} tested on Warmane, {counts['confirmed']} confirmed by game data, {counts['unconfirmed']} unconfirmed rates; "
          f"{len(missing)} unimplemented item procs")


if __name__ == "__main__":
    main()
