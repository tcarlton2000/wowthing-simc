package simc

import "github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"

// WeaponSubclass matches WoW / wowthing-again WeaponSubclass enum.
const (
	Weapon1HAxe     = 0
	Weapon2HAxe     = 1
	WeaponBow       = 2
	WeaponGun       = 3
	Weapon1HMace    = 4
	Weapon2HMace    = 5
	WeaponPolearm   = 6
	Weapon1HSword   = 7
	Weapon2HSword   = 8
	WeaponWarglaive = 9
	WeaponStaff     = 10
	WeaponFist      = 13
	WeaponDagger    = 15
	WeaponCrossbow  = 18
	WeaponWand      = 19
	WeaponOffHand   = 30
	WeaponShield    = 31
)

// ArmorSubclass matches WoW ItemClass.Armor (classId == 4) subclass IDs.
const (
	ItemClassWeapon = 2
	ItemClassArmor  = 4

	ArmorMisc    = 0 // Neck, Finger, Trinket, Back, Held-in-offhand
	ArmorCloth   = 1
	ArmorLeather = 2
	ArmorMail    = 3
	ArmorPlate   = 4
	ArmorShield  = 6
)

// PrimaryStat matches wowthing-again PrimaryStat enum values from item-enUS / static-enUS.
const (
	PrimaryStatNone              = 0
	PrimaryStatAgility           = 1
	PrimaryStatIntellect         = 2
	PrimaryStatStrength          = 3
	PrimaryStatAgilityIntellect  = 10
	PrimaryStatAgilityStrength   = 11
	PrimaryStatIntellectStrength = 12
	PrimaryStatAll               = 13
)

// SpecPrimaryStat returns the primary stat (1=Agility, 2=Intellect, 3=Strength) for a WoW specialization ID.
func SpecPrimaryStat(specID int) int {
	switch specID {
	// Agility
	case 253, 254, 255, // Hunter (BM, MM, Survival)
		259, 260, 261, // Rogue (Assassination, Outlaw, Subtlety)
		263,           // Enhancement Shaman
		268, 269,      // Monk (Brewmaster, Windwalker)
		103, 104,      // Druid (Feral, Guardian)
		577, 581:      // Demon Hunter (Havoc, Vengeance)
		return PrimaryStatAgility
	// Intellect
	case 65,            // Holy Paladin
		256, 257, 258,  // Priest (Disc, Holy, Shadow)
		262, 264,       // Shaman (Elemental, Restoration)
		62, 63, 64,     // Mage (Arcane, Fire, Frost)
		265, 266, 267,  // Warlock (Affliction, Demonology, Destruction)
		270,            // Mistweaver Monk
		102, 105,       // Druid (Balance, Restoration)
		1480,           // Devourer Demon Hunter
		1467, 1468, 1473: // Evoker (Devastation, Preservation, Augmentation)
		return PrimaryStatIntellect
	// Strength
	case 71, 72, 73,    // Warrior (Arms, Fury, Protection)
		66, 70,         // Paladin (Protection, Retribution)
		250, 251, 252:  // Death Knight (Blood, Frost, Unholy)
		return PrimaryStatStrength
	default:
		return PrimaryStatNone
	}
}

// IsPrimaryStatCompatible reports whether an item's PrimaryStat enum value provides the spec's primary stat
// (or has no primary stat / dynamically adapts to all 3 stats).
func IsPrimaryStatCompatible(itemPrimaryStat, specID int) bool {
	specStat := SpecPrimaryStat(specID)
	if specStat == PrimaryStatNone || itemPrimaryStat == PrimaryStatNone || itemPrimaryStat == PrimaryStatAll {
		return true
	}
	switch specStat {
	case PrimaryStatAgility:
		return itemPrimaryStat == PrimaryStatAgility ||
			itemPrimaryStat == PrimaryStatAgilityIntellect ||
			itemPrimaryStat == PrimaryStatAgilityStrength
	case PrimaryStatIntellect:
		return itemPrimaryStat == PrimaryStatIntellect ||
			itemPrimaryStat == PrimaryStatAgilityIntellect ||
			itemPrimaryStat == PrimaryStatIntellectStrength
	case PrimaryStatStrength:
		return itemPrimaryStat == PrimaryStatStrength ||
			itemPrimaryStat == PrimaryStatAgilityStrength ||
			itemPrimaryStat == PrimaryStatIntellectStrength
	default:
		return true
	}
}

// SpecWeaponRules encodes weapon legality for a WoW specialization (ported from wowthing-again).
type SpecWeaponRules struct {
	DualWield      bool
	DualWield2H    bool // Fury Warrior Titan's Grip
	MainTypes      map[int]bool
	OffHandTypes   map[int]bool
}

