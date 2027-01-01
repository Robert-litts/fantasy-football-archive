package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

func TestBuildTeamsPageDataDefaultsToFirstArchiveLeague(t *testing.T) {
	page, err := buildTeamsPageData(
		context.Background(),
		teamsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderESPN, ID: 11, Season: 2021, Name: "ESPN 1001"},
					{Provider: archive.ProviderSleeper, ID: 2001, Season: 2022, Name: "Dynasty Ship"},
				},
			},
		},
		teamsESPNStub{
			rows: map[int32][]db.GetTeamsByLeagueYearRow{
				11: {
					{
						Owners:        "Alice",
						TeamAbbrv:     "AS",
						TeamName:      "Alpha Squad",
						Wins:          10,
						Losses:        3,
						Ties:          0,
						PointsFor:     1450,
						PointsAgainst: 1200,
						FinalStanding: 1,
					},
				},
			},
		},
		teamsSleeperStub{},
		"",
	)
	if err != nil {
		t.Fatalf("buildTeamsPageData returned error: %v", err)
	}

	if page.SelectedLeague.Provider != archive.ProviderESPN {
		t.Fatalf("selected league provider = %s, want espn", page.SelectedLeague.Provider)
	}
	if page.SelectedLeague.ID != 11 {
		t.Fatalf("selected league id = %d, want 11", page.SelectedLeague.ID)
	}
	if len(page.Teams) != 1 {
		t.Fatalf("len(Teams) = %d, want 1", len(page.Teams))
	}
	if got := page.Teams[0]; got.OwnerLabel != "Alice" || got.TeamLabel != "Alpha Squad (AS)" {
		t.Fatalf("normalized ESPN team = %#v, want owner Alice and label Alpha Squad (AS)", got)
	}
}

func TestBuildTeamsPageDataSelectsSleeperLeague(t *testing.T) {
	page, err := buildTeamsPageData(
		context.Background(),
		teamsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderESPN, ID: 11, Season: 2021, Name: "ESPN 1001"},
					{Provider: archive.ProviderSleeper, ID: 2001, Season: 2022, Name: "Dynasty Ship"},
				},
				SleeperAvailable: true,
			},
		},
		teamsESPNStub{},
		teamsSleeperStub{
			rows: map[int64][]sleeperdb.Team{
				2001: {
					{
						RosterID:      3,
						DisplayName:   sqlNullString("Taylor"),
						Username:      sqlNullString("tay"),
						OwnerID:       "owner-3",
						TeamName:      "Stack Attack",
						Wins:          11,
						Losses:        2,
						Ties:          0,
						PointsFor:     "1523.5",
						PointsAgainst: "1301.2",
						FinalStanding: 1,
					},
				},
			},
		},
		"sleeper:2001",
	)
	if err != nil {
		t.Fatalf("buildTeamsPageData returned error: %v", err)
	}

	if page.SelectedLeague.Provider != archive.ProviderSleeper {
		t.Fatalf("selected league provider = %s, want sleeper", page.SelectedLeague.Provider)
	}
	if len(page.Teams) != 1 {
		t.Fatalf("len(Teams) = %d, want 1", len(page.Teams))
	}
	if got := page.Teams[0]; got.OwnerLabel != "Taylor" || got.TeamLabel != "Stack Attack" || got.PointsFor != "1523.5" {
		t.Fatalf("normalized Sleeper team = %#v, want display name Taylor and stack attack label", got)
	}
}

func TestBuildTeamsPageDataHandlesSleeperUnavailableGracefully(t *testing.T) {
	page, err := buildTeamsPageData(
		context.Background(),
		teamsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderSleeper, ID: 2001, Season: 2022, Name: "Dynasty Ship"},
				},
				SleeperAvailable: true,
			},
		},
		teamsESPNStub{},
		teamsSleeperStub{err: errors.New("sleeper down")},
		"sleeper:2001",
	)
	if err != nil {
		t.Fatalf("buildTeamsPageData returned error: %v", err)
	}

	if page.SleeperMessage != "Sleeper team data is temporarily unavailable" {
		t.Fatalf("SleeperMessage = %q, want temporary-unavailable notice", page.SleeperMessage)
	}
	if len(page.Teams) != 0 {
		t.Fatalf("len(Teams) = %d, want 0", len(page.Teams))
	}
}

