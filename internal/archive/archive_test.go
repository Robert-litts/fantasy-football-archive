package archive

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

func TestListLeagueSummariesMergesESPNAndSleeper(t *testing.T) {
	svc := New(
		espnStub{leagues: []db.League{
			{ID: 11, LeagueId: 1001, Year: 2021, TeamCount: 10},
			{ID: 12, LeagueId: 1002, Year: 2022, TeamCount: 12},
		}},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, Season: 2022, Name: "Dynasty Ship", TeamCount: 12, ChampionTeamName: "Alice", RunnerUpTeamName: "Bob"},
			{LeagueID: 2002, Season: 2023, Name: "Rebuild Royale", TeamCount: 14, ChampionTeamName: "Carol", RunnerUpTeamName: "Dave"},
		}},
		nil,
		nil,
		"",
	)

	got, err := svc.ListLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListLeagueSummaries returned error: %v", err)
	}

	wantOrder := []struct {
		season   int32
		provider Provider
		name     string
	}{
		{2021, ProviderESPN, "ESPN 1001"},
		{2022, ProviderESPN, "ESPN 1002"},
		{2022, ProviderSleeper, "Dynasty Ship"},
		{2023, ProviderSleeper, "Rebuild Royale"},
	}
	if len(got.Leagues) != len(wantOrder) {
		t.Fatalf("len(Leagues) = %d, want %d", len(got.Leagues), len(wantOrder))
	}
	for i, want := range wantOrder {
		league := got.Leagues[i]
		if league.Season != want.season || league.Provider != want.provider || league.Name != want.name {
			t.Fatalf("league[%d] = %#v, want season=%d provider=%s name=%q", i, league, want.season, want.provider, want.name)
		}
	}

	if !got.SleeperAvailable {
		t.Fatal("SleeperAvailable = false, want true")
	}
	if got.SleeperMessage != "" {
		t.Fatalf("SleeperMessage = %q, want empty", got.SleeperMessage)
	}
	if got.Leagues[2].Champion != "Alice" || got.Leagues[2].RunnerUp != "Bob" {
		t.Fatalf("sleeper champion/runner-up = %#v, want Alice/Bob", got.Leagues[2])
	}
}

func TestListLeagueSummariesHandlesMissingSleeperDatabase(t *testing.T) {
	svc := New(
		espnStub{leagues: []db.League{
			{ID: 11, LeagueId: 1001, Year: 2021, TeamCount: 10},
		}},
		nil,
		nil,
		nil,
		nil,
		"",
	)

	got, err := svc.ListLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListLeagueSummaries returned error: %v", err)
	}

	if len(got.Leagues) != 1 {
		t.Fatalf("len(Leagues) = %d, want 1", len(got.Leagues))
	}
	if got.SleeperAvailable {
		t.Fatal("SleeperAvailable = true, want false")
	}
	if got.SleeperMessage == "" {
		t.Fatal("SleeperMessage = empty, want notice")
	}
}

func TestListLeagueSummariesReturnsESPNError(t *testing.T) {
	svc := New(
		espnStub{err: errors.New("espn down")},
		nil,
		nil,
		nil,
		nil,
		"",
	)

	if _, err := svc.ListLeagueSummaries(context.Background()); err == nil {
		t.Fatal("ListLeagueSummaries returned nil error, want ESPN failure")
	}
}

func TestListLeagueSummariesDerivesESPNChampions(t *testing.T) {
	svc := New(
		espnStub{leagues: []db.League{
			{ID: 99, LeagueId: 747376, Year: 2024, TeamCount: 12},
		}},
		espnMatchupStub{matchups: map[int32][]db.GetMatchupsByLeagueIdRow{
			99: []db.GetMatchupsByLeagueIdRow{
				{
					Week:              14,
					HomeTeamID:        validID(1),
					AwayTeamID:        validID(2),
					HomeScore:         117.8,
					AwayScore:         117.8,
					IsPlayoff:         true,
					MatchupType:       "WINNERS_BRACKET",
					HomeTeamName:      "Alpha Squad",
					HomeTeamOwners:    "Alice",
					HomeFinalStanding: 1,
					AwayTeamName:      "Beta Crew",
					AwayTeamOwners:    "Bob",
					AwayFinalStanding: 2,
				},
				{
					Week:              15,
					HomeTeamID:        validID(3),
					AwayTeamID:        validID(4),
					HomeScore:         140,
					AwayScore:         120,
					IsPlayoff:         true,
					MatchupType:       "WINNERS_BRACKET",
					HomeTeamName:      "Third Place",
					HomeTeamOwners:    "Carol",
					HomeFinalStanding: 3,
					AwayTeamName:      "Fourth Place",
					AwayTeamOwners:    "Dave",
					AwayFinalStanding: 4,
				},
			},
		}},
		nil,
		nil,
		map[string]string{"alice": "Alice"},
		"",
	)

	got, err := svc.ListLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListLeagueSummaries returned error: %v", err)
	}
	if len(got.Leagues) != 1 {
		t.Fatalf("len(Leagues) = %d, want 1", len(got.Leagues))
	}
	league := got.Leagues[0]
	if league.Name != "ESPN 747376" {
		t.Fatalf("league.Name = %q, want ESPN 747376", league.Name)
	}
	if league.Champion != "Alpha Squad" || league.ChampionOwner != "Alice" || league.RunnerUp != "Beta Crew" || league.RunnerUpOwner != "Bob" {
		t.Fatalf("league finals = %#v, want champion Alpha Squad (Alice) runner-up Beta Crew (Bob)", league)
	}
}

