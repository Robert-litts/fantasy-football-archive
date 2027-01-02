//go:build live

package sleepersync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/lib/pq"
)

type emptyESPNLeagueStub struct{}

func (emptyESPNLeagueStub) GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error) {
	return nil, nil
}

func extractGooseUpSQL(t *testing.T, path string) string {
	t.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migration %s: %v", path, err)
	}

	var b strings.Builder
	inUp := false
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "-- +goose Up" {
			inUp = true
			continue
		}
		if trimmed == "-- +goose Down" {
			break
		}
		if !inUp {
			continue
		}
		if trimmed == "-- +goose StatementBegin" || trimmed == "-- +goose StatementEnd" {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}

	out := strings.TrimSpace(b.String())
	if out == "" {
		t.Fatalf("migration %s had empty -- +goose Up section", path)
	}
	return out
}

func TestSleeperSyncWriterToReaderIntegration(t *testing.T) {
	// SAFETY: Never fall back to SLEEPER_DATABASE_URL or LIVE_SLEEPER_DATABASE_URL.
	// This test writes schema + fixtures and must only run against a dedicated ephemeral DB.
	dsn := strings.TrimSpace(os.Getenv("SLEEPER_SYNC_TEST_DATABASE_URL"))
	if dsn == "" {
		if os.Getenv("LIVE_DB_REQUIRED") == "true" {
			t.Fatal("LIVE_DB_REQUIRED=true but SLEEPER_SYNC_TEST_DATABASE_URL is not set")
		}
		t.Skip("set SLEEPER_SYNC_TEST_DATABASE_URL to run Sleeper sync writer-to-reader integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	conn, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	if err := conn.PingContext(ctx); err != nil {
		t.Fatalf("ping SLEEPER_SYNC_TEST_DATABASE_URL: %v", err)
	}

	pre00005Migrations := []string{
		"00001_init.sql",
		"00002_playoff_brackets.sql",
		"00003_league_lineage.sql",
		"00004_sync_runs.sql",
	}
	for _, name := range pre00005Migrations {
		path := filepath.Join("..", "..", "db", "sleeper_migrations", name)
		sqlText := extractGooseUpSQL(t, path)
		if _, err := conn.ExecContext(ctx, sqlText); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
	}

	// Verify read-only catalog checks and CompatQueries fallback before 00005 is applied.
	hasSyncRuns, err := HasSyncRunsSchema(ctx, conn)
	if err != nil || !hasSyncRuns {
		t.Fatalf("HasSyncRunsSchema (pre-00005) = (%t, %v), want (true, nil)", hasSyncRuns, err)
	}
	hasScoresPre, err := HasMatchupPlayerScoresSchema(ctx, conn)
	if err != nil || hasScoresPre {
		t.Fatalf("HasMatchupPlayerScoresSchema (pre-00005) = (%t, %v), want (false, nil)", hasScoresPre, err)
	}

	var preLeagueID, prePlayerID int64
	if err := conn.QueryRowContext(ctx, `
INSERT INTO leagues (sleeper_league_id, season, name, status, total_rosters)
VALUES ('pre00005-test', 2025, 'Pre-00005 Test', 'complete', 2)
RETURNING id
`).Scan(&preLeagueID); err != nil {
		t.Fatalf("insert pre-00005 league: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO teams (league_id, roster_id, owner_id, team_name, final_standing)
VALUES ($1, 1, 'pre-u1', 'Pre Alpha', 1)
`, preLeagueID); err != nil {
		t.Fatalf("insert pre-00005 team: %v", err)
	}
	if err := conn.QueryRowContext(ctx, `
INSERT INTO players (sleeper_id, name, position)
VALUES ('pre00005-p1', 'Pre Player', 'QB')
RETURNING id
`).Scan(&prePlayerID); err != nil {
		t.Fatalf("insert pre-00005 player: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO matchups (league_id, week, matchup_id, roster_id, points, starters, players)
VALUES ($1, 1, 1, 1, 24.50, '["pre00005-p1"]'::jsonb, '["pre00005-p1"]'::jsonb)
`, preLeagueID); err != nil {
		t.Fatalf("insert pre-00005 matchup: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `
INSERT INTO rosters (league_id, week, roster_id, player_id, roster_slot, is_starter)
VALUES ($1, 1, 1, $2, 'QB', true)
`, preLeagueID, prePlayerID); err != nil {
		t.Fatalf("insert pre-00005 roster: %v", err)
	}

	rawQueries := sleeperdb.New(conn)
	if _, err := rawQueries.ListLeagueReports(ctx); err == nil {
		t.Fatal("raw Queries.ListLeagueReports succeeded pre-00005, want pq error 42703")
	} else {
		var pqErr *pq.Error
		if !errors.As(err, &pqErr) || pqErr.Code != "42703" {
			t.Fatalf("raw Queries.ListLeagueReports err = %v, want pq error 42703", err)
		}
	}

	compat := sleeperdb.NewCompat(conn)
	compatReports, err := compat.ListLeagueReports(ctx)
	if err != nil || len(compatReports) != 1 || compatReports[0].SleeperLeagueID != "pre00005-test" || compatReports[0].WeeklyRosterScoredEntryCount != 0 {
		t.Fatalf("compat.ListLeagueReports pre-00005 = (%+v, %v), want 1 pre00005-test report with 0 scored entries", compatReports, err)
	}
	compatMatchups, err := compat.ListMatchupsByLeague(ctx, preLeagueID)
	if err != nil || len(compatMatchups) != 1 || string(compatMatchups[0].StartersPoints) != "[]" || string(compatMatchups[0].PlayersPoints) != "{}" {
		t.Fatalf("compat.ListMatchupsByLeague pre-00005 = (%+v, %v), want [] and {} JSON defaults", compatMatchups, err)
	}
	compatAllRosters, err := compat.ListRosterEntriesByLeague(ctx, preLeagueID)
	if err != nil || len(compatAllRosters) != 1 || compatAllRosters[0].Points.Valid {
		t.Fatalf("compat.ListRosterEntriesByLeague pre-00005 = (%+v, %v), want 1 entry with NULL points", compatAllRosters, err)
	}
	compatWeekRosters, err := compat.ListRosterEntriesByLeagueAndWeek(ctx, sleeperdb.ListRosterEntriesByLeagueAndWeekParams{LeagueID: preLeagueID, Week: 1})
	if err != nil || len(compatWeekRosters) != 1 || compatWeekRosters[0].Points.Valid {
		t.Fatalf("compat.ListRosterEntriesByLeagueAndWeek pre-00005 = (%+v, %v), want 1 entry with NULL points", compatWeekRosters, err)
	}
	compatTeamRosters, err := compat.ListRosterEntriesByLeagueWeekAndRoster(ctx, sleeperdb.ListRosterEntriesByLeagueWeekAndRosterParams{LeagueID: preLeagueID, Week: 1, RosterID: 1})
	if err != nil || len(compatTeamRosters) != 1 || compatTeamRosters[0].Points.Valid {
		t.Fatalf("compat.ListRosterEntriesByLeagueWeekAndRoster pre-00005 = (%+v, %v), want 1 entry with NULL points", compatTeamRosters, err)
	}

	for _, stmt := range []struct {
		query string
		arg   int64
	}{
		{`DELETE FROM rosters WHERE league_id = $1`, preLeagueID},
		{`DELETE FROM matchups WHERE league_id = $1`, preLeagueID},
		{`DELETE FROM teams WHERE league_id = $1`, preLeagueID},
		{`DELETE FROM leagues WHERE id = $1`, preLeagueID},
		{`DELETE FROM players WHERE id = $1`, prePlayerID},
	} {
		if _, err := conn.ExecContext(ctx, stmt.query, stmt.arg); err != nil {
			t.Fatalf("cleanup pre-00005 fixture (%s): %v", stmt.query, err)
		}
	}

	// Apply migration 00005 and verify schema check transitions to true.
	sql00005 := extractGooseUpSQL(t, filepath.Join("..", "..", "db", "sleeper_migrations", "00005_matchup_player_scores.sql"))
	if _, err := conn.ExecContext(ctx, sql00005); err != nil {
		t.Fatalf("apply migration 00005_matchup_player_scores.sql: %v", err)
	}
	hasScoresPost, err := HasMatchupPlayerScoresSchema(ctx, conn)
	if err != nil || !hasScoresPost {
		t.Fatalf("HasMatchupPlayerScoresSchema (post-00005) = (%t, %v), want (true, nil)", hasScoresPost, err)
	}

	// EnsureSyncRunsSchema and EnsureMatchupPlayerScoresSchema must be idempotent on an already migrated DB.
	for i := 0; i < 2; i++ {
		if err := EnsureSyncRunsSchema(ctx, conn); err != nil {
			t.Fatalf("EnsureSyncRunsSchema attempt %d: %v", i+1, err)
		}
		if err := EnsureMatchupPlayerScoresSchema(ctx, conn); err != nil {
			t.Fatalf("EnsureMatchupPlayerScoresSchema attempt %d: %v", i+1, err)
		}
	}

	// Verify startup schema checks succeed for a non-owner read/write role when migrations are already applied.
	var dbName string
	if err := conn.QueryRowContext(ctx, `SELECT current_database()`).Scan(&dbName); err != nil {
		t.Fatalf("SELECT current_database(): %v", err)
	}
	const nonOwnerRole = "sleeper_sync_nonowner_test"
	const nonOwnerPass = "nonowner_pass"
	quotedDB := pq.QuoteIdentifier(dbName)
	quotedRole := pq.QuoteIdentifier(nonOwnerRole)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = conn.ExecContext(cleanupCtx, "REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA public FROM "+quotedRole)
		_, _ = conn.ExecContext(cleanupCtx, "REVOKE ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public FROM "+quotedRole)
		_, _ = conn.ExecContext(cleanupCtx, "REVOKE USAGE ON SCHEMA public FROM "+quotedRole)
		_, _ = conn.ExecContext(cleanupCtx, "REVOKE CONNECT ON DATABASE "+quotedDB+" FROM "+quotedRole)
		_, _ = conn.ExecContext(cleanupCtx, "DROP ROLE IF EXISTS "+quotedRole)
	})
	for _, stmt := range []string{
		"CREATE ROLE " + quotedRole + " LOGIN PASSWORD '" + nonOwnerPass + "'",
		"GRANT CONNECT ON DATABASE " + quotedDB + " TO " + quotedRole,
		"GRANT USAGE ON SCHEMA public TO " + quotedRole,
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO " + quotedRole,
		"GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA public TO " + quotedRole,
	} {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("setup non-owner role (%s): %v", stmt, err)
		}
	}
	parsedDSN, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("url.Parse(dsn): %v", err)
	}
	parsedDSN.User = url.UserPassword(nonOwnerRole, nonOwnerPass)
	nonOwnerConn, err := sql.Open("postgres", parsedDSN.String())
	if err != nil {
		t.Fatalf("sql.Open(non-owner): %v", err)
	}
	t.Cleanup(func() { _ = nonOwnerConn.Close() })
	if err := EnsureSyncRunsSchema(ctx, nonOwnerConn); err != nil {
		t.Fatalf("EnsureSyncRunsSchema as non-owner: %v", err)
	}
	if err := EnsureMatchupPlayerScoresSchema(ctx, nonOwnerConn); err != nil {
		t.Fatalf("EnsureMatchupPlayerScoresSchema as non-owner: %v", err)
	}
	if err := EnsureArchiveSchema(ctx, nonOwnerConn); err != nil {
		t.Fatalf("EnsureArchiveSchema as non-owner: %v", err)
	}

	// Verify session-pinned Postgres advisory locker contention and release.
	locker := NewPostgresLocker(conn)
	unlock1, locked1, err := locker.TryLock(ctx)
	if err != nil || !locked1 {
		t.Fatalf("first TryLock = (locked=%t, err=%v), want true, nil", locked1, err)
	}
	_, locked2, err := locker.TryLock(ctx)
	if err != nil || locked2 {
		t.Fatalf("concurrent TryLock = (locked=%t, err=%v), want false, nil", locked2, err)
	}
	unlock1()
	unlock1() // idempotent
	unlock3, locked3, err := locker.TryLock(ctx)
	if err != nil || !locked3 {
		t.Fatalf("post-unlock TryLock = (locked=%t, err=%v), want true, nil", locked3, err)
	}
	unlock3()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/state/nfl":
			_, _ = w.Write([]byte(`{"season":"2026","season_type":"regular","week":1}`))
		case "/players/nfl":
			_, _ = w.Write([]byte(`{
				"p1":{"player_id":"p1","espn_id":"4040715","first_name":"Pat","last_name":"One","position":"QB","team":"KC","fantasy_positions":["QB"],"age":29},
				"p2":{"player_id":"p2","espn_id":"4241457","first_name":"Sam","last_name":"Two","position":"RB","team":"SF","fantasy_positions":["RB"],"age":26},
				"p3":{"player_id":"p3","espn_id":"4360310","first_name":"Lee","last_name":"Three","position":"WR","team":"MIN","fantasy_positions":["WR"],"age":25},
				"p4":{"player_id":"p4","espn_id":"4426385","first_name":"Max","last_name":"Four","position":"TE","team":"DET","fantasy_positions":["TE"],"age":24}
			}`))
		case "/user/u1/leagues/nfl/2024":
			_, _ = w.Write([]byte(`[{"league_id":"l2024","season":"2024","name":"Sync Main 2024","status":"complete","sport":"nfl","total_rosters":4,"settings":{"playoff_week_start":2}}]`))
		case "/user/u1/leagues/nfl/2025":
			_, _ = w.Write([]byte(`[{"league_id":"l2025","previous_league_id":"l2024","season":"2025","name":"Sync Main 2025","status":"complete","sport":"nfl","total_rosters":4,"settings":{"playoff_week_start":2}}]`))
		case "/user/u1/leagues/nfl/2026":
			_, _ = w.Write([]byte(`[{"league_id":"l2026","previous_league_id":"l2025","season":"2026","name":"Sync Main 2026","status":"in_season","sport":"nfl","total_rosters":4,"settings":{"playoff_week_start":2}}]`))
		case "/league/l2024/users", "/league/l2025/users", "/league/l2026/users":
			_, _ = w.Write([]byte(`[
				{"user_id":"u1","username":"alice","display_name":"Alice","metadata":{"team_name":"Alpha"}},
				{"user_id":"u2","username":"bob","display_name":"Bob","metadata":{"team_name":"Beta"}},
				{"user_id":"u3","username":"carol","display_name":"Carol","metadata":{"team_name":"Gamma"}},
				{"user_id":"u4","username":"dave","display_name":"Dave","metadata":{"team_name":"Delta"}}
			]`))
		case "/league/l2024/rosters", "/league/l2025/rosters", "/league/l2026/rosters":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"owner_id":"u1","players":["p1"],"starters":["p1"],"settings":{"wins":11,"losses":3,"fpts":1400,"fpts_decimal":10}},
				{"roster_id":2,"owner_id":"u2","players":["p2"],"starters":["p2"],"settings":{"wins":9,"losses":5,"fpts":1300,"fpts_decimal":20}},
				{"roster_id":3,"owner_id":"u3","players":["p3"],"starters":["p3"],"settings":{"wins":7,"losses":7,"fpts":1200,"fpts_decimal":30}},
				{"roster_id":4,"owner_id":"u4","players":["p4"],"starters":["p4"],"settings":{"wins":5,"losses":9,"fpts":1100,"fpts_decimal":40}}
			]`))
		case "/league/l2024/drafts":
			_, _ = w.Write([]byte(`[{"draft_id":"d2024","league_id":"l2024"}]`))
		case "/league/l2025/drafts":
			_, _ = w.Write([]byte(`[{"draft_id":"d2025","league_id":"l2025"}]`))
		case "/league/l2026/drafts":
			_, _ = w.Write([]byte(`[{"draft_id":"d2026","league_id":"l2026"}]`))
		case "/draft/d2024/picks", "/draft/d2025/picks", "/draft/d2026/picks":
			_, _ = w.Write([]byte(`[
				{"player_id":"p1","roster_id":1,"picked_by":"u1","round":1,"draft_slot":1,"pick_no":1},
				{"player_id":"p2","roster_id":2,"picked_by":"u2","round":1,"draft_slot":2,"pick_no":2},
				{"player_id":"p3","roster_id":3,"picked_by":"u3","round":1,"draft_slot":3,"pick_no":3},
				{"player_id":"p4","roster_id":4,"picked_by":"u4","round":1,"draft_slot":4,"pick_no":4}
			]`))
		case "/league/l2024/matchups/1", "/league/l2025/matchups/1", "/league/l2026/matchups/1":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"matchup_id":1,"points":120.5,"players":["p1"],"starters":["p1"],"starters_points":[120.5],"players_points":{"p1":120.5}},
				{"roster_id":2,"matchup_id":1,"points":101.25,"players":["p2"],"starters":["p2"],"starters_points":[101.25],"players_points":{"p2":101.25}},
				{"roster_id":3,"matchup_id":2,"points":98.0,"players":["p3"],"starters":["p3"],"starters_points":[98.0],"players_points":{"p3":98.0}},
				{"roster_id":4,"matchup_id":2,"points":89.75,"players":["p4"],"starters":["p4"],"starters_points":[89.75],"players_points":{"p4":89.75}}
			]`))
		case "/league/l2024/matchups/2", "/league/l2025/matchups/2":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"matchup_id":1,"points":105.0,"players":["p1"],"starters":["p1"],"starters_points":[105.0],"players_points":{"p1":105.0}},
				{"roster_id":2,"matchup_id":1,"points":118.0,"players":["p2"],"starters":["p2"],"starters_points":[118.0],"players_points":{"p2":118.0}},
				{"roster_id":3,"matchup_id":2,"points":112.0,"players":["p3"],"starters":["p3"],"starters_points":[112.0],"players_points":{"p3":112.0}},
				{"roster_id":4,"matchup_id":2,"points":99.0,"players":["p4"],"starters":["p4"],"starters_points":[99.0],"players_points":{"p4":99.0}}
			]`))
		case "/league/l2026/matchups/2", "/league/l2024/matchups/3", "/league/l2025/matchups/3":
			_, _ = w.Write([]byte(`[]`))
		case "/league/l2024/winners_bracket", "/league/l2025/winners_bracket":
			_, _ = w.Write([]byte(`[
				{"r":1,"m":1,"t1":1,"t2":2,"w":2,"l":1,"p":1},
				{"r":1,"m":2,"t1":3,"t2":4,"w":3,"l":4,"p":3}
			]`))
		case "/league/l2024/losers_bracket", "/league/l2025/losers_bracket":
			_, _ = w.Write([]byte(`[
				{"r":1,"m":1,"t1":3,"t2":4,"w":3,"l":4}
			]`))
		case "/league/l2026/winners_bracket", "/league/l2026/losers_bracket":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.Error(w, fmt.Sprintf("unexpected request %s", r.URL.Path), http.StatusNotFound)
		}
	}))
	defer srv.Close()

	queries := sleeperdb.New(conn)
	svc := NewService(Config{
		SleeperUserID:       "u1",
		SleeperMainLeagueID: "l2025",
		StartSeason:         2024,
		EndSeason:           0, // auto-discover 2026 via /state/nfl
		PlayersRefreshTTL:   24 * time.Hour,
	}, sleeper.NewClient(srv.URL, 5*time.Second), queries)
	svc.SetLocker(locker)

	// Run 1: refreshes players and archives all 3 seasons (l2024 complete, l2025 anchor complete, l2026 in_season).
	run1, err := svc.RunTracked(ctx, "incremental")
	if err != nil {
		t.Fatalf("RunTracked run 1: %v", err)
	}
	wantRun1 := Summary{
		Players:                4,
		Leagues:                3,
		Teams:                  12,
		CurrentRosterEntries:   12,
		DraftPicks:             12,
		MatchupEntries:         20,
		WeeklyRosterEntries:    20,
		PlayoffBracketMatchups: 6,
		SkippedCompleteLeagues: 0,
		PlayersRefreshed:       true,
	}
	if run1 != wantRun1 {
		t.Fatalf("run 1 summary = %+v, want %+v", run1, wantRun1)
	}

	// Run 2: skips players (TTL not elapsed) and freezes completed l2024 & l2025; only refreshes l2026.
	run2, err := svc.RunTracked(ctx, "incremental")
	if err != nil {
		t.Fatalf("RunTracked run 2: %v", err)
	}
	wantRun2 := Summary{
		Players:                0,
		Leagues:                1,
		Teams:                  4,
		CurrentRosterEntries:   4,
		DraftPicks:             4,
		MatchupEntries:         4,
		WeeklyRosterEntries:    4,
		PlayoffBracketMatchups: 0,
		SkippedCompleteLeagues: 2,
		PlayersRefreshed:       false,
	}
	if run2 != wantRun2 {
		t.Fatalf("run 2 summary = %+v, want %+v", run2, wantRun2)
	}

	// Verify sync run history rows recorded accurately.
	runs, err := svc.RecentSyncRuns(ctx, 10)
	if err != nil {
		t.Fatalf("RecentSyncRuns: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("len(runs) = %d, want 2", len(runs))
	}
	if runs[0].Status != "succeeded" || runs[0].SkippedCompleteLeagues != 2 || runs[0].PlayersRefreshed {
		t.Fatalf("unexpected latest run row: %+v", runs[0])
	}
	if runs[1].Status != "succeeded" || !runs[1].PlayersRefreshed || runs[1].LeaguesSynced != 3 {
		t.Fatalf("unexpected first run row: %+v", runs[1])
	}

	// Verify reader queries and bidirectional lineage (l2024, l2025, l2026 all canonical l2025).
	reports, err := queries.ListLeagueReports(ctx)
	if err != nil {
		t.Fatalf("ListLeagueReports: %v", err)
	}
	if len(reports) != 3 {
		t.Fatalf("len(reports) = %d, want 3", len(reports))
	}
	for _, r := range reports {
		if r.CanonicalLeagueID != "l2025" {
			t.Fatalf("league %s CanonicalLeagueID = %q, want l2025", r.SleeperLeagueID, r.CanonicalLeagueID)
		}
		if r.SleeperLeagueID != "l2026" {
			if warnings := ReportWarnings(r); len(warnings) != 0 {
				t.Fatalf("completed league %s had unexpected warnings: %v", r.SleeperLeagueID, warnings)
			}
			if r.ChampionTeamName != "Beta" || r.RunnerUpTeamName != "Alpha" {
				t.Fatalf("league %s champ/runner-up = %q/%q, want Beta/Alpha", r.SleeperLeagueID, r.ChampionTeamName, r.RunnerUpTeamName)
			}
		}
	}

	l2025ID := reports[1].LeagueID
	drafts, err := queries.ListDraftHistoryByLeague(ctx, l2025ID)
	if err != nil || len(drafts) != 4 {
		t.Fatalf("ListDraftHistoryByLeague = (len=%d, err=%v), want 4", len(drafts), err)
	}
	matchups, err := queries.ListMatchupsByLeague(ctx, l2025ID)
	if err != nil || len(matchups) != 8 {
		t.Fatalf("ListMatchupsByLeague = (len=%d, err=%v), want 8", len(matchups), err)
	}
	for _, m := range matchups {
		if len(m.StartersPoints) == 0 || string(m.StartersPoints) == "[]" {
			t.Fatalf("expected StartersPoints persisted for matchup %+v", m)
		}
		if len(m.PlayersPoints) == 0 || string(m.PlayersPoints) == "{}" {
			t.Fatalf("expected PlayersPoints persisted for matchup %+v", m)
		}
	}
	rostersW0, err := queries.ListRosterEntriesByLeagueAndWeek(ctx, sleeperdb.ListRosterEntriesByLeagueAndWeekParams{
		LeagueID: l2025ID,
		Week:     0,
	})
	if err != nil || len(rostersW0) != 4 {
		t.Fatalf("ListRosterEntriesByLeagueAndWeek(0) = (len=%d, err=%v), want 4", len(rostersW0), err)
	}
	rostersW1, err := queries.ListRosterEntriesByLeagueAndWeek(ctx, sleeperdb.ListRosterEntriesByLeagueAndWeekParams{
		LeagueID: l2025ID,
		Week:     1,
	})
	if err != nil || len(rostersW1) != 4 {
		t.Fatalf("ListRosterEntriesByLeagueAndWeek(1) = (len=%d, err=%v), want 4", len(rostersW1), err)
	}
	for _, r := range rostersW1 {
		if !r.Points.Valid {
			t.Fatalf("expected week 1 roster entry points persisted for %+v", r)
		}
	}

	// Exercise hand-written cleanup and batch player lookup helpers against real Postgres.
	players, err := queries.ListPlayersBySleeperIDs(ctx, []string{"p1", "p2", "missing"})
	if err != nil || len(players) != 2 {
		t.Fatalf("ListPlayersBySleeperIDs = (len=%d, err=%v), want 2", len(players), err)
	}
	if _, err := queries.UpsertMatchup(ctx, sleeperdb.UpsertMatchupParams{
		LeagueID: l2025ID, Week: 1, MatchupID: -1, RosterID: 1, Points: "0.00",
		Starters: []byte("[]"), Players: []byte("[]"), StartersPoints: []byte("[]"), PlayersPoints: []byte("{}"),
	}); err != nil {
		t.Fatalf("insert stale matchup: %v", err)
	}
	if err := queries.DeleteStaleMatchupEntries(ctx, sleeperdb.DeleteStaleMatchupEntriesParams{
		LeagueID: l2025ID, Week: 1, RosterID: 1, MatchupID: 1,
	}); err != nil {
		t.Fatalf("DeleteStaleMatchupEntries: %v", err)
	}
	afterPruneMatchups, err := queries.ListMatchupsByLeague(ctx, l2025ID)
	if err != nil || len(afterPruneMatchups) != 8 {
		t.Fatalf("expected stale matchup pruned (len=8), got len=%d err=%v", len(afterPruneMatchups), err)
	}
	p2, err := queries.GetPlayerBySleeperID(ctx, "p2")
	if err != nil {
		t.Fatalf("GetPlayerBySleeperID(p2): %v", err)
	}
	if _, err := queries.UpsertRosterEntry(ctx, sleeperdb.UpsertRosterEntryParams{
		LeagueID: l2025ID, Week: 1, RosterID: 1, PlayerID: p2.ID, RosterSlot: "bench", IsStarter: false,
	}); err != nil {
		t.Fatalf("insert stale roster entry: %v", err)
	}
	p1, err := queries.GetPlayerBySleeperID(ctx, "p1")
	if err != nil {
		t.Fatalf("GetPlayerBySleeperID(p1): %v", err)
	}
	if err := queries.DeleteStaleRosterEntries(ctx, l2025ID, 1, 1, []int64{p1.ID}); err != nil {
		t.Fatalf("DeleteStaleRosterEntries: %v", err)
	}
	afterPruneRosters, err := queries.ListRosterEntriesByLeagueAndWeek(ctx, sleeperdb.ListRosterEntriesByLeagueAndWeekParams{
		LeagueID: l2025ID, Week: 1,
	})
	if err != nil || len(afterPruneRosters) != 4 {
		t.Fatalf("expected stale roster entry pruned (len=4), got len=%d err=%v", len(afterPruneRosters), err)
	}
	brackets, err := queries.ListPlayoffBracketMatchupsByLeague(ctx, l2025ID)
	if err != nil || len(brackets) != 3 {
		t.Fatalf("ListPlayoffBracketMatchupsByLeague = (len=%d, err=%v), want 3", len(brackets), err)
	}

	archiveSvc := archive.New(emptyESPNLeagueStub{}, nil, queries, queries, nil, "l2025")
	list, err := archiveSvc.ListCanonicalLeagueSummaries(ctx)
	if err != nil {
		t.Fatalf("ListCanonicalLeagueSummaries: %v", err)
	}
	if len(list.Leagues) != 3 || !list.SleeperAvailable {
		t.Fatalf("ListCanonicalLeagueSummaries = %+v, want 3 Sleeper leagues", list)
	}
}
