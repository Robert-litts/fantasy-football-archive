package main

import (
	"testing"
	"time"
)

func baseTestEnv() map[string]string {
	return map[string]string{
		"BASE_CALLBACK_URL": "http://localhost:4000",
		"PORT":              "4000",
		"ENV":               "development",
		"ESPN_DATABASE_URL": "postgres://user:pass@localhost:5432/espn?sslmode=disable",
		"DB_MAX_OPEN_CONNS": "25",
		"DB_MAX_IDLE_CONNS": "25",
		"DB_MAX_IDLE_TIME":  "1h15m",
		"REDIS_ADDR":        "localhost:6379",
		"REDIS_DB":          "0",
	}
}

func mapGetenv(env map[string]string) func(string) string {
	return func(key string) string {
		return env[key]
	}
}

func TestLoadEnvironmentFromSucceedsWithoutMailerOrSessionKey(t *testing.T) {
	env := baseTestEnv()

	cfg, err := loadEnvironmentFrom(mapGetenv(env))
	if err != nil {
		t.Fatalf("loadEnvironmentFrom returned error: %v", err)
	}

	if cfg.baseCallbackURL != "http://localhost:4000" {
		t.Fatalf("baseCallbackURL = %q; want http://localhost:4000", cfg.baseCallbackURL)
	}
	if cfg.port != 4000 {
		t.Fatalf("port = %d; want 4000", cfg.port)
	}
	if cfg.env != "development" {
		t.Fatalf("env = %q; want development", cfg.env)
	}
	if cfg.dsn != env["ESPN_DATABASE_URL"] {
		t.Fatalf("dsn = %q; want %q", cfg.dsn, env["ESPN_DATABASE_URL"])
	}
	if cfg.dbMaxOpenConns != 25 || cfg.dbMaxIdleConns != 25 {
		t.Fatalf("pool conns = (%d, %d); want (25, 25)", cfg.dbMaxOpenConns, cfg.dbMaxIdleConns)
	}
	if cfg.dbMaxIdleTime != 75*time.Minute {
		t.Fatalf("dbMaxIdleTime = %s; want 1h15m0s", cfg.dbMaxIdleTime)
	}
	if cfg.ownerIdentitiesFile != defaultOwnerIdentitiesFile {
		t.Fatalf("ownerIdentitiesFile = %q; want %q", cfg.ownerIdentitiesFile, defaultOwnerIdentitiesFile)
	}
	if cfg.sleeperDSN != "" || cfg.sleeperLeagueID != "" || cfg.sleeperMainLeagueID != "" {
		t.Fatalf("expected optional sleeper settings to be empty, got %+v", cfg)
	}
	if len(cfg.ownerAliases) != 0 {
		t.Fatalf("ownerAliases = %v; want empty", cfg.ownerAliases)
	}
	if !cfg.espnPositionLookupEnabled {
		t.Fatalf("espnPositionLookupEnabled = false; want true by default")
	}
	if cfg.statsCacheTTL != 5*time.Minute {
		t.Fatalf("statsCacheTTL = %s; want 5m0s", cfg.statsCacheTTL)
	}
	if cfg.auth0IssuerURL != "https:///" {
		t.Fatalf("auth0IssuerURL = %q; want https:///", cfg.auth0IssuerURL)
	}
}

