package simc

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// CandidateLoadout is a single legal, budget-feasible gear+upgrade combination to simulate.
type CandidateLoadout struct {
	ID     string                        `json:"id"`
	Slots  map[int]upgrades.UpgradedItem `json:"slots"`
	Budget upgrades.BudgetSummary        `json:"budget"`
}

// OptimizeOptions controls candidate generation and pruning bounds.
type OptimizeOptions struct {
	Mode                upgrades.Mode                  `json:"mode"`
	MaxCombinations     int                            `json:"maxCombinations"`
	ExcludedInstanceIDs map[string]bool                `json:"excludedInstanceIds,omitempty"`
	PinnedBySlot        map[int]string                 `json:"pinnedBySlot,omitempty"` // slot -> instanceId
	Catalyst            upgrades.CatalystOptions       `json:"catalyst,omitempty"`
	TierAppearance      upgrades.TierAppearanceOptions `json:"tierAppearance,omitempty"`
	BagFodder           upgrades.BagFodderOptions      `json:"bagFodder,omitempty"`
	CrossSpec           CrossSpecProtection            `json:"-"`
}

func buildTierAppearancePlanForChar(
	char wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	slotHW map[int]int,
	opts OptimizeOptions,
) upgrades.TierAppearancePlan {
	return upgrades.BuildTierAppearancePlan(
		char,
		opts.Mode,
		rules,
		slotHW,
		opts.ExcludedInstanceIDs,
		opts.TierAppearance,
		func(it wowthing.GearItem) bool {
			return IsArmorEquippable(it, char.ClassID) && isBagItemViable(it, char, rules)
		},
	)
}

func effectiveItemUpgradeMode(item wowthing.GearItem, baseMode upgrades.Mode, rules upgrades.SeasonRules, plan upgrades.TierAppearancePlan) upgrades.Mode {
	if plan.Active && !plan.CanEverSatisfyAll && !plan.IsTargetItem(item, rules) {
		return upgrades.ModeGoldOnly
	}
	return baseMode
}

// GenerationResult reports the generated legal loadouts and whether deterministic pre-pruning was applied.
type GenerationResult struct {
	Candidates       []CandidateLoadout
	RawSearchSpace   int
	Pruned           bool
	PruneExplanation string
}

// singleSlotMappings lists all single-slot armor/jewelry inventory types mapped to InventorySlot.
var singleSlotToInvType = []struct {
	slot     int
	invTypes []int
}{
	{wowthing.SlotHead, []int{wowthing.InvHead}},
	{wowthing.SlotNeck, []int{wowthing.InvNeck}},
	{wowthing.SlotShoulders, []int{wowthing.InvShoulders}},
	{wowthing.SlotBack, []int{wowthing.InvBack}},
	{wowthing.SlotChest, []int{wowthing.InvChest, wowthing.InvChest2}},
	{wowthing.SlotWrist, []int{wowthing.InvWrist}},
	{wowthing.SlotHands, []int{wowthing.InvHands}},
	{wowthing.SlotWaist, []int{wowthing.InvWaist}},
	{wowthing.SlotLegs, []int{wowthing.InvLegs}},
	{wowthing.SlotFeet, []int{wowthing.InvFeet}},
}

// VariantKey uniquely identifies an item instance at a specific target upgrade rank and Catalyst state.
func VariantKey(u upgrades.UpgradedItem) string {
	if u.Catalyzed {
		return fmt.Sprintf("%s@%d#cat", u.BaseItem.InstanceID, u.TargetRank)
	}
	return fmt.Sprintf("%s@%d", u.BaseItem.InstanceID, u.TargetRank)
}

func lookupVariantDPS(u upgrades.UpgradedItem, variantDPS map[string]float64) float64 {
	if len(variantDPS) == 0 {
		return 0
	}
	if v, ok := variantDPS[VariantKey(u)]; ok {
		return v
	}
	// Midnight S2 catalyzed pieces retain the original item's exact stats via redirected_base_stats,
	// so if only the base variant was screened in Stage 0, inherit its measured stat-weight DPS delta.
	if u.Catalyzed {
		return variantDPS[fmt.Sprintf("%s@%d", u.BaseItem.InstanceID, u.TargetRank)]
	}
	return 0
}

// WeaponComboKey uniquely identifies a complete weapon setup (2H, MH+OH, or DW 1H+1H) for Stage 0 scoring.
func WeaponComboKey(m map[int]upgrades.UpgradedItem) string {
	mh, hasMH := m[wowthing.SlotMainHand]
	oh, hasOH := m[wowthing.SlotOffHand]
	if hasMH && hasOH {
		return "w:" + VariantKey(mh) + "+" + VariantKey(oh)
	}
	if hasMH {
		return "w:" + VariantKey(mh)
	}
	if hasOH {
		return "w:+" + VariantKey(oh)
	}
	return "w:"
}

// isRingUniqueEquipped returns true for non-crafted retail WoW rings that cannot be dual-equipped
// with an identical ItemID (unless the character already has two copies equipped in-game).
func isRingUniqueEquipped(it wowthing.GearItem, eq1, eq2 wowthing.GearItem) bool {
	if it.Unique == 1 {
		return true
	}
	if it.CraftedQuality > 0 || len(it.CraftedStats) > 0 {
		return false
	}
	if eq1.ItemID == it.ItemID && eq2.ItemID == it.ItemID && eq1.InstanceID != "" && eq1.InstanceID != eq2.InstanceID {
		return false
	}
	return true
}

// isBagItemSpecCompatible filters out bag trinkets whose primary stat strictly excludes the active spec
// (e.g., pure Intellect healer/caster trinkets on an Agility Brewmaster).
func isBagItemSpecCompatible(it wowthing.GearItem, specID int) bool {
	if it.InventoryType == wowthing.InvTrinket && !IsPrimaryStatCompatible(it.PrimaryStat, specID) {
		return false
	}
	return true
}

// isBagItemViable skips obviously obsolete legacy/old-expansion items in bags (e.g. ilvl 50-150
// artifacts/legendaries/timewalking gear on a level-90 Midnight character) which can never beat
// current-expansion gear and frequently trigger upstream SimulationCraft crashes.
func isBagItemViable(it wowthing.GearItem, char wowthing.CharacterProfile, rules upgrades.SeasonRules) bool {
	if it.ItemID <= 0 {
		return false
	}
	if it.Quality > 0 && it.Quality < 2 {
		return false
	}
	if char.EquippedItemLevel < 200 || it.ItemLevel <= 0 {
		return true
	}
	maxPotential := it.ItemLevel
	if it.Upgrade != nil {
		if tr, ok := rules.TrackByID(it.Upgrade.TrackID); ok && len(tr.ItemLevels) > 0 {
			if top := tr.ItemLevels[len(tr.ItemLevels)-1]; top > maxPotential {
				maxPotential = top
			}
		}
	}
	// Allow wider margin for trinkets (80 ilvls) and 60 ilvls for other slots.
	margin := 60
	if it.InventoryType == wowthing.InvTrinket {
		margin = 80
	}
	return maxPotential >= char.EquippedItemLevel-margin
}

// EstimateRawSearchSpace returns an approximate Cartesian size of candidate choices across all slots
// without enumerating every combination, so the runner can decide whether to run Stage 0 per-slot screening.
func EstimateRawSearchSpace(char wowthing.CharacterProfile, rules upgrades.SeasonRules, opts OptimizeOptions) int {
	slotHW := upgrades.ResolveSlotHighWater(char)
	tierAppPlan := buildTierAppearancePlanForChar(char, rules, slotHW, opts)
	variantsByInv := make(map[int]int)
	weapons := 0
	for _, slot := range equippedSlotOrder {
		if it, ok := char.EquippedItems[slot]; ok && it.ItemID > 0 {
			itemMode := effectiveItemUpgradeMode(it, opts.Mode, rules, tierAppPlan)
			n := len(upgrades.CandidateUpgradesWithCatalyst(it, itemMode, rules, slotHW, char, opts.Catalyst))
			if isWeaponInvType(it.InventoryType) {
				weapons += n
			} else {
				variantsByInv[it.InventoryType] += n
			}
		}
	}
	for _, it := range char.BagItems {
		if it.ItemID <= 0 || opts.ExcludedInstanceIDs[it.InstanceID] || !IsArmorEquippable(it, char.ClassID) || !isBagItemViable(it, char, rules) || !isBagItemSpecCompatible(it, char.ActiveSpecID) {
			continue
		}
		itemMode := effectiveItemUpgradeMode(it, opts.Mode, rules, tierAppPlan)
		n := len(upgrades.CandidateUpgradesWithCatalyst(it, itemMode, rules, slotHW, char, opts.Catalyst))
		if isWeaponInvType(it.InventoryType) {
			if ClassifyWeapon(it, char.ActiveSpecID) != "" {
				weapons += n
			}
		} else {
			variantsByInv[it.InventoryType] += n
		}
	}
	space := 1
	for _, m := range singleSlotToInvType {
		cnt := 0
		for _, invT := range m.invTypes {
			cnt += variantsByInv[invT]
		}
		if cnt > 1 {
			space *= cnt
			if space > 1_000_000 {
				return 1_000_000
			}
		}
	}
	for _, pairInv := range []int{wowthing.InvFinger, wowthing.InvTrinket} {
		if n := variantsByInv[pairInv]; n > 2 {
			pairs := (n * (n - 1)) / 2
			space *= pairs
			if space > 1_000_000 {
				return 1_000_000
			}
		}
	}
	if weapons > 1 {
		space *= weapons
		if space > 1_000_000 {
			return 1_000_000
		}
	}
	return space
}

// Stage0ReferenceCharacter returns a copy of char suitable for Stage 0 per-slot screening.
// If the character's currently equipped main-hand weapon is illegal or primary-stat-mismatched
// for ActiveSpecID (e.g., an Arms Warrior logged out with a 1H Prot axe, or a Brewmaster Monk
// wearing Mistweaver Intellect weapons), it substitutes the highest-ilvl legal spec weapon from
// bags so Stage 0 measures accurate spec stat weights instead of crippled-weapon stat weights.
func Stage0ReferenceCharacter(char wowthing.CharacterProfile, rules upgrades.SeasonRules, opts OptimizeOptions) wowthing.CharacterProfile {
	mh, hasMH := char.EquippedItems[wowthing.SlotMainHand]
	oh, hasOH := char.EquippedItems[wowthing.SlotOffHand]
	mhOK := hasMH && ClassifyWeapon(mh, char.ActiveSpecID) != "" && IsPrimaryStatCompatible(mh.PrimaryStat, char.ActiveSpecID)
	ohOK := !hasOH || (ClassifyWeapon(oh, char.ActiveSpecID) != "" && IsPrimaryStatCompatible(oh.PrimaryStat, char.ActiveSpecID))
	if mhOK && ohOK {
		return char
	}

	slotHW := upgrades.ResolveSlotHighWater(char)
	var weaponVariants []upgrades.UpgradedItem
	for _, slot := range equippedSlotOrder {
		if it, ok := char.EquippedItems[slot]; ok && it.ItemID > 0 && isWeaponInvType(it.InventoryType) {
			if ClassifyWeapon(it, char.ActiveSpecID) != "" {
				weaponVariants = append(weaponVariants, upgrades.CandidateUpgrades(it, opts.Mode, rules, slotHW, char)...)
			}
		}
	}
	for _, it := range char.BagItems {
		if it.ItemID <= 0 || opts.ExcludedInstanceIDs[it.InstanceID] || !isBagItemViable(it, char, rules) || !isWeaponInvType(it.InventoryType) {
			continue
		}
		if ClassifyWeapon(it, char.ActiveSpecID) != "" {
			weaponVariants = append(weaponVariants, upgrades.CandidateUpgrades(it, opts.Mode, rules, slotHW, char)...)
		}
	}
	weaponRules := GetSpecWeaponRules(char.ActiveSpecID)
	cleanWeapons := pruneDominatedVariantsMaxCopies(weaponVariants, weaponMaxCopies(weaponRules), false)
	combos := buildWeaponCombinations(
		cleanWeapons, char, nil, 12,
		opts.PinnedBySlot[wowthing.SlotMainHand], opts.PinnedBySlot[wowthing.SlotOffHand],
	)
	if len(combos) == 0 {
		return char
	}
	sort.SliceStable(combos, func(i, j int) bool {
		return weaponComboScore(combos[i]) > weaponComboScore(combos[j])
	})
	best := combos[0]
	// Only substitute if the best weapon combo is actually primary-stat compatible.
	bestMH, ok := best[wowthing.SlotMainHand]
	if !ok || !IsPrimaryStatCompatible(bestMH.BaseItem.PrimaryStat, char.ActiveSpecID) {
		return char
	}

	ref := char
	ref.EquippedItems = make(map[int]wowthing.GearItem, len(char.EquippedItems))
	for s, it := range char.EquippedItems {
		if s == wowthing.SlotMainHand || s == wowthing.SlotOffHand {
			continue
		}
		ref.EquippedItems[s] = it
	}
	for s, u := range best {
		it := u.BaseItem
		it.ItemLevel = u.TargetItemLvl
		it.BonusIDs = append([]int(nil), u.TargetBonusIDs...)
		ref.EquippedItems[s] = it
	}
	return ref
}

// BuildSingleSlotScreenCandidates generates one fast screening profileset per individual item/upgrade
// variant (swapping only that item's slot relative to currently equipped gear). This lets Stage 0
// measure real DPS per candidate in seconds before building cross-slot combinations.
func BuildSingleSlotScreenCandidates(
	char wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	opts OptimizeOptions,
) ([]CandidateLoadout, map[string]string) {
	slotHW := upgrades.ResolveSlotHighWater(char)
	tierAppPlan := buildTierAppearancePlanForChar(char, rules, slotHW, opts)

	baseline := make(map[int]upgrades.UpgradedItem, len(char.EquippedItems))
	for slot, it := range char.EquippedItems {
		rank := 0
		if it.Upgrade != nil {
			rank = it.Upgrade.CurrentRank
		}
		baseline[slot] = upgrades.UpgradedItem{
			BaseItem:       it,
			TargetRank:     rank,
			TargetItemLvl:  it.ItemLevel,
			TargetBonusIDs: append([]int(nil), it.BonusIDs...),
		}
	}

	allItems := make([]wowthing.GearItem, 0, len(char.EquippedItems)+len(char.BagItems))
	for _, slot := range equippedSlotOrder {
		if it, ok := char.EquippedItems[slot]; ok && it.ItemID > 0 {
			allItems = append(allItems, it)
		}
	}
	for _, it := range char.BagItems {
		if it.ItemID <= 0 || opts.ExcludedInstanceIDs[it.InstanceID] || !IsArmorEquippable(it, char.ClassID) || !isBagItemViable(it, char, rules) || !isBagItemSpecCompatible(it, char.ActiveSpecID) {
			continue
		}
		allItems = append(allItems, it)
	}

	var screenCands []CandidateLoadout
	candToVariant := make(map[string]string)
	seenVariant := make(map[string]bool)
	var weaponVariants []upgrades.UpgradedItem

	// For bag rings and trinkets, screen against whichever currently equipped slot has the lower ilvl
	// so every bag ring/trinket is scored on a consistent baseline.
	bagRingSlot := wowthing.SlotRing1
	otherRingSlot := wowthing.SlotRing2
	if eq1, ok1 := char.EquippedItems[wowthing.SlotRing1]; ok1 {
		if eq2, ok2 := char.EquippedItems[wowthing.SlotRing2]; ok2 && eq2.ItemLevel < eq1.ItemLevel {
			bagRingSlot = wowthing.SlotRing2
			otherRingSlot = wowthing.SlotRing1
		}
	}
	bagTrinketSlot := wowthing.SlotTrinket1
	otherTrinketSlot := wowthing.SlotTrinket2
	if eq1, ok1 := char.EquippedItems[wowthing.SlotTrinket1]; ok1 {
		if eq2, ok2 := char.EquippedItems[wowthing.SlotTrinket2]; ok2 && eq2.ItemLevel < eq1.ItemLevel {
			bagTrinketSlot = wowthing.SlotTrinket2
			otherTrinketSlot = wowthing.SlotTrinket1
		}
	}

	type pairedProbe struct {
		item upgrades.UpgradedItem
		vk   string
	}
	ringProbesByInst := make(map[string]pairedProbe)
	trinketProbesByInst := make(map[string]pairedProbe)

	for _, it := range allItems {
		itemMode := effectiveItemUpgradeMode(it, opts.Mode, rules, tierAppPlan)
		if isWeaponInvType(it.InventoryType) {
			if ClassifyWeapon(it, char.ActiveSpecID) != "" {
				weaponVariants = append(weaponVariants, upgrades.CandidateUpgrades(it, itemMode, rules, slotHW, char)...)
			}
			continue
		}
		targetSlot := defaultSlotForItem(it)
		screenedInOtherSlot := 0
		if it.Source != "equipped" {
			if it.InventoryType == wowthing.InvFinger {
				targetSlot = bagRingSlot
				if eqOther, ok := char.EquippedItems[otherRingSlot]; ok && eqOther.ItemID == it.ItemID &&
					isRingUniqueEquipped(it, char.EquippedItems[bagRingSlot], eqOther) {
					targetSlot = otherRingSlot
					screenedInOtherSlot = otherRingSlot
				}
			} else if it.InventoryType == wowthing.InvTrinket {
				targetSlot = bagTrinketSlot
				if eqOther, ok := char.EquippedItems[otherTrinketSlot]; ok && eqOther.ItemID == it.ItemID {
					targetSlot = otherTrinketSlot
					screenedInOtherSlot = otherTrinketSlot
				}
			}
		}
		if targetSlot == 0 {
			continue
		}
		rawCands := upgrades.CandidateUpgrades(it, itemMode, rules, slotHW, char)
		if tierAppPlan.Active {
			rawCands = append(rawCands, upgrades.TierAppearanceSlotBootstrapVariants(
				char, it, rules, slotHW, opts.ExcludedInstanceIDs, tierAppPlan,
				func(bg wowthing.GearItem) bool {
					return IsArmorEquippable(bg, char.ClassID) && isBagItemViable(bg, char, rules)
				},
			)...)
		}
		for _, u := range pruneDominatedVariants(rawCands, false) {
			vk := VariantKey(u)
			if seenVariant[vk] {
				continue
			}

			// Skip the exact currently equipped baseline variant (already measured as baseline actor).
			if eq, ok := char.EquippedItems[targetSlot]; ok && eq.InstanceID == u.BaseItem.InstanceID && u.TargetItemLvl == eq.ItemLevel {
				seenVariant[vk] = true
				continue
			}

			snap := make(map[int]upgrades.UpgradedItem, len(baseline))
			for k, v := range baseline {
				snap[k] = v
			}
			snap[targetSlot] = u

			// Ensure individual variant is affordable by itself before marking VariantKey as screened.
			b := upgrades.CheckLoadoutBudgetForChar(char, snap, opts.Mode, rules, slotHW, 0)
			if !b.Affordable {
				continue
			}
			seenVariant[vk] = true

			id := fmt.Sprintf("s_%d", len(screenCands)+1)
			screenCands = append(screenCands, CandidateLoadout{
				ID:     id,
				Slots:  snap,
				Budget: b,
			})
			if screenedInOtherSlot > 0 {
				candToVariant[id] = pairedSlotOtherVariantKey(screenedInOtherSlot, vk)
			} else {
				candToVariant[id] = vk
			}

			// Record screened bag rings and trinkets as candidate probes for calibrating the
			// second equipped slot's true DPS/HPS relative to the first equipped slot.
			if it.Source != "equipped" && it.InstanceID != "" && screenedInOtherSlot == 0 {
				if it.InventoryType == wowthing.InvFinger {
					if prev, exists := ringProbesByInst[it.InstanceID]; !exists || u.TargetItemLvl > prev.item.TargetItemLvl {
						ringProbesByInst[it.InstanceID] = pairedProbe{item: u, vk: vk}
					}
				} else if it.InventoryType == wowthing.InvTrinket {
					if prev, exists := trinketProbesByInst[it.InstanceID]; !exists || u.TargetItemLvl > prev.item.TargetItemLvl {
						trinketProbesByInst[it.InstanceID] = pairedProbe{item: u, vk: vk}
					}
				}
			}
		}
	}

	// Paired-slot calibration probes: bag rings/trinkets were all screened by replacing bagSlot
	// (e.g., a weak trinket1), which leaves the opposite equipped slot (otherSlot, e.g., a strong
	// trinket2) unmeasured at 0.0 and would otherwise double-count replacing bagSlot when pairing
	// two bag items. Testing up to 2 bag probes in otherSlot as well lets ResolveStage0VariantScores
	// compute the exact offset V(otherSlot) - V(bagSlot) = delta(probe in bagSlot) - delta(probe in otherSlot).
	addPairedCalibrationProbes := func(bagSlot, otherSlot int, probesByInst map[string]pairedProbe, isTrinket bool) {
		eqBag, hasBag := char.EquippedItems[bagSlot]
		eqOther, hasOther := char.EquippedItems[otherSlot]
		if !hasBag || !hasOther || eqBag.ItemID <= 0 || eqOther.ItemID <= 0 || len(probesByInst) == 0 {
			return
		}
		probes := make([]pairedProbe, 0, len(probesByInst))
		for _, p := range probesByInst {
			probes = append(probes, p)
		}
		sort.SliceStable(probes, func(i, j int) bool {
			if probes[i].item.TargetItemLvl != probes[j].item.TargetItemLvl {
				return probes[i].item.TargetItemLvl > probes[j].item.TargetItemLvl
			}
			return probes[i].vk < probes[j].vk
		})
		added := 0
		for _, p := range probes {
			if added >= 2 {
				break
			}
			// Skip probes that cannot legally be equipped in both slots (e.g. duplicate unique item ID).
			if p.item.BaseItem.InstanceID == eqBag.InstanceID || p.item.BaseItem.InstanceID == eqOther.InstanceID {
				continue
			}
			if isTrinket {
				if p.item.BaseItem.ItemID == eqBag.ItemID || p.item.BaseItem.ItemID == eqOther.ItemID {
					continue
				}
			} else if isRingUniqueEquipped(p.item.BaseItem, eqBag, eqOther) {
				if p.item.BaseItem.ItemID == eqBag.ItemID || p.item.BaseItem.ItemID == eqOther.ItemID {
					continue
				}
			}
			snap := make(map[int]upgrades.UpgradedItem, len(baseline))
			for k, v := range baseline {
				snap[k] = v
			}
			snap[otherSlot] = p.item
			if !isLoadoutGloballyLegal(snap) {
				continue
			}
			b := upgrades.CheckLoadoutBudgetForChar(char, snap, opts.Mode, rules, slotHW, 0)
			if !b.Affordable {
				continue
			}
			id := fmt.Sprintf("s_%d", len(screenCands)+1)
			screenCands = append(screenCands, CandidateLoadout{
				ID:     id,
				Slots:  snap,
				Budget: b,
			})
			candToVariant[id] = pairedSlotCalibrationKey(otherSlot, p.vk)
			added++
		}
	}
	addPairedCalibrationProbes(bagRingSlot, otherRingSlot, ringProbesByInst, false)
	addPairedCalibrationProbes(bagTrinketSlot, otherTrinketSlot, trinketProbesByInst, true)

	// Screen complete legal weapon setups (2H, MH+OH, DW 1H+1H) together so 2H weapons and 1H+1H / MH+OH
	// pairs are compared accurately on true DPS delta with zero double-counting.
	weaponRules := GetSpecWeaponRules(char.ActiveSpecID)
	cleanWeapons := pruneDominatedVariantsMaxCopies(weaponVariants, weaponMaxCopies(weaponRules), false)
	_, _, _, _, isWeaponComboAffordable := buildCrestBudgetHelper(char, rules, opts.Mode, slotHW)
	baseWeaponMap := make(map[int]upgrades.UpgradedItem, 2)
	if mh, ok := baseline[wowthing.SlotMainHand]; ok {
		baseWeaponMap[wowthing.SlotMainHand] = mh
	}
	if oh, ok := baseline[wowthing.SlotOffHand]; ok {
		baseWeaponMap[wowthing.SlotOffHand] = oh
	}
	baseWeaponKey := WeaponComboKey(baseWeaponMap)
	weaponScreenMode := opts.Mode
	if tierAppPlan.Active && !tierAppPlan.CanEverSatisfyAll {
		weaponScreenMode = upgrades.ModeGoldOnly
	}
	for _, wCombo := range buildWeaponCombinationsWithFilter(
		cleanWeapons, char, nil, 24,
		opts.PinnedBySlot[wowthing.SlotMainHand], opts.PinnedBySlot[wowthing.SlotOffHand],
		weaponScreenMode, rules, slotHW, isWeaponComboAffordable,
	) {
		wk := WeaponComboKey(wCombo)
		if wk == baseWeaponKey || seenVariant[wk] {
			continue
		}
		seenVariant[wk] = true

		snap := make(map[int]upgrades.UpgradedItem, len(baseline))
		for k, v := range baseline {
			snap[k] = v
		}
		delete(snap, wowthing.SlotMainHand)
		delete(snap, wowthing.SlotOffHand)
		for s, u := range wCombo {
			snap[s] = u
		}

		b := upgrades.CheckLoadoutBudgetForChar(char, snap, opts.Mode, rules, slotHW, 0)
		if !b.Affordable {
			continue
		}

		id := fmt.Sprintf("s_%d", len(screenCands)+1)
		screenCands = append(screenCands, CandidateLoadout{
			ID:     id,
			Slots:  snap,
			Budget: b,
		})
		candToVariant[id] = wk
	}

	return screenCands, candToVariant
}

