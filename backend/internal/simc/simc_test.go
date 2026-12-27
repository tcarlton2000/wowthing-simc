package simc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

func sampleCharacter() wowthing.CharacterProfile {
	return wowthing.CharacterProfile{
		ID:                1,
		Name:              "Arthas",
		RealmName:         "Illidan",
		RealmSlug:         "illidan",
		Region:            "us",
		Level:             90,
		ClassID:           1, // Warrior (Plate)
		ClassName:         "Warrior",
		ClassSlug:         "warrior",
		RaceID:            1,
		RaceName:          "Human",
		RaceSlug:          "human",
		ActiveSpecID:      71, // Arms (2H)
		SpecName:          "Arms",
		SpecSlug:          "arms",
		Role:              "attack",
		Gold:              2000,
		TalentLoadoutCode: "CcEAAAAAAAAAAAAAAAAAAAAAAA",
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead: {
				InstanceID: "eq-1", Source: "equipped", Slot: wowthing.SlotHead,
				ItemID: 200001, Name: "Plate Helm", ItemLevel: 298,
				InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
				BonusIDs: []int{12003}, EnchantmentIDs: []int{7400}, GemIDs: []int{213455},
			},
			wowthing.SlotRing1: {
				InstanceID: "eq-11", Source: "equipped", Slot: wowthing.SlotRing1,
				ItemID: 200010, Name: "Embellished Ring A", ItemLevel: 305,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				IsEmbellished: true,
			},
			wowthing.SlotRing2: {
				InstanceID: "eq-12", Source: "equipped", Slot: wowthing.SlotRing2,
				ItemID: 200011, Name: "Embellished Ring B", ItemLevel: 305,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				IsEmbellished: true,
			},
			wowthing.SlotMainHand: {
				InstanceID: "eq-16", Source: "equipped", Slot: wowthing.SlotMainHand,
				ItemID: 200020, Name: "Great Axe", ItemLevel: 305,
				InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: Weapon2HAxe,
			},
		},
		BagItems: []wowthing.GearItem{
			// Legal plate bag helm
			{
				InstanceID: "bag-helm", Source: "bag", Slot: 1,
				ItemID: 200002, Name: "Upgraded Plate Helm", ItemLevel: 308,
				InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
			},
			// Illegal cloth helm (must be filtered out for Warrior!)
			{
				InstanceID: "bag-cloth", Source: "bag", Slot: 2,
				ItemID: 200003, Name: "Cloth Hood", ItemLevel: 321,
				InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorCloth,
			},
			// 3rd embellished item (cannot be worn simultaneously with Ring A + Ring B!)
			{
				InstanceID: "bag-emb-helm", Source: "bag", Slot: 3,
				ItemID: 200004, Name: "Embellished Plate Helm", ItemLevel: 321,
				InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
				IsEmbellished: true,
			},
			// Shield (Arms Warrior cannot use shield/offhand)
			{
				InstanceID: "bag-shield", Source: "bag", Slot: 4,
				ItemID: 200030, Name: "Bulwark Shield", ItemLevel: 321,
				InventoryType: wowthing.InvOffHand, ClassID: ItemClassArmor, SubclassID: ArmorShield,
			},
		},
		Currencies: map[int]wowthing.CurrencyBalance{},
	}
}

func TestGenerateRawRaidbotsSimc(t *testing.T) {
	char := sampleCharacter()
	out := GenerateRawRaidbotsSimc(char)

	for _, want := range []string{
		`warrior="Arthas"`,
		"level=90",
		"race=human",
		"region=us",
		"server=illidan",
		"spec=arms",
		"talents=CcEAAAAAAAAAAAAAAAAAAAAAAA",
		"head=,id=200001,enchant_id=7400,gem_id=213455,bonus_id=12003",
		"### Gear from Bags",
		"# head=,id=200002",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("raw .simc missing %q\n---\n%s", want, out)
		}
	}
}

func TestGenerateLegalLoadouts_EnforcesArmorWeaponsAndEmbellishments(t *testing.T) {
	char := sampleCharacter()
	rules := upgrades.DefaultMidnightSeason2Rules()

	res := GenerateLegalLoadouts(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 100,
	})

	if len(res.Candidates) == 0 {
		t.Fatalf("expected legal candidates, got 0")
	}

	for _, cand := range res.Candidates {
		embCount := 0
		for slot, u := range cand.Slots {
			if u.BaseItem.ItemID == 200003 {
				t.Fatalf("illegal cloth helm included for plate warrior")
			}
			if u.BaseItem.ItemID == 200030 || slot == wowthing.SlotOffHand {
				t.Fatalf("illegal off-hand/shield paired with 2H Arms warrior")
			}
			if u.BaseItem.IsEmbellished {
				embCount++
			}
		}
		if embCount > 2 {
			t.Fatalf("loadout exceeded 2-embellishment limit: %d", embCount)
		}
	}
	// Specifically: only eq-1 and bag-helm are legal with 2 embellished rings (2 candidates total).
	if len(res.Candidates) != 2 {
		t.Fatalf("expected exactly 2 legal loadouts (eq-1 or bag-helm), got %d", len(res.Candidates))
	}
}

func TestRunner_MockSimcExecutionAndCancellation(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Fake simc script that parses json2=... from input file and writes valid SimulationCraft JSON2 report.
	fakeSimc := filepath.Join(tmpDir, "fake-simc")
	script := `#!/bin/sh
if [ "$1" = "display_build=1" ]; then
  echo "SimulationCraft 1200-01 for World of Warcraft 12.0.0"
  exit 0
fi
INPUT="$1"
JSON_OUT=$(grep '^json2=' "$INPUT" | head -n1 | cut -d= -f2-)
cat <<'EOF' > "$JSON_OUT"
{
  "sim": {
    "players": [
      {"name": "Arthas", "collected_data": {"dps": {"mean": 100000.0}}}
    ],
    "profilesets": {
      "results": [
        {"name": "c_1", "mean": 108500.0},
        {"name": "c_2", "mean": 100000.0}
      ]
    }
  }
}
EOF
exit 0
`
	if err := os.WriteFile(fakeSimc, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake-simc: %v", err)
	}

	runner := &Runner{SimcBin: fakeSimc, Threads: 2, Timeout: 10 * time.Second}
	ver, err := runner.CheckVersion(context.Background())
	if err != nil || !strings.Contains(ver, "SimulationCraft") {
		t.Fatalf("CheckVersion failed: ver=%q err=%v", ver, err)
	}

	char := sampleCharacter()
	rules := upgrades.DefaultMidnightSeason2Rules()
	res, err := runner.RunOptimization(context.Background(), char, rules, DefaultSimSettings(), OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 50,
	}, nil)
	if err != nil {
		t.Fatalf("RunOptimization failed: %v", err)
	}
	if res.BaselineDPS != 100000.0 || res.Winning.MeanDPS != 108500.0 {
		t.Fatalf("unexpected DPS result: baseline=%.1f winning=%.1f", res.BaselineDPS, res.Winning.MeanDPS)
	}
	if res.Winning.WinningSimc == "" {
		t.Fatalf("expected winning .simc string")
	}

	// 2. Cancellation test (AC-008): slow fake simc must terminate cleanly within 2 seconds.
	slowSimc := filepath.Join(tmpDir, "slow-simc")
	if err := os.WriteFile(slowSimc, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("write slow-simc: %v", err)
	}
	slowRunner := &Runner{SimcBin: slowSimc, Threads: 1, Timeout: 15 * time.Second}
	cancelCtx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err = slowRunner.RunOptimization(cancelCtx, char, rules, DefaultSimSettings(), OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 50,
	}, nil)
	elapsed := time.Since(start)
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("cancellation took too long: %s", elapsed)
	}

	// 3. Non-zero exit test
	failSimc := filepath.Join(tmpDir, "fail-simc")
	if err := os.WriteFile(failSimc, []byte("#!/bin/sh\necho 'boom stderr' >&2\nexit 2\n"), 0o755); err != nil {
		t.Fatalf("write fail-simc: %v", err)
	}
	failRunner := &Runner{SimcBin: failSimc, Threads: 1, Timeout: 5 * time.Second}
	_, err = failRunner.RunOptimization(context.Background(), char, rules, DefaultSimSettings(), OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 50,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "boom stderr") {
		t.Fatalf("expected stderr diagnostic on simc failure, got %v", err)
	}
}

func TestParseSpellQueryTalentsAndNodeConversion(t *testing.T) {
	sample := `SimulationCraft 1210-01 for World of Warcraft 12.1.5.70529 Live
Name         : Burning Rush
Entry        : 91460
Node         : 71949
Definition   : 96462
Tree         : class (1)
Class        : warlock
Max Rank     : 1
Spell        : 111400

Name         : Summon Demonic Tyrant
Entry        : 91500
Node         : 72000
Tree         : spec (2)
Class        : warlock
Spec         : demonology (266)
Max Rank     : 1
Spell        : 265187

Name         : Diabolic Ritual
Entry        : 95001
Node         : 99001
Tree         : hero (3)
Class        : warlock
Spec         : demonology (266)
Max Rank     : 1
Spell        : 428514
`
	defs := parseSpellQueryTalents(sample)
	if len(defs) != 3 {
		t.Fatalf("expected 3 parsed talent defs, got %d", len(defs))
	}
	if defs[0].EntryID != 91460 || defs[0].NodeID != 71949 || defs[0].Tree != "class" || defs[0].SpellID != 111400 {
		t.Fatalf("unexpected def[0]: %+v", defs[0])
	}
	if defs[1].SpecID != 266 || defs[1].Tree != "spec" || defs[2].Tree != "hero" {
		t.Fatalf("unexpected spec/hero defs: %+v / %+v", defs[1], defs[2])
	}

	// Verify header emits class_talents/spec_talents/hero_talents when Fallback* fields are populated.
	ch := sampleCharacter()
	ch.FallbackClassTalents = "91460:1"
	ch.FallbackSpecTalents = "91500:1"
	ch.FallbackHeroTalents = "95001:1"
	out := GenerateRawRaidbotsSimc(ch)
	if strings.Contains(out, "talents=CcE") {
		t.Fatalf("expected stale talents= hash to be replaced by fallback entry lists:\n%s", out)
	}
	for _, want := range []string{"class_talents=91460:1", "spec_talents=91500:1", "hero_talents=95001:1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in generated simc:\n%s", want, out)
		}
	}

	// Verify buildCompleteHeroTree fills missing nodes from the active hero Subtree up to 13 points.
	allDefs := make([]SimcTalentDef, 0, 14)
	for i := 0; i < 13; i++ {
		allDefs = append(allDefs, SimcTalentDef{
			EntryID: 125000 + i, NodeID: 101200 + i, SubtreeID: 66, MaxRank: 1, Tree: "hero",
		})
	}
	// Extra node from another hero subtree (must NOT be mixed in!)
	allDefs = append(allDefs, SimcTalentDef{
		EntryID: 126000, NodeID: 102000, SubtreeID: 64, MaxRank: 1, Tree: "hero",
	})
	matchedHero := allDefs[:9]
	ranks := map[int]int{}
	for _, d := range matchedHero {
		ranks[d.EntryID] = 1
	}
	completed := buildCompleteHeroTree(matchedHero, ranks, allDefs)
	if len(completed) != 13 {
		t.Fatalf("expected 13 completed hero talents from subtree 66, got %d: %v", len(completed), completed)
	}
	for _, tok := range completed {
		if strings.HasPrefix(tok, "126000:") {
			t.Fatalf("mixed node from different hero subtree 64 into subtree 66: %v", completed)
		}
	}
}

func TestRegression_NoNegativeDPS_NoTrinketDowngrade_MaxFreeOffhand(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	advBonuses := []int{11001, 11002, 11003, 11004, 11005, 11006}
	champBonuses := []int{12001, 12002, 12003, 12004, 12005, 12006}

	// Reproduces user's exact scenario:
	// - Equipped Lost Idol of the Hash'ey (292) + Bag copy of Lost Idol (Adventurer 1/6 266 -> 282)
	// - Equipped 305 2H Staff + Bag 305 1H Blade + Bag Champion 2/6 (295) Off-Hand (must jump straight to 305!)
	char := wowthing.CharacterProfile{
		ID: 42, Name: "Cieta", RealmName: "Illidan", RealmSlug: "illidan", Region: "us",
		Level: 90, ClassID: 9, ClassSlug: "warlock", RaceSlug: "human",
		ActiveSpecID: 266, SpecName: "Demonology", SpecSlug: "demonology", Role: "spell",
		Gold: 5000,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotTrinket1: {
				InstanceID: "eq-13", Source: "equipped", Slot: wowthing.SlotTrinket1,
				ItemID: 250100, Name: "Lost Idol of the Hash'ey", ItemLevel: 292,
				InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
			},
			wowthing.SlotTrinket2: {
				InstanceID: "eq-14", Source: "equipped", Slot: wowthing.SlotTrinket2,
				ItemID: 250101, Name: "Other Trinket", ItemLevel: 305,
				InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
			},
			wowthing.SlotMainHand: {
				InstanceID: "eq-16", Source: "equipped", Slot: wowthing.SlotMainHand,
				ItemID: 250200, Name: "Enshrined Ceremonial Scepter", ItemLevel: 305,
				InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: WeaponStaff,
			},
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-idol-low", Source: "bag", Slot: 1,
				ItemID: 250100, Name: "Lost Idol of the Hash'ey", ItemLevel: 266,
				InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{advBonuses[0]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 971, TrackName: "Adventurer", CurrentRank: 1, MaxRank: 6, BonusID: advBonuses[0], TrackBonusIDs: advBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-blade", Source: "bag", Slot: 2,
				ItemID: 250201, Name: "Preyhunter's Ritual Blade", ItemLevel: 305,
				InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponDagger,
			},
			{
				InstanceID: "bag-horn", Source: "bag", Slot: 3,
				ItemID: 250202, Name: "Soulsinger's Horn", ItemLevel: 295,
				InventoryType: wowthing.InvHeldInOffHand, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{champBonuses[1]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 2, MaxRank: 6, BonusID: champBonuses[1], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
		},
		Currencies: map[int]wowthing.CurrencyBalance{},
	}

	gen := GenerateLegalLoadouts(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeGoldOnly,
		MaxCombinations: 100,
	})

	if len(gen.Candidates) == 0 {
		t.Fatalf("expected legal candidates")
	}

	sawOffhand305 := false
	for _, cand := range gen.Candidates {
		for _, u := range cand.Slots {
			// Must NEVER select the strictly inferior bag copy (266->282) when equipped copy is 292.
			if u.BaseItem.InstanceID == "bag-idol-low" {
				t.Fatalf("dominated bag trinket Lost Idol (282) must not be selected over equipped 292 copy")
			}
			// Off-hand Soulsinger's Horn must collapse 0-crest upgrades straight to 305 (Champion 5/6), never 295/298/302!
			if u.BaseItem.InstanceID == "bag-horn" {
				if u.TargetItemLvl != 305 || u.TargetRank != 5 {
					t.Fatalf("expected Soulsinger's Horn to upgrade straight to 305 (rank 5) via 305 2H discount, got ilvl=%d rank=%d", u.TargetItemLvl, u.TargetRank)
				}
				sawOffhand305 = true
			}
		}
	}
	if !sawOffhand305 {
		t.Fatalf("expected MH+OH candidate with Soulsinger's Horn at 305")
	}

	// Verify Runner NEVER returns a negative DPS gain when every candidate sims lower than baseline!
	tmpDir := t.TempDir()
	fakeSimc := filepath.Join(tmpDir, "fake-simc")
	script := `#!/bin/sh
JSON_OUT=$(grep '^json2=' "$1" | head -n1 | cut -d= -f2-)
cat <<'EOF' > "$JSON_OUT"
{
  "sim": {
    "players": [{"name": "Cieta", "collected_data": {"dps": {"mean": 160711.0}}}],
    "profilesets": {"results": [{"name": "c_1", "mean": 160498.0}, {"name": "c_2", "mean": 160200.0}]}
  }
}
EOF
exit 0
`
	if err := os.WriteFile(fakeSimc, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake-simc: %v", err)
	}
	runner := &Runner{SimcBin: fakeSimc, Threads: 2, Timeout: 10 * time.Second}
	res, err := runner.RunOptimization(context.Background(), char, rules, DefaultSimSettings(), OptimizeOptions{
		Mode:            upgrades.ModeGoldOnly,
		MaxCombinations: 50,
	}, nil)
	if err != nil {
		t.Fatalf("RunOptimization: %v", err)
	}
	if res.Winning.CandidateID != "baseline" || res.Winning.DPSDelta < 0 || len(res.Winning.Swaps) != 0 {
		t.Fatalf("expected baseline winner with 0 delta and 0 swaps when candidates lose DPS, got %+v", res.Winning)
	}

	// Verify unordered trinket/ring pair alignment: higher-ilvl eq-14 (305) stays in SlotTrinket2 and
	// lower-ilvl eq-13 (292) stays in SlotTrinket1 (zero phantom slot-shuffling swaps!).
	for _, cand := range gen.Candidates {
		if cand.Slots[wowthing.SlotTrinket1].BaseItem.InstanceID != "eq-13" ||
			cand.Slots[wowthing.SlotTrinket2].BaseItem.InstanceID != "eq-14" {
			t.Fatalf("expected equipped trinkets to stay in their original slots (eq-13 in trinket1, eq-14 in trinket2), got t1=%s t2=%s",
				cand.Slots[wowthing.SlotTrinket1].BaseItem.InstanceID,
				cand.Slots[wowthing.SlotTrinket2].BaseItem.InstanceID)
		}
	}
}

