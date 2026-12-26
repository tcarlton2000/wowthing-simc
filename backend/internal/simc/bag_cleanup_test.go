package simc

import (
	"testing"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

func TestEvaluateBagCleanup_FlagsSafeItemsAndProtectsFodderAppearanceFlexAndOffSpec(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	advBonuses := []int{12817, 12818, 12819, 12820, 12821, 12822}
	vetBonuses := []int{12825, 12826, 12827, 12828, 12829, 12830}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}

	makeGear := func(inst, src string, slot, inv, classID, subID, pStat, itemID int, name string, trackID int, trackName string, bonuses []int, rank, ilvl int, curSeason bool) wowthing.GearItem {
		var upg *wowthing.UpgradeInfo
		var bIDs []int
		if trackID > 0 {
			bIDs = []int{bonuses[rank-1]}
			upg = &wowthing.UpgradeInfo{
				TrackID:       trackID,
				TrackName:     trackName,
				CurrentRank:   rank,
				MaxRank:       6,
				BonusID:       bonuses[rank-1],
				TrackBonusIDs: bonuses,
				CurrentSeason: curSeason,
			}
		}
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          name,
			ItemLevel:     ilvl,
			InventoryType: inv,
			ClassID:       classID,
			SubclassID:    subID,
			PrimaryStat:   pStat,
			BonusIDs:      bIDs,
			Upgrade:       upg,
		}
	}

	// Restoration Shaman (Class 7, Mail, Intellect; off-spec Enhancement uses Agility 1H weapons & Agility trinkets).
	eqHead := makeGear("eq-1", "equipped", wowthing.SlotHead, wowthing.InvHead, ItemClassArmor, ArmorMail, PrimaryStatIntellect, 271483, "Tier Head", 974, "Hero", heroBonuses, 6, 321, true)
	eqChest := makeGear("eq-5", "equipped", wowthing.SlotChest, wowthing.InvChest, ItemClassArmor, ArmorMail, PrimaryStatIntellect, 271486, "Tier Chest", 974, "Hero", heroBonuses, 6, 321, true)
	eqWaist := makeGear("eq-6", "equipped", wowthing.SlotWaist, wowthing.InvWaist, ItemClassArmor, ArmorMail, PrimaryStatIntellect, 275505, "Hero Waist", 974, "Hero", heroBonuses, 1, 305, true)
	eqBack := makeGear("eq-15", "equipped", wowthing.SlotBack, wowthing.InvBack, ItemClassArmor, ArmorMisc, PrimaryStatIntellect, 271478, "Ritual Drape", 974, "Hero", heroBonuses, 6, 321, true)
	eqRing1 := makeGear("eq-11", "equipped", wowthing.SlotRing1, wowthing.InvFinger, ItemClassArmor, ArmorMisc, PrimaryStatNone, 275526, "Ring A", 974, "Hero", heroBonuses, 6, 321, true)
	eqRing2 := makeGear("eq-12", "equipped", wowthing.SlotRing2, wowthing.InvFinger, ItemClassArmor, ArmorMisc, PrimaryStatNone, 275529, "Ring B", 974, "Hero", heroBonuses, 6, 321, true)
	eqTrinket1 := makeGear("eq-13", "equipped", wowthing.SlotTrinket1, wowthing.InvTrinket, ItemClassArmor, ArmorMisc, PrimaryStatIntellect, 251785, "Libram", 974, "Hero", heroBonuses, 6, 321, true)
	eqTrinket2 := makeGear("eq-14", "equipped", wowthing.SlotTrinket2, wowthing.InvTrinket, ItemClassArmor, ArmorMisc, PrimaryStatIntellect, 251784, "Wakrapuku", 974, "Hero", heroBonuses, 6, 321, true)
	eqMH := makeGear("eq-16", "equipped", wowthing.SlotMainHand, wowthing.InvOneHand, ItemClassWeapon, Weapon1HMace, PrimaryStatIntellect, 272266, "Hero Mace", 974, "Hero", heroBonuses, 6, 321, true)
	eqOH := makeGear("eq-17", "equipped", wowthing.SlotOffHand, wowthing.InvOffHand, ItemClassArmor, ArmorShield, PrimaryStatIntellect, 264613, "Hero Shield", 974, "Hero", heroBonuses, 6, 321, true)

	// Bag items that SHOULD be flagged as safe to clear:
	bagWrongArmor := makeGear("bag-cloth", "bag", 1, wowthing.InvChest, ItemClassArmor, ArmorCloth, PrimaryStatIntellect, 279001, "Cloth Robe", 974, "Hero", heroBonuses, 1, 305, true)
	bagDupTrinket := makeGear("bag-dup-trink", "bag", 2, wowthing.InvTrinket, ItemClassArmor, ArmorMisc, PrimaryStatIntellect, 251785, "Libram", 973, "Champion", champBonuses, 2, 295, true)
	bagOutscaledChest := makeGear("bag-champ-chest", "bag", 3, wowthing.InvChest, ItemClassArmor, ArmorMail, PrimaryStatIntellect, 279005, "Champ Mail Chest", 973, "Champion", champBonuses, 3, 298, true)
	bagLowerWaistFodder := makeGear("bag-champ-waist-1", "bag", 4, wowthing.InvWaist, ItemClassArmor, ArmorMail, PrimaryStatIntellect, 279006, "Champ Waist 1/6", 973, "Champion", champBonuses, 1, 292, true)
	bagOutscaledAdvRing := makeGear("bag-adv-ring", "bag", 5, wowthing.InvFinger, ItemClassArmor, ArmorMisc, PrimaryStatNone, 279011, "Adventurer Ring", 971, "Adventurer", advBonuses, 4, 276, true)
	bagOldPriorSeason := makeGear("bag-s1-chest", "bag", 6, wowthing.InvChest, ItemClassArmor, ArmorMail, PrimaryStatIntellect, 250123, "Old S1 Chest", 974, "Hero", heroBonuses, 6, 259, false)

	// Bag items that MUST BE PROTECTED (NOT flagged!):
	bagBestWaistFodder := makeGear("bag-champ-waist-5", "bag", 7, wowthing.InvWaist, ItemClassArmor, ArmorMail, PrimaryStatIntellect, 279106, "Champ Waist 5/6", 973, "Champion", champBonuses, 5, 305, true)
	bagChampFlexRing := makeGear("bag-champ-ring", "bag", 8, wowthing.InvFinger, ItemClassArmor, ArmorMisc, PrimaryStatNone, 279111, "Champ Flex Ring", 973, "Champion", champBonuses, 2, 295, true)
	bagChampFlexBack := makeGear("bag-champ-back", "bag", 9, wowthing.InvBack, ItemClassArmor, ArmorMisc, PrimaryStatIntellect, 279115, "Champ Flex Cloak", 973, "Champion", champBonuses, 4, 302, true)
	bagOffSpecAgiAxe := makeGear("bag-enh-axe", "bag", 10, wowthing.InvOneHand, ItemClassWeapon, Weapon1HAxe, PrimaryStatAgility, 279116, "Enhancement Axe", 973, "Champion", champBonuses, 2, 295, true)
	bagOffSpecAgiTrink := makeGear("bag-enh-trink", "bag", 11, wowthing.InvTrinket, ItemClassArmor, ArmorMisc, PrimaryStatAgility, 279114, "Enhancement Trinket", 973, "Champion", champBonuses, 2, 295, true)
	bagRunnerUpBack := makeGear("bag-top-back", "bag", 12, wowthing.InvBack, ItemClassArmor, ArmorMisc, PrimaryStatIntellect, 279215, "Runner-Up Cloak", 972, "Veteran", vetBonuses, 6, 295, true)
	bagPriorSeasonTrink := makeGear("bag-s1-trink", "bag", 13, wowthing.InvTrinket, ItemClassArmor, ArmorMisc, PrimaryStatIntellect, 251792, "Glorious Crusader's Keepsake", 973, "Champion", champBonuses, 1, 276, false)
	// Waist is 305 (no Mythic appearance yet) -> protect best Hero Waist in bags if another Hero Waist exists,
	// and protect best Champion Waist 5/6 fodder since Waist HW=305 < 308!
	// Wait: bag-champ-waist-1 (292) vs Waist eqIlvl=305: maxIlvl=308 is NOT < 305-12, so let's test redundant fodder on Head (321)!
	bagOutscaledHead := makeGear("bag-champ-head", "bag", 14, wowthing.InvHead, ItemClassArmor, ArmorMail, PrimaryStatIntellect, 279009, "Champ Helm", 973, "Champion", champBonuses, 5, 305, true)

	char := wowthing.CharacterProfile{
		Name:              "Zorajini",
		ClassID:           7,
		ActiveSpecID:      264, // Restoration Shaman
		EquippedItemLevel: 318,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:     eqHead,
			wowthing.SlotChest:    eqChest,
			wowthing.SlotWaist:    eqWaist,
			wowthing.SlotBack:     eqBack,
			wowthing.SlotRing1:    eqRing1,
			wowthing.SlotRing2:    eqRing2,
			wowthing.SlotTrinket1: eqTrinket1,
			wowthing.SlotTrinket2: eqTrinket2,
			wowthing.SlotMainHand: eqMH,
			wowthing.SlotOffHand:  eqOH,
		},
		BagItems: []wowthing.GearItem{
			bagWrongArmor,
			bagDupTrinket,
			bagOutscaledChest,
			bagLowerWaistFodder,
			bagOutscaledAdvRing,
			bagOldPriorSeason,
			bagBestWaistFodder,
			bagChampFlexRing,
			bagChampFlexBack,
			bagOffSpecAgiAxe,
			bagOffSpecAgiTrink,
			bagRunnerUpBack,
			bagPriorSeasonTrink,
			bagOutscaledHead,
		},
	}

	winnerSlots := make(map[int]upgrades.UpgradedItem, len(char.EquippedItems))
	for s, it := range char.EquippedItems {
		winnerSlots[s] = upgrades.UpgradedItem{BaseItem: it, TargetRank: it.Upgrade.CurrentRank, TargetItemLvl: it.ItemLevel}
	}
	topLoadouts := []map[int]upgrades.UpgradedItem{
		{wowthing.SlotBack: {BaseItem: bagRunnerUpBack, TargetRank: 6, TargetItemLvl: 295}},
	}

	items := EvaluateBagCleanup(char, winnerSlots, topLoadouts, upgrades.BudgetSummary{Affordable: true}, rules, nil)
	byInst := make(map[string]BagCleanupItem, len(items))
	for _, c := range items {
		byInst[c.InstanceID] = c
	}

	// Verify expected safe-to-clear items are flagged with accurate categories.
	wantFlagged := map[string]string{
		"bag-cloth":         "not-equippable",
		"bag-dup-trink":     "duplicate",
		"bag-champ-chest":   "outscaled",
		"bag-champ-waist-1": "outscaled", // Hero Waist (321 max) + better Champ 5/6 fodder already owned
		"bag-adv-ring":      "outscaled",
		"bag-s1-chest":      "obsolete",
		"bag-champ-head":    "outscaled",
	}
	for inst, wantCat := range wantFlagged {
		got, ok := byInst[inst]
		if !ok {
			t.Fatalf("expected %s to be flagged as %s, got cleanup=%+v", inst, wantCat, items)
		}
		if got.Category != wantCat {
			t.Fatalf("expected %s category=%s, got %+v", inst, wantCat, got)
		}
	}

	// Verify all protected items are NOT flagged.
	mustKeep := []string{
		"bag-champ-waist-5", // needed Champion bag fodder (Waist HW=305 < 308)
		"bag-champ-ring",    // Champion ring (308 max) is within -26 stat-flex window of 321 ring
		"bag-champ-back",    // Champion cloak (308 max) is within -16 stat-flex window of 321 cloak
		"bag-enh-axe",       // off-spec Enhancement weapon
		"bag-enh-trink",     // off-spec Enhancement trinket
		"bag-top-back",      // used in top runner-up loadout
		"bag-s1-trink",      // prior-season trinket within conservative -55 trinket cutoff (45 ilvl gap)
	}
	for _, inst := range mustKeep {
		if got, flagged := byInst[inst]; flagged {
			t.Fatalf("expected %s to be PROTECTED (not flagged), but got %+v", inst, got)
		}
	}
}

