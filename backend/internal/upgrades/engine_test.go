package upgrades

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/db"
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

	// Two Champion items at rank 2 (295) wanting 2 ranks each to rank 4 (302) = 80 Champion crests without discount.
	// Character has all equippable slots at >= 295 (outgrew Adventurer 282 & Veteran 295, so Adv->Vet->Champ
	// up-conversion is unlocked, while Champion 308 discount is NOT unlocked).
	helm := makeChampionItem("eq-1", wowthing.SlotHead, wowthing.InvHead, 2, 295)
	chest := makeChampionItem("eq-5", wowthing.SlotChest, wowthing.InvChest, 2, 295)

	char := wowthing.CharacterProfile{
		Gold: 5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3442: {CurrencyID: 3442, Quantity: 150}, // Adventurer Mistcrest -> 5 trades (30->10) = 50 Veteran
			3443: {CurrencyID: 3443, Quantity: 40},  // Veteran Mistcrest (+50 from Adv = 90 -> 3 trades = 30 Champion)
			3444: {CurrencyID: 3444, Quantity: 50},  // Champion Mistcrest (+30 converted = 80 Champion!)
		},
		HighestItemLevel: map[int]int{
			wowthing.RedundancyHead:     295,
			wowthing.RedundancyNeck:     295,
			wowthing.RedundancyShoulder: 295,
			wowthing.RedundancyChest:    295,
			wowthing.RedundancyWaist:    295,
			wowthing.RedundancyLegs:     295,
			wowthing.RedundancyFeet:     295,
			wowthing.RedundancyWrist:    295,
			wowthing.RedundancyHand:     295,
			wowthing.RedundancyCloak:    295,
			wowthing.RedundancyFinger:   295,
			wowthing.RedundancyTrinket:  295,
			wowthing.RedundancyTwohand:  295,
		},
	}
	hw := ResolveSlotHighWater(char)

	helmCands := CandidateUpgrades(helm, ModeAllCurrency, rules, hw, char)
	chestCands := CandidateUpgrades(chest, ModeAllCurrency, rules, hw, char)

	// Pick rank 4 (40 crests each -> 80 total Champion crests needed).
	// Direct Champion=50, deficit=30 -> needs 3 trades (90 Veteran).
	// Direct Veteran=40, deficit=50 -> needs 5 trades (150 Adventurer).
	// Direct Adventurer=150 -> exact fit!
	loadout := map[int]UpgradedItem{
		wowthing.SlotHead:  helmCands[2],  // rank 4, 40 crests
		wowthing.SlotChest: chestCands[2], // rank 4, 40 crests
	}
	summary := CheckLoadoutBudgetForChar(char, loadout, ModeAllCurrency, rules, hw, 0)
	if !summary.Affordable {
		t.Fatalf("expected chained up-conversion loadout to be affordable, got %+v", summary)
	}
	if len(summary.Conversions) != 2 {
		t.Fatalf("expected 2 chained conversions (Adv->Vet, Vet->Champ), got %+v", summary.Conversions)
	}
	if summary.Conversions[0].FromCurrencyID != 3442 || summary.Conversions[0].FromSpent != 150 ||
		summary.Conversions[1].FromCurrencyID != 3443 || summary.Conversions[1].FromSpent != 90 {
		t.Fatalf("unexpected conversion math: %+v", summary.Conversions)
	}

	// Pushing chest to rank 5 (total 100 Champion crests) must fail shared budget (no overdraft!).
	overBudget := map[int]UpgradedItem{
		wowthing.SlotHead:  helmCands[2],
		wowthing.SlotChest: chestCands[3],
	}
	overSummary := CheckLoadoutBudgetForChar(char, overBudget, ModeAllCurrency, rules, hw, 0)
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

func TestRegression_StalePreSquishHighWaterAndPriorSeasonItemsBlocked(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()

	// Reproduces Zorajini:
	// 1. wowthing.org still has pre-squish The War Within HighestItemLevel (e.g. 639) because wowthing
	//    uses Math.Max() on upload and never resets HighestItemLevel across expansions!
	// 2. Character has both Midnight S2 Hero 1/6 (305) AND Midnight S1 Hero 1/6 (259, CurrentSeason=false).
	heroS2 := makeHeroItem("eq-1", wowthing.SlotHead, wowthing.InvHead, 1, 305)
	heroS1 := makeHeroItem("eq-11", wowthing.SlotRing1, wowthing.InvFinger, 1, 259)
	heroS1.Upgrade.CurrentSeason = false

	char := wowthing.CharacterProfile{
		Gold: 5000,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:  heroS2,
			wowthing.SlotRing1: heroS1,
		},
		HighestItemLevel: map[int]int{
			wowthing.RedundancyHead:   639, // stale pre-squish TWW watermark!
			wowthing.RedundancyFinger: 639,
		},
	}

	stale, maxVal := HasStalePreSquishHighWater(char)
	if !stale || maxVal != 639 {
		t.Fatalf("expected HasStalePreSquishHighWater to detect 639, got stale=%v max=%d", stale, maxVal)
	}

	hw := ResolveSlotHighWater(char)
	// Must ignore stale 639 and infer Head=305 from owned gear (NOT 639 -> 321!).
	if hw[wowthing.RedundancyHead] != 305 {
		t.Fatalf("expected inferred head high-water 305 (ignoring stale 639), got %d", hw[wowthing.RedundancyHead])
	}

	// Gold-only mode must NOT upgrade 305 Hero 1/6 to 321 (6/6) when highest owned head is 305!
	s2Cands := CandidateUpgrades(heroS2, ModeGoldOnly, rules, hw, char)
	if len(s2Cands) != 1 || s2Cands[0].TargetItemLvl != 305 {
		t.Fatalf("expected no 0-crest upgrades above owned 305 head, got %+v", s2Cands)
	}

	// Prior-season (Midnight S1) items must NEVER be upgraded in either gold-only or all-currency mode!
	s1CandsGold := CandidateUpgrades(heroS1, ModeGoldOnly, rules, hw, char)
	s1CandsAll := CandidateUpgrades(heroS1, ModeAllCurrency, rules, hw, char)
	if len(s1CandsGold) != 1 || len(s1CandsAll) != 1 {
		t.Fatalf("expected prior-season S1 item to have 0 upgrade variants, got gold=%d all=%d", len(s1CandsGold), len(s1CandsAll))
	}
}

func TestRegression_DualWieldClassRequiresTwo1HWeaponsForGoldOnlyDiscount(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	vetBonuses := []int{12825, 12826, 12827, 12828, 12829, 12830}

	scepter := wowthing.GearItem{
		InstanceID: "eq-16", Source: "equipped", Slot: wowthing.SlotMainHand,
		ItemID: 257014, Name: "Lumenbloom Scepter", ItemLevel: 282,
		InventoryType: wowthing.InvOneHand,
		BonusIDs:      []int{vetBonuses[1]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 972, TrackName: "Veteran", CurrentRank: 2, MaxRank: 6,
			BonusID: vetBonuses[1], TrackBonusIDs: vetBonuses, CurrentSeason: true,
		},
	}
	headstone := wowthing.GearItem{
		InstanceID: "bag-1h", Source: "bag", Slot: 1,
		ItemID: 272269, Name: "Soulsealer's Headstone", ItemLevel: 295,
		InventoryType: wowthing.InvOneHand,
	}

	// Shaman (ClassID=7, dual-wield class) with only ONE 295 1H and ONE 282 1H -> 1H watermark is 282 (NOT 295!).
	shaman := wowthing.CharacterProfile{
		ClassID: 7, Gold: 5000,
		EquippedItems: map[int]wowthing.GearItem{wowthing.SlotMainHand: scepter},
		BagItems:      []wowthing.GearItem{headstone},
	}
	hwShaman := ResolveSlotHighWater(shaman)
	if hwShaman[wowthing.RedundancyOnehandWeapon] != 282 {
		t.Fatalf("expected Shaman dual-wield 1H high-water 282 (2nd highest), got %d", hwShaman[wowthing.RedundancyOnehandWeapon])
	}
	candsShaman := CandidateUpgrades(scepter, ModeGoldOnly, rules, hwShaman, shaman)
	if len(candsShaman) != 1 || candsShaman[0].TargetItemLvl != 282 {
		t.Fatalf("expected NO gold-only upgrade for Lumenbloom Scepter on Shaman without a 2nd 295 1H, got %+v", candsShaman)
	}

	// Same Shaman WITH a 295 2H staff -> 2H cross-discount unlocks 1H up to 295!
	shamanWith2H := shaman
	shamanWith2H.BagItems = append([]wowthing.GearItem{headstone}, wowthing.GearItem{
		InstanceID: "bag-2h", Source: "bag", Slot: 2, ItemID: 279999, ItemLevel: 295, InventoryType: wowthing.InvTwoHand,
	})
	hwShaman2H := ResolveSlotHighWater(shamanWith2H)
	if hwShaman2H[wowthing.RedundancyOnehandWeapon] != 295 {
		t.Fatalf("expected 295 2H staff to cross-discount Shaman 1H to 295, got %d", hwShaman2H[wowthing.RedundancyOnehandWeapon])
	}

	// Priest (ClassID=5, non-dual-wield class) with ONE 295 1H and ONE 282 1H -> 1H watermark IS 295!
	priest := shaman
	priest.ClassID = 5
	hwPriest := ResolveSlotHighWater(priest)
	if hwPriest[wowthing.RedundancyOnehandWeapon] != 295 {
		t.Fatalf("expected Priest single-1H high-water 295, got %d", hwPriest[wowthing.RedundancyOnehandWeapon])
	}
}

