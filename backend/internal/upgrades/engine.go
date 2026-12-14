package upgrades

import (
	"math"
	"sort"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// Mode controls how gear upgrades are applied during local SimulationCraft optimization.
type Mode string

const (
	ModeExisting    Mode = "existing"
	ModeGoldOnly    Mode = "gold-only"
	ModeAllCurrency Mode = "all-currency"
)

// UpgradedItem represents a concrete item instance at a specific target upgrade rank,
// optionally converted into a Midnight Season 2 class tier piece via the Matrix Catalyst,
// and optionally unlocked via lower-track fodder upgrades (BootstrapSteps) that raise the slot's high-water mark.
type UpgradedItem struct {
	BaseItem          wowthing.GearItem `json:"baseItem"`
	TargetRank        int               `json:"targetRank"`
	TargetItemLvl     int               `json:"targetItemLevel"`
	TargetBonusIDs    []int             `json:"targetBonusIds"`
	CrestCurrency     int               `json:"crestCurrencyId,omitempty"`
	CrestName         string            `json:"crestName,omitempty"`
	CrestCost         int               `json:"crestCost"`
	GoldCost          int64             `json:"goldCost"`
	WarbandDisc       bool              `json:"warbandDiscountApplied,omitempty"`
	Catalyzed         bool              `json:"catalyzed,omitempty"`
	CatalyzedItemID   int               `json:"catalyzedItemId,omitempty"`
	CatalyzedItemName string            `json:"catalyzedItemName,omitempty"`
	BootstrapSteps    []UpgradeStep     `json:"bootstrapSteps,omitempty"`
}

// HasBootstrap reports whether this upgraded item relies on lower-track fodder upgrade(s)
// to raise the slot's high-water mark.
func (u UpgradedItem) HasBootstrap() bool {
	return len(u.BootstrapSteps) > 0
}

// TotalCrestCost returns total crests across this item's direct upgrade and any bootstrap fodder steps.
func (u UpgradedItem) TotalCrestCost() int {
	total := u.CrestCost
	for _, bs := range u.BootstrapSteps {
		total += bs.CrestCost
	}
	return total
}

// TotalGoldCost returns total gold across this item's direct upgrade and any bootstrap fodder steps.
func (u UpgradedItem) TotalGoldCost() int64 {
	total := u.GoldCost
	for _, bs := range u.BootstrapSteps {
		total += bs.GoldCost
	}
	return total
}

// EffectiveItemID returns the tier item ID when catalyzed, or the original BaseItem.ItemID otherwise.
func (u UpgradedItem) EffectiveItemID() int {
	if u.Catalyzed && u.CatalyzedItemID > 0 {
		return u.CatalyzedItemID
	}
	return u.BaseItem.ItemID
}

// EffectiveItemName returns the tier item name when catalyzed, or the original BaseItem.Name otherwise.
func (u UpgradedItem) EffectiveItemName() string {
	if u.Catalyzed && u.CatalyzedItemName != "" {
		return u.CatalyzedItemName
	}
	return u.BaseItem.Name
}

// CrestConversion records a lower-to-higher crest exchange step.
type CrestConversion struct {
	FromCurrencyID int    `json:"fromCurrencyId"`
	FromName       string `json:"fromName"`
	FromSpent      int    `json:"fromSpent"`
	ToCurrencyID   int    `json:"toCurrencyId"`
	ToName         string `json:"toName"`
	ToReceived     int    `json:"toReceived"`
}

// UpgradeStep describes a single item upgrade in a winning loadout plan.
type UpgradeStep struct {
	InstanceID    string `json:"instanceId"`
	ItemID        int    `json:"itemId"`
	ItemName      string `json:"itemName"`
	SlotName      string `json:"slotName"`
	TrackName     string `json:"trackName"`
	FromRank      int    `json:"fromRank"`
	ToRank        int    `json:"toRank"`
	FromItemLevel int    `json:"fromItemLevel"`
	ToItemLevel   int    `json:"toItemLevel"`
	CrestCurrency int    `json:"crestCurrencyId,omitempty"`
	CrestName     string `json:"crestName,omitempty"`
	CrestCost     int    `json:"crestCost"`
	GoldCost      int64  `json:"goldCost"`
	IsBootstrap   bool   `json:"isBootstrap,omitempty"`
}

// BudgetSummary summarizes total currency, gold, & Catalyst spend and conversions for a loadout.
type BudgetSummary struct {
	Affordable           bool              `json:"affordable"`
	TotalGoldCost        int64             `json:"totalGoldCost"`
	CrestsSpent          map[int]int       `json:"crestsSpent"` // currencyId -> spent directly + via conversion
	Conversions          []CrestConversion `json:"conversions,omitempty"`
	Steps                []UpgradeStep     `json:"steps,omitempty"`
	CatalystChargesSpent int               `json:"catalystChargesSpent"`
	CatalystSteps        []CatalystStep    `json:"catalystSteps,omitempty"`
}

// MaxValidSeasonItemLevel is the upper sanity bound for Midnight Season 2 item levels
// (Myth 6/6 is 334, plus small headroom). Any wowthing.org HighestItemLevel entry above this
// is guaranteed to be a stale pre-squish value from Dragonflight/The War Within (ilvl 389..723),
// because wowthing-again uses Math.Max() on upload and never resets HighestItemLevel across expansions.
const MaxValidSeasonItemLevel = 345

// HasStalePreSquishHighWater reports whether char.HighestItemLevel contains impossible pre-squish
// item levels from a previous expansion (> MaxValidSeasonItemLevel), along with the highest stale value found.
func HasStalePreSquishHighWater(char wowthing.CharacterProfile) (bool, int) {
	maxStale := 0
	for _, ilvl := range char.HighestItemLevel {
		if ilvl > MaxValidSeasonItemLevel && ilvl > maxStale {
			maxStale = ilvl
		}
	}
	return maxStale > 0, maxStale
}

// classCanDualWield1H reports whether a WoW class has a dual-wielding 1H specialization.
// In retail WoW, dual-wield classes (Warrior, Rogue, Death Knight, Shaman, Monk, Demon Hunter)
// require TWO 1H weapons (or a 2H weapon) at >= ilvl to unlock 0-crest upgrades on 1H weapons,
// whereas single-1H classes (Paladin, Priest, Mage, Warlock, Druid, Evoker) only need one 1H weapon.
func classCanDualWield1H(classID int) bool {
	switch classID {
	case 1, // Warrior
		4,  // Rogue
		6,  // Death Knight
		7,  // Shaman
		10, // Monk
		12: // Demon Hunter
		return true
	default:
		return false
	}
}

// ResolveSlotHighWater computes effective highest unlocked ilvl per ItemRedundancySlot,
// merging wowthing's HighestItemLevel with maxima inferred from equipped + bag items.
// For dual slots (Finger, Trinket, and 1H weapons on dual-wield classes), WoW requires
// two items at >= ilvl to grant the 0-crest discount.
func ResolveSlotHighWater(char wowthing.CharacterProfile) map[int]int {
	hw := make(map[int]int, len(char.HighestItemLevel)+16)
	if stale, _ := HasStalePreSquishHighWater(char); !stale {
		for slot, ilvl := range char.HighestItemLevel {
			if ilvl > 0 && ilvl <= MaxValidSeasonItemLevel {
				hw[slot] = ilvl
			}
		}
		// For dual-wield classes, WoW's 0-crest 1H weapon discount uses the 2nd 1H weapon watermark
		// (RedundancyOnehandSecond), not the 1st 1H weapon watermark alone.
		if classCanDualWield1H(char.ClassID) {
			if sec, hasSec := hw[wowthing.RedundancyOnehandSecond]; hasSec {
				hw[wowthing.RedundancyOnehandWeapon] = sec
			} else if _, hasFirst := hw[wowthing.RedundancyOnehandWeapon]; hasFirst {
				hw[wowthing.RedundancyOnehandWeapon] = 0
			}
		}
	}

	// Collect owned items per redundancy slot for inference fallback.
	ownedBySlot := make(map[int][]wowthing.GearItem)
	addItem := func(it wowthing.GearItem) {
		if it.ItemLevel <= 0 || it.ItemLevel > MaxValidSeasonItemLevel {
			return
		}
		if rSlot, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType); ok {
			ownedBySlot[rSlot] = append(ownedBySlot[rSlot], it)
		}
	}
	for _, it := range char.EquippedItems {
		addItem(it)
	}
	for _, it := range char.BagItems {
		addItem(it)
	}

	eqR1 := char.EquippedItems[wowthing.SlotRing1]
	eqR2 := char.EquippedItems[wowthing.SlotRing2]

	for rSlot, items := range ownedBySlot {
		ilvls := effectiveSlotItemLevels(rSlot, items, eqR1, eqR2)
		sort.Sort(sort.Reverse(sort.IntSlice(ilvls)))
		inferred := 0
		switch {
		case rSlot == wowthing.RedundancyFinger || rSlot == wowthing.RedundancyTrinket ||
			(rSlot == wowthing.RedundancyOnehandWeapon && classCanDualWield1H(char.ClassID)):
			// Dual-slot discount requires two simultaneously equippable items at or above the threshold.
			if len(ilvls) >= 2 {
				inferred = ilvls[1]
			}
		default:
			if len(ilvls) >= 1 {
				inferred = ilvls[0]
			}
		}
		if inferred > hw[rSlot] {
			hw[rSlot] = inferred
		}
	}

	// Cross-weapon discount: a 2H weapon high-water mark also discounts 1H/MH/OH slots in retail WoW.
	if twoHand := hw[wowthing.RedundancyTwohand]; twoHand > 0 {
		for _, wSlot := range []int{
			wowthing.RedundancyMainhandWeapon,
			wowthing.RedundancyOnehandWeapon,
			wowthing.RedundancyOnehandSecond,
			wowthing.RedundancyOffhand,
		} {
			if twoHand > hw[wSlot] {
				hw[wSlot] = twoHand
			}
		}
	}

	return hw
}

