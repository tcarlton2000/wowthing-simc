package simc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// Runner executes the bundled SimulationCraft binary (DPS/Tank) and optional QE Live Node.js runner (Healing)
// safely in isolated temp directories.
type Runner struct {
	SimcBin        string
	NodeBin        string
	QERunnerScript string
	Threads        int
	Timeout        time.Duration
}

// ProgressCallback receives stage and percentage updates during multi-stage optimization.
type ProgressCallback func(stage string, pct int, totalCombos int)

// GearSwap highlights a slot where the winning loadout differs from currently equipped gear.
type GearSwap struct {
	SlotName          string `json:"slotName"`
	FromItemID        int    `json:"fromItemId,omitempty"`
	FromItemName      string `json:"fromItemName,omitempty"`
	FromItemLevel     int    `json:"fromItemLevel,omitempty"`
	ToItemID          int    `json:"toItemId"`
	ToItemName        string `json:"toItemName"`
	ToItemLevel       int    `json:"toItemLevel"`
	UpgradedFromIlvl  int    `json:"upgradedFromIlvl,omitempty"`
	IsItemSwap        bool   `json:"isItemSwap"`
	IsUpgraded        bool   `json:"isUpgraded"`
	IsCatalyzed       bool   `json:"isCatalyzed,omitempty"`
	CatalyzedFromName string `json:"catalyzedFromName,omitempty"`
}

// RankedLoadout represents one simulated candidate's result.
type RankedLoadout struct {
	CandidateID    string                  `json:"candidateId"`
	MeanDPS        float64                 `json:"meanDps"`
	DPSDelta       float64                 `json:"dpsDelta"`
	DPSDeltaPct    float64                 `json:"dpsDeltaPct"`
	Swaps          []GearSwap              `json:"swaps"`
	Budget         upgrades.BudgetSummary  `json:"budget"`
	WinningSimc    string                  `json:"winningSimc,omitempty"`
}

// OptimizationResult is the final output stored in SQLite and displayed in the webapp.
type OptimizationResult struct {
	Engine            string          `json:"engine,omitempty"`      // "simc" or "qe-live"
	Metric            string          `json:"metric,omitempty"`      // "dps" or "hps"
	ModelName         string          `json:"modelName,omitempty"`   // e.g. "Mistweaver Monk (Conduit of the Celestials)"
	ContentType       string          `json:"contentType,omitempty"` // "Raid" or "Dungeon"
	BaselineDPS       float64         `json:"baselineDps"`
	Winning           RankedLoadout   `json:"winning"`
	TopCandidates     []RankedLoadout `json:"topCandidates"`
	TotalCombinations int             `json:"totalCombinations"`
	RawSearchSpace    int             `json:"rawSearchSpace"`
	Pruned            bool            `json:"pruned"`
	PruneExplanation            string           `json:"pruneExplanation,omitempty"`
	Warnings                    []string         `json:"warnings,omitempty"`
	BagCleanup                  []BagCleanupItem `json:"bagCleanup,omitempty"`
	BagCleanupCrossCheckedSpecs []string         `json:"bagCleanupCrossCheckedSpecs,omitempty"`
	DurationMs                  int64            `json:"durationMs"`
}

// CheckVersion verifies that the simc binary is executable and returns its version string.
func (r *Runner) CheckVersion(ctx context.Context) (string, error) {
	binPath, err := exec.LookPath(r.SimcBin)
	if err != nil {
		return "", fmt.Errorf("simc binary %q not found on PATH: %w", r.SimcBin, err)
	}

	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, binPath, "display_build=1")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	firstLine := text
	if idx := strings.IndexByte(text, '\n'); idx >= 0 {
		firstLine = strings.TrimSpace(text[:idx])
	}
	// Note: simc with display_build=1 may exit 0 or 1 while still printing its build banner.
	if firstLine != "" && strings.Contains(strings.ToLower(firstLine), "simulationcraft") {
		return firstLine, nil
	}
	if err != nil {
		return "", fmt.Errorf("simc probe failed: %w (%s)", err, firstLine)
	}
	return firstLine, nil
}

