package config

import (
	"testing"
	"time"
)

func TestLoadDefaultsAndEnvOverrides(t *testing.T) {
	for _, k := range []string{
		"LISTEN_ADDR", "DB_PATH", "STATIC_DIR", "SIMC_BIN", "NODE_BIN", "QE_RUNNER_SCRIPT",
		"SIMC_THREADS", "SIMC_TIMEOUT_SECONDS", "MAX_COMBINATIONS", "MAX_CONCURRENT_SIMS",
		"WOWTHING_BASE_URL", "RAIDERIO_BASE_URL", "BNET_CLIENT_ID", "BNET_CLIENT_SECRET",
		"HTTP_TIMEOUT_SECONDS",
	} {
		t.Setenv(k, "")
	}

	def := Load()
	if def.ListenAddr != "127.0.0.1:8080" {
		t.Fatalf("expected default ListenAddr 127.0.0.1:8080, got %q", def.ListenAddr)
	}
	if def.SimcThreads < 1 || def.SimcThreads > 8 {
		t.Fatalf("expected default SimcThreads in [1,8], got %d", def.SimcThreads)
	}
	if def.SimcTimeout != 1200*time.Second || def.MaxCombinations != 250 || def.MaxConcurrentSims != 1 {
		t.Fatalf("unexpected defaults: %+v", def)
	}
	if def.HTTPTimeout != 30*time.Second || def.WowthingBaseURL != "https://wowthing.org" {
		t.Fatalf("unexpected HTTP defaults: %+v", def)
	}

	t.Setenv("LISTEN_ADDR", "0.0.0.0:9090")
	t.Setenv("SIMC_THREADS", "4")
	t.Setenv("SIMC_TIMEOUT_SECONDS", "600")
	t.Setenv("MAX_COMBINATIONS", "150")
	t.Setenv("MAX_CONCURRENT_SIMS", "2")
	t.Setenv("HTTP_TIMEOUT_SECONDS", "15")
	t.Setenv("BNET_CLIENT_ID", "id123")
	t.Setenv("BNET_CLIENT_SECRET", "sec456")

	cfg := Load()
	if cfg.ListenAddr != "0.0.0.0:9090" || cfg.SimcThreads != 4 || cfg.SimcTimeout != 600*time.Second ||
		cfg.MaxCombinations != 150 || cfg.MaxConcurrentSims != 2 || cfg.HTTPTimeout != 15*time.Second ||
		cfg.BnetClientID != "id123" || cfg.BnetClientSecret != "sec456" {
		t.Fatalf("unexpected env override config: %+v", cfg)
	}

	// Invalid / non-positive integer env vars fall back safely.
	t.Setenv("SIMC_THREADS", "not-a-number")
	t.Setenv("MAX_CONCURRENT_SIMS", "-3")
	fallbackCfg := Load()
	if fallbackCfg.SimcThreads < 1 || fallbackCfg.MaxConcurrentSims != 1 {
		t.Fatalf("expected fallback on invalid env ints, got %+v", fallbackCfg)
	}
}