// effectiveSlotItemLevels returns the item levels of items that can simultaneously count toward
// a slot's high-water mark. Multiple copies of the same Unique-Equipped ItemID (e.g. three copies
// of a non-crafted ring or two copies of the same trinket) can never be equipped simultaneously in
// WoW, so only the highest-ilvl copy of each Unique-Equipped ItemID counts.
func effectiveSlotItemLevels(rSlot int, items []wowthing.GearItem, eqR1, eqR2 wowthing.GearItem) []int {
	isUniqueItem := func(it wowthing.GearItem) bool {
		if it.ItemID <= 0 {
			return false
		}
		switch rSlot {
		case wowthing.RedundancyFinger:
			if it.Unique == 1 {
				return true
			}
			// Crafted rings are not Unique-Equipped in retail WoW; non-crafted rings are.
			if it.CraftedQuality > 0 || len(it.CraftedStats) > 0 {
				return false
			}
			if eqR1.ItemID == it.ItemID && eqR2.ItemID == it.ItemID && eqR1.InstanceID != "" && eqR1.InstanceID != eqR2.InstanceID {
				return false
			}
			return true
		case wowthing.RedundancyTrinket:
			return true
		case wowthing.RedundancyOnehandWeapon:
			return it.Unique == 1
		default:
			return false
		}
	}

	bestByUniqueID := make(map[int]int)
	ilvls := make([]int, 0, len(items))
	for _, it := range items {
		if isUniqueItem(it) {
			if it.ItemLevel > bestByUniqueID[it.ItemID] {
				bestByUniqueID[it.ItemID] = it.ItemLevel
			}
		} else {
			ilvls = append(ilvls, it.ItemLevel)
		}
	}
	for _, maxIlvl := range bestByUniqueID {
		ilvls = append(ilvls, maxIlvl)
	}
	return ilvls
}