func TestNormalizeESPNTeamRow(t *testing.T) {
	got := normalizeESPNTeamRow(db.GetTeamsByLeagueYearRow{
		Owners:        "Casey",
		TeamAbbrv:     "CB",
		TeamName:      "Chaos Ballers",
		Wins:          9,
		Losses:        4,
		Ties:          0,
		PointsFor:     1388,
		PointsAgainst: 1290,
		FinalStanding: 2,
	})

	if got.OwnerLabel != "Casey" {
		t.Fatalf("OwnerLabel = %q, want Casey", got.OwnerLabel)
	}
	if got.TeamLabel != "Chaos Ballers (CB)" {
		t.Fatalf("TeamLabel = %q, want Chaos Ballers (CB)", got.TeamLabel)
	}
	if got.PointsFor != "1388" || got.PointsAgainst != "1290" {
		t.Fatalf("points = %#v, want stringified values", got)
	}
}

func TestNormalizeSleeperTeamRow(t *testing.T) {
	got := normalizeSleeperTeamRow(sleeperdb.Team{
		RosterID:      7,
		DisplayName:   sqlNullString("Jordan"),
		Username:      sqlNullString("jordan"),
		OwnerID:       "owner-7",
		TeamName:      "Sunday Funday",
		Wins:          12,
		Losses:        1,
		Ties:          0,
		PointsFor:     "1600.75",
		PointsAgainst: "1201.25",
		FinalStanding: 1,
	}, false)

	if got.OwnerLabel != "Jordan" {
		t.Fatalf("OwnerLabel = %q, want Jordan", got.OwnerLabel)
	}
	if got.TeamLabel != "Sunday Funday" {
		t.Fatalf("TeamLabel = %q, want Sunday Funday", got.TeamLabel)
	}

	inProg := normalizeSleeperTeamRow(sleeperdb.Team{
		RosterID:      7,
		DisplayName:   sqlNullString("Jordan"),
		TeamName:      "Sunday Funday",
		Standing:      3,
		FinalStanding: 1, // stale standing should be suppressed
	}, true)
	if !inProg.InProgress || inProg.Standing != 3 || inProg.FinalStanding != 0 {
		t.Fatalf("inProg = %+v; want InProgress=true Standing=3 FinalStanding=0", inProg)
	}
	if got.PointsFor != "1600.75" || got.PointsAgainst != "1201.25" {
		t.Fatalf("points = %#v, want original string values", got)
	}
}

func TestBuildTeamsPageDataUsesProviderAwareSelectionKey(t *testing.T) {
	page, err := buildTeamsPageData(
		context.Background(),
		teamsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderESPN, ID: 8, Season: 2018, Name: "ESPN 2018"},
					{Provider: archive.ProviderSleeper, ID: 8, Season: 2025, Name: "Sleeper 2025"},
				},
				SleeperAvailable: true,
			},
		},
		teamsESPNStub{
			rows: map[int32][]db.GetTeamsByLeagueYearRow{
				8: {
					{Owners: "ESPN Owner 1", TeamName: "ESPN Team 1", Wins: 8, FinalStanding: 1},
					{Owners: "ESPN Owner 2", TeamName: "ESPN Team 2", Wins: 7, FinalStanding: 2},
				},
			},
		},
		teamsSleeperStub{
			rows: map[int64][]sleeperdb.Team{
				8: {
					{DisplayName: sqlNullString("Sleeper 1"), TeamName: "Sleeper Team 1", Wins: 10, FinalStanding: 1},
					{DisplayName: sqlNullString("Sleeper 2"), TeamName: "Sleeper Team 2", Wins: 9, FinalStanding: 2},
					{DisplayName: sqlNullString("Sleeper 3"), TeamName: "Sleeper Team 3", Wins: 8, FinalStanding: 3},
				},
			},
		},
		"sleeper:8",
	)
	if err != nil {
		t.Fatalf("buildTeamsPageData returned error: %v", err)
	}

	if page.SelectedLeague.Provider != archive.ProviderSleeper || page.SelectedLeague.Season != 2025 {
		t.Fatalf("selected league = %#v, want Sleeper 2025", page.SelectedLeague)
	}
	if page.SelectedLeagueKey != "sleeper:8" {
		t.Fatalf("SelectedLeagueKey = %q, want sleeper:8", page.SelectedLeagueKey)
	}
	if len(page.Teams) != 3 {
		t.Fatalf("len(Teams) = %d, want 3 sleeper rows", len(page.Teams))
	}
	if page.Teams[0].OwnerLabel != "Sleeper 1" {
		t.Fatalf("first team = %#v, want sleeper team rows not ESPN rows", page.Teams[0])
	}
}

