package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleepersync"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type cliConfig struct {
	databaseURL         string
	sleeperUserID       string
	sleeperMainLeagueID string
	sleeperSport        string
	sleeperBaseURL      string
	startSeason         int
	endSeason           int
	playersRefreshTTL   time.Duration
	httpTimeout         time.Duration
	dbMaxOpenConns      int
	dbMaxIdleConns      int
	dbMaxIdleTime       time.Duration
}

func modeRequiresUserID(mode string) bool {
	switch mode {
	case "report", "players", "state", "sync-history":
		return false
	default:
		return true
	}
}

func modeRequiresDB(mode string) bool {
	return mode != "state"
}

func loadCLIConfig(mode string, getenv func(string) string) (cliConfig, error) {
	cfg := cliConfig{
		databaseURL: firstNonEmpty(
			getenv("SLEEPER_SYNC_DATABASE_URL"),
			getenv("SLEEPER_DATABASE_URL"),
			getenv("DATABASE_URL"),
		),
		sleeperUserID:       strings.TrimSpace(getenv("SLEEPER_USER_ID")),
		sleeperMainLeagueID: strings.TrimSpace(getenv("SLEEPER_MAIN_LEAGUE_ID")),
		sleeperSport:        getEnvOrDefault(getenv, "SLEEPER_SPORT", "nfl"),
		sleeperBaseURL:      getEnvOrDefault(getenv, "SLEEPER_API_BASE_URL", sleeper.DefaultBaseURL),
		startSeason:         getEnvInt(getenv, "START_SEASON", 2022),
		endSeason:           getEnvInt(getenv, "END_SEASON", 0),
		playersRefreshTTL:   getEnvDuration(getenv, "PLAYERS_REFRESH_TTL", 24*time.Hour),
		httpTimeout:         getEnvDuration(getenv, "HTTP_TIMEOUT", sleeper.DefaultTimeout),
		dbMaxOpenConns:      getEnvInt(getenv, "DB_MAX_OPEN_CONNS", 25),
		dbMaxIdleConns:      getEnvInt(getenv, "DB_MAX_IDLE_CONNS", 25),
		dbMaxIdleTime:       getEnvDuration(getenv, "DB_MAX_IDLE_TIME", 75*time.Minute),
	}

	if modeRequiresDB(mode) && cfg.databaseURL == "" {
		return cliConfig{}, fmt.Errorf("SLEEPER_SYNC_DATABASE_URL, SLEEPER_DATABASE_URL, or DATABASE_URL must be set")
	}
	if modeRequiresUserID(mode) && cfg.sleeperUserID == "" {
		return cliConfig{}, fmt.Errorf("SLEEPER_USER_ID must be set for mode %q", mode)
	}
	if cfg.endSeason > 0 && cfg.startSeason > cfg.endSeason {
		return cliConfig{}, fmt.Errorf("START_SEASON (%d) must be less than or equal to END_SEASON (%d)", cfg.startSeason, cfg.endSeason)
	}

	return cfg, nil
}