// HasWarbandDiscount determines if a track qualifies for the account-wide 50% crest discount
// based on completed account achievements OR character-wide slot thresholds.
func HasWarbandDiscount(char wowthing.CharacterProfile, track TrackRule, slotHighWater map[int]int) bool {
	// 1. Check explicit Warband discount achievement IDs if configured.
	for _, achID := range track.WarbandAchieveIDs {
		if ts, ok := char.CompletedAchieves[achID]; ok && ts > 0 {
			return true
		}
	}
	// 2. Fallback: if every core armor/jewelry slot (and weapon slot when present) on this character
	//    has reached track.WarbandDiscountIlvl, the character has unlocked the seasonal crest discount.
	if track.WarbandDiscountIlvl > 0 && len(slotHighWater) > 0 {
		coreSlots := []int{
			wowthing.RedundancyHead, wowthing.RedundancyNeck, wowthing.RedundancyShoulder,
			wowthing.RedundancyChest, wowthing.RedundancyWaist, wowthing.RedundancyLegs,
			wowthing.RedundancyFeet, wowthing.RedundancyWrist, wowthing.RedundancyHand,
			wowthing.RedundancyCloak, wowthing.RedundancyFinger, wowthing.RedundancyTrinket,
		}
		allMet := true
		for _, s := range coreSlots {
			if slotHighWater[s] < track.WarbandDiscountIlvl {
				allMet = false
				break
			}
		}
		if allMet {
			bestWeapon := slotHighWater[wowthing.RedundancyTwohand]
			if mh := slotHighWater[wowthing.RedundancyMainhandWeapon]; mh > bestWeapon {
				bestWeapon = mh
			}
			if oh1 := slotHighWater[wowthing.RedundancyOnehandWeapon]; oh1 > bestWeapon {
				bestWeapon = oh1
			}
			hasAnyWeapon := slotHighWater[wowthing.RedundancyTwohand] > 0 ||
				slotHighWater[wowthing.RedundancyMainhandWeapon] > 0 ||
				slotHighWater[wowthing.RedundancyOnehandWeapon] > 0
			if !hasAnyWeapon || bestWeapon >= track.WarbandDiscountIlvl {
				return true
			}
		}
	}
	return false
}

// CandidateUpgrades generates the valid UpgradedItem states for a single GearItem under the chosen Mode.
// Always includes the base (un-upgraded) state first, followed by valid upgraded states.
func CandidateUpgrades(
	item wowthing.GearItem,
	mode Mode,
	rules SeasonRules,
	slotHighWater map[int]int,
	char wowthing.CharacterProfile,
) []UpgradedItem {
	return CandidateUpgradesWithCatalyst(item, mode, rules, slotHighWater, char, CatalystOptions{})
}

