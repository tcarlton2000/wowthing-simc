package simc

import (
	"fmt"
	"sort"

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
	Mode                upgrades.Mode            `json:"mode"`
	MaxCombinations     int                      `json:"maxCombinations"`
	ExcludedInstanceIDs map[string]bool          `json:"excludedInstanceIds,omitempty"`
	PinnedBySlot        map[int]string           `json:"pinnedBySlot,omitempty"` // slot -> instanceId
	Catalyst            upgrades.CatalystOptions `json:"catalyst,omitempty"`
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
	variantsByInv := make(map[int]int)
	weapons := 0
	for _, slot := range equippedSlotOrder {
		if it, ok := char.EquippedItems[slot]; ok && it.ItemID > 0 {
			n := len(upgrades.CandidateUpgradesWithCatalyst(it, opts.Mode, rules, slotHW, char, opts.Catalyst))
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
		n := len(upgrades.CandidateUpgradesWithCatalyst(it, opts.Mode, rules, slotHW, char, opts.Catalyst))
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
	cleanWeapons := pruneDominatedVariants(weaponVariants, !weaponRules.DualWield)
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
	if eq1, ok1 := char.EquippedItems[wowthing.SlotRing1]; ok1 {
		if eq2, ok2 := char.EquippedItems[wowthing.SlotRing2]; ok2 && eq2.ItemLevel < eq1.ItemLevel {
			bagRingSlot = wowthing.SlotRing2
		}
	}
	bagTrinketSlot := wowthing.SlotTrinket1
	if eq1, ok1 := char.EquippedItems[wowthing.SlotTrinket1]; ok1 {
		if eq2, ok2 := char.EquippedItems[wowthing.SlotTrinket2]; ok2 && eq2.ItemLevel < eq1.ItemLevel {
			bagTrinketSlot = wowthing.SlotTrinket2
		}
	}

	for _, it := range allItems {
		if isWeaponInvType(it.InventoryType) {
			if ClassifyWeapon(it, char.ActiveSpecID) != "" {
				weaponVariants = append(weaponVariants, upgrades.CandidateUpgrades(it, opts.Mode, rules, slotHW, char)...)
			}
			continue
		}
		targetSlot := defaultSlotForItem(it)
		if it.Source != "equipped" {
			if it.InventoryType == wowthing.InvFinger {
				targetSlot = bagRingSlot
			} else if it.InventoryType == wowthing.InvTrinket {
				targetSlot = bagTrinketSlot
			}
		}
		if targetSlot == 0 {
			continue
		}
		for _, u := range pruneDominatedVariants(upgrades.CandidateUpgrades(it, opts.Mode, rules, slotHW, char), false) {
			vk := VariantKey(u)
			if seenVariant[vk] {
				continue
			}
			seenVariant[vk] = true

			// Skip the exact currently equipped baseline variant (already measured as baseline actor).
			if eq, ok := char.EquippedItems[targetSlot]; ok && eq.InstanceID == u.BaseItem.InstanceID && u.TargetItemLvl == eq.ItemLevel {
				continue
			}

			snap := make(map[int]upgrades.UpgradedItem, len(baseline))
			for k, v := range baseline {
				snap[k] = v
			}
			snap[targetSlot] = u

			// Ensure individual variant is affordable by itself.
			b := upgrades.CheckLoadoutBudget(snap, opts.Mode, rules, char.Gold, char.Currencies)
			if !b.Affordable {
				continue
			}

			id := fmt.Sprintf("s_%d", len(screenCands)+1)
			screenCands = append(screenCands, CandidateLoadout{
				ID:     id,
				Slots:  snap,
				Budget: b,
			})
			candToVariant[id] = vk
		}
	}

	// Screen complete legal weapon setups (2H, MH+OH, DW 1H+1H) together so 2H weapons and 1H+1H / MH+OH
	// pairs are compared accurately on true DPS delta with zero double-counting.
	weaponRules := GetSpecWeaponRules(char.ActiveSpecID)
	cleanWeapons := pruneDominatedVariants(weaponVariants, !weaponRules.DualWield)
	baseWeaponMap := make(map[int]upgrades.UpgradedItem, 2)
	if mh, ok := baseline[wowthing.SlotMainHand]; ok {
		baseWeaponMap[wowthing.SlotMainHand] = mh
	}
	if oh, ok := baseline[wowthing.SlotOffHand]; ok {
		baseWeaponMap[wowthing.SlotOffHand] = oh
	}
	baseWeaponKey := WeaponComboKey(baseWeaponMap)
	for _, wCombo := range buildWeaponCombinations(
		cleanWeapons, char, nil, 24,
		opts.PinnedBySlot[wowthing.SlotMainHand], opts.PinnedBySlot[wowthing.SlotOffHand],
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

		b := upgrades.CheckLoadoutBudget(snap, opts.Mode, rules, char.Gold, char.Currencies)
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
	variantsByInvType := make(map[int][]upgrades.UpgradedItem)
	weaponVariants := make([]upgrades.UpgradedItem, 0)

	for _, it := range allItems {
		cands := upgrades.CandidateUpgradesWithCatalyst(it, opts.Mode, rules, slotHW, char, opts.Catalyst)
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
	perSlotCap := 3
	for _, mapping := range singleSlotToInvType {
		var pool []upgrades.UpgradedItem
		for _, invT := range mapping.invTypes {
			pool = append(pool, variantsByInvType[invT]...)
		}
		pool = pruneDominatedVariants(pool, true)
		preserveCatalyst := maxCatalyst > 0 && upgrades.IsTierSlot(mapping.slot)
		slotCap := perSlotCap
		if preserveCatalyst && slotCap < 4 {
			slotCap = 4
		}
		pool = applyPinAndCap(pool, char.EquippedItems[mapping.slot], opts.PinnedBySlot[mapping.slot], opts.Mode, slotCap, variantDPS, preserveCatalyst)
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

	// Rings (unordered pairs; align slots with currently equipped rings to avoid phantom swaps;
	// collapse dominated duplicate copies of Unique-Equipped rings like multiple Preyhunter's Bands)
	eqR1 := char.EquippedItems[wowthing.SlotRing1]
	eqR2 := char.EquippedItems[wowthing.SlotRing2]
	pinR1 := opts.PinnedBySlot[wowthing.SlotRing1]
	pinR2 := opts.PinnedBySlot[wowthing.SlotRing2]
	ringPool := pruneRingVariants(variantsByInvType[wowthing.InvFinger], eqR1, eqR2)
	ringPool = applyPairPoolCap(ringPool, eqR1, eqR2, pinR1, pinR2, opts.Mode, 4, variantDPS)
	if ringPairs := filterPinnedPairs(
		buildUnorderedPairs(wowthing.SlotRing1, wowthing.SlotRing2, ringPool, eqR1, eqR2),
		wowthing.SlotRing1, wowthing.SlotRing2, pinR1, pinR2,
	); len(ringPairs) > 0 {
		choices := make([]slotChoice, 0, len(ringPairs))
		for _, p := range ringPairs {
			choices = append(choices, slotChoice{assignments: p, scoreIlvl: sumIlvl(p), scoreDPS: sumVariantDPS(p, variantDPS)})
		}
		groups = append(groups, choices)
	}

	// Trinkets (unordered pairs; align slots with currently equipped trinkets to avoid phantom swaps)
	eqT1 := char.EquippedItems[wowthing.SlotTrinket1]
	eqT2 := char.EquippedItems[wowthing.SlotTrinket2]
	pinT1 := opts.PinnedBySlot[wowthing.SlotTrinket1]
	pinT2 := opts.PinnedBySlot[wowthing.SlotTrinket2]
	trinketPool := pruneDominatedVariants(variantsByInvType[wowthing.InvTrinket], true)
	trinketPool = applyPairPoolCap(trinketPool, eqT1, eqT2, pinT1, pinT2, opts.Mode, 4, variantDPS)
	if trinketPairs := filterPinnedPairs(
		buildUnorderedPairs(wowthing.SlotTrinket1, wowthing.SlotTrinket2, trinketPool, eqT1, eqT2),
		wowthing.SlotTrinket1, wowthing.SlotTrinket2, pinT1, pinT2,
	); len(trinketPairs) > 0 {
		choices := make([]slotChoice, 0, len(trinketPairs))
		for _, p := range trinketPairs {
			choices = append(choices, slotChoice{assignments: p, scoreIlvl: sumIlvl(p), scoreDPS: sumVariantDPS(p, variantDPS)})
		}
		groups = append(groups, choices)
	}

	// Weapons (2H vs MH+OH / dual-wield; filter by spec PrimaryStat and score complete weapon combos
	// via WeaponComboKey so 1H+1H/MH+OH pairs NEVER double-count vs 2H weapons!)
	weaponRules := GetSpecWeaponRules(char.ActiveSpecID)
	cleanWeapons := pruneDominatedVariants(weaponVariants, !weaponRules.DualWield)
	if wChoices := buildWeaponCombinations(
		cleanWeapons, char, variantDPS, 12,
		opts.PinnedBySlot[wowthing.SlotMainHand], opts.PinnedBySlot[wowthing.SlotOffHand],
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
	}

	// Sort each group by Stage 0 simulated DPS (if available), then item level.
	for gi := range groups {
		sort.SliceStable(groups[gi], func(i, j int) bool {
			if groups[gi][i].scoreDPS != groups[gi][j].scoreDPS {
				return groups[gi][i].scoreDPS > groups[gi][j].scoreDPS
			}
			return groups[gi][i].scoreIlvl > groups[gi][j].scoreIlvl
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
			}
			if len(groups[gi]) > limit {
				groups[gi] = keepBaselineAndTop(groups[gi], char.EquippedItems, limit, maxCatalyst > 0)
			}
		}
		pruneReason = fmt.Sprintf("Large search space (%d combinations) smart-pruned via Stage 0 per-slot screening and top-%d beam search.", rawSpace, maxCombos)
	}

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

	// Precompute compact crest budget arrays for zero-allocation early pruning inside the beam loop.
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
	for i := 0; i < numTracks; i++ {
		curID := orderedTracks[i].CrestCurrencyID
		trackIdxByCurrency[curID] = i
		if cb, ok := char.Currencies[curID]; ok && cb.Quantity > 0 {
			directCrests[i] = cb.Quantity
		}
	}

	// Pre-pack each group's choices into compact flat structs once so the inner beam loop does zero map allocations.
	beamGroups := make([][]beamChoice, len(groups))
	for gi, group := range groups {
		bg := make([]beamChoice, len(group))
		for ci, choice := range group {
			entries := make([]beamEntry, 0, len(choice.assignments))
			bc := beamChoice{
				scoreDPS:   choice.scoreDPS,
				scoreIlvl:  choice.scoreIlvl,
				isBaseline: true,
			}
			for _, s := range equippedSlotOrder {
				u, ok := choice.assignments[s]
				if !ok {
					continue
				}
				itemCopy := u
				entries = append(entries, beamEntry{slot: s, item: &itemCopy})
				bc.goldCost += itemCopy.GoldCost
				if itemCopy.Catalyzed {
					bc.catalystCharges++
				}
				if upgrades.IsTierSlot(s) && (itemCopy.Catalyzed || upgrades.IsTierSetItem(itemCopy.EffectiveItemID())) {
					bc.tierDelta++
				}
				if itemCopy.BaseItem.IsEmbellished {
					bc.embellishedDelta++
				}
				if itemCopy.CrestCost > 0 {
					bc.hasCrestCost = true
					if idx, ok := trackIdxByCurrency[itemCopy.CrestCurrency]; ok {
						bc.crestDemand[idx] += itemCopy.CrestCost
					}
				}
				if bc.isBaseline {
					eq, hasEq := char.EquippedItems[s]
					if !hasEq || eq.InstanceID != itemCopy.BaseItem.InstanceID || itemCopy.TargetItemLvl != eq.ItemLevel || itemCopy.Catalyzed {
						bc.isBaseline = false
					}
				}
			}
			bc.entries = entries
			bg[ci] = bc
		}
		beamGroups[gi] = bg
	}

	beam := []partialLoadout{{
		isBaseline: true,
	}}

	for gi, group := range beamGroups {
		if len(group) == 0 {
			continue
		}
		remTier := remTierSlots[gi]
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
				nextCrests := partial.crestDemand
				if choice.hasCrestCost && numTracks > 0 {
					for t := 0; t < numTracks; t++ {
						nextCrests[t] += choice.crestDemand[t]
					}
					if !canAffordPartialCrests(nextCrests, directCrests, numTracks, rules.UpConversionCost, rules.UpConversionYield) {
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
					slots:            nextSlots,
					scoreDPS:         partial.scoreDPS + choice.scoreDPS,
					scoreIlvl:        partial.scoreIlvl + choice.scoreIlvl,
					goldCost:         choiceGold,
					catalystCharges:  choiceCatalyst,
					tierCount:        choiceTier,
					embellishedCount: choiceEmbellished,
					crestDemand:      nextCrests,
					isBaseline:       partial.isBaseline && choice.isBaseline,
				})
			}
		}
		if len(nextBeam) > beamLimit {
			pruned = true
			nextBeam = trimPartialBeam(nextBeam, beamLimit, maxCatalyst > 0, remTier == 0)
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
	if maxCatalyst > 0 {
		filteredBeam = make([]partialLoadout, 0, len(beam))
		for _, p := range beam {
			if p.catalystCharges > 0 && p.tierCount != 2 && p.tierCount != 4 {
				continue
			}
			filteredBeam = append(filteredBeam, p)
		}
	}
	orderedBeam := orderFinalCandidates(filteredBeam, maxCombos, maxCatalyst > 0)

	candidates := make([]CandidateLoadout, 0, minInt(maxCombos, len(orderedBeam)))
	for _, p := range orderedBeam {
		if len(candidates) >= maxCombos {
			pruned = true
			if pruneReason == "" {
				pruneReason = fmt.Sprintf("Selected top %d combinations via beam search (raw search space %d).", maxCombos, rawSpace)
			}
			break
		}
		slotMap := materializePartialSlots(p.slots)
		if !isLoadoutGloballyLegal(slotMap) {
			continue
		}
		budget := upgrades.CheckLoadoutBudgetWithCatalyst(slotMap, opts.Mode, rules, char.Gold, char.Currencies, maxCatalyst)
		if !budget.Affordable {
			continue
		}
		candidates = append(candidates, CandidateLoadout{
			ID:     fmt.Sprintf("c_%d", len(candidates)+1),
			Slots:  slotMap,
			Budget: budget,
		})
	}

	return GenerationResult{
		Candidates:       candidates,
		RawSearchSpace:   rawSpace,
		Pruned:           pruned,
		PruneExplanation: pruneReason,
	}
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
	entries          []beamEntry
	scoreDPS         float64
	scoreIlvl        int
	goldCost         int64
	catalystCharges  int
	tierDelta        int
	embellishedDelta int
	crestDemand      [maxBeamTracks]int
	hasCrestCost     bool
	isBaseline       bool
}

type partialLoadout struct {
	slots            [18]*upgrades.UpgradedItem
	scoreDPS         float64
	scoreIlvl        int
	goldCost         int64
	catalystCharges  int
	tierCount        int
	embellishedCount int
	crestDemand      [maxBeamTracks]int
	isBaseline       bool
}

func canAffordPartialCrests(demand, direct [maxBeamTracks]int, numTracks, convCost, convYield int) bool {
	carry := 0
	for t := 0; t < numTracks; t++ {
		avail := direct[t] + carry
		if demand[t] > avail {
			return false
		}
		surplus := avail - demand[t]
		if convCost > 0 && convYield > 0 {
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

func trimPartialBeam(nextBeam []partialLoadout, beamLimit int, stratifyTier bool, tierSlotsDone bool) []partialLoadout {
	if len(nextBeam) <= beamLimit {
		return nextBeam
	}
	var ordered []partialLoadout
	if stratifyTier && tierSlotsDone {
		ordered = orderFinalCandidates(nextBeam, beamLimit, true)
	} else {
		ordered = orderFinalBeam(nextBeam, stratifyTier)
	}
	trimmed := make([]partialLoadout, 0, beamLimit)
	hasBase := false
	for _, p := range ordered {
		if len(trimmed) < beamLimit {
			trimmed = append(trimmed, p)
			if p.isBaseline {
				hasBase = true
			}
		} else if !hasBase && p.isBaseline {
			trimmed[len(trimmed)-1] = p
			hasBase = true
			break
		}
	}
	return trimmed
}

// orderFinalCandidates prioritizes 4pc and 2pc loadouts when Catalyst is active while reserving
// a modest safety quota (~10%, capped at 24) for 0pc/uncatalyzed loadouts so non-tier combinations
// don't consume half the simulation budget needed to explore 2pc/4pc + off-piece upgrades.
func orderFinalCandidates(beam []partialLoadout, budget int, stratifyTier bool) []partialLoadout {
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
	if mode == upgrades.ModeGoldOnly {
		type instCatKey struct {
			inst string
			cat  bool
		}
		bestByInst := make(map[instCatKey]upgrades.UpgradedItem)
		for _, u := range pool {
			k := instCatKey{u.BaseItem.InstanceID, u.Catalyzed}
			if prev, ok := bestByInst[k]; !ok || u.TargetItemLvl > prev.TargetItemLvl {
				bestByInst[k] = u
			}
		}
		pool = pool[:0]
		for _, u := range bestByInst {
			pool = append(pool, u)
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
		if pool[i].CrestCost != pool[j].CrestCost {
			return pool[i].CrestCost < pool[j].CrestCost
		}
		// Prefer un-catalyzed on exact ties, then deterministic variant key ordering.
		if pool[i].Catalyzed != pool[j].Catalyzed {
			return !pool[i].Catalyzed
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
	// under-leveled equipped baseline), then include every additional distinct item/Catalyst state
	// that can reach >= cutoffIlvl so equal-ilvl contenders are never arbitrarily cut off.
	if len(out) > 0 {
		cutoffIlvl := out[len(out)-1].TargetItemLvl
		type instCatKey struct {
			inst string
			cat  bool
		}
		seenInstCat := make(map[instCatKey]bool, len(out))
		for _, u := range out {
			seenInstCat[instCatKey{u.BaseItem.InstanceID, u.Catalyzed}] = true
		}
		for i, u := range pool {
			if used[i] || u.TargetItemLvl < cutoffIlvl {
				continue
			}
			k := instCatKey{u.BaseItem.InstanceID, u.Catalyzed}
			if seenInstCat[k] {
				continue
			}
			seenInstCat[k] = true
			used[i] = true
			out = append(out, u)
		}
	}

	// Always preserve equipped uncatalyzed baseline without evicting any top-ranked item.
	if equipped.InstanceID != "" {
		hasEq := false
		for _, u := range out {
			if u.BaseItem.InstanceID == equipped.InstanceID && !u.Catalyzed {
				hasEq = true
				break
			}
		}
		if !hasEq {
			for i, u := range pool {
				if u.BaseItem.InstanceID == equipped.InstanceID && !u.Catalyzed {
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
		for _, u := range pool {
			if prev, ok := bestByInst[u.BaseItem.InstanceID]; !ok || u.TargetItemLvl > prev.TargetItemLvl {
				bestByInst[u.BaseItem.InstanceID] = u
			}
		}
		pool = pool[:0]
		for _, u := range bestByInst {
			pool = append(pool, u)
		}
	}

	sort.SliceStable(pool, func(i, j int) bool {
		di, dj := variantDPS[VariantKey(pool[i])], variantDPS[VariantKey(pool[j])]
		if di != dj {
			return di > dj
		}
		if pool[i].TargetItemLvl != pool[j].TargetItemLvl {
			return pool[i].TargetItemLvl > pool[j].TargetItemLvl
		}
		if pool[i].CrestCost != pool[j].CrestCost {
			return pool[i].CrestCost < pool[j].CrestCost
		}
		return VariantKey(pool[i]) < VariantKey(pool[j])
	})
	if len(pool) <= maxPool {
		return pool
	}
	out := append([]upgrades.UpgradedItem(nil), pool[:maxPool]...)
	cutoffIlvl := out[len(out)-1].TargetItemLvl
	seenInst := make(map[string]bool, len(out)+4)
	for _, u := range out {
		seenInst[u.BaseItem.InstanceID] = true
	}
	// Include any additional distinct rings/trinkets that can reach >= the last kept item's ilvl.
	for _, u := range pool[maxPool:] {
		if u.TargetItemLvl >= cutoffIlvl && !seenInst[u.BaseItem.InstanceID] {
			seenInst[u.BaseItem.InstanceID] = true
			out = append(out, u)
		}
	}
	ensureInst := func(id string) {
		if id == "" || seenInst[id] {
			return
		}
		for _, u := range pool {
			if u.BaseItem.InstanceID == id {
				seenInst[id] = true
				out = append(out, u)
				return
			}
		}
	}
	ensureInst(pin1)
	ensureInst(pin2)
	ensureInst(eq1.InstanceID)
	ensureInst(eq2.InstanceID)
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
	return pairs
}

func buildWeaponCombinations(
	pool []upgrades.UpgradedItem,
	char wowthing.CharacterProfile,
	variantDPS map[string]float64,
	maxCombos int,
	pinMH, pinOH string,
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
	combos := enumerateWeaponPairs(statMatched, char.ActiveSpecID)
	if len(combos) == 0 {
		// Fallback if the character owns zero on-spec weapons (e.g., logged out in off-spec gear with main weapons in bank).
		combos = enumerateWeaponPairs(pool, char.ActiveSpecID)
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

	// Cap weapon combinations if huge, preserving currently equipped weapons.
	if len(combos) > maxCombos {
		sort.SliceStable(combos, func(i, j int) bool {
			di, dj := weaponComboDPS(combos[i], variantDPS), weaponComboDPS(combos[j], variantDPS)
			if di != dj {
				return di > dj
			}
			return weaponComboScore(combos[i]) > weaponComboScore(combos[j])
		})
		eqMH := char.EquippedItems[wowthing.SlotMainHand].InstanceID
		eqOH := char.EquippedItems[wowthing.SlotOffHand].InstanceID
		isEqWeapon := func(m map[int]upgrades.UpgradedItem) bool {
			return m[wowthing.SlotMainHand].BaseItem.InstanceID == eqMH &&
				m[wowthing.SlotOffHand].BaseItem.InstanceID == eqOH
		}
		out := make([]map[int]upgrades.UpgradedItem, 0, maxCombos)
		hasEq := false
		for _, c := range combos {
			if len(out) < maxCombos {
				out = append(out, c)
				if isEqWeapon(c) {
					hasEq = true
				}
			} else if !hasEq && isEqWeapon(c) {
				out[len(out)-1] = c
				hasEq = true
				break
			}
		}
		combos = out
	}

	return combos
}

func enumerateWeaponPairs(pool []upgrades.UpgradedItem, specID int) []map[int]upgrades.UpgradedItem {
	if len(pool) == 0 {
		return nil
	}
	rules := GetSpecWeaponRules(specID)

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

	// 4. Dual-wield 1H+1H (or MH+1H)
	if rules.DualWield {
		for _, mh := range mhPool {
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
	}

	return combos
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

func partialGoldCost(loadout map[int]upgrades.UpgradedItem) int64 {
	var total int64
	for _, u := range loadout {
		total += u.GoldCost
	}
	return total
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
		total += variantDPS[VariantKey(u)]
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

func isSingleArmorGroup(g []slotChoice) bool {
	if len(g) == 0 || len(g[0].assignments) != 1 {
		return false
	}
	for slot := range g[0].assignments {
		if slot == wowthing.SlotMainHand || slot == wowthing.SlotOffHand ||
			slot == wowthing.SlotTrinket1 || slot == wowthing.SlotTrinket2 {
			return false
		}
	}
	return true
}

// pruneDominatedVariants removes mathematically dominated upgrade variants:
// 1. For any physical item (InstanceID), if multiple 0-crest (gold-only) variants exist, keeps ONLY
//    the highest item-level 0-crest variant (never wastes search space on dominated intermediate 0-crest ranks).
// 2. When deduplicateByItemID is true (single slots, unique-equipped items, trinkets, non-DW weapons),
//    if two copies of the exact same ItemID share the same enchants/gems/crafted stats and one has
//    higher/equal ilvl at lower/equal crest cost, drops the strictly inferior copy (e.g. bag 266->282 copy
//    when you already have an equipped 292 copy of the same trinket).
func pruneDominatedVariants(pool []upgrades.UpgradedItem, deduplicateByItemID bool) []upgrades.UpgradedItem {
	if len(pool) <= 1 {
		return pool
	}

	// Step 1: Collapse multiple 0-crest variants per (InstanceID, Catalyzed) to the highest 0-crest ilvl.
	type instCatKey struct {
		inst string
		cat  bool
	}
	bestFreeByInst := make(map[instCatKey]upgrades.UpgradedItem)
	crestVariants := make([]upgrades.UpgradedItem, 0, len(pool))
	for _, u := range pool {
		if u.CrestCost == 0 {
			k := instCatKey{u.BaseItem.InstanceID, u.Catalyzed}
			if prev, ok := bestFreeByInst[k]; !ok || u.TargetItemLvl > prev.TargetItemLvl {
				bestFreeByInst[k] = u
			}
		} else {
			crestVariants = append(crestVariants, u)
		}
	}

	stage1 := make([]upgrades.UpgradedItem, 0, len(bestFreeByInst)+len(crestVariants))
	for _, u := range bestFreeByInst {
		stage1 = append(stage1, u)
	}
	stage1 = append(stage1, crestVariants...)
	sort.Slice(stage1, func(i, j int) bool {
		return VariantKey(stage1[i]) < VariantKey(stage1[j])
	})

	if !deduplicateByItemID {
		return stage1
	}

	// Step 2: Eliminate strictly dominated duplicate ItemID copies (same enchants, gems, crafted stats, catalyst state).
	out := make([]upgrades.UpgradedItem, 0, len(stage1))
	for i, cand := range stage1 {
		dominated := false
		for j, other := range stage1 {
			if i == j {
				continue
			}
			if cand.BaseItem.ItemID != other.BaseItem.ItemID || cand.Catalyzed != other.Catalyzed {
				continue
			}
			// Never prune across different enchants, gems, or crafted secondary stats.
			if !sameIntSlice(cand.BaseItem.EnchantmentIDs, other.BaseItem.EnchantmentIDs) ||
				!sameIntSlice(cand.BaseItem.GemIDs, other.BaseItem.GemIDs) ||
				!sameIntSlice(cand.BaseItem.CraftedStats, other.BaseItem.CraftedStats) {
				continue
			}
			// If other is strictly higher ilvl with <= crest cost, cand is dominated.
			if other.TargetItemLvl > cand.TargetItemLvl && other.CrestCost <= cand.CrestCost {
				dominated = true
				break
			}
			// If equal ilvl and equal crest cost, prefer equipped over bag (or lower gold cost / lower index).
			if other.TargetItemLvl == cand.TargetItemLvl && other.CrestCost == cand.CrestCost {
				if other.BaseItem.Source == "equipped" && cand.BaseItem.Source != "equipped" {
					dominated = true
					break
				}
				if other.BaseItem.Source == cand.BaseItem.Source {
					if other.GoldCost < cand.GoldCost || (other.GoldCost == cand.GoldCost && j < i) {
						dominated = true
						break
					}
				}
			}
		}
		if !dominated {
			out = append(out, cand)
		}
	}
	return out
}

// pruneRingVariants collapses dominated 0-crest ranks AND removes dominated duplicate ItemID copies
// of Unique-Equipped rings while keeping crafted/dual-equipped ring pairs intact.
func pruneRingVariants(pool []upgrades.UpgradedItem, eq1, eq2 wowthing.GearItem) []upgrades.UpgradedItem {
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
	out = append(out, pruneDominatedVariants(uniquePool, true)...)
	out = append(out, pruneDominatedVariants(multiPool, false)...)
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
	if len(items) <= limit {
		return items
	}
	isBaseline := func(sc slotChoice) bool {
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
	out := make([]slotChoice, 0, limit+2)
	used := make(map[int]bool, limit+2)
	hasBaseline := false
	hasCat := false
	for i := 0; i < len(items) && len(out) < limit; i++ {
		sc := items[i]
		out = append(out, sc)
		used[i] = true
		if isBaseline(sc) {
			hasBaseline = true
		}
		if isCatalyzed(sc) {
			hasCat = true
		}
	}
	// Include any remaining choices that reach >= the item level of the last kept choice
	// (computed before appending an under-leveled baseline so low-ilvl equipped gear doesn't widen the cutoff).
	if len(out) > 0 {
		cutoffIlvl := out[len(out)-1].scoreIlvl
		for i, sc := range items {
			if !used[i] && sc.scoreIlvl >= cutoffIlvl {
				out = append(out, sc)
				used[i] = true
				if isBaseline(sc) {
					hasBaseline = true
				}
				if isCatalyzed(sc) {
					hasCat = true
				}
			}
		}
	}
	if !hasBaseline {
		for i, sc := range items {
			if !used[i] && isBaseline(sc) {
				out = append(out, sc)
				used[i] = true
				break
			}
		}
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
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
