package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/playersview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

func TestBuildPlayersIndexMergesAndAppliesAliases(t *testing.T) {
	idx, err := buildPlayersIndex(
		context.Background(),
		teamsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderESPN, ID: 1, Season: 2021, Name: "ESPN 2021"},
					{Provider: archive.ProviderSleeper, ID: 2, Season: 2025, Name: "Dem boys"},
				},
				SleeperAvailable: true,
			},
		},
		playersESPNStub{
			drafts: []db.ListAllDraftHistoryRow{
				{LeagueID: 1, Year: 2021, TeamID: 10, TeamName: "ESPN Team", Owners: "Robert Litts", PlayerEspnID: 4362628, PlayerName: "Ja'Marr Chase", OverallPick: 5, RoundNum: 1, RoundPick: 5},
			},
			rosters: []db.ListAllRosterHistoryRow{
				{LeagueID: 1, Year: 2021, TeamID: 10, TeamName: "ESPN Team", Owners: "Robert Litts", PlayerEspnID: 4362628, PlayerName: "Ja'Marr Chase", RosterSlot: sqlNullString("WR")},
			},
		},
		playersSleeperStub{
			drafts: []sleeperdb.ListDraftHistoryByLeagueRow{
				{LeagueID: 2, OverallPick: 3, RoundNum: 1, RoundPick: 3, RosterID: 1, TeamName: "Sleeper Team", OwnerID: "739616231954489344", DisplayName: sqlNullString("RobertLitts"), EspnID: sqlNullString("4362628"), PlayerName: "jamarrchase", FirstName: sqlNullString("Ja'Marr"), LastName: sqlNullString("Chase"), Position: sqlNullString("WR"), NflTeam: sqlNullString("CIN")},
			},
			teams: []sleeperdb.Team{
				{RosterID: 1, OwnerID: "739616231954489344", DisplayName: sqlNullString("RobertLitts"), TeamName: "Sleeper Team"},
			},
			rosters: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
				{LeagueID: 2, Week: 0, RosterID: 1, RosterSlot: "starter", EspnID: sqlNullString("4362628"), PlayerName: "jamarrchase", FirstName: sqlNullString("Ja'Marr"), LastName: sqlNullString("Chase"), Position: sqlNullString("WR")},
			},
			positions: []sleeperdb.PlayerPositionByESPNID{
				{ESPNID: "4362628", Position: sqlNullString("WR")},
			},
		},
		map[string]string{"739616231954489344": "Robert Litts"},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(idx.Players) != 1 {
		t.Fatalf("unexpected players: %+v", idx.Players)
	}
	page := idx.Search(playersview.FilterOptions{Query: "chase", SelectedKey: "espn:4362628"})
	if page.SelectedPlayer == nil || page.SelectedPlayer.TimesDrafted != 2 || page.SelectedPlayer.MostFrequentOwner != "Robert Litts" {
		t.Fatalf("unexpected selected player: %+v", page.SelectedPlayer)
	}
}

func TestPlayersIndexCacheCachesAndSkipsWarnings(t *testing.T) {
	cache := newPlayersIndexCache(5 * time.Minute)
	var calls int32

	_, err := cache.GetOrLoad(context.Background(), func(context.Context) (playersview.Index, error) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			return playersview.Index{TotalDraftPicks: 1, Warnings: []string{"partial"}}, nil
		}
		return playersview.Index{TotalDraftPicks: 2}, nil
	})
	if err != nil {
		t.Fatalf("call 1 error: %v", err)
	}
	got2, err := cache.GetOrLoad(context.Background(), func(context.Context) (playersview.Index, error) {
		atomic.AddInt32(&calls, 1)
		return playersview.Index{TotalDraftPicks: 2}, nil
	})
	if err != nil || got2.TotalDraftPicks != 2 || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expected warning response not cached; got %+v calls=%d", got2, calls)
	}
	got3, err := cache.GetOrLoad(context.Background(), func(context.Context) (playersview.Index, error) {
		atomic.AddInt32(&calls, 1)
		return playersview.Index{TotalDraftPicks: 3}, nil
	})
	if err != nil || got3.TotalDraftPicks != 2 || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expected cached response on call 3; got %+v calls=%d", got3, calls)
	}
}