func main() {
	mode := flag.String("mode", "inspect", "Mode to run: inspect, report, sync, sync-history, players, leagues, teams, drafts, matchups, weekly-rosters, brackets, backfill-basic, state")
	flag.Parse()

	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		log.Printf("warning: could not load .env: %v", err)
	}

	cfg, err := loadCLIConfig(*mode, os.Getenv)
	if err != nil {
		log.Fatal(err)
	}

	client := sleeper.NewClient(cfg.sleeperBaseURL, cfg.httpTimeout)
	ctx := context.Background()

	if *mode == "state" {
		state, err := client.GetState(ctx, cfg.sleeperSport)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("state keys: %d\n", len(state))
		return
	}

	dbConn, err := openDB(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer dbConn.Close()

	svc := sleepersync.NewService(sleepersync.Config{
		SleeperUserID:       cfg.sleeperUserID,
		SleeperMainLeagueID: cfg.sleeperMainLeagueID,
		SleeperSport:        cfg.sleeperSport,
		StartSeason:         cfg.startSeason,
		EndSeason:           cfg.endSeason,
		PlayersRefreshTTL:   cfg.playersRefreshTTL,
	}, client, sleeperdb.NewCompat(dbConn))
	svc.SetLocker(sleepersync.NewPostgresLocker(dbConn))

	switch *mode {
	case "inspect":
		plans, err := svc.BuildBackfillPlan(ctx)
		if err != nil {
			log.Fatal(err)
		}
		for _, plan := range plans {
			fmt.Printf("season %d: %d leagues\n", plan.Season, len(plan.Leagues))
			for _, league := range plan.Leagues {
				fmt.Printf("  - %s (%s)\n", league.Name, league.LeagueID)
			}
		}
	case "report":
		reports, err := svc.LeagueReports(ctx)
		if err != nil {
			log.Fatal(err)
		}
		printLeagueReports(reports)
	case "sync":
		summary, err := svc.RunTracked(ctx, "incremental")
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf(
			"incremental sync: players=%d (refreshed=%t), leagues=%d (skipped_complete=%d), teams=%d, current_rosters=%d, draft_picks=%d, matchups=%d, weekly_rosters=%d, brackets=%d\n",
			summary.Players,
			summary.PlayersRefreshed,
			summary.Leagues,
			summary.SkippedCompleteLeagues,
			summary.Teams,
			summary.CurrentRosterEntries,
			summary.DraftPicks,
			summary.MatchupEntries,
			summary.WeeklyRosterEntries,
			summary.PlayoffBracketMatchups,
		)
	case "sync-history":
		runs, err := svc.RecentSyncRuns(ctx, 10)
		if err != nil {
			log.Fatal(err)
		}
		printSyncRuns(runs)
	case "players":
		count, err := svc.ArchivePlayers(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("archived %d players\n", count)
	case "leagues":
		count, err := svc.ArchiveLeagues(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("archived %d leagues\n", count)
	case "teams":
		teamCount, rosterEntryCount, err := svc.ArchiveTeamsAndRosters(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("archived %d teams and %d roster entries\n", teamCount, rosterEntryCount)
	case "drafts":
		count, err := svc.ArchiveDrafts(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("archived %d draft picks\n", count)
	case "matchups":
		count, err := svc.ArchiveMatchups(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("archived %d matchup entries\n", count)
	case "weekly-rosters":
		count, err := svc.ArchiveWeeklyRosters(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("archived %d weekly roster entries\n", count)
	case "brackets":
		count, err := svc.ArchivePlayoffBrackets(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("archived %d playoff bracket matchups\n", count)
	case "backfill-basic":
		summary, err := svc.RunTracked(ctx, "backfill-basic")
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf(
			"archived %d players, %d leagues, %d teams, %d roster entries, %d draft picks, %d matchup entries, %d weekly roster entries, and %d playoff bracket matchups\n",
			summary.Players,
			summary.Leagues,
			summary.Teams,
			summary.CurrentRosterEntries,
			summary.DraftPicks,
			summary.MatchupEntries,
			summary.WeeklyRosterEntries,
			summary.PlayoffBracketMatchups,
		)
	default:
		fmt.Fprintf(os.Stderr, "unknown mode %q\n", *mode)
		os.Exit(1)
	}
}

func openDB(ctx context.Context, cfg cliConfig) (*sql.DB, error) {
	conn, err := sql.Open("postgres", cfg.databaseURL)
	if err != nil {
		return nil, err
	}

	conn.SetMaxOpenConns(cfg.dbMaxOpenConns)
	conn.SetMaxIdleConns(cfg.dbMaxIdleConns)
	conn.SetConnMaxIdleTime(cfg.dbMaxIdleTime)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := conn.PingContext(pingCtx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return conn, nil
}

func printLeagueReports(reports []sleeperdb.ListLeagueReportsRow) {
	if len(reports) == 0 {
		fmt.Println("No archived leagues found.")
		return
	}

	for _, report := range reports {
		fmt.Printf("%d %s\n", report.Season, report.Name)
		fmt.Printf("  teams: %d/%d\n", report.TeamCount, report.TotalRosters)
		fmt.Printf("  draft picks: %d\n", report.DraftPickCount)
		fmt.Printf("  matchup weeks: %s\n", sleepersync.WeekRange(report.MatchupMinWeek, report.MatchupMaxWeek))
		fmt.Printf("  matchup entries: %d\n", report.MatchupEntryCount)
		fmt.Printf("  current roster entries: %d\n", report.CurrentRosterEntryCount)
		fmt.Printf("  weekly roster entries: %d (%d scored)\n", report.WeeklyRosterEntryCount, report.WeeklyRosterScoredEntryCount)
		fmt.Printf("  playoff bracket matchups: %d\n", report.PlayoffBracketMatchupCount)
		fmt.Printf("  champion: %s\n", valueOrPlaceholder(report.ChampionTeamName))
		fmt.Printf("  runner-up: %s\n", valueOrPlaceholder(report.RunnerUpTeamName))

		warnings := sleepersync.ReportWarnings(report)
		if len(warnings) > 0 {
			fmt.Println("  warnings:")
			for _, warning := range warnings {
				fmt.Printf("    - %s\n", warning)
			}
		}
		fmt.Println()
	}
}

func printSyncRuns(runs []sleeperdb.SleeperSyncRun) {
	if len(runs) == 0 {
		fmt.Println("No sync runs recorded.")
		return
	}
	for _, run := range runs {
		finished := "(running)"
		if run.FinishedAt.Valid {
			finished = run.FinishedAt.Time.UTC().Format(time.RFC3339)
		}
		fmt.Printf("#%d mode=%s status=%s started=%s finished=%s\n",
			run.ID,
			run.Mode,
			run.Status,
			run.StartedAt.UTC().Format(time.RFC3339),
			finished,
		)
		fmt.Printf("  players=%d (refreshed=%t) leagues=%d (skipped_complete=%d) teams=%d drafts=%d matchups=%d weekly_rosters=%d brackets=%d\n",
			run.PlayersSynced,
			run.PlayersRefreshed,
			run.LeaguesSynced,
			run.SkippedCompleteLeagues,
			run.TeamsSynced,
			run.DraftPicksSynced,
			run.MatchupEntriesSynced,
			run.WeeklyRosterEntriesSynced,
			run.PlayoffBracketMatchupsSynced,
		)
		if run.ErrorMessage != "" {
			fmt.Printf("  error: %s\n", run.ErrorMessage)
		}
	}
}

func valueOrPlaceholder(value string) string {
	if value == "" {
		return "(missing)"
	}
	return value
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func getEnvOrDefault(getenv func(string) string, key, fallback string) string {
	if value := strings.TrimSpace(getenv(key)); value != "" {
		return value
	}
	return fallback
}

func getEnvInt(getenv func(string) string, key string, fallback int) int {
	value := strings.TrimSpace(getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getEnvDuration(getenv func(string) string, key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}
