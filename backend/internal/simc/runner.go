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

// Runner executes the bundled SimulationCraft binary safely in isolated temp directories.
type Runner struct {
	SimcBin     string
	Threads     int
	Timeout     time.Duration
}

// ProgressCallback receives stage and percentage updates during multi-stage optimization.
type ProgressCallback func(stage string, pct int, totalCombos int)

// GearSwap highlights a slot where the winning loadout differs from currently equipped gear.
type GearSwap struct {
	SlotName         string `json:"slotName"`
	FromItemID       int    `json:"fromItemId,omitempty"`
	FromItemName     string `json:"fromItemName,omitempty"`
	FromItemLevel    int    `json:"fromItemLevel,omitempty"`
	ToItemID         int    `json:"toItemId"`
	ToItemName       string `json:"toItemName"`
	ToItemLevel      int    `json:"toItemLevel"`
	UpgradedFromIlvl int    `json:"upgradedFromIlvl,omitempty"`
	IsItemSwap       bool   `json:"isItemSwap"`
	IsUpgraded       bool   `json:"isUpgraded"`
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
	BaselineDPS       float64         `json:"baselineDps"`
	Winning           RankedLoadout   `json:"winning"`
	TopCandidates     []RankedLoadout `json:"topCandidates"`
	TotalCombinations int             `json:"totalCombinations"`
	RawSearchSpace    int             `json:"rawSearchSpace"`
	Pruned            bool            `json:"pruned"`
	PruneExplanation  string          `json:"pruneExplanation,omitempty"`
	DurationMs        int64           `json:"durationMs"`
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

	if _, err := exec.LookPath(r.SimcBin); err != nil {
		return nil, fmt.Errorf("SimulationCraft binary %q is not available: %w", r.SimcBin, err)
	}

	s := settings.Sanitize()

	// Stage 0 (Smart Sim): when the raw search space is large (> 120 combos), run a fast per-slot
	// single-item screening pass (~40 iterations, a few seconds) so cross-slot pruning keeps the
	// genuinely highest-DPS items/upgrades across every slot instead of arbitrary DFS order.
	var variantDPS map[string]float64
	estSpace := EstimateRawSearchSpace(char, rules, opts)
	if estSpace > 120 {
		screenCands, candToVariant := BuildSingleSlotScreenCandidates(char, rules, opts)
		if len(screenCands) > 0 {
			screenIter := capIter(80, s.Iterations)
			notify(fmt.Sprintf("stage 0 per-slot screening (%d item/upgrade variants)", len(screenCands)), 10, estSpace)
			screenRes, err := r.runSimcBatch(ctx, char, s, screenCands, 0, screenIter)
			if err != nil {
				return nil, err
			}
			variantDPS = make(map[string]float64, len(candToVariant)+len(char.EquippedItems))
			for _, it := range char.EquippedItems {
				rank := 0
				if it.Upgrade != nil {
					rank = it.Upgrade.CurrentRank
				}
				variantDPS[fmt.Sprintf("%s@%d", it.InstanceID, rank)] = screenRes.BaselineDPS
			}
			for candID, vk := range candToVariant {
				if dps, ok := screenRes.ProfilesetDPS[candID]; ok {
					variantDPS[vk] = dps
				}
			}
		}
	}

	notify("enumerating legal loadouts", 20, estSpace)
	gen := GenerateLegalLoadoutsWithScores(char, rules, opts, variantDPS)
	if len(gen.Candidates) == 0 {
		return nil, fmt.Errorf("no legal gear loadouts could be constructed for %s", char.Name)
	}

	totalCombos := len(gen.Candidates)
	stageCandidates := gen.Candidates

	// Progressive 3-stage funnel (Raidbots Smart Sim style):
	// Stage 1: > 32 combos -> fast 80-iter screen -> top 24
	if len(stageCandidates) > 32 {
		iter1 := capIter(80, s.Iterations)
		notify(fmt.Sprintf("stage 1 fast screening (%d combinations @ %d iter)", len(stageCandidates), iter1), 35, totalCombos)
		res1, err := r.runSimcBatch(ctx, char, s, stageCandidates, 0, iter1)
		if err != nil {
			return nil, err
		}
		stageCandidates = selectTopCandidates(stageCandidates, res1.ProfilesetDPS, 24)
	}

	// Stage 2: > 8 combos -> medium 250-iter screen -> top 8
	if len(stageCandidates) > 8 {
		iter2 := capIter(250, s.Iterations)
		notify(fmt.Sprintf("stage 2 refinement (%d combinations @ %d iter)", len(stageCandidates), iter2), 62, totalCombos)
		res2, err := r.runSimcBatch(ctx, char, s, stageCandidates, 0, iter2)
		if err != nil {
			return nil, err
		}
		stageCandidates = selectTopCandidates(stageCandidates, res2.ProfilesetDPS, 8)
	}

	// Stage 3: Final precision simulation on top <= 8 candidates at user's chosen target_error / iterations.
	notify(fmt.Sprintf("final precision sim (top %d combinations)", len(stageCandidates)), 80, totalCombos)
	finalRes, err := r.runSimcBatch(ctx, char, s, stageCandidates, s.TargetError, s.Iterations)
	if err != nil {
		return nil, err
	}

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
		Swaps:       nil,
		Budget: upgrades.BudgetSummary{
			Affordable:  true,
			CrestsSpent: map[int]int{},
		},
	})

	for _, cand := range stageCandidates {
		dps, ok := finalRes.ProfilesetDPS[cand.ID]
		if !ok {
			dps = finalRes.BaselineDPS
		}
		delta := dps - finalRes.BaselineDPS
		deltaPct := 0.0
		if finalRes.BaselineDPS > 0 {
			deltaPct = (delta / finalRes.BaselineDPS) * 100.0
		}
		swaps := computeSwaps(char.EquippedItems, cand.Slots)
		// Avoid duplicating a zero-swap baseline entry in ranked.
		if len(swaps) == 0 && cand.Budget.TotalGoldCost == 0 {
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
		if ranked[i].MeanDPS != ranked[j].MeanDPS {
			return ranked[i].MeanDPS > ranked[j].MeanDPS
		}
		// Tie-break equal DPS in favor of lower gold cost and fewer swaps (prefers baseline).
		if ranked[i].Budget.TotalGoldCost != ranked[j].Budget.TotalGoldCost {
			return ranked[i].Budget.TotalGoldCost < ranked[j].Budget.TotalGoldCost
		}
		return len(ranked[i].Swaps) < len(ranked[j].Swaps)
	})

	// Attach winning .simc to the #1 ranked candidate.
	winnerID := ranked[0].CandidateID
	if winnerID == "baseline" {
		ranked[0].WinningSimc = GenerateWinningSimc(char, baselineSlots)
	} else {
		for _, cand := range stageCandidates {
			if cand.ID == winnerID {
				ranked[0].WinningSimc = GenerateWinningSimc(char, cand.Slots)
				break
			}
		}
	}

	topN := ranked
	if len(topN) > 10 {
		topN = topN[:10]
	}

	return &OptimizationResult{
		BaselineDPS:       finalRes.BaselineDPS,
		Winning:           ranked[0],
		TopCandidates:     topN,
		TotalCombinations: totalCombos,
		RawSearchSpace:    gen.RawSearchSpace,
		Pruned:            gen.Pruned,
		PruneExplanation:  gen.PruneExplanation,
		DurationMs:        time.Since(start).Milliseconds(),
	}, nil
}

