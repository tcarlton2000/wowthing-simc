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
	Mode                upgrades.Mode  `json:"mode"`
	MaxCombinations     int            `json:"maxCombinations"`
	ExcludedInstanceIDs map[string]bool `json:"excludedInstanceIds,omitempty"`
	PinnedBySlot        map[int]string `json:"pinnedBySlot,omitempty"` // slot -> instanceId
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

// VariantKey uniquely identifies an item instance at a specific target upgrade rank.
func VariantKey(u upgrades.UpgradedItem) string {
	return fmt.Sprintf("%s@%d", u.BaseItem.InstanceID, u.TargetRank)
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
			n := len(upgrades.CandidateUpgrades(it, opts.Mode, rules, slotHW, char))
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
		n := len(upgrades.CandidateUpgrades(it, opts.Mode, rules, slotHW, char))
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
	combos := buildWeaponCombinations(cleanWeapons, char, nil, 12)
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
	for _, wCombo := range buildWeaponCombinations(cleanWeapons, char, nil, 24) {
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

	// Build upgraded variants for every candidate item.
	variantsByInvType := make(map[int][]upgrades.UpgradedItem)
	weaponVariants := make([]upgrades.UpgradedItem, 0)

	for _, it := range allItems {
		cands := upgrades.CandidateUpgrades(it, opts.Mode, rules, slotHW, char)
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

	// Single armor/jewelry slots (tighter cap of 3 when DPS-guided to prevent combinatorial blowup).
	perSlotCap := 3
	if len(variantDPS) == 0 {
		perSlotCap = 4
	}
	for _, mapping := range singleSlotToInvType {
		var pool []upgrades.UpgradedItem
		for _, invT := range mapping.invTypes {
			pool = append(pool, variantsByInvType[invT]...)
		}
		pool = pruneDominatedVariants(pool, true)
		pool = applyPinAndCap(pool, char.EquippedItems[mapping.slot], opts.PinnedBySlot[mapping.slot], opts.Mode, perSlotCap, variantDPS)
		if len(pool) == 0 {
			continue
		}
		choices := make([]slotChoice, 0, len(pool))
		for _, u := range pool {
			choices = append(choices, slotChoice{
				assignments: map[int]upgrades.UpgradedItem{mapping.slot: u},
				scoreIlvl:   u.TargetItemLvl,
				scoreDPS:    variantDPS[VariantKey(u)],
			})
		}
		groups = append(groups, choices)
	}

	// Rings (unordered pairs; align slots with currently equipped rings to avoid phantom swaps;
	// collapse dominated duplicate copies of Unique-Equipped rings like multiple Preyhunter's Bands)
	eqR1 := char.EquippedItems[wowthing.SlotRing1]
	eqR2 := char.EquippedItems[wowthing.SlotRing2]
	ringPool := pruneRingVariants(variantsByInvType[wowthing.InvFinger], eqR1, eqR2)
	ringPool = applyPairPoolCap(ringPool, eqR1, eqR2, opts.Mode, 5, variantDPS)
	if ringPairs := buildUnorderedPairs(
		wowthing.SlotRing1, wowthing.SlotRing2, ringPool, eqR1, eqR2,
	); len(ringPairs) > 0 {
		choices := make([]slotChoice, 0, len(ringPairs))
		for _, p := range ringPairs {
			choices = append(choices, slotChoice{assignments: p, scoreIlvl: sumIlvl(p), scoreDPS: sumVariantDPS(p, variantDPS)})
		}
		groups = append(groups, choices)
	}

	// Trinkets (unordered pairs; align slots with currently equipped trinkets to avoid phantom swaps)
	trinketPool := pruneDominatedVariants(variantsByInvType[wowthing.InvTrinket], true)
	trinketPool = applyPairPoolCap(trinketPool,
		char.EquippedItems[wowthing.SlotTrinket1], char.EquippedItems[wowthing.SlotTrinket2], opts.Mode, 5, variantDPS)
	if trinketPairs := buildUnorderedPairs(
		wowthing.SlotTrinket1, wowthing.SlotTrinket2, trinketPool,
		char.EquippedItems[wowthing.SlotTrinket1], char.EquippedItems[wowthing.SlotTrinket2],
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
	if wChoices := buildWeaponCombinations(cleanWeapons, char, variantDPS, 12); len(wChoices) > 0 {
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

	// Iteratively tighten per-group fanout if Cartesian product is huge so ALL slots stay represented.
	rawSpace := calcGroupProduct(groups)
	pruned := false
	pruneReason := ""
	if rawSpace > maxCombos*2 {
		pruned = true
		for capVal := 3; capVal >= 2 && calcGroupProduct(groups) > maxCombos*4; capVal-- {
			for gi := range groups {
				if len(groups[gi]) > capVal {
					groups[gi] = keepBaselineAndTop(groups[gi], char.EquippedItems, capVal)
				}
			}
		}
		pruneReason = fmt.Sprintf("Large search space (%d combinations) smart-pruned via Stage 0 per-slot screening and top-%d beam search.", rawSpace, maxCombos)
	}

	// Best-first beam enumeration across slot groups (replaces blind DFS so later branches like
	// alternate ring/trinket/weapon pairings are never truncated before being explored).
	type partialLoadout struct {
		slots      map[int]upgrades.UpgradedItem
		scoreDPS   float64
		scoreIlvl  int
		goldCost   int64
		isBaseline bool
	}

	beamLimit := maxCombos * 2
	if beamLimit < 200 {
		beamLimit = 200
	}

	beam := []partialLoadout{{
		slots:      make(map[int]upgrades.UpgradedItem, 16),
		isBaseline: true,
	}}

	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		nextBeam := make([]partialLoadout, 0, minInt(len(beam)*len(group), beamLimit*2))
		for _, partial := range beam {
			for _, choice := range group {
				merged := make(map[int]upgrades.UpgradedItem, len(partial.slots)+len(choice.assignments))
				for s, u := range partial.slots {
					merged[s] = u
				}
				choiceGold := partial.goldCost
				choiceBaseline := partial.isBaseline
				for s, u := range choice.assignments {
					merged[s] = u
					choiceGold += u.GoldCost
					if choiceBaseline {
						eq, ok := char.EquippedItems[s]
						if !ok || eq.InstanceID != u.BaseItem.InstanceID || u.TargetItemLvl != eq.ItemLevel {
							choiceBaseline = false
						}
					}
				}
				if choiceGold > char.Gold || !isPartialLegalityOK(merged) {
					continue
				}
				nextBeam = append(nextBeam, partialLoadout{
					slots:      merged,
					scoreDPS:   partial.scoreDPS + choice.scoreDPS,
					scoreIlvl:  partial.scoreIlvl + choice.scoreIlvl,
					goldCost:   choiceGold,
					isBaseline: choiceBaseline,
				})
			}
		}
		if len(nextBeam) > beamLimit {
			pruned = true
			sort.SliceStable(nextBeam, func(i, j int) bool {
				if nextBeam[i].scoreDPS != nextBeam[j].scoreDPS {
					return nextBeam[i].scoreDPS > nextBeam[j].scoreDPS
				}
				return nextBeam[i].scoreIlvl > nextBeam[j].scoreIlvl
			})
			trimmed := make([]partialLoadout, 0, beamLimit)
			hasBase := false
			for _, p := range nextBeam {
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
			nextBeam = trimmed
		}
		beam = nextBeam
		if len(beam) == 0 {
			break
		}
	}

	// Finalize legal, budget-feasible candidates sorted by Stage 0 estimated DPS / ilvl.
	sort.SliceStable(beam, func(i, j int) bool {
		if beam[i].scoreDPS != beam[j].scoreDPS {
			return beam[i].scoreDPS > beam[j].scoreDPS
		}
		return beam[i].scoreIlvl > beam[j].scoreIlvl
	})

	candidates := make([]CandidateLoadout, 0, minInt(maxCombos, len(beam)))
	for _, p := range beam {
		if len(candidates) >= maxCombos {
			pruned = true
			if pruneReason == "" {
				pruneReason = fmt.Sprintf("Selected top %d combinations via beam search (raw search space %d).", maxCombos, rawSpace)
			}
			break
		}
		if !isLoadoutGloballyLegal(p.slots) {
			continue
		}
		budget := upgrades.CheckLoadoutBudget(p.slots, opts.Mode, rules, char.Gold, char.Currencies)
		if !budget.Affordable {
			continue
		}
		candidates = append(candidates, CandidateLoadout{
			ID:     fmt.Sprintf("c_%d", len(candidates)+1),
			Slots:  p.slots,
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

func applyPinAndCap(
	pool []upgrades.UpgradedItem,
	equipped wowthing.GearItem,
	pinnedInstanceID string,
	mode upgrades.Mode,
	maxPerSlot int,
	variantDPS map[string]float64,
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
	// In gold-only mode, each item is strictly better at its highest free-crest rank.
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
		return pool[i].CrestCost < pool[j].CrestCost
	})

	if len(pool) <= maxPerSlot {
		return pool
	}

	// Ensure equipped item baseline is preserved when trimming.
	out := make([]upgrades.UpgradedItem, 0, maxPerSlot)
	hasEq := false
	for _, u := range pool {
		if len(out) < maxPerSlot {
			out = append(out, u)
			if u.BaseItem.InstanceID == equipped.InstanceID {
				hasEq = true
			}
		} else if !hasEq && u.BaseItem.InstanceID == equipped.InstanceID {
			out[len(out)-1] = u
			hasEq = true
		}
	}
	return out
}

func applyPairPoolCap(
	pool []upgrades.UpgradedItem,
	eq1, eq2 wowthing.GearItem,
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
		return pool[i].CrestCost < pool[j].CrestCost
	})
	if len(pool) <= maxPool {
		return pool
	}
	out := append([]upgrades.UpgradedItem(nil), pool[:maxPool]...)
	ensureInst := func(id string) {
		if id == "" {
			return
		}
		for _, u := range out {
			if u.BaseItem.InstanceID == id {
				return
			}
		}
		for _, u := range pool {
			if u.BaseItem.InstanceID == id {
				out = append(out, u)
				return
			}
		}
	}
	ensureInst(eq1.InstanceID)
	ensureInst(eq2.InstanceID)
	return out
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
	return pairs
}

func buildWeaponCombinations(pool []upgrades.UpgradedItem, char wowthing.CharacterProfile, variantDPS map[string]float64, maxCombos int) []map[int]upgrades.UpgradedItem {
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

	// 2. Fury Warrior Titan's Grip: Dual-wield two 2H weapons
	if rules.DualWield2H {
		for i := 0; i < len(twoHand); i++ {
			for j := i + 1; j < len(twoHand); j++ {
				if twoHand[i].BaseItem.InstanceID == twoHand[j].BaseItem.InstanceID {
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

	// Step 1: Collapse multiple 0-crest variants per physical InstanceID to the highest 0-crest ilvl.
	bestFreeByInst := make(map[string]upgrades.UpgradedItem)
	crestVariants := make([]upgrades.UpgradedItem, 0, len(pool))
	for _, u := range pool {
		if u.CrestCost == 0 {
			if prev, ok := bestFreeByInst[u.BaseItem.InstanceID]; !ok || u.TargetItemLvl > prev.TargetItemLvl {
				bestFreeByInst[u.BaseItem.InstanceID] = u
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

	if !deduplicateByItemID {
		return stage1
	}

	// Step 2: Eliminate strictly dominated duplicate ItemID copies (same enchants, gems, crafted stats).
	out := make([]upgrades.UpgradedItem, 0, len(stage1))
	for i, cand := range stage1 {
		dominated := false
		for j, other := range stage1 {
			if i == j {
				continue
			}
			if cand.BaseItem.ItemID != other.BaseItem.ItemID {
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

func keepBaselineAndTop(items []slotChoice, equipped map[int]wowthing.GearItem, limit int) []slotChoice {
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
			if !ok || eq.InstanceID != u.BaseItem.InstanceID {
				return false
			}
		}
		return true
	}
	out := make([]slotChoice, 0, limit)
	hasBaseline := false
	for _, sc := range items {
		if len(out) < limit {
			out = append(out, sc)
			if isBaseline(sc) {
				hasBaseline = true
			}
		} else if !hasBaseline && isBaseline(sc) {
			out[len(out)-1] = sc
			hasBaseline = true
			break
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
