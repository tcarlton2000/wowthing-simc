package wowthing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/db"
)

var (
	ErrUserNotFound   = errors.New("wowthing user not found or profile is private")
	ErrAuthForbidden  = errors.New("wowthing private access forbidden; session cookie missing or expired")
	ErrUpstreamFailed = errors.New("wowthing upstream request failed")
)

var (
	hashFromURLRe     = regexp.MustCompile(`\.([0-9a-fA-F]{32})\.json`)
	modifiedFromURLRe = regexp.MustCompile(`/(?:public|private)-(\d+)\.json(?:$|\?)`)
)

const metadataCacheTTL = 6 * time.Hour

// Client fetches user data, achievements, and cached static/item metadata from wowthing.org.
type Client struct {
	baseURL        string
	httpClient     *http.Client
	store          *db.Store
	talentResolver *TalentResolver

	mu             sync.RWMutex
	staticMeta     *StaticMetadata
	staticLoadedAt time.Time
	itemMeta       *ItemMetadata
	itemLoadedAt   time.Time

	staticFetchMu sync.Mutex
	itemFetchMu   sync.Mutex
}

// NewClient constructs a wowthing.org client backed by SQLite metadata caching.
func NewClient(baseURL string, httpTimeout time.Duration, store *db.Store, talentResolver *TalentResolver) *Client {
	if httpTimeout <= 0 {
		httpTimeout = 30 * time.Second
	}
	httpClient := &http.Client{
		Timeout: httpTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
				return fmt.Errorf("unsupported redirect scheme %q", req.URL.Scheme)
			}
			// Preserve Cookie header only when staying on the exact same scheme + host (prevent HTTPS->HTTP downgrade).
			if len(via) > 0 && req.URL.Scheme == via[0].URL.Scheme && req.URL.Host == via[0].URL.Host {
				if c := via[0].Header.Get("Cookie"); c != "" {
					req.Header.Set("Cookie", c)
				}
			}
			return nil
		},
	}
	return &Client{
		baseURL:        strings.TrimRight(baseURL, "/"),
		httpClient:     httpClient,
		store:          store,
		talentResolver: talentResolver,
	}
}

// FetchUser loads a wowthing.org user's characters.
// If sessionCookie is non-empty, requests /api/user/{username}/private-0.json; otherwise /public-0.json.
// Never logs or returns sessionCookie in errors.
func (c *Client) FetchUser(ctx context.Context, usernameInput, sessionCookie string) (*UserCharactersResponse, error) {
	username, err := ParseUsername(usernameInput)
	if err != nil {
		return nil, err
	}

	staticMeta, err := c.GetStaticMetadata(ctx)
	if err != nil {
		return nil, fmt.Errorf("load wowthing static metadata: %w", err)
	}
	itemMeta, err := c.GetItemMetadata(ctx)
	if err != nil {
		return nil, fmt.Errorf("load wowthing item metadata: %w", err)
	}

	access := "public"
	cookieHeader := normalizeCookieHeader(sessionCookie)
	if cookieHeader != "" {
		access = "private"
	}

	userURL := fmt.Sprintf("%s/api/user/%s/%s-0.json", c.baseURL, username, access)
	rawUser, statusCode, finalURL, err := c.doGet(ctx, userURL, cookieHeader)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstreamFailed, err)
	}

	switch statusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, fmt.Errorf("%w (%s)", ErrUserNotFound, username)
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, ErrAuthForbidden
	default:
		return nil, fmt.Errorf("%w: HTTP %d from user endpoint", ErrUpstreamFailed, statusCode)
	}

	// Best-effort achievements fetch for Warband 50% crest discount detection.
	var achievements map[int]int64
	achURL := fmt.Sprintf("%s/api/user/%s/achievements-0.json", c.baseURL, username)
	if rawAch, achStatus, _, achErr := c.doGet(ctx, achURL, cookieHeader); achErr == nil && achStatus == http.StatusOK {
		if parsedAch, parseErr := ParseUserAchievements(rawAch); parseErr == nil {
			achievements = parsedAch
		}
	}

	parsed, err := ParseUserData(rawUser, username, staticMeta, itemMeta, achievements)
	if err != nil {
		return nil, err
	}
	if m := modifiedFromURLRe.FindStringSubmatch(finalURL); len(m) == 2 {
		if mod, parseErr := strconv.ParseInt(m[1], 10, 64); parseErr == nil && mod > 0 {
			parsed.LastModified = mod
		}
	}

	return parsed, nil
}

