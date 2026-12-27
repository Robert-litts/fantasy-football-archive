package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleepersync"
	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
	"github.com/gorilla/sessions"
	_ "github.com/lib/pq"
	"github.com/rbcervilla/redisstore/v9"
	"github.com/redis/go-redis/v9"
)

var version = "development"

type AuthConfig struct {
	BaseCallbackURL string
	Providers       map[string]ProviderConfig
}

// ProviderConfig holds the configuration for a specific auth provider
type ProviderConfig struct {
	Name            string
	ClientID        string
	ClientSecret    string
	Scopes          []string
	BaseCallbackURL string
	ExtraConfig     map[string]string
}

type databaseConfig struct {
	dsn          string
	maxOpenConns int
	maxIdleConns int
	maxIdleTime  time.Duration
}

type sleeperQueryStore interface {
	ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error)
	ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error)
	ListDraftPicksByLeague(context.Context, int64) ([]sleeperdb.ListDraftPicksByLeagueRow, error)
	ListDraftHistoryByLeague(context.Context, int64) ([]sleeperdb.ListDraftHistoryByLeagueRow, error)
	ListPlayerPositionsByESPNIDs(context.Context, []string) ([]sleeperdb.PlayerPositionByESPNID, error)
	ListMatchupsByLeague(context.Context, int64) ([]sleeperdb.Matchup, error)
	ListPlayoffBracketMatchupsByLeague(context.Context, int64) ([]sleeperdb.PlayoffBracketMatchup, error)
	ListRosterEntriesByLeagueAndWeek(context.Context, sleeperdb.ListRosterEntriesByLeagueAndWeekParams) ([]sleeperdb.ListRosterEntriesByLeagueAndWeekRow, error)
	ListRosterEntriesByLeagueWeekAndRoster(context.Context, sleeperdb.ListRosterEntriesByLeagueWeekAndRosterParams) ([]sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow, error)
}

type sleeperSyncRunLister interface {
	ListRecentSyncRuns(context.Context, int32) ([]sleeperdb.SleeperSyncRun, error)
}

var _ sleeperQueryStore = (*sleeperdb.Queries)(nil)
var _ sleeperSyncRunLister = (*sleeperdb.Queries)(nil)

type config struct {
	port                int
	env                 string
	ownerAliases        map[string]string
	ownerIdentitiesFile string
	db                  databaseConfig
	sleeperDB           databaseConfig
	redis               struct {
		addr     string
		password string
		db       int
	}
	auth struct {
		baseCallbackURL string
		providers       map[string]ProviderConfig
	}
	sleeperLeagueID           string
	sleeperMainLeagueID       string
	sleeperSync               sleeperSyncConfig
	espnPositionLookupEnabled bool
	statsCacheTTL             time.Duration
}

type dependencyPinger func(context.Context) error

type application struct {
	config                config
	logger                *slog.Logger
	queries               *db.Queries
	teamByID              teamByIDGetter
	sleeperQueries        sleeperQueryStore
	sleeperSyncRuns       sleeperSyncRunLister
	sleeperSyncStartupErr string
	archive               *archive.Service
	sessionStore          sessions.Store
	wg                    sync.WaitGroup
	bgCancel              context.CancelFunc
	authManager           *AuthManager
	redisClient           *redis.Client
	espnPing              dependencyPinger
	sleeperPing           dependencyPinger
	redisPing             dependencyPinger
	draftTime             DraftTimeLookup
	espnPositions         ESPNAthletePositionLookup
	seasonResults         func(*http.Request) (archive.SeasonResultList, error)
	statsPageData         func(context.Context) (appstats.PageData, error)
	statsCache            *statsPageCache
	playersCache          *playersIndexCache
}

