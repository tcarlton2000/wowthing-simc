package simc

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// SimSettings holds user-chosen SimulationCraft / QE Live encounter and buff parameters.
type SimSettings struct {
	Engine          string  `json:"engine,omitempty"`      // "simc" (default) or "qe-live" (healing)
	ContentType     string  `json:"contentType,omitempty"` // "Raid" or "Dungeon" (for qe-live)
	FightStyle         string  `json:"fightStyle"`                   // Patchwerk, DungeonSlice, HecticAddCleave, CleaveAdd, LightMovement, HeavyMovement
	EnableDungeonSlice bool    `json:"enableDungeonSlice,omitempty"` // Force enable_dungeon_slice=1 for classes where SimC disables DungeonSlice by default (e.g. Demon Hunter)
	Targets            int     `json:"targets"`                      // 1..20
	DurationSec    int     `json:"durationSec"`    // e.g. 300
	TargetError    float64 `json:"targetError"`    // e.g. 0.2
	Iterations     int     `json:"iterations"`     // optional override if > 0
	Bloodlust      bool    `json:"bloodlust"`
	ArcaneIntellect bool   `json:"arcaneIntellect"`
	BattleShout    bool    `json:"battleShout"`
	Fortitude      bool    `json:"fortitude"`
	MarkOfTheWild   bool    `json:"markOfTheWild"`
	ChaosBrand      bool    `json:"chaosBrand"`
	MysticTouch     bool    `json:"mysticTouch"`
	Skyfury         bool    `json:"skyfury"`
	HuntersMark     bool    `json:"huntersMark"`
	Bleeding        bool    `json:"bleeding"`
	Flask           string  `json:"flask"`          // empty or simc flask name
	Food           string  `json:"food"`           // empty or simc food name
	AugmentRune    bool    `json:"augmentRune"`
	Potion         string  `json:"potion"`         // empty or simc potion name
}

// DefaultSimSettings returns standard Raidbots-like Patchwerk defaults.
func DefaultSimSettings() SimSettings {
	return SimSettings{
		FightStyle:      "Patchwerk",
		Targets:         1,
		DurationSec:     300,
		TargetError:     0.2,
		Bloodlust:       true,
		ArcaneIntellect: true,
		BattleShout:     true,
		Fortitude:       true,
		MarkOfTheWild:   true,
		ChaosBrand:      true,
		MysticTouch:     true,
		Skyfury:         true,
		HuntersMark:     true,
		Bleeding:        true,
	}
}

var allowedFightStyles = map[string]bool{
	"Patchwerk":        true,
	"DungeonSlice":     true,
	"HecticAddCleave":  true,
	"CleaveAdd":        true,
	"LightMovement":    true,
	"HeavyMovement":    true,
	"CastingPatchwerk": true,
}

var allowedSimcClasses = map[string]bool{
	"warrior":     true,
	"paladin":     true,
	"hunter":      true,
	"rogue":       true,
	"priest":      true,
	"deathknight": true,
	"shaman":      true,
	"mage":        true,
	"warlock":     true,
	"monk":        true,
	"druid":       true,
	"demonhunter": true,
	"evoker":      true,
}

var allowedSimcRoles = map[string]bool{
	"tank":   true,
	"heal":   true,
	"attack": true,
	"spell":  true,
}

var allowedSimcRegions = map[string]bool{
	"us": true,
	"eu": true,
	"kr": true,
	"tw": true,
}

// IsValidClassSlug returns true when s normalizes to one of the 13 valid SimulationCraft WoW classes.
func IsValidClassSlug(s string) bool {
	return allowedSimcClasses[wowthing.NormalizeSimcClassSlug(s)]
}

