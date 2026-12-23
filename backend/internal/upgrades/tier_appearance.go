package upgrades

import (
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
// armor slots satisfies that slot's max-rank (6/6) requirement for p.RequiredMaxOrder.
func (p TierAppearancePlan) ChoiceSatisfiesSlot(slot int, u UpgradedItem, rules SeasonRules) bool {
	if !p.Active || !IsTierAppearanceSlot(slot) {
		return true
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

// ApplyAppearanceCatalyst spends leftover Matrix Catalyst charges on eligible non-catalyzed armor
// pieces across all 9 tier-appearance slots strictly AFTER the loadout has achieved 4-piece class
// tier set bonus. Because Midnight S2 Matrix Catalyst preserves exact secondary stats and sockets
// via redirected_base_stats, catalyzing non-set slots or a 5th tier slot never changes DPS/HPS.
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

	selectedNames := make(map[string]bool, len(s.Tracks))
	for _, name := range s.Tracks {
		selectedNames[strings.ToLower(name)] = true
	}

	type candidateSlot struct {
		slot        int
		item        UpgradedItem
		def         TierItemDef
		isMaxRank   bool
		isTierSlot  bool
		orderIndex  int
	}
	var cands []candidateSlot
	for idx, slot := range TierAppearanceSlots {
		u, ok := loadout[slot]
		if !ok || u.BaseItem.ItemID <= 0 {
			continue
		}
		if u.Catalyzed || IsCatalystResultItem(u.EffectiveItemID()) {
			continue
		}
		track, itemSlot, eligible := isEligibleTierAppearanceBaseItem(u.BaseItem, rules)
		if !eligible || itemSlot != slot {
			continue
		}
		// Matrix Catalyst in WoW requires Veteran track or higher (TierOrder >= 2).
		if track.TierOrder < 2 || !selectedNames[strings.ToLower(track.Name)] {
			continue
		}
		def, hasDef := CatalystItemForClassAndSlot(char.ClassID, slot)
		if !hasDef {
			continue
		}
		maxRank := effectiveMaxRankForTrack(u.BaseItem, track)
		cands = append(cands, candidateSlot{
			slot:       slot,
			item:       u,
			def:        def,
			isMaxRank:  maxRank > 0 && u.TargetRank >= maxRank,
			isTierSlot: IsTierSlot(slot),
			orderIndex: idx,
		})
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
		if cands[i].item.TargetItemLvl != cands[j].item.TargetItemLvl {
			return cands[i].item.TargetItemLvl > cands[j].item.TargetItemLvl
		}
		if cands[i].item.TargetRank != cands[j].item.TargetRank {
			return cands[i].item.TargetRank > cands[j].item.TargetRank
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
	applied := 0
	for _, c := range cands {
		if applied >= remaining {
			break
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

	budget := CheckLoadoutBudgetWithCatalyst(updated, mode, rules, char.Gold, char.Currencies, maxCharges)
	for i := range budget.CatalystSteps {
		if appearanceInstIDs[budget.CatalystSteps[i].InstanceID] {
			budget.CatalystSteps[i].ForAppearance = true
		}
	}
	return updated, budget, true
}