func TestRunner_BisectsAndSkipsCrashingProfileset(t *testing.T) {
	tmpDir := t.TempDir()
	// Fake simc that segfaults (emulates SIGSEGV via stderr + non-zero exit) whenever item id=299999 appears!
	fakeSimc := filepath.Join(tmpDir, "segfault-simc")
	script := `#!/bin/sh
INPUT="$1"
if grep -q "id=299999" "$INPUT"; then
  echo "signal: segmentation fault" >&2
  exit 139
fi
JSON_OUT=$(grep '^json2=' "$INPUT" | head -n1 | cut -d= -f2-)
cat <<'EOF' > "$JSON_OUT"
{
  "sim": {
    "players": [{"name": "Test", "collected_data": {"dps": {"mean": 100000.0}}}],
    "profilesets": {"results": [{"name": "c_1", "mean": 105000.0}, {"name": "c_2", "mean": 103000.0}]}
  }
}
EOF
exit 0
`
	if err := os.WriteFile(fakeSimc, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake-simc: %v", err)
	}

	char := sampleCharacter()
	char.BagItems = []wowthing.GearItem{
		{InstanceID: "bag-good", Source: "bag", Slot: 1, ItemID: 200002, Name: "Good Helm", ItemLevel: 308, InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
		{InstanceID: "bag-crash", Source: "bag", Slot: 2, ItemID: 299999, Name: "Buggy Trinket", ItemLevel: 308, InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
	}

	runner := &Runner{SimcBin: fakeSimc, Threads: 2, Timeout: 10 * time.Second}
	res, err := runner.RunOptimization(context.Background(), char, upgrades.DefaultMidnightSeason2Rules(), DefaultSimSettings(), OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 50,
	}, nil)
	if err != nil {
		t.Fatalf("expected bisection recovery to succeed, got err: %v", err)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "Buggy Trinket") {
		t.Fatalf("expected warning naming skipped crashing item 'Buggy Trinket', got %v", res.Warnings)
	}
}

func TestRegression_BrewmasterPrimaryStatWeapons_2HvsDWScore_UniqueRings(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}

	// Reproduces Ninjanda Brewmaster Monk (specID=268, Agility):
	// - Logged out wearing Mistweaver Intellect weapons (Bonedust Pestle + Soulsinger's Horn)
	// - Bags contain Intellect 1H (Runic Moonbrand), Agility 2H (Organ Piercer's Briarspear),
	//   AND duplicate copies of non-crafted Preyhunter's Band (275526).
	char := wowthing.CharacterProfile{
		ID: 99, Name: "Ninjanda", RealmName: "Thunderhorn", RealmSlug: "thunderhorn", Region: "us",
		Level: 90, ClassID: 10, ClassSlug: "monk", RaceSlug: "void_elf",
		ActiveSpecID: 268, SpecName: "Brewmaster", SpecSlug: "brewmaster", Role: "tank",
		EquippedItemLevel: 295, Gold: 5000,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotRing1: {
				InstanceID: "eq-11", Source: "equipped", Slot: wowthing.SlotRing1,
				ItemID: 275526, Name: "Preyhunter's Band", ItemLevel: 305,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
			},
			wowthing.SlotRing2: {
				InstanceID: "eq-12", Source: "equipped", Slot: wowthing.SlotRing2,
				ItemID: 279010, Name: "Ula'tek's Bind", ItemLevel: 292,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
			},
			wowthing.SlotMainHand: {
				InstanceID: "eq-16", Source: "equipped", Slot: wowthing.SlotMainHand,
				ItemID: 272270, Name: "Bonedust Pestle", ItemLevel: 295,
				InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: Weapon1HMace,
				PrimaryStat: PrimaryStatIntellect,
			},
			wowthing.SlotOffHand: {
				InstanceID: "eq-17", Source: "equipped", Slot: wowthing.SlotOffHand,
				ItemID: 272275, Name: "Soulsinger's Horn", ItemLevel: 295,
				InventoryType: wowthing.InvHeldInOffHand, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				PrimaryStat: PrimaryStatIntellect,
			},
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-runic", Source: "bag", Slot: 1,
				ItemID: 277880, Name: "Runic Moonbrand", ItemLevel: 292,
				InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: Weapon1HAxe,
				PrimaryStat: PrimaryStatIntellect,
				BonusIDs:    []int{champBonuses[0]},
				Upgrade:     &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 1, MaxRank: 6, BonusID: champBonuses[0], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-briarspear", Source: "bag", Slot: 2,
				ItemID: 249669, Name: "Organ Piercer's Briarspear", ItemLevel: 285,
				InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: WeaponPolearm,
				PrimaryStat: PrimaryStatAgility,
			},
			{
				InstanceID: "bag-band-dup", Source: "bag", Slot: 3,
				ItemID: 275526, Name: "Preyhunter's Band", ItemLevel: 292,
				InventoryType: wowthing.InvFinger, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				BonusIDs: []int{champBonuses[0]},
				Upgrade:  &wowthing.UpgradeInfo{TrackID: 973, TrackName: "Champion", CurrentRank: 1, MaxRank: 6, BonusID: champBonuses[0], TrackBonusIDs: champBonuses, CurrentSeason: true},
			},
			{
				InstanceID: "bag-int-trinket", Source: "bag", Slot: 4,
				ItemID: 290001, Name: "Pure Intellect Trinket", ItemLevel: 305,
				InventoryType: wowthing.InvTrinket, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				PrimaryStat: PrimaryStatIntellect,
			},
		},
		Currencies: map[int]wowthing.CurrencyBalance{},
	}

	gen := GenerateLegalLoadouts(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeGoldOnly,
		MaxCombinations: 50,
	})
	if len(gen.Candidates) == 0 {
		t.Fatalf("expected legal loadouts for Brewmaster Monk")
	}
	for _, cand := range gen.Candidates {
		// Must choose Agility Briarspear and NEVER Intellect Bonedust Pestle / Runic Moonbrand.
		mh := cand.Slots[wowthing.SlotMainHand]
		if mh.BaseItem.ItemID != 249669 {
			t.Fatalf("expected Agility 2H Organ Piercer's Briarspear (249669), got %s (%d)", mh.BaseItem.Name, mh.BaseItem.ItemID)
		}
		if _, hasOH := cand.Slots[wowthing.SlotOffHand]; hasOH {
			t.Fatalf("expected empty off_hand with 2H Polearm")
		}
		// Must NEVER equip two Preyhunter's Bands simultaneously.
		r1 := cand.Slots[wowthing.SlotRing1]
		r2 := cand.Slots[wowthing.SlotRing2]
		if r1.BaseItem.ItemID == 275526 && r2.BaseItem.ItemID == 275526 {
			t.Fatalf("illegal duplicate Unique-Equipped Preyhunter's Band in finger1 and finger2")
		}
		// Must skip pure Intellect bag trinkets for Agility spec.
		for _, u := range cand.Slots {
			if u.BaseItem.ItemID == 290001 {
				t.Fatalf("pure Intellect bag trinket should be filtered for Agility Brewmaster")
			}
		}
	}

	// Verify Stage 0 WeaponComboKey scoring: when a character has BOTH Agility 2H and two Agility 1Hs,
	// 2H with higher Stage 0 DPS delta (+12000) must beat 1H+1H (+4000) without double-counting!
	char.BagItems = append(char.BagItems,
		wowthing.GearItem{
			InstanceID: "bag-agi-1h-a", Source: "bag", Slot: 5,
			ItemID: 280001, Name: "Agility Fist A", ItemLevel: 295,
			InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponFist,
			PrimaryStat: PrimaryStatAgility,
		},
		wowthing.GearItem{
			InstanceID: "bag-agi-1h-b", Source: "bag", Slot: 6,
			ItemID: 280002, Name: "Agility Fist B", ItemLevel: 295,
			InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponFist,
			PrimaryStat: PrimaryStatAgility,
		},
	)
	screenCands, candToKey := BuildSingleSlotScreenCandidates(char, rules, OptimizeOptions{Mode: upgrades.ModeExisting})
	saw2HKey := false
	sawDWKey := false
	scores := map[string]float64{}
	for _, sc := range screenCands {
		key := candToKey[sc.ID]
		if strings.HasPrefix(key, "w:bag-briarspear@") {
			saw2HKey = true
			scores[key] = 12000.0
		} else if strings.HasPrefix(key, "w:bag-agi-1h-") {
			sawDWKey = true
			scores[key] = 4000.0
		}
	}
	if !saw2HKey || !sawDWKey {
		t.Fatalf("expected Stage 0 to screen both 2H and DW weapon combos (saw2H=%v sawDW=%v)", saw2HKey, sawDWKey)
	}
	scoredGen := GenerateLegalLoadoutsWithScores(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 1,
	}, scores)
	if len(scoredGen.Candidates) != 1 || scoredGen.Candidates[0].Slots[wowthing.SlotMainHand].BaseItem.ItemID != 249669 {
		t.Fatalf("expected 2H Briarspear (+12000 delta) to beat DW (+4000 delta), got %+v", scoredGen.Candidates)
	}

	// Verify Stage0ReferenceCharacter substitutes a legal on-spec 2H weapon when an Arms Warrior
	// is logged out wearing an illegal 1H weapon (so Stage 0 doesn't score necks/rings on a crippled weapon!).
	armsChar := sampleCharacter()
	armsChar.EquippedItems[wowthing.SlotMainHand] = wowthing.GearItem{
		InstanceID: "eq-1h", Source: "equipped", Slot: wowthing.SlotMainHand,
		ItemID: 272267, Name: "Unconfined Labrys", ItemLevel: 292,
		InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: Weapon1HAxe,
		PrimaryStat: PrimaryStatStrength,
	}
	armsChar.BagItems = append(armsChar.BagItems, wowthing.GearItem{
		InstanceID: "bag-2h", Source: "bag", Slot: 10,
		ItemID: 272274, Name: "Realm Splitter", ItemLevel: 292,
		InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: Weapon2HAxe,
		PrimaryStat: PrimaryStatStrength,
	})
	refChar := Stage0ReferenceCharacter(armsChar, rules, OptimizeOptions{Mode: upgrades.ModeGoldOnly})
	if refChar.EquippedItems[wowthing.SlotMainHand].ItemID != 272274 {
		t.Fatalf("expected Stage0ReferenceCharacter to substitute legal 2H Realm Splitter (272274), got %+v", refChar.EquippedItems[wowthing.SlotMainHand])
	}

	// Verify Raidbots-matching DungeonSlice defaults and Midnight expansion options.
	ds := SimSettings{FightStyle: "DungeonSlice", Targets: 5, DurationSec: 0}.Sanitize()
	if ds.Targets != 1 || ds.DurationSec != 360 {
		t.Fatalf("expected DungeonSlice to sanitize to targets=1 duration=360, got targets=%d duration=%d", ds.Targets, ds.DurationSec)
	}
	simcText := GenerateProfilesetSimc(armsChar, ds, nil, 4, 0.2, 0, "/tmp/out.json")
	for _, want := range []string{
		"fight_style=DungeonSlice",
		"desired_targets=1",
		"max_time=360",
		"optimize_expressions=1",
	} {
		if !strings.Contains(simcText, want) {
			t.Fatalf("expected Raidbots-matching option %q in generated simc", want)
		}
	}
}

func TestRunner_MockQELiveHealingOptimization(t *testing.T) {
	tmpDir := t.TempDir()
	fakeNode := filepath.Join(tmpDir, "fake-node")
	fakeBundle := filepath.Join(tmpDir, "qe-runner.cjs")
	if err := os.WriteFile(fakeBundle, []byte("// mock bundle\n"), 0o644); err != nil {
		t.Fatalf("write fake bundle: %v", err)
	}
	script := `#!/bin/sh
if [ "$2" = "--version" ]; then
  echo "qe-live-runner 1.0"
  exit 0
fi
cat <<'EOF'
{
  "engine": "qe-live",
  "metric": "hps",
  "contentType": "Raid",
  "modelName": "Mistweaver Monk (Conduit of the Celestials)",
  "baselineScore": 420000.0,
  "candidateScores": {
    "c_1": 438500.0,
    "c_2": 419000.0
  }
}
EOF
exit 0
`
	if err := os.WriteFile(fakeNode, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake-node: %v", err)
	}

	healer := wowthing.CharacterProfile{
		ID: 77, Name: "Ninjanda", RealmName: "Thunderhorn", RealmSlug: "thunderhorn", Region: "us",
		Level: 90, ClassID: 10, ClassSlug: "monk", RaceName: "Void Elf", RaceSlug: "void_elf",
		ActiveSpecID: 270, SpecName: "Mistweaver", SpecSlug: "mistweaver", Role: "heal",
		Gold: 2000,
		AvailableSpecs: []wowthing.SpecBuild{
			{SpecID: 270, SpecName: "Mistweaver", Role: "heal", HeroTreeName: "Conduit of the Celestials"},
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead: {
				InstanceID: "eq-1", Source: "equipped", Slot: wowthing.SlotHead,
				ItemID: 271519, Name: "Leather Helm", ItemLevel: 295,
				InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
			},
			wowthing.SlotMainHand: {
				InstanceID: "eq-16", Source: "equipped", Slot: wowthing.SlotMainHand,
				ItemID: 272270, Name: "Bonedust Pestle", ItemLevel: 295,
				InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: Weapon1HMace,
				PrimaryStat: PrimaryStatIntellect,
			},
			wowthing.SlotOffHand: {
				InstanceID: "eq-17", Source: "equipped", Slot: wowthing.SlotOffHand,
				ItemID: 272275, Name: "Soulsinger's Horn", ItemLevel: 295,
				InventoryType: wowthing.InvHeldInOffHand, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
				PrimaryStat: PrimaryStatIntellect,
			},
		},
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-helm", Source: "bag", Slot: 1,
				ItemID: 271520, Name: "Better Leather Helm", ItemLevel: 305,
				InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
			},
		},
		Currencies: map[int]wowthing.CurrencyBalance{},
	}

	runner := &Runner{NodeBin: fakeNode, QERunnerScript: fakeBundle, Timeout: 10 * time.Second}
	ver, err := runner.CheckQEVersion(context.Background())
	if err != nil || !strings.Contains(ver, "qe-live-runner") {
		t.Fatalf("CheckQEVersion failed: ver=%q err=%v", ver, err)
	}

	settings := DefaultSimSettings()
	settings.Engine = "qe-live"
	settings.ContentType = "Raid"

	res, err := runner.RunOptimization(context.Background(), healer, upgrades.DefaultMidnightSeason2Rules(), settings, OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 50,
	}, nil)
	if err != nil {
		t.Fatalf("RunOptimization (qe-live): %v", err)
	}
	if res.Engine != "qe-live" || res.Metric != "hps" || res.ContentType != "Raid" {
		t.Fatalf("unexpected QE result metadata: engine=%q metric=%q content=%q", res.Engine, res.Metric, res.ContentType)
	}
	if res.BaselineDPS != 420000.0 || res.Winning.MeanDPS != 438500.0 {
		t.Fatalf("unexpected HPS scores: baseline=%.1f winning=%.1f", res.BaselineDPS, res.Winning.MeanDPS)
	}
	if !strings.Contains(res.ModelName, "Mistweaver Monk") {
		t.Fatalf("expected Mistweaver modelName, got %q", res.ModelName)
	}
}

func TestRunner_ExitZeroMissingReportDiagnosticsAndBisection(t *testing.T) {
	tmpDir := t.TempDir()

	// Case A: Baseline exits 0 with an Initialization error and does not write report.json.
	// Runner must surface the actual simc diagnostic instead of "no such file or directory".
	baselineFailSimc := filepath.Join(tmpDir, "simc-baseline-init-err")
	scriptA := `#!/bin/sh
echo "Error: Initialization error: Player 'Andazari': Player Andazari has no weapon equipped in the Main-Hand slot." >&2
exit 0
`
	if err := os.WriteFile(baselineFailSimc, []byte(scriptA), 0o755); err != nil {
		t.Fatalf("write mock simc A: %v", err)
	}
	char := sampleCharacter()
	char.Name = "Andazari"
	runnerA := &Runner{SimcBin: baselineFailSimc, Threads: 2, Timeout: 10 * time.Second}
	_, err := runnerA.RunOptimization(context.Background(), char, upgrades.DefaultMidnightSeason2Rules(), DefaultSimSettings(), OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 10,
	}, nil)
	if err == nil {
		t.Fatal("expected RunOptimization to fail when simc exits 0 without report.json")
	}
	if !strings.Contains(err.Error(), "Initialization error") || !strings.Contains(err.Error(), "no weapon equipped") {
		t.Fatalf("expected surfaced simc init error, got: %v", err)
	}

	// Case B: Baseline succeeds, but one specific bag item causes simc to exit 0 without report.json.
	// Runner must bisect, skip only the bad item with a warning, and finish cleanly.
	profilesetFailSimc := filepath.Join(tmpDir, "simc-profileset-init-err")
	scriptB := `#!/bin/sh
INPUT="$1"
JSON_OUT=$(grep '^json2=' "$INPUT" | sed 's/^json2=//')
if grep -q 'id=999999' "$INPUT"; then
  echo "Error: Initialization error: Profileset item id=999999 invalid." >&2
  exit 0
fi
PROFILESETS=$(grep '^profileset\."' "$INPUT" | sed 's/^profileset\."\([^"]*\)".*/\1/' | sort -u)
RESULTS=""
SEP=""
for ps in $PROFILESETS; do
  RESULTS="${RESULTS}${SEP}{\"name\":\"${ps}\",\"mean\":155000.0}"
  SEP=","
done
cat > "$JSON_OUT" <<EOF
{"sim":{"players":[{"name":"Andazari","collected_data":{"dps":{"mean":150000.0}}}],"profilesets":{"results":[${RESULTS}]}}}
EOF
exit 0
`
	if err := os.WriteFile(profilesetFailSimc, []byte(scriptB), 0o755); err != nil {
		t.Fatalf("write mock simc B: %v", err)
	}
	charB := sampleCharacter()
	charB.Name = "Andazari"
	charB.BagItems = append(charB.BagItems,
		wowthing.GearItem{
			InstanceID: "bag-good-helm", Source: "bag", Slot: 2,
			ItemID: 271520, Name: "Good Helm", ItemLevel: 300,
			InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		},
		wowthing.GearItem{
			InstanceID: "bag-bad-helm", Source: "bag", Slot: 3,
			ItemID: 999999, Name: "Broken Helm", ItemLevel: 305,
			InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		},
	)
	runnerB := &Runner{SimcBin: profilesetFailSimc, Threads: 2, Timeout: 10 * time.Second}
	res, err := runnerB.RunOptimization(context.Background(), charB, upgrades.DefaultMidnightSeason2Rules(), DefaultSimSettings(), OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 20,
	}, nil)
	if err != nil {
		t.Fatalf("expected bisection to recover from bad profileset item, got err: %v", err)
	}
	if len(res.Warnings) == 0 {
		t.Fatalf("expected warning about skipped Broken Helm candidate, got none")
	}
	if res.Winning.MeanDPS != 155000.0 {
		t.Fatalf("expected Good Helm candidate to win with 155000 DPS, got %.1f", res.Winning.MeanDPS)
	}

	// Case C: ValidateTalentHash catches exit-0 talent parse errors printed to stdout/stderr.
	talentErrSimc := filepath.Join(tmpDir, "simc-talent-err")
	scriptC := `#!/bin/sh
echo "Error: Player 'Andazari': Failed to parse talent loadout hash."
exit 0
`
	if err := os.WriteFile(talentErrSimc, []byte(scriptC), 0o755); err != nil {
		t.Fatalf("write mock simc C: %v", err)
	}
	charC := sampleCharacter()
	charC.TalentLoadoutCode = "INVALID_HASH"
	runnerC := &Runner{SimcBin: talentErrSimc, Threads: 1, Timeout: 10 * time.Second}
	if err := runnerC.ValidateTalentHash(context.Background(), charC); err == nil {
		t.Fatal("expected ValidateTalentHash to return error on exit-0 talent parse error")
	}

	// Case D: Death Knight / Demon Hunter / Scourge slugs normalize to valid SimulationCraft keywords.
	dk := sampleCharacter()
	dk.Name = "Andazari"
	dk.ClassSlug = "death_knight"
	dk.RaceSlug = "scourge"
	dk.SpecSlug = "blood"
	dkSimc := GenerateRawRaidbotsSimc(dk)
	if !strings.Contains(dkSimc, "deathknight=\"Andazari\"\n") {
		t.Fatalf("expected deathknight actor keyword in generated simc, got:\n%s", dkSimc)
	}
	if !strings.Contains(dkSimc, "race=undead\n") {
		t.Fatalf("expected race=undead in generated simc, got:\n%s", dkSimc)
	}
}