func TestLoadEnvironmentFromUsesDBURLFallbackAndParsesOptionalValues(t *testing.T) {
	env := baseTestEnv()
	delete(env, "ESPN_DATABASE_URL")
	env["DB_URL"] = "postgres://fallback:pass@localhost:5432/espn?sslmode=disable"
	env["SLEEPER_DATABASE_URL"] = "postgres://sleeper:pass@localhost:5432/sleeper?sslmode=disable"
	env["SLEEPER_LEAGUE_ID"] = "12345"
	env["SLEEPER_MAIN_LEAGUE_ID"] = "  67890  "
	env["OWNER_IDENTITIES_FILE"] = "  /config/custom-owners.json  "
	env["OWNER_ALIASES_JSON"] = `{"Old Name":"New Name"}`
	env["ESPN_POSITION_LOOKUP_ENABLED"] = "false"
	env["STATS_CACHE_TTL"] = "2m"
	env["AUTH0_DOMAIN"] = "tenant.example.com"

	cfg, err := loadEnvironmentFrom(mapGetenv(env))
	if err != nil {
		t.Fatalf("loadEnvironmentFrom returned error: %v", err)
	}

	if cfg.dsn != env["DB_URL"] {
		t.Fatalf("dsn = %q; want fallback %q", cfg.dsn, env["DB_URL"])
	}
	if cfg.sleeperDSN != env["SLEEPER_DATABASE_URL"] {
		t.Fatalf("sleeperDSN = %q; want %q", cfg.sleeperDSN, env["SLEEPER_DATABASE_URL"])
	}
	if cfg.sleeperLeagueID != "12345" {
		t.Fatalf("sleeperLeagueID = %q; want 12345", cfg.sleeperLeagueID)
	}
	if cfg.sleeperMainLeagueID != "67890" {
		t.Fatalf("sleeperMainLeagueID = %q; want 67890", cfg.sleeperMainLeagueID)
	}
	if cfg.ownerIdentitiesFile != "/config/custom-owners.json" {
		t.Fatalf("ownerIdentitiesFile = %q; want /config/custom-owners.json", cfg.ownerIdentitiesFile)
	}
	if got := cfg.ownerAliases["Old Name"]; got != "New Name" {
		t.Fatalf("ownerAliases[Old Name] = %q; want New Name", got)
	}
	if cfg.espnPositionLookupEnabled {
		t.Fatalf("espnPositionLookupEnabled = true; want false")
	}
	if cfg.statsCacheTTL != 2*time.Minute {
		t.Fatalf("statsCacheTTL = %s; want 2m0s", cfg.statsCacheTTL)
	}
	if cfg.auth0IssuerURL != "https://tenant.example.com/" {
		t.Fatalf("auth0IssuerURL = %q; want https://tenant.example.com/", cfg.auth0IssuerURL)
	}

	env["AUTH0_ISSUER_URL"] = "http://127.0.0.1:9999"
	overrideCfg, err := loadEnvironmentFrom(mapGetenv(env))
	if err != nil {
		t.Fatalf("AUTH0_ISSUER_URL override returned error: %v", err)
	}
	if overrideCfg.auth0IssuerURL != "http://127.0.0.1:9999" {
		t.Fatalf("override auth0IssuerURL = %q; want http://127.0.0.1:9999", overrideCfg.auth0IssuerURL)
	}

	env["STATS_CACHE_TTL"] = "0"
	disabledCfg, err := loadEnvironmentFrom(mapGetenv(env))
	if err != nil {
		t.Fatalf("STATS_CACHE_TTL=0 returned error: %v", err)
	}
	if disabledCfg.statsCacheTTL != 0 {
		t.Fatalf("disabled statsCacheTTL = %s; want 0", disabledCfg.statsCacheTTL)
	}
}

func TestLoadEnvironmentFromRejectsMissingOrInvalidVars(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "missing BASE_CALLBACK_URL", key: "BASE_CALLBACK_URL", value: ""},
		{name: "invalid PORT", key: "PORT", value: "abc"},
		{name: "missing ENV", key: "ENV", value: ""},
		{name: "malformed OWNER_ALIASES_JSON", key: "OWNER_ALIASES_JSON", value: "{bad json"},
		{name: "missing database URL", key: "ESPN_DATABASE_URL", value: ""},
		{name: "invalid DB_MAX_OPEN_CONNS", key: "DB_MAX_OPEN_CONNS", value: "nope"},
		{name: "invalid DB_MAX_IDLE_CONNS", key: "DB_MAX_IDLE_CONNS", value: "nope"},
		{name: "invalid DB_MAX_IDLE_TIME", key: "DB_MAX_IDLE_TIME", value: "forever"},
		{name: "invalid REDIS_DB", key: "REDIS_DB", value: "zero"},
		{name: "invalid ESPN_POSITION_LOOKUP_ENABLED", key: "ESPN_POSITION_LOOKUP_ENABLED", value: "maybe"},
		{name: "invalid STATS_CACHE_TTL", key: "STATS_CACHE_TTL", value: "soon"},
		{name: "negative STATS_CACHE_TTL", key: "STATS_CACHE_TTL", value: "-1m"},
		{name: "malformed AUTH0_ISSUER_URL", key: "AUTH0_ISSUER_URL", value: "not-a-url"},
		{name: "ftp AUTH0_ISSUER_URL", key: "AUTH0_ISSUER_URL", value: "ftp://issuer.example.com"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := baseTestEnv()
			env[tc.key] = tc.value

			if _, err := loadEnvironmentFrom(mapGetenv(env)); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}

	t.Run("non-https AUTH0_ISSUER_URL rejected in production", func(t *testing.T) {
		env := baseTestEnv()
		env["ENV"] = "production"
		env["AUTH0_ISSUER_URL"] = "http://127.0.0.1:9999"

		if _, err := loadEnvironmentFrom(mapGetenv(env)); err == nil {
			t.Fatal("expected error for http AUTH0_ISSUER_URL in production, got nil")
		}
	})
}