// RunOptimization executes legal loadout enumeration + single- or multi-stage SimulationCraft screening.
func (r *Runner) RunOptimization(
	ctx context.Context,
	char wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	settings SimSettings,
	opts OptimizeOptions,
	onProgress ProgressCallback,
) (*OptimizationResult, error) {
	start := time.Now()
	notify := func(stage string, pct, total int) {
		if onProgress != nil {
			onProgress(stage, pct, total)
		}
	}

	s := settings.Sanitize()
	if s.Engine == "qe-live" || (s.Engine == "" && strings.EqualFold(char.Role, "heal") && IsHealerSpec(char.ActiveSpecID) && r.QERunnerScript != "") {
		return r.runQEOptimization(ctx, char, rules, s, opts, notify, start)
	}

	if _, err := exec.LookPath(r.SimcBin); err != nil {
		return nil, fmt.Errorf("SimulationCraft binary %q is not available: %w", r.SimcBin, err)
	}

	var warnings []string

	// Stage 0 (Smart Sim): when the raw search space is large (> 120 combos), run a fast per-slot
	// single-item screening pass (chunked <= 128/batch) so cross-slot pruning keeps the genuinely
	// highest-DPS items/upgrades across every slot while minimizing repeated baseline simulations.
	// If the character is wearing an illegal/off-spec weapon (e.g. 1H Prot axe on Arms Warrior),
	// screen against a valid spec weapon so non-weapon stat weights aren't distorted!
	var variantDPS map[string]float64
	estSpace := EstimateRawSearchSpace(char, rules, opts)
	if estSpace > 120 {
		stage0Char := Stage0ReferenceCharacter(char, rules, opts)
		screenCands, candToVariant := BuildSingleSlotScreenCandidates(stage0Char, rules, opts)
		if len(screenCands) > 0 {
			screenIter := capIter(stageIterations(s.FightStyle, 200, 300), s.Iterations)
			screenRes, err := r.runSimcChunked(ctx, stage0Char, s, screenCands, 0, screenIter, 128, func(done, total int) {
				pct := 5 + int(float64(done)/float64(total)*15.0)
				notify(fmt.Sprintf("stage 0 per-slot screening (%d/%d item/upgrade variants)", done, total), pct, estSpace)
			})
			if err != nil {
				return nil, err
			}
			warnings = append(warnings, screenRes.Warnings...)
			// Exclude any single-slot variants that caused simc to segfault during Stage 0 so Stage 1+ never hits them again.
			// Clone ExcludedInstanceIDs first so we never mutate the caller's map.
			if len(screenRes.CrashingInstanceIDs) > 0 {
				clonedExcluded := make(map[string]bool, len(opts.ExcludedInstanceIDs)+len(screenRes.CrashingInstanceIDs))
				for instID, v := range opts.ExcludedInstanceIDs {
					clonedExcluded[instID] = v
				}
				for instID := range screenRes.CrashingInstanceIDs {
					clonedExcluded[instID] = true
				}
				opts.ExcludedInstanceIDs = clonedExcluded
			}
			variantDPS = make(map[string]float64, len(candToVariant)+len(stage0Char.EquippedItems)+1)
			baselineWeapons := make(map[int]upgrades.UpgradedItem, 2)
			for slot, it := range stage0Char.EquippedItems {
				rank := 0
				if it.Upgrade != nil {
					rank = it.Upgrade.CurrentRank
				}
				u := upgrades.UpgradedItem{
					BaseItem:       it,
					TargetRank:     rank,
					TargetItemLvl:  it.ItemLevel,
					TargetBonusIDs: append([]int(nil), it.BonusIDs...),
				}
				// Store DPS deltas relative to stage0Char baseline so every baseline item/weapon combo scores 0.0
				// and 1H+1H vs 2H weapon combos are compared on an identical scale.
				variantDPS[VariantKey(u)] = 0
				if slot == wowthing.SlotMainHand || slot == wowthing.SlotOffHand {
					baselineWeapons[slot] = u
				}
			}
			if len(baselineWeapons) > 0 {
				variantDPS[WeaponComboKey(baselineWeapons)] = 0
			}
			for candID, vk := range candToVariant {
				if dps, ok := screenRes.ProfilesetDPS[candID]; ok {
					variantDPS[vk] = dps - screenRes.BaselineDPS
				}
			}
		}
	}

	notify("enumerating legal loadouts", 22, estSpace)
	gen := GenerateLegalLoadoutsWithScores(char, rules, opts, variantDPS)
	if len(gen.Candidates) == 0 {
		return nil, fmt.Errorf("no legal gear loadouts could be constructed for %s", char.Name)
	}

	bagFodderOpts := opts.BagFodder.Sanitize()
	if opts.Mode != upgrades.ModeAllCurrency {
		bagFodderOpts = upgrades.BagFodderOptions{Mode: upgrades.BagFodderOff}
	}
	preferFodderSavings := bagFodderOpts.IsPreferSavings()

	totalCombos := len(gen.Candidates)
	stageCandidates := gen.Candidates

	// Progressive 3-stage funnel (Raidbots Smart Sim style):
	// Use higher screening iterations on high-variance fight styles (DungeonSlice / HecticAddCleave)
	// so tight 0.2-0.3% upgrades (like neck/ring secondary stat swaps) aren't dropped by Monte Carlo noise.
	// Stage 1: > 36 combos -> fast screen (chunked <= 128/batch; vary_combat_length=0 cuts variance ~3x) -> top 36
	if len(stageCandidates) > 36 {
		iter1 := capIter(stageIterations(s.FightStyle, 200, 300), s.Iterations)
		res1, err := r.runSimcChunked(ctx, char, s, stageCandidates, 0, iter1, 128, func(done, total int) {
			pct := 30 + int(float64(done)/float64(total)*30.0)
			notify(fmt.Sprintf("stage 1 fast screening (%d/%d combinations @ %d iter)", done, total, iter1), pct, totalCombos)
		})
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, res1.Warnings...)
		stageCandidates = filterHealthyCandidates(stageCandidates, res1.ProfilesetDPS)
		if preferFodderSavings {
			stageCandidates = selectTopCandidatesForFodderSavings(stageCandidates, res1.ProfilesetDPS, res1.BaselineDPS, rules, 36)
		} else {
			stageCandidates = selectTopCandidates(stageCandidates, res1.ProfilesetDPS, 36)
		}
	}

	// Stage 2: > 10 combos -> medium refinement screen -> top 10 (plus baseline = up to 11 for full Top-10 results)
	if len(stageCandidates) > 10 {
		iter2 := capIter(stageIterations(s.FightStyle, 350, 500), s.Iterations)
		notify(fmt.Sprintf("stage 2 refinement (%d combinations @ %d iter)", len(stageCandidates), iter2), 62, totalCombos)
		res2, err := r.runSimcBatchWithRetry(ctx, char, s, stageCandidates, 0, iter2)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, res2.Warnings...)
		stageCandidates = filterHealthyCandidates(stageCandidates, res2.ProfilesetDPS)
		if preferFodderSavings {
			stageCandidates = selectTopCandidatesForFodderSavings(stageCandidates, res2.ProfilesetDPS, res2.BaselineDPS, rules, 10)
		} else {
			stageCandidates = selectTopCandidates(stageCandidates, res2.ProfilesetDPS, 10)
		}
	}

	// Stage 3: Final precision simulation on top <= 10 candidates at user's chosen target_error / iterations.
	notify(fmt.Sprintf("final precision sim (top %d combinations)", len(stageCandidates)), 80, totalCombos)
	finalRes, err := r.runSimcBatchWithRetry(ctx, char, s, stageCandidates, s.TargetError, s.Iterations)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, finalRes.Warnings...)

	notify("ranking results", 92, totalCombos)

	// Always include the currently-equipped baseline loadout so the optimizer never recommends
	// a gear swap or upgrade that loses DPS compared to what you already have equipped.
	baselineSlots := make(map[int]upgrades.UpgradedItem, len(char.EquippedItems))
	for slot, it := range char.EquippedItems {
		rank := 0
		if it.Upgrade != nil {
			rank = it.Upgrade.CurrentRank
		}
		baselineSlots[slot] = upgrades.UpgradedItem{
			BaseItem:       it,
			TargetRank:     rank,
			TargetItemLvl:  it.ItemLevel,
			TargetBonusIDs: append([]int(nil), it.BonusIDs...),
		}
	}

	ranked := make([]RankedLoadout, 0, len(stageCandidates)+1)
	ranked = append(ranked, RankedLoadout{
		CandidateID: "baseline",
		MeanDPS:     finalRes.BaselineDPS,
		DPSDelta:    0,
		DPSDeltaPct: 0,
		Swaps:       []GearSwap{},
		Budget: upgrades.BudgetSummary{
			Affordable:  true,
			CrestsSpent: map[int]int{},
		},
	})

	for _, cand := range stageCandidates {
		dps, ok := finalRes.ProfilesetDPS[cand.ID]
		if !ok || dps <= 0 {
			continue
		}
		delta := dps - finalRes.BaselineDPS
		deltaPct := 0.0
		if finalRes.BaselineDPS > 0 {
			deltaPct = (delta / finalRes.BaselineDPS) * 100.0
		}
		swaps := computeSwaps(char.EquippedItems, cand.Slots)
		// Avoid duplicating a zero-swap baseline entry in ranked.
		if len(swaps) == 0 && cand.Budget.TotalGoldCost == 0 && cand.Budget.CatalystChargesSpent == 0 {
			continue
		}
		ranked = append(ranked, RankedLoadout{
			CandidateID: cand.ID,
			MeanDPS:     dps,
			DPSDelta:    delta,
			DPSDeltaPct: deltaPct,
			Swaps:       swaps,
			Budget:      cand.Budget,
		})
	}

	sort.SliceStable(ranked, func(i, j int) bool {
		if preferFodderSavings {
			iNonLoss := ranked[i].MeanDPS >= finalRes.BaselineDPS-1e-6
			jNonLoss := ranked[j].MeanDPS >= finalRes.BaselineDPS-1e-6
			if iNonLoss != jNonLoss {
				return iNonLoss
			}
			if iNonLoss && jNonLoss {
				if cmp := upgrades.CompareFodderCrestSavings(ranked[i].Budget, ranked[j].Budget, rules); cmp != 0 {
					return cmp > 0
				}
			}
		}
		if ranked[i].MeanDPS != ranked[j].MeanDPS {
			return ranked[i].MeanDPS > ranked[j].MeanDPS
		}
		// Tie-break equal DPS in favor of fewer Catalyst charges, lower gold cost, and fewer swaps.
		if ranked[i].Budget.CatalystChargesSpent != ranked[j].Budget.CatalystChargesSpent {
			return ranked[i].Budget.CatalystChargesSpent < ranked[j].Budget.CatalystChargesSpent
		}
		if ranked[i].Budget.TotalGoldCost != ranked[j].Budget.TotalGoldCost {
			return ranked[i].Budget.TotalGoldCost < ranked[j].Budget.TotalGoldCost
		}
		return len(ranked[i].Swaps) < len(ranked[j].Swaps)
	})

	topN := ranked
	if len(topN) > 10 {
		topN = topN[:10]
	}

	// Attach winning .simc to the #1 ranked candidate, including all distinct alternative items
	// from the remaining top-10 loadouts under `### Gear from Bags` for easy Raidbots comparison.
	slotsByID := make(map[string]map[int]upgrades.UpgradedItem, len(stageCandidates)+1)
	slotsByID["baseline"] = baselineSlots
	for _, cand := range stageCandidates {
		slotsByID[cand.ID] = cand.Slots
	}
	winnerSlots := slotsByID[topN[0].CandidateID]
	if winnerSlots == nil {
		winnerSlots = baselineSlots
	}
	if updatedSlots, updatedBudget, changed := upgrades.ApplyAppearanceCatalyst(char, winnerSlots, opts.Mode, rules, opts.Catalyst, opts.TierAppearance); changed {
		winnerSlots = updatedSlots
		topN[0].Budget = updatedBudget
		topN[0].Swaps = computeSwaps(char.EquippedItems, winnerSlots)
		ranked[0].Budget = updatedBudget
		ranked[0].Swaps = topN[0].Swaps
	}
	if bagFodderOpts.HasProactive() {
		armorOnly := false
		if opts.TierAppearance.Enabled {
			slotHW := upgrades.ResolveSlotHighWater(char)
			plan := buildTierAppearancePlanForChar(char, rules, slotHW, opts)
			armorOnly = plan.Active && loadoutTierAppUnsatisfied(winnerSlots, plan, rules) > 0
		}
		if updatedBudget, changed := upgrades.ApplyProactiveBagFodder(
			char, winnerSlots, topN[0].Budget, opts.Mode, rules, opts.ExcludedInstanceIDs, armorOnly,
			func(it wowthing.GearItem) bool { return IsArmorEquippable(it, char.ClassID) },
			func(it wowthing.GearItem) bool { return ClassifyWeapon(it, char.ActiveSpecID) != "" },
		); changed {
			topN[0].Budget = updatedBudget
			ranked[0].Budget = updatedBudget
		}
	}
	altLoadouts := make([]map[int]upgrades.UpgradedItem, 0, len(topN)-1)
	for _, rc := range topN[1:] {
		if sl, ok := slotsByID[rc.CandidateID]; ok {
			altLoadouts = append(altLoadouts, sl)
		}
	}
	topN[0].WinningSimc = GenerateWinningSimcWithTopAlternatives(char, winnerSlots, altLoadouts)
	ranked[0].WinningSimc = topN[0].WinningSimc
	bagCleanup := EvaluateBagCleanup(char, winnerSlots, altLoadouts, topN[0].Budget, rules, opts.ExcludedInstanceIDs, opts.CrossSpec)

	return &OptimizationResult{
		Engine:                      "simc",
		Metric:                      "dps",
		BaselineDPS:                 finalRes.BaselineDPS,
		Winning:                     ranked[0],
		TopCandidates:               topN,
		TotalCombinations:           totalCombos,
		RawSearchSpace:              gen.RawSearchSpace,
		Pruned:                      gen.Pruned,
		PruneExplanation:            gen.PruneExplanation,
		Warnings:                    warnings,
		BagCleanup:                  bagCleanup,
		BagCleanupCrossCheckedSpecs: opts.CrossSpec.SpecNames,
		DurationMs:                  time.Since(start).Milliseconds(),
	}, nil
}

