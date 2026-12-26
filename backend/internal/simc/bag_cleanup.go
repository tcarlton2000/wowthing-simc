package simc

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// CrossSpecProtection carries items referenced by recent completed simulations of other specs
// on the same character so Bag Cleanup never suggests vendoring an item used by another spec.
type CrossSpecProtection struct {
	SpecNames            []string        `json:"specNames,omitempty"`
	ProtectedInstanceIDs map[string]bool `json:"-"`
	ProtectedItemIDs     map[int]bool    `json:"-"`
}

var simcItemIDRegex = regexp.MustCompile(`(?:^|,)id=(\d+)`)

// ExtractCrossSpecProtection scans completed OptimizationResults from other specs of the same
// character and collects all InstanceIDs and ItemIDs used in their winning or top-10 loadouts.
func ExtractCrossSpecProtection(otherResults map[string]OptimizationResult) CrossSpecProtection {
	if len(otherResults) == 0 {
		return CrossSpecProtection{}
	}
	out := CrossSpecProtection{
		SpecNames:            make([]string, 0, len(otherResults)),
		ProtectedInstanceIDs: make(map[string]bool),
		ProtectedItemIDs:     make(map[int]bool),
	}
	for specName, res := range otherResults {
		if strings.TrimSpace(specName) != "" {
			out.SpecNames = append(out.SpecNames, specName)
		}
		for _, sw := range res.Winning.Swaps {
			if sw.ToItemID > 0 {
				out.ProtectedItemIDs[sw.ToItemID] = true
			}
			if sw.FromItemID > 0 && !sw.IsItemSwap {
				out.ProtectedItemIDs[sw.FromItemID] = true
			}
		}
		for _, st := range res.Winning.Budget.Steps {
			if st.InstanceID != "" {
				out.ProtectedInstanceIDs[st.InstanceID] = true
			}
			if st.ItemID > 0 {
				out.ProtectedItemIDs[st.ItemID] = true
			}
		}
		for _, cs := range res.Winning.Budget.CatalystSteps {
			if cs.InstanceID != "" {
				out.ProtectedInstanceIDs[cs.InstanceID] = true
			}
			if cs.FromItemID > 0 {
				out.ProtectedItemIDs[cs.FromItemID] = true
			}
			if cs.ToItemID > 0 {
				out.ProtectedItemIDs[cs.ToItemID] = true
			}
		}
		for _, cand := range res.TopCandidates {
			for _, sw := range cand.Swaps {
				if sw.ToItemID > 0 {
					out.ProtectedItemIDs[sw.ToItemID] = true
				}
			}
		}
		for _, line := range strings.Split(res.Winning.WinningSimc, "\n") {
			for _, m := range simcItemIDRegex.FindAllStringSubmatch(line, -1) {
				if id, err := strconv.Atoi(m[1]); err == nil && id > 0 {
					out.ProtectedItemIDs[id] = true
				}
			}
		}
	}
	sort.Strings(out.SpecNames)
	return out
}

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