// CandidateUpgradesWithCatalyst generates the valid UpgradedItem states for a single GearItem
// under the chosen Mode and optional Matrix Catalyst settings. When Catalyst is enabled and the item
// is eligible, each upgrade rank is emitted both un-catalyzed (0 charges) and catalyzed (1 charge).
func CandidateUpgradesWithCatalyst(
	item wowthing.GearItem,
	mode Mode,
	rules SeasonRules,
	slotHighWater map[int]int,
	char wowthing.CharacterProfile,
	catalyst CatalystOptions,
) []UpgradedItem {
	base := UpgradedItem{
		BaseItem:       item,
		TargetRank:     0,
		TargetItemLvl:  item.ItemLevel,
		TargetBonusIDs: append([]int(nil), item.BonusIDs...),
	}
	if item.Upgrade != nil {
		base.TargetRank = item.Upgrade.CurrentRank
	}

	results := []UpgradedItem{base}

	if mode != ModeExisting && item.Upgrade != nil && item.Upgrade.CurrentSeason {
		if track, ok := rules.TrackByID(item.Upgrade.TrackID); ok && item.Upgrade.CurrentRank > 0 && item.Upgrade.CurrentRank < item.Upgrade.MaxRank {
			// Safety check: refuse to upgrade prior-season items whose ilvl falls below the active season's track ladder
			// (e.g., Midnight S1 Hero 259 items must never be mapped onto Midnight S2 Hero 305..321).
			if len(track.ItemLevels) == 0 || item.ItemLevel <= 0 || item.ItemLevel >= track.ItemLevels[0]-5 {
				rSlot, hasSlot := wowthing.RedundancySlotForInventoryType(item.InventoryType)
				slotHW := 0
				if hasSlot {
					slotHW = slotHighWater[rSlot]
				}

				warbandDisc := HasWarbandDiscount(char, track, slotHighWater)
				maxRank := item.Upgrade.MaxRank
				if len(track.ItemLevels) > 0 && maxRank > len(track.ItemLevels) {
					maxRank = len(track.ItemLevels)
				}
				maxTrackCrests := 0
				if mode == ModeAllCurrency {
					maxTrackCrests = MaxAffordableCrestsForTrack(track.TrackID, rules, char.Currencies)
				}

				cumCrests := 0
				var cumGold int64

				for rank := item.Upgrade.CurrentRank + 1; rank <= maxRank; rank++ {
					targetIlvl := rankItemLevel(track, item.ItemLevel, item.Upgrade.CurrentRank, rank)

					stepCrest := 0
					if targetIlvl > slotHW {
						stepCrest = track.CrestsPerRank
						if warbandDisc && rules.WarbandDiscountPct > 0 {
							stepCrest = int(math.Floor(float64(stepCrest) * float64(100-rules.WarbandDiscountPct) / 100.0))
						}
					}
					stepGold := track.GoldPerRank

					// In gold-only mode, stop as soon as any step requires crests.
					if mode == ModeGoldOnly && stepCrest > 0 {
						break
					}

					cumCrests += stepCrest
					cumGold += stepGold

					// Quick individual gold and single-track crest cap checks (with max upward conversion).
					if char.Gold < cumGold {
						break
					}
					if mode == ModeAllCurrency && cumCrests > maxTrackCrests {
						break
					}

					newBonusIDs := replaceUpgradeBonusID(item.BonusIDs, item.Upgrade, rank)
					results = append(results, UpgradedItem{
						BaseItem:       item,
						TargetRank:     rank,
						TargetItemLvl:  targetIlvl,
						TargetBonusIDs: newBonusIDs,
						CrestCurrency:  track.CrestCurrencyID,
						CrestName:      track.CrestName,
						CrestCost:      cumCrests,
						GoldCost:       cumGold,
						WarbandDisc:    warbandDisc && cumCrests > 0,
					})
				}

				// In ModeAllCurrency, also check whether upgrading lower-track fodder item(s) in the
				// same redundancy slot can raise the slot's high-water mark to an overlapping item level
				// (e.g. Champion 6/6 -> 308 unlocking Hero 1/6 -> 2/6 for 0 Hero crests), when cheaper
				// than vendor 45->15 crest up-conversion.
				if mode == ModeAllCurrency && hasSlot {
					if bootIlvl, bootSteps := findSlotBootstrapPlan(char, item, rSlot, track, rules, slotHighWater, warbandDisc); bootIlvl > slotHW && len(bootSteps) > 0 {
						var bootGold int64
						for _, bs := range bootSteps {
							bootGold += bs.GoldCost
						}
						bootCrests := 0
						var bootCumGold int64
						for rank := item.Upgrade.CurrentRank + 1; rank <= maxRank; rank++ {
							targetIlvl := rankItemLevel(track, item.ItemLevel, item.Upgrade.CurrentRank, rank)
							stepCrest := 0
							if targetIlvl > bootIlvl {
								stepCrest = track.CrestsPerRank
								if warbandDisc && rules.WarbandDiscountPct > 0 {
									stepCrest = int(math.Floor(float64(stepCrest) * float64(100-rules.WarbandDiscountPct) / 100.0))
								}
							}
							bootCrests += stepCrest
							bootCumGold += track.GoldPerRank

							if char.Gold < bootCumGold+bootGold {
								break
							}
							if bootCrests > maxTrackCrests {
								break
							}
							// Only emit bootstrapped variant for ranks that actually cross above slotHW
							// (so they genuinely save higher-tier crests vs direct upgrade).
							if targetIlvl <= slotHW {
								continue
							}
							copiedBoot := append([]UpgradeStep(nil), bootSteps...)
							newBonusIDs := replaceUpgradeBonusID(item.BonusIDs, item.Upgrade, rank)
							results = append(results, UpgradedItem{
								BaseItem:       item,
								TargetRank:     rank,
								TargetItemLvl:  targetIlvl,
								TargetBonusIDs: newBonusIDs,
								CrestCurrency:  track.CrestCurrencyID,
								CrestName:      track.CrestName,
								CrestCost:      bootCrests,
								GoldCost:       bootCumGold,
								WarbandDisc:    warbandDisc && bootCrests > 0,
								BootstrapSteps: copiedBoot,
							})
						}
					}
				}
			}
		}
	}

	// Append Matrix Catalyst tier-set conversions for eligible items when charges are available.
	if EffectiveCatalystCharges(char, rules, catalyst) > 0 {
		if tierDef, ok := CanCatalyzeItem(item, char.ClassID, rules, catalyst); ok {
			baseCount := len(results)
			for i := 0; i < baseCount; i++ {
				u := results[i]
				uCat := u
				uCat.Catalyzed = true
				uCat.CatalyzedItemID = tierDef.ItemID
				uCat.CatalyzedItemName = tierDef.Name
				uCat.TargetBonusIDs = appendUniqueInt(u.TargetBonusIDs, CatalystConversionBonusID)
				results = append(results, uCat)
			}
		}
	}

	return results
}

// isUniqueSlotItem mirrors retail WoW's Unique-Equipped rules for dual-slot high-water counting.
func isUniqueSlotItem(rSlot int, it wowthing.GearItem, eqR1, eqR2 wowthing.GearItem) bool {
	if it.ItemID <= 0 {
		return false
	}
	switch rSlot {
	case wowthing.RedundancyFinger:
		if it.Unique == 1 {
			return true
		}
		if it.CraftedQuality > 0 || len(it.CraftedStats) > 0 {
			return false
		}
		if eqR1.ItemID == it.ItemID && eqR2.ItemID == it.ItemID && eqR1.InstanceID != "" && eqR1.InstanceID != eqR2.InstanceID {
			return false
		}
		return true
	case wowthing.RedundancyTrinket:
		return true
	case wowthing.RedundancyOnehandWeapon:
		return it.Unique == 1
	default:
		return false
	}
}