var (
	oneHandSubclasses = map[int]bool{
		WeaponDagger: true, WeaponFist: true, Weapon1HAxe: true,
		Weapon1HMace: true, Weapon1HSword: true, WeaponWand: true, WeaponWarglaive: true,
	}
	twoHandSubclasses = map[int]bool{
		WeaponBow: true, WeaponCrossbow: true, WeaponGun: true,
		WeaponPolearm: true, WeaponStaff: true, Weapon2HAxe: true,
		Weapon2HMace: true, Weapon2HSword: true,
	}
	offHandSubclasses = map[int]bool{
		WeaponOffHand: true, WeaponShield: true,
	}
)

func setOf(vals ...int) map[int]bool {
	m := make(map[int]bool, len(vals))
	for _, v := range vals {
		m[v] = true
	}
	return m
}

// ClassArmorSubclass returns the primary armor subclass (1=Cloth, 2=Leather, 3=Mail, 4=Plate) for a WoW class ID.
func ClassArmorSubclass(classID int) int {
	switch classID {
	case 5, 8, 9: // Priest, Mage, Warlock
		return ArmorCloth
	case 4, 10, 11, 12: // Rogue, Monk, Druid, Demon Hunter
		return ArmorLeather
	case 3, 7, 13: // Hunter, Shaman, Evoker
		return ArmorMail
	case 1, 2, 6: // Warrior, Paladin, Death Knight
		return ArmorPlate
	default:
		return 0
	}
}

// GetSpecWeaponRules returns weapon rules for a specialization ID.
func GetSpecWeaponRules(specID int) SpecWeaponRules {
	switch specID {
	case 250, 252: // Blood / Unholy DK
		return SpecWeaponRules{MainTypes: setOf(WeaponPolearm, Weapon2HAxe, Weapon2HMace, Weapon2HSword)}
	case 251: // Frost DK
		return SpecWeaponRules{DualWield: true, MainTypes: setOf(Weapon1HAxe, Weapon1HMace, Weapon1HSword, WeaponPolearm, Weapon2HAxe, Weapon2HMace, Weapon2HSword)}
	case 577, 581, 1480: // Demon Hunter (Havoc, Vengeance, Devourer)
		return SpecWeaponRules{DualWield: true, MainTypes: setOf(WeaponFist, Weapon1HAxe, Weapon1HSword, WeaponWarglaive)}
	case 102, 105: // Balance / Resto Druid
		return SpecWeaponRules{MainTypes: setOf(WeaponDagger, WeaponFist, Weapon1HMace, WeaponPolearm, WeaponStaff, Weapon2HMace, WeaponOffHand)}
	case 103, 104: // Feral / Guardian Druid
		return SpecWeaponRules{MainTypes: setOf(WeaponPolearm, WeaponStaff, Weapon2HMace)}
	case 1467, 1468, 1473: // Evoker
		return SpecWeaponRules{MainTypes: setOf(WeaponDagger, WeaponFist, Weapon1HAxe, Weapon1HMace, Weapon1HSword, WeaponStaff, Weapon2HAxe, Weapon2HMace, Weapon2HSword, WeaponOffHand)}
	case 253, 254: // BM / MM Hunter
		return SpecWeaponRules{MainTypes: setOf(WeaponBow, WeaponCrossbow, WeaponGun)}
	case 255: // Survival Hunter
		return SpecWeaponRules{MainTypes: setOf(WeaponDagger, WeaponFist, Weapon1HAxe, Weapon1HSword, WeaponPolearm, WeaponStaff, Weapon2HAxe, Weapon2HSword)}
	case 62, 63, 64: // Mage
		return SpecWeaponRules{MainTypes: setOf(WeaponDagger, Weapon1HSword, WeaponStaff, WeaponWand, WeaponOffHand)}
	case 268, 269: // Brewmaster / Windwalker Monk
		return SpecWeaponRules{DualWield: true, MainTypes: setOf(WeaponFist, Weapon1HAxe, Weapon1HMace, Weapon1HSword, WeaponPolearm, WeaponStaff)}
	case 270: // Mistweaver Monk
		return SpecWeaponRules{MainTypes: setOf(WeaponFist, Weapon1HAxe, Weapon1HMace, Weapon1HSword, WeaponStaff, WeaponOffHand)}
	case 65: // Holy Paladin
		return SpecWeaponRules{MainTypes: setOf(Weapon1HAxe, Weapon1HMace, Weapon1HSword, WeaponPolearm, Weapon2HAxe, Weapon2HMace, Weapon2HSword, WeaponOffHand, WeaponShield)}
	case 66: // Protection Paladin
		return SpecWeaponRules{MainTypes: setOf(Weapon1HAxe, Weapon1HMace, Weapon1HSword, WeaponShield)}
	case 70: // Retribution Paladin
		return SpecWeaponRules{MainTypes: setOf(WeaponPolearm, Weapon2HAxe, Weapon2HMace, Weapon2HSword)}
	case 256, 257, 258: // Priest
		return SpecWeaponRules{MainTypes: setOf(WeaponDagger, Weapon1HMace, WeaponStaff, WeaponWand, WeaponOffHand)}
	case 259, 261: // Assassination / Subtlety Rogue
		return SpecWeaponRules{DualWield: true, MainTypes: setOf(WeaponDagger)}
	case 260: // Outlaw Rogue
		return SpecWeaponRules{DualWield: true, MainTypes: setOf(WeaponFist, Weapon1HAxe, Weapon1HMace, Weapon1HSword), OffHandTypes: setOf(WeaponDagger)}
	case 262, 264: // Elemental / Resto Shaman
		return SpecWeaponRules{MainTypes: setOf(WeaponDagger, WeaponFist, Weapon1HAxe, Weapon1HMace, Weapon2HAxe, Weapon2HMace, WeaponStaff, WeaponOffHand, WeaponShield)}
	case 263: // Enhancement Shaman
		return SpecWeaponRules{DualWield: true, MainTypes: setOf(WeaponFist, Weapon1HAxe, Weapon1HMace)}
	case 265, 266, 267: // Warlock
		return SpecWeaponRules{MainTypes: setOf(WeaponDagger, Weapon1HSword, WeaponStaff, WeaponWand, WeaponOffHand)}
	case 71: // Arms Warrior
		return SpecWeaponRules{MainTypes: setOf(WeaponPolearm, WeaponStaff, Weapon2HAxe, Weapon2HMace, Weapon2HSword)}
	case 72: // Fury Warrior
		return SpecWeaponRules{DualWield: true, DualWield2H: true, MainTypes: setOf(WeaponDagger, WeaponFist, Weapon1HAxe, Weapon1HMace, Weapon1HSword, WeaponPolearm, WeaponStaff, Weapon2HAxe, Weapon2HMace, Weapon2HSword)}
	case 73: // Protection Warrior
		return SpecWeaponRules{MainTypes: setOf(WeaponDagger, WeaponFist, Weapon1HAxe, Weapon1HMace, Weapon1HSword, WeaponShield)}
	default:
		return SpecWeaponRules{}
	}
}