func TestListCanonicalLeagueSummariesFiltersSleeperCanonicalLeagueID(t *testing.T) {
	svc := New(
		espnStub{leagues: []db.League{
			{ID: 11, LeagueId: 1001, Year: 2021, TeamCount: 10},
		}},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, SleeperLeagueID: "main-sleeper", CanonicalLeagueID: "main-sleeper", Season: 2022, Name: "Main League", TeamCount: 12},
			{LeagueID: 2002, SleeperLeagueID: "side-sleeper", CanonicalLeagueID: "", Season: 2022, Name: "Other League", TeamCount: 10},
		}},
		nil,
		nil,
		"main-sleeper",
	)

	got, err := svc.ListCanonicalLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCanonicalLeagueSummaries returned error: %v", err)
	}

	if len(got.Leagues) != 2 {
		t.Fatalf("len(Leagues) = %d, want ESPN plus one main Sleeper league", len(got.Leagues))
	}
	if got.Leagues[0].Provider != ProviderESPN {
		t.Fatalf("first league = %#v, want ESPN league included", got.Leagues[0])
	}
	if got.Leagues[1].Provider != ProviderSleeper || got.Leagues[1].Name != "Main League" {
		t.Fatalf("second league = %#v, want main Sleeper league only", got.Leagues[1])
	}
}

func TestListLeagueSummariesStillShowsAllSleeperLeagues(t *testing.T) {
	svc := New(
		espnStub{},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, SleeperLeagueID: "main-sleeper", CanonicalLeagueID: "main-sleeper", Season: 2022, Name: "Main League", TeamCount: 12},
			{LeagueID: 2002, SleeperLeagueID: "side-sleeper", CanonicalLeagueID: "", Season: 2022, Name: "Other League", TeamCount: 10},
		}},
		nil,
		nil,
		"main-sleeper",
	)

	got, err := svc.ListLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListLeagueSummaries returned error: %v", err)
	}

	if len(got.Leagues) != 2 {
		t.Fatalf("len(Leagues) = %d, want unfiltered league list", len(got.Leagues))
	}
}

func TestListCanonicalLeagueSummariesIncludesAnyCanonicalSleeperLeagueWithoutConfiguredSeed(t *testing.T) {
	svc := New(
		espnStub{},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, SleeperLeagueID: "main-sleeper", CanonicalLeagueID: "main-sleeper", Season: 2022, Name: "Main League", TeamCount: 12},
			{LeagueID: 2002, SleeperLeagueID: "side-sleeper", CanonicalLeagueID: "", Season: 2022, Name: "Other League", TeamCount: 10},
		}},
		nil,
		nil,
		"",
	)

	got, err := svc.ListCanonicalLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCanonicalLeagueSummaries returned error: %v", err)
	}

	if len(got.Leagues) != 1 {
		t.Fatalf("len(Leagues) = %d, want one canonical Sleeper league", len(got.Leagues))
	}
	if got.Leagues[0].Name != "Main League" {
		t.Fatalf("league = %#v, want main league", got.Leagues[0])
	}
}

