package upgrades

import (
	"math"
	"sort"
	"strings"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// BagFodderMode controls how the optimizer prioritizes slots with lower-track bag fodder
// (and 2H weapon fodder) in ModeAllCurrency to save higher-tier crests long-term.
type BagFodderMode string

const (
	BagFodderOff           BagFodderMode = "off"
	BagFodderStrict        BagFodderMode = "strict"
	BagFodderPreferSavings BagFodderMode = "prefer-savings"
	BagFodderProactive     BagFodderMode = "proactive"
)

// BagFodderOptions configures Bag Fodder Crest Priority in ModeAllCurrency.
type BagFodderOptions struct {
	Mode                   BagFodderMode `json:"mode,omitempty"`
	ProactiveLeftovers     bool          `json:"proactiveLeftovers,omitempty"`
	HoldFullPriceUntilAll9 bool          `json:"holdFullPriceUntilAll9,omitempty"`
}

// Sanitize normalizes BagFodderOptions to valid canonical values.
func (o BagFodderOptions) Sanitize() BagFodderOptions {
	switch BagFodderMode(strings.ToLower(strings.TrimSpace(string(o.Mode)))) {
	case BagFodderStrict:
		return BagFodderOptions{
			Mode:                   BagFodderStrict,
			ProactiveLeftovers:     o.ProactiveLeftovers,
			HoldFullPriceUntilAll9: o.HoldFullPriceUntilAll9,
		}
	case BagFodderPreferSavings:
		return BagFodderOptions{
			Mode:               BagFodderPreferSavings,
			ProactiveLeftovers: o.ProactiveLeftovers,
		}
	case BagFodderProactive:
		return BagFodderOptions{
			Mode:               BagFodderProactive,
			ProactiveLeftovers: true,
		}
	default:
		return BagFodderOptions{
			Mode:               BagFodderOff,
			ProactiveLeftovers: false,
		}
	}
}

// IsActive reports whether any bag fodder priority mode is enabled.
func (o BagFodderOptions) IsActive() bool {
	s := o.Sanitize()
	return s.Mode != BagFodderOff
}

// IsStrict reports whether strict fodder-slot-first gating is active.
func (o BagFodderOptions) IsStrict() bool {
	return o.Sanitize().Mode == BagFodderStrict
}

// IsHoldFullPriceUntilAll9 reports whether full-price (non-fodder) crest upgrades must wait until
// all 9/9 tier-appearance armor slots can be completed with available gear and crests.
func (o BagFodderOptions) IsHoldFullPriceUntilAll9() bool {
	s := o.Sanitize()
	return s.Mode == BagFodderStrict && s.HoldFullPriceUntilAll9
}

// IsPreferSavings reports whether maximizing higher-tier crest savings is active.
func (o BagFodderOptions) IsPreferSavings() bool {
	return o.Sanitize().Mode == BagFodderPreferSavings
}

// HasProactive reports whether leftover lower-tier crests should be proactively spent on bag fodder.
func (o BagFodderOptions) HasProactive() bool {
	s := o.Sanitize()
	return s.Mode == BagFodderProactive || (s.Mode != BagFodderOff && s.ProactiveLeftovers)
}

// LowerTrackCapForTrack returns the immediate lower track and its max item level (e.g., Champion 308 for Hero).
func LowerTrackCapForTrack(track TrackRule, rules SeasonRules) (TrackRule, int, bool) {
	for _, t := range rules.Tracks {
		if t.TierOrder == track.TierOrder-1 && len(t.ItemLevels) > 0 {
			return t, t.ItemLevels[len(t.ItemLevels)-1], true
		}
	}
	return TrackRule{}, 0, false
}

// IsItemUpgradeFullPriceForStrictFodder reports whether upgrading u spends higher-tier crests
// without lower-track cap coverage or bag/2H fodder discounting.
// Returns (track.TrackID, true) when full-price (un-discounted), or (0, false) when free or discounted.
func IsItemUpgradeFullPriceForStrictFodder(
	u UpgradedItem,
	rules SeasonRules,
	slotHighWater map[int]int,
) (int, bool) {
	// Also inspect slot-level tier-appearance bag steps (e.g. upgrading a bag Hero piece 305->321
	// directly without Champion fodder): if the bag appearance step spends crests below the lower-track
	// cap without a preceding lower-track fodder step, it is a full-price spend.
	if u.HasAppearanceBootstrap() {
		hasLowerFodder := u.CrestCost > 0
		for _, bs := range u.BootstrapSteps {
			if !bs.IsAppearance && bs.CrestCost > 0 {
				hasLowerFodder = true
				break
			}
		}
		if !hasLowerFodder {
			rSlot, hasSlot := wowthing.RedundancySlotForInventoryType(u.BaseItem.InventoryType)
			for _, bs := range u.BootstrapSteps {
				if !bs.IsAppearance || bs.CrestCost <= 0 {
					continue
				}
				for _, tr := range rules.Tracks {
					if tr.CrestCurrencyID != bs.CrestCurrency {
						continue
					}
					_, lowerCap, hasLower := LowerTrackCapForTrack(tr, rules)
					if hasLower && lowerCap > 0 && bs.FromItemLevel < lowerCap && (!hasSlot || slotHighWater[rSlot] < lowerCap) {
						return tr.TrackID, true
					}
					break
				}
			}
		}
	}
	if u.CrestCost <= 0 || u.BaseItem.Upgrade == nil || !u.BaseItem.Upgrade.CurrentSeason {
		return 0, false
	}
	track, ok := rules.TrackByID(u.BaseItem.Upgrade.TrackID)
	if !ok {
		return 0, false
	}
	_, lowerCap, hasLower := LowerTrackCapForTrack(track, rules)
	if !hasLower || lowerCap <= 0 {
		return 0, false
	}
	// Using bag fodder or 2H weapon fodder counts as discounted.
	if u.HasBootstrap() {
		return 0, false
	}
	// Items already at or above the lower-track cap (e.g. Hero 2/6 308+) cannot be discounted by lower-track fodder.
	if u.BaseItem.ItemLevel >= lowerCap {
		return 0, false
	}
	// Slots whose high-water mark already reached the lower-track cap pay 0 higher-tier crests in the overlap.
	if rSlot, ok := wowthing.RedundancySlotForInventoryType(u.BaseItem.InventoryType); ok && slotHighWater[rSlot] >= lowerCap {
		return 0, false
	}
	return track.TrackID, true
}

// IsItemDiscountedUpgradeOnTrack reports whether u represents a discounted (already-capped or
// fodder-bootstrapped) crest upgrade on a track that has a lower track, and whether u reaches
// that track's max rank (6/6).
func IsItemDiscountedUpgradeOnTrack(
	u UpgradedItem,
	rules SeasonRules,
	slotHighWater map[int]int,
) (trackID int, isDiscounted bool, reachesMax bool) {
	if u.BaseItem.Upgrade == nil || !u.BaseItem.Upgrade.CurrentSeason {
		return 0, false, false
	}
	if u.TargetRank <= u.BaseItem.Upgrade.CurrentRank {
		return 0, false, false
	}
	track, ok := rules.TrackByID(u.BaseItem.Upgrade.TrackID)
	if !ok || len(track.ItemLevels) == 0 {
		return 0, false, false
	}
	_, lowerCap, hasLower := LowerTrackCapForTrack(track, rules)
	if !hasLower || lowerCap <= 0 {
		return 0, false, false
	}
	rSlot, hasSlot := wowthing.RedundancySlotForInventoryType(u.BaseItem.InventoryType)
	trackMaxIlvl := track.ItemLevels[len(track.ItemLevels)-1]
	// If the slot is already at or above this track's max ilvl (e.g. 321 for Hero), it doesn't need priority.
	if hasSlot && slotHighWater[rSlot] >= trackMaxIlvl {
		return 0, false, false
	}
	discounted := u.HasBootstrap() || u.BaseItem.ItemLevel >= lowerCap || (hasSlot && slotHighWater[rSlot] >= lowerCap)
	if !discounted {
		return 0, false, false
	}
	return track.TrackID, true, u.TargetItemLvl >= trackMaxIlvl
}

// CompareFodderCrestSavings compares two BudgetSummaries by higher-tier crests saved via bag/2H fodder
// (highest track tier first, e.g. Myth > Hero > Champion > Veteran, then total FodderCrestsSaved).
// Returns +1 if a saves strictly more, -1 if b saves strictly more, 0 if tied.
func CompareFodderCrestSavings(a, b BudgetSummary, rules SeasonRules) int {
	ordered := append([]TrackRule(nil), rules.Tracks...)
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].TierOrder > ordered[j].TierOrder
	})
	for _, tr := range ordered {
		sa := a.FodderCrestsSavedByCurrency[tr.CrestCurrencyID]
		sb := b.FodderCrestsSavedByCurrency[tr.CrestCurrencyID]
		if sa != sb {
			if sa > sb {
				return 1
			}
			return -1
		}
	}
	if a.FodderCrestsSaved != b.FodderCrestsSaved {
		if a.FodderCrestsSaved > b.FodderCrestsSaved {
			return 1
		}
		return -1
	}
	return 0
}

