package wowthing

import "time"

// InventorySlot matches WoW / wowthing-again InventorySlot enum.
const (
	SlotHead      = 1
	SlotNeck      = 2
	SlotShoulders = 3
	SlotChest     = 5
	SlotWaist     = 6
	SlotLegs      = 7
	SlotFeet      = 8
	SlotWrist     = 9
	SlotHands     = 10
	SlotRing1     = 11
	SlotRing2     = 12
	SlotTrinket1  = 13
	SlotTrinket2  = 14
	SlotBack      = 15
	SlotMainHand  = 16
	SlotOffHand   = 17
)

// ItemLocation matches wowthing-again ItemLocation enum.
const (
	ItemLocationBags     = 1
	ItemLocationEquipped = 100
)

// InventoryType matches WoW / wowthing-again InventoryType enum.
const (
	InvNonEquippable = 0
	InvHead          = 1
	InvNeck          = 2
	InvShoulders     = 3
	InvShirt         = 4
	InvChest         = 5
	InvWaist         = 6
	InvLegs          = 7
	InvFeet          = 8
	InvWrist         = 9
	InvHands         = 10
	InvFinger        = 11
	InvTrinket       = 12
	InvOneHand       = 13
	InvOffHand       = 14 // Shield
	InvRanged        = 15 // Bow
	InvBack          = 16
	InvTwoHand       = 17
	InvChest2        = 20 // Robe
	InvMainHand      = 21
	InvOffHand2      = 22 // Off-hand weapon
	InvHeldInOffHand = 23
	InvRanged2       = 26 // Gun / Crossbow / Wand
)

// ItemRedundancySlot matches WoW C_ItemUpgrade.GetHighWatermarkForSlot / wowthing-again.
const (
	RedundancyHead           = 0
	RedundancyNeck           = 1
	RedundancyShoulder       = 2
	RedundancyChest          = 3
	RedundancyWaist          = 4
	RedundancyLegs           = 5
	RedundancyFeet           = 6
	RedundancyWrist          = 7
	RedundancyHand           = 8
	RedundancyFinger         = 9
	RedundancyTrinket        = 10
	RedundancyCloak          = 11
	RedundancyTwohand        = 12
	RedundancyMainhandWeapon = 13
	RedundancyOnehandWeapon  = 14
	RedundancyOnehandSecond  = 15
	RedundancyOffhand        = 16
)

// RegionCode converts wowthing numeric Region enum to SimulationCraft/API region string.
func RegionCode(region int) string {
	switch region {
	case 1:
		return "us"
	case 2:
		return "kr"
	case 3:
		return "eu"
	case 4:
		return "tw"
	default:
		return "us"
	}
}

// SlotName maps WoW InventorySlot to SimulationCraft slot key.
func SlotName(slot int) string {
	switch slot {
	case SlotHead:
		return "head"
	case SlotNeck:
		return "neck"
	case SlotShoulders:
		return "shoulder"
	case SlotBack:
		return "back"
	case SlotChest:
		return "chest"
	case SlotWrist:
		return "wrist"
	case SlotHands:
		return "hands"
	case SlotWaist:
		return "waist"
	case SlotLegs:
		return "legs"
	case SlotFeet:
		return "feet"
	case SlotRing1:
		return "finger1"
	case SlotRing2:
		return "finger2"
	case SlotTrinket1:
		return "trinket1"
	case SlotTrinket2:
		return "trinket2"
	case SlotMainHand:
		return "main_hand"
	case SlotOffHand:
		return "off_hand"
	default:
		return ""
	}
}

// SimcSlotForInventoryType maps an item InventoryType to a SimulationCraft bag-item slot keyword.
func SimcSlotForInventoryType(invType int) string {
	switch invType {
	case InvHead:
		return "head"
	case InvNeck:
		return "neck"
	case InvShoulders:
		return "shoulder"
	case InvBack:
		return "back"
	case InvChest, InvChest2:
		return "chest"
	case InvWrist:
		return "wrist"
	case InvHands:
		return "hands"
	case InvWaist:
		return "waist"
	case InvLegs:
		return "legs"
	case InvFeet:
		return "feet"
	case InvFinger:
		return "finger1"
	case InvTrinket:
		return "trinket1"
	case InvOneHand, InvMainHand, InvTwoHand, InvRanged, InvRanged2:
		return "main_hand"
	case InvOffHand, InvOffHand2, InvHeldInOffHand:
		return "off_hand"
	default:
		return ""
	}
}

