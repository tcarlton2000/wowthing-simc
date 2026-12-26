package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// JobStatus represents the lifecycle state of a local simulation job.
type JobStatus string

const (
	JobStatusQueued    JobStatus = "queued"
	JobStatusRunning   JobStatus = "running"
	JobStatusCompleted JobStatus = "completed"
	JobStatusCancelled JobStatus = "cancelled"
	JobStatusFailed    JobStatus = "failed"
)

// SimJob is the persistent SQLite record for a simulation job.
type SimJob struct {
	ID                string    `json:"id"`
	CharacterName     string    `json:"characterName"`
	RealmSlug         string    `json:"realmSlug"`
	Region            string    `json:"region"`
	SpecName          string    `json:"specName"`
	UpgradeMode       string    `json:"upgradeMode"`
	Status            JobStatus `json:"status"`
	Stage             string    `json:"stage"`
	ProgressPct       int       `json:"progressPct"`
	TotalCombinations int       `json:"totalCombinations"`
	SettingsJSON      string    `json:"settingsJson"`
	ResultJSON        string    `json:"resultJson,omitempty"`
	ErrorMessage      string    `json:"errorMessage,omitempty"`
	CreatedAt         int64     `json:"createdAt"`
	UpdatedAt         int64     `json:"updatedAt"`
	CompletedAt       *int64    `json:"completedAt,omitempty"`
}