// Sanitize clamps and validates SimSettings to prevent invalid or unsafe SimC directives.
func (s SimSettings) Sanitize() SimSettings {
	out := s
	if out.Engine != "qe-live" && out.Engine != "simc" {
		out.Engine = ""
	}
	if out.ContentType != "Raid" && out.ContentType != "Dungeon" {
		out.ContentType = "Raid"
	}
	if !allowedFightStyles[out.FightStyle] {
		out.FightStyle = "Patchwerk"
	}
	if out.FightStyle == "DungeonSlice" {
		// Raidbots & SimulationCraft DungeonSlice manage multi-target pulls internally with desired_targets=1 and 360s default length.
		out.Targets = 1
		if out.DurationSec < 30 {
			out.DurationSec = 360
		}
	} else {
		if out.Targets < 1 {
			out.Targets = 1
		}
		if out.Targets > 20 {
			out.Targets = 20
		}
		if out.DurationSec < 30 {
			out.DurationSec = 300
		}
	}
	if out.DurationSec > 1200 {
		out.DurationSec = 1200
	}
	if out.TargetError <= 0 || out.TargetError > 2.0 {
		out.TargetError = 0.2
	} else if out.TargetError < 0.05 {
		out.TargetError = 0.05
	}
	if out.Iterations < 0 {
		out.Iterations = 0
	}
	if out.Iterations > 50000 {
		out.Iterations = 50000
	}
	out.Flask = sanitizeSimcToken(out.Flask)
	out.Food = sanitizeSimcToken(out.Food)
	out.Potion = sanitizeSimcToken(out.Potion)
	return out
}

// equippedSlotOrder defines the canonical SimulationCraft slot output order.
var equippedSlotOrder = []int{
	wowthing.SlotHead,
	wowthing.SlotNeck,
	wowthing.SlotShoulders,
	wowthing.SlotBack,
	wowthing.SlotChest,
	wowthing.SlotWrist,
	wowthing.SlotHands,
	wowthing.SlotWaist,
	wowthing.SlotLegs,
	wowthing.SlotFeet,
	wowthing.SlotRing1,
	wowthing.SlotRing2,
	wowthing.SlotTrinket1,
	wowthing.SlotTrinket2,
	wowthing.SlotMainHand,
	wowthing.SlotOffHand,
}

// GenerateRawRaidbotsSimc builds a Raidbots Top Gear-compatible `.simc` export at raw current item levels (AC-003).
// Never mutates item levels for gold-only or all-currency upgrade modes.
func GenerateRawRaidbotsSimc(char wowthing.CharacterProfile) string {
	var b strings.Builder

	writeHeader(&b, char)
	b.WriteString("\n")

	for _, slot := range equippedSlotOrder {
		it, ok := char.EquippedItems[slot]
		if !ok || it.ItemID <= 0 {
			continue
		}
		slotKey := wowthing.SlotName(slot)
		if slotKey == "" {
			continue
		}
		b.WriteString(formatItemLine(slotKey, it.ItemID, it.Name, it.BonusIDs, it.EnchantmentIDs, it.GemIDs, it.CraftedStats, it.Context, 0))
		b.WriteString("\n")
	}

	if len(char.BagItems) > 0 {
		b.WriteString("\n### Gear from Bags\n#\n")
		bags := append([]wowthing.GearItem(nil), char.BagItems...)
		sort.Slice(bags, func(i, j int) bool {
			if bags[i].InventoryType != bags[j].InventoryType {
				return bags[i].InventoryType < bags[j].InventoryType
			}
			if bags[i].ItemLevel != bags[j].ItemLevel {
				return bags[i].ItemLevel > bags[j].ItemLevel
			}
			return bags[i].ItemID < bags[j].ItemID
		})

		for _, it := range bags {
			slotKey := wowthing.SimcSlotForInventoryType(it.InventoryType)
			if slotKey == "" || it.ItemID <= 0 {
				continue
			}
			b.WriteString(fmt.Sprintf("# %s (%d)\n", sanitizeComment(it.Name), it.ItemLevel))
			b.WriteString("# ")
			b.WriteString(formatItemLine(slotKey, it.ItemID, it.Name, it.BonusIDs, it.EnchantmentIDs, it.GemIDs, it.CraftedStats, it.Context, 0))
			b.WriteString("\n#\n")
		}
	}

	return b.String()
}