func bootstrapSlotLabel(rSlot int) string {
	switch rSlot {
	case wowthing.RedundancyHead:
		return "head"
	case wowthing.RedundancyNeck:
		return "neck"
	case wowthing.RedundancyShoulder:
		return "shoulder"
	case wowthing.RedundancyChest:
		return "chest"
	case wowthing.RedundancyWaist:
		return "waist"
	case wowthing.RedundancyLegs:
		return "legs"
	case wowthing.RedundancyFeet:
		return "feet"
	case wowthing.RedundancyWrist:
		return "wrist"
	case wowthing.RedundancyHand:
		return "hands"
	case wowthing.RedundancyFinger:
		return "finger"
	case wowthing.RedundancyTrinket:
		return "trinket"
	case wowthing.RedundancyCloak:
		return "back"
	case wowthing.RedundancyTwohand:
		return "main_hand"
	case wowthing.RedundancyMainhandWeapon, wowthing.RedundancyOnehandWeapon, wowthing.RedundancyOnehandSecond:
		return "weapon"
	case wowthing.RedundancyOffhand:
		return "off_hand"
	default:
		return "slot"
	}
}

// findSlotBootstrapPlan checks whether upgrading 1 (single-slot) or 1-2 (dual-slot) lower-track
// fodder items in the same redundancy slot can raise the slot's high-water mark into the overlapping
// item-level range of targetTrack using strictly fewer lower-tier crests than 45->15 vendor up-conversion.
func findSlotBootstrapPlan(
	char wowthing.CharacterProfile,
	item wowthing.GearItem,
	rSlot int,
	targetTrack TrackRule,
	rules SeasonRules,
	slotHighWater map[int]int,
	targetWarbandDisc bool,
) (int, []UpgradeStep) {
	slotHW := slotHighWater[rSlot]

	// Find the immediate lower track (TierOrder == targetTrack.TierOrder - 1) that overlaps targetTrack.
	var lowerTrack *TrackRule
	for i := range rules.Tracks {
		t := &rules.Tracks[i]
		if t.TierOrder == targetTrack.TierOrder-1 && len(t.ItemLevels) > 0 {
			lowerTrack = t
			break
		}
	}
	if lowerTrack == nil {
		return 0, nil
	}
	capIlvl := lowerTrack.ItemLevels[len(lowerTrack.ItemLevels)-1]
	if capIlvl <= slotHW || capIlvl <= item.ItemLevel {
		return 0, nil
	}

	// Calculate how many higher-track crests raising slotHW -> capIlvl saves for this item.
	savedHigherCrests := 0
	maxRank := item.Upgrade.MaxRank
	if len(targetTrack.ItemLevels) > 0 && maxRank > len(targetTrack.ItemLevels) {
		maxRank = len(targetTrack.ItemLevels)
	}
	for rank := item.Upgrade.CurrentRank + 1; rank <= maxRank; rank++ {
		ilvl := rankItemLevel(targetTrack, item.ItemLevel, item.Upgrade.CurrentRank, rank)
		if ilvl > slotHW && ilvl <= capIlvl {
			step := targetTrack.CrestsPerRank
			if targetWarbandDisc && rules.WarbandDiscountPct > 0 {
				step = int(math.Floor(float64(step) * float64(100-rules.WarbandDiscountPct) / 100.0))
			}
			savedHigherCrests += step
		}
	}
	if savedHigherCrests <= 0 {
		return 0, nil
	}

	// Vendor up-conversion cost (in lowerTrack crests) to mint savedHigherCrests of targetTrack.
	vendorLowerCost := 0
	if rules.UpConversionCost > 0 && rules.UpConversionYield > 0 {
		trades := (savedHigherCrests + rules.UpConversionYield - 1) / rules.UpConversionYield
		vendorLowerCost = trades * rules.UpConversionCost
	}

	isDual := rSlot == wowthing.RedundancyFinger ||
		rSlot == wowthing.RedundancyTrinket ||
		(rSlot == wowthing.RedundancyOnehandWeapon && classCanDualWield1H(char.ClassID))
	requiredCount := 1
	if isDual {
		requiredCount = 2
	}

	eqR1 := char.EquippedItems[wowthing.SlotRing1]
	eqR2 := char.EquippedItems[wowthing.SlotRing2]

	// Gather all owned items in this redundancy slot.
	owned := make([]wowthing.GearItem, 0, len(char.EquippedItems)+len(char.BagItems))
	for _, it := range char.EquippedItems {
		if rs, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType); ok && rs == rSlot {
			owned = append(owned, it)
		}
	}
	for _, it := range char.BagItems {
		if rs, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType); ok && rs == rSlot {
			owned = append(owned, it)
		}
	}

	// Count distinct items already at >= capIlvl (respecting Unique-Equipped ItemID rules).
	alreadyCount := 0
	alreadyUniqueIDs := make(map[int]bool)
	for _, it := range owned {
		if it.ItemLevel < capIlvl || it.ItemLevel > MaxValidSeasonItemLevel {
			continue
		}
		if isUniqueSlotItem(rSlot, it, eqR1, eqR2) {
			if alreadyUniqueIDs[it.ItemID] {
				continue
			}
			alreadyUniqueIDs[it.ItemID] = true
		}
		alreadyCount++
	}
	missing := requiredCount - alreadyCount
	if missing <= 0 {
		return 0, nil
	}

	lowerWarbandDisc := HasWarbandDiscount(char, *lowerTrack, slotHighWater)
	maxLowerCrests := MaxAffordableCrestsForTrack(lowerTrack.TrackID, rules, char.Currencies)
	if maxLowerCrests <= 0 {
		return 0, nil
	}

	// Find eligible lower-track fodder items and compute each item's exact upgrade cost to capIlvl.
	checkArmorSubclass := item.ClassID == 4 &&
		rSlot != wowthing.RedundancyNeck &&
		rSlot != wowthing.RedundancyCloak &&
		rSlot != wowthing.RedundancyFinger &&
		rSlot != wowthing.RedundancyTrinket

	type fodderCand struct {
		step     UpgradeStep
		isUnique bool
	}
	cands := make([]fodderCand, 0)
	for _, it := range owned {
		if it.InstanceID == "" || it.InstanceID == item.InstanceID {
			continue
		}
		if checkArmorSubclass && (it.ClassID != item.ClassID || it.SubclassID != item.SubclassID) {
			continue
		}
		if item.ClassID == 2 && it.ClassID != 2 {
			continue
		}
		if it.Upgrade == nil || !it.Upgrade.CurrentSeason || it.Upgrade.TrackID != lowerTrack.TrackID {
			continue
		}
		if it.ItemLevel <= 0 || it.ItemLevel >= capIlvl || it.ItemLevel < lowerTrack.ItemLevels[0]-5 {
			continue
		}
		if it.Upgrade.CurrentRank <= 0 || it.Upgrade.CurrentRank >= it.Upgrade.MaxRank {
			continue
		}
		uniq := isUniqueSlotItem(rSlot, it, eqR1, eqR2)
		if uniq && alreadyUniqueIDs[it.ItemID] {
			continue
		}

		// Compute lowest rank on lowerTrack that reaches >= capIlvl.
		lowerMaxRank := it.Upgrade.MaxRank
		if lowerMaxRank > len(lowerTrack.ItemLevels) {
			lowerMaxRank = len(lowerTrack.ItemLevels)
		}
		cumCrests := 0
		var cumGold int64
		targetRank := 0
		targetIlvl := it.ItemLevel
		for rk := it.Upgrade.CurrentRank + 1; rk <= lowerMaxRank; rk++ {
			ilvl := rankItemLevel(*lowerTrack, it.ItemLevel, it.Upgrade.CurrentRank, rk)
			stepCrest := 0
			if ilvl > slotHW {
				stepCrest = lowerTrack.CrestsPerRank
				if lowerWarbandDisc && rules.WarbandDiscountPct > 0 {
					stepCrest = int(math.Floor(float64(stepCrest) * float64(100-rules.WarbandDiscountPct) / 100.0))
				}
			}
			cumCrests += stepCrest
			cumGold += lowerTrack.GoldPerRank
			if ilvl >= capIlvl {
				targetRank = rk
				targetIlvl = ilvl
				break
			}
		}
		if targetRank == 0 || targetIlvl < capIlvl {
			continue
		}

		cands = append(cands, fodderCand{
			isUnique: uniq,
			step: UpgradeStep{
				InstanceID:    it.InstanceID,
				ItemID:        it.ItemID,
				ItemName:      it.Name,
				SlotName:      bootstrapSlotLabel(rSlot),
				TrackName:     lowerTrack.Name,
				FromRank:      it.Upgrade.CurrentRank,
				ToRank:        targetRank,
				FromItemLevel: it.ItemLevel,
				ToItemLevel:   targetIlvl,
				CrestCurrency: lowerTrack.CrestCurrencyID,
				CrestName:     lowerTrack.CrestName,
				CrestCost:     cumCrests,
				GoldCost:      cumGold,
				IsBootstrap:   true,
			},
		})
	}
	if len(cands) < missing {
		return 0, nil
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].step.CrestCost != cands[j].step.CrestCost {
			return cands[i].step.CrestCost < cands[j].step.CrestCost
		}
		if cands[i].step.GoldCost != cands[j].step.GoldCost {
			return cands[i].step.GoldCost < cands[j].step.GoldCost
		}
		if cands[i].step.FromItemLevel != cands[j].step.FromItemLevel {
			return cands[i].step.FromItemLevel > cands[j].step.FromItemLevel
		}
		return cands[i].step.InstanceID < cands[j].step.InstanceID
	})

	chosen := make([]UpgradeStep, 0, missing)
	usedInst := make(map[string]bool, missing)
	usedUniqueIDs := make(map[int]bool, missing)
	totalCrests := 0
	var totalGold int64
	for _, c := range cands {
		if usedInst[c.step.InstanceID] {
			continue
		}
		if c.isUnique && usedUniqueIDs[c.step.ItemID] {
			continue
		}
		usedInst[c.step.InstanceID] = true
		if c.isUnique {
			usedUniqueIDs[c.step.ItemID] = true
		}
		chosen = append(chosen, c.step)
		totalCrests += c.step.CrestCost
		totalGold += c.step.GoldCost
		if len(chosen) == missing {
			break
		}
	}
	if len(chosen) < missing {
		return 0, nil
	}
	if totalCrests > maxLowerCrests || totalGold > char.Gold {
		return 0, nil
	}
	// Only bootstrap if strictly cheaper in lower-tier crests than 45->15 vendor up-conversion.
	if vendorLowerCost > 0 && totalCrests >= vendorLowerCost {
		return 0, nil
	}
	return capIlvl, chosen
}

