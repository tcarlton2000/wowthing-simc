package upgrades

import (
	"testing"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

func makeChampionItem(instanceID string, slot, invType, rank, ilvl int) wowthing.GearItem {
	bonuses := []int{12001, 12002, 12003, 12004, 12005, 12006}
	return wowthing.GearItem{
		InstanceID:    instanceID,
		Source:        "bag",
		Slot:          slot,
		ItemID:        200100 + slot,
		Name:          "Champion Piece",
		ItemLevel:     ilvl,
		InventoryType: invType,
		BonusIDs:      []int{bonuses[rank-1]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID:       973, // Champion
			TrackName:     "Champion",
			CurrentRank:   rank,
			MaxRank:       6,
			BonusID:       bonuses[rank-1],
			TrackBonusIDs: bonuses,
			CurrentSeason: true,
		},
	}
}

func makeHeroItem(instanceID string, slot, invType, rank, ilvl int) wowthing.GearItem {
	bonuses := []int{13001, 13002, 13003, 13004, 13005, 13006}
	return wowthing.GearItem{
		InstanceID:    instanceID,
		Source:        "bag",
		Slot:          slot,
		ItemID:        200200 + slot,
		Name:          "Hero Piece",
		ItemLevel:     ilvl,
		InventoryType: invType,
		BonusIDs:      []int{bonuses[rank-1]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID:       974, // Hero
			TrackName:     "Hero",
			CurrentRank:   rank,
			MaxRank:       6,
			BonusID:       bonuses[rank-1],
			TrackBonusIDs: bonuses,
			CurrentSeason: true,
		},
	}
}

func TestResolveSlotHighWater_InferredAndDualSlotAndTwoHand(t *testing.T) {
	char := wowthing.CharacterProfile{
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:     {ItemLevel: 305, InventoryType: wowthing.InvHead},
			wowthing.SlotRing1:    {ItemLevel: 315, InventoryType: wowthing.InvFinger},
			wowthing.SlotRing2:    {ItemLevel: 298, InventoryType: wowthing.InvFinger},
			wowthing.SlotMainHand: {ItemLevel: 318, InventoryType: wowthing.InvTwoHand},
		},
		BagItems: []wowthing.GearItem{
			{ItemLevel: 308, InventoryType: wowthing.InvHead},
			{ItemLevel: 308, InventoryType: wowthing.InvFinger}, // 2nd highest ring is now 308
		},
		HighestItemLevel: map[int]int{
			wowthing.RedundancyChest: 311, // from wowthing addon
		},
	}

	hw := ResolveSlotHighWater(char)
	if hw[wowthing.RedundancyHead] != 308 {
		t.Fatalf("expected inferred head high-water 308, got %d", hw[wowthing.RedundancyHead])
	}
	if hw[wowthing.RedundancyChest] != 311 {
		t.Fatalf("expected wowthing chest high-water 311, got %d", hw[wowthing.RedundancyChest])
	}
	if hw[wowthing.RedundancyFinger] != 308 {
		t.Fatalf("expected dual-slot finger high-water 308 (2nd highest), got %d", hw[wowthing.RedundancyFinger])
	}
	// 2H high-water (318) cross-discounts 1H and OH
	if hw[wowthing.RedundancyOnehandWeapon] != 318 || hw[wowthing.RedundancyOffhand] != 318 {
		t.Fatalf("expected 2H cross-discount 318 on 1H/OH, got 1H=%d OH=%d",
			hw[wowthing.RedundancyOnehandWeapon], hw[wowthing.RedundancyOffhand])
	}
}

func TestGoldOnlyMode_RespectsHighWaterAndGoldCapAndZeroCrests(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	// Champion track: 292 (1), 295 (2), 298 (3), 302 (4), 305 (5), 308 (6); 30g/rank.
	helm := makeChampionItem("bag-helm", wowthing.SlotHead, wowthing.InvHead, 1, 292)

	char := wowthing.CharacterProfile{
		Gold: 500,
		HighestItemLevel: map[int]int{
			wowthing.RedundancyHead: 302, // ranks 2, 3, 4 are 0-crest! rank 5 (305) requires crests.
		},
	}
	hw := ResolveSlotHighWater(char)
	cands := CandidateUpgrades(helm, ModeGoldOnly, rules, hw, char)

	// Expect rank 1 (base), 2, 3, 4 (total 4 variants)
	if len(cands) != 4 {
		t.Fatalf("expected 4 gold-only variants (ranks 1..4), got %d: %+v", len(cands), cands)
	}
	best := cands[len(cands)-1]
	if best.TargetRank != 4 || best.TargetItemLvl != 302 || best.CrestCost != 0 || best.GoldCost != 90 {
		t.Fatalf("unexpected max gold-only upgrade: %+v", best)
	}
	if len(best.TargetBonusIDs) != 1 || best.TargetBonusIDs[0] != 12004 {
		t.Fatalf("expected swapped bonus ID 12004, got %+v", best.TargetBonusIDs)
	}

	// Insufficient gold (only 50g -> can afford 1 step = 30g, not 2 steps = 60g)
	charPoor := char
	charPoor.Gold = 50
	poorCands := CandidateUpgrades(helm, ModeGoldOnly, rules, hw, charPoor)
	if len(poorCands) != 2 || poorCands[1].TargetRank != 2 {
		t.Fatalf("expected gold cap to stop at rank 2, got %+v", poorCands)
	}
}