// GenerateWinningSimcWithTopAlternatives builds a `.simc` string with the winning loadout equipped
// and all distinct alternative item/upgrade/Catalyst variants from the remaining top-N loadouts
// listed under `### Gear from Bags` (in standard Raidbots / SimC `/simc` bag comment format).
func GenerateWinningSimcWithTopAlternatives(
	char wowthing.CharacterProfile,
	loadout map[int]upgrades.UpgradedItem,
	topLoadouts []map[int]upgrades.UpgradedItem,
) string {
	var b strings.Builder
	writeHeader(&b, char)
	b.WriteString("\n")

	equippedVariants := make(map[string]bool, len(loadout))
	equippedLines := make(map[string]bool, len(loadout))

	for _, slot := range equippedSlotOrder {
		u, ok := loadout[slot]
		if !ok || u.BaseItem.ItemID <= 0 {
			continue
		}
		slotKey := wowthing.SlotName(slot)
		if slotKey == "" {
			continue
		}
		b.WriteString(formatUpgradedItemLine(slotKey, u))
		b.WriteString("\n")

		equippedVariants[VariantKey(u)] = true
		bagSlot := bagSlotKeyForUpgradedItem(slot, u)
		if bagSlot != "" {
			equippedLines[formatUpgradedItemLine(bagSlot, u)] = true
		}
	}

	type bagAlt struct {
		slotOrder int
		slotKey   string
		item      upgrades.UpgradedItem
		line      string
	}

	slotRank := make(map[int]int, len(equippedSlotOrder))
	for i, s := range equippedSlotOrder {
		slotRank[s] = i
	}

	seenBagVariants := make(map[string]bool)
	seenBagLines := make(map[string]bool)
	var alts []bagAlt

	for _, altLoadout := range topLoadouts {
		for _, slot := range equippedSlotOrder {
			u, ok := altLoadout[slot]
			if !ok || u.BaseItem.ItemID <= 0 {
				continue
			}
			vk := VariantKey(u)
			if equippedVariants[vk] || seenBagVariants[vk] {
				continue
			}
			bagSlot := bagSlotKeyForUpgradedItem(slot, u)
			if bagSlot == "" {
				continue
			}
			line := formatUpgradedItemLine(bagSlot, u)
			if equippedLines[line] || seenBagLines[line] {
				continue
			}
			seenBagVariants[vk] = true
			seenBagLines[line] = true
			alts = append(alts, bagAlt{
				slotOrder: slotRank[slot],
				slotKey:   bagSlot,
				item:      u,
				line:      line,
			})
		}
	}

	if len(alts) > 0 {
		sort.SliceStable(alts, func(i, j int) bool {
			if alts[i].slotOrder != alts[j].slotOrder {
				return alts[i].slotOrder < alts[j].slotOrder
			}
			if alts[i].item.TargetItemLvl != alts[j].item.TargetItemLvl {
				return alts[i].item.TargetItemLvl > alts[j].item.TargetItemLvl
			}
			return alts[i].item.EffectiveItemID() < alts[j].item.EffectiveItemID()
		})

		b.WriteString("\n### Gear from Bags\n#\n")
		for _, alt := range alts {
			comment := fmt.Sprintf("%s (%d)", sanitizeComment(alt.item.EffectiveItemName()), alt.item.TargetItemLvl)
			if alt.item.Catalyzed && alt.item.BaseItem.Name != "" {
				comment += fmt.Sprintf(" [Catalyzed from %s]", sanitizeComment(alt.item.BaseItem.Name))
			}
			b.WriteString("# " + comment + "\n")
			b.WriteString("# " + alt.line + "\n#\n")
		}
	}

	return b.String()
}

func bagSlotKeyForUpgradedItem(slot int, u upgrades.UpgradedItem) string {
	if key := wowthing.SimcSlotForInventoryType(u.BaseItem.InventoryType); key != "" {
		return key
	}
	// Normalize pair slots (finger2 -> finger1, trinket2 -> trinket1) to match Raidbots/SimC bag syntax.
	switch slot {
	case wowthing.SlotRing2:
		return "finger1"
	case wowthing.SlotTrinket2:
		return "trinket1"
	default:
		return wowthing.SlotName(slot)
	}
}