// CreateJob inserts a new simulation job record.
func (s *Store) CreateJob(ctx context.Context, job SimJob) error {
	now := time.Now().UTC().Unix()
	if job.CreatedAt == 0 {
		job.CreatedAt = now
	}
	job.UpdatedAt = now

	_, err := s.sqlDB.ExecContext(ctx, `
		INSERT INTO sim_jobs (
			id, character_name, realm_slug, region, spec_name, upgrade_mode,
			status, stage, progress_pct, total_combinations, settings_json,
			result_json, error_message, created_at, updated_at, completed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		job.ID, job.CharacterName, job.RealmSlug, job.Region, job.SpecName, job.UpgradeMode,
		string(job.Status), job.Stage, job.ProgressPct, job.TotalCombinations, job.SettingsJSON,
		nullString(job.ResultJSON), job.ErrorMessage, job.CreatedAt, job.UpdatedAt, job.CompletedAt,
	)
	if err != nil {
		return fmt.Errorf("create sim job: %w", err)
	}
	return nil
}

// UpdateJobProgress updates the status, stage, progress percentage, and combination count.
// Only transitions jobs that are still queued or running so terminal states (cancelled/completed/failed) are never overwritten.
func (s *Store) UpdateJobProgress(ctx context.Context, id string, status JobStatus, stage string, pct, totalCombos int) error {
	now := time.Now().UTC().Unix()
	_, err := s.sqlDB.ExecContext(ctx, `
		UPDATE sim_jobs
		SET status = ?, stage = ?, progress_pct = ?, total_combinations = ?, updated_at = ?
		WHERE id = ? AND status IN (?, ?)
	`, string(status), stage, pct, totalCombos, now, id, string(JobStatusQueued), string(JobStatusRunning))
	if err != nil {
		return fmt.Errorf("update job progress %q: %w", id, err)
	}
	return nil
}

// CompleteJob marks a job completed with its serialized result payload.
// Only transitions jobs that are still queued or running so a cancelled job is never overwritten.
func (s *Store) CompleteJob(ctx context.Context, id, resultJSON string, totalCombos int) error {
	now := time.Now().UTC().Unix()
	_, err := s.sqlDB.ExecContext(ctx, `
		UPDATE sim_jobs
		SET status = ?, stage = 'done', progress_pct = 100, total_combinations = ?,
		    result_json = ?, error_message = '', updated_at = ?, completed_at = ?
		WHERE id = ? AND status IN (?, ?)
	`, string(JobStatusCompleted), totalCombos, resultJSON, now, now, id, string(JobStatusQueued), string(JobStatusRunning))
	if err != nil {
		return fmt.Errorf("complete job %q: %w", id, err)
	}
	return nil
}

// FailJob marks a job failed or cancelled with a diagnostic message.
// Only transitions jobs that are still queued or running so terminal states are immutable.
func (s *Store) FailJob(ctx context.Context, id string, status JobStatus, errMsg string) error {
	now := time.Now().UTC().Unix()
	_, err := s.sqlDB.ExecContext(ctx, `
		UPDATE sim_jobs
		SET status = ?, error_message = ?, updated_at = ?, completed_at = ?
		WHERE id = ? AND status IN (?, ?)
	`, string(status), errMsg, now, now, id, string(JobStatusQueued), string(JobStatusRunning))
	if err != nil {
		return fmt.Errorf("fail job %q: %w", id, err)
	}
	return nil
}

// GetJob retrieves a simulation job by ID.
func (s *Store) GetJob(ctx context.Context, id string) (*SimJob, error) {
	row := s.sqlDB.QueryRowContext(ctx, `
		SELECT id, character_name, realm_slug, region, spec_name, upgrade_mode,
		       status, stage, progress_pct, total_combinations, settings_json,
		       result_json, error_message, created_at, updated_at, completed_at
		FROM sim_jobs WHERE id = ?
	`, id)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get job %q: %w", id, err)
	}
	return job, nil
}

// ListJobs returns recent simulation jobs ordered newest first (omitting large result_json blobs).
func (s *Store) ListJobs(ctx context.Context, limit int) ([]SimJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	jobs, _, err := s.ListJobsPage(ctx, limit, 0)
	return jobs, err
}

// ListJobsPage returns a paginated slice of simulation jobs ordered newest first (omitting large result_json blobs)
// along with the total count of all simulation jobs in SQLite.
func (s *Store) ListJobsPage(ctx context.Context, limit, offset int) ([]SimJob, int, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	if err := s.sqlDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sim_jobs`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count jobs: %w", err)
	}

	rows, err := s.sqlDB.QueryContext(ctx, `
		SELECT id, character_name, realm_slug, region, spec_name, upgrade_mode,
		       status, stage, progress_pct, total_combinations, settings_json,
		       '' AS result_json, error_message, created_at, updated_at, completed_at
		FROM sim_jobs ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list jobs: %w", err)
	}
	defer rows.Close()

	var jobs []SimJob
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan job: %w", err)
		}
		jobs = append(jobs, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate jobs: %w", err)
	}
	return jobs, total, nil
}

// LatestCompletedJobsByOtherSpecs returns the most recent completed simulation job (including result_json)
// for every other specialization of the same character (case-insensitive character/realm/region match).
func (s *Store) LatestCompletedJobsByOtherSpecs(
	ctx context.Context,
	characterName, realmSlug, region, excludeSpecName string,
) ([]SimJob, error) {
	rows, err := s.sqlDB.QueryContext(ctx, `
		SELECT id, character_name, realm_slug, region, spec_name, upgrade_mode,
		       status, stage, progress_pct, total_combinations, settings_json,
		       result_json, error_message, created_at, updated_at, completed_at
		FROM sim_jobs
		WHERE LOWER(character_name) = LOWER(?)
		  AND LOWER(realm_slug) = LOWER(?)
		  AND LOWER(region) = LOWER(?)
		  AND LOWER(spec_name) != LOWER(?)
		  AND status = ?
		  AND result_json IS NOT NULL
		  AND result_json != ''
		ORDER BY created_at DESC, rowid DESC
	`, characterName, realmSlug, region, excludeSpecName, string(JobStatusCompleted))
	if err != nil {
		return nil, fmt.Errorf("query latest completed jobs by other specs: %w", err)
	}
	defer rows.Close()

	seenSpec := make(map[string]bool)
	var out []SimJob
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("scan cross-spec job: %w", err)
		}
		key := strings.ToLower(strings.TrimSpace(job.SpecName))
		if seenSpec[key] {
			continue
		}
		seenSpec[key] = true
		out = append(out, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cross-spec jobs: %w", err)
	}
	return out, nil
}

// MarkInterruptedJobsFailed marks any leftover running/queued jobs as failed on startup.
func (s *Store) MarkInterruptedJobsFailed(ctx context.Context) error {
	now := time.Now().UTC().Unix()
	_, err := s.sqlDB.ExecContext(ctx, `
		UPDATE sim_jobs
		SET status = ?, error_message = 'interrupted by server restart', updated_at = ?, completed_at = ?
		WHERE status IN (?, ?)
	`, string(JobStatusFailed), now, now, string(JobStatusRunning), string(JobStatusQueued))
	if err != nil {
		return fmt.Errorf("mark interrupted jobs failed: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJob(row rowScanner) (*SimJob, error) {
	var j SimJob
	var status string
	var resultJSON sql.NullString
	var completedAt sql.NullInt64

	err := row.Scan(
		&j.ID, &j.CharacterName, &j.RealmSlug, &j.Region, &j.SpecName, &j.UpgradeMode,
		&status, &j.Stage, &j.ProgressPct, &j.TotalCombinations, &j.SettingsJSON,
		&resultJSON, &j.ErrorMessage, &j.CreatedAt, &j.UpdatedAt, &completedAt,
	)
	if err != nil {
		return nil, err
	}
	j.Status = JobStatus(status)
	if resultJSON.Valid {
		j.ResultJSON = resultJSON.String
	}
	if completedAt.Valid {
		v := completedAt.Int64
		j.CompletedAt = &v
	}
	return &j, nil
}

func nullString(v string) sql.NullString {
	if v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: v, Valid: true}
}