func TestCatalystEligibilityAndHeroOnlyZeroCrest(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	if rules.CatalystCurrencyID != 3465 {
		t.Fatalf("expected Midnight S2 Catalyst currency ID 3465, got %d", rules.CatalystCurrencyID)
	}
	// Verify all 13 classes x 5 tier slots are mapped.
	for classID := 1; classID <= 13; classID++ {
		for _, slot := range TierSlots {
			def, ok := TierItemForClassAndSlot(classID, slot)
			if !ok || def.ItemID <= 0 || !IsTierSetItem(def.ItemID) {
				t.Fatalf("missing tier item mapping for class=%d slot=%d", classID, slot)
			}
		}
	}

	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}
	champBonuses := []int{12831, 12832, 12833, 12834, 12835, 12836}

	heroHelm := wowthing.GearItem{
		InstanceID: "eq-1", Source: "equipped", Slot: wowthing.SlotHead,
		ItemID: 270378, Name: "Hero Non-Tier Helm", ItemLevel: 305,
		InventoryType: wowthing.InvHead, BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	champChest := wowthing.GearItem{
		InstanceID: "eq-5", Source: "equipped", Slot: wowthing.SlotChest,
		ItemID: 270375, Name: "Champion Non-Tier Chest", ItemLevel: 298,
		InventoryType: wowthing.InvChest, BonusIDs: []int{champBonuses[2]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 973, TrackName: "Champion", CurrentRank: 3, MaxRank: 6,
			BonusID: champBonuses[2], TrackBonusIDs: champBonuses, CurrentSeason: true,
		},
	}
	craftedLegs := wowthing.GearItem{
		InstanceID: "eq-7", Source: "equipped", Slot: wowthing.SlotLegs,
		ItemID: 279001, Name: "Crafted Plate Legs", ItemLevel: 318, CraftedQuality: 5,
		InventoryType: wowthing.InvLegs,
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 5, MaxRank: 6, CurrentSeason: true,
		},
	}
	alreadyTierShoulders := wowthing.GearItem{
		InstanceID: "eq-3", Source: "equipped", Slot: wowthing.SlotShoulders,
		ItemID: 271454, Name: "Raging Pauldrons of the Jade Warlord", ItemLevel: 311,
		InventoryType: wowthing.InvShoulders,
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 3, MaxRank: 6, CurrentSeason: true,
		},
	}

	warrior := wowthing.CharacterProfile{
		ClassID: 1, Gold: 5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			CatalystCurrencyID: {CurrencyID: CatalystCurrencyID, Name: CatalystCurrencyName, Quantity: 2},
			3445:               {CurrencyID: 3445, Name: "Hero Mistcrest", Quantity: 200},
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:      heroHelm,
			wowthing.SlotShoulders: alreadyTierShoulders,
			wowthing.SlotChest:     champChest,
			wowthing.SlotLegs:      craftedLegs,
		},
	}
	hw := ResolveSlotHighWater(warrior)

	// User scenario: Gold-only (0 crests!) + Catalyst Hero or higher.
	catHeroOnly := CatalystOptions{Enabled: true, MinTrack: "Hero"}

	helmCands := CandidateUpgradesWithCatalyst(heroHelm, ModeGoldOnly, rules, hw, warrior, catHeroOnly)
	if len(helmCands) != 2 {
		t.Fatalf("expected 2 helm candidates (uncatalyzed + catalyzed Hero @ 0 crests), got %d: %+v", len(helmCands), helmCands)
	}
	if !helmCands[1].Catalyzed || helmCands[1].EffectiveItemID() != 271456 || helmCands[1].CrestCost != 0 {
		t.Fatalf("expected catalyzed Warrior tier helm 271456 with 0 crest cost, got %+v", helmCands[1])
	}
	has13662 := false
	for _, b := range helmCands[1].TargetBonusIDs {
		if b == CatalystConversionBonusID {
			has13662 = true
		}
	}
	if !has13662 {
		t.Fatalf("expected bonus_id %d on catalyzed item, got %v", CatalystConversionBonusID, helmCands[1].TargetBonusIDs)
	}

	// Champion chest must NOT be catalyzed when MinTrack="Hero".
	chestCands := CandidateUpgradesWithCatalyst(champChest, ModeGoldOnly, rules, hw, warrior, catHeroOnly)
	if len(chestCands) != 1 || chestCands[0].Catalyzed {
		t.Fatalf("expected Champion chest NOT to catalyze under Hero-only setting, got %+v", chestCands)
	}

	// Crafted legs and already-tier shoulders must NEVER be catalyzed.
	if _, ok := CanCatalyzeItem(craftedLegs, 1, rules, catHeroOnly); ok {
		t.Fatal("crafted gear must not be Catalyst-eligible")
	}
	if _, ok := CanCatalyzeItem(alreadyTierShoulders, 1, rules, catHeroOnly); ok {
		t.Fatal("existing tier piece must not be Catalyst-eligible")
	}

	// Slot filter: disabling Head prevents catalyzing Hero helm.
	catNoHead := CatalystOptions{Enabled: true, MinTrack: "Hero", AllowedSlots: []int{wowthing.SlotChest, wowthing.SlotLegs}}
	if _, ok := CanCatalyzeItem(heroHelm, 1, rules, catNoHead); ok {
		t.Fatal("expected Head to be excluded by AllowedSlots")
	}

	// Budget check enforces maxCatalystCharges.
	loadout := map[int]UpgradedItem{
		wowthing.SlotHead: helmCands[1],
	}
	okBudget := CheckLoadoutBudgetWithCatalyst(loadout, ModeGoldOnly, rules, warrior.Gold, warrior.Currencies, 1)
	if !okBudget.Affordable || okBudget.CatalystChargesSpent != 1 || len(okBudget.CatalystSteps) != 1 {
		t.Fatalf("expected affordable budget with 1 catalyst step, got %+v", okBudget)
	}
	overBudget := CheckLoadoutBudgetWithCatalyst(loadout, ModeGoldOnly, rules, warrior.Gold, warrior.Currencies, 0)
	if overBudget.Affordable {
		t.Fatalf("expected budget with 0 allowed charges to reject catalyzed loadout")
	}
}

func TestRegression_UniqueEquippedDuplicateRingsDoNotUnlockDualSlotHighWater(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	vetBonuses := []int{12825, 12826, 12827, 12828, 12829, 12830}

	swiftvine := wowthing.GearItem{
		InstanceID: "eq-12", Source: "equipped", Slot: wowthing.SlotRing2,
		ItemID: 256972, Name: "Evertwisting Swiftvine", ItemLevel: 279,
		InventoryType: wowthing.InvFinger,
		BonusIDs:      []int{vetBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 972, TrackName: "Veteran", CurrentRank: 1, MaxRank: 6,
			BonusID: vetBonuses[0], TrackBonusIDs: vetBonuses, CurrentSeason: true,
		},
	}

	// Carastrasza owns 3 copies of the SAME Unique-Equipped ring (id=275527) at 305/292/292
	// plus Evertwisting Swiftvine (279). Because two copies of 275527 can never be equipped
	// simultaneously, the 2-ring high-water mark is 279 (NOT 292!).
	evoker := wowthing.CharacterProfile{
		ClassID: 13, Gold: 5000,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotRing1: {
				InstanceID: "eq-11", Source: "equipped", Slot: wowthing.SlotRing1,
				ItemID: 275527, Name: "Preyhunter's Ring", ItemLevel: 305,
				InventoryType: wowthing.InvFinger,
			},
			wowthing.SlotRing2: swiftvine,
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-r1", Source: "bag", Slot: 1,
				ItemID: 275527, Name: "Preyhunter's Ring", ItemLevel: 292,
				InventoryType: wowthing.InvFinger,
			},
			{
				InstanceID: "bag-r2", Source: "bag", Slot: 2,
				ItemID: 275527, Name: "Preyhunter's Ring", ItemLevel: 292,
				InventoryType: wowthing.InvFinger,
			},
		},
	}

	hw := ResolveSlotHighWater(evoker)
	if hw[wowthing.RedundancyFinger] != 279 {
		t.Fatalf("expected Finger high-water 279 with 3 duplicate Unique-Equipped rings, got %d", hw[wowthing.RedundancyFinger])
	}
	cands := CandidateUpgrades(swiftvine, ModeGoldOnly, rules, hw, evoker)
	if len(cands) != 1 || cands[0].TargetItemLvl != 279 {
		t.Fatalf("expected NO gold-only upgrade for Evertwisting Swiftvine, got %+v", cands)
	}

	// Conversely, two identical CRAFTED rings (CraftedQuality > 0) CAN be worn simultaneously -> unlocks 292!
	evokerCrafted := evoker
	evokerCrafted.BagItems = []wowthing.GearItem{
		{
			InstanceID: "bag-cr1", Source: "bag", Slot: 1,
			ItemID: 299001, Name: "Crafted Signet", ItemLevel: 292, CraftedQuality: 5,
			InventoryType: wowthing.InvFinger,
		},
		{
			InstanceID: "bag-cr2", Source: "bag", Slot: 2,
			ItemID: 299001, Name: "Crafted Signet", ItemLevel: 292, CraftedQuality: 5,
			InventoryType: wowthing.InvFinger,
		},
	}
	hwCrafted := ResolveSlotHighWater(evokerCrafted)
	if hwCrafted[wowthing.RedundancyFinger] != 292 {
		t.Fatalf("expected Finger high-water 292 with two crafted rings, got %d", hwCrafted[wowthing.RedundancyFinger])
	}

	// Duplicate trinkets (same ItemID) also cannot unlock the 2-trinket high-water mark.
	evokerTrinkets := wowthing.CharacterProfile{
		ClassID: 13, Gold: 5000,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotTrinket1: {InstanceID: "eq-13", Source: "equipped", Slot: wowthing.SlotTrinket1, ItemID: 274493, ItemLevel: 305, InventoryType: wowthing.InvTrinket},
			wowthing.SlotTrinket2: {InstanceID: "eq-14", Source: "equipped", Slot: wowthing.SlotTrinket2, ItemID: 251783, ItemLevel: 279, InventoryType: wowthing.InvTrinket},
		},
		BagItems: []wowthing.GearItem{
			{InstanceID: "bag-t1", Source: "bag", Slot: 1, ItemID: 274493, ItemLevel: 305, InventoryType: wowthing.InvTrinket},
		},
	}
	hwTrinkets := ResolveSlotHighWater(evokerTrinkets)
	if hwTrinkets[wowthing.RedundancyTrinket] != 279 {
		t.Fatalf("expected Trinket high-water 279 with duplicate trinket ItemID, got %d", hwTrinkets[wowthing.RedundancyTrinket])
	}
}