// MaxAffordableCrestsForTrack computes the exact upper bound on crests available for a single
// upgrade track assuming all lower-tier crests are converted upward along the track ladder.
func MaxAffordableCrestsForTrack(trackID int, rules SeasonRules, currencies map[int]wowthing.CurrencyBalance) int {
	orderedTracks := append([]TrackRule(nil), rules.Tracks...)
	sort.Slice(orderedTracks, func(i, j int) bool {
		return orderedTracks[i].TierOrder < orderedTracks[j].TierOrder
	})
	carry := 0
	for _, t := range orderedTracks {
		direct := 0
		if cb, ok := currencies[t.CrestCurrencyID]; ok && cb.Quantity > 0 {
			direct = cb.Quantity
		}
		avail := direct + carry
		if t.TrackID == trackID {
			return avail
		}
		if rules.UpConversionCost > 0 && rules.UpConversionYield > 0 {
			carry = (avail / rules.UpConversionCost) * rules.UpConversionYield
		} else {
			carry = 0
		}
	}
	if track, ok := rules.TrackByID(trackID); ok {
		if cb, ok := currencies[track.CrestCurrencyID]; ok && cb.Quantity > 0 {
			return cb.Quantity
		}
	}
	return 0
}

// CheckLoadoutBudget verifies whether a full loadout of UpgradedItems fits simultaneously within
// available character gold and crest balances, allowing lower->higher crest up-conversion in ModeAllCurrency.
func CheckLoadoutBudget(
	loadout map[int]UpgradedItem,
	mode Mode,
	rules SeasonRules,
	availGold int64,
	currencies map[int]wowthing.CurrencyBalance,
) BudgetSummary {
	return CheckLoadoutBudgetWithCatalyst(loadout, mode, rules, availGold, currencies, 0)
}