func TestListSeasonResultsUsesCanonicalLeagueSummaries(t *testing.T) {
	svc := New(
		espnStub{leagues: []db.League{
			{ID: 11, LeagueId: 1001, Year: 2021, TeamCount: 10},
		}},
		espnMatchupStub{matchups: map[int32][]db.GetMatchupsByLeagueIdRow{
			11: {
				{
					Week:              15,
					HomeTeamID:        validID(1),
					AwayTeamID:        validID(2),
					HomeScore:         120,
					AwayScore:         100,
					IsPlayoff:         true,
					MatchupType:       "WINNERS_BRACKET",
					HomeTeamName:      "ESPN Champ",
					HomeTeamOwners:    "Alice",
					HomeFinalStanding: 1,
					AwayTeamName:      "ESPN Runner",
					AwayTeamOwners:    "Bob",
					AwayFinalStanding: 2,
				},
			},
		}},
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, SleeperLeagueID: "main-sleeper", CanonicalLeagueID: "main-sleeper", Season: 2022, Name: "Main League", TeamCount: 12, ChampionTeamName: "Sleeper Champ", RunnerUpTeamName: "Sleeper Runner"},
			{LeagueID: 2002, SleeperLeagueID: "side-sleeper", CanonicalLeagueID: "", Season: 2022, Name: "Other League", TeamCount: 10, ChampionTeamName: "Side Champ"},
		}},
		nil,
		map[string]string{"alice": "Alice"},
		"main-sleeper",
	)

	got, err := svc.ListSeasonResults(context.Background())
	if err != nil {
		t.Fatalf("ListSeasonResults returned error: %v", err)
	}

	if len(got.Seasons) != 2 {
		t.Fatalf("len(Seasons) = %d, want ESPN plus canonical Sleeper season", len(got.Seasons))
	}
	if got.Seasons[0].Season != 2021 || got.Seasons[0].Champion != "ESPN Champ" {
		t.Fatalf("season[0] = %#v, want ESPN 2021 result", got.Seasons[0])
	}
	if got.Seasons[1].Season != 2022 || got.Seasons[1].Champion != "Sleeper Champ" {
		t.Fatalf("season[1] = %#v, want Sleeper 2022 result", got.Seasons[1])
	}
}

func TestListCanonicalLeagueSummariesPrefersSleeperForOverlappingSeason(t *testing.T) {
	svc := New(
		espnStub{leagues: []db.League{
			{ID: 11, LeagueId: 1001, Year: 2021},
			{ID: 12, LeagueId: 1002, Year: 2022},
		}},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, CanonicalLeagueID: "main", Season: 2022, Name: "Canonical Sleeper"},
		}},
		nil,
		nil,
		"main",
	)

	got, err := svc.ListCanonicalLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCanonicalLeagueSummaries returned error: %v", err)
	}
	if len(got.Leagues) != 2 {
		t.Fatalf("len(Leagues) = %d, want one league per season", len(got.Leagues))
	}
	if got.Leagues[0].Provider != ProviderESPN || got.Leagues[1].Provider != ProviderSleeper {
		t.Fatalf("Leagues = %#v, want ESPN 2021 then Sleeper 2022", got.Leagues)
	}

	all, err := svc.ListLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListLeagueSummaries returned error: %v", err)
	}
	if len(all.Leagues) != 3 {
		t.Fatalf("len(all Leagues) = %d, want overlapping ESPN retained for diagnostics", len(all.Leagues))
	}
}

func TestListCanonicalLeagueSummariesRejectsMultipleCandidatesForSeason(t *testing.T) {
	svc := New(
		espnStub{},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, CanonicalLeagueID: "main", Season: 2022},
			{LeagueID: 2002, CanonicalLeagueID: "main", Season: 2022},
		}},
		nil,
		nil,
		"main",
	)

	if _, err := svc.ListCanonicalLeagueSummaries(context.Background()); err == nil {
		t.Fatal("ListCanonicalLeagueSummaries returned nil error, want duplicate-season ambiguity")
	}
}

func TestListCanonicalLeagueSummariesRejectsMultipleUnconfiguredLineages(t *testing.T) {
	svc := New(
		espnStub{},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, CanonicalLeagueID: "first", Season: 2022},
			{LeagueID: 2002, CanonicalLeagueID: "second", Season: 2023},
		}},
		nil,
		nil,
		"",
	)

	if _, err := svc.ListCanonicalLeagueSummaries(context.Background()); err == nil {
		t.Fatal("ListCanonicalLeagueSummaries returned nil error, want multiple-lineage ambiguity")
	}
}

func TestSleeperFinalistsPreferOwnerIDAliasAndApplyAliasOnce(t *testing.T) {
	svc := New(
		espnStub{},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 2001, CanonicalLeagueID: "main", Season: 2022},
		}},
		sleeperTeamsStub{teams: []sleeperdb.Team{
			{FinalStanding: 1, OwnerID: "owner-1", DisplayName: sql.NullString{String: "Display One", Valid: true}},
			{FinalStanding: 2, OwnerID: "owner-2", Username: sql.NullString{String: "runner", Valid: true}},
		}},
		map[string]string{
			"owner-1":       "Canonical One",
			"Canonical One": "Should Not Be Applied",
			"runner":        "Canonical Runner",
		},
		"main",
	)

	got, err := svc.ListCanonicalLeagueSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListCanonicalLeagueSummaries returned error: %v", err)
	}
	if len(got.Leagues) != 1 {
		t.Fatalf("len(Leagues) = %d, want 1", len(got.Leagues))
	}
	if got.Leagues[0].ChampionOwner != "Canonical One" || got.Leagues[0].RunnerUpOwner != "Canonical Runner" {
		t.Fatalf("finalist owners = %#v, want owner-ID alias then username alias", got.Leagues[0])
	}
}