type simcBatchResult struct {
	BaselineDPS         float64
	ProfilesetDPS       map[string]float64
	Warnings            []string
	CrashingInstanceIDs map[string]bool
}

// runSimcChunked splits large candidate sets into bounded chunks so peak RAM stays low and progress updates smoothly.
func (r *Runner) runSimcChunked(
	ctx context.Context,
	char wowthing.CharacterProfile,
	settings SimSettings,
	candidates []CandidateLoadout,
	targetError float64,
	iterations int,
	chunkSize int,
	onChunk func(done, total int),
) (*simcBatchResult, error) {
	if chunkSize <= 0 || len(candidates) <= chunkSize {
		if onChunk != nil {
			onChunk(0, len(candidates))
		}
		res, err := r.runSimcBatchWithRetry(ctx, char, settings, candidates, targetError, iterations)
		if err == nil && onChunk != nil {
			onChunk(len(candidates), len(candidates))
		}
		return res, err
	}

	merged := &simcBatchResult{
		ProfilesetDPS:       make(map[string]float64, len(candidates)),
		CrashingInstanceIDs: make(map[string]bool),
	}
	var baselineSum float64
	baselineCount := 0

	for start := 0; start < len(candidates); start += chunkSize {
		end := start + chunkSize
		if end > len(candidates) {
			end = len(candidates)
		}
		if onChunk != nil {
			onChunk(start, len(candidates))
		}
		res, err := r.runSimcBatchWithRetry(ctx, char, settings, candidates[start:end], targetError, iterations)
		if err != nil {
			return nil, err
		}
		baselineSum += res.BaselineDPS
		baselineCount++
		for k, v := range res.ProfilesetDPS {
			merged.ProfilesetDPS[k] = v
		}
		merged.Warnings = append(merged.Warnings, res.Warnings...)
		for instID := range res.CrashingInstanceIDs {
			merged.CrashingInstanceIDs[instID] = true
		}
	}
	if baselineCount > 0 {
		merged.BaselineDPS = baselineSum / float64(baselineCount)
	}
	if onChunk != nil {
		onChunk(len(candidates), len(candidates))
	}
	return merged, nil
}