// RedundancySlotForInventoryType maps an item InventoryType to WoW ItemRedundancySlot.
func RedundancySlotForInventoryType(invType int) (int, bool) {
	switch invType {
	case InvHead:
		return RedundancyHead, true
	case InvNeck:
		return RedundancyNeck, true
	case InvShoulders:
		return RedundancyShoulder, true
	case InvChest, InvChest2:
		return RedundancyChest, true
	case InvWaist:
		return RedundancyWaist, true
	case InvLegs:
		return RedundancyLegs, true
	case InvFeet:
		return RedundancyFeet, true
	case InvWrist:
		return RedundancyWrist, true
	case InvHands:
		return RedundancyHand, true
	case InvFinger:
		return RedundancyFinger, true
	case InvTrinket:
		return RedundancyTrinket, true
	case InvBack:
		return RedundancyCloak, true
	case InvTwoHand, InvRanged, InvRanged2:
		return RedundancyTwohand, true
	case InvMainHand:
		return RedundancyMainhandWeapon, true
	case InvOneHand:
		return RedundancyOnehandWeapon, true
	case InvOffHand, InvOffHand2, InvHeldInOffHand:
		return RedundancyOffhand, true
	default:
		return -1, false
	}
}

// IsEquippableGearInventoryType returns true for combat gear inventory types (excludes shirt, tabard, bags, prof tools).
func IsEquippableGearInventoryType(invType int) bool {
	return SimcSlotForInventoryType(invType) != ""
}

// UpgradeInfo describes an item's current upgrade track state resolved from bonus IDs.
type UpgradeInfo struct {
	TrackID        int    `json:"trackId"`        // wowthing sharedStringId (e.g. 971..978)
	TrackName      string `json:"trackName"`      // Adventurer, Veteran, Champion, Hero, Myth
	CurrentRank    int    `json:"currentRank"`    // 1-based rank
	MaxRank        int    `json:"maxRank"`        // e.g. 6
	BonusID        int    `json:"bonusId"`        // current rank's bonus ID on this item
	TrackBonusIDs  []int  `json:"trackBonusIds"`  // ordered bonus IDs for ranks 1..MaxRank
	CurrentSeason  bool   `json:"currentSeason"`  // true if bonus ID belongs to current season group
}

// GearItem is a normalized equipped or bag gear item ready for SimC and upgrade calculations.
type GearItem struct {
	InstanceID     string       `json:"instanceId"`               // unique key within character (e.g. "eq-1" or "bag-0-3")
	Source         string       `json:"source"`                   // "equipped" or "bag"
	Slot           int          `json:"slot"`                     // InventorySlot for equipped, bag slot for bag
	BagID          int          `json:"bagId,omitempty"`          // container ID if source == "bag"
	ItemID         int          `json:"itemId"`
	Name           string       `json:"name"`
	ItemLevel      int          `json:"itemLevel"`
	Quality        int          `json:"quality"`
	Context        int          `json:"context,omitempty"`
	CraftedQuality int          `json:"craftedQuality,omitempty"`
	InventoryType  int          `json:"inventoryType"`
	ClassID        int          `json:"classId"`
	SubclassID     int          `json:"subclassId"`
	PrimaryStat    int          `json:"primaryStat"`
	LimitCategory  int          `json:"limitCategory,omitempty"`
	LimitCount     int          `json:"limitCount,omitempty"`
	Unique         int          `json:"unique,omitempty"`
	IsEmbellished  bool         `json:"isEmbellished,omitempty"`
	BonusIDs       []int        `json:"bonusIds,omitempty"`
	EnchantmentIDs []int        `json:"enchantmentIds,omitempty"`
	GemIDs         []int        `json:"gemIds,omitempty"`
	CraftedStats   []int        `json:"craftedStats,omitempty"`
	Upgrade        *UpgradeInfo `json:"upgrade,omitempty"`
}

// CurrencyBalance represents a character's currency state.
type CurrencyBalance struct {
	CurrencyID    int    `json:"currencyId"`
	Name          string `json:"name"`
	Quantity      int    `json:"quantity"`
	Max           int    `json:"max"`
	TotalQuantity int    `json:"totalQuantity"`
	WeekQuantity  int    `json:"weekQuantity"`
	WeekMax       int    `json:"weekMax"`
}

// TalentNode is a single selected talent entry from wowthing RawSpecializations.loadouts[].talents.
type TalentNode struct {
	NodeID  int `json:"nodeId"`
	Rank    int `json:"rank"`
	SpellID int `json:"spellId"`
}

// SpecBuild represents one available specialization and its active talent loadout (from Blizzard Armory or wowthing.org).
type SpecBuild struct {
	SpecID       int          `json:"specId"`
	SpecName     string       `json:"specName"`
	SpecSlug     string       `json:"specSlug"`
	Role         string       `json:"role"`
	HeroTreeID   int          `json:"heroTreeId,omitempty"`
	HeroTreeName string       `json:"heroTreeName,omitempty"`
	LoadoutCode  string       `json:"loadoutCode"`
	Source       string       `json:"source"` // "battlenet" or "wowthing"
	IsActive     bool         `json:"isActive"`
	TalentNodes  []TalentNode `json:"talentNodes,omitempty"`
}