func TestCatalystOptimizerAndRedirectedBaseStatsSimc(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}
	champBonuses := []int{12831, 12832, 12833, 12834, 12835, 12836}

	char := sampleCharacter()
	char.ClassID = 1 // Warrior
	char.Currencies[upgrades.CatalystCurrencyID] = wowthing.CurrencyBalance{
		CurrencyID: upgrades.CatalystCurrencyID, Name: upgrades.CatalystCurrencyName, Quantity: 2,
	}
	char.EquippedItems[wowthing.SlotHead] = wowthing.GearItem{
		InstanceID: "eq-head", Source: "equipped", Slot: wowthing.SlotHead,
		ItemID: 270378, Name: "Venomous Warmonger's Faceplate", ItemLevel: 305,
		InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	char.EquippedItems[wowthing.SlotShoulders] = wowthing.GearItem{
		InstanceID: "eq-sh", Source: "equipped", Slot: wowthing.SlotShoulders,
		ItemID: 270380, Name: "Venomous Warmonger's Spaulders", ItemLevel: 305,
		InventoryType: wowthing.InvShoulders, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	char.EquippedItems[wowthing.SlotChest] = wowthing.GearItem{
		InstanceID: "eq-chest", Source: "equipped", Slot: wowthing.SlotChest,
		ItemID: 270375, Name: "Champion Plate Chest", ItemLevel: 298,
		InventoryType: wowthing.InvChest, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		BonusIDs: []int{champBonuses[2]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 973, TrackName: "Champion", CurrentRank: 3, MaxRank: 6,
			BonusID: champBonuses[2], TrackBonusIDs: champBonuses, CurrentSeason: true,
		},
	}
	char.BagItems = nil

	gen := GenerateLegalLoadouts(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeGoldOnly,
		MaxCombinations: 50,
		Catalyst: upgrades.CatalystOptions{
			Enabled:  true,
			MinTrack: "Hero",
		},
	})

	var twoPcCand *CandidateLoadout
	for i := range gen.Candidates {
		c := &gen.Candidates[i]
		if c.Budget.CatalystChargesSpent == 2 {
			twoPcCand = c
		}
		// Champion chest must never be catalyzed, and 0 crests must be spent in ModeGoldOnly.
		if c.Slots[wowthing.SlotChest].Catalyzed {
			t.Fatalf("Champion chest should not be catalyzed under MinTrack=Hero: %+v", c.Slots[wowthing.SlotChest])
		}
		for _, spent := range c.Budget.CrestsSpent {
			if spent > 0 {
				t.Fatalf("expected 0 crests spent in ModeGoldOnly + Catalyst, got %+v", c.Budget.CrestsSpent)
			}
		}
	}
	if twoPcCand == nil {
		t.Fatalf("expected a 2-piece catalyzed Hero loadout (Head + Shoulders), got %d candidates", len(gen.Candidates))
	}

	// Verify profileset generation emits tier IDs + bonus 13662 + redirected_base_stats for already-equipped catalyzed items.
	profilesetSimc := GenerateProfilesetSimc(char, DefaultSimSettings(), []CandidateLoadout{*twoPcCand}, 2, 0.2, 0, "/tmp/r.json")
	for _, want := range []string{
		"head=,id=271456,",
		"13662",
		"redirected_base_stats=270378",
		"shoulder=,id=271454,",
		"redirected_base_stats=270380",
	} {
		if !strings.Contains(profilesetSimc, want) {
			t.Fatalf("expected %q in catalyzed profileset simc, got:\n%s", want, profilesetSimc)
		}
	}

	// Verify computeSwaps surfaces IsCatalyzed and CatalyzedFromName cleanly.
	swaps := computeSwaps(char.EquippedItems, twoPcCand.Slots)
	if len(swaps) != 2 || !swaps[0].IsCatalyzed || swaps[0].CatalyzedFromName == "" {
		t.Fatalf("expected 2 catalyzed swaps with CatalyzedFromName, got %+v", swaps)
	}

	// Regression: Verify odd-tier (1pc/3pc) wasted Catalyst loadouts are excluded AND that catalyzing
	// Chest+Legs (2pc) combines cleanly with bag upgrades in Shoulders + Back under large search spaces.
	char.Currencies[upgrades.CatalystCurrencyID] = wowthing.CurrencyBalance{
		CurrencyID: upgrades.CatalystCurrencyID, Name: upgrades.CatalystCurrencyName, Quantity: 3,
	}
	char.EquippedItems[wowthing.SlotChest] = wowthing.GearItem{
		InstanceID: "eq-chest", Source: "equipped", Slot: wowthing.SlotChest,
		ItemID: 275488, Name: "Hero Plate Chest", ItemLevel: 305,
		InventoryType: wowthing.InvChest, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	char.EquippedItems[wowthing.SlotLegs] = wowthing.GearItem{
		InstanceID: "eq-legs", Source: "equipped", Slot: wowthing.SlotLegs,
		ItemID: 275494, Name: "Hero Plate Legs", ItemLevel: 305,
		InventoryType: wowthing.InvLegs, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	char.EquippedItems[wowthing.SlotBack] = wowthing.GearItem{
		InstanceID: "eq-back", Source: "equipped", Slot: wowthing.SlotBack,
		ItemID: 275525, Name: "Preyhunter's Cloak", ItemLevel: 305,
		InventoryType: wowthing.InvBack, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
	}
	char.BagItems = []wowthing.GearItem{
		{
			InstanceID: "bag-pledge-sh", Source: "bag", Slot: 1,
			ItemID: 272260, Name: "Pledgebearer's Pauldrons", ItemLevel: 305,
			InventoryType: wowthing.InvShoulders, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		},
		{
			InstanceID: "bag-shawl", Source: "bag", Slot: 2,
			ItemID: 275530, Name: "Preyhunter's Refined Shawl", ItemLevel: 305,
			InventoryType: wowthing.InvBack, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
		},
		{
			InstanceID: "bag-mist-shroud", Source: "bag", Slot: 3,
			ItemID: 275531, Name: "Miststalker's Shroud", ItemLevel: 305,
			InventoryType: wowthing.InvBack, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
		},
		{
			InstanceID: "bag-pledge-back", Source: "bag", Slot: 4,
			ItemID: 272230, Name: "Pledgebearer's Pall", ItemLevel: 305,
			InventoryType: wowthing.InvBack, ClassID: ItemClassArmor, SubclassID: ArmorMisc,
		},
	}
	// Simulate noisy Stage 0 where 2 other 305 cloaks beat Pall (4th of 4 equal-ilvl cloaks).
	noisyScores := map[string]float64{
		"bag-shawl@0":       200,
		"bag-mist-shroud@0": 180,
		"bag-pledge-back@0": -50,
		"bag-pledge-sh@0":   120,
	}
	genCombo := GenerateLegalLoadoutsWithScores(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeGoldOnly,
		MaxCombinations: 250,
		Catalyst: upgrades.CatalystOptions{
			Enabled:  true,
			MinTrack: "Hero",
		},
	}, noisyScores)
	foundBestCombo := false
	for _, c := range genCombo.Candidates {
		if c.Budget.CatalystChargesSpent == 1 || c.Budget.CatalystChargesSpent == 3 {
			t.Fatalf("unexpected wasted odd-tier Catalyst candidate (%d charges): %+v", c.Budget.CatalystChargesSpent, c.Budget.CatalystSteps)
		}
		if c.Slots[wowthing.SlotChest].Catalyzed &&
			c.Slots[wowthing.SlotLegs].Catalyzed &&
			c.Slots[wowthing.SlotShoulders].BaseItem.ItemID == 272260 &&
			c.Slots[wowthing.SlotBack].BaseItem.ItemID == 272230 {
			foundBestCombo = true
		}
	}
	if !foundBestCombo {
		t.Fatalf("expected optimizer to include Chest[cat]+Legs[cat]+Pledgebearer's Pauldrons+Pledgebearer's Pall in candidates")
	}

	// Verify 0pc loadouts are capped to a modest safety quota (~10%, max 24) rather than starving 2pc/4pc loadouts.
	if len(genCombo.Candidates) >= 40 {
		nonTierCount := 0
		for _, c := range genCombo.Candidates {
			if c.Budget.CatalystChargesSpent == 0 {
				nonTierCount++
			}
		}
		if nonTierCount > len(genCombo.Candidates)/2 {
			t.Fatalf("expected 2pc/4pc Catalyst loadouts to get majority of budget, but %d/%d were 0pc", nonTierCount, len(genCombo.Candidates))
		}
	}

	// Verify dynamic ilvl cutoff: base cap 3 + all other items reaching >= the last kept item's ilvl
	// (6 equal-ilvl 305 cloaks are ALL retained while 2 lower-ilvl 282 cloaks are pruned).
	cloakPool := []upgrades.UpgradedItem{
		{BaseItem: wowthing.GearItem{InstanceID: "eq-back", ItemID: 1001, ItemLevel: 305}, TargetItemLvl: 305},
		{BaseItem: wowthing.GearItem{InstanceID: "b1", ItemID: 1002, ItemLevel: 305}, TargetItemLvl: 305},
		{BaseItem: wowthing.GearItem{InstanceID: "b2", ItemID: 1003, ItemLevel: 305}, TargetItemLvl: 305},
		{BaseItem: wowthing.GearItem{InstanceID: "b3", ItemID: 1004, ItemLevel: 305}, TargetItemLvl: 305},
		{BaseItem: wowthing.GearItem{InstanceID: "b4", ItemID: 1005, ItemLevel: 305}, TargetItemLvl: 305},
		{BaseItem: wowthing.GearItem{InstanceID: "b5", ItemID: 1006, ItemLevel: 305}, TargetItemLvl: 305},
		{BaseItem: wowthing.GearItem{InstanceID: "low1", ItemID: 1007, ItemLevel: 282}, TargetItemLvl: 282},
		{BaseItem: wowthing.GearItem{InstanceID: "low2", ItemID: 1008, ItemLevel: 282}, TargetItemLvl: 282},
	}
	cloakScores := map[string]float64{
		"b1@0": 200, "b2@0": 150, "eq-back@0": 0, "b3@0": -10, "b4@0": -20, "b5@0": -30, "low1@0": -500, "low2@0": -600,
	}
	kept := applyPinAndCap(cloakPool, cloakPool[0].BaseItem, "", upgrades.ModeGoldOnly, 3, cloakScores, false)
	if len(kept) != 6 {
		t.Fatalf("expected all 6 ilvl-305 cloaks kept and both 282 cloaks pruned, got %d: %+v", len(kept), kept)
	}
	for _, u := range kept {
		if u.TargetItemLvl < 305 {
			t.Fatalf("expected low-ilvl cloak %+v to be pruned", u)
		}
	}
}

func TestGenerateWinningSimcWithTopAlternativesIncludesBagItems(t *testing.T) {
	char := sampleCharacter()
	winner := map[int]upgrades.UpgradedItem{
		wowthing.SlotHead: {
			BaseItem: wowthing.GearItem{
				InstanceID: "eq-1", ItemID: 270378, Name: "Hero Helm", ItemLevel: 305, InventoryType: wowthing.InvHead,
			},
			TargetRank: 1, TargetItemLvl: 305, TargetBonusIDs: []int{12837, 13662},
			Catalyzed: true, CatalyzedItemID: 271456, CatalyzedItemName: "Tempered Horns of the Jade Warlord",
		},
		wowthing.SlotBack: {
			BaseItem: wowthing.GearItem{
				InstanceID: "eq-back", ItemID: 275525, Name: "Preyhunter's Cloak", ItemLevel: 305, InventoryType: wowthing.InvBack,
			},
			TargetRank: 1, TargetItemLvl: 305, TargetBonusIDs: []int{12841},
		},
		wowthing.SlotRing2: {
			BaseItem: wowthing.GearItem{
				InstanceID: "eq-r2", ItemID: 275526, Name: "Equipped Ring 2", ItemLevel: 305, InventoryType: wowthing.InvFinger,
			},
			TargetRank: 1, TargetItemLvl: 305,
		},
	}

	// Runner-up #2 swaps back to Pledgebearer's Pall (305) and keeps Head uncatalyzed, plus same Ring 2 in Ring 1 slot.
	alt1 := map[int]upgrades.UpgradedItem{
		wowthing.SlotHead: {
			BaseItem: wowthing.GearItem{
				InstanceID: "eq-1", ItemID: 270378, Name: "Hero Helm", ItemLevel: 305, InventoryType: wowthing.InvHead,
			},
			TargetRank: 1, TargetItemLvl: 305, TargetBonusIDs: []int{12837},
		},
		wowthing.SlotBack: {
			BaseItem: wowthing.GearItem{
				InstanceID: "bag-pall", ItemID: 272230, Name: "Pledgebearer's Pall", ItemLevel: 305, InventoryType: wowthing.InvBack,
			},
			TargetRank: 5, TargetItemLvl: 305, TargetBonusIDs: []int{12837},
		},
		wowthing.SlotRing1: winner[wowthing.SlotRing2], // Already equipped in winner (should NOT duplicate in bags)
	}
	// Runner-up #3 also uses Pledgebearer's Pall (should NOT duplicate in bags) and a bag ring.
	alt2 := map[int]upgrades.UpgradedItem{
		wowthing.SlotBack: alt1[wowthing.SlotBack],
		wowthing.SlotRing2: {
			BaseItem: wowthing.GearItem{
				InstanceID: "bag-ring", ItemID: 275527, Name: "Preyhunter's Ring", ItemLevel: 305, InventoryType: wowthing.InvFinger,
			},
			TargetRank: 1, TargetItemLvl: 305,
		},
	}

	out := GenerateWinningSimcWithTopAlternatives(char, winner, []map[int]upgrades.UpgradedItem{alt1, alt2})
	for _, want := range []string{
		"head=,id=271456,bonus_id=12837/13662,redirected_base_stats=270378",
		"### Gear from Bags",
		"# Hero Helm (305)",
		"# head=,id=270378,bonus_id=12837",
		"# Pledgebearer's Pall (305)",
		"# back=,id=272230,bonus_id=12837",
		"# Preyhunter's Ring (305)",
		"# finger1=,id=275527",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in winning simc output, got:\n%s", want, out)
		}
	}
	// Pledgebearer's Pall must appear only once in bags, and Equipped Ring 2 must not be duplicated in bags.
	if strings.Count(out, "id=272230") != 1 {
		t.Fatalf("expected Pledgebearer's Pall (272230) once in bags, got:\n%s", out)
	}
	if strings.Count(out, "id=275526") != 1 {
		t.Fatalf("expected already-equipped Ring 2 (275526) not duplicated in bags, got:\n%s", out)
	}
}

func TestSimcDirectiveInjectionAndSanitizeHardening(t *testing.T) {
	char := sampleCharacter()
	char.ClassSlug = "input"
	char.Name = "/proc/self/environ\\\""
	char.Region = "evil.example?"
	char.Role = "admin=1"
	char.TalentLoadoutCode = "CcE+valid/hash=="

	raw := GenerateRawRaidbotsSimc(char)
	if strings.Contains(raw, `input=`) {
		t.Fatalf("expected invalid classSlug 'input' to be rejected/defaulted, got:\n%s", raw)
	}
	if !strings.Contains(raw, `warrior="/proc/self/environ"`) {
		t.Fatalf("expected fallback warrior class and stripped backslash/quote, got:\n%s", raw)
	}
	if !strings.Contains(raw, "region=us\n") || !strings.Contains(raw, "role=attack\n") {
		t.Fatalf("expected region/role allowlist fallback, got:\n%s", raw)
	}
	if !strings.Contains(raw, "talents=CcE+valid/hash==\n") {
		t.Fatalf("expected valid base64 talent hash preserved, got:\n%s", raw)
	}

	s := SimSettings{
		TargetError: 0.0001,
		Flask:       "tempered_flask=override",
	}.Sanitize()
	if s.TargetError != 0.05 {
		t.Fatalf("expected TargetError floor 0.05, got %v", s.TargetError)
	}
	if strings.Contains(s.Flask, "=") {
		t.Fatalf("expected '=' stripped from Flask token, got %q", s.Flask)
	}
}

func TestOptimizerCorrectness_WandSingleRingPinsFuryAndSegfault(t *testing.T) {
	// 1. Wand (InvRanged2 + WeaponWand) must classify as "mh" and pair with Off-Hand for casters (e.g. Mage 62).
	wand := wowthing.GearItem{
		InstanceID: "eq-wand", Source: "equipped", Slot: wowthing.SlotMainHand,
		ItemID: 300001, Name: "Arcane Wand", ItemLevel: 305,
		InventoryType: wowthing.InvRanged2, ClassID: ItemClassWeapon, SubclassID: WeaponWand, PrimaryStat: PrimaryStatIntellect,
	}
	if cls := ClassifyWeapon(wand, 62); cls != "mh" {
		t.Fatalf("expected Wand to classify as mh, got %q", cls)
	}
	oh := wowthing.GearItem{
		InstanceID: "eq-oh", Source: "equipped", Slot: wowthing.SlotOffHand,
		ItemID: 300002, Name: "Spellbook", ItemLevel: 305,
		InventoryType: wowthing.InvHeldInOffHand, ClassID: ItemClassArmor, SubclassID: ArmorMisc, PrimaryStat: PrimaryStatIntellect,
	}
	wandPairs := enumerateWeaponPairs([]upgrades.UpgradedItem{
		{BaseItem: wand, TargetItemLvl: 305},
		{BaseItem: oh, TargetItemLvl: 305},
	}, 62)
	if len(wandPairs) != 1 || wandPairs[0][wowthing.SlotMainHand].BaseItem.ItemID != 300001 || wandPairs[0][wowthing.SlotOffHand].BaseItem.ItemID != 300002 {
		t.Fatalf("expected Wand + Off-Hand pair, got %+v", wandPairs)
	}

	// 2. Single ring with multiple upgrade ranks must NOT be dropped by buildUnorderedPairs.
	ringItem := wowthing.GearItem{InstanceID: "eq-r1", ItemID: 300010, ItemLevel: 295, InventoryType: wowthing.InvFinger}
	singleRingPool := []upgrades.UpgradedItem{
		{BaseItem: ringItem, TargetRank: 1, TargetItemLvl: 295},
		{BaseItem: ringItem, TargetRank: 2, TargetItemLvl: 298},
	}
	ringSingles := buildUnorderedPairs(wowthing.SlotRing1, wowthing.SlotRing2, singleRingPool, ringItem, wowthing.GearItem{})
	if len(ringSingles) != 2 || ringSingles[1][wowthing.SlotRing1].TargetItemLvl != 298 {
		t.Fatalf("expected 2 single-ring upgrade choices, got %+v", ringSingles)
	}

	// 3. PinnedBySlot must honor Ring and MainHand pins.
	char := sampleCharacter()
	r1 := wowthing.GearItem{InstanceID: "r1", Source: "equipped", Slot: wowthing.SlotRing1, ItemID: 300011, Name: "Ring A", ItemLevel: 300, InventoryType: wowthing.InvFinger}
	r2 := wowthing.GearItem{InstanceID: "r2", Source: "equipped", Slot: wowthing.SlotRing2, ItemID: 300012, Name: "Ring B", ItemLevel: 300, InventoryType: wowthing.InvFinger}
	r3 := wowthing.GearItem{InstanceID: "r3", Source: "bag", Slot: 1, ItemID: 300013, Name: "Ring C", ItemLevel: 310, InventoryType: wowthing.InvFinger}
	char.EquippedItems[wowthing.SlotRing1] = r1
	char.EquippedItems[wowthing.SlotRing2] = r2
	char.BagItems = append(char.BagItems, r3)
	gen := GenerateLegalLoadouts(char, upgrades.DefaultMidnightSeason2Rules(), OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 50,
		PinnedBySlot:    map[int]string{wowthing.SlotRing1: "r1"},
	})
	if len(gen.Candidates) == 0 {
		t.Fatalf("expected candidates with pinned ring")
	}
	for _, c := range gen.Candidates {
		if c.Slots[wowthing.SlotRing1].BaseItem.InstanceID != "r1" {
			t.Fatalf("expected Ring1 pinned to r1, got %+v", c.Slots[wowthing.SlotRing1])
		}
	}

	// 4. Fury Warrior DualWield2H includes both MH/OH orders for two distinct 2H weapons.
	wA := upgrades.UpgradedItem{BaseItem: wowthing.GearItem{InstanceID: "2h-a", ItemID: 300021, InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: Weapon2HSword, PrimaryStat: PrimaryStatStrength}, TargetItemLvl: 305}
	wB := upgrades.UpgradedItem{BaseItem: wowthing.GearItem{InstanceID: "2h-b", ItemID: 300022, InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: Weapon2HSword, PrimaryStat: PrimaryStatStrength}, TargetItemLvl: 300}
	furyCombos := enumerateWeaponPairs([]upgrades.UpgradedItem{wA, wB}, 72)
	hasAB, hasBA := false, false
	for _, c := range furyCombos {
		if c[wowthing.SlotMainHand].BaseItem.InstanceID == "2h-a" && c[wowthing.SlotOffHand].BaseItem.InstanceID == "2h-b" {
			hasAB = true
		}
		if c[wowthing.SlotMainHand].BaseItem.InstanceID == "2h-b" && c[wowthing.SlotOffHand].BaseItem.InstanceID == "2h-a" {
			hasBA = true
		}
	}
	if !hasAB || !hasBA {
		t.Fatalf("expected both (2h-a,2h-b) and (2h-b,2h-a) for Fury DualWield2H, got hasAB=%v hasBA=%v", hasAB, hasBA)
	}

	// 5. isSegfaultError must not treat SIGKILL (OOM) as a segfault.
	if isSegfaultError(fmt.Errorf("simc exited with error (signal: killed)")) {
		t.Fatalf("signal: killed should not be classified as SIGSEGV")
	}
	if !isSegfaultError(fmt.Errorf("simc exited with error (signal: segmentation fault)")) {
		t.Fatalf("expected segmentation fault to be classified as SIGSEGV")
	}
}

