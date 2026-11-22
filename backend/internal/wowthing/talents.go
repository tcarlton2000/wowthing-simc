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

// TalentResolver fetches missing talent loadout strings from Raider.IO or Blizzard Battle.net Armory.
type TalentResolver struct {
	httpClient       *http.Client
	raiderIOBaseURL  string
	bnetClientID     string
	bnetClientSecret string

	mu          sync.Mutex
	bnetToken   string
	bnetExpires time.Time
}

// NewTalentResolver creates a talent fallback resolver.
func NewTalentResolver(httpClient *http.Client, raiderIOBaseURL, bnetClientID, bnetClientSecret string) *TalentResolver {
	return &TalentResolver{
		httpClient:       httpClient,
		raiderIOBaseURL:  strings.TrimRight(raiderIOBaseURL, "/"),
		bnetClientID:     bnetClientID,
		bnetClientSecret: bnetClientSecret,
	}
}

// Resolve attempts to fetch an active talent loadout string from Raider.IO first,
// then Blizzard Battle.net Armory API if client credentials are configured.
func (r *TalentResolver) Resolve(ctx context.Context, region, realmSlug, charName string) (loadout string, source string, err error) {
	if region == "" || realmSlug == "" || charName == "" {
		return "", "", fmt.Errorf("missing region, realm, or character name for talent lookup")
	}

	if code, rioErr := r.fetchRaiderIO(ctx, region, realmSlug, charName); rioErr == nil && code != "" {
		return code, "raiderio", nil
	} else if r.bnetClientID == "" || r.bnetClientSecret == "" {
		return "", "", fmt.Errorf("raider.io talent lookup failed (%w) and Battle.net credentials are not configured", rioErr)
	}

	code, bnetErr := r.fetchBattleNet(ctx, region, realmSlug, charName)
	if bnetErr != nil {
		return "", "", fmt.Errorf("talent fallback failed (Battle.net: %w)", bnetErr)
	}
	return code, "battlenet", nil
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
	endpoint := fmt.Sprintf("https://%s.api.blizzard.com/profile/wow/character/%s/%s/specializations?namespace=profile-%s&locale=en_US",
		reg,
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
	for _, spec := range parsed.Specializations {
		if activeSpecID != 0 && spec.Specialization.ID != activeSpecID {
			continue
		}
		for _, lo := range spec.Loadouts {
			if lo.IsActive && strings.TrimSpace(lo.TalentLoadoutCode) != "" {
				return strings.TrimSpace(lo.TalentLoadoutCode), nil
			}
		}
	}
	return "", fmt.Errorf("no active talent_loadout_code in Battle.net response")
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth.battle.net/token", strings.NewReader(form.Encode()))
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

