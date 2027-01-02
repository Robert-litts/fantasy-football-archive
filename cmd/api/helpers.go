package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/validator"
	"github.com/joho/godotenv"
	"github.com/julienschmidt/httprouter"
)

type envelope map[string]any

func (app *application) readNamedIDParam(r *http.Request, name string) (int64, error) {
	params := httprouter.ParamsFromContext(r.Context())
	id, err := strconv.ParseInt(params.ByName(name), 10, 64)
	if err != nil || id < 1 {
		return 0, fmt.Errorf("invalid %s parameter", name)
	}
	return id, nil
}

func (app *application) readIDParam(r *http.Request) (int64, error) {
	return app.readNamedIDParam(r, "id")
}

func (app *application) readTeamIDParam(r *http.Request) (int64, error) {
	return app.readNamedIDParam(r, "teamId")
}

func (app *application) readWeekParam(r *http.Request) (int64, error) {
	params := httprouter.ParamsFromContext(r.Context())
	id, err := strconv.ParseInt(params.ByName("week"), 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("invalid Week parameter")
	}
	return id, nil
}

func (app *application) writeJSON(w http.ResponseWriter, status int, data envelope, headers http.Header) error {
	js, err := json.MarshalIndent(data, "", "\t")
	if err != nil {
		return err
	}
	js = append(js, '\n')
	for key, value := range headers {
		w.Header()[key] = value
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(js)

	return nil
}

func (app *application) readString(qs url.Values, key string, defaultValue string) string {
	s := qs.Get(key)
	if s == "" {
		return defaultValue
	}
	return s
}

func (app *application) readInt(qs url.Values, key string, defaultValue int, v *validator.Validator) int {
	s := qs.Get(key)
	if s == "" {
		return defaultValue
	}
	i, err := strconv.Atoi(s)
	if err != nil {
		v.AddError(key, "must be an integer value")
		return defaultValue
	}
	return i
}

func (app *application) readIntQuery(qs url.Values, key string, v *validator.Validator) int32 {
	s := qs.Get(key)
	if s == "" {
		return -1 // Sentinel value to indicate "no value"
	}
	i, err := strconv.Atoi(s)
	if err != nil {
		v.AddError(key, "must be an integer value")
		return -1 // Return sentinel value on error
	}
	return int32(i) // Return the valid int32 value
}

func parseOwnerAliasesJSON(raw string) (map[string]string, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]string{}, nil
	}

	aliases := make(map[string]string)
	if err := json.Unmarshal([]byte(raw), &aliases); err != nil {
		return nil, fmt.Errorf("invalid OWNER_ALIASES_JSON: %w", err)
	}

	return normalizeOwnerAliasMap(aliases, "OWNER_ALIASES_JSON")
}

type sleeperSyncConfig struct {
	enabled           bool
	dsn               string
	userID            string
	sport             string
	apiBaseURL        string
	interval          time.Duration
	playersRefreshTTL time.Duration
	startSeason       int
	endSeason         int
	runOnStartup      bool
}

type envConfig struct {
	sleeperLeagueID           string
	sleeperMainLeagueID       string
	demoMode                  bool
	leaguePasscode            string
	sessionMaxAge             time.Duration
	port                      int
	env                       string
	ownerAliases              map[string]string
	ownerIdentitiesFile       string
	dsn                       string
	sleeperDSN                string
	sleeperSync               sleeperSyncConfig
	dbMaxOpenConns            int
	dbMaxIdleConns            int
	dbMaxIdleTime             time.Duration
	espnPositionLookupEnabled  bool
	sleeperLiveMatchupsEnabled bool
	sleeperLiveMatchupsTTL     time.Duration
	statsCacheTTL              time.Duration
}

func loadEnvironment() (envConfig, error) {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env found, using system .env variables")
	}
	return loadEnvironmentFrom(os.Getenv)
}

