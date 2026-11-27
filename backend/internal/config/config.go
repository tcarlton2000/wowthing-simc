package config

import (
	"os"
	"runtime"
	"strconv"
	"time"
)

// Config holds runtime settings loaded from environment variables.
type Config struct {
	ListenAddr       string
	DBPath           string
	StaticDir        string
	SimcBin          string
	NodeBin          string
	QERunnerScript   string
	SimcThreads       int
	SimcTimeout       time.Duration
	MaxCombinations   int
	MaxConcurrentSims int
	WowthingBaseURL  string
	RaiderIOBaseURL  string
	BnetClientID     string
	BnetClientSecret string
	HTTPTimeout      time.Duration
}

// Load reads configuration from environment variables with safe local defaults.
func Load() Config {
	defaultThreads := runtime.NumCPU()
	if defaultThreads < 1 {
		defaultThreads = 1
	}
	if defaultThreads > 8 {
		defaultThreads = 8
	}

	return Config{
		ListenAddr:       envString("LISTEN_ADDR", "127.0.0.1:8080"),
		DBPath:           envString("DB_PATH", "./data/wowthing-simc.db"),
		StaticDir:        envString("STATIC_DIR", ""),
		SimcBin:          envString("SIMC_BIN", "simc"),
		NodeBin:          envString("NODE_BIN", "node"),
		QERunnerScript:   envString("QE_RUNNER_SCRIPT", ""),
		SimcThreads:       envInt("SIMC_THREADS", defaultThreads),
		SimcTimeout:       time.Duration(envInt("SIMC_TIMEOUT_SECONDS", 1200)) * time.Second,
		MaxCombinations:   envInt("MAX_COMBINATIONS", 250),
		MaxConcurrentSims: envInt("MAX_CONCURRENT_SIMS", 1),
		WowthingBaseURL:  envString("WOWTHING_BASE_URL", "https://wowthing.org"),
		RaiderIOBaseURL:  envString("RAIDERIO_BASE_URL", "https://raider.io"),
		BnetClientID:     os.Getenv("BNET_CLIENT_ID"),
		BnetClientSecret: os.Getenv("BNET_CLIENT_SECRET"),
		HTTPTimeout:      time.Duration(envInt("HTTP_TIMEOUT_SECONDS", 30)) * time.Second,
	}
}

func envString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

