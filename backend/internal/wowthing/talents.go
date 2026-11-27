package wowthing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var realmSlugRe = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// ValidateRegion enforces Blizzard's supported retail WoW API regions to prevent SSRF / host injection.
func ValidateRegion(region string) (string, error) {
	reg := strings.ToLower(strings.TrimSpace(region))
	switch reg {
	case "us", "eu", "kr", "tw":
		return reg, nil
	default:
		return "", fmt.Errorf("invalid WoW region %q: must be us, eu, kr, or tw", region)
	}
}

// ValidateRealmSlug enforces a strict lowercase slug to prevent URL path traversal.
func ValidateRealmSlug(slug string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(slug))
	if !realmSlugRe.MatchString(s) {
		return "", fmt.Errorf("invalid realm slug %q", slug)
	}
	return s, nil
}

// ValidateCharacterName rejects path separators, traversal sequences, URL delimiters, and control chars.
func ValidateCharacterName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || len(n) > 64 {
		return "", fmt.Errorf("invalid character name")
	}
	if strings.Contains(n, "..") {
		return "", fmt.Errorf("invalid character name")
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' || r == '?' || r == '#' || r == '%' {
			return "", fmt.Errorf("invalid character name")
		}
	}
	return n, nil
}

// TalentResolver fetches character talent loadout strings directly from Blizzard WoW Armory API
// (when BNET_CLIENT_ID/BNET_CLIENT_SECRET are configured) and falls back to Raider.IO.
type TalentResolver struct {
	httpClient       *http.Client
	raiderIOBaseURL  string
	bnetClientID     string
	bnetClientSecret string
	bnetOAuthURL     string
	bnetAPIBaseURL   string // optional override for tests

	mu          sync.Mutex
	bnetToken   string
	bnetExpires time.Time
}

// NewTalentResolver creates a talent resolver supporting Blizzard WoW Armory and Raider.IO.
func NewTalentResolver(httpClient *http.Client, raiderIOBaseURL, bnetClientID, bnetClientSecret string) *TalentResolver {
	client := &http.Client{Timeout: 30 * time.Second}
	if httpClient != nil {
		copied := *httpClient
		client = &copied
	}
	if client.CheckRedirect == nil {
		client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
			return fmt.Errorf("redirects are not allowed for Armory/Raider.IO API requests")
		}
	}
	return &TalentResolver{
		httpClient:       client,
		raiderIOBaseURL:  strings.TrimRight(raiderIOBaseURL, "/"),
		bnetClientID:     strings.TrimSpace(bnetClientID),
		bnetClientSecret: strings.TrimSpace(bnetClientSecret),
		bnetOAuthURL:     "https://oauth.battle.net/token",
	}
}

// HasBattleNet returns true when Blizzard Battle.net Armory API credentials are configured.
func (r *TalentResolver) HasBattleNet() bool {
	return r != nil && r.bnetClientID != "" && r.bnetClientSecret != ""
}

// ResolveBattleNet fetches the character's active talent loadout string directly from Blizzard WoW Armory API.
func (r *TalentResolver) ResolveBattleNet(ctx context.Context, region, realmSlug, charName string) (string, error) {
	if !r.HasBattleNet() {
		return "", fmt.Errorf("Battle.net credentials are not configured")
	}
	if region == "" || realmSlug == "" || charName == "" {
		return "", fmt.Errorf("missing region, realm, or character name for Armory lookup")
	}
	return r.fetchBattleNet(ctx, region, realmSlug, charName)
}

