//go:build live

package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/playersview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
)

type liveTestConfig struct {
	espnDSN            string
	sleeperDSN         string
	mainLeagueID       string
	expectSeedFixtures bool
}

func withReadOnlyDSN(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("database DSN cannot be empty")
	}
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return "", fmt.Errorf("parse database URL: %w", err)
		}
		q := u.Query()
		q.Set("default_transaction_read_only", "on")
		u.RawQuery = q.Encode()
		return u.String(), nil
	}
	if strings.Contains(trimmed, "default_transaction_read_only=") {
		return trimmed, nil
	}
	return trimmed + " default_transaction_read_only=on", nil
}

func TestLiveDBReadOnlyDSNHelper(t *testing.T) {
	t.Run("url without query params", func(t *testing.T) {
		got, err := withReadOnlyDSN("postgresql://u:p@localhost:5432/mydb")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		u, err := url.Parse(got)
		if err != nil {
			t.Fatalf("parse result: %v", err)
		}
		if u.Query().Get("default_transaction_read_only") != "on" {
			t.Fatalf("got %q; want default_transaction_read_only=on", got)
		}
	})

	t.Run("url overrides off to on", func(t *testing.T) {
		got, err := withReadOnlyDSN("postgres://u:p@localhost:5432/mydb?sslmode=disable&default_transaction_read_only=off")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		u, _ := url.Parse(got)
		if u.Query().Get("sslmode") != "disable" || u.Query().Get("default_transaction_read_only") != "on" {
			t.Fatalf("got %q; want sslmode=disable and default_transaction_read_only=on", got)
		}
	})

	t.Run("key-value dsn", func(t *testing.T) {
		got, err := withReadOnlyDSN("host=localhost dbname=mydb sslmode=disable")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(got, "default_transaction_read_only=on") {
			t.Fatalf("got %q; want default_transaction_read_only=on", got)
		}
	})
}

