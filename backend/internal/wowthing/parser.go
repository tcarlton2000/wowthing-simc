package wowthing

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// MinCharacterArrayLen is the minimum expected positional array length from ApiUserCharacterConverter.cs (53).
	MinCharacterArrayLen = 53

	// ItemBonusType constants from wowthing-again item-bonus-type.ts.
	BonusTypeModifiedCraftingStat = 25
	BonusTypeItemBonusListGroupID = 34
	BonusTypeItemLimitCategoryID  = 35
	BonusTypeBaseItemLevel        = 42
	BonusTypePostSquishItemLevel  = 53
)

// UpgradeTrackNames maps wowthing sharedStringId values from constants.ts to readable track names.
var UpgradeTrackNames = map[int]string{
	970: "Explorer",
	971: "Adventurer",
	972: "Veteran",
	973: "Champion",
	974: "Hero",
	978: "Myth",
}

// SeasonBonusListGroups matches active Constants.seasonItemBonusListGroups in wowthing-again (Midnight S2: 613..618).
// Obsolete Midnight S1 groups (607..612) are excluded because prior-season gear is locked and cannot be upgraded.
var SeasonBonusListGroups = map[int]bool{
	613: true, 614: true, 615: true, 616: true, 617: true, 618: true,
}

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{2,48}$`)

// ErrSchemaDrift indicates wowthing.org returned a payload shape that does not match expected converter indices.
var ErrSchemaDrift = errors.New("wowthing schema mismatch")

// ErrInvalidUsername indicates the supplied wowthing.org username or URL is malformed.
var ErrInvalidUsername = errors.New("invalid wowthing username or URL")

// ParseUsername accepts either a bare username ("myuser") or a wowthing.org URL
// (e.g. "https://wowthing.org/user/myuser#/characters/...") and extracts the username.
func ParseUsername(input string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", fmt.Errorf("%w: input is empty", ErrInvalidUsername)
	}

	if strings.Contains(trimmed, "://") || strings.HasPrefix(strings.ToLower(trimmed), "wowthing.org/") {
		if !strings.Contains(trimmed, "://") {
			trimmed = "https://" + trimmed
		}
		u, err := url.Parse(trimmed)
		if err != nil {
			return "", fmt.Errorf("%w: malformed URL", ErrInvalidUsername)
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 && strings.EqualFold(parts[0], "user") {
			trimmed = parts[1]
		} else {
			return "", fmt.Errorf("%w: expected URL path /user/<username>", ErrInvalidUsername)
		}
	}

	if !usernameRe.MatchString(trimmed) {
		return "", fmt.Errorf("%w: username must be 2-48 alphanumeric, dash, or underscore characters", ErrInvalidUsername)
	}
	return trimmed, nil
}

// ParseStaticMetadata decodes wowthing.org static-enUS.<hash>.json.
func ParseStaticMetadata(raw []byte, hash string) (*StaticMetadata, error) {
	var doc struct {
		CharacterClasses map[string]struct {
			ID        int    `json:"id"`
			Name      string `json:"name"`
			Slug      string `json:"slug"`
			ArmorMask int    `json:"armorMask"`
		} `json:"characterClasses"`
		CharacterRaces map[string]struct {
			ID      int    `json:"id"`
			Name    string `json:"name"`
			Slug    string `json:"slug"`
			Faction int    `json:"faction"`
		} `json:"characterRaces"`
		CharacterSpecializations map[string]struct {
			ID          int    `json:"id"`
			ClassID     int    `json:"classId"`
			Name        string `json:"name"`
			PrimaryStat int    `json:"primaryStat"`
			Role        int    `json:"role"`
		} `json:"characterSpecializations"`
		RawRealms     [][]json.RawMessage `json:"rawRealms"`
		RawCurrencies [][]json.RawMessage `json:"rawCurrencies"`
	}

	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: decode static metadata: %v", ErrSchemaDrift, err)
	}

	meta := &StaticMetadata{
		Hash:            hash,
		Realms:          make(map[int]StaticRealm, len(doc.RawRealms)),
		Classes:         make(map[int]StaticClass, len(doc.CharacterClasses)),
		Races:           make(map[int]StaticRace, len(doc.CharacterRaces)),
		Specializations: make(map[int]StaticSpec, len(doc.CharacterSpecializations)),
		Currencies:      make(map[int]string, len(doc.RawCurrencies)),
	}

	for _, c := range doc.CharacterClasses {
		meta.Classes[c.ID] = StaticClass{
			ID:        c.ID,
			Name:      cleanGenderedName(c.Name),
			Slug:      c.Slug,
			ArmorMask: c.ArmorMask,
		}
	}
	for _, r := range doc.CharacterRaces {
		meta.Races[r.ID] = StaticRace{
			ID:      r.ID,
			Name:    cleanGenderedName(r.Name),
			Slug:    r.Slug,
			Faction: r.Faction,
		}
	}
	for _, s := range doc.CharacterSpecializations {
		meta.Specializations[s.ID] = StaticSpec{
			ID:          s.ID,
			ClassID:     s.ClassID,
			Name:        cleanGenderedName(s.Name),
			PrimaryStat: s.PrimaryStat,
			Role:        s.Role,
		}
	}

	for _, arr := range doc.RawRealms {
		if len(arr) < 5 {
			continue
		}
		var id, region int
		var name, slug string
		_ = json.Unmarshal(arr[0], &id)
		_ = json.Unmarshal(arr[1], &region)
		_ = json.Unmarshal(arr[3], &name)
		_ = json.Unmarshal(arr[4], &slug)
		if id > 0 {
			meta.Realms[id] = StaticRealm{ID: id, Region: region, Name: name, Slug: slug}
		}
	}

	// StaticDataCurrencyArray: [id, categoryId, maxPerWeek, maxTotal, rechargeAmount, rechargeInterval, transferPercent, name]
	for _, arr := range doc.RawCurrencies {
		if len(arr) < 2 {
			continue
		}
		var id int
		if err := json.Unmarshal(arr[0], &id); err != nil || id <= 0 {
			continue
		}
		// Name is the last string element in StaticDataCurrencyArray.
		for i := len(arr) - 1; i >= 1; i-- {
			var name string
			if err := json.Unmarshal(arr[i], &name); err == nil && name != "" {
				meta.Currencies[id] = name
				break
			}
		}
	}

	return meta, nil
}

// ParseItemMetadata decodes wowthing.org item-enUS.<hash>.json per apps/frontend/shared/stores/data/items/process.ts.
func ParseItemMetadata(raw []byte, hash string) (*ItemMetadata, error) {
	var doc struct {
		Names                           []string                      `json:"names"`
		ClassIDSubclassIDInventoryTypes [][]int                       `json:"classIdSubclassIdInventoryTypes"`
		RawItems                        [][]json.RawMessage           `json:"rawItems"`
		LimitCategories                 map[string]int                `json:"limitCategories"`
		LimitCategoryItems              map[string][]int              `json:"limitCategoryItems"`
		ItemBonusListGroups             map[string]map[string][]int   `json:"itemBonusListGroups"`
		RawItemBonuses                  [][]json.RawMessage           `json:"rawItemBonuses"`
	}

	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: decode item metadata: %v", ErrSchemaDrift, err)
	}

	meta := &ItemMetadata{
		Hash:               hash,
		Items:              make(map[int]StaticItem, len(doc.RawItems)),
		LimitCategories:    make(map[int]int, len(doc.LimitCategories)),
		BonusToUpgrade:     make(map[int]UpgradeInfo),
		BonusCraftedStat:   make(map[int]int),
		BonusLimitCategory: make(map[int]int),
		BonusItemLevel:     make(map[int]int),
	}

	for k, v := range doc.LimitCategories {
		if id, err := strconv.Atoi(k); err == nil {
			meta.LimitCategories[id] = v
		}
	}

	itemID := 0
	for _, arr := range doc.RawItems {
		if len(arr) < 12 {
			continue
		}
		var idDiff, nameIdx, tripleIdx, quality, primaryStat, itemLevel, unique int
		if err := json.Unmarshal(arr[0], &idDiff); err != nil {
			continue
		}
		itemID += idDiff
		_ = json.Unmarshal(arr[1], &nameIdx)
		_ = json.Unmarshal(arr[4], &tripleIdx)
		_ = json.Unmarshal(arr[5], &quality)
		_ = json.Unmarshal(arr[6], &primaryStat)
		_ = json.Unmarshal(arr[9], &itemLevel)
		_ = json.Unmarshal(arr[11], &unique)

		name := ""
		if nameIdx >= 0 && nameIdx < len(doc.Names) {
			name = doc.Names[nameIdx]
		}
		var classID, subclassID, invType int
		if tripleIdx >= 0 && tripleIdx < len(doc.ClassIDSubclassIDInventoryTypes) && len(doc.ClassIDSubclassIDInventoryTypes[tripleIdx]) >= 3 {
			t := doc.ClassIDSubclassIDInventoryTypes[tripleIdx]
			classID, subclassID, invType = t[0], t[1], t[2]
		}

		// Store all equippable combat gear (plus items with limit categories).
		if IsEquippableGearInventoryType(invType) {
			meta.Items[itemID] = StaticItem{
				ID:            itemID,
				Name:          name,
				ClassID:       classID,
				SubclassID:    subclassID,
				InventoryType: invType,
				Quality:       quality,
				PrimaryStat:   primaryStat,
				ItemLevel:     itemLevel,
				Unique:        unique,
			}
		}
	}

	for k, itemIDs := range doc.LimitCategoryItems {
		catID, err := strconv.Atoi(k)
		if err != nil {
			continue
		}
		for _, id := range itemIDs {
			if item, ok := meta.Items[id]; ok {
				item.LimitCategory = catID
				meta.Items[id] = item
			}
		}
	}

	currentSeasonBonuses := make(map[int]bool)
	for _, arr := range doc.RawItemBonuses {
		if len(arr) < 2 {
			continue
		}
		var bonusID int
		var bonuses [][]int
		if err := json.Unmarshal(arr[0], &bonusID); err != nil {
			continue
		}
		if err := json.Unmarshal(arr[1], &bonuses); err != nil {
			continue
		}
		for _, b := range bonuses {
			if len(b) < 2 {
				continue
			}
			switch b[0] {
			case BonusTypeModifiedCraftingStat:
				meta.BonusCraftedStat[bonusID] = b[1]
			case BonusTypeItemBonusListGroupID:
				if SeasonBonusListGroups[b[1]] {
					currentSeasonBonuses[bonusID] = true
				}
			case BonusTypeItemLimitCategoryID:
				meta.BonusLimitCategory[bonusID] = b[1]
			case BonusTypeBaseItemLevel:
				if b[1] > 0 && meta.BonusItemLevel[bonusID] == 0 {
					meta.BonusItemLevel[bonusID] = b[1]
				}
			case BonusTypePostSquishItemLevel:
				if b[1] > 0 {
					meta.BonusItemLevel[bonusID] = b[1]
				}
			}
		}
	}

	for groupKey, bonusGroups := range doc.ItemBonusListGroups {
		groupID, _ := strconv.Atoi(groupKey)
		isSeasonGroup := SeasonBonusListGroups[groupID]
		for sharedKey, itemBonuses := range bonusGroups {
			if len(itemBonuses) <= 1 {
				continue
			}
			trackID, err := strconv.Atoi(sharedKey)
			if err != nil {
				continue
			}
			trackName := UpgradeTrackNames[trackID]
			if trackName == "" {
				trackName = fmt.Sprintf("Track-%d", trackID)
			}
			orderedCopy := append([]int(nil), itemBonuses...)
			for i, bID := range itemBonuses {
				meta.BonusToUpgrade[bID] = UpgradeInfo{
					TrackID:       trackID,
					TrackName:     trackName,
					CurrentRank:   i + 1,
					MaxRank:       len(itemBonuses),
					BonusID:       bID,
					TrackBonusIDs: orderedCopy,
					CurrentSeason: isSeasonGroup || currentSeasonBonuses[bID],
				}
			}
		}
	}

	return meta, nil
}

// ParseUserAchievements parses /api/user/{username}/achievements-{modified}.json.
func ParseUserAchievements(raw []byte) (map[int]int64, error) {
	var doc struct {
		Achievements map[string]int64 `json:"achievements"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: decode achievements: %v", ErrSchemaDrift, err)
	}
	res := make(map[int]int64, len(doc.Achievements))
	for k, ts := range doc.Achievements {
		if id, err := strconv.Atoi(k); err == nil {
			res[id] = ts
		}
	}
	return res, nil
}