func cleanupReferenceIlvl(
	it wowthing.GearItem,
	winnerSlots map[int]upgrades.UpgradedItem,
	postHW map[int]int,
	availMaxByRSlot map[int]int,
) int {
	ref := 0
	if rSlot, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType); ok {
		ref = postHW[rSlot]
		if availMaxByRSlot[rSlot] > ref {
			ref = availMaxByRSlot[rSlot]
		}
	}

	switch it.InventoryType {
	case wowthing.InvFinger:
		// Dual slot: max of postHW[RedundancyFinger] and 2nd-highest distinct ring max potential available.
		r1 := winnerSlots[wowthing.SlotRing1].TargetItemLvl
		r2 := winnerSlots[wowthing.SlotRing2].TargetItemLvl
		if r1 > 0 && r2 > 0 {
			second := r1
			if r2 < second {
				second = r2
			}
			if second > ref {
				ref = second
			}
		} else if maxR := max(r1, r2); ref == 0 && maxR > 0 {
			ref = maxR
		}
		return ref
	case wowthing.InvTrinket:
		// Dual slot: max of postHW[RedundancyTrinket] and 2nd-highest distinct trinket max potential available.
		t1 := winnerSlots[wowthing.SlotTrinket1].TargetItemLvl
		t2 := winnerSlots[wowthing.SlotTrinket2].TargetItemLvl
		if t1 > 0 && t2 > 0 {
			second := t1
			if t2 < second {
				second = t2
			}
			if second > ref {
				ref = second
			}
		} else if maxT := max(t1, t2); ref == 0 && maxT > 0 {
			ref = maxT
		}
		return ref
	case wowthing.InvTwoHand, wowthing.InvRanged, wowthing.InvRanged2:
		mh := winnerSlots[wowthing.SlotMainHand].TargetItemLvl
		oh := winnerSlots[wowthing.SlotOffHand].TargetItemLvl
		bestW := max(mh, oh)
		if bestW > ref {
			ref = bestW
		}
		return ref
	case wowthing.InvMainHand, wowthing.InvOneHand:
		mh := winnerSlots[wowthing.SlotMainHand].TargetItemLvl
		oh := winnerSlots[wowthing.SlotOffHand].TargetItemLvl
		if mh > ref {
			ref = mh
		}
		if oh > ref {
			ref = oh
		}
		if twoH := max(postHW[wowthing.RedundancyTwohand], availMaxByRSlot[wowthing.RedundancyTwohand]); twoH > ref {
			ref = twoH
		}
		return ref
	case wowthing.InvOffHand, wowthing.InvOffHand2, wowthing.InvHeldInOffHand:
		if oh := winnerSlots[wowthing.SlotOffHand].TargetItemLvl; oh > ref {
			ref = oh
		}
		if mh := winnerSlots[wowthing.SlotMainHand].TargetItemLvl; mh > ref {
			ref = mh
		}
		if twoH := max(postHW[wowthing.RedundancyTwohand], availMaxByRSlot[wowthing.RedundancyTwohand]); twoH > ref {
			ref = twoH
		}
		return ref
	default:
		slot := defaultSlotForItem(it)
		if eq := winnerSlots[slot].TargetItemLvl; eq > ref {
			ref = eq
		}
		return ref
	}
}

// computeOwnedMaxPotentialByRSlot computes the highest (or 2nd-highest distinct for dual slots:
// Finger, Trinket, DW 1H) max track potential ilvl available across equipped + non-excluded bag items,
// so two specs on the same character share identical slot reference ilvls regardless of which items
// a single spec chose to upgrade.
func computeOwnedMaxPotentialByRSlot(
	char wowthing.CharacterProfile,
	postChar wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	excludedInstanceIDs map[string]bool,
) map[int]int {
	type entry struct {
		itemID  int
		maxIlvl int
		unique  bool
	}
	byRSlot := make(map[int][]entry)
	eqR1 := postChar.EquippedItems[wowthing.SlotRing1]
	eqR2 := postChar.EquippedItems[wowthing.SlotRing2]

	add := func(it wowthing.GearItem) {
		if it.ItemID <= 0 || it.ItemLevel > upgrades.MaxValidSeasonItemLevel {
			return
		}
		if isWeaponInvType(it.InventoryType) {
			if !isWeaponUsableByAnySpec(it, char.ClassID) {
				return
			}
		} else if !IsArmorEquippable(it, char.ClassID) {
			return
		}
		rSlot, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType)
		if !ok {
			return
		}
		maxIlvl, _, _ := itemMaxPotentialIlvl(it, rules)
		if maxIlvl <= 0 || maxIlvl > upgrades.MaxValidSeasonItemLevel {
			return
		}
		uniq := false
		switch rSlot {
		case wowthing.RedundancyFinger:
			uniq = isRingUniqueEquipped(it, eqR1, eqR2)
		case wowthing.RedundancyTrinket:
			uniq = true
		case wowthing.RedundancyOnehandWeapon:
			uniq = it.Unique == 1
		}
		byRSlot[rSlot] = append(byRSlot[rSlot], entry{itemID: it.ItemID, maxIlvl: maxIlvl, unique: uniq})
	}

	for _, it := range postChar.EquippedItems {
		add(it)
	}
	for _, it := range postChar.BagItems {
		if !excludedInstanceIDs[it.InstanceID] {
			add(it)
		}
	}

	out := make(map[int]int, len(byRSlot))
	for rSlot, list := range byRSlot {
		bestUnique := make(map[int]int)
		vals := make([]int, 0, len(list))
		for _, e := range list {
			if e.unique {
				if e.maxIlvl > bestUnique[e.itemID] {
					bestUnique[e.itemID] = e.maxIlvl
				}
			} else {
				vals = append(vals, e.maxIlvl)
			}
		}
		for _, v := range bestUnique {
			vals = append(vals, v)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(vals)))
		isDual := rSlot == wowthing.RedundancyFinger || rSlot == wowthing.RedundancyTrinket ||
			(rSlot == wowthing.RedundancyOnehandWeapon && (char.ClassID == 1 || char.ClassID == 4 || char.ClassID == 6 || char.ClassID == 7 || char.ClassID == 10 || char.ClassID == 12))
		if isDual {
			if len(vals) >= 2 {
				out[rSlot] = vals[1]
			}
		} else if len(vals) >= 1 {
			out[rSlot] = vals[0]
		}
	}
	return out
}

