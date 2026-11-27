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
		w.WriteHeader(http.StatusNotFound)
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
	listResp, err := http.Get(ts.URL + "/api/sims")
	if err != nil || listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sims failed: %v err=%v", listResp, err)
	}
	var listed struct {
		Jobs []db.SimJob `json:"jobs"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listed)
	_ = listResp.Body.Close()
	for _, j := range listed.Jobs {
		if j.ResultJSON != "" {
			t.Fatalf("expected ListJobs to omit resultJson, got %d bytes on %s", len(j.ResultJSON), j.ID)
		}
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

