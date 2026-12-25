package simc

import (
	"testing"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

func TestEvaluateBagCleanup_FlagsSafeItemsAndProtectsFodderAppearanceFlexAndOffSpec(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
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
	bagOutscaledVetRing := makeGear("bag-vet-ring", "bag", 5, wowthing.InvFinger, ItemClassArmor, ArmorMisc, PrimaryStatNone, 279011, "Veteran Ring", 972, "Veteran", vetBonuses, 4, 289, true)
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
			bagOutscaledVetRing,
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
		"bag-cloth":       "not-equippable",
		"bag-dup-trink":   "duplicate",
		"bag-champ-chest": "outscaled",
		"bag-vet-ring":    "outscaled",
		"bag-s1-chest":    "obsolete",
		"bag-champ-head":  "outscaled",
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
		"bag-champ-waist-1", // maxIlvl=308 is NOT outscaled by equipped Waist=305
		"bag-champ-ring",    // Champion ring (308 max) is within -22 stat-flex window of 321 ring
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