// IsArmorEquippable checks if a non-weapon armor piece matches the character's armor type.
func IsArmorEquippable(item wowthing.GearItem, classID int) bool {
	if item.ClassID != ItemClassArmor {
		return true
	}
	// Back, Neck, Finger, Trinket, Held-in-offhand are ArmorMisc (0) and universal.
	if item.SubclassID == ArmorMisc || item.InventoryType == wowthing.InvBack ||
		item.InventoryType == wowthing.InvNeck || item.InventoryType == wowthing.InvFinger ||
		item.InventoryType == wowthing.InvTrinket {
		return true
	}
	expected := ClassArmorSubclass(classID)
	if expected == 0 {
		return true
	}
	return item.SubclassID == expected
}

// ClassifyWeapon returns "2h", "1h", "mh", "oh", or "" (not usable by spec).
func ClassifyWeapon(item wowthing.GearItem, specID int) string {
	// Held-in-offhand and shields often have ClassID == Armor (4).
	if item.InventoryType == wowthing.InvHeldInOffHand {
		rules := GetSpecWeaponRules(specID)
		if len(rules.MainTypes) == 0 || rules.MainTypes[WeaponOffHand] || rules.OffHandTypes[WeaponOffHand] {
			return "oh"
		}
		return ""
	}
	if item.InventoryType == wowthing.InvOffHand || (item.ClassID == ItemClassArmor && item.SubclassID == ArmorShield) {
		rules := GetSpecWeaponRules(specID)
		if len(rules.MainTypes) == 0 || rules.MainTypes[WeaponShield] || rules.OffHandTypes[WeaponShield] {
			return "oh"
		}
		return ""
	}

	rules := GetSpecWeaponRules(specID)
	if len(rules.MainTypes) > 0 && !rules.MainTypes[item.SubclassID] && !rules.OffHandTypes[item.SubclassID] {
		return ""
	}

	// Wands use InventoryType InvRanged2 (26) in WoW data, but are main-hand 1H weapons that pair with Off-Hand.
	if item.SubclassID == WeaponWand {
		return "mh"
	}
	if item.InventoryType == wowthing.InvTwoHand || item.InventoryType == wowthing.InvRanged ||
		item.InventoryType == wowthing.InvRanged2 || twoHandSubclasses[item.SubclassID] {
		return "2h"
	}
	if item.InventoryType == wowthing.InvOffHand2 || offHandSubclasses[item.SubclassID] ||
		(rules.OffHandTypes[item.SubclassID] && !rules.MainTypes[item.SubclassID]) {
		return "oh"
	}
	if item.InventoryType == wowthing.InvMainHand {
		return "mh"
	}
	if item.InventoryType == wowthing.InvOneHand || oneHandSubclasses[item.SubclassID] {
		return "1h"
	}
	return ""
}