func TestBeamSearchEarlyCrestPruningAndIncrementalLegality(t *testing.T) {
	// Direct + multi-hop upward crest conversion (45 -> 15):
	// direct = [45, 30, 0] can mint 15 tier-1 -> 45 tier-1 -> 15 tier-2 when both tier-0 and tier-1 are unlocked.
	direct := [maxBeamTracks]int{45, 30, 0}
	allUp := [maxBeamTracks]bool{true, true, true}
	if !canAffordPartialCrests([maxBeamTracks]int{0, 0, 15}, direct, allUp, 3, 45, 15) {
		t.Fatalf("expected 45 tier-0 + 30 tier-1 to afford 15 tier-2 via cascading up-conversion")
	}
	if canAffordPartialCrests([maxBeamTracks]int{0, 0, 20}, direct, allUp, 3, 45, 15) {
		t.Fatalf("expected 45 tier-0 + 30 tier-1 to NOT afford 20 tier-2")
	}
	if canAffordPartialCrests([maxBeamTracks]int{0, 0, 15}, [maxBeamTracks]int{0, 30, 0}, allUp, 3, 45, 15) {
		t.Fatalf("expected 30 tier-1 alone to NOT afford 15 tier-2")
	}
	// Character-gated up-conversion: if tier-1 -> tier-2 is locked, tier-0 -> tier-1 still works,
	// but tier-1 surplus CANNOT spill into tier-2!
	onlyTier0Up := [maxBeamTracks]bool{true, false, false}
	if !canAffordPartialCrests([maxBeamTracks]int{0, 45, 0}, direct, onlyTier0Up, 3, 45, 15) {
		t.Fatalf("expected tier-0->tier-1 conversion to remain allowed when canUpConv[0]=true")
	}
	if canAffordPartialCrests([maxBeamTracks]int{0, 0, 15}, direct, onlyTier0Up, 3, 45, 15) {
		t.Fatalf("expected tier-1->tier-2 conversion to be blocked when canUpConv[1]=false")
	}

	// Incremental legality catches duplicate InstanceID, Unique==1 ItemID, and LimitCategory overflow.
	var existing [18]*upgrades.UpgradedItem
	ring1 := upgrades.UpgradedItem{
		BaseItem: wowthing.GearItem{InstanceID: "inst-1", ItemID: 50001, Unique: 1, LimitCategory: 99, LimitCount: 1},
	}
	existing[wowthing.SlotRing1] = &ring1

	dupInst := upgrades.UpgradedItem{BaseItem: wowthing.GearItem{InstanceID: "inst-1", ItemID: 50002}}
	if canAddEntriesLegally(existing, []beamEntry{{slot: wowthing.SlotRing2, item: &dupInst}}) {
		t.Fatalf("expected duplicate InstanceID rejected")
	}
	dupUnique := upgrades.UpgradedItem{BaseItem: wowthing.GearItem{InstanceID: "inst-2", ItemID: 50001, Unique: 1}}
	if canAddEntriesLegally(existing, []beamEntry{{slot: wowthing.SlotRing2, item: &dupUnique}}) {
		t.Fatalf("expected duplicate Unique==1 ItemID rejected")
	}
	dupLimit := upgrades.UpgradedItem{BaseItem: wowthing.GearItem{InstanceID: "inst-3", ItemID: 50003, LimitCategory: 99, LimitCount: 1}}
	if canAddEntriesLegally(existing, []beamEntry{{slot: wowthing.SlotRing2, item: &dupLimit}}) {
		t.Fatalf("expected LimitCategory overflow rejected")
	}
	okItem := upgrades.UpgradedItem{BaseItem: wowthing.GearItem{InstanceID: "inst-4", ItemID: 50004}}
	if !canAddEntriesLegally(existing, []beamEntry{{slot: wowthing.SlotRing2, item: &okItem}}) {
		t.Fatalf("expected legal non-conflicting item accepted")
	}
}