// CheckLoadoutBudgetWithCatalyst verifies gold, shared crest, and Matrix Catalyst charge budgets simultaneously.
func CheckLoadoutBudgetWithCatalyst(
	loadout map[int]UpgradedItem,
	mode Mode,
	rules SeasonRules,
	availGold int64,
	currencies map[int]wowthing.CurrencyBalance,
	maxCatalystCharges int,
) BudgetSummary {
	summary := BudgetSummary{
		Affordable:  true,
		CrestsSpent: make(map[int]int),
	}

	// Required crests by currency ID, total gold, and Catalyst charges.
	requiredByCurrency := make(map[int]int)
	var totalGold int64
	catalystUsed := 0

	slots := make([]int, 0, len(loadout))
	for s := range loadout {
		slots = append(slots, s)
	}
	sort.Ints(slots)

	// Collect bootstrap fodder steps across the loadout, deduplicated by InstanceID.
	// If a bootstrap item is itself equipped in the loadout:
	// - at >= bs.ToItemLevel: its own equipped upgrade already unlocks the high-water mark (no duplicate charge)
	// - at < bs.ToItemLevel: inconsistent state (cannot upgrade an equipped item higher than simulated), reject.
	equippedTargetIlvl := make(map[string]int, len(loadout))
	for _, u := range loadout {
		if u.BaseItem.InstanceID != "" {
			equippedTargetIlvl[u.BaseItem.InstanceID] = u.TargetItemLvl
		}
	}
	bootByInst := make(map[string]UpgradeStep)
	bootOrder := make([]string, 0)
	for _, slot := range slots {
		u := loadout[slot]
		for _, bs := range u.BootstrapSteps {
			if mode == ModeExisting || mode == ModeGoldOnly {
				summary.Affordable = false
				return summary
			}
			if eqIlvl, isEquipped := equippedTargetIlvl[bs.InstanceID]; isEquipped {
				if eqIlvl < bs.ToItemLevel {
					summary.Affordable = false
					return summary
				}
				continue
			}
			if prev, exists := bootByInst[bs.InstanceID]; !exists {
				bootByInst[bs.InstanceID] = bs
				bootOrder = append(bootOrder, bs.InstanceID)
			} else if bs.ToItemLevel > prev.ToItemLevel {
				bootByInst[bs.InstanceID] = bs
			}
		}
	}

	// Prepend bag bootstrap fodder steps first so the Upgrade Shopping List shows execution order.
	for _, instID := range bootOrder {
		bs := bootByInst[instID]
		totalGold += bs.GoldCost
		if bs.CrestCost > 0 {
			requiredByCurrency[bs.CrestCurrency] += bs.CrestCost
		}
		summary.Steps = append(summary.Steps, bs)
	}

	for _, slot := range slots {
		u := loadout[slot]
		if u.Catalyzed {
			catalystUsed++
			trackName := ""
			if u.BaseItem.Upgrade != nil {
				trackName = u.BaseItem.Upgrade.TrackName
			}
			summary.CatalystSteps = append(summary.CatalystSteps, CatalystStep{
				InstanceID:   u.BaseItem.InstanceID,
				SlotName:     wowthing.SlotName(slot),
				FromItemID:   u.BaseItem.ItemID,
				FromItemName: u.BaseItem.Name,
				ToItemID:     u.EffectiveItemID(),
				ToItemName:   u.EffectiveItemName(),
				TrackName:    trackName,
				ItemLevel:    u.TargetItemLvl,
			})
		}
		if u.BaseItem.Upgrade == nil || u.TargetRank <= u.BaseItem.Upgrade.CurrentRank {
			continue
		}
		totalGold += u.GoldCost
		if u.CrestCost > 0 {
			requiredByCurrency[u.CrestCurrency] += u.CrestCost
		}
		summary.Steps = append(summary.Steps, UpgradeStep{
			InstanceID:    u.BaseItem.InstanceID,
			ItemID:        u.EffectiveItemID(),
			ItemName:      u.EffectiveItemName(),
			SlotName:      wowthing.SlotName(slot),
			TrackName:     u.BaseItem.Upgrade.TrackName,
			FromRank:      u.BaseItem.Upgrade.CurrentRank,
			ToRank:        u.TargetRank,
			FromItemLevel: u.BaseItem.ItemLevel,
			ToItemLevel:   u.TargetItemLvl,
			CrestCurrency: u.CrestCurrency,
			CrestName:     u.CrestName,
			CrestCost:     u.CrestCost,
			GoldCost:      u.GoldCost,
		})
	}

	summary.CatalystChargesSpent = catalystUsed
	if catalystUsed > maxCatalystCharges {
		summary.Affordable = false
		return summary
	}

	summary.TotalGoldCost = totalGold
	if totalGold > availGold {
		summary.Affordable = false
		return summary
	}

	if mode == ModeExisting || mode == ModeGoldOnly {
		for _, needed := range requiredByCurrency {
			if needed > 0 {
				summary.Affordable = false
				return summary
			}
		}
		return summary
	}

	// ModeAllCurrency: solve shared crest budget across tiers with bottom-up up-conversion.
	orderedTracks := append([]TrackRule(nil), rules.Tracks...)
	sort.Slice(orderedTracks, func(i, j int) bool {
		return orderedTracks[i].TierOrder < orderedTracks[j].TierOrder
	})

	bal := make(map[int]int, len(orderedTracks))
	for _, t := range orderedTracks {
		if cb, ok := currencies[t.CrestCurrencyID]; ok {
			bal[t.CrestCurrencyID] = cb.Quantity
		}
	}

	// First satisfy each tier directly from its own balance; record deficits.
	deficit := make(map[int]int, len(orderedTracks))
	for _, t := range orderedTracks {
		req := requiredByCurrency[t.CrestCurrencyID]
		if req == 0 {
			continue
		}
		if bal[t.CrestCurrencyID] >= req {
			bal[t.CrestCurrencyID] -= req
			summary.CrestsSpent[t.CrestCurrencyID] += req
		} else {
			used := bal[t.CrestCurrencyID]
			bal[t.CrestCurrencyID] = 0
			summary.CrestsSpent[t.CrestCurrencyID] += used
			deficit[t.CrestCurrencyID] = req - used
		}
	}

	// Now resolve deficits top-down (highest tier first) by converting surplus lower-tier crests upward.
	convCost := rules.UpConversionCost
	convYield := rules.UpConversionYield
	if convCost <= 0 || convYield <= 0 {
		for _, d := range deficit {
			if d > 0 {
				summary.Affordable = false
				return summary
			}
		}
		return summary
	}

	for idx := len(orderedTracks) - 1; idx >= 0; idx-- {
		target := orderedTracks[idx]
		need := deficit[target.CrestCurrencyID]
		if need <= 0 {
			continue
		}
		if idx == 0 {
			// Lowest tier cannot be minted from anything lower.
			summary.Affordable = false
			return summary
		}

		// Number of trades needed from tier (idx - 1) -> tier idx.
		trades := (need + convYield - 1) / convYield
		lowerNeeded := trades * convCost
		lower := orderedTracks[idx-1]

		if bal[lower.CrestCurrencyID] >= lowerNeeded {
			bal[lower.CrestCurrencyID] -= lowerNeeded
			summary.CrestsSpent[lower.CrestCurrencyID] += lowerNeeded
		} else {
			// Use whatever lower tier has, and cascade the remaining need to lower tier's deficit.
			used := bal[lower.CrestCurrencyID]
			bal[lower.CrestCurrencyID] = 0
			summary.CrestsSpent[lower.CrestCurrencyID] += used
			deficit[lower.CrestCurrencyID] += lowerNeeded - used
		}

		// Surplus minted higher crests stay in target balance (unused remainder).
		bal[target.CrestCurrencyID] += trades*convYield - need
		deficit[target.CrestCurrencyID] = 0

		summary.Conversions = append(summary.Conversions, CrestConversion{
			FromCurrencyID: lower.CrestCurrencyID,
			FromName:       lower.CrestName,
			FromSpent:      lowerNeeded,
			ToCurrencyID:   target.CrestCurrencyID,
			ToName:         target.CrestName,
			ToReceived:     trades * convYield,
		})
	}

	// Final check: any remaining deficit means unaffordable.
	for _, d := range deficit {
		if d > 0 {
			summary.Affordable = false
			return summary
		}
	}

	// Reverse conversions so they display bottom-up in execution order (e.g. Adventurer->Veteran then Veteran->Champion).
	for i, j := 0, len(summary.Conversions)-1; i < j; i, j = i+1, j-1 {
		summary.Conversions[i], summary.Conversions[j] = summary.Conversions[j], summary.Conversions[i]
	}

	return summary
}

func rankItemLevel(track TrackRule, currentIlvl, currentRank, targetRank int) int {
	if targetRank >= 1 && targetRank <= len(track.ItemLevels) {
		return track.ItemLevels[targetRank-1]
	}
	// Fallback +3.33 ilvl per rank if item level table doesn't cover rank.
	return currentIlvl + (targetRank-currentRank)*3
}

func replaceUpgradeBonusID(bonusIDs []int, upg *wowthing.UpgradeInfo, targetRank int) []int {
	out := make([]int, len(bonusIDs))
	copy(out, bonusIDs)
	if upg == nil || targetRank < 1 || targetRank > len(upg.TrackBonusIDs) {
		return out
	}
	newBonusID := upg.TrackBonusIDs[targetRank-1]
	replaced := false
	for i, b := range out {
		if b == upg.BonusID {
			out[i] = newBonusID
			replaced = true
			break
		}
	}
	if !replaced {
		out = append(out, newBonusID)
	}
	return out
}

