package upgrades

import (
	"math"
	"sort"
	"strings"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// TierAppearanceOptions restricts crest spending in ModeAllCurrency to non-crafted seasonal armor
// pieces in the 9 tier-appearance slots on the configured upgrade track(s) until all 9 armor slots
// have reached max rank (6/6) on the selected track(s). Free (0-crest / gold-only) upgrades remain
// allowed everywhere, and leftover crests unlock for all other slots/tracks once all 9 armor slots
// are maxed.
// When CatalyzeForAppearances is true, remaining Matrix Catalyst charges may also convert eligible
// armor pieces in any of the 9 tier-appearance slots strictly secondary to completing the 4-piece bonus.
type TierAppearanceOptions struct {
	Enabled                bool     `json:"enabled"`
	Tracks                 []string `json:"tracks,omitempty"` // Canonical names: Adventurer, Veteran, Champion, Hero, Myth (default: ["Hero"])
	CatalyzeForAppearances bool     `json:"catalyzeForAppearances,omitempty"`
}

// TierAppearanceSlots lists all 9 visible armor InventorySlots that contribute class tier appearances.
var TierAppearanceSlots = []int{
	wowthing.SlotHead,
	wowthing.SlotShoulders,
	wowthing.SlotBack,
	wowthing.SlotChest,
	wowthing.SlotWrist,
	wowthing.SlotHands,
	wowthing.SlotWaist,
	wowthing.SlotLegs,
	wowthing.SlotFeet,
}

var canonicalTrackOrder = []string{"Adventurer", "Veteran", "Champion", "Hero", "Myth"}

// Sanitize returns a normalized copy of TierAppearanceOptions with canonical track names
// ordered from lowest to highest track. Defaults to ["Hero"] when no valid tracks are specified.
func (o TierAppearanceOptions) Sanitize() TierAppearanceOptions {
	out := TierAppearanceOptions{
		Enabled:                o.Enabled,
		CatalyzeForAppearances: o.Enabled && o.CatalyzeForAppearances,
	}
	seen := make(map[string]bool, len(o.Tracks))
	for _, raw := range o.Tracks {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "adventurer":
			seen["Adventurer"] = true
		case "veteran":
			seen["Veteran"] = true
		case "champion":
			seen["Champion"] = true
		case "hero":
			seen["Hero"] = true
		case "myth":
			seen["Myth"] = true
		}
	}
	if len(seen) == 0 {
		out.Tracks = []string{"Hero"}
		return out
	}
	out.Tracks = make([]string, 0, len(seen))
	for _, name := range canonicalTrackOrder {
		if seen[name] {
			out.Tracks = append(out.Tracks, name)
		}
	}
	return out
}

// IsTierAppearanceSlot reports whether slot is one of the 9 armor slots that grant tier appearances.
func IsTierAppearanceSlot(slot int) bool {
	switch slot {
	case wowthing.SlotHead,
		wowthing.SlotShoulders,
		wowthing.SlotBack,
		wowthing.SlotChest,
		wowthing.SlotWrist,
		wowthing.SlotHands,
		wowthing.SlotWaist,
		wowthing.SlotLegs,
		wowthing.SlotFeet:
		return true
	default:
		return false
	}
}

// TierAppearanceSlotForInventoryType maps an item InventoryType to one of the 9 tier-appearance
// armor slots, or 0 if the item is not in a tier-appearance armor slot.
func TierAppearanceSlotForInventoryType(invType int) int {
	switch invType {
	case wowthing.InvHead:
		return wowthing.SlotHead
	case wowthing.InvShoulders:
		return wowthing.SlotShoulders
	case wowthing.InvBack:
		return wowthing.SlotBack
	case wowthing.InvChest, wowthing.InvChest2:
		return wowthing.SlotChest
	case wowthing.InvWrist:
		return wowthing.SlotWrist
	case wowthing.InvHands:
		return wowthing.SlotHands
	case wowthing.InvWaist:
		return wowthing.SlotWaist
	case wowthing.InvLegs:
		return wowthing.SlotLegs
	case wowthing.InvFeet:
		return wowthing.SlotFeet
	default:
		return 0
	}
}

// RedundancySlotForTierAppearanceSlot maps one of the 9 tier-appearance InventorySlots
// to its corresponding ItemRedundancySlot for high-water mark lookups.
func RedundancySlotForTierAppearanceSlot(slot int) (int, bool) {
	switch slot {
	case wowthing.SlotHead:
		return wowthing.RedundancyHead, true
	case wowthing.SlotShoulders:
		return wowthing.RedundancyShoulder, true
	case wowthing.SlotBack:
		return wowthing.RedundancyCloak, true
	case wowthing.SlotChest:
		return wowthing.RedundancyChest, true
	case wowthing.SlotWrist:
		return wowthing.RedundancyWrist, true
	case wowthing.SlotHands:
		return wowthing.RedundancyHand, true
	case wowthing.SlotWaist:
		return wowthing.RedundancyWaist, true
	case wowthing.SlotLegs:
		return wowthing.RedundancyLegs, true
	case wowthing.SlotFeet:
		return wowthing.RedundancyFeet, true
	default:
		return -1, false
	}
}

