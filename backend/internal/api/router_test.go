package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/config"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/db"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/simc"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

func setupTestAPI(t *testing.T, simcScript string) (*httptest.Server, *db.Store, func()) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}

	tmpDir := t.TempDir()
	fakeSimc := filepath.Join(tmpDir, "fake-simc")
	if err := os.WriteFile(fakeSimc, []byte(simcScript), 0o755); err != nil {
		t.Fatalf("write fake-simc: %v", err)
	}

	rioMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"talentLoadout":{"loadout_text":"CcE_API_FALLBACK"}}`))
	}))

	wtMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "static-enUS"):
			w.Write([]byte(`{"rawRealms":[],"rawCurrencies":[],"rawItems":[]}`))
		case strings.Contains(r.URL.Path, "item-enUS"):
			w.Write([]byte(`{"names":[],"rawItems":[],"rawItemBonuses":[],"itemBonusListGroups":{},"limitCategories":{},"itemStrings":[]}`))
		case strings.Contains(r.URL.Path, "/forbiddenuser/"):
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	cfg := config.Config{
		SimcBin:         fakeSimc,
		SimcThreads:     2,
		SimcTimeout:     10 * time.Second,
		MaxCombinations: 200,
	}
	resolver := wowthing.NewTalentResolver(rioMock.Client(), rioMock.URL, "", "")
	wtClient := wowthing.NewClient(wtMock.URL, 5*time.Second, store, resolver)
	runner := &simc.Runner{SimcBin: fakeSimc, Threads: 2, Timeout: 10 * time.Second}
	rules := upgrades.DefaultMidnightSeason2Rules()

	srv := NewServer(cfg, store, wtClient, runner, rules)
	ts := httptest.NewServer(srv.Handler())

	cleanup := func() {
		ts.Close()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		wtMock.Close()
		rioMock.Close()
		_ = store.Close()
	}
	return ts, store, cleanup
}

func TestAPI_HealthPrepareAndAsyncSimLifecycle(t *testing.T) {
	script := `#!/bin/sh
if [ "$1" = "display_build=1" ]; then
  echo "SimulationCraft 1200-01"
  exit 0