func TestMultiStageOptimizationChunkingBisectionAndNodeConversion(t *testing.T) {
	// Input-inspecting mock simc binary that:
	// - returns spell_query talent defs for ConvertNodesToSimcTalents
	// - rejects bad talent hash in ValidateTalentHash
	// - crashes (exit 139 SIGSEGV) on any profileset containing id=299999 (to test Stage 0/batch bisection!)
	// - scores every other profileset deterministically from its profileset name!
	tmpDir := t.TempDir()
	fakeSimc := filepath.Join(tmpDir, "fake-simc")
	script := `#!/bin/sh
if [ "$1" = "display_build=1" ]; then
  echo "SimulationCraft 1200-01"
  exit 0
fi
if echo "$1" | grep -q '^spell_query='; then
  cat <<'EOF'
Name     : Mortal Strike
Entry    : 1001
Node     : 501
Spell    : 12294
Max Rank : 1
Tree     : spec (2)
Spec     : Arms (71)

Name     : Impale
Entry    : 1002
Node     : 502
Spell    : 383155
Max Rank : 1
Tree     : class (1)

Name     : Slayer's Dominance
Entry    : 2001
Node     : 601
Spell    : 444767
Max Rank : 1
Tree     : hero (3)
Subtree  : 40
EOF
  exit 0
fi
if grep -q 'talents=INVALID_HASH' "$1"; then
  echo "Error: Invalid talent hash" >&2
  exit 81
fi
if grep -q 'id=299999' "$1"; then
  echo "Segmentation fault" >&2
  exit 139
fi
JSON_OUT=$(grep '^json2=' "$1" | head -n1 | cut -d= -f2-)
if [ -z "$JSON_OUT" ]; then
  exit 0
fi
NAMES=$(grep '^profileset\."' "$1" | cut -d'"' -f2 | sort -u)
RESULTS=""
SCORE=91000
for N in $NAMES; do
  SCORE=$((SCORE + 250))
  if [ -n "$RESULTS" ]; then RESULTS="$RESULTS,"; fi
  RESULTS="${RESULTS}{\"name\":\"${N}\",\"mean\":${SCORE}.0}"
done
cat <<EOF > "$JSON_OUT"
{
  "sim": {
    "players": [{"name": "Arthas", "collected_data": {"dps": {"mean": 90000.0}}}],
    "profilesets": {"results": [${RESULTS}]}
  }
}
EOF
exit 0
`
	if err := os.WriteFile(fakeSimc, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake-simc: %v", err)
	}

	runner := &Runner{SimcBin: fakeSimc, Threads: 2, Timeout: 10 * time.Second}
	ctx := context.Background()

	// 1. ValidateTalentHash: valid, invalid, and cancelled ctx.
	char := sampleCharacter()
	char.TalentLoadoutCode = "VALID_HASH"
	if err := runner.ValidateTalentHash(ctx, char); err != nil {
		t.Fatalf("expected valid hash to pass, got %v", err)
	}
	char.TalentLoadoutCode = "INVALID_HASH"
	if err := runner.ValidateTalentHash(ctx, char); err == nil {
		t.Fatalf("expected invalid hash error")
	}
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := runner.ValidateTalentHash(canceledCtx, char); err == nil {
		t.Fatalf("expected canceled context error from ValidateTalentHash")
	}

	// 2. ConvertNodesToSimcTalents end-to-end (class + spec + hero).
	talentCacheMu.Lock()
	delete(talentCache, "warrior")
	talentCacheMu.Unlock()
	clsT, specT, heroT, matched, skipped, err := runner.ConvertNodesToSimcTalents(ctx, "warrior", 71, []wowthing.TalentNode{
		{NodeID: 501, Rank: 1, SpellID: 12294},
		{NodeID: 502, Rank: 1, SpellID: 383155},
		{NodeID: 601, Rank: 1, SpellID: 444767},
		{NodeID: 999, Rank: 1, SpellID: 999999},
	})
	if err != nil || matched != 3 || skipped != 1 || clsT != "1002:1" || specT != "1001:1" || heroT != "2001:1" {
		t.Fatalf("unexpected ConvertNodesToSimcTalents output: cls=%q spec=%q hero=%q matched=%d skipped=%d err=%v",
			clsT, specT, heroT, matched, skipped, err)
	}

	// 3. Multi-stage RunOptimization with > 120 raw search space (triggers Stage 0, Stage 1, Stage 2, Stage 3)
	// plus a crashing bag item (id=299999) isolated by Stage 0 bisection without aborting the run!
	char.TalentLoadoutCode = "VALID_HASH"
	char.BagItems = []wowthing.GearItem{
		{InstanceID: "b-head-1", Source: "bag", Slot: 1, ItemID: 210001, Name: "Head A", ItemLevel: 305, InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
		{InstanceID: "b-head-2", Source: "bag", Slot: 2, ItemID: 210002, Name: "Head B", ItemLevel: 308, InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
		{InstanceID: "b-head-crash", Source: "bag", Slot: 3, ItemID: 299999, Name: "Crashing Helm", ItemLevel: 311, InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
		{InstanceID: "b-neck-1", Source: "bag", Slot: 4, ItemID: 210003, Name: "Neck A", ItemLevel: 305, InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
		{InstanceID: "b-neck-2", Source: "bag", Slot: 5, ItemID: 210004, Name: "Neck B", ItemLevel: 308, InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
		{InstanceID: "b-sh-1", Source: "bag", Slot: 6, ItemID: 210005, Name: "Shoulder A", ItemLevel: 305, InventoryType: wowthing.InvShoulders, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
		{InstanceID: "b-sh-2", Source: "bag", Slot: 7, ItemID: 210006, Name: "Shoulder B", ItemLevel: 308, InventoryType: wowthing.InvShoulders, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
		{InstanceID: "b-ch-1", Source: "bag", Slot: 8, ItemID: 210007, Name: "Chest A", ItemLevel: 305, InventoryType: wowthing.InvChest, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
		{InstanceID: "b-ch-2", Source: "bag", Slot: 9, ItemID: 210008, Name: "Chest B", ItemLevel: 308, InventoryType: wowthing.InvChest, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
		{InstanceID: "b-lg-1", Source: "bag", Slot: 10, ItemID: 210009, Name: "Legs A", ItemLevel: 305, InventoryType: wowthing.InvLegs, ClassID: ItemClassArmor, SubclassID: ArmorPlate},
	}
	callerExcluded := map[string]bool{}
	var stages []string
	res, err := runner.RunOptimization(ctx, char, upgrades.DefaultMidnightSeason2Rules(), DefaultSimSettings(), OptimizeOptions{
		Mode:                upgrades.ModeExisting,
		MaxCombinations:     60,
		ExcludedInstanceIDs: callerExcluded,
	}, func(stage string, _ int, _ int) {
		stages = append(stages, stage)
	})
	if err != nil {
		t.Fatalf("multi-stage RunOptimization failed: %v", err)
	}
	if res.Winning.MeanDPS <= res.BaselineDPS || len(res.TopCandidates) == 0 {
		t.Fatalf("expected winning loadout > baseline, got %+v", res)
	}
	if len(res.Warnings) == 0 {
		t.Fatalf("expected Stage 0 crash warning for id=299999")
	}
	// Caller's ExcludedInstanceIDs map must NOT have been mutated in place.
	if len(callerExcluded) != 0 {
		t.Fatalf("expected caller ExcludedInstanceIDs map to stay unmutated, got %+v", callerExcluded)
	}
	if len(stages) < 4 {
		t.Fatalf("expected progress callbacks across multi-stage funnel, got %v", stages)
	}
}

func TestAllCurrency_PreservesZeroCrestBaselineAcrossAllTrimmers(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}
	makeHero := func(inst string, slot, inv, itemID, classID, subID int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        "equipped",
			Slot:          slot,
			ItemID:        itemID,
			Name:          fmt.Sprintf("Hero %s", inst),
			ItemLevel:     305,
			Quality:       4,
			InventoryType: inv,
			ClassID:       classID,
			SubclassID:    subID,
			PrimaryStat:   PrimaryStatAgility,
			BonusIDs:      []int{heroBonuses[0]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID:       974,
				TrackName:     "Hero",
				CurrentRank:   1,
				MaxRank:       6,
				BonusID:       heroBonuses[0],
				TrackBonusIDs: heroBonuses,
				CurrentSeason: true,
			},
		}
	}

	// Reproduce Yoi (Assassination Rogue, 16 Hero 1/6 slots) with 80 Hero crests:
	// enough to upgrade ONE item to 5/6 (80 crests), NOT all 16 slots simultaneously.
	// Previously, applyPinAndCap, applyPairPoolCap, buildWeaponCombinations, and keepBaselineAndTop
	// kept only top crest-upgraded ranks and dropped the 0-crest baselines, collapsing the beam to 0!
	rogue := wowthing.CharacterProfile{
		Name:         "Yoi",
		Level:        90,
		ClassID:      4,
		ClassSlug:    "rogue",
		RaceSlug:     "blood_elf",
		ActiveSpecID: 259, // Assassination
		SpecName:     "Assassination",
		SpecSlug:     "assassination",
		Role:              "attack",
		Gold:              50000,
		CompletedAchieves: map[int]int64{62411: 1796000000}, // Veteran of the Mist (account-wide 50% Veteran discount)
		Currencies: map[int]wowthing.CurrencyBalance{
			3445: {CurrencyID: 3445, Quantity: 80}, // Hero Mistcrest (4 ranks max total)
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:      makeHero("eq-1", wowthing.SlotHead, wowthing.InvHead, 260001, ItemClassArmor, ArmorLeather),
			wowthing.SlotNeck:      makeHero("eq-2", wowthing.SlotNeck, wowthing.InvNeck, 260002, ItemClassArmor, ArmorMisc),
			wowthing.SlotShoulders: makeHero("eq-3", wowthing.SlotShoulders, wowthing.InvShoulders, 260003, ItemClassArmor, ArmorLeather),
			wowthing.SlotBack:      makeHero("eq-15", wowthing.SlotBack, wowthing.InvBack, 260015, ItemClassArmor, ArmorCloth),
			wowthing.SlotChest:     makeHero("eq-5", wowthing.SlotChest, wowthing.InvChest, 260005, ItemClassArmor, ArmorLeather),
			wowthing.SlotWrist:     makeHero("eq-9", wowthing.SlotWrist, wowthing.InvWrist, 260009, ItemClassArmor, ArmorLeather),
			wowthing.SlotHands:     makeHero("eq-10", wowthing.SlotHands, wowthing.InvHands, 260010, ItemClassArmor, ArmorLeather),
			wowthing.SlotWaist:     makeHero("eq-6", wowthing.SlotWaist, wowthing.InvWaist, 260006, ItemClassArmor, ArmorLeather),
			wowthing.SlotLegs:      makeHero("eq-7", wowthing.SlotLegs, wowthing.InvLegs, 260007, ItemClassArmor, ArmorLeather),
			wowthing.SlotFeet:      makeHero("eq-8", wowthing.SlotFeet, wowthing.InvFeet, 260008, ItemClassArmor, ArmorLeather),
			wowthing.SlotRing1:     makeHero("eq-11", wowthing.SlotRing1, wowthing.InvFinger, 260011, ItemClassArmor, ArmorMisc),
			wowthing.SlotRing2:     makeHero("eq-12", wowthing.SlotRing2, wowthing.InvFinger, 260012, ItemClassArmor, ArmorMisc),
			wowthing.SlotTrinket1:  makeHero("eq-13", wowthing.SlotTrinket1, wowthing.InvTrinket, 260013, ItemClassArmor, ArmorMisc),
			wowthing.SlotTrinket2:  makeHero("eq-14", wowthing.SlotTrinket2, wowthing.InvTrinket, 260014, ItemClassArmor, ArmorMisc),
			wowthing.SlotMainHand:  makeHero("eq-16", wowthing.SlotMainHand, wowthing.InvOneHand, 260016, ItemClassWeapon, WeaponDagger),
			wowthing.SlotOffHand:   makeHero("eq-17", wowthing.SlotOffHand, wowthing.InvOneHand, 260017, ItemClassWeapon, WeaponDagger),
		},
	}

	// Simulate Stage 0 scores where higher ranks score higher on every slot, with MainHand dagger highest value.
	slotHW := upgrades.ResolveSlotHighWater(rogue)
	variantDPS := make(map[string]float64)
	for slot, it := range rogue.EquippedItems {
		mult := 100.0
		if slot == wowthing.SlotMainHand {
			mult = 500.0
		}
		for _, u := range upgrades.CandidateUpgrades(it, upgrades.ModeAllCurrency, rules, slotHW, rogue) {
			variantDPS[VariantKey(u)] = float64(u.TargetItemLvl-it.ItemLevel) * mult
		}
	}

	gen := GenerateLegalLoadoutsWithScores(rogue, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 100,
	}, variantDPS)
	if len(gen.Candidates) == 0 {
		t.Fatalf("expected non-empty legal all-currency loadouts for 16-slot Hero rogue with 80 crests, got 0")
	}

	foundUpgradedMH := false
	for _, cand := range gen.Candidates {
		if !cand.Budget.Affordable {
			t.Fatalf("expected every generated candidate to be budget-affordable, got %+v", cand.Budget)
		}
		if mh, ok := cand.Slots[wowthing.SlotMainHand]; ok && mh.TargetItemLvl > 305 {
			foundUpgradedMH = true
		}
	}
	if !foundUpgradedMH {
		t.Fatalf("expected beam search to preserve 0-crest budget through early slots so MainHand dagger could be upgraded")
	}

	// Also verify low-gold character (Gold=50, enough for 1 gold-only upgrade, not 16) still constructs legal loadouts.
	lowGoldRogue := rogue
	lowGoldRogue.Gold = 50
	lowGoldRogue.Currencies = nil
	lowGoldRogue.HighestItemLevel = map[int]int{
		wowthing.RedundancyHead:           321,
		wowthing.RedundancyNeck:           321,
		wowthing.RedundancyShoulder:       321,
		wowthing.RedundancyCloak:          321,
		wowthing.RedundancyChest:          321,
		wowthing.RedundancyWrist:          321,
		wowthing.RedundancyHand:           321,
		wowthing.RedundancyWaist:          321,
		wowthing.RedundancyLegs:           321,
		wowthing.RedundancyFeet:           321,
		wowthing.RedundancyFinger:         321,
		wowthing.RedundancyTrinket:        321,
		wowthing.RedundancyOnehandWeapon:  321,
		wowthing.RedundancyOnehandSecond:  321,
		wowthing.RedundancyMainhandWeapon: 321,
	}
	genLowGold := GenerateLegalLoadouts(lowGoldRogue, rules, OptimizeOptions{
		Mode:            upgrades.ModeGoldOnly,
		MaxCombinations: 50,
	})
	if len(genLowGold.Candidates) == 0 {
		t.Fatalf("expected low-gold character (50g) to preserve 0-gold baselines and construct legal loadouts, got 0")
	}
}

func TestAllCurrency_WeaponBeatsRingForSharedChampionCrestsAndPreservesHeroRingAndVeteranOH(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	vetBonuses := []int{12825, 12826, 12827, 12828, 12829, 12830}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}

	makeTrackItem := func(inst, src string, slot, inv, itemID, classID, subID, trackID int, trackName string, bonuses []int, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          fmt.Sprintf("%s-%s", trackName, inst),
			ItemLevel:     ilvl,
			Quality:       4,
			InventoryType: inv,
			ClassID:       classID,
			SubclassID:    subID,
			PrimaryStat:   PrimaryStatAgility,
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

	// Exact Yoi crest-competition scenario:
	// - 100 Hero crests (finger1 Hero 1/6 -> 6/6 = 100)
	// - 80 Champion crests (contested between main_hand 295->308 [+3155 DPS] and finger2 295->308 [+500 DPS])
	// - 45 Veteran crests (off_hand 282->289 = 40 Veteran [+780 DPS])
	// - Multiple bag swaps on armor slots so raw search space >> maxCombos*2 and beam pruning triggers.
	yoi := wowthing.CharacterProfile{
		Name:         "Yoi",
		Level:        90,
		ClassID:      4,
		ClassSlug:    "rogue",
		RaceSlug:     "human",
		ActiveSpecID: 259,
		SpecName:     "Assassination",
		SpecSlug:     "assassination",
		Role:              "attack",
		Gold:              50000,
		CompletedAchieves: map[int]int64{62411: 1796000000}, // Veteran of the Mist (account-wide 50% Veteran discount)
		Currencies: map[int]wowthing.CurrencyBalance{
			3443: {CurrencyID: 3443, Quantity: 45},  // Veteran (2 ranks = 40)
			3444: {CurrencyID: 3444, Quantity: 80},  // Champion (4 ranks = 80)
			3445: {CurrencyID: 3445, Quantity: 100}, // Hero (5 ranks = 100)
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:      makeTrackItem("eq-1", "equipped", wowthing.SlotHead, wowthing.InvHead, 271510, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotNeck:      makeTrackItem("eq-2", "equipped", wowthing.SlotNeck, wowthing.InvNeck, 279011, ItemClassArmor, ArmorMisc, 973, "Champion", champBonuses, 6, 308),
			wowthing.SlotShoulders: makeTrackItem("eq-3", "equipped", wowthing.SlotShoulders, wowthing.InvShoulders, 271508, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotBack:      makeTrackItem("eq-15", "equipped", wowthing.SlotBack, wowthing.InvBack, 271505, ItemClassArmor, ArmorCloth, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotChest:     makeTrackItem("eq-5", "equipped", wowthing.SlotChest, wowthing.InvChest, 271513, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotWrist:     makeTrackItem("eq-9", "equipped", wowthing.SlotWrist, wowthing.InvWrist, 271506, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotHands:     makeTrackItem("eq-10", "equipped", wowthing.SlotHands, wowthing.InvHands, 271511, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotWaist:     makeTrackItem("eq-6", "equipped", wowthing.SlotWaist, wowthing.InvWaist, 271507, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotLegs:      makeTrackItem("eq-7", "equipped", wowthing.SlotLegs, wowthing.InvLegs, 271509, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotFeet:      makeTrackItem("eq-8", "equipped", wowthing.SlotFeet, wowthing.InvFeet, 271512, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotRing1:     makeTrackItem("eq-11", "equipped", wowthing.SlotRing1, wowthing.InvFinger, 275526, ItemClassArmor, ArmorMisc, 974, "Hero", heroBonuses, 1, 305),
			wowthing.SlotRing2:     makeTrackItem("eq-12", "equipped", wowthing.SlotRing2, wowthing.InvFinger, 272148, ItemClassArmor, ArmorMisc, 973, "Champion", champBonuses, 2, 295),
			wowthing.SlotTrinket1:  makeTrackItem("eq-13", "equipped", wowthing.SlotTrinket1, wowthing.InvTrinket, 265657, ItemClassArmor, ArmorMisc, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotTrinket2:  makeTrackItem("eq-14", "equipped", wowthing.SlotTrinket2, wowthing.InvTrinket, 274496, ItemClassArmor, ArmorMisc, 974, "Hero", heroBonuses, 6, 321),
			wowthing.SlotMainHand:  makeTrackItem("eq-16", "equipped", wowthing.SlotMainHand, wowthing.InvOneHand, 272268, ItemClassWeapon, WeaponDagger, 973, "Champion", champBonuses, 2, 295),
			wowthing.SlotOffHand:   makeTrackItem("eq-17", "equipped", wowthing.SlotOffHand, wowthing.InvOneHand, 272268, ItemClassWeapon, WeaponDagger, 972, "Veteran", vetBonuses, 2, 282),
		},
		BagItems: []wowthing.GearItem{
			makeTrackItem("bag-sh-1", "bag", 1, wowthing.InvShoulders, 272244, ItemClassArmor, ArmorLeather, 973, "Champion", champBonuses, 6, 308),
			makeTrackItem("bag-sh-2", "bag", 2, wowthing.InvShoulders, 272245, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			makeTrackItem("bag-bk-1", "bag", 3, wowthing.InvBack, 272230, ItemClassArmor, ArmorCloth, 973, "Champion", champBonuses, 6, 308),
			makeTrackItem("bag-bk-2", "bag", 4, wowthing.InvBack, 275524, ItemClassArmor, ArmorCloth, 974, "Hero", heroBonuses, 6, 321),
			makeTrackItem("bag-ch-1", "bag", 5, wowthing.InvChest, 272239, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			makeTrackItem("bag-ch-2", "bag", 6, wowthing.InvChest, 272240, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			makeTrackItem("bag-hd-1", "bag", 7, wowthing.InvHands, 275515, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			makeTrackItem("bag-hd-2", "bag", 8, wowthing.InvHands, 275516, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			makeTrackItem("bag-lg-1", "bag", 9, wowthing.InvLegs, 275517, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
			makeTrackItem("bag-ft-1", "bag", 10, wowthing.InvFeet, 275518, ItemClassArmor, ArmorLeather, 974, "Hero", heroBonuses, 6, 321),
		},
	}

	slotHW := upgrades.ResolveSlotHighWater(yoi)
	variantDPS := make(map[string]float64)
	for _, u := range upgrades.CandidateUpgrades(yoi.EquippedItems[wowthing.SlotRing1], upgrades.ModeAllCurrency, rules, slotHW, yoi) {
		variantDPS[VariantKey(u)] = float64(u.TargetItemLvl-305) * 80.0 // +1280 at 321
	}
	for _, u := range upgrades.CandidateUpgrades(yoi.EquippedItems[wowthing.SlotRing2], upgrades.ModeAllCurrency, rules, slotHW, yoi) {
		variantDPS[VariantKey(u)] = float64(u.TargetItemLvl-295) * 40.0 // +520 at 308
	}
	mhCands := upgrades.CandidateUpgrades(yoi.EquippedItems[wowthing.SlotMainHand], upgrades.ModeAllCurrency, rules, slotHW, yoi)
	ohCands := upgrades.CandidateUpgrades(yoi.EquippedItems[wowthing.SlotOffHand], upgrades.ModeAllCurrency, rules, slotHW, yoi)
	for _, mh := range mhCands {
		for _, oh := range ohCands {
			combo := map[int]upgrades.UpgradedItem{
				wowthing.SlotMainHand: mh,
				wowthing.SlotOffHand:  oh,
			}
			variantDPS[WeaponComboKey(combo)] = float64(mh.TargetItemLvl-295)*240.0 + float64(oh.TargetItemLvl-282)*110.0
		}
	}

	gen := GenerateLegalLoadoutsWithScores(yoi, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 250,
	}, variantDPS)
	if len(gen.Candidates) == 0 {
		t.Fatalf("expected legal candidates for Yoi all-currency scenario")
	}

	top := gen.Candidates[0]
	mh := top.Slots[wowthing.SlotMainHand]
	oh := top.Slots[wowthing.SlotOffHand]
	r1 := top.Slots[wowthing.SlotRing1]
	r2 := top.Slots[wowthing.SlotRing2]
	if mh.TargetItemLvl != 308 {
		t.Fatalf("expected top candidate to spend 80 Champion crests upgrading MainHand to 308 (not Ring2), got MH=%d OH=%d R1=%d R2=%d budget=%+v",
			mh.TargetItemLvl, oh.TargetItemLvl, r1.TargetItemLvl, r2.TargetItemLvl, top.Budget)
	}
	if oh.TargetItemLvl != 295 {
		t.Fatalf("expected top candidate to spend 40 Veteran crests (Warband-discounted) upgrading OffHand to 295, got OH=%d budget=%+v", oh.TargetItemLvl, top.Budget)
	}
	if r1.TargetItemLvl != 321 {
		t.Fatalf("expected top candidate to keep 100 Hero crest upgrade on Ring1 (321) via track-subset retention, got R1=%d R2=%d budget=%+v",
			r1.TargetItemLvl, r2.TargetItemLvl, top.Budget)
	}
	if r2.TargetItemLvl != 295 {
		t.Fatalf("expected Ring2 to stay at 295 (0 Champion crests) when MainHand uses all 80 Champion crests, got R2=%d", r2.TargetItemLvl)
	}
}

func TestAllCurrency_BootstrapChampionTrinketUnlocksHeroTrinketUpgrade(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}

	makeTrinket := func(inst, src string, slot, itemID, trackID int, trackName string, bonuses []int, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          fmt.Sprintf("%s-%s", trackName, inst),
			ItemLevel:     ilvl,
			Quality:       4,
			InventoryType: wowthing.InvTrinket,
			ClassID:       ItemClassArmor,
			SubclassID:    ArmorMisc,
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

	// Character has 20 Hero crests + 20 Champion crests, Hero 1/6 (305) Trinket1, Hero 6/6 (321) Trinket2,
	// and a low-DPS Champion 5/6 (305) trinket in bags. Bootstrapping the bag Champion trinket to 6/6 (308)
	// unlocks Hero 1/6 -> 2/6 for 0 Hero crests so the 20 Hero crests can push Hero Trinket1 all the way to 3/6 (311)!
	char := sampleCharacter()
	char.Gold = 50000
	char.Currencies = map[int]wowthing.CurrencyBalance{
		3444: {CurrencyID: 3444, Quantity: 20},
		3445: {CurrencyID: 3445, Quantity: 20},
	}
	char.EquippedItems[wowthing.SlotTrinket1] = makeTrinket("eq-13", "equipped", wowthing.SlotTrinket1, 265657, 974, "Hero", heroBonuses, 1, 305)
	char.EquippedItems[wowthing.SlotTrinket2] = makeTrinket("eq-14", "equipped", wowthing.SlotTrinket2, 274496, 974, "Hero", heroBonuses, 6, 321)
	char.BagItems = []wowthing.GearItem{
		makeTrinket("bag-t-fodder", "bag", 1, 279999, 973, "Champion", champBonuses, 5, 305),
	}

	hw := upgrades.ResolveSlotHighWater(char)
	scores := make(map[string]float64)
	for _, u := range upgrades.CandidateUpgrades(char.EquippedItems[wowthing.SlotTrinket1], upgrades.ModeAllCurrency, rules, hw, char) {
		scores[VariantKey(u)] = float64(u.TargetItemLvl-305) * 300.0
	}
	// Bag fodder trinket itself is terrible if equipped.
	for _, u := range upgrades.CandidateUpgrades(char.BagItems[0], upgrades.ModeAllCurrency, rules, hw, char) {
		scores[VariantKey(u)] = -5000.0
	}

	gen := GenerateLegalLoadoutsWithScores(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 50,
	}, scores)
	if len(gen.Candidates) == 0 {
		t.Fatalf("expected legal candidates")
	}

	top := gen.Candidates[0]
	t1 := top.Slots[wowthing.SlotTrinket1]
	if t1.BaseItem.InstanceID != "eq-13" || t1.TargetItemLvl != 311 {
		t.Fatalf("expected Hero Trinket1 bootstrapped + upgraded to 311 (20 Champ fodder + 20 Hero), got %+v budget=%+v", t1, top.Budget)
	}
	if top.Budget.CrestsSpent[3444] != 20 || top.Budget.CrestsSpent[3445] != 20 {
		t.Fatalf("expected 20 Champion + 20 Hero crests spent, got %+v", top.Budget.CrestsSpent)
	}
	if len(top.Budget.Steps) < 2 || !top.Budget.Steps[0].IsBootstrap || top.Budget.Steps[0].InstanceID != "bag-t-fodder" {
		t.Fatalf("expected bag fodder bootstrap step first in shopping list, got %+v", top.Budget.Steps)
	}
}

func TestAllCurrency_ProtWarriorUpgradesBag2HToUnlockBoth1HAndShield(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}

	makeHero := func(inst, src string, slot, inv, classID, subID, itemID int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          fmt.Sprintf("Hero-%s", inst),
			ItemLevel:     305,
			Quality:       4,
			InventoryType: inv,
			ClassID:       classID,
			SubclassID:    subID,
			PrimaryStat:   PrimaryStatStrength,
			BonusIDs:      []int{heroBonuses[0]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID:       974,
				TrackName:     "Hero",
				CurrentRank:   1,
				MaxRank:       6,
				BonusID:       heroBonuses[0],
				TrackBonusIDs: heroBonuses,
				CurrentSeason: true,
			},
		}
	}

	prot := sampleCharacter()
	prot.ClassID = 1
	prot.ActiveSpecID = 73 // Protection Warrior (only uses 1H + Shield in combat)
	prot.SpecName = "Protection"
	prot.SpecSlug = "protection"
	prot.Role = "tank"
	prot.Gold = 50000
	prot.Currencies = map[int]wowthing.CurrencyBalance{
		3445: {CurrencyID: 3445, Quantity: 100}, // Only 100 Hero crests!
	}
	prot.EquippedItems[wowthing.SlotMainHand] = makeHero("eq-16", "equipped", wowthing.SlotMainHand, wowthing.InvOneHand, ItemClassWeapon, Weapon1HSword, 261001)
	prot.EquippedItems[wowthing.SlotOffHand] = makeHero("eq-17", "equipped", wowthing.SlotOffHand, wowthing.InvOffHand, ItemClassArmor, ArmorShield, 261002)
	prot.BagItems = []wowthing.GearItem{
		makeHero("bag-2h", "bag", 1, wowthing.InvTwoHand, ItemClassWeapon, Weapon2HSword, 261003),
	}

	// Stage 0 screening must include the 1H 321 + Shield 321 weapon combo via bag 2H bootstrap even with only 100 Hero crests.
	screenCands, _ := BuildSingleSlotScreenCandidates(prot, rules, OptimizeOptions{Mode: upgrades.ModeAllCurrency})
	screenedBoth321 := false
	for _, sc := range screenCands {
		if sc.Slots[wowthing.SlotMainHand].TargetItemLvl == 321 && sc.Slots[wowthing.SlotOffHand].TargetItemLvl == 321 {
			screenedBoth321 = true
			break
		}
	}
	if !screenedBoth321 {
		t.Fatalf("expected Stage 0 screening to include 1H 321 + Shield 321 via 100-crest bag 2H bootstrap")
	}

	// Beam search must select 1H 321 + Shield 321 as #1 using 100 Hero crests on bag-2h first.
	gen := GenerateLegalLoadouts(prot, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 50,
	})
	if len(gen.Candidates) == 0 {
		t.Fatalf("expected legal candidates for Prot Warrior")
	}
	top := gen.Candidates[0]
	if top.Slots[wowthing.SlotMainHand].TargetItemLvl != 321 || top.Slots[wowthing.SlotOffHand].TargetItemLvl != 321 {
		t.Fatalf("expected #1 Prot Warrior candidate to upgrade both 1H and Shield to 321 via bag 2H, got MH=%d OH=%d budget=%+v",
			top.Slots[wowthing.SlotMainHand].TargetItemLvl, top.Slots[wowthing.SlotOffHand].TargetItemLvl, top.Budget)
	}
	if top.Budget.CrestsSpent[3445] != 100 || len(top.Budget.Steps) != 3 || !top.Budget.Steps[0].IsBootstrap || top.Budget.Steps[0].InstanceID != "bag-2h" {
		t.Fatalf("expected 100 Hero crests spent via bag-2h bootstrap first in shopping list, got %+v", top.Budget)
	}
}

func TestDualWieldCanonicalOrderingAndDemonHunterDungeonSliceFlag(t *testing.T) {
	// 1. Devourer DH (spellcaster DW, spec 1480): higher-ilvl glaive must always occupy MainHand.
	g295 := upgrades.UpgradedItem{
		BaseItem:      wowthing.GearItem{InstanceID: "eq-16", ItemID: 272277, InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive, PrimaryStat: PrimaryStatIntellect},
		TargetItemLvl: 295,
	}
	g292 := upgrades.UpgradedItem{
		BaseItem:      wowthing.GearItem{InstanceID: "eq-17", ItemID: 272277, InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive, PrimaryStat: PrimaryStatIntellect},
		TargetItemLvl: 292,
	}
	devCombos := enumerateWeaponPairsWithEquipped([]upgrades.UpgradedItem{g292, g295}, 1480, "eq-16", "eq-17")
	if len(devCombos) != 1 || devCombos[0][wowthing.SlotMainHand].TargetItemLvl != 295 || devCombos[0][wowthing.SlotOffHand].TargetItemLvl != 292 {
		t.Fatalf("expected exactly 1 canonical Devourer glaive pair (295 MH, 292 OH), got %+v", devCombos)
	}

	// 2. Melee DW (Havoc DH, spec 577): identical enchants -> higher ilvl in MH only; different enchants -> both orders kept.
	m308 := upgrades.UpgradedItem{
		BaseItem:      wowthing.GearItem{InstanceID: "w-1", ItemID: 272277, InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive, PrimaryStat: PrimaryStatAgility, EnchantmentIDs: []int{7400}},
		TargetItemLvl: 308,
	}
	m295SameEnch := upgrades.UpgradedItem{
		BaseItem:      wowthing.GearItem{InstanceID: "w-2", ItemID: 272278, InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive, PrimaryStat: PrimaryStatAgility, EnchantmentIDs: []int{7400}},
		TargetItemLvl: 295,
	}
	sameEnchCombos := enumerateWeaponPairsWithEquipped([]upgrades.UpgradedItem{m295SameEnch, m308}, 577, "", "")
	if len(sameEnchCombos) != 1 || sameEnchCombos[0][wowthing.SlotMainHand].TargetItemLvl != 308 {
		t.Fatalf("expected 1 canonical melee pair when speed and enchants match (308 MH), got %+v", sameEnchCombos)
	}

	m295DiffEnch := m295SameEnch
	m295DiffEnch.BaseItem.EnchantmentIDs = []int{7401}
	diffEnchCombos := enumerateWeaponPairsWithEquipped([]upgrades.UpgradedItem{m295DiffEnch, m308}, 577, "", "")
	if len(diffEnchCombos) != 2 {
		t.Fatalf("expected both MH/OH orders preserved when melee weapons have different enchants, got %d", len(diffEnchCombos))
	}

	// 3. GenerateProfilesetSimc emits enable_dungeon_slice=1 only when EnableDungeonSlice is true on DungeonSlice.
	char := sampleCharacter()
	dsOff := DefaultSimSettings()
	dsOff.FightStyle = "DungeonSlice"
	dsOff.EnableDungeonSlice = false
	if strings.Contains(GenerateProfilesetSimc(char, dsOff, nil, 2, 0.2, 0, "out.json"), "enable_dungeon_slice=1") {
		t.Fatalf("expected enable_dungeon_slice=1 omitted when EnableDungeonSlice is false")
	}
	dsOn := dsOff
	dsOn.EnableDungeonSlice = true
	if !strings.Contains(GenerateProfilesetSimc(char, dsOn, nil, 2, 0.2, 0, "out.json"), "enable_dungeon_slice=1") {
		t.Fatalf("expected enable_dungeon_slice=1 emitted when EnableDungeonSlice is true")
	}
}

func TestDuplicateDualWieldAndRingDeduplication(t *testing.T) {
	// 1. 3 copies of Spirit-Reaver (equipped 295 MH, equipped 292 OH, identical bag 292):
	//    maxCopies=2 must prune the 3rd (bag) copy so no loadout swaps OH to an identical bag copy.
	sr295 := upgrades.UpgradedItem{
		BaseItem: wowthing.GearItem{
			InstanceID: "eq-16", Source: "equipped", Slot: wowthing.SlotMainHand,
			ItemID: 272277, Name: "Spirit-Reaver", ItemLevel: 295, Context: 109,
			InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive,
			PrimaryStat: PrimaryStatIntellect, BonusIDs: []int{12834, 6652},
		},
		TargetItemLvl:  295,
		TargetBonusIDs: []int{12834, 6652},
	}
	sr292Eq := upgrades.UpgradedItem{
		BaseItem: wowthing.GearItem{
			InstanceID: "eq-17", Source: "equipped", Slot: wowthing.SlotOffHand,
			ItemID: 272277, Name: "Spirit-Reaver", ItemLevel: 292, Context: 177,
			InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive,
			PrimaryStat: PrimaryStatIntellect, BonusIDs: []int{12833, 6652, 11215},
		},
		TargetItemLvl:  292,
		TargetBonusIDs: []int{12833, 6652, 11215},
	}
	sr292Bag := sr292Eq
	sr292Bag.BaseItem.InstanceID = "bag-1-1"
	sr292Bag.BaseItem.Source = "bag"
	sr292Bag.BaseItem.Slot = 1

	pruned := pruneDominatedVariantsMaxCopies([]upgrades.UpgradedItem{sr295, sr292Eq, sr292Bag}, 2, false)
	if len(pruned) != 2 {
		t.Fatalf("expected 3rd identical glaive copy pruned under maxCopies=2, got %d items: %+v", len(pruned), pruned)
	}
	for _, u := range pruned {
		if u.BaseItem.InstanceID == "bag-1-1" {
			t.Fatalf("expected bag copy to be pruned in favor of equipped 295+292 copies")
		}
	}

	// 2. Multiple upgrade variants of the SAME physical weapon must count as only 1 dominating instance,
	//    so a 2nd copy in bags is preserved for dual-wielding.
	sr298Up := sr295
	sr298Up.TargetItemLvl = 298
	sr298Up.CrestCurrency = 3444
	sr298Up.CrestCost = 20
	twoInstPruned := pruneDominatedVariantsMaxCopies([]upgrades.UpgradedItem{sr295, sr298Up, sr292Bag}, 2, false)
	hasBag := false
	for _, u := range twoInstPruned {
		if u.BaseItem.InstanceID == "bag-1-1" {
			hasBag = true
		}
	}
	if !hasBag {
		t.Fatalf("expected bag copy preserved when only 1 distinct other physical weapon dominates it")
	}

	// 3. Pair-level deduplication: even when 2 identical copies survive alongside another weapon
	//    (e.g., OtherGlaive 305 MH + equipped Spirit-Reaver 292 OH + bag Spirit-Reaver 292),
	//    enumerateWeaponPairsWithEquipped must keep only ONE (305 MH, 292 OH) pair using eq-17
	//    while still keeping the dual-292 pair (eq-17, bag-1-1).
	other305 := upgrades.UpgradedItem{
		BaseItem: wowthing.GearItem{
			InstanceID: "eq-16-other", Source: "equipped", Slot: wowthing.SlotMainHand,
			ItemID: 272299, Name: "Other-Glaive", ItemLevel: 305, Context: 109,
			InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive,
			PrimaryStat: PrimaryStatIntellect, BonusIDs: []int{12841, 6652},
		},
		TargetItemLvl:  305,
		TargetBonusIDs: []int{12841, 6652},
	}
	combos := enumerateWeaponPairsWithEquipped([]upgrades.UpgradedItem{other305, sr292Eq, sr292Bag}, 1480, "eq-16-other", "eq-17")
	if len(combos) != 2 {
		t.Fatalf("expected exactly 2 distinct weapon pairs ((305, eq-17) and (eq-17, bag-1-1)), got %d: %+v", len(combos), combos)
	}
	for _, c := range combos {
		if c[wowthing.SlotMainHand].BaseItem.InstanceID == "eq-16-other" && c[wowthing.SlotOffHand].BaseItem.InstanceID != "eq-17" {
			t.Fatalf("expected equipped eq-17 preferred over identical bag copy in (305, 292) pair, got OH=%s", c[wowthing.SlotOffHand].BaseItem.InstanceID)
		}
	}

	// 4. Unordered pair deduplication for crafted (non-unique) rings:
	//    equipped Ring1 (Crafted 305) + equipped Ring2 (Other 305) + bag identical Crafted 305 + 3rd bag Crafted 305.
	craftedEq := upgrades.UpgradedItem{
		BaseItem: wowthing.GearItem{
			InstanceID: "eq-r1", Source: "equipped", Slot: wowthing.SlotRing1,
			ItemID: 400001, Name: "Crafted Band", ItemLevel: 305, CraftedQuality: 5,
			InventoryType: wowthing.InvFinger, CraftedStats: []int{32, 36},
		},
		TargetItemLvl: 305,
	}
	craftedBag1 := craftedEq
	craftedBag1.BaseItem.InstanceID = "bag-r1"
	craftedBag1.BaseItem.Source = "bag"
	craftedBag1.BaseItem.Slot = 1
	craftedBag2 := craftedEq
	craftedBag2.BaseItem.InstanceID = "bag-r2"
	craftedBag2.BaseItem.Source = "bag"
	craftedBag2.BaseItem.Slot = 2
	otherRing := upgrades.UpgradedItem{
		BaseItem: wowthing.GearItem{
			InstanceID: "eq-r2", Source: "equipped", Slot: wowthing.SlotRing2,
			ItemID: 400002, Name: "Raid Band", ItemLevel: 305,
			InventoryType: wowthing.InvFinger,
		},
		TargetItemLvl: 305,
	}
	prunedRings := pruneRingVariantsWithGold(
		[]upgrades.UpgradedItem{craftedEq, craftedBag1, craftedBag2, otherRing},
		craftedEq.BaseItem, otherRing.BaseItem, false,
	)
	if len(prunedRings) != 3 {
		t.Fatalf("expected 3rd identical crafted ring pruned (max 2 + other ring), got %d", len(prunedRings))
	}
	ringPairs := buildUnorderedPairs(wowthing.SlotRing1, wowthing.SlotRing2, prunedRings, craftedEq.BaseItem, otherRing.BaseItem)
	if len(ringPairs) != 2 {
		t.Fatalf("expected 2 distinct ring pairs ((eq-r1, eq-r2) and (eq-r1, bag-r1)), got %d", len(ringPairs))
	}
	for _, p := range ringPairs {
		r1ID := p[wowthing.SlotRing1].BaseItem.InstanceID
		r2ID := p[wowthing.SlotRing2].BaseItem.InstanceID
		if (r1ID == "bag-r1" && r2ID == "eq-r2") || (r1ID == "eq-r2" && r2ID == "bag-r1") {
			t.Fatalf("expected equipped eq-r1 preferred over identical bag-r1 when paired with eq-r2, got %s + %s", r1ID, r2ID)
		}
	}
}

func TestTierAppearanceCurrencyPriorityOptionA(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	mythBonuses := []int{12849, 12850, 12851, 12852, 12853, 12854}

	makeArmor := func(slot, inv, trackID int, trackName string, bonuses []int, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    fmt.Sprintf("eq-%d-%s", slot, trackName),
			Source:        "equipped",
			Slot:          slot,
			ItemID:        271000 + slot,
			Name:          fmt.Sprintf("%s Slot %d", trackName, slot),
			ItemLevel:     ilvl,
			InventoryType: inv,
			ClassID:       ItemClassArmor,
			SubclassID:    ArmorLeather,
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

	baseChar := func(heroCrests int) wowthing.CharacterProfile {
		eq := make(map[int]wowthing.GearItem)
		for slot, inv := range slotToInv {
			eq[slot] = makeArmor(slot, inv, 974, "Hero", heroBonuses, 6, 321)
		}
		eq[wowthing.SlotMainHand] = wowthing.GearItem{
			InstanceID: "eq-mh", Source: "equipped", Slot: wowthing.SlotMainHand,
			ItemID: 272277, Name: "Hero Glaive", ItemLevel: 305,
			InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive,
			PrimaryStat: PrimaryStatIntellect, BonusIDs: []int{heroBonuses[0]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
				BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
			},
		}
		eq[wowthing.SlotOffHand] = wowthing.GearItem{
			InstanceID: "eq-oh", Source: "equipped", Slot: wowthing.SlotOffHand,
			ItemID: 272278, Name: "Off Glaive", ItemLevel: 305,
			InventoryType: wowthing.InvOneHand, ClassID: ItemClassWeapon, SubclassID: WeaponWarglaive,
			PrimaryStat: PrimaryStatIntellect,
		}
		return wowthing.CharacterProfile{
			Name:          "TransmogDH",
			ClassID:       12,
			ActiveSpecID:  1480,
			SpecName:      "Devourer",
			Gold:          10000,
			EquippedItems: eq,
			Currencies: map[int]wowthing.CurrencyBalance{
				3445: {CurrencyID: 3445, Name: "Hero Mistcrest", Quantity: heroCrests},
			},
		}
	}

	heroOnlyOpts := OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 100,
		TierAppearance:  upgrades.TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}},
	}

	// Scenario A (Option A): Only 8/9 armor slots have Hero (Feet is Champion 6/6, Head is Hero 4/6).
	// Even with 200 spare Hero crests, Hero Weapon MUST NOT spend crests because Feet hasn't reached Hero 6/6,
	// while Hero Head DOES upgrade to 6/6 and a 0-crest gold-only upgrade on a ring/weapon STILL works!
	charA := baseChar(200)
	charA.EquippedItems[wowthing.SlotFeet] = makeArmor(wowthing.SlotFeet, wowthing.InvFeet, 973, "Champion", champBonuses, 6, 308)
	charA.EquippedItems[wowthing.SlotHead] = makeArmor(wowthing.SlotHead, wowthing.InvHead, 974, "Hero", heroBonuses, 4, 315)
	// Add a free 0-crest gold-only upgrade on a ring (slotHW[Finger] = 308, ring at 305 -> 308 for 0 crests).
	charA.EquippedItems[wowthing.SlotRing1] = wowthing.GearItem{
		InstanceID: "eq-r1", Source: "equipped", Slot: wowthing.SlotRing1,
		ItemID: 275526, Name: "Hero Ring", ItemLevel: 305, InventoryType: wowthing.InvFinger,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	charA.HighestItemLevel = map[int]int{wowthing.RedundancyFinger: 308}

	genA := GenerateLegalLoadouts(charA, rules, heroOnlyOpts)
	if len(genA.Candidates) == 0 {
		t.Fatalf("Scenario A: expected non-empty candidates")
	}
	foundHeadMax := false
	foundFreeRing := false
	for _, c := range genA.Candidates {
		if mh := c.Slots[wowthing.SlotMainHand]; mh.TotalCrestCost() > 0 {
			t.Fatalf("Scenario A: weapon must NOT spend crests while Feet is Champion (not all 9 armor slots maxed), got MH=%+v", mh)
		}
		if r1 := c.Slots[wowthing.SlotRing1]; r1.TotalCrestCost() > 0 {
			t.Fatalf("Scenario A: ring must NOT spend crests while Feet is Champion, got R1=%+v", r1)
		}
		if r1 := c.Slots[wowthing.SlotRing1]; r1.TargetItemLvl == 308 && r1.TotalCrestCost() == 0 {
			foundFreeRing = true
		}
		if head := c.Slots[wowthing.SlotHead]; head.TargetItemLvl == 321 {
			foundHeadMax = true
		}
	}
	if !foundHeadMax {
		t.Fatalf("Scenario A: expected Hero Head to upgrade to 6/6 (321)")
	}
	if !foundFreeRing {
		t.Fatalf("Scenario A: expected free (0-crest) gold-only ring upgrade to remain allowed")
	}

	// Scenario B: All 9 armor slots own Hero/Myth (7 Hero 6/6 + Myth 1/6 Belt + Hero 5/6 Head needing 20 crests),
	// with 60 Hero crests available -> Head MUST reach 6/6 before Weapon can spend the remaining 40 Hero crests!
	charB := baseChar(60)
	charB.EquippedItems[wowthing.SlotWaist] = makeArmor(wowthing.SlotWaist, wowthing.InvWaist, 978, "Myth", mythBonuses, 1, 318)
	charB.EquippedItems[wowthing.SlotHead] = makeArmor(wowthing.SlotHead, wowthing.InvHead, 974, "Hero", heroBonuses, 5, 318)

	genB := GenerateLegalLoadouts(charB, rules, heroOnlyOpts)
	foundHeadMaxAndWeaponUp := false
	for _, c := range genB.Candidates {
		head := c.Slots[wowthing.SlotHead]
		mh := c.Slots[wowthing.SlotMainHand]
		if mh.TotalCrestCost() > 0 && head.TargetRank < 6 {
			t.Fatalf("Scenario B: weapon spent crests (%d) while Head was only %d/6", mh.TotalCrestCost(), head.TargetRank)
		}
		if head.TargetRank == 6 && mh.TargetItemLvl == 311 && mh.CrestCost == 40 {
			foundHeadMaxAndWeaponUp = true
		}
	}
	if !foundHeadMaxAndWeaponUp {
		t.Fatalf("Scenario B: expected candidate that maxes Head to 6/6 (20 crests) and spends leftover 40 crests on Weapon (305->311)")
	}

	// Scenario C: All 9 armor slots own Hero/Myth, Head is Hero 4/6 (needs 40 crests), only 20 Hero crests available.
	// Head cannot reach 6/6 -> Weapon must NOT spend crests, and the 20 crests go strictly to Head (4/6 -> 5/6).
	charC := baseChar(20)
	charC.EquippedItems[wowthing.SlotHead] = makeArmor(wowthing.SlotHead, wowthing.InvHead, 974, "Hero", heroBonuses, 4, 315)
	genC := GenerateLegalLoadouts(charC, rules, heroOnlyOpts)
	foundHead5 := false
	for _, c := range genC.Candidates {
		if mh := c.Slots[wowthing.SlotMainHand]; mh.TotalCrestCost() > 0 {
			t.Fatalf("Scenario C: weapon must NOT spend crests when Head cannot reach 6/6, got MH=%+v", mh)
		}
		if head := c.Slots[wowthing.SlotHead]; head.TargetRank == 5 && head.CrestCost == 20 {
			foundHead5 = true
		}
	}
	if !foundHead5 {
		t.Fatalf("Scenario C: expected Hero Head to upgrade 4/6 -> 5/6 with the 20 Hero crests")
	}
}

func TestTierSetPreservationWithoutCatalystAndBootstrapDedup(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}

	makeHero := func(inst, src string, slot, inv, itemID int, name string) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID: inst, Source: src, Slot: slot, ItemID: itemID, Name: name,
			ItemLevel: 305, InventoryType: inv, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
			BonusIDs: []int{heroBonuses[0]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
				BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
			},
		}
	}
	makeChampFodder := func(inst string, slot, inv, itemID int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID: inst, Source: "bag", Slot: slot, ItemID: itemID, Name: "Champ Fodder",
			ItemLevel: 305, InventoryType: inv, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
			BonusIDs: []int{champBonuses[4]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID: 973, TrackName: "Champion", CurrentRank: 5, MaxRank: 6,
				BonusID: champBonuses[4], TrackBonusIDs: champBonuses, CurrentSeason: true,
			},
		}
	}

	// Reproduces Forfite run 53e4990d (Catalyst OFF, QE Live without Stage 0):
	// Equipped S2 Tier Head (271528) + S2 Tier Hands (271529), bag non-tier Hero Hands ("bag-1" < "eq-10"),
	// plus Champion bag fodder across Head, Chest, Wrist, Hands that previously caused 2^4=16 identical-gear
	// bootstrap permutations and pushed S2 Tier Hands out of top candidates.
	char := wowthing.CharacterProfile{
		Name:         "Forfite",
		ClassID:      11,
		ActiveSpecID: 105,
		SpecName:     "Restoration",
		Role:         "heal",
		Gold:         20000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Name: "Champion Mistcrest", Quantity: 100},
			3445: {CurrencyID: 3445, Name: "Hero Mistcrest", Quantity: 400},
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:  makeHero("eq-1", "equipped", wowthing.SlotHead, wowthing.InvHead, 271528, "Enigmatic Dreamwatcher's Somnolent Stare"),
			wowthing.SlotChest: makeHero("eq-5", "equipped", wowthing.SlotChest, wowthing.InvChest, 275516, "Preyhunter's Sleek Jerkin"),
			wowthing.SlotWrist: makeHero("eq-9", "equipped", wowthing.SlotWrist, wowthing.InvWrist, 275512, "Preyhunter's Sleek Armlets"),
			wowthing.SlotHands: makeHero("eq-10", "equipped", wowthing.SlotHands, wowthing.InvHands, 271529, "Enigmatic Dreamwatcher's Gauntlets"),
		},
		BagItems: []wowthing.GearItem{
			makeHero("bag-1", "bag", 1, wowthing.InvHands, 272241, "Miststalker's Grips"),
			makeChampFodder("bag-c-head", 2, wowthing.InvHead, 279001),
			makeChampFodder("bag-c-chest", 3, wowthing.InvChest, 279002),
			makeChampFodder("bag-c-wrist", 4, wowthing.InvWrist, 279003),
			makeChampFodder("bag-c-hands", 5, wowthing.InvHands, 279004),
		},
	}

	gen := GenerateLegalLoadouts(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 40,
	})
	if len(gen.Candidates) == 0 {
		t.Fatalf("expected non-empty candidates")
	}

	// 1. Top candidate must preserve S2 2pc (271528 Head + 271529 Hands at 321) instead of swapping to bag-1!
	top := gen.Candidates[0]
	if top.Slots[wowthing.SlotHands].BaseItem.ItemID != 271529 || top.Slots[wowthing.SlotHands].TargetItemLvl != 321 {
		t.Fatalf("expected #1 candidate to keep S2 tier Hands (271529) upgraded to 321, got %+v", top.Slots[wowthing.SlotHands])
	}

	// 2. Identical gear sets must be deduplicated (no duplicate gear signatures across candidates)
	//    and the Hero-crest-saving Champion-bootstrapped path must be preferred for that gear set!
	seenGear := make(map[string]bool, len(gen.Candidates))
	for _, c := range gen.Candidates {
		sig := loadoutGearSignature(c.Slots)
		if seenGear[sig] {
			t.Fatalf("found duplicate identical-gear bootstrap candidate in finalized list: %s", c.ID)
		}
		seenGear[sig] = true
	}
	if top.Budget.CrestsSpent[3444] == 0 {
		t.Fatalf("expected deduplicated top 321 candidate to prefer Hero-crest-saving Champion bootstrap path, got crests=%+v", top.Budget.CrestsSpent)
	}
}

func TestWeaponDiversitySafeguardPreventsStage0Crowding(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	char := wowthing.CharacterProfile{
		Name:         "Forfite",
		ClassID:      11,
		ActiveSpecID: 105,
		SpecName:     "Restoration",
		Role:         "heal",
		Gold:         10000,
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead:     {InstanceID: "eq-head", Source: "equipped", Slot: wowthing.SlotHead, ItemID: 271528, Name: "Head A", ItemLevel: 305, InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorLeather},
			wowthing.SlotNeck:     {InstanceID: "eq-neck", Source: "equipped", Slot: wowthing.SlotNeck, ItemID: 275530, Name: "Neck A", ItemLevel: 305, InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
			wowthing.SlotBack:     {InstanceID: "eq-back", Source: "equipped", Slot: wowthing.SlotBack, ItemID: 275522, Name: "Back A", ItemLevel: 305, InventoryType: wowthing.InvBack, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
			wowthing.SlotWrist:    {InstanceID: "eq-wrist", Source: "equipped", Slot: wowthing.SlotWrist, ItemID: 275512, Name: "Wrist A", ItemLevel: 305, InventoryType: wowthing.InvWrist, ClassID: ItemClassArmor, SubclassID: ArmorLeather},
			wowthing.SlotWaist:    {InstanceID: "eq-waist", Source: "equipped", Slot: wowthing.SlotWaist, ItemID: 275513, Name: "Waist A", ItemLevel: 305, InventoryType: wowthing.InvWaist, ClassID: ItemClassArmor, SubclassID: ArmorLeather},
			wowthing.SlotMainHand: {InstanceID: "eq-scepter", Source: "equipped", Slot: wowthing.SlotMainHand, ItemID: 272273, Name: "Enshrined Ceremonial Scepter", ItemLevel: 305, InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: WeaponStaff, PrimaryStat: PrimaryStatIntellect},
		},
		BagItems: []wowthing.GearItem{
			{InstanceID: "bag-cane", Source: "bag", Slot: 1, ItemID: 245770, Name: "Aln'hara Cane", ItemLevel: 285, InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: WeaponStaff, PrimaryStat: PrimaryStatIntellect},
			{InstanceID: "bag-neck", Source: "bag", Slot: 2, ItemID: 279011, Name: "Neck B", ItemLevel: 305, InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
			{InstanceID: "bag-back", Source: "bag", Slot: 3, ItemID: 275525, Name: "Back B", ItemLevel: 305, InventoryType: wowthing.InvBack, ClassID: ItemClassArmor, SubclassID: ArmorMisc},
			{InstanceID: "bag-wrist", Source: "bag", Slot: 4, ItemID: 275519, Name: "Wrist B", ItemLevel: 305, InventoryType: wowthing.InvWrist, ClassID: ItemClassArmor, SubclassID: ArmorLeather},
			{InstanceID: "bag-waist", Source: "bag", Slot: 5, ItemID: 272245, Name: "Waist B", ItemLevel: 305, InventoryType: wowthing.InvWaist, ClassID: ItemClassArmor, SubclassID: ArmorLeather},
		},
	}

	// Stage 0 gives bag-cane a tiny +3.1 lead over eq-scepter (0.0), while the 2^4=16 armor/neck combos
	// span only 0..1.5 points — so without weapon diversity, all 12 slots would have bag-cane and 0 would have eq-scepter!
	variantDPS := map[string]float64{
		"w:bag-cane@0":   3.1,
		"w:eq-scepter@0": 0.0,
		"bag-neck@0":     0.6,
		"bag-back@0":     0.4,
		"bag-wrist@0":    0.3,
		"bag-waist@0":    0.2,
	}

	gen := GenerateLegalLoadoutsWithScores(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeExisting,
		MaxCombinations: 12,
	}, variantDPS)

	if len(gen.Candidates) > 12 {
		t.Fatalf("expected candidates capped at MaxCombinations=12, got %d", len(gen.Candidates))
	}

	foundBestArmorWithCane := false
	foundBestArmorWithScepter := false
	for _, c := range gen.Candidates {
		bestArmor := c.Slots[wowthing.SlotNeck].BaseItem.InstanceID == "bag-neck" &&
			c.Slots[wowthing.SlotBack].BaseItem.InstanceID == "bag-back" &&
			c.Slots[wowthing.SlotWrist].BaseItem.InstanceID == "bag-wrist" &&
			c.Slots[wowthing.SlotWaist].BaseItem.InstanceID == "bag-waist"
		if bestArmor && c.Slots[wowthing.SlotMainHand].BaseItem.InstanceID == "bag-cane" {
			foundBestArmorWithCane = true
		}
		if bestArmor && c.Slots[wowthing.SlotMainHand].BaseItem.InstanceID == "eq-scepter" {
			foundBestArmorWithScepter = true
		}
	}
	if !foundBestArmorWithCane || !foundBestArmorWithScepter {
		t.Fatalf("expected top armor loadout tested with BOTH bag-cane and eq-scepter, got cane=%v scepter=%v", foundBestArmorWithCane, foundBestArmorWithScepter)
	}
}

func TestSlotLevelAppearanceUpgradeUnlocksAlternateGoldOnlyAndLeftoverWeapon(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}
	warbandAchieves := map[int]int64{62412: 1, 62414: 1}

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

	// 8/9 armor slots at Hero 6/6; Waist has Champion Preyhunter's Sleek Belt (292) equipped
	// + Hero Miststalker's Cinch (305) in bags; Hero Weapon (305) equipped.
	// With 100 Hero + 20 Champion crests and TierAppearance(Hero):
	// Upgrading Champion belt (292->308, 10 Champ) + bag Hero belt (305->321, 40 Hero, IsAppearance)
	// must satisfy Waist AND unlock the remaining 60 Hero crests for the Hero Weapon!
	eq := make(map[int]wowthing.GearItem)
	for slot, inv := range slotToInv {
		eq[slot] = wowthing.GearItem{
			InstanceID: fmt.Sprintf("eq-%d", slot), Source: "equipped", Slot: slot,
			ItemID: 271000 + slot, Name: fmt.Sprintf("Hero %d", slot), ItemLevel: 321,
			InventoryType: inv, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
			BonusIDs: []int{heroBonuses[5]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID: 974, TrackName: "Hero", CurrentRank: 6, MaxRank: 6,
				BonusID: heroBonuses[5], TrackBonusIDs: heroBonuses, CurrentSeason: true,
			},
		}
	}
	eq[wowthing.SlotWaist] = wowthing.GearItem{
		InstanceID: "eq-waist-champ", Source: "equipped", Slot: wowthing.SlotWaist,
		ItemID: 275513, Name: "Preyhunter's Sleek Belt", ItemLevel: 292,
		InventoryType: wowthing.InvWaist, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
		BonusIDs: []int{champBonuses[0], 13695},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 973, TrackName: "Champion", CurrentRank: 1, MaxRank: 6,
			BonusID: champBonuses[0], TrackBonusIDs: champBonuses, CurrentSeason: true,
		},
	}
	eq[wowthing.SlotMainHand] = wowthing.GearItem{
		InstanceID: "eq-mh", Source: "equipped", Slot: wowthing.SlotMainHand,
		ItemID: 272273, Name: "Hero Staff", ItemLevel: 305,
		InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: WeaponStaff,
		PrimaryStat: PrimaryStatIntellect, BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}

	char := wowthing.CharacterProfile{
		Name:              "Forfite",
		ClassID:           11,
		ActiveSpecID:      105,
		SpecName:          "Restoration",
		Gold:              10000,
		CompletedAchieves: warbandAchieves,
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Name: "Champion Mistcrest", Quantity: 20},
			3445: {CurrencyID: 3445, Name: "Hero Mistcrest", Quantity: 100},
		},
		EquippedItems: eq,
		BagItems: []wowthing.GearItem{
			{
				InstanceID: "bag-hero-waist", Source: "bag", Slot: 1,
				ItemID: 272245, Name: "Miststalker's Cinch", ItemLevel: 305,
				InventoryType: wowthing.InvWaist, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
				BonusIDs: []int{heroBonuses[0]},
				Upgrade: &wowthing.UpgradeInfo{
					TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
					BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
				},
			},
		},
	}

	gen := GenerateLegalLoadouts(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 60,
		TierAppearance:  upgrades.TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}},
	})

	foundBelt308PlusWeapon321 := false
	for _, c := range gen.Candidates {
		w := c.Slots[wowthing.SlotWaist]
		mh := c.Slots[wowthing.SlotMainHand]
		if w.BaseItem.InstanceID == "eq-waist-champ" && w.TargetItemLvl == 308 && w.HasAppearanceBootstrap() && mh.TargetItemLvl == 321 {
			if c.Budget.CrestsSpent[3444] == 10 && c.Budget.CrestsSpent[3445] == 90 {
				foundBelt308PlusWeapon321 = true
			}
		}
	}
	if !foundBelt308PlusWeapon321 {
		t.Fatalf("expected candidate equipping Champion Belt 308 (10 Champ) + bag Hero Belt 321 (40 Hero) AND unlocking Weapon 321 (50 Hero)")
	}

	// Case 2: BiS non-tier Hero Hands equipped + dropped S2 Tier Hero Hands (271529) in bags.
	// Deduplication must prefer the bag-tier appearance bootstrap path (same Hero crests, 0 Catalyst needed)!
	waistMax := char.BagItems[0]
	waistMax.Upgrade.CurrentRank = 6
	waistMax.ItemLevel = 321
	eq[wowthing.SlotWaist] = waistMax
	eq[wowthing.SlotHands] = wowthing.GearItem{
		InstanceID: "eq-bis-hands", Source: "equipped", Slot: wowthing.SlotHands,
		ItemID: 272241, Name: "Miststalker's Grips", ItemLevel: 305,
		InventoryType: wowthing.InvHands, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	char2 := char
	char2.EquippedItems = eq
	char2.BagItems = []wowthing.GearItem{
		{
			InstanceID: "bag-tier-hands", Source: "bag", Slot: 2,
			ItemID: 271529, Name: "Enigmatic Dreamwatcher's Gauntlets", ItemLevel: 305,
			InventoryType: wowthing.InvHands, ClassID: ItemClassArmor, SubclassID: ArmorLeather,
			BonusIDs: []int{heroBonuses[0]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
				BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
			},
		},
	}
	gen2 := GenerateLegalLoadouts(char2, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 40,
		TierAppearance:  upgrades.TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}},
	})
	foundBiSHandsViaBagTier := false
	for _, c := range gen2.Candidates {
		h := c.Slots[wowthing.SlotHands]
		if h.BaseItem.InstanceID == "eq-bis-hands" && h.TargetItemLvl == 321 {
			if !h.HasAppearanceBootstrap() || h.CrestCost != 0 {
				t.Fatalf("expected BiS non-tier Hero Hands 321 to prefer 0-crest path bootstrapped via bag S2 Tier Hands (271529), got %+v", h)
			}
			foundBiSHandsViaBagTier = true
		}
	}
	if !foundBiSHandsViaBagTier {
		t.Fatalf("expected candidate equipping BiS non-tier Hero Hands 321 via bag S2 Tier Hands appearance bootstrap")
	}
}

func TestGenerateLegalLoadouts_BlocksChampionToHeroConversionWithoutCharacterAll308(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}

	// Character has account-wide Champion/Hero Warband discount achievements (62412/62414),
	// 90 Champion Mistcrests, 0 Hero Mistcrests, and one ring at 282 (< 308).
	// Beam search MUST NOT generate any Hero upgrade candidate that converts Champion -> Hero!
	char := wowthing.CharacterProfile{
		Name:         "Andazari",
		ClassID:      6,
		ActiveSpecID: 252, // Unholy DK
		Gold:         50000,
		CompletedAchieves: map[int]int64{
			62411: 1796000000,
			62412: 1796000000,
			62414: 1796000000,
		},
		Currencies: map[int]wowthing.CurrencyBalance{
			3444: {CurrencyID: 3444, Quantity: 90}, // Champion Mistcrest
			3445: {CurrencyID: 3445, Quantity: 0},  // Hero Mistcrest
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead: {
				InstanceID: "eq-1", Source: "equipped", Slot: wowthing.SlotHead,
				ItemID: 271470, Name: "Hero Helm", ItemLevel: 305,
				InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
				BonusIDs: []int{heroBonuses[0]},
				Upgrade: &wowthing.UpgradeInfo{
					TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
					BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
				},
			},
			wowthing.SlotRing1: {
				InstanceID: "eq-11", Source: "equipped", Slot: wowthing.SlotRing1,
				ItemID: 270001, Name: "Low Ring", ItemLevel: 282,
				InventoryType: wowthing.InvFinger,
			},
			wowthing.SlotMainHand: {
				InstanceID: "eq-16", Source: "equipped", Slot: wowthing.SlotMainHand,
				ItemID: 270016, Name: "Runeblade", ItemLevel: 311,
				InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: Weapon2HSword,
				PrimaryStat: PrimaryStatStrength,
			},
		},
		HighestItemLevel: map[int]int{
			wowthing.RedundancyHead:     305,
			wowthing.RedundancyNeck:     308,
			wowthing.RedundancyShoulder: 321,
			wowthing.RedundancyChest:    308,
			wowthing.RedundancyWaist:    308,
			wowthing.RedundancyLegs:     308,
			wowthing.RedundancyFeet:     308,
			wowthing.RedundancyWrist:    308,
			wowthing.RedundancyHand:     308,
			wowthing.RedundancyCloak:    308,
			wowthing.RedundancyFinger:   282, // blocks Veteran->Champion and Champion->Hero!
			wowthing.RedundancyTrinket:  308,
			wowthing.RedundancyTwohand:  311,
		},
	}

	gen := GenerateLegalLoadouts(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 20,
	})
	for _, c := range gen.Candidates {
		if len(c.Budget.Conversions) > 0 {
			t.Fatalf("expected 0 crest up-conversions when Finger=282 < 308, got %+v", c.Budget.Conversions)
		}
		if c.Slots[wowthing.SlotHead].TargetItemLvl > 305 {
			t.Fatalf("expected Hero helm to remain 305 with 0 Hero crests and locked Champion->Hero conversion, got %+v", c.Slots[wowthing.SlotHead])
		}
	}

	// Now raise Finger and Head watermarks to >= 308: Champion -> Hero unlocks, allowing 90 Champion -> 30 Hero
	// (3 ranks with 50% Warband Hero discount -> 308 free + 311 + 314 + 318 = 30 Hero crests!).
	char.HighestItemLevel[wowthing.RedundancyFinger] = 308
	char.HighestItemLevel[wowthing.RedundancyHead] = 308
	genUnlocked := GenerateLegalLoadouts(char, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 20,
	})
	foundConverted := false
	for _, c := range genUnlocked.Candidates {
		if c.Slots[wowthing.SlotHead].TargetItemLvl == 318 && len(c.Budget.Conversions) == 1 && c.Budget.Conversions[0].FromCurrencyID == 3444 && c.Budget.Conversions[0].ToCurrencyID == 3445 {
			foundConverted = true
		}
	}
	if !foundConverted {
		t.Fatalf("expected Champion->Hero up-conversion to unlock once all slots >= 308 (candidates=%d)", len(genUnlocked.Candidates))
	}
}

