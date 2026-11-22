package simc

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

// SimcTalentDef represents a single talent definition parsed from `simc spell_query=talent.class=<cls>`.
type SimcTalentDef struct {
	EntryID int
	NodeID  int
	SpellID int
	SpecID  int
	MaxRank int
	Tree    string // "class", "spec", "hero", "selection"
}

var (
	talentCacheMu sync.RWMutex
	talentCache   = make(map[string][]SimcTalentDef)
	specIDParenRe = regexp.MustCompile(`\((\d+)\)`)
)

// ValidateTalentHash runs a fast (~30ms) dry-check with the bundled simc binary to verify
// that char.TalentLoadoutCode is accepted by the current SimulationCraft patch's talent tree.
func (r *Runner) ValidateTalentHash(ctx context.Context, char wowthing.CharacterProfile) error {
	if strings.TrimSpace(char.TalentLoadoutCode) == "" {
		return nil
	}
	if _, err := exec.LookPath(r.SimcBin); err != nil {
		// If simc binary isn't installed (e.g. local dev without Docker), skip validation.
		return nil
	}

	tmpDir, err := os.MkdirTemp("", "wowthing-simc-tval-*")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(tmpDir)

	var b strings.Builder
	probe := char
	probe.FallbackClassTalents = ""
	probe.FallbackSpecTalents = ""
	probe.FallbackHeroTalents = ""
	writeHeader(&b, probe)
	b.WriteString("iterations=1\nmax_time=10\nreport_details=0\n")

	inputPath := filepath.Join(tmpDir, "validate.simc")
	if err := os.WriteFile(inputPath, []byte(b.String()), 0o600); err != nil {
		return nil
	}

	valCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(valCtx, r.SimcBin, inputPath)
	cmd.Dir = tmpDir
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderrBuf.String())
		// Only treat explicit talent/hash initialization errors as invalid talent hash.
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "hash") ||
			strings.Contains(lower, "talent") ||
			strings.Contains(lower, "choice node") ||
			strings.Contains(lower, "trait") {
			return fmt.Errorf("%s", errorLine(msg))
		}
	}
	return nil
}

// ConvertNodesToSimcTalents maps wowthing's raw [nodeId, rank, spellId] talent list against
// the bundled SimulationCraft binary's live talent definitions (`spell_query=talent.class=<class>`).
// This preserves a character's real talent selections even when a WoW patch alters the base64 tree hash.
func (r *Runner) ConvertNodesToSimcTalents(
	ctx context.Context,
	classSlug string,
	specID int,
	nodes []wowthing.TalentNode,
) (classTalents, specTalents, heroTalents string, matched, skipped int, err error) {
	if len(nodes) == 0 {
		return "", "", "", 0, 0, fmt.Errorf("character has no raw talent nodes to convert")
	}
	defs, err := r.loadClassTalentDefs(ctx, classSlug)
	if err != nil {
		return "", "", "", 0, 0, err
	}

	// Build lookup maps: (nodeId, spellId) -> def, spellId -> []def, nodeId -> []def.
	type nodeSpellKey struct{ nodeID, spellID int }
	byNodeSpell := make(map[nodeSpellKey]SimcTalentDef, len(defs))
	bySpell := make(map[int][]SimcTalentDef, len(defs))
	byNode := make(map[int][]SimcTalentDef, len(defs))

	for _, d := range defs {
		if d.Tree != "class" && d.Tree != "spec" && d.Tree != "hero" {
			continue
		}
		if d.SpecID != 0 && specID != 0 && d.SpecID != specID {
			continue
		}
		byNodeSpell[nodeSpellKey{d.NodeID, d.SpellID}] = d
		if d.SpellID > 0 {
			bySpell[d.SpellID] = append(bySpell[d.SpellID], d)
		}
		if d.NodeID > 0 {
			byNode[d.NodeID] = append(byNode[d.NodeID], d)
		}
	}

	var classParts, specParts, heroParts []string
	seenEntry := make(map[int]bool, len(nodes))

	for _, n := range nodes {
		if n.Rank <= 0 {
			continue
		}
		var def SimcTalentDef
		found := false

		// 1. Exact (nodeId, spellId) match
		if d, ok := byNodeSpell[nodeSpellKey{n.NodeID, n.SpellID}]; ok {
			def, found = d, true
		}
		// 2. Fallback: exact spellId match (handles moved nodes across patches)
		if !found && n.SpellID > 0 {
			if list := bySpell[n.SpellID]; len(list) > 0 {
				def, found = list[0], true
			}
		}
		// 3. Fallback: single-entry nodeId match (handles choice node -> single node conversion like Burning Rush 71949!)
		if !found && n.NodeID > 0 {
			if list := byNode[n.NodeID]; len(list) == 1 {
				def, found = list[0], true
			}
		}

		if !found || def.EntryID <= 0 || seenEntry[def.EntryID] {
			skipped++
			continue
		}
		seenEntry[def.EntryID] = true

		rank := n.Rank
		if def.MaxRank > 0 && rank > def.MaxRank {
			rank = def.MaxRank
		}
		token := fmt.Sprintf("%d:%d", def.EntryID, rank)
		switch def.Tree {
		case "class":
			classParts = append(classParts, token)
		case "spec":
			specParts = append(specParts, token)
		case "hero":
			heroParts = append(heroParts, token)
		}
		matched++
	}

	if matched == 0 {
		return "", "", "", 0, skipped, fmt.Errorf("no talent nodes matched current SimulationCraft definitions")
	}

	return strings.Join(classParts, "/"), strings.Join(specParts, "/"), strings.Join(heroParts, "/"), matched, skipped, nil
}