func loadLiveTestConfig(t *testing.T) liveTestConfig {
	t.Helper()

	cfg := liveTestConfig{
		espnDSN:            strings.TrimSpace(os.Getenv("LIVE_ESPN_DATABASE_URL")),
		sleeperDSN:         strings.TrimSpace(os.Getenv("LIVE_SLEEPER_DATABASE_URL")),
		mainLeagueID:       strings.TrimSpace(os.Getenv("LIVE_SLEEPER_MAIN_LEAGUE_ID")),
		expectSeedFixtures: os.Getenv("LIVE_EXPECT_SEED_FIXTURES") == "true",
	}
	if cfg.mainLeagueID == "" {
		cfg.mainLeagueID = strings.TrimSpace(os.Getenv("SLEEPER_MAIN_LEAGUE_ID"))
	}

	if cfg.espnDSN == "" && cfg.sleeperDSN == "" {
		_ = godotenv.Load("../../.env")
		cfg.espnDSN = firstNonEmpty(os.Getenv("LIVE_ESPN_DATABASE_URL"), os.Getenv("ESPN_DATABASE_URL"))
		cfg.sleeperDSN = firstNonEmpty(os.Getenv("LIVE_SLEEPER_DATABASE_URL"), os.Getenv("SLEEPER_DATABASE_URL"))
		if cfg.mainLeagueID == "" {
			cfg.mainLeagueID = firstNonEmpty(os.Getenv("LIVE_SLEEPER_MAIN_LEAGUE_ID"), os.Getenv("SLEEPER_MAIN_LEAGUE_ID"))
		}
	}

	if cfg.espnDSN == "" && cfg.sleeperDSN == "" {
		if os.Getenv("LIVE_DB_REQUIRED") == "true" {
			t.Fatal("LIVE_DB_REQUIRED=true but neither LIVE_ESPN_DATABASE_URL nor LIVE_SLEEPER_DATABASE_URL is set")
		}
		t.Skip("set LIVE_ESPN_DATABASE_URL and/or LIVE_SLEEPER_DATABASE_URL to run live DB tests")
	}

	return cfg
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func openReadOnlyLiveDB(t *testing.T, ctx context.Context, rawDSN string) *sql.DB {
	t.Helper()

	roDSN, err := withReadOnlyDSN(rawDSN)
	if err != nil {
		t.Fatalf("withReadOnlyDSN: %v", err)
	}
	conn, err := sql.Open("postgres", roDSN)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	if err := conn.PingContext(ctx); err != nil {
		t.Fatalf("ping live DB: %v", err)
	}

	var readOnly string
	if err := conn.QueryRowContext(ctx, "SHOW transaction_read_only").Scan(&readOnly); err != nil {
		t.Fatalf("SHOW transaction_read_only: %v", err)
	}
	if readOnly != "on" {
		t.Fatalf("expected transaction_read_only=on, got %q", readOnly)
	}
	return conn
}

func TestLiveDBIntegration(t *testing.T) {
	cfg := loadLiveTestConfig(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var (
		espnDB    *sql.DB
		sleeperDB *sql.DB
		queries   *db.Queries
		sQueries  *sleeperdb.Queries
	)
	if cfg.espnDSN != "" {
		espnDB = openReadOnlyLiveDB(t, ctx, cfg.espnDSN)
		queries = db.New(espnDB)
	}
	if cfg.sleeperDSN != "" {
		sleeperDB = openReadOnlyLiveDB(t, ctx, cfg.sleeperDSN)
		sQueries = sleeperdb.New(sleeperDB)
	}

	var (
		espnLister archive.ESPNLeagueLister = liveEmptyESPNLeagueStub{}
		espnMatch  archive.ESPNMatchupLister
		espnTeams  archive.ESPNTeamLister
		sReporter  archive.SleeperLeagueReporter
		sTeamList  archive.SleeperTeamLister
		sMatchups  archive.SleeperMatchupLister
		sBrackets  archive.SleeperBracketLister
	)
	if queries != nil {
		espnLister = queries
		espnMatch = queries
		espnTeams = queries
	}
	if sQueries != nil {
		sReporter = sQueries
		sTeamList = sQueries
		sMatchups = sQueries
		sBrackets = sQueries
	}

	archiveSvc := archive.New(espnLister, espnMatch, sReporter, sTeamList, nil, cfg.mainLeagueID)
	archiveSvc.SetBoxScoreSources(espnTeams, sMatchups, sBrackets)
	archiveSvc.SetCacheTTL(5 * time.Minute)

	var espnPingFn, sleeperPingFn dependencyPinger
	if espnDB != nil {
		espnPingFn = espnDB.PingContext
	}
	if sleeperDB != nil {
		sleeperPingFn = sleeperDB.PingContext
	}

	app := &application{
		config: config{
			env:                       "test",
			sleeperMainLeagueID:       cfg.mainLeagueID,
			espnPositionLookupEnabled: false,
		},
		logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		queries:         queries,
		sleeperQueries:  sQueries,
		sleeperSyncRuns: sQueries,
		archive:         archiveSvc,
		auth:            newPasscodeAuth("live-test-passcode", defaultSessionMaxAge, false),
		espnPing:        espnPingFn,
		sleeperPing:     sleeperPingFn,
		statsCache:      newStatsPageCache(5 * time.Minute),
		playersCache:    newPlayersIndexCache(5 * time.Minute),
	}
	app.seasonResults = app.seasonResultsPage
	routes := app.routes()

	sessionCookie := app.auth.issueCookie()
	makeAuthedReq := func(method, target string, htmx bool) *http.Request {
		req := httptest.NewRequest(method, target, nil)
		req.AddCookie(sessionCookie)
		if htmx {
			req.Header.Set("HX-Request", "true")
		}
		return req
	}

	// ESPN query scans & JSON APIs.
	var lastESPNLeagueID int32
	if queries != nil {
		leagues, err := queries.GetAllLeagues(ctx)
		if err != nil {
			t.Fatalf("GetAllLeagues: %v", err)
		}
		if len(leagues) == 0 {
			t.Fatal("expected at least 1 ESPN league")
		}
		lastESPNLeagueID = leagues[0].ID
		for _, l := range leagues {
			if _, err := queries.GetTeamsByLeagueYear(ctx, l.ID); err != nil {
				t.Fatalf("GetTeamsByLeagueYear(%d): %v", l.ID, err)
			}
			if _, err := queries.GetMatchupsByLeagueId(ctx, l.ID); err != nil {
				t.Fatalf("GetMatchupsByLeagueId(%d): %v", l.ID, err)
			}
			if _, err := queries.GetDraftBoardWithSummary(ctx, l.ID); err != nil {
				t.Fatalf("GetDraftBoardWithSummary(%d): %v", l.ID, err)
			}
		}

		rows, err := espnDB.QueryContext(ctx, `SELECT id, league_id FROM teams ORDER BY id`)
		if err != nil {
			t.Fatalf("select ESPN team IDs: %v", err)
		}
		var firstTeamID, firstTeamLeagueID int32
		teamCount := 0
		for rows.Next() {
			var tid, lid int32
			if err := rows.Scan(&tid, &lid); err != nil {
				_ = rows.Close()
				t.Fatalf("scan team ID: %v", err)
			}
			if teamCount == 0 {
				firstTeamID, firstTeamLeagueID = tid, lid
			}
			tm, err := queries.GetTeamById(ctx, tid)
			if err != nil {
				_ = rows.Close()
				t.Fatalf("GetTeamById(%d): %v", tid, err)
			}
			if tm.LeagueID != lid {
				_ = rows.Close()
				t.Fatalf("team %d league mismatch: got %d, want %d", tid, tm.LeagueID, lid)
			}
			teamCount++
		}
		if err := rows.Close(); err != nil {
			t.Fatalf("close rows: %v", err)
		}
		if teamCount == 0 {
			t.Fatal("expected at least 1 ESPN team")
		}

		espnRosterURL := fmt.Sprintf("/app/fragments/teams-roster?id=espn%%3A%d&team=%d", firstTeamLeagueID, firstTeamID)
		rrRoster := httptest.NewRecorder()
		routes.ServeHTTP(rrRoster, makeAuthedReq(http.MethodGet, espnRosterURL, true))
		if rrRoster.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d: %s", espnRosterURL, rrRoster.Code, rrRoster.Body.String()[:min(300, rrRoster.Body.Len())])
		}
		if !strings.Contains(rrRoster.Body.String(), "End-of-Season Roster") {
			t.Fatalf("ESPN roster fragment missing heading")
		}
		if strings.Contains(rrRoster.Body.String(), "full/-") {
			t.Fatalf("ESPN roster fragment emitted negative espnId headshot URL")
		}

		jsonAPIs := []string{
			"/api/v1/healthcheck",
			"/api/v1/leagues",
			fmt.Sprintf("/api/v1/leagues/%d", lastESPNLeagueID),
			fmt.Sprintf("/api/v1/leagues/%d/teams", lastESPNLeagueID),
			fmt.Sprintf("/api/v1/leagues/%d/matchups", lastESPNLeagueID),
			fmt.Sprintf("/api/v1/leagues/%d/drafts", lastESPNLeagueID),
			fmt.Sprintf("/api/v1/leagues/%d/teams/%d", firstTeamLeagueID, firstTeamID),
			fmt.Sprintf("/v1/leagues/%d/teams/%d", firstTeamLeagueID, firstTeamID),
			fmt.Sprintf("/v1/leagues/%d/drafts", lastESPNLeagueID),
		}
		unauthedRR := httptest.NewRecorder()
		routes.ServeHTTP(unauthedRR, httptest.NewRequest(http.MethodGet, "/api/v1/leagues", nil))
		if unauthedRR.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET /api/v1/leagues -> %d; want 401", unauthedRR.Code)
		}
		for _, path := range jsonAPIs {
			rr := httptest.NewRecorder()
			routes.ServeHTTP(rr, makeAuthedReq(http.MethodGet, path, false))
			if rr.Code != http.StatusOK {
				t.Fatalf("GET %s -> %d: %s", path, rr.Code, rr.Body.String()[:min(300, rr.Body.Len())])
			}
			if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
				t.Fatalf("GET %s Content-Type = %q; want application/json", path, ct)
			}
		}
	}

	// Sleeper reports, diagnostics, brackets, and weekly lineups.
	var diagHTML string
	if sQueries != nil {
		reports, err := sQueries.ListLeagueReports(ctx)
		if err != nil {
			t.Fatalf("ListLeagueReports: %v", err)
		}
		if len(reports) == 0 {
			t.Fatal("expected at least 1 Sleeper league report")
		}

		for _, htmx := range []bool{false, true} {
			rr := httptest.NewRecorder()
			routes.ServeHTTP(rr, makeAuthedReq(http.MethodGet, "/app/diagnostics/sleeper", htmx))
			if rr.Code != http.StatusOK {
				t.Fatalf("GET /app/diagnostics/sleeper (htmx=%v) -> %d", htmx, rr.Code)
			}
			if !htmx {
				diagHTML = rr.Body.String()
			}
		}

		canonicalList, err := app.archive.ListCanonicalLeagueSummaries(ctx)
		if err != nil {
			t.Fatalf("ListCanonicalLeagueSummaries: %v", err)
		}
		for _, league := range canonicalList.Leagues {
			if league.Provider != archive.ProviderSleeper {
				continue
			}
			key := fmt.Sprintf("sleeper:%d", league.ID)
			pageData, err := app.matchupsPageData(makeAuthedReq(http.MethodGet, "/app/matchups?id="+key+"&view=bracket", false), 0)
			if err != nil {
				t.Fatalf("matchupsPageData(%s): %v", key, err)
			}

			brackets, err := sQueries.ListPlayoffBracketMatchupsByLeague(ctx, league.ID)
			if err != nil {
				t.Fatalf("ListPlayoffBracketMatchupsByLeague(%d): %v", league.ID, err)
			}
			if len(brackets) > 0 {
				if !pageData.Brackets.Available {
					t.Fatalf("%s has %d bracket rows but Brackets.Available=false", key, len(brackets))
				}
				for _, round := range pageData.Brackets.Winners {
					seenPlacement := false
					for _, card := range round.Matchups {
						if card.IsChampionship {
							continue
						}
						if card.Placement > 0 {
							seenPlacement = true
						} else if seenPlacement {
							t.Fatalf("%s round %d placed non-placement game M%d after placement game", key, round.RoundNum, card.MatchupID)
						}
					}
				}
			}

			for _, u := range []string{
				"/app/matchups?id=" + key,
				"/app/matchups?id=" + key + "&view=bracket",
				"/app/fragments/matchups-bracket?id=" + key,
				"/app/teams?id=" + key,
				"/app/fragments/teams-roster?id=" + url.QueryEscape(key) + "&team=1",
				"/app/draftboard?id=" + key,
			} {
				rr := httptest.NewRecorder()
				routes.ServeHTTP(rr, makeAuthedReq(http.MethodGet, u, false))
				if rr.Code != http.StatusOK {
					t.Fatalf("GET %s -> %d: %s", u, rr.Code, rr.Body.String()[:min(300, rr.Body.Len())])
				}
			}

			// Find a played matchup in a week with archived weekly rosters.
			checkedLineups := false
			for _, candidateWeek := range []int32{17, 15, 1} {
				rosterRows, err := sQueries.ListRosterEntriesByLeagueAndWeek(ctx, sleeperdb.ListRosterEntriesByLeagueAndWeekParams{
					LeagueID: league.ID,
					Week:     candidateWeek,
				})
				if err != nil {
					t.Fatalf("ListRosterEntriesByLeagueAndWeek(%d, %d): %v", league.ID, candidateWeek, err)
				}
				if len(rosterRows) == 0 {
					continue
				}
				for _, m := range pageData.Matchups {
					if m.Week != candidateWeek || !m.HomePresent || !m.AwayPresent {
						continue
					}
					lData, err := buildMatchupLineupsData(ctx, app.archive, sQueries, sQueries, sQueries, sQueries, key, candidateWeek, m.HomeRosterID, m.AwayRosterID)
					if err != nil {
						t.Fatalf("buildMatchupLineupsData(%s wk=%d): %v", key, candidateWeek, err)
					}
					if len(lData.Home.Starters) == 0 {
						continue
					}
					for _, row := range rosterRows {
						if row.RosterID != m.HomeRosterID || !row.IsStarter {
							continue
						}
						if strings.TrimSpace(row.FirstName.String) != "" && strings.TrimSpace(row.LastName.String) != "" &&
							row.PlayerName != strings.TrimSpace(row.FirstName.String)+" "+strings.TrimSpace(row.LastName.String) {
							for _, st := range lData.Home.Starters {
								if st.Name == row.PlayerName {
									t.Fatalf("%s wk=%d starter still displays slugified name %q", key, candidateWeek, st.Name)
								}
							}
						}
					}
					lineupURL := fmt.Sprintf("/app/fragments/matchups-lineups?id=%s&week=%d&home=%d&away=%d", key, candidateWeek, m.HomeRosterID, m.AwayRosterID)
					rr := httptest.NewRecorder()
					routes.ServeHTTP(rr, makeAuthedReq(http.MethodGet, lineupURL, true))
					if rr.Code != http.StatusOK {
						t.Fatalf("GET %s -> %d", lineupURL, rr.Code)
					}
					checkedLineups = true
					break
				}
				if checkedLineups {
					break
				}
			}
		}
	}

	// Cross-DB checks when both ESPN and Sleeper are configured.
	if queries != nil && sQueries != nil {
		picks, err := queries.GetDraftBoardWithSummary(ctx, lastESPNLeagueID)
		if err != nil {
			t.Fatalf("GetDraftBoardWithSummary(%d): %v", lastESPNLeagueID, err)
		}
		ids := make([]string, 0, len(picks))
		for _, p := range picks {
			ids = append(ids, fmt.Sprintf("%d", p.PlayerEspnID))
		}
		if _, err := sQueries.ListPlayerPositionsByESPNIDs(ctx, ids); err != nil {
			t.Fatalf("ListPlayerPositionsByESPNIDs: %v", err)
		}

		identitiesFile := filepath.Join(t.TempDir(), "owner-identities.json")
		if err := ensureOwnerIdentitiesFile(ctx, identitiesFile, queries, sQueries, app.logger); err != nil {
			t.Fatalf("ensureOwnerIdentitiesFile: %v", err)
		}
		if _, err := parseOwnerIdentitiesFile(identitiesFile); err != nil {
			t.Fatalf("parseOwnerIdentitiesFile: %v", err)
		}
	}

	// Combined archive, stats, owner profiles, and app shell pages.
	sr, err := app.seasonResultsPage(httptest.NewRequest(http.MethodGet, "/app/home", nil))
	if err != nil {
		t.Fatalf("seasonResultsPage: %v", err)
	}
	if len(sr.Seasons) == 0 {
		t.Fatal("expected non-empty season results")
	}

	statsData, err := app.loadStatsPageData(ctx)
	if err != nil {
		t.Fatalf("loadStatsPageData: %v", err)
	}
	if len(statsData.Warnings) != 0 {
		t.Fatalf("unexpected stats warnings: %v", statsData.Warnings)
	}
	for _, owner := range statsData.OwnerTotals {
		u := "/app/stats/owners/" + url.PathEscape(owner.Owner)
		for _, htmx := range []bool{false, true} {
			rr := httptest.NewRecorder()
			routes.ServeHTTP(rr, makeAuthedReq(http.MethodGet, u, htmx))
			if rr.Code != http.StatusOK {
				t.Fatalf("GET %s (htmx=%v) -> %d", u, htmx, rr.Code)
			}
		}
	}

	// Verify clicking a Sleeper team DisplayName from /app/teams resolves cleanly.
	if sQueries != nil {
		canonicalList, err := app.archive.ListCanonicalLeagueSummaries(ctx)
		if err == nil {
			for _, league := range canonicalList.Leagues {
				if league.Provider != archive.ProviderSleeper {
					continue
				}
				teams, tErr := sQueries.ListTeamsByLeague(ctx, league.ID)
				if tErr != nil {
					continue
				}
				for _, tm := range teams {
					display := strings.TrimSpace(tm.DisplayName.String)
					if display == "" {
						continue
					}
					u := "/app/stats/owners/" + url.PathEscape(display)
					rr := httptest.NewRecorder()
					routes.ServeHTTP(rr, makeAuthedReq(http.MethodGet, u, true))
					if rr.Code != http.StatusOK {
						t.Fatalf("GET Sleeper DisplayName owner profile %s -> %d", u, rr.Code)
					}
					break
				}
				break
			}
		}
	}

	pages := []string{"/app/home", "/app/leagues", "/app/teams", "/app/matchups", "/app/drafts", "/app/players", "/app/stats", "/app/rules"}
	for _, p := range pages {
		for _, htmx := range []bool{false, true} {
			rr := httptest.NewRecorder()
			routes.ServeHTTP(rr, makeAuthedReq(http.MethodGet, p, htmx))
			if rr.Code != http.StatusOK {
				t.Fatalf("GET %s (htmx=%v) -> %d: %s", p, htmx, rr.Code, rr.Body.String()[:min(300, rr.Body.Len())])
			}
		}
	}
	for _, f := range []string{"/app/fragments/leagues-table", "/app/fragments/players-results?q=chase&pos=WR"} {
		rr := httptest.NewRecorder()
		routes.ServeHTTP(rr, makeAuthedReq(http.MethodGet, f, true))
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d", f, rr.Code)
		}
	}

	// Verify /api/v1/readyz succeeds against live Postgres
	// and unknown /app paths render HTML 404.
	if espnDB != nil {
		rrReady := httptest.NewRecorder()
		routes.ServeHTTP(rrReady, httptest.NewRequest(http.MethodGet, "/api/v1/readyz", nil))
		if rrReady.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/readyz -> %d: %s", rrReady.Code, rrReady.Body.String())
		}
	}
	rrApp404 := httptest.NewRecorder()
	routes.ServeHTTP(rrApp404, makeAuthedReq(http.MethodGet, "/app/does-not-exist", false))
	if rrApp404.Code != http.StatusNotFound || !strings.HasPrefix(rrApp404.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("GET /app/does-not-exist -> (%d, %q); want (404, text/html)", rrApp404.Code, rrApp404.Header().Get("Content-Type"))
	}

	if cfg.expectSeedFixtures {
		verifySeedFixtures(t, ctx, app, routes, makeAuthedReq, queries, sQueries, sr, statsData, diagHTML)
	}
}

