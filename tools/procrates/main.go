// Collects the proc rate of every item, gem, enchant and set bonus the sim
// implements, for the gear tab's proc rate notices.
//
// Each piece of gear is equipped on its own on a character with no talents, the
// sim is built and reset, and every proc roll set up beyond what the same
// character sets up without that gear is the gear's (core.RecordProcRate).
//
//	go run --tags=with_db ./tools/procrates -out=tools/procrates/rates.json
package main

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/wowsims/wotlk/sim"
	"github.com/wowsims/wotlk/sim/core"
	"github.com/wowsims/wotlk/sim/core/proto"
)

var dbPath = flag.String("db", "assets/database/db.json", "UI database, for class restrictions and enchant slots")
var outPath = flag.String("out", "tools/procrates/rates.json", "Where to write the rates")
var simDir = flag.String("sim", "sim", "The sim's Go code, read for set bonuses implemented in spells")

type spec struct {
	name   string
	class  proto.Class
	player func() *proto.Player
}

func newPlayer(class proto.Class, race proto.Race, s any) *proto.Player {
	return core.WithSpec(&proto.Player{Class: class, Race: race, Equipment: &proto.EquipmentSpec{}}, s)
}

// The order a class-free item is tried in: the first spec it sets a proc up for wins.
var specs = []spec{
	{"warrior", proto.Class_ClassWarrior, func() *proto.Player {
		return newPlayer(proto.Class_ClassWarrior, proto.Race_RaceOrc, &proto.Player_Warrior{Warrior: &proto.Warrior{Options: &proto.Warrior_Options{}}})
	}},
	{"rogue", proto.Class_ClassRogue, func() *proto.Player {
		return newPlayer(proto.Class_ClassRogue, proto.Race_RaceOrc, &proto.Player_Rogue{Rogue: &proto.Rogue{Options: &proto.Rogue_Options{}}})
	}},
	{"hunter", proto.Class_ClassHunter, func() *proto.Player {
		return newPlayer(proto.Class_ClassHunter, proto.Race_RaceTroll, &proto.Player_Hunter{Hunter: &proto.Hunter{Options: &proto.Hunter_Options{PetType: proto.Hunter_Options_Wolf, PetUptime: 1}}})
	}},
	{"ret", proto.Class_ClassPaladin, func() *proto.Player {
		return newPlayer(proto.Class_ClassPaladin, proto.Race_RaceBloodElf, &proto.Player_RetributionPaladin{RetributionPaladin: &proto.RetributionPaladin{Options: &proto.RetributionPaladin_Options{}}})
	}},
	{"dk", proto.Class_ClassDeathknight, func() *proto.Player {
		return newPlayer(proto.Class_ClassDeathknight, proto.Race_RaceOrc, &proto.Player_Deathknight{Deathknight: &proto.Deathknight{Options: &proto.Deathknight_Options{}}})
	}},
	{"enhance", proto.Class_ClassShaman, func() *proto.Player {
		return newPlayer(proto.Class_ClassShaman, proto.Race_RaceTroll, &proto.Player_EnhancementShaman{EnhancementShaman: &proto.EnhancementShaman{Options: &proto.EnhancementShaman_Options{Shield: proto.ShamanShield_LightningShield}}})
	}},
	{"feral", proto.Class_ClassDruid, func() *proto.Player {
		return newPlayer(proto.Class_ClassDruid, proto.Race_RaceTauren, &proto.Player_FeralDruid{FeralDruid: &proto.FeralDruid{Options: &proto.FeralDruid_Options{}, Rotation: &proto.FeralDruid_Rotation{}}})
	}},
	{"mage", proto.Class_ClassMage, func() *proto.Player {
		return newPlayer(proto.Class_ClassMage, proto.Race_RaceTroll, &proto.Player_Mage{Mage: &proto.Mage{Options: &proto.Mage_Options{}}})
	}},
	{"warlock", proto.Class_ClassWarlock, func() *proto.Player {
		return newPlayer(proto.Class_ClassWarlock, proto.Race_RaceOrc, &proto.Player_Warlock{Warlock: &proto.Warlock{Options: &proto.Warlock_Options{Summon: proto.Warlock_Options_Felhunter}}})
	}},
	{"shadow", proto.Class_ClassPriest, func() *proto.Player {
		return newPlayer(proto.Class_ClassPriest, proto.Race_RaceUndead, &proto.Player_ShadowPriest{ShadowPriest: &proto.ShadowPriest{Options: &proto.ShadowPriest_Options{}}})
	}},
	{"elemental", proto.Class_ClassShaman, func() *proto.Player {
		return newPlayer(proto.Class_ClassShaman, proto.Race_RaceTroll, &proto.Player_ElementalShaman{ElementalShaman: &proto.ElementalShaman{Options: &proto.ElementalShaman_Options{}}})
	}},
	{"balance", proto.Class_ClassDruid, func() *proto.Player {
		return newPlayer(proto.Class_ClassDruid, proto.Race_RaceTauren, &proto.Player_BalanceDruid{BalanceDruid: &proto.BalanceDruid{Options: &proto.BalanceDruid_Options{}}})
	}},
	{"smite", proto.Class_ClassPriest, func() *proto.Player {
		return newPlayer(proto.Class_ClassPriest, proto.Race_RaceUndead, &proto.Player_SmitePriest{SmitePriest: &proto.SmitePriest{Options: &proto.SmitePriest_Options{}}})
	}},
	{"holypally", proto.Class_ClassPaladin, func() *proto.Player {
		return newPlayer(proto.Class_ClassPaladin, proto.Race_RaceBloodElf, &proto.Player_HolyPaladin{HolyPaladin: &proto.HolyPaladin{Options: &proto.HolyPaladin_Options{}}})
	}},
	{"restosham", proto.Class_ClassShaman, func() *proto.Player {
		return newPlayer(proto.Class_ClassShaman, proto.Race_RaceTroll, &proto.Player_RestorationShaman{RestorationShaman: &proto.RestorationShaman{Options: &proto.RestorationShaman_Options{}}})
	}},
	{"restodruid", proto.Class_ClassDruid, func() *proto.Player {
		return newPlayer(proto.Class_ClassDruid, proto.Race_RaceTauren, &proto.Player_RestorationDruid{RestorationDruid: &proto.RestorationDruid{Options: &proto.RestorationDruid_Options{}}})
	}},
	{"healingpriest", proto.Class_ClassPriest, func() *proto.Player {
		return newPlayer(proto.Class_ClassPriest, proto.Race_RaceUndead, &proto.Player_HealingPriest{HealingPriest: &proto.HealingPriest{Options: &proto.HealingPriest_Options{}}})
	}},
	{"protwarrior", proto.Class_ClassWarrior, func() *proto.Player {
		return newPlayer(proto.Class_ClassWarrior, proto.Race_RaceOrc, &proto.Player_ProtectionWarrior{ProtectionWarrior: &proto.ProtectionWarrior{Options: &proto.ProtectionWarrior_Options{}}})
	}},
	{"protpally", proto.Class_ClassPaladin, func() *proto.Player {
		return newPlayer(proto.Class_ClassPaladin, proto.Race_RaceBloodElf, &proto.Player_ProtectionPaladin{ProtectionPaladin: &proto.ProtectionPaladin{Options: &proto.ProtectionPaladin_Options{}}})
	}},
	{"tankdk", proto.Class_ClassDeathknight, func() *proto.Player {
		return newPlayer(proto.Class_ClassDeathknight, proto.Race_RaceOrc, &proto.Player_TankDeathknight{TankDeathknight: &proto.TankDeathknight{Options: &proto.TankDeathknight_Options{}, Rotation: &proto.TankDeathknight_Rotation{}}})
	}},
	{"guardian", proto.Class_ClassDruid, func() *proto.Player {
		return newPlayer(proto.Class_ClassDruid, proto.Race_RaceTauren, &proto.Player_FeralTankDruid{FeralTankDruid: &proto.FeralTankDruid{Options: &proto.FeralTankDruid_Options{}}})
	}},
}