// bestTrinketRefForItemSpecs returns the 2nd-highest max-potential trinket ilvl owned by postChar
// among trinkets usable by the same spec(s) of char.ClassID that can use it (checking primary stat
// compatibility across all specs of char.ClassID). Using the same spec-scoped reference whether the
// trinket belongs to the active spec or an off-spec ensures identical cleanup results regardless of
// which spec was simmed!
func bestTrinketRefForItemSpecs(
	it wowthing.GearItem,
	char wowthing.CharacterProfile,
	postChar wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	excludedInstanceIDs map[string]bool,
) int {
	if it.InventoryType != wowthing.InvTrinket {
		return 0
	}
	specs := classSpecIDs(char.ClassID)
	if len(specs) == 0 {
		specs = []int{char.ActiveSpecID}
	}
	// Take the MINIMUM 2nd-highest reference across all specs that can use `it` so a trinket is only
	// considered outscaled if EVERY spec that can wear it already has 2 better trinkets!
	minSpecRef := -1
	for _, sp := range specs {
		if !IsPrimaryStatCompatible(it.PrimaryStat, sp) {
			continue
		}
		bestByID := make(map[int]int)
		consider := func(cand wowthing.GearItem) {
			if cand.ItemID <= 0 || cand.InventoryType != wowthing.InvTrinket {
				return
			}
			if !IsPrimaryStatCompatible(cand.PrimaryStat, sp) {
				return
			}
			m, _, _ := itemMaxPotentialIlvl(cand, rules)
			if m > upgrades.MaxValidSeasonItemLevel {
				return
			}
			if m > bestByID[cand.ItemID] {
				bestByID[cand.ItemID] = m
			}
		}
		for _, eq := range postChar.EquippedItems {
			consider(eq)
		}
		for _, bg := range postChar.BagItems {
			if !excludedInstanceIDs[bg.InstanceID] {
				consider(bg)
			}
		}
		vals := make([]int, 0, len(bestByID))
		for _, v := range bestByID {
			vals = append(vals, v)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(vals)))
		specRef := 0
		if len(vals) >= 2 {
			specRef = vals[1]
		}
		if minSpecRef < 0 || specRef < minSpecRef {
			minSpecRef = specRef
		}
	}
	if minSpecRef < 0 {
		return 0
	}
	return minSpecRef
}