func TestCandidateUpgrades_AllCurrencyPrunesIndividuallyUnaffordableCrestRanks(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	heroHelm := makeHeroItem("eq-1", wowthing.SlotHead, wowthing.InvHead, 1, 305)

	// 30 Champion crests -> converts to 10 Hero crests (30->10); + 30 direct Hero = 40 max Hero crests (2 ranks).
	char := wowthing.CharacterProfile{
		Gold: 10000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 30}, // Champion -> +10 Hero
			3445: {CurrencyID: 3445, Quantity: 30}, // Hero -> 40 total
		},
	}
	if got := MaxAffordableCrestsForTrack(974, rules, char.Currencies); got != 40 {
		t.Fatalf("expected unrestricted MaxAffordableCrestsForTrack(Hero)=40, got %d", got)
	}

	// Without all slots >= 308 (character has NOT outgrown Champion), Champion -> Hero up-conversion
	// is locked at Vaskarn, so only direct 30 Hero crests (1 rank, 20 crests) are available.
	candsLocked := CandidateUpgrades(heroHelm, ModeAllCurrency, rules, map[int]int{}, char)
	if len(candsLocked) != 2 || candsLocked[1].TargetRank != 2 || candsLocked[1].CrestCost != 20 {
		t.Fatalf("expected locked Champion->Hero up-conversion to emit only ranks 1..2 (20 direct Hero crests), got %+v", candsLocked)
	}

	// Once all equippable gear slots on this character are >= 308 (Champion cap), 30 Champion -> 10 Hero
	// unlocks (+ 30 direct Hero = 40 Hero crests -> 2 paid ranks, 40 crests; ranks 5..6 pruned).
	hwOutgrewChamp := map[int]int{
		wowthing.RedundancyHead:     308,
		wowthing.RedundancyNeck:     308,
		wowthing.RedundancyShoulder: 308,
		wowthing.RedundancyChest:    308,
		wowthing.RedundancyWaist:    308,
		wowthing.RedundancyLegs:     308,
		wowthing.RedundancyFeet:     308,
		wowthing.RedundancyWrist:    308,
		wowthing.RedundancyHand:     308,
		wowthing.RedundancyCloak:    308,
		wowthing.RedundancyFinger:   308,
		wowthing.RedundancyTrinket:  308,
		wowthing.RedundancyTwohand:  308,
	}
	// Keep Head watermark at 305 in a separate check? No, with Head at 308 rank 2 (308) is 0-crest
	// and rank 3 (311) is 20 crests, rank 4 (314) is 40 crests (4 variants: ranks 1..4)!
	cands := CandidateUpgrades(heroHelm, ModeAllCurrency, rules, hwOutgrewChamp, char)
	// Base (rank 1) + rank 2 (0 crests, Head HW=308) + rank 3 (20 crests) + rank 4 (40 crests) = 4 variants; ranks 5..6 pruned.
	if len(cands) != 4 {
		t.Fatalf("expected 4 affordable Hero variants (ranks 1..4) with Champion->Hero unlocked, got %d: %+v", len(cands), cands)
	}
	if cands[len(cands)-1].TargetRank != 4 || cands[len(cands)-1].CrestCost != 40 {
		t.Fatalf("expected max emitted rank 4 at 40 crests, got %+v", cands[len(cands)-1])
	}

	// Zero crests anywhere -> only base un-upgraded variant emitted.
	charNoCrests := wowthing.CharacterProfile{Gold: 10000}
	candsNone := CandidateUpgrades(heroHelm, ModeAllCurrency, rules, map[int]int{}, charNoCrests)
	if len(candsNone) != 1 || candsNone[0].CrestCost != 0 {
		t.Fatalf("expected only base 0-crest variant when char has 0 crests, got %+v", candsNone)
	}
}

func TestAllCurrency_HighWaterBootstrappingViaLowerTrackFodder(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}

	makeTrinket := func(inst, src string, slot, itemID, trackID int, trackName string, bonuses []int, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          trackName + "-" + inst,
			ItemLevel:     ilvl,
			InventoryType: wowthing.InvTrinket,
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

	// 1. Dual-slot trinket bootstrap: Trinket1 is Hero 1/6 (305), Trinket2 is Hero 6/6 (321),
	// bag has a random Champion 5/6 (305) trinket. With 0 Hero crests and 20 Champion crests,
	// upgrading the bag Champion trinket to 6/6 (308) unlocks Hero 1/6 -> 2/6 (308) for 0 Hero crests!
	heroT1 := makeTrinket("eq-13", "equipped", wowthing.SlotTrinket1, 265657, 974, "Hero", heroBonuses, 1, 305)
	heroT2 := makeTrinket("eq-14", "equipped", wowthing.SlotTrinket2, 274496, 974, "Hero", heroBonuses, 6, 321)
	champBag := makeTrinket("bag-t-champ", "bag", 1, 279999, 973, "Champion", champBonuses, 5, 305)

	char := wowthing.CharacterProfile{
		ClassID: 4,
		Gold:    5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 20}, // Champion only, 0 Hero!
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotTrinket1: heroT1,
			wowthing.SlotTrinket2: heroT2,
		},
		BagItems: []wowthing.GearItem{champBag},
	}
	hw := ResolveSlotHighWater(char)
	if hw[wowthing.RedundancyTrinket] != 305 {
		t.Fatalf("expected Trinket high-water 305 before bootstrap, got %d", hw[wowthing.RedundancyTrinket])
	}

	cands := CandidateUpgrades(heroT1, ModeAllCurrency, rules, hw, char)
	var boot308 *UpgradedItem
	for i := range cands {
		if cands[i].TargetItemLvl == 308 && cands[i].HasBootstrap() {
			boot308 = &cands[i]
			break
		}
	}
	if boot308 == nil {
		t.Fatalf("expected bootstrapped Hero 308 trinket candidate using Champion bag fodder, got %+v", cands)
	}
	if boot308.CrestCost != 0 || len(boot308.BootstrapSteps) != 1 || boot308.BootstrapSteps[0].CrestCost != 20 || !boot308.BootstrapSteps[0].IsBootstrap {
		t.Fatalf("unexpected bootstrapped candidate details: %+v", *boot308)
	}

	budget := CheckLoadoutBudget(map[int]UpgradedItem{
		wowthing.SlotTrinket1: *boot308,
		wowthing.SlotTrinket2: {BaseItem: heroT2, TargetRank: 6, TargetItemLvl: 321},
	}, ModeAllCurrency, rules, char.Gold, char.Currencies)
	if !budget.Affordable || budget.CrestsSpent[3444] != 20 || budget.CrestsSpent[3445] != 0 || budget.TotalGoldCost != 70 {
		t.Fatalf("unexpected bootstrap budget: %+v", budget)
	}
	if len(budget.Steps) != 2 || !budget.Steps[0].IsBootstrap || budget.Steps[0].InstanceID != "bag-t-champ" || budget.Steps[1].InstanceID != "eq-13" {
		t.Fatalf("expected bootstrap fodder step ordered before Hero upgrade step, got %+v", budget.Steps)
	}

	// 2. Unique-Equipped guard: if Champion bag trinket has the SAME ItemID as the 321 Trinket2,
	// it cannot count as a second distinct >= 308 trinket, so no bootstrap is allowed!
	dupBag := makeTrinket("bag-t-dup", "bag", 1, heroT2.ItemID, 973, "Champion", champBonuses, 5, 305)
	charDup := char
	charDup.BagItems = []wowthing.GearItem{dupBag}
	candsDup := CandidateUpgrades(heroT1, ModeAllCurrency, rules, hw, charDup)
	for _, c := range candsDup {
		if c.HasBootstrap() {
			t.Fatalf("duplicate Unique-Equipped trinket ItemID must not unlock dual-slot bootstrap: %+v", c)
		}
	}

	// 3. Dual-slot with 0 items >= 308 requires 2 distinct fodder trinkets, and deduplicates cost
	// when BOTH Hero trinkets in the loadout benefit from the same 2 fodder upgrades!
	heroT2Low := makeTrinket("eq-14", "equipped", wowthing.SlotTrinket2, 274496, 974, "Hero", heroBonuses, 1, 305)
	champBag2 := makeTrinket("bag-t-champ2", "bag", 2, 279998, 973, "Champion", champBonuses, 5, 305)
	charDual := wowthing.CharacterProfile{
		ClassID: 4,
		Gold:    5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 40}, // 20 + 20 Champion for two fodder trinkets
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotTrinket1: heroT1,
			wowthing.SlotTrinket2: heroT2Low,
		},
		BagItems: []wowthing.GearItem{champBag, champBag2},
	}
	hwDual := ResolveSlotHighWater(charDual)
	c1 := CandidateUpgrades(heroT1, ModeAllCurrency, rules, hwDual, charDual)
	c2 := CandidateUpgrades(heroT2Low, ModeAllCurrency, rules, hwDual, charDual)
	var b1, b2 *UpgradedItem
	for i := range c1 {
		if c1[i].TargetItemLvl == 308 && c1[i].HasBootstrap() {
			b1 = &c1[i]
		}
	}
	for i := range c2 {
		if c2[i].TargetItemLvl == 308 && c2[i].HasBootstrap() {
			b2 = &c2[i]
		}
	}
	if b1 == nil || b2 == nil || len(b1.BootstrapSteps) != 2 {
		t.Fatalf("expected 2-fodder bootstrap for both Hero trinkets, got b1=%+v b2=%+v", b1, b2)
	}
	dualBudget := CheckLoadoutBudget(map[int]UpgradedItem{
		wowthing.SlotTrinket1: *b1,
		wowthing.SlotTrinket2: *b2,
	}, ModeAllCurrency, rules, charDual.Gold, charDual.Currencies)
	if !dualBudget.Affordable || dualBudget.CrestsSpent[3444] != 40 {
		t.Fatalf("expected deduplicated 40 Champion crests for 2-fodder dual trinket bootstrap, got %+v", dualBudget)
	}

	// 4. Single-slot Champion 1/6 (292) bag helm alongside Hero 1/6 (305) equipped helm:
	// Because Head high-water is already 305, 292->305 is 0 crests (gold-only) and 305->308 costs
	// only 20 Champion crests (< 90 vendor cost), so it DOES bootstrap cleanly!
	heroHelm := makeHeroItem("eq-1", wowthing.SlotHead, wowthing.InvHead, 1, 305)
	champHelm1 := makeChampionItem("bag-h-1", 1, wowthing.InvHead, 1, 292)
	charHeadBoot := wowthing.CharacterProfile{
		ClassID: 1,
		Gold:    5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 20},
		},
		EquippedItems: map[int]wowthing.GearItem{wowthing.SlotHead: heroHelm},
		BagItems:      []wowthing.GearItem{champHelm1},
	}
	foundHeadBoot := false
	for _, c := range CandidateUpgrades(heroHelm, ModeAllCurrency, rules, ResolveSlotHighWater(charHeadBoot), charHeadBoot) {
		if c.TargetItemLvl == 308 && c.HasBootstrap() && len(c.BootstrapSteps) == 1 && c.BootstrapSteps[0].CrestCost == 20 {
			foundHeadBoot = true
		}
	}
	if !foundHeadBoot {
		t.Fatalf("expected Champion 1/6 bag helm to bootstrap Hero 1/6 helm for 20 Champion crests (292->305 is gold-only)")
	}

	// 5. Vendor-cost guard: when dual-slot Trinket high-water is low (282) and bags only have two
	// Champion 1/6 (292) trinkets, upgrading both 292->308 costs 200 Champion crests (>= 90 vendor cost),
	// so bootstrapping must NOT be emitted when 45->15 vendor conversion is cheaper!
	vetBonuses := []int{12825, 12826, 12827, 12828, 12829, 12830}
	vetT2 := makeTrinket("eq-14", "equipped", wowthing.SlotTrinket2, 274496, 972, "Veteran", vetBonuses, 2, 282)
	champLow1 := makeTrinket("bag-t-l1", "bag", 1, 279991, 973, "Champion", champBonuses, 1, 292)
	champLow2 := makeTrinket("bag-t-l2", "bag", 2, 279992, 973, "Champion", champBonuses, 1, 292)
	charExpensive := wowthing.CharacterProfile{
		ClassID: 4,
		Gold:    5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 220},
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotTrinket1: heroT1,
			wowthing.SlotTrinket2: vetT2,
		},
		BagItems: []wowthing.GearItem{champLow1, champLow2},
	}
	for _, c := range CandidateUpgrades(heroT1, ModeAllCurrency, rules, ResolveSlotHighWater(charExpensive), charExpensive) {
		if c.HasBootstrap() {
			t.Fatalf("expected 200-crest dual Champion 1/6 fodder to be skipped because 45->15 vendor conversion (90) is cheaper: %+v", c)
		}
	}
}