// Rate is one proc roll, as written to the output.
type Rate struct {
	PPM    float64 `json:"ppm,omitempty"`
	Chance float64 `json:"chance,omitempty"`
	ICDMs  int64   `json:"icdMs,omitempty"`
	Label  string  `json:"label,omitempty"`
}

type Entry struct {
	ID      int32  `json:"id,omitempty"`
	Name    string `json:"name"`
	AltName string `json:"altName,omitempty"` // A set's name for the other faction.
	Pieces  int32  `json:"pieces,omitempty"`
	Spec    string `json:"spec,omitempty"`
	Rates   []Rate `json:"rates"`
}

type Output struct {
	Items    []Entry  `json:"items"`
	Enchants []Entry  `json:"enchants"`
	Sets     []Entry  `json:"sets"`
	NoProc   []string `json:"noProc"`
	Errors   []string `json:"errors"`

	// What the sim implements, for the not implemented notices.
	ItemEffects    []int32       `json:"itemEffects"`    // Items and gems with an effect.
	EnchantEffects []int32       `json:"enchantEffects"` // Enchant effect IDs with an effect.
	SetBonuses     []SetBonus    `json:"setBonuses"`
	IDsInCode      []int32       `json:"idsInCode"` // Integer literals in the sim's code, for gear handled by ID.
	TalentRates    []TalentRates `json:"talentRates"`
	Talents        []Talent      `json:"talents"`
}