// runSimcBatchWithRetry runs a simc batch. If upstream SimulationCraft crashes with SIGSEGV:
// 1. Retries once single-threaded (threads=1).
// 2. If SIGSEGV persists, probes baseline alone to distinguish a baseline crash vs a single buggy bag/profileset item.
// 3. When baseline is healthy, bisects the candidate batch to isolate and skip ONLY the crashing item(s),
//    returning clear warnings instead of aborting the entire optimization.
func (r *Runner) runSimcBatchWithRetry(
	ctx context.Context,
	char wowthing.CharacterProfile,
	settings SimSettings,
	candidates []CandidateLoadout,
	targetError float64,
	iterations int,
) (*simcBatchResult, error) {
	res, err := r.runSimcBatchWithThreads(ctx, char, settings, candidates, targetError, iterations, r.Threads)
	if err == nil || (!isSegfaultError(err) && !isRecoverableSimcInitError(err)) {
		return res, err
	}

	// Step 1: Single-threaded retry on SIGSEGV.
	if isSegfaultError(err) && r.Threads > 1 {
		res, err = r.runSimcBatchWithThreads(ctx, char, settings, candidates, targetError, iterations, 1)
		if err == nil || !isSegfaultError(err) {
			return res, err
		}
	}

	// Step 2: Test baseline alone (no profilesets).
	baseRes, baseErr := r.runSimcBatchWithThreads(ctx, char, settings, nil, 0, capIter(5, iterations), 1)
	if baseErr != nil {
		if isSegfaultError(baseErr) {
			if diag := r.diagnoseBaselineSegfault(ctx, char, settings); diag != "" {
				return nil, fmt.Errorf("SimulationCraft crashed with SIGSEGV on baseline character (%s): %w", diag, baseErr)
			}
			return nil, fmt.Errorf("SimulationCraft crashed with SIGSEGV on baseline character: %w", baseErr)
		}
		return nil, baseErr
	}

	if len(candidates) == 0 {
		return baseRes, nil
	}

	// Step 3: Baseline is healthy -> bisect candidates to isolate and skip the specific crashing/invalid item(s).
	return r.bisectFailingBatch(ctx, char, settings, candidates, targetError, iterations, baseRes.BaselineDPS)
}