// ParseUserData parses /api/user/{username}/{public|private}-{modified}.json into normalized CharacterProfiles.
func ParseUserData(raw []byte, username string, staticMeta *StaticMetadata, itemMeta *ItemMetadata, achievements map[int]int64) (*UserCharactersResponse, error) {
	var doc struct {
		Public        bool              `json:"public"`
		WarbankGold   int64             `json:"warbankGold"`
		LastApiCheck  *string           `json:"lastApiCheck"`
		CharactersRaw []json.RawMessage `json:"charactersRaw"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: decode user JSON: %v", ErrSchemaDrift, err)
	}
	if doc.CharactersRaw == nil {
		return nil, fmt.Errorf("%w: missing charactersRaw array", ErrSchemaDrift)
	}

	var lastApiCheck *time.Time
	if doc.LastApiCheck != nil && strings.TrimSpace(*doc.LastApiCheck) != "" {
		rawTS := strings.TrimSpace(*doc.LastApiCheck)
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05"} {
			if parsedTS, err := time.Parse(layout, rawTS); err == nil {
				utc := parsedTS.UTC()
				if utc.Year() > 1970 {
					lastApiCheck = &utc
				}
				break
			}
		}
	}

	now := time.Now().UTC()
	resp := &UserCharactersResponse{
		Username:          username,
		PublicMode:        doc.Public,
		WarbankGold:       doc.WarbankGold,
		LastApiCheck:      lastApiCheck,
		Characters:        make([]CharacterProfile, 0, len(doc.CharactersRaw)),
		CompletedAchieves: achievements,
	}

	if doc.Public {
		resp.Notices = append(resp.Notices,
			"Loaded in wowthing.org public mode: wowthing.org omits bag items and zeroes character gold on unauthenticated public endpoints (and omits currencies unless PublicCurrencies is enabled). Provide your wowthing.org session cookie for full bag gear, gold, and currencies.")
	}

	maxLevel := 0
	for idx, rawChar := range doc.CharactersRaw {
		char, err := parseCharacterArray(rawChar, doc.Public, doc.WarbankGold, staticMeta, itemMeta, achievements, now)
		if err != nil {
			return nil, fmt.Errorf("character[%d]: %w", idx, err)
		}
		if char.Level > maxLevel {
			maxLevel = char.Level
		}
		resp.Characters = append(resp.Characters, char)
	}

	// Limit roster to max-level characters only.
	if maxLevel > 0 {
		filtered := resp.Characters[:0]
		for _, ch := range resp.Characters {
			if ch.Level == maxLevel {
				filtered = append(filtered, ch)
			}
		}
		resp.Characters = filtered
	}

	// Sort characters by level desc, equipped ilvl desc, name asc.
	sort.Slice(resp.Characters, func(i, j int) bool {
		if resp.Characters[i].Level != resp.Characters[j].Level {
			return resp.Characters[i].Level > resp.Characters[j].Level
		}
		if resp.Characters[i].EquippedItemLevel != resp.Characters[j].EquippedItemLevel {
			return resp.Characters[i].EquippedItemLevel > resp.Characters[j].EquippedItemLevel
		}
		return resp.Characters[i].Name < resp.Characters[j].Name
	})

	return resp, nil
}

func parseCharacterArray(
	raw json.RawMessage,
	publicMode bool,
	warbankGold int64,
	staticMeta *StaticMetadata,
	itemMeta *ItemMetadata,
	achievements map[int]int64,
	fetchedAt time.Time,
) (CharacterProfile, error) {
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return CharacterProfile{}, fmt.Errorf("%w: character entry is not a JSON array: %v", ErrSchemaDrift, err)
	}
	if len(arr) < MinCharacterArrayLen {
		return CharacterProfile{}, fmt.Errorf("%w: character array length %d < expected minimum %d", ErrSchemaDrift, len(arr), MinCharacterArrayLen)
	}

	var id, activeSpecID, level, classID, equippedIlvl, faction, raceID, realmID int
	var gold, lastApiModified, lastSeenAddon int64
	var name string

	if err := json.Unmarshal(arr[0], &id); err != nil {
		return CharacterProfile{}, fmt.Errorf("%w: character[0] id: %v", ErrSchemaDrift, err)
	}
	if err := json.Unmarshal(arr[1], &name); err != nil {
		return CharacterProfile{}, fmt.Errorf("%w: character[1] name: %v", ErrSchemaDrift, err)
	}
	_ = json.Unmarshal(arr[5], &activeSpecID)
	_ = json.Unmarshal(arr[6], &level)
	_ = json.Unmarshal(arr[9], &classID)
	_ = json.Unmarshal(arr[10], &equippedIlvl)
	_ = json.Unmarshal(arr[11], &faction)
	_ = json.Unmarshal(arr[15], &raceID)
	_ = json.Unmarshal(arr[16], &realmID)
	_ = json.Unmarshal(arr[18], &gold)
	_ = json.Unmarshal(arr[22], &lastApiModified)
	_ = json.Unmarshal(arr[23], &lastSeenAddon)
	// Clamp negative C# DateTimeOffset.MinValue sentinels (-62135596800) to 0.
	if lastApiModified < 0 {
		lastApiModified = 0
	}
	if lastSeenAddon < 0 {
		lastSeenAddon = 0
	}

	char := CharacterProfile{
		ID:                id,
		Name:              name,
		RealmID:           realmID,
		Level:             level,
		ClassID:           classID,
		RaceID:            raceID,
		Faction:           faction,
		ActiveSpecID:      activeSpecID,
		EquippedItemLevel: equippedIlvl,
		Gold:              gold,
		WarbankGold:       warbankGold,
		EquippedItems:     make(map[int]GearItem),
		BagItems:          make([]GearItem, 0),
		HighestItemLevel:  make(map[int]int),
		Currencies:        make(map[int]CurrencyBalance),
		CompletedAchieves: achievements,
		PublicMode:        publicMode,
		TalentSource:      "missing",
		LastApiModified:   lastApiModified,
		LastSeenAddon:     lastSeenAddon,
		FetchedAt:         fetchedAt,
	}

	// Resolve static names/slugs.
	if staticMeta != nil {
		if realm, ok := staticMeta.Realms[realmID]; ok {
			char.RealmName = realm.Name
			char.RealmSlug = realm.Slug
			char.Region = RegionCode(realm.Region)
		}
		if cls, ok := staticMeta.Classes[classID]; ok {
			char.ClassName = cls.Name
			char.ClassSlug = NormalizeSimcClassSlug(cls.Slug)
		}
		if race, ok := staticMeta.Races[raceID]; ok {
			char.RaceName = race.Name
			char.RaceSlug = NormalizeSimcRaceSlug(race.Slug)
		}
		if spec, ok := staticMeta.Specializations[activeSpecID]; ok {
			char.SpecName = spec.Name
			char.SpecSlug = simcSlug(spec.Name)
			char.Role = simcRole(spec.Role)
		}
	}
	if char.Region == "" {
		char.Region = "us"
	}
	if char.Role == "" {
		char.Role = "attack"
	}

	// Index 30: EquippedItems map<slotStr, [context, craftedQuality, itemId, itemLevel, quality, bonusIds, enchantIds, gemIds]>
	var rawEquipped map[string][]json.RawMessage
	if err := json.Unmarshal(arr[30], &rawEquipped); err == nil {
		for slotStr, eqArr := range rawEquipped {
			slot, err := strconv.Atoi(slotStr)
			if err != nil || SlotName(slot) == "" || len(eqArr) < 8 {
				continue
			}
			var ctxVal, craftedQ, itemID, ilvl, quality int
			var bonusIDs, enchantIDs, gemIDs []int
			_ = json.Unmarshal(eqArr[0], &ctxVal)
			_ = json.Unmarshal(eqArr[1], &craftedQ)
			_ = json.Unmarshal(eqArr[2], &itemID)
			_ = json.Unmarshal(eqArr[3], &ilvl)
			_ = json.Unmarshal(eqArr[4], &quality)
			_ = json.Unmarshal(eqArr[5], &bonusIDs)
			_ = json.Unmarshal(eqArr[6], &enchantIDs)
			_ = json.Unmarshal(eqArr[7], &gemIDs)

			gi := buildGearItem(
				fmt.Sprintf("eq-%d", slot), "equipped", slot, 0,
				itemID, ilvl, quality, ctxVal, craftedQ,
				bonusIDs, enchantIDs, gemIDs, itemMeta,
			)
			char.EquippedItems[slot] = gi
		}
	}

	// Index 33: HighestItemLevel map<redundancySlotStr, ilvl>
	var rawHighest map[string]int
	if err := json.Unmarshal(arr[33], &rawHighest); err == nil {
		for slotStr, ilvl := range rawHighest {
			if slot, err := strconv.Atoi(slotStr); err == nil && ilvl > 0 {
				char.HighestItemLevel[slot] = ilvl
			}
		}
	}

	// Index 49: RawCurrencies [[currencyId, quantity, max, totalQuantity, isMovingMax, isWeekly, weekQuantity, weekMax]]
	var rawCurrencies [][]json.RawMessage
	if err := json.Unmarshal(arr[49], &rawCurrencies); err == nil {
		for _, cArr := range rawCurrencies {
			if len(cArr) < 8 {
				continue
			}
			var cID, qty, maxVal, totalQty, weekQty, weekMax int
			_ = json.Unmarshal(cArr[0], &cID)
			_ = json.Unmarshal(cArr[1], &qty)
			_ = json.Unmarshal(cArr[2], &maxVal)
			_ = json.Unmarshal(cArr[3], &totalQty)
			_ = json.Unmarshal(cArr[6], &weekQty)
			_ = json.Unmarshal(cArr[7], &weekMax)
			if cID <= 0 {
				continue
			}
			cName := fmt.Sprintf("Currency #%d", cID)
			if staticMeta != nil && staticMeta.Currencies[cID] != "" {
				cName = staticMeta.Currencies[cID]
			}
			char.Currencies[cID] = CurrencyBalance{
				CurrencyID:    cID,
				Name:          cName,
				Quantity:      qty,
				Max:           maxVal,
				TotalQuantity: totalQty,
				WeekQuantity:  weekQty,
				WeekMax:       weekMax,
			}
		}
	}

	// Index 50: RawItems [[location, bagId, slot, itemId, count, context, craftedQuality, enchantId, itemLevel, quality, suffix, bonusIds?, gemIds?]]
	var rawItems [][]json.RawMessage
	if err := json.Unmarshal(arr[50], &rawItems); err == nil {
		for i, itemArr := range rawItems {
			if len(itemArr) < 11 {
				continue
			}
			var location, slot, itemID int
			_ = json.Unmarshal(itemArr[0], &location)
			// Fast-path filter before unmarshaling remaining fields: skip bank, warbank, reagent bag, and container headers.
			if location != ItemLocationBags {
				continue
			}
			_ = json.Unmarshal(itemArr[2], &slot)
			_ = json.Unmarshal(itemArr[3], &itemID)
			if slot <= 0 || itemID <= 0 {
				continue
			}
			// Fast-path filter non-equippable items before unmarshaling remaining fields when item metadata is present.
			if itemMeta != nil {
				if meta, ok := itemMeta.Items[itemID]; ok && !IsEquippableGearInventoryType(meta.InventoryType) {
					continue
				}
			}

			var bagID, ctxVal, craftedQ, enchantID, ilvl, quality int
			_ = json.Unmarshal(itemArr[1], &bagID)
			_ = json.Unmarshal(itemArr[5], &ctxVal)
			_ = json.Unmarshal(itemArr[6], &craftedQ)
			_ = json.Unmarshal(itemArr[7], &enchantID)
			_ = json.Unmarshal(itemArr[8], &ilvl)
			_ = json.Unmarshal(itemArr[9], &quality)

			var bonusIDs, gemIDs []int
			if len(itemArr) > 11 {
				_ = json.Unmarshal(itemArr[11], &bonusIDs)
			}
			if len(itemArr) > 12 {
				_ = json.Unmarshal(itemArr[12], &gemIDs)
			}
			var enchantIDs []int
			if enchantID > 0 {
				enchantIDs = []int{enchantID}
			}

			gi := buildGearItem(
				fmt.Sprintf("bag-%d-%d-%d", bagID, slot, i), "bag", slot, bagID,
				itemID, ilvl, quality, ctxVal, craftedQ,
				bonusIDs, enchantIDs, gemIDs, itemMeta,
			)
			// Only retain equippable combat gear in bagItems.
			if IsEquippableGearInventoryType(gi.InventoryType) {
				char.BagItems = append(char.BagItems, gi)
			}
		}
	}

	// Index 52: RawSpecializations { [specId]: { loadouts: [{ active, heroTreeId, loadoutCode, talents }] } }
	var rawSpecs map[string]struct {
		Loadouts []struct {
			Active      bool    `json:"active"`
			HeroTreeID  int     `json:"heroTreeId"`
			LoadoutCode string  `json:"loadoutCode"`
			Talents     [][]int `json:"talents"`
		} `json:"loadouts"`
	}
	if err := json.Unmarshal(arr[52], &rawSpecs); err == nil {
		// Populate AvailableSpecs for all specializations known in wowthing.org.
		specIDs := make([]int, 0, len(rawSpecs))
		for k := range rawSpecs {
			if id, err := strconv.Atoi(k); err == nil && id > 0 {
				specIDs = append(specIDs, id)
			}
		}
		sort.Ints(specIDs)

		for _, sID := range specIDs {
			specData := rawSpecs[strconv.Itoa(sID)]
			if len(specData.Loadouts) == 0 {
				continue
			}
			chosenIdx := 0
			for i, lo := range specData.Loadouts {
				if lo.Active {
					chosenIdx = i
					break
				}
			}
			chosen := specData.Loadouts[chosenIdx]
			var nodes []TalentNode
			for _, t := range chosen.Talents {
				if len(t) >= 3 && t[0] > 0 && t[1] > 0 {
					nodes = append(nodes, TalentNode{
						NodeID:  t[0],
						Rank:    t[1],
						SpellID: t[2],
					})
				}
			}

			sName := fmt.Sprintf("Spec #%d", sID)
			sSlug := ""
			sRole := SpecRoleByID(sID)
			if staticMeta != nil {
				if sp, ok := staticMeta.Specializations[sID]; ok {
					sName = sp.Name
					sSlug = simcSlug(sp.Name)
					sRole = simcRole(sp.Role)
				}
			}
			code := strings.TrimSpace(chosen.LoadoutCode)
			char.AvailableSpecs = append(char.AvailableSpecs, SpecBuild{
				SpecID:      sID,
				SpecName:    sName,
				SpecSlug:    sSlug,
				Role:        sRole,
				HeroTreeID:  chosen.HeroTreeID,
				LoadoutCode: code,
				Source:      "wowthing",
				IsActive:    sID == activeSpecID,
				TalentNodes: nodes,
			})

			if sID == activeSpecID {
				if code != "" {
					char.TalentLoadoutCode = code
					char.TalentSource = "wowthing"
				}
				char.TalentNodes = nodes
			}
		}
	}

	return char, nil
}

func buildGearItem(
	instanceID, source string,
	slot, bagID, itemID, ilvl, quality, ctxVal, craftedQ int,
	bonusIDs, enchantIDs, gemIDs []int,
	itemMeta *ItemMetadata,
) GearItem {
	gi := GearItem{
		InstanceID:     instanceID,
		Source:         source,
		Slot:           slot,
		BagID:          bagID,
		ItemID:         itemID,
		Name:           fmt.Sprintf("Item #%d", itemID),
		ItemLevel:      ilvl,
		Quality:        quality,
		Context:        ctxVal,
		CraftedQuality: craftedQ,
		BonusIDs:       nonNilInts(bonusIDs),
		EnchantmentIDs: nonNilInts(enchantIDs),
		GemIDs:         nonNilInts(gemIDs),
	}

	if itemMeta != nil {
		staticBaseIlvl := 0
		if si, ok := itemMeta.Items[itemID]; ok {
			if si.Name != "" {
				gi.Name = si.Name
			}
			gi.InventoryType = si.InventoryType
			gi.ClassID = si.ClassID
			gi.SubclassID = si.SubclassID
			gi.PrimaryStat = si.PrimaryStat
			gi.Unique = si.Unique
			staticBaseIlvl = si.ItemLevel
			if si.LimitCategory > 0 {
				gi.LimitCategory = si.LimitCategory
				gi.LimitCount = itemMeta.LimitCategories[si.LimitCategory]
			}
			if gi.ItemLevel == 0 {
				gi.ItemLevel = si.ItemLevel
			}
		}

		// Inspect bonus IDs for upgrade track, crafted stats, explicit ilvl, and embellishment limit categories.
		bonusIlvl := 0
		for _, bID := range gi.BonusIDs {
			if upg, ok := itemMeta.BonusToUpgrade[bID]; ok {
				copyUpg := upg
				// Prefer current-season upgrade info if multiple bonus IDs exist.
				if gi.Upgrade == nil || (copyUpg.CurrentSeason && !gi.Upgrade.CurrentSeason) {
					gi.Upgrade = &copyUpg
				}
			}
			if bIlvl := itemMeta.BonusItemLevel[bID]; bIlvl > bonusIlvl {
				bonusIlvl = bIlvl
			}
			if stat, ok := itemMeta.BonusCraftedStat[bID]; ok {
				gi.CraftedStats = append(gi.CraftedStats, stat)
			}
			if catID, ok := itemMeta.BonusLimitCategory[bID]; ok && catID > 0 {
				// Limit category applied via bonus ID (e.g. Unique-Equipped: Embellished (2)).
				limit := itemMeta.LimitCategories[catID]
				if limit == 2 {
					gi.IsEmbellished = true
				}
				if gi.LimitCategory == 0 {
					gi.LimitCategory = catID
					gi.LimitCount = limit
				}
			}
		}
		// If WoWthing reported 0 or the raw unscaled static base item level (e.g. 219 on a newly
		// catalyzed/upgraded Hero 6/6 piece), recover the true item level from bonus IDs.
		if bonusIlvl > 0 && (gi.ItemLevel == 0 || (staticBaseIlvl > 0 && gi.ItemLevel == staticBaseIlvl && bonusIlvl > gi.ItemLevel)) {
			gi.ItemLevel = bonusIlvl
		}
	}

	// Fallback InventoryType from equipped slot if item metadata didn't know this item.
	if gi.InventoryType == 0 && source == "equipped" {
		gi.InventoryType = inventoryTypeFromEquippedSlot(slot)
	}

	return gi
}

func inventoryTypeFromEquippedSlot(slot int) int {
	switch slot {
	case SlotHead:
		return InvHead
	case SlotNeck:
		return InvNeck
	case SlotShoulders:
		return InvShoulders
	case SlotChest:
		return InvChest
	case SlotWaist:
		return InvWaist
	case SlotLegs:
		return InvLegs
	case SlotFeet:
		return InvFeet
	case SlotWrist:
		return InvWrist
	case SlotHands:
		return InvHands
	case SlotRing1, SlotRing2:
		return InvFinger
	case SlotTrinket1, SlotTrinket2:
		return InvTrinket
	case SlotBack:
		return InvBack
	case SlotMainHand:
		return InvOneHand
	case SlotOffHand:
		return InvOffHand
	default:
		return InvNonEquippable
	}
}

func cleanGenderedName(name string) string {
	if idx := strings.IndexByte(name, '|'); idx >= 0 {
		return strings.TrimSpace(name[:idx])
	}
	return strings.TrimSpace(name)
}

func simcSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "'", "")
	return s
}

// NormalizeSimcClassSlug converts WoW / wowthing class slugs (e.g. "death-knight", "demon-hunter")
// to exact SimulationCraft actor class keywords ("deathknight", "demonhunter").
func NormalizeSimcClassSlug(s string) string {
	slug := simcSlug(s)
	switch slug {
	case "death_knight":
		return "deathknight"
	case "demon_hunter":
		return "demonhunter"
	default:
		return slug
	}
}

// NormalizeSimcRaceSlug converts WoW / wowthing race slugs to SimulationCraft race keywords.
func NormalizeSimcRaceSlug(s string) string {
	slug := simcSlug(s)
	switch slug {
	case "scourge":
		return "undead"
	case "earthen_dwarf", "earthen_alliance", "earthen_horde":
		return "earthen"
	case "dracthyr_alliance", "dracthyr_horde":
		return "dracthyr"
	case "pandaren_alliance", "pandaren_horde", "pandaren_neutral":
		return "pandaren"
	case "haranir_alliance", "haranir_horde":
		return "haranir"
	case "mag_har_orc":
		return "maghar_orc"
	case "kul_tiran_human":
		return "kul_tiran"
	case "zandalari":
		return "zandalari_troll"
	default:
		return slug
	}
}

func simcRole(role int) string {
	switch role {
	case 0:
		return "tank"
	case 1:
		return "heal"
	case 2:
		return "attack"
	case 3:
		return "spell"
	default:
		return "attack"
	}
}

func nonNilInts(in []int) []int {
	if len(in) == 0 {
		return nil
	}
	out := make([]int, len(in))
	copy(out, in)
	return out
}