func isEligibleTierAppearanceBaseItem(item wowthing.GearItem, rules SeasonRules) (TrackRule, int, bool) {
	slot := TierAppearanceSlotForInventoryType(item.InventoryType)
	if slot == 0 {
		return TrackRule{}, 0, false
	}
	// Crafted and embellished items do not grant seasonal tier appearances.
	if item.CraftedQuality > 0 || len(item.CraftedStats) > 0 || item.IsEmbellished {
		return TrackRule{}, 0, false
	}
	if item.Upgrade == nil || !item.Upgrade.CurrentSeason {
		return TrackRule{}, 0, false
	}
	track, ok := rules.TrackByID(item.Upgrade.TrackID)
	if !ok {
		return TrackRule{}, 0, false
	}
	// Guard against prior-season items whose ilvl falls below the active season track floor.
	if len(track.ItemLevels) > 0 && item.ItemLevel > 0 && item.ItemLevel < track.ItemLevels[0]-5 {
		return TrackRule{}, 0, false
	}
	return track, slot, true
}

func effectiveMaxRankForTrack(item wowthing.GearItem, track TrackRule) int {
	maxRank := 0
	if item.Upgrade != nil {
		maxRank = item.Upgrade.MaxRank
	}
	if len(track.ItemLevels) > 0 && (maxRank <= 0 || maxRank > len(track.ItemLevels)) {
		maxRank = len(track.ItemLevels)
	}
	return maxRank
}

// TierAppearancePlan precomputes per-slot tier-appearance satisfaction and eligibility
// for a character under the active SeasonRules and TierAppearanceOptions.
type TierAppearancePlan struct {
	Active              bool
	Options             TierAppearanceOptions
	SelectedTrackOrders map[int]bool // TrackRule.TierOrder -> true
	RequiredMaxOrder    int          // Highest selected TierOrder (e.g. 4 for Hero)
	RequiredMaxIlvl     int          // Max rank (6/6) ilvl for RequiredMaxOrder (e.g. 321 for Hero)
	SlotSatisfiedBase   map[int]bool // 9 armor slots already satisfied at baseline
	UnsatisfiedSlots    map[int]bool // Subset of the 9 armor slots not yet satisfied at baseline
	CanEverSatisfyAll   bool         // True iff every UnsatisfiedSlot has at least one viable item able to satisfy it
}

