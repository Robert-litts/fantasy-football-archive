package main

import (
	"testing"
	"time"
)

func TestLoadMigrateConfig(t *testing.T) {
	envWithOnlyRuntime := func(key string) string {
		switch key {
		case "SLEEPER_DATABASE_URL":
			return "postgres://ro:pass@localhost/sleeper"
		case "SLEEPER_SYNC_DATABASE_URL":
			return "postgres://sync:pass@localhost/sleeper"
		default:
			return ""
		}
	}
	if _, err := loadMigrateConfig("", time.Minute, envWithOnlyRuntime); err == nil {
		t.Fatal("expected error when SLEEPER_MIGRATE_DATABASE_URL is unset even if runtime/sync DSNs exist")
	}

	envWithMigrate := func(key string) string {
		if key == "SLEEPER_MIGRATE_DATABASE_URL" {
			return "postgres://owner:pass@localhost/sleeper"
		}
		return ""
	}
	cfg, err := loadMigrateConfig("", 30*time.Second, envWithMigrate)
	if err != nil {
		t.Fatalf("loadMigrateConfig: %v", err)
	}
	if cfg.dsn != "postgres://owner:pass@localhost/sleeper" || cfg.timeout != 30*time.Second {
		t.Fatalf("cfg = %+v", cfg)
	}

	cfgOverride, err := loadMigrateConfig("postgres://flag:pass@localhost/sleeper", 10*time.Second, envWithOnlyRuntime)
	if err != nil {
		t.Fatalf("loadMigrateConfig override: %v", err)
	}
	if cfgOverride.dsn != "postgres://flag:pass@localhost/sleeper" {
		t.Fatalf("override dsn = %q", cfgOverride.dsn)
	}

	if _, err := loadMigrateConfig("postgres://flag:pass@localhost/sleeper", 0, envWithOnlyRuntime); err == nil {
		t.Fatal("expected error for non-positive timeout")
	}
}