// ApplyProactiveBagFodder spends leftover lower-tier crests (Champion -> Veteran -> Adventurer,
// i.e. TierOrder <= 3) on unequipped bag items to raise slot high-water marks to each track's cap
// (308 / 295 / 282), discounting future higher-track drops and progressing toward per-character
// crest up-conversion thresholds without altering any equipped gear stats.
// When armorAppearanceSlotsOnly is true (Tier Appearance Priority is active with unsatisfied armor slots),
// proactive upgrades are restricted strictly to the 9 tier-appearance armor slots.
func ApplyProactiveBagFodder(
	char wowthing.CharacterProfile,
	loadout map[int]UpgradedItem,
	budget BudgetSummary,
	mode Mode,
	rules SeasonRules,
	excludedInstanceIDs map[string]bool,
	armorAppearanceSlotsOnly bool,
	allowArmorItem func(wowthing.GearItem) bool,
	allowWeaponItem func(wowthing.GearItem) bool,
) (BudgetSummary, bool) {
	if mode != ModeAllCurrency || !budget.Affordable {
		return budget, false
	}

	// Copy budget defensively.
	out := budget
	out.CrestsSpent = make(map[int]int, len(budget.CrestsSpent)+4)
	for k, v := range budget.CrestsSpent {
		out.CrestsSpent[k] = v
	}
	out.Steps = append([]UpgradeStep(nil), budget.Steps...)
	out.Conversions = append([]CrestConversion(nil), budget.Conversions...)
	if len(budget.FodderCrestsSavedByCurrency) > 0 {
		out.FodderCrestsSavedByCurrency = make(map[int]int, len(budget.FodderCrestsSavedByCurrency))
		for k, v := range budget.FodderCrestsSavedByCurrency {
			out.FodderCrestsSavedByCurrency[k] = v
		}
	}

	// Compute post-upgrade item levels per InstanceID and track which items are equipped or already upgraded.
	equippedInst := make(map[string]bool, len(loadout))
	alreadyStepped := make(map[string]bool, len(budget.Steps))
	postIlvlByInst := make(map[string]int, len(loadout)+len(budget.Steps))
	for _, u := range loadout {
		if u.BaseItem.InstanceID != "" {
			equippedInst[u.BaseItem.InstanceID] = true
			postIlvlByInst[u.BaseItem.InstanceID] = u.TargetItemLvl
		}
	}
	for _, st := range budget.Steps {
		if st.InstanceID != "" {
			alreadyStepped[st.InstanceID] = true
			if st.ToItemLevel > postIlvlByInst[st.InstanceID] {
				postIlvlByInst[st.InstanceID] = st.ToItemLevel
			}
		}
	}

	// Build a virtual CharacterProfile reflecting post-loadout item levels so ResolveSlotHighWater
	// accurately accounts for dual slots (Rings, Trinkets, DW 1H) and 2H->1H/OH propagation.
	postChar := char
	postChar.EquippedItems = make(map[int]wowthing.GearItem, len(loadout))
	for s, u := range loadout {
		it := u.BaseItem
		it.ItemLevel = u.TargetItemLvl
		postChar.EquippedItems[s] = it
	}
	postChar.BagItems = make([]wowthing.GearItem, len(char.BagItems))
	for i, it := range char.BagItems {
		if ilvl, ok := postIlvlByInst[it.InstanceID]; ok && ilvl > it.ItemLevel {
			it.ItemLevel = ilvl
		}
		postChar.BagItems[i] = it
	}
	postHW := ResolveSlotHighWater(postChar)

	// Remaining gold and per-currency crest balances after the winning loadout.
	remGold := char.Gold - out.TotalGoldCost
	if remGold < 0 {
		remGold = 0
	}
	remBal := make(map[int]int, len(rules.Tracks))
	for _, tr := range rules.Tracks {
		if cb, ok := char.Currencies[tr.CrestCurrencyID]; ok && cb.Quantity > 0 {
			remBal[tr.CrestCurrencyID] = cb.Quantity
		}
	}
	for curID, spent := range out.CrestsSpent {
		remBal[curID] -= spent
		if remBal[curID] < 0 {
			remBal[curID] = 0
		}
	}
	// Note: any minted higher-tier conversion remainder is not added to lower tracks, which is conservative and exact.

	// Lower tracks to consider in descending priority: Champion (3) -> Veteran (2) -> Adventurer (1).
	lowerTracks := make([]TrackRule, 0, len(rules.Tracks))
	for _, tr := range rules.Tracks {
		if tr.TierOrder >= 1 && tr.TierOrder <= 3 && len(tr.ItemLevels) > 0 {
			lowerTracks = append(lowerTracks, tr)
		}
	}
	sort.Slice(lowerTracks, func(i, j int) bool {
		return lowerTracks[i].TierOrder > lowerTracks[j].TierOrder
	})

	eqR1 := postChar.EquippedItems[wowthing.SlotRing1]
	eqR2 := postChar.EquippedItems[wowthing.SlotRing2]

	addedAny := false

	for _, tr := range lowerTracks {
		capIlvl := tr.ItemLevels[len(tr.ItemLevels)-1]
		if capIlvl <= 0 || remBal[tr.CrestCurrencyID] <= 0 {
			continue
		}

		for {
			availCrests := remBal[tr.CrestCurrencyID]
			if availCrests <= 0 || remGold <= 0 {
				break
			}
			warbandDisc := HasWarbandDiscount(postChar, tr, postHW)

			// Gather all owned items (with post-upgrade ilvls) grouped by redundancy slot to count dual slots accurately.
			ownedByRSlot := make(map[int][]wowthing.GearItem)
			for _, it := range postChar.EquippedItems {
				if rs, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType); ok {
					ownedByRSlot[rs] = append(ownedByRSlot[rs], it)
				}
			}
			for _, it := range postChar.BagItems {
				if rs, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType); ok {
					ownedByRSlot[rs] = append(ownedByRSlot[rs], it)
				}
			}

			type proactivePlan struct {
				rSlot      int
				isTwoHand  bool
				totalCrest int
				totalGold  int64
				steps      []UpgradeStep
				bagIndices []int
				firstInst  string
			}

			var best *proactivePlan

			// Evaluate every redundancy slot currently below capIlvl.
			candidateRSlots := []int{
				wowthing.RedundancyTwohand,
				wowthing.RedundancyHead, wowthing.RedundancyNeck, wowthing.RedundancyShoulder,
				wowthing.RedundancyChest, wowthing.RedundancyWaist, wowthing.RedundancyLegs,
				wowthing.RedundancyFeet, wowthing.RedundancyWrist, wowthing.RedundancyHand,
				wowthing.RedundancyCloak, wowthing.RedundancyFinger, wowthing.RedundancyTrinket,
				wowthing.RedundancyMainhandWeapon, wowthing.RedundancyOnehandWeapon, wowthing.RedundancyOffhand,
			}
			if armorAppearanceSlotsOnly {
				candidateRSlots = []int{
					wowthing.RedundancyHead, wowthing.RedundancyShoulder, wowthing.RedundancyCloak,
					wowthing.RedundancyChest, wowthing.RedundancyWrist, wowthing.RedundancyHand,
					wowthing.RedundancyWaist, wowthing.RedundancyLegs, wowthing.RedundancyFeet,
				}
			}

			for _, rSlot := range candidateRSlots {
				slotHW := postHW[rSlot]
				if slotHW >= capIlvl {
					continue
				}
				// Skip weapon slots if 2H watermark already covers them, or if 2H itself isn't equippable.
				if rSlot == wowthing.RedundancyTwohand && !classCanEquip2HWeapon(char.ClassID, 1) && !classCanEquip2HWeapon(char.ClassID, 5) && !classCanEquip2HWeapon(char.ClassID, 6) && !classCanEquip2HWeapon(char.ClassID, 8) && !classCanEquip2HWeapon(char.ClassID, 10) && !classCanEquip2HWeapon(char.ClassID, 2) && !classCanEquip2HWeapon(char.ClassID, 3) && !classCanEquip2HWeapon(char.ClassID, 18) {
					continue
				}

				isDual := rSlot == wowthing.RedundancyFinger ||
					rSlot == wowthing.RedundancyTrinket ||
					(rSlot == wowthing.RedundancyOnehandWeapon && classCanDualWield1H(char.ClassID))
				requiredCount := 1
				if isDual {
					requiredCount = 2
				}

				alreadyCount := 0
				alreadyUniqueIDs := make(map[int]bool)
				for _, it := range ownedByRSlot[rSlot] {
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
					continue
				}

				type bagCand struct {
					bagIdx   int
					isUnique bool
					step     UpgradeStep
				}
				cands := make([]bagCand, 0)
				for bi, it := range postChar.BagItems {
					if it.ItemID <= 0 || it.InstanceID == "" || excludedInstanceIDs[it.InstanceID] {
						continue
					}
					if equippedInst[it.InstanceID] || alreadyStepped[it.InstanceID] {
						continue
					}
					rs, ok := wowthing.RedundancySlotForInventoryType(it.InventoryType)
					if !ok || rs != rSlot {
						continue
					}
					// Verify class can equip this bag item so WoW's Item Upgrader actually updates the slot watermark.
					if rSlot == wowthing.RedundancyTwohand {
						if it.ClassID != 2 || it.SubclassID == 19 || !classCanEquip2HWeapon(char.ClassID, it.SubclassID) {
							continue
						}
					} else if it.ClassID == 2 {
						if allowWeaponItem != nil && !allowWeaponItem(it) {
							continue
						}
					} else {
						if allowArmorItem != nil && !allowArmorItem(it) {
							continue
						}
					}
					if it.Upgrade == nil || !it.Upgrade.CurrentSeason || it.Upgrade.TrackID != tr.TrackID {
						continue
					}
					if it.ItemLevel <= 0 || it.ItemLevel >= capIlvl || it.ItemLevel < tr.ItemLevels[0]-5 {
						continue
					}
					if it.Upgrade.CurrentRank <= 0 || it.Upgrade.CurrentRank >= it.Upgrade.MaxRank {
						continue
					}
					uniq := isUniqueSlotItem(rSlot, it, eqR1, eqR2)
					if uniq && alreadyUniqueIDs[it.ItemID] {
						continue
					}

					maxRank := it.Upgrade.MaxRank
					if maxRank > len(tr.ItemLevels) {
						maxRank = len(tr.ItemLevels)
					}
					cumCrests := 0
					var cumGold int64
					targetRank := 0
					targetIlvl := it.ItemLevel
					for rk := it.Upgrade.CurrentRank + 1; rk <= maxRank; rk++ {
						ilvl := rankItemLevel(tr, it.ItemLevel, it.Upgrade.CurrentRank, rk)
						stepCrest := 0
						if ilvl > slotHW {
							stepCrest = tr.CrestsPerRank
							if warbandDisc && rules.WarbandDiscountPct > 0 {
								stepCrest = int(math.Floor(float64(stepCrest) * float64(100-rules.WarbandDiscountPct) / 100.0))
							}
						}
						cumCrests += stepCrest
						cumGold += tr.GoldPerRank
						if ilvl >= capIlvl {
							targetRank = rk
							targetIlvl = ilvl
							break
						}
					}
					if targetRank == 0 || targetIlvl < capIlvl || cumCrests <= 0 {
						continue
					}
					cands = append(cands, bagCand{
						bagIdx:   bi,
						isUnique: uniq,
						step: UpgradeStep{
							InstanceID:        it.InstanceID,
							ItemID:            it.ItemID,
							ItemName:          it.Name,
							SlotName:          bootstrapSlotLabel(rSlot),
							TrackName:         tr.Name,
							FromRank:          it.Upgrade.CurrentRank,
							ToRank:            targetRank,
							FromItemLevel:     it.ItemLevel,
							ToItemLevel:       targetIlvl,
							CrestCurrency:     tr.CrestCurrencyID,
							CrestName:         tr.CrestName,
							CrestCost:         cumCrests,
							GoldCost:          cumGold,
							IsBootstrap:       true,
							IsProactiveFodder: true,
						},
					})
				}

				if len(cands) < missing {
					continue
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

				chosenSteps := make([]UpgradeStep, 0, missing)
				chosenBagIdxs := make([]int, 0, missing)
				usedUnique := make(map[int]bool, missing)
				totalCrest := 0
				var totalGold int64
				for _, c := range cands {
					if c.isUnique && usedUnique[c.step.ItemID] {
						continue
					}
					if c.isUnique {
						usedUnique[c.step.ItemID] = true
					}
					chosenSteps = append(chosenSteps, c.step)
					chosenBagIdxs = append(chosenBagIdxs, c.bagIdx)
					totalCrest += c.step.CrestCost
					totalGold += c.step.GoldCost
					if len(chosenSteps) == missing {
						break
					}
				}
				if len(chosenSteps) < missing {
					continue
				}
				if totalCrest > availCrests || totalGold > remGold {
					continue
				}

				candPlan := proactivePlan{
					rSlot:      rSlot,
					isTwoHand:  rSlot == wowthing.RedundancyTwohand,
					totalCrest: totalCrest,
					totalGold:  totalGold,
					steps:      chosenSteps,
					bagIndices: chosenBagIdxs,
					firstInst:  chosenSteps[0].InstanceID,
				}
				if best == nil ||
					candPlan.totalCrest < best.totalCrest ||
					(candPlan.totalCrest == best.totalCrest && candPlan.isTwoHand && !best.isTwoHand) ||
					(candPlan.totalCrest == best.totalCrest && candPlan.isTwoHand == best.isTwoHand && candPlan.totalGold < best.totalGold) ||
					(candPlan.totalCrest == best.totalCrest && candPlan.isTwoHand == best.isTwoHand && candPlan.totalGold == best.totalGold && candPlan.firstInst < best.firstInst) {
					cp := candPlan
					best = &cp
				}
			}

			if best == nil {
				break
			}

			// Commit the chosen proactive bag-fodder upgrade plan.
			remBal[tr.CrestCurrencyID] -= best.totalCrest
			remGold -= best.totalGold
			out.TotalGoldCost += best.totalGold
			out.CrestsSpent[tr.CrestCurrencyID] += best.totalCrest
			for idx, st := range best.steps {
				alreadyStepped[st.InstanceID] = true
				bi := best.bagIndices[idx]
				postChar.BagItems[bi].ItemLevel = st.ToItemLevel
				out.Steps = append(out.Steps, st)
			}
			postHW = ResolveSlotHighWater(postChar)
			addedAny = true
		}
	}

	return out, addedAny
}

