"""Writes ui/core/constants/proc_rates_auto_gen.ts, the gear tab's proc rate notices.

    go run --tags=with_db ./tools/procrates          # the sim's rates -> tools/procrates/rates.json
    python -I tools/procrates/gen_notices.py --dbc "G:/Games/World of Warcraft 3.3.5a/dbc" \
        --ac-spell-proc tools/_dbcaudit/data/ac_spell_proc.sql
    npx prettier --write ui/core/constants/proc_rates_auto_gen.ts

A rate is confirmed when a Warmane test backs it (WARMANE_CONFIRMED) or the client files state
it: a proc chance in Spell.dbc is datamined and holds on Warmane. PPMs live on the server, so
only a Warmane test confirms one; AzerothCore's spell_proc is shown in the report as a lead.
Every other rate shows as a warning.
Gear effects and set bonuses the sim doesn't implement get a not implemented warning, except
effects no sim models (IRRELEVANT): teleports, goggles, kill triggers, PvP utility and the like.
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

# Equip lines the item's stats already carry (tools/database/wowhead_tooltips.go reads them).
STAT = re.compile(r"^(Increases spell power by \d+\.|Improves (hit|critical strike|haste) rating by \d+\.|Increases your spell penetration by \d+\."
                  r"|Restores \d+ mana per 5 sec\.|Increases (ranged )?attack power by \d+\.|Increases (armor penetration rating|your armor penetration) by \d+\.?"
                  r"|Increases your expertise rating by \d+\.|Increases defense rating by \d+\.|Increases your shield block rating by \d+\."
                  r"|Increases the block value of your shield by \d+\.|Increases your (dodge|parry) rating by \d+\.|Improves your resilience rating by \d+\.)$")
# Effects the sim has nothing to model with: travel, vision, professions, experience, kills, cosmetics, PvP utility.
IRRELEVANT = re.compile(r"teleport|returns you to|look far into the distance|fishing|underwater breathing|experience gained|kill(ing|s)? (a|the)? ?(target|creature|monsters)"
                        r"|when you kill|transform into|shows the location|everyone sees|movement impairing|loss of control|pushback|range of your"
                        r"|psychic scream|cyclone|cost of your (kick|maim|hamstring)|tranquilizing shot|chains of ice|resilience|mental combat|incapacitat"
                        r"|fear and snare|cannot attack or use physical abilities|mental protection field|brewfest|horseman|chill flow through you"
                        r"|summons? (a bundle|a new)|minimap|increases speed by|mount speed|swim speed|stealth|right click to summon"
                        r"|your fear spell|polymorph|grounding totem|intercept ability|movement speed by \d+% while|only active outdoors", re.I)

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
    # Talents: ("talent", class, field). Omen of Clarity: the user's Warmane logs fit 3.5 PPM on white swings.
    ("talent", "Druid", "omenOfClarity"): [{"ppm": 3.5}],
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
    # The client stores whole percents, cut down: 33% and 66% are the sim's 1/3 and 2/3.
    same = [s for s in known if abs(min(s["chance"], 100) - chance * 100) < 1]
    # The client files have no cooldowns: where spell_proc states one (not 0), the sim's must agree.
    same = [s for s in same if s["src"] in ("dbc", "text") or s["cooldown"] in (0, icd)]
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
    where = {"ac": "AzerothCore", "dbc": "client", "dbc+ac": "client chance, AzerothCore cooldown", "text": "client description",
             "text+ac": "client description, AzerothCore cooldown"}[src["src"]]
    return f"{out} (spell {src['spell']}, {where})"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--dbc", required=True, help="3.3.5a client DBC folder")
    ap.add_argument("--ac-spell-proc", required=True, help="AzerothCore spell_proc dump")
    ap.add_argument("--rates", default=f"{ROOT}/tools/procrates/rates.json")
    ap.add_argument("--db", default=f"{ROOT}/assets/database/db.json")
    ap.add_argument("--tooltips", default=f"{ROOT}/assets/db_inputs/wowhead_item_tooltips.csv")
    ap.add_argument("--spell-tooltips", default=f"{ROOT}/assets/db_inputs/wowhead_spell_tooltips.csv")
    ap.add_argument("--out", default=f"{ROOT}/ui/core/constants/proc_rates_auto_gen.ts")
    ap.add_argument("--report", default=f"{ROOT}/tools/procrates/report.md")
    ap.add_argument("--trees", default=f"{ROOT}/ui/core/talents/trees")
    args = ap.parse_args()

    rates = json.load(open(args.rates, encoding="utf-8"))
    game = GameData(args.dbc, args.ac_spell_proc, args.tooltips, args.spell_tooltips)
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
    # Gear effects the sim has nothing for: no item effect, and no code that names the item.
    handled = set(rates["itemEffects"]) | set(rates["idsInCode"])
    missing = []
    for item in db["items"]:
        if item["id"] in handled:
            continue
        lines = [text if kind == "Equip" else f"{kind}: {text}"
                 for kind, text in game.effect_lines(item["id"]) if not STAT.match(text) and not IRRELEVANT.search(text)]
        if lines:
            missing.append((item["id"], item["name"], lines))
    missing.sort()
    report.extend(["## Item effects not implemented", ""] + [f"- {name} ({iid}): {' '.join(t)}" for iid, name, t in missing] + [""])

    # Set bonuses: by name, implemented if any registration of the set implements those pieces.
    registered = {}
    for b in rates["setBonuses"]:
        for name in filter(None, (b["name"], b.get("altName"))):
            pieces = registered.setdefault(name, {})
            pieces[b["pieces"]] = pieces.get(b["pieces"], False) or b["implemented"]
    set_items = {}
    for item in db["items"]:
        if item.get("setName"):
            set_items.setdefault(item["setName"], []).append(item["id"])
    missing_sets = {}
    for name, ids in sorted(set_items.items()):
        bonuses = next((b for b in map(game.set_bonus_lines, ids) if b), {})
        for pieces, text in sorted(bonuses.items()):
            if not registered.get(name, {}).get(pieces) and not IRRELEVANT.search(text):
                missing_sets.setdefault(name, {})[pieces] = text
    report.extend(["## Set bonuses not implemented", ""] +
                  [f"- {name} {n}-piece: {text}" for name, b in missing_sets.items() for n, text in b.items()] + [""])

    # Talent proc rates, rank by rank. A talent's ranks are one rate each: the same label, kind and
    # cooldown, with a value per rank. Each rank is checked against that rank's own spell.
    tree_files = {"ClassDeathknight": "deathknight", "ClassDruid": "druid", "ClassHunter": "hunter", "ClassMage": "mage",
                  "ClassPaladin": "paladin", "ClassPriest": "priest", "ClassRogue": "rogue", "ClassShaman": "shaman",
                  "ClassWarlock": "warlock", "ClassWarrior": "warrior"}
    rank_spells = {}
    for cls, file in tree_files.items():
        for tree in json.load(open(f"{args.trees}/{file}.json", encoding="utf-8")):
            for t in tree["talents"]:
                rank_spells[(cls, t["fieldName"])] = t["spellIds"]
    report.extend(["## Talents", ""])
    talent_ts = {}
    for t in rates["talentRates"]:
        key = (t["class"], t["field"])
        spells = rank_spells.get(key, [])
        by_rate = {}
        for rank, rank_rates in enumerate(t["ranks"]):
            for r in rank_rates:
                k = (r.get("label", ""), "ppm" if r.get("ppm") else "chance", r.get("icdMs", 0))
                by_rate.setdefault(k, [0.0] * len(t["ranks"]))[rank] = r.get("ppm") or r.get("chance", 0)
        tested = WARMANE_CONFIRMED.get(("talent", t["class"].removeprefix("Class"), t["field"]))
        unused.discard(("talent", t["class"].removeprefix("Class"), t["field"]))
        out_rates = []
        for (label, kind, icd), values in sorted(by_rate.items()):
            if kind == "chance" and min(values) >= 1 and not icd:
                continue  # Every time, at every rank: nothing to show.
            per_rank = [{kind: v, "icdMs": icd, "label": label or None} for v in values]
            if tested and all(any(same_rate({k: v for k, v in r.items() if v}, x) for x in tested) for r in per_rank if r[kind]):
                status = "confirmed"
                counts["warmane"] += 1
            else:
                statuses = [classify({k: v for k, v in r.items() if v}, game.sources(spells[i:i + 1]) + game.stated_sources(spells[i]))
                            for i, r in enumerate(per_rank) if r[kind] and i < len(spells)]
                status = "confirmed" if statuses and all(x == "confirmed" for x in statuses) else "unconfirmed"
                counts[status] += 1
                if status != "confirmed":
                    seen = "; ".join(fmt_source(x) for i in range(len(spells))
                                     for x in game.sources(spells[i:i + 1]) + game.stated_sources(spells[i])) or "nothing"
                    report.append(f"- {t['class'].removeprefix('Class')} {t['field']}: sim {' / '.join(f'{v:g}' for v in values)}"
                                  f" {kind}{', ' + str(icd / 1000) + ' s cooldown' if icd else ''}{' ' + label if label else ''}. Game data: {seen}.")
            parts = [f"{kind}: [{', '.join(f'{v:g}' for v in values)}]"]
            if icd:
                parts.append(f"icdMs: {icd:g}")
            if label:
                parts.append(f"label: {ts_str(label)}")
            if status != "confirmed":
                parts.append("unconfirmed: true")
            out_rates.append("{ " + ", ".join(parts) + " }")
        if out_rates:
            talent_ts.setdefault(t["class"], []).append(f"\t\t{t['field']}: [{', '.join(out_rates)}],")
    report.append("")
    if unused:
        sys.exit(f"WARMANE_CONFIRMED entries with no sim rate: {sorted(unused)}")

    # Talents the sim's code never reads. Most do nothing a sim can model (range, crowd control,
    # movement): the ones that matter get a hand-kept notice in ui/core/constants/talent_notices.ts.
    unread = [t for t in rates["talents"] if not t["read"]]
    report.extend(["## Talents the sim never reads", "",
                   "Leads for ui/core/constants/talent_notices.ts: most of these change nothing a sim models.", ""] +
                  [f"- {t['class'].removesuffix('Talents')}: {t['field']}" for t in unread] + [""])

    ts = ["// Generated by tools/procrates/gen_notices.py from the sim's proc rates. Do not edit by hand.",
          "// unconfirmed: the game data does not state this rate, or states another one.",
          "",
          "import { Class } from '../proto/common';",
          "",
          "export interface GeneratedProcRate {",
          "\tppm?: number;",
          "\tchance?: number; // From 0 to 1.",
          "\ticdMs?: number;",
          "\tlabel?: string; // What rolls it, such as 'on Starfire'.",
          "\tunconfirmed?: boolean;",
          "}",
          "",
          "// A talent's rate at each rank: ppm[0] or chance[0] is rank 1.",
          "export interface GeneratedTalentRate {",
          "\tppm?: number[];",
          "\tchance?: number[];",
          "\ticdMs?: number;",
          "\tlabel?: string;",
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
    ts += ["};", "", "// Effects in an item's tooltip that the sim does not implement.",
           "export const UNIMPLEMENTED_ITEM_EFFECTS: Record<number, string[]> = {"]
    ts += [f"\t{iid}: [{', '.join(map(ts_str, lines))}], // {name}" for iid, name, lines in missing]
    ts += ["};", "", "// Set bonuses the sim does not implement, by set name, then pieces.",
           "export const UNIMPLEMENTED_SET_BONUSES: Record<string, Record<number, string>> = {"]
    ts += [f"\t{ts_str(name)}: {{ {', '.join(f'{n}: {ts_str(t)}' for n, t in b.items())} }}," for name, b in missing_sets.items()]
    ts += ["};", "", "// A talent's proc rates, a value per rank, by class, then the talent's field name in the talent trees.",
           "export const TALENT_PROC_RATES: Partial<Record<Class, Record<string, GeneratedTalentRate[]>>> = {"]
    for cls, lines in talent_ts.items():
        ts += [f"\t[Class.{cls}]: {{"] + lines + ["\t},"]
    ts += ["};", ""]

    with open(args.out, "w", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(ts))
    with open(args.report, "w", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(report))
    print(f"{counts['warmane']} tested on Warmane, {counts['confirmed']} confirmed by game data, {counts['unconfirmed']} unconfirmed rates; "
          f"{len(missing)} items and {sum(map(len, missing_sets.values()))} set bonuses with effects not implemented")


if __name__ == "__main__":
    main()
