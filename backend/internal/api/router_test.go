package api

import (
	"bytes"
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
		srv.Shutdown()
		ts.Close()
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

