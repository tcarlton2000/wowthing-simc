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

// IsHealerSpec returns true for the 7 retail World of Warcraft healing specializations supported by QE Live.
func IsHealerSpec(specID int) bool {
	switch specID {
	case 65, // Holy Paladin
		105,  // Restoration Druid
		256,  // Discipline Priest
		257,  // Holy Priest
		264,  // Restoration Shaman
		270,  // Mistweaver Monk
		1468: // Preservation Evoker
		return true
	default:
		return false
	}
}

// CheckQEVersion verifies that the Node.js runtime and bundled QE Live runner script are available.
func (r *Runner) CheckQEVersion(ctx context.Context) (string, error) {
	if strings.TrimSpace(r.QERunnerScript) == "" {
		return "", fmt.Errorf("QE_RUNNER_SCRIPT is not configured")
	}
	if _, err := os.Stat(r.QERunnerScript); err != nil {
		return "", fmt.Errorf("QE runner bundle %q not found: %w", r.QERunnerScript, err)
	}
	nodeBin := r.NodeBin
	if nodeBin == "" {
		nodeBin = "node"
	}
	binPath, err := exec.LookPath(nodeBin)
	if err != nil {
		return "", fmt.Errorf("node binary %q not found on PATH: %w", nodeBin, err)
	}

	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, binPath, r.QERunnerScript, "--version")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", context.Canceled
		}
		return "", fmt.Errorf("qe-runner probe failed: %w (%s)", err, text)
	}
	return text, nil
}

type qeCandidatePayload struct {
	ID    string   `json:"id"`
	Lines []string `json:"lines"`
}

type qeRunnerRequest struct {
	CharacterName string               `json:"characterName"`
	SpecID        int                  `json:"specId"`
	SpecName      string               `json:"specName"`
	HeroTreeName  string               `json:"heroTreeName,omitempty"`
	Race          string               `json:"race,omitempty"`
	Region        string               `json:"region,omitempty"`
	Realm         string               `json:"realm,omitempty"`
	ContentType   string               `json:"contentType"`
	Baseline      []string             `json:"baseline"`
	Candidates    []qeCandidatePayload `json:"candidates"`
}

type qeRunnerResponse struct {
	Engine          string             `json:"engine"`
	Metric          string             `json:"metric"`
	ContentType     string             `json:"contentType"`
	ModelName       string             `json:"modelName"`
	BaselineScore   float64            `json:"baselineScore"`
	CandidateScores map[string]float64 `json:"candidateScores"`
	Warnings        []string           `json:"warnings,omitempty"`
}