// Resolve attempts to fetch an active talent loadout string:
// 1. Blizzard WoW Armory API first (if BNET_CLIENT_ID / BNET_CLIENT_SECRET are configured)
// 2. Raider.IO public API as fallback
func (r *TalentResolver) Resolve(ctx context.Context, region, realmSlug, charName string) (loadout string, source string, err error) {
	if region == "" || realmSlug == "" || charName == "" {
		return "", "", fmt.Errorf("missing region, realm, or character name for talent lookup")
	}

	var bnetErr error
	if r.HasBattleNet() {
		if code, err := r.fetchBattleNet(ctx, region, realmSlug, charName); err == nil && code != "" {
			return code, "battlenet", nil
		} else {
			bnetErr = err
		}
	}

	if code, rioErr := r.fetchRaiderIO(ctx, region, realmSlug, charName); rioErr == nil && code != "" {
		return code, "raiderio", nil
	} else if bnetErr != nil {
		return "", "", fmt.Errorf("Armory lookup failed (%v) and Raider.IO failed (%w)", bnetErr, rioErr)
	} else {
		return "", "", fmt.Errorf("Raider.IO lookup failed (%w) and Battle.net credentials are not configured", rioErr)
	}
}

type raiderIOProfileResponse struct {
	TalentLoadout *struct {
		LoadoutText string `json:"loadout_text"`
	} `json:"talentLoadout"`
}

func (r *TalentResolver) fetchRaiderIO(ctx context.Context, region, realmSlug, charName string) (string, error) {
	reg, err := ValidateRegion(region)
	if err != nil {
		return "", err
	}
	realm, err := ValidateRealmSlug(realmSlug)
	if err != nil {
		return "", err
	}
	name, err := ValidateCharacterName(charName)
	if err != nil {
		return "", err
	}
	u := fmt.Sprintf("%s/api/v1/characters/profile?region=%s&realm=%s&name=%s&fields=talents",
		r.raiderIOBaseURL,
		url.QueryEscape(reg),
		url.QueryEscape(realm),
		url.QueryEscape(name),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "wowthing-simc/1.0")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("raider.io HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	var parsed raiderIOProfileResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode raider.io profile: %w", err)
	}
	if parsed.TalentLoadout == nil || strings.TrimSpace(parsed.TalentLoadout.LoadoutText) == "" {
		return "", fmt.Errorf("raider.io response had no talentLoadout.loadout_text")
	}
	return strings.TrimSpace(parsed.TalentLoadout.LoadoutText), nil
}