// GenerateProfilesetSimc generates the input file for a local SimulationCraft batch run:
// baseline character (currently equipped) + one profileset per candidate loadout.
func GenerateProfilesetSimc(
	char wowthing.CharacterProfile,
	settings SimSettings,
	candidates []CandidateLoadout,
	threads int,
	targetError float64,
	iterations int,
	jsonOutputPath string,
) string {
	s := settings.Sanitize()
	var b strings.Builder

	b.WriteString(fmt.Sprintf("fight_style=%s\n", s.FightStyle))
	if s.FightStyle == "DungeonSlice" && s.EnableDungeonSlice {
		b.WriteString("enable_dungeon_slice=1\n")
	}
	b.WriteString(fmt.Sprintf("desired_targets=%d\n", s.Targets))
	b.WriteString(fmt.Sprintf("max_time=%d\n", s.DurationSec))
	if threads > 0 {
		b.WriteString(fmt.Sprintf("threads=%d\n", threads))
	}
	if iterations > 0 {
		b.WriteString(fmt.Sprintf("iterations=%d\n", iterations))
		// During fixed-iteration screening stages (Stage 0/1/2), remove random ±20% combat-length
		// jitter to cut Monte Carlo variance ~3x on high-variance fight styles (HecticAddCleave /
		// DungeonSlice) while Stage 3 (target_error) keeps Raidbots' exact default vary_combat_length=0.2.
		if targetError <= 0 {
			b.WriteString("vary_combat_length=0.0\n")
		}
	} else {
		if targetError <= 0 {
			targetError = s.TargetError
		}
		b.WriteString(fmt.Sprintf("target_error=%.3f\n", targetError))
	}
	b.WriteString("process_priority=below_normal\n")
	b.WriteString("profileset_metric=dps\n")
	b.WriteString("single_actor_batch=1\n")
	b.WriteString("optimize_expressions=1\n")
	b.WriteString("report_details=0\n")
	b.WriteString("buff_uptime_timeline=0\n")
	b.WriteString("buff_stack_uptime_timeline=0\n")
	b.WriteString("collect_action_sequence=0\n")
	b.WriteString(fmt.Sprintf("json2=%s\n", jsonOutputPath))

	// Raid buffs (matching Raidbots Optimal Raid Buffs)
	b.WriteString(fmt.Sprintf("override.bloodlust=%d\n", boolInt(s.Bloodlust)))
	b.WriteString(fmt.Sprintf("override.arcane_intellect=%d\n", boolInt(s.ArcaneIntellect)))
	b.WriteString(fmt.Sprintf("override.battle_shout=%d\n", boolInt(s.BattleShout)))
	b.WriteString(fmt.Sprintf("override.power_word_fortitude=%d\n", boolInt(s.Fortitude)))
	b.WriteString(fmt.Sprintf("override.mark_of_the_wild=%d\n", boolInt(s.MarkOfTheWild)))
	b.WriteString(fmt.Sprintf("override.chaos_brand=%d\n", boolInt(s.ChaosBrand)))
	b.WriteString(fmt.Sprintf("override.mystic_touch=%d\n", boolInt(s.MysticTouch)))
	b.WriteString(fmt.Sprintf("override.skyfury=%d\n", boolInt(s.Skyfury)))
	b.WriteString(fmt.Sprintf("override.hunters_mark=%d\n", boolInt(s.HuntersMark)))
	b.WriteString(fmt.Sprintf("override.bleeding=%d\n", boolInt(s.Bleeding)))

	b.WriteString("\n")
	writeHeader(&b, char)

	if s.Flask != "" {
		b.WriteString(fmt.Sprintf("flask=%s\n", s.Flask))
	}
	if s.Food != "" {
		b.WriteString(fmt.Sprintf("food=%s\n", s.Food))
	}
	if s.AugmentRune {
		b.WriteString("augmentation=crystallized\n")
	}
	if s.Potion != "" {
		b.WriteString(fmt.Sprintf("potion=%s\n", s.Potion))
	}

	b.WriteString("\n")
	for _, slot := range equippedSlotOrder {
		it, ok := char.EquippedItems[slot]
		if !ok || it.ItemID <= 0 {
			continue
		}
		slotKey := wowthing.SlotName(slot)
		if slotKey == "" {
			continue
		}
		b.WriteString(formatItemLine(slotKey, it.ItemID, it.Name, it.BonusIDs, it.EnchantmentIDs, it.GemIDs, it.CraftedStats, it.Context, 0))
		b.WriteString("\n")
	}

	b.WriteString("\n### Candidate Profilesets\n")
	for _, cand := range candidates {
		for _, slot := range equippedSlotOrder {
			slotKey := wowthing.SlotName(slot)
			if slotKey == "" {
				continue
			}
			u, hasCand := cand.Slots[slot]
			eq, hasEq := char.EquippedItems[slot]

			if !hasCand {
				// If baseline had an off-hand and candidate switched to 2H, explicitly clear off_hand.
				if hasEq && slot == wowthing.SlotOffHand {
					b.WriteString(fmt.Sprintf("profileset.\"%s\"+=off_hand=\n", cand.ID))
				}
				continue
			}

			// Emit override only if slot changed item, upgrade rank, or Catalyst status vs baseline.
			if hasEq && eq.InstanceID == u.BaseItem.InstanceID &&
				!u.Catalyzed &&
				(u.BaseItem.Upgrade == nil || u.TargetRank == u.BaseItem.Upgrade.CurrentRank) &&
				u.TargetItemLvl == eq.ItemLevel {
				continue
			}
			b.WriteString(fmt.Sprintf("profileset.\"%s\"+=%s\n", cand.ID, formatUpgradedItemLine(slotKey, u)))
		}
	}

	return b.String()
}