func (r *Runner) bisectFailingBatch(
	ctx context.Context,
	char wowthing.CharacterProfile,
	settings SimSettings,
	candidates []CandidateLoadout,
	targetError float64,
	iterations int,
	baselineDPS float64,
) (*simcBatchResult, error) {
	if len(candidates) == 1 {
		bad := candidates[0]
		desc, badInstIDs := describeCandidateDiff(char.EquippedItems, bad)
		return &simcBatchResult{
			BaselineDPS:         baselineDPS,
			ProfilesetDPS:       map[string]float64{},
			Warnings:            []string{fmt.Sprintf("Skipped candidate (%s) because SimulationCraft failed on it.", desc)},
			CrashingInstanceIDs: badInstIDs,
		}, nil
	}

	mid := len(candidates) / 2
	merged := &simcBatchResult{
		BaselineDPS:         baselineDPS,
		ProfilesetDPS:       make(map[string]float64, len(candidates)),
		CrashingInstanceIDs: make(map[string]bool),
	}

	for _, half := range [][]CandidateLoadout{candidates[:mid], candidates[mid:]} {
		if len(half) == 0 {
			continue
		}
		res, err := r.runSimcBatchWithThreads(ctx, char, settings, half, targetError, iterations, 1)
		if err != nil && (isSegfaultError(err) || isRecoverableSimcInitError(err)) {
			res, err = r.bisectFailingBatch(ctx, char, settings, half, targetError, iterations, baselineDPS)
		}
		if err != nil {
			return nil, err
		}
		for k, v := range res.ProfilesetDPS {
			merged.ProfilesetDPS[k] = v
		}
		merged.Warnings = append(merged.Warnings, res.Warnings...)
		for instID := range res.CrashingInstanceIDs {
			merged.CrashingInstanceIDs[instID] = true
		}
	}
	return merged, nil
}