// HasBattleNet returns true when Blizzard WoW Armory API credentials are configured.
func (c *Client) HasBattleNet() bool {
	return c != nil && c.talentResolver != nil && c.talentResolver.HasBattleNet()
}

// FetchArmorySpecializations fetches all specs and Hero Talent tree names from Blizzard WoW Armory API.
func (c *Client) FetchArmorySpecializations(ctx context.Context, char *CharacterProfile) (int, []SpecBuild, error) {
	if char == nil {
		return 0, nil, fmt.Errorf("character is nil")
	}
	if !c.HasBattleNet() {
		return 0, nil, fmt.Errorf("Battle.net Armory credentials are not configured")
	}
	return c.talentResolver.FetchBattleNetSpecs(ctx, char.Region, char.RealmSlug, char.Name)
}

// FetchArmoryTalents fetches the character's live talent loadout directly from Blizzard WoW Armory API.
func (c *Client) FetchArmoryTalents(ctx context.Context, char *CharacterProfile) error {
	if char == nil {
		return fmt.Errorf("character is nil")
	}
	if !c.HasBattleNet() {
		return fmt.Errorf("Battle.net Armory credentials are not configured")
	}
	code, err := c.talentResolver.ResolveBattleNet(ctx, char.Region, char.RealmSlug, char.Name)
	if err != nil {
		return err
	}
	char.TalentLoadoutCode = code
	char.TalentSource = "battlenet"
	return nil
}

// ResolveMissingTalents fills a character's TalentLoadoutCode via Armory / Raider.IO if missing.
func (c *Client) ResolveMissingTalents(ctx context.Context, char *CharacterProfile) error {
	if char == nil || char.TalentLoadoutCode != "" {
		return nil
	}
	return c.FetchExternalTalents(ctx, char)
}

// FetchExternalTalents queries Raider.IO / Battle.net for a fresh talent loadout string regardless of existing value.
func (c *Client) FetchExternalTalents(ctx context.Context, char *CharacterProfile) error {
	if char == nil {
		return fmt.Errorf("character is nil")
	}
	if c.talentResolver == nil {
		return fmt.Errorf("no talent fallback resolver configured")
	}
	code, source, err := c.talentResolver.Resolve(ctx, char.Region, char.RealmSlug, char.Name)
	if err != nil {
		return err
	}
	char.TalentLoadoutCode = code
	char.TalentSource = source
	return nil
}

// GetStaticMetadata returns cached static-enUS metadata, refreshing after TTL when hash changes.
func (c *Client) GetStaticMetadata(ctx context.Context) (*StaticMetadata, error) {
	c.mu.RLock()
	if c.staticMeta != nil && time.Since(c.staticLoadedAt) < metadataCacheTTL {
		m := c.staticMeta
		c.mu.RUnlock()
		return m, nil
	}
	c.mu.RUnlock()

	c.staticFetchMu.Lock()
	defer c.staticFetchMu.Unlock()

	// Double-check after acquiring fetch mutex so concurrent callers share a single download/parse.
	c.mu.RLock()
	if c.staticMeta != nil && time.Since(c.staticLoadedAt) < metadataCacheTTL {
		m := c.staticMeta
		c.mu.RUnlock()
		return m, nil
	}
	c.mu.RUnlock()

	raw, hash, err := c.fetchCachedBlob(ctx, "static-enUS", "static")
	if err != nil {
		return nil, err
	}
	parsed, err := ParseStaticMetadata(raw, hash)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.staticMeta = parsed
	c.staticLoadedAt = time.Now()
	c.mu.Unlock()
	return parsed, nil
}

