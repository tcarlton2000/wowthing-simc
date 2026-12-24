package wowthing

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/db"
)

func TestParseUsername(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"fred", "fred", false},
		{"https://wowthing.org/user/fred#/characters/gear", "fred", false},
		{"wowthing.org/user/my_user-99/", "my_user-99", false},
		{"", "", true},
		{"https://wowthing.org/notuser/fred", "", true},
		{"bad user name!", "", true},
	}
	for _, tc := range cases {
		got, err := ParseUsername(tc.in)
		if (err != nil) != tc.wantErr {
			t.Fatalf("ParseUsername(%q) err=%v, wantErr=%v", tc.in, err, tc.wantErr)
		}
		if got != tc.want {
			t.Fatalf("ParseUsername(%q)=%q, want %q", tc.in, got, tc.want)
		}
	}
}

func makeSyntheticStaticJSON() []byte {
	return []byte(`{
		"characterClasses": {
			"1": {"id": 1, "name": "Warrior", "slug": "warrior", "armorMask": 8}
		},
		"characterRaces": {
			"1": {"id": 1, "name": "Human", "slug": "human", "faction": 0}
		},
		"characterSpecializations": {
			"71": {"id": 71, "classId": 1, "name": "Arms", "primaryStat": 1, "role": 2}
		},
		"rawRealms": [
			[57, 1, 57, "Illidan", "illidan", "enUS"]
		],
		"rawCurrencies": [
			[3444, 250, 90, 90, 0, 0, 0, "Champion Mistcrest"]
		]
	}`)
}

func makeSyntheticItemJSON() []byte {
	return []byte(`{
		"names": ["Greathelm of Testing", "Bag Helm of Power", "Embellished Ring", "Hearthstone"],
		"classMasks": [0],
		"raceMasks": [0],
		"classIdSubclassIdInventoryTypes": [
			[4, 4, 1],
			[4, 0, 11],
			[15, 0, 0]
		],
		"rawItems": [
			[200001, 0, 0, 0, 0, 4, 1, 0, 11, 292, 1, 0],
			[1, 1, 0, 0, 0, 4, 1, 0, 11, 292, 1, 0],
			[1, 2, 0, 0, 1, 4, 0, 0, 11, 305, 1, 0],
			[1, 3, 0, 0, 2, 1, 0, 0, 0, 1, 1, 0]
		],
		"limitCategories": {"512": 2},
		"limitCategoryItems": {},
		"itemBonusListGroups": {
			"615": {
				"973": [12001, 12002, 12003, 12004, 12005, 12006]
			}
		},
		"rawItemBonuses": [
			[8901, [[35, 512]]],
			[8790, [[25, 32]]]
		]
	}`)
}

