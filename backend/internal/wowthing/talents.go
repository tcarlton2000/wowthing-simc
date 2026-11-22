package wowthing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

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
	return &TalentResolver{
		httpClient:       httpClient,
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
	u := fmt.Sprintf("%s/api/v1/characters/profile?region=%s&realm=%s&name=%s&fields=talents",
		r.raiderIOBaseURL,
		url.QueryEscape(strings.ToLower(region)),
		url.QueryEscape(strings.ToLower(realmSlug)),
		url.QueryEscape(charName),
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
		ID int `json:"id"`
	} `json:"active_specialization"`
	Specializations []struct {
		Specialization struct {
			ID int `json:"id"`
		} `json:"specialization"`
		Loadouts []struct {
			IsActive           bool   `json:"is_active"`
			TalentLoadoutCode  string `json:"talent_loadout_code"`
		} `json:"loadouts"`
	} `json:"specializations"`
}

func (r *TalentResolver) fetchBattleNet(ctx context.Context, region, realmSlug, charName string) (string, error) {
	token, err := r.getBnetToken(ctx)
	if err != nil {
		return "", err
	}
	reg := strings.ToLower(region)
	apiBase := r.bnetAPIBaseURL
	if apiBase == "" {
		apiBase = fmt.Sprintf("https://%s.api.blizzard.com", reg)
	}
	endpoint := fmt.Sprintf("%s/profile/wow/character/%s/%s/specializations?namespace=profile-%s&locale=en_US",
		strings.TrimRight(apiBase, "/"),
		url.PathEscape(strings.ToLower(realmSlug)),
		url.PathEscape(strings.ToLower(charName)),
		reg,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("battle.net HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	var parsed bnetSpecResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode battle.net specializations: %w", err)
	}
	activeSpecID := 0
	if parsed.ActiveSpecialization != nil {
		activeSpecID = parsed.ActiveSpecialization.ID
	}
	var firstFallback string
	for _, spec := range parsed.Specializations {
		if activeSpecID != 0 && spec.Specialization.ID != activeSpecID {
			continue
		}
		for _, lo := range spec.Loadouts {
			code := strings.TrimSpace(lo.TalentLoadoutCode)
			if code == "" {
				continue
			}
			if lo.IsActive {
				return code, nil
			}
			if firstFallback == "" {
				firstFallback = code
			}
		}
	}
	if firstFallback != "" {
		return firstFallback, nil
	}
	return "", fmt.Errorf("no talent_loadout_code in Battle.net Armory response")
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
	if err := json.NewDecoder(resp.Body).Decode(&tokResp); err != nil {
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

