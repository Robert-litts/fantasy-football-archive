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

func (app *application) readProviderParam(r *http.Request) (string, error) {
	params := httprouter.ParamsFromContext(r.Context())
	provider := params.ByName("provider")

	if provider == "" {
		return "", errors.New("no provider specified")
	}
	return provider, nil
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

type envConfig struct {
	sleeperLeagueID           string
	sleeperMainLeagueID       string
	auth0IssuerURL            string
	baseCallbackURL           string
	port                int
	env                 string
	ownerAliases        map[string]string
	ownerIdentitiesFile string
	dsn                 string
	sleeperDSN          string
	dbMaxOpenConns      int
	dbMaxIdleConns      int
	dbMaxIdleTime       time.Duration
	redisAddr                 string
	redisPassword             string
	redisDB                   int
	espnPositionLookupEnabled bool
	statsCacheTTL             time.Duration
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
	cfg.baseCallbackURL = getenv("BASE_CALLBACK_URL")
	if cfg.baseCallbackURL == "" {
		return envConfig{}, errors.New("BASE_CALLBACK_URL environment variable not set")
	}

	port, err := strconv.Atoi(getenv("PORT"))
	if err != nil {
		return envConfig{}, errors.New("PORT environment variable not set")
	}
	cfg.port = port

	cfg.env = getenv("ENV")
	if cfg.env == "" {
		return envConfig{}, errors.New("ENV environment variable not set")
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

	cfg.redisAddr = getenv("REDIS_ADDR")
	cfg.redisPassword = getenv("REDIS_PASSWORD")
	redisDB, err := strconv.Atoi(getenv("REDIS_DB"))
	if err != nil {
		return envConfig{}, errors.New("failed to convert REDIS_DB to int")
	}
	cfg.redisDB = redisDB

	espnPositionLookupEnabled := true
	if raw := strings.TrimSpace(getenv("ESPN_POSITION_LOOKUP_ENABLED")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return envConfig{}, fmt.Errorf("invalid ESPN_POSITION_LOOKUP_ENABLED: %w", err)
		}
		espnPositionLookupEnabled = parsed
	}
	cfg.espnPositionLookupEnabled = espnPositionLookupEnabled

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

	if rawIssuer := strings.TrimSpace(getenv("AUTH0_ISSUER_URL")); rawIssuer != "" {
		parsed, err := url.Parse(rawIssuer)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return envConfig{}, errors.New("invalid AUTH0_ISSUER_URL: must be a valid http or https URL")
		}
		if strings.EqualFold(cfg.env, "production") && parsed.Scheme != "https" {
			return envConfig{}, errors.New("invalid AUTH0_ISSUER_URL: https scheme is required in production")
		}
		cfg.auth0IssuerURL = rawIssuer
	} else if domain := strings.TrimSpace(getenv("AUTH0_DOMAIN")); domain != "" {
		cfg.auth0IssuerURL = fmt.Sprintf("https://%s/", domain)
	} else {
		cfg.auth0IssuerURL = "https:///"
	}

	return cfg, nil
}

func (app *application) invalidAuthenticationTokenResponse(w http.ResponseWriter, r *http.Request) {
	message := "invalid or missing authentication token"
	app.errorResponse(w, r, http.StatusUnauthorized, message)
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