func main() {
	// Load environment variables
	envCfg, err := loadEnvironment()
	if err != nil {
		log.Fatal(err)
	}

	var cfg config

	//Command line flags, default values set via .env variables
	flag.IntVar(&cfg.port, "port", envCfg.port, "API Server Port")
	flag.StringVar(&cfg.env, "env", envCfg.env, "Environment (development|staging|production)")
	flag.StringVar(&cfg.db.dsn, "db-dsn", envCfg.dsn, "PostgreSQL DSN")
	flag.StringVar(&cfg.sleeperDB.dsn, "sleeper-db-dsn", envCfg.sleeperDSN, "Sleeper archive PostgreSQL DSN")
	flag.IntVar(&cfg.db.maxOpenConns, "db-max-open-conns", envCfg.dbMaxOpenConns, "PostgreSQL max open connections")
	flag.IntVar(&cfg.db.maxIdleConns, "db-max-idle-conns", envCfg.dbMaxIdleConns, "PostgreSQL max idle connections")
	flag.DurationVar(&cfg.db.maxIdleTime, "db-max-idle-time", envCfg.dbMaxIdleTime, "PostgreSQL max connection idle time")
	flag.Parse()

	cfg.sleeperDB.maxOpenConns = cfg.db.maxOpenConns
	cfg.sleeperDB.maxIdleConns = cfg.db.maxIdleConns
	cfg.sleeperDB.maxIdleTime = cfg.db.maxIdleTime

	cfg.sleeperLeagueID = envCfg.sleeperLeagueID
	cfg.sleeperMainLeagueID = envCfg.sleeperMainLeagueID
	cfg.sleeperSync = envCfg.sleeperSync
	cfg.espnPositionLookupEnabled = envCfg.espnPositionLookupEnabled
	cfg.statsCacheTTL = envCfg.statsCacheTTL
	cfg.ownerAliases = envCfg.ownerAliases
	cfg.ownerIdentitiesFile = envCfg.ownerIdentitiesFile
	cfg.redis.addr = envCfg.redisAddr
	cfg.redis.password = envCfg.redisPassword
	cfg.redis.db = envCfg.redisDB
	cfg.auth.baseCallbackURL = envCfg.baseCallbackURL
	cfg.auth.providers = map[string]ProviderConfig{
		"auth0": {
			Name:            "auth0",
			ClientID:        os.Getenv("AUTH0_CLIENT_ID"),
			ClientSecret:    os.Getenv("AUTH0_CLIENT_SECRET"),
			Scopes:          []string{"openid", "profile", "email"},
			BaseCallbackURL: cfg.auth.baseCallbackURL,
			ExtraConfig: map[string]string{
				"issuer": envCfg.auth0IssuerURL,
			},
		},
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	redisClient, err := openRedis(cfg)
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
	defer redisClient.Close()

	logger.Info("redis connection established")

	store, err := redisstore.NewRedisStore(context.Background(), redisClient)
	if err != nil {
		logger.Error("failed to create Redis session store", "error", err)
		os.Exit(1)
	}

	// Configure session options
	store.KeyPrefix("session_")
	store.Options(sessions.Options{
		Path:     "/",
		MaxAge:   3600 * 24, // 24 hours
		HttpOnly: true,
		Secure:   envCfg.env == "production", // Only secure in production
		SameSite: http.SameSiteLaxMode,
	})

	dbConn, err := openDB(cfg.db)
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}

	defer dbConn.Close()

	logger.Info("database connection pool established")

	queries := db.New(dbConn)
	var (
		sleeperDBConn   *sql.DB
		sleeperQueries  sleeperQueryStore
		sleeperSyncRuns sleeperSyncRunLister
		sleeperPing     dependencyPinger
	)
	if cfg.sleeperDB.dsn != "" {
		conn, err := openDB(cfg.sleeperDB)
		if err != nil {
			logger.Error(err.Error())
			os.Exit(1)
		}
		defer conn.Close()
		sleeperDBConn = conn

		logger.Info("sleeper database connection pool established")
		sQueries := sleeperdb.New(sleeperDBConn)
		sleeperQueries = sQueries
		sleeperSyncRuns = sQueries
		sleeperPing = sleeperDBConn.PingContext
	} else {
		logger.Warn("sleeper database URL not configured; sleeper archive views will be unavailable")
	}

	if err := ensureOwnerIdentitiesFile(context.Background(), cfg.ownerIdentitiesFile, queries, sleeperQueries, logger); err != nil {
		logger.Error("failed to ensure owner identities file", "error", err, "path", cfg.ownerIdentitiesFile)
		os.Exit(1)
	}
	identityAliases, err := parseOwnerIdentitiesFile(cfg.ownerIdentitiesFile)
	if err != nil {
		logger.Error("failed to load owner identities file", "error", err, "path", cfg.ownerIdentitiesFile)
		os.Exit(1)
	}
	cfg.ownerAliases, err = mergeOwnerAliases(identityAliases, cfg.ownerAliases)
	if err != nil {
		logger.Error("failed to merge owner aliases", "error", err)
		os.Exit(1)
	}

	var espnPositions ESPNAthletePositionLookup
	if cfg.espnPositionLookupEnabled {
		espnPositions = NewESPNAthletePositionLookup(logger)
	} else {
		logger.Info("live ESPN athlete position lookup disabled via ESPN_POSITION_LOOKUP_ENABLED")
	}

	archiveSvc := archive.New(queries, queries, sleeperQueries, sleeperQueries, cfg.ownerAliases, cfg.sleeperMainLeagueID)
	archiveSvc.SetCacheTTL(cfg.statsCacheTTL)

	app := &application{
		config:          cfg,
		logger:          logger,
		queries:         queries,
		sleeperQueries:  sleeperQueries,
		sleeperSyncRuns: sleeperSyncRuns,
		archive:         archiveSvc,
		sessionStore:    store,
		authManager:     NewAuthManager(),
		redisClient:     redisClient,
		espnPing:        dbConn.PingContext,
		sleeperPing:     sleeperPing,
		redisPing:       func(ctx context.Context) error { return redisClient.Ping(ctx).Err() },
		draftTime:       NewDraftTimeLookup(logger),
		espnPositions:   espnPositions,
		statsCache:      newStatsPageCache(cfg.statsCacheTTL),
		playersCache:    newPlayersIndexCache(cfg.statsCacheTTL),
	}
	app.seasonResults = app.seasonResultsPage

	// Initialize the auth providers
	ctx := context.Background()
	for _, providerConfig := range cfg.auth.providers {
		if err := app.authManager.RegisterProvider(ctx, providerConfig); err != nil {
			logger.Error("failed to register provider", "error", err, "provider", providerConfig.Name)
			os.Exit(1)
		}
	}

	if cfg.sleeperSync.enabled {
		syncDBConn := sleeperDBConn
		if syncDBConn == nil || cfg.sleeperSync.dsn != cfg.sleeperDB.dsn {
			dedicatedConn, err := openDB(databaseConfig{
				dsn:          cfg.sleeperSync.dsn,
				maxOpenConns: 4,
				maxIdleConns: 2,
				maxIdleTime:  5 * time.Minute,
			})
			if err != nil {
				logger.Error("failed to connect to sleeper sync database; background sync disabled", "error", err)
				app.sleeperSyncStartupErr = err.Error()
			} else {
				syncDBConn = dedicatedConn
				defer syncDBConn.Close()
			}
		}

		if app.sleeperSyncStartupErr == "" && syncDBConn != nil {
			initCtx, initCancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := sleepersync.EnsureSyncRunsSchema(initCtx, syncDBConn)
			initCancel()
			if err != nil {
				logger.Error("failed to ensure sleeper_sync_runs schema; background sync disabled", "error", err)
				app.sleeperSyncStartupErr = err.Error()
			} else {
				syncClient := sleeper.NewClient(cfg.sleeperSync.apiBaseURL, sleeper.DefaultTimeout)
				syncSvc := sleepersync.NewService(sleepersync.Config{
					SleeperUserID:       cfg.sleeperSync.userID,
					SleeperMainLeagueID: cfg.sleeperMainLeagueID,
					SleeperSport:        cfg.sleeperSync.sport,
					StartSeason:         cfg.sleeperSync.startSeason,
					EndSeason:           cfg.sleeperSync.endSeason,
					PlayersRefreshTTL:   cfg.sleeperSync.playersRefreshTTL,
				}, syncClient, sleeperdb.New(syncDBConn))
				syncSvc.SetLocker(sleepersync.NewPostgresLocker(syncDBConn))

				bgCtx, bgCancel := context.WithCancel(context.Background())
				app.bgCancel = bgCancel
				defer bgCancel()
				app.startSleeperSyncWorker(bgCtx, syncSvc)
			}
		}
	}

	// Call app.serve() to start the server.
	err = app.serve()
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
}

func openDB(cfg databaseConfig) (*sql.DB, error) {
	// Use sql.Open() to create an empty connection pool, using the DSN from the config
	// struct.
	db, err := sql.Open("postgres", cfg.dsn)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(cfg.maxOpenConns)
	db.SetMaxIdleConns(cfg.maxIdleConns)
	db.SetConnMaxIdleTime(cfg.maxIdleTime)

	// Create a context with a 5-second timeout deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Use PingContext() to establish a new connection to the database, passing in the
	// context we created above as a parameter. If the connection couldn't be
	// established successfully within the 5 second deadline, then this will return an
	// error. If we get this error, or any other, we close the connection pool and
	// return the error.
	err = db.PingContext(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}

	// Return the sql.DB connection pool.
	return db, nil
}

func openRedis(cfg config) (*redis.Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.redis.addr,
		Password: cfg.redis.password,
		DB:       cfg.redis.db,
	})

	// Test the connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := rdb.Ping(ctx).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	return rdb, nil
}