type espnStub struct {
	leagues []db.League
	err     error
}

func (s espnStub) GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.leagues, nil
}

type espnMatchupStub struct {
	matchups map[int32][]db.GetMatchupsByLeagueIdRow
	err      error
}

func (s espnMatchupStub) GetMatchupsByLeagueId(_ context.Context, leagueID int32) ([]db.GetMatchupsByLeagueIdRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.matchups[leagueID], nil
}

type sleeperStub struct {
	reports []sleeperdb.ListLeagueReportsRow
	err     error
}

func (s sleeperStub) ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.reports, nil
}

func (s sleeperStub) ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error) {
	return nil, nil
}

type sleeperTeamsStub struct {
	teams []sleeperdb.Team
	err   error
}

func (s sleeperTeamsStub) ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error) {
	return s.teams, s.err
}

func validID(id int32) sql.NullInt32 {
	return sql.NullInt32{Int32: id, Valid: true}
}

func TestListSeasonResultsPopulatesLeagueID(t *testing.T) {
	svc := New(
		espnStub{leagues: []db.League{
			{ID: 7, LeagueId: 747376, Year: 2021, TeamCount: 10},
		}},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 42, SleeperLeagueID: "main-2024", CanonicalLeagueID: "main-2024", Season: 2024, Name: "Main League", TeamCount: 10},
		}},
		nil,
		nil,
		"main-2024",
	)

	res, err := svc.ListSeasonResults(context.Background())
	if err != nil {
		t.Fatalf("ListSeasonResults: %v", err)
	}
	if len(res.Seasons) != 2 {
		t.Fatalf("len(Seasons) = %d; want 2", len(res.Seasons))
	}
	if res.Seasons[0].Provider != ProviderESPN || res.Seasons[0].LeagueID != 7 {
		t.Fatalf("espn season = %+v; want LeagueID=7", res.Seasons[0])
	}
	if res.Seasons[1].Provider != ProviderSleeper || res.Seasons[1].LeagueID != 42 {
		t.Fatalf("sleeper season = %+v; want LeagueID=42", res.Seasons[1])
	}
}

type countingESPNStub struct {
	leagues []db.League
	calls   atomic.Int32
	err     error
}

func (s *countingESPNStub) GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error) {
	s.calls.Add(1)
	if s.err != nil {
		return nil, s.err
	}
	return s.leagues, nil
}

type countingSleeperStub struct {
	reports []sleeperdb.ListLeagueReportsRow
	calls   atomic.Int32
	err     error
}

func (s *countingSleeperStub) ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	s.calls.Add(1)
	if s.err != nil {
		return nil, s.err
	}
	return s.reports, nil
}

func (s *countingSleeperStub) ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error) {
	return nil, nil
}

func TestArchiveCacheHitExpiryInvalidateAndCloneIsolation(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	espn := &countingESPNStub{leagues: []db.League{{ID: 1, LeagueId: 747376, Year: 2021, TeamCount: 10}}}
	sleeper := &countingSleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
		{LeagueID: 2, SleeperLeagueID: "main-2024", CanonicalLeagueID: "main-2024", Season: 2024, Name: "Main", TeamCount: 10},
		{LeagueID: 3, SleeperLeagueID: "side-2024", Season: 2024, Name: "Side", TeamCount: 8},
	}}
	svc := New(espn, nil, sleeper, nil, nil, "main-2024")
	svc.now = func() time.Time { return now }
	svc.SetCacheTTL(5 * time.Minute)

	got1, err := svc.ListCanonicalLeagueSummaries(context.Background())
	if err != nil || len(got1.Leagues) != 2 {
		t.Fatalf("call 1 = (%+v, %v); want 2 canonical leagues", got1, err)
	}
	// Mutating caller slice must NOT corrupt cache.
	got1.Leagues[0].Name = "MUTATED"

	now = now.Add(4 * time.Minute)
	got2, err := svc.ListCanonicalLeagueSummaries(context.Background())
	if err != nil || got2.Leagues[0].Name == "MUTATED" || espn.calls.Load() != 1 {
		t.Fatalf("call 2 = (%+v, %v, calls=%d); want clean cached hit", got2, err, espn.calls.Load())
	}

	// Separate slot for full (non-canonical) summaries.
	full, err := svc.ListLeagueSummaries(context.Background())
	if err != nil || len(full.Leagues) != 3 || espn.calls.Load() != 2 {
		t.Fatalf("full = (len=%d, err=%v, calls=%d); want 3 leagues and separate cache slot", len(full.Leagues), err, espn.calls.Load())
	}

	now = now.Add(2 * time.Minute)
	if _, err := svc.ListCanonicalLeagueSummaries(context.Background()); err != nil || espn.calls.Load() != 3 {
		t.Fatalf("expected TTL expiry reload; err=%v calls=%d", err, espn.calls.Load())
	}

	svc.InvalidateCache()
	if _, err := svc.ListCanonicalLeagueSummaries(context.Background()); err != nil || espn.calls.Load() != 4 {
		t.Fatalf("expected invalidation reload; err=%v calls=%d", err, espn.calls.Load())
	}
}