func TestEvaluateBagCleanup_AllClassSpecProtectionAndCrossSpecHistory(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	advBonuses := []int{12817, 12818, 12819, 12820, 12821, 12822}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}

	// 1. Fury Warrior wearing 2x 331 2H swords with a Hero 1/6 (305) 1H Strength sword + Shield in bags:
	//    Prot Warrior (Spec 73) cannot use 2H weapons -> BOTH the 1H Strength sword AND Shield MUST be protected!
	fury := wowthing.CharacterProfile{
		Name:              "FuryTester",
		ClassID:           1, // Warrior
		ActiveSpecID:      72,
		EquippedItemLevel: 325,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotMainHand: {InstanceID: "eq-mh", ItemID: 270001, ItemLevel: 331, InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: Weapon2HSword, PrimaryStat: PrimaryStatStrength},
			wowthing.SlotOffHand:  {InstanceID: "eq-oh", ItemID: 270002, ItemLevel: 331, InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: Weapon2HSword, PrimaryStat: PrimaryStatStrength},
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-prot-1h", Source: "bag", ItemID: 275539, Name: "Prot 1H Sword", ItemLevel: 305,
				InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: Weapon1HSword, PrimaryStat: PrimaryStatStrength,
				BonusIDs: []int{heroBonuses[0]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6, BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-prot-shield", Source: "bag", ItemID: 264613, Name: "Prot Shield", ItemLevel: 305,
				InventoryType: wowthing.InvOffHand, ClassID: ItemClassArmor, SubclassID: ArmorShield, PrimaryStat: PrimaryStatStrength,
				BonusIDs: []int{heroBonuses[0]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6, BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-extra-champ-1h", Source: "bag", ItemID: 275540, Name: "Weak Champ 1H", ItemLevel: 292,
				InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: Weapon1HSword, PrimaryStat: PrimaryStatStrength,
				BonusIDs: []int{champBonuses[0]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 1, MaxRank: 6, BonusID: champBonuses[0], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
		},
	}
	furyWin := map[int]upgrades.UpgradedItem{
		wowthing.SlotMainHand: {BaseItem: fury.EquippedItems[wowthing.SlotMainHand], TargetItemLvl: 331},
		wowthing.SlotOffHand:  {BaseItem: fury.EquippedItems[wowthing.SlotOffHand], TargetItemLvl: 331},
	}
	furyCleanup := EvaluateBagCleanup(fury, furyWin, nil, upgrades.BudgetSummary{Affordable: true}, rules, nil)
	furyFlagged := make(map[string]BagCleanupItem, len(furyCleanup))
	for _, c := range furyCleanup {
		furyFlagged[c.InstanceID] = c
	}
	if _, bad := furyFlagged["bag-prot-1h"]; bad {
		t.Fatalf("expected best Prot 1H Strength weapon to be protected on Fury Warrior, got %+v", furyFlagged["bag-prot-1h"])
	}
	if _, bad := furyFlagged["bag-prot-shield"]; bad {
		t.Fatalf("expected best Prot Shield to be protected on Fury Warrior, got %+v", furyFlagged["bag-prot-shield"])
	}
	if _, ok := furyFlagged["bag-extra-champ-1h"]; !ok {
		t.Fatalf("expected strictly weaker 2nd Champion 1H sword to still be flagged on Fury Warrior")
	}

	// 2. Reproduces Ninjanda (Brewmaster Monk wearing 308 Whispering Periapt + 266 Adventurer Venomjade Necklace):
	//    2a. Against 308 neck, 282 max Venomjade Necklace is within the -26 all-spec jewelry flex window -> PROTECTED!
	//    2b. Even against a 321 Hero neck, if Mistweaver's recent completed sim used Venomjade Necklace (279011),
	//        CrossSpecProtection MUST protect the best owned copy while still flagging an exact lower duplicate!
	monk := wowthing.CharacterProfile{
		Name:              "Ninjanda",
		ClassID:           10, // Monk
		ActiveSpecID:      268,
		EquippedItemLevel: 310,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotNeck: {
				InstanceID: "eq-neck", ItemID: 272228, Name: "Whispering Periapt", ItemLevel: 308,
				InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{champBonuses[5]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 6, MaxRank: 6, BonusID: champBonuses[5], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-venomjade-best", Source: "bag", ItemID: 279011, Name: "Venomjade Necklace", ItemLevel: 269,
				InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{advBonuses[1]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 971, TrackName: "Adventurer", CurrentRank: 2, MaxRank: 6, BonusID: advBonuses[1], TrackBonusIDs: advBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-venomjade-dup", Source: "bag", ItemID: 279011, Name: "Venomjade Necklace", ItemLevel: 266,
				InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{advBonuses[0]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 971, TrackName: "Adventurer", CurrentRank: 1, MaxRank: 6, BonusID: advBonuses[0], TrackBonusIDs: advBonuses, CurrentSeason: true},
			},
		},
	}
	monkWin308 := map[int]upgrades.UpgradedItem{
		wowthing.SlotNeck: {BaseItem: monk.EquippedItems[wowthing.SlotNeck], TargetRank: 6, TargetItemLvl: 308},
	}
	c308 := EvaluateBagCleanup(monk, monkWin308, nil, upgrades.BudgetSummary{Affordable: true}, rules, nil)
	for _, it := range c308 {
		if it.InstanceID == "bag-venomjade-best" {
			t.Fatalf("expected 282-max Venomjade Necklace to stay protected vs 308 Champion neck for Mistweaver flexibility, got %+v", it)
		}
	}

	// Now simulate equipped 321 Hero neck + Mistweaver cross-spec history referencing 279011:
	monkWin321 := map[int]upgrades.UpgradedItem{
		wowthing.SlotNeck: {BaseItem: monk.EquippedItems[wowthing.SlotNeck], TargetRank: 6, TargetItemLvl: 321},
	}
	crossSpec := ExtractCrossSpecProtection(map[string]OptimizationResult{
		"Mistweaver": {
			Winning: RankedLoadout{
				WinningSimc: "neck=,id=279011,bonus_id=6652/13668/12822,context=25\n",
			},
		},
	})
	if len(crossSpec.SpecNames) != 1 || crossSpec.SpecNames[0] != "Mistweaver" || !crossSpec.ProtectedItemIDs[279011] {
		t.Fatalf("unexpected ExtractCrossSpecProtection: %+v", crossSpec)
	}
	c321Cross := EvaluateBagCleanup(monk, monkWin321, nil, upgrades.BudgetSummary{Affordable: true}, rules, nil, crossSpec)
	foundDup := false
	for _, it := range c321Cross {
		if it.InstanceID == "bag-venomjade-best" {
			t.Fatalf("expected Mistweaver cross-spec history to protect bag-venomjade-best even vs 321 neck, got %+v", it)
		}
		if it.InstanceID == "bag-venomjade-dup" && it.Category == "duplicate" {
			foundDup = true
		}
	}
	if !foundDup {
		t.Fatalf("expected exact lower-ilvl duplicate bag-venomjade-dup to still be flagged, got %+v", c321Cross)
	}

	// 3. Reference ilvl uses highest available (or 2nd-highest available for Rings/Trinkets),
	//    NOT the lowest item the active spec happened to equip in the sim!
	//    - Wearing 308 Ring1 + 295 Ring2 in sim, while owning a 2nd distinct 308 Ring in bags (2nd highest = 308):
	//      a 276 prior-season S1 ring (-32 vs 308) MUST be flagged even though sim equipped 295 in Ring2!
	//    - Wearing 305 Neck in sim, while owning a 321 Hero Neck in bags (highest available = 321):
	//      a 282 Adventurer neck (-39 vs 321) MUST be flagged!
	availChar := wowthing.CharacterProfile{
		Name:              "RefIlvlTester",
		ClassID:           10,
		ActiveSpecID:      268,
		EquippedItemLevel: 310,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotNeck:  {InstanceID: "eq-neck", ItemID: 275530, Name: "Hero Neck 305", ItemLevel: 305, InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
			wowthing.SlotRing1: {InstanceID: "eq-r1", ItemID: 275526, Name: "Ring 308", ItemLevel: 308, InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
			wowthing.SlotRing2: {InstanceID: "eq-r2", ItemID: 275527, Name: "Ring 295", ItemLevel: 295, InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-neck-321", Source: "bag", ItemID: 272228, Name: "Hero Neck 321", ItemLevel: 321,
				InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{heroBonuses[5]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 6, MaxRank: 6, BonusID: heroBonuses[5], TrackBonusIDs: heroBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-neck-adv", Source: "bag", ItemID: 279011, Name: "Adventurer Neck", ItemLevel: 266,
				InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{advBonuses[0]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 971, TrackName: "Adventurer", CurrentRank: 1, MaxRank: 6, BonusID: advBonuses[0], TrackBonusIDs: advBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-ring-308", Source: "bag", ItemID: 275528, Name: "Second 308 Ring", ItemLevel: 308,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{champBonuses[5]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 6, MaxRank: 6, BonusID: champBonuses[5], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-ring-s1-276", Source: "bag", ItemID: 249620, Name: "Prior Season S1 Ring", ItemLevel: 276,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{heroBonuses[5]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 6, MaxRank: 6, BonusID: heroBonuses[5], TrackBonusIDs: heroBonuses, CurrentSeason: false},
			},
		},
	}
	availWin := map[int]upgrades.UpgradedItem{
		wowthing.SlotNeck:  {BaseItem: availChar.EquippedItems[wowthing.SlotNeck], TargetItemLvl: 305},
		wowthing.SlotRing1: {BaseItem: availChar.EquippedItems[wowthing.SlotRing1], TargetItemLvl: 308},
		wowthing.SlotRing2: {BaseItem: availChar.EquippedItems[wowthing.SlotRing2], TargetItemLvl: 295},
	}
	availCleanup := EvaluateBagCleanup(availChar, availWin, nil, upgrades.BudgetSummary{Affordable: true}, rules, nil)
	availByInst := make(map[string]BagCleanupItem, len(availCleanup))
	for _, c := range availCleanup {
		availByInst[c.InstanceID] = c
	}
	if got, ok := availByInst["bag-neck-adv"]; !ok || got.Category != "outscaled" {
		t.Fatalf("expected bag-neck-adv (282 max) to be outscaled against 321 available neck in bags, got %+v", availCleanup)
	}
	if got, ok := availByInst["bag-ring-s1-276"]; !ok || got.Category != "obsolete" {
		t.Fatalf("expected bag-ring-s1-276 (276) to be obsolete against 2nd-highest 308 available ring, got %+v", availCleanup)
	}

	// 4. Consistency across Brewmaster vs Mistweaver (reproduces Ninjanda's exact 12-item diff):
	//    Brewmaster equips 308 Ring1 + 295 Ring2, while owning an un-upgraded 295 Champion Ring in bags
	//    (max potential 308 -> 2nd highest available ring potential is 308!), PLUS owns a 295 Champion
	//    Mistweaver Intellect 1H (max 308) alongside an obsolete 276 S1 Intellect 1H!
	//    Brewmaster MUST flag BOTH the 276 S1 ring AND the 276 S1 Intellect 1H (while protecting the 308-max Mistweaver 1H)!
	bmConsistent := wowthing.CharacterProfile{
		Name:              "Ninjanda",
		ClassID:           10,
		ActiveSpecID:      268, // Brewmaster
		EquippedItemLevel: 308,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotRing1: {
				InstanceID: "eq-r1", ItemID: 275526, Name: "Preyhunter's Band", ItemLevel: 308,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{champBonuses[5]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 6, MaxRank: 6, BonusID: champBonuses[5], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
			wowthing.SlotRing2: {
				InstanceID: "eq-r2", ItemID: 275527, Name: "Evertwisting Swiftvine", ItemLevel: 295,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
			},
			wowthing.SlotMainHand: {
				InstanceID: "eq-mh", ItemID: 270016, Name: "Agi Polearm", ItemLevel: 321,
				InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: WeaponPolearm, PrimaryStat: PrimaryStatAgility,
			},
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-champ-ring-295", Source: "bag", ItemID: 275528, Name: "Colubrine Band", ItemLevel: 295,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{champBonuses[1]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 2, MaxRank: 6, BonusID: champBonuses[1], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-s1-ring-276", Source: "bag", ItemID: 249620, Name: "Preyseeker's Band", ItemLevel: 276,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				Upgrade: &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 6, MaxRank: 6, CurrentSeason: false},
			},
			{
				InstanceID: "bag-mw-pestle", Source: "bag", ItemID: 272271, Name: "Bonedust Pestle", ItemLevel: 295,
				InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: Weapon1HMace, PrimaryStat: PrimaryStatIntellect,
				BonusIDs: []int{champBonuses[1]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 2, MaxRank: 6, BonusID: champBonuses[1], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-mw-s1-mace", Source: "bag", ItemID: 250500, Name: "Blooming Seedpod", ItemLevel: 276,
				InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: Weapon1HMace, PrimaryStat: PrimaryStatIntellect,
				Upgrade: &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 6, MaxRank: 6, CurrentSeason: false},
			},
		},
	}
	bmWin := map[int]upgrades.UpgradedItem{
		wowthing.SlotRing1:    {BaseItem: bmConsistent.EquippedItems[wowthing.SlotRing1], TargetRank: 6, TargetItemLvl: 308},
		wowthing.SlotRing2:    {BaseItem: bmConsistent.EquippedItems[wowthing.SlotRing2], TargetItemLvl: 295},
		wowthing.SlotMainHand: {BaseItem: bmConsistent.EquippedItems[wowthing.SlotMainHand], TargetItemLvl: 321},
	}
	bmCleanup := EvaluateBagCleanup(bmConsistent, bmWin, nil, upgrades.BudgetSummary{Affordable: true}, rules, nil)
	bmFlagged := make(map[string]BagCleanupItem, len(bmCleanup))
	for _, c := range bmCleanup {
		bmFlagged[c.InstanceID] = c
	}
	if _, ok := bmFlagged["bag-s1-ring-276"]; !ok {
		t.Fatalf("expected 276 S1 ring to be flagged on Brewmaster via 2nd-highest 308 max-potential ring in bags, got %+v", bmCleanup)
	}
	if _, ok := bmFlagged["bag-mw-s1-mace"]; !ok {
		t.Fatalf("expected 276 S1 Intellect mace to be flagged on Brewmaster against 308-max Mistweaver mace in bags, got %+v", bmCleanup)
	}
	if _, bad := bmFlagged["bag-mw-pestle"]; bad {
		t.Fatalf("expected best Mistweaver 308-max mace (bag-mw-pestle) to remain PROTECTED on Brewmaster")
	}

	// 5. Symmetric spec-scoped trinket evaluation:
	//    Character owns 2x Hero (321-max) Agility trinkets AND 2x Hero (321-max) Intellect trinkets,
	//    plus 1x Adventurer (282-max) Agility trinket and 1x Adventurer (282-max) Intellect trinket.
	//    BOTH Brewmaster and Mistweaver MUST flag BOTH Adventurer trinkets identically!
	//    Meanwhile, if Mistweaver does NOT have 2 Intellect trinkets >= 318, the Adventurer Intellect
	//    trinket MUST stay protected in BOTH Brewmaster AND Mistweaver!
	trinkChar := wowthing.CharacterProfile{
		Name:              "Ninjanda",
		ClassID:           10,
		ActiveSpecID:      268, // Brewmaster
		EquippedItemLevel: 315,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotTrinket1: {InstanceID: "eq-agi-1", ItemID: 270101, ItemLevel: 305, InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc, PrimaryStat: PrimaryStatAgility, Upgrade: &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6, CurrentSeason: true}},
			wowthing.SlotTrinket2: {InstanceID: "eq-agi-2", ItemID: 270102, ItemLevel: 305, InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc, PrimaryStat: PrimaryStatAgility, Upgrade: &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6, CurrentSeason: true}},
		},
		BagItems: []wowthing.GearItem{
			{InstanceID: "bag-int-1", Source: "bag", ItemID: 270201, ItemLevel: 305, InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc, PrimaryStat: PrimaryStatIntellect, Upgrade: &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6, CurrentSeason: true}},
			{InstanceID: "bag-int-2", Source: "bag", ItemID: 270202, ItemLevel: 305, InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc, PrimaryStat: PrimaryStatIntellect, Upgrade: &wowthing.UpgradeInfo{TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6, CurrentSeason: true}},
			{InstanceID: "bag-agi-adv", Source: "bag", ItemID: 251791, Name: "Holy Retributor's Order", ItemLevel: 266, InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc, PrimaryStat: PrimaryStatAgility, Upgrade: &wowthing.UpgradeInfo{TrackID: 971, TrackName: "Adventurer", CurrentRank: 1, MaxRank: 6, CurrentSeason: true}},
			{InstanceID: "bag-int-adv", Source: "bag", ItemID: 251788, Name: "Gift of Light", ItemLevel: 266, InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc, PrimaryStat: PrimaryStatIntellect, Upgrade: &wowthing.UpgradeInfo{TrackID: 971, TrackName: "Adventurer", CurrentRank: 1, MaxRank: 6, CurrentSeason: true}},
		},
	}
	trinkWin := map[int]upgrades.UpgradedItem{
		wowthing.SlotTrinket1: {BaseItem: trinkChar.EquippedItems[wowthing.SlotTrinket1], TargetRank: 1, TargetItemLvl: 305},
		wowthing.SlotTrinket2: {BaseItem: trinkChar.EquippedItems[wowthing.SlotTrinket2], TargetRank: 1, TargetItemLvl: 305},
	}
	bmTr := EvaluateBagCleanup(trinkChar, trinkWin, nil, upgrades.BudgetSummary{Affordable: true}, rules, nil)
	mwTrChar := trinkChar
	mwTrChar.ActiveSpecID = 270 // Mistweaver
	mwTr := EvaluateBagCleanup(mwTrChar, trinkWin, nil, upgrades.BudgetSummary{Affordable: true}, rules, nil)
	if len(bmTr) != 2 || len(mwTr) != 2 {
		t.Fatalf("expected symmetric cleanup of both 266 Adventurer trinkets in BM and MW, got bm=%+v mw=%+v", bmTr, mwTr)
	}
}