// makeSyntheticCharacterArray constructs an exact 54-element ApiUserCharacterConverter positional array.
func makeSyntheticCharacterArray(publicMode bool, includeTalents bool) []any {
	arr := make([]any, 54)
	arr[0] = 101           // Id
	arr[1] = "Testwar"     // Name
	arr[2] = 0             // IsResting
	arr[3] = 0             // IsWarMode
	arr[4] = 1             // AccountId
	arr[5] = 71            // ActiveSpecId (Arms)
	arr[6] = 90            // Level
	arr[7] = 0             // LevelXp
	arr[8] = 0             // ChromieTime
	arr[9] = 1             // ClassId (Warrior)
	arr[10] = 298          // EquippedItemLevel
	arr[11] = 0            // Faction
	arr[12] = 0            // Gender
	arr[13] = 0            // GuildId
	arr[14] = 1000         // PlayedTotal
	arr[15] = 1            // RaceId (Human)
	arr[16] = 57           // RealmId (Illidan)
	arr[17] = 0            // RestedExperience
	if publicMode {
		arr[18] = 0
	} else {
		arr[18] = 5000 // Gold
	}
	arr[19] = 0
	arr[20] = "Silvermoon"
	arr[21] = "Silvermoon"
	// 22..27 timestamps
	for i := 22; i <= 27; i++ {
		arr[i] = 1700000000
	}
	arr[28] = map[string]any{} // Configuration
	arr[29] = map[string]any{} // Auras
	// 30: EquippedItems
	arr[30] = map[string]any{
		"1":  []any{0, 0, 200001, 298, 4, []int{12003}, []int{7400}, []int{213455}},
		"11": []any{0, 5, 200003, 305, 4, []int{8901, 8790}, []int{}, []int{}},
	}
	arr[31] = map[string]any{}
	arr[32] = map[string]any{}
	// 33: HighestItemLevel (RedundancyHead = 0 -> 302)
	arr[33] = map[string]int{"0": 302}
	arr[34] = []int{}
	for i := 35; i <= 48; i++ {
		arr[i] = map[string]any{}
	}
	// 49: RawCurrencies
	arr[49] = [][]any{
		{3444, 60, 0, 120, 0, 0, 60, 90},
	}
	// 50: RawItems (bag container slot=0 ignored; bag helm slot=1 included; hearthstone non-equippable ignored)
	if publicMode {
		arr[50] = [][]any{
			{1, 0, 0, 200004, 1, 0, 0, 0, 1, 1, 0},
		}
	} else {
		arr[50] = [][]any{
			{1, 0, 0, 200004, 1, 0, 0, 0, 1, 1, 0},
			{1, 0, 1, 200002, 1, 0, 0, 0, 292, 4, 0, []int{12001}, []int{}},
			{1, 0, 2, 200004, 1, 0, 0, 0, 1, 1, 0},
		}
	}
	arr[51] = map[string]any{}
	// 52: RawSpecializations
	if includeTalents {
		arr[52] = map[string]any{
			"71": map[string]any{
				"loadouts": []any{
					map[string]any{
						"active":      true,
						"heroTreeId":  1,
						"loadoutCode": "CcEAAAAAAAAAAAAAAAAAAAAAAA",
					},
				},
			},
		}
	} else {
		arr[52] = map[string]any{}
	}
	arr[53] = []any{[]any{}, []any{}, []any{}}
	return arr
}

func TestParseUserData_PrivateAndPublicAndSchemaDrift(t *testing.T) {
	staticMeta, err := ParseStaticMetadata(makeSyntheticStaticJSON(), "hash1")
	if err != nil {
		t.Fatalf("ParseStaticMetadata: %v", err)
	}
	itemMeta, err := ParseItemMetadata(makeSyntheticItemJSON(), "hash2")
	if err != nil {
		t.Fatalf("ParseItemMetadata: %v", err)
	}

	// Verify upgrade track & embellishment decoding.
	upg, ok := itemMeta.BonusToUpgrade[12003]
	if !ok || upg.TrackName != "Champion" || upg.CurrentRank != 3 || upg.MaxRank != 6 || len(upg.TrackBonusIDs) != 6 {
		t.Fatalf("unexpected upgrade info: %+v (ok=%v)", upg, ok)
	}

	// Private payload
	rawPriv, _ := json.Marshal(map[string]any{
		"public":        false,
		"warbankGold":   12000,
		"charactersRaw": []any{makeSyntheticCharacterArray(false, true)},
	})
	resp, err := ParseUserData(rawPriv, "testuser", staticMeta, itemMeta, map[int]int64{40942: 1700000000})
	if err != nil {
		t.Fatalf("ParseUserData private: %v", err)
	}
	if resp.PublicMode || len(resp.Characters) != 1 {
		t.Fatalf("unexpected resp: public=%v chars=%d", resp.PublicMode, len(resp.Characters))
	}
	ch := resp.Characters[0]
	if ch.Name != "Testwar" || ch.RealmSlug != "illidan" || ch.ClassSlug != "warrior" || ch.SpecSlug != "arms" {
		t.Fatalf("unexpected character identity: %+v", ch)
	}
	if ch.Gold != 5000 || ch.TalentLoadoutCode != "CcEAAAAAAAAAAAAAAAAAAAAAAA" || ch.TalentSource != "wowthing" {
		t.Fatalf("unexpected gold/talents: gold=%d talents=%q source=%q", ch.Gold, ch.TalentLoadoutCode, ch.TalentSource)
	}
	if len(ch.BagItems) != 1 || ch.BagItems[0].ItemID != 200002 || ch.BagItems[0].Upgrade == nil || ch.BagItems[0].Upgrade.CurrentRank != 1 {
		t.Fatalf("expected 1 equippable bag helm with upgrade info, got %+v", ch.BagItems)
	}
	if ring, ok := ch.EquippedItems[SlotRing1]; !ok || !ring.IsEmbellished || len(ring.CraftedStats) != 1 {
		t.Fatalf("expected embellished crafted ring, got %+v", ring)
	}
	if ch.Currencies[3444].Quantity != 60 || ch.HighestItemLevel[RedundancyHead] != 302 {
		t.Fatalf("unexpected currencies/highwater: %+v / %+v", ch.Currencies, ch.HighestItemLevel)
	}

	// Public payload produces notice and empty bags
	rawPub, _ := json.Marshal(map[string]any{
		"public":        true,
		"charactersRaw": []any{makeSyntheticCharacterArray(true, true)},
	})
	pubResp, err := ParseUserData(rawPub, "testuser", staticMeta, itemMeta, nil)
	if err != nil {
		t.Fatalf("ParseUserData public: %v", err)
	}
	if !pubResp.PublicMode || len(pubResp.Notices) == 0 || len(pubResp.Characters[0].BagItems) != 0 {
		t.Fatalf("expected public notice and 0 bag items, got notices=%v bags=%d", pubResp.Notices, len(pubResp.Characters[0].BagItems))
	}

	// Schema drift (truncated character array)
	rawBroken, _ := json.Marshal(map[string]any{
		"public":        false,
		"charactersRaw": []any{[]any{1, "Broken"}},
	})
	_, err = ParseUserData(rawBroken, "testuser", staticMeta, itemMeta, nil)
	if !errors.Is(err, ErrSchemaDrift) {
		t.Fatalf("expected ErrSchemaDrift, got %v", err)
	}
}