func defaultSlotForItem(it wowthing.GearItem) int {
	if it.Source == "equipped" && wowthing.SlotName(it.Slot) != "" {
		return it.Slot
	}
	switch it.InventoryType {
	case wowthing.InvHead:
		return wowthing.SlotHead
	case wowthing.InvNeck:
		return wowthing.SlotNeck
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
	case wowthing.InvFinger:
		return wowthing.SlotRing1
	case wowthing.InvTrinket:
		return wowthing.SlotTrinket1
	case wowthing.InvOneHand, wowthing.InvMainHand, wowthing.InvTwoHand, wowthing.InvRanged, wowthing.InvRanged2:
		return wowthing.SlotMainHand
	case wowthing.InvOffHand, wowthing.InvOffHand2, wowthing.InvHeldInOffHand:
		return wowthing.SlotOffHand
	default:
		return 0
	}
}

// GenerateLegalLoadouts enumerates legal, budget-feasible gear+upgrade combinations for a character.
// Enforces armor/weapon proficiency, 2H vs MH+OH exclusivity, unique-equipped limits (including
// 2-embellishment cap), and simultaneous shared crest+gold budget constraints (AC-004, AC-005, AC-007, AC-008).
func GenerateLegalLoadouts(
	char wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	opts OptimizeOptions,
) GenerationResult {
	return GenerateLegalLoadoutsWithScores(char, rules, opts, nil)
}