type bnetSpecResponse struct {
	ActiveSpecialization *struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"active_specialization"`
	Specializations []struct {
		Specialization struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"specialization"`
		Loadouts []struct {
			IsActive               bool   `json:"is_active"`
			TalentLoadoutCode      string `json:"talent_loadout_code"`
			SelectedHeroTalentTree *struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"selected_hero_talent_tree"`
		} `json:"loadouts"`
	} `json:"specializations"`
}

// FetchBattleNetSpecs queries Blizzard WoW Armory for all specializations on a character,
// returning the active spec ID and every spec's active loadout + Hero Talent tree name.
func (r *TalentResolver) FetchBattleNetSpecs(ctx context.Context, region, realmSlug, charName string) (int, []SpecBuild, error) {
	if !r.HasBattleNet() {
		return 0, nil, fmt.Errorf("Battle.net credentials are not configured")
	}
	if region == "" || realmSlug == "" || charName == "" {
		return 0, nil, fmt.Errorf("missing region, realm, or character name for Armory lookup")
	}
	reg, err := ValidateRegion(region)
	if err != nil {
		return 0, nil, err
	}
	realm, err := ValidateRealmSlug(realmSlug)
	if err != nil {
		return 0, nil, err
	}
	name, err := ValidateCharacterName(charName)
	if err != nil {
		return 0, nil, err
	}

	token, err := r.getBnetToken(ctx)
	if err != nil {
		return 0, nil, err
	}
	apiBase := r.bnetAPIBaseURL
	if apiBase == "" {
		apiBase = fmt.Sprintf("https://%s.api.blizzard.com", reg)
	}
	endpoint := fmt.Sprintf("%s/profile/wow/character/%s/%s/specializations?namespace=profile-%s&locale=en_US",
		strings.TrimRight(apiBase, "/"),
		url.PathEscape(realm),
		url.PathEscape(strings.ToLower(name)),
		reg,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, nil, fmt.Errorf("battle.net HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return 0, nil, err
	}
	var parsed bnetSpecResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, nil, fmt.Errorf("decode battle.net specializations: %w", err)
	}
	activeSpecID := 0
	if parsed.ActiveSpecialization != nil {
		activeSpecID = parsed.ActiveSpecialization.ID
	}

	builds := make([]SpecBuild, 0, len(parsed.Specializations))
	for _, spec := range parsed.Specializations {
		if spec.Specialization.ID <= 0 || len(spec.Loadouts) == 0 {
			continue
		}
		// Pick the active loadout for this spec (or first non-empty loadout).
		chosenIdx := -1
		for i, lo := range spec.Loadouts {
			if strings.TrimSpace(lo.TalentLoadoutCode) == "" {
				continue
			}
			if lo.IsActive {
				chosenIdx = i
				break
			}
			if chosenIdx == -1 {
				chosenIdx = i
			}
		}
		if chosenIdx < 0 {
			continue
		}
		chosen := spec.Loadouts[chosenIdx]
		heroID := 0
		heroName := ""
		if chosen.SelectedHeroTalentTree != nil {
			heroID = chosen.SelectedHeroTalentTree.ID
			heroName = strings.TrimSpace(chosen.SelectedHeroTalentTree.Name)
		}
		builds = append(builds, SpecBuild{
			SpecID:       spec.Specialization.ID,
			SpecName:     strings.TrimSpace(spec.Specialization.Name),
			SpecSlug:     simcSlug(spec.Specialization.Name),
			Role:         SpecRoleByID(spec.Specialization.ID),
			HeroTreeID:   heroID,
			HeroTreeName: heroName,
			LoadoutCode:  strings.TrimSpace(chosen.TalentLoadoutCode),
			Source:       "battlenet",
			IsActive:     spec.Specialization.ID == activeSpecID,
		})
	}

	if len(builds) == 0 {
		return activeSpecID, nil, fmt.Errorf("no talent_loadout_code in Battle.net Armory response")
	}
	return activeSpecID, builds, nil
}

func (r *TalentResolver) fetchBattleNet(ctx context.Context, region, realmSlug, charName string) (string, error) {
	activeSpecID, builds, err := r.FetchBattleNetSpecs(ctx, region, realmSlug, charName)
	if err != nil {
		return "", err
	}
	for _, b := range builds {
		if b.SpecID == activeSpecID && b.LoadoutCode != "" {
			return b.LoadoutCode, nil
		}
	}
	return builds[0].LoadoutCode, nil
}

// SpecRoleByID returns the SimulationCraft role ("tank", "heal", "attack", "spell") for a WoW spec ID.
func SpecRoleByID(specID int) string {
	switch specID {
	// Tanks
	case 250, 581, 104, 268, 66, 73:
		return "tank"
	// Healers
	case 105, 1468, 270, 65, 256, 257, 264:
		return "heal"
	// Ranged spell casters
	case 102, 1467, 1473, 1480, 62, 63, 64, 258, 262, 265, 266, 267:
		return "spell"
	// Melee / Ranged physical DPS
	default:
		return "attack"
	}
}

func (r *TalentResolver) getBnetToken(ctx context.Context) (string, error) {
	r.mu.Lock()
	if r.bnetToken != "" && time.Now().Before(r.bnetExpires) {
		tok := r.bnetToken
		r.mu.Unlock()
		return tok, nil
	}
	r.mu.Unlock()

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	oauthURL := r.bnetOAuthURL
	if oauthURL == "" {
		oauthURL = "https://oauth.battle.net/token"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, oauthURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(r.bnetClientID, r.bnetClientSecret)

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("battle.net oauth HTTP %d", resp.StatusCode)
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokResp); err != nil {
		return "", err
	}
	if tokResp.AccessToken == "" {
		return "", fmt.Errorf("empty battle.net access_token")
	}

	r.mu.Lock()
	r.bnetToken = tokResp.AccessToken
	ttl := time.Duration(tokResp.ExpiresIn-60) * time.Second
	if ttl < time.Minute {
		ttl = time.Minute
	}
	r.bnetExpires = time.Now().Add(ttl)
	r.mu.Unlock()
	return tokResp.AccessToken, nil
}

