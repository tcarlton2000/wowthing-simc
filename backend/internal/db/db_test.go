package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestStore_MetadataUpgradeRulesAndJobLifecycle(t *testing.T) {
	ctx := context.Background()
	dbFile := filepath.Join(t.TempDir(), "nested", "test.db")
	store, err := Open(dbFile)
	if err != nil {
		t.Fatalf("Open file db: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	// Metadata miss -> put -> get -> upsert update
	if m, err := store.GetMetadata(ctx, "static-enUS"); err != nil || m != nil {
		t.Fatalf("expected nil on missing metadata, got m=%+v err=%v", m, err)
	}
	if err := store.PutMetadata(ctx, "static-enUS", "hash1", []byte(`{"v":1}`)); err != nil {
		t.Fatalf("PutMetadata 1: %v", err)
	}
	if err := store.PutMetadata(ctx, "static-enUS", "hash2", []byte(`{"v":2}`)); err != nil {
		t.Fatalf("PutMetadata 2: %v", err)
	}
	gotMeta, err := store.GetMetadata(ctx, "static-enUS")
	if err != nil || gotMeta == nil || gotMeta.Hash != "hash2" || string(gotMeta.Payload) != `{"v":2}` {
		t.Fatalf("unexpected updated metadata: %+v err=%v", gotMeta, err)
	}

	// Upgrade rules miss -> put -> get -> upsert update
	if raw, found, err := store.GetUpgradeRulesJSON(ctx, "midnight-s2"); err != nil || found || raw != "" {
		t.Fatalf("expected missing upgrade rules, got raw=%q found=%v err=%v", raw, found, err)
	}
	if err := store.PutUpgradeRulesJSON(ctx, "midnight-s2", `{"tracks":1}`); err != nil {
		t.Fatalf("PutUpgradeRulesJSON 1: %v", err)
	}
	if err := store.PutUpgradeRulesJSON(ctx, "midnight-s2", `{"tracks":5}`); err != nil {
		t.Fatalf("PutUpgradeRulesJSON 2: %v", err)
	}
	if raw, found, err := store.GetUpgradeRulesJSON(ctx, "midnight-s2"); err != nil || !found || raw != `{"tracks":5}` {
		t.Fatalf("unexpected upgrade rules: raw=%q found=%v err=%v", raw, found, err)
	}

	// Missing job returns nil, nil
	if j, err := store.GetJob(ctx, "missing-id"); err != nil || j != nil {
		t.Fatalf("expected nil for missing job, got %+v err=%v", j, err)
	}

	// Create 3 jobs: one completed, one cancelled, one interrupted running
	j1 := SimJob{
		ID: "j1", CharacterName: "Arthas", RealmSlug: "illidan", Region: "us",
		SpecName: "Arms", UpgradeMode: "existing", Status: JobStatusQueued, Stage: "queued",
		SettingsJSON: "{}", CreatedAt: 1000,
	}
	j2 := SimJob{
		ID: "j2", CharacterName: "Jaina", RealmSlug: "illidan", Region: "us",
		SpecName: "Frost", UpgradeMode: "gold-only", Status: JobStatusQueued, Stage: "queued",
		SettingsJSON: "{}", CreatedAt: 1000,
	}
	j3 := SimJob{
		ID: "j3", CharacterName: "Thrall", RealmSlug: "illidan", Region: "us",
		SpecName: "Enhancement", UpgradeMode: "all-currency", Status: JobStatusRunning, Stage: "stage 1",
		SettingsJSON: "{}", CreatedAt: 1001,
	}
	for _, j := range []SimJob{j1, j2, j3} {
		if err := store.CreateJob(ctx, j); err != nil {
			t.Fatalf("CreateJob %s: %v", j.ID, err)
		}
	}

	if err := store.UpdateJobProgress(ctx, "j1", JobStatusRunning, "stage 1", 40, 20); err != nil {
		t.Fatalf("UpdateJobProgress: %v", err)
	}
	if err := store.CompleteJob(ctx, "j1", `{"baselineDps":99999}`, 20); err != nil {
		t.Fatalf("CompleteJob: %v", err)
	}
	// Completed job must not be overwritten by late failure or progress.
	_ = store.FailJob(ctx, "j1", JobStatusFailed, "late error")
	_ = store.UpdateJobProgress(ctx, "j1", JobStatusRunning, "stale", 10, 5)
	got1, err := store.GetJob(ctx, "j1")
	if err != nil || got1 == nil || got1.Status != JobStatusCompleted || got1.ResultJSON != `{"baselineDps":99999}` || got1.CompletedAt == nil {
		t.Fatalf("unexpected j1 state: %+v err=%v", got1, err)
	}

	// Cancel j2 and verify immutability.
	if err := store.FailJob(ctx, "j2", JobStatusCancelled, "cancelled by user"); err != nil {
		t.Fatalf("FailJob j2: %v", err)
	}
	_ = store.CompleteJob(ctx, "j2", `{"baselineDps":1}`, 1)
	got2, err := store.GetJob(ctx, "j2")
	if err != nil || got2 == nil || got2.Status != JobStatusCancelled || got2.ResultJSON != "" {
		t.Fatalf("unexpected j2 state: %+v err=%v", got2, err)
	}

	// MarkInterruptedJobsFailed should fail j3 (running) without touching j1/j2.
	if err := store.MarkInterruptedJobsFailed(ctx); err != nil {
		t.Fatalf("MarkInterruptedJobsFailed: %v", err)
	}
	got3, err := store.GetJob(ctx, "j3")
	if err != nil || got3 == nil || got3.Status != JobStatusFailed || got3.ErrorMessage != "interrupted by server restart" {
		t.Fatalf("unexpected j3 state: %+v err=%v", got3, err)
	}

	// ListJobs orders newest first (with rowid tie-break on identical created_at) and omits ResultJSON.
	jobs, err := store.ListJobs(ctx, 0)
	if err != nil || len(jobs) != 3 {
		t.Fatalf("ListJobs failed: len=%d err=%v", len(jobs), err)
	}
	if jobs[0].ID != "j3" || jobs[1].ID != "j2" || jobs[2].ID != "j1" {
		t.Fatalf("unexpected ListJobs order: %+v", jobs)
	}
	for _, j := range jobs {
		if j.ResultJSON != "" {
			t.Fatalf("expected ListJobs to omit ResultJSON on %s, got %q", j.ID, j.ResultJSON)
		}
	}

	// ListJobsPage supports limit/offset pagination and returns total row count.
	page1, total, err := store.ListJobsPage(ctx, 2, 0)
	if err != nil || total != 3 || len(page1) != 2 || page1[0].ID != "j3" || page1[1].ID != "j2" {
		t.Fatalf("unexpected ListJobsPage(2, 0): len=%d total=%d err=%v jobs=%+v", len(page1), total, err, page1)
	}
	page2, total2, err := store.ListJobsPage(ctx, 2, 2)
	if err != nil || total2 != 3 || len(page2) != 1 || page2[0].ID != "j1" {
		t.Fatalf("unexpected ListJobsPage(2, 2): len=%d total=%d err=%v jobs=%+v", len(page2), total2, err, page2)
	}

	// Nil store Close is safe.
	var nilStore *Store
	if err := nilStore.Close(); err != nil {
		t.Fatalf("nil Store.Close: %v", err)
	}
}

func TestLatestCompletedJobsByOtherSpecs(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "cross_spec.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	seed := []SimJob{
		{ID: "mw-old", CharacterName: "Ninjanda", RealmSlug: "thunderhorn", Region: "us", SpecName: "Mistweaver", UpgradeMode: "all-currency", Status: JobStatusCompleted, SettingsJSON: "{}", ResultJSON: `{"baselineDps":4000}`, CreatedAt: 100},
		{ID: "mw-new", CharacterName: "Ninjanda", RealmSlug: "thunderhorn", Region: "us", SpecName: "Mistweaver", UpgradeMode: "all-currency", Status: JobStatusCompleted, SettingsJSON: "{}", ResultJSON: `{"baselineDps":5200}`, CreatedAt: 200},
		{ID: "ww-fail", CharacterName: "Ninjanda", RealmSlug: "thunderhorn", Region: "us", SpecName: "Windwalker", UpgradeMode: "all-currency", Status: JobStatusFailed, SettingsJSON: "{}", ResultJSON: "", CreatedAt: 250},
		{ID: "ww-ok", CharacterName: "Ninjanda", RealmSlug: "thunderhorn", Region: "us", SpecName: "Windwalker", UpgradeMode: "all-currency", Status: JobStatusCompleted, SettingsJSON: "{}", ResultJSON: `{"baselineDps":180000}`, CreatedAt: 220},
		{ID: "bm-cur", CharacterName: "Ninjanda", RealmSlug: "thunderhorn", Region: "us", SpecName: "Brewmaster", UpgradeMode: "all-currency", Status: JobStatusCompleted, SettingsJSON: "{}", ResultJSON: `{"baselineDps":110000}`, CreatedAt: 300},
		{ID: "other-char", CharacterName: "Zorajini", RealmSlug: "bloodhoof", Region: "us", SpecName: "Restoration", UpgradeMode: "all-currency", Status: JobStatusCompleted, SettingsJSON: "{}", ResultJSON: `{"baselineDps":5500}`, CreatedAt: 310},
	}
	for _, j := range seed {
		if err := store.CreateJob(ctx, j); err != nil {
			t.Fatalf("CreateJob %s: %v", j.ID, err)
		}
	}

	got, err := store.LatestCompletedJobsByOtherSpecs(ctx, "Ninjanda", "thunderhorn", "us", "Brewmaster")
	if err != nil {
		t.Fatalf("LatestCompletedJobsByOtherSpecs: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 other-spec completed jobs (Windwalker + newest Mistweaver), got %+v", got)
	}
	bySpec := make(map[string]SimJob, len(got))
	for _, j := range got {
		bySpec[j.SpecName] = j
	}
	if bySpec["Mistweaver"].ID != "mw-new" || bySpec["Mistweaver"].ResultJSON != `{"baselineDps":5200}` {
		t.Fatalf("expected newest Mistweaver job mw-new with ResultJSON, got %+v", bySpec["Mistweaver"])
	}
	if bySpec["Windwalker"].ID != "ww-ok" {
		t.Fatalf("expected completed Windwalker job ww-ok, got %+v", bySpec["Windwalker"])
	}
}