func writeHeader(b *strings.Builder, char wowthing.CharacterProfile) {
	classSlug := sanitizeSimcToken(wowthing.NormalizeSimcClassSlug(char.ClassSlug))
	if !allowedSimcClasses[classSlug] {
		classSlug = "warrior"
	}
	raceSlug := sanitizeSimcToken(wowthing.NormalizeSimcRaceSlug(char.RaceSlug))
	if raceSlug == "" {
		raceSlug = "human"
	}
	specSlug := sanitizeSimcToken(char.SpecSlug)
	if specSlug == "" {
		specSlug = "arms"
	}
	region := strings.ToLower(sanitizeSimcToken(char.Region))
	if !allowedSimcRegions[region] {
		region = "us"
	}
	server := sanitizeSimcToken(char.RealmSlug)
	if server == "" {
		server = "illidan"
	}
	role := strings.ToLower(sanitizeSimcToken(char.Role))
	if !allowedSimcRoles[role] {
		role = "attack"
	}
	level := char.Level
	if level <= 0 {
		level = 90
	}

	b.WriteString(fmt.Sprintf("# Generated by wowthing-simc for %s-%s (%s)\n",
		sanitizeComment(char.Name), sanitizeComment(char.RealmName), strings.ToUpper(region)))
	b.WriteString(fmt.Sprintf("%s=\"%s\"\n", classSlug, sanitizeQuotedName(char.Name)))
	b.WriteString(fmt.Sprintf("level=%d\n", level))
	b.WriteString(fmt.Sprintf("race=%s\n", raceSlug))
	b.WriteString(fmt.Sprintf("region=%s\n", region))
	b.WriteString(fmt.Sprintf("server=%s\n", server))
	b.WriteString(fmt.Sprintf("role=%s\n", role))
	b.WriteString(fmt.Sprintf("spec=%s\n", specSlug))
	if char.FallbackClassTalents != "" || char.FallbackSpecTalents != "" || char.FallbackHeroTalents != "" {
		if char.FallbackClassTalents != "" {
			b.WriteString(fmt.Sprintf("class_talents=%s\n", sanitizeTalentEntries(char.FallbackClassTalents)))
		}
		if char.FallbackSpecTalents != "" {
			b.WriteString(fmt.Sprintf("spec_talents=%s\n", sanitizeTalentEntries(char.FallbackSpecTalents)))
		}
		if char.FallbackHeroTalents != "" {
			b.WriteString(fmt.Sprintf("hero_talents=%s\n", sanitizeTalentEntries(char.FallbackHeroTalents)))
		}
	} else if code := sanitizeTalentCode(char.TalentLoadoutCode); code != "" {
		b.WriteString(fmt.Sprintf("talents=%s\n", code))
	}
}