func TestPlayersFragmentSetsHXReplaceURL(t *testing.T) {
	app := newUITestApp()
	app.playersCache = newPlayersIndexCache(5 * time.Minute)
	app.archive = archive.New(
		playersArchiveESPNStub{leagues: []db.League{{ID: 1, LeagueId: 747376, Year: 2021, TeamCount: 2}}},
		nil,
		nil,
		nil,
		nil,
		"",
	)
	req := httptest.NewRequest(http.MethodGet, "/app/fragments/players-results?q=chase&pos=WR&player=espn%3A4362628", nil)
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	app.routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("got status %d; want 200", rr.Code)
	}
	replaceURL := rr.Header().Get("HX-Replace-Url")
	if !strings.HasPrefix(replaceURL, "/app/players?") || !strings.Contains(replaceURL, "q=chase") || !strings.Contains(replaceURL, "pos=WR") {
		t.Fatalf("unexpected HX-Replace-Url: %q", replaceURL)
	}
	if strings.Contains(strings.ToLower(rr.Body.String()), "<!doctype html>") {
		t.Fatal("fragment response must not include <!doctype html>")
	}
}

func TestBuildPlayersIndexCreditsCoOwnersIndividually(t *testing.T) {
	idx, err := buildPlayersIndex(
		context.Background(),
		teamsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderESPN, ID: 1, Season: 2019, Name: "ESPN 2019"},
					{Provider: archive.ProviderESPN, ID: 2, Season: 2020, Name: "ESPN 2020"},
				},
			},
		},
		playersESPNStub{
			drafts: []db.ListAllDraftHistoryRow{
				{LeagueID: 1, Year: 2019, TeamID: 10, TeamName: "The Lord Is My Shepard", Owners: "Robert Litts, Nate Geraci", PlayerEspnID: 4362628, PlayerName: "Ja'Marr Chase", OverallPick: 5, RoundNum: 1, RoundPick: 5},
				{LeagueID: 2, Year: 2020, TeamID: 11, TeamName: "Nate Solo", Owners: "Nate Geraci", PlayerEspnID: 4362628, PlayerName: "Ja'Marr Chase", OverallPick: 4, RoundNum: 1, RoundPick: 4},
			},
		},
		nil,
		map[string]string{
			"Nate Geraci": "Nathanael Geraci",
		},
	)
	if err != nil {
		t.Fatalf("buildPlayersIndex: %v", err)
	}
	page := idx.Search(playersview.FilterOptions{Query: "Nathanael", SelectedKey: "espn:4362628"})
	if page.SelectedPlayer == nil {
		t.Fatalf("expected Nathanael search to match co-owned draft pick: %+v", page)
	}
	if page.SelectedPlayer.MostFrequentOwner != "Nathanael Geraci" || page.SelectedPlayer.MostFrequentOwnerCount != 2 {
		t.Fatalf("MostFrequentOwner = (%q, %d); want (Nathanael Geraci, 2)", page.SelectedPlayer.MostFrequentOwner, page.SelectedPlayer.MostFrequentOwnerCount)
	}
}

type playersArchiveESPNStub struct {
	leagues []db.League
}

func (s playersArchiveESPNStub) GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error) {
	return s.leagues, nil
}

type playersESPNStub struct {
	drafts  []db.ListAllDraftHistoryRow
	rosters []db.ListAllRosterHistoryRow
}

func (s playersESPNStub) ListAllDraftHistory(context.Context) ([]db.ListAllDraftHistoryRow, error) {
	return s.drafts, nil
}

func (s playersESPNStub) ListAllRosterHistory(context.Context) ([]db.ListAllRosterHistoryRow, error) {
	return s.rosters, nil
}

type playersSleeperStub struct {
	drafts    []sleeperdb.ListDraftHistoryByLeagueRow
	teams     []sleeperdb.Team
	rosters   []sleeperdb.ListRosterEntriesByLeagueAndWeekRow
	positions []sleeperdb.PlayerPositionByESPNID
}

func (s playersSleeperStub) ListDraftHistoryByLeague(context.Context, int64) ([]sleeperdb.ListDraftHistoryByLeagueRow, error) {
	return s.drafts, nil
}

func (s playersSleeperStub) ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error) {
	return s.teams, nil
}

func (s playersSleeperStub) ListRosterEntriesByLeagueAndWeek(context.Context, sleeperdb.ListRosterEntriesByLeagueAndWeekParams) ([]sleeperdb.ListRosterEntriesByLeagueAndWeekRow, error) {
	return s.rosters, nil
}

func (s playersSleeperStub) ListPlayerPositionsByESPNIDs(context.Context, []string) ([]sleeperdb.PlayerPositionByESPNID, error) {
	return s.positions, nil
}
