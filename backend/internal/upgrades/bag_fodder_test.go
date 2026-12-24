package upgrades

import (
	"testing"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

func TestBagFodderOptions_SanitizeAndHelpers(t *testing.T) {
	if got := (BagFodderOptions{}).Sanitize(); got.Mode != BagFodderOff || got.HasProactive() || got.IsActive() {
		t.Fatalf("expected empty BagFodderOptions to sanitize to off, got %+v", got)
	}
	if got := (BagFodderOptions{Mode: "STRICT", ProactiveLeftovers: true}).Sanitize(); !got.IsStrict() || !got.HasProactive() {
		t.Fatalf("expected strict+proactiveLeftovers sanitized, got %+v", got)
	}
	if got := (BagFodderOptions{Mode: "prefer-savings"}).Sanitize(); !got.IsPreferSavings() || got.HasProactive() {
		t.Fatalf("expected prefer-savings without proactiveLeftovers, got %+v", got)
	}
	if got := (BagFodderOptions{Mode: "proactive", ProactiveLeftovers: false}).Sanitize(); got.Mode != BagFodderProactive || !got.HasProactive() {
		t.Fatalf("expected proactive mode to imply HasProactive=true, got %+v", got)
	}
}

func TestFodderCrestsSaved_TrackingAndTierComparison(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	heroHelm := makeHeroItem("eq-1", wowthing.SlotHead, wowthing.InvHead, 1, 305)
	champBagHelm := makeChampionItem("bag-1", 1, wowthing.InvHead, 5, 305)

	char := wowthing.CharacterProfile{
		ClassID: 1,
		Gold:    10000,
		CompletedAchieves: map[int]int64{
			62412: 1796000000, // Champion Warband discount
			62414: 1796000000, // Hero Warband discount
		},
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 40},
			3445: {CurrencyID: 3445, Quantity: 40},
		},
		EquippedItems: map[int]wowthing.GearItem{wowthing.SlotHead: heroHelm},
		BagItems:      []wowthing.GearItem{champBagHelm},
	}
	hw := ResolveSlotHighWater(char)
	cands := CandidateUpgrades(heroHelm, ModeAllCurrency, rules, hw, char)

	var boot321 *UpgradedItem
	for i := range cands {
		if cands[i].TargetItemLvl == 321 && cands[i].HasBootstrap() {
			boot321 = &cands[i]
			break
		}
	}
	if boot321 == nil {
		t.Fatalf("expected bootstrapped Hero 321 helm candidate, got %+v", cands)
	}
	// With 50% Warband Hero discount, direct 305->321 costs 50 Hero crests; bootstrapped costs 40 Hero + 10 Champ -> 10 Hero crests saved!
	if boot321.FodderCrestsSaved != 10 || boot321.FodderSavedCurrency != 3445 {
		t.Fatalf("expected 10 Hero (3445) crests saved, got saved=%d cur=%d", boot321.FodderCrestsSaved, boot321.FodderSavedCurrency)
	}

	budget := CheckLoadoutBudgetForChar(char, map[int]UpgradedItem{wowthing.SlotHead: *boot321}, ModeAllCurrency, rules, hw, 0)
	if !budget.Affordable || budget.FodderCrestsSaved != 10 || budget.FodderCrestsSavedByCurrency[3445] != 10 {
		t.Fatalf("expected BudgetSummary to aggregate 10 Hero crests saved, got %+v", budget)
	}

	// CompareFodderCrestSavings prefers saving 10 Hero crests over saving 20 Champion crests.
	champSaved := BudgetSummary{
		FodderCrestsSaved:           20,
		FodderCrestsSavedByCurrency: map[int]int{3444: 20},
	}
	if cmp := CompareFodderCrestSavings(budget, champSaved, rules); cmp <= 0 {
		t.Fatalf("expected 10 Hero crests saved to outrank 20 Champion crests saved, got cmp=%d", cmp)
	}
}