// BuildTierAppearancePlan computes the character's current progress across all 9 tier-appearance
// armor slots for the configured track(s). Only active when mode == ModeAllCurrency and opts.Enabled.
func BuildTierAppearancePlan(
	char wowthing.CharacterProfile,
	mode Mode,
	rules SeasonRules,
	slotHighWater map[int]int,
	excludedInstanceIDs map[string]bool,
	opts TierAppearanceOptions,
	allowBagItem func(wowthing.GearItem) bool,
) TierAppearancePlan {
	s := opts.Sanitize()
	if mode != ModeAllCurrency || !s.Enabled {
		return TierAppearancePlan{Options: s}
	}

	selectedNames := make(map[string]bool, len(s.Tracks))
	for _, name := range s.Tracks {
		selectedNames[strings.ToLower(name)] = true
	}

	selectedOrders := make(map[int]bool, len(s.Tracks))
	reqMaxOrder := 0
	reqMaxIlvl := 0
	for _, tr := range rules.Tracks {
		if !selectedNames[strings.ToLower(tr.Name)] {
			continue
		}
		selectedOrders[tr.TierOrder] = true
		if tr.TierOrder > reqMaxOrder {
			reqMaxOrder = tr.TierOrder
			if len(tr.ItemLevels) > 0 {
				reqMaxIlvl = tr.ItemLevels[len(tr.ItemLevels)-1]
			}
		}
	}
	if len(selectedOrders) == 0 || reqMaxOrder == 0 {
		return TierAppearancePlan{Options: s}
	}

	plan := TierAppearancePlan{
		Active:              true,
		Options:             s,
		SelectedTrackOrders: selectedOrders,
		RequiredMaxOrder:    reqMaxOrder,
		RequiredMaxIlvl:     reqMaxIlvl,
		SlotSatisfiedBase:   make(map[int]bool, len(TierAppearanceSlots)),
		UnsatisfiedSlots:    make(map[int]bool, len(TierAppearanceSlots)),
	}

	// Scan equipped + non-excluded bag items to see which of the 9 armor slots are already satisfied
	// at baseline and which unsatisfied slots even own an item capable of reaching RequiredMaxOrder 6/6
	// (or a strictly higher track).
	slotCanReachMax := make(map[int]bool, len(TierAppearanceSlots))
	inspectItem := func(it wowthing.GearItem) {
		track, slot, ok := isEligibleTierAppearanceBaseItem(it, rules)
		if !ok {
			return
		}
		if track.TierOrder > reqMaxOrder {
			plan.SlotSatisfiedBase[slot] = true
			slotCanReachMax[slot] = true
			return
		}
		if track.TierOrder == reqMaxOrder {
			slotCanReachMax[slot] = true
			maxRank := effectiveMaxRankForTrack(it, track)
			if maxRank > 0 && it.Upgrade.CurrentRank >= maxRank {
				plan.SlotSatisfiedBase[slot] = true
			}
		}
	}

	for _, it := range char.EquippedItems {
		if it.ItemID > 0 {
			inspectItem(it)
		}
	}
	for _, it := range char.BagItems {
		if it.ItemID <= 0 || excludedInstanceIDs[it.InstanceID] {
			continue
		}
		if allowBagItem != nil && !allowBagItem(it) {
			continue
		}
		inspectItem(it)
	}

	// Also mark slots whose high-water mark has already reached reqMaxIlvl (e.g. 321 for Hero 6/6,
	// allowing characters wearing BiS crafted embellishments after unlocking 321+ to still count as maxed).
	for _, slot := range TierAppearanceSlots {
		if plan.SlotSatisfiedBase[slot] {
			continue
		}
		if rSlot, ok := RedundancySlotForTierAppearanceSlot(slot); ok && reqMaxIlvl > 0 && slotHighWater[rSlot] >= reqMaxIlvl {
			plan.SlotSatisfiedBase[slot] = true
		}
	}

	canSatisfyAll := true
	for _, slot := range TierAppearanceSlots {
		if plan.SlotSatisfiedBase[slot] {
			continue
		}
		plan.UnsatisfiedSlots[slot] = true
		if !slotCanReachMax[slot] {
			canSatisfyAll = false
		}
	}
	plan.CanEverSatisfyAll = canSatisfyAll
	return plan
}

// IsTargetItem reports whether item is an eligible tier-appearance armor piece on one of the
// configured tracks (and thus allowed to spend upgrade crests before all 9 armor slots are maxed).
func (p TierAppearancePlan) IsTargetItem(item wowthing.GearItem, rules SeasonRules) bool {
	if !p.Active {
		return false
	}
	track, _, ok := isEligibleTierAppearanceBaseItem(item, rules)
	if !ok {
		return false
	}
	return p.SelectedTrackOrders[track.TierOrder]
}

// ChoiceSatisfiesSlot reports whether equipping upgraded item u in one of the 9 tier-appearance
// armor slots satisfies that slot's max-rank (6/6) requirement for p.RequiredMaxOrder
// (either directly via u, or via an IsAppearance bag bootstrap step upgrading a Hero/target-track
// piece in that slot to 6/6).
func (p TierAppearancePlan) ChoiceSatisfiesSlot(slot int, u UpgradedItem, rules SeasonRules) bool {
	if !p.Active || !IsTierAppearanceSlot(slot) {
		return true
	}
	for _, bs := range u.BootstrapSteps {
		if bs.IsAppearance && p.RequiredMaxIlvl > 0 && bs.ToItemLevel >= p.RequiredMaxIlvl {
			return true
		}
	}
	track, itemSlot, ok := isEligibleTierAppearanceBaseItem(u.BaseItem, rules)
	if !ok || itemSlot != slot {
		return false
	}
	if track.TierOrder > p.RequiredMaxOrder {
		return true
	}
	if track.TierOrder == p.RequiredMaxOrder {
		maxRank := effectiveMaxRankForTrack(u.BaseItem, track)
		return maxRank > 0 && u.TargetRank >= maxRank
	}
	return false
}

// HasAppearanceBootstrap reports whether u includes a slot-level tier-appearance bag upgrade step.
func (u UpgradedItem) HasAppearanceBootstrap() bool {
	for _, bs := range u.BootstrapSteps {
		if bs.IsAppearance {
			return true
		}
	}
	return false
}

