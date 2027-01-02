package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleepersync"
	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
	_ "github.com/lib/pq"
)

var version = "development"

type databaseConfig struct {
	dsn          string
	maxOpenConns int
	maxIdleConns int
	maxIdleTime  time.Duration
}

type sleeperQueryStore interface {
	ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error)
	GetLeagueByID(context.Context, int64) (sleeperdb.League, error)
	ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error)
	ListDraftPicksByLeague(context.Context, int64) ([]sleeperdb.ListDraftPicksByLeagueRow, error)
	ListDraftHistoryByLeague(context.Context, int64) ([]sleeperdb.ListDraftHistoryByLeagueRow, error)
	ListPlayerPositionsByESPNIDs(context.Context, []string) ([]sleeperdb.PlayerPositionByESPNID, error)
	ListPlayersBySleeperIDs(context.Context, []string) ([]sleeperdb.Player, error)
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
var _ sleeperQueryStore = (*sleeperdb.CompatQueries)(nil)
var _ sleeperSyncRunLister = (*sleeperdb.CompatQueries)(nil)

type config struct {
	port                      int
	env                       string
	demoMode                  bool
	leaguePasscode            string
	sessionMaxAge             time.Duration
	ownerAliases              map[string]string
	ownerIdentitiesFile       string
	db                        databaseConfig
	sleeperDB                 databaseConfig
	sleeperLeagueID           string
	sleeperMainLeagueID       string
	sleeperSync                sleeperSyncConfig
	espnPositionLookupEnabled  bool
	sleeperLiveMatchupsEnabled bool
	sleeperLiveMatchupsTTL     time.Duration
	statsCacheTTL              time.Duration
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
	auth                  *passcodeAuth
	authCheck             func(*http.Request) bool
	wg                    sync.WaitGroup
	bgCancel              context.CancelFunc
	espnPing              dependencyPinger
	sleeperPing           dependencyPinger
	draftTime           DraftTimeLookup
	espnPositions       ESPNAthletePositionLookup
	sleeperLiveMatchups SleeperLiveMatchupsLookup
	seasonResults       func(*http.Request) (archive.SeasonResultList, error)
	statsPageData         func(context.Context) (appstats.PageData, error)
	statsCache            *statsPageCache
	playersCache          *playersIndexCache
}

func main() {
	envCfg, err := loadEnvironment()
	if err != nil {
		log.Fatal(err)
	}

	var cfg config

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

	cfg.demoMode = envCfg.demoMode
	cfg.leaguePasscode = envCfg.leaguePasscode
	cfg.sessionMaxAge = envCfg.sessionMaxAge
	cfg.sleeperLeagueID = envCfg.sleeperLeagueID
	cfg.sleeperMainLeagueID = envCfg.sleeperMainLeagueID
	cfg.sleeperSync = envCfg.sleeperSync
	cfg.espnPositionLookupEnabled = envCfg.espnPositionLookupEnabled
	cfg.sleeperLiveMatchupsEnabled = envCfg.sleeperLiveMatchupsEnabled
	cfg.sleeperLiveMatchupsTTL = envCfg.sleeperLiveMatchupsTTL
	cfg.statsCacheTTL = envCfg.statsCacheTTL
	cfg.ownerAliases = envCfg.ownerAliases
	cfg.ownerIdentitiesFile = envCfg.ownerIdentitiesFile

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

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
		sQueries := sleeperdb.NewCompat(sleeperDBConn)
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
	archiveSvc.SetBoxScoreSources(queries, sleeperQueries, sleeperQueries)
	archiveSvc.SetCacheTTL(cfg.statsCacheTTL)
	archiveSvc.SetLogger(logger)

	var auth *passcodeAuth
	if cfg.demoMode {
		logger.Info("running in DEMO_MODE: passcode auth disabled, diagnostics hidden, background sync disabled")
	} else {
		auth = newPasscodeAuth(cfg.leaguePasscode, cfg.sessionMaxAge, strings.EqualFold(cfg.env, "production"))
	}

	var sleeperLiveMatchups SleeperLiveMatchupsLookup
	if cfg.demoMode {
		logger.Info("live Sleeper current-week matchup overlay disabled in DEMO_MODE")
	} else if cfg.sleeperLiveMatchupsEnabled {
		sleeperLiveMatchups = NewSleeperLiveMatchupsLookup(cfg.sleeperSync.apiBaseURL, cfg.sleeperLiveMatchupsTTL, logger)
	} else {
		logger.Info("live Sleeper current-week matchup overlay disabled via SLEEPER_LIVE_MATCHUPS_ENABLED")
	}

	app := &application{
		config:              cfg,
		logger:              logger,
		queries:             queries,
		sleeperQueries:      sleeperQueries,
		sleeperSyncRuns:     sleeperSyncRuns,
		archive:             archiveSvc,
		auth:                auth,
		espnPing:            dbConn.PingContext,
		sleeperPing:         sleeperPing,
		draftTime:           NewDraftTimeLookup(logger),
		espnPositions:       espnPositions,
		sleeperLiveMatchups: sleeperLiveMatchups,
		statsCache:          newStatsPageCache(cfg.statsCacheTTL),
		playersCache:        newPlayersIndexCache(cfg.statsCacheTTL),
	}
	app.seasonResults = app.seasonResultsPage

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
			err := sleepersync.EnsureArchiveSchema(initCtx, syncDBConn)
			initCancel()
			if err != nil {
				logger.Error("failed to ensure sleeper archive schema; background sync disabled", "error", err)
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

	err = app.serve()
	if err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
}

func openDB(cfg databaseConfig) (*sql.DB, error) {
	db, err := sql.Open("postgres", cfg.dsn)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(cfg.maxOpenConns)
	db.SetMaxIdleConns(cfg.maxIdleConns)
	db.SetConnMaxIdleTime(cfg.maxIdleTime)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = db.PingContext(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}