func (r *Runner) diagnoseBaselineSegfault(ctx context.Context, char wowthing.CharacterProfile, settings SimSettings) string {
	if ctx.Err() != nil {
		return ""
	}
	// Test clearing talents first.
	noTalents := char
	noTalents.TalentLoadoutCode = ""
	noTalents.FallbackClassTalents = ""
	noTalents.FallbackSpecTalents = ""
	noTalents.FallbackHeroTalents = ""
	if _, err := r.runSimcBatchWithThreads(ctx, noTalents, settings, nil, 0, 1, 1); err == nil {
		return fmt.Sprintf("triggered by character talents (source=%s); try syncing fresh talents from WoW Armory", char.TalentSource)
	} else if ctx.Err() != nil {
		return ""
	}
	// Test removing each equipped item individually to pinpoint a buggy item/trinket in simc.
	for _, slot := range equippedSlotOrder {
		if ctx.Err() != nil {
			return ""
		}
		it, ok := char.EquippedItems[slot]
		if !ok || slot == wowthing.SlotMainHand {
			continue
		}
		trimmed := char
		trimmed.EquippedItems = make(map[int]wowthing.GearItem, len(char.EquippedItems))
		for s, eq := range char.EquippedItems {
			if s != slot {
				trimmed.EquippedItems[s] = eq
			}
		}
		if _, err := r.runSimcBatchWithThreads(ctx, trimmed, settings, nil, 0, 1, 1); err == nil {
			return fmt.Sprintf("triggered by equipped %s: %s (id=%d)", wowthing.SlotName(slot), it.Name, it.ItemID)
		}
	}
	return ""
}

func describeCandidateDiff(equipped map[int]wowthing.GearItem, cand CandidateLoadout) (string, map[string]bool) {
	swaps := computeSwaps(equipped, cand.Slots)
	badInst := make(map[string]bool)
	if len(swaps) == 0 {
		return cand.ID, badInst
	}
	parts := make([]string, 0, len(swaps))
	for _, sw := range swaps {
		parts = append(parts, fmt.Sprintf("%s: %s (id=%d, ilvl=%d)", sw.SlotName, sw.ToItemName, sw.ToItemID, sw.ToItemLevel))
	}
	if len(swaps) == 1 {
		for _, u := range cand.Slots {
			if u.BaseItem.ItemID == swaps[0].ToItemID && u.BaseItem.Source == "bag" {
				badInst[u.BaseItem.InstanceID] = true
			}
		}
	}
	return strings.Join(parts, ", "), badInst
}

