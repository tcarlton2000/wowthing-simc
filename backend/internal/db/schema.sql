-- SQLite schema for wowthing-simc (idempotent migrations).

CREATE TABLE IF NOT EXISTS metadata_cache (
    cache_key   TEXT PRIMARY KEY,
    hash        TEXT NOT NULL,
    payload     BLOB NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS upgrade_rules (
    season_key  TEXT PRIMARY KEY,
    rules_json  TEXT NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sim_jobs (
    id                 TEXT PRIMARY KEY,
    character_name     TEXT NOT NULL,
    realm_slug         TEXT NOT NULL,
    region             TEXT NOT NULL,
    spec_name          TEXT NOT NULL,
    upgrade_mode       TEXT NOT NULL,
    status             TEXT NOT NULL,
    stage              TEXT NOT NULL DEFAULT '',
    progress_pct       INTEGER NOT NULL DEFAULT 0,
    total_combinations INTEGER NOT NULL DEFAULT 0,
    settings_json      TEXT NOT NULL,
    result_json        TEXT,
    error_message      TEXT NOT NULL DEFAULT '',
    created_at         INTEGER NOT NULL,
    updated_at         INTEGER NOT NULL,
    completed_at       INTEGER
);

CREATE INDEX IF NOT EXISTS idx_sim_jobs_created_at ON sim_jobs(created_at DESC);