func TestAccountWideWarbandDiscount_MidnightS2AchievementsAndRuleMigration(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()

	// Verify all 5 Midnight S2 tracks have their live achievement IDs configured.
	wantAchieves := map[int]int{
		971: 62410, // Adventurer of the Mist
		972: 62411, // Veteran of the Mist
		973: 62412, // Champion of the Mist
		974: 62414, // Hero of the Mist
		978: 62416, // Myth of the Mist
	}
	for trackID, achID := range wantAchieves {
		tr, ok := rules.TrackByID(trackID)
		if !ok || len(tr.WarbandAchieveIDs) == 0 || tr.WarbandAchieveIDs[0] != achID {
			t.Fatalf("expected track %d to have WarbandAchieveIDs[%d], got %+v", trackID, achID, tr)
		}
	}

	// Freshly leveled alt with 279 gear gets 50% Champion & Hero discount via account achievements 62412 / 62414.
	alt := wowthing.CharacterProfile{
		ClassID: 4,
		Gold:    5000,
		CompletedAchieves: map[int]int64{
			62412: 1796000000, // Champion of the Mist
			62414: 1796000001, // Hero of the Mist
		},
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 20},
			3445: {CurrencyID: 3445, Quantity: 20},
		},
	}
	heroHelm := makeHeroItem("eq-1", wowthing.SlotHead, wowthing.InvHead, 1, 305)
	cands := CandidateUpgrades(heroHelm, ModeAllCurrency, rules, map[int]int{}, alt)
	// With 50% Warband discount (10 Hero/rank), 20 Hero crests reaches rank 3 (311) instead of rank 2 (308).
	if len(cands) != 3 || cands[2].TargetRank != 3 || cands[2].CrestCost != 20 || !cands[2].WarbandDisc {
		t.Fatalf("expected alt with Hero of the Mist (62414) to get 50%% Hero discount (10/rank), got %+v", cands)
	}

	// Verify weapon-slot fallback check: armor >= 295 with dual-wield weapon high-water 282 does NOT
	// falsely trigger Veteran discount without achievement 62411.
	vetTrack, _ := rules.TrackByID(972)
	hwLowWeapon := map[int]int{
		wowthing.RedundancyHead:          305,
		wowthing.RedundancyNeck:          305,
		wowthing.RedundancyShoulder:      305,
		wowthing.RedundancyChest:         305,
		wowthing.RedundancyWaist:         305,
		wowthing.RedundancyLegs:          305,
		wowthing.RedundancyFeet:          305,
		wowthing.RedundancyWrist:         305,
		wowthing.RedundancyHand:          305,
		wowthing.RedundancyCloak:         305,
		wowthing.RedundancyFinger:        305,
		wowthing.RedundancyTrinket:       305,
		wowthing.RedundancyOnehandWeapon: 282,
	}
	if HasWarbandDiscount(wowthing.CharacterProfile{ClassID: 4}, vetTrack, hwLowWeapon) {
		t.Fatalf("expected weapon watermark 282 < 295 to block Veteran fallback discount without achievement 62411")
	}
}

func TestTryTwoHandBootstrapPair_ProtWarriorHero2HSavesHalfHeroCrests(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}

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

	hero1H := makeGear("eq-16", "equipped", wowthing.SlotMainHand, wowthing.InvOneHand, 2, 7, 260101, 974, "Hero", heroBonuses, 1, 305)
	heroShield := makeGear("eq-17", "equipped", wowthing.SlotOffHand, wowthing.InvOffHand, 4, 6, 260102, 974, "Hero", heroBonuses, 1, 305)
	hero2HBag := makeGear("bag-2h", "bag", 1, wowthing.InvTwoHand, 2, 8, 260103, 974, "Hero", heroBonuses, 1, 305)

	// Prot Warrior with ONLY 100 Hero crests: direct 1H (100) + Shield (100) = 200 (unaffordable!),
	// but upgrading bag Hero 2H 305->321 first costs 100 Hero crests and makes BOTH 1H and Shield 0 Hero crests!
	protWar := wowthing.CharacterProfile{
		ClassID: 1, // Warrior
		Gold:    5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3445: {CurrencyID: 3445, Quantity: 100},
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotMainHand: hero1H,
			wowthing.SlotOffHand:  heroShield,
		},
		BagItems: []wowthing.GearItem{hero2HBag},
	}
	hw := ResolveSlotHighWater(protWar)
	mhCands := CandidateUpgrades(hero1H, ModeAllCurrency, rules, hw, protWar)
	ohCands := CandidateUpgrades(heroShield, ModeAllCurrency, rules, hw, protWar)
	mh321 := mhCands[len(mhCands)-1]
	oh321 := ohCands[len(ohCands)-1]

	bootMH, bootOH, ok := TryTwoHandBootstrapPair(protWar, mh321, oh321, ModeAllCurrency, rules, hw)
	if !ok {
		t.Fatalf("expected Prot Warrior Hero 2H bootstrap to succeed for 1H+Shield 321")
	}
	if bootMH.CrestCost != 0 || bootOH.CrestCost != 0 || len(bootMH.BootstrapSteps) != 1 || bootMH.BootstrapSteps[0].CrestCost != 100 {
		t.Fatalf("expected 100 Hero crests on bag 2H + 0 on 1H/Shield, got bootMH=%+v bootOH=%+v", bootMH, bootOH)
	}
	budget := CheckLoadoutBudget(map[int]UpgradedItem{
		wowthing.SlotMainHand: bootMH,
		wowthing.SlotOffHand:  bootOH,
	}, ModeAllCurrency, rules, protWar.Gold, protWar.Currencies)
	if !budget.Affordable || budget.CrestsSpent[3445] != 100 || budget.TotalGoldCost != 600 {
		t.Fatalf("expected 100 Hero crests + 600g total via 2H trick, got %+v", budget)
	}
	if len(budget.Steps) != 3 || !budget.Steps[0].IsBootstrap || budget.Steps[0].InstanceID != "bag-2h" {
		t.Fatalf("expected 2H bootstrap step listed first in shopping list, got %+v", budget.Steps)
	}

	// Only upgrading 1H (Shield stays at 305) saves 0 crests -> must NOT trigger 2H bootstrap.
	if _, _, ok := TryTwoHandBootstrapPair(protWar, mh321, ohCands[0], ModeAllCurrency, rules, hw); ok {
		t.Fatalf("expected no 2H bootstrap when only 1 weapon is upgraded (0 crests saved)")
	}

	// Rogue (ClassID 4) cannot equip 2H weapons -> must NOT use a bag 2H sword.
	rogue := protWar
	rogue.ClassID = 4
	if _, _, ok := TryTwoHandBootstrapPair(rogue, mh321, oh321, ModeAllCurrency, rules, hw); ok {
		t.Fatalf("expected Rogue (cannot equip 2H) to never use bag 2H bootstrap")
	}

	// Lower-track Champion 5/6 (305) 2H saves 40 Hero crests (20 on 1H + 20 on Shield) for only 20 Champion crests!
	champ2HBag := makeGear("bag-champ-2h", "bag", 2, wowthing.InvTwoHand, 2, 8, 260104, 973, "Champion", champBonuses, 5, 305)
	protChamp := protWar
	protChamp.Currencies = map[int]wowthing.CurrencyBalance{
		3444: {CurrencyID: 3444, Quantity: 20},
		3445: {CurrencyID: 3445, Quantity: 200},
	}
	protChamp.BagItems = []wowthing.GearItem{champ2HBag}
	mh308 := mhCands[1]
	oh308 := ohCands[1]
	bMH2, bOH2, ok2 := TryTwoHandBootstrapPair(protChamp, mh308, oh308, ModeAllCurrency, rules, hw)
	if !ok2 || bMH2.CrestCost != 0 || bOH2.CrestCost != 0 || bMH2.BootstrapSteps[0].CrestCurrency != 3444 || bMH2.BootstrapSteps[0].CrestCost != 20 {
		t.Fatalf("expected Champion 2H (20 Champ crests) to unlock Hero 308 on both 1H and Shield, got ok=%v mh=%+v oh=%+v", ok2, bMH2, bOH2)
	}
}