func filterHealthyCandidates(cands []CandidateLoadout, scores map[string]float64) []CandidateLoadout {
	if len(scores) == 0 {
		return cands
	}
	out := make([]CandidateLoadout, 0, len(cands))
	for _, c := range cands {
		if _, ok := scores[c.ID]; ok {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return cands
	}
	return out
}

func isSegfaultError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "segmentation fault") || strings.Contains(lower, "sigsegv") || strings.Contains(lower, "exit status 139")
}

func isRecoverableSimcInitError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "did not produce report.json") ||
		strings.Contains(lower, "initialization error") ||
		strings.Contains(lower, "simc exited with error")
}

func (r *Runner) runSimcBatchWithThreads(
	ctx context.Context,
	char wowthing.CharacterProfile,
	settings SimSettings,
	candidates []CandidateLoadout,
	targetError float64,
	iterations int,
	threads int,
) (*simcBatchResult, error) {
	tmpDir, err := os.MkdirTemp("", "wowthing-simc-*")
	if err != nil {
		return nil, fmt.Errorf("create temp sim directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inputPath := filepath.Join(tmpDir, "input.simc")
	jsonPath := filepath.Join(tmpDir, "report.json")

	simcInput := GenerateProfilesetSimc(char, settings, candidates, threads, targetError, iterations, jsonPath)
	if err := os.WriteFile(inputPath, []byte(simcInput), 0o600); err != nil {
		return nil, fmt.Errorf("write simc input: %w", err)
	}

	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Safe argv execution with dedicated process group so cancellation kills all child threads/processes cleanly.
	cmd := exec.Command(r.SimcBin, inputPath)
	cmd.Dir = tmpDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start simc: %w", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	select {
	case <-runCtx.Done():
		// Terminate entire process group cleanly.
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-waitDone:
			case <-time.After(1500 * time.Millisecond):
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				<-waitDone
			}
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		return nil, fmt.Errorf("simulation timed out after %s", timeout)

	case err := <-waitDone:
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		if err != nil {
			diag := strings.TrimSpace(stderrBuf.String())
			if diag == "" {
				diag = strings.TrimSpace(stdoutBuf.String())
			}
			if len(diag) > 1000 {
				diag = diag[len(diag)-1000:]
			}
			return nil, fmt.Errorf("simc exited with error (%w): %s", err, diag)
		}
	}

	rawJSON, err := os.ReadFile(jsonPath)
	if err != nil {
		// SimulationCraft sometimes exits 0 after an Initialization error (e.g. missing main-hand weapon
		// or invalid item/profileset) without writing json2 report.json. Surface the actual simc diagnostic!
		diag := extractSimcDiagnostics(stderrBuf.String(), stdoutBuf.String())
		if diag != "" {
			return nil, fmt.Errorf("SimulationCraft did not produce report.json: %s", diag)
		}
		return nil, fmt.Errorf("SimulationCraft did not produce report.json: %w", err)
	}
	return parseSimcJSONReport(rawJSON)
}

func extractSimcDiagnostics(stderrText, stdoutText string) string {
	combined := strings.TrimSpace(stderrText)
	if combined != "" && strings.TrimSpace(stdoutText) != "" {
		combined += "\n" + strings.TrimSpace(stdoutText)
	} else if combined == "" {
		combined = strings.TrimSpace(stdoutText)
	}
	if combined == "" {
		return ""
	}
	var important []string
	for _, rawLine := range strings.Split(combined, "\n") {
		line := strings.TrimSpace(rawLine)
		lower := strings.ToLower(line)
		if strings.Contains(lower, "error:") ||
			strings.Contains(lower, "severe:") ||
			strings.Contains(lower, "unknown option") ||
			strings.Contains(lower, "nothing to sim") {
			important = append(important, line)
		}
	}
	if len(important) > 0 {
		out := strings.Join(important, " | ")
		if len(out) > 800 {
			out = out[:800]
		}
		return out
	}
	if len(combined) > 500 {
		return combined[len(combined)-500:]
	}
	return combined
}

func parseSimcJSONReport(raw []byte) (*simcBatchResult, error) {
	var report struct {
		Sim struct {
			Players []struct {
				Name          string `json:"name"`
				CollectedData struct {
					DPS struct {
						Mean float64 `json:"mean"`
					} `json:"dps"`
				} `json:"collected_data"`
			} `json:"players"`
			Profilesets struct {
				Results []struct {
					Name string  `json:"name"`
					Mean float64 `json:"mean"`
				} `json:"results"`
			} `json:"profilesets"`
		} `json:"sim"`
	}

	if err := json.Unmarshal(raw, &report); err != nil {
		return nil, fmt.Errorf("parse simc json report: %w", err)
	}
	if len(report.Sim.Players) == 0 {
		return nil, fmt.Errorf("simc json report contained no players")
	}

	res := &simcBatchResult{
		BaselineDPS:   report.Sim.Players[0].CollectedData.DPS.Mean,
		ProfilesetDPS: make(map[string]float64, len(report.Sim.Profilesets.Results)),
	}
	for _, ps := range report.Sim.Profilesets.Results {
		res.ProfilesetDPS[ps.Name] = ps.Mean
	}
	return res, nil
}

