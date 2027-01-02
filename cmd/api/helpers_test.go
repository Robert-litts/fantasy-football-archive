package main

import (
	"testing"
	"time"
)

func baseTestEnv() map[string]string {
	return map[string]string{
		"PORT":              "4000",
		"ENV":               "development",
		"LEAGUE_PASSCODE":   "test-passcode",
		"ESPN_DATABASE_URL": "postgres://user:pass@localhost:5432/espn?sslmode=disable",
		"DB_MAX_OPEN_CONNS": "25",
		"DB_MAX_IDLE_CONNS": "25",
		"DB_MAX_IDLE_TIME":  "1h15m",
	}
}

func mapGetenv(env map[string]string) func(string) string {
	return func(key string) string {
		return env[key]
	}
}

func TestLoadEnvironmentFromDefaultsWithoutAuth0OrRedis(t *testing.T) {
	env := baseTestEnv()

	cfg, err := loadEnvironmentFrom(mapGetenv(env))
	if err != nil {
		t.Fatalf("loadEnvironmentFrom returned error: %v", err)
	}

	if cfg.port != 4000 {
		t.Fatalf("port = %d; want 4000", cfg.port)
	}
	if cfg.env != "development" {
		t.Fatalf("env = %q; want development", cfg.env)
	}
	if cfg.demoMode {
		t.Fatal("demoMode = true; want false by default")
	}
	if cfg.leaguePasscode != "test-passcode" {
		t.Fatalf("leaguePasscode = %q; want test-passcode", cfg.leaguePasscode)
	}
	if cfg.sessionMaxAge != defaultSessionMaxAge {
		t.Fatalf("sessionMaxAge = %s; want %s", cfg.sessionMaxAge, defaultSessionMaxAge)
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
	env["SESSION_MAX_AGE"] = "720h"
	// Legacy Auth0/Redis keys must be ignored gracefully during cutover.
	env["AUTH0_DOMAIN"] = "old.example.com"
	env["BASE_CALLBACK_URL"] = "https://old.example.com"
	env["REDIS_DB"] = "not-even-needed"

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
	if cfg.sessionMaxAge != 720*time.Hour {
		t.Fatalf("sessionMaxAge = %s; want 720h0m0s", cfg.sessionMaxAge)
	}

	env["STATS_CACHE_TTL"] = "0"
	disabledCfg, err := loadEnvironmentFrom(mapGetenv(env))
	if err != nil {
		t.Fatalf("STATS_CACHE_TTL=0 returned error: %v", err)
	}
	if disabledCfg.statsCacheTTL != 0 {
		t.Fatalf("disabled statsCacheTTL = %s; want 0", disabledCfg.statsCacheTTL)
	}

	// DEMO_MODE allows omitting LEAGUE_PASSCODE.
	demoEnv := baseTestEnv()
	delete(demoEnv, "LEAGUE_PASSCODE")
	demoEnv["DEMO_MODE"] = "true"
	demoCfg, err := loadEnvironmentFrom(mapGetenv(demoEnv))
	if err != nil {
		t.Fatalf("DEMO_MODE=true without LEAGUE_PASSCODE returned error: %v", err)
	}
	if !demoCfg.demoMode {
		t.Fatal("expected demoMode=true")
	}
}

func TestLoadEnvironmentFromRejectsMissingOrInvalidVars(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "invalid PORT", key: "PORT", value: "abc"},
		{name: "missing ENV", key: "ENV", value: ""},
		{name: "missing LEAGUE_PASSCODE when not demo", key: "LEAGUE_PASSCODE", value: "   "},
		{name: "invalid DEMO_MODE", key: "DEMO_MODE", value: "maybe"},
		{name: "invalid SESSION_MAX_AGE", key: "SESSION_MAX_AGE", value: "forever"},
		{name: "zero SESSION_MAX_AGE", key: "SESSION_MAX_AGE", value: "0s"},
		{name: "negative SESSION_MAX_AGE", key: "SESSION_MAX_AGE", value: "-1h"},
		{name: "malformed OWNER_ALIASES_JSON", key: "OWNER_ALIASES_JSON", value: "{bad json"},
		{name: "missing database URL", key: "ESPN_DATABASE_URL", value: ""},
		{name: "invalid DB_MAX_OPEN_CONNS", key: "DB_MAX_OPEN_CONNS", value: "nope"},
		{name: "invalid DB_MAX_IDLE_CONNS", key: "DB_MAX_IDLE_CONNS", value: "nope"},
		{name: "invalid DB_MAX_IDLE_TIME", key: "DB_MAX_IDLE_TIME", value: "forever"},
		{name: "invalid ESPN_POSITION_LOOKUP_ENABLED", key: "ESPN_POSITION_LOOKUP_ENABLED", value: "maybe"},
		{name: "invalid SLEEPER_LIVE_MATCHUPS_ENABLED", key: "SLEEPER_LIVE_MATCHUPS_ENABLED", value: "maybe"},
		{name: "invalid SLEEPER_LIVE_MATCHUPS_TTL", key: "SLEEPER_LIVE_MATCHUPS_TTL", value: "soon"},
		{name: "zero SLEEPER_LIVE_MATCHUPS_TTL", key: "SLEEPER_LIVE_MATCHUPS_TTL", value: "0s"},
		{name: "negative SLEEPER_LIVE_MATCHUPS_TTL", key: "SLEEPER_LIVE_MATCHUPS_TTL", value: "-10s"},
		{name: "invalid STATS_CACHE_TTL", key: "STATS_CACHE_TTL", value: "soon"},
		{name: "negative STATS_CACHE_TTL", key: "STATS_CACHE_TTL", value: "-1m"},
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

	t.Run("DEMO_MODE rejects SLEEPER_SYNC_ENABLED=true", func(t *testing.T) {
		env := baseTestEnv()
		env["DEMO_MODE"] = "true"
		env["SLEEPER_DATABASE_URL"] = "postgres://sleeper"
		env["SLEEPER_SYNC_ENABLED"] = "true"
		env["SLEEPER_USER_ID"] = "u1"
		if _, err := loadEnvironmentFrom(mapGetenv(env)); err == nil {
			t.Fatal("expected error when DEMO_MODE=true and SLEEPER_SYNC_ENABLED=true")
		}
	})
}

func TestLoadEnvironmentFromSleeperLiveMatchupsConfig(t *testing.T) {
	cfg, err := loadEnvironmentFrom(mapGetenv(baseTestEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.sleeperLiveMatchupsEnabled || cfg.sleeperLiveMatchupsTTL != 60*time.Second {
		t.Fatalf("unexpected defaults: enabled=%t ttl=%v", cfg.sleeperLiveMatchupsEnabled, cfg.sleeperLiveMatchupsTTL)
	}

	env := baseTestEnv()
	env["SLEEPER_LIVE_MATCHUPS_ENABLED"] = "false"
	env["SLEEPER_LIVE_MATCHUPS_TTL"] = "2m"
	cfg2, err := loadEnvironmentFrom(mapGetenv(env))
	if err != nil {
		t.Fatalf("unexpected override error: %v", err)
	}
	if cfg2.sleeperLiveMatchupsEnabled || cfg2.sleeperLiveMatchupsTTL != 2*time.Minute {
		t.Fatalf("unexpected overrides: enabled=%t ttl=%v", cfg2.sleeperLiveMatchupsEnabled, cfg2.sleeperLiveMatchupsTTL)
	}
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