func TestBagFodderPriority_StrictAndPreferSavingsAndStandalone(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}
	champBonuses := []int{12833, 12834, 12835, 12836, 12837, 12838}

	// Warrior wearing Hero 1/6 (305) Head + Hero 1/6 (305) Boots + 321 Weapon,
	// with a Champion 5/6 (305) Plate Helm in bags as bag fodder!
	// With Warband 50% discount:
	// - Head via bag fodder: 10 Champion + 40 Hero -> 321 (saves 10 Hero crests!)
	// - Boots full-price (no fodder): 50 Hero -> 321 (40 Hero -> 318)
	headHero := wowthing.GearItem{
		InstanceID: "eq-head", Source: "equipped", Slot: wowthing.SlotHead,
		ItemID: 271470, Name: "Hero Helm", ItemLevel: 305,
		InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	bootsHero := wowthing.GearItem{
		InstanceID: "eq-boots", Source: "equipped", Slot: wowthing.SlotFeet,
		ItemID: 271478, Name: "Hero Boots", ItemLevel: 305,
		InventoryType: wowthing.InvFeet, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	bagChampHelm := wowthing.GearItem{
		InstanceID: "bag-champ-head", Source: "bag", Slot: 1,
		ItemID: 279970, Name: "Champion Fodder Helm", ItemLevel: 305,
		InventoryType: wowthing.InvHead, ClassID: ItemClassArmor, SubclassID: ArmorPlate,
		BonusIDs: []int{champBonuses[4]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 973, TrackName: "Champion", CurrentRank: 5, MaxRank: 6,
			BonusID: champBonuses[4], TrackBonusIDs: champBonuses, CurrentSeason: true,
		},
	}

	makeChar := func(heroCrests int) wowthing.CharacterProfile {
		return wowthing.CharacterProfile{
			Name:         "FodderTester",
			ClassID:      1,
			ActiveSpecID: 71, // Arms Warrior
			Gold:         50000,
			CompletedAchieves: map[int]int64{
				62412: 1796000000,
				62414: 1796000000,
			},
			Currencies: map[int]wowthing.CurrencyBalance{
				3444: {CurrencyID: 3444, Quantity: 20},
				3445: {CurrencyID: 3445, Quantity: heroCrests},
			},
			EquippedItems: map[int]wowthing.GearItem{
				wowthing.SlotHead: headHero,
				wowthing.SlotFeet: bootsHero,
				wowthing.SlotMainHand: {
					InstanceID: "eq-16", Source: "equipped", Slot: wowthing.SlotMainHand,
					ItemID: 270016, Name: "Greatsword", ItemLevel: 321,
					InventoryType: wowthing.InvTwoHand, ClassID: ItemClassWeapon, SubclassID: Weapon2HSword,
					PrimaryStat: PrimaryStatStrength,
				},
			},
			BagItems: []wowthing.GearItem{bagChampHelm},
		}
	}

	// Stage 0 gives Boots slightly higher DPS than Head so default DPS mode would pick Boots!
	variantDPS := map[string]float64{
		"eq-boots@5": 550,
		"eq-boots@6": 650,
		"eq-head@6":  500,
		"eq-head@5":  400,
	}

	// 1. Strict Priority with 40 Hero crests: full-price Boots MUST NOT spend Hero crests while Head isn't maxed,
	//    and Head (via bag fodder) MUST reach 321!
	genStrict40 := GenerateLegalLoadoutsWithScores(makeChar(40), rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 30,
		BagFodder:       upgrades.BagFodderOptions{Mode: upgrades.BagFodderStrict},
	}, variantDPS)
	foundHead321 := false
	for _, c := range genStrict40.Candidates {
		boots := c.Slots[wowthing.SlotFeet]
		head := c.Slots[wowthing.SlotHead]
		if boots.CrestCost > 0 && head.TargetItemLvl < 321 {
			t.Fatalf("strict bag-fodder priority must block full-price Boots upgrade while discounted Head is unmaxed: head=%+v boots=%+v", head, boots)
		}
		if head.TargetItemLvl == 321 && head.HasBootstrap() && boots.TargetItemLvl == 305 {
			foundHead321 = true
		}
	}
	if !foundHead321 {
		t.Fatalf("expected strict bag-fodder priority to max Head to 321 via bag fodder with 40 Hero crests")
	}

	// 2. Strict Priority with 70 Hero crests: Head maxes to 321 (40 Hero + 10 Champ), unlocking 30 leftover Hero
	//    crests for Boots (305 -> 315, Hero 4/6)!
	genStrict70 := GenerateLegalLoadoutsWithScores(makeChar(70), rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 30,
		BagFodder:       upgrades.BagFodderOptions{Mode: upgrades.BagFodderStrict},
	}, variantDPS)
	foundHead321AndBoots315 := false
	for _, c := range genStrict70.Candidates {
		if c.Slots[wowthing.SlotHead].TargetItemLvl == 321 && c.Slots[wowthing.SlotFeet].TargetItemLvl == 315 {
			foundHead321AndBoots315 = true
		}
	}
	if !foundHead321AndBoots315 {
		t.Fatalf("expected leftover Hero crests to unlock Boots (315) once discounted Head reaches 321")
	}

	// 3. Prefer Crest Savings with 50 Hero crests: both Boots 321 (0 saved, +650 DPS) and Head 321 (10 Hero saved, +500 DPS)
	//    are legal; selectTopCandidatesForFodderSavings MUST rank Head 321 (10 Hero saved) first!
	genSavings := GenerateLegalLoadoutsWithScores(makeChar(50), rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 30,
		BagFodder:       upgrades.BagFodderOptions{Mode: upgrades.BagFodderPreferSavings},
	}, variantDPS)
	scores := make(map[string]float64, len(genSavings.Candidates))
	for _, c := range genSavings.Candidates {
		dps := 100000.0
		if c.Slots[wowthing.SlotFeet].TargetItemLvl == 321 {
			dps += 650
		}
		if c.Slots[wowthing.SlotHead].TargetItemLvl == 321 {
			dps += 500
		}
		scores[c.ID] = dps
	}
	picked := selectTopCandidatesForFodderSavings(genSavings.Candidates, scores, 100000.0, rules, 4)
	if len(picked) == 0 || picked[0].Budget.FodderCrestsSaved != 10 || picked[0].Slots[wowthing.SlotHead].TargetItemLvl != 321 {
		t.Fatalf("expected Prefer Crest Savings to rank Head 321 (10 Hero crests saved) #1, got %+v", picked[0])
	}

	// 4. Combined Tier Appearance Priority (Hero) + Strict Bag Fodder Priority (reproduces Zorajini):
	//    Character has Hero Neck + Champion bag fodder Neck (non-appearance!), Hero Head + Champion bag fodder Head,
	//    and Hero Boots (no fodder). With 70 Hero crests, Neck MUST spend 0 Hero crests (blocked by Tier Appearance),
	//    Head (fodder-discounted armor) MUST max to 321 first (40 Hero), and remaining 30 Hero crests unlock Boots (315)!
	charCombined := makeChar(70)
	charCombined.EquippedItems[wowthing.SlotNeck] = wowthing.GearItem{
		InstanceID: "eq-neck", Source: "equipped", Slot: wowthing.SlotNeck,
		ItemID: 275531, Name: "Hero Choker", ItemLevel: 305,
		InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: 0,
		BonusIDs: []int{heroBonuses[0]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 974, TrackName: "Hero", CurrentRank: 1, MaxRank: 6,
			BonusID: heroBonuses[0], TrackBonusIDs: heroBonuses, CurrentSeason: true,
		},
	}
	charCombined.BagItems = append(charCombined.BagItems, wowthing.GearItem{
		InstanceID: "bag-champ-neck", Source: "bag", Slot: 2,
		ItemID: 275530, Name: "Champion Fodder Neck", ItemLevel: 305,
		InventoryType: wowthing.InvNeck, ClassID: ItemClassArmor, SubclassID: 0,
		BonusIDs: []int{champBonuses[4]},
		Upgrade: &wowthing.UpgradeInfo{
			TrackID: 973, TrackName: "Champion", CurrentRank: 5, MaxRank: 6,
			BonusID: champBonuses[4], TrackBonusIDs: champBonuses, CurrentSeason: true,
		},
	})
	genCombined := GenerateLegalLoadoutsWithScores(charCombined, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 30,
		TierAppearance:  upgrades.TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}},
		BagFodder:       upgrades.BagFodderOptions{Mode: upgrades.BagFodderStrict},
	}, variantDPS)
	foundCombined := false
	for _, c := range genCombined.Candidates {
		if c.Slots[wowthing.SlotNeck].TotalCrestCost() > 0 {
			t.Fatalf("expected Neck to spend 0 crests when Tier Appearance Priority is combined with Strict Bag Fodder, got %+v", c.Slots[wowthing.SlotNeck])
		}
		if c.Slots[wowthing.SlotFeet].CrestCost > 0 && c.Slots[wowthing.SlotHead].TargetItemLvl < 321 {
			t.Fatalf("expected fodder-discounted Head to max before full-price Boots when combined, got head=%+v boots=%+v", c.Slots[wowthing.SlotHead], c.Slots[wowthing.SlotFeet])
		}
		if c.Slots[wowthing.SlotHead].TargetItemLvl == 321 && c.Slots[wowthing.SlotFeet].TargetItemLvl == 315 && c.Slots[wowthing.SlotNeck].TargetItemLvl == 305 {
			foundCombined = true
		}
	}
	if !foundCombined {
		t.Fatalf("expected combined Tier Appearance + Strict Bag Fodder to max Head (321), spend leftover on Boots (315), and leave Neck at 305")
	}

	// 5. HoldFullPriceUntilAll9=true:
	//    5a. Missing Hero pieces in other armor slots (cannot reach 9/9 even with 200 Hero crests):
	//        Head (with Champion bag fodder) reaches 321, but full-price Boots MUST spend 0 Hero crests!
	genHoldMissing := GenerateLegalLoadoutsWithScores(makeChar(200), rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 30,
		TierAppearance:  upgrades.TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}},
		BagFodder:       upgrades.BagFodderOptions{Mode: upgrades.BagFodderStrict, HoldFullPriceUntilAll9: true},
	}, variantDPS)
	foundHoldHeadOnly := false
	for _, c := range genHoldMissing.Candidates {
		if c.Slots[wowthing.SlotFeet].CrestCost > 0 {
			t.Fatalf("HoldFullPriceUntilAll9 must block full-price Boots when 9/9 cannot be completed (missing Hero slots), got %+v", c.Slots[wowthing.SlotFeet])
		}
		if c.Slots[wowthing.SlotHead].TargetItemLvl == 321 && c.Slots[wowthing.SlotFeet].TargetItemLvl == 305 {
			foundHoldHeadOnly = true
		}
	}
	if !foundHoldHeadOnly {
		t.Fatalf("expected Head 321 via bag fodder with Boots held at 305 when 9/9 cannot be completed")
	}

	//    5b. Other 7 armor slots already at 321 so only Head (40 Hero via fodder) + Boots (50 Hero full-price)
	//        remain (90 Hero needed for 9/9). With only 70 Hero crests, 9/9 cannot be finished -> Boots MUST stay 305!
	makeAlmost9Of9Char := func(heroCrests int) wowthing.CharacterProfile {
		ch := makeChar(heroCrests)
		ch.HighestItemLevel = map[int]int{
			wowthing.RedundancyShoulder: 321,
			wowthing.RedundancyCloak:    321,
			wowthing.RedundancyChest:    321,
			wowthing.RedundancyWrist:    321,
			wowthing.RedundancyHand:     321,
			wowthing.RedundancyWaist:    321,
			wowthing.RedundancyLegs:     321,
		}
		return ch
	}
	genHoldShortCrests := GenerateLegalLoadoutsWithScores(makeAlmost9Of9Char(70), rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 30,
		TierAppearance:  upgrades.TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}},
		BagFodder:       upgrades.BagFodderOptions{Mode: upgrades.BagFodderStrict, HoldFullPriceUntilAll9: true},
	}, variantDPS)
	for _, c := range genHoldShortCrests.Candidates {
		if c.Slots[wowthing.SlotFeet].CrestCost > 0 {
			t.Fatalf("HoldFullPriceUntilAll9 must block partial full-price Boots upgrade when 70 Hero crests cannot finish 9/9 (needs 90), got %+v", c.Slots[wowthing.SlotFeet])
		}
	}

	//    5c. Same character with 90 Hero crests (40 Head + 50 Boots = exact 9/9 completion!):
	//        Full-price Boots MUST unlock and complete 9/9 (Head 321 + Boots 321)!
	genHoldCanFinish := GenerateLegalLoadoutsWithScores(makeAlmost9Of9Char(90), rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 30,
		TierAppearance:  upgrades.TierAppearanceOptions{Enabled: true, Tracks: []string{"Hero"}},
		BagFodder:       upgrades.BagFodderOptions{Mode: upgrades.BagFodderStrict, HoldFullPriceUntilAll9: true},
	}, variantDPS)
	foundAll9 := false
	for _, c := range genHoldCanFinish.Candidates {
		if c.Slots[wowthing.SlotHead].TargetItemLvl == 321 && c.Slots[wowthing.SlotFeet].TargetItemLvl == 321 {
			foundAll9 = true
		}
		// Partial full-price Boots (e.g. 315) without completing 9/9 must still be blocked.
		if c.Slots[wowthing.SlotFeet].CrestCost > 0 && c.Slots[wowthing.SlotFeet].TargetItemLvl < 321 {
			t.Fatalf("HoldFullPriceUntilAll9 must not allow partial full-price Boots without completing 9/9, got %+v", c.Slots[wowthing.SlotFeet])
		}
	}
	if !foundAll9 {
		t.Fatalf("expected HoldFullPriceUntilAll9 to unlock full-price Boots (321) when 90 Hero crests can finish all 9/9")
	}
}