func TestLoadEnvironmentFromSleeperSyncConfig(t *testing.T) {
	t.Run("defaults disabled", func(t *testing.T) {
		cfg, err := loadEnvironmentFrom(mapGetenv(baseTestEnv()))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		sc := cfg.sleeperSync
		if sc.enabled || !sc.runOnStartup || sc.interval != 6*time.Hour || sc.playersRefreshTTL != 24*time.Hour ||
			sc.startSeason != 2022 || sc.endSeason != 0 || sc.sport != "nfl" {
			t.Fatalf("unexpected default sleeperSync config: %+v", sc)
		}
	})

	t.Run("fallback precedence and overrides", func(t *testing.T) {
		env := baseTestEnv()
		env["SLEEPER_DATABASE_URL"] = "postgres://read/sleeper"
		env["SLEEPER_SYNC_ENABLED"] = "true"
		env["SLEEPER_USER_ID"] = "u123"
		env["START_SEASON"] = "2023"
		env["END_SEASON"] = "2025"
		env["PLAYERS_REFRESH_TTL"] = "12h"
		env["SLEEPER_SYNC_INTERVAL"] = "3h"
		env["SLEEPER_SYNC_RUN_ON_STARTUP"] = "false"

		cfg, err := loadEnvironmentFrom(mapGetenv(env))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		sc := cfg.sleeperSync
		if !sc.enabled || sc.runOnStartup || sc.dsn != "postgres://read/sleeper" || sc.userID != "u123" ||
			sc.interval != 3*time.Hour || sc.playersRefreshTTL != 12*time.Hour || sc.startSeason != 2023 || sc.endSeason != 2025 {
			t.Fatalf("unexpected fallback sleeperSync config: %+v", sc)
		}

		env["SLEEPER_SYNC_DATABASE_URL"] = "postgres://write/sleeper"
		env["SLEEPER_SYNC_START_SEASON"] = "2022"
		env["SLEEPER_SYNC_END_SEASON"] = "0"
		env["SLEEPER_SYNC_PLAYERS_TTL"] = "48h"
		env["SLEEPER_SYNC_SPORT"] = "nba"

		cfg2, err := loadEnvironmentFrom(mapGetenv(env))
		if err != nil {
			t.Fatalf("unexpected error with overrides: %v", err)
		}
		sc2 := cfg2.sleeperSync
		if sc2.dsn != "postgres://write/sleeper" || sc2.startSeason != 2022 || sc2.endSeason != 0 ||
			sc2.playersRefreshTTL != 48*time.Hour || sc2.sport != "nba" {
			t.Fatalf("unexpected override sleeperSync config: %+v", sc2)
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		cases := []struct {
			name string
			mod  func(map[string]string)
		}{
			{"enabled without DSN", func(e map[string]string) {
				e["SLEEPER_SYNC_ENABLED"] = "true"
				e["SLEEPER_USER_ID"] = "u1"
			}},
			{"enabled without user ID", func(e map[string]string) {
				e["SLEEPER_SYNC_ENABLED"] = "true"
				e["SLEEPER_DATABASE_URL"] = "postgres://sleeper"
			}},
			{"invalid bool", func(e map[string]string) {
				e["SLEEPER_SYNC_ENABLED"] = "maybe"
			}},
			{"zero interval", func(e map[string]string) {
				e["SLEEPER_SYNC_INTERVAL"] = "0s"
			}},
			{"negative TTL", func(e map[string]string) {
				e["SLEEPER_SYNC_PLAYERS_TTL"] = "-1h"
			}},
			{"invalid season range", func(e map[string]string) {
				e["SLEEPER_SYNC_START_SEASON"] = "2026"
				e["SLEEPER_SYNC_END_SEASON"] = "2024"
			}},
			{"negative end season", func(e map[string]string) {
				e["SLEEPER_SYNC_END_SEASON"] = "-1"
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env := baseTestEnv()
				tc.mod(env)
				if _, err := loadEnvironmentFrom(mapGetenv(env)); err == nil {
					t.Fatalf("expected error for %s, got nil", tc.name)
				}
			})
		}
	})
}