func TestBuildTeamRosterDataESPNAndSleeper(t *testing.T) {
	t.Run("ESPN buckets, slot order, Sleeper position enrichment, negative espnId", func(t *testing.T) {
		data, err := buildTeamRosterData(
			context.Background(),
			teamsArchiveStub{
				leagueList: archive.LeagueList{
					Leagues: []archive.LeagueSummary{{Provider: archive.ProviderESPN, ID: 1, Season: 2021, Name: "ESPN 2021"}},
				},
			},
			teamsESPNStub{
				rows: map[int32][]db.GetTeamsByLeagueYearRow{
					1: {{ID: 42, Owners: "Alice", TeamName: "Alpha", TeamAbbrv: "AL"}},
				},
			},
			teamsSleeperStub{},
			teamRosterESPNStub{
				rows: map[int32][]db.GetRosterByTeamIdRow{
					42: {
						{ID: 1, TeamID: 42, RosterSlot: sqlNullString("BE"), PlayerEspnID: 300, PlayerName: "Bench Guy"},
						{ID: 2, TeamID: 42, RosterSlot: sqlNullString("IR"), PlayerEspnID: 400, PlayerName: "Injured Guy"},
						{ID: 3, TeamID: 42, RosterSlot: sqlNullString("D/ST"), PlayerEspnID: -16014, PlayerName: "Rams D/ST"},
						{ID: 4, TeamID: 42, RosterSlot: sqlNullString("RB/WR/TE"), PlayerEspnID: 200, PlayerName: "Flex Guy"},
						{ID: 5, TeamID: 42, RosterSlot: sqlNullString("QB"), PlayerEspnID: 100, PlayerName: "Starter QB"},
					},
				},
			},
			nil,
			draftsSleeperPositionStub{
				rows: []sleeperdb.PlayerPositionByESPNID{
					{ESPNID: "200", Position: sqlNullString("WR")},
					{ESPNID: "300", Position: sqlNullString("RB")},
				},
			},
			"espn:1",
			42,
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(data.Starters) != 3 || len(data.Bench) != 1 || len(data.IR) != 1 {
			t.Fatalf("buckets = starters:%d bench:%d ir:%d; want 3/1/1", len(data.Starters), len(data.Bench), len(data.IR))
		}
		if data.Starters[0].Name != "Starter QB" || data.Starters[1].Name != "Flex Guy" || data.Starters[2].Name != "Rams D/ST" {
			t.Fatalf("unexpected starter order: %+v", data.Starters)
		}
		if data.Starters[1].Position != "WR" {
			t.Fatalf("expected Sleeper enrichment WR for Flex Guy, got %q", data.Starters[1].Position)
		}
		if data.Starters[2].Position != "D/ST" || data.Starters[2].ESPNID != "" {
			t.Fatalf("expected D/ST with empty ESPNID for negative espnId, got %+v", data.Starters[2])
		}
		if data.Bench[0].Position != "RB" {
			t.Fatalf("expected Bench Guy enriched to RB, got %q", data.Bench[0].Position)
		}
	})

	t.Run("Sleeper week 0 uses human readable names and separates bench/IR", func(t *testing.T) {
		data, err := buildTeamRosterData(
			context.Background(),
			teamsArchiveStub{
				leagueList: archive.LeagueList{
					Leagues: []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 3, Season: 2025, Name: "Dem boys"}},
				},
			},
			teamsESPNStub{},
			teamsSleeperStub{
				rows: map[int64][]sleeperdb.Team{
					3: {{RosterID: 7, DisplayName: sqlNullString("WLee"), TeamName: "Champions"}},
				},
			},
			nil,
			teamRosterSleeperStub{
				rows: []sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow{
					{RosterID: 7, IsStarter: true, RosterSlot: "starter", PlayerName: "drakemaye", FirstName: sqlNullString("Drake"), LastName: sqlNullString("Maye"), Position: sqlNullString("QB"), NflTeam: sqlNullString("NE"), EspnID: sqlNullString("4040715")},
					{RosterID: 7, IsStarter: false, RosterSlot: "bench", PlayerName: "chasebrown", FirstName: sqlNullString("Chase"), LastName: sqlNullString("Brown"), Position: sqlNullString("RB"), NflTeam: sqlNullString("CIN"), EspnID: sqlNullString("4241457")},
					{RosterID: 7, IsStarter: false, RosterSlot: "IR", PlayerName: "injuredslug", FirstName: sqlNullString("Injured"), LastName: sqlNullString("Player"), Position: sqlNullString("WR"), NflTeam: sqlNullString("NYJ")},
				},
			},
			nil,
			"sleeper:3",
			7,
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(data.Starters) != 1 || data.Starters[0].Name != "Drake Maye" || data.Starters[0].NFLTeam != "NE" {
			t.Fatalf("unexpected starters: %+v", data.Starters)
		}
		if len(data.Bench) != 1 || data.Bench[0].Name != "Chase Brown" {
			t.Fatalf("unexpected bench: %+v", data.Bench)
		}
		if len(data.IR) != 1 || data.IR[0].Name != "Injured Player" {
			t.Fatalf("unexpected IR: %+v", data.IR)
		}
	})

	t.Run("cross-league mismatch returns not found", func(t *testing.T) {
		_, err := buildTeamRosterData(
			context.Background(),
			teamsArchiveStub{
				leagueList: archive.LeagueList{
					Leagues: []archive.LeagueSummary{{Provider: archive.ProviderESPN, ID: 1, Season: 2021, Name: "ESPN 2021"}},
				},
			},
			teamsESPNStub{
				rows: map[int32][]db.GetTeamsByLeagueYearRow{
					1: {{ID: 10, Owners: "Alice", TeamName: "Alpha"}},
				},
			},
			teamsSleeperStub{},
			teamRosterESPNStub{},
			nil,
			nil,
			"espn:1",
			999,
		)
		if !errors.Is(err, errTeamRosterNotFound) {
			t.Fatalf("got err %v; want errTeamRosterNotFound", err)
		}
	})

	t.Run("empty roster returns friendly message", func(t *testing.T) {
		data, err := buildTeamRosterData(
			context.Background(),
			teamsArchiveStub{
				leagueList: archive.LeagueList{
					Leagues: []archive.LeagueSummary{{Provider: archive.ProviderESPN, ID: 1, Season: 2021, Name: "ESPN 2021"}},
				},
			},
			teamsESPNStub{
				rows: map[int32][]db.GetTeamsByLeagueYearRow{
					1: {{ID: 10, Owners: "Alice", TeamName: "Alpha"}},
				},
			},
			teamsSleeperStub{},
			teamRosterESPNStub{},
			nil,
			nil,
			"espn:1",
			10,
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(data.Message, "No end-of-season roster archived") {
			t.Fatalf("got message %q; want empty-roster message", data.Message)
		}
	})

	t.Run("handler validates query parameters", func(t *testing.T) {
		app := newUITestApp()
		for _, path := range []string{
			"/app/fragments/teams-roster",
			"/app/fragments/teams-roster?id=bad&team=1",
			"/app/fragments/teams-roster?id=espn:1&team=0",
		} {
			rr := httptest.NewRecorder()
			app.routes().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("GET %s -> %d; want 400", path, rr.Code)
			}
		}
	})
}