func TestClient_FetchAndCacheAndTalentFallbackAndErrors(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	var staticHits atomic.Int32
	var itemHits atomic.Int32
	const secretCookie = "SUPER_SECRET_COOKIE_VALUE_DO_NOT_LEAK"

	wtServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/static-enUS."):
			if strings.Contains(r.URL.Path, "00000000000000000000000000000000") {
				http.Redirect(w, r, "/api/static-enUS.aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.json", http.StatusFound)
				return
			}
			staticHits.Add(1)
			w.Write(makeSyntheticStaticJSON())
		case strings.HasPrefix(r.URL.Path, "/api/item-enUS."):
			if strings.Contains(r.URL.Path, "00000000000000000000000000000000") {
				http.Redirect(w, r, "/api/item-enUS.bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.json", http.StatusFound)
				return
			}
			itemHits.Add(1)
			w.Write(makeSyntheticItemJSON())
		case r.URL.Path == "/api/user/gooduser/private-0.json":
			http.Redirect(w, r, "/api/user/gooduser/private-1700000000.json", http.StatusFound)
		case r.URL.Path == "/api/user/gooduser/private-1700000000.json":
			if !strings.Contains(r.Header.Get("Cookie"), secretCookie) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			raw, _ := json.Marshal(map[string]any{
				"public":        false,
				"charactersRaw": []any{makeSyntheticCharacterArray(false, false)},
			})
			w.Write(raw)
		case r.URL.Path == "/api/user/gooduser/achievements-0.json":
			w.Write([]byte(`{"achievements":{"40942":1700000000}}`))
		case strings.HasPrefix(r.URL.Path, "/api/user/forbidden/"):
			w.WriteHeader(http.StatusForbidden)
		case strings.HasPrefix(r.URL.Path, "/api/user/missing/"):
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer wtServer.Close()

	rioServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"talentLoadout":{"loadout_text":"CcE_FROM_RAIDERIO"}}`))
	}))
	defer rioServer.Close()

	resolver := NewTalentResolver(wtServer.Client(), rioServer.URL, "", "")
	client := NewClient(wtServer.URL, 5*time.Second, store, resolver)

	// 1. Private fetch succeeds, preserves cookie across 302 redirect, populates SQLite cache.
	resp, err := client.FetchUser(context.Background(), "gooduser", secretCookie)
	if err != nil {
		t.Fatalf("FetchUser gooduser: %v", err)
	}
	if len(resp.Characters) != 1 || resp.Characters[0].TalentLoadoutCode != "" {
		t.Fatalf("unexpected char before fallback: %+v", resp.Characters)
	}

	// 2. Missing talent automatically resolved from Raider.IO.
	if err := client.ResolveMissingTalents(context.Background(), &resp.Characters[0]); err != nil {
		t.Fatalf("ResolveMissingTalents: %v", err)
	}
	if resp.Characters[0].TalentLoadoutCode != "CcE_FROM_RAIDERIO" || resp.Characters[0].TalentSource != "raiderio" {
		t.Fatalf("unexpected resolved talents: %q (%s)", resp.Characters[0].TalentLoadoutCode, resp.Characters[0].TalentSource)
	}

	// 3. Second client instance reads cached static/item blobs from SQLite without hitting upstream again.
	client2 := NewClient(wtServer.URL, 5*time.Second, store, resolver)
	if _, err := client2.FetchUser(context.Background(), "gooduser", secretCookie); err != nil {
		t.Fatalf("second FetchUser: %v", err)
	}
	if staticHits.Load() != 1 || itemHits.Load() != 1 {
		t.Fatalf("expected SQLite cache hit (1 upstream fetch each), got static=%d item=%d", staticHits.Load(), itemHits.Load())
	}

	// 4. Forbidden error never leaks session cookie.
	_, err = client.FetchUser(context.Background(), "forbidden", secretCookie)
	if !errors.Is(err, ErrAuthForbidden) {
		t.Fatalf("expected ErrAuthForbidden, got %v", err)
	}
	if strings.Contains(err.Error(), secretCookie) {
		t.Fatalf("error leaked session cookie!")
	}

	// 5. Not found error.
	_, err = client.FetchUser(context.Background(), "missing", "")
	if !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestTalentResolver_PrefersBattleNetArmoryWhenConfigured(t *testing.T) {
	bnetMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"access_token":"test_tok","expires_in":3600}`))
			return
		}
		if strings.Contains(r.URL.Path, "/specializations") {
			w.Write([]byte(`{
				"active_specialization": {"id": 268, "name": "Brewmaster"},
				"specializations": [
					{
						"specialization": {"id": 268, "name": "Brewmaster"},
						"loadouts": [{
							"is_active": true,
							"talent_loadout_code": "CwQ_LIVE_FROM_ARMORY",
							"selected_hero_talent_tree": {"id": 66, "name": "Master of Harmony"}
						}]
					},
					{
						"specialization": {"id": 269, "name": "Windwalker"},
						"loadouts": [{
							"is_active": true,
							"talent_loadout_code": "C0Q_WW_SHADO_PAN",
							"selected_hero_talent_tree": {"id": 64, "name": "Shado-Pan"}
						}]
					}
				]
			}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer bnetMock.Close()

	rioMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"talentLoadout":{"loadout_text":"CwQ_STALE_RAIDERIO"}}`))
	}))
	defer rioMock.Close()

	resolver := NewTalentResolver(bnetMock.Client(), rioMock.URL, "client_id", "client_secret")
	resolver.bnetOAuthURL = bnetMock.URL + "/token"
	resolver.bnetAPIBaseURL = bnetMock.URL

	code, source, err := resolver.Resolve(context.Background(), "us", "illidan", "Ninjanda")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if code != "CwQ_LIVE_FROM_ARMORY" || source != "battlenet" {
		t.Fatalf("expected battlenet Armory priority, got code=%q source=%q", code, source)
	}

	activeID, builds, err := resolver.FetchBattleNetSpecs(context.Background(), "us", "illidan", "Ninjanda")
	if err != nil {
		t.Fatalf("FetchBattleNetSpecs: %v", err)
	}
	if activeID != 268 || len(builds) != 2 {
		t.Fatalf("expected activeID=268 and 2 spec builds, got active=%d len=%d", activeID, len(builds))
	}
	if builds[0].HeroTreeName != "Master of Harmony" || builds[0].Role != "tank" || !builds[0].IsActive {
		t.Fatalf("unexpected Brewmaster build: %+v", builds[0])
	}
	if builds[1].SpecSlug != "windwalker" || builds[1].HeroTreeName != "Shado-Pan" || builds[1].Role != "attack" || builds[1].IsActive {
		t.Fatalf("unexpected Windwalker build: %+v", builds[1])
	}
}