func TestTierAppearanceOptionsAndPlan(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	mythBonuses := []int{12849, 12850, 12851, 12852, 12853, 12854}

	// Sanitize defaults to ["Hero"] and orders/deduplicates tracks canonically.
	defOpts := (TierAppearanceOptions{Enabled: true}).Sanitize()
	if len(defOpts.Tracks) != 1 || defOpts.Tracks[0] != "Hero" {
		t.Fatalf("expected default track [Hero], got %+v", defOpts.Tracks)
	}
	multiOpts := (TierAppearanceOptions{Enabled: true, Tracks: []string{"myth", "hero", "CHAMPION", "hero", "bogus"}}).Sanitize()
	if len(multiOpts.Tracks) != 3 || multiOpts.Tracks[0] != "Champion" || multiOpts.Tracks[1] != "Hero" || multiOpts.Tracks[2] != "Myth" {
		t.Fatalf("expected canonical [Champion Hero Myth], got %+v", multiOpts.Tracks)
	}

	makeArmor := func(slot, inv, trackID int, trackName string, bonuses []int, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    "eq-" + trackName + "-" + string(rune('a'+slot)),
			Source:        "equipped",
			Slot:          slot,
			ItemID:        270000 + slot,
			Name:          trackName + " Piece",
			ItemLevel:     ilvl,
			InventoryType: inv,
			ClassID:       4,
			SubclassID:    2,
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

	slotToInv := map[int]int{
		wowthing.SlotHead:      wowthing.InvHead,
		wowthing.SlotShoulders: wowthing.InvShoulders,
		wowthing.SlotBack:      wowthing.InvBack,
		wowthing.SlotChest:     wowthing.InvChest,
		wowthing.SlotWrist:     wowthing.InvWrist,
		wowthing.SlotHands:     wowthing.InvHands,
		wowthing.SlotWaist:     wowthing.InvWaist,
		wowthing.SlotLegs:      wowthing.InvLegs,
		wowthing.SlotFeet:      wowthing.InvFeet,
	}

	// Build a character with 7 Hero 6/6 slots, 1 Myth 1/6 slot (Belt), and 1 Champion 6/6 slot (Feet).
	char := wowthing.CharacterProfile{
		ClassID:       12,
		EquippedItems: make(map[int]wowthing.GearItem),
	}
	for slot, inv := range slotToInv {
		switch slot {
		case wowthing.SlotWaist:
			char.EquippedItems[slot] = makeArmor(slot, inv, 978, "Myth", mythBonuses, 1, 318)
		case wowthing.SlotFeet:
			char.EquippedItems[slot] = makeArmor(slot, inv, 973, "Champion", champBonuses, 6, 308)
		default:
			char.EquippedItems[slot] = makeArmor(slot, inv, 974, "Hero", heroBonuses, 6, 321)
		}
	}
	// Crafted Hero-ilvl item and Hero weapon must NEVER be treated as tier-appearance targets.
	craftedWrist := makeArmor(wowthing.SlotWrist, wowthing.InvWrist, 974, "Hero", heroBonuses, 1, 305)
	craftedWrist.CraftedQuality = 5
	heroWeapon := makeArmor(wowthing.SlotMainHand, wowthing.InvOneHand, 974, "Hero", heroBonuses, 1, 305)
	heroWeapon.ClassID = 2

	hw := ResolveSlotHighWater(char)
	plan := BuildTierAppearancePlan(char, ModeAllCurrency, rules, hw, nil, TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}}, nil)
	if !plan.Active || plan.CanEverSatisfyAll || !plan.UnsatisfiedSlots[wowthing.SlotFeet] || len(plan.UnsatisfiedSlots) != 1 {
		t.Fatalf("expected only Feet unsatisfied and CanEverSatisfyAll=false (no Hero/Myth Feet owned), got %+v", plan)
	}
	if !plan.SlotSatisfiedBase[wowthing.SlotWaist] {
		t.Fatalf("expected Myth 1/6 Belt to satisfy Hero tier appearance requirement")
	}
	if plan.IsTargetItem(craftedWrist, rules) {
		t.Fatalf("expected crafted armor not to be a tier-appearance target")
	}
	if plan.IsTargetItem(heroWeapon, rules) {
		t.Fatalf("expected weapon not to be a tier-appearance target")
	}

	// Give the character a Hero 4/6 Feet -> now all 9 armor slots can reach Hero 6/6!
	char.EquippedItems[wowthing.SlotFeet] = makeArmor(wowthing.SlotFeet, wowthing.InvFeet, 974, "Hero", heroBonuses, 4, 315)
	hw2 := ResolveSlotHighWater(char)
	plan2 := BuildTierAppearancePlan(char, ModeAllCurrency, rules, hw2, nil, TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}}, nil)
	if !plan2.Active || !plan2.CanEverSatisfyAll || !plan2.UnsatisfiedSlots[wowthing.SlotFeet] || len(plan2.UnsatisfiedSlots) != 1 {
		t.Fatalf("expected CanEverSatisfyAll=true with only Feet unsatisfied, got %+v", plan2)
	}
	if !plan2.IsTargetItem(char.EquippedItems[wowthing.SlotFeet], rules) {
		t.Fatalf("expected Hero 4/6 Feet to be a tier-appearance target")
	}

	// Non-all-currency mode disables the plan automatically.
	goldPlan := BuildTierAppearancePlan(char, ModeGoldOnly, rules, hw2, nil, TierAppearanceOptions{Enabled: true}, nil)
	if goldPlan.Active {
		t.Fatalf("expected TierAppearancePlan inactive outside ModeAllCurrency")
	}

	// Verify all 13 classes x 9 armor slots (117 items) resolve cleanly in CatalystItemForClassAndSlot,
	// while IsTierSetItem stays strictly scoped to the 5 set-bonus slots.
	for classID := 1; classID <= 13; classID++ {
		for _, slot := range TierAppearanceSlots {
			def, ok := CatalystItemForClassAndSlot(classID, slot)
			if !ok || def.ItemID <= 0 || !IsCatalystResultItem(def.ItemID) {
				t.Fatalf("missing Catalyst appearance item for class=%d slot=%d", classID, slot)
			}
			if IsTierSlot(slot) && !IsTierSetItem(def.ItemID) {
				t.Fatalf("expected tier slot %d item %d to be IsTierSetItem", slot, def.ItemID)
			}
			if !IsTierSlot(slot) && IsTierSetItem(def.ItemID) {
				t.Fatalf("expected non-set slot %d item %d NOT to count toward IsTierSetItem", slot, def.ItemID)
			}
		}
	}

	// ApplyAppearanceCatalyst must be strictly secondary to 4-piece class tier bonus.
	druidChar := wowthing.CharacterProfile{
		ClassID: 11, // Druid
		Gold:    5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			CatalystCurrencyID: {CurrencyID: CatalystCurrencyID, Quantity: 4},
		},
	}
	makeUp := func(slot, inv, itemID int, name string, rank, ilvl int, catalyzed bool, catID int, catName string) UpgradedItem {
		return UpgradedItem{
			BaseItem: wowthing.GearItem{
				InstanceID: fmt.Sprintf("u-%d", slot), Source: "equipped", Slot: slot,
				ItemID: itemID, Name: name, ItemLevel: 305, InventoryType: inv,
				ClassID: 4, SubclassID: 2, BonusIDs: []int{heroBonuses[0]},
				Upgrade: &wowthing.UpgradeInfo{
					TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
					BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
				},
			},
			TargetRank:        rank,
			TargetItemLvl:     ilvl,
			TargetBonusIDs:    []int{heroBonuses[rank-1]},
			Catalyzed:         catalyzed,
			CatalyzedItemID:   catID,
			CatalyzedItemName: catName,
		}
	}

	catOpts := CatalystOptions{Enabled: true, MinTrack: "Hero", MaxCharges: 4}
	appOpts := TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}, CatalyzeForAppearances: true}

	// Only 2-piece active -> must NOT spend charges on Back/Wrist/Waist/Feet.
	loadout2pc := map[int]UpgradedItem{
		wowthing.SlotHead:  makeUp(wowthing.SlotHead, wowthing.InvHead, 271528, "Druid Head", 6, 321, false, 0, ""),
		wowthing.SlotHands: makeUp(wowthing.SlotHands, wowthing.InvHands, 271529, "Druid Hands", 6, 321, false, 0, ""),
		wowthing.SlotBack:  makeUp(wowthing.SlotBack, wowthing.InvBack, 275525, "Prey Cloak", 6, 321, false, 0, ""),
		wowthing.SlotWrist: makeUp(wowthing.SlotWrist, wowthing.InvWrist, 275512, "Prey Wrists", 6, 321, false, 0, ""),
	}
	if _, _, changed := ApplyAppearanceCatalyst(druidChar, loadout2pc, ModeAllCurrency, rules, catOpts, appOpts); changed {
		t.Fatalf("expected ApplyAppearanceCatalyst to skip when loadout has < 4pc tier bonus")
	}

	// 4-piece active (2 dropped + 2 catalyzed = 2 charges left): should convert maxed 6/6 Back + Wrist first
	// (ahead of 4/6 Waist) and skip already-catalyzed Feet (271530).
	loadout4pc := map[int]UpgradedItem{
		wowthing.SlotHead:      makeUp(wowthing.SlotHead, wowthing.InvHead, 271528, "Druid Head", 6, 321, false, 0, ""),
		wowthing.SlotHands:     makeUp(wowthing.SlotHands, wowthing.InvHands, 271529, "Druid Hands", 6, 321, false, 0, ""),
		wowthing.SlotShoulders: makeUp(wowthing.SlotShoulders, wowthing.InvShoulders, 272244, "Mist Shoulders", 6, 321, true, 271526, "Enigmatic Dreamwatcher's Plumage"),
		wowthing.SlotChest:     makeUp(wowthing.SlotChest, wowthing.InvChest, 275516, "Prey Chest", 6, 321, true, 271531, "Enigmatic Dreamwatcher's Lunar Raiment"),
		wowthing.SlotBack:      makeUp(wowthing.SlotBack, wowthing.InvBack, 275525, "Prey Cloak", 6, 321, false, 0, ""),
		wowthing.SlotWrist:     makeUp(wowthing.SlotWrist, wowthing.InvWrist, 275512, "Prey Wrists", 6, 321, false, 0, ""),
		wowthing.SlotWaist:     makeUp(wowthing.SlotWaist, wowthing.InvWaist, 272245, "Mist Belt", 4, 315, false, 0, ""),
		wowthing.SlotFeet:      makeUp(wowthing.SlotFeet, wowthing.InvFeet, 271530, "Enigmatic Dreamwatcher's Sandals", 6, 321, false, 0, ""),
	}
	updated, budget, changed := ApplyAppearanceCatalyst(druidChar, loadout4pc, ModeAllCurrency, rules, catOpts, appOpts)
	if !changed {
		t.Fatalf("expected ApplyAppearanceCatalyst to spend remaining 2 charges after 4pc is complete")
	}
	if budget.CatalystChargesSpent != 4 {
		t.Fatalf("expected 4 total Catalyst charges spent (2 for 4pc + 2 for appearances), got %d", budget.CatalystChargesSpent)
	}
	if !updated[wowthing.SlotBack].Catalyzed || updated[wowthing.SlotBack].EffectiveItemID() != 271523 {
		t.Fatalf("expected Back catalyzed into Druid Cloak 271523, got %+v", updated[wowthing.SlotBack])
	}
	if !updated[wowthing.SlotWrist].Catalyzed || updated[wowthing.SlotWrist].EffectiveItemID() != 271524 {
		t.Fatalf("expected Wrist catalyzed into Druid Wraps 271524, got %+v", updated[wowthing.SlotWrist])
	}
	if updated[wowthing.SlotWaist].Catalyzed {
		t.Fatalf("expected 4/6 Waist left uncatalyzed after 2 leftover charges went to 6/6 Back & Wrist")
	}
	if updated[wowthing.SlotFeet].Catalyzed {
		t.Fatalf("expected already-catalyzed Feet (271530) not to be catalyzed again")
	}
	appStepCount := 0
	for _, cs := range budget.CatalystSteps {
		if cs.ForAppearance {
			appStepCount++
		}
	}
	if appStepCount != 2 {
		t.Fatalf("expected exactly 2 CatalystSteps tagged ForAppearance=true, got %d (%+v)", appStepCount, budget.CatalystSteps)
	}

	// Slot-level appearance bootstrap:
	// 1. Equipped Champion+Socket belt (292) + bag Hero belt (305) with Warband discounts:
	//    Must emit BOTH 50 Hero (direct) + 0 Champ AND 10 Champ (equipped Champion->308) + 40 Hero (bag Hero->321)!
	warbandAchieves := map[int]int64{62412: 1, 62414: 1}
	champBelt := wowthing.GearItem{
		InstanceID: "eq-6", Source: "equipped", Slot: wowthing.SlotWaist,
		ItemID: 275513, Name: "Preyhunter's Sleek Belt", ItemLevel: 292, InventoryType: wowthing.InvWaist,
		ClassID: 4, SubclassID: 2, BonusIDs: []int{champBonuses[0], 13695},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 973, TrackName: "Champion", CurrentRank: 1, MaxRank: 6,
			BonusID: champBonuses[0], TrackBonusIDs: champBonuses, CurrentSeason: true,
		},
	}
	bagHeroBelt := wowthing.GearItem{
		InstanceID: "bag-hero-waist", Source: "bag", Slot: 1,
		ItemID: 272245, Name: "Miststalker's Cinch", ItemLevel: 305, InventoryType: wowthing.InvWaist,
		ClassID: 4, SubclassID: 2, BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	beltChar := wowthing.CharacterProfile{
		ClassID:           11,
		Gold:              5000,
		CompletedAchieves: warbandAchieves,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444:               {CurrencyID: 3444, Quantity: 20},
			3445:               {CurrencyID: 3445, Quantity: 100},
			CatalystCurrencyID: {CurrencyID: CatalystCurrencyID, Quantity: 5},
		},
		EquippedItems: map[int]wowthing.GearItem{wowthing.SlotWaist: champBelt},
		BagItems:      []wowthing.GearItem{bagHeroBelt},
	}
	beltHW := ResolveSlotHighWater(beltChar)
	beltPlan := BuildTierAppearancePlan(beltChar, ModeAllCurrency, rules, beltHW, nil, appOpts, nil)
	beltBootCands := TierAppearanceSlotBootstrapVariants(beltChar, champBelt, rules, beltHW, nil, beltPlan, nil)
	if len(beltBootCands) != 2 {
		t.Fatalf("expected 2 slot-appearance bootstrap variants (direct 50 Hero + Champ-first 10C+40H), got %d: %+v", len(beltBootCands), beltBootCands)
	}
	var champFirst *UpgradedItem
	for i := range beltBootCands {
		u := &beltBootCands[i]
		if u.TargetItemLvl == 308 && u.CrestCost == 10 && len(u.BootstrapSteps) == 1 && u.BootstrapSteps[0].IsAppearance && u.BootstrapSteps[0].CrestCost == 40 {
			champFirst = u
		}
	}
	if champFirst == nil {
		t.Fatalf("expected Champion-first 308 (10 Champ) + bag Hero 321 (40 Hero, IsAppearance) variant, got %+v", beltBootCands)
	}
	if !beltPlan.ChoiceSatisfiesSlot(wowthing.SlotWaist, *champFirst, rules) {
		t.Fatalf("expected Champion belt with bag Hero 321 appearance bootstrap to satisfy Waist")
	}
	waistBudget := CheckLoadoutBudgetWithCatalyst(map[int]UpgradedItem{wowthing.SlotWaist: *champFirst}, ModeAllCurrency, rules, beltChar.Gold, beltChar.Currencies, 5)
	if !waistBudget.Affordable || waistBudget.CrestsSpent[3444] != 10 || waistBudget.CrestsSpent[3445] != 40 || waistBudget.TotalGoldCost != 350 {
		t.Fatalf("expected 10 Champ + 40 Hero + 350g, got %+v", waistBudget)
	}
	if len(waistBudget.Steps) != 2 || waistBudget.Steps[0].InstanceID != "eq-6" || !waistBudget.Steps[1].IsAppearance {
		t.Fatalf("expected Champion equipped 308 step BEFORE bag Hero 321 appearance step, got %+v", waistBudget.Steps)
	}

	// ApplyAppearanceCatalyst with 4pc + Champion belt equipped + bag Hero belt 321 must catalyze the bag Hero belt (InBags=true)!
	loadoutWithBagWaist := map[int]UpgradedItem{
		wowthing.SlotHead:      makeUp(wowthing.SlotHead, wowthing.InvHead, 271528, "Druid Head", 6, 321, false, 0, ""),
		wowthing.SlotHands:     makeUp(wowthing.SlotHands, wowthing.InvHands, 271529, "Druid Hands", 6, 321, false, 0, ""),
		wowthing.SlotShoulders: makeUp(wowthing.SlotShoulders, wowthing.InvShoulders, 272244, "Mist Shoulders", 6, 321, true, 271526, "Enigmatic Dreamwatcher's Plumage"),
		wowthing.SlotChest:     makeUp(wowthing.SlotChest, wowthing.InvChest, 275516, "Prey Chest", 6, 321, true, 271531, "Enigmatic Dreamwatcher's Lunar Raiment"),
		wowthing.SlotWaist:     *champFirst,
	}
	_, bagCatBudget, bagCatChanged := ApplyAppearanceCatalyst(beltChar, loadoutWithBagWaist, ModeAllCurrency, rules, CatalystOptions{Enabled: true, MinTrack: "Hero", MaxCharges: 4}, appOpts)
	if !bagCatChanged {
		t.Fatalf("expected bag Hero belt to be catalyzed for Waist tier appearance after 4pc")
	}
	foundBagWaistCat := false
	for _, cs := range bagCatBudget.CatalystSteps {
		if cs.SlotName == "waist" && cs.InBags && cs.ForAppearance && cs.ToItemID == 271525 {
			foundBagWaistCat = true
		}
	}
	if !foundBagWaistCat {
		t.Fatalf("expected InBags CatalystStep for Waist -> 271525, got %+v", bagCatBudget.CatalystSteps)
	}

	// 2. Dropped S2 Tier Hero Gloves in bags + BiS non-tier Hero Gloves equipped:
	//    Upgrades dropped Tier Gloves to 321 (IsAppearance), upgrades BiS non-tier Gloves to 321 gold-only (0 Hero crests),
	//    and ApplyAppearanceCatalyst spends 0 Catalyst charges on Hands!
	bisHands := wowthing.GearItem{
		InstanceID: "eq-bis-hands", Source: "equipped", Slot: wowthing.SlotHands,
		ItemID: 272241, Name: "Miststalker's Grips", ItemLevel: 305, InventoryType: wowthing.InvHands,
		ClassID: 4, SubclassID: 2, BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	bagTierHands := wowthing.GearItem{
		InstanceID: "bag-tier-hands", Source: "bag", Slot: 2,
		ItemID: 271529, Name: "Enigmatic Dreamwatcher's Gauntlets", ItemLevel: 305, InventoryType: wowthing.InvHands,
		ClassID: 4, SubclassID: 2, BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	handsChar := beltChar
	handsChar.EquippedItems = map[int]wowthing.GearItem{wowthing.SlotHands: bisHands}
	handsChar.BagItems = []wowthing.GearItem{bagTierHands}
	handsHW := ResolveSlotHighWater(handsChar)
	handsPlan := BuildTierAppearancePlan(handsChar, ModeAllCurrency, rules, handsHW, nil, appOpts, nil)
	handsBoot := TierAppearanceSlotBootstrapVariants(handsChar, bisHands, rules, handsHW, nil, handsPlan, nil)
	if len(handsBoot) != 1 || handsBoot[0].TargetItemLvl != 321 || handsBoot[0].CrestCost != 0 ||
		len(handsBoot[0].BootstrapSteps) != 1 || handsBoot[0].BootstrapSteps[0].ItemID != 271529 || !handsBoot[0].BootstrapSteps[0].IsAppearance {
		t.Fatalf("expected BiS non-tier Hero Hands 321 (0 crests) via bag Tier Hands 321 (IsAppearance), got %+v", handsBoot)
	}
	// ApplyAppearanceCatalyst must spend 0 Catalyst charges on Hands since bag Tier Hands (271529) already gives the appearance!
	loadoutWithBagTierHands := map[int]UpgradedItem{
		wowthing.SlotHead:      makeUp(wowthing.SlotHead, wowthing.InvHead, 271528, "Druid Head", 6, 321, false, 0, ""),
		wowthing.SlotShoulders: makeUp(wowthing.SlotShoulders, wowthing.InvShoulders, 271526, "Druid Shoulders", 6, 321, false, 0, ""),
		wowthing.SlotChest:     makeUp(wowthing.SlotChest, wowthing.InvChest, 271531, "Druid Chest", 6, 321, false, 0, ""),
		wowthing.SlotLegs:      makeUp(wowthing.SlotLegs, wowthing.InvLegs, 271527, "Druid Legs", 6, 321, false, 0, ""),
		wowthing.SlotHands:     handsBoot[0],
	}
	if _, _, changed := ApplyAppearanceCatalyst(handsChar, loadoutWithBagTierHands, ModeAllCurrency, rules, CatalystOptions{Enabled: true, MinTrack: "Hero", MaxCharges: 4}, appOpts); changed {
		t.Fatalf("expected 0 Catalyst charges spent on Hands when bag S2 Tier Gloves already unlocked the appearance")
	}

	// NormalizeCharacterItemLevels repairs unscaled base ilvl (219) on current-season Hero 6/6 shoulders -> 321,
	// while leaving prior-season (CurrentSeason=false) items untouched.
	andazari := wowthing.CharacterProfile{
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotShoulders: {
				InstanceID: "eq-3", Source: "equipped", Slot: wowthing.SlotShoulders,
				ItemID: 271472, Name: "Baleful Grave-Knight's Gibbets", ItemLevel: 219,
				InventoryType: wowthing.InvShoulders,
				Upgrade: &wowthing.UpgradeInfo{
					TrackID: 974, TrackName: "Hero", CurrentRank: 6, MaxRank: 6,
					BonusID: 12846, TrackBonusIDs: heroBonuses, CurrentSeason: true,
				},
			},
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-old", Source: "bag", Slot: 1,
				ItemID: 250000, Name: "Old Season Shoulders", ItemLevel: 219,
				InventoryType: wowthing.InvShoulders,
				Upgrade: &wowthing.UpgradeInfo{
					TrackID: 974, TrackName: "Hero", CurrentRank: 6, MaxRank: 6,
					CurrentSeason: false,
				},
			},
		},
	}
	NormalizeCharacterItemLevels(&andazari, rules)
	if andazari.EquippedItems[wowthing.SlotShoulders].ItemLevel != 321 {
		t.Fatalf("expected current-season Hero 6/6 shoulders normalized from 219 to 321, got %d", andazari.EquippedItems[wowthing.SlotShoulders].ItemLevel)
	}
	if andazari.BagItems[0].ItemLevel != 219 {
		t.Fatalf("expected prior-season item ilvl to remain untouched (219), got %d", andazari.BagItems[0].ItemLevel)
	}
}