func formatUpgradedItemLine(slotKey string, u upgrades.UpgradedItem) string {
	// If the track's bonus ID array wasn't available to bump ilvl via bonus_id, explicitly set ilevel=.
	explicitIlvl := 0
	if u.TargetItemLvl > u.BaseItem.ItemLevel &&
		(u.BaseItem.Upgrade == nil || len(u.BaseItem.Upgrade.TrackBonusIDs) < u.TargetRank) {
		explicitIlvl = u.TargetItemLvl
	}
	redirectedBaseStats := 0
	if u.Catalyzed && u.BaseItem.ItemID > 0 {
		// Midnight Season 2 Matrix Catalyst preserves original secondary stats, sockets, & cantrips
		// via redirected_base_stats=<original_item_id> (supported natively by both SimC and QE Live).
		redirectedBaseStats = u.BaseItem.ItemID
	}
	return formatItemLineWithRedirect(
		slotKey,
		u.EffectiveItemID(),
		u.EffectiveItemName(),
		u.TargetBonusIDs,
		u.BaseItem.EnchantmentIDs,
		u.BaseItem.GemIDs,
		u.BaseItem.CraftedStats,
		u.BaseItem.Context,
		explicitIlvl,
		redirectedBaseStats,
	)
}

func formatItemLine(
	slotKey string,
	itemID int,
	name string,
	bonusIDs, enchantIDs, gemIDs, craftedStats []int,
	contextVal, explicitIlvl int,
) string {
	return formatItemLineWithRedirect(slotKey, itemID, name, bonusIDs, enchantIDs, gemIDs, craftedStats, contextVal, explicitIlvl, 0)
}

func formatItemLineWithRedirect(
	slotKey string,
	itemID int,
	name string,
	bonusIDs, enchantIDs, gemIDs, craftedStats []int,
	contextVal, explicitIlvl, redirectedBaseStats int,
) string {
	parts := []string{
		fmt.Sprintf("%s=,id=%d", slotKey, itemID),
	}
	if len(enchantIDs) > 0 && enchantIDs[0] > 0 {
		parts = append(parts, fmt.Sprintf("enchant_id=%d", enchantIDs[0]))
	}
	if len(gemIDs) > 0 {
		validGems := filterPositive(gemIDs)
		if len(validGems) > 0 {
			parts = append(parts, "gem_id="+joinInts(validGems, "/"))
		}
	}
	if len(bonusIDs) > 0 {
		validBonus := filterPositive(bonusIDs)
		if len(validBonus) > 0 {
			parts = append(parts, "bonus_id="+joinInts(validBonus, "/"))
		}
	}
	if len(craftedStats) > 0 {
		validStats := filterPositive(craftedStats)
		if len(validStats) > 0 {
			parts = append(parts, "crafted_stats="+joinInts(validStats, "/"))
		}
	}
	if contextVal > 0 {
		parts = append(parts, fmt.Sprintf("context=%d", contextVal))
	}
	if explicitIlvl > 0 {
		parts = append(parts, fmt.Sprintf("ilevel=%d", explicitIlvl))
	}
	if redirectedBaseStats > 0 {
		parts = append(parts, fmt.Sprintf("redirected_base_stats=%d", redirectedBaseStats))
	}
	_ = name
	return strings.Join(parts, ",")
}

func filterPositive(in []int) []int {
	out := make([]int, 0, len(in))
	for _, v := range in {
		if v > 0 {
			out = append(out, v)
		}
	}
	return out
}

func joinInts(in []int, sep string) string {
	parts := make([]string, len(in))
	for i, v := range in {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, sep)
}

func sanitizeComment(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\r' || r == '\n' {
			b.WriteByte(' ')
			continue
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func sanitizeQuotedName(s string) string {
	s = sanitizeComment(s)
	s = strings.ReplaceAll(s, "\"", "")
	s = strings.ReplaceAll(s, "\\", "")
	s = strings.TrimSpace(s)
	if s == "" {
		return "Character"
	}
	return s
}

func sanitizeSimcToken(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sanitizeTalentCode(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '+' || r == '/' || r == '=' || r == '_' || r == '-' {
			b.WriteRune(r)
			if b.Len() >= 512 {
				break
			}
		}
	}
	return b.String()
}

func sanitizeTalentEntries(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= '0' && r <= '9') || r == ':' || r == '/' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

