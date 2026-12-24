package upgrades

import (
	"strings"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

const (
	// CatalystCurrencyID is the Midnight Season 2 Matrix Catalyst currency ID ("Venomblight Manaflux").
	CatalystCurrencyID = 3465
	// CatalystCurrencyName is the display name for the Midnight Season 2 Matrix Catalyst currency.
	CatalystCurrencyName = "Venomblight Manaflux"
	// CatalystConversionBonusID is the Midnight Season 2 ItemConversion (id=13) bonus ID.
	CatalystConversionBonusID = 13662
)

// CatalystOptions controls optional Matrix Catalyst conversion during optimization.
// Orthogonal to Mode: e.g., ModeExisting or ModeGoldOnly + Catalyst(MinTrack="Hero")
// spends 0 crests while catalyzing eligible Hero/Myth pieces into tier set pieces.
type CatalystOptions struct {
	Enabled      bool   `json:"enabled"`
	MinTrack     string `json:"minTrack,omitempty"`     // "Veteran", "Champion", "Hero" (default), "Myth"
	MaxCharges   int    `json:"maxCharges,omitempty"`   // >0 caps charges spent; <=0 uses character's live Venomblight Manaflux balance
	AllowedSlots []int  `json:"allowedSlots,omitempty"` // empty = all 5 tier slots (Head=1, Shoulder=3, Chest=5, Legs=7, Hands=10)
}

// CatalystStep records a single Matrix Catalyst conversion in a winning loadout plan.
type CatalystStep struct {
	InstanceID    string `json:"instanceId"`
	SlotName      string `json:"slotName"`
	FromItemID    int    `json:"fromItemId"`
	FromItemName  string `json:"fromItemName"`
	ToItemID      int    `json:"toItemId"`
	ToItemName    string `json:"toItemName"`
	TrackName     string `json:"trackName"`
	ItemLevel     int    `json:"itemLevel"`
	ForAppearance bool   `json:"forAppearance,omitempty"`
	InBags        bool   `json:"inBags,omitempty"`
}

// TierItemDef identifies a Midnight Season 2 class tier set piece.
type TierItemDef struct {
	ClassID   int
	Slot      int
	ItemID    int
	ItemSetID int
	Name      string
}

// TierSlots lists the 5 armor slots that contribute to class 2-piece and 4-piece tier set bonuses.
var TierSlots = []int{
	wowthing.SlotHead,
	wowthing.SlotShoulders,
	wowthing.SlotChest,
	wowthing.SlotHands,
	wowthing.SlotLegs,
}

// midnightS2TierItems contains all 65 Midnight Season 2 (Patch 12.1, ItemConversion 13)
// class tier set items verified from Blizzard DB2 / Raidbots item-conversions.json / QE Live.
var midnightS2TierItems = []TierItemDef{
	// Warrior (Class 1, Set 2067: Jade Warlord)
	{1, wowthing.SlotHead, 271456, 2067, "Tempered Horns of the Jade Warlord"},
	{1, wowthing.SlotShoulders, 271454, 2067, "Raging Pauldrons of the Jade Warlord"},
	{1, wowthing.SlotChest, 271459, 2067, "Cuirass of the Jade Warlord"},
	{1, wowthing.SlotHands, 271457, 2067, "Jeweled Gauntlets of the Jade Warlord"},
	{1, wowthing.SlotLegs, 271455, 2067, "Greaves of the Jade Warlord"},

	// Paladin (Class 2, Set 2062: Consecrated Flame)
	{2, wowthing.SlotHead, 271465, 2062, "Warhelm of the Consecrated Flame"},
	{2, wowthing.SlotShoulders, 271463, 2062, "Pauldrons of the Consecrated Flame"},
	{2, wowthing.SlotChest, 271468, 2062, "Bulwark of the Consecrated Flame"},
	{2, wowthing.SlotHands, 271466, 2062, "Gauntlets of the Consecrated Flame"},
	{2, wowthing.SlotLegs, 271464, 2062, "Greaves of the Consecrated Flame"},

	// Hunter (Class 3, Set 2059: Skulking Viper)
	{3, wowthing.SlotHead, 271492, 2059, "Skulking Viper's Weeping Fangs"},
	{3, wowthing.SlotShoulders, 271490, 2059, "Jaws of the Skulking Viper"},
	{3, wowthing.SlotChest, 271495, 2059, "Skulking Viper's Scuteplate"},
	{3, wowthing.SlotHands, 271493, 2059, "Skulking Viper's Hidepiercers"},
	{3, wowthing.SlotLegs, 271491, 2059, "Skulking Viper's Coiled Legwraps"},

	// Rogue (Class 4, Set 2064: Chosen Bloodslayer)
	{4, wowthing.SlotHead, 271510, 2064, "Chosen Bloodslayer's Spirit Shroud"},
	{4, wowthing.SlotShoulders, 271508, 2064, "Chosen Bloodslayer's Voodoo Guards"},
	{4, wowthing.SlotChest, 271513, 2064, "Chosen Bloodslayer's Banded Poncho"},
	{4, wowthing.SlotHands, 271511, 2064, "Chosen Bloodslayer's Fanged Grips"},
	{4, wowthing.SlotLegs, 271509, 2064, "Chosen Bloodslayer's Reinforced Pants"},

	// Priest (Class 5, Set 2063: Cosmic Penitent)
	{5, wowthing.SlotHead, 271555, 2063, "Cosmic Penitent's Truesight"},
	{5, wowthing.SlotShoulders, 271553, 2063, "Cosmic Penitent's Echoing Screams"},
	{5, wowthing.SlotChest, 271558, 2063, "Cosmic Penitent's Eclipsing Robes"},
	{5, wowthing.SlotHands, 271556, 2063, "Cosmic Penitent's Celestial Grips"},
	{5, wowthing.SlotLegs, 271554, 2063, "Enveloping Legwraps of the Cosmic Penitent"},

	// Death Knight (Class 6, Set 2055: Baleful Grave-Knight)
	{6, wowthing.SlotHead, 271474, 2055, "Baleful Grave-Knight's Casque"},
	{6, wowthing.SlotShoulders, 271472, 2055, "Baleful Grave-Knight's Gibbets"},
	{6, wowthing.SlotChest, 271477, 2055, "Baleful Grave-Knight's Breastplate"},
	{6, wowthing.SlotHands, 271475, 2055, "Baleful Grave-Knight's Deathgrips"},
	{6, wowthing.SlotLegs, 271473, 2055, "Baleful Grave-Knight's Greaves"},

	// Shaman (Class 7, Set 2065: Ophidian Oracle)
	{7, wowthing.SlotHead, 271483, 2065, "Serpent Crown of the Ophidian Oracle"},
	{7, wowthing.SlotShoulders, 271481, 2065, "Hissing Mantle of the Ophidian Oracle"},
	{7, wowthing.SlotChest, 271486, 2065, "Fanged Raiment of the Ophidian Oracle"},
	{7, wowthing.SlotHands, 271484, 2065, "Hexing Grips of the Ophidian Oracle"},
	{7, wowthing.SlotLegs, 271482, 2065, "Leggings of the Ophidian Oracle"},

	// Mage (Class 8, Set 2060: Primal Leywarden)
	{8, wowthing.SlotHead, 271564, 2060, "Crown of the Primal Leywarden"},
	{8, wowthing.SlotShoulders, 271562, 2060, "Primal Leywarden's Manaflux"},
	{8, wowthing.SlotChest, 271567, 2060, "Crest of the Primal Leywarden"},
	{8, wowthing.SlotHands, 271565, 2060, "Primal Leywarden's Manashapers"},
	{8, wowthing.SlotLegs, 271563, 2060, "Primal Leywarden's Tailored Legwraps"},

	// Warlock (Class 9, Set 2066: Damned Necrolyte)
	{9, wowthing.SlotHead, 271546, 2066, "Skull of the Damned Necrolyte"},
	{9, wowthing.SlotShoulders, 271544, 2066, "Spires of the Damned Necrolyte"},
	{9, wowthing.SlotChest, 271549, 2066, "Damned Necrolyte's Rattling Robes"},
	{9, wowthing.SlotHands, 271547, 2066, "Damned Necrolyte's Charred Grasps"},
	{9, wowthing.SlotLegs, 271545, 2066, "Damned Necrolyte's Leg Bindings"},

	// Monk (Class 10, Set 2061: Monkey King)
	{10, wowthing.SlotHead, 271519, 2061, "Monkey King's Unyielding Visage"},
	{10, wowthing.SlotShoulders, 271517, 2061, "Tassels of the Monkey King"},
	{10, wowthing.SlotChest, 271522, 2061, "Battle Gi of the Monkey King"},
	{10, wowthing.SlotHands, 271520, 2061, "Monkey King's Fighting Fists"},
	{10, wowthing.SlotLegs, 271518, 2061, "Pantaloons of the Monkey King"},

	// Druid (Class 11, Set 2057: Enigmatic Dreamwatcher)
	{11, wowthing.SlotHead, 271528, 2057, "Enigmatic Dreamwatcher's Somnolent Stare"},
	{11, wowthing.SlotShoulders, 271526, 2057, "Enigmatic Dreamwatcher's Plumage"},
	{11, wowthing.SlotChest, 271531, 2057, "Enigmatic Dreamwatcher's Lunar Raiment"},
	{11, wowthing.SlotHands, 271529, 2057, "Enigmatic Dreamwatcher's Gauntlets"},
	{11, wowthing.SlotLegs, 271527, 2057, "Enigmatic Dreamwatcher's Leggings"},

	// Demon Hunter (Class 12, Set 2056: Abyssal Doomhound)
	{12, wowthing.SlotHead, 271537, 2056, "Abyssal Doomhound's Relentless Stare"},
	{12, wowthing.SlotShoulders, 271535, 2056, "Abyssal Doomhound's Jaws"},
	{12, wowthing.SlotChest, 271540, 2056, "Abyssal Doomhound's Coreguard"},
	{12, wowthing.SlotHands, 271538, 2056, "Abyssal Doomhound's Studded Gauntlets"},
	{12, wowthing.SlotLegs, 271536, 2056, "Abyssal Doomhound's Legwraps"},

	// Evoker (Class 13, Set 2058: Echo of Calamity)
	{13, wowthing.SlotHead, 271501, 2058, "Calamitous Echo's Magmashapers"},
	{13, wowthing.SlotShoulders, 271499, 2058, "Calamitous Echo's Sundered Peaks"},
	{13, wowthing.SlotChest, 271504, 2058, "Searing Caldera of Calamity"},
	{13, wowthing.SlotHands, 271502, 2058, "Calamitous Echo's Ebon Greathorns"},
	{13, wowthing.SlotLegs, 271500, 2058, "Earthen Pillars of Calamity"},
}

// midnightS2NonSetCatalystItems contains all 52 Midnight Season 2 (Patch 12.1, ItemConversion 13)
// non-set Matrix Catalyst armor pieces (Back, Wrist, Waist, Feet) across all 13 classes.
// These do not contribute to 2pc/4pc set bonuses, but unlock the matching class tier transmog appearances.
var midnightS2NonSetCatalystItems = []TierItemDef{
	{1, wowthing.SlotBack, 271451, 0, "Cloak of the Jade Warlord"},
	{1, wowthing.SlotWrist, 271452, 0, "Bracers of the Jade Warlord"},
	{1, wowthing.SlotWaist, 271453, 0, "Greatbelt of the Jade Warlord"},
	{1, wowthing.SlotFeet, 271458, 0, "Vicious Kickers of the Jade Warlord"},
	{2, wowthing.SlotBack, 271460, 0, "Cloak of the Consecrated Flame"},
	{2, wowthing.SlotWrist, 271461, 0, "Bracers of the Consecrated Flame"},
	{2, wowthing.SlotWaist, 271462, 0, "Waistguard of the Consecrated Flame"},
	{2, wowthing.SlotFeet, 271467, 0, "Greatboots of the Consecrated Flame"},
	{3, wowthing.SlotBack, 271487, 0, "Shroud of the Skulking Viper"},
	{3, wowthing.SlotWrist, 271488, 0, "Skulking Viper's Hardened Wristscales"},
	{3, wowthing.SlotWaist, 271489, 0, "Prized Fangs of the Skulking Viper"},
	{3, wowthing.SlotFeet, 271494, 0, "Skulking Viper's Tracks"},
	{4, wowthing.SlotBack, 271505, 0, "Chosen Bloodslayer's Cloak"},
	{4, wowthing.SlotWrist, 271506, 0, "Chosen Bloodslayer's Wristguards"},
	{4, wowthing.SlotWaist, 271507, 0, "Chosen Bloodslayer's Trophy Belt"},
	{4, wowthing.SlotFeet, 271512, 0, "Chosen Bloodslayer's Boots"},
	{5, wowthing.SlotBack, 271550, 0, "Drape of the Cosmic Penitent"},
	{5, wowthing.SlotWrist, 271551, 0, "Bandings of the Cosmic Penitent"},
	{5, wowthing.SlotWaist, 271552, 0, "Cosmic Penitent's Orbiting Cinch"},
	{5, wowthing.SlotFeet, 271557, 0, "Trail of the Cosmic Penitent"},
	{6, wowthing.SlotBack, 271469, 0, "Baleful Grave-Knight's Greatcloak"},
	{6, wowthing.SlotWrist, 271470, 0, "Baleful Grave-Knight's Vambraces"},
	{6, wowthing.SlotWaist, 271471, 0, "Baleful Grave-Knight's Girdle"},
	{6, wowthing.SlotFeet, 271476, 0, "Baleful Grave-Knight's Sabatons"},
	{7, wowthing.SlotBack, 271478, 0, "Ritual Drape of the Ophidian Oracle"},
	{7, wowthing.SlotWrist, 271479, 0, "Wristbands of the Ophidian Oracle"},
	{7, wowthing.SlotWaist, 271480, 0, "Venomous Belt of the Ophidian Oracle"},
	{7, wowthing.SlotFeet, 271485, 0, "Scaled Shoes of the Ophidian Oracle"},
	{8, wowthing.SlotBack, 271559, 0, "Spellcloak of the Primal Leywarden"},
	{8, wowthing.SlotWrist, 271560, 0, "Cuffs of the Primal Leywarden"},
	{8, wowthing.SlotWaist, 271561, 0, "Primal Leywarden's Bejeweled Buckle"},
	{8, wowthing.SlotFeet, 271566, 0, "Battleboots of the Primal Leywarden"},
	{9, wowthing.SlotBack, 271541, 0, "Chaincloak of the Damned Necrolyte"},
	{9, wowthing.SlotWrist, 271542, 0, "Damned Necrolyte's Shackles"},
	{9, wowthing.SlotWaist, 271543, 0, "Damned Necrolyte's Clanging Cinch"},
	{9, wowthing.SlotFeet, 271548, 0, "Soles of the Damned Necrolyte"},
	{10, wowthing.SlotBack, 271514, 0, "Cape of the Monkey King"},
	{10, wowthing.SlotWrist, 271515, 0, "Wristguards of the Monkey King"},
	{10, wowthing.SlotWaist, 271516, 0, "Agile Cord of the Monkey King"},
	{10, wowthing.SlotFeet, 271521, 0, "Shinguards of the Monkey King"},
	{11, wowthing.SlotBack, 271523, 0, "Enigmatic Dreamwatcher's Cloak"},
	{11, wowthing.SlotWrist, 271524, 0, "Enigmatic Dreamwatcher's Wraps"},
	{11, wowthing.SlotWaist, 271525, 0, "Enigmatic Dreamwatcher's Sigiled Cincture"},
	{11, wowthing.SlotFeet, 271530, 0, "Enigmatic Dreamwatcher's Sandals"},
	{12, wowthing.SlotBack, 271532, 0, "Abyssal Doomhound's Ornate Drape"},
	{12, wowthing.SlotWrist, 271533, 0, "Abyssal Doomhound's Wristguards"},
	{12, wowthing.SlotWaist, 271534, 0, "Abyssal Doomhound's Jeweled Cinch"},
	{12, wowthing.SlotFeet, 271539, 0, "Abyssal Doomhound's Footpads"},
	{13, wowthing.SlotBack, 271496, 0, "Fearsome Greatcloak of Calamity"},
	{13, wowthing.SlotWrist, 271497, 0, "Calamitous Echo's Scalebands"},
	{13, wowthing.SlotWaist, 271498, 0, "Calamitous Echo's Scarred Girdle"},
	{13, wowthing.SlotFeet, 271503, 0, "Calamitous Echo's Volcanic Stompers"},
}

type classSlotKey struct {
	classID int
	slot    int
}

var (
	tierItemByClassSlot       map[classSlotKey]TierItemDef
	tierItemByID              map[int]TierItemDef
	catalystItemByClassSlot   map[classSlotKey]TierItemDef
	catalystItemByID          map[int]TierItemDef
)

func init() {
	tierItemByClassSlot = make(map[classSlotKey]TierItemDef, len(midnightS2TierItems))
	tierItemByID = make(map[int]TierItemDef, len(midnightS2TierItems))
	catalystItemByClassSlot = make(map[classSlotKey]TierItemDef, len(midnightS2TierItems)+len(midnightS2NonSetCatalystItems))
	catalystItemByID = make(map[int]TierItemDef, len(midnightS2TierItems)+len(midnightS2NonSetCatalystItems))
	for _, t := range midnightS2TierItems {
		tierItemByClassSlot[classSlotKey{t.ClassID, t.Slot}] = t
		tierItemByID[t.ItemID] = t
		catalystItemByClassSlot[classSlotKey{t.ClassID, t.Slot}] = t
		catalystItemByID[t.ItemID] = t
	}
	for _, t := range midnightS2NonSetCatalystItems {
		catalystItemByClassSlot[classSlotKey{t.ClassID, t.Slot}] = t
		catalystItemByID[t.ItemID] = t
	}
}

// IsTierSlot reports whether slot is one of the 5 class tier set slots (Head, Shoulder, Chest, Hands, Legs).
func IsTierSlot(slot int) bool {
	switch slot {
	case wowthing.SlotHead, wowthing.SlotShoulders, wowthing.SlotChest, wowthing.SlotHands, wowthing.SlotLegs:
		return true
	default:
		return false
	}
}

// TierSlotForInventoryType maps an item's InventoryType to its tier InventorySlot (0 if not a tier slot).
func TierSlotForInventoryType(invType int) int {
	switch invType {
	case wowthing.InvHead:
		return wowthing.SlotHead
	case wowthing.InvShoulders:
		return wowthing.SlotShoulders
	case wowthing.InvChest, wowthing.InvChest2:
		return wowthing.SlotChest
	case wowthing.InvHands:
		return wowthing.SlotHands
	case wowthing.InvLegs:
		return wowthing.SlotLegs
	default:
		return 0
	}
}

// IsTierSetItem reports whether itemID is already a Midnight Season 2 class tier set item.
func IsTierSetItem(itemID int) bool {
	_, ok := tierItemByID[itemID]
	return ok
}

// IsCatalystResultItem reports whether itemID is any Midnight Season 2 Matrix Catalyst result item
// (either one of the 65 class tier set pieces or one of the 52 matching non-set armor pieces).
func IsCatalystResultItem(itemID int) bool {
	_, ok := catalystItemByID[itemID]
	return ok
}

// TierItemForClassAndSlot looks up the Midnight Season 2 tier piece for a WoW class ID and InventorySlot.
func TierItemForClassAndSlot(classID, slot int) (TierItemDef, bool) {
	def, ok := tierItemByClassSlot[classSlotKey{classID, slot}]
	return def, ok
}

// CatalystItemForClassAndSlot looks up the Midnight Season 2 Matrix Catalyst output item for any
// of the 9 tier-appearance armor slots (Head, Shoulders, Back, Chest, Wrist, Hands, Waist, Legs, Feet).
func CatalystItemForClassAndSlot(classID, slot int) (TierItemDef, bool) {
	def, ok := catalystItemByClassSlot[classSlotKey{classID, slot}]
	return def, ok
}

// EffectiveCatalystCurrencyID returns the season's Catalyst currency ID (defaulting to Midnight S2 Venomblight Manaflux 3465).
func EffectiveCatalystCurrencyID(rules SeasonRules) int {
	if rules.CatalystCurrencyID > 0 {
		return rules.CatalystCurrencyID
	}
	return CatalystCurrencyID
}

// AvailableCatalystCharges returns the character's current Venomblight Manaflux charge balance from wowthing.org.
func AvailableCatalystCharges(char wowthing.CharacterProfile, rules SeasonRules) int {
	if char.Currencies == nil {
		return 0
	}
	curID := EffectiveCatalystCurrencyID(rules)
	if bal, ok := char.Currencies[curID]; ok && bal.Quantity > 0 {
		return bal.Quantity
	}
	return 0
}

// EffectiveCatalystCharges returns the maximum Catalyst charges allowed for an optimization run.
// When opts.Enabled is false, returns 0.
// When opts.MaxCharges > 0, returns opts.MaxCharges (allowing both capping below current balance and what-if testing).
// When opts.MaxCharges <= 0, falls back to the character's live Venomblight Manaflux balance.
func EffectiveCatalystCharges(char wowthing.CharacterProfile, rules SeasonRules, opts CatalystOptions) int {
	if !opts.Enabled {
		return 0
	}
	if opts.MaxCharges > 0 {
		return opts.MaxCharges
	}
	return AvailableCatalystCharges(char, rules)
}

// Sanitize returns a normalized copy of CatalystOptions with a valid MinTrack ("Hero" by default).
func (o CatalystOptions) Sanitize() CatalystOptions {
	out := o
	if out.MaxCharges < 0 {
		out.MaxCharges = 0
	}
	if out.MaxCharges > 8 {
		out.MaxCharges = 8
	}
	switch strings.ToLower(strings.TrimSpace(out.MinTrack)) {
	case "veteran":
		out.MinTrack = "Veteran"
	case "champion":
		out.MinTrack = "Champion"
	case "hero", "":
		out.MinTrack = "Hero"
	case "myth":
		out.MinTrack = "Myth"
	default:
		out.MinTrack = "Hero"
	}
	if len(out.AllowedSlots) > 0 {
		filtered := make([]int, 0, len(out.AllowedSlots))
		seen := make(map[int]bool, len(out.AllowedSlots))
		for _, s := range out.AllowedSlots {
			if IsTierSlot(s) && !seen[s] {
				seen[s] = true
				filtered = append(filtered, s)
			}
		}
		out.AllowedSlots = filtered
	}
	return out
}

func minCatalystTierOrder(minTrack string) int {
	switch strings.ToLower(strings.TrimSpace(minTrack)) {
	case "veteran":
		return 2
	case "champion":
		return 3
	case "myth":
		return 5
	default: // "Hero"
		return 4
	}
}

// CanCatalyzeItem reports whether item is eligible to be converted into a class tier set piece
// at the Matrix Catalyst under the user's CatalystOptions.
func CanCatalyzeItem(item wowthing.GearItem, classID int, rules SeasonRules, opts CatalystOptions) (TierItemDef, bool) {
	if !opts.Enabled {
		return TierItemDef{}, false
	}
	s := opts.Sanitize()

	slot := TierSlotForInventoryType(item.InventoryType)
	if slot == 0 {
		return TierItemDef{}, false
	}
	if len(s.AllowedSlots) > 0 {
		allowed := false
		for _, a := range s.AllowedSlots {
			if a == slot {
				allowed = true
				break
			}
		}
		if !allowed {
			return TierItemDef{}, false
		}
	}

	// Never spend a Catalyst charge on an item that is already a current-season tier piece.
	if IsTierSetItem(item.ItemID) {
		return TierItemDef{}, false
	}

	// Crafted / embellished gear cannot be placed in the Matrix Catalyst.
	if item.CraftedQuality > 0 || len(item.CraftedStats) > 0 || item.IsEmbellished {
		return TierItemDef{}, false
	}

	// Must be a current-season upgradeable track item (Veteran or higher in WoW; never Adventurer).
	if item.Upgrade == nil || !item.Upgrade.CurrentSeason {
		return TierItemDef{}, false
	}
	track, ok := rules.TrackByID(item.Upgrade.TrackID)
	if !ok {
		return TierItemDef{}, false
	}
	// Safety guard against prior-season items whose ilvl falls below Midnight S2 track floor.
	if len(track.ItemLevels) > 0 && item.ItemLevel > 0 && item.ItemLevel < track.ItemLevels[0]-5 {
		return TierItemDef{}, false
	}
	minOrder := minCatalystTierOrder(s.MinTrack)
	if track.TierOrder < 2 || track.TierOrder < minOrder {
		return TierItemDef{}, false
	}

	return TierItemForClassAndSlot(classID, slot)
}

func appendUniqueInt(slice []int, val int) []int {
	out := make([]int, len(slice), len(slice)+1)
	copy(out, slice)
	for _, x := range out {
		if x == val {
			return out
		}
	}
	return append(out, val)
}