type teamRosterESPNStub struct {
	rows map[int32][]db.GetRosterByTeamIdRow
	err  error
}

func (s teamRosterESPNStub) GetRosterByTeamId(_ context.Context, teamID int32) ([]db.GetRosterByTeamIdRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.rows[teamID], nil
}

type teamRosterSleeperStub struct {
	rows []sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow
	err  error
}

func (s teamRosterSleeperStub) ListRosterEntriesByLeagueWeekAndRoster(context.Context, sleeperdb.ListRosterEntriesByLeagueWeekAndRosterParams) ([]sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow, error) {
	return s.rows, s.err
}

type teamsArchiveStub struct {
	leagueList archive.LeagueList
	err        error
}

func (s teamsArchiveStub) ListCanonicalLeagueSummaries(context.Context) (archive.LeagueList, error) {
	return s.leagueList, s.err
}

type teamsESPNStub struct {
	rows map[int32][]db.GetTeamsByLeagueYearRow
	err  error
}

func (s teamsESPNStub) GetTeamsByLeagueYear(_ context.Context, id int32) ([]db.GetTeamsByLeagueYearRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.rows[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

type teamsSleeperStub struct {
	rows map[int64][]sleeperdb.Team
	err  error
}

func (s teamsSleeperStub) ListTeamsByLeague(_ context.Context, id int64) ([]sleeperdb.Team, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.rows[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

func sqlNullString(v string) sql.NullString {
	return sql.NullString{String: v, Valid: true}
}