func (r *Runner) runQEOptimization(
	ctx context.Context,
	char wowthing.CharacterProfile,
	rules upgrades.SeasonRules,
	settings SimSettings,
	opts OptimizeOptions,
	notify ProgressCallback,
	start time.Time,
) (*OptimizationResult, error) {
	if !IsHealerSpec(char.ActiveSpecID) {
		return nil, fmt.Errorf("QE Live healing optimization is only available for healing specializations (got %s)", char.SpecName)
	}
	if _, err := r.CheckQEVersion(ctx); err != nil {
		return nil, fmt.Errorf("QE Live healing engine is not available: %w", err)
	}

	heroTreeName := ""
	for _, sp := range char.AvailableSpecs {
		if sp.SpecID == char.ActiveSpecID && sp.HeroTreeName != "" {
			heroTreeName = sp.HeroTreeName
			break
		}
	}

	buildBaselineSlots := func(c wowthing.CharacterProfile) map[int]upgrades.UpgradedItem {
		slots := make(map[int]upgrades.UpgradedItem, len(c.EquippedItems))
		for slot, it := range c.EquippedItems {
			rank := 0
			if it.Upgrade != nil {
				rank = it.Upgrade.CurrentRank
			}
			slots[slot] = upgrades.UpgradedItem{
				BaseItem:       it,
				TargetRank:     rank,
				TargetItemLvl:  it.ItemLevel,
				TargetBonusIDs: append([]int(nil), it.BonusIDs...),
			}
		}
		return slots
	}

	// Stage 0 per-slot HPS screening when search space is large so QE Live gets real per-item
	// secondary stat, trinket, and tier weights before cross-slot beam pruning.
	var variantHPS map[string]float64
	estSpace := EstimateRawSearchSpace(char, rules, opts)
	if estSpace > 120 {
		stage0Char := Stage0ReferenceCharacter(char, rules, opts)
		screenCands, candToVariant := BuildSingleSlotScreenCandidates(stage0Char, rules, opts)
		if len(screenCands) > 0 {
			notify(fmt.Sprintf("stage 0 per-slot healing screening (%d variants)", len(screenCands)), 12, estSpace)
			screenPayload := qeRunnerRequest{
				CharacterName: stage0Char.Name,
				SpecID:        stage0Char.ActiveSpecID,
				SpecName:      stage0Char.SpecName,
				HeroTreeName:  heroTreeName,
				Race:          stage0Char.RaceName,
				Region:        strings.ToUpper(stage0Char.Region),
				Realm:         stage0Char.RealmName,
				ContentType:   settings.ContentType,
				Baseline:      formatLoadoutLines(buildBaselineSlots(stage0Char)),
				Candidates:    make([]qeCandidatePayload, 0, len(screenCands)),
			}
			for _, sc := range screenCands {
				screenPayload.Candidates = append(screenPayload.Candidates, qeCandidatePayload{
					ID:    sc.ID,
					Lines: formatLoadoutLines(sc.Slots),
				})
			}
			if screenResp, err := r.execQERunner(ctx, screenPayload); err == nil && screenResp.BaselineScore > 0 {
				variantHPS = make(map[string]float64, len(candToVariant))
				for cid, vk := range candToVariant {
					if score, ok := screenResp.CandidateScores[cid]; ok && score > 0 {
						variantHPS[vk] = score - screenResp.BaselineScore
					}
				}
			}
		}
	}

	notify("enumerating legal healing loadouts", 25, 0)
	gen := GenerateLegalLoadoutsWithScores(char, rules, opts, variantHPS)
	if len(gen.Candidates) == 0 {
		return nil, fmt.Errorf("no legal gear loadouts could be constructed for %s", char.Name)
	}

	totalCombos := len(gen.Candidates)
	notify(fmt.Sprintf("evaluating %d healing loadouts with QE Live (%s)", totalCombos, settings.ContentType), 45, totalCombos)

	baselineSlots := buildBaselineSlots(char)

	payload := qeRunnerRequest{
		CharacterName: char.Name,
		SpecID:        char.ActiveSpecID,
		SpecName:      char.SpecName,
		HeroTreeName:  heroTreeName,
		Race:          char.RaceName,
		Region:        strings.ToUpper(char.Region),
		Realm:         char.RealmName,
		ContentType:   settings.ContentType,
		Baseline:      formatLoadoutLines(baselineSlots),
		Candidates:    make([]qeCandidatePayload, 0, len(gen.Candidates)),
	}
	for _, cand := range gen.Candidates {
		payload.Candidates = append(payload.Candidates, qeCandidatePayload{
			ID:    cand.ID,
			Lines: formatLoadoutLines(cand.Slots),
		})
	}

	qeResp, err := r.execQERunner(ctx, payload)
	if err != nil {
		return nil, err
	}

	notify("ranking healing loadouts", 90, totalCombos)

	ranked := make([]RankedLoadout, 0, len(gen.Candidates)+1)
	ranked = append(ranked, RankedLoadout{
		CandidateID: "baseline",
		MeanDPS:     qeResp.BaselineScore,
		DPSDelta:    0,
		DPSDeltaPct: 0,
		Swaps:       []GearSwap{},
		Budget: upgrades.BudgetSummary{
			Affordable:  true,
			CrestsSpent: map[int]int{},
		},
	})

	for _, cand := range gen.Candidates {
		score, ok := qeResp.CandidateScores[cand.ID]
		if !ok || score <= 0 {
			continue
		}
		delta := score - qeResp.BaselineScore
		deltaPct := 0.0
		if qeResp.BaselineScore > 0 {
			deltaPct = (delta / qeResp.BaselineScore) * 100.0
		}
		swaps := computeSwaps(char.EquippedItems, cand.Slots)
		if len(swaps) == 0 && cand.Budget.TotalGoldCost == 0 && cand.Budget.CatalystChargesSpent == 0 {
			continue
		}
		ranked = append(ranked, RankedLoadout{
			CandidateID: cand.ID,
			MeanDPS:     score,
			DPSDelta:    delta,
			DPSDeltaPct: deltaPct,
			Swaps:       swaps,
			Budget:      cand.Budget,
		})
	}

	bagFodderOpts := opts.BagFodder.Sanitize()
	if opts.Mode != upgrades.ModeAllCurrency {
		bagFodderOpts = upgrades.BagFodderOptions{Mode: upgrades.BagFodderOff}
	}
	preferFodderSavings := bagFodderOpts.IsPreferSavings()

	sort.SliceStable(ranked, func(i, j int) bool {
		if preferFodderSavings {
			iNonLoss := ranked[i].MeanDPS >= qeResp.BaselineScore-1e-6
			jNonLoss := ranked[j].MeanDPS >= qeResp.BaselineScore-1e-6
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

	slotsByID := make(map[string]map[int]upgrades.UpgradedItem, len(gen.Candidates)+1)
	slotsByID["baseline"] = baselineSlots
	for _, cand := range gen.Candidates {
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
		Engine:                      "qe-live",
		Metric:                      "hps",
		ModelName:                   qeResp.ModelName,
		ContentType:                 qeResp.ContentType,
		BaselineDPS:                 qeResp.BaselineScore,
		Winning:                     ranked[0],
		TopCandidates:               topN,
		TotalCombinations:           totalCombos,
		RawSearchSpace:              gen.RawSearchSpace,
		Pruned:                      gen.Pruned,
		PruneExplanation:            gen.PruneExplanation,
		Warnings:                    qeResp.Warnings,
		BagCleanup:                  bagCleanup,
		BagCleanupCrossCheckedSpecs: opts.CrossSpec.SpecNames,
		DurationMs:                  time.Since(start).Milliseconds(),
	}, nil
}

func formatLoadoutLines(slots map[int]upgrades.UpgradedItem) []string {
	lines := make([]string, 0, len(slots))
	for _, slot := range equippedSlotOrder {
		u, ok := slots[slot]
		if !ok || u.BaseItem.ItemID <= 0 {
			continue
		}
		slotKey := wowthing.SlotName(slot)
		if slotKey == "" {
			continue
		}
		lines = append(lines, formatUpgradedItemLine(slotKey, u))
	}
	return lines
}

func (r *Runner) execQERunner(ctx context.Context, payload qeRunnerRequest) (*qeRunnerResponse, error) {
	tmpDir, err := os.MkdirTemp("", "wowthing-qe-*")
	if err != nil {
		return nil, fmt.Errorf("create temp qe directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	reqBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode qe request: %w", err)
	}
	inputPath := filepath.Join(tmpDir, "request.json")
	if err := os.WriteFile(inputPath, reqBytes, 0o600); err != nil {
		return nil, fmt.Errorf("write qe request: %w", err)
	}

	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	nodeBin := r.NodeBin
	if nodeBin == "" {
		nodeBin = "node"
	}
	cmd := exec.Command(nodeBin, r.QERunnerScript, inputPath)
	cmd.Dir = tmpDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start qe-runner: %w", err)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	select {
	case <-runCtx.Done():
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
		return nil, fmt.Errorf("QE Live healing optimization timed out after %s", timeout)

	case err := <-waitDone:
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		if err != nil {
			diag := strings.TrimSpace(stderrBuf.String())
			if len(diag) > 1000 {
				diag = diag[len(diag)-1000:]
			}
			return nil, fmt.Errorf("qe-runner exited with error (%w): %s", err, diag)
		}
	}

	var resp qeRunnerResponse
	if err := json.Unmarshal(stdoutBuf.Bytes(), &resp); err != nil {
		return nil, fmt.Errorf("parse qe-runner output: %w", err)
	}
	return &resp, nil
}