// CharacterProfile is the normalized character data returned to the frontend and optimizer.
type CharacterProfile struct {
	ID                   int                       `json:"id"`
	Name                 string                    `json:"name"`
	RealmID              int                       `json:"realmId"`
	RealmName            string                    `json:"realmName"`
	RealmSlug            string                    `json:"realmSlug"`
	Region               string                    `json:"region"`
	Level                int                       `json:"level"`
	ClassID              int                       `json:"classId"`
	ClassName            string                    `json:"className"`
	ClassSlug            string                    `json:"classSlug"`
	RaceID               int                       `json:"raceId"`
	RaceName             string                    `json:"raceName"`
	RaceSlug             string                    `json:"raceSlug"`
	Faction              int                       `json:"faction"`
	ActiveSpecID         int                       `json:"activeSpecId"`
	SpecName             string                    `json:"specName"`
	SpecSlug             string                    `json:"specSlug"`
	Role                 string                    `json:"role"`
	EquippedItemLevel    int                       `json:"equippedItemLevel"`
	Gold                 int64                     `json:"gold"`
	WarbankGold          int64                     `json:"warbankGold"`
	TalentLoadoutCode    string                    `json:"talentLoadoutCode"`
	TalentSource         string                    `json:"talentSource"` // "wowthing", "raiderio", "battlenet", "wowthing-nodes", "default", "missing"
	TalentNodes          []TalentNode              `json:"talentNodes,omitempty"`
	AvailableSpecs       []SpecBuild               `json:"availableSpecs,omitempty"`
	FallbackClassTalents string                    `json:"fallbackClassTalents,omitempty"`
	FallbackSpecTalents  string                    `json:"fallbackSpecTalents,omitempty"`
	FallbackHeroTalents  string                    `json:"fallbackHeroTalents,omitempty"`
	EquippedItems        map[int]GearItem          `json:"equippedItems"`
	BagItems            []GearItem                `json:"bagItems"`
	HighestItemLevel    map[int]int               `json:"highestItemLevel"` // keyed by ItemRedundancySlot
	Currencies          map[int]CurrencyBalance   `json:"currencies"`
	CompletedAchieves   map[int]int64             `json:"completedAchievements,omitempty"`
	PublicMode          bool                      `json:"publicMode"`
	Warnings            []string                  `json:"warnings,omitempty"`
	LastApiModified     int64                     `json:"lastApiModified,omitempty"`
	LastSeenAddon       int64                     `json:"lastSeenAddon,omitempty"`
	FetchedAt           time.Time                 `json:"fetchedAt"`
}

// UserCharactersResponse is returned when loading a wowthing.org user profile.
type UserCharactersResponse struct {
	Username          string             `json:"username"`
	PublicMode        bool               `json:"publicMode"`
	WarbankGold       int64              `json:"warbankGold"`
	LastApiCheck      *time.Time         `json:"lastApiCheck,omitempty"`
	LastModified      int64              `json:"lastModified,omitempty"`
	Characters        []CharacterProfile `json:"characters"`
	CompletedAchieves map[int]int64      `json:"completedAchievements,omitempty"`
	Notices           []string           `json:"notices,omitempty"`
}

// StaticMetadata holds the relevant subset of wowthing.org static-enUS.<hash>.json.
type StaticMetadata struct {
	Hash            string
	Realms          map[int]StaticRealm
	Classes         map[int]StaticClass
	Races           map[int]StaticRace
	Specializations map[int]StaticSpec
	Currencies      map[int]string
}

type StaticRealm struct {
	ID     int
	Region int
	Name   string
	Slug   string
}

type StaticClass struct {
	ID        int
	Name      string
	Slug      string
	ArmorMask int
}

type StaticRace struct {
	ID      int
	Name    string
	Slug    string
	Faction int
}

type StaticSpec struct {
	ID          int
	ClassID     int
	Name        string
	PrimaryStat int
	Role        int // 0=Tank, 1=Healer, 2=MeleeDps, 3=RangedDps
}

// ItemMetadata holds the relevant subset of wowthing.org item-enUS.<hash>.json.
type ItemMetadata struct {
	Hash               string
	Items              map[int]StaticItem
	LimitCategories    map[int]int         // limitCategoryId -> max count
	BonusToUpgrade     map[int]UpgradeInfo // bonusId -> track/rank/ordered bonusIds
	BonusCraftedStat   map[int]int         // bonusId -> statType
	BonusLimitCategory map[int]int         // bonusId -> limitCategoryId (detects embellishments!)
	BonusItemLevel     map[int]int         // bonusId -> explicit item level (BaseItemLevel / PostSquishItemLevel)
}

type StaticItem struct {
	ID            int
	Name          string
	ClassID       int
	SubclassID    int
	InventoryType int
	Quality       int
	PrimaryStat   int
	ItemLevel     int
	Unique        int
	LimitCategory int
}