func TestArchiveCacheSkipsErrorsAndTransientSleeperOutage(t *testing.T) {
	t.Run("transient sleeper error not cached", func(t *testing.T) {
		espn := &countingESPNStub{leagues: []db.League{{ID: 1, LeagueId: 747376, Year: 2021, TeamCount: 10}}}
		sleeper := &countingSleeperStub{err: errors.New("sleeper down")}
		svc := New(espn, nil, sleeper, nil, nil, "")
		svc.SetCacheTTL(5 * time.Minute)

		got1, err := svc.ListCanonicalLeagueSummaries(context.Background())
		if err != nil || got1.SleeperAvailable {
			t.Fatalf("call 1 = (%+v, %v); want degraded non-cached result", got1, err)
		}
		sleeper.err = nil
		sleeper.reports = []sleeperdb.ListLeagueReportsRow{{LeagueID: 2, CanonicalLeagueID: "main", Season: 2024, Name: "Main"}}

		got2, err := svc.ListCanonicalLeagueSummaries(context.Background())
		if err != nil || !got2.SleeperAvailable || sleeper.calls.Load() != 2 {
			t.Fatalf("call 2 = (%+v, %v, calls=%d); want fresh retry after outage", got2, err, sleeper.calls.Load())
		}
	})

	t.Run("logs sleeper list error when logger configured", func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, nil))
		espn := &countingESPNStub{leagues: []db.League{{ID: 1, LeagueId: 747376, Year: 2021, TeamCount: 10}}}
		sleeper := &countingSleeperStub{err: errors.New("column r.points does not exist")}
		svc := New(espn, nil, sleeper, nil, nil, "")
		svc.SetLogger(logger)

		got, err := svc.ListCanonicalLeagueSummaries(context.Background())
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if got.SleeperAvailable || got.SleeperMessage != "Sleeper archive database is temporarily unavailable" {
			t.Fatalf("got = %+v, want unavailable fallback", got)
		}
		logText := buf.String()
		if !strings.Contains(logText, "sleeper archive league reports unavailable") || !strings.Contains(logText, "column r.points does not exist") {
			t.Fatalf("expected underlying error logged, got %q", logText)
		}
	})

	t.Run("intentional nil sleeper IS cached", func(t *testing.T) {
		espn := &countingESPNStub{leagues: []db.League{{ID: 1, LeagueId: 747376, Year: 2021, TeamCount: 10}}}
		svc := New(espn, nil, nil, nil, nil, "")
		svc.SetCacheTTL(5 * time.Minute)

		if _, err := svc.ListCanonicalLeagueSummaries(context.Background()); err != nil {
			t.Fatalf("call 1 err: %v", err)
		}
		if _, err := svc.ListCanonicalLeagueSummaries(context.Background()); err != nil {
			t.Fatalf("call 2 err: %v", err)
		}
		if espn.calls.Load() != 1 {
			t.Fatalf("calls = %d; want 1 cached hit for ESPN-only setup", espn.calls.Load())
		}
	})

	t.Run("single-flight isolates cancelled caller", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		espn := &blockingESPNStub{started: started, release: release}
		svc := New(espn, nil, nil, nil, nil, "")
		svc.SetCacheTTL(5 * time.Minute)

		ctxCancel, cancel := context.WithCancel(context.Background())
		cancelErrCh := make(chan error, 1)
		go func() {
			_, err := svc.ListCanonicalLeagueSummaries(ctxCancel)
			cancelErrCh <- err
		}()
		<-started

		var wg sync.WaitGroup
		peerErrs := make(chan error, 4)
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := svc.ListCanonicalLeagueSummaries(context.Background())
				if err != nil {
					peerErrs <- err
					return
				}
				if len(res.Leagues) != 1 {
					peerErrs <- errors.New("expected 1 league")
				}
			}()
		}
		cancel()
		if err := <-cancelErrCh; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled caller err = %v; want context.Canceled", err)
		}
		close(release)
		wg.Wait()
		close(peerErrs)
		for err := range peerErrs {
			t.Fatalf("peer error: %v", err)
		}
		if espn.calls.Load() != 1 {
			t.Fatalf("calls = %d; want 1 coalesced flight", espn.calls.Load())
		}
	})
}

