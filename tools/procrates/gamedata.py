"""Game data for the gear tab's proc rates: what the 3.3.5a client files and AzerothCore's
spell_proc table say about each proc the sim rolls.

The client files (Spell.dbc, ItemSet.dbc, SpellItemEnchantment.dbc) state proc chances.
PPMs and internal cooldowns are server-side: AzerothCore's spell_proc rows are the only
source for those here.
"""
import html
import json
import re
import struct

SPELL_FIELDS = 234


def clean(fragment):
    """Tooltip HTML as plain text, without Wowhead's own proc rate note."""
    text = html.unescape(re.sub(r"<[^>]+>", "", fragment))
    text = re.sub(r"\s*\(Proc (chance|rate)[^)]*\)", "", text)
    return re.sub(r"\s+", " ", text).strip()


def read_dbc(path, nfields):
    d = open(path, "rb").read()
    magic, nrec, nfld, rsz, _ = struct.unpack_from("<4s4I", d, 0)
    assert magic == b"WDBC" and nfld == nfields, (path, magic, nfld)
    strs = d[20 + nrec * rsz:]

    def s(o):
        return strs[o:strs.index(b"\0", o)].decode("utf-8", "replace")

    rows = [struct.unpack_from(f"<{nfields}I", d, 20 + i * rsz) for i in range(nrec)]
    return rows, s


