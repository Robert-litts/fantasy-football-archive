package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	appstats "github.com/Robert-litts/fantasy-football-archive/internal/stats"
)

func TestBuildStatsPageDataAggregatesArchiveBackedESPNAndSleeper(t *testing.T) {
	sleeper := statsSleeperStub{
		teams: map[int64][]sleeperdb.Team{
			2001: {
				{LeagueID: 2001, RosterID: 1, OwnerID: "sleeper-alice", DisplayName: sqlNullString("A Sleeper Changed"), TeamName: "Aces", Wins: 9, Losses: 5, PointsFor: "1550.8", PointsAgainst: "1499.4", FinalStanding: 2},
				{LeagueID: 2001, RosterID: 2, OwnerID: "sleeper-carol", DisplayName: sqlNullString("Carol"), TeamName: "Comets", Wins: 11, Losses: 3, PointsFor: "1700.2", PointsAgainst: "1425.7", FinalStanding: 1},
			},
		},
		matchups: map[int64][]sleeperdb.Matchup{
			2001: {
				{LeagueID: 2001, Week: 15, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "128.1", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				{LeagueID: 2001, Week: 15, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "130.2", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
		brackets: map[int64][]sleeperdb.PlayoffBracketMatchup{
			2001: {
				{LeagueID: 2001, BracketType: "winners", Placement: sqlNullInt32(1), WinnerRosterID: sqlNullInt32(2), LoserRosterID: sqlNullInt32(1)},
			},
		},
	}

	page, err := buildStatsPageData(
		context.Background(),
		statsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderESPN, ID: 1, Season: 2022, Name: "ESPN 2022"},
					{Provider: archive.ProviderSleeper, ID: 2001, Season: 2023, Name: "Sleeper 2023"},
				},
				SleeperAvailable: true,
			},
		},
		statsESPNStub{
			teams: map[int32][]db.GetTeamsByLeagueYearRow{
				1: {
					{Owners: "Alice ESPN", Wins: 10, Losses: 4, PointsFor: 1600, PointsAgainst: 1450, FinalStanding: 1},
					{Owners: "Bob", Wins: 8, Losses: 6, PointsFor: 1500, PointsAgainst: 1480, FinalStanding: 2},
				},
			},
			matchups: map[int32][]db.GetMatchupsByLeagueIdRow{
				1: {
					{
						Week: 14, HomeTeamID: sqlNullInt32(1), AwayTeamID: sqlNullInt32(2),
						HomeScore: 122, AwayScore: 110, IsPlayoff: true, MatchupType: "WINNERS_BRACKET",
						HomeFinalStanding: 1, AwayFinalStanding: 2,
						HomeTeamName: "Aces", HomeTeamOwners: "Alice ESPN", AwayTeamName: "Bolts", AwayTeamOwners: "Bob",
					},
				},
			},
		},
		sleeper,
		sleeper,
		sleeper,
		map[string]string{
			"Alice ESPN":    "Alice",
			"sleeper-alice": "Alice",
			"sleeper-carol": "Carol",
		},
	)
	if err != nil {
		t.Fatalf("buildStatsPageData returned error: %v", err)
	}

	if page.SeasonCount != 2 {
		t.Fatalf("SeasonCount = %d, want 2", page.SeasonCount)
	}
	alice := requireStatsOwnerTotal(t, page.OwnerTotals, "Alice")
	if alice.Seasons != 2 || alice.Wins != 19 || alice.PlayoffAppearances != 2 || alice.Titles != 1 {
		t.Fatalf("Alice owner total = %#v, want merged ESPN/Sleeper alias totals", alice)
	}
	carol := requireStatsPlayoffOwnerTotal(t, page.PlayoffOwnerTotals, "Carol")
	if carol.Appearances != 1 || carol.FinalsAppearances != 1 || carol.Titles != 1 || carol.Wins != 1 {
		t.Fatalf("Carol playoff total = %#v, want Sleeper championship totals", carol)
	}
	if len(page.Champions) != 2 {
		t.Fatalf("len(Champions) = %d, want 2", len(page.Champions))
	}
	if page.Champions[0].Year != 2023 || page.Champions[0].Owner != "Carol" {
		t.Fatalf("newest champion = %#v, want Carol 2023", page.Champions[0])
	}
}