type blockingESPNStub struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (s *blockingESPNStub) GetLeaguesAsc(ctx context.Context, _ db.GetLeaguesAscParams) ([]db.League, error) {
	if s.calls.Add(1) == 1 {
		close(s.started)
	}
	select {
	case <-s.release:
		return []db.League{{ID: 1, LeagueId: 747376, Year: 2021, TeamCount: 10}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type espnTeamsStub struct {
	teams map[int32][]db.GetTeamsByLeagueYearRow
	err   error
}

func (s espnTeamsStub) GetTeamsByLeagueYear(_ context.Context, leagueID int32) ([]db.GetTeamsByLeagueYearRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.teams[leagueID], nil
}

type sleeperMatchupsStub struct {
	matchups map[int64][]sleeperdb.Matchup
	err      error
}

func (s sleeperMatchupsStub) ListMatchupsByLeague(_ context.Context, leagueID int64) ([]sleeperdb.Matchup, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.matchups[leagueID], nil
}

type sleeperBracketsStub struct {
	brackets map[int64][]sleeperdb.PlayoffBracketMatchup
	err      error
}

func (s sleeperBracketsStub) ListPlayoffBracketMatchupsByLeague(_ context.Context, leagueID int64) ([]sleeperdb.PlayoffBracketMatchup, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.brackets[leagueID], nil
}

func TestSetBoxScoreSourcesEnrichesESPNAndSleeper(t *testing.T) {
	svc := New(
		espnStub{leagues: []db.League{
			{ID: 1, LeagueId: 747376, Year: 2020, TeamCount: 4},
			{ID: 2, LeagueId: 747376, Year: 2021, TeamCount: 4},
		}},
		espnMatchupStub{matchups: map[int32][]db.GetMatchupsByLeagueIdRow{
			1: {{
				Week: 16, HomeTeamID: validID(1), AwayTeamID: validID(2),
				HomeScore: 148.5, AwayScore: 131.0, IsPlayoff: true, MatchupType: "WINNERS_BRACKET",
				HomeTeamName: "Co-Owners", HomeTeamOwners: "Alex, Drew", HomeFinalStanding: 1,
				AwayTeamName: "Blair Blitz", AwayTeamOwners: "Blair", AwayFinalStanding: 2,
			}},
			2: {{
				Week: 16, HomeTeamID: validID(5), AwayTeamID: validID(6),
				HomeScore: 120.0, AwayScore: 120.0, IsPlayoff: true, MatchupType: "WINNERS_BRACKET",
				HomeTeamName: "Tied Champ", HomeTeamOwners: "alex", HomeFinalStanding: 1,
				AwayTeamName: "Tied Runner", AwayTeamOwners: "Blair", AwayFinalStanding: 2,
			}},
		}},
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 3, SleeperLeagueID: "main-2025", CanonicalLeagueID: "main-2025", Season: 2025, Name: "Main", TeamCount: 4, ChampionTeamName: "Sleeper Champ", RunnerUpTeamName: "Sleeper Runner"},
		}},
		sleeperTeamsStub{teams: []sleeperdb.Team{
			{RosterID: 1, OwnerID: "1001", DisplayName: sql.NullString{String: "AlexC", Valid: true}, TeamName: "Sleeper Champ", Wins: 11, Losses: 3, PointsFor: "1710.10", FinalStanding: 1},
			{RosterID: 2, OwnerID: "1002", DisplayName: sql.NullString{String: "BlairD", Valid: true}, TeamName: "Sleeper Runner", Wins: 10, Losses: 4, PointsFor: "1650.25", FinalStanding: 2},
			{RosterID: 3, OwnerID: "1003", DisplayName: sql.NullString{String: "GrayI", Valid: true}, TeamName: "Gray Ghosts", Wins: 2, Losses: 12, PointsFor: "1210.00", FinalStanding: 4},
		}},
		map[string]string{"alex": "Alex Carter"},
		"main-2025",
	)
	svc.SetBoxScoreSources(
		espnTeamsStub{teams: map[int32][]db.GetTeamsByLeagueYearRow{
			1: {
				{ID: 1, TeamName: "Co-Owners", Owners: "Alex, Drew", Wins: 10, Losses: 3, PointsFor: 1620, FinalStanding: 1},
				{ID: 2, TeamName: "Blair Blitz", Owners: "Blair", Wins: 8, Losses: 5, PointsFor: 1510, FinalStanding: 2},
				{ID: 3, TeamName: "Last Team", Owners: "casey", Wins: 3, Losses: 10, Ties: 1, PointsFor: 1280, FinalStanding: 4},
			},
			2: {
				{ID: 5, TeamName: "Tied Champ", Owners: "alex", Wins: 9, Losses: 4, PointsFor: 1500, FinalStanding: 1},
				{ID: 6, TeamName: "Tied Runner", Owners: "Blair", Wins: 9, Losses: 4, PointsFor: 1490, FinalStanding: 2},
			},
		}},
		sleeperMatchupsStub{matchups: map[int64][]sleeperdb.Matchup{
			3: {
				{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: validID(2), Points: "150.00", CustomPoints: sql.NullString{String: "158.14", Valid: true}, IsPlayoff: true},
				{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: validID(1), Points: "154.62", IsPlayoff: true},
			},
		}},
		sleeperBracketsStub{brackets: map[int64][]sleeperdb.PlayoffBracketMatchup{
			3: {{
				BracketType: "WINNERS_BRACKET", Placement: validID(1),
				Slot1RosterID: validID(1), Slot2RosterID: validID(2),
				WinnerRosterID: validID(1), LoserRosterID: validID(2),
			}},
		}},
	)

	res, err := svc.ListSeasonResults(context.Background())
	if err != nil {
		t.Fatalf("ListSeasonResults: %v", err)
	}
	if len(res.Seasons) != 3 {
		t.Fatalf("len(Seasons) = %d; want 3", len(res.Seasons))
	}

	s2020 := res.Seasons[0]
	if !s2020.HasChampionshipScore || s2020.FinalWeek != 16 || s2020.ChampionScore != "148.50" || s2020.RunnerUpScore != "131.00" || s2020.Margin != "17.50" {
		t.Fatalf("2020 box score = %+v", s2020)
	}
	if !s2020.HasChampionRecord || s2020.ChampionPointsFor != "1,620" || s2020.RunnerUpPointsFor != "1,510" {
		t.Fatalf("2020 records = %+v", s2020)
	}
	if !s2020.HasLastPlace || s2020.LastPlaceTeam != "Last Team" || s2020.LastPlaceOwner != "casey" || s2020.LastPlaceTies != 1 {
		t.Fatalf("2020 last place = %+v", s2020)
	}

	s2021 := res.Seasons[1]
	if !s2021.HasChampionshipScore || s2021.ChampionScore != "120.00" || s2021.RunnerUpScore != "120.00" || s2021.Margin != "" {
		t.Fatalf("2021 tiebreaker box score = %+v", s2021)
	}
	if s2021.ChampionOwner != "Alex Carter" || s2021.HasLastPlace {
		t.Fatalf("2021 unexpected owner/last place = %+v", s2021)
	}

	s2025 := res.Seasons[2]
	if !s2025.HasChampionshipScore || s2025.FinalWeek != 17 || s2025.ChampionScore != "158.14" || s2025.RunnerUpScore != "154.62" || s2025.Margin != "3.52" {
		t.Fatalf("2025 sleeper box score = %+v", s2025)
	}
	if s2025.ChampionPointsFor != "1,710.1" || s2025.RunnerUpPointsFor != "1,650.25" {
		t.Fatalf("2025 sleeper points for = %q / %q", s2025.ChampionPointsFor, s2025.RunnerUpPointsFor)
	}
	if !s2025.HasLastPlace || s2025.LastPlaceTeam != "Gray Ghosts" || s2025.LastPlaceOwner != "GrayI" {
		t.Fatalf("2025 sleeper last place = %+v", s2025)
	}
}