// GenerateLegalLoadoutsWithScores enumerates legal, budget-feasible combinations, optionally guided by
// Stage 0 per-variant simulated DPS scores so pruning retains the highest-DPS items across every slot.
func GenerateLegalLoadoutsWithScores(
	char wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	opts OptimizeOptions,
	variantDPS map[string]float64,
) GenerationResult {
	maxCombos := opts.MaxCombinations
	if maxCombos <= 0 {
		maxCombos = 250
	}

	slotHW := upgrades.ResolveSlotHighWater(char)
	maxCatalyst := upgrades.EffectiveCatalystCharges(char, rules, opts.Catalyst)

	// Gather all candidate GearItems (equipped + non-excluded equippable bag items).
	allItems := make([]wowthing.GearItem, 0, len(char.EquippedItems)+len(char.BagItems))
	for _, slot := range equippedSlotOrder {
		if it, ok := char.EquippedItems[slot]; ok && it.ItemID > 0 {
			allItems = append(allItems, it)
		}
	}
	for _, it := range char.BagItems {
		if it.ItemID <= 0 || opts.ExcludedInstanceIDs[it.InstanceID] {
			continue
		}
		if !IsArmorEquippable(it, char.ClassID) || !isBagItemViable(it, char, rules) || !isBagItemSpecCompatible(it, char.ActiveSpecID) {
			continue
		}
		allItems = append(allItems, it)
	}

	// Build upgraded (and optional Matrix Catalyst) variants for every candidate item.
	tierAppPlan := buildTierAppearancePlanForChar(char, rules, slotHW, opts)
	bagFodderOpts := opts.BagFodder.Sanitize()
	if opts.Mode != upgrades.ModeAllCurrency {
		bagFodderOpts = upgrades.BagFodderOptions{Mode: upgrades.BagFodderOff}
	}
	strictFodder := bagFodderOpts.IsStrict()
	preferFodderSavings := bagFodderOpts.IsPreferSavings()
	// When Tier Appearance Priority is active with unsatisfied armor slots, Strict Bag-Fodder Priority
	// scopes its discounted-slot requirements to the 9 tier-appearance armor slots so a fodder-eligible
	// Neck/Trinket/Weapon (which Tier Appearance blocks) can never deadlock full-price armor slots.
	strictFodderArmorOnly := strictFodder && tierAppPlan.Active && len(tierAppPlan.UnsatisfiedSlots) > 0
	holdFullPriceUntilAll9 := strictFodder && bagFodderOpts.IsHoldFullPriceUntilAll9() && tierAppPlan.Active && len(tierAppPlan.UnsatisfiedSlots) > 0
	variantsByInvType := make(map[int][]upgrades.UpgradedItem)
	weaponVariants := make([]upgrades.UpgradedItem, 0)

	for _, it := range allItems {
		itemMode := effectiveItemUpgradeMode(it, opts.Mode, rules, tierAppPlan)
		cands := upgrades.CandidateUpgradesWithCatalyst(it, itemMode, rules, slotHW, char, opts.Catalyst)
		if tierAppPlan.Active && !isWeaponInvType(it.InventoryType) {
			cands = append(cands, upgrades.TierAppearanceSlotBootstrapVariants(
				char, it, rules, slotHW, opts.ExcludedInstanceIDs, tierAppPlan,
				func(bg wowthing.GearItem) bool {
					return IsArmorEquippable(bg, char.ClassID) && isBagItemViable(bg, char, rules)
				},
			)...)
		}
		if isWeaponInvType(it.InventoryType) {
			if ClassifyWeapon(it, char.ActiveSpecID) != "" {
				weaponVariants = append(weaponVariants, cands...)
			}
			continue
		}
		variantsByInvType[it.InventoryType] = append(variantsByInvType[it.InventoryType], cands...)
	}

	// Build per-group option lists:
	// 1. Single slots (Head..Feet)
	// 2. Finger pair (Ring1, Ring2)
	// 3. Trinket pair (Trinket1, Trinket2)
	// 4. Weapon pair (MainHand, optional OffHand)
	groups := make([][]slotChoice, 0, 13)

	// Single armor/jewelry slots: start with a compact base cap of 3 (4 on Catalyst-eligible tier
	// slots), and automatically include every additional item in the slot that can reach >= the
	// item level of the last kept item so equal-ilvl contenders are never arbitrarily cut off.
	preserveZeroGold := char.Gold < 2000
	perSlotCap := 3
	for _, mapping := range singleSlotToInvType {
		var pool []upgrades.UpgradedItem
		for _, invT := range mapping.invTypes {
			pool = append(pool, variantsByInvType[invT]...)
		}
		pool = pruneDominatedVariantsWithGold(pool, true, preserveZeroGold)
		preserveCatalyst := maxCatalyst > 0 && upgrades.IsTierSlot(mapping.slot)
		slotCap := perSlotCap
		if preserveCatalyst && slotCap < 4 {
			slotCap = 4
		}
		var preserveTierAppFn func(upgrades.UpgradedItem) bool
		if tierAppPlan.Active && tierAppPlan.CanEverSatisfyAll && tierAppPlan.UnsatisfiedSlots[mapping.slot] {
			slot := mapping.slot
			preserveTierAppFn = func(u upgrades.UpgradedItem) bool {
				return tierAppPlan.ChoiceSatisfiesSlot(slot, u, rules)
			}
		} else if strictFodder {
			preserveTierAppFn = func(u upgrades.UpgradedItem) bool {
				_, disc, reachesMax := upgrades.IsItemDiscountedUpgradeOnTrack(u, rules, slotHW)
				return disc && reachesMax
			}
		}
		pool = applyPinAndCapWithPredicate(pool, char.EquippedItems[mapping.slot], opts.PinnedBySlot[mapping.slot], opts.Mode, slotCap, variantDPS, preserveCatalyst, preserveTierAppFn)
		if len(pool) == 0 {
			continue
		}
		choices := make([]slotChoice, 0, len(pool))
		for _, u := range pool {
			choices = append(choices, slotChoice{
				assignments: map[int]upgrades.UpgradedItem{mapping.slot: u},
				scoreIlvl:   u.TargetItemLvl,
				scoreDPS:    lookupVariantDPS(u, variantDPS),
			})
		}
		groups = append(groups, choices)
	}

	// Precompute compact crest budget arrays once so pair/weapon builders and the beam loop
	// can reject individually unaffordable multi-item pairs (e.g. MH 5/6 + OH 5/6 = 160 crests > 80)
	// before top-N capping lets impossible pairs crowd out affordable upgrades.
	numTracks, trackIdxByCurrency, directCrests, canUpConv, isComboAffordable := buildCrestBudgetHelper(char, rules, opts.Mode, slotHW)
	filterAffordableCombos := func(combos []map[int]upgrades.UpgradedItem) []map[int]upgrades.UpgradedItem {
		out := make([]map[int]upgrades.UpgradedItem, 0, len(combos))
		for _, c := range combos {
			if isComboAffordable(c) {
				out = append(out, c)
			}
		}
		return out
	}

	// Rings (unordered pairs; align slots with currently equipped rings to avoid phantom swaps;
	// collapse dominated duplicate copies of Unique-Equipped rings like multiple Preyhunter's Bands)
	eqR1 := char.EquippedItems[wowthing.SlotRing1]
	eqR2 := char.EquippedItems[wowthing.SlotRing2]
	pinR1 := opts.PinnedBySlot[wowthing.SlotRing1]
	pinR2 := opts.PinnedBySlot[wowthing.SlotRing2]
	baseRingPairDPS := baselinePairedSlotDPS(char, wowthing.SlotRing1, wowthing.SlotRing2, variantDPS)
	ringPool := pruneRingVariantsWithGold(variantsByInvType[wowthing.InvFinger], eqR1, eqR2, preserveZeroGold)
	ringPool = applyPairPoolCap(ringPool, eqR1, eqR2, pinR1, pinR2, opts.Mode, 4, variantDPS)
	if ringPairs := filterAffordableCombos(filterPinnedPairs(
		buildUnorderedPairsWithPins(wowthing.SlotRing1, wowthing.SlotRing2, ringPool, eqR1, eqR2, pinR1, pinR2),
		wowthing.SlotRing1, wowthing.SlotRing2, pinR1, pinR2,
	)); len(ringPairs) > 0 {
		choices := make([]slotChoice, 0, len(ringPairs))
		for _, p := range ringPairs {
			choices = append(choices, slotChoice{assignments: p, scoreIlvl: sumIlvl(p), scoreDPS: sumVariantDPS(p, variantDPS) - baseRingPairDPS})
		}
		groups = append(groups, choices)
	}

	// Trinkets (unordered pairs; align slots with currently equipped trinkets to avoid phantom swaps)
	eqT1 := char.EquippedItems[wowthing.SlotTrinket1]
	eqT2 := char.EquippedItems[wowthing.SlotTrinket2]
	pinT1 := opts.PinnedBySlot[wowthing.SlotTrinket1]
	pinT2 := opts.PinnedBySlot[wowthing.SlotTrinket2]
	baseTrinketPairDPS := baselinePairedSlotDPS(char, wowthing.SlotTrinket1, wowthing.SlotTrinket2, variantDPS)
	trinketPool := pruneDominatedVariantsWithGold(variantsByInvType[wowthing.InvTrinket], true, preserveZeroGold)
	trinketPool = applyPairPoolCap(trinketPool, eqT1, eqT2, pinT1, pinT2, opts.Mode, 4, variantDPS)
	if trinketPairs := filterAffordableCombos(filterPinnedPairs(
		buildUnorderedPairsWithPins(wowthing.SlotTrinket1, wowthing.SlotTrinket2, trinketPool, eqT1, eqT2, pinT1, pinT2),
		wowthing.SlotTrinket1, wowthing.SlotTrinket2, pinT1, pinT2,
	)); len(trinketPairs) > 0 {
		choices := make([]slotChoice, 0, len(trinketPairs))
		for _, p := range trinketPairs {
			choices = append(choices, slotChoice{assignments: p, scoreIlvl: sumIlvl(p), scoreDPS: sumVariantDPS(p, variantDPS) - baseTrinketPairDPS})
		}
		groups = append(groups, choices)
	}

	// Weapons (2H vs MH+OH / dual-wield; filter by spec PrimaryStat and score complete weapon combos
	// via WeaponComboKey so 1H+1H/MH+OH pairs NEVER double-count vs 2H weapons!)
	weaponRules := GetSpecWeaponRules(char.ActiveSpecID)
	cleanWeapons := pruneDominatedVariantsMaxCopies(weaponVariants, weaponMaxCopies(weaponRules), preserveZeroGold)
	weaponComboMode := opts.Mode
	if tierAppPlan.Active && !tierAppPlan.CanEverSatisfyAll {
		weaponComboMode = upgrades.ModeGoldOnly
	}
	var weaponChoices []slotChoice
	if wChoices := buildWeaponCombinationsWithFilter(
		cleanWeapons, char, variantDPS, 12,
		opts.PinnedBySlot[wowthing.SlotMainHand], opts.PinnedBySlot[wowthing.SlotOffHand],
		weaponComboMode, rules, slotHW, isComboAffordable,
	); len(wChoices) > 0 {
		choices := make([]slotChoice, 0, len(wChoices))
		for _, p := range wChoices {
			choices = append(choices, slotChoice{
				assignments: p,
				scoreIlvl:   weaponComboScore(p),
				scoreDPS:    weaponComboDPS(p, variantDPS),
			})
		}
		groups = append(groups, choices)
		weaponChoices = choices
	}

	// Sort each group by Stage 0 simulated DPS (if available), then item level, then lower total crest cost,
	// preferring current-season tier pieces and currently equipped items on equal-ilvl ties (critical when
	// Stage 0 scores are absent or tied so bag items never alphabetically beat equipped tier pieces).
	for gi := range groups {
		sort.SliceStable(groups[gi], func(i, j int) bool {
			if groups[gi][i].scoreDPS != groups[gi][j].scoreDPS {
				return groups[gi][i].scoreDPS > groups[gi][j].scoreDPS
			}
			if groups[gi][i].scoreIlvl != groups[gi][j].scoreIlvl {
				return groups[gi][i].scoreIlvl > groups[gi][j].scoreIlvl
			}
			ci, cj := slotChoiceTotalCrests(groups[gi][i]), slotChoiceTotalCrests(groups[gi][j])
			if ci != cj {
				return ci < cj
			}
			ti, tj := slotChoiceTierCount(groups[gi][i]), slotChoiceTierCount(groups[gi][j])
			if ti != tj {
				return ti > tj
			}
			return slotChoiceEquippedMatches(groups[gi][i], char.EquippedItems) > slotChoiceEquippedMatches(groups[gi][j], char.EquippedItems)
		})
	}

	// Tightening fanout: keep a compact base of 3 choices per slot (4 on Catalyst-eligible tier slots)
	// PLUS any additional choices reaching >= the item level of the last kept choice, so equal-ilvl
	// contenders (e.g. 4+ equal-ilvl cloaks or rings) are never dropped while low-ilvl clutter is pruned.
	rawSpace := calcGroupProduct(groups)
	pruned := false
	pruneReason := ""
	if rawSpace > maxCombos*2 {
		pruned = true
		for gi := range groups {
			limit := 3
			if maxCatalyst > 0 && hasCatalyzedChoice(groups[gi]) {
				limit = 4
			} else if groupIsTrinketSlot(groups[gi]) {
				limit = 6
			}
			if len(groups[gi]) > limit {
				var preserveSatisfy func(slotChoice) bool
				if tierAppPlan.Active && tierAppPlan.CanEverSatisfyAll && groupIsUnsatisfiedTierAppSlot(groups[gi], tierAppPlan) {
					preserveSatisfy = func(sc slotChoice) bool {
						for s, u := range sc.assignments {
							if tierAppPlan.UnsatisfiedSlots[s] && tierAppPlan.ChoiceSatisfiesSlot(s, u, rules) {
								return true
							}
						}
						return false
					}
				} else if strictFodder {
					preserveSatisfy = func(sc slotChoice) bool {
						for _, u := range sc.assignments {
							_, disc, reachesMax := upgrades.IsItemDiscountedUpgradeOnTrack(u, rules, slotHW)
							if disc && reachesMax {
								return true
							}
						}
						return false
					}
				} else if preferFodderSavings {
					preserveSatisfy = func(sc slotChoice) bool {
						for _, u := range sc.assignments {
							if u.FodderCrestsSaved > 0 {
								return true
							}
						}
						return false
					}
				}
				groups[gi] = keepBaselineAndTopWithPredicate(groups[gi], char.EquippedItems, limit, maxCatalyst > 0, preserveSatisfy)
			}
		}
		pruneReason = fmt.Sprintf("Large search space (%d combinations) smart-pruned via Stage 0 per-slot screening and top-%d beam search.", rawSpace, maxCombos)
	}
	// Refresh weaponChoices from the sorted/pruned weapon group so post-beam weapon diversity
	// tests the exact kept weapon alternatives (including the equipped weapon baseline).
	for _, g := range groups {
		if len(g) > 0 {
			if _, hasMH := g[0].assignments[wowthing.SlotMainHand]; hasMH {
				weaponChoices = g
				break
			}
		}
	}

	// Build track index lookup by TrackID for Strict Bag-Fodder Priority and currency-tier weights
	// for Prefer Crest Savings.
	orderedTracks := append([]upgrades.TrackRule(nil), rules.Tracks...)
	sort.Slice(orderedTracks, func(i, j int) bool {
		return orderedTracks[i].TierOrder < orderedTracks[j].TierOrder
	})
	trackIdxByTrackID := make(map[int]int, numTracks)
	fodderWeightByCurrency := make(map[int]int64, numTracks)
	for i := 0; i < numTracks; i++ {
		trackIdxByTrackID[orderedTracks[i].TrackID] = i
		w := int64(1)
		for p := 0; p < i; p++ {
			w *= 1000
		}
		fodderWeightByCurrency[orderedTracks[i].CrestCurrencyID] = w
	}

	// Order beam groups by descending marginal DPS potential (with Weapons/Trinkets/Tier prioritized
	// on ties) so high-impact slots like Weapons and Trinkets get first pick of shared crest budgets
	// before lower-value slots like Rings or Cloak can fill the beam.
	// When Tier Appearance Priority is active and all 9 armor slots can potentially be maxed, expand
	// unsatisfied tier-appearance armor slots FIRST so leftover crests unlock cleanly for later slots.
	// When Strict Bag-Fodder Priority is active, expand discounted/fodder-eligible slot groups FIRST.
	sort.SliceStable(groups, func(i, j int) bool {
		if tierAppPlan.Active && tierAppPlan.CanEverSatisfyAll && len(tierAppPlan.UnsatisfiedSlots) > 0 {
			ui := groupIsUnsatisfiedTierAppSlot(groups[i], tierAppPlan)
			uj := groupIsUnsatisfiedTierAppSlot(groups[j], tierAppPlan)
			if ui != uj {
				return ui
			}
		}
		if strictFodder {
			di := groupHasDiscountedFodderUpgrade(groups[i], rules, slotHW)
			dj := groupHasDiscountedFodderUpgrade(groups[j], rules, slotHW)
			if di != dj {
				return di
			}
		}
		gi, gj := groupMaxDPSGain(groups[i]), groupMaxDPSGain(groups[j])
		if gi != gj {
			return gi > gj
		}
		return groupSlotPriority(groups[i]) > groupSlotPriority(groups[j])
	})

	// Best-first beam enumeration across slot groups (replaces blind DFS so later branches like
	// alternate ring/trinket/weapon pairings and multi-piece Catalyst tier set completions are
	// never truncated before being explored).
	beamLimit := maxCombos * 4
	if beamLimit < 400 {
		beamLimit = 400
	}

	// Precompute how many tier slots remain after each group index so dead odd-tier Catalyst
	// branches (1pc/3pc that can never reach 2pc/4pc) are pruned immediately after the last tier
	// slot instead of wasting beam capacity through Feet, Rings, Trinkets, and Weapons.
	remTierSlots := make([]int, len(groups))
	for gi := len(groups) - 2; gi >= 0; gi-- {
		remTierSlots[gi] = remTierSlots[gi+1]
		if groupIsTierSlot(groups[gi+1]) {
			remTierSlots[gi]++
		}
	}
	remTierAppGroups := make([]int, len(groups))
	if tierAppPlan.Active && tierAppPlan.CanEverSatisfyAll && len(tierAppPlan.UnsatisfiedSlots) > 0 {
		for gi := len(groups) - 2; gi >= 0; gi-- {
			remTierAppGroups[gi] = remTierAppGroups[gi+1]
			if groupIsUnsatisfiedTierAppSlot(groups[gi+1], tierAppPlan) {
				remTierAppGroups[gi]++
			}
		}
	}

	// For Strict Bag-Fodder Priority, determine per-group & per-track which groups have an unmaxed
	// discounted/fodder-eligible upgrade on each track, so full-price spend on track t is gated
	// until every discounted group on track t reaches max rank (6/6).
	var initialStrictUnsat [maxBeamTracks]int8
	groupHasStrictTrack := make([][maxBeamTracks]bool, len(groups))
	remStrictGroups := make([][maxBeamTracks]int8, len(groups))
	if strictFodder && numTracks > 0 {
		for gi, group := range groups {
			for _, choice := range group {
				for slot, u := range choice.assignments {
					if strictFodderArmorOnly && (!upgrades.IsTierAppearanceSlot(slot) || (!tierAppPlan.IsTargetItem(u.BaseItem, rules) && !u.HasAppearanceBootstrap())) {
						continue
					}
					trID, isDisc, _ := upgrades.IsItemDiscountedUpgradeOnTrack(u, rules, slotHW)
					if isDisc {
						if ti, ok := trackIdxByTrackID[trID]; ok && !groupHasStrictTrack[gi][ti] {
							groupHasStrictTrack[gi][ti] = true
							initialStrictUnsat[ti]++
						}
					}
				}
			}
		}
		for gi := len(groups) - 2; gi >= 0; gi-- {
			for ti := 0; ti < numTracks; ti++ {
				remStrictGroups[gi][ti] = remStrictGroups[gi+1][ti]
				if groupHasStrictTrack[gi+1][ti] {
					remStrictGroups[gi][ti]++
				}
			}
		}
	}

	// Pre-pack each group's choices into compact flat structs once so the inner beam loop does zero map allocations.
	beamGroups := make([][]beamChoice, len(groups))
	for gi, group := range groups {
		bg := make([]beamChoice, 0, len(group))
		for _, choice := range group {
			goldCost, crestDemand, hasCrestCost, valid := choiceGoldAndCrestDemand(choice.assignments, trackIdxByCurrency, opts.Mode)
			if !valid {
				continue
			}
			entries := make([]beamEntry, 0, len(choice.assignments))
			bc := beamChoice{
				scoreDPS:     choice.scoreDPS,
				scoreIlvl:    choice.scoreIlvl,
				goldCost:     goldCost,
				crestDemand:  crestDemand,
				hasCrestCost: hasCrestCost,
				isBaseline:   true,
			}
			var satisfiedStrictTrack [maxBeamTracks]bool
			for _, s := range equippedSlotOrder {
				u, ok := choice.assignments[s]
				if !ok {
					continue
				}
				itemCopy := u
				entries = append(entries, beamEntry{slot: s, item: &itemCopy})
				if itemCopy.Catalyzed {
					bc.catalystCharges++
				}
				if upgrades.IsTierSlot(s) && (itemCopy.Catalyzed || upgrades.IsTierSetItem(itemCopy.EffectiveItemID())) {
					bc.tierDelta++
				}
				if itemCopy.BaseItem.IsEmbellished {
					bc.embellishedDelta++
				}
				if itemCopy.FodderCrestsSaved > 0 {
					w := fodderWeightByCurrency[itemCopy.FodderSavedCurrency]
					if w <= 0 {
						w = 1
					}
					bc.fodderSavedScore += int64(itemCopy.FodderCrestsSaved) * w
				}
				if strictFodder {
					if trID, isFull := upgrades.IsItemUpgradeFullPriceForStrictFodder(itemCopy, rules, slotHW); isFull {
						if ti, ok := trackIdxByTrackID[trID]; ok {
							bc.fullPriceTrackMask |= uint8(1 << ti)
						}
					}
					if !strictFodderArmorOnly || (upgrades.IsTierAppearanceSlot(s) && (tierAppPlan.IsTargetItem(itemCopy.BaseItem, rules) || itemCopy.HasAppearanceBootstrap())) {
						if trID, isDisc, reachesMax := upgrades.IsItemDiscountedUpgradeOnTrack(itemCopy, rules, slotHW); isDisc && reachesMax {
							if ti, ok := trackIdxByTrackID[trID]; ok && groupHasStrictTrack[gi][ti] && !satisfiedStrictTrack[ti] {
								satisfiedStrictTrack[ti] = true
								bc.strictFodderUnsatDelta[ti]--
							}
						}
					}
				}
				if tierAppPlan.Active {
					if itemCopy.TotalCrestCost() > 0 && !tierAppPlan.IsTargetItem(itemCopy.BaseItem, rules) && !itemCopy.HasAppearanceBootstrap() {
						bc.hasNonTargetCrestSpend = true
					}
					if tierAppPlan.UnsatisfiedSlots[s] {
						if tierAppPlan.ChoiceSatisfiesSlot(s, itemCopy, rules) {
							bc.tierAppUnsatDelta--
						}
					} else if tierAppPlan.SlotSatisfiedBase[s] && tierAppPlan.IsUnmaxedTargetChoice(itemCopy, rules) {
						bc.tierAppUnsatDelta++
					}
				}
				if bc.isBaseline {
					eq, hasEq := char.EquippedItems[s]
					if !hasEq || eq.InstanceID != itemCopy.BaseItem.InstanceID || itemCopy.TargetItemLvl != eq.ItemLevel || itemCopy.Catalyzed || itemCopy.HasBootstrap() {
						bc.isBaseline = false
					}
				}
			}
			bc.entries = entries
			bg = append(bg, bc)
		}
		beamGroups[gi] = bg
	}

	beam := []partialLoadout{{
		isBaseline:         true,
		tierAppUnsatisfied: len(tierAppPlan.UnsatisfiedSlots),
		strictFodderUnsat:  initialStrictUnsat,
	}}
	stratifyTier := maxCatalyst > 0 || charOwnsMultipleTierPieces(char, opts.ExcludedInstanceIDs)
	stratifyTierApp := tierAppPlan.Active && tierAppPlan.CanEverSatisfyAll && len(tierAppPlan.UnsatisfiedSlots) > 0
	stratifyStrictFodder := strictFodder && totalStrictUnsat(initialStrictUnsat, numTracks) > 0

	for gi, group := range beamGroups {
		if len(group) == 0 {
			continue
		}
		remTier := remTierSlots[gi]
		remTierApp := remTierAppGroups[gi]
		remStrict := remStrictGroups[gi]
		nextBeam := make([]partialLoadout, 0, minInt(len(beam)*len(group), beamLimit*2))
		for _, partial := range beam {
			for _, choice := range group {
				choiceGold := partial.goldCost + choice.goldCost
				if choiceGold > char.Gold {
					continue
				}
				choiceCatalyst := partial.catalystCharges + choice.catalystCharges
				if choiceCatalyst > maxCatalyst {
					continue
				}
				choiceEmbellished := partial.embellishedCount + choice.embellishedDelta
				if choiceEmbellished > 2 {
					continue
				}
				choiceTier := partial.tierCount + choice.tierDelta
				// Midnight S2 Matrix Catalyst preserves exact stats via redirected_base_stats, so spending
				// a Catalyst charge to reach 5/5 tier pieces (or ending on 1pc/3pc with no tier slots left)
				// gives zero stat or set-bonus gain while wasting a charge and beam capacity.
				if choiceCatalyst > 0 && (choiceTier > 4 || (remTier == 0 && choiceTier != 2 && choiceTier != 4)) {
					continue
				}
				if choice.hasCrestCost && (opts.Mode == upgrades.ModeExisting || opts.Mode == upgrades.ModeGoldOnly) {
					continue
				}
				choiceUnsat := partial.tierAppUnsatisfied + choice.tierAppUnsatDelta
				choiceNonTargetCrest := partial.hasNonTargetCrestSpend || choice.hasNonTargetCrestSpend
				if tierAppPlan.Active && remTierApp == 0 && choiceNonTargetCrest && choiceUnsat > 0 {
					continue
				}
				choiceStrictUnsat := partial.strictFodderUnsat
				choiceFullPriceMask := partial.fullPriceTrackMask | choice.fullPriceTrackMask
				if holdFullPriceUntilAll9 && choiceFullPriceMask != 0 {
					if !tierAppPlan.CanEverSatisfyAll || (remTierApp == 0 && choiceUnsat > 0) {
						continue
					}
				}
				if strictFodder {
					strictBlocked := false
					for ti := 0; ti < numTracks; ti++ {
						choiceStrictUnsat[ti] += choice.strictFodderUnsatDelta[ti]
						if remStrict[ti] == 0 && (choiceFullPriceMask&uint8(1<<ti)) != 0 && choiceStrictUnsat[ti] > 0 {
							strictBlocked = true
							break
						}
					}
					if strictBlocked {
						continue
					}
				}
				nextCrests := partial.crestDemand
				if choice.hasCrestCost && numTracks > 0 {
					for t := 0; t < numTracks; t++ {
						nextCrests[t] += choice.crestDemand[t]
					}
					if !canAffordPartialCrests(nextCrests, directCrests, canUpConv, numTracks, rules.UpConversionCost, rules.UpConversionYield) {
						continue
					}
				}
				if !canAddEntriesLegally(partial.slots, choice.entries) {
					continue
				}

				nextSlots := partial.slots
				for _, e := range choice.entries {
					if e.slot >= 0 && e.slot < len(nextSlots) {
						nextSlots[e.slot] = e.item
					}
				}
				nextBeam = append(nextBeam, partialLoadout{
					slots:                  nextSlots,
					scoreDPS:               partial.scoreDPS + choice.scoreDPS,
					scoreIlvl:              partial.scoreIlvl + choice.scoreIlvl,
					goldCost:               choiceGold,
					catalystCharges:        choiceCatalyst,
					tierCount:              choiceTier,
					embellishedCount:       choiceEmbellished,
					crestDemand:            nextCrests,
					isBaseline:             partial.isBaseline && choice.isBaseline,
					tierAppUnsatisfied:     choiceUnsat,
					hasNonTargetCrestSpend: choiceNonTargetCrest,
					strictFodderUnsat:      choiceStrictUnsat,
					fullPriceTrackMask:     choiceFullPriceMask,
					fodderSavedScore:       partial.fodderSavedScore + choice.fodderSavedScore,
				})
			}
		}
		if len(nextBeam) > beamLimit {
			pruned = true
			nextBeam = trimPartialBeam(nextBeam, beamLimit, stratifyTier, remTier == 0, opts.Mode == upgrades.ModeAllCurrency, stratifyTierApp, stratifyStrictFodder, preferFodderSavings, numTracks)
		}
		beam = nextBeam
		if len(beam) == 0 {
			break
		}
	}

	// Finalize legal, budget-feasible candidates sorted by Stage 0 estimated DPS / ilvl.
	// Reserve a compact baseline/0pc quota (~10%, capped at 24) when 2pc/4pc Catalyst loadouts exist
	// so ~90% of maxCombos explores the best 2pc/4pc + off-piece gear combinations instead of wasting
	// half the simulation budget on 0pc loadouts.
	filteredBeam := beam
	if maxCatalyst > 0 || tierAppPlan.Active || strictFodder {
		filteredBeam = make([]partialLoadout, 0, len(beam))
		for _, p := range beam {
			if maxCatalyst > 0 && p.catalystCharges > 0 && p.tierCount != 2 && p.tierCount != 4 {
				continue
			}
			if tierAppPlan.Active && p.hasNonTargetCrestSpend && p.tierAppUnsatisfied > 0 {
				continue
			}
			if strictFodder {
				if holdFullPriceUntilAll9 && p.fullPriceTrackMask != 0 && p.tierAppUnsatisfied > 0 {
					continue
				}
				blocked := false
				for ti := 0; ti < numTracks; ti++ {
					if (p.fullPriceTrackMask&uint8(1<<ti)) != 0 && p.strictFodderUnsat[ti] > 0 {
						blocked = true
						break
					}
				}
				if blocked {
					continue
				}
			}
			filteredBeam = append(filteredBeam, p)
		}
	}
	orderedBeam := orderFinalCandidates(filteredBeam, maxCombos, stratifyTier, preferFodderSavings)

	// Deduplicate identical-gear loadouts (same equipped items, ilvls, and Catalyst states) that
	// differ only in which subset of slots used lower-track bag fodder bootstrapping, then prune
	// strictly rank-dominated copies (same exact 16 items & Catalyst states with <= ilvl in every
	// slot and < ilvl in at least one slot) BEFORE applying maxCombos so lower-rank duplicates
	// never waste simulation slots or crowd out genuinely different gear/crest combinations.
	trackCurrenciesDesc := trackCurrenciesByTierDesc(rules)
	allCandidates := make([]CandidateLoadout, 0, minInt(len(orderedBeam), maxCombos*2))
	allIdxByGear := make(map[string]int, minInt(len(orderedBeam), maxCombos*2))
	for _, p := range orderedBeam {
		slotMap := materializePartialSlots(p.slots)
		if !isLoadoutGloballyLegal(slotMap) {
			continue
		}
		gearKey := loadoutGearSignature(slotMap)
		if existingIdx, seen := allIdxByGear[gearKey]; seen {
			budget := upgrades.CheckLoadoutBudgetForChar(char, slotMap, opts.Mode, rules, slotHW, maxCatalyst)
			if budget.Affordable && isBetterLoadoutForGear(slotMap, budget, allCandidates[existingIdx].Slots, allCandidates[existingIdx].Budget, trackCurrenciesDesc, tierAppPlan, rules) {
				allCandidates[existingIdx].Slots = slotMap
				allCandidates[existingIdx].Budget = budget
			}
			continue
		}
		budget := upgrades.CheckLoadoutBudgetForChar(char, slotMap, opts.Mode, rules, slotHW, maxCatalyst)
		if !budget.Affordable {
			continue
		}
		allIdxByGear[gearKey] = len(allCandidates)
		allCandidates = append(allCandidates, CandidateLoadout{
			Slots:  slotMap,
			Budget: budget,
		})
	}

	allCandidates = pruneRankDominatedCandidates(allCandidates, preferFodderSavings, tierAppPlan, rules)
	if len(allCandidates) > maxCombos {
		pruned = true
		if pruneReason == "" {
			pruneReason = fmt.Sprintf("Selected top %d combinations via beam search (raw search space %d).", maxCombos, rawSpace)
		}
		allCandidates = allCandidates[:maxCombos]
	}

	candidates := allCandidates
	candIdxByGear := make(map[string]int, len(candidates))
	for i := range candidates {
		candidates[i].ID = fmt.Sprintf("c_%d", i+1)
		candIdxByGear[loadoutGearSignature(candidates[i].Slots)] = i
	}

	// Weapon-scaling diversity safeguard: Stage 0 evaluates weapons on un-upgraded baseline gear,
	// where a slight lead (e.g., an older embellished staff edging out a higher-ilvl staff by +3 HPS)
	// can fill all maxCombos slots with one weapon even though the other weapon scales better on the
	// final upgraded + tier-set loadout. Pair the top distinct non-weapon gear bases with every kept
	// weapon choice so SimC/QE Live directly evaluates close weapon contenders on the upgraded set.
	if len(weaponChoices) > 1 && len(candidates) > 0 && maxCombos >= 4 {
		maxInject := maxCombos / 5
		if maxInject < 4 {
			maxInject = 4
		}
		if maxInject > 24 {
			maxInject = 24
		}
		baseLimit := 4
		seenArmorBase := make(map[string]bool, baseLimit)
		baseIndices := make([]int, 0, baseLimit)
		for i, c := range candidates {
			bk := loadoutNonWeaponSignature(c.Slots)
			if seenArmorBase[bk] {
				continue
			}
			seenArmorBase[bk] = true
			baseIndices = append(baseIndices, i)
			if len(baseIndices) >= baseLimit {
				break
			}
		}

		injected := 0
		replaceIdx := len(candidates) - 1
		minProtectedIdx := len(baseIndices)
		if minProtectedIdx < 1 {
			minProtectedIdx = 1
		}
		for _, bi := range baseIndices {
			if injected >= maxInject {
				break
			}
			baseSlots := candidates[bi].Slots
			for _, wChoice := range weaponChoices {
				if injected >= maxInject {
					break
				}
				altSlots := make(map[int]upgrades.UpgradedItem, len(baseSlots)+2)
				for s, u := range baseSlots {
					if s == wowthing.SlotMainHand || s == wowthing.SlotOffHand {
						continue
					}
					altSlots[s] = u
				}
				for s, u := range wChoice.assignments {
					altSlots[s] = u
				}
				if !isLoadoutGloballyLegal(altSlots) {
					continue
				}
				if tierAppPlan.Active && slotChoiceTotalCrests(wChoice) > 0 && loadoutTierAppUnsatisfied(altSlots, tierAppPlan, rules) > 0 {
					continue
				}
				if strictFodder && loadoutViolatesStrictFodder(altSlots, groups, groupHasStrictTrack, trackIdxByTrackID, numTracks, rules, slotHW) {
					continue
				}
				if holdFullPriceUntilAll9 && loadoutHasAnyFullPriceSpend(altSlots, rules, slotHW) && loadoutTierAppUnsatisfied(altSlots, tierAppPlan, rules) > 0 {
					continue
				}
				gearKey := loadoutGearSignature(altSlots)
				if existingIdx, seen := candIdxByGear[gearKey]; seen {
					budget := upgrades.CheckLoadoutBudgetForChar(char, altSlots, opts.Mode, rules, slotHW, maxCatalyst)
					if budget.Affordable && isBetterLoadoutForGear(altSlots, budget, candidates[existingIdx].Slots, candidates[existingIdx].Budget, trackCurrenciesDesc, tierAppPlan, rules) {
						candidates[existingIdx].Slots = altSlots
						candidates[existingIdx].Budget = budget
					}
					continue
				}
				budget := upgrades.CheckLoadoutBudgetForChar(char, altSlots, opts.Mode, rules, slotHW, maxCatalyst)
				if !budget.Affordable {
					continue
				}
				altCand := CandidateLoadout{
					Slots:  altSlots,
					Budget: budget,
				}
				if isCandidateRankDominated(altCand, candidates, preferFodderSavings, tierAppPlan, rules) {
					continue
				}
				if len(candidates) < maxCombos {
					candIdxByGear[gearKey] = len(candidates)
					altCand.ID = fmt.Sprintf("c_%d", len(candidates)+1)
					candidates = append(candidates, altCand)
					injected++
				} else if replaceIdx >= minProtectedIdx {
					oldKey := loadoutGearSignature(candidates[replaceIdx].Slots)
					delete(candIdxByGear, oldKey)
					altCand.ID = candidates[replaceIdx].ID
					candidates[replaceIdx] = altCand
					candIdxByGear[gearKey] = replaceIdx
					replaceIdx--
					injected++
				}
			}
		}
		if injected > 0 {
			candidates = pruneRankDominatedCandidates(candidates, preferFodderSavings, tierAppPlan, rules)
			for i := range candidates {
				candidates[i].ID = fmt.Sprintf("c_%d", i+1)
			}
		}
	}

	return GenerationResult{
		Candidates:       candidates,
		RawSearchSpace:   rawSpace,
		Pruned:           pruned,
		PruneExplanation: pruneReason,
	}
}