// GetItemMetadata returns cached item-enUS metadata, refreshing after TTL when hash changes.
func (c *Client) GetItemMetadata(ctx context.Context) (*ItemMetadata, error) {
	c.mu.RLock()
	if c.itemMeta != nil && time.Since(c.itemLoadedAt) < metadataCacheTTL {
		m := c.itemMeta
		c.mu.RUnlock()
		return m, nil
	}
	c.mu.RUnlock()

	c.itemFetchMu.Lock()
	defer c.itemFetchMu.Unlock()

	c.mu.RLock()
	if c.itemMeta != nil && time.Since(c.itemLoadedAt) < metadataCacheTTL {
		m := c.itemMeta
		c.mu.RUnlock()
		return m, nil
	}
	c.mu.RUnlock()

	raw, hash, err := c.fetchCachedBlob(ctx, "item-enUS", "item")
	if err != nil {
		return nil, err
	}
	parsed, err := ParseItemMetadata(raw, hash)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.itemMeta = parsed
	c.itemLoadedAt = time.Now()
	c.mu.Unlock()
	return parsed, nil
}

func (c *Client) fetchCachedBlob(ctx context.Context, cacheKey, apiType string) ([]byte, string, error) {
	var cached *db.CachedMetadata
	if c.store != nil {
		if m, err := c.store.GetMetadata(ctx, cacheKey); err == nil && m != nil {
			cached = m
			// Reuse cached blob within 6 hours without hitting wowthing.org.
			if time.Since(m.UpdatedAt) < 6*time.Hour {
				return m.Payload, m.Hash, nil
			}
		}
	}

	probeHash := "00000000000000000000000000000000"
	if cached != nil && len(cached.Hash) == 32 {
		probeHash = cached.Hash
	}

	// Probe with HEAD (no redirect) first to check if hash is still current when we have a cache.
	probeURL := fmt.Sprintf("%s/api/%s-enUS.%s.json", c.baseURL, apiType, probeHash)
	if cached != nil {
		noRedirectClient := &http.Client{
			Timeout: c.httpClient.Timeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, probeURL, nil)
		if err == nil {
			req.Header.Set("User-Agent", "wowthing-simc/1.0")
			if resp, err := noRedirectClient.Do(req); err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					_ = c.store.PutMetadata(ctx, cacheKey, cached.Hash, cached.Payload)
					return cached.Payload, cached.Hash, nil
				}
			}
		}
	}

	raw, status, finalURL, err := c.doGet(ctx, probeURL, "")
	if err != nil || status != http.StatusOK {
		// Fall back to stale cache if upstream is temporarily unreachable.
		if cached != nil {
			return cached.Payload, cached.Hash, nil
		}
		if err != nil {
			return nil, "", err
		}
		return nil, "", fmt.Errorf("HTTP %d fetching %s metadata", status, apiType)
	}

	resolvedHash := probeHash
	if m := hashFromURLRe.FindStringSubmatch(finalURL); len(m) == 2 {
		resolvedHash = m[1]
	}

	if c.store != nil {
		_ = c.store.PutMetadata(ctx, cacheKey, resolvedHash, raw)
	}
	return raw, resolvedHash, nil
}

func (c *Client) doGet(ctx context.Context, targetURL, cookieHeader string) ([]byte, int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, 0, "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "wowthing-simc/1.0")
	if cookieHeader != "" {
		req.Header.Set("Cookie", cookieHeader)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, "", err
	}
	defer resp.Body.Close()

	// Cap response size at 128 MiB to guard memory on large wowthing item JSON payloads.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return nil, resp.StatusCode, resp.Request.URL.String(), err
	}
	return body, resp.StatusCode, resp.Request.URL.String(), nil
}

func normalizeCookieHeader(raw string) string {
	var cleaned strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || r == 0x7f {
			continue
		}
		cleaned.WriteRune(r)
	}
	trimmed := strings.TrimSpace(cleaned.String())
	if trimmed == "" {
		return ""
	}
	// Strip accidental "Cookie:" prefix if user pasted full header.
	if strings.HasPrefix(strings.ToLower(trimmed), "cookie:") {
		trimmed = strings.TrimSpace(trimmed[len("cookie:"):])
	}
	// If user pasted just the raw value of .AspNetCore.Identity.Application without the key, wrap it.
	if !strings.Contains(trimmed, "=") {
		return ".AspNetCore.Identity.Application=" + trimmed
	}
	return trimmed
}

