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
	// direct = [45, 30, 0] can mint 15 tier-1 -> 45 tier-1 -> 15 tier-2.
	direct := [maxBeamTracks]int{45, 30, 0}
	if !canAffordPartialCrests([maxBeamTracks]int{0, 0, 15}, direct, 3, 45, 15) {
		t.Fatalf("expected 45 tier-0 + 30 tier-1 to afford 15 tier-2 via cascading up-conversion")
	}
	if canAffordPartialCrests([maxBeamTracks]int{0, 0, 20}, direct, 3, 45, 15) {
		t.Fatalf("expected 45 tier-0 + 30 tier-1 to NOT afford 20 tier-2")
	}
	if canAffordPartialCrests([maxBeamTracks]int{0, 0, 15}, [maxBeamTracks]int{0, 30, 0}, 3, 45, 15) {
		t.Fatalf("expected 30 tier-1 alone to NOT afford 15 tier-2")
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