class GameData:
    def __init__(self, dbc_dir, ac_spell_proc, item_tooltips, spell_tooltips=None):
        rows, _ = read_dbc(f"{dbc_dir}/Spell.dbc", SPELL_FIELDS)
        # procChance (35) and each effect's aura (95..97) and trigger spell (116..118).
        self.spells = {r[0]: r for r in rows}

        rows, s = read_dbc(f"{dbc_dir}/ItemSet.dbc", 53)
        # 0 ID, 1 Name (enUS), 35..42 SetSpellID, 43..50 SetThreshold
        self.set_spells = {}
        for r in rows:
            name = s(r[1])
            for spell, pieces in zip(r[35:43], r[43:51]):
                if spell:
                    self.set_spells.setdefault(name, {}).setdefault(pieces, []).append(spell)

        rows, s = read_dbc(f"{dbc_dir}/SpellItemEnchantment.dbc", 38)
        # 0 ID, 2..4 Effect, 5..7 EffectPointsMin, 11..13 EffectArg (spell), 14 Name (enUS)
        self.enchants, self.enchant_names = {}, {}
        for r in rows:
            self.enchants[r[0]] = [(r[2 + e], r[5 + e], r[11 + e]) for e in range(3) if r[2 + e]]
            self.enchant_names.setdefault(s(r[14]), r[0])

        # spell_proc: SpellId .. ProcsPerMinute(12) Chance(13) Cooldown(14) Charges(15).
        # A negative SpellId covers every rank of that spell.
        self.ac = {}
        text = open(ac_spell_proc, encoding="utf-8").read()
        for m in re.finditer(r"\(([-\d.,e]+)\)", text):
            v = m.group(1).split(",")
            if len(v) != 16:
                continue
            self.ac[abs(int(v[0]))] = dict(ppm=float(v[12]), chance=float(v[13]), cooldown=int(v[14]))

        self.spell_tooltips = {}
        if spell_tooltips:
            with open(spell_tooltips, encoding="utf-8") as f:
                for line in f:
                    i = line.index(",")
                    self.spell_tooltips[int(line[:i])] = line[i + 1:]

        self.tooltips = {}
        with open(item_tooltips, encoding="utf-8") as f:
            for line in f:
                i = line.index(",")
                self.tooltips[int(line[:i])] = line[i + 1:]

    def item_spells(self, item_id):
        """Spells an item's tooltip links from its Equip and Chance on hit lines."""
        t = self.tooltips.get(item_id)
        if not t:
            return []
        tip = json.loads(t)["tooltip"]
        ids = []
        for m in re.finditer(r"(Equip|Chance on hit|Use): <a href=\"/wotlk/spell=(\d+)", tip):
            ids.append(int(m.group(2)))
        if not ids:
            # A gem's bonus is an enchantment named as the tooltip states it.
            text = self.item_text(item_id)
            for name, effect_id in self.enchant_names.items():
                if len(name) > 12 and name in text:
                    ids += self.enchant_spells(effect_id)
        return ids

    def tooltip(self, item_id):
        t = self.tooltips.get(item_id)
        return json.loads(t)["tooltip"] if t else ""

    def effect_lines(self, item_id):
        """An item's Equip, Use and Chance on hit lines, as (kind, text)."""
        return [(m.group(1), clean(m.group(2)))
                for m in re.finditer(r"(Equip|Use|Chance on hit): (.*?)</span>", self.tooltip(item_id), re.S)]

    def set_bonus_lines(self, item_id):
        """The set bonuses an item's tooltip lists, by pieces."""
        return {int(m.group(1)): clean(m.group(2))
                for m in re.finditer(r"\((\d)\) Set ?: (.*?)</span>", self.tooltip(item_id), re.S)}

    def item_text(self, item_id):
        t = self.tooltips.get(item_id)
        if not t:
            return ""
        return re.sub(r"\s+", " ", html.unescape(re.sub(r"<[^>]+>", " ", json.loads(t)["tooltip"])))

    def enchant_spells(self, effect_id):
        # Effect 1 rolls a spell on hit (EffectPointsMin is its chance), 3 is an equip aura.
        return [arg for kind, _, arg in self.enchants.get(effect_id, []) if kind in (1, 3) and arg]

    def enchant_hit_chances(self, effect_id):
        return [pts for kind, pts, arg in self.enchants.get(effect_id, []) if kind == 1 and arg and pts]

    def set_bonus_spells(self, set_name, pieces):
        return self.set_spells.get(set_name, {}).get(pieces, [])

    def with_triggers(self, spell_ids):
        """The spells and the spells their auras trigger, one level down."""
        out = []
        for sid in spell_ids:
            out.append(sid)
            row = self.spells.get(sid)
            if row:
                out += [t for t in row[116:119] if t]
        return out

    def stated_sources(self, spell_id):
        """Chances a spell's description states ("a 20% chance"): client text, so as good as Spell.dbc.
        Wowhead's own "(Proc chance: ...)" note after the description is left out."""
        t = self.spell_tooltips.get(spell_id)
        if not t:
            return []
        m = re.search(r'<div class="q">(.*?)</div>', json.loads(t).get("tooltip", ""), re.S)
        if not m:
            return []
        ac = self.ac.get(spell_id)
        return [dict(spell=spell_id, chance=float(c), cooldown=ac["cooldown"] if ac else 0, src="text+ac" if ac else "text")
                for c in dict.fromkeys(re.findall(r"(\d+(?:\.\d+)?)% chance", clean(m.group(1))))]

    def sources(self, spell_ids):
        """Every proc rate the game data states for these spells: kind, value, cooldown in ms.

        src "dbc": a chance in the client files; "dbc+ac": that chance, with spell_proc's
        cooldown; "ac": a PPM or chance AzerothCore sets on the server in place of the client's.
        """
        found = []
        for sid in self.with_triggers(spell_ids):
            ac = self.ac.get(sid)
            row = self.spells.get(sid)
            dbc_chance = row[35] if row else 0
            if dbc_chance and (row[34] or ac):
                # A proc aura: procFlags set, or a spell_proc row.
                found.append(dict(spell=sid, chance=float(dbc_chance), cooldown=ac["cooldown"] if ac else 0,
                                  src="dbc+ac" if ac else "dbc"))
            if ac and ac["ppm"]:
                found.append(dict(spell=sid, ppm=ac["ppm"], cooldown=ac["cooldown"], src="ac"))
            elif ac and ac["chance"]:
                found.append(dict(spell=sid, chance=ac["chance"], cooldown=ac["cooldown"], src="ac"))
        return found