fi
JSON_OUT=$(grep '^json2=' "$1" | head -n1 | cut -d= -f2-)
cat <<'EOF' > "$JSON_OUT"
{
  "sim": {
    "players": [{"name": "Arthas", "collected_data": {"dps": {"mean": 90000.0}}}],
    "profilesets": {"results": [{"name": "c_1", "mean": 95000.0}]}
  }
}
EOF
exit 0
`
	ts, _, cleanup := setupTestAPI(t, script)
	defer cleanup()

	// 1. /api/health
	res, err := http.Get(ts.URL + "/api/health")
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("health check failed: status=%v err=%v", res, err)
	}
	var health map[string]any
	_ = json.NewDecoder(res.Body).Decode(&health)
	_ = res.Body.Close()
	if health["dbOk"] != true || health["simcOk"] != true {
		t.Fatalf("unexpected health payload: %+v", health)
	}

	// 2. Invalid username returns 400 INVALID_USERNAME
	badResp, err := http.Post(ts.URL+"/api/wowthing/user", "application/json", strings.NewReader(`{"username":"bad user!"}`))
	if err != nil || badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid username, got %v err=%v", badResp, err)
	}
	_ = badResp.Body.Close()

	// 3. POST /api/character/prepare resolves missing talents via Raider.IO and returns raw .simc
	char := wowthing.CharacterProfile{
		ID: 1, Name: "Arthas", RealmName: "Illidan", RealmSlug: "illidan", Region: "us",
		Level: 90, ClassID: 1, ClassSlug: "warrior", RaceSlug: "human", ActiveSpecID: 71, SpecSlug: "arms", Role: "attack",
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead: {InstanceID: "eq-1", Source: "equipped", Slot: wowthing.SlotHead, ItemID: 200001, Name: "Helm", ItemLevel: 300, InventoryType: wowthing.InvHead, ClassID: 4, SubclassID: 4},
		},
		BagItems: []wowthing.GearItem{
			{InstanceID: "bag-1", Source: "bag", Slot: 1, ItemID: 200002, Name: "Better Helm", ItemLevel: 310, InventoryType: wowthing.InvHead, ClassID: 4, SubclassID: 4},
		},
	}
	prepBody, _ := json.Marshal(map[string]any{"character": char})
	prepRes, err := http.Post(ts.URL+"/api/character/prepare", "application/json", bytes.NewReader(prepBody))
	if err != nil || prepRes.StatusCode != http.StatusOK {
		t.Fatalf("prepare failed: %v err=%v", prepRes, err)
	}
	var prepData struct {
		Character wowthing.CharacterProfile `json:"character"`
		RawSimc   string                    `json:"rawSimc"`
	}
	_ = json.NewDecoder(prepRes.Body).Decode(&prepData)
	_ = prepRes.Body.Close()
	if prepData.Character.TalentLoadoutCode != "CcE_API_FALLBACK" || !strings.Contains(prepData.RawSimc, "talents=CcE_API_FALLBACK") {
		t.Fatalf("expected fallback talent in rawSimc, got %+v", prepData)
	}

	// 3b. POST /api/character/prepare with selectedSpecId switches spec, role, and talents cleanly.
	specSwitchChar := prepData.Character
	specSwitchChar.AvailableSpecs = []wowthing.SpecBuild{
		{SpecID: 71, SpecName: "Arms", SpecSlug: "arms", Role: "attack", HeroTreeName: "Slayer", LoadoutCode: "CcE_ARMS", Source: "battlenet", IsActive: true},
		{SpecID: 73, SpecName: "Protection", SpecSlug: "protection", Role: "tank", HeroTreeName: "Mountain Thane", LoadoutCode: "CkE_PROT", Source: "battlenet", IsActive: false},
	}
	swBody, _ := json.Marshal(map[string]any{"character": specSwitchChar, "selectedSpecId": 73})
	swRes, err := http.Post(ts.URL+"/api/character/prepare", "application/json", bytes.NewReader(swBody))
	if err != nil || swRes.StatusCode != http.StatusOK {
		t.Fatalf("spec switch prepare failed: %v err=%v", swRes, err)
	}
	var swData struct {
		Character wowthing.CharacterProfile `json:"character"`
		RawSimc   string                    `json:"rawSimc"`
	}
	_ = json.NewDecoder(swRes.Body).Decode(&swData)
	_ = swRes.Body.Close()
	if swData.Character.ActiveSpecID != 73 || swData.Character.Role != "tank" || !strings.Contains(swData.RawSimc, "spec=protection") || !strings.Contains(swData.RawSimc, "talents=CkE_PROT") {
		t.Fatalf("expected switched Protection spec + tank role + CkE_PROT talents, got spec=%d role=%s simc=\n%s",
			swData.Character.ActiveSpecID, swData.Character.Role, swData.RawSimc)
	}

	// 4. POST /api/sims creates async job and completes in SQLite
	simBody, _ := json.Marshal(map[string]any{
		"character": prepData.Character,
		"mode":      "existing",
		"settings":  simc.DefaultSimSettings(),
	})
	createRes, err := http.Post(ts.URL+"/api/sims", "application/json", bytes.NewReader(simBody))
	if err != nil || createRes.StatusCode != http.StatusAccepted {
		t.Fatalf("create sim failed: %v err=%v", createRes, err)
	}
	var created struct {
		Job db.SimJob `json:"job"`
	}
	_ = json.NewDecoder(createRes.Body).Decode(&created)
	_ = createRes.Body.Close()

	// Poll until completed
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pollRes, err := http.Get(ts.URL + "/api/sims/" + created.Job.ID)
		if err != nil {
			t.Fatalf("poll sim: %v", err)
		}
		var polled struct {
			Job    db.SimJob                `json:"job"`
			Result *simc.OptimizationResult `json:"result"`
		}
		_ = json.NewDecoder(pollRes.Body).Decode(&polled)
		_ = pollRes.Body.Close()
		if polled.Job.Status == db.JobStatusCompleted {
			if polled.Result == nil || polled.Result.Winning.MeanDPS != 95000.0 {
				t.Fatalf("unexpected completed result: %+v", polled.Result)
			}
			return
		}
		if polled.Job.Status == db.JobStatusFailed {
			t.Fatalf("sim job failed unexpectedly: %s", polled.Job.ErrorMessage)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for sim job to complete")
}

func TestAPI_SecurityGuardsAndCancelledJobImmutability(t *testing.T) {
	script := `#!/bin/sh
