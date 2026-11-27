package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tcarlton2000/wowthing-simc/backend/internal/api"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/config"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/db"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/simc"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/upgrades"
	"github.com/tcarlton2000/wowthing-simc/backend/internal/wowthing"
)

func main() {
	healthCheck := flag.Bool("healthcheck", false, "probe local /api/health endpoint and exit")
	flag.Parse()

	cfg := config.Load()

	if *healthCheck {
		client := &http.Client{Timeout: 4 * time.Second}
		resp, err := client.Get("http://127.0.0.1:8080/api/health")
		if err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck request failed: %v\n", err)
			os.Exit(1)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			fmt.Fprintf(os.Stderr, "healthcheck returned HTTP %d\n", resp.StatusCode)
			os.Exit(1)
		}
		os.Exit(0)
	}

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("failed to open sqlite db at %s: %v", cfg.DBPath, err)
	}
	defer store.Close()

	startupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := store.MarkInterruptedJobsFailed(startupCtx); err != nil {
		log.Printf("warning: failed to clean interrupted jobs: %v", err)
	}
	rules, err := upgrades.LoadOrSeedRules(startupCtx, store)
	cancel()
	if err != nil {
		log.Fatalf("failed to load/seed upgrade rules: %v", err)
	}

	httpClient := &http.Client{Timeout: cfg.HTTPTimeout}
	talentResolver := wowthing.NewTalentResolver(httpClient, cfg.RaiderIOBaseURL, cfg.BnetClientID, cfg.BnetClientSecret)
	wtClient := wowthing.NewClient(cfg.WowthingBaseURL, cfg.HTTPTimeout, store, talentResolver)
	runner := &simc.Runner{
		SimcBin:        cfg.SimcBin,
		NodeBin:        cfg.NodeBin,
		QERunnerScript: cfg.QERunnerScript,
		Threads:        cfg.SimcThreads,
		Timeout:        cfg.SimcTimeout,
	}

	srv := api.NewServer(cfg, store, wtClient, runner, rules)
	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("wowthing-simc server listening on %s (db=%s, simc=%s, static=%s)",
			cfg.ListenAddr, cfg.DBPath, cfg.SimcBin, cfg.StaticDir)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		log.Printf("http server error: %v", err)
		return
	case <-sigCh:
	}

	log.Println("shutting down gracefully...")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	if err := httpServer.Shutdown(shutCtx); err != nil {
		log.Printf("http server shutdown warning: %v", err)
	}
	if err := srv.Shutdown(shutCtx); err != nil {
		log.Printf("simulation job shutdown warning: %v", err)
	}
}