// TierAppearanceSlotBootstrapVariants generates slot-level appearance upgrade variants for item in
// one of the 9 tier-appearance armor slots when TierAppearancePlan is active:
//   - Upgrades an alternate eligible target-track piece (e.g. a dropped S2 tier piece or bag Hero
//     piece like Miststalker's Cinch) in the same slot to 6/6 (321) for the tier appearance & slot
//     high-water mark, allowing item itself (e.g. a better-simming non-tier Hero off-piece, a
//     Champion+Socket belt, or a crafted piece) to upgrade gold-only (0 Hero crests) and be equipped.
//   - When item itself is an immediate lower-track piece (e.g. Champion belt 292->308), also emits
//     the Hero-crest-saving order: upgrade equipped Champion to 6/6 (10 Champion crests) FIRST, then
//     upgrade the bag Hero piece to 6/6 (40 Hero crests instead of 50).
func TierAppearanceSlotBootstrapVariants(
	char wowthing.CharacterProfile,
	item wowthing.GearItem,
	rules SeasonRules,
	slotHighWater map[int]int,
	excludedInstanceIDs map[string]bool,
	plan TierAppearancePlan,
	allowBagItem func(wowthing.GearItem) bool,
) []UpgradedItem {
	if !plan.Active {
		return nil
	}
	slot := TierAppearanceSlotForInventoryType(item.InventoryType)
	if slot == 0 {
		return nil
	}
	// If the item itself is already a current-season Catalyst/tier piece on the top selected track,
	// upgrading it directly already unlocks the appearance with 0 Catalyst charges.
	itemTrack, _, itemEligible := isEligibleTierAppearanceBaseItem(item, rules)
	if itemEligible && itemTrack.TierOrder >= plan.RequiredMaxOrder && IsCatalystResultItem(item.ItemID) {
		return nil
	}

	rSlot, hasRSlot := wowthing.RedundancySlotForInventoryType(item.InventoryType)
	if !hasRSlot {
		return nil
	}
	slotHW := slotHighWater[rSlot]

	// Find the best alternate target-track piece in the same slot (preferring already-tier/catalyzed
	// pieces first so 0 Catalyst charges are needed, then highest current rank).
	type altAppCand struct {
		item       wowthing.GearItem
		track      TrackRule
		maxRank    int
		maxIlvl    int
		isCatItem  bool
	}
	var bestAlt *altAppCand
	consider := func(cand wowthing.GearItem) {
		if cand.ItemID <= 0 || cand.InstanceID == item.InstanceID {
			return
		}
		tr, cSlot, ok := isEligibleTierAppearanceBaseItem(cand, rules)
		if !ok || cSlot != slot || tr.TierOrder != plan.RequiredMaxOrder {
			return
		}
		maxRank := effectiveMaxRankForTrack(cand, tr)
		if maxRank <= 0 || cand.Upgrade.CurrentRank >= maxRank {
			return
		}
		maxIlvl := rankItemLevel(tr, cand.ItemLevel, cand.Upgrade.CurrentRank, maxRank)
		if maxIlvl <= 0 {
			return
		}
		// If item itself is already a target-track piece, only bootstrap via an alternate piece if
		// the alternate is already a Catalyst/tier appearance piece (saving a Catalyst charge).
		if itemEligible && itemTrack.TierOrder >= plan.RequiredMaxOrder && !IsCatalystResultItem(cand.ItemID) {
			return
		}
		isCat := IsCatalystResultItem(cand.ItemID)
		if bestAlt == nil ||
			(isCat && !bestAlt.isCatItem) ||
			(isCat == bestAlt.isCatItem && cand.Upgrade.CurrentRank > bestAlt.item.Upgrade.CurrentRank) ||
			(isCat == bestAlt.isCatItem && cand.Upgrade.CurrentRank == bestAlt.item.Upgrade.CurrentRank && cand.InstanceID < bestAlt.item.InstanceID) {
			bestAlt = &altAppCand{
				item:      cand,
				track:     tr,
				maxRank:   maxRank,
				maxIlvl:   maxIlvl,
				isCatItem: isCat,
			}
		}
	}
	for _, eq := range char.EquippedItems {
		consider(eq)
	}
	for _, bg := range char.BagItems {
		if excludedInstanceIDs[bg.InstanceID] {
			continue
		}
		if allowBagItem != nil && !allowBagItem(bg) {
			continue
		}
		consider(bg)
	}
	if bestAlt == nil {
		return nil
	}

	app := *bestAlt
	appWarband := HasWarbandDiscount(char, app.track, slotHighWater)
	maxAppCrests := MaxAffordableCrestsForTrackForChar(char, app.track.TrackID, rules, slotHighWater)

	calcUpgradeCost := func(it wowthing.GearItem, tr TrackRule, toRank, effectiveHW int, warband bool) (int, int64, int) {
		crests := 0
		var gold int64
		targetIlvl := it.ItemLevel
		if it.Upgrade == nil || toRank <= it.Upgrade.CurrentRank {
			return 0, 0, targetIlvl
		}
		for r := it.Upgrade.CurrentRank + 1; r <= toRank; r++ {
			ilvl := rankItemLevel(tr, it.ItemLevel, it.Upgrade.CurrentRank, r)
			if ilvl > effectiveHW {
				step := tr.CrestsPerRank
				if warband && rules.WarbandDiscountPct > 0 {
					step = int(math.Floor(float64(step) * float64(100-rules.WarbandDiscountPct) / 100.0))
				}
				crests += step
			}
			gold += tr.GoldPerRank
			targetIlvl = ilvl
		}
		return crests, gold, targetIlvl
	}

	// Determine what rank/ilvl the equipped item itself can reach for 0 crests once app raises HW -> app.maxIlvl.
	itemTargetRank := 0
	itemTargetIlvl := item.ItemLevel
	var itemGoldZeroCrest int64
	itemTargetBonus := append([]int(nil), item.BonusIDs...)
	var itemTrackRule TrackRule
	hasItemTrack := false
	if item.Upgrade != nil && item.Upgrade.CurrentSeason {
		if tr, ok := rules.TrackByID(item.Upgrade.TrackID); ok {
			hasItemTrack = true
			itemTrackRule = tr
			maxR := effectiveMaxRankForTrack(item, tr)
			itemTargetRank = item.Upgrade.CurrentRank
			for r := item.Upgrade.CurrentRank + 1; r <= maxR; r++ {
				ilvl := rankItemLevel(tr, item.ItemLevel, item.Upgrade.CurrentRank, r)
				if ilvl > app.maxIlvl {
					break
				}
				itemTargetRank = r
				itemTargetIlvl = ilvl
				itemGoldZeroCrest += tr.GoldPerRank
			}
			if itemTargetRank > item.Upgrade.CurrentRank {
				itemTargetBonus = replaceUpgradeBonusID(item.BonusIDs, item.Upgrade, itemTargetRank)
			}
		}
	}

	var out []UpgradedItem

	// Path A: Upgrade bag/alt appearance piece directly (slotHW -> app.maxIlvl), then upgrade equipped item gold-only (0 crests).
	appDirectCrests, appDirectGold, _ := calcUpgradeCost(app.item, app.track, app.maxRank, slotHW, appWarband)
	if appDirectCrests <= maxAppCrests && char.Gold >= appDirectGold+itemGoldZeroCrest {
		appStep := UpgradeStep{
			InstanceID:    app.item.InstanceID,
			ItemID:        app.item.ItemID,
			ItemName:      app.item.Name,
			SlotName:      wowthing.SlotName(slot),
			TrackName:     app.track.Name,
			FromRank:      app.item.Upgrade.CurrentRank,
			ToRank:        app.maxRank,
			FromItemLevel: app.item.ItemLevel,
			ToItemLevel:   app.maxIlvl,
			CrestCurrency: app.track.CrestCurrencyID,
			CrestName:     app.track.CrestName,
			CrestCost:     appDirectCrests,
			GoldCost:      appDirectGold,
			IsBootstrap:   true,
			IsAppearance:  true,
		}
		out = append(out, UpgradedItem{
			BaseItem:       item,
			TargetRank:     itemTargetRank,
			TargetItemLvl:  itemTargetIlvl,
			TargetBonusIDs: itemTargetBonus,
			CrestCurrency:  itemTrackRule.CrestCurrencyID,
			CrestName:      itemTrackRule.CrestName,
			CrestCost:      0,
			GoldCost:       itemGoldZeroCrest,
			BootstrapSteps: []UpgradeStep{appStep},
		})
	}

	// Path B: Lower-track fodder bootstrap for appItem (e.g. Champion 6/6 -> 308 saves 10 Hero crests on Hero appItem):
	//   - If item itself is the Champion piece (e.g. equipped Preyhunter's Sleek Belt 292->308),
	//     upgrade equipped Champion item FIRST (10 Champion crests), then upgrade bag Hero item (40 Hero crests)!
	//   - Otherwise, prepend the Champion bag fodder step before the bag Hero appearance step.
	if bootIlvl, bootSteps := findSlotBootstrapPlan(char, app.item, rSlot, app.track, rules, slotHighWater, appWarband); bootIlvl > slotHW && len(bootSteps) > 0 {
		appBootCrests, appBootGold, _ := calcUpgradeCost(app.item, app.track, app.maxRank, bootIlvl, appWarband)
		if appBootCrests < appDirectCrests && appBootCrests <= maxAppCrests {
			appBootStep := UpgradeStep{
				InstanceID:    app.item.InstanceID,
				ItemID:        app.item.ItemID,
				ItemName:      app.item.Name,
				SlotName:      wowthing.SlotName(slot),
				TrackName:     app.track.Name,
				FromRank:      app.item.Upgrade.CurrentRank,
				ToRank:        app.maxRank,
				FromItemLevel: app.item.ItemLevel,
				ToItemLevel:   app.maxIlvl,
				CrestCurrency: app.track.CrestCurrencyID,
				CrestName:     app.track.CrestName,
				CrestCost:     appBootCrests,
				GoldCost:      appBootGold,
				IsBootstrap:   true,
				IsAppearance:  true,
			}

			// Check if item itself IS the lower-track piece bootstrapping appItem (e.g. equipped Champion belt!).
			if hasItemTrack && itemTrackRule.TierOrder == app.track.TierOrder-1 && len(bootSteps) == 1 && bootSteps[0].InstanceID == item.InstanceID {
				itemWarband := HasWarbandDiscount(char, itemTrackRule, slotHighWater)
				itemBootCrests, itemBootGold, _ := calcUpgradeCost(item, itemTrackRule, itemTargetRank, slotHW, itemWarband)
				maxLowerCrests := MaxAffordableCrestsForTrackForChar(char, itemTrackRule.TrackID, rules, slotHighWater)
				if itemBootCrests <= maxLowerCrests && char.Gold >= itemBootGold+appBootGold {
					out = append(out, UpgradedItem{
						BaseItem:       item,
						TargetRank:     itemTargetRank,
						TargetItemLvl:  itemTargetIlvl,
						TargetBonusIDs: itemTargetBonus,
						CrestCurrency:  itemTrackRule.CrestCurrencyID,
						CrestName:      itemTrackRule.CrestName,
						CrestCost:      itemBootCrests,
						GoldCost:       itemBootGold,
						WarbandDisc:    itemWarband && itemBootCrests > 0,
						BootstrapSteps: []UpgradeStep{appBootStep},
					})
				}
			} else {
				var fodderGold int64
				for _, bs := range bootSteps {
					fodderGold += bs.GoldCost
				}
				if char.Gold >= fodderGold+appBootGold+itemGoldZeroCrest {
					combined := make([]UpgradeStep, 0, len(bootSteps)+1)
					combined = append(combined, bootSteps...)
					combined = append(combined, appBootStep)
					out = append(out, UpgradedItem{
						BaseItem:       item,
						TargetRank:     itemTargetRank,
						TargetItemLvl:  itemTargetIlvl,
						TargetBonusIDs: itemTargetBonus,
						CrestCurrency:  itemTrackRule.CrestCurrencyID,
						CrestName:      itemTrackRule.CrestName,
						CrestCost:      0,
						GoldCost:       itemGoldZeroCrest,
						BootstrapSteps: combined,
					})
				}
			}
		}
	}

	return out
}