func loadEnvironmentFrom(getenv func(string) string) (envConfig, error) {
	var cfg envConfig

	cfg.sleeperLeagueID = getenv("SLEEPER_LEAGUE_ID")
	if cfg.sleeperLeagueID == "" {
		log.Println("WARNING: SLEEPER_LEAGUE_ID environment variable not set; live draft time lookup will be skipped")
	}
	cfg.sleeperMainLeagueID = strings.TrimSpace(getenv("SLEEPER_MAIN_LEAGUE_ID"))

	port, err := strconv.Atoi(getenv("PORT"))
	if err != nil {
		return envConfig{}, errors.New("PORT environment variable not set")
	}
	cfg.port = port

	cfg.env = getenv("ENV")
	if cfg.env == "" {
		return envConfig{}, errors.New("ENV environment variable not set")
	}

	if raw := strings.TrimSpace(getenv("DEMO_MODE")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return envConfig{}, fmt.Errorf("invalid DEMO_MODE: %w", err)
		}
		cfg.demoMode = parsed
	}

	cfg.leaguePasscode = strings.TrimSpace(getenv("LEAGUE_PASSCODE"))
	if !cfg.demoMode && cfg.leaguePasscode == "" {
		return envConfig{}, errors.New("LEAGUE_PASSCODE environment variable must be set when DEMO_MODE is false")
	}

	cfg.sessionMaxAge = defaultSessionMaxAge
	if raw := strings.TrimSpace(getenv("SESSION_MAX_AGE")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return envConfig{}, fmt.Errorf("invalid SESSION_MAX_AGE: %w", err)
		}
		if parsed <= 0 {
			return envConfig{}, errors.New("invalid SESSION_MAX_AGE: must be positive")
		}
		cfg.sessionMaxAge = parsed
	}

	ownerAliases, err := parseOwnerAliasesJSON(getenv("OWNER_ALIASES_JSON"))
	if err != nil {
		return envConfig{}, err
	}
	cfg.ownerAliases = ownerAliases
	cfg.ownerIdentitiesFile = ownerIdentitiesPathFromEnv(getenv)

	cfg.dsn = getenv("ESPN_DATABASE_URL")
	if cfg.dsn == "" {
		cfg.dsn = getenv("DB_URL")
	}
	if cfg.dsn == "" {
		return envConfig{}, errors.New("ESPN_DATABASE_URL or DB_URL environment variable not set")
	}

	cfg.sleeperDSN = getenv("SLEEPER_DATABASE_URL")

	dbMaxOpenConns, err := strconv.Atoi(getenv("DB_MAX_OPEN_CONNS"))
	if err != nil {
		return envConfig{}, errors.New("DB_MAX_OPEN_CONNS environment variable not set")
	}
	cfg.dbMaxOpenConns = dbMaxOpenConns

	dbMaxIdleConns, err := strconv.Atoi(getenv("DB_MAX_IDLE_CONNS"))
	if err != nil {
		return envConfig{}, errors.New("DB_MAX_IDLE_CONNS environment variable not set")
	}
	cfg.dbMaxIdleConns = dbMaxIdleConns

	dbMaxIdleTime, err := time.ParseDuration(getenv("DB_MAX_IDLE_TIME"))
	if err != nil {
		return envConfig{}, errors.New("DB_MAX_IDLE_TIME environment variable not set")
	}
	cfg.dbMaxIdleTime = dbMaxIdleTime

	espnPositionLookupEnabled := true
	if raw := strings.TrimSpace(getenv("ESPN_POSITION_LOOKUP_ENABLED")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return envConfig{}, fmt.Errorf("invalid ESPN_POSITION_LOOKUP_ENABLED: %w", err)
		}
		espnPositionLookupEnabled = parsed
	}
	cfg.espnPositionLookupEnabled = espnPositionLookupEnabled

	sleeperLiveMatchupsEnabled := true
	if raw := strings.TrimSpace(getenv("SLEEPER_LIVE_MATCHUPS_ENABLED")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return envConfig{}, fmt.Errorf("invalid SLEEPER_LIVE_MATCHUPS_ENABLED: %w", err)
		}
		sleeperLiveMatchupsEnabled = parsed
	}
	cfg.sleeperLiveMatchupsEnabled = sleeperLiveMatchupsEnabled

	sleeperLiveMatchupsTTL := defaultSleeperLiveMatchupsTTL
	if raw := strings.TrimSpace(getenv("SLEEPER_LIVE_MATCHUPS_TTL")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return envConfig{}, fmt.Errorf("invalid SLEEPER_LIVE_MATCHUPS_TTL: %w", err)
		}
		if parsed <= 0 {
			return envConfig{}, errors.New("invalid SLEEPER_LIVE_MATCHUPS_TTL: must be positive")
		}
		sleeperLiveMatchupsTTL = parsed
	}
	cfg.sleeperLiveMatchupsTTL = sleeperLiveMatchupsTTL

	statsCacheTTL := defaultStatsCacheTTL
	if raw := strings.TrimSpace(getenv("STATS_CACHE_TTL")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return envConfig{}, fmt.Errorf("invalid STATS_CACHE_TTL: %w", err)
		}
		if parsed < 0 {
			return envConfig{}, fmt.Errorf("invalid STATS_CACHE_TTL: must be non-negative")
		}
		statsCacheTTL = parsed
	}
	cfg.statsCacheTTL = statsCacheTTL

	syncCfg, err := loadSleeperSyncConfig(getenv, cfg.sleeperDSN)
	if err != nil {
		return envConfig{}, err
	}
	if cfg.demoMode && syncCfg.enabled {
		return envConfig{}, errors.New("SLEEPER_SYNC_ENABLED cannot be enabled when DEMO_MODE=true")
	}
	cfg.sleeperSync = syncCfg

	return cfg, nil
}

