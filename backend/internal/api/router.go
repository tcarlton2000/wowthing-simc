package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/config"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/db"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/simc"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// Server wires HTTP routes, wowthing ingestion, SQLite persistence, and async SimulationCraft jobs.
type Server struct {
	cfg      config.Config
	store    *db.Store
	wtClient *wowthing.Client
	runner   *simc.Runner
	rules    upgrades.SeasonRules

	mu         sync.Mutex
	activeJobs map[string]context.CancelFunc
	wg         sync.WaitGroup
	simSem     chan struct{}

	healthMu        sync.Mutex
	healthCheckedAt time.Time
	cachedSimcVer   string
	cachedSimcErr   error
	cachedQEVer     string
	cachedQEErr     error
}

// NewServer creates an API server instance.
func NewServer(cfg config.Config, store *db.Store, wtClient *wowthing.Client, runner *simc.Runner, rules upgrades.SeasonRules) *Server {
	maxConc := cfg.MaxConcurrentSims
	if maxConc <= 0 {
		maxConc = 1
	}
	if maxConc > 4 {
		maxConc = 4
	}
	return &Server{
		cfg:        cfg,
		store:      store,
		wtClient:   wtClient,
		runner:     runner,
		rules:      rules,
		activeJobs: make(map[string]context.CancelFunc),
		simSem:     make(chan struct{}, maxConc),
	}
}

// Handler returns the root HTTP handler (API routes + optional SPA static serving + CORS for dev).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/upgrade-rules", s.handleGetUpgradeRules)
	mux.HandleFunc("POST /api/wowthing/user", s.handleFetchUser)
	mux.HandleFunc("POST /api/character/prepare", s.handlePrepareCharacter)
	mux.HandleFunc("POST /api/sims", s.handleCreateSim)
	mux.HandleFunc("GET /api/sims", s.handleListSims)
	mux.HandleFunc("GET /api/sims/{id}", s.handleGetSim)
	mux.HandleFunc("POST /api/sims/{id}/cancel", s.handleCancelSim)

	if s.cfg.StaticDir != "" {
		mux.Handle("/", spaFileHandler(s.cfg.StaticDir))
	}

	return withCORS(mux)
}