func stageIterations(fightStyle string, normalIter, highVarianceIter int) int {
	if fightStyle == "DungeonSlice" || fightStyle == "HecticAddCleave" {
		return highVarianceIter
	}
	return normalIter
}

func capIter(stageIter, userIter int) int {
	if userIter > 0 && userIter < stageIter {
		return userIter
	}
	return stageIter
}

func selectTopCandidates(cands []CandidateLoadout, scores map[string]float64, keep int) []CandidateLoadout {
	if len(cands) <= keep {
		return cands
	}
	cp := append([]CandidateLoadout(nil), cands...)
	sort.Slice(cp, func(i, j int) bool {
		return scores[cp[i].ID] > scores[cp[j].ID]
	})
	return cp[:keep]
}

// selectTopCandidatesForFodderSavings keeps the highest-DPS candidates among loadouts maximizing
// higher-tier crest savings via bag fodder (that do not lose DPS vs baseline), plus up to 2 top
// pure-DPS reference loadouts so Top Simulated Loadouts can display both side-by-side.
func selectTopCandidatesForFodderSavings(
	cands []CandidateLoadout,
	scores map[string]float64,
	baselineDPS float64,
	rules upgrades.SeasonRules,
	keep int,
) []CandidateLoadout {
	if len(cands) <= keep {
		return cands
	}
	bySavings := append([]CandidateLoadout(nil), cands...)
	sort.SliceStable(bySavings, func(i, j int) bool {
		iNonLoss := scores[bySavings[i].ID] >= baselineDPS-1e-6
		jNonLoss := scores[bySavings[j].ID] >= baselineDPS-1e-6
		if iNonLoss != jNonLoss {
			return iNonLoss
		}
		if iNonLoss && jNonLoss {
			if cmp := upgrades.CompareFodderCrestSavings(bySavings[i].Budget, bySavings[j].Budget, rules); cmp != 0 {
				return cmp > 0
			}
		}
		return scores[bySavings[i].ID] > scores[bySavings[j].ID]
	})
	byDPS := append([]CandidateLoadout(nil), cands...)
	sort.SliceStable(byDPS, func(i, j int) bool {
		return scores[byDPS[i].ID] > scores[byDPS[j].ID]
	})

	refQuota := 2
	if keep < 4 {
		refQuota = 0
	}
	primaryLimit := keep - refQuota
	out := make([]CandidateLoadout, 0, keep)
	seen := make(map[string]bool, keep)
	for _, c := range bySavings {
		if len(out) >= primaryLimit {
			break
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	for _, c := range byDPS {
		if len(out) >= keep {
			break
		}
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	for _, c := range bySavings {
		if len(out) >= keep {
			break
		}
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	return out
}

func computeSwaps(equipped map[int]wowthing.GearItem, winning map[int]upgrades.UpgradedItem) []GearSwap {
	swaps := []GearSwap{}
	for _, slot := range equippedSlotOrder {
		win, hasWin := winning[slot]
		eq, hasEq := equipped[slot]
		if !hasWin {
			continue
		}
		isItemSwap := !hasEq || eq.InstanceID != win.BaseItem.InstanceID
		isUpgraded := win.TargetItemLvl > win.BaseItem.ItemLevel
		isCatalyzed := win.Catalyzed
		if !isItemSwap && !isUpgraded && !isCatalyzed {
			continue
		}
		sw := GearSwap{
			SlotName:    wowthing.SlotName(slot),
			ToItemID:    win.EffectiveItemID(),
			ToItemName:  win.EffectiveItemName(),
			ToItemLevel: win.TargetItemLvl,
			IsItemSwap:  isItemSwap,
			IsUpgraded:  isUpgraded,
			IsCatalyzed: isCatalyzed,
		}
		if isCatalyzed {
			sw.CatalyzedFromName = win.BaseItem.Name
		}
		if isUpgraded {
			sw.UpgradedFromIlvl = win.BaseItem.ItemLevel
		}
		if hasEq {
			sw.FromItemID = eq.ItemID
			sw.FromItemName = eq.Name
			sw.FromItemLevel = eq.ItemLevel
		}
		swaps = append(swaps, sw)
	}
	return swaps
}