func TestNormalizeSimcClassAndRaceSlugs(t *testing.T) {
	classCases := map[string]string{
		"death-knight": "deathknight",
		"death_knight": "deathknight",
		"Death Knight": "deathknight",
		"demon-hunter": "demonhunter",
		"demon_hunter": "demonhunter",
		"warrior":      "warrior",
	}
	for in, want := range classCases {
		if got := NormalizeSimcClassSlug(in); got != want {
			t.Fatalf("NormalizeSimcClassSlug(%q) = %q, want %q", in, got, want)
		}
	}

	raceCases := map[string]string{
		"scourge":           "undead",
		"earthen-dwarf":     "earthen",
		"dracthyr-alliance": "dracthyr",
		"pandaren-horde":    "pandaren",
		"haranir-horde":     "haranir",
		"mag-har-orc":       "maghar_orc",
		"Mag'har Orc":       "maghar_orc",
		"kul-tiran-human":   "kul_tiran",
		"blood-elf":         "blood_elf",
	}
	for in, want := range raceCases {
		if got := NormalizeSimcRaceSlug(in); got != want {
			t.Fatalf("NormalizeSimcRaceSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidationHelpersMappingsAndCookieNormalization(t *testing.T) {
	// Region, realm, and character name validation (SSRF / path traversal guards).
	for _, goodReg := range []string{"us", "EU", " kr ", "tw"} {
		if _, err := ValidateRegion(goodReg); err != nil {
			t.Fatalf("expected valid region %q, got %v", goodReg, err)
		}
	}
	for _, badReg := range []string{"", "cn", "attacker.example?", "us.evil.com"} {
		if _, err := ValidateRegion(badReg); err == nil {
			t.Fatalf("expected invalid region %q to fail", badReg)
		}
	}
	if got, err := ValidateRealmSlug("Area-52"); err != nil || got != "area-52" {
		t.Fatalf("expected valid realm slug area-52, got %q err=%v", got, err)
	}
	for _, badRealm := range []string{"", "../etc", "illidan/evil", "realm name"} {
		if _, err := ValidateRealmSlug(badRealm); err == nil {
			t.Fatalf("expected invalid realm slug %q to fail", badRealm)
		}
	}
	if got, err := ValidateCharacterName("Arthas"); err != nil || got != "Arthas" {
		t.Fatalf("expected valid character name, got %q err=%v", got, err)
	}
	for _, badName := range []string{"", "../secret", "a/b", "a\\b", "foo?bar", "bad\nname"} {
		if _, err := ValidateCharacterName(badName); err == nil {
			t.Fatalf("expected invalid character name %q to fail", badName)
		}
	}

	// Cookie normalization strips control chars, Cookie: prefix, and wraps bare identity token.
	if got := normalizeCookieHeader("  Cookie: .AspNetCore.Identity.Application=abc\r\n"); got != ".AspNetCore.Identity.Application=abc" {
		t.Fatalf("unexpected normalized cookie with prefix: %q", got)
	}
	if got := normalizeCookieHeader("rawTokenValue123\n"); got != ".AspNetCore.Identity.Application=rawTokenValue123" {
		t.Fatalf("unexpected wrapped bare cookie: %q", got)
	}
	if got := normalizeCookieHeader("   "); got != "" {
		t.Fatalf("expected empty cookie for whitespace, got %q", got)
	}

	// Type helper mappings (RegionCode, SlotName, SimcSlotForInventoryType, RedundancySlotForInventoryType).
	for code, want := range map[int]string{1: "us", 2: "kr", 3: "eu", 4: "tw", 99: "us"} {
		if got := RegionCode(code); got != want {
			t.Fatalf("RegionCode(%d) = %q, want %q", code, got, want)
		}
	}
	for _, slot := range []int{
		SlotHead, SlotNeck, SlotShoulders, SlotChest, SlotWaist, SlotLegs, SlotFeet,
		SlotWrist, SlotHands, SlotRing1, SlotRing2, SlotTrinket1, SlotTrinket2, SlotBack,
		SlotMainHand, SlotOffHand,
	} {
		if SlotName(slot) == "" {
			t.Fatalf("expected non-empty SlotName for %d", slot)
		}
	}
	if SlotName(999) != "" {
		t.Fatalf("expected empty SlotName for unknown slot")
	}
	for _, inv := range []int{
		InvHead, InvNeck, InvShoulders, InvChest, InvChest2, InvWaist, InvLegs, InvFeet,
		InvWrist, InvHands, InvFinger, InvTrinket, InvBack, InvTwoHand, InvRanged, InvRanged2,
		InvMainHand, InvOneHand, InvOffHand, InvOffHand2, InvHeldInOffHand,
	} {
		if SimcSlotForInventoryType(inv) == "" {
			t.Fatalf("expected SimcSlotForInventoryType(%d) non-empty", inv)
		}
		if _, ok := RedundancySlotForInventoryType(inv); !ok {
			t.Fatalf("expected RedundancySlotForInventoryType(%d) ok", inv)
		}
	}
	if _, ok := RedundancySlotForInventoryType(InvShirt); ok {
		t.Fatalf("expected shirt to have no redundancy slot")
	}

	// SpecRoleByID covers tank, heal, spell, and attack.
	if SpecRoleByID(73) != "tank" || SpecRoleByID(270) != "heal" || SpecRoleByID(62) != "spell" || SpecRoleByID(71) != "attack" {
		t.Fatalf("unexpected SpecRoleByID mapping")
	}
}

func TestTalentResolver_SecurityAndFallback(t *testing.T) {
	ctx := context.Background()
	rioHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/redirect":
			http.Redirect(w, r, "https://evil.example/steal", http.StatusFound)
		case r.URL.Path == "/token":
			w.Write([]byte(`{"access_token":"tok123","expires_in":3600}`))
		case strings.Contains(r.URL.Path, "/specializations"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.HasPrefix(r.URL.Path, "/api/v1/characters/profile"):
			rioHits++
			w.Write([]byte(`{"talentLoadout":{"loadout_text":"RIO_FALLBACK_HASH"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	resolver := NewTalentResolver(srv.Client(), srv.URL, "cid", "csec")
	resolver.bnetOAuthURL = srv.URL + "/token"
	resolver.bnetAPIBaseURL = srv.URL

	// SSRF invalid region is rejected before hitting network.
	if _, err := resolver.ResolveBattleNet(ctx, "evil.example?", "illidan", "Arthas"); err == nil {
		t.Fatalf("expected SSRF region to be rejected")
	}

	// Battle.net 500 cleanly falls back to Raider.IO.
	code, src, err := resolver.Resolve(ctx, "us", "illidan", "Arthas")
	if err != nil || code != "RIO_FALLBACK_HASH" || src != "raiderio" || rioHits != 1 {
		t.Fatalf("expected Raider.IO fallback, got code=%q src=%q hits=%d err=%v", code, src, rioHits, err)
	}

	// Redirect on Battle.net OAuth is rejected (never follows redirect with credentials).
	resolver.bnetToken = ""
	resolver.bnetOAuthURL = srv.URL + "/redirect"
	if _, err := resolver.ResolveBattleNet(ctx, "us", "illidan", "Arthas"); err == nil {
		t.Fatalf("expected redirect to be rejected on OAuth endpoint")
	}
}

func TestParseUserData_TimestampsAndRedirectModified(t *testing.T) {
	staticMeta, err := ParseStaticMetadata(makeSyntheticStaticJSON(), "statichash")
	if err != nil {
		t.Fatalf("ParseStaticMetadata: %v", err)
	}
	itemMeta, err := ParseItemMetadata(makeSyntheticItemJSON(), "itemhash")
	if err != nil {
		t.Fatalf("ParseItemMetadata: %v", err)
	}

	// Character with valid addon/API timestamps + one with C# DateTimeOffset.MinValue sentinel.
	charFresh := makeSyntheticCharacterArray(false, true)
	charFresh[0] = 201
	charFresh[1] = "FreshChar"
	charFresh[22] = int64(1764600000)
	charFresh[23] = int64(1764630000)

	charNeverSeen := makeSyntheticCharacterArray(false, true)
	charNeverSeen[0] = 202
	charNeverSeen[1] = "SentinelChar"
	charNeverSeen[22] = int64(-62135596800)
	charNeverSeen[23] = int64(-62135596800)

	charLowLevel := makeSyntheticCharacterArray(false, true)
	charLowLevel[0] = 203
	charLowLevel[1] = "BankAlt"
	charLowLevel[6] = 80
	charLowLevel[23] = int64(1764639999)

	payload, _ := json.Marshal(map[string]any{
		"public":        false,
		"warbankGold":   100,
		"lastApiCheck":  "2026-12-01T18:30:00",
		"charactersRaw": []any{charFresh, charNeverSeen, charLowLevel},
	})

	resp, err := ParseUserData(payload, "tester", staticMeta, itemMeta, nil)
	if err != nil {
		t.Fatalf("ParseUserData failed: %v", err)
	}
	if resp.LastApiCheck == nil || resp.LastApiCheck.Year() != 2026 {
		t.Fatalf("expected LastApiCheck parsed to 2026, got %v", resp.LastApiCheck)
	}
	if len(resp.Characters) != 2 {
		t.Fatalf("expected only 2 max-level characters (excluding Lv 80 BankAlt), got %d", len(resp.Characters))
	}
	byName := map[string]CharacterProfile{}
	for _, ch := range resp.Characters {
		byName[ch.Name] = ch
	}
	if _, found := byName["BankAlt"]; found {
		t.Fatalf("expected lower-level BankAlt to be filtered out")
	}
	if byName["FreshChar"].LastApiModified != 1764600000 || byName["FreshChar"].LastSeenAddon != 1764630000 {
		t.Fatalf("unexpected timestamps on FreshChar: api=%d addon=%d", byName["FreshChar"].LastApiModified, byName["FreshChar"].LastSeenAddon)
	}
	if byName["SentinelChar"].LastApiModified != 0 || byName["SentinelChar"].LastSeenAddon != 0 {
		t.Fatalf("expected negative sentinel timestamps clamped to 0, got api=%d addon=%d", byName["SentinelChar"].LastApiModified, byName["SentinelChar"].LastSeenAddon)
	}

	// Verify Client.FetchUser captures {modified} from 302 redirect URL.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/static-enUS.00000000000000000000000000000000.json":
			w.Write(makeSyntheticStaticJSON())
		case "/api/item-enUS.00000000000000000000000000000000.json":
			w.Write(makeSyntheticItemJSON())
		case "/api/user/tester/private-0.json":
			http.Redirect(w, r, "/api/user/tester/private-1764635000.json", http.StatusFound)
		case "/api/user/tester/private-1764635000.json":
			w.Write(payload)
		case "/api/user/tester/achievements-0.json":
			w.Write([]byte(`{"achievements":{}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, 5*time.Second, nil, nil)
	fetched, err := client.FetchUser(context.Background(), "tester", "fake-cookie")
	if err != nil {
		t.Fatalf("FetchUser failed: %v", err)
	}
	if fetched.LastModified != 1764635000 {
		t.Fatalf("expected LastModified=1764635000 from redirect URL, got %d", fetched.LastModified)
	}
}

func TestBuildGearItem_ResolvesBonusItemLevelWhenUnscaled(t *testing.T) {
	itemMeta := &ItemMetadata{
		Items: map[int]StaticItem{
			271472: {ID: 271472, Name: "Baleful Grave-Knight's Gibbets", ClassID: 4, SubclassID: 4, InventoryType: InvShoulders, ItemLevel: 219},
		},
		BonusItemLevel: map[int]int{
			12846: 321,
		},
		BonusToUpgrade:     map[int]UpgradeInfo{},
		BonusCraftedStat:   map[int]int{},
		BonusLimitCategory: map[int]int{},
		LimitCategories:    map[int]int{},
	}

	// Both ilvl=0 and unscaled base ilvl=219 must resolve to 321 via bonus ID 12846.
	g0 := buildGearItem("eq-3", "equipped", SlotShoulders, 0, 271472, 0, 4, 55, 0, []int{6652, 12846}, nil, nil, itemMeta)
	if g0.ItemLevel != 321 {
		t.Fatalf("expected ilvl=0 with bonus 12846 to resolve to 321, got %d", g0.ItemLevel)
	}
	g219 := buildGearItem("eq-3", "equipped", SlotShoulders, 0, 271472, 219, 4, 55, 0, []int{6652, 12846}, nil, nil, itemMeta)
	if g219.ItemLevel != 321 {
		t.Fatalf("expected unscaled base ilvl=219 with bonus 12846 to resolve to 321, got %d", g219.ItemLevel)
	}
}