// Shutdown cancels all running simulation jobs cleanly and waits for goroutines to finish teardown.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	for id, cancel := range s.activeJobs {
		cancel()
		delete(s.activeJobs, id)
	}
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		log.Printf("writeJSON marshal error: %v", err)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"INTERNAL_ERROR","message":"failed to encode response"}}`))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(encoded)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]apiError{
		"error": {Code: code, Message: msg},
	})
}

const healthProbeCacheTTL = 60 * time.Second

func (s *Server) probeEnginesCached(ctx context.Context) (simcVer string, simcErr error, qeVer string, qeErr error) {
	s.healthMu.Lock()
	defer s.healthMu.Unlock()

	if !s.healthCheckedAt.IsZero() && time.Since(s.healthCheckedAt) < healthProbeCacheTTL {
		return s.cachedSimcVer, s.cachedSimcErr, s.cachedQEVer, s.cachedQEErr
	}
	simcVer, simcErr = s.runner.CheckVersion(ctx)
	qeVer, qeErr = s.runner.CheckQEVersion(ctx)
	s.cachedSimcVer = simcVer
	s.cachedSimcErr = simcErr
	s.cachedQEVer = qeVer
	s.cachedQEErr = qeErr
	s.healthCheckedAt = time.Now()
	return simcVer, simcErr, qeVer, qeErr
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	dbErr := s.store.Ping(ctx)
	simcVersion, simcErr, qeVersion, qeErr := s.probeEnginesCached(ctx)

	status := "ok"
	httpCode := http.StatusOK
	if dbErr != nil || simcErr != nil {
		status = "degraded"
		if dbErr != nil {
			httpCode = http.StatusServiceUnavailable
		}
	}

	resp := map[string]any{
		"status":      status,
		"dbOk":        dbErr == nil,
		"simcOk":      simcErr == nil,
		"qeOk":        qeErr == nil,
		"armoryOk":    s.wtClient.HasBattleNet(),
		"simcVersion": simcVersion,
		"qeVersion":   qeVersion,
	}
	if dbErr != nil {
		resp["dbError"] = dbErr.Error()
	}
	if simcErr != nil {
		resp["simcError"] = simcErr.Error()
	}
	writeJSON(w, httpCode, resp)
}

func (s *Server) handleGetUpgradeRules(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.rules)
}

func (s *Server) handleFetchUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username      string `json:"username"`
		SessionCookie string `json:"sessionCookie"`
	}
	if !decodeJSONOrWriteError(w, r, &req, 1<<20) {
		return
	}

	// Never log req.SessionCookie.
	userResp, err := s.wtClient.FetchUser(r.Context(), req.Username, req.SessionCookie)
	if err != nil {
		switch {
		case errors.Is(err, wowthing.ErrInvalidUsername):
			writeError(w, http.StatusBadRequest, "INVALID_USERNAME", err.Error())
		case errors.Is(err, wowthing.ErrUserNotFound):
			writeError(w, http.StatusNotFound, "USER_NOT_FOUND", "WoWthing user was not found or profile is set to private. If private, provide your wowthing.org session cookie.")
		case errors.Is(err, wowthing.ErrAuthForbidden):
			writeError(w, http.StatusUnauthorized, "AUTH_FORBIDDEN", "WoWthing rejected private access. Verify your wowthing.org session cookie is current and belongs to this account.")
		case errors.Is(err, wowthing.ErrSchemaDrift):
			writeError(w, http.StatusBadGateway, "SCHEMA_MISMATCH", fmt.Sprintf("WoWthing response format did not match expected schema: %v", err))
		default:
			writeError(w, http.StatusBadGateway, "UPSTREAM_ERROR", fmt.Sprintf("Failed to load profile from wowthing.org: %v", err))
		}
		return
	}

	// Trim CompletedAchieves to only Warband crest-discount achievement IDs used by active season rules
	// instead of duplicating thousands of unrelated account achievements onto every character in JSON,
	// and infer account-wide Warband discounts across all loaded characters if achievements were unavailable.
	relevantAchieves := s.relevantWarbandAchieveIDs()
	accountAchieves := filterAchievements(userResp.CompletedAchieves, relevantAchieves)
	if len(userResp.Characters) > 0 {
		for _, track := range s.rules.Tracks {
			if len(track.WarbandAchieveIDs) == 0 {
				continue
			}
			alreadyUnlocked := false
			for _, achID := range track.WarbandAchieveIDs {
				if accountAchieves[achID] > 0 {
					alreadyUnlocked = true
					break
				}
			}
			if alreadyUnlocked {
				continue
			}
			for _, ch := range userResp.Characters {
				if upgrades.HasWarbandDiscount(ch, track, upgrades.ResolveSlotHighWater(ch)) {
					if accountAchieves == nil {
						accountAchieves = make(map[int]int64, len(s.rules.Tracks))
					}
					accountAchieves[track.WarbandAchieveIDs[0]] = 1
					break
				}
			}
		}
	}
	userResp.CompletedAchieves = accountAchieves
	for i := range userResp.Characters {
		userResp.Characters[i].CompletedAchieves = accountAchieves
		upgrades.NormalizeCharacterItemLevels(&userResp.Characters[i], s.rules)
	}

	writeJSON(w, http.StatusOK, userResp)
}

func (s *Server) relevantWarbandAchieveIDs() map[int]bool {
	var relevant map[int]bool
	for _, track := range s.rules.Tracks {
		for _, achID := range track.WarbandAchieveIDs {
			if achID > 0 {
				if relevant == nil {
					relevant = make(map[int]bool)
				}
				relevant[achID] = true
			}
		}
	}
	return relevant
}

func filterAchievements(in map[int]int64, keep map[int]bool) map[int]int64 {
	if len(in) == 0 || len(keep) == 0 {
		return nil
	}
	var out map[int]int64
	for id := range keep {
		if ts, ok := in[id]; ok && ts > 0 {
			if out == nil {
				out = make(map[int]int64, len(keep))
			}
			out[id] = ts
		}
	}
	return out
}

func (s *Server) handlePrepareCharacter(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Character      wowthing.CharacterProfile `json:"character"`
		SelectedSpecID int                       `json:"selectedSpecId,omitempty"`
	}
	if !decodeJSONOrWriteError(w, r, &req, 4<<20) {
		return
	}
	if err := validateCharacterRequest(req.Character); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_CHARACTER", err.Error())
		return
	}

	char := req.Character
	char.Warnings = nil
	upgrades.NormalizeCharacterItemLevels(&char, s.rules)

	// Populate AvailableSpecs from Blizzard WoW Armory if configured and not already loaded from battlenet.
	hasArmorySpecs := false
	for _, sp := range char.AvailableSpecs {
		if sp.Source == "battlenet" {
			hasArmorySpecs = true
			break
		}
	}
	if s.wtClient.HasBattleNet() && !hasArmorySpecs {
		if activeID, armorySpecs, err := s.wtClient.FetchArmorySpecializations(r.Context(), &char); err == nil && len(armorySpecs) > 0 {
			// Preserve raw wowthing TalentNodes per spec as fallback in case any spec's hash is pre-patch.
			nodesBySpec := make(map[int][]wowthing.TalentNode, len(char.AvailableSpecs))
			for _, old := range char.AvailableSpecs {
				if len(old.TalentNodes) > 0 {
					nodesBySpec[old.SpecID] = old.TalentNodes
				}
			}
			for i := range armorySpecs {
				if len(armorySpecs[i].TalentNodes) == 0 {
					armorySpecs[i].TalentNodes = nodesBySpec[armorySpecs[i].SpecID]
				}
			}
			char.AvailableSpecs = armorySpecs
			// If caller didn't override spec, sync to Armory's live active spec!
			if req.SelectedSpecID == 0 && activeID > 0 {
				req.SelectedSpecID = activeID
			}
		} else if err != nil {
			char.Warnings = append(char.Warnings, fmt.Sprintf("Could not fetch specializations from WoW Armory (%v); using wowthing.org specs.", err))
		}
	}

	// Apply requested (or Armory-synced) spec build onto the character profile.
	if req.SelectedSpecID > 0 {
		for _, sp := range char.AvailableSpecs {
			if sp.SpecID == req.SelectedSpecID {
				char.ActiveSpecID = sp.SpecID
				if sp.SpecName != "" {
					char.SpecName = sp.SpecName
				}
				if sp.SpecSlug != "" {
					char.SpecSlug = sp.SpecSlug
				}
				if sp.Role != "" {
					char.Role = sp.Role
				}
				char.TalentLoadoutCode = sp.LoadoutCode
				char.TalentSource = sp.Source
				char.TalentNodes = sp.TalentNodes
				char.FallbackClassTalents = ""
				char.FallbackSpecTalents = ""
				char.FallbackHeroTalents = ""
				break
			}
		}
	}

	s.ensureValidTalents(r.Context(), &char)

	if stale, maxStale := upgrades.HasStalePreSquishHighWater(char); stale {
		char.Warnings = append(char.Warnings,
			fmt.Sprintf("wowthing.org reported pre-squish slot high-water marks (up to ilvl %d from a previous expansion). Ignoring stale high-water marks and inferring 0-crest gold-only upgrade limits from your current Midnight gear instead.", maxStale))
	}

	slotHW := upgrades.ResolveSlotHighWater(char)
	warbandDiscounts := make(map[int]bool, len(s.rules.Tracks))
	for _, track := range s.rules.Tracks {
		warbandDiscounts[track.TrackID] = upgrades.HasWarbandDiscount(char, track, slotHW)
	}

	rawSimc := simc.GenerateRawRaidbotsSimc(char)

	writeJSON(w, http.StatusOK, map[string]any{
		"character":                char,
		"rawSimc":                  rawSimc,
		"slotHighWater":            slotHW,
		"warbandDiscounts":         warbandDiscounts,
		"availableCatalystCharges": upgrades.AvailableCatalystCharges(char, s.rules),
	})
}

func (s *Server) handleCreateSim(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Character           wowthing.CharacterProfile      `json:"character"`
		Mode                upgrades.Mode                  `json:"mode"`
		Settings            simc.SimSettings               `json:"settings"`
		Catalyst            upgrades.CatalystOptions       `json:"catalyst"`
		TierAppearance      upgrades.TierAppearanceOptions `json:"tierAppearance"`
		BagFodder           upgrades.BagFodderOptions      `json:"bagFodder"`
		ExcludedInstanceIDs []string                       `json:"excludedInstanceIds"`
		PinnedBySlot        map[int]string                 `json:"pinnedBySlot"`
		MaxCombinations     int                            `json:"maxCombinations"`
	}
	if !decodeJSONOrWriteError(w, r, &req, 4<<20) {
		return
	}
	if err := validateCharacterRequest(req.Character); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_CHARACTER", err.Error())
		return
	}
	if len(req.Character.EquippedItems) == 0 {
		writeError(w, http.StatusBadRequest, "NO_EQUIPPED_GEAR", "character has no equipped items to simulate")
		return
	}
	upgrades.NormalizeCharacterItemLevels(&req.Character, s.rules)

	switch req.Mode {
	case upgrades.ModeExisting, upgrades.ModeGoldOnly, upgrades.ModeAllCurrency:
	case "":
		req.Mode = upgrades.ModeExisting
	default:
		writeError(w, http.StatusBadRequest, "INVALID_MODE", "mode must be existing, gold-only, or all-currency")
		return
	}

	settings := req.Settings.Sanitize()
	if settings.Engine == "qe-live" && !simc.IsHealerSpec(req.Character.ActiveSpecID) {
		writeError(w, http.StatusBadRequest, "UNSUPPORTED_ENGINE",
			"QE Live healing optimization is only available for healing specializations.")
		return
	}
	if settings.Engine != "qe-live" && strings.EqualFold(req.Character.Role, "tank") && settings.FightStyle == "DungeonSlice" {
		writeError(w, http.StatusBadRequest, "UNSUPPORTED_FIGHT_STYLE",
			"SimulationCraft does not support DungeonSlice for Tank specs (causes inaccurate results or simc crashes). Choose Patchwerk, HecticAddCleave, or CleaveAdd instead.")
		return
	}
	if settings.Engine != "qe-live" && req.Character.ClassID == 12 && settings.FightStyle == "DungeonSlice" && !settings.EnableDungeonSlice {
		writeError(w, http.StatusBadRequest, "UNSUPPORTED_FIGHT_STYLE",
			"SimulationCraft disables DungeonSlice by default for Demon Hunter because the DH APL is not tuned for it. Switch to HecticAddCleave or Patchwerk, or enable Force DungeonSlice (enable_dungeon_slice=1).")
		return
	}
	settingsBytes, _ := json.Marshal(settings)

	maxCombos := req.MaxCombinations
	if maxCombos <= 0 || maxCombos > s.cfg.MaxCombinations {
		maxCombos = s.cfg.MaxCombinations
	}

	excluded := make(map[string]bool, len(req.ExcludedInstanceIDs))
	for _, id := range req.ExcludedInstanceIDs {
		excluded[id] = true
	}

	jobID := uuid.NewString()
	job := db.SimJob{
		ID:            jobID,
		CharacterName: req.Character.Name,
		RealmSlug:     req.Character.RealmSlug,
		Region:        req.Character.Region,
		SpecName:      req.Character.SpecName,
		UpgradeMode:   string(req.Mode),
		Status:        db.JobStatusQueued,
		Stage:         "queued",
		ProgressPct:   0,
		SettingsJSON:  string(settingsBytes),
	}

	if err := s.store.CreateJob(r.Context(), job); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", fmt.Sprintf("failed to create simulation job: %v", err))
		return
	}

	jobCtx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.activeJobs[jobID] = cancel
	s.mu.Unlock()

	catalystOpts := req.Catalyst.Sanitize()
	tierAppOpts := req.TierAppearance.Sanitize()
	bagFodderOpts := req.BagFodder.Sanitize()

	s.wg.Add(1)
	go s.executeSimJob(jobCtx, jobID, req.Character, settings, simc.OptimizeOptions{
		Mode:                req.Mode,
		MaxCombinations:     maxCombos,
		ExcludedInstanceIDs: excluded,
		PinnedBySlot:        req.PinnedBySlot,
		Catalyst:            catalystOpts,
		TierAppearance:      tierAppOpts,
		BagFodder:           bagFodderOpts,
	})

	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) executeSimJob(
	ctx context.Context,
	jobID string,
	char wowthing.CharacterProfile,
	settings simc.SimSettings,
	opts simc.OptimizeOptions,
) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		if cancel, ok := s.activeJobs[jobID]; ok {
			cancel()
			delete(s.activeJobs, jobID)
		}
		s.mu.Unlock()
	}()

	bgCtx := context.Background()
	// Wait for an execution slot while keeping job status as "queued" and respecting cancellation.
	select {
	case s.simSem <- struct{}{}:
		defer func() { <-s.simSem }()
	case <-ctx.Done():
		_ = s.store.FailJob(bgCtx, jobID, db.JobStatusCancelled, "cancelled by user")
		return
	}

	if ctx.Err() != nil {
		_ = s.store.FailJob(bgCtx, jobID, db.JobStatusCancelled, "cancelled by user")
		return
	}
	_ = s.store.UpdateJobProgress(bgCtx, jobID, db.JobStatusRunning, "preparing character", 2, 0)

	// Ensure talents are resolved and compatible with bundled SimulationCraft before running.
	s.ensureValidTalents(ctx, &char)
	if errors.Is(ctx.Err(), context.Canceled) {
		_ = s.store.FailJob(bgCtx, jobID, db.JobStatusCancelled, "cancelled by user")
		return
	}

	// Cross-check the latest completed simulation for every other spec of this character so Bag Cleanup
	// never flags items used by another spec's winning or top-10 loadouts.
	if otherJobs, err := s.store.LatestCompletedJobsByOtherSpecs(ctx, char.Name, char.RealmSlug, char.Region, char.SpecName); err == nil && len(otherJobs) > 0 {
		otherResults := make(map[string]simc.OptimizationResult, len(otherJobs))
		for _, oj := range otherJobs {
			var parsed simc.OptimizationResult
			if err := json.Unmarshal([]byte(oj.ResultJSON), &parsed); err == nil {
				otherResults[oj.SpecName] = parsed
			}
		}
		opts.CrossSpec = simc.ExtractCrossSpecProtection(otherResults)
	}

	res, err := s.runner.RunOptimization(ctx, char, s.rules, settings, opts, func(stage string, pct, totalCombos int) {
		if ctx.Err() != nil {
			return
		}
		_ = s.store.UpdateJobProgress(bgCtx, jobID, db.JobStatusRunning, stage, pct, totalCombos)
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			_ = s.store.FailJob(bgCtx, jobID, db.JobStatusCancelled, "cancelled by user")
			return
		}
		log.Printf("sim job %s failed: %v", jobID, err)
		_ = s.store.FailJob(bgCtx, jobID, db.JobStatusFailed, err.Error())
		return
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		_ = s.store.FailJob(bgCtx, jobID, db.JobStatusCancelled, "cancelled by user")
		return
	}

	encoded, err := json.Marshal(res)
	if err != nil {
		_ = s.store.FailJob(bgCtx, jobID, db.JobStatusFailed, fmt.Sprintf("serialize result: %v", err))
		return
	}
	if err := s.store.CompleteJob(bgCtx, jobID, string(encoded), res.TotalCombinations); err != nil {
		log.Printf("complete sim job %s db error: %v", jobID, err)
	}
}

func (s *Server) handleListSims(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page := 1
	if rawPage := strings.TrimSpace(q.Get("page")); rawPage != "" {
		if parsed, err := strconv.Atoi(rawPage); err == nil && parsed > 0 {
			page = parsed
		}
	}
	pageSize := 10
	rawSize := strings.TrimSpace(q.Get("pageSize"))
	if rawSize == "" {
		rawSize = strings.TrimSpace(q.Get("limit"))
	}
	if rawSize != "" {
		if parsed, err := strconv.Atoi(rawSize); err == nil && parsed > 0 {
			pageSize = parsed
		}
	}
	if pageSize > 100 {
		pageSize = 100
	}

	offset := (page - 1) * pageSize
	jobs, total, err := s.store.ListJobsPage(r.Context(), pageSize, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}

	totalPages := 1
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
		if page > totalPages {
			page = totalPages
			offset = (page - 1) * pageSize
			jobs, total, err = s.store.ListJobsPage(r.Context(), pageSize, offset)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
				return
			}
			totalPages = (total + pageSize - 1) / pageSize
		}
	}

	if jobs == nil {
		jobs = []db.SimJob{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs":       jobs,
		"total":      total,
		"page":       page,
		"pageSize":   pageSize,
		"totalPages": totalPages,
	})
}

func (s *Server) handleGetSim(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := s.store.GetJob(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if job == nil {
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", "simulation job not found")
		return
	}

	jobResp := *job
	resp := map[string]any{"job": &jobResp}
	if job.ResultJSON != "" {
		var parsed simc.OptimizationResult
		if json.Unmarshal([]byte(job.ResultJSON), &parsed) == nil {
			resp["result"] = parsed
			// Omit redundant raw resultJson string when parsed result is already attached.
			jobResp.ResultJSON = ""
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCancelSim(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := s.store.GetJob(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if job == nil {
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", "simulation job not found")
		return
	}

	s.mu.Lock()
	cancel, active := s.activeJobs[id]
	s.mu.Unlock()

	if active {
		cancel()
		_ = s.store.FailJob(r.Context(), id, db.JobStatusCancelled, "cancelled by user")
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "cancelled": active})
}

func (s *Server) ensureValidTalents(ctx context.Context, char *wowthing.CharacterProfile) {
	if char == nil {
		return
	}
	if char.FallbackClassTalents != "" || char.FallbackSpecTalents != "" || char.FallbackHeroTalents != "" {
		return
	}

	// Step 0 (Preferred): When Blizzard WoW Armory API credentials are configured and we don't already
	// have an Armory loadout loaded for this spec, try fetching live talents directly from WoW Armory.
	if s.wtClient.HasBattleNet() && char.TalentSource != "battlenet" {
		armoryChar := *char
		if err := s.wtClient.FetchArmoryTalents(ctx, &armoryChar); err == nil && armoryChar.TalentLoadoutCode != "" {
			if valErr := s.runner.ValidateTalentHash(ctx, armoryChar); valErr == nil {
				char.TalentLoadoutCode = armoryChar.TalentLoadoutCode
				char.TalentSource = "battlenet"
				return
			} else {
				char.Warnings = append(char.Warnings,
					fmt.Sprintf("Live WoW Armory talent hash was rejected by SimulationCraft (%v); checking fallback sources.", valErr))
			}
		} else if err != nil {
			char.Warnings = append(char.Warnings,
				fmt.Sprintf("Could not fetch talents from WoW Armory (%v); falling back to wowthing.org.", err))
		}
	}

	// Step 1: If missing altogether, fetch from Raider.IO / Battle.net.
	if char.TalentLoadoutCode == "" {
		if err := s.wtClient.ResolveMissingTalents(ctx, char); err != nil {
			char.Warnings = append(char.Warnings, fmt.Sprintf("Talent loadout missing in wowthing.org and automatic fallback failed: %v", err))
		}
	}

	// Step 2: Validate talent loadout hash against bundled SimulationCraft.
	if char.TalentLoadoutCode == "" {
		return
	}
	valErr := s.runner.ValidateTalentHash(ctx, *char)
	if valErr == nil {
		return
	}

	origCode := char.TalentLoadoutCode
	origSource := char.TalentSource

	// Step 2a: If hash came from wowthing.org and failed (stale pre-patch hash), try refreshing via Raider.IO / Battle.net.
	if origSource == "wowthing" || origSource == "" {
		refreshed := *char
		if err := s.wtClient.FetchExternalTalents(ctx, &refreshed); err == nil &&
			refreshed.TalentLoadoutCode != "" &&
			refreshed.TalentLoadoutCode != origCode {
			if s.runner.ValidateTalentHash(ctx, refreshed) == nil {
				char.TalentLoadoutCode = refreshed.TalentLoadoutCode
				char.TalentSource = refreshed.TalentSource
				char.Warnings = append(char.Warnings,
					fmt.Sprintf("Talent hash from wowthing.org was outdated for the current SimulationCraft patch; refreshed active talents from %s.", refreshed.TalentSource))
				return
			}
		}
	}

	// Step 2b: Reconstruct class_talents/spec_talents/hero_talents from raw wowthing TalentNodes against live simc talent definitions,
	// and validate the converted profile against bundled simc before accepting it!
	if len(char.TalentNodes) > 0 {
		clsT, specT, heroT, matched, skipped, convErr := s.runner.ConvertNodesToSimcTalents(
			ctx, char.ClassSlug, char.ActiveSpecID, char.TalentNodes,
		)
		if convErr == nil && matched > 0 {
			candidate := *char
			candidate.FallbackClassTalents = clsT
			candidate.FallbackSpecTalents = specT
			candidate.FallbackHeroTalents = heroT
			if s.runner.ValidateTalentHash(ctx, candidate) == nil {
				char.FallbackClassTalents = clsT
				char.FallbackSpecTalents = specT
				char.FallbackHeroTalents = heroT
				char.TalentSource = "wowthing-nodes"
				char.Warnings = append(char.Warnings,
					fmt.Sprintf("Talent hash in wowthing.org is from an earlier WoW patch (%v). Automatically converted %d selected talent nodes (%d removed/changed skipped) to current SimulationCraft format.", valErr, matched, skipped))
				return
			}
			// If incomplete Hero Talent tree rejected by simc (e.g. Found 9, expected 13), retry with class+spec talents only.
			candidate.FallbackHeroTalents = ""
			if (clsT != "" || specT != "") && s.runner.ValidateTalentHash(ctx, candidate) == nil {
				char.FallbackClassTalents = clsT
				char.FallbackSpecTalents = specT
				char.FallbackHeroTalents = ""
				char.TalentSource = "wowthing-nodes"
				char.Warnings = append(char.Warnings,
					fmt.Sprintf("Talent hash in wowthing.org is from an earlier WoW patch (%v). Converted %d class/spec talent nodes; omitted incomplete pre-patch Hero Talent tree so SimulationCraft runs cleanly. Log in and sync WoWthing for exact Hero Talents.", valErr, matched))
				return
			}
		}
	}

	// Step 2c: Last resort — omit stale hash so simc uses default spec talents instead of aborting with exit 81.
	char.TalentLoadoutCode = ""
	char.TalentSource = "default"
	char.Warnings = append(char.Warnings,
		fmt.Sprintf("Talent hash from wowthing.org is incompatible with current SimulationCraft (%v) and no raw talent nodes could be converted; falling back to SimulationCraft default spec talents. Log into the character in-game and re-sync WoWthing to update.", valErr))
}

var errUnsupportedMediaType = errors.New("Content-Type must be application/json")

func validateCharacterRequest(char wowthing.CharacterProfile) error {
	if _, err := wowthing.ValidateCharacterName(char.Name); err != nil {
		return fmt.Errorf("character name is invalid or missing")
	}
	if strings.TrimSpace(char.Region) != "" {
		if _, err := wowthing.ValidateRegion(char.Region); err != nil {
			return err
		}
	}
	if strings.TrimSpace(char.RealmSlug) != "" {
		if _, err := wowthing.ValidateRealmSlug(char.RealmSlug); err != nil {
			return err
		}
	}
	if strings.TrimSpace(char.ClassSlug) != "" && !simc.IsValidClassSlug(char.ClassSlug) {
		return fmt.Errorf("unsupported WoW class %q", char.ClassSlug)
	}
	if len(char.BagItems) > 300 {
		return fmt.Errorf("too many bag items (%d > 300)", len(char.BagItems))
	}
	return nil
}

func decodeJSONOrWriteError(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	err := decodeJSONBody(w, r, dst, maxBytes)
	if err == nil {
		return true
	}
	if errors.Is(err, errUnsupportedMediaType) {
		writeError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", err.Error())
		return false
	}
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		writeError(w, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body exceeds maximum allowed size")
		return false
	}
	writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	return false
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	defer r.Body.Close()
	ct := r.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/json" {
		return errUnsupportedMediaType
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("read request body: %w", err)
	}
	if len(body) == 0 {
		return fmt.Errorf("request body is empty")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func isAllowedLocalDevOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1"
}

func isSameOrigin(origin, reqHost string) bool {
	if reqHost == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return strings.EqualFold(u.Host, reqHost)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Security headers on every response.
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'")
		w.Header().Add("Vary", "Origin")

		origin := r.Header.Get("Origin")
		allowedDevOrigin := origin != "" && isAllowedLocalDevOrigin(origin)
		if allowedDevOrigin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// CSRF guard on mutating requests: reject cross-site browser requests even when bound to 127.0.0.1.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
				writeError(w, http.StatusForbidden, "CSRF_FORBIDDEN", "cross-site requests are not allowed")
				return
			}
			if origin != "" && !allowedDevOrigin && !isSameOrigin(origin, r.Host) {
				writeError(w, http.StatusForbidden, "ORIGIN_FORBIDDEN", "origin is not allowed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func spaFileHandler(staticDir string) http.Handler {
	fs := http.FileServer(http.Dir(staticDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if rel != "" && filepath.IsLocal(rel) {
			fullPath := filepath.Join(staticDir, filepath.FromSlash(rel))
			if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
				fs.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFile(w, r, filepath.Join(staticDir, "index.html"))
	})
}