// offSpecBestWeaponRef returns the highest max-potential weapon ilvl owned by postChar that is
// usable by the same off-spec(s) as it, so obsolete prior-season off-spec weapons (e.g. S1 276
// Intellect maces when you already own a 308/321 S2 Intellect weapon in bags) are flagged
// consistently even when simming a different spec (e.g. Brewmaster vs Mistweaver).
func offSpecBestWeaponRef(
	it wowthing.GearItem,
	char wowthing.CharacterProfile,
	postChar wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	excludedInstanceIDs map[string]bool,
) int {
	if !isWeaponInvType(it.InventoryType) {
		return 0
	}
	bestRef := 0
	for _, sp := range classSpecIDs(char.ClassID) {
		if sp == char.ActiveSpecID {
			continue
		}
		if ClassifyWeapon(it, sp) == "" || !IsPrimaryStatCompatible(it.PrimaryStat, sp) {
			continue
		}
		specBest := 0
		check := func(cand wowthing.GearItem) {
			if cand.ItemID <= 0 || cand.InstanceID == it.InstanceID || !isWeaponInvType(cand.InventoryType) {
				return
			}
			if ClassifyWeapon(cand, sp) == "" || !IsPrimaryStatCompatible(cand.PrimaryStat, sp) {
				return
			}
			// Compare off-hand/shield items against other off-hands/shields or 2H staves usable by sp.
			itCls := ClassifyWeapon(it, sp)
			candCls := ClassifyWeapon(cand, sp)
			if itCls == "oh" && candCls != "oh" && candCls != "2h" {
				return
			}
			if itCls != "oh" && candCls == "oh" {
				return
			}
			m, _, isCur := itemMaxPotentialIlvl(cand, rules)
			if isCur && m > specBest {
				specBest = m
			}
		}
		for _, eq := range postChar.EquippedItems {
			check(eq)
		}
		for _, bg := range postChar.BagItems {
			if !excludedInstanceIDs[bg.InstanceID] {
				check(bg)
			}
		}
		if specBest > bestRef {
			bestRef = specBest
		}
	}
	return bestRef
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
			return 28
		}
		return 26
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
// tier-appearance, 4pc-pivot, stat-normalization, or off-spec value across ALL specs of char.ClassID
// once the winning loadout and upgrade shopping list are applied.
func EvaluateBagCleanup(
	char wowthing.CharacterProfile,
	winnerSlots map[int]upgrades.UpgradedItem,
	topLoadouts []map[int]upgrades.UpgradedItem,
	winnerBudget upgrades.BudgetSummary,
	rules upgrades.SeasonRules,
	excludedInstanceIDs map[string]bool,
	crossSpec ...CrossSpecProtection,
) []BagCleanupItem {
	if len(char.BagItems) == 0 {
		return nil
	}
	var csProt CrossSpecProtection
	if len(crossSpec) > 0 {
		csProt = crossSpec[0]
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
	availMaxByRSlot := computeOwnedMaxPotentialByRSlot(char, postChar, rules, excludedInstanceIDs)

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

	// 4b. Protect best bag weapons / shields / off-hands for EVERY spec of char.ClassID whose
	//     weapon rules or primary stat are not satisfied by the winning loadout's weapon setup
	//     (e.g., Prot 1H + Shield when simming Fury 2H; Mistweaver Int Staff/1H+OH when simming
	//     Brewmaster; Outlaw 1H when simming Assassination; Survival polearm when simming MM).
	protectedAllSpecWeapons := make(map[string]bool)
	wMH, hasWMH := winnerSlots[wowthing.SlotMainHand]
	wOH, hasWOH := winnerSlots[wowthing.SlotOffHand]
	for _, sp := range classSpecIDs(char.ClassID) {
		if sp == char.ActiveSpecID {
			continue
		}
		spRules := GetSpecWeaponRules(sp)
		mhLegal := hasWMH && ClassifyWeapon(wMH.BaseItem, sp) != "" && IsPrimaryStatCompatible(wMH.BaseItem.PrimaryStat, sp)
		// For Outlaw Rogue, main hand cannot be a Dagger even though off-hand allows Daggers.
		if mhLegal && sp == 260 && wMH.BaseItem.SubclassID == WeaponDagger {
			mhLegal = false
		}
		needsShield := sp == 66 || sp == 73 // Prot Paladin / Prot Warrior
		ohLegal := true
		if needsShield {
			ohLegal = hasWOH && wOH.BaseItem.SubclassID == ArmorShield
		} else if hasWOH {
			ohLegal = ClassifyWeapon(wOH.BaseItem, sp) != "" && IsPrimaryStatCompatible(wOH.BaseItem.PrimaryStat, sp)
		} else if spRules.DualWield && !spRules.MainTypes[wMH.BaseItem.SubclassID] {
			ohLegal = false
		}
		// Even if a spec CAN use 2H (like Frost DK), if it also has a DualWield option and winner uses 2H,
		// keep best 2x 1H weapons in bags so the user's dual-wield option stays open.
		needsDW1H := spRules.DualWield && (!hasWOH || ClassifyWeapon(wMH.BaseItem, sp) == "2h")
		if mhLegal && ohLegal && !needsDW1H {
			continue
		}

		type wCand struct {
			instID  string
			maxIlvl int
			curIlvl int
			kind    string // "2h", "1h", "oh"
		}
		byKind := make(map[string][]wCand, 3)
		for _, it := range postChar.BagItems {
			if it.ItemID <= 0 || it.InstanceID == "" || excludedInstanceIDs[it.InstanceID] {
				continue
			}
			if !isWeaponInvType(it.InventoryType) {
				continue
			}
			cls := ClassifyWeapon(it, sp)
			if cls == "" || !IsPrimaryStatCompatible(it.PrimaryStat, sp) {
				continue
			}
			if sp == 260 && cls != "oh" && it.SubclassID == WeaponDagger {
				continue
			}
			maxIlvl, _, isCur := itemMaxPotentialIlvl(it, rules)
			if !isCur && char.EquippedItemLevel >= 295 && it.ItemLevel < 270 {
				continue
			}
			bucket := cls
			if bucket == "mh" {
				bucket = "1h"
			}
			byKind[bucket] = append(byKind[bucket], wCand{
				instID:  it.InstanceID,
				maxIlvl: maxIlvl,
				curIlvl: it.ItemLevel,
				kind:    bucket,
			})
		}
		for kind, list := range byKind {
			if mhLegal && ohLegal && needsDW1H && kind != "1h" {
				continue
			}
			sort.Slice(list, func(i, j int) bool {
				if list[i].maxIlvl != list[j].maxIlvl {
					return list[i].maxIlvl > list[j].maxIlvl
				}
				if list[i].curIlvl != list[j].curIlvl {
					return list[i].curIlvl > list[j].curIlvl
				}
				return list[i].instID < list[j].instID
			})
			keepCount := 1
			if (kind == "1h" && spRules.DualWield) || (kind == "2h" && spRules.DualWield2H) {
				keepCount = 2
			}
			for i := 0; i < len(list) && i < keepCount; i++ {
				protectedAllSpecWeapons[list[i].instID] = true
			}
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

		// Protect needed bag fodder, missing tier-appearance / 5th-tier items, all-class spec weapons,
		// and any item used by another spec's recent completed simulation (at its best owned copy).
		if protectedFodder[it.InstanceID] || protectedAppearance[it.InstanceID] || protectedAllSpecWeapons[it.InstanceID] {
			continue
		}
		if csProt.ProtectedInstanceIDs[it.InstanceID] || csProt.ProtectedItemIDs[it.ItemID] {
			continue
		}

		// Protect off-spec weapons and evaluate off-spec trinkets symmetrically against the 2nd-highest
		// trinket usable by every spec of char.ClassID that can equip this trinket.
		if isOffSpecItem(it, char) {
			if isWeapon {
				offRef := offSpecBestWeaponRef(it, char, postChar, rules, excludedInstanceIDs)
				if offRef > 0 {
					cutoff := slotOutscaledWindow(it.InventoryType, !isCurSeason)
					if !isCurSeason && it.ItemLevel < offRef-cutoff {
						cleanup = append(cleanup, BagCleanupItem{
							InstanceID: it.InstanceID,
							ItemID:     it.ItemID,
							ItemName:   it.Name,
							SlotName:   slotName,
							ItemLevel:  it.ItemLevel,
							TrackName:  trackName,
							Category:   "obsolete",
							Reason:     fmt.Sprintf("Prior-season off-spec weapon (%d ilvl vs %d available for off-spec).", it.ItemLevel, offRef),
						})
					} else if isCurSeason && maxIlvl < offRef-cutoff {
						cleanup = append(cleanup, BagCleanupItem{
							InstanceID: it.InstanceID,
							ItemID:     it.ItemID,
							ItemName:   it.Name,
							SlotName:   slotName,
							ItemLevel:  it.ItemLevel,
							TrackName:  trackName,
							Category:   "outscaled",
							Reason:     fmt.Sprintf("Maxes at %d (%s); outscaled by %d available for off-spec.", maxIlvl, trackName, offRef),
						})
					}
					continue
				}
			}
			if it.InventoryType == wowthing.InvTrinket {
				trRef := bestTrinketRefForItemSpecs(it, char, postChar, rules, excludedInstanceIDs)
				if trRef > 0 {
					cutoff := slotOutscaledWindow(it.InventoryType, !isCurSeason)
					if !isCurSeason && it.ItemLevel < trRef-cutoff {
						cleanup = append(cleanup, BagCleanupItem{
							InstanceID: it.InstanceID,
							ItemID:     it.ItemID,
							ItemName:   it.Name,
							SlotName:   slotName,
							ItemLevel:  it.ItemLevel,
							TrackName:  trackName,
							Category:   "obsolete",
							Reason:     fmt.Sprintf("Prior-season / non-upgradable (%d ilvl vs %d available for spec).", it.ItemLevel, trRef),
						})
					} else if isCurSeason && maxIlvl < trRef-cutoff {
						cleanup = append(cleanup, BagCleanupItem{
							InstanceID: it.InstanceID,
							ItemID:     it.ItemID,
							ItemName:   it.Name,
							SlotName:   slotName,
							ItemLevel:  it.ItemLevel,
							TrackName:  trackName,
							Category:   "outscaled",
							Reason:     fmt.Sprintf("Maxes at %d (%s); outscaled by %d available for spec.", maxIlvl, trackName, trRef),
						})
					}
					continue
				}
			}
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

		refIlvl := cleanupReferenceIlvl(it, winnerSlots, postHW, availMaxByRSlot)
		// For trinkets, also scope the reference ilvl to trinkets usable by the specs that can wear `it`
		// so active-spec and off-spec sims apply the exact same spec-scoped 2nd-highest trinket reference!
		if it.InventoryType == wowthing.InvTrinket {
			if trRef := bestTrinketRefForItemSpecs(it, char, postChar, rules, excludedInstanceIDs); trRef > 0 && trRef < refIlvl {
				refIlvl = trRef
			}
		}
		if refIlvl <= 0 {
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
			if (it.CraftedQuality > 0 || len(it.CraftedStats) > 0) && it.ItemLevel >= refIlvl-15 {
				continue
			}
			cutoff := slotOutscaledWindow(it.InventoryType, true)
			if it.ItemLevel+socketBonus < refIlvl-cutoff {
				cleanup = append(cleanup, BagCleanupItem{
					InstanceID: it.InstanceID,
					ItemID:     it.ItemID,
					ItemName:   it.Name,
					SlotName:   slotName,
					ItemLevel:  it.ItemLevel,
					TrackName:  trackName,
					Category:   "obsolete",
					Reason:     fmt.Sprintf("Prior-season / non-upgradable (%d ilvl vs %d available in slot).", it.ItemLevel, refIlvl),
				})
			}
			continue
		}

		// Rule D: Current-season item whose MAX track ilvl (6/6) still falls below the slot's stat-flex window
		// (and is not needed as bag fodder or tier appearance).
		cutoff := slotOutscaledWindow(it.InventoryType, false)
		if maxIlvl+socketBonus < refIlvl-cutoff {
			rSlot, hasRSlot := wowthing.RedundancySlotForInventoryType(it.InventoryType)
			reason := fmt.Sprintf("Maxes at %d (%s); outscaled by %d available in slot (better %s fodder already in bags).", maxIlvl, trackName, refIlvl, trackName)
			if hasRSlot && postHW[rSlot] >= maxIlvl {
				reason = fmt.Sprintf("Maxes at %d (%s); slot already >= %d (no longer needed as fodder) and outscaled by %d available.", maxIlvl, trackName, maxIlvl, refIlvl)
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