func TestCanUpConvertTrack_CharacterSpecificGatingVsAccountWarbandDiscount(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	advTrack, _ := rules.TrackByID(971)   // 282
	vetTrack, _ := rules.TrackByID(972)   // 295
	champTrack, _ := rules.TrackByID(973) // 308
	heroTrack, _ := rules.TrackByID(974)  // 321

	makeFullHW := func(ilvl int) map[int]int {
		return map[int]int{
			wowthing.RedundancyHead:     ilvl,
			wowthing.RedundancyNeck:     ilvl,
			wowthing.RedundancyShoulder: ilvl,
			wowthing.RedundancyChest:    ilvl,
			wowthing.RedundancyWaist:    ilvl,
			wowthing.RedundancyLegs:     ilvl,
			wowthing.RedundancyFeet:     ilvl,
			wowthing.RedundancyWrist:    ilvl,
			wowthing.RedundancyHand:     ilvl,
			wowthing.RedundancyCloak:    ilvl,
			wowthing.RedundancyFinger:   ilvl,
			wowthing.RedundancyTrinket:  ilvl,
			wowthing.RedundancyTwohand:  ilvl,
		}
	}

	// 1. Reproduces Andazari (Unholy DK): has account-wide Warband discount achievements (62410..62414),
	//    but personal gear has Finger2=282, Trinket2=292, Neck=295, rest >= 308.
	//    - Warband 50% discount MUST still apply to Veteran/Champion/Hero (account-wide).
	//    - Up-conversion MUST allow Adventurer->Veteran (all slots >= 282),
	//      and MUST BLOCK Veteran->Champion (finger=282, trinket=292 < 295) AND Champion->Hero (< 308)!
	andazariHW := makeFullHW(311)
	andazariHW[wowthing.RedundancyFinger] = 282
	andazariHW[wowthing.RedundancyTrinket] = 292
	andazariHW[wowthing.RedundancyNeck] = 295

	andazari := wowthing.CharacterProfile{
		ClassID: 6, // Death Knight
		Gold:    50000,
		CompletedAchieves: map[int]int64{
			62410: 1796000000, // Adventurer of the Mist
			62411: 1796000000, // Veteran of the Mist
			62412: 1796000000, // Champion of the Mist
			62414: 1796000000, // Hero of the Mist
		},
		Currencies: map[int]wowthing.CurrencyBalance{
			3442: {CurrencyID: 3442, Quantity: 90}, // Adventurer -> 30 Veteran (ALLOWED)
			3443: {CurrencyID: 3443, Quantity: 90}, // Veteran -> Champion (BLOCKED)
			3444: {CurrencyID: 3444, Quantity: 90}, // Champion -> Hero (BLOCKED)
			3445: {CurrencyID: 3445, Quantity: 0},  // Hero direct = 0
		},
	}

	if !HasWarbandDiscount(andazari, champTrack, andazariHW) || !HasWarbandDiscount(andazari, heroTrack, andazariHW) {
		t.Fatalf("expected account-wide Warband 50%% discount to remain active via CompletedAchieves")
	}
	if !CanUpConvertTrack(andazari, advTrack, andazariHW) {
		t.Fatalf("expected Adventurer->Veteran up-conversion allowed when all slots >= 282")
	}
	if CanUpConvertTrack(andazari, vetTrack, andazariHW) {
		t.Fatalf("expected Veteran->Champion up-conversion BLOCKED when Finger=282, Trinket=292 < 295")
	}
	if CanUpConvertTrack(andazari, champTrack, andazariHW) {
		t.Fatalf("expected Champion->Hero up-conversion BLOCKED when Neck=295, Finger=282, Trinket=292 < 308")
	}
	if got := MaxAffordableCrestsForTrackForChar(andazari, heroTrack.TrackID, rules, andazariHW); got != 0 {
		t.Fatalf("expected 0 affordable Hero crests when Champion->Hero is locked and direct Hero=0, got %d", got)
	}
	if got := MaxAffordableCrestsForTrackForChar(andazari, vetTrack.TrackID, rules, andazariHW); got != 120 {
		t.Fatalf("expected 90 direct + 30 converted from 90 Adventurer = 120 Veteran crests, got %d", got)
	}

	// CheckLoadoutBudgetForChar must reject a Hero upgrade relying on Champion->Hero up-conversion.
	heroLegs := makeHeroItem("eq-7", wowthing.SlotLegs, wowthing.InvLegs, 3, 311)
	heroLegsUp := UpgradedItem{
		BaseItem:      heroLegs,
		TargetRank:    4,
		TargetItemLvl: 314,
		CrestCurrency: 3445,
		CrestName:     "Hero Mistcrest",
		CrestCost:     10,
		GoldCost:      50,
	}
	blockedHero := CheckLoadoutBudgetForChar(andazari, map[int]UpgradedItem{wowthing.SlotLegs: heroLegsUp}, ModeAllCurrency, rules, andazariHW, 0)
	if blockedHero.Affordable {
		t.Fatalf("expected Hero upgrade needing Champion->Hero conversion to be rejected on Andazari, got %+v", blockedHero)
	}

	// Veteran upgrade exceeding direct 90 Veteran (needing 15 from Adventurer->Veteran) MUST succeed.
	vetNeed100 := UpgradedItem{
		BaseItem:      makeChampionItem("eq-vet", wowthing.SlotNeck, wowthing.InvNeck, 1, 292),
		TargetRank:    2,
		TargetItemLvl: 295,
		CrestCurrency: 3443,
		CrestName:     "Veteran Mistcrest",
		CrestCost:     100,
		GoldCost:      50,
	}
	allowedVet := CheckLoadoutBudgetForChar(andazari, map[int]UpgradedItem{wowthing.SlotNeck: vetNeed100}, ModeAllCurrency, rules, andazariHW, 0)
	if !allowedVet.Affordable || len(allowedVet.Conversions) != 1 || allowedVet.Conversions[0].FromCurrencyID != 3442 {
		t.Fatalf("expected Adventurer->Veteran up-conversion to succeed when all slots >= 282, got %+v", allowedVet)
	}

	// 2. Character with all 12 core slots + 2H >= 308 CAN cascade Veteran->Champion->Hero!
	maxedChampHW := makeFullHW(308)
	maxedChampChar := andazari
	maxedChampChar.Currencies = map[int]wowthing.CurrencyBalance{
		3443: {CurrencyID: 3443, Quantity: 90}, // 90 Veteran -> 30 Champion -> 10 Hero (30->10)
		3444: {CurrencyID: 3444, Quantity: 0},
		3445: {CurrencyID: 3445, Quantity: 0},
	}
	allowedHero := CheckLoadoutBudgetForChar(maxedChampChar, map[int]UpgradedItem{wowthing.SlotLegs: heroLegsUp}, ModeAllCurrency, rules, maxedChampHW, 0)
	if !allowedHero.Affordable || len(allowedHero.Conversions) != 2 ||
		allowedHero.Conversions[0].FromSpent != 90 || allowedHero.Conversions[0].ToReceived != 30 ||
		allowedHero.Conversions[1].FromSpent != 30 || allowedHero.Conversions[1].ToReceived != 10 {
		t.Fatalf("expected cascading 30->10 Vet->Champ->Hero conversion (90->30->10) when all slots >= 308, got %+v", allowedHero)
	}

	// 3. Weapon-slot precision checks for CanUpConvertTrack:
	// 3a. Dual-wield Rogue (ClassID 4) with 1x 308 dagger + 1x 295 dagger -> ResolveSlotHighWater stores 295 in RedundancyOnehandWeapon -> BLOCKED for Champion (308)!
	rogueHW := makeFullHW(308)
	delete(rogueHW, wowthing.RedundancyTwohand)
	rogueHW[wowthing.RedundancyOnehandWeapon] = 295
	if CanUpConvertTrack(wowthing.CharacterProfile{ClassID: 4}, champTrack, rogueHW) {
		t.Fatalf("expected dual-wield Rogue with 2nd 1H=295 < 308 to be blocked from Champion->Hero up-conversion")
	}
	rogueHW[wowthing.RedundancyOnehandWeapon] = 308
	if !CanUpConvertTrack(wowthing.CharacterProfile{ClassID: 4}, champTrack, rogueHW) {
		t.Fatalf("expected dual-wield Rogue with two 308 1H weapons to unlock Champion->Hero up-conversion")
	}

	// 3b. Mage (ClassID 8, single-1H) with 308 1H sword + 295 Offhand (no 2H) -> BLOCKED!
	mageHW := makeFullHW(308)
	delete(mageHW, wowthing.RedundancyTwohand)
	mageHW[wowthing.RedundancyOnehandWeapon] = 308
	mageHW[wowthing.RedundancyOffhand] = 295
	if CanUpConvertTrack(wowthing.CharacterProfile{ClassID: 8}, champTrack, mageHW) {
		t.Fatalf("expected Mage with 308 1H + 295 Offhand (no 2H) to be blocked from Champion->Hero up-conversion")
	}
	mageHW[wowthing.RedundancyOffhand] = 308
	if !CanUpConvertTrack(wowthing.CharacterProfile{ClassID: 8}, champTrack, mageHW) {
		t.Fatalf("expected Mage with 308 1H + 308 Offhand to unlock Champion->Hero up-conversion")
	}

	// 3c. Prot Warrior (ClassID 1, dual-wield class) wearing 1x 308 1H + 1x 308 Shield (no 2H, no 2nd 1H):
	// ResolveSlotHighWater sets RedundancyOnehandWeapon=0 because Warrior can DW, but EquippedItems has 308 1H + 308 Shield -> MUST BE ALLOWED!
	protWar := wowthing.CharacterProfile{
		ClassID: 1,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotMainHand: {InstanceID: "mh", ItemID: 1, ItemLevel: 308, InventoryType: wowthing.InvOneHand},
			wowthing.SlotOffHand:  {InstanceID: "oh", ItemID: 2, ItemLevel: 308, InventoryType: wowthing.InvOffHand},
		},
		HighestItemLevel: makeFullHW(308),
	}
	delete(protWar.HighestItemLevel, wowthing.RedundancyTwohand)
	protWar.HighestItemLevel[wowthing.RedundancyOnehandWeapon] = 308
	protWar.HighestItemLevel[wowthing.RedundancyOffhand] = 308
	protHW := ResolveSlotHighWater(protWar)
	if !CanUpConvertTrack(protWar, champTrack, protHW) {
		t.Fatalf("expected Prot Warrior with 308 1H + 308 Shield to unlock Champion->Hero up-conversion (hw=%+v)", protHW)
	}

	// 4. Lower-track bag fodder bootstrapping (Champion 5/6 -> 6/6 saving Hero crests) MUST still work
	//    even when Champion->Hero vendor up-conversion is locked!
	heroBelt := makeHeroItem("eq-6", wowthing.SlotWaist, wowthing.InvWaist, 1, 305)
	champBagBelt := makeChampionItem("bag-waist", 1, wowthing.InvWaist, 5, 305)
	bootChar := wowthing.CharacterProfile{
		ClassID: 6,
		Gold:    5000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 20}, // Direct Champion crests; 0 Hero crests; vendor Champion->Hero LOCKED!
		},
		EquippedItems: map[int]wowthing.GearItem{wowthing.SlotWaist: heroBelt},
		BagItems:      []wowthing.GearItem{champBagBelt},
	}
	bootHW := ResolveSlotHighWater(bootChar)
	if CanUpConvertTrack(bootChar, champTrack, bootHW) {
		t.Fatalf("expected Champion->Hero vendor up-conversion locked on bootChar")
	}
	foundBoot := false
	for _, c := range CandidateUpgrades(heroBelt, ModeAllCurrency, rules, bootHW, bootChar) {
		if c.TargetItemLvl == 308 && c.HasBootstrap() && c.CrestCost == 0 && len(c.BootstrapSteps) == 1 && c.BootstrapSteps[0].CrestCost == 20 {
			foundBoot = true
		}
	}
	if !foundBoot {
		t.Fatalf("expected Champion bag-fodder slot bootstrap to remain available when Champion->Hero vendor conversion is locked")
	}
}