// Talent says whether the sim's code reads a talent at all.
type Talent struct {
	Class string `json:"class"` // The talents message, such as "WarriorTalents".
	Field string `json:"field"` // As the UI's talent trees name it, such as "improvedHeroicStrike".
	Read  bool   `json:"read"`
}

var talentMessages = []protoreflect.ProtoMessage{
	&proto.DeathknightTalents{}, &proto.DruidTalents{}, &proto.HunterTalents{}, &proto.HunterPetTalents{}, &proto.MageTalents{},
	&proto.PaladinTalents{}, &proto.PriestTalents{}, &proto.RogueTalents{}, &proto.ShamanTalents{}, &proto.WarlockTalents{},
	&proto.WarriorTalents{},
}

var recorded []core.ProcRate

// procRates builds and resets a sim for the player and returns the proc rolls it set up.
func procRates(player *proto.Player) (rates []core.ProcRate, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	recorded = recorded[:0]
	rsr := &proto.RaidSimRequest{
		Raid:       core.SinglePlayerRaidProto(player, nil, nil, nil),
		Encounter:  core.MakeSingleTargetEncounter(0),
		SimOptions: &proto.SimOptions{Iterations: 1, RandomSeed: 1},
	}
	s := core.NewSim(rsr)
	s.Reset()
	return slices.Clone(recorded), nil
}

// gearRates returns the rolls the gear adds: those set up with it, less those set up without it.
func gearRates(withGear, without *proto.Player) ([]Rate, error) {
	with, err := procRates(withGear)
	if err != nil {
		return nil, err
	}
	base, err := procRates(without)
	if err != nil {
		return nil, err
	}
	counts := map[core.ProcRate]int{}
	for _, r := range base {
		counts[r]++
	}
	seen := map[core.ProcRate]bool{}
	var rates []Rate
	for _, r := range with {
		if counts[r] > 0 {
			counts[r]--
			continue
		}
		if seen[r] {
			continue
		}
		seen[r] = true
		rates = append(rates, Rate{PPM: round(r.PPM), Chance: round(r.Chance), ICDMs: r.ICD.Milliseconds(), Label: r.Label})
	}
	// A cooldown kept by hand next to a PPMManager or ProcTrigger is recorded on its own:
	// keep the rate that has it.
	rates = slices.DeleteFunc(rates, func(r Rate) bool {
		return r.ICDMs == 0 && slices.ContainsFunc(rates, func(o Rate) bool {
			return o.ICDMs != 0 && o.PPM == r.PPM && o.Chance == r.Chance && o.Label == r.Label
		})
	})
	slices.SortFunc(rates, func(a, b Rate) int {
		return cmp.Or(strings.Compare(a.Label, b.Label), cmp.Compare(a.PPM, b.PPM), cmp.Compare(a.Chance, b.Chance), cmp.Compare(a.ICDMs, b.ICDMs))
	})
	return rates, nil
}

func round(x float64) float64 {
	return float64(int64(x*1e6+0.5)) / 1e6
}