func TestAllCurrencyMode_SharedBudgetAndUpConversionAndWarbandDiscount(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	// Add a synthetic Warband achievement ID for Hero track to test 50% discount explicitly.
	rules.Tracks[3].WarbandAchieveIDs = []int{99999}

	// Two Champion items wanting 2 ranks each (4 ranks total = 80 Champion crests without discount).
	helm := makeChampionItem("eq-1", wowthing.SlotHead, wowthing.InvHead, 1, 292)
	chest := makeChampionItem("eq-5", wowthing.SlotChest, wowthing.InvChest, 1, 292)

	char := wowthing.CharacterProfile{
		Gold: 5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3442: {CurrencyID: 3442, Quantity: 135}, // Adventurer Mistcrest -> 3 trades = 45 Veteran
			3443: {CurrencyID: 3443, Quantity: 45},  // Veteran Mistcrest (+45 from Adv = 90 -> 2 trades = 30 Champion)
			3444: {CurrencyID: 3444, Quantity: 50},  // Champion Mistcrest (+30 converted = 80 Champion!)
		},
	}
	hw := ResolveSlotHighWater(char)

	helmCands := CandidateUpgrades(helm, ModeAllCurrency, rules, hw, char)
	chestCands := CandidateUpgrades(chest, ModeAllCurrency, rules, hw, char)

	// Pick rank 3 (40 crests each -> 80 total Champion crests needed).
	// Direct Champion=50, deficit=30 -> needs 2 trades (90 Veteran).
	// Direct Veteran=45, deficit=45 -> needs 3 trades (135 Adventurer).
	// Direct Adventurer=135 -> exact fit!
	loadout := map[int]UpgradedItem{
		wowthing.SlotHead:  helmCands[2],  // rank 3, 40 crests
		wowthing.SlotChest: chestCands[2], // rank 3, 40 crests
	}
	summary := CheckLoadoutBudget(loadout, ModeAllCurrency, rules, char.Gold, char.Currencies)
	if !summary.Affordable {
		t.Fatalf("expected chained up-conversion loadout to be affordable, got %+v", summary)
	}
	if len(summary.Conversions) != 2 {
		t.Fatalf("expected 2 chained conversions (Adv->Vet, Vet->Champ), got %+v", summary.Conversions)
	}
	if summary.Conversions[0].FromCurrencyID != 3442 || summary.Conversions[0].FromSpent != 135 ||
		summary.Conversions[1].FromCurrencyID != 3443 || summary.Conversions[1].FromSpent != 90 {
		t.Fatalf("unexpected conversion math: %+v", summary.Conversions)
	}

	// Pushing chest to rank 4 (total 100 Champion crests) must fail shared budget (no overdraft!).
	overBudget := map[int]UpgradedItem{
		wowthing.SlotHead:  helmCands[2],
		wowthing.SlotChest: chestCands[3],
	}
	overSummary := CheckLoadoutBudget(overBudget, ModeAllCurrency, rules, char.Gold, char.Currencies)
	if overSummary.Affordable {
		t.Fatalf("expected over-budget shared loadout to be rejected, got %+v", overSummary)
	}

	// Test Warband 50% crest discount on Hero track (20 -> 10 crests/rank).
	heroLegs := makeHeroItem("eq-7", wowthing.SlotLegs, wowthing.InvLegs, 1, 305)
	charWarband := wowthing.CharacterProfile{
		Gold:              5000,
		CompletedAchieves: map[int]int64{99999: 1700000000},
		Currencies:        map[int]wowthing.CurrencyBalance{3445: {CurrencyID: 3445, Quantity: 20}},
	}
	heroCands := CandidateUpgrades(heroLegs, ModeAllCurrency, rules, map[int]int{}, charWarband)
	// Rank 3 (2 ranks) with 50% Warband discount should cost 20 Hero crests (10/rank), NOT 40.
	if heroCands[2].CrestCost != 20 || !heroCands[2].WarbandDisc {
		t.Fatalf("expected Warband 50%% discount (20 crests for 2 ranks), got cost=%d disc=%v",
			heroCands[2].CrestCost, heroCands[2].WarbandDisc)
	}
}

