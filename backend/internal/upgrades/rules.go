package upgrades

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/db"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

const DefaultSeasonKey = "midnight-s2"

// TrackRule defines the item-level ladder, crest currency, and costs for one WoW upgrade track.
type TrackRule struct {
	TrackID             int    `json:"trackId"`             // wowthing sharedStringId (971..978)
	Name                string `json:"name"`                // Adventurer, Veteran, Champion, Hero, Myth
	TierOrder           int    `json:"tierOrder"`           // 1 (lowest) .. 5 (highest) for up-conversion ordering
	CrestCurrencyID     int    `json:"crestCurrencyId"`     // e.g. 3442..3446 (Mistcrests)
	CrestName           string `json:"crestName"`
	CrestsPerRank       int    `json:"crestsPerRank"`       // Midnight flat 20 crests/rank
	GoldPerRank         int64  `json:"goldPerRank"`         // Gold cost per rank step
	ItemLevels          []int  `json:"itemLevels"`          // 1-indexed ranks mapped to item levels
	WarbandDiscountIlvl int    `json:"warbandDiscountIlvl"` // Account-wide threshold ilvl unlocking 50% discount on this track's crests
	WarbandAchieveIDs   []int  `json:"warbandAchieveIds"`   // Achievement IDs granting 50% Warband crest discount for this tier
}

// SeasonRules holds patch-configurable upgrade mechanics stored in SQLite.
type SeasonRules struct {
	SeasonKey            string      `json:"seasonKey"`
	DisplayName          string      `json:"displayName"`
	CatalystCurrencyID   int         `json:"catalystCurrencyId"`
	CatalystCurrencyName string      `json:"catalystCurrencyName"`
	UpConversionCost     int         `json:"upConversionCost"`   // Lower-tier crests spent to mint UpConversionYield higher-tier crests (30 -> 10 in Midnight S2)
	UpConversionYield    int         `json:"upConversionYield"`  // Higher-tier crests received per trade
	WarbandDiscountPct   int         `json:"warbandDiscountPct"` // 50 (%)
	Tracks               []TrackRule `json:"tracks"`
}

// DefaultMidnightSeason2Rules returns the live Midnight Season 2 rules verified from wowthing-again constants.ts & currencies.ts.
func DefaultMidnightSeason2Rules() SeasonRules {
	return SeasonRules{
		SeasonKey:            DefaultSeasonKey,
		DisplayName:          "Midnight Season 2 (Mistcrests)",
		CatalystCurrencyID:   CatalystCurrencyID,
		CatalystCurrencyName: CatalystCurrencyName,
		UpConversionCost:     30,
		UpConversionYield:    10,
		WarbandDiscountPct:   50,
		Tracks: []TrackRule{
			{
				TrackID:             971,
				Name:                "Adventurer",
				TierOrder:           1,
				CrestCurrencyID:     3442,
				CrestName:           "Adventurer Mistcrest",
				CrestsPerRank:       20,
				GoldPerRank:         10,
				ItemLevels:          []int{266, 269, 272, 276, 279, 282},
				WarbandDiscountIlvl: 282,
				WarbandAchieveIDs:   []int{62410}, // Adventurer of the Mist
			},
			{
				TrackID:             972,
				Name:                "Veteran",
				TierOrder:           2,
				CrestCurrencyID:     3443,
				CrestName:           "Veteran Mistcrest",
				CrestsPerRank:       20,
				GoldPerRank:         20,
				ItemLevels:          []int{279, 282, 285, 289, 292, 295},
				WarbandDiscountIlvl: 295,
				WarbandAchieveIDs:   []int{62411}, // Veteran of the Mist
			},
			{
				TrackID:             973,
				Name:                "Champion",
				TierOrder:           3,
				CrestCurrencyID:     3444,
				CrestName:           "Champion Mistcrest",
				CrestsPerRank:       20,
				GoldPerRank:         30,
				ItemLevels:          []int{292, 295, 298, 302, 305, 308},
				WarbandDiscountIlvl: 308,
				WarbandAchieveIDs:   []int{62412}, // Champion of the Mist
			},
			{
				TrackID:             974,
				Name:                "Hero",
				TierOrder:           4,
				CrestCurrencyID:     3445,
				CrestName:           "Hero Mistcrest",
				CrestsPerRank:       20,
				GoldPerRank:         40,
				ItemLevels:          []int{305, 308, 311, 315, 318, 321},
				WarbandDiscountIlvl: 321,
				WarbandAchieveIDs:   []int{62414}, // Hero of the Mist
			},
			{
				TrackID:             978,
				Name:                "Myth",
				TierOrder:           5,
				CrestCurrencyID:     3446,
				CrestName:           "Myth Mistcrest",
				CrestsPerRank:       20,
				GoldPerRank:         50,
				ItemLevels:          []int{318, 321, 324, 328, 331, 334},
				WarbandDiscountIlvl: 331,
				WarbandAchieveIDs:   []int{62416}, // Myth of the Mist
			},
		},
	}
}