func verifySeedFixtures(
	t *testing.T,
	ctx context.Context,
	app *application,
	routes http.Handler,
	makeAuthedReq func(string, string, bool) *http.Request,
	queries *db.Queries,
	sQueries *sleeperdb.Queries,
	sr archive.SeasonResultList,
	fullStats appstats.PageData,
	diagHTML string,
) {
	t.Helper()

	if len(sr.Seasons) != 4 {
		t.Fatalf("seed SeasonResults len = %d; want 4 (%+v)", len(sr.Seasons), sr.Seasons)
	}
	var found2025 bool
	for _, s := range sr.Seasons {
		if s.LeagueName == "Side League" {
			t.Fatalf("non-canonical Side League leaked into canonical SeasonResults: %+v", s)
		}
		if s.Season == 2025 {
			found2025 = true
			if !s.HasChampionshipScore || s.ChampionScore != "158.14" || s.RunnerUpScore != "154.62" || s.Margin != "3.52" {
				t.Fatalf("2025 seed box score mismatch: %+v", s)
			}
			if !s.HasLastPlace || s.LastPlaceTeam != "Gray Ghosts" {
				t.Fatalf("2025 seed last place mismatch: %+v", s)
			}
		}
	}
	if !found2025 {
		t.Fatalf("seed SeasonResults missing 2025 season")
	}
	if !strings.Contains(diagHTML, "Side League") {
		t.Fatalf("diagnostics page missing non-canonical Side League")
	}
	if !strings.Contains(diagHTML, "Owner Identity Diagnostics") {
		t.Fatalf("diagnostics page missing Owner Identity Diagnostics section")
	}
	if strings.Contains(diagHTML, "SideOne") {
		t.Fatalf("non-canonical SideOne leaked into canonical Owner Identity Diagnostics")
	}

	if fullStats.SeasonCount != 4 || len(fullStats.Champions) != 4 || len(fullStats.Warnings) != 0 {
		t.Fatalf("seed stats = (seasons=%d, champs=%d, warnings=%d); want (4, 4, 0)",
			fullStats.SeasonCount, len(fullStats.Champions), len(fullStats.Warnings))
	}
	if !fullStats.HasCoOwnedSeasons {
		t.Fatal("expected seed fullStats.HasCoOwnedSeasons=true")
	}
	for _, o := range fullStats.OwnerTotals {
		if o.Owner == "Alex Carter, Drew Foster" {
			t.Fatalf("combined co-owner entry leaked into OwnerTotals: %+v", fullStats.OwnerTotals)
		}
	}
	for _, coOwner := range []string{"Alex Carter", "Drew Foster"} {
		found := false
		for _, o := range fullStats.OwnerTotals {
			if o.Owner == coOwner {
				found = true
				if o.Titles != 1 {
					t.Fatalf("co-owner %s Titles = %d; want 1", coOwner, o.Titles)
				}
			}
		}
		if !found {
			t.Fatalf("missing co-owner %s in OwnerTotals: %+v", coOwner, fullStats.OwnerTotals)
		}
	}

	sleeperOnlyArchive := archive.New(liveEmptyESPNLeagueStub{}, nil, sQueries, sQueries, nil, app.config.sleeperMainLeagueID)
	sleeperStats, err := buildStatsPageData(ctx, sleeperOnlyArchive, nil, sQueries, sQueries, sQueries, nil)
	if err != nil {
		t.Fatalf("sleeper-only buildStatsPageData: %v", err)
	}
	totalPlayoffAppearances := 0
	foundLosers := 0
	for _, o := range sleeperStats.OwnerTotals {
		totalPlayoffAppearances += o.PlayoffAppearances
		switch o.Owner {
		case "GrayI", "HarperJ", "IndigoK", "JordanL":
			foundLosers++
			if o.PlayoffAppearances != 0 {
				t.Fatalf("losers-bracket owner %s playoff appearances = %d; want 0", o.Owner, o.PlayoffAppearances)
			}
			prof, ok := sleeperStats.FindOwnerProfile(o.Owner)
			if !ok {
				t.Fatalf("missing profile for %s", o.Owner)
			}
			for _, cell := range prof.HeadToHead {
				if cell.PlayoffWins != 0 || cell.PlayoffLosses != 0 {
					t.Fatalf("losers-bracket owner %s has playoff H2H %+v", o.Owner, cell)
				}
			}
		}
	}
	if foundLosers != 4 {
		t.Fatalf("foundLosers = %d; want 4 (GrayI, HarperJ, IndigoK, JordanL)", foundLosers)
	}
	if prof, ok := sleeperStats.FindOwnerProfile("1007"); !ok || prof.Owner != "GrayI" {
		t.Fatalf("FindOwnerProfile(1007) = (%q, %v); want (GrayI, true)", prof.Owner, ok)
	}
	if totalPlayoffAppearances != 10 {
		t.Fatalf("Sleeper seed playoff appearances = %d; want 10 (4 in 2024 + 6 in 2025)", totalPlayoffAppearances)
	}

	// Verify 2025 Week 17 readable player names.
	lData, err := buildMatchupLineupsData(ctx, app.archive, sQueries, sQueries, sQueries, sQueries, "sleeper:3", 17, 1, 2)
	if err != nil {
		t.Fatalf("buildMatchupLineupsData(sleeper:3, wk=17): %v", err)
	}
	var names []string
	for _, p := range lData.Home.Starters {
		names = append(names, p.Name)
	}
	joined := strings.Join(names, " | ")
	for _, want := range []string{"Drake Maye", "Chase Brown", "Ja'Marr Chase", "New Orleans Saints"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("2025 W17 starters missing %q: %s", want, joined)
		}
	}
	for _, slug := range []string{"drakemaye", "chasebrown", "jamarrchase"} {
		if strings.Contains(joined, slug) {
			t.Fatalf("2025 W17 starters still contain slug %q: %s", slug, joined)
		}
	}
	if !lData.HasAnyPlayerScores || lData.Home.StartersTotal != "158.14" || lData.Away.StartersTotal != "154.62" || lData.Home.BenchTotal != "14.80" {
		t.Fatalf("2025 W17 lineup totals mismatch: HasAny=%t Home=(%s, bench %s) Away=(%s)",
			lData.HasAnyPlayerScores, lData.Home.StartersTotal, lData.Home.BenchTotal, lData.Away.StartersTotal)
	}
	rrLineup := httptest.NewRecorder()
	routes.ServeHTTP(rrLineup, makeAuthedReq(http.MethodGet, "/app/fragments/matchups-lineups?id=sleeper%3A3&week=17&home=1&away=2", true))
	if rrLineup.Code != http.StatusOK {
		t.Fatalf("2025 W17 lineups fragment status = %d; want 200", rrLineup.Code)
	}
	for _, want := range []string{"42.54", "158.14", "14.80", "Starters Total", "Bench Total"} {
		if !strings.Contains(rrLineup.Body.String(), want) {
			t.Fatalf("2025 W17 lineups fragment missing %q", want)
		}
	}

	// Verify 2025 bracket ordering, Toilet Bowl labels, and Week 18 exclusion.
	page2025, err := app.matchupsPageData(makeAuthedReq(http.MethodGet, "/app/matchups?id=sleeper:3&view=bracket", false), 0)
	if err != nil {
		t.Fatalf("matchupsPageData(sleeper:3): %v", err)
	}
	if !page2025.Brackets.IsToiletBowl {
		t.Fatal("expected 2025 seed bracket IsToiletBowl=true")
	}
	for _, w := range page2025.Weeks {
		if w.Week == 18 {
			t.Fatal("inactive all-bye Week 18 should be filtered out")
		}
	}
	r2 := page2025.Brackets.Winners[1].Matchups
	if len(r2) != 3 || r2[0].MatchupID != 3 || r2[1].MatchupID != 4 || r2[2].MatchupID != 5 {
		t.Fatalf("2025 R2 order = %+v; want [M3, M4, M5]", r2)
	}
	rrBracket := httptest.NewRecorder()
	routes.ServeHTTP(rrBracket, makeAuthedReq(http.MethodGet, "/app/fragments/matchups-bracket?id=sleeper:3", true))
	if rrBracket.Code != http.StatusOK {
		t.Fatalf("bracket fragment status = %d; want 200", rrBracket.Code)
	}
	for _, want := range []string{"Toilet Bowl (Losers Bracket)", "Toilet Bowl (Last Place)", "3rd-to-Last", "Last Place", "Advances"} {
		if !strings.Contains(rrBracket.Body.String(), want) {
			t.Fatalf("bracket HTML missing %q", want)
		}
	}

	// Verify ESPN and Sleeper end-of-season roster fragments in seed fixtures.
	rrESPNRoster := httptest.NewRecorder()
	routes.ServeHTTP(rrESPNRoster, makeAuthedReq(http.MethodGet, "/app/fragments/teams-roster?id=espn%3A1&team=1", true))
	if rrESPNRoster.Code != http.StatusOK {
		t.Fatalf("ESPN seed roster status = %d; want 200", rrESPNRoster.Code)
	}
	for _, want := range []string{"Starters", "Bench", "Drake Maye", "Rams D/ST"} {
		if !strings.Contains(rrESPNRoster.Body.String(), want) {
			t.Fatalf("ESPN seed roster missing %q", want)
		}
	}
	if strings.Contains(rrESPNRoster.Body.String(), "full/-16014") {
		t.Fatal("ESPN seed roster emitted headshot URL for negative D/ST espnId")
	}

	rrSleeperRoster := httptest.NewRecorder()
	routes.ServeHTTP(rrSleeperRoster, makeAuthedReq(http.MethodGet, "/app/fragments/teams-roster?id=sleeper%3A3&team=1", true))
	if rrSleeperRoster.Code != http.StatusOK {
		t.Fatalf("Sleeper seed roster status = %d; want 200", rrSleeperRoster.Code)
	}
	for _, want := range []string{"Starters", "Bench", "Drake Maye", "Ja'Marr Chase", "Parker Washington"} {
		if !strings.Contains(rrSleeperRoster.Body.String(), want) && !strings.Contains(rrSleeperRoster.Body.String(), strings.ReplaceAll(want, "'", "&#39;")) {
			t.Fatalf("Sleeper seed roster missing %q", want)
		}
	}
	for _, slug := range []string{"drakemaye", "chasebrown", "jamarrchase", "parkerwashington"} {
		if strings.Contains(rrSleeperRoster.Body.String(), slug) {
			t.Fatalf("Sleeper seed roster leaked slug %q", slug)
		}
	}

	// Verify cross-season player index bridges ESPN (2020-2021) + Sleeper (2024-2025)
	// and excludes non-canonical Side League.
	playersIdx, err := app.loadPlayersIndex(ctx)
	if err != nil {
		t.Fatalf("loadPlayersIndex: %v", err)
	}
	for _, want := range []struct {
		key  string
		name string
	}{
		{key: "espn:4040715", name: "Drake Maye"},
		{key: "espn:4241457", name: "Chase Brown"},
		{key: "espn:4362628", name: "Ja'Marr Chase"},
	} {
		page := playersIdx.Search(playersview.FilterOptions{SelectedKey: want.key})
		if page.SelectedPlayer == nil {
			t.Fatalf("missing bridged player %s (%s)", want.name, want.key)
		}
		if page.SelectedPlayer.TimesDrafted != 4 {
			t.Fatalf("%s TimesDrafted = %d; want 4 (2 ESPN + 2 Sleeper)", want.name, page.SelectedPlayer.TimesDrafted)
		}
		if len(page.SelectedPlayer.Providers) != 2 {
			t.Fatalf("%s Providers = %v; want [espn sleeper]", want.name, page.SelectedPlayer.Providers)
		}
	}
	if side := playersIdx.Search(playersview.FilterOptions{Query: "Side Team"}); side.TotalMatches != 0 {
		t.Fatalf("non-canonical Side League leaked into players index: %+v", side.Results)
	}

	// Verify 2021 ESPN draft position enrichment from Sleeper matches 3/4 picks (QB, RB, WR).
	picks, err := queries.GetDraftBoardWithSummary(ctx, 2)
	if err != nil {
		t.Fatalf("GetDraftBoardWithSummary(2): %v", err)
	}
	ids := make([]string, 0, len(picks))
	for _, p := range picks {
		ids = append(ids, fmt.Sprintf("%d", p.PlayerEspnID))
	}
	posRows, err := sQueries.ListPlayerPositionsByESPNIDs(ctx, ids)
	if err != nil {
		t.Fatalf("ListPlayerPositionsByESPNIDs: %v", err)
	}
	if len(posRows) != 3 {
		t.Fatalf("matched ESPN positions from Sleeper = %d; want 3 (%+v)", len(posRows), posRows)
	}
	gotPos := make(map[string]bool, len(posRows))
	for _, row := range posRows {
		gotPos[normalizeDraftPosition(row.Position.String)] = true
	}
	for _, want := range []string{"QB", "RB", "WR"} {
		if !gotPos[want] {
			t.Fatalf("missing enriched position %q in %+v", want, gotPos)
		}
	}
}

type liveEmptyESPNLeagueStub struct{}

func (liveEmptyESPNLeagueStub) GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error) {
	return nil, nil
}
