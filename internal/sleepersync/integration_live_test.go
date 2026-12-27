//go:build live

package sleepersync

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	_ "github.com/lib/pq"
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

	migrations := []string{
		"00001_init.sql",
		"00002_playoff_brackets.sql",
		"00003_league_lineage.sql",
	}
	for _, name := range migrations {
		path := filepath.Join("..", "..", "db", "sleeper_migrations", name)
		sqlText := extractGooseUpSQL(t, path)
		if _, err := conn.ExecContext(ctx, sqlText); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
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
		case "/league/l2024/users", "/league/l2025/users":
			_, _ = w.Write([]byte(`[
				{"user_id":"u1","username":"alice","display_name":"Alice","metadata":{"team_name":"Alpha"}},
				{"user_id":"u2","username":"bob","display_name":"Bob","metadata":{"team_name":"Beta"}},
				{"user_id":"u3","username":"carol","display_name":"Carol","metadata":{"team_name":"Gamma"}},
				{"user_id":"u4","username":"dave","display_name":"Dave","metadata":{"team_name":"Delta"}}
			]`))
		case "/league/l2024/rosters", "/league/l2025/rosters":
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
		case "/draft/d2024/picks", "/draft/d2025/picks":
			_, _ = w.Write([]byte(`[
				{"player_id":"p1","roster_id":1,"picked_by":"u1","round":1,"draft_slot":1,"pick_no":1},
				{"player_id":"p2","roster_id":2,"picked_by":"u2","round":1,"draft_slot":2,"pick_no":2},
				{"player_id":"p3","roster_id":3,"picked_by":"u3","round":1,"draft_slot":3,"pick_no":3},
				{"player_id":"p4","roster_id":4,"picked_by":"u4","round":1,"draft_slot":4,"pick_no":4}
			]`))
		case "/league/l2024/matchups/1", "/league/l2025/matchups/1":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"matchup_id":1,"points":120.5,"players":["p1"],"starters":["p1"]},
				{"roster_id":2,"matchup_id":1,"points":101.25,"players":["p2"],"starters":["p2"]},
				{"roster_id":3,"matchup_id":2,"points":98.0,"players":["p3"],"starters":["p3"]},
				{"roster_id":4,"matchup_id":2,"points":89.75,"players":["p4"],"starters":["p4"]}
			]`))
		case "/league/l2024/matchups/2", "/league/l2025/matchups/2":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"matchup_id":1,"points":105.0,"players":["p1"],"starters":["p1"]},
				{"roster_id":2,"matchup_id":1,"points":118.0,"players":["p2"],"starters":["p2"]},
				{"roster_id":3,"matchup_id":2,"points":112.0,"players":["p3"],"starters":["p3"]},
				{"roster_id":4,"matchup_id":2,"points":99.0,"players":["p4"],"starters":["p4"]}
			]`))
		case "/league/l2024/matchups/3", "/league/l2025/matchups/3":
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
		EndSeason:           2025,
	}, sleeper.NewClient(srv.URL, 5*time.Second), queries)

	want := Summary{
		Players:                4,
		Leagues:                2,
		Teams:                  8,
		CurrentRosterEntries:   8,
		DraftPicks:             8,
		MatchupEntries:         16,
		WeeklyRosterEntries:    16,
		PlayoffBracketMatchups: 6,
	}

	// Run twice to confirm writer idempotency against real Postgres constraints.
	for attempt := 1; attempt <= 2; attempt++ {
		got, err := svc.ArchiveBasic(ctx)
		if err != nil {
			t.Fatalf("ArchiveBasic attempt %d: %v", attempt, err)
		}
		if got != want {
			t.Fatalf("ArchiveBasic attempt %d summary = %+v, want %+v", attempt, got, want)
		}
	}

	// Verify reader queries and archive.Service consume the synced schema cleanly.
	reports, err := queries.ListLeagueReports(ctx)
	if err != nil {
		t.Fatalf("ListLeagueReports: %v", err)
	}
	if len(reports) != 2 {
		t.Fatalf("len(reports) = %d, want 2", len(reports))
	}
	for _, r := range reports {
		if warnings := ReportWarnings(r); len(warnings) != 0 {
			t.Fatalf("league %s had unexpected warnings: %v", r.SleeperLeagueID, warnings)
		}
		if r.CanonicalLeagueID != "l2025" {
			t.Fatalf("league %s CanonicalLeagueID = %q, want l2025", r.SleeperLeagueID, r.CanonicalLeagueID)
		}
		if r.ChampionTeamName != "Beta" || r.RunnerUpTeamName != "Alpha" {
			t.Fatalf("league %s champ/runner-up = %q/%q, want Beta/Alpha", r.SleeperLeagueID, r.ChampionTeamName, r.RunnerUpTeamName)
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
	brackets, err := queries.ListPlayoffBracketMatchupsByLeague(ctx, l2025ID)
	if err != nil || len(brackets) != 3 {
		t.Fatalf("ListPlayoffBracketMatchupsByLeague = (len=%d, err=%v), want 3", len(brackets), err)
	}

	archiveSvc := archive.New(emptyESPNLeagueStub{}, nil, queries, queries, nil, "l2025")
	list, err := archiveSvc.ListCanonicalLeagueSummaries(ctx)
	if err != nil {
		t.Fatalf("ListCanonicalLeagueSummaries: %v", err)
	}
	if len(list.Leagues) != 2 || !list.SleeperAvailable {
		t.Fatalf("ListCanonicalLeagueSummaries = %+v, want 2 Sleeper leagues", list)
	}
}