func loadoutNonWeaponSignature(slotMap map[int]upgrades.UpgradedItem) string {
	var b strings.Builder
	for _, s := range equippedSlotOrder {
		if s == wowthing.SlotMainHand || s == wowthing.SlotOffHand {
			continue
		}
		u, ok := slotMap[s]
		if !ok {
			b.WriteString("|-")
			continue
		}
		b.WriteByte('|')
		b.WriteString(formatUpgradedItemLine(wowthing.SlotName(s), u))
		b.WriteByte('@')
		b.WriteString(strconv.Itoa(u.TargetItemLvl))
		if u.Catalyzed {
			b.WriteString("#cat")
		}
	}
	return b.String()
}

func loadoutTierAppUnsatisfied(slotMap map[int]upgrades.UpgradedItem, plan upgrades.TierAppearancePlan, rules upgrades.SeasonRules) int {
	if !plan.Active {
		return 0
	}
	unsat := len(plan.UnsatisfiedSlots)
	for _, s := range upgrades.TierAppearanceSlots {
		u, ok := slotMap[s]
		if !ok {
			continue
		}
		if plan.UnsatisfiedSlots[s] {
			if plan.ChoiceSatisfiesSlot(s, u, rules) {
				unsat--
			}
		} else if plan.SlotSatisfiedBase[s] && plan.IsUnmaxedTargetChoice(u, rules) {
			unsat++
		}
	}
	if unsat < 0 {
		return 0
	}
	return unsat
}

func slotChoiceTierCount(sc slotChoice) int {
	n := 0
	for s, u := range sc.assignments {
		if upgrades.IsTierSlot(s) && (u.Catalyzed || upgrades.IsTierSetItem(u.EffectiveItemID())) {
			n++
		}
	}
	return n
}

func slotChoiceEquippedMatches(sc slotChoice, equipped map[int]wowthing.GearItem) int {
	n := 0
	for s, u := range sc.assignments {
		if eq, ok := equipped[s]; ok && eq.InstanceID != "" && eq.InstanceID == u.BaseItem.InstanceID {
			n++
		}
	}
	return n
}

func charOwnsMultipleTierPieces(char wowthing.CharacterProfile, excluded map[string]bool) bool {
	slotsSeen := make(map[int]bool, 5)
	check := func(it wowthing.GearItem) {
		if it.ItemID <= 0 || !upgrades.IsTierSetItem(it.ItemID) {
			return
		}
		if s := upgrades.TierSlotForInventoryType(it.InventoryType); s > 0 {
			slotsSeen[s] = true
		}
	}
	for _, it := range char.EquippedItems {
		check(it)
	}
	for _, it := range char.BagItems {
		if excluded[it.InstanceID] {
			continue
		}
		check(it)
	}
	return len(slotsSeen) >= 2
}

func loadoutGearSignature(slotMap map[int]upgrades.UpgradedItem) string {
	var b strings.Builder
	for _, s := range equippedSlotOrder {
		u, ok := slotMap[s]
		if !ok {
			b.WriteString("|-")
			continue
		}
		b.WriteByte('|')
		b.WriteString(formatUpgradedItemLine(wowthing.SlotName(s), u))
		b.WriteByte('@')
		b.WriteString(strconv.Itoa(u.TargetItemLvl))
		if u.Catalyzed {
			b.WriteString("#cat")
		}
	}
	return b.String()
}

// loadoutBaseGearSignature identifies the exact equipped physical items and Catalyst states
// across all slots while ignoring upgrade ranks/ilvls. Two candidates with the same base gear
// signature wear the exact same 16 items and differ only in upgrade ranks or bag bootstrap steps.
func loadoutBaseGearSignature(slotMap map[int]upgrades.UpgradedItem) string {
	var b strings.Builder
	for _, s := range equippedSlotOrder {
		u, ok := slotMap[s]
		if !ok {
			b.WriteString("|-")
			continue
		}
		b.WriteByte('|')
		b.WriteString(u.BaseItem.InstanceID)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(u.BaseItem.ItemID))
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(u.EffectiveItemID()))
		if u.Catalyzed {
			b.WriteString("#cat")
		}
		if u.BaseItem.InstanceID == "" {
			b.WriteString(":x")
			b.WriteString(strconv.Itoa(u.BaseItem.Context))
			writeIntSliceSig(&b, ":e", u.BaseItem.EnchantmentIDs)
			writeIntSliceSig(&b, ":g", u.BaseItem.GemIDs)
			writeIntSliceSig(&b, ":c", u.BaseItem.CraftedStats)
			writeIntSliceSig(&b, ":b", u.BaseItem.BonusIDs)
		}
	}
	return b.String()
}

func writeIntSliceSig(b *strings.Builder, prefix string, vals []int) {
	if len(vals) == 0 {
		return
	}
	b.WriteString(prefix)
	for i, v := range vals {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(v))
	}
}

// strictlyRankDominates reports whether candidate a strictly dominates candidate b on the
// EXACT same equipped base items and Catalyst states: a has >= TargetItemLvl on every slot
// and > TargetItemLvl on at least one slot, without regressing Catalyst cost, active tier
// appearance progress, or active bag-fodder crest savings.
func strictlyRankDominates(
	a, b CandidateLoadout,
	preferFodderSavings bool,
	tierAppPlan upgrades.TierAppearancePlan,
	rules upgrades.SeasonRules,
) bool {
	strictlyHigher := false
	for _, s := range equippedSlotOrder {
		uA, okA := a.Slots[s]
		uB, okB := b.Slots[s]
		if okA != okB {
			return false
		}
		if !okA {
			continue
		}
		if uA.TargetItemLvl < uB.TargetItemLvl {
			return false
		}
		if uA.TargetItemLvl > uB.TargetItemLvl {
			strictlyHigher = true
		}
	}
	if !strictlyHigher {
		return false
	}
	if preferFodderSavings && upgrades.CompareFodderCrestSavings(a.Budget, b.Budget, rules) < 0 {
		return false
	}
	if tierAppPlan.Active {
		aUnsat := loadoutTierAppUnsatisfied(a.Slots, tierAppPlan, rules)
		bUnsat := loadoutTierAppUnsatisfied(b.Slots, tierAppPlan, rules)
		if aUnsat > bUnsat {
			return false
		}
		if aUnsat == bUnsat {
			if loadoutNaturalAppearanceCount(a.Slots, tierAppPlan, rules) < loadoutNaturalAppearanceCount(b.Slots, tierAppPlan, rules) {
				return false
			}
			if a.Budget.CatalystChargesSpent > b.Budget.CatalystChargesSpent {
				return false
			}
		}
	} else if a.Budget.CatalystChargesSpent > b.Budget.CatalystChargesSpent {
		return false
	}
	return true
}

func isCandidateRankDominated(
	cand CandidateLoadout,
	existing []CandidateLoadout,
	preferFodderSavings bool,
	tierAppPlan upgrades.TierAppearancePlan,
	rules upgrades.SeasonRules,
) bool {
	baseKey := loadoutBaseGearSignature(cand.Slots)
	for _, other := range existing {
		if loadoutBaseGearSignature(other.Slots) != baseKey {
			continue
		}
		if strictlyRankDominates(other, cand, preferFodderSavings, tierAppPlan, rules) {
			return true
		}
	}
	return false
}

// pruneRankDominatedCandidates removes any final candidate that is strictly rank-dominated by
// another affordable candidate wearing the exact same base items and Catalyst states, preserving
// the original relative order of all non-dominated (Pareto-optimal) candidates.
func pruneRankDominatedCandidates(
	candidates []CandidateLoadout,
	preferFodderSavings bool,
	tierAppPlan upgrades.TierAppearancePlan,
	rules upgrades.SeasonRules,
) []CandidateLoadout {
	if len(candidates) <= 1 {
		return candidates
	}
	buckets := make(map[string][]int, len(candidates))
	for i := range candidates {
		k := loadoutBaseGearSignature(candidates[i].Slots)
		buckets[k] = append(buckets[k], i)
	}
	dominated := make([]bool, len(candidates))
	prunedAny := false
	for _, idxs := range buckets {
		if len(idxs) <= 1 {
			continue
		}
		for _, i := range idxs {
			for _, j := range idxs {
				if i == j {
					continue
				}
				if strictlyRankDominates(candidates[j], candidates[i], preferFodderSavings, tierAppPlan, rules) {
					dominated[i] = true
					prunedAny = true
					break
				}
			}
		}
	}
	if !prunedAny {
		return candidates
	}
	out := make([]CandidateLoadout, 0, len(candidates))
	for i, c := range candidates {
		if !dominated[i] {
			out = append(out, c)
		}
	}
	return out
}

func trackCurrenciesByTierDesc(rules upgrades.SeasonRules) []int {
	tracks := append([]upgrades.TrackRule(nil), rules.Tracks...)
	sort.Slice(tracks, func(i, j int) bool {
		return tracks[i].TierOrder > tracks[j].TierOrder
	})
	out := make([]int, 0, len(tracks))
	for _, t := range tracks {
		if t.CrestCurrencyID > 0 {
			out = append(out, t.CrestCurrencyID)
		}
	}
	return out
}

// isBetterLoadoutBudget compares two affordable budgets for the EXACT same equipped gear set.
// Prefers fewer Catalyst charges, then fewer higher-tier crests (Myth -> Hero -> Champion -> Veteran -> Adventurer),
// then lower total gold cost.
func isBetterLoadoutBudget(cand, best upgrades.BudgetSummary, trackCurrenciesDesc []int) bool {
	if cand.CatalystChargesSpent != best.CatalystChargesSpent {
		return cand.CatalystChargesSpent < best.CatalystChargesSpent
	}
	for _, curID := range trackCurrenciesDesc {
		cc, bc := cand.CrestsSpent[curID], best.CrestsSpent[curID]
		if cc != bc {
			return cc < bc
		}
	}
	return cand.TotalGoldCost < best.TotalGoldCost
}

func isBetterLoadoutForGear(
	candSlots map[int]upgrades.UpgradedItem,
	candBudget upgrades.BudgetSummary,
	bestSlots map[int]upgrades.UpgradedItem,
	bestBudget upgrades.BudgetSummary,
	trackCurrenciesDesc []int,
	tierAppPlan upgrades.TierAppearancePlan,
	rules upgrades.SeasonRules,
) bool {
	if candBudget.CatalystChargesSpent != bestBudget.CatalystChargesSpent {
		return candBudget.CatalystChargesSpent < bestBudget.CatalystChargesSpent
	}
	for _, curID := range trackCurrenciesDesc {
		cc, bc := candBudget.CrestsSpent[curID], bestBudget.CrestsSpent[curID]
		if cc != bc {
			return cc < bc
		}
	}
	if tierAppPlan.Active {
		cNat := loadoutNaturalAppearanceCount(candSlots, tierAppPlan, rules)
		bNat := loadoutNaturalAppearanceCount(bestSlots, tierAppPlan, rules)
		if cNat != bNat {
			return cNat > bNat
		}
	}
	return candBudget.TotalGoldCost < bestBudget.TotalGoldCost
}

// loadoutNaturalAppearanceCount counts how many of the 9 tier-appearance armor slots unlock a
// max-rank tier appearance using an already-tier/catalyzed item (either equipped or via an
// IsAppearance bag bootstrap step), requiring 0 Catalyst charges.
func loadoutNaturalAppearanceCount(slotMap map[int]upgrades.UpgradedItem, plan upgrades.TierAppearancePlan, rules upgrades.SeasonRules) int {
	if !plan.Active {
		return 0
	}
	count := 0
	for _, s := range upgrades.TierAppearanceSlots {
		u, ok := slotMap[s]
		if !ok {
			continue
		}
		if upgrades.IsCatalystResultItem(u.EffectiveItemID()) && plan.ChoiceSatisfiesSlot(s, u, rules) {
			count++
			continue
		}
		for _, bs := range u.BootstrapSteps {
			if bs.IsAppearance && upgrades.IsCatalystResultItem(bs.ItemID) && plan.RequiredMaxIlvl > 0 && bs.ToItemLevel >= plan.RequiredMaxIlvl {
				count++
				break
			}
		}
	}
	return count
}

func isWeaponInvType(invType int) bool {
	switch invType {
	case wowthing.InvOneHand, wowthing.InvOffHand, wowthing.InvOffHand2,
		wowthing.InvMainHand, wowthing.InvTwoHand, wowthing.InvHeldInOffHand,
		wowthing.InvRanged, wowthing.InvRanged2:
		return true
	default:
		return false
	}
}

const maxBeamTracks = 8

type beamEntry struct {
	slot int
	item *upgrades.UpgradedItem
}

type beamChoice struct {
	entries                []beamEntry
	scoreDPS               float64
	scoreIlvl              int
	goldCost               int64
	catalystCharges        int
	tierDelta              int
	embellishedDelta       int
	crestDemand            [maxBeamTracks]int
	hasCrestCost           bool
	isBaseline             bool
	tierAppUnsatDelta      int
	hasNonTargetCrestSpend bool
	strictFodderUnsatDelta [maxBeamTracks]int8
	fullPriceTrackMask     uint8
	fodderSavedScore       int64
}

type partialLoadout struct {
	slots                  [18]*upgrades.UpgradedItem
	scoreDPS               float64
	scoreIlvl              int
	goldCost               int64
	catalystCharges        int
	tierCount              int
	embellishedCount       int
	crestDemand            [maxBeamTracks]int
	isBaseline             bool
	tierAppUnsatisfied     int
	hasNonTargetCrestSpend bool
	strictFodderUnsat      [maxBeamTracks]int8
	fullPriceTrackMask     uint8
	fodderSavedScore       int64
}

// choiceGoldAndCrestDemand sums gold and per-track crest demand across a slot choice's assignments
// and deduplicated bootstrap fodder steps (skipping fodder steps already satisfied by an equipped item
// in the same choice, and rejecting inconsistent states where an equipped item is simulated below its
// bootstrap target ilvl).
func choiceGoldAndCrestDemand(
	assignments map[int]upgrades.UpgradedItem,
	trackIdxByCurrency map[int]int,
	mode upgrades.Mode,
) (int64, [maxBeamTracks]int, bool, bool) {
	var gold int64
	var demand [maxBeamTracks]int
	hasCrest := false

	equippedIlvl := make(map[string]int, len(assignments))
	for _, u := range assignments {
		if u.BaseItem.InstanceID != "" {
			equippedIlvl[u.BaseItem.InstanceID] = u.TargetItemLvl
		}
	}

	bootByInst := make(map[string]upgrades.UpgradeStep)
	for _, u := range assignments {
		gold += u.GoldCost
		if u.CrestCost > 0 {
			if mode == upgrades.ModeExisting || mode == upgrades.ModeGoldOnly {
				return 0, demand, false, false
			}
			hasCrest = true
			if idx, ok := trackIdxByCurrency[u.CrestCurrency]; ok {
				demand[idx] += u.CrestCost
			}
		}
		for _, bs := range u.BootstrapSteps {
			if mode == upgrades.ModeExisting || mode == upgrades.ModeGoldOnly {
				return 0, demand, false, false
			}
			if eqIlvl, isEq := equippedIlvl[bs.InstanceID]; isEq {
				if eqIlvl < bs.ToItemLevel {
					return 0, demand, false, false
				}
				continue
			}
			if prev, exists := bootByInst[bs.InstanceID]; !exists || bs.ToItemLevel > prev.ToItemLevel {
				bootByInst[bs.InstanceID] = bs
			}
		}
	}

	for _, bs := range bootByInst {
		gold += bs.GoldCost
		if bs.CrestCost > 0 {
			hasCrest = true
			if idx, ok := trackIdxByCurrency[bs.CrestCurrency]; ok {
				demand[idx] += bs.CrestCost
			}
		}
	}

	return gold, demand, hasCrest, true
}

func buildCrestBudgetHelper(
	char wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	mode upgrades.Mode,
	slotHW map[int]int,
) (int, map[int]int, [maxBeamTracks]int, [maxBeamTracks]bool, func(map[int]upgrades.UpgradedItem) bool) {
	orderedTracks := append([]upgrades.TrackRule(nil), rules.Tracks...)
	sort.Slice(orderedTracks, func(i, j int) bool {
		return orderedTracks[i].TierOrder < orderedTracks[j].TierOrder
	})
	numTracks := len(orderedTracks)
	if numTracks > maxBeamTracks {
		numTracks = maxBeamTracks
	}
	trackIdxByCurrency := make(map[int]int, numTracks)
	var directCrests [maxBeamTracks]int
	var canUpConv [maxBeamTracks]bool
	for i := 0; i < numTracks; i++ {
		curID := orderedTracks[i].CrestCurrencyID
		trackIdxByCurrency[curID] = i
		if cb, ok := char.Currencies[curID]; ok && cb.Quantity > 0 {
			directCrests[i] = cb.Quantity
		}
		canUpConv[i] = upgrades.CanUpConvertTrack(char, orderedTracks[i], slotHW)
	}
	isAffordable := func(p map[int]upgrades.UpgradedItem) bool {
		gold, demand, hasCrest, valid := choiceGoldAndCrestDemand(p, trackIdxByCurrency, mode)
		if !valid || gold > char.Gold {
			return false
		}
		if hasCrest && numTracks > 0 {
			return canAffordPartialCrests(demand, directCrests, canUpConv, numTracks, rules.UpConversionCost, rules.UpConversionYield)
		}
		return true
	}
	return numTracks, trackIdxByCurrency, directCrests, canUpConv, isAffordable
}