// NewNullString converts a string to sql.NullString
func NewNullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{Valid: false}
	}
	return sql.NullString{String: s, Valid: true}
}

// ToNullString converts *string to sql.NullString
func ToNullString(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{Valid: false}
	}
	return sql.NullString{String: *s, Valid: true}
}

// FromNullString converts sql.NullString to *string
func FromNullString(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	return &ns.String
}

const (
	defaultSleeperSyncInterval   = 6 * time.Hour
	defaultSleeperSyncPlayersTTL = 24 * time.Hour
	defaultSleeperSyncStartYear  = 2022
)

func firstNonEmptyEnv(getenv func(string) string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func loadSleeperSyncConfig(getenv func(string) string, sleeperDSN string) (sleeperSyncConfig, error) {
	cfg := sleeperSyncConfig{
		enabled:           false,
		dsn:               strings.TrimSpace(getenv("SLEEPER_SYNC_DATABASE_URL")),
		userID:            strings.TrimSpace(getenv("SLEEPER_USER_ID")),
		sport:             firstNonEmptyEnv(getenv, "SLEEPER_SYNC_SPORT", "SLEEPER_SPORT"),
		apiBaseURL:        strings.TrimSpace(getenv("SLEEPER_API_BASE_URL")),
		interval:          defaultSleeperSyncInterval,
		playersRefreshTTL: defaultSleeperSyncPlayersTTL,
		startSeason:       defaultSleeperSyncStartYear,
		endSeason:         0,
		runOnStartup:      true,
	}
	if cfg.dsn == "" {
		cfg.dsn = strings.TrimSpace(sleeperDSN)
	}
	if cfg.sport == "" {
		cfg.sport = "nfl"
	}
	if cfg.apiBaseURL == "" {
		cfg.apiBaseURL = sleeper.DefaultBaseURL
	}

	if raw := strings.TrimSpace(getenv("SLEEPER_SYNC_ENABLED")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return sleeperSyncConfig{}, fmt.Errorf("invalid SLEEPER_SYNC_ENABLED: %w", err)
		}
		cfg.enabled = parsed
	}

	if raw := strings.TrimSpace(getenv("SLEEPER_SYNC_RUN_ON_STARTUP")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return sleeperSyncConfig{}, fmt.Errorf("invalid SLEEPER_SYNC_RUN_ON_STARTUP: %w", err)
		}
		cfg.runOnStartup = parsed
	}

	if raw := strings.TrimSpace(getenv("SLEEPER_SYNC_INTERVAL")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return sleeperSyncConfig{}, fmt.Errorf("invalid SLEEPER_SYNC_INTERVAL: %w", err)
		}
		if parsed <= 0 {
			return sleeperSyncConfig{}, errors.New("invalid SLEEPER_SYNC_INTERVAL: must be positive")
		}
		cfg.interval = parsed
	}

	if raw := firstNonEmptyEnv(getenv, "SLEEPER_SYNC_PLAYERS_TTL", "PLAYERS_REFRESH_TTL"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return sleeperSyncConfig{}, fmt.Errorf("invalid SLEEPER_SYNC_PLAYERS_TTL: %w", err)
		}
		if parsed <= 0 {
			return sleeperSyncConfig{}, errors.New("invalid SLEEPER_SYNC_PLAYERS_TTL: must be positive")
		}
		cfg.playersRefreshTTL = parsed
	}

	if raw := firstNonEmptyEnv(getenv, "SLEEPER_SYNC_START_SEASON", "START_SEASON"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			return sleeperSyncConfig{}, errors.New("invalid SLEEPER_SYNC_START_SEASON: must be a positive integer")
		}
		cfg.startSeason = parsed
	}

	if raw := firstNonEmptyEnv(getenv, "SLEEPER_SYNC_END_SEASON", "END_SEASON"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			return sleeperSyncConfig{}, errors.New("invalid SLEEPER_SYNC_END_SEASON: must be a non-negative integer")
		}
		cfg.endSeason = parsed
	}

	if cfg.endSeason > 0 && cfg.startSeason > cfg.endSeason {
		return sleeperSyncConfig{}, fmt.Errorf("invalid Sleeper sync season range: start season %d exceeds end season %d", cfg.startSeason, cfg.endSeason)
	}

	if cfg.enabled {
		if cfg.dsn == "" {
			return sleeperSyncConfig{}, errors.New("SLEEPER_SYNC_DATABASE_URL or SLEEPER_DATABASE_URL must be set when SLEEPER_SYNC_ENABLED=true")
		}
		if cfg.userID == "" {
			return sleeperSyncConfig{}, errors.New("SLEEPER_USER_ID must be set when SLEEPER_SYNC_ENABLED=true")
		}
	}

	return cfg, nil
}