func TestApplyProactiveBagFodder_SpendsLeftoverLowerCrestsOnUnequippedBagItems(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}

	makeGear := func(inst, src string, slot, inv, classID, subID, itemID, trackID int, trackName string, bonuses []int, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          trackName + "-" + inst,
			ItemLevel:     ilvl,
			InventoryType: inv,
			ClassID:       classID,
			SubclassID:    subID,
			BonusIDs:      []int{bonuses[rank-1]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID:       trackID,
				TrackName:     trackName,
				CurrentRank:   rank,
				MaxRank:       6,
				BonusID:       bonuses[rank-1],
				TrackBonusIDs: bonuses,
				CurrentSeason: true,
			},
		}
	}

	// Warrior wearing Hero 1/6 (305) Belt and 292 Ring1 / 292 Ring2.
	// Bags contain:
	// - bag-waist-5: Champion 5/6 (305) Plate Waist (costs 10 Champion w/ Warband discount -> raises Waist to 308!)
	// - bag-boots-2: Champion 2/6 (295) Plate Feet (costs 40 Champion -> too expensive after bag-waist-5 if only 20 Champ left, or picked second!)
	// - bag-cloth-5: Champion 5/6 (305) Cloth Hands (must be skipped by allowArmorItem!)
	// - bag-head-5: Champion 5/6 (305) Plate Head, but Head already has 321 equipped -> must be skipped!
	eqHead := makeGear("eq-1", "equipped", wowthing.SlotHead, wowthing.InvHead, 4, 4, 270001, 974, "Hero", heroBonuses, 6, 321)
	eqWaist := makeGear("eq-6", "equipped", wowthing.SlotWaist, wowthing.InvWaist, 4, 4, 270006, 974, "Hero", heroBonuses, 1, 305)
	eqFeet := makeGear("eq-8", "equipped", wowthing.SlotFeet, wowthing.InvFeet, 4, 4, 270008, 973, "Champion", champBonuses, 1, 292)

	bagWaist5 := makeGear("bag-waist-5", "bag", 1, wowthing.InvWaist, 4, 4, 279006, 973, "Champion", champBonuses, 5, 305)
	bagFeet4 := makeGear("bag-feet-4", "bag", 2, wowthing.InvFeet, 4, 4, 279008, 973, "Champion", champBonuses, 4, 302)
	bagCloth5 := makeGear("bag-cloth-5", "bag", 3, wowthing.InvHands, 4, 1, 279010, 973, "Champion", champBonuses, 5, 305)
	bagHead5 := makeGear("bag-head-5", "bag", 4, wowthing.InvHead, 4, 4, 279001, 973, "Champion", champBonuses, 5, 305)

	char := wowthing.CharacterProfile{
		ClassID: 1, // Plate Warrior
		Gold:    5000,
		CompletedAchieves: map[int]int64{
			62412: 1796000000, // Champion 50% Warband discount (10 crests/rank)
		},
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 35}, // Enough for bag-waist-5 (10) + bag-feet-4 (20) = 30 Champion crests!
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:  eqHead,
			wowthing.SlotWaist: eqWaist,
			wowthing.SlotFeet:  eqFeet,
		},
		BagItems: []wowthing.GearItem{bagWaist5, bagFeet4, bagCloth5, bagHead5},
	}

	winnerSlots := map[int]UpgradedItem{
		wowthing.SlotHead:  {BaseItem: eqHead, TargetRank: 6, TargetItemLvl: 321},
		wowthing.SlotWaist: {BaseItem: eqWaist, TargetRank: 1, TargetItemLvl: 305},
		wowthing.SlotFeet:  {BaseItem: eqFeet, TargetRank: 1, TargetItemLvl: 292},
	}
	baseBudget := BudgetSummary{
		Affordable:  true,
		CrestsSpent: map[int]int{},
	}

	allowPlate := func(it wowthing.GearItem) bool {
		return it.ClassID != 4 || it.SubclassID == 4
	}
	updated, changed := ApplyProactiveBagFodder(char, winnerSlots, baseBudget, ModeAllCurrency, rules, nil, false, allowPlate, nil)
	if !changed {
		t.Fatalf("expected proactive bag fodder to add steps")
	}
	if len(updated.Steps) != 2 {
		t.Fatalf("expected exactly 2 proactive steps (bag-waist-5 then bag-feet-4), got %+v", updated.Steps)
	}
	if updated.Steps[0].InstanceID != "bag-waist-5" || !updated.Steps[0].IsProactiveFodder || updated.Steps[0].CrestCost != 10 {
		t.Fatalf("expected cheapest bag-waist-5 (10 Champ) first, got %+v", updated.Steps[0])
	}
	if updated.Steps[1].InstanceID != "bag-feet-4" || !updated.Steps[1].IsProactiveFodder || updated.Steps[1].CrestCost != 20 {
		t.Fatalf("expected bag-feet-4 (20 Champ) second, got %+v", updated.Steps[1])
	}
	if updated.CrestsSpent[3444] != 30 {
		t.Fatalf("expected 30 total Champion crests spent, got %d", updated.CrestsSpent[3444])
	}

	// With armorAppearanceSlotsOnly=true (Tier Appearance Priority active with unsatisfied armor slots),
	// a bag Champion 5/6 Neck MUST be skipped even if it is cheaper than armor pieces!
	bagNeck5 := makeGear("bag-neck-5", "bag", 5, wowthing.InvNeck, 4, 0, 279002, 973, "Champion", champBonuses, 5, 305)
	charWithNeck := char
	charWithNeck.Currencies = map[int]wowthing.CurrencyBalance{
		3444: {CurrencyID: 3444, Quantity: 100},
	}
	charWithNeck.BagItems = []wowthing.GearItem{bagNeck5, bagWaist5}
	armorOnlyOut, armorChanged := ApplyProactiveBagFodder(charWithNeck, winnerSlots, baseBudget, ModeAllCurrency, rules, nil, true, allowPlate, nil)
	if !armorChanged || len(armorOnlyOut.Steps) != 1 || armorOnlyOut.Steps[0].InstanceID != "bag-waist-5" {
		t.Fatalf("expected armorAppearanceSlotsOnly=true to skip bag-neck-5 and only upgrade bag-waist-5, got %+v", armorOnlyOut.Steps)
	}
}