// IsUnmaxedTargetChoice reports whether u is a target-track tier-appearance item that has NOT
// reached max rank (6/6).
func (p TierAppearancePlan) IsUnmaxedTargetChoice(u UpgradedItem, rules SeasonRules) bool {
	if !p.Active {
		return false
	}
	track, _, ok := isEligibleTierAppearanceBaseItem(u.BaseItem, rules)
	if !ok || !p.SelectedTrackOrders[track.TierOrder] {
		return false
	}
	maxRank := effectiveMaxRankForTrack(u.BaseItem, track)
	return maxRank > 0 && u.TargetRank < maxRank
}

// appearanceDifficultyTier maps a Midnight S2 seasonal item level to its transmog appearance tier:
// 1=LFR (279-289), 2=Normal (292-302), 3=Heroic (305-315), 4=Mythic (318+).
func appearanceDifficultyTier(ilvl int) int {
	switch {
	case ilvl >= 318:
		return 4
	case ilvl >= 305:
		return 3
	case ilvl >= 292:
		return 2
	case ilvl >= 279:
		return 1
	default:
		return 0
	}
}

// ApplyAppearanceCatalyst spends leftover Matrix Catalyst charges on eligible non-catalyzed armor
// pieces across all 9 tier-appearance slots strictly AFTER the loadout has achieved 4-piece class
// tier set bonus. Because Midnight S2 Matrix Catalyst preserves exact secondary stats and sockets
// via redirected_base_stats, catalyzing non-set slots or a 5th tier slot never changes DPS/HPS.
// Skips any slot where the character already owns a catalyzed/tier piece covering the same (or higher)
// transmog appearance tier (e.g., already owning a 321 Ritual Drape when swapping to an off-piece cloak).
// Returns the updated slot map, updated BudgetSummary, and whether any appearance conversions were applied.
func ApplyAppearanceCatalyst(
	char wowthing.CharacterProfile,
	loadout map[int]UpgradedItem,
	mode Mode,
	rules SeasonRules,
	catalystOpts CatalystOptions,
	tierAppOpts TierAppearanceOptions,
) (map[int]UpgradedItem, BudgetSummary, bool) {
	s := tierAppOpts.Sanitize()
	if !s.Enabled || !s.CatalyzeForAppearances {
		return loadout, BudgetSummary{}, false
	}

	// Strictly secondary to 4-piece class tier set bonus: never spend charges on appearance-only
	// conversions while the loadout has fewer than 4 tier set pieces.
	tierSetCount := 0
	for _, slot := range TierSlots {
		if u, ok := loadout[slot]; ok && (u.Catalyzed || IsTierSetItem(u.EffectiveItemID())) {
			tierSetCount++
		}
	}
	if tierSetCount < 4 {
		return loadout, BudgetSummary{}, false
	}

	// Determine total Catalyst charge budget and how many charges remain after 4-piece conversions.
	maxCharges := EffectiveCatalystCharges(char, rules, catalystOpts)
	if !catalystOpts.Enabled {
		maxCharges = AvailableCatalystCharges(char, rules)
	}
	alreadySpent := 0
	for _, u := range loadout {
		if u.Catalyzed {
			alreadySpent++
		}
	}
	remaining := maxCharges - alreadySpent
	if remaining <= 0 {
		return loadout, BudgetSummary{}, false
	}

	// Track the highest transmog appearance tier already owned as a current-season Catalyst/tier piece
	// per armor slot across equipped items, bags, and loadout/bootstrap targets so we never waste a
	// Catalyst charge duplicating an appearance the character already owns.
	ownedCatTierBySlot := make(map[int]int, len(TierAppearanceSlots))
	recordOwnedCat := func(slot, itemID, ilvl int) {
		if slot == 0 || !IsCatalystResultItem(itemID) {
			return
		}
		if t := appearanceDifficultyTier(ilvl); t > ownedCatTierBySlot[slot] {
			ownedCatTierBySlot[slot] = t
		}
	}
	for _, it := range char.EquippedItems {
		if it.ItemID > 0 {
			recordOwnedCat(TierAppearanceSlotForInventoryType(it.InventoryType), it.ItemID, it.ItemLevel)
		}
	}
	for _, it := range char.BagItems {
		if it.ItemID > 0 {
			recordOwnedCat(TierAppearanceSlotForInventoryType(it.InventoryType), it.ItemID, it.ItemLevel)
		}
	}
	for slot, u := range loadout {
		if u.Catalyzed || IsCatalystResultItem(u.EffectiveItemID()) {
			recordOwnedCat(slot, u.EffectiveItemID(), u.TargetItemLvl)
		}
		for _, bs := range u.BootstrapSteps {
			if IsCatalystResultItem(bs.ItemID) {
				recordOwnedCat(slot, bs.ItemID, bs.ToItemLevel)
			}
		}
	}

	selectedNames := make(map[string]bool, len(s.Tracks))
	for _, name := range s.Tracks {
		selectedNames[strings.ToLower(name)] = true
	}

	minCatOrder := 2
	if catalystOpts.Enabled {
		if m := minCatalystTierOrder(catalystOpts.Sanitize().MinTrack); m > minCatOrder {
			minCatOrder = m
		}
	}

	type candidateSlot struct {
		slot       int
		item       UpgradedItem
		bagStep    *UpgradeStep // non-nil when catalyzing an appearance-bootstrapped bag item instead of equipped item
		def        TierItemDef
		isMaxRank  bool
		targetIlvl int
		targetRank int
		isTierSlot bool
		orderIndex int
	}
	var cands []candidateSlot
	for idx, slot := range TierAppearanceSlots {
		u, ok := loadout[slot]
		if !ok || u.BaseItem.ItemID <= 0 {
			continue
		}
		// If the equipped item is already catalyzed / a tier appearance item, or if a bag appearance
		// upgrade in this slot already used a Catalyst/tier item, this slot needs 0 Catalyst charges!
		if u.Catalyzed || IsCatalystResultItem(u.EffectiveItemID()) {
			continue
		}
		bagHasCatResult := false
		var bagAppStep *UpgradeStep
		for bi := range u.BootstrapSteps {
			bs := &u.BootstrapSteps[bi]
			if bs.IsAppearance {
				if IsCatalystResultItem(bs.ItemID) {
					bagHasCatResult = true
					break
				}
				bagAppStep = bs
			}
		}
		if bagHasCatResult {
			continue
		}

		def, hasDef := CatalystItemForClassAndSlot(char.ClassID, slot)
		if !hasDef {
			continue
		}

		if track, itemSlot, eligible := isEligibleTierAppearanceBaseItem(u.BaseItem, rules); eligible && itemSlot == slot &&
			track.TierOrder >= minCatOrder && selectedNames[strings.ToLower(track.Name)] {
			if ownedCatTierBySlot[slot] >= appearanceDifficultyTier(u.TargetItemLvl) && ownedCatTierBySlot[slot] > 0 {
				continue
			}
			maxRank := effectiveMaxRankForTrack(u.BaseItem, track)
			cands = append(cands, candidateSlot{
				slot:       slot,
				item:       u,
				def:        def,
				isMaxRank:  maxRank > 0 && u.TargetRank >= maxRank,
				targetIlvl: u.TargetItemLvl,
				targetRank: u.TargetRank,
				isTierSlot: IsTierSlot(slot),
				orderIndex: idx,
			})
			continue
		}

		// Equipped item isn't an eligible Catalyst target (e.g. Champion+Socket belt or Crafted belt),
		// but we upgraded an eligible Hero piece in bags for this slot's appearance: catalyze that bag piece!
		if bagAppStep != nil {
			if ownedCatTierBySlot[slot] >= appearanceDifficultyTier(bagAppStep.ToItemLevel) && ownedCatTierBySlot[slot] > 0 {
				continue
			}
			if tr, okTr := rules.TrackByCurrencyID(bagAppStep.CrestCurrency); okTr &&
				tr.TierOrder >= minCatOrder && selectedNames[strings.ToLower(tr.Name)] {
				maxRank := len(tr.ItemLevels)
				cands = append(cands, candidateSlot{
					slot:       slot,
					item:       u,
					bagStep:    bagAppStep,
					def:        def,
					isMaxRank:  maxRank > 0 && bagAppStep.ToRank >= maxRank,
					targetIlvl: bagAppStep.ToItemLevel,
					targetRank: bagAppStep.ToRank,
					isTierSlot: IsTierSlot(slot),
					orderIndex: idx,
				})
			}
		}
	}
	if len(cands) == 0 {
		return loadout, BudgetSummary{}, false
	}

	// Prioritize pieces already at 6/6 (immediately unlocking the top appearance), then higher ilvl,
	// then higher upgrade rank, then remaining 5th tier slot before non-set slots.
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].isMaxRank != cands[j].isMaxRank {
			return cands[i].isMaxRank
		}
		if cands[i].targetIlvl != cands[j].targetIlvl {
			return cands[i].targetIlvl > cands[j].targetIlvl
		}
		if cands[i].targetRank != cands[j].targetRank {
			return cands[i].targetRank > cands[j].targetRank
		}
		if cands[i].isTierSlot != cands[j].isTierSlot {
			return cands[i].isTierSlot
		}
		return cands[i].orderIndex < cands[j].orderIndex
	})

	updated := make(map[int]UpgradedItem, len(loadout))
	for k, v := range loadout {
		updated[k] = v
	}

	appearanceInstIDs := make(map[string]bool, remaining)
	var bagCatalystSteps []CatalystStep
	applied := 0
	for _, c := range cands {
		if applied >= remaining {
			break
		}
		if c.bagStep != nil {
			bagCatalystSteps = append(bagCatalystSteps, CatalystStep{
				InstanceID:    c.bagStep.InstanceID,
				SlotName:      wowthing.SlotName(c.slot),
				FromItemID:    c.bagStep.ItemID,
				FromItemName:  c.bagStep.ItemName,
				ToItemID:      c.def.ItemID,
				ToItemName:    c.def.Name,
				TrackName:     c.bagStep.TrackName,
				ItemLevel:     c.bagStep.ToItemLevel,
				ForAppearance: true,
				InBags:        true,
			})
			applied++
			continue
		}
		u := c.item
		u.Catalyzed = true
		u.CatalyzedItemID = c.def.ItemID
		u.CatalyzedItemName = c.def.Name
		u.TargetBonusIDs = appendUniqueInt(u.TargetBonusIDs, CatalystConversionBonusID)
		updated[c.slot] = u
		appearanceInstIDs[u.BaseItem.InstanceID] = true
		applied++
	}
	if applied == 0 {
		return loadout, BudgetSummary{}, false
	}

	budget := CheckLoadoutBudgetForChar(char, updated, mode, rules, ResolveSlotHighWater(char), maxCharges)
	for i := range budget.CatalystSteps {
		if appearanceInstIDs[budget.CatalystSteps[i].InstanceID] {
			budget.CatalystSteps[i].ForAppearance = true
		}
	}
	if len(bagCatalystSteps) > 0 {
		budget.CatalystSteps = append(budget.CatalystSteps, bagCatalystSteps...)
		budget.CatalystChargesSpent += len(bagCatalystSteps)
	}
	return updated, budget, true
}
