package simc

import (
	"fmt"
	"sort"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// BagCleanupItem represents a bag item determined after simulation + upgrades to have no remaining
// DPS/HPS, bag-fodder, tier-appearance, stat-flex, or off-spec value (safe to vendor/disenchant/move).
type BagCleanupItem struct {
	InstanceID string `json:"instanceId"`
	ItemID     int    `json:"itemId"`
	ItemName   string `json:"itemName"`
	SlotName   string `json:"slotName"`
	ItemLevel  int    `json:"itemLevel"`
	TrackName  string `json:"trackName,omitempty"`
	Category   string `json:"category"` // "not-equippable", "duplicate", "obsolete", "outscaled"
	Reason     string `json:"reason"`
}

func classSpecIDs(classID int) []int {
	switch classID {
	case 1: // Warrior
		return []int{71, 72, 73}
	case 2: // Paladin
		return []int{65, 66, 70}
	case 3: // Hunter
		return []int{253, 254, 255}
	case 4: // Rogue
		return []int{259, 260, 261}
	case 5: // Priest
		return []int{256, 257, 258}
	case 6: // Death Knight
		return []int{250, 251, 252}
	case 7: // Shaman
		return []int{262, 263, 264}
	case 8: // Mage
		return []int{62, 63, 64}
	case 9: // Warlock
		return []int{265, 266, 267}
	case 10: // Monk
		return []int{268, 269, 270}
	case 11: // Druid
		return []int{102, 103, 104, 105}
	case 12: // Demon Hunter
		return []int{577, 581, 1480}
	case 13: // Evoker
		return []int{1467, 1468, 1473}
	default:
		return nil
	}
}

func isWeaponUsableByAnySpec(it wowthing.GearItem, classID int) bool {
	specs := classSpecIDs(classID)
	if len(specs) == 0 {
		return true
	}
	for _, sp := range specs {
		if ClassifyWeapon(it, sp) != "" {
			return true
		}
	}
	return false
}

func isOffSpecItem(it wowthing.GearItem, char wowthing.CharacterProfile) bool {
	specs := classSpecIDs(char.ClassID)
	if len(specs) <= 1 {
		return false
	}
	if it.InventoryType == wowthing.InvTrinket {
		if IsPrimaryStatCompatible(it.PrimaryStat, char.ActiveSpecID) {
			return false
		}
		for _, sp := range specs {
			if sp != char.ActiveSpecID && IsPrimaryStatCompatible(it.PrimaryStat, sp) {
				return true
			}
		}
		return false
	}
	if isWeaponInvType(it.InventoryType) {
		activeOK := ClassifyWeapon(it, char.ActiveSpecID) != "" && IsPrimaryStatCompatible(it.PrimaryStat, char.ActiveSpecID)
		if activeOK {
			return false
		}
		for _, sp := range specs {
			if sp != char.ActiveSpecID && ClassifyWeapon(it, sp) != "" && IsPrimaryStatCompatible(it.PrimaryStat, sp) {
				return true
			}
		}
	}
	return false
}

func itemMaxPotentialIlvl(it wowthing.GearItem, rules upgrades.SeasonRules) (int, string, bool) {
	if it.Upgrade != nil && it.Upgrade.CurrentSeason {
		if tr, ok := rules.TrackByID(it.Upgrade.TrackID); ok && len(tr.ItemLevels) > 0 {
			maxIlvl := tr.ItemLevels[len(tr.ItemLevels)-1]
			if it.ItemLevel > maxIlvl {
				maxIlvl = it.ItemLevel
			}
			return maxIlvl, tr.Name, true
		}
		return it.ItemLevel, it.Upgrade.TrackName, true
	}
	trackName := ""
	if it.Upgrade != nil {
		trackName = it.Upgrade.TrackName
	}
	return it.ItemLevel, trackName, false
}

func cleanupAppearanceTier(ilvl int) int {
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

func cleanupSlotName(it wowthing.GearItem) string {
	slot := defaultSlotForItem(it)
	if name := wowthing.SlotName(slot); name != "" {
		return name
	}
	if rSlot, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType); ok {
		switch rSlot {
		case wowthing.RedundancyFinger:
			return "finger"
		case wowthing.RedundancyTrinket:
			return "trinket"
		case wowthing.RedundancyTwohand, wowthing.RedundancyMainhandWeapon, wowthing.RedundancyOnehandWeapon:
			return "weapon"
		case wowthing.RedundancyOffhand:
			return "off_hand"
		}
	}
	return "bag"
}

func cleanupEquippedReferenceIlvl(it wowthing.GearItem, winnerSlots map[int]upgrades.UpgradedItem) int {
	switch it.InventoryType {
	case wowthing.InvFinger:
		r1 := winnerSlots[wowthing.SlotRing1].TargetItemLvl
		r2 := winnerSlots[wowthing.SlotRing2].TargetItemLvl
		if r1 > 0 && r2 > 0 {
			if r1 < r2 {
				return r1
			}
			return r2
		}
		if r1 > r2 {
			return r1
		}
		return r2
	case wowthing.InvTrinket:
		t1 := winnerSlots[wowthing.SlotTrinket1].TargetItemLvl
		t2 := winnerSlots[wowthing.SlotTrinket2].TargetItemLvl
		if t1 > 0 && t2 > 0 {
			if t1 < t2 {
				return t1
			}
			return t2
		}
		if t1 > t2 {
			return t1
		}
		return t2
	case wowthing.InvTwoHand, wowthing.InvRanged, wowthing.InvRanged2:
		mh := winnerSlots[wowthing.SlotMainHand].TargetItemLvl
		oh := winnerSlots[wowthing.SlotOffHand].TargetItemLvl
		if mh > 0 && oh > 0 && oh < mh {
			return oh
		}
		return mh
	case wowthing.InvMainHand, wowthing.InvOneHand:
		mh := winnerSlots[wowthing.SlotMainHand].TargetItemLvl
		oh := winnerSlots[wowthing.SlotOffHand].TargetItemLvl
		if mh > 0 && oh > 0 && oh < mh {
			return oh
		}
		return mh
	case wowthing.InvOffHand, wowthing.InvOffHand2, wowthing.InvHeldInOffHand:
		if oh := winnerSlots[wowthing.SlotOffHand].TargetItemLvl; oh > 0 {
			return oh
		}
		return winnerSlots[wowthing.SlotMainHand].TargetItemLvl
	default:
		slot := defaultSlotForItem(it)
		return winnerSlots[slot].TargetItemLvl
	}
}

func slotOutscaledWindow(invType int, priorSeason bool) int {
	switch invType {
	case wowthing.InvTwoHand, wowthing.InvRanged, wowthing.InvRanged2,
		wowthing.InvMainHand, wowthing.InvOneHand,
		wowthing.InvOffHand, wowthing.InvOffHand2, wowthing.InvHeldInOffHand:
		if priorSeason {
			return 10
		}
		return 8
	case wowthing.InvHead, wowthing.InvChest, wowthing.InvChest2, wowthing.InvLegs:
		if priorSeason {
			return 12
		}
		return 10
	case wowthing.InvShoulders, wowthing.InvHands, wowthing.InvWaist, wowthing.InvFeet:
		if priorSeason {
			return 14
		}
		return 12
	case wowthing.InvBack, wowthing.InvWrist:
		if priorSeason {
			return 18
		}
		return 16
	case wowthing.InvNeck, wowthing.InvFinger:
		if priorSeason {
			return 26
		}
		return 22
	case wowthing.InvTrinket:
		if priorSeason {
			return 55
		}
		return 35
	default:
		return 12
	}
}

// EvaluateBagCleanup conservatively identifies bag items that have no remaining DPS/HPS, bag-fodder,
// tier-appearance, 4pc-pivot, stat-normalization, or off-spec value once the winning loadout and
// upgrade shopping list are applied.
func EvaluateBagCleanup(
	char wowthing.CharacterProfile,
	winnerSlots map[int]upgrades.UpgradedItem,
	topLoadouts []map[int]upgrades.UpgradedItem,
	winnerBudget upgrades.BudgetSummary,
	rules upgrades.SeasonRules,
	excludedInstanceIDs map[string]bool,
) []BagCleanupItem {
	if len(char.BagItems) == 0 {
		return nil
	}

	// 1. Collect every InstanceID touched by the winning loadout, shopping list, catalyst steps, or top runner-ups.
	protectedActive := make(map[string]bool, len(winnerSlots)+len(winnerBudget.Steps)+len(topLoadouts)*4)
	postIlvlByInst := make(map[string]int, len(winnerSlots)+len(winnerBudget.Steps))
	for _, u := range winnerSlots {
		if u.BaseItem.InstanceID != "" {
			protectedActive[u.BaseItem.InstanceID] = true
			postIlvlByInst[u.BaseItem.InstanceID] = u.TargetItemLvl
		}
	}
	for _, st := range winnerBudget.Steps {
		if st.InstanceID != "" {
			protectedActive[st.InstanceID] = true
			if st.ToItemLevel > postIlvlByInst[st.InstanceID] {
				postIlvlByInst[st.InstanceID] = st.ToItemLevel
			}
		}
	}
	for _, cs := range winnerBudget.CatalystSteps {
		if cs.InstanceID != "" {
			protectedActive[cs.InstanceID] = true
		}
	}
	for _, alt := range topLoadouts {
		for _, u := range alt {
			if u.BaseItem.InstanceID != "" {
				protectedActive[u.BaseItem.InstanceID] = true
			}
		}
	}

	// 2. Build post-upgrade character snapshot & high-water marks.
	postChar := char
	postChar.EquippedItems = make(map[int]wowthing.GearItem, len(winnerSlots))
	for s, u := range winnerSlots {
		it := u.BaseItem
		it.ItemLevel = u.TargetItemLvl
		if u.Catalyzed && u.CatalyzedItemID > 0 {
			it.ItemID = u.CatalyzedItemID
		}
		postChar.EquippedItems[s] = it
	}
	postChar.BagItems = make([]wowthing.GearItem, len(char.BagItems))
	for i, it := range char.BagItems {
		if ilvl, ok := postIlvlByInst[it.InstanceID]; ok && ilvl > it.ItemLevel {
			it.ItemLevel = ilvl
		}
		postChar.BagItems[i] = it
	}
	postHW := upgrades.ResolveSlotHighWater(postChar)

	// 3. Protect best bag fodder per un-capped redundancy slot & lower track (Champion 308, Veteran 295, Adventurer 282),
	//    plus best equippable 2H weapon fodder on Hero/Champion when 2H watermark is below cap.
	protectedFodder := make(map[string]bool)
	for _, tr := range rules.Tracks {
		if tr.TierOrder < 1 || tr.TierOrder > 3 || len(tr.ItemLevels) == 0 {
			continue
		}
		capIlvl := tr.ItemLevels[len(tr.ItemLevels)-1]
		type fodderEntry struct {
			instID string
			itemID int
			rank   int
			ilvl   int
		}
		byRSlot := make(map[int][]fodderEntry)
		for _, it := range postChar.BagItems {
			if it.ItemID <= 0 || it.InstanceID == "" || excludedInstanceIDs[it.InstanceID] {
				continue
			}
			if !IsArmorEquippable(it, char.ClassID) && !isWeaponUsableByAnySpec(it, char.ClassID) {
				continue
			}
			if it.Upgrade == nil || !it.Upgrade.CurrentSeason || it.Upgrade.TrackID != tr.TrackID {
				continue
			}
			rSlot, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType)
			if !ok || postHW[rSlot] >= capIlvl {
				continue
			}
			byRSlot[rSlot] = append(byRSlot[rSlot], fodderEntry{
				instID: it.InstanceID,
				itemID: it.ItemID,
				rank:   it.Upgrade.CurrentRank,
				ilvl:   it.ItemLevel,
			})
		}
		for rSlot, list := range byRSlot {
			sort.Slice(list, func(i, j int) bool {
				if list[i].rank != list[j].rank {
					return list[i].rank > list[j].rank
				}
				if list[i].ilvl != list[j].ilvl {
					return list[i].ilvl > list[j].ilvl
				}
				return list[i].instID < list[j].instID
			})
			need := 1
			if rSlot == wowthing.RedundancyFinger || rSlot == wowthing.RedundancyTrinket ||
				(rSlot == wowthing.RedundancyOnehandWeapon && (char.ClassID == 1 || char.ClassID == 4 || char.ClassID == 6 || char.ClassID == 7 || char.ClassID == 10 || char.ClassID == 12)) {
				need = 2
			}
			seenID := make(map[int]bool, need)
			kept := 0
			for _, f := range list {
				if need == 2 && seenID[f.itemID] {
					continue
				}
				seenID[f.itemID] = true
				protectedFodder[f.instID] = true
				kept++
				if kept >= need {
					break
				}
			}
		}
	}
	// Protect best Hero 2H weapon in bags if 2H watermark < 321 (for 2H cross-weapon crest discount).
	if postHW[wowthing.RedundancyTwohand] < 321 {
		bestInst := ""
		bestRank := -1
		for _, it := range postChar.BagItems {
			if it.ItemID <= 0 || it.InstanceID == "" || excludedInstanceIDs[it.InstanceID] {
				continue
			}
			rSlot, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType)
			if !ok || rSlot != wowthing.RedundancyTwohand || !isWeaponUsableByAnySpec(it, char.ClassID) {
				continue
			}
			if it.Upgrade != nil && it.Upgrade.CurrentSeason && it.Upgrade.TrackID == 974 {
				if it.Upgrade.CurrentRank > bestRank || (it.Upgrade.CurrentRank == bestRank && it.InstanceID < bestInst) {
					bestRank = it.Upgrade.CurrentRank
					bestInst = it.InstanceID
				}
			}
		}
		if bestInst != "" {
			protectedFodder[bestInst] = true
		}
	}

	// 4. Protect missing Hero/Mythic tier appearance pieces (9 armor slots) & 5th tier-set flexibility.
	ownedCatTierBySlot := make(map[int]int, len(upgrades.TierAppearanceSlots))
	recordCat := func(it wowthing.GearItem) {
		slot := upgrades.TierAppearanceSlotForInventoryType(it.InventoryType)
		if slot == 0 || !upgrades.IsCatalystResultItem(it.ItemID) {
			return
		}
		if t := cleanupAppearanceTier(it.ItemLevel); t > ownedCatTierBySlot[slot] {
			ownedCatTierBySlot[slot] = t
		}
	}
	for _, it := range postChar.EquippedItems {
		recordCat(it)
	}
	for _, it := range postChar.BagItems {
		recordCat(it)
	}
	for _, cs := range winnerBudget.CatalystSteps {
		if t := cleanupAppearanceTier(cs.ItemLevel); t > 0 {
			for _, s := range upgrades.TierAppearanceSlots {
				if wowthing.SlotName(s) == cs.SlotName && t > ownedCatTierBySlot[s] {
					ownedCatTierBySlot[s] = t
				}
			}
		}
	}

	protectedAppearance := make(map[string]bool)
	for _, slot := range upgrades.TierAppearanceSlots {
		if ownedCatTierBySlot[slot] < 4 {
			bestInst := ""
			bestIsCat := false
			bestOrder := -1
			bestRank := -1
			for _, it := range postChar.BagItems {
				if it.ItemID <= 0 || it.InstanceID == "" || excludedInstanceIDs[it.InstanceID] {
					continue
				}
				if upgrades.TierAppearanceSlotForInventoryType(it.InventoryType) != slot || !IsArmorEquippable(it, char.ClassID) {
					continue
				}
				if it.CraftedQuality > 0 || len(it.CraftedStats) > 0 || it.IsEmbellished {
					continue
				}
				if it.Upgrade == nil || !it.Upgrade.CurrentSeason {
					continue
				}
				tr, ok := rules.TrackByID(it.Upgrade.TrackID)
				if !ok || tr.TierOrder < 4 { // Hero or Myth
					continue
				}
				isCat := upgrades.IsCatalystResultItem(it.ItemID)
				if bestInst == "" ||
					(isCat && !bestIsCat) ||
					(isCat == bestIsCat && tr.TierOrder > bestOrder) ||
					(isCat == bestIsCat && tr.TierOrder == bestOrder && it.Upgrade.CurrentRank > bestRank) ||
					(isCat == bestIsCat && tr.TierOrder == bestOrder && it.Upgrade.CurrentRank == bestRank && it.InstanceID < bestInst) {
					bestInst = it.InstanceID
					bestIsCat = isCat
					bestOrder = tr.TierOrder
					bestRank = it.Upgrade.CurrentRank
				}
			}
			if bestInst != "" {
				protectedAppearance[bestInst] = true
			}
		}
	}
	// Protect best Hero/Myth dropped tier set piece per tier slot for 4-piece pivot flexibility.
	for _, slot := range upgrades.TierSlots {
		bestInst := ""
		bestIlvl := -1
		for _, it := range postChar.BagItems {
			if it.ItemID <= 0 || it.InstanceID == "" || excludedInstanceIDs[it.InstanceID] {
				continue
			}
			if upgrades.TierAppearanceSlotForInventoryType(it.InventoryType) != slot || !upgrades.IsTierSetItem(it.ItemID) {
				continue
			}
			maxIlvl, _, isCur := itemMaxPotentialIlvl(it, rules)
			if !isCur || maxIlvl < 318 {
				continue
			}
			if maxIlvl > bestIlvl || (maxIlvl == bestIlvl && it.InstanceID < bestInst) {
				bestIlvl = maxIlvl
				bestInst = it.InstanceID
			}
		}
		if bestInst != "" {
			protectedAppearance[bestInst] = true
		}
	}

	// 5. Index best owned copy per ItemID (post-upgrade) for exact lower-ilvl duplicate detection.
	type bestCopy struct {
		instID   string
		maxIlvl  int
		curIlvl  int
		equipped bool
		socketed bool
	}
	bestByItemID := make(map[int]bestCopy, len(postChar.EquippedItems)+len(postChar.BagItems))
	considerCopy := func(it wowthing.GearItem, equipped bool) {
		if it.ItemID <= 0 || it.InstanceID == "" {
			return
		}
		maxIlvl, _, _ := itemMaxPotentialIlvl(it, rules)
		cand := bestCopy{
			instID:   it.InstanceID,
			maxIlvl:  maxIlvl,
			curIlvl:  it.ItemLevel,
			equipped: equipped,
			socketed: len(it.GemIDs) > 0,
		}
		prev, ok := bestByItemID[it.ItemID]
		if !ok ||
			cand.maxIlvl > prev.maxIlvl ||
			(cand.maxIlvl == prev.maxIlvl && cand.curIlvl > prev.curIlvl) ||
			(cand.maxIlvl == prev.maxIlvl && cand.curIlvl == prev.curIlvl && cand.socketed && !prev.socketed) ||
			(cand.maxIlvl == prev.maxIlvl && cand.curIlvl == prev.curIlvl && cand.socketed == prev.socketed && cand.equipped && !prev.equipped) ||
			(cand.maxIlvl == prev.maxIlvl && cand.curIlvl == prev.curIlvl && cand.socketed == prev.socketed && cand.equipped == prev.equipped && cand.instID < prev.instID) {
			bestByItemID[it.ItemID] = cand
		}
	}
	for _, it := range postChar.EquippedItems {
		considerCopy(it, true)
	}
	for _, it := range postChar.BagItems {
		if !excludedInstanceIDs[it.InstanceID] {
			considerCopy(it, false)
		}
	}

	eqR1 := postChar.EquippedItems[wowthing.SlotRing1]
	eqR2 := postChar.EquippedItems[wowthing.SlotRing2]

	// 6. Classify each non-protected bag item conservatively.
	var cleanup []BagCleanupItem
	for _, it := range char.BagItems {
		if it.ItemID <= 0 || it.InstanceID == "" || excludedInstanceIDs[it.InstanceID] {
			continue
		}
		if protectedActive[it.InstanceID] {
			continue
		}

		maxIlvl, trackName, isCurSeason := itemMaxPotentialIlvl(it, rules)
		slotName := cleanupSlotName(it)

		// Rule A: Wrong armor type or weapon class unusable by any spec of this class.
		isWeapon := isWeaponInvType(it.InventoryType)
		if isWeapon {
			if !isWeaponUsableByAnySpec(it, char.ClassID) {
				cleanup = append(cleanup, BagCleanupItem{
					InstanceID: it.InstanceID,
					ItemID:     it.ItemID,
					ItemName:   it.Name,
					SlotName:   slotName,
					ItemLevel:  it.ItemLevel,
					TrackName:  trackName,
					Category:   "not-equippable",
					Reason:     "Weapon type cannot be equipped by your class (move to Warbank/alt or vendor).",
				})
				continue
			}
		} else if !IsArmorEquippable(it, char.ClassID) {
			cleanup = append(cleanup, BagCleanupItem{
				InstanceID: it.InstanceID,
				ItemID:     it.ItemID,
				ItemName:   it.Name,
				SlotName:   slotName,
				ItemLevel:  it.ItemLevel,
				TrackName:  trackName,
				Category:   "not-equippable",
				Reason:     "Armor type does not match your class (move to Warbank/alt or vendor).",
			})
			continue
		}

		// Rule B: Exact lower-ilvl / equal duplicate of an identical ItemID (respecting non-unique crafted rings).
		if best, ok := bestByItemID[it.ItemID]; ok && best.instID != it.InstanceID {
			allowDualCopy := it.InventoryType == wowthing.InvFinger && !isRingUniqueEquipped(it, eqR1, eqR2)
			if !allowDualCopy && !protectedFodder[it.InstanceID] && !protectedAppearance[it.InstanceID] {
				if best.maxIlvl > maxIlvl || (best.maxIlvl == maxIlvl && best.curIlvl >= it.ItemLevel) {
					reason := fmt.Sprintf("Duplicate of %s (you already have a %d ilvl copy).", it.Name, best.curIlvl)
					if best.maxIlvl > maxIlvl {
						reason = fmt.Sprintf("Duplicate of %s (you already have a higher-track copy up to %d ilvl).", it.Name, best.maxIlvl)
					}
					cleanup = append(cleanup, BagCleanupItem{
						InstanceID: it.InstanceID,
						ItemID:     it.ItemID,
						ItemName:   it.Name,
						SlotName:   slotName,
						ItemLevel:  it.ItemLevel,
						TrackName:  trackName,
						Category:   "duplicate",
						Reason:     reason,
					})
					continue
				}
			}
		}

		// Protect needed bag fodder and missing tier-appearance / 5th-tier items.
		if protectedFodder[it.InstanceID] || protectedAppearance[it.InstanceID] {
			continue
		}

		// Protect off-spec weapons and trinkets unless clearly obsolete (< 270 on a 295+ character).
		if isOffSpecItem(it, char) {
			if !isCurSeason && char.EquippedItemLevel >= 295 && it.ItemLevel > 0 && it.ItemLevel < 270 {
				cleanup = append(cleanup, BagCleanupItem{
					InstanceID: it.InstanceID,
					ItemID:     it.ItemID,
					ItemName:   it.Name,
					SlotName:   slotName,
					ItemLevel:  it.ItemLevel,
					TrackName:  trackName,
					Category:   "obsolete",
					Reason:     fmt.Sprintf("Prior-season off-spec item (%d ilvl) far below current season gear.", it.ItemLevel),
				})
			}
			continue
		}

		eqIlvl := cleanupEquippedReferenceIlvl(it, winnerSlots)
		if eqIlvl <= 0 {
			continue
		}
		socketBonus := 0
		if len(it.GemIDs) > 0 {
			if it.InventoryType == wowthing.InvFinger || it.InventoryType == wowthing.InvNeck {
				socketBonus = 12
			} else {
				socketBonus = 6
			}
		}

		// Rule C: Prior-season / non-upgradable low-ilvl item outside the slot's relevant window.
		if !isCurSeason {
			// Don't flag current-season crafted gear (no UpgradeInfo, high ilvl).
			if (it.CraftedQuality > 0 || len(it.CraftedStats) > 0) && it.ItemLevel >= eqIlvl-15 {
				continue
			}
			cutoff := slotOutscaledWindow(it.InventoryType, true)
			if it.ItemLevel+socketBonus < eqIlvl-cutoff {
				cleanup = append(cleanup, BagCleanupItem{
					InstanceID: it.InstanceID,
					ItemID:     it.ItemID,
					ItemName:   it.Name,
					SlotName:   slotName,
					ItemLevel:  it.ItemLevel,
					TrackName:  trackName,
					Category:   "obsolete",
					Reason:     fmt.Sprintf("Prior-season / non-upgradable (%d ilvl vs equipped %d).", it.ItemLevel, eqIlvl),
				})
			}
			continue
		}

		// Rule D: Current-season item whose MAX track ilvl (6/6) still falls below the slot's stat-flex window
		// (and is not needed as bag fodder or tier appearance).
		cutoff := slotOutscaledWindow(it.InventoryType, false)
		if maxIlvl+socketBonus < eqIlvl-cutoff {
			rSlot, hasRSlot := wowthing.RedundancySlotForInventoryType(it.InventoryType)
			reason := fmt.Sprintf("Maxes at %d (%s); outscaled by equipped %d (better %s fodder already in bags).", maxIlvl, trackName, eqIlvl, trackName)
			if hasRSlot && postHW[rSlot] >= maxIlvl {
				reason = fmt.Sprintf("Maxes at %d (%s); slot already >= %d (no longer needed as fodder) and outscaled by equipped %d.", maxIlvl, trackName, maxIlvl, eqIlvl)
			}
			cleanup = append(cleanup, BagCleanupItem{
				InstanceID: it.InstanceID,
				ItemID:     it.ItemID,
				ItemName:   it.Name,
				SlotName:   slotName,
				ItemLevel:  it.ItemLevel,
				TrackName:  trackName,
				Category:   "outscaled",
				Reason:     reason,
			})
		}
	}

	catOrder := map[string]int{
		"not-equippable": 0,
		"duplicate":      1,
		"obsolete":       2,
		"outscaled":      3,
	}
	sort.Slice(cleanup, func(i, j int) bool {
		if catOrder[cleanup[i].Category] != catOrder[cleanup[j].Category] {
			return catOrder[cleanup[i].Category] < catOrder[cleanup[j].Category]
		}
		if cleanup[i].SlotName != cleanup[j].SlotName {
			return cleanup[i].SlotName < cleanup[j].SlotName
		}
		if cleanup[i].ItemLevel != cleanup[j].ItemLevel {
			return cleanup[i].ItemLevel < cleanup[j].ItemLevel
		}
		return cleanup[i].InstanceID < cleanup[j].InstanceID
	})

	return cleanup
}

