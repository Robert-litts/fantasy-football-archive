package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
)

func mapEnv(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

func TestLoadCLIConfigDBURLPrecedenceAndDefaults(t *testing.T) {
	cfg, err := loadCLIConfig("backfill-basic", mapEnv(map[string]string{
		"SLEEPER_SYNC_DATABASE_URL": "postgres://sync/db",
		"SLEEPER_DATABASE_URL":      "postgres://read/db",
		"DATABASE_URL":              "postgres://generic/db",
		"SLEEPER_USER_ID":           "12345",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.databaseURL != "postgres://sync/db" {
		t.Fatalf("databaseURL = %q, want sync override", cfg.databaseURL)
	}
	if cfg.startSeason != 2022 || cfg.endSeason != 0 {
		t.Fatalf("seasons = %d-%d, want 2022-0 (auto-discover)", cfg.startSeason, cfg.endSeason)
	}
	if cfg.playersRefreshTTL != 24*time.Hour {
		t.Fatalf("playersRefreshTTL = %v, want 24h", cfg.playersRefreshTTL)
	}
	if cfg.sleeperSport != "nfl" || cfg.sleeperBaseURL != sleeper.DefaultBaseURL || cfg.httpTimeout != sleeper.DefaultTimeout {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	cfgFallback, err := loadCLIConfig("report", mapEnv(map[string]string{
		"DATABASE_URL": "postgres://generic/db",
	}))
	if err != nil {
		t.Fatalf("unexpected error for report fallback: %v", err)
	}
	if cfgFallback.databaseURL != "postgres://generic/db" {
		t.Fatalf("fallback databaseURL = %q, want generic", cfgFallback.databaseURL)
	}
}

func TestLoadCLIConfigModeValidation(t *testing.T) {
	// state requires neither DB nor user ID
	if _, err := loadCLIConfig("state", mapEnv(nil)); err != nil {
		t.Fatalf("state mode should not require DB or user ID: %v", err)
	}

	// report, players, and sync-history require DB but not user ID
	for _, mode := range []string{"report", "players", "sync-history"} {
		if _, err := loadCLIConfig(mode, mapEnv(nil)); err == nil {
			t.Fatalf("mode %q should require DB URL", mode)
		}
		if _, err := loadCLIConfig(mode, mapEnv(map[string]string{"SLEEPER_DATABASE_URL": "postgres://db"})); err != nil {
			t.Fatalf("mode %q should not require SLEEPER_USER_ID: %v", mode, err)
		}
	}

	// inspect and sync require user ID
	for _, mode := range []string{"inspect", "sync"} {
		if _, err := loadCLIConfig(mode, mapEnv(map[string]string{"SLEEPER_DATABASE_URL": "postgres://db"})); err == nil || !strings.Contains(err.Error(), "SLEEPER_USER_ID") {
			t.Fatalf("expected SLEEPER_USER_ID error for %s, got %v", mode, err)
		}
	}

	// invalid season range rejected when END_SEASON is explicitly set
	_, err := loadCLIConfig("inspect", mapEnv(map[string]string{
		"SLEEPER_DATABASE_URL": "postgres://db",
		"SLEEPER_USER_ID":      "u1",
		"START_SEASON":         "2027",
		"END_SEASON":           "2025",
	}))
	if err == nil || !strings.Contains(err.Error(), "START_SEASON") {
		t.Fatalf("expected START_SEASON error, got %v", err)
	}

	// explicit overrides parsed
	cfg, err := loadCLIConfig("state", mapEnv(map[string]string{
		"HTTP_TIMEOUT":        "12s",
		"PLAYERS_REFRESH_TTL": "6h",
		"START_SEASON":        "2023",
		"END_SEASON":          "2025",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.httpTimeout != 12*time.Second || cfg.playersRefreshTTL != 6*time.Hour || cfg.startSeason != 2023 || cfg.endSeason != 2025 {
		t.Fatalf("unexpected overrides: %+v", cfg)
	}
}