func TestGenerateLegalLoadouts_PrunesStrictlyRankDominatedDuplicates(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	mythBonuses := []int{12841, 12842, 12843, 12844, 12845, 12846}
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}

	makeMyth := func(inst string, slot, inv, itemID int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        "equipped",
			Slot:          slot,
			ItemID:        itemID,
			Name:          inst,
			ItemLevel:     321,
			Quality:       4,
			InventoryType: inv,
			ClassID:       4,
			SubclassID:    4, // Plate
			PrimaryStat:   PrimaryStatStrength,
			BonusIDs:      []int{mythBonuses[1]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID:       978,
				TrackName:     "Myth",
				CurrentRank:   2,
				MaxRank:       6,
				CurrentSeason: true,
				TrackBonusIDs: mythBonuses,
			},
		}
	}

	makeRing := func(inst, src string, slot, itemID, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          inst,
			ItemLevel:     ilvl,
			Quality:       4,
			InventoryType: wowthing.InvFinger,
			ClassID:       4,
			SubclassID:    0,
			BonusIDs:      []int{heroBonuses[rank-1]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID:       974,
				TrackName:     "Hero",
				CurrentRank:   rank,
				MaxRank:       6,
				CurrentSeason: true,
				TrackBonusIDs: heroBonuses,
			},
		}
	}

	// Case 1: Single Myth Feet (321->328 with 40 Myth crests) + 1 bag Hero ring (305->321 gold-only).
	// For each ring loadout, only Feet 328 should survive; Feet 324 and Feet 321 are strictly dominated.
	charSingle := wowthing.CharacterProfile{
		Name:         "Revan",
		ClassID:      2, // Paladin
		ActiveSpecID: 66,
		Gold:         50000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3446: {CurrencyID: 3446, Name: "Myth Mistcrest", Quantity: 40},
		},
		HighestItemLevel: map[int]int{
			wowthing.RedundancyFeet:   321,
			wowthing.RedundancyFinger: 321,
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotFeet:  makeMyth("eq-feet", wowthing.SlotFeet, wowthing.InvFeet, 271467),
			wowthing.SlotRing1: makeRing("eq-r1", "equipped", wowthing.SlotRing1, 275527, 6, 321),
			wowthing.SlotRing2: makeRing("eq-r2", "equipped", wowthing.SlotRing2, 272148, 6, 321),
		},
		BagItems: []wowthing.GearItem{
			makeRing("bag-r3", "bag", 0, 275526, 1, 305),
		},
	}

	genSingle := GenerateLegalLoadouts(charSingle, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 50,
	})
	if len(genSingle.Candidates) == 0 {
		t.Fatalf("expected non-empty candidates for single-Myth character")
	}
	seenRingSets := make(map[string]int)
	for _, c := range genSingle.Candidates {
		feet := c.Slots[wowthing.SlotFeet]
		if feet.TargetItemLvl != 328 {
			t.Fatalf("expected strictly dominated lower-rank Feet (%d) to be pruned when Feet 328 is affordable; candidate=%s", feet.TargetItemLvl, c.ID)
		}
		rKey := c.Slots[wowthing.SlotRing1].BaseItem.InstanceID + "+" + c.Slots[wowthing.SlotRing2].BaseItem.InstanceID
		seenRingSets[rKey]++
		if seenRingSets[rKey] > 1 {
			t.Fatalf("expected at most 1 non-dominated candidate for ring pair %s, got %d", rKey, seenRingSets[rKey])
		}
	}
	if len(seenRingSets) < 2 {
		t.Fatalf("expected both equipped ring pair and bag ring swap to survive, got %v", seenRingSets)
	}

	// Case 2: Two Myth slots (Feet 321 & Hands 321) competing for 40 Myth crests (2 upgrades total).
	// All 3 Pareto-optimal splits (328/321, 324/324, 321/328) MUST survive, while dominated
	// under-spent copies (324/321, 321/324, 321/321) MUST be pruned.
	charSplit := wowthing.CharacterProfile{
		Name:         "RevanSplit",
		ClassID:      2,
		ActiveSpecID: 66,
		Gold:         50000,
		Currencies: map[int]wowthing.CurrencyBalance{
			3446: {CurrencyID: 3446, Name: "Myth Mistcrest", Quantity: 40},
		},
		HighestItemLevel: map[int]int{
			wowthing.RedundancyFeet: 321,
			wowthing.RedundancyHand: 321,
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotFeet:  makeMyth("eq-feet", wowthing.SlotFeet, wowthing.InvFeet, 271467),
			wowthing.SlotHands: makeMyth("eq-hands", wowthing.SlotHands, wowthing.InvHands, 271468),
		},
	}

	genSplit := GenerateLegalLoadouts(charSplit, rules, OptimizeOptions{
		Mode:            upgrades.ModeAllCurrency,
		MaxCombinations: 50,
	})
	gotPairs := make(map[string]bool)
	for _, c := range genSplit.Candidates {
		pair := fmt.Sprintf("%d/%d", c.Slots[wowthing.SlotFeet].TargetItemLvl, c.Slots[wowthing.SlotHands].TargetItemLvl)
		gotPairs[pair] = true
	}
	for _, want := range []string{"328/321", "324/324", "321/328"} {
		if !gotPairs[want] {
			t.Fatalf("expected Pareto-optimal crest split %s to be preserved, got %v", want, gotPairs)
		}
	}
	for _, forbidden := range []string{"324/321", "321/324", "321/321"} {
		if gotPairs[forbidden] {
			t.Fatalf("expected strictly dominated split %s to be pruned, got %v", forbidden, gotPairs)
		}
	}
}