func (r *Runner) loadClassTalentDefs(ctx context.Context, classSlug string) ([]SimcTalentDef, error) {
	cls := sanitizeSimcToken(classSlug)
	if cls == "" {
		return nil, fmt.Errorf("missing class slug for talent query")
	}

	talentCacheMu.RLock()
	if cached, ok := talentCache[cls]; ok {
		talentCacheMu.RUnlock()
		return cached, nil
	}
	talentCacheMu.RUnlock()

	qCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(qCtx, r.SimcBin, "spell_query=talent.class="+cls)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("simc talent spell_query failed: %w", err)
	}

	defs := parseSpellQueryTalents(string(out))
	if len(defs) == 0 {
		return nil, fmt.Errorf("simc spell_query returned 0 talents for class %s", cls)
	}

	talentCacheMu.Lock()
	talentCache[cls] = defs
	talentCacheMu.Unlock()
	return defs, nil
}

// parseSpellQueryTalents parses the block output of `simc spell_query=talent.class=<class>`.
func parseSpellQueryTalents(output string) []SimcTalentDef {
	var defs []SimcTalentDef
	var cur SimcTalentDef
	inBlock := false

	flush := func() {
		if inBlock && cur.EntryID > 0 {
			defs = append(defs, cur)
		}
		cur = SimcTalentDef{}
		inBlock = false
	}

	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			flush()
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		val := strings.TrimSpace(line[colon+1:])

		switch key {
		case "Name":
			flush()
			inBlock = true
		case "Entry":
			cur.EntryID, _ = strconv.Atoi(val)
		case "Node":
			cur.NodeID, _ = strconv.Atoi(val)
		case "Spell":
			cur.SpellID, _ = strconv.Atoi(val)
		case "Max Rank":
			cur.MaxRank, _ = strconv.Atoi(val)
		case "Tree":
			// e.g. "class (1)", "spec (2)", "hero (3)", "selection (4)"
			if sp := strings.IndexByte(val, ' '); sp > 0 {
				cur.Tree = strings.ToLower(val[:sp])
			} else {
				cur.Tree = strings.ToLower(val)
			}
		case "Spec":
			if m := specIDParenRe.FindStringSubmatch(val); len(m) == 2 {
				cur.SpecID, _ = strconv.Atoi(m[1])
			}
		}
	}
	flush()
	return defs
}

func errorLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for _, line := range lines {
		if t := strings.TrimSpace(line); strings.Contains(strings.ToLower(t), "error") {
			return t
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return t
		}
	}
	return s
}