// specsFor returns the specs to try, in order: those of the allowed classes, or all of them.
func specsFor(classes []proto.Class) []spec {
	if len(classes) == 0 {
		return specs
	}
	var out []spec
	for _, s := range specs {
		if slices.Contains(classes, s.class) {
			out = append(out, s)
		}
	}
	return out
}

// firstRates tries each spec and returns the rolls from the first spec the gear sets any up for.
// Errors are returned only if every spec failed: gear for one class panics on the others.
func firstRates(name string, tries []spec, equip func(*proto.Player) (with, without *proto.EquipmentSpec)) (Entry, []string) {
	return firstRatesWith(name, tries, func(with, without *proto.Player) {
		with.Equipment, without.Equipment = equip(with)
	})
}

func spec2proto(items ...core.Item) *proto.EquipmentSpec {
	var eq core.Equipment
	for _, item := range items {
		eq.EquipItem(item)
	}
	return eq.ToEquipmentSpecProto()
}

func main() {
	flag.Parse()
	log.SetFlags(0)
	start := time.Now()

	data, err := os.ReadFile(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	uiDB := &proto.UIDatabase{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(data, uiDB); err != nil {
		log.Fatal(err)
	}
	uiItems := map[int32]*proto.UIItem{}
	for _, item := range uiDB.Items {
		uiItems[item.Id] = item
	}
	uiEnchants := map[int32]*proto.UIEnchant{}
	for _, enchant := range uiDB.Enchants {
		if _, ok := uiEnchants[enchant.EffectId]; !ok {
			uiEnchants[enchant.EffectId] = enchant
		}
	}

	sim.RegisterAll()
	core.SetProcRateRecorder(func(rate core.ProcRate) { recorded = append(recorded, rate) })
	// Some classes register their gear's effects when one is first built (death knight sigils).
	for _, s := range specs {
		if _, err := procRates(s.player()); err != nil {
			log.Fatalf("%s: %v", s.name, err)
		}
	}

	itemsByID := core.ItemsByID()
	gemsByID := core.GemsByID()
	sortedItems := make([]core.Item, 0, len(itemsByID))
	for _, item := range itemsByID {
		sortedItems = append(sortedItems, item)
	}
	slices.SortFunc(sortedItems, func(a, b core.Item) int { return cmp.Compare(a.ID, b.ID) })
	firstItem := func(match func(core.Item) bool) (core.Item, bool) {
		for _, item := range sortedItems {
			if match(item) {
				return item, true
			}
		}
		return core.Item{}, false
	}
	classesOf := func(id int32) []proto.Class {
		if item := uiItems[id]; item != nil {
			return item.ClassAllowlist
		}
		return nil
	}

	var out Output

	// Items and gems.
	for _, id := range core.ItemEffectIDs() {
		var entry Entry
		var errs []string
		if item, ok := itemsByID[id]; ok {
			classes := classesOf(id)
			switch item.RangedWeaponType {
			case proto.RangedWeaponType_RangedWeaponTypeIdol:
				classes = []proto.Class{proto.Class_ClassDruid}
			case proto.RangedWeaponType_RangedWeaponTypeLibram:
				classes = []proto.Class{proto.Class_ClassPaladin}
			case proto.RangedWeaponType_RangedWeaponTypeTotem:
				classes = []proto.Class{proto.Class_ClassShaman}
			case proto.RangedWeaponType_RangedWeaponTypeSigil:
				classes = []proto.Class{proto.Class_ClassDeathknight}
			}
			entry, errs = firstRates(item.Name, specsFor(classes), func(*proto.Player) (*proto.EquipmentSpec, *proto.EquipmentSpec) {
				return spec2proto(item), spec2proto()
			})
		} else if gem, ok := gemsByID[id]; ok {
			meta := gem.Color == proto.GemColor_GemColorMeta
			holder, found := firstItem(func(item core.Item) bool {
				if meta {
					return item.Type == proto.ItemType_ItemTypeHead && slices.Contains(item.GemSockets, proto.GemColor_GemColorMeta)
				}
				return item.Type == proto.ItemType_ItemTypeChest && len(item.GemSockets) > 0 && !slices.Contains(item.GemSockets, proto.GemColor_GemColorMeta)
			})
			if !found {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: no item to socket it in", gem.Name))
				continue
			}
			socket := 0
			if meta {
				socket = slices.Index(holder.GemSockets, proto.GemColor_GemColorMeta)
			}
			entry, errs = firstRates(gem.Name, specs, func(*proto.Player) (*proto.EquipmentSpec, *proto.EquipmentSpec) {
				socketed := holder
				socketed.Gems = make([]core.Gem, socket+1)
				socketed.Gems[socket] = gem
				return spec2proto(socketed), spec2proto(holder)
			})
		} else {
			continue
		}
		out.Errors = append(out.Errors, errs...)
		entry.ID = id
		if len(entry.Rates) == 0 {
			out.NoProc = append(out.NoProc, fmt.Sprintf("item %d %s", id, entry.Name))
			continue
		}
		out.Items = append(out.Items, entry)
	}

	// Relics a class sets up itself, without an item effect (Libram of Veracity).
	for _, item := range sortedItems {
		if core.HasItemEffect(item.ID) {
			continue
		}
		var class proto.Class
		switch item.RangedWeaponType {
		case proto.RangedWeaponType_RangedWeaponTypeIdol:
			class = proto.Class_ClassDruid
		case proto.RangedWeaponType_RangedWeaponTypeLibram:
			class = proto.Class_ClassPaladin
		case proto.RangedWeaponType_RangedWeaponTypeTotem:
			class = proto.Class_ClassShaman
		case proto.RangedWeaponType_RangedWeaponTypeSigil:
			class = proto.Class_ClassDeathknight
		default:
			continue
		}
		entry, errs := firstRates(item.Name, specsFor([]proto.Class{class}), func(*proto.Player) (*proto.EquipmentSpec, *proto.EquipmentSpec) {
			return spec2proto(item), spec2proto()
		})
		out.Errors = append(out.Errors, errs...)
		if len(entry.Rates) > 0 {
			entry.ID = item.ID
			out.Items = append(out.Items, entry)
		}
	}
	slices.SortFunc(out.Items, func(a, b Entry) int { return cmp.Compare(a.ID, b.ID) })

	// Enchants.
	for _, effectID := range core.EnchantEffectIDs() {
		uiEnchant := uiEnchants[effectID]
		if uiEnchant == nil {
			out.Errors = append(out.Errors, fmt.Sprintf("enchant %d: not in the UI database", effectID))
			continue
		}
		holder, found := firstItem(func(item core.Item) bool {
			if item.Type != uiEnchant.Type {
				return false
			}
			if item.Type == proto.ItemType_ItemTypeRanged {
				return item.RangedWeaponType == proto.RangedWeaponType_RangedWeaponTypeGun
			}
			if item.Type != proto.ItemType_ItemTypeWeapon {
				return true
			}
			switch uiEnchant.EnchantType {
			case proto.EnchantType_EnchantTypeTwoHand:
				return item.HandType == proto.HandType_HandTypeTwoHand && item.WeaponType != proto.WeaponType_WeaponTypeStaff
			case proto.EnchantType_EnchantTypeStaff:
				return item.WeaponType == proto.WeaponType_WeaponTypeStaff
			case proto.EnchantType_EnchantTypeShield:
				return item.WeaponType == proto.WeaponType_WeaponTypeShield
			}
			return item.HandType == proto.HandType_HandTypeOneHand || item.HandType == proto.HandType_HandTypeMainHand
		})
		if !found {
			out.Errors = append(out.Errors, fmt.Sprintf("enchant %d %s: no item to put it on", effectID, uiEnchant.Name))
			continue
		}
		enchant := core.EnchantsByEffectID()[effectID]
		entry, errs := firstRates(uiEnchant.Name, specsFor(uiEnchant.ClassAllowlist), func(*proto.Player) (*proto.EquipmentSpec, *proto.EquipmentSpec) {
			enchanted := holder
			enchanted.Enchant = enchant
			return spec2proto(enchanted), spec2proto(holder)
		})
		out.Errors = append(out.Errors, errs...)
		entry.ID = effectID
		if len(entry.Rates) == 0 {
			out.NoProc = append(out.NoProc, fmt.Sprintf("enchant %d %s", effectID, entry.Name))
			continue
		}
		out.Enchants = append(out.Enchants, entry)
	}

	// Set bonuses: n pieces, less the pieces of the bonus before it.
	for _, set := range core.ItemSets() {
		// One piece per slot type, rings and trinkets twice.
		var pieces []core.Item
		perType := map[proto.ItemType]int{}
		for _, item := range set.Items() {
			limit := 1
			if item.Type == proto.ItemType_ItemTypeFinger || item.Type == proto.ItemType_ItemTypeTrinket {
				limit = 2
			}
			if item.Type == proto.ItemType_ItemTypeWeapon && item.HandType != proto.HandType_HandTypeTwoHand {
				limit = 2
			}
			if perType[item.Type] < limit {
				perType[item.Type]++
				pieces = append(pieces, item)
			}
		}
		if len(pieces) == 0 {
			continue
		}
		var classes []proto.Class
		for _, piece := range pieces {
			classes = append(classes, classesOf(piece.ID)...)
		}
		slices.Sort(classes)
		classes = slices.Compact(classes)

		thresholds := make([]int32, 0, len(set.Bonuses))
		for n := range set.Bonuses {
			thresholds = append(thresholds, n)
		}
		slices.Sort(thresholds)
		prev := int32(0)
		for _, n := range thresholds {
			if int(n) > len(pieces) {
				out.Errors = append(out.Errors, fmt.Sprintf("set %s: %d pieces needed, %d slots found", set.Name, n, len(pieces)))
				break
			}
			entry, errs := firstRates(set.Name, specsFor(classes), func(*proto.Player) (*proto.EquipmentSpec, *proto.EquipmentSpec) {
				return spec2proto(pieces[:n]...), spec2proto(pieces[:prev]...)
			})
			out.Errors = append(out.Errors, errs...)
			entry.Pieces = n
			entry.AltName = set.AlternativeName
			if len(entry.Rates) == 0 {
				out.NoProc = append(out.NoProc, fmt.Sprintf("set %s (%d)", set.Name, n))
			} else {
				out.Sets = append(out.Sets, entry)
			}
			prev = n
		}
	}

	// Talents that need a weapon type or a shield get one, with no effect of its own.
	oneHandSword, _ := firstItem(func(item core.Item) bool {
		return item.WeaponType == proto.WeaponType_WeaponTypeSword && item.HandType == proto.HandType_HandTypeOneHand && !core.HasItemEffect(item.ID)
	})
	shield, _ := firstItem(func(item core.Item) bool {
		return item.WeaponType == proto.WeaponType_WeaponTypeShield && !core.HasItemEffect(item.ID)
	})
	talentGear = map[proto.Class]*proto.EquipmentSpec{
		proto.Class_ClassWarrior: spec2proto(oneHandSword, shield),
		proto.Class_ClassRogue:   spec2proto(oneHandSword, oneHandSword),
	}
	talentRates, errs, err := talentProcRates()
	if err != nil {
		log.Fatal(err)
	}
	out.TalentRates = talentRates
	out.Errors = append(out.Errors, errs...)

	out.ItemEffects = core.ItemEffectIDs()
	out.EnchantEffects = core.EnchantEffectIDs()
	var selectors map[string]bool
	if out.SetBonuses, out.IDsInCode, selectors, err = scanSim(*simDir); err != nil {
		log.Fatal(err)
	}
	for _, msg := range talentMessages {
		desc := msg.ProtoReflect().Descriptor()
		fields := desc.Fields()
		for i := 0; i < fields.Len(); i++ {
			field := fields.Get(i).JSONName()
			goName := strings.ToUpper(field[:1]) + field[1:]
			out.Talents = append(out.Talents, Talent{Class: string(desc.Name()), Field: field, Read: selectors[goName]})
		}
	}

	slices.SortFunc(out.Sets, func(a, b Entry) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(a.Pieces, b.Pieces))
	})
	core.SetProcRateRecorder(nil)

	result, err := json.MarshalIndent(out, "", "\t")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*outPath, append(result, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("%d items, %d enchants, %d set bonuses with procs; %d without; %d errors; %s",
		len(out.Items), len(out.Enchants), len(out.Sets), len(out.NoProc), len(out.Errors), time.Since(start).Round(time.Millisecond))
}