func groupMaxDPSGain(group []slotChoice) float64 {
	if len(group) <= 1 {
		return 0
	}
	maxDPS := group[0].scoreDPS
	minDPS := group[0].scoreDPS
	for _, sc := range group[1:] {
		if sc.scoreDPS > maxDPS {
			maxDPS = sc.scoreDPS
		}
		if sc.scoreDPS < minDPS {
			minDPS = sc.scoreDPS
		}
	}
	return maxDPS - minDPS
}

func groupSlotPriority(group []slotChoice) int {
	if len(group) == 0 {
		return 0
	}
	for slot := range group[0].assignments {
		switch slot {
		case wowthing.SlotMainHand, wowthing.SlotOffHand:
			return 5
		case wowthing.SlotTrinket1, wowthing.SlotTrinket2:
			return 4
		case wowthing.SlotHead, wowthing.SlotShoulders, wowthing.SlotChest, wowthing.SlotHands, wowthing.SlotLegs:
			return 3
		case wowthing.SlotRing1, wowthing.SlotRing2:
			return 2
		default:
			return 1
		}
	}
	return 0
}

func canAffordPartialCrests(demand, direct [maxBeamTracks]int, canUpConv [maxBeamTracks]bool, numTracks, convCost, convYield int) bool {
	carry := 0
	for t := 0; t < numTracks; t++ {
		avail := direct[t] + carry
		if demand[t] > avail {
			return false
		}
		surplus := avail - demand[t]
		if canUpConv[t] && convCost > 0 && convYield > 0 {
			carry = (surplus / convCost) * convYield
		} else {
			carry = 0
		}
	}
	return true
}

func canAddEntriesLegally(existing [18]*upgrades.UpgradedItem, entries []beamEntry) bool {
	for i, e := range entries {
		it := e.item.BaseItem
		limitMatches := 0
		checkLimit := it.LimitCategory > 0 && it.LimitCount > 0

		for s := 1; s < len(existing); s++ {
			prev := existing[s]
			if prev == nil {
				continue
			}
			if it.InstanceID != "" && prev.BaseItem.InstanceID == it.InstanceID {
				return false
			}
			if it.Unique == 1 && prev.BaseItem.Unique == 1 && prev.BaseItem.ItemID == it.ItemID {
				return false
			}
			if checkLimit && prev.BaseItem.LimitCategory == it.LimitCategory {
				limitMatches++
			}
		}
		for j := 0; j < i; j++ {
			prev := entries[j].item
			if it.InstanceID != "" && prev.BaseItem.InstanceID == it.InstanceID {
				return false
			}
			if it.Unique == 1 && prev.BaseItem.Unique == 1 && prev.BaseItem.ItemID == it.ItemID {
				return false
			}
			if checkLimit && prev.BaseItem.LimitCategory == it.LimitCategory {
				limitMatches++
			}
		}
		if checkLimit && limitMatches+1 > it.LimitCount {
			return false
		}
	}
	return true
}

func materializePartialSlots(slots [18]*upgrades.UpgradedItem) map[int]upgrades.UpgradedItem {
	m := make(map[int]upgrades.UpgradedItem, 16)
	for s := 1; s < len(slots); s++ {
		if slots[s] != nil {
			m[s] = *slots[s]
		}
	}
	return m
}

func sortPartialLoadouts(list []partialLoadout) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].scoreDPS != list[j].scoreDPS {
			return list[i].scoreDPS > list[j].scoreDPS
		}
		if list[i].scoreIlvl != list[j].scoreIlvl {
			return list[i].scoreIlvl > list[j].scoreIlvl
		}
		return list[i].catalystCharges < list[j].catalystCharges
	})
}

func groupIsTierSlot(group []slotChoice) bool {
	if len(group) == 0 {
		return false
	}
	for slot := range group[0].assignments {
		if upgrades.IsTierSlot(slot) {
			return true
		}
	}
	return false
}

func groupIsTrinketSlot(group []slotChoice) bool {
	if len(group) == 0 {
		return false
	}
	for slot := range group[0].assignments {
		if slot == wowthing.SlotTrinket1 || slot == wowthing.SlotTrinket2 {
			return true
		}
	}
	return false
}

func pairedSlotCalibrationKey(otherSlot int, probeVK string) string {
	return fmt.Sprintf("cal:%d:%s", otherSlot, probeVK)
}

func parsePairedSlotCalibrationKey(vk string) (int, string, bool) {
	return parseTaggedSlotKey(vk, "cal:")
}

func pairedSlotOtherVariantKey(otherSlot int, vk string) string {
	return fmt.Sprintf("other:%d:%s", otherSlot, vk)
}

func parsePairedSlotOtherVariantKey(vk string) (int, string, bool) {
	return parseTaggedSlotKey(vk, "other:")
}

func parseTaggedSlotKey(vk, prefix string) (int, string, bool) {
	if !strings.HasPrefix(vk, prefix) {
		return 0, "", false
	}
	rest := vk[len(prefix):]
	sep := strings.IndexByte(rest, ':')
	if sep <= 0 || sep+1 >= len(rest) {
		return 0, "", false
	}
	slot, err := strconv.Atoi(rest[:sep])
	if err != nil {
		return 0, "", false
	}
	return slot, rest[sep+1:], true
}

// ResolveStage0VariantScores converts raw Stage 0 screening scores into per-variant deltas relative
// to stage0Char's baseline, and calibrates paired equipped slots (Ring1/Ring2, Trinket1/Trinket2)
// using the cross-slot probes emitted by BuildSingleSlotScreenCandidates so the second equipped
// item and its upgrades sit on the exact same DPS/HPS scale as all bag candidates.
func ResolveStage0VariantScores(
	stage0Char wowthing.CharacterProfile,
	candToVariant map[string]string,
	candScores map[string]float64,
	baselineScore float64,
) map[string]float64 {
	variantScores := make(map[string]float64, len(candToVariant)+len(stage0Char.EquippedItems)+1)
	baselineWeapons := make(map[int]upgrades.UpgradedItem, 2)
	for slot, it := range stage0Char.EquippedItems {
		rank := 0
		if it.Upgrade != nil {
			rank = it.Upgrade.CurrentRank
		}
		u := upgrades.UpgradedItem{
			BaseItem:       it,
			TargetRank:     rank,
			TargetItemLvl:  it.ItemLevel,
			TargetBonusIDs: append([]int(nil), it.BonusIDs...),
		}
		variantScores[VariantKey(u)] = 0
		if slot == wowthing.SlotMainHand || slot == wowthing.SlotOffHand {
			baselineWeapons[slot] = u
		}
	}
	if len(baselineWeapons) > 0 {
		variantScores[WeaponComboKey(baselineWeapons)] = 0
	}

	// First pass: record all regular single-slot, other-slot unique duplicate, and weapon-combo deltas.
	otherSlotExtraKeys := make(map[int][]string, 2)
	for candID, vk := range candToVariant {
		if strings.HasPrefix(vk, "cal:") {
			continue
		}
		score, ok := candScores[candID]
		if !ok || score <= 0 {
			continue
		}
		if otherSlot, realVK, isOther := parsePairedSlotOtherVariantKey(vk); isOther {
			variantScores[realVK] = score - baselineScore
			otherSlotExtraKeys[otherSlot] = append(otherSlotExtraKeys[otherSlot], realVK)
			continue
		}
		variantScores[vk] = score - baselineScore
	}

	// Second pass: calibrate paired slots (Ring1/Ring2 and Trinket1/Trinket2).
	// Each probe P was screened in bagSlot (deltaBag = V(P) - V(bagSlot)) and in otherSlot
	// (deltaOther = V(P) - V(otherSlot)), so V(otherSlot) - V(bagSlot) = deltaBag - deltaOther.
	offsetSums := make(map[int]float64, 2)
	offsetCounts := make(map[int]int, 2)
	for candID, vk := range candToVariant {
		otherSlot, probeVK, isCal := parsePairedSlotCalibrationKey(vk)
		if !isCal {
			continue
		}
		deltaBag, okBag := variantScores[probeVK]
		otherScore, okOther := candScores[candID]
		if !okBag || !okOther || otherScore <= 0 {
			continue
		}
		deltaOther := otherScore - baselineScore
		offsetSums[otherSlot] += deltaBag - deltaOther
		offsetCounts[otherSlot]++
	}

	for otherSlot, count := range offsetCounts {
		if count == 0 {
			continue
		}
		eqOther, ok := stage0Char.EquippedItems[otherSlot]
		if !ok || eqOther.InstanceID == "" {
			continue
		}
		offset := offsetSums[otherSlot] / float64(count)
		prefix := eqOther.InstanceID + "@"
		shifted := make(map[string]bool)
		for vk := range variantScores {
			if strings.HasPrefix(vk, prefix) {
				variantScores[vk] += offset
				shifted[vk] = true
			}
		}
		for _, vk := range otherSlotExtraKeys[otherSlot] {
			if !shifted[vk] {
				variantScores[vk] += offset
				shifted[vk] = true
			}
		}
	}

	return variantScores
}

func baselinePairedSlotDPS(char wowthing.CharacterProfile, slot1, slot2 int, variantDPS map[string]float64) float64 {
	if len(variantDPS) == 0 {
		return 0
	}
	total := 0.0
	for _, slot := range []int{slot1, slot2} {
		it, ok := char.EquippedItems[slot]
		if !ok || it.ItemID <= 0 {
			continue
		}
		rank := 0
		if it.Upgrade != nil {
			rank = it.Upgrade.CurrentRank
		}
		total += lookupVariantDPS(upgrades.UpgradedItem{
			BaseItem:      it,
			TargetRank:    rank,
			TargetItemLvl: it.ItemLevel,
		}, variantDPS)
	}
	return total
}

func groupIsUnsatisfiedTierAppSlot(group []slotChoice, plan upgrades.TierAppearancePlan) bool {
	if !plan.Active || len(plan.UnsatisfiedSlots) == 0 || len(group) == 0 {
		return false
	}
	for slot := range group[0].assignments {
		if plan.UnsatisfiedSlots[slot] {
			return true
		}
	}
	return false
}

func groupHasDiscountedFodderUpgrade(group []slotChoice, rules upgrades.SeasonRules, slotHW map[int]int) bool {
	for _, sc := range group {
		for _, u := range sc.assignments {
			if _, isDisc, _ := upgrades.IsItemDiscountedUpgradeOnTrack(u, rules, slotHW); isDisc {
				return true
			}
		}
	}
	return false
}

func totalStrictUnsat(unsat [maxBeamTracks]int8, numTracks int) int {
	sum := 0
	for i := 0; i < numTracks; i++ {
		if unsat[i] > 0 {
			sum += int(unsat[i])
		}
	}
	return sum
}

func loadoutHasAnyFullPriceSpend(
	slotMap map[int]upgrades.UpgradedItem,
	rules upgrades.SeasonRules,
	slotHW map[int]int,
) bool {
	for _, u := range slotMap {
		if _, isFull := upgrades.IsItemUpgradeFullPriceForStrictFodder(u, rules, slotHW); isFull {
			return true
		}
	}
	return false
}

func loadoutViolatesStrictFodder(
	slotMap map[int]upgrades.UpgradedItem,
	groups [][]slotChoice,
	groupHasStrictTrack [][maxBeamTracks]bool,
	trackIdxByTrackID map[int]int,
	numTracks int,
	rules upgrades.SeasonRules,
	slotHW map[int]int,
) bool {
	var fullMask uint8
	for _, u := range slotMap {
		if trID, isFull := upgrades.IsItemUpgradeFullPriceForStrictFodder(u, rules, slotHW); isFull {
			if ti, ok := trackIdxByTrackID[trID]; ok {
				fullMask |= uint8(1 << ti)
			}
		}
	}
	if fullMask == 0 {
		return false
	}
	for gi, group := range groups {
		if len(group) == 0 {
			continue
		}
		for ti := 0; ti < numTracks; ti++ {
			if !groupHasStrictTrack[gi][ti] || (fullMask&uint8(1<<ti)) == 0 {
				continue
			}
			satisfied := false
			for slot := range group[0].assignments {
				if u, ok := slotMap[slot]; ok {
					if trID, isDisc, reachesMax := upgrades.IsItemDiscountedUpgradeOnTrack(u, rules, slotHW); isDisc && reachesMax {
						if idx, ok := trackIdxByTrackID[trID]; ok && idx == ti {
							satisfied = true
							break
						}
					}
				}
			}
			if !satisfied {
				return true
			}
		}
	}
	return false
}

func partialHasZeroCrests(p partialLoadout) bool {
	for _, c := range p.crestDemand {
		if c > 0 {
			return false
		}
	}
	return true
}

func trimPartialBeam(
	nextBeam []partialLoadout,
	beamLimit int,
	stratifyTier bool,
	tierSlotsDone bool,
	stratifyCrests bool,
	stratifyTierApp bool,
	stratifyStrictFodder bool,
	preferFodderSavings bool,
	numTracks int,
) []partialLoadout {
	if len(nextBeam) <= beamLimit {
		return nextBeam
	}
	var ordered []partialLoadout
	if stratifyCrests {
		ordered = orderBeamByCrestBuckets(nextBeam, stratifyTier, stratifyTierApp, stratifyStrictFodder, preferFodderSavings, numTracks)
	} else if stratifyTier && tierSlotsDone {
		ordered = orderFinalCandidates(nextBeam, beamLimit, true, preferFodderSavings)
	} else {
		ordered = orderFinalBeam(nextBeam, stratifyTier)
	}
	trimmed := make([]partialLoadout, 0, beamLimit)
	hasBase := false
	hasZeroCrest := false
	for _, p := range ordered {
		if len(trimmed) < beamLimit {
			trimmed = append(trimmed, p)
			if p.isBaseline {
				hasBase = true
			}
			if partialHasZeroCrests(p) {
				hasZeroCrest = true
			}
		} else {
			if !hasBase && p.isBaseline {
				trimmed[len(trimmed)-1] = p
				hasBase = true
				if partialHasZeroCrests(p) {
					hasZeroCrest = true
				}
			} else if !hasZeroCrest && partialHasZeroCrests(p) {
				replaceIdx := len(trimmed) - 1
				if trimmed[replaceIdx].isBaseline && replaceIdx > 0 {
					replaceIdx--
				}
				trimmed[replaceIdx] = p
				hasZeroCrest = true
			}
			if hasBase && hasZeroCrest {
				break
			}
		}
	}
	return trimmed
}