func TestSetBoxScoreSourcesHandlesNilAndMatchupErrorsGracefully(t *testing.T) {
	svc := New(
		espnStub{},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{LeagueID: 3, CanonicalLeagueID: "main", Season: 2025, ChampionTeamName: "Champ", RunnerUpTeamName: "Runner"},
		}},
		sleeperTeamsStub{teams: []sleeperdb.Team{
			{RosterID: 1, OwnerID: "1001", TeamName: "Champ", FinalStanding: 1, PointsFor: "1500.00"},
			{RosterID: 2, OwnerID: "1002", TeamName: "Runner", FinalStanding: 2, PointsFor: "1400.00"},
		}},
		nil,
		"main",
	)
	svc.SetBoxScoreSources(
		nil,
		sleeperMatchupsStub{err: errors.New("matchups unavailable")},
		sleeperBracketsStub{err: errors.New("brackets unavailable")},
	)

	res, err := svc.ListSeasonResults(context.Background())
	if err != nil {
		t.Fatalf("ListSeasonResults: %v", err)
	}
	if len(res.Seasons) != 1 {
		t.Fatalf("len(Seasons) = %d; want 1", len(res.Seasons))
	}
	if res.Seasons[0].HasChampionshipScore {
		t.Fatalf("expected HasChampionshipScore=false on matchup error")
	}
	if !res.Seasons[0].HasChampionRecord || res.Seasons[0].ChampionPointsFor != "1,500" {
		t.Fatalf("expected team standings fallback intact, got %+v", res.Seasons[0])
	}
}