echo "SimulationCraft 1200-01"
exit 0
`
	ts, store, cleanup := setupTestAPI(t, script)
	defer cleanup()

	// 1. CORS origin prefix bypass must not receive ACAO and must be blocked on POST.
	for _, badOrigin := range []string{"http://localhost:80.evil.com", "http://127.0.0.1:80@evil.com", "https://evil.example"} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/wowthing/user", strings.NewReader(`{"username":"validuser"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", badOrigin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST with bad origin %s failed: %v", badOrigin, err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for Origin %s, got %d", badOrigin, resp.StatusCode)
		}
		if acao := resp.Header.Get("Access-Control-Allow-Origin"); acao != "" {
			t.Fatalf("expected empty ACAO for %s, got %q", badOrigin, acao)
		}
		_ = resp.Body.Close()
	}

	// 2. Cross-site Sec-Fetch-Site POST is blocked with 403; text/plain POST is blocked with 415.
	csrfReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/wowthing/user", strings.NewReader(`{"username":"validuser"}`))
	csrfReq.Header.Set("Content-Type", "application/json")
	csrfReq.Header.Set("Sec-Fetch-Site", "cross-site")
	csrfResp, err := http.DefaultClient.Do(csrfReq)
	if err != nil || csrfResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site: cross-site, got %v err=%v", csrfResp, err)
	}
	_ = csrfResp.Body.Close()

	plainResp, err := http.Post(ts.URL+"/api/wowthing/user", "text/plain", strings.NewReader(`{"username":"validuser"}`))
	if err != nil || plainResp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain POST, got %v err=%v", plainResp, err)
	}
	_ = plainResp.Body.Close()

	// 3. SSRF region injection and SimC classSlug directive injection are rejected with 400.
	for _, payload := range []string{
		`{"character":{"name":"Arthas","region":"attacker.example?","realmSlug":"illidan","classSlug":"warrior"}}`,
		`{"character":{"name":"Arthas","region":"us","realmSlug":"../evil","classSlug":"warrior"}}`,
		`{"character":{"name":"/proc/self/environ","region":"us","realmSlug":"illidan","classSlug":"input"}}`,
	} {
		resp, err := http.Post(ts.URL+"/api/character/prepare", "application/json", strings.NewReader(payload))
		if err != nil || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for malicious payload %s, got %v err=%v", payload, resp, err)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("expected security headers on response, got %+v", resp.Header)
		}
		_ = resp.Body.Close()
	}

	// 4. SPA handler never leaks files or file-existence outside staticDir.
	staticDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<html>spa</html>"), 0o600)
	recExist := httptest.NewRecorder()
	spaFileHandler(staticDir).ServeHTTP(recExist, httptest.NewRequest(http.MethodGet, "/../../etc/passwd", nil))
	recMissing := httptest.NewRecorder()
	spaFileHandler(staticDir).ServeHTTP(recMissing, httptest.NewRequest(http.MethodGet, "/../../etc/nonexistent-wowthing-probe", nil))
	if strings.Contains(recExist.Body.String(), "root:") {
		t.Fatalf("SPA handler leaked /etc/passwd!")
	}
	if recExist.Code != recMissing.Code || recExist.Body.String() != recMissing.Body.String() {
		t.Fatalf("SPA handler revealed external file existence: exist=(%d,%q) missing=(%d,%q)",
			recExist.Code, recExist.Body.String(), recMissing.Code, recMissing.Body.String())
	}

	// 5. Cancelled SQLite job cannot be overwritten by late progress/complete/fail updates.
	ctx := context.Background()
	job := db.SimJob{
		ID: "cancel-race-1", CharacterName: "Arthas", RealmSlug: "illidan", Region: "us",
		SpecName: "Arms", UpgradeMode: "existing", Status: db.JobStatusRunning, Stage: "running",
	}
	if err := store.CreateJob(ctx, job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if err := store.FailJob(ctx, job.ID, db.JobStatusCancelled, "cancelled by user"); err != nil {
		t.Fatalf("FailJob(cancelled): %v", err)
	}
	_ = store.UpdateJobProgress(ctx, job.ID, db.JobStatusRunning, "late stage", 50, 10)
	_ = store.FailJob(ctx, job.ID, db.JobStatusFailed, "late exit error")
	_ = store.CompleteJob(ctx, job.ID, `{"baselineDps":1}`, 10)
	got, err := store.GetJob(ctx, job.ID)
	if err != nil || got == nil || got.Status != db.JobStatusCancelled {
		t.Fatalf("expected cancelled job to remain immutable, got %+v err=%v", got, err)
	}

	// 6. ListJobs omits resultJson blobs and handleGetSim avoids duplicating resultJson when result parses cleanly.
	doneJob := db.SimJob{
		ID: "payload-trim-1", CharacterName: "Arthas", RealmSlug: "illidan", Region: "us",
		SpecName: "Arms", UpgradeMode: "existing", Status: db.JobStatusRunning, Stage: "running",
	}
	if err := store.CreateJob(ctx, doneJob); err != nil {
		t.Fatalf("CreateJob doneJob: %v", err)
	}
	if err := store.CompleteJob(ctx, doneJob.ID, `{"baselineDps":123456,"winning":{"candidateId":"baseline","meanDps":123456}}`, 10); err != nil {
		t.Fatalf("CompleteJob: %v", err)
	}
	// Seed two additional completed jobs so we can verify GET /api/sims pagination.
	for _, extraID := range []string{"done-job-2", "done-job-3"} {
		extra := db.SimJob{
			ID: extraID, CharacterName: "Arthas", RealmSlug: "illidan", Region: "us",
			SpecName: "Arms", UpgradeMode: "existing", Status: db.JobStatusCompleted,
			Stage: "done", ProgressPct: 100, TotalCombinations: 5, SettingsJSON: "{}",
		}
		if err := store.CreateJob(ctx, extra); err != nil {
			t.Fatalf("CreateJob %s: %v", extraID, err)
		}
	}
	listResp, err := http.Get(ts.URL + "/api/sims?page=1&pageSize=2")
	if err != nil || listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sims failed: %v err=%v", listResp, err)
	}
	var listed struct {
		Jobs       []db.SimJob `json:"jobs"`
		Total      int         `json:"total"`
		Page       int         `json:"page"`
		PageSize   int         `json:"pageSize"`
		TotalPages int         `json:"totalPages"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listed)
	_ = listResp.Body.Close()
	if listed.Total < 3 || len(listed.Jobs) != 2 || listed.Page != 1 || listed.PageSize != 2 || listed.TotalPages < 2 {
		t.Fatalf("unexpected paginated GET /api/sims page 1: %+v", listed)
	}
	for _, j := range listed.Jobs {
		if j.ResultJSON != "" {
			t.Fatalf("expected ListJobs to omit resultJson, got %d bytes on %s", len(j.ResultJSON), j.ID)
		}
	}

	// Out-of-range page clamps cleanly to the last page.
	lastResp, err := http.Get(ts.URL + "/api/sims?page=99&pageSize=2")
	if err != nil || lastResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sims?page=99 failed: %v err=%v", lastResp, err)
	}
	var lastListed struct {
		Jobs       []db.SimJob `json:"jobs"`
		Total      int         `json:"total"`
		Page       int         `json:"page"`
		TotalPages int         `json:"totalPages"`
	}
	_ = json.NewDecoder(lastResp.Body).Decode(&lastListed)
	_ = lastResp.Body.Close()
	if lastListed.Page != lastListed.TotalPages || len(lastListed.Jobs) == 0 {
		t.Fatalf("expected out-of-range page to clamp to last page, got %+v", lastListed)
	}

	getResp, err := http.Get(ts.URL + "/api/sims/" + doneJob.ID)
	if err != nil || getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sims/{id} failed: %v err=%v", getResp, err)
	}
	var detail struct {
		Job    db.SimJob                `json:"job"`
		Result *simc.OptimizationResult `json:"result"`
	}
	_ = json.NewDecoder(getResp.Body).Decode(&detail)
	_ = getResp.Body.Close()
	if detail.Result == nil || detail.Result.BaselineDPS != 123456 {
		t.Fatalf("expected parsed result in GET /api/sims/{id}, got %+v", detail.Result)
	}
	if detail.Job.ResultJSON != "" {
		t.Fatalf("expected redundant job.resultJson to be omitted when result is present")
	}

	// 7. filterAchievements strips unrelated achievements while retaining configured Warband IDs.
	filtered := filterAchievements(map[int]int64{100: 1700000000, 200: 1700000001}, map[int]bool{200: true})
	if len(filtered) != 1 || filtered[200] != 1700000001 {
		t.Fatalf("expected only achievement 200 retained, got %+v", filtered)
	}
	if nilFiltered := filterAchievements(map[int]int64{100: 1700000000}, nil); nilFiltered != nil {
		t.Fatalf("expected nil map when no relevant achievements configured, got %+v", nilFiltered)
	}
}

func TestAPI_HealthProbeCaching(t *testing.T) {
	counterFile := filepath.Join(t.TempDir(), "probe.count")
	script := "#!/bin/sh\necho x >> " + counterFile + "\necho 'SimulationCraft 1200-01'\nexit 0\n"
	ts, _, cleanup := setupTestAPI(t, script)
	defer cleanup()

	for i := 0; i < 3; i++ {
		resp, err := http.Get(ts.URL + "/api/health")
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("health[%d] failed: %v err=%v", i, resp, err)
		}
		_ = resp.Body.Close()
	}
	raw, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatalf("read probe counter: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected simc version probe to be cached across 3 health checks, ran %d times", len(lines))
	}
}

func TestAPI_ValidationEndpointsCancelAndTalentFallbacks(t *testing.T) {
	// Mock simc script that:
	// - rejects BAD_HASH with a talent error, accepts GOOD_NODE_TALENTS or class_talents,
	// - returns spell_query talent definitions,
	// - sleeps briefly on actual sim runs so /cancel can race cleanly.
	script := `#!/bin/sh
if [ "$1" = "display_build=1" ]; then
  echo "SimulationCraft 1200-01"
  exit 0
fi
if echo "$1" | grep -q '^spell_query='; then
  cat <<'EOF'
Name     : Mortal Strike
Entry    : 1001
Node     : 501
Spell    : 12294
Max Rank : 1
Tree     : spec (2)
Spec     : Arms (71)

Name     : Impale
Entry    : 1002
Node     : 502
Spell    : 383155
Max Rank : 1
Tree     : class (1)
EOF
  exit 0
fi
if grep -q 'talents=STALE_BAD_HASH' "$1"; then
  echo "Error: Invalid talent hash" >&2
  exit 81
fi
if grep -q '^json2=' "$1"; then
  sleep 0.4
  JSON_OUT=$(grep '^json2=' "$1" | head -n1 | cut -d= -f2-)
  echo '{"sim":{"players":[{"name":"Arthas","collected_data":{"dps":{"mean":90000}}}],"profilesets":{"results":[]}}}' > "$JSON_OUT"
  exit 0
fi
exit 0
`
	ts, _, cleanup := setupTestAPI(t, script)
	defer cleanup()

	// 1. GET /api/upgrade-rules
	rulesResp, err := http.Get(ts.URL + "/api/upgrade-rules")
	if err != nil || rulesResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/upgrade-rules failed: %v err=%v", rulesResp, err)
	}
	_ = rulesResp.Body.Close()

	// 2. GET /api/sims/nonexistent & POST /api/sims/nonexistent/cancel -> 404
	notFoundGet, _ := http.Get(ts.URL + "/api/sims/does-not-exist")
	if notFoundGet.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on missing job get, got %d", notFoundGet.StatusCode)
	}
	_ = notFoundGet.Body.Close()

	notFoundCancel, _ := http.Post(ts.URL+"/api/sims/does-not-exist/cancel", "application/json", nil)
	if notFoundCancel.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on missing job cancel, got %d", notFoundCancel.StatusCode)
	}
	_ = notFoundCancel.Body.Close()

	// 3. POST /api/wowthing/user -> 404 USER_NOT_FOUND & 401 AUTH_FORBIDDEN from wtMock
	wtNotFound, _ := http.Post(ts.URL+"/api/wowthing/user", "application/json", strings.NewReader(`{"username":"missinguser"}`))
	if wtNotFound.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for missing wowthing user, got %d", wtNotFound.StatusCode)
	}
	_ = wtNotFound.Body.Close()

	wtForbidden, _ := http.Post(ts.URL+"/api/wowthing/user", "application/json", strings.NewReader(`{"username":"forbiddenuser","sessionCookie":"badtoken"}`))
	if wtForbidden.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forbidden private wowthing user, got %d", wtForbidden.StatusCode)
	}
	_ = wtForbidden.Body.Close()

	// 4. POST /api/sims validation guards: no equipped gear, invalid mode, qe-live for non-healer, tank DungeonSlice.
	baseChar := wowthing.CharacterProfile{
		ID: 1, Name: "Arthas", RealmName: "Illidan", RealmSlug: "illidan", Region: "us",
		Level: 90, ClassID: 1, ClassSlug: "warrior", RaceSlug: "human", ActiveSpecID: 71, SpecSlug: "arms", Role: "tank",
		EquippedItems: map[int]wowthing.GearItem{
			wowthing.SlotHead: {InstanceID: "eq-1", Source: "equipped", Slot: wowthing.SlotHead, ItemID: 200001, Name: "Helm", ItemLevel: 300, InventoryType: wowthing.InvHead, ClassID: 4, SubclassID: 4},
		},
	}
	noGearChar := baseChar
	noGearChar.EquippedItems = nil
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"no equipped gear", map[string]any{"character": noGearChar, "mode": "existing"}},
		{"invalid mode", map[string]any{"character": baseChar, "mode": "free-mythic"}},
		{"qe-live non-healer", map[string]any{"character": baseChar, "mode": "existing", "settings": map[string]any{"engine": "qe-live"}}},
		{"tank dungeon slice", map[string]any{"character": baseChar, "mode": "existing", "settings": map[string]any{"fightStyle": "DungeonSlice"}}},
		{"dh dungeon slice without override", map[string]any{
			"character": wowthing.CharacterProfile{
				ID: 2, Name: "Demanda", RealmName: "Thunderhorn", RealmSlug: "thunderhorn", Region: "us",
				Level: 90, ClassID: 12, ClassSlug: "demonhunter", RaceSlug: "night_elf", ActiveSpecID: 1480, SpecSlug: "devourer", Role: "spell",
				EquippedItems: baseChar.EquippedItems,
			},
			"mode":     "existing",
			"settings": map[string]any{"fightStyle": "DungeonSlice"},
		}},
	} {
		raw, _ := json.Marshal(tc.body)
		resp, err := http.Post(ts.URL+"/api/sims", "application/json", bytes.NewReader(raw))
		if err != nil || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %v err=%v", tc.name, resp, err)
		}
		_ = resp.Body.Close()
	}

	// 5. Stale wowthing talent hash triggers refresh via Raider.IO (or node conversion / default fallback).
	staleChar := baseChar
	staleChar.Role = "attack"
	staleChar.TalentLoadoutCode = "STALE_BAD_HASH"
	staleChar.TalentSource = "wowthing"
	staleChar.TalentNodes = []wowthing.TalentNode{
		{NodeID: 501, Rank: 1, SpellID: 12294},
		{NodeID: 502, Rank: 1, SpellID: 383155},
	}
	prepRaw, _ := json.Marshal(map[string]any{"character": staleChar})
	prepResp, err := http.Post(ts.URL+"/api/character/prepare", "application/json", bytes.NewReader(prepRaw))
	if err != nil || prepResp.StatusCode != http.StatusOK {
		t.Fatalf("prepare stale hash failed: %v err=%v", prepResp, err)
	}
	var prepOut struct {
		Character wowthing.CharacterProfile `json:"character"`
	}
	_ = json.NewDecoder(prepResp.Body).Decode(&prepOut)
	_ = prepResp.Body.Close()
	if prepOut.Character.TalentLoadoutCode != "CcE_API_FALLBACK" || prepOut.Character.TalentSource != "raiderio" {
		t.Fatalf("expected Raider.IO refresh for stale wowthing hash, got code=%q source=%q",
			prepOut.Character.TalentLoadoutCode, prepOut.Character.TalentSource)
	}

	// 6. Stale non-wowthing hash converts raw TalentNodes via spell_query -> class_talents / spec_talents!
	staleArmoryChar := staleChar
	staleArmoryChar.TalentSource = "battlenet"
	prepNodeRaw, _ := json.Marshal(map[string]any{"character": staleArmoryChar})
	prepNodeResp, err := http.Post(ts.URL+"/api/character/prepare", "application/json", bytes.NewReader(prepNodeRaw))
	if err != nil || prepNodeResp.StatusCode != http.StatusOK {
		t.Fatalf("prepare node conversion failed: %v err=%v", prepNodeResp, err)
	}
	var prepNodeOut struct {
		Character wowthing.CharacterProfile `json:"character"`
		RawSimc   string                    `json:"rawSimc"`
	}
	_ = json.NewDecoder(prepNodeResp.Body).Decode(&prepNodeOut)
	_ = prepNodeResp.Body.Close()
	if prepNodeOut.Character.TalentSource != "wowthing-nodes" ||
		!strings.Contains(prepNodeOut.RawSimc, "class_talents=1002:1") ||
		!strings.Contains(prepNodeOut.RawSimc, "spec_talents=1001:1") {
		t.Fatalf("expected converted wowthing-nodes talents, got source=%q simc=\n%s",
			prepNodeOut.Character.TalentSource, prepNodeOut.RawSimc)
	}

	// 7. Create a slow sim and cancel it via POST /api/sims/{id}/cancel.
	simBody, _ := json.Marshal(map[string]any{
		"character": prepOut.Character,
		"mode":      "existing",
		"settings":  simc.DefaultSimSettings(),
	})
	createResp, err := http.Post(ts.URL+"/api/sims", "application/json", bytes.NewReader(simBody))
	if err != nil || createResp.StatusCode != http.StatusAccepted {
		t.Fatalf("create slow sim failed: %v err=%v", createResp, err)
	}
	var created struct {
		Job db.SimJob `json:"job"`
	}
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	_ = createResp.Body.Close()

	cancelResp, err := http.Post(ts.URL+"/api/sims/"+created.Job.ID+"/cancel", "application/json", nil)
	if err != nil || cancelResp.StatusCode != http.StatusOK {
		t.Fatalf("cancel sim failed: %v err=%v", cancelResp, err)
	}
	_ = cancelResp.Body.Close()

	pollResp, _ := http.Get(ts.URL + "/api/sims/" + created.Job.ID)
	var polled struct {
		Job db.SimJob `json:"job"`
	}
	_ = json.NewDecoder(pollResp.Body).Decode(&polled)
	_ = pollResp.Body.Close()
	if polled.Job.Status != db.JobStatusCancelled {
		t.Fatalf("expected cancelled status, got %q", polled.Job.Status)
	}
}

func TestLoadOrSeedRules_BackfillsWarbandAchieveIDs(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "rules-migrate.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	// Seed legacy Midnight S2 JSON with empty warbandAchieveIds (simulating pre-update SQLite DB).
	legacy := upgrades.DefaultMidnightSeason2Rules()
	for i := range legacy.Tracks {
		legacy.Tracks[i].WarbandAchieveIDs = nil
	}
	rawLegacy, _ := json.Marshal(legacy)
	if err := store.PutUpgradeRulesJSON(ctx, upgrades.DefaultSeasonKey, string(rawLegacy)); err != nil {
		t.Fatalf("PutUpgradeRulesJSON: %v", err)
	}

	loaded, err := upgrades.LoadOrSeedRules(ctx, store)
	if err != nil {
		t.Fatalf("LoadOrSeedRules: %v", err)
	}
	champ, ok := loaded.TrackByID(973)
	if !ok || len(champ.WarbandAchieveIDs) != 1 || champ.WarbandAchieveIDs[0] != 62412 {
		t.Fatalf("expected Champion track to auto-backfill WarbandAchieveIDs=[62412], got %+v", champ)
	}
	hero, ok := loaded.TrackByID(974)
	if !ok || len(hero.WarbandAchieveIDs) != 1 || hero.WarbandAchieveIDs[0] != 62414 {
		t.Fatalf("expected Hero track to auto-backfill WarbandAchieveIDs=[62414], got %+v", hero)
	}
}