// orderBeamByCrestBuckets round-robins across distinct crestDemand budget signatures (and tier count
// when Catalyst is active) so spending crests on an earlier slot can never crowd out loadouts that
// saved those crests for higher-value later slots (e.g. Weapons or Trinkets).
func orderBeamByCrestBuckets(
	beam []partialLoadout,
	stratifyTier bool,
	stratifyTierApp bool,
	stratifyStrictFodder bool,
	preferFodderSavings bool,
	numTracks int,
) []partialLoadout {
	type bucketKey struct {
		tier         int
		tierAppUnsat int
		strictUnsat  int
		fodderSaved  int64
		crests       [maxBeamTracks]int
	}
	buckets := make(map[bucketKey][]partialLoadout)
	for _, p := range beam {
		tc := 0
		if stratifyTier {
			tc = p.tierCount
			if tc > 4 {
				tc = 4
			}
		}
		unsat := 0
		if stratifyTierApp {
			unsat = p.tierAppUnsatisfied
			if unsat < 0 {
				unsat = 0
			}
		}
		sUnsat := 0
		if stratifyStrictFodder {
			sUnsat = totalStrictUnsat(p.strictFodderUnsat, numTracks)
		}
		fSaved := int64(0)
		if preferFodderSavings {
			fSaved = p.fodderSavedScore
		}
		k := bucketKey{tier: tc, tierAppUnsat: unsat, strictUnsat: sUnsat, fodderSaved: fSaved, crests: p.crestDemand}
		buckets[k] = append(buckets[k], p)
	}
	keys := make([]bucketKey, 0, len(buckets))
	for k, list := range buckets {
		sortPartialLoadouts(list)
		buckets[k] = list
		keys = append(keys, k)
	}
	tierRank := func(tc int) int {
		switch tc {
		case 4:
			return 0
		case 2:
			return 1
		case 3:
			return 2
		case 1:
			return 3
		default:
			return 4
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if stratifyTierApp && keys[i].tierAppUnsat != keys[j].tierAppUnsat {
			return keys[i].tierAppUnsat < keys[j].tierAppUnsat
		}
		if stratifyStrictFodder && keys[i].strictUnsat != keys[j].strictUnsat {
			return keys[i].strictUnsat < keys[j].strictUnsat
		}
		if preferFodderSavings && keys[i].fodderSaved != keys[j].fodderSaved {
			return keys[i].fodderSaved > keys[j].fodderSaved
		}
		if stratifyTier && keys[i].tier != keys[j].tier {
			return tierRank(keys[i].tier) < tierRank(keys[j].tier)
		}
		bi, bj := buckets[keys[i]][0], buckets[keys[j]][0]
		if bi.scoreDPS != bj.scoreDPS {
			return bi.scoreDPS > bj.scoreDPS
		}
		if bi.scoreIlvl != bj.scoreIlvl {
			return bi.scoreIlvl > bj.scoreIlvl
		}
		for t := 0; t < maxBeamTracks; t++ {
			if keys[i].crests[t] != keys[j].crests[t] {
				return keys[i].crests[t] < keys[j].crests[t]
			}
		}
		return false
	})

	idx := make([]int, len(keys))
	out := make([]partialLoadout, 0, len(beam))
	for len(out) < len(beam) {
		progressed := false
		for ki, k := range keys {
			b := buckets[k]
			if idx[ki] < len(b) {
				out = append(out, b[idx[ki]])
				idx[ki]++
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	return out
}

// orderFinalCandidates prioritizes 4pc and 2pc loadouts when Catalyst is active while reserving
// a modest safety quota (~10%, capped at 24) for 0pc/uncatalyzed loadouts so non-tier combinations
// don't consume half the simulation budget needed to explore 2pc/4pc + off-piece upgrades.
// When preferFodderSavings is active, prioritizes loadouts with higher bag-fodder crest savings
// while reserving a small quota (~20%) for top pure-DPS reference loadouts.
func orderFinalCandidates(beam []partialLoadout, budget int, stratifyTier bool, preferFodderSavings bool) []partialLoadout {
	if preferFodderSavings {
		var saved, plain []partialLoadout
		for _, p := range beam {
			if p.fodderSavedScore > 0 {
				saved = append(saved, p)
			} else {
				plain = append(plain, p)
			}
		}
		if len(saved) > 0 {
			sort.SliceStable(saved, func(i, j int) bool {
				if saved[i].fodderSavedScore != saved[j].fodderSavedScore {
					return saved[i].fodderSavedScore > saved[j].fodderSavedScore
				}
				if saved[i].scoreDPS != saved[j].scoreDPS {
					return saved[i].scoreDPS > saved[j].scoreDPS
				}
				if saved[i].scoreIlvl != saved[j].scoreIlvl {
					return saved[i].scoreIlvl > saved[j].scoreIlvl
				}
				return saved[i].catalystCharges < saved[j].catalystCharges
			})
			plainOrdered := orderFinalCandidates(plain, budget, stratifyTier, false)
			plainQuota := budget / 5
			if plainQuota < 6 {
				plainQuota = 6
			}
			if plainQuota > 24 {
				plainQuota = 24
			}
			if plainQuota > len(plainOrdered) {
				plainQuota = len(plainOrdered)
			}
			savedLimit := budget - plainQuota
			if savedLimit < 0 {
				savedLimit = 0
			}
			if savedLimit > len(saved) {
				savedLimit = len(saved)
			}
			out := make([]partialLoadout, 0, len(beam))
			out = append(out, saved[:savedLimit]...)
			out = append(out, plainOrdered[:plainQuota]...)
			out = append(out, saved[savedLimit:]...)
			out = append(out, plainOrdered[plainQuota:]...)
			return out
		}
	}
	if !stratifyTier {
		out := append([]partialLoadout(nil), beam...)
		sortPartialLoadouts(out)
		return out
	}

	var tier4, tier2, other []partialLoadout
	for _, p := range beam {
		switch {
		case p.tierCount >= 4:
			tier4 = append(tier4, p)
		case p.tierCount >= 2:
			tier2 = append(tier2, p)
		default:
			other = append(other, p)
		}
	}
	if len(tier4) == 0 && len(tier2) == 0 {
		out := append([]partialLoadout(nil), beam...)
		sortPartialLoadouts(out)
		return out
	}

	sortPartialLoadouts(tier4)
	sortPartialLoadouts(tier2)
	sortPartialLoadouts(other)

	otherQuota := budget / 10
	if otherQuota < 8 {
		otherQuota = 8
	}
	if otherQuota > 24 {
		otherQuota = 24
	}
	if otherQuota > len(other) {
		otherQuota = len(other)
	}

	out := make([]partialLoadout, 0, len(beam))
	// Emit top 4pc and 2pc loadouts first (interleaving 2:1 when both exist), then the 0pc/other quota,
	// then any remaining leftovers in case budget exceeds the prioritized pool.
	i4, i2 := 0, 0
	tierBudget := budget - otherQuota
	if tierBudget < 0 {
		tierBudget = 0
	}
	for len(out) < tierBudget && (i4 < len(tier4) || i2 < len(tier2)) {
		for k := 0; k < 2 && i4 < len(tier4) && len(out) < tierBudget; k++ {
			out = append(out, tier4[i4])
			i4++
		}
		if i2 < len(tier2) && len(out) < tierBudget {
			out = append(out, tier2[i2])
			i2++
		}
	}
	out = append(out, other[:otherQuota]...)
	// Append any remaining candidates in priority order in case budget wasn't yet filled.
	out = append(out, tier4[i4:]...)
	out = append(out, tier2[i2:]...)
	out = append(out, other[otherQuota:]...)
	return out
}

// orderFinalBeam orders beam loadouts. When Catalyst is active, interleaves buckets by achieved tier count
// (prioritizing 4pc and 2pc completions alongside 3pc/1pc/0pc) so non-additive tier set bonuses are never
// crowded out by small single-slot secondary-stat deltas before SimulationCraft / QE Live evaluates them.
func orderFinalBeam(beam []partialLoadout, stratifyTier bool) []partialLoadout {
	if !stratifyTier {
		out := append([]partialLoadout(nil), beam...)
		sortPartialLoadouts(out)
		return out
	}

	buckets := make(map[int][]partialLoadout, 5)
	for _, p := range beam {
		tc := p.tierCount
		if tc > 4 {
			tc = 4
		}
		buckets[tc] = append(buckets[tc], p)
	}
	for tc := range buckets {
		sortPartialLoadouts(buckets[tc])
	}

	// Interleave order: 4pc first, then 2pc, then 0pc/3pc/1pc so every tier milestone gets fair representation.
	tierOrder := []int{4, 2, 3, 1, 0}
	idx := make(map[int]int, 5)
	out := make([]partialLoadout, 0, len(beam))
	for len(out) < len(beam) {
		progressed := false
		for _, tc := range tierOrder {
			b := buckets[tc]
			i := idx[tc]
			if i < len(b) {
				out = append(out, b[i])
				idx[tc] = i + 1
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	return out
}

func hasCatalyzedChoice(group []slotChoice) bool {
	for _, sc := range group {
		for _, u := range sc.assignments {
			if u.Catalyzed {
				return true
			}
		}
	}
	return false
}

func applyPinAndCap(
	pool []upgrades.UpgradedItem,
	equipped wowthing.GearItem,
	pinnedInstanceID string,
	mode upgrades.Mode,
	maxPerSlot int,
	variantDPS map[string]float64,
	preserveCatalyst bool,
) []upgrades.UpgradedItem {
	return applyPinAndCapWithPredicate(pool, equipped, pinnedInstanceID, mode, maxPerSlot, variantDPS, preserveCatalyst, nil)
}

func applyPinAndCapWithPredicate(
	pool []upgrades.UpgradedItem,
	equipped wowthing.GearItem,
	pinnedInstanceID string,
	mode upgrades.Mode,
	maxPerSlot int,
	variantDPS map[string]float64,
	preserveCatalyst bool,
	preserveMatch func(upgrades.UpgradedItem) bool,
) []upgrades.UpgradedItem {
	if pinnedInstanceID != "" {
		var pinned []upgrades.UpgradedItem
		for _, u := range pool {
			if u.BaseItem.InstanceID == pinnedInstanceID {
				pinned = append(pinned, u)
			}
		}
		if len(pinned) > 0 {
			pool = pinned
		}
	}
	// In gold-only mode, each (item, catalyzed) pair is strictly better at its highest free-crest rank.
	// If a 0-gold equipped baseline was explicitly preserved (low-gold account), retain it alongside.
	if mode == upgrades.ModeGoldOnly {
		type instCatKey struct {
			inst string
			cat  bool
		}
		bestByInst := make(map[instCatKey]upgrades.UpgradedItem)
		zeroGoldEq := make(map[instCatKey]upgrades.UpgradedItem)
		for _, u := range pool {
			k := instCatKey{u.BaseItem.InstanceID, u.Catalyzed}
			if u.TotalGoldCost() == 0 && u.TotalCrestCost() == 0 && !u.Catalyzed && u.BaseItem.InstanceID == equipped.InstanceID {
				zeroGoldEq[k] = u
			}
			if prev, ok := bestByInst[k]; !ok || u.TargetItemLvl > prev.TargetItemLvl {
				bestByInst[k] = u
			}
		}
		pool = pool[:0]
		for k, u := range bestByInst {
			pool = append(pool, u)
			if z, ok := zeroGoldEq[k]; ok && z.TargetItemLvl != u.TargetItemLvl {
				pool = append(pool, z)
			}
		}
	}

	sort.SliceStable(pool, func(i, j int) bool {
		di, dj := lookupVariantDPS(pool[i], variantDPS), lookupVariantDPS(pool[j], variantDPS)
		if di != dj {
			return di > dj
		}
		if pool[i].TargetItemLvl != pool[j].TargetItemLvl {
			return pool[i].TargetItemLvl > pool[j].TargetItemLvl
		}
		if pool[i].TotalCrestCost() != pool[j].TotalCrestCost() {
			return pool[i].TotalCrestCost() < pool[j].TotalCrestCost()
		}
		// On equal score/ilvl/crests, prefer current-season tier pieces and currently equipped items
		// over bag items (so "bag-..." never alphabetically beats "eq-..." tier gear).
		ti, tj := upgrades.IsTierSetItem(pool[i].EffectiveItemID()), upgrades.IsTierSetItem(pool[j].EffectiveItemID())
		if ti != tj {
			return ti
		}
		if equipped.InstanceID != "" {
			ei := pool[i].BaseItem.InstanceID == equipped.InstanceID
			ej := pool[j].BaseItem.InstanceID == equipped.InstanceID
			if ei != ej {
				return ei
			}
		}
		// Prefer un-catalyzed on exact ties, then direct over bootstrap, then deterministic variant key ordering.
		if pool[i].Catalyzed != pool[j].Catalyzed {
			return !pool[i].Catalyzed
		}
		if pool[i].HasBootstrap() != pool[j].HasBootstrap() {
			return !pool[i].HasBootstrap()
		}
		return VariantKey(pool[i]) < VariantKey(pool[j])
	})

	if len(pool) <= maxPerSlot {
		return pool
	}

	// Ensure equipped baseline (and top catalyzed option(s) when Catalyst is active) are preserved when trimming.
	out := make([]upgrades.UpgradedItem, 0, maxPerSlot)
	used := make(map[int]bool, maxPerSlot)
	addIdx := func(i int) {
		if !used[i] && len(out) < maxPerSlot {
			used[i] = true
			out = append(out, pool[i])
		}
	}

	if preserveCatalyst {
		// Reserve best uncatalyzed + best catalyzed first so tier completions are always explored.
		for i, u := range pool {
			if !u.Catalyzed {
				addIdx(i)
				break
			}
		}
		for i, u := range pool {
			if u.Catalyzed {
				addIdx(i)
				break
			}
		}
	}
	// Fill remaining base slots in score order.
	for i := range pool {
		if len(out) >= maxPerSlot {
			break
		}
		addIdx(i)
	}

	// Compute ilvl cutoff from the last item in the top-maxPerSlot ranked set (BEFORE appending an
	// under-leveled equipped baseline), then include every additional distinct item/Catalyst/bootstrap state
	// that can reach >= cutoffIlvl so equal-ilvl contenders are never arbitrarily cut off.
	if len(out) > 0 {
		cutoffIlvl := out[len(out)-1].TargetItemLvl
		type instCatBootKey struct {
			inst string
			cat  bool
			boot bool
		}
		seenInstCat := make(map[instCatBootKey]bool, len(out))
		for _, u := range out {
			seenInstCat[instCatBootKey{u.BaseItem.InstanceID, u.Catalyzed, u.HasBootstrap()}] = true
		}
		for i, u := range pool {
			if used[i] || u.TargetItemLvl < cutoffIlvl {
				continue
			}
			k := instCatBootKey{u.BaseItem.InstanceID, u.Catalyzed, u.HasBootstrap()}
			if seenInstCat[k] {
				continue
			}
			seenInstCat[k] = true
			used[i] = true
			out = append(out, u)
		}
	}

	// Always preserve the 0-crest uncatalyzed equipped baseline (plus exact 0-gold baseline if present,
	// the best 0-crest uncatalyzed option, and the best lower-track bootstrapped option in the slot)
	// so all-currency mode never forces higher-tier crest spend when a free or bootstrapped path exists.
	if equipped.InstanceID != "" {
		hasFreeEq := false
		hasZeroGoldEq := false
		for _, u := range out {
			if u.BaseItem.InstanceID == equipped.InstanceID && !u.Catalyzed && u.TotalCrestCost() == 0 {
				hasFreeEq = true
				if u.TotalGoldCost() == 0 {
					hasZeroGoldEq = true
				}
			}
		}
		if !hasFreeEq {
			for i, u := range pool {
				if !used[i] && u.BaseItem.InstanceID == equipped.InstanceID && !u.Catalyzed && u.TotalCrestCost() == 0 {
					used[i] = true
					out = append(out, u)
					hasFreeEq = true
					if u.TotalGoldCost() == 0 {
						hasZeroGoldEq = true
					}
					break
				}
			}
		}
		if !hasZeroGoldEq {
			for i, u := range pool {
				if !used[i] && u.BaseItem.InstanceID == equipped.InstanceID && !u.Catalyzed && u.TotalCrestCost() == 0 && u.TotalGoldCost() == 0 {
					used[i] = true
					out = append(out, u)
					break
				}
			}
		}
	}
	// Also ensure the top-scoring 0-crest uncatalyzed option in the slot is kept (e.g., a free bag upgrade
	// or pinned bag item whose top ranks all spend crests).
	hasBestFree := false
	for i, u := range pool {
		if !u.Catalyzed && u.TotalCrestCost() == 0 {
			if used[i] {
				hasBestFree = true
			} else if !hasBestFree {
				used[i] = true
				out = append(out, u)
				hasBestFree = true
			}
			break
		}
	}
	// Preserve the best bootstrapped variant (e.g. Hero 2/6 via Champion fodder) and the best
	// slot-level tier-appearance bootstrap variant (e.g. Champion+Socket belt + bag Hero 321, or
	// BiS non-tier Hero off-piece + dropped Tier Hero 321 in bags) if not already kept.
	hasBoot := false
	hasAppBoot := false
	for _, u := range out {
		if !u.Catalyzed && u.HasBootstrap() {
			if u.HasAppearanceBootstrap() {
				hasAppBoot = true
			} else {
				hasBoot = true
			}
		}
	}
	if !hasBoot {
		for i, u := range pool {
			if !used[i] && !u.Catalyzed && u.HasBootstrap() && !u.HasAppearanceBootstrap() {
				used[i] = true
				out = append(out, u)
				break
			}
		}
	}
	if !hasAppBoot {
		for i, u := range pool {
			if !used[i] && !u.Catalyzed && u.HasAppearanceBootstrap() {
				used[i] = true
				out = append(out, u)
				break
			}
		}
	}
	// Preserve the highest-scoring option matching preserveMatch (e.g. a 6/6 tier-appearance piece)
	// if not already kept.
	if preserveMatch != nil {
		hasMatch := false
		for _, u := range out {
			if preserveMatch(u) {
				hasMatch = true
				break
			}
		}
		if !hasMatch {
			for i, u := range pool {
				if !used[i] && preserveMatch(u) {
					used[i] = true
					out = append(out, u)
					break
				}
			}
		}
	}
	return out
}

func applyPairPoolCap(
	pool []upgrades.UpgradedItem,
	eq1, eq2 wowthing.GearItem,
	pin1, pin2 string,
	mode upgrades.Mode,
	maxPool int,
	variantDPS map[string]float64,
) []upgrades.UpgradedItem {
	if mode == upgrades.ModeGoldOnly {
		bestByInst := make(map[string]upgrades.UpgradedItem)
		zeroGoldEq := make(map[string]upgrades.UpgradedItem)
		for _, u := range pool {
			if u.TotalGoldCost() == 0 && u.TotalCrestCost() == 0 && (u.BaseItem.InstanceID == eq1.InstanceID || u.BaseItem.InstanceID == eq2.InstanceID) {
				zeroGoldEq[u.BaseItem.InstanceID] = u
			}
			if prev, ok := bestByInst[u.BaseItem.InstanceID]; !ok || u.TargetItemLvl > prev.TargetItemLvl {
				bestByInst[u.BaseItem.InstanceID] = u
			}
		}
		pool = pool[:0]
		for id, u := range bestByInst {
			pool = append(pool, u)
			if z, ok := zeroGoldEq[id]; ok && z.TargetItemLvl != u.TargetItemLvl {
				pool = append(pool, z)
			}
		}
	}

	sort.SliceStable(pool, func(i, j int) bool {
		di, dj := lookupVariantDPS(pool[i], variantDPS), lookupVariantDPS(pool[j], variantDPS)
		if di != dj {
			return di > dj
		}
		if pool[i].TargetItemLvl != pool[j].TargetItemLvl {
			return pool[i].TargetItemLvl > pool[j].TargetItemLvl
		}
		if pool[i].TotalCrestCost() != pool[j].TotalCrestCost() {
			return pool[i].TotalCrestCost() < pool[j].TotalCrestCost()
		}
		if pool[i].HasBootstrap() != pool[j].HasBootstrap() {
			return !pool[i].HasBootstrap()
		}
		return VariantKey(pool[i]) < VariantKey(pool[j])
	})
	if len(pool) <= maxPool {
		return pool
	}
	out := append([]upgrades.UpgradedItem(nil), pool[:maxPool]...)
	cutoffIlvl := out[len(out)-1].TargetItemLvl
	usedIdx := make(map[int]bool, len(out)+8)
	seenInst := make(map[string]bool, len(out)+4)
	seenFreeInst := make(map[string]bool, len(out)+4)
	seenZeroGoldInst := make(map[string]bool, len(out)+4)
	seenBootInst := make(map[string]bool, len(out)+4)
	for i, u := range out {
		usedIdx[i] = true
		seenInst[u.BaseItem.InstanceID] = true
		if u.HasBootstrap() {
			seenBootInst[u.BaseItem.InstanceID] = true
		}
		if u.TotalCrestCost() == 0 {
			seenFreeInst[u.BaseItem.InstanceID] = true
			if u.TotalGoldCost() == 0 {
				seenZeroGoldInst[u.BaseItem.InstanceID] = true
			}
		}
	}
	// Include any additional distinct rings/trinkets that can reach >= the last kept item's ilvl.
	for i := maxPool; i < len(pool); i++ {
		u := pool[i]
		if u.TargetItemLvl >= cutoffIlvl && !seenInst[u.BaseItem.InstanceID] {
			usedIdx[i] = true
			seenInst[u.BaseItem.InstanceID] = true
			if u.HasBootstrap() {
				seenBootInst[u.BaseItem.InstanceID] = true
			}
			if u.TotalCrestCost() == 0 {
				seenFreeInst[u.BaseItem.InstanceID] = true
				if u.TotalGoldCost() == 0 {
					seenZeroGoldInst[u.BaseItem.InstanceID] = true
				}
			}
			out = append(out, u)
		}
	}
	ensureFreeInst := func(id string) {
		if id == "" {
			return
		}
		if !seenFreeInst[id] {
			for i, u := range pool {
				if !usedIdx[i] && u.BaseItem.InstanceID == id && u.TotalCrestCost() == 0 {
					usedIdx[i] = true
					seenInst[id] = true
					seenFreeInst[id] = true
					if u.TotalGoldCost() == 0 {
						seenZeroGoldInst[id] = true
					}
					out = append(out, u)
					break
				}
			}
		}
		if !seenZeroGoldInst[id] {
			for i, u := range pool {
				if !usedIdx[i] && u.BaseItem.InstanceID == id && u.TotalCrestCost() == 0 && u.TotalGoldCost() == 0 {
					usedIdx[i] = true
					seenZeroGoldInst[id] = true
					out = append(out, u)
					break
				}
			}
		}
		if !seenBootInst[id] {
			for i, u := range pool {
				if !usedIdx[i] && u.BaseItem.InstanceID == id && u.HasBootstrap() {
					usedIdx[i] = true
					seenBootInst[id] = true
					out = append(out, u)
					break
				}
			}
		}
		if !seenInst[id] {
			for i, u := range pool {
				if !usedIdx[i] && u.BaseItem.InstanceID == id {
					usedIdx[i] = true
					seenInst[id] = true
					out = append(out, u)
					break
				}
			}
		}
	}
	ensureFreeInst(pin1)
	ensureFreeInst(pin2)
	ensureFreeInst(eq1.InstanceID)
	ensureFreeInst(eq2.InstanceID)
	// Also preserve the highest-scoring bootstrapped variant in the pair pool if none is kept yet.
	if len(seenBootInst) == 0 {
		for i, u := range pool {
			if !usedIdx[i] && u.HasBootstrap() {
				usedIdx[i] = true
				out = append(out, u)
				break
			}
		}
	}
	return out
}

func filterPinnedPairs(
	pairs []map[int]upgrades.UpgradedItem,
	slot1, slot2 int,
	pin1, pin2 string,
) []map[int]upgrades.UpgradedItem {
	if (pin1 == "" && pin2 == "") || len(pairs) == 0 {
		return pairs
	}
	var filtered []map[int]upgrades.UpgradedItem
	for _, p := range pairs {
		u1, has1 := p[slot1]
		u2, has2 := p[slot2]
		id1, id2 := "", ""
		if has1 {
			id1 = u1.BaseItem.InstanceID
		}
		if has2 {
			id2 = u2.BaseItem.InstanceID
		}
		matchDirect := (pin1 == "" || id1 == pin1) && (pin2 == "" || id2 == pin2)
		matchSwapped := has1 && has2 && (pin1 == "" || id2 == pin1) && (pin2 == "" || id1 == pin2)
		if matchDirect {
			filtered = append(filtered, p)
		} else if matchSwapped {
			filtered = append(filtered, map[int]upgrades.UpgradedItem{
				slot1: u2,
				slot2: u1,
			})
		}
	}
	if len(filtered) == 0 {
		return pairs
	}
	return filtered
}

func buildUnorderedPairs(slot1, slot2 int, pool []upgrades.UpgradedItem, eq1, eq2 wowthing.GearItem) []map[int]upgrades.UpgradedItem {
	return buildUnorderedPairsWithPins(slot1, slot2, pool, eq1, eq2, "", "")
}

func buildUnorderedPairsWithPins(slot1, slot2 int, pool []upgrades.UpgradedItem, eq1, eq2 wowthing.GearItem, pin1, pin2 string) []map[int]upgrades.UpgradedItem {
	if len(pool) == 0 {
		return nil
	}
	if len(pool) == 1 {
		if pool[0].BaseItem.InstanceID == eq2.InstanceID && eq2.InstanceID != "" {
			return []map[int]upgrades.UpgradedItem{{slot2: pool[0]}}
		}
		return []map[int]upgrades.UpgradedItem{{slot1: pool[0]}}
	}
	var pairs []map[int]upgrades.UpgradedItem
	for i := 0; i < len(pool); i++ {
		for j := i + 1; j < len(pool); j++ {
			a, b := pool[i], pool[j]
			// Same physical item instance cannot occupy both slots.
			if a.BaseItem.InstanceID == b.BaseItem.InstanceID {
				continue
			}
			// Unique-equipped item ID check:
			// - Trinkets are always unique-equipped by ItemID in retail WoW.
			// - Non-crafted rings (dungeon, raid, Prey, PvP, world) are unique-equipped by ItemID.
			if a.BaseItem.ItemID == b.BaseItem.ItemID &&
				(a.BaseItem.Unique == 1 ||
					slot1 == wowthing.SlotTrinket1 ||
					(slot1 == wowthing.SlotRing1 && isRingUniqueEquipped(a.BaseItem, eq1, eq2))) {
				continue
			}
			// Preserve existing equipped slot assignment so unchanged rings/trinkets never swap slots!
			s1, s2 := a, b
			if (eq2.InstanceID != "" && a.BaseItem.InstanceID == eq2.InstanceID) ||
				(eq1.InstanceID != "" && b.BaseItem.InstanceID == eq1.InstanceID) {
				s1, s2 = b, a
			}
			pairs = append(pairs, map[int]upgrades.UpgradedItem{
				slot1: s1,
				slot2: s2,
			})
		}
	}
	// If all variants in pool share the same physical instance (or same unique-equipped ItemID),
	// preserve them as single-slot assignments rather than dropping the slot completely.
	if len(pairs) == 0 {
		singles := make([]map[int]upgrades.UpgradedItem, 0, len(pool))
		for _, u := range pool {
			targetSlot := slot1
			if eq2.InstanceID != "" && u.BaseItem.InstanceID == eq2.InstanceID && eq1.InstanceID != eq2.InstanceID {
				targetSlot = slot2
			}
			singles = append(singles, map[int]upgrades.UpgradedItem{targetSlot: u})
		}
		return singles
	}
	return deduplicateSlotCombos(
		pairs,
		[]int{slot1, slot2},
		map[int]string{slot1: eq1.InstanceID, slot2: eq2.InstanceID},
		map[int]string{slot1: pin1, slot2: pin2},
		true,
	)
}

func buildWeaponCombinations(
	pool []upgrades.UpgradedItem,
	char wowthing.CharacterProfile,
	variantDPS map[string]float64,
	maxCombos int,
	pinMH, pinOH string,
) []map[int]upgrades.UpgradedItem {
	return buildWeaponCombinationsWithFilter(pool, char, variantDPS, maxCombos, pinMH, pinOH, upgrades.ModeExisting, upgrades.SeasonRules{}, nil, nil)
}

func comboTotalCrests(m map[int]upgrades.UpgradedItem) int {
	total := 0
	for _, u := range m {
		total += u.TotalCrestCost()
	}
	return total
}

func slotChoiceTotalCrests(sc slotChoice) int {
	return comboTotalCrests(sc.assignments)
}

func buildWeaponCombinationsWithFilter(
	pool []upgrades.UpgradedItem,
	char wowthing.CharacterProfile,
	variantDPS map[string]float64,
	maxCombos int,
	pinMH, pinOH string,
	mode upgrades.Mode,
	rules upgrades.SeasonRules,
	slotHW map[int]int,
	isAffordable func(map[int]upgrades.UpgradedItem) bool,
) []map[int]upgrades.UpgradedItem {
	if len(pool) == 0 {
		return nil
	}
	if maxCombos <= 0 {
		maxCombos = 12
	}

	// Prefer weapons whose PrimaryStat matches the active specialization (e.g., never pair Intellect
	// healer weapons on an Agility Brewmaster Monk when Agility weapons are available).
	statMatched := make([]upgrades.UpgradedItem, 0, len(pool))
	for _, u := range pool {
		if IsPrimaryStatCompatible(u.BaseItem.PrimaryStat, char.ActiveSpecID) {
			statMatched = append(statMatched, u)
		}
	}
	eqMHID := char.EquippedItems[wowthing.SlotMainHand].InstanceID
	eqOHID := char.EquippedItems[wowthing.SlotOffHand].InstanceID
	combos := enumerateWeaponPairsWithEquippedAndPins(statMatched, char.ActiveSpecID, eqMHID, eqOHID, pinMH, pinOH)
	if len(combos) == 0 {
		// Fallback if the character owns zero on-spec weapons (e.g., logged out in off-spec gear with main weapons in bank).
		combos = enumerateWeaponPairsWithEquippedAndPins(pool, char.ActiveSpecID, eqMHID, eqOHID, pinMH, pinOH)
	}
	// In all-currency mode, check whether upgrading an owned equippable 2H weapon in bags first
	// saves crests across any MH+OH / 1H+Shield / dual-wield 1H+1H upgrade pair (before affordability
	// filtering so e.g. 1H 321 + Shield 321 becomes affordable at 100 Hero crests via a bag Hero 2H).
	if mode == upgrades.ModeAllCurrency && len(combos) > 0 && len(rules.Tracks) > 0 {
		expanded := make([]map[int]upgrades.UpgradedItem, 0, len(combos))
		for _, c := range combos {
			mh, hasMH := c[wowthing.SlotMainHand]
			oh, hasOH := c[wowthing.SlotOffHand]
			if hasMH && hasOH {
				if bootMH, bootOH, ok := upgrades.TryTwoHandBootstrapPair(char, mh, oh, mode, rules, slotHW); ok {
					bootCombo := map[int]upgrades.UpgradedItem{
						wowthing.SlotMainHand: bootMH,
						wowthing.SlotOffHand:  bootOH,
					}
					// If the 2H bootstrap uses the exact same crest currency at strictly fewer crests
					// (e.g. 100 Hero via bag Hero 2H instead of 200 Hero directly), prefer it directly;
					// if it uses a lower-tier crest currency (e.g. Champion 2H for Hero 1H+Shield),
					// keep both so the beam can trade off between tiers.
					bootCur := 0
					if len(bootMH.BootstrapSteps) > 0 {
						bootCur = bootMH.BootstrapSteps[0].CrestCurrency
					}
					sameCurrency := bootCur > 0 &&
						(mh.CrestCost == 0 || mh.CrestCurrency == bootCur) &&
						(oh.CrestCost == 0 || oh.CrestCurrency == bootCur)
					if sameCurrency && comboTotalCrests(bootCombo) < comboTotalCrests(c) {
						expanded = append(expanded, bootCombo)
						continue
					}
					expanded = append(expanded, c, bootCombo)
					continue
				}
			}
			expanded = append(expanded, c)
		}
		combos = expanded
	}
	if isAffordable != nil && len(combos) > 0 {
		affordable := make([]map[int]upgrades.UpgradedItem, 0, len(combos))
		for _, c := range combos {
			if isAffordable(c) {
				affordable = append(affordable, c)
			}
		}
		combos = affordable
	}
	if (pinMH != "" || pinOH != "") && len(combos) > 0 {
		var pinned []map[int]upgrades.UpgradedItem
		for _, c := range combos {
			mhID := c[wowthing.SlotMainHand].BaseItem.InstanceID
			ohID := c[wowthing.SlotOffHand].BaseItem.InstanceID
			if (pinMH == "" || mhID == pinMH) && (pinOH == "" || ohID == pinOH) {
				pinned = append(pinned, c)
			}
		}
		if len(pinned) > 0 {
			combos = pinned
		}
	}

	// Cap weapon combinations if huge, preserving currently equipped 0-crest weapons (and best 0-crest fallback).
	if len(combos) > maxCombos {
		sort.SliceStable(combos, func(i, j int) bool {
			di, dj := weaponComboDPS(combos[i], variantDPS), weaponComboDPS(combos[j], variantDPS)
			if di != dj {
				return di > dj
			}
			si, sj := weaponComboScore(combos[i]), weaponComboScore(combos[j])
			if si != sj {
				return si > sj
			}
			return comboTotalCrests(combos[i]) < comboTotalCrests(combos[j])
		})
		eqMH := char.EquippedItems[wowthing.SlotMainHand].InstanceID
		eqOH := char.EquippedItems[wowthing.SlotOffHand].InstanceID
		isZeroCrestCombo := func(m map[int]upgrades.UpgradedItem) bool {
			for _, u := range m {
				if u.TotalCrestCost() > 0 {
					return false
				}
			}
			return true
		}
		isZeroGoldCombo := func(m map[int]upgrades.UpgradedItem) bool {
			for _, u := range m {
				if u.TotalCrestCost() > 0 || u.TotalGoldCost() > 0 {
					return false
				}
			}
			return true
		}
		isEqWeapon := func(m map[int]upgrades.UpgradedItem) bool {
			return m[wowthing.SlotMainHand].BaseItem.InstanceID == eqMH &&
				m[wowthing.SlotOffHand].BaseItem.InstanceID == eqOH &&
				isZeroCrestCombo(m)
		}
		out := make([]map[int]upgrades.UpgradedItem, 0, maxCombos+2)
		hasEq := false
		hasEqZeroGold := false
		hasZeroCrest := false
		for _, c := range combos {
			if len(out) < maxCombos {
				out = append(out, c)
				if isZeroCrestCombo(c) {
					hasZeroCrest = true
				}
				if isEqWeapon(c) {
					hasEq = true
					if isZeroGoldCombo(c) {
						hasEqZeroGold = true
					}
				}
			} else {
				if !hasEq && isEqWeapon(c) {
					out = append(out, c)
					hasEq = true
					hasZeroCrest = true
					if isZeroGoldCombo(c) {
						hasEqZeroGold = true
					}
				} else if !hasEqZeroGold && isEqWeapon(c) && isZeroGoldCombo(c) {
					out = append(out, c)
					hasEqZeroGold = true
					hasZeroCrest = true
				} else if !hasZeroCrest && isZeroCrestCombo(c) {
					out = append(out, c)
					hasZeroCrest = true
				}
			}
		}
		combos = out
	}

	return combos
}

func enumerateWeaponPairs(pool []upgrades.UpgradedItem, specID int) []map[int]upgrades.UpgradedItem {
	return enumerateWeaponPairsWithEquipped(pool, specID, "", "")
}

func enumerateWeaponPairsWithEquipped(pool []upgrades.UpgradedItem, specID int, eqMH, eqOH string) []map[int]upgrades.UpgradedItem {
	return enumerateWeaponPairsWithEquippedAndPins(pool, specID, eqMH, eqOH, "", "")
}

func enumerateWeaponPairsWithEquippedAndPins(pool []upgrades.UpgradedItem, specID int, eqMH, eqOH, pinMH, pinOH string) []map[int]upgrades.UpgradedItem {
	if len(pool) == 0 {
		return nil
	}
	rules := GetSpecWeaponRules(specID)
	isSpellDW := SpecPrimaryStat(specID) == PrimaryStatIntellect

	var twoHand, oneHand, mainOnly, offOnly []upgrades.UpgradedItem
	for _, u := range pool {
		switch ClassifyWeapon(u.BaseItem, specID) {
		case "2h":
			twoHand = append(twoHand, u)
		case "1h":
			oneHand = append(oneHand, u)
		case "mh":
			mainOnly = append(mainOnly, u)
		case "oh":
			offOnly = append(offOnly, u)
		}
	}

	var combos []map[int]upgrades.UpgradedItem

	// 1. Single 2H weapon (MainHand only, OffHand explicitly absent)
	for _, w := range twoHand {
		combos = append(combos, map[int]upgrades.UpgradedItem{
			wowthing.SlotMainHand: w,
		})
	}

	// 2. Fury Warrior Titan's Grip: Dual-wield two 2H weapons (ordered MH/OH so higher-ilvl/differently-enchanted MH is evaluated).
	if rules.DualWield2H {
		for i := 0; i < len(twoHand); i++ {
			for j := 0; j < len(twoHand); j++ {
				if i == j || twoHand[i].BaseItem.InstanceID == twoHand[j].BaseItem.InstanceID {
					continue
				}
				if twoHand[i].BaseItem.ItemID == twoHand[j].BaseItem.ItemID && twoHand[i].BaseItem.Unique == 1 {
					continue
				}
				combos = append(combos, map[int]upgrades.UpgradedItem{
					wowthing.SlotMainHand: twoHand[i],
					wowthing.SlotOffHand:  twoHand[j],
				})
			}
		}
	}

	// 3. MH/1H + Off-hand (shield / held-in-offhand / off-hand weapon)
	mhPool := append(append([]upgrades.UpgradedItem(nil), mainOnly...), oneHand...)
	for _, mh := range mhPool {
		for _, oh := range offOnly {
			if mh.BaseItem.InstanceID == oh.BaseItem.InstanceID {
				continue
			}
			combos = append(combos, map[int]upgrades.UpgradedItem{
				wowthing.SlotMainHand: mh,
				wowthing.SlotOffHand:  oh,
			})
		}
	}

	// 4. Dual-wield MH+1H (asymmetric: mainOnly must stay in MainHand) and 1H+1H.
	if rules.DualWield {
		for _, mh := range mainOnly {
			for _, oh := range oneHand {
				if mh.BaseItem.InstanceID == oh.BaseItem.InstanceID {
					continue
				}
				if mh.BaseItem.ItemID == oh.BaseItem.ItemID && mh.BaseItem.Unique == 1 {
					continue
				}
				combos = append(combos, map[int]upgrades.UpgradedItem{
					wowthing.SlotMainHand: mh,
					wowthing.SlotOffHand:  oh,
				})
			}
		}

		// Canonicalize symmetric 1H+1H pairs so higher-ilvl weapon always occupies MainHand when
		// hand order is symmetric (spellcaster DW like Devourer DH, or melee DW with identical
		// weapon subclass and enchants), eliminating pointless MH/OH Monte Carlo swap noise.
		orderCanonical := func(a, b upgrades.UpgradedItem) (upgrades.UpgradedItem, upgrades.UpgradedItem) {
			if a.TargetItemLvl != b.TargetItemLvl {
				if a.TargetItemLvl > b.TargetItemLvl {
					return a, b
				}
				return b, a
			}
			// On equal ilvl, preserve existing equipped hand assignment to avoid phantom swaps.
			if (eqMH != "" && b.BaseItem.InstanceID == eqMH) || (eqOH != "" && a.BaseItem.InstanceID == eqOH) {
				return b, a
			}
			if (eqMH != "" && a.BaseItem.InstanceID == eqMH) || (eqOH != "" && b.BaseItem.InstanceID == eqOH) {
				return a, b
			}
			if VariantKey(a) <= VariantKey(b) {
				return a, b
			}
			return b, a
		}

		for i := 0; i < len(oneHand); i++ {
			for j := i + 1; j < len(oneHand); j++ {
				a, b := oneHand[i], oneHand[j]
				if a.BaseItem.InstanceID == b.BaseItem.InstanceID {
					continue
				}
				if a.BaseItem.ItemID == b.BaseItem.ItemID && a.BaseItem.Unique == 1 {
					continue
				}

				if isSpellDW {
					mh, oh := orderCanonical(a, b)
					combos = append(combos, map[int]upgrades.UpgradedItem{
						wowthing.SlotMainHand: mh,
						wowthing.SlotOffHand:  oh,
					})
					continue
				}

				sameSpeedAndEnchant := a.BaseItem.SubclassID == b.BaseItem.SubclassID &&
					sameIntSlice(a.BaseItem.EnchantmentIDs, b.BaseItem.EnchantmentIDs)
				if sameSpeedAndEnchant {
					if a.TargetItemLvl != b.TargetItemLvl {
						mh, oh := orderCanonical(a, b)
						combos = append(combos, map[int]upgrades.UpgradedItem{
							wowthing.SlotMainHand: mh,
							wowthing.SlotOffHand:  oh,
						})
						continue
					}
					if a.BaseItem.ItemID == b.BaseItem.ItemID &&
						sameIntSlice(a.BaseItem.GemIDs, b.BaseItem.GemIDs) &&
						sameIntSlice(a.BaseItem.CraftedStats, b.BaseItem.CraftedStats) {
						mh, oh := orderCanonical(a, b)
						combos = append(combos, map[int]upgrades.UpgradedItem{
							wowthing.SlotMainHand: mh,
							wowthing.SlotOffHand:  oh,
						})
						continue
					}
				}

				// Different enchants, weapon speeds, or equal-ilvl distinct melee weapons: evaluate both hands.
				combos = append(combos,
					map[int]upgrades.UpgradedItem{
						wowthing.SlotMainHand: a,
						wowthing.SlotOffHand:  b,
					},
					map[int]upgrades.UpgradedItem{
						wowthing.SlotMainHand: b,
						wowthing.SlotOffHand:  a,
					},
				)
			}
		}
	}

	return deduplicateSlotCombos(
		combos,
		[]int{wowthing.SlotMainHand, wowthing.SlotOffHand},
		map[int]string{wowthing.SlotMainHand: eqMH, wowthing.SlotOffHand: eqOH},
		map[int]string{wowthing.SlotMainHand: pinMH, wowthing.SlotOffHand: pinOH},
		false,
	)
}

func weaponMaxCopies(rules SpecWeaponRules) int {
	if rules.DualWield || rules.DualWield2H {
		return 2
	}
	return 1
}

// deduplicateSlotCombos collapses pairs/combos that generate the exact same SimC item lines and
// upgrade/crest costs (for example, equipping an identical bag copy of Spirit-Reaver 292 instead of
// the already-equipped off-hand Spirit-Reaver 292). Among equivalent combos, it strictly prefers:
// 1. Combos matching active user pins
// 2. Combos keeping currently equipped items in their current slots
// 3. Combos keeping currently equipped items in either slot
// 4. Lower total gold cost
func deduplicateSlotCombos(
	combos []map[int]upgrades.UpgradedItem,
	slots []int,
	eqIDs map[int]string,
	pinIDs map[int]string,
	unordered bool,
) []map[int]upgrades.UpgradedItem {
	if len(combos) <= 1 {
		return combos
	}
	bestIdxByKey := make(map[string]int, len(combos))
	order := make([]string, 0, len(combos))
	for i, c := range combos {
		key := comboEquivalenceKey(c, slots, unordered)
		if prevIdx, exists := bestIdxByKey[key]; !exists {
			bestIdxByKey[key] = i
			order = append(order, key)
		} else if isBetterEquivalentCombo(c, combos[prevIdx], slots, eqIDs, pinIDs, unordered) {
			bestIdxByKey[key] = i
		}
	}
	if len(order) == len(combos) {
		return combos
	}
	out := make([]map[int]upgrades.UpgradedItem, 0, len(order))
	for _, key := range order {
		out = append(out, combos[bestIdxByKey[key]])
	}
	return out
}

func comboEquivalenceKey(m map[int]upgrades.UpgradedItem, slots []int, unordered bool) string {
	parts := make([]string, 0, len(slots))
	canonicalSlot := ""
	if unordered && len(slots) > 0 {
		canonicalSlot = wowthing.SlotName(slots[0])
	}
	for _, s := range slots {
		u, ok := m[s]
		if !ok {
			if !unordered {
				parts = append(parts, "-")
			}
			continue
		}
		slotKey := wowthing.SlotName(s)
		if unordered && canonicalSlot != "" {
			slotKey = canonicalSlot
		}
		var b strings.Builder
		b.WriteString(formatUpgradedItemLine(slotKey, u))
		b.WriteString("|ilvl=")
		b.WriteString(strconv.Itoa(u.TargetItemLvl))
		if u.Catalyzed {
			b.WriteString("|cat=1")
		}
		if u.CrestCost > 0 {
			b.WriteString("|c=")
			b.WriteString(strconv.Itoa(u.CrestCurrency))
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(u.CrestCost))
		}
		for _, bs := range u.BootstrapSteps {
			b.WriteString("|b=")
			b.WriteString(strconv.Itoa(bs.CrestCurrency))
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(bs.CrestCost))
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(bs.ItemID))
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(bs.ToRank))
		}
		parts = append(parts, b.String())
	}
	if unordered {
		sort.Strings(parts)
	}
	return strings.Join(parts, "||")
}

func isBetterEquivalentCombo(
	cand, best map[int]upgrades.UpgradedItem,
	slots []int,
	eqIDs map[int]string,
	pinIDs map[int]string,
	unordered bool,
) bool {
	scoreCombo := func(m map[int]upgrades.UpgradedItem) (pinMatches, exactEq, anyEq int, gold int64, instKey string) {
		var ids []string
		for _, s := range slots {
			u, ok := m[s]
			if !ok {
				ids = append(ids, "")
				continue
			}
			id := u.BaseItem.InstanceID
			ids = append(ids, id)
			gold += u.TotalGoldCost()
			if id == "" {
				continue
			}
			if unordered {
				for _, pid := range pinIDs {
					if pid != "" && id == pid {
						pinMatches++
						break
					}
				}
			} else if pid := pinIDs[s]; pid != "" && id == pid {
				pinMatches++
			}
			if eq := eqIDs[s]; eq != "" && id == eq {
				exactEq++
			}
			for _, eq := range eqIDs {
				if eq != "" && id == eq {
					anyEq++
					break
				}
			}
		}
		instKey = strings.Join(ids, "|")
		return
	}

	cPin, cExactEq, cAnyEq, cGold, cInst := scoreCombo(cand)
	bPin, bExactEq, bAnyEq, bGold, bInst := scoreCombo(best)
	if cPin != bPin {
		return cPin > bPin
	}
	if cExactEq != bExactEq {
		return cExactEq > bExactEq
	}
	if cAnyEq != bAnyEq {
		return cAnyEq > bAnyEq
	}
	if cGold != bGold {
		return cGold < bGold
	}
	return cInst < bInst
}

func weaponComboDPS(m map[int]upgrades.UpgradedItem, variantDPS map[string]float64) float64 {
	if len(variantDPS) == 0 {
		return 0
	}
	if dps, ok := variantDPS[WeaponComboKey(m)]; ok {
		return dps
	}
	// Fallback if weapon combo was not directly screened in Stage 0: average slot deltas
	// instead of summing them so 2-handers and dual-wield pairs stay on the same scale.
	if len(m) == 0 {
		return 0
	}
	total := 0.0
	for _, u := range m {
		total += variantDPS[VariantKey(u)]
	}
	return total / float64(len(m))
}

func weaponComboScore(m map[int]upgrades.UpgradedItem) int {
	mh, hasMH := m[wowthing.SlotMainHand]
	oh, hasOH := m[wowthing.SlotOffHand]
	if hasMH && !hasOH {
		return mh.TargetItemLvl * 2
	}
	return mh.TargetItemLvl + oh.TargetItemLvl
}

// isLoadoutGloballyLegal enforces global item constraints across all equipped slots:
// - no duplicate physical InstanceID
// - no duplicate Unique == 1 ItemID
// - Embellished item count <= 2
// - LimitCategory counts <= LimitCount
// - 2H weapon cannot be paired with an off-hand unless Fury Warrior Titan's Grip (already enforced in weapon builder)
func isLoadoutGloballyLegal(loadout map[int]upgrades.UpgradedItem) bool {
	return isPartialLegalityOK(loadout)
}

func isPartialLegalityOK(loadout map[int]upgrades.UpgradedItem) bool {
	seenInstance := make(map[string]bool, len(loadout))
	seenUniqueItem := make(map[int]bool, len(loadout))
	limitCatCounts := make(map[int]int)
	embellishedCount := 0

	for _, u := range loadout {
		it := u.BaseItem
		if it.InstanceID != "" {
			if seenInstance[it.InstanceID] {
				return false
			}
			seenInstance[it.InstanceID] = true
		}
		if it.Unique == 1 {
			if seenUniqueItem[it.ItemID] {
				return false
			}
			seenUniqueItem[it.ItemID] = true
		}
		if it.IsEmbellished {
			embellishedCount++
			if embellishedCount > 2 {
				return false
			}
		}
		if it.LimitCategory > 0 && it.LimitCount > 0 {
			limitCatCounts[it.LimitCategory]++
			if limitCatCounts[it.LimitCategory] > it.LimitCount {
				return false
			}
		}
	}
	return true
}

func sumIlvl(m map[int]upgrades.UpgradedItem) int {
	total := 0
	for _, u := range m {
		total += u.TargetItemLvl
	}
	return total
}

type slotChoice struct {
	assignments map[int]upgrades.UpgradedItem
	scoreIlvl   int
	scoreDPS    float64
}

func sumVariantDPS(m map[int]upgrades.UpgradedItem, variantDPS map[string]float64) float64 {
	if len(variantDPS) == 0 {
		return 0
	}
	total := 0.0
	for _, u := range m {
		total += lookupVariantDPS(u, variantDPS)
	}
	return total
}

func calcGroupProduct(groups [][]slotChoice) int {
	prod := 1
	for _, g := range groups {
		if len(g) > 0 {
			if prod > 1_000_000 {
				return 1_000_000
			}
			prod *= len(g)
		}
	}
	return prod
}

// pruneDominatedVariants removes mathematically dominated upgrade variants:
// 1. For any physical item (InstanceID), if multiple 0-crest (gold-only) variants exist, keeps ONLY
//    the highest item-level 0-crest variant (never wastes search space on dominated intermediate 0-crest ranks).
// 2. When deduplicateByItemID is true (single slots, unique-equipped items, trinkets, non-DW weapons),
//    if two copies of the exact same ItemID share the same enchants/gems/crafted stats and one has
//    higher/equal ilvl at lower/equal crest cost, drops the strictly inferior copy (e.g. bag 266->282 copy
//    when you already have an equipped 292 copy of the same trinket).
func pruneDominatedVariants(pool []upgrades.UpgradedItem, deduplicateByItemID bool) []upgrades.UpgradedItem {
	return pruneDominatedVariantsWithGold(pool, deduplicateByItemID, false)
}

func pruneDominatedVariantsWithGold(pool []upgrades.UpgradedItem, deduplicateByItemID bool, preserveZeroGold bool) []upgrades.UpgradedItem {
	maxCopies := 0
	if deduplicateByItemID {
		maxCopies = 1
	}
	return pruneDominatedVariantsMaxCopies(pool, maxCopies, preserveZeroGold)
}

// pruneDominatedVariantsMaxCopies removes mathematically dominated upgrade variants:
// 1. Collapses multiple 0-crest variants per (InstanceID, Catalyzed) to the highest 0-crest ilvl.
// 2. When maxCopies >= 1 (1 for single slots / unique items / non-DW weapons; 2 for dual-wield
//    weapons and non-unique rings), drops any copy dominated by >= maxCopies distinct physical
//    items with identical enchants/gems/crafted stats (or by a strictly better variant of itself).
func pruneDominatedVariantsMaxCopies(pool []upgrades.UpgradedItem, maxCopies int, preserveZeroGold bool) []upgrades.UpgradedItem {
	if len(pool) <= 1 {
		return pool
	}

	// Step 1: Collapse multiple 0-crest variants per (InstanceID, Catalyzed) to the highest 0-crest ilvl.
	// When character gold is low (preserveZeroGold), also keep the 0-gold equipped baseline separately
	// so gold-only upgrades across many slots cannot collectively exceed available gold.
	type instCatKey struct {
		inst string
		cat  bool
	}
	bestFreeByInst := make(map[instCatKey]upgrades.UpgradedItem)
	zeroGoldBaselineByInst := make(map[instCatKey]upgrades.UpgradedItem)
	crestVariants := make([]upgrades.UpgradedItem, 0, len(pool))
	for _, u := range pool {
		if u.TotalCrestCost() == 0 {
			k := instCatKey{u.BaseItem.InstanceID, u.Catalyzed}
			if preserveZeroGold && u.TotalGoldCost() == 0 && u.BaseItem.Source == "equipped" && !u.Catalyzed {
				zeroGoldBaselineByInst[k] = u
			}
			if prev, ok := bestFreeByInst[k]; !ok || u.TargetItemLvl > prev.TargetItemLvl {
				bestFreeByInst[k] = u
			}
		} else {
			crestVariants = append(crestVariants, u)
		}
	}

	stage1 := make([]upgrades.UpgradedItem, 0, len(bestFreeByInst)+len(zeroGoldBaselineByInst)+len(crestVariants))
	for k, u := range bestFreeByInst {
		stage1 = append(stage1, u)
		if z, ok := zeroGoldBaselineByInst[k]; ok && z.TargetItemLvl != u.TargetItemLvl {
			stage1 = append(stage1, z)
		}
	}
	stage1 = append(stage1, crestVariants...)
	sort.Slice(stage1, func(i, j int) bool {
		ki, kj := VariantKey(stage1[i]), VariantKey(stage1[j])
		if ki != kj {
			return ki < kj
		}
		if stage1[i].HasBootstrap() != stage1[j].HasBootstrap() {
			return !stage1[i].HasBootstrap()
		}
		return stage1[i].TotalCrestCost() < stage1[j].TotalCrestCost()
	})

	if maxCopies <= 0 {
		return stage1
	}

	// Step 2: Eliminate strictly dominated duplicate ItemID copies (same enchants, gems, crafted stats, catalyst state)
	// once at least maxCopies distinct physical items dominate the candidate.
	out := make([]upgrades.UpgradedItem, 0, len(stage1))
	for i, cand := range stage1 {
		dominated := false
		var domInstances map[string]bool
		for j, other := range stage1 {
			if i == j {
				continue
			}
			if cand.BaseItem.ItemID != other.BaseItem.ItemID || cand.Catalyzed != other.Catalyzed {
				continue
			}
			// Never prune across different crest-payment paths (direct vs lower-track bootstrap vs appearance bootstrap)
			// since they consume different crest currencies or unlock different tier appearances.
			if cand.HasBootstrap() != other.HasBootstrap() || cand.HasAppearanceBootstrap() != other.HasAppearanceBootstrap() {
				continue
			}
			// Never prune across different crest currencies when other consumes crests.
			if other.TotalCrestCost() > 0 && other.CrestCurrency != cand.CrestCurrency {
				continue
			}
			// Never prune across different enchants, gems, or crafted secondary stats.
			if !sameIntSlice(cand.BaseItem.EnchantmentIDs, other.BaseItem.EnchantmentIDs) ||
				!sameIntSlice(cand.BaseItem.GemIDs, other.BaseItem.GemIDs) ||
				!sameIntSlice(cand.BaseItem.CraftedStats, other.BaseItem.CraftedStats) {
				continue
			}
			// Never drop the 0-gold equipped baseline for a gold-costing copy when gold is tight.
			if preserveZeroGold && cand.TotalGoldCost() == 0 && other.TotalGoldCost() > 0 {
				continue
			}
			otherDominates := false
			// Strictly higher ilvl with <= crest cost, or equal ilvl with strictly lower crest cost.
			if (other.TargetItemLvl > cand.TargetItemLvl && other.TotalCrestCost() <= cand.TotalCrestCost()) ||
				(other.TargetItemLvl == cand.TargetItemLvl && other.TotalCrestCost() < cand.TotalCrestCost()) {
				otherDominates = true
			} else if other.TargetItemLvl == cand.TargetItemLvl && other.TotalCrestCost() == cand.TotalCrestCost() {
				// Equal ilvl and equal crest cost: prefer equipped over bag (or lower gold cost / earlier index).
				if other.BaseItem.Source == "equipped" && cand.BaseItem.Source != "equipped" {
					otherDominates = true
				} else if other.BaseItem.Source == cand.BaseItem.Source {
					if other.TotalGoldCost() < cand.TotalGoldCost() || (other.TotalGoldCost() == cand.TotalGoldCost() && j < i) {
						otherDominates = true
					}
				}
			}
			if !otherDominates {
				continue
			}
			// If a better variant of the same physical item dominates cand, drop cand immediately.
			if cand.BaseItem.InstanceID != "" && other.BaseItem.InstanceID == cand.BaseItem.InstanceID {
				dominated = true
				break
			}
			if maxCopies == 1 {
				dominated = true
				break
			}
			if domInstances == nil {
				domInstances = make(map[string]bool, maxCopies)
			}
			domKey := other.BaseItem.InstanceID
			if domKey == "" {
				domKey = "#" + strconv.Itoa(j)
			}
			domInstances[domKey] = true
			if len(domInstances) >= maxCopies {
				dominated = true
				break
			}
		}
		if !dominated {
			out = append(out, cand)
		}
	}
	return out
}

// pruneRingVariants collapses dominated 0-crest ranks AND removes dominated duplicate ItemID copies
// of Unique-Equipped rings (max 1) and non-unique rings (max 2) while keeping dual-equipped ring pairs intact.
func pruneRingVariants(pool []upgrades.UpgradedItem, eq1, eq2 wowthing.GearItem) []upgrades.UpgradedItem {
	return pruneRingVariantsWithGold(pool, eq1, eq2, false)
}

func pruneRingVariantsWithGold(pool []upgrades.UpgradedItem, eq1, eq2 wowthing.GearItem, preserveZeroGold bool) []upgrades.UpgradedItem {
	if len(pool) <= 1 {
		return pool
	}
	var uniquePool, multiPool []upgrades.UpgradedItem
	for _, u := range pool {
		if isRingUniqueEquipped(u.BaseItem, eq1, eq2) {
			uniquePool = append(uniquePool, u)
		} else {
			multiPool = append(multiPool, u)
		}
	}
	out := make([]upgrades.UpgradedItem, 0, len(pool))
	out = append(out, pruneDominatedVariantsMaxCopies(uniquePool, 1, preserveZeroGold)...)
	out = append(out, pruneDominatedVariantsMaxCopies(multiPool, 2, preserveZeroGold)...)
	return out
}

func sameIntSlice(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func keepBaselineAndTop(items []slotChoice, equipped map[int]wowthing.GearItem, limit int, preserveCatalyst bool) []slotChoice {
	return keepBaselineAndTopWithPredicate(items, equipped, limit, preserveCatalyst, nil)
}

func keepBaselineAndTopWithPredicate(
	items []slotChoice,
	equipped map[int]wowthing.GearItem,
	limit int,
	preserveCatalyst bool,
	preserveMatch func(slotChoice) bool,
) []slotChoice {
	if len(items) <= limit {
		return items
	}
	isZeroCrestChoice := func(sc slotChoice) bool {
		for _, u := range sc.assignments {
			if u.TotalCrestCost() > 0 || u.Catalyzed {
				return false
			}
		}
		return true
	}
	isZeroGoldChoice := func(sc slotChoice) bool {
		for _, u := range sc.assignments {
			if u.TotalCrestCost() > 0 || u.TotalGoldCost() > 0 || u.Catalyzed {
				return false
			}
		}
		return true
	}
	isBaseline := func(sc slotChoice) bool {
		if !isZeroCrestChoice(sc) {
			return false
		}
		// Handle unordered Ring1/Ring2 and Trinket1/Trinket2 pairs so swapped order still matches baseline!
		if r1, ok1 := sc.assignments[wowthing.SlotRing1]; ok1 {
			if r2, ok2 := sc.assignments[wowthing.SlotRing2]; ok2 && len(sc.assignments) == 2 {
				eq1 := equipped[wowthing.SlotRing1].InstanceID
				eq2 := equipped[wowthing.SlotRing2].InstanceID
				return (r1.BaseItem.InstanceID == eq1 && r2.BaseItem.InstanceID == eq2) ||
					(r1.BaseItem.InstanceID == eq2 && r2.BaseItem.InstanceID == eq1)
			}
		}
		if t1, ok1 := sc.assignments[wowthing.SlotTrinket1]; ok1 {
			if t2, ok2 := sc.assignments[wowthing.SlotTrinket2]; ok2 && len(sc.assignments) == 2 {
				eq1 := equipped[wowthing.SlotTrinket1].InstanceID
				eq2 := equipped[wowthing.SlotTrinket2].InstanceID
				return (t1.BaseItem.InstanceID == eq1 && t2.BaseItem.InstanceID == eq2) ||
					(t1.BaseItem.InstanceID == eq2 && t2.BaseItem.InstanceID == eq1)
			}
		}
		for slot, u := range sc.assignments {
			eq, ok := equipped[slot]
			if !ok || eq.InstanceID != u.BaseItem.InstanceID || u.Catalyzed {
				return false
			}
		}
		return true
	}
	isCatalyzed := func(sc slotChoice) bool {
		for _, u := range sc.assignments {
			if u.Catalyzed {
				return true
			}
		}
		return false
	}
	out := make([]slotChoice, 0, limit+3)
	used := make(map[int]bool, limit+3)
	hasBaseline := false
	hasZeroGoldBaseline := false
	hasZeroCrest := false
	hasCat := false
	markKept := func(sc slotChoice) {
		if isZeroCrestChoice(sc) {
			hasZeroCrest = true
		}
		if isBaseline(sc) {
			hasBaseline = true
			if isZeroGoldChoice(sc) {
				hasZeroGoldBaseline = true
			}
		}
		if isCatalyzed(sc) {
			hasCat = true
		}
	}
	for i := 0; i < len(items) && len(out) < limit; i++ {
		sc := items[i]
		out = append(out, sc)
		used[i] = true
		markKept(sc)
	}
	// Include any remaining choices that reach >= the item level of the last kept choice
	// (computed before appending an under-leveled baseline so low-ilvl equipped gear doesn't widen the cutoff).
	if len(out) > 0 {
		cutoffIlvl := out[len(out)-1].scoreIlvl
		for i, sc := range items {
			if !used[i] && sc.scoreIlvl >= cutoffIlvl {
				out = append(out, sc)
				used[i] = true
				markKept(sc)
			}
		}
	}
	if !hasBaseline {
		for i, sc := range items {
			if !used[i] && isBaseline(sc) {
				out = append(out, sc)
				used[i] = true
				markKept(sc)
				break
			}
		}
	}
	if !hasZeroGoldBaseline {
		for i, sc := range items {
			if !used[i] && isBaseline(sc) && isZeroGoldChoice(sc) {
				out = append(out, sc)
				used[i] = true
				markKept(sc)
				break
			}
		}
	}
	if !hasZeroCrest {
		for i, sc := range items {
			if !used[i] && isZeroCrestChoice(sc) {
				out = append(out, sc)
				used[i] = true
				markKept(sc)
				break
			}
		}
	}
	// Preserve the highest-scoring choice for each distinct crest-track subset (e.g. Hero-only ring
	// upgrade when Champion crests go to weapons, or Veteran-only off-hand upgrade when Champion crests
	// go to a ring) so multi-item pair groups never drop single-track upgrade options during top-N capping.
	trackMaskOf := func(sc slotChoice) string {
		var ids []int
		seen := make(map[int]bool, len(sc.assignments)+2)
		for _, u := range sc.assignments {
			if u.CrestCost > 0 && u.CrestCurrency > 0 && !seen[u.CrestCurrency] {
				seen[u.CrestCurrency] = true
				ids = append(ids, u.CrestCurrency)
			}
			for _, bs := range u.BootstrapSteps {
				if bs.CrestCost > 0 && bs.CrestCurrency > 0 && !seen[bs.CrestCurrency] {
					seen[bs.CrestCurrency] = true
					ids = append(ids, bs.CrestCurrency)
				}
			}
		}
		if len(ids) == 0 {
			return ""
		}
		sort.Ints(ids)
		var b strings.Builder
		for idx, id := range ids {
			if idx > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Itoa(id))
		}
		return b.String()
	}
	seenTrackMasks := make(map[string]bool, len(out)+4)
	for _, sc := range out {
		seenTrackMasks[trackMaskOf(sc)] = true
	}
	for i, sc := range items {
		if used[i] {
			continue
		}
		mask := trackMaskOf(sc)
		if mask == "" || seenTrackMasks[mask] {
			continue
		}
		seenTrackMasks[mask] = true
		used[i] = true
		out = append(out, sc)
		markKept(sc)
	}
	if preserveCatalyst && !hasCat {
		for i, sc := range items {
			if !used[i] && isCatalyzed(sc) {
				out = append(out, sc)
				used[i] = true
				break
			}
		}
	}
	if preserveMatch != nil {
		hasMatch := false
		for _, sc := range out {
			if preserveMatch(sc) {
				hasMatch = true
				break
			}
		}
		if !hasMatch {
			for i, sc := range items {
				if !used[i] && preserveMatch(sc) {
					out = append(out, sc)
					used[i] = true
					break
				}
			}
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
