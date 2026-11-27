package db

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// Store wraps SQLite persistence for metadata cache, upgrade rules, and sim jobs.
type Store struct {
	sqlDB *sql.DB
}

// Open initializes SQLite with WAL mode and runs idempotent migrations.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create db directory: %w", err)
			}
		}
	}

	dsn := path
	if path != ":memory:" {
		dsn = fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", path)
	}

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite performs best with a single writer pool or small pool.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("apply sqlite schema: %w", err)
	}

	return &Store{sqlDB: sqlDB}, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s == nil || s.sqlDB == nil {
		return nil
	}
	return s.sqlDB.Close()
}

// Ping verifies database availability.
func (s *Store) Ping(ctx context.Context) error {
	return s.sqlDB.PingContext(ctx)
}

// CachedMetadata represents a cached wowthing.org static/item blob.
type CachedMetadata struct {
	CacheKey  string
	Hash      string
	Payload   []byte
	UpdatedAt time.Time
}

// GetMetadata retrieves a cached metadata payload by key.
func (s *Store) GetMetadata(ctx context.Context, key string) (*CachedMetadata, error) {
	row := s.sqlDB.QueryRowContext(ctx,
		`SELECT cache_key, hash, payload, updated_at FROM metadata_cache WHERE cache_key = ?`, key)

	var m CachedMetadata
	var updatedUnix int64
	if err := row.Scan(&m.CacheKey, &m.Hash, &m.Payload, &updatedUnix); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get metadata %q: %w", key, err)
	}
	m.UpdatedAt = time.Unix(updatedUnix, 0).UTC()
	return &m, nil
}

// PutMetadata upserts a cached metadata payload.
func (s *Store) PutMetadata(ctx context.Context, key, hash string, payload []byte) error {
	now := time.Now().UTC().Unix()
	_, err := s.sqlDB.ExecContext(ctx, `
		INSERT INTO metadata_cache (cache_key, hash, payload, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(cache_key) DO UPDATE SET
			hash = excluded.hash,
			payload = excluded.payload,
			updated_at = excluded.updated_at
	`, key, hash, payload, now)
	if err != nil {
		return fmt.Errorf("put metadata %q: %w", key, err)
	}
	return nil
}

// GetUpgradeRulesJSON retrieves stored upgrade rules JSON for a season key.
func (s *Store) GetUpgradeRulesJSON(ctx context.Context, seasonKey string) (string, bool, error) {
	row := s.sqlDB.QueryRowContext(ctx,
		`SELECT rules_json FROM upgrade_rules WHERE season_key = ?`, seasonKey)
	var raw string
	if err := row.Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("get upgrade rules %q: %w", seasonKey, err)
	}
	return raw, true, nil
}

// PutUpgradeRulesJSON stores or updates upgrade rules JSON for a season key.
func (s *Store) PutUpgradeRulesJSON(ctx context.Context, seasonKey, rulesJSON string) error {
	now := time.Now().UTC().Unix()
	_, err := s.sqlDB.ExecContext(ctx, `
		INSERT INTO upgrade_rules (season_key, rules_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(season_key) DO UPDATE SET
			rules_json = excluded.rules_json,
			updated_at = excluded.updated_at
	`, seasonKey, rulesJSON, now)
	if err != nil {
		return fmt.Errorf("put upgrade rules %q: %w", seasonKey, err)
	}
	return nil
}