type simcBatchResult struct {
	BaselineDPS   float64
	ProfilesetDPS map[string]float64
}

func (r *Runner) runSimcBatch(
	ctx context.Context,
	char wowthing.CharacterProfile,
	settings SimSettings,
	candidates []CandidateLoadout,
	targetError float64,
	iterations int,
) (*simcBatchResult, error) {
	tmpDir, err := os.MkdirTemp("", "wowthing-simc-*")
	if err != nil {
		return nil, fmt.Errorf("create temp sim directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inputPath := filepath.Join(tmpDir, "input.simc")
	jsonPath := filepath.Join(tmpDir, "report.json")

	simcInput := GenerateProfilesetSimc(char, settings, candidates, r.Threads, targetError, iterations, jsonPath)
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

	var stderrBuf bytes.Buffer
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
		if err != nil {
			diag := strings.TrimSpace(stderrBuf.String())
			if len(diag) > 1000 {
				diag = diag[len(diag)-1000:]
			}
			return nil, fmt.Errorf("simc exited with error (%w): %s", err, diag)
		}
	}

	rawJSON, err := os.ReadFile(jsonPath)
	if err != nil {
		return nil, fmt.Errorf("read simc json2 report: %w", err)
	}
	return parseSimcJSONReport(rawJSON)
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

func computeSwaps(equipped map[int]wowthing.GearItem, winning map[int]upgrades.UpgradedItem) []GearSwap {
	var swaps []GearSwap
	for _, slot := range equippedSlotOrder {
		win, hasWin := winning[slot]
		eq, hasEq := equipped[slot]
		if !hasWin {
			continue
		}
		isItemSwap := !hasEq || eq.InstanceID != win.BaseItem.InstanceID
		isUpgraded := win.TargetItemLvl > win.BaseItem.ItemLevel
		if !isItemSwap && !isUpgraded {
			continue
		}
		sw := GearSwap{
			SlotName:    wowthing.SlotName(slot),
			ToItemID:    win.BaseItem.ItemID,
			ToItemName:  win.BaseItem.Name,
			ToItemLevel: win.TargetItemLvl,
			IsItemSwap:  isItemSwap,
			IsUpgraded:  isUpgraded,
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