func TestPruneRankDominatedCandidates_PreservesCatalystAndFodderSavings(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	baseItem := wowthing.GearItem{
		InstanceID: "eq-head",
		ItemID:     271500,
		Name:       "Test Helm",
		ItemLevel:  321,
	}

	// 1. Different Catalyst state on the exact same base item must NOT prune each other.
	uncatHigh := CandidateLoadout{
		ID: "c_1",
		Slots: map[int]upgrades.UpgradedItem{
			wowthing.SlotHead: {BaseItem: baseItem, TargetItemLvl: 328, Catalyzed: false},
		},
	}
	catLow := CandidateLoadout{
		ID: "c_2",
		Slots: map[int]upgrades.UpgradedItem{
			wowthing.SlotHead: {BaseItem: baseItem, TargetItemLvl: 324, Catalyzed: true, CatalyzedItemID: 249980},
		},
	}
	keptCat := pruneRankDominatedCandidates([]CandidateLoadout{uncatHigh, catLow}, false, upgrades.TierAppearancePlan{}, rules)
	if len(keptCat) != 2 {
		t.Fatalf("expected different Catalyst states on same item not to prune each other, got %d", len(keptCat))
	}

	// 2. When preferFodderSavings is active, a higher-ilvl candidate with LOWER fodder crest
	// savings must NOT prune a lower-ilvl candidate with HIGHER fodder crest savings.
	highNoSavings := CandidateLoadout{
		ID: "c_1",
		Slots: map[int]upgrades.UpgradedItem{
			wowthing.SlotHead: {BaseItem: baseItem, TargetItemLvl: 328},
		},
		Budget: upgrades.BudgetSummary{Affordable: true},
	}
	lowWithSavings := CandidateLoadout{
		ID: "c_2",
		Slots: map[int]upgrades.UpgradedItem{
			wowthing.SlotHead: {BaseItem: baseItem, TargetItemLvl: 324},
		},
		Budget: upgrades.BudgetSummary{
			Affordable:                  true,
			FodderCrestsSaved:           20,
			FodderCrestsSavedByCurrency: map[int]int{3445: 20},
		},
	}
	keptSavings := pruneRankDominatedCandidates([]CandidateLoadout{highNoSavings, lowWithSavings}, true, upgrades.TierAppearancePlan{}, rules)
	if len(keptSavings) != 2 {
		t.Fatalf("expected preferFodderSavings to protect higher-savings lower-ilvl candidate, got %d", len(keptSavings))
	}

	// When preferFodderSavings is off, highNoSavings strictly dominates lowWithSavings.
	keptDPS := pruneRankDominatedCandidates([]CandidateLoadout{highNoSavings, lowWithSavings}, false, upgrades.TierAppearancePlan{}, rules)
	if len(keptDPS) != 1 || keptDPS[0].ID != "c_1" {
		t.Fatalf("expected higher-ilvl candidate to prune lower-ilvl copy when preferFodderSavings is off, got %+v", keptDPS)
	}
}

func TestStage0PairedSlotCalibration_PreservesStrongSecondTrinketAndRing(t *testing.T) {
	rules := upgrades.DefaultMidnightSeason2Rules()
	heroBonuses := []int{12837, 12838, 12839, 12840, 12841, 12842}

	makeTrinket := func(inst, src string, slot, itemID, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          inst,
			ItemLevel:     ilvl,
			Quality:       4,
			InventoryType: wowthing.InvTrinket,
			ClassID:       4,
			SubclassID:    0,
		}
	}
	makeHeroRing := func(inst, src string, slot, itemID, rank, ilvl int) wowthing.GearItem {
		return wowthing.GearItem{
			InstanceID:    inst,
			Source:        src,
			Slot:          slot,
			ItemID:        itemID,
			Name:          inst,
			ItemLevel:     ilvl,
			Quality:       4,
			InventoryType: wowthing.InvFinger,
			ClassID:       4,
			SubclassID:    0,
			BonusIDs:      []int{heroBonuses[rank-1]},
			Upgrade: &wowthing.UpgradeInfo{
				TrackID:       974,
				TrackName:     "Hero",
				CurrentRank:   rank,
				MaxRank:       6,
				CurrentSeason: true,
				TrackBonusIDs: heroBonuses,
			},
		}
	}

	// Reproduces Demanda's exact scenario:
	//   trinket1 (weak, 292): Spirit-Rending Poison  (true value: 0)
	//   trinket2 (strong, 295): Glorious Crusader's Keepsake (true value: +9,050)
	//   bag trinkets: Shadow Shard Sliver (+8,389), Mk XII Gear Drive (+5,920), Ophidian Bone Whistle (+749)
	// Also tests Rings where ring2 (305 -> 321 upgradeable) is much stronger than ring1 (295).
	char := wowthing.CharacterProfile{
		Name:         "Demanda",
		ClassID:      12, // Demon Hunter
		ActiveSpecID: 1480,
		Gold:         50000,
		HighestItemLevel: map[int]int{
			wowthing.RedundancyFinger: 321,
		},
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotTrinket1: makeTrinket("eq-poison", "equipped", wowthing.SlotTrinket1, 274497, 292),
			wowthing.SlotTrinket2: makeTrinket("eq-keepsake", "equipped", wowthing.SlotTrinket2, 251792, 295),
			wowthing.SlotRing1:    makeHeroRing("eq-weak-ring", "equipped", wowthing.SlotRing1, 272101, 1, 305),
			wowthing.SlotRing2:    makeHeroRing("eq-strong-ring", "equipped", wowthing.SlotRing2, 272102, 2, 308),
		},
		BagItems: []wowthing.GearItem{
			makeTrinket("bag-sliver", "bag", 0, 280376, 282),
			makeTrinket("bag-geardrive", "bag", 0, 274891, 256),
			makeTrinket("bag-whistle", "bag", 0, 274496, 282),
			makeHeroRing("bag-ring-a", "bag", 0, 272103, 6, 321),
			makeHeroRing("bag-ring-b", "bag", 0, 272104, 6, 321),
		},
	}

	opts := OptimizeOptions{
		Mode:            upgrades.ModeGoldOnly,
		MaxCombinations: 50,
	}
	screenCands, candToVariant := BuildSingleSlotScreenCandidates(char, rules, opts)

	sawTrinketCal := false
	sawRingCal := false
	for _, vk := range candToVariant {
		slot, _, ok := parsePairedSlotCalibrationKey(vk)
		if !ok {
			continue
		}
		if slot == wowthing.SlotTrinket2 {
			sawTrinketCal = true
		}
		if slot == wowthing.SlotRing2 {
			sawRingCal = true
		}
	}
	if !sawTrinketCal || !sawRingCal {
		t.Fatalf("expected paired-slot calibration probes for both trinket2 and ring2 (trinket=%v, ring=%v)", sawTrinketCal, sawRingCal)
	}

	// Simulate an exact additive Stage 0 model:
	//   baseline DPS = 180,000 + sum(item true values)
	trinketVal := map[string]float64{
		"eq-poison":     0,
		"eq-keepsake":   9050,
		"bag-sliver":    8389,
		"bag-geardrive": 5920,
		"bag-whistle":   749,
	}
	ringVal := func(u upgrades.UpgradedItem) float64 {
		switch u.BaseItem.InstanceID {
		case "eq-weak-ring":
			return float64(u.TargetItemLvl-305) * 20 // 0 at 305, +320 at 321
		case "eq-strong-ring":
			return 4000 + float64(u.TargetItemLvl-308)*100 // +4000 at 308, +5300 at 321
		case "bag-ring-a":
			return 2500
		case "bag-ring-b":
			return 1500
		default:
			return 0
		}
	}
	evalSlots := func(slots map[int]upgrades.UpgradedItem) float64 {
		total := 180000.0
		total += trinketVal[slots[wowthing.SlotTrinket1].BaseItem.InstanceID]
		total += trinketVal[slots[wowthing.SlotTrinket2].BaseItem.InstanceID]
		total += ringVal(slots[wowthing.SlotRing1])
		total += ringVal(slots[wowthing.SlotRing2])
		return total
	}

	baselineDPS := 180000.0 + trinketVal["eq-poison"] + trinketVal["eq-keepsake"] + 0 + 4000
	candScores := make(map[string]float64, len(screenCands))
	for _, sc := range screenCands {
		candScores[sc.ID] = evalSlots(sc.Slots)
	}

	variantDPS := ResolveStage0VariantScores(char, candToVariant, candScores, baselineDPS)

	// Verify Keepsake (trinket2) calibrated to +9050 instead of 0.0.
	if got := variantDPS["eq-keepsake@0"]; got < 9049 || got > 9051 {
		t.Fatalf("expected eq-keepsake@0 calibrated to +9050, got %.1f", got)
	}
	// Verify strong ring2 calibrated BOTH at baseline (308 -> +4000) AND at upgraded 6/6 (321 -> +5300).
	if got := variantDPS["eq-strong-ring@2"]; got < 3999 || got > 4001 {
		t.Fatalf("expected eq-strong-ring@2 calibrated to +4000, got %.1f", got)
	}
	if got := variantDPS["eq-strong-ring@6"]; got < 5299 || got > 5301 {
		t.Fatalf("expected eq-strong-ring@6 calibrated to +5300, got %.1f", got)
	}

	// Beam search must rank (Shadow Shard Sliver + Glorious Crusader's Keepsake) AND
	// (bag-ring-a + upgraded eq-strong-ring 321) as #1 — never dropping Keepsake for Gear Drive!
	gen := GenerateLegalLoadoutsWithScores(char, rules, opts, variantDPS)
	if len(gen.Candidates) == 0 {
		t.Fatalf("expected non-empty candidates")
	}
	top := gen.Candidates[0]
	t1 := top.Slots[wowthing.SlotTrinket1].BaseItem.InstanceID
	t2 := top.Slots[wowthing.SlotTrinket2].BaseItem.InstanceID
	hasSliverKeepsake := (t1 == "bag-sliver" && t2 == "eq-keepsake") || (t1 == "eq-keepsake" && t2 == "bag-sliver")
	if !hasSliverKeepsake {
		t.Fatalf("expected #1 trinket pair to be Shadow Shard Sliver + Glorious Crusader's Keepsake, got (%s, %s)", t1, t2)
	}
	r1 := top.Slots[wowthing.SlotRing1]
	r2 := top.Slots[wowthing.SlotRing2]
	hasBestRings := (r1.BaseItem.InstanceID == "bag-ring-a" && r2.BaseItem.InstanceID == "eq-strong-ring" && r2.TargetItemLvl == 321) ||
		(r2.BaseItem.InstanceID == "bag-ring-a" && r1.BaseItem.InstanceID == "eq-strong-ring" && r1.TargetItemLvl == 321)
	if !hasBestRings {
		t.Fatalf("expected #1 ring pair to keep upgraded eq-strong-ring (321) + bag-ring-a, got (%s@%d, %s@%d)",
			r1.BaseItem.InstanceID, r1.TargetItemLvl, r2.BaseItem.InstanceID, r2.TargetItemLvl)
	}

	// Verify duplicate unique-equipped bag copy of trinket2 (e.g. looting a higher-ilvl Keepsake 321
	// while Keepsake 295 is equipped in trinket2) is legally screened in SlotTrinket2 (never dual-equipped
	// with eq-keepsake!) and calibrated onto the unified scale so it beats Keepsake 295 cleanly.
	charDup := char
	charDup.BagItems = append(append([]wowthing.GearItem(nil), char.BagItems...),
		makeTrinket("bag-keepsake-321", "bag", 0, 251792, 321),
	)
	dupScreen, dupMap := BuildSingleSlotScreenCandidates(charDup, rules, opts)
	trinketVal["bag-keepsake-321"] = 11050
	dupScores := make(map[string]float64, len(dupScreen))
	for _, sc := range dupScreen {
		t1ID := sc.Slots[wowthing.SlotTrinket1].BaseItem.ItemID
		t2ID := sc.Slots[wowthing.SlotTrinket2].BaseItem.ItemID
		if t1ID == t2ID && t1ID != 0 {
			t.Fatalf("Stage 0 must never dual-equip duplicate unique trinket ItemID %d (cand=%s)", t1ID, sc.ID)
		}
		dupScores[sc.ID] = evalSlots(sc.Slots)
	}
	dupVariantDPS := ResolveStage0VariantScores(charDup, dupMap, dupScores, baselineDPS)
	if got := dupVariantDPS["bag-keepsake-321@0"]; got < 11049 || got > 11051 {
		t.Fatalf("expected bag-keepsake-321@0 calibrated to +11050, got %.1f", got)
	}
	genDup := GenerateLegalLoadoutsWithScores(charDup, rules, opts, dupVariantDPS)
	if len(genDup.Candidates) == 0 {
		t.Fatalf("expected non-empty candidates for duplicate unique trinket case")
	}
	dt1 := genDup.Candidates[0].Slots[wowthing.SlotTrinket1].BaseItem.InstanceID
	dt2 := genDup.Candidates[0].Slots[wowthing.SlotTrinket2].BaseItem.InstanceID
	if !((dt1 == "bag-sliver" && dt2 == "bag-keepsake-321") || (dt1 == "bag-keepsake-321" && dt2 == "bag-sliver")) {
		t.Fatalf("expected #1 trinket pair to upgrade to bag-keepsake-321 + bag-sliver, got (%s, %s)", dt1, dt2)
	}
}