// TrackByID looks up a TrackRule by wowthing sharedStringId.
func (r SeasonRules) TrackByID(trackID int) (TrackRule, bool) {
	for _, t := range r.Tracks {
		if t.TrackID == trackID {
			return t, true
		}
	}
	return TrackRule{}, false
}

// TrackByCurrencyID looks up a TrackRule by crest currency ID.
func (r SeasonRules) TrackByCurrencyID(currencyID int) (TrackRule, bool) {
	for _, t := range r.Tracks {
		if t.CrestCurrencyID == currencyID {
			return t, true
		}
	}
	return TrackRule{}, false
}

// NormalizeCharacterItemLevels repairs missing or unscaled static base item levels (e.g. 0 or 219
// reported by WoWthing right after catalyzing/upgrading) on current-season upgrade-track items using
// the authoritative SeasonRules item-level ladder for that track and rank.
func NormalizeCharacterItemLevels(char *wowthing.CharacterProfile, rules SeasonRules) {
	if char == nil {
		return
	}
	fixItem := func(it *wowthing.GearItem) {
		if it.Upgrade == nil || !it.Upgrade.CurrentSeason || it.Upgrade.CurrentRank <= 0 {
			return
		}
		tr, ok := rules.TrackByID(it.Upgrade.TrackID)
		if !ok || len(tr.ItemLevels) == 0 || it.Upgrade.CurrentRank > len(tr.ItemLevels) {
			return
		}
		expected := tr.ItemLevels[it.Upgrade.CurrentRank-1]
		if expected <= 0 {
			return
		}
		if it.ItemLevel <= 0 || it.ItemLevel < tr.ItemLevels[0]-5 {
			it.ItemLevel = expected
		}
	}
	for slot, it := range char.EquippedItems {
		fixItem(&it)
		char.EquippedItems[slot] = it
	}
	for i := range char.BagItems {
		fixItem(&char.BagItems[i])
	}
}

// LoadOrSeedRules loads active upgrade rules from SQLite, seeding Midnight S2 defaults on first boot.
func LoadOrSeedRules(ctx context.Context, store *db.Store) (SeasonRules, error) {
	defaults := DefaultMidnightSeason2Rules()
	if store == nil {
		return defaults, nil
	}
	raw, found, err := store.GetUpgradeRulesJSON(ctx, DefaultSeasonKey)
	if err != nil {
		return defaults, err
	}
	if !found {
		encoded, err := json.Marshal(defaults)
		if err != nil {
			return defaults, err
		}
		if err := store.PutUpgradeRulesJSON(ctx, DefaultSeasonKey, string(encoded)); err != nil {
			return defaults, err
		}
		return defaults, nil
	}
	var loaded SeasonRules
	if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
		return defaults, fmt.Errorf("decode stored upgrade rules: %w", err)
	}
	migrated := false
	if loaded.CatalystCurrencyID == 0 {
		loaded.CatalystCurrencyID = defaults.CatalystCurrencyID
		loaded.CatalystCurrencyName = defaults.CatalystCurrencyName
		migrated = true
	}
	if loaded.UpConversionCost == 45 && loaded.UpConversionYield == 15 {
		loaded.UpConversionCost = defaults.UpConversionCost
		loaded.UpConversionYield = defaults.UpConversionYield
		migrated = true
	}
	for i := range loaded.Tracks {
		if def, ok := defaults.TrackByID(loaded.Tracks[i].TrackID); ok {
			if len(loaded.Tracks[i].WarbandAchieveIDs) == 0 && len(def.WarbandAchieveIDs) > 0 {
				loaded.Tracks[i].WarbandAchieveIDs = append([]int(nil), def.WarbandAchieveIDs...)
				loaded.Tracks[i].WarbandDiscountIlvl = def.WarbandDiscountIlvl
				migrated = true
			}
		}
	}
	if migrated {
		if encoded, err := json.Marshal(loaded); err == nil {
			_ = store.PutUpgradeRulesJSON(ctx, DefaultSeasonKey, string(encoded))
		}
	}
	return loaded, nil
}