type statsArchiveStub struct {
	leagueList archive.LeagueList
	err        error
}

func (s statsArchiveStub) ListCanonicalLeagueSummaries(context.Context) (archive.LeagueList, error) {
	return s.leagueList, s.err
}

type statsESPNStub struct {
	teams    map[int32][]db.GetTeamsByLeagueYearRow
	matchups map[int32][]db.GetMatchupsByLeagueIdRow
	err      error
}

func (s statsESPNStub) GetTeamsByLeagueYear(_ context.Context, id int32) ([]db.GetTeamsByLeagueYearRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.teams[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

func (s statsESPNStub) GetMatchupsByLeagueId(_ context.Context, id int32) ([]db.GetMatchupsByLeagueIdRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.matchups[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

type statsSleeperStub struct {
	teams    map[int64][]sleeperdb.Team
	matchups map[int64][]sleeperdb.Matchup
	brackets map[int64][]sleeperdb.PlayoffBracketMatchup
	err      error
}

func (s statsSleeperStub) ListTeamsByLeague(_ context.Context, id int64) ([]sleeperdb.Team, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.teams[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

func (s statsSleeperStub) ListMatchupsByLeague(_ context.Context, id int64) ([]sleeperdb.Matchup, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.matchups[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

func (s statsSleeperStub) ListPlayoffBracketMatchupsByLeague(_ context.Context, id int64) ([]sleeperdb.PlayoffBracketMatchup, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.brackets[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

func requireStatsOwnerTotal(t *testing.T, totals []appstats.OwnerTotal, owner string) appstats.OwnerTotal {
	t.Helper()
	for _, total := range totals {
		if total.Owner == owner {
			return total
		}
	}
	t.Fatalf("missing owner total %q in %#v", owner, totals)
	return appstats.OwnerTotal{}
}

func requireStatsPlayoffOwnerTotal(t *testing.T, totals []appstats.PlayoffOwnerTotal, owner string) appstats.PlayoffOwnerTotal {
	t.Helper()
	for _, total := range totals {
		if total.Owner == owner {
			return total
		}
	}
	t.Fatalf("missing playoff owner total %q in %#v", owner, totals)
	return appstats.PlayoffOwnerTotal{}
}

func TestBuildStatsPageDataIncludesSleeperWithOrphanByeRows(t *testing.T) {
	orphan := statsSleeperStub{
		teams: map[int64][]sleeperdb.Team{
			2001: {
				{LeagueID: 2001, RosterID: 1, OwnerID: "sleeper-alice", DisplayName: sqlNullString("Alice"), TeamName: "Aces", Wins: 10, Losses: 4, PointsFor: "1550.8", PointsAgainst: "1499.4", FinalStanding: 2},
				{LeagueID: 2001, RosterID: 2, OwnerID: "sleeper-carol", DisplayName: sqlNullString("Carol"), TeamName: "Comets", Wins: 11, Losses: 3, PointsFor: "1700.2", PointsAgainst: "1425.7", FinalStanding: 1},
			},
		},
		matchups: map[int64][]sleeperdb.Matchup{
			2001: {
				{LeagueID: 2001, Week: 15, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "128.1", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				{LeagueID: 2001, Week: 15, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "130.2", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				{LeagueID: 2001, Week: 15, MatchupID: -10, RosterID: 3, Points: "97.32", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
	}

	page, err := buildStatsPageData(
		context.Background(),
		statsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderSleeper, ID: 2001, Season: 2023, Name: "Sleeper 2023"},
				},
				SleeperAvailable: true,
			},
		},
		statsESPNStub{},
		orphan,
		orphan,
		orphan,
		map[string]string{
			"sleeper-alice": "Alice",
			"sleeper-carol": "Carol",
		},
	)
	if err != nil {
		t.Fatalf("buildStatsPageData returned error: %v", err)
	}
	if page.SeasonCount != 1 {
		t.Fatalf("SeasonCount = %d, want 1", page.SeasonCount)
	}
	carol := requireStatsPlayoffOwnerTotal(t, page.PlayoffOwnerTotals, "Carol")
	if carol.Titles != 1 {
		t.Fatalf("Carol playoff titles = %d, want 1", carol.Titles)
	}
}

func TestParseOptionalStatsPointsErrorsOnlyForPresentBlanks(t *testing.T) {
	if _, err := parseOptionalStatsPoints("", true); err == nil {
		t.Fatal("parseOptionalStatsPoints(\"\", true) returned nil error")
	}
	if got, err := parseOptionalStatsPoints("", false); err != nil || got != 0 {
		t.Fatalf("parseOptionalStatsPoints(\"\", false) = (%d, %v), want (0, nil)", got, err)
	}
	if got, err := parseOptionalStatsPoints("97.32", true); err != nil || got != 9732 {
		t.Fatalf("parseOptionalStatsPoints(\"97.32\", true) = (%d, %v), want (9732, nil)", got, err)
	}
}

func TestOwnerProfileHandlerDirectHTMXAndNotFound(t *testing.T) {
	pageData := appstats.BuildPageDataFromSeasons([]appstats.SeasonInput{
		{
			Year: 2024,
			Teams: []appstats.TeamInput{
				{Owner: "Alice Smith", Wins: 1, Losses: 0, FinalStanding: 1, PointsFor: appstats.PointsFromWhole(120), PointsAgainst: appstats.PointsFromWhole(100)},
				{Owner: "Bob Jones", Wins: 0, Losses: 1, FinalStanding: 2, PointsFor: appstats.PointsFromWhole(100), PointsAgainst: appstats.PointsFromWhole(120)},
			},
			Matchups: []appstats.MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice Smith", HomeScore: appstats.PointsFromWhole(120), AwayOwner: "Bob Jones", AwayScore: appstats.PointsFromWhole(100)},
			},
		},
	}, nil)

	app := newTestApplication()
	app.authCheck = alwaysAuthenticated
	app.statsPageData = func(context.Context) (appstats.PageData, error) {
		return pageData, nil
	}
	handler := app.routes()

	t.Run("direct full shell with url-encoded owner", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/stats/owners/Alice%20Smith", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("got status %d; want 200", rr.Code)
		}
		body := rr.Body.String()
		if !strings.Contains(body, "<!doctype html>") {
			t.Fatalf("expected full AppShell on direct request")
		}
		if !strings.Contains(body, "Alice Smith") || !strings.Contains(body, "Bob Jones") {
			t.Fatalf("missing owner profile content")
		}
		if !strings.Contains(body, `aria-current="page"`) || !strings.Contains(body, `href="/app/stats"`) {
			t.Fatalf("expected Stats nav link active on owner profile")
		}
	})

	t.Run("htmx partial swap", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/stats/owners/Alice%20Smith", nil)
		req.Header.Set("HX-Request", "true")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("got status %d; want 200", rr.Code)
		}
		body := rr.Body.String()
		if strings.Contains(strings.ToLower(body), "<!doctype html>") {
			t.Fatalf("expected partial response without doctype")
		}
		if !strings.Contains(body, "Alice Smith") || !strings.Contains(body, `hx-swap-oob="outerHTML"`) {
			t.Fatalf("missing partial content or OOB nav")
		}
	})

	t.Run("unknown owner returns 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/stats/owners/Nobody", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusNotFound {
			t.Fatalf("got status %d; want 404", rr.Code)
		}
	})
}

func TestNormalizeSleeperStatsSeasonExcludesLosersBracketFromPlayoffsAndH2H(t *testing.T) {
	teams := []sleeperdb.Team{
		{LeagueID: 2001, RosterID: 1, OwnerID: "w1", DisplayName: sqlNullString("Alice"), TeamName: "Alice", Wins: 10, Losses: 4, PointsFor: "1500.00", PointsAgainst: "1300.00", FinalStanding: 1},
		{LeagueID: 2001, RosterID: 2, OwnerID: "w2", DisplayName: sqlNullString("Bob"), TeamName: "Bob", Wins: 9, Losses: 5, PointsFor: "1450.00", PointsAgainst: "1320.00", FinalStanding: 2},
		{LeagueID: 2001, RosterID: 3, OwnerID: "l1", DisplayName: sqlNullString("Carol"), TeamName: "Carol", Wins: 4, Losses: 10, PointsFor: "1200.00", PointsAgainst: "1450.00", FinalStanding: 3},
		{LeagueID: 2001, RosterID: 4, OwnerID: "l2", DisplayName: sqlNullString("Dave"), TeamName: "Dave", Wins: 3, Losses: 11, PointsFor: "1150.00", PointsAgainst: "1480.00", FinalStanding: 4},
	}
	matchups := []sleeperdb.Matchup{
		// Both games are tagged WINNERS_BRACKET in sleeper_archive.matchups.
		{LeagueID: 2001, Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "150.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		{LeagueID: 2001, Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "130.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		{LeagueID: 2001, Week: 16, MatchupID: 2, RosterID: 3, OpponentRosterID: sqlNullInt32(4), Points: "90.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		{LeagueID: 2001, Week: 16, MatchupID: 2, RosterID: 4, OpponentRosterID: sqlNullInt32(3), Points: "125.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
	}
	brackets := []sleeperdb.PlayoffBracketMatchup{
		{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1), LoserRosterID: sqlNullInt32(2)},
		{BracketType: "LOSERS_BRACKET", RoundNum: 1, MatchupID: 1, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(3), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(3), LoserRosterID: sqlNullInt32(4)},
	}

	seasonTeams, seasonMatchups, err := normalizeSleeperStatsSeason(
		archive.LeagueSummary{Provider: archive.ProviderSleeper, ID: 2001, Season: 2024},
		teams,
		matchups,
		brackets,
	)
	if err != nil {
		t.Fatalf("normalizeSleeperStatsSeason: %v", err)
	}
	page := appstats.BuildPageDataFromSeasons([]appstats.SeasonInput{{
		Year:     2024,
		Teams:    seasonTeams,
		Matchups: seasonMatchups,
	}}, map[string]string{"w1": "Alice", "w2": "Bob", "l1": "Carol", "l2": "Dave"})

	appearances := make(map[string]int, len(page.OwnerTotals))
	for _, o := range page.OwnerTotals {
		appearances[o.Owner] = o.PlayoffAppearances
	}
	if appearances["Alice"] != 1 || appearances["Bob"] != 1 {
		t.Fatalf("winners bracket appearances = %#v, want Alice=1 Bob=1", appearances)
	}
	if appearances["Carol"] != 0 || appearances["Dave"] != 0 {
		t.Fatalf("losers bracket appearances = %#v, want Carol=0 Dave=0", appearances)
	}
	if len(page.PlayoffOwnerTotals) != 2 {
		t.Fatalf("PlayoffOwnerTotals len = %d, want 2 (Alice, Bob only)", len(page.PlayoffOwnerTotals))
	}
	carolProfile, ok := page.FindOwnerProfile("Carol")
	if !ok {
		t.Fatal("missing Carol profile")
	}
	if len(carolProfile.HeadToHead) != 0 {
		t.Fatalf("Carol HeadToHead = %#v, want empty (losers bracket excluded)", carolProfile.HeadToHead)
	}
	aliceProfile, ok := page.FindOwnerProfile("Alice")
	if !ok || len(aliceProfile.HeadToHead) != 1 || aliceProfile.HeadToHead[0].Opponent != "Bob" || aliceProfile.HeadToHead[0].PlayoffWins != 1 {
		t.Fatalf("Alice HeadToHead = %#v, want 1 playoff win vs Bob", aliceProfile.HeadToHead)
	}
}

type countingStatsArchiveStub struct {
	calls int
	list  archive.LeagueList
}

func (s *countingStatsArchiveStub) ListCanonicalLeagueSummaries(context.Context) (archive.LeagueList, error) {
	s.calls++
	return s.list, nil
}

func TestApplicationStatsCacheAndSeasonLeagueKeys(t *testing.T) {
	archiveStub := &countingStatsArchiveStub{
		list: archive.LeagueList{
			Leagues: []archive.LeagueSummary{
				{Provider: archive.ProviderSleeper, ID: 2001, Season: 2024, Name: "Main 2024"},
			},
			SleeperAvailable: true,
		},
	}
	sleeper := statsSleeperStub{
		teams: map[int64][]sleeperdb.Team{
			2001: {
				{LeagueID: 2001, RosterID: 1, OwnerID: "u1", DisplayName: sqlNullString("WLee"), TeamName: "Champs", Wins: 10, Losses: 4, PointsFor: "1500.00", PointsAgainst: "1300.00", FinalStanding: 1},
			},
		},
		matchups: map[int64][]sleeperdb.Matchup{
			2001: {
				{LeagueID: 2001, Week: 1, MatchupID: 1, RosterID: 1, Points: "120.00", MatchupType: "REGULAR"},
			},
		},
	}

	matchupCalls := &atomic.Int32{}
	app := newTestApplication()
	app.config.ownerAliases = map[string]string{"u1": "Wally Leecock"}
	app.authCheck = alwaysAuthenticated
	app.archive = archive.New(
		statsEmptyESPNLeagueStub{},
		nil,
		sleeperReportArchiveStub{archiveStub},
		sleeper,
		app.config.ownerAliases,
		"",
	)
	app.sleeperQueries = statsSleeperCombinedStub{statsSleeperStub: sleeper, matchupCalls: matchupCalls}
	app.statsCache = newStatsPageCache(5 * time.Minute)
	handler := app.routes()

	for _, u := range []string{"/app/stats", "/app/stats/owners/Wally%20Leecock", "/app/stats/owners/WLee"} {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, u, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d (body: %s)", u, rr.Code, rr.Body.String())
		}
	}

	if got := matchupCalls.Load(); got != 1 {
		t.Fatalf("ListMatchupsByLeague called %d times; want 1 cached load", got)
	}
	data, err := app.loadStatsPageData(context.Background())
	if err != nil {
		t.Fatalf("loadStatsPageData: %v", err)
	}
	if got := data.SeasonLeagueKeys[2024]; got != "sleeper:2001" {
		t.Fatalf("SeasonLeagueKeys[2024] = %q; want sleeper:2001", got)
	}
}

type statsEmptyESPNLeagueStub struct{}

func (statsEmptyESPNLeagueStub) GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error) {
	return nil, nil
}

type sleeperReportArchiveStub struct {
	counter *countingStatsArchiveStub
}

func (s sleeperReportArchiveStub) ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	s.counter.calls++
	return []sleeperdb.ListLeagueReportsRow{
		{LeagueID: 2001, SleeperLeagueID: "main-2024", CanonicalLeagueID: "main-2024", Season: 2024, Name: "Main 2024"},
	}, nil
}

type statsSleeperCombinedStub struct {
	statsSleeperStub
	matchupCalls *atomic.Int32
}

func (s statsSleeperCombinedStub) ListMatchupsByLeague(ctx context.Context, id int64) ([]sleeperdb.Matchup, error) {
	if s.matchupCalls != nil {
		s.matchupCalls.Add(1)
	}
	return s.statsSleeperStub.ListMatchupsByLeague(ctx, id)
}

func (s statsSleeperCombinedStub) ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	return nil, nil
}

func (s statsSleeperCombinedStub) GetLeagueByID(context.Context, int64) (sleeperdb.League, error) {
	return sleeperdb.League{}, nil
}

func (s statsSleeperCombinedStub) ListPlayersBySleeperIDs(context.Context, []string) ([]sleeperdb.Player, error) {
	return nil, nil
}

func (s statsSleeperCombinedStub) ListDraftPicksByLeague(context.Context, int64) ([]sleeperdb.ListDraftPicksByLeagueRow, error) {
	return nil, nil
}

func (s statsSleeperCombinedStub) ListDraftHistoryByLeague(context.Context, int64) ([]sleeperdb.ListDraftHistoryByLeagueRow, error) {
	return nil, nil
}

func (s statsSleeperCombinedStub) ListPlayerPositionsByESPNIDs(context.Context, []string) ([]sleeperdb.PlayerPositionByESPNID, error) {
	return nil, nil
}

func (s statsSleeperCombinedStub) ListRosterEntriesByLeagueAndWeek(context.Context, sleeperdb.ListRosterEntriesByLeagueAndWeekParams) ([]sleeperdb.ListRosterEntriesByLeagueAndWeekRow, error) {
	return nil, nil
}

func (s statsSleeperCombinedStub) ListRosterEntriesByLeagueWeekAndRoster(context.Context, sleeperdb.ListRosterEntriesByLeagueWeekAndRosterParams) ([]sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow, error) {
	return nil, nil
}

func TestBuildStatsPageDataFallsBackToSleeperDisplayNameOrUsername(t *testing.T) {
	sleeper := statsSleeperStub{
		teams: map[int64][]sleeperdb.Team{
			3001: {
				{LeagueID: 3001, RosterID: 1, OwnerID: "1397694491007188992", DisplayName: sqlNullString("PatS"), Username: sqlNullString("pats99"), TeamName: "Patriots", Wins: 10, Losses: 4, PointsFor: "1600.00", PointsAgainst: "1400.00", FinalStanding: 1},
				{LeagueID: 3001, RosterID: 2, OwnerID: "1397694491007188993", DisplayName: sqlNullString(""), Username: sqlNullString("user_only"), TeamName: "Jets", Wins: 8, Losses: 6, PointsFor: "1450.00", PointsAgainst: "1420.00", FinalStanding: 2},
				{LeagueID: 3001, RosterID: 3, OwnerID: "1397694491007188994", TeamName: "No User", Wins: 4, Losses: 10, PointsFor: "1200.00", PointsAgainst: "1500.00", FinalStanding: 3},
			},
		},
		matchups: map[int64][]sleeperdb.Matchup{
			3001: {
				{LeagueID: 3001, Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "150.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				{LeagueID: 3001, Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "130.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
		brackets: map[int64][]sleeperdb.PlayoffBracketMatchup{
			3001: {
				{LeagueID: 3001, BracketType: "WINNERS_BRACKET", Placement: sqlNullInt32(1), WinnerRosterID: sqlNullInt32(1), LoserRosterID: sqlNullInt32(2)},
			},
		},
	}

	page, err := buildStatsPageData(
		context.Background(),
		statsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues:          []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 3001, Season: 2025, Name: "Sleeper 2025"}},
				SleeperAvailable: true,
			},
		},
		statsESPNStub{},
		sleeper,
		sleeper,
		sleeper,
		nil,
	)
	if err != nil {
		t.Fatalf("buildStatsPageData: %v", err)
	}

	pat := requireStatsOwnerTotal(t, page.OwnerTotals, "PatS")
	if pat.Titles != 1 {
		t.Fatalf("PatS titles = %d; want 1", pat.Titles)
	}
	requireStatsPlayoffOwnerTotal(t, page.PlayoffOwnerTotals, "PatS")
	requireStatsOwnerTotal(t, page.OwnerTotals, "user_only")
	requireStatsOwnerTotal(t, page.OwnerTotals, "1397694491007188994")

	for _, raw := range []string{"1397694491007188992", "1397694491007188993"} {
		for _, total := range page.OwnerTotals {
			if total.Owner == raw {
				t.Fatalf("raw owner_id %q leaked into OwnerTotals: %#v", raw, page.OwnerTotals)
			}
		}
	}
	if len(page.Champions) != 1 || page.Champions[0].Owner != "PatS" {
		t.Fatalf("Champions = %#v; want PatS", page.Champions)
	}
	prof, ok := page.FindOwnerProfile("1397694491007188992")
	if !ok || prof.Owner != "PatS" {
		t.Fatalf("FindOwnerProfile(1397694491007188992) = (%q, %v); want (PatS, true)", prof.Owner, ok)
	}
	if len(prof.HeadToHead) != 1 || prof.HeadToHead[0].Opponent != "user_only" {
		t.Fatalf("PatS HeadToHead = %#v; want opponent user_only", prof.HeadToHead)
	}
}

func TestBuildStatsPageDataIncludesOnlyCompletedWeeksForInProgressSeason(t *testing.T) {
	sleeper := statsSleeperCombinedStub{
		teams: map[int64][]sleeperdb.Team{
			4001: {
				// Stale final standings and inflated mid-week roster totals should be ignored.
				{LeagueID: 4001, RosterID: 1, OwnerID: "u1", DisplayName: sqlNullString("Alice"), TeamName: "Aces", Wins: 10, Losses: 0, PointsFor: "9999.00", PointsAgainst: "9999.00", FinalStanding: 1},
				{LeagueID: 4001, RosterID: 2, OwnerID: "u2", DisplayName: sqlNullString("Bob"), TeamName: "Bears", Wins: 0, Losses: 10, PointsFor: "9999.00", PointsAgainst: "9999.00", FinalStanding: 2},
			},
		},
		matchups: map[int64][]sleeperdb.Matchup{
			4001: {
				// Week 14 (completed regular season)
				{LeagueID: 4001, Week: 14, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "120.00", IsPlayoff: false, MatchupType: "REGULAR"},
				{LeagueID: 4001, Week: 14, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "100.00", IsPlayoff: false, MatchupType: "REGULAR"},
				// Week 17 (live in progress — partial low scores must be excluded!)
				{LeagueID: 4001, Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "12.50", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				{LeagueID: 4001, Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "18.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
		brackets: map[int64][]sleeperdb.PlayoffBracketMatchup{
			4001: {
				{LeagueID: 4001, BracketType: "WINNERS_BRACKET", Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(2), LoserRosterID: sqlNullInt32(1)},
			},
		},
	}

	page, err := buildStatsPageData(
		context.Background(),
		statsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{{
					Provider:          archive.ProviderSleeper,
					ID:                4001,
					Season:            2026,
					Name:              "Sleeper 2026",
					Status:            "in_season",
					InProgress:        true,
					LastCompletedWeek: 16,
					CurrentWeek:       17,
					TotalWeeks:        17,
				}},
				SleeperAvailable: true,
			},
		},
		statsESPNStub{},
		sleeper,
		sleeper,
		sleeper,
		nil,
	)
	if err != nil {
		t.Fatalf("buildStatsPageData: %v", err)
	}

	if len(page.Champions) != 0 {
		t.Fatalf("expected 0 champions for in-progress season, got %+v", page.Champions)
	}
	if page.MatchupCount != 1 {
		t.Fatalf("MatchupCount = %d; want 1 (completed week 14 only)", page.MatchupCount)
	}
	alice := requireStatsOwnerTotal(t, page.OwnerTotals, "Alice")
	if alice.Wins != 1 || alice.Losses != 0 || alice.Titles != 0 || alice.PointsFor.String() != "120" {
		t.Fatalf("Alice totals = %+v; want 1-0, 0 titles, 120 PF from completed regular-season matchup", alice)
	}
	bob := requireStatsOwnerTotal(t, page.OwnerTotals, "Bob")
	if bob.Wins != 0 || bob.Losses != 1 || bob.Titles != 0 || bob.PointsFor.String() != "100" {
		t.Fatalf("Bob totals = %+v; want 0-1, 0 titles, 100 PF from completed regular-season matchup", bob)
	}
	for _, card := range page.HighlightCards {
		if card.Label == "Lowest weekly score" && card.Value < 100 {
			t.Fatalf("live week 17 score leaked into Lowest weekly score: %+v", card)
		}
	}
	if prof, ok := page.FindOwnerProfile("Alice"); !ok || len(prof.Seasons) != 1 || !prof.Seasons[0].InProgress || prof.Seasons[0].FinalStanding != 0 {
		t.Fatalf("expected Alice 2026 season marked InProgress with FinalStanding=0, got %+v", prof.Seasons)
	}
}