func TestApplyAppearanceCatalyst_SkipsSlotWhenCharacterAlreadyOwnsCatalyzedAppearance(t *testing.T) {
	rules := DefaultMidnightSeason2Rules()
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}

	// Reproduces Zorajini (Shaman, ClassID 7):
	// Already has 4pc tier AND already owns Ritual Drape of the Ophidian Oracle (271478, Hero 6/6 321) equipped in Back.
	// Loadout swaps Back to Preyhunter's Rugged Stole (275524, Hero 6/6 321, gold-only) for better Resto stats.
	// ApplyAppearanceCatalyst MUST NOT waste a Catalyst charge catalyzing Preyhunter's Rugged Stole
	// because Zorajini already owns the 321 Ritual Drape appearance!
	makeHeroArmor := func(inst, src string, slot, inv, itemID int, name string, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          name,
			ItemLevel:     ilvl,
			InventoryType: inv,
			BonusIDs:      []int{heroBonuses[rank-1]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID:       974,
				TrackName:     "Hero",
				CurrentRank:   rank,
				MaxRank:       6,
				BonusID:       heroBonuses[rank-1],
				TrackBonusIDs: heroBonuses,
				CurrentSeason: true,
			},
		}
	}

	shaman := wowthing.CharacterProfile{
		ClassID: 7, // Shaman
		Gold:    10000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3378: {CurrencyID: 3378, Quantity: 4},
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:      makeHeroArmor("eq-1", "equipped", wowthing.SlotHead, wowthing.InvHead, 271483, "Tier Head", 6, 321),
			wowthing.SlotShoulders: makeHeroArmor("eq-3", "equipped", wowthing.SlotShoulders, wowthing.InvShoulders, 271481, "Tier Shoulders", 6, 321),
			wowthing.SlotChest:     makeHeroArmor("eq-5", "equipped", wowthing.SlotChest, wowthing.InvChest, 271486, "Tier Chest", 6, 321),
			wowthing.SlotLegs:      makeHeroArmor("eq-7", "equipped", wowthing.SlotLegs, wowthing.InvLegs, 271482, "Tier Legs", 6, 321),
			wowthing.SlotBack:      makeHeroArmor("eq-15", "equipped", wowthing.SlotBack, wowthing.InvBack, 271478, "Ritual Drape of the Ophidian Oracle", 6, 321),
		},
		BagItems: []wowthing.GearItem{
			makeHeroArmor("bag-back", "bag", 1, wowthing.InvBack, 275524, "Preyhunter's Rugged Stole", 1, 305),
			makeHeroArmor("bag-hands", "bag", 2, wowthing.InvHands, 275506, "Preyhunter's Rugged Grips", 6, 321),
		},
	}

	loadout := map[int]UpgradedItem{
		wowthing.SlotHead:      {BaseItem: shaman.EquippedItems[wowthing.SlotHead], TargetRank: 6, TargetItemLvl: 321},
		wowthing.SlotShoulders: {BaseItem: shaman.EquippedItems[wowthing.SlotShoulders], TargetRank: 6, TargetItemLvl: 321},
		wowthing.SlotChest:     {BaseItem: shaman.EquippedItems[wowthing.SlotChest], TargetRank: 6, TargetItemLvl: 321},
		wowthing.SlotLegs:      {BaseItem: shaman.EquippedItems[wowthing.SlotLegs], TargetRank: 6, TargetItemLvl: 321},
		wowthing.SlotBack:      {BaseItem: shaman.BagItems[0], TargetRank: 6, TargetItemLvl: 321},
		wowthing.SlotHands:     {BaseItem: shaman.BagItems[1], TargetRank: 6, TargetItemLvl: 321},
	}

	updated, budget, changed := ApplyAppearanceCatalyst(
		shaman,
		loadout,
		ModeAllCurrency,
		rules,
		CatalystOptions{Enabled: true, MinTrack: "Hero", MaxCharges: 4},
		TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}, CatalyzeForAppearances: true},
	)
	if !changed {
		t.Fatalf("expected Hands (no catalyzed hands owned) to be catalyzed for appearance")
	}
	if budget.CatalystChargesSpent != 1 || len(budget.CatalystSteps) != 1 || budget.CatalystSteps[0].SlotName != "hands" {
		t.Fatalf("expected ONLY Hands catalyzed (Back skipped because 321 Ritual Drape already owned), got %+v", budget.CatalystSteps)
	}
	if updated[wowthing.SlotBack].Catalyzed {
		t.Fatalf("expected Back swap (Preyhunter's Rugged Stole) to stay uncatalyzed")
	}

	// However, if the owned Ritual Drape is only Champion 6/6 (308 = Heroic appearance) while the new
	// Preyhunter's Rugged Stole is Hero 6/6 (321 = Mythic appearance), Back SHOULD still be catalyzed
	// to unlock the higher Mythic appearance tier!
	shamanLowerCat := shaman
	shamanLowerCat.EquippedItems = make(map[int]wowthing.GearItem, len(shaman.EquippedItems))
	for k, v := range shaman.EquippedItems {
		shamanLowerCat.EquippedItems[k] = v
	}
	lowBack := shamanLowerCat.EquippedItems[wowthing.SlotBack]
	lowBack.ItemLevel = 308
	shamanLowerCat.EquippedItems[wowthing.SlotBack] = lowBack

	updated2, budget2, changed2 := ApplyAppearanceCatalyst(
		shamanLowerCat,
		loadout,
		ModeAllCurrency,
		rules,
		CatalystOptions{Enabled: true, MinTrack: "Hero", MaxCharges: 4},
		TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}, CatalyzeForAppearances: true},
	)
	if !changed2 || budget2.CatalystChargesSpent != 2 || !updated2[wowthing.SlotBack].Catalyzed {
		t.Fatalf("expected 321 Back (Mythic appearance) to still catalyze when only a 308 (Heroic) Ritual Drape is owned, got %+v", budget2.CatalystSteps)
	}
}

func TestLoadOrSeedRules_MigratesUpConversion45_15To30_10(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	legacy := DefaultMidnightSeason2Rules()
	legacy.UpConversionCost = 45
	legacy.UpConversionYield = 15
	raw, _ := json.Marshal(legacy)
	if err := store.PutUpgradeRulesJSON(context.Background(), DefaultSeasonKey, string(raw)); err != nil {
		t.Fatalf("PutUpgradeRulesJSON: %v", err)
	}

	loaded, err := LoadOrSeedRules(context.Background(), store)
	if err != nil {
		t.Fatalf("LoadOrSeedRules: %v", err)
	}
	if loaded.UpConversionCost != 30 || loaded.UpConversionYield != 10 {
		t.Fatalf("expected legacy 45->15 rule migrated to 30->10, got %d->%d", loaded.UpConversionCost, loaded.UpConversionYield)
	}
}







