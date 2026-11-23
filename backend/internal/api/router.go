package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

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
}

// NewServer creates an API server instance.
func NewServer(cfg config.Config, store *db.Store, wtClient *wowthing.Client, runner *simc.Runner, rules upgrades.SeasonRules) *Server {
	return &Server{
		cfg:        cfg,
		store:      store,
		wtClient:   wtClient,
		runner:     runner,
		rules:      rules,
		activeJobs: make(map[string]context.CancelFunc),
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

// Shutdown cancels all running simulation jobs cleanly.
func (s *Server) Shutdown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, cancel := range s.activeJobs {
		cancel()
		delete(s.activeJobs, id)
	}
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]apiError{
		"error": {Code: code, Message: msg},
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	dbErr := s.store.Ping(ctx)
	simcVersion, simcErr := s.runner.CheckVersion(ctx)
	qeVersion, qeErr := s.runner.CheckQEVersion(ctx)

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
	if err := decodeJSONBody(r, &req, 1<<20); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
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

	writeJSON(w, http.StatusOK, userResp)
}

func (s *Server) handlePrepareCharacter(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Character      wowthing.CharacterProfile `json:"character"`
		SelectedSpecID int                       `json:"selectedSpecId,omitempty"`
	}
	if err := decodeJSONBody(r, &req, 4<<20); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if strings.TrimSpace(req.Character.Name) == "" {
		writeError(w, http.StatusBadRequest, "INVALID_CHARACTER", "character name is required")
		return
	}

	char := req.Character
	char.Warnings = nil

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
		Character           wowthing.CharacterProfile `json:"character"`
		Mode                upgrades.Mode             `json:"mode"`
		Settings            simc.SimSettings          `json:"settings"`
		Catalyst            upgrades.CatalystOptions  `json:"catalyst"`
		ExcludedInstanceIDs []string                  `json:"excludedInstanceIds"`
		PinnedBySlot        map[int]string            `json:"pinnedBySlot"`
		MaxCombinations     int                       `json:"maxCombinations"`
	}
	if err := decodeJSONBody(r, &req, 4<<20); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if strings.TrimSpace(req.Character.Name) == "" {
		writeError(w, http.StatusBadRequest, "INVALID_CHARACTER", "character name is required")
		return
	}
	if len(req.Character.EquippedItems) == 0 {
		writeError(w, http.StatusBadRequest, "NO_EQUIPPED_GEAR", "character has no equipped items to simulate")
		return
	}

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

	go s.executeSimJob(jobCtx, jobID, req.Character, settings, simc.OptimizeOptions{
		Mode:                req.Mode,
		MaxCombinations:     maxCombos,
		ExcludedInstanceIDs: excluded,
		PinnedBySlot:        req.PinnedBySlot,
		Catalyst:            catalystOpts,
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
	defer func() {
		s.mu.Lock()
		if cancel, ok := s.activeJobs[jobID]; ok {
			cancel()
			delete(s.activeJobs, jobID)
		}
		s.mu.Unlock()
	}()

	bgCtx := context.Background()
	_ = s.store.UpdateJobProgress(bgCtx, jobID, db.JobStatusRunning, "preparing character", 2, 0)

	// Ensure talents are resolved and compatible with bundled SimulationCraft before running.
	s.ensureValidTalents(ctx, &char)

	res, err := s.runner.RunOptimization(ctx, char, s.rules, settings, opts, func(stage string, pct, totalCombos int) {
		_ = s.store.UpdateJobProgress(bgCtx, jobID, db.JobStatusRunning, stage, pct, totalCombos)
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			_ = s.store.FailJob(bgCtx, jobID, db.JobStatusCancelled, "cancelled by user")
			return
		}
		log.Printf("sim job %s failed: %v", jobID, err)
		_ = s.store.FailJob(bgCtx, jobID, db.JobStatusFailed, err.Error())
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
	jobs, err := s.store.ListJobs(r.Context(), 25)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if jobs == nil {
		jobs = []db.SimJob{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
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

	resp := map[string]any{"job": job}
	if job.ResultJSON != "" {
		var parsed simc.OptimizationResult
		if json.Unmarshal([]byte(job.ResultJSON), &parsed) == nil {
			resp["result"] = parsed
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

func decodeJSONBody(r *http.Request, dst any, maxBytes int64) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBytes))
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

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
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
		cleanPath := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		fullPath := filepath.Join(staticDir, cleanPath)
		if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(staticDir, "index.html"))
	})
}