func TestNormalizeOwnerSplitsAndResolvesCoOwners(t *testing.T) {
	svc := New(nil, nil, nil, nil, map[string]string{
		"alex": "Alex Carter",
		"nate": "Nathanael Geraci",
	}, "")
	if got := svc.normalizeOwner("alex, Drew, alex"); got != "Alex Carter, Drew" {
		t.Fatalf("normalizeOwner = %q; want %q", got, "Alex Carter, Drew")
	}
	if got := svc.normalizeOwner("Robert Litts, nate"); got != "Robert Litts, Nathanael Geraci" {
		t.Fatalf("normalizeOwner = %q; want %q", got, "Robert Litts, Nathanael Geraci")
	}
}

func TestResolveSleeperWeekProgressAndInProgressSuppression(t *testing.T) {
	inProg, lastDone, cur, total := resolveSleeperWeekProgress(
		"in_season",
		[]byte(`{"playoff_week_start":15,"playoff_teams":6,"leg":17,"last_scored_leg":16}`),
		3,
		17,
	)
	if !inProg || lastDone != 16 || cur != 17 || total != 17 {
		t.Fatalf("week 17 live = (%t,%d,%d,%d); want (true,16,17,17)", inProg, lastDone, cur, total)
	}

	inProg, lastDone, cur, total = resolveSleeperWeekProgress(
		"in_season",
		[]byte(`{"playoff_week_start":15,"playoff_teams":6,"leg":15,"last_scored_leg":14}`),
		3,
		15,
	)
	if !inProg || lastDone != 14 || cur != 15 || total != 17 {
		t.Fatalf("week 15 live = (%t,%d,%d,%d); want (true,14,15,17)", inProg, lastDone, cur, total)
	}

	inProg, lastDone, cur, total = resolveSleeperWeekProgress(
		"pre_draft",
		[]byte(`{"playoff_week_start":15,"playoff_teams":6}`),
		0,
		0,
	)
	if !inProg || lastDone != 0 || cur != 0 || total != 17 {
		t.Fatalf("pre_draft = (%t,%d,%d,%d); want (true,0,0,17)", inProg, lastDone, cur, total)
	}

	inProg, lastDone, cur, total = resolveSleeperWeekProgress(
		"in_season",
		[]byte(`{"playoff_week_start":15,"leg":17,"last_scored_leg":17}`),
		3,
		17,
	)
	if !inProg || lastDone != 17 || cur != 0 || total != 17 {
		t.Fatalf("awaiting finalization = (%t,%d,%d,%d); want (true,17,0,17)", inProg, lastDone, cur, total)
	}

	// Ensure ListSeasonResults never leaks stale champion/runner-up/last-place for in_season.
	svc := New(
		espnStub{},
		nil,
		sleeperStub{reports: []sleeperdb.ListLeagueReportsRow{
			{
				LeagueID:             4,
				SleeperLeagueID:      "main-2026",
				CanonicalLeagueID:    "main-2025",
				Season:               2026,
				Name:                 "Dem Boys 2026",
				Status:               "in_season",
				LeagueSettings:       []byte(`{"playoff_week_start":15,"playoff_teams":6,"leg":17,"last_scored_leg":16}`),
				MatchupMaxWeek:       17,
				WinnersBracketRounds: 3,
				ChampionTeamName:     "Stale Seed One",
				RunnerUpTeamName:     "Stale Seed Two",
			},
		}},
		sleeperTeamsStub{teams: []sleeperdb.Team{
			{RosterID: 1, OwnerID: "u1", TeamName: "Stale Seed One", FinalStanding: 1, PointsFor: "1800.00"},
			{RosterID: 2, OwnerID: "u2", TeamName: "Stale Seed Two", FinalStanding: 2, PointsFor: "1700.00"},
			{RosterID: 3, OwnerID: "u3", TeamName: "Last Place Team", FinalStanding: 3, PointsFor: "1200.00"},
		}},
		nil,
		"main-2025",
	)
	res, err := svc.ListSeasonResults(context.Background())
	if err != nil {
		t.Fatalf("ListSeasonResults: %v", err)
	}
	if len(res.Seasons) != 1 {
		t.Fatalf("len(Seasons) = %d; want 1", len(res.Seasons))
	}
	s := res.Seasons[0]
	if !s.InProgress || s.LastCompletedWeek != 16 || s.CurrentWeek != 17 || s.TotalWeeks != 17 {
		t.Fatalf("unexpected progress fields: %+v", s)
	}
	if s.Champion != "" || s.ChampionOwner != "" || s.RunnerUp != "" || s.RunnerUpOwner != "" || s.HasLastPlace {
		t.Fatalf("in-progress season leaked final results: %+v", s)
	}
}
