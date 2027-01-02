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
	matchupsview "github.com/Robert-litts/fantasy-football-archive/internal/matchupsview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"time"
)

func TestBuildMatchupsPageDataUsesProviderAwareSelectionKey(t *testing.T) {
	page, err := buildMatchupsPageData(
		context.Background(),
		matchupsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{
					{Provider: archive.ProviderESPN, ID: 8, Season: 2018, Name: "ESPN 2018"},
					{Provider: archive.ProviderSleeper, ID: 8, Season: 2025, Name: "Sleeper 2025"},
				},
				SleeperAvailable: true,
			},
		},
		matchupsESPNStub{
			rows: map[int32][]db.GetMatchupsByLeagueIdRow{
				8: {
					{Week: 1, HomeTeamID: sqlNullInt32(1), AwayTeamID: sqlNullInt32(2), HomeTeamName: "ESPN A", AwayTeamName: "ESPN B", LeagueId: 8},
				},
			},
		},
		matchupsSleeperStub{
			rows: map[int64][]sleeperdb.Matchup{
				8: {
					{Week: 1, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "101.5", MatchupType: "REGULAR_SEASON"},
					{Week: 1, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "99.4", MatchupType: "REGULAR_SEASON"},
					{Week: 1, MatchupID: 2, RosterID: 3, OpponentRosterID: sqlNullInt32(4), Points: "120.1", MatchupType: "REGULAR_SEASON"},
					{Week: 1, MatchupID: 2, RosterID: 4, OpponentRosterID: sqlNullInt32(3), Points: "88.2", MatchupType: "REGULAR_SEASON"},
				},
			},
		},
		matchupsSleeperTeamsStub{
			rows: map[int64][]sleeperdb.Team{
				8: {
					{RosterID: 1, TeamName: "Sleeper A", DisplayName: sqlNullString("Alice")},
					{RosterID: 2, TeamName: "Sleeper B", DisplayName: sqlNullString("Bob")},
					{RosterID: 3, TeamName: "Sleeper C", DisplayName: sqlNullString("Casey")},
					{RosterID: 4, TeamName: "Sleeper D", DisplayName: sqlNullString("Drew")},
				},
			},
		},
		matchupsSleeperBracketsStub{},
		"sleeper:8",
		0,
	)
	if err != nil {
		t.Fatalf("buildMatchupsPageData returned error: %v", err)
	}

	if page.SelectedLeague.Provider != archive.ProviderSleeper || page.SelectedLeague.Season != 2025 {
		t.Fatalf("selected league = %#v, want Sleeper 2025", page.SelectedLeague)
	}
	if page.SelectedLeagueKey != "sleeper:8" {
		t.Fatalf("SelectedLeagueKey = %q, want sleeper:8", page.SelectedLeagueKey)
	}
	if len(page.SelectedWeekRows) != 2 {
		t.Fatalf("len(SelectedWeekRows) = %d, want 2 sleeper matchups", len(page.SelectedWeekRows))
	}
	if page.SelectedWeekRows[0].HomeTeamName != "Sleeper A" {
		t.Fatalf("first matchup = %#v, want sleeper rows not ESPN rows", page.SelectedWeekRows[0])
	}
}

func TestBuildMatchupsPageDataDefaultsToLatestOrChampionshipWeek(t *testing.T) {
	page, err := buildMatchupsPageData(
		context.Background(),
		matchupsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{{Provider: archive.ProviderESPN, ID: 11, Season: 2021, Name: "ESPN 2021"}},
			},
		},
		matchupsESPNStub{
			rows: map[int32][]db.GetMatchupsByLeagueIdRow{
				11: {
					{Week: 3, HomeTeamID: sqlNullInt32(1), AwayTeamID: sqlNullInt32(2), HomeTeamName: "Week 3 A", AwayTeamName: "Week 3 B", LeagueId: 11},
					{Week: 2, HomeTeamID: sqlNullInt32(1), AwayTeamID: sqlNullInt32(2), HomeTeamName: "Week 2 A", AwayTeamName: "Week 2 B", LeagueId: 11},
				},
			},
		},
		matchupsSleeperStub{},
		matchupsSleeperTeamsStub{},
		matchupsSleeperBracketsStub{},
		"",
		0,
	)
	if err != nil {
		t.Fatalf("buildMatchupsPageData returned error: %v", err)
	}

	if page.ActiveWeek != 3 {
		t.Fatalf("ActiveWeek = %d, want latest available week 3", page.ActiveWeek)
	}
	if len(page.SelectedWeekRows) != 1 || page.SelectedWeekRows[0].HomeTeamName != "Week 3 A" {
		t.Fatalf("SelectedWeekRows = %#v, want week 3 row", page.SelectedWeekRows)
	}

	champPage, err := buildMatchupsPageData(
		context.Background(),
		matchupsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{{Provider: archive.ProviderESPN, ID: 12, Season: 2020, Name: "ESPN 2020"}},
			},
		},
		matchupsESPNStub{
			rows: map[int32][]db.GetMatchupsByLeagueIdRow{
				12: {
					{Week: 1, HomeTeamID: sqlNullInt32(1), AwayTeamID: sqlNullInt32(2), HomeTeamName: "Wk1 A", AwayTeamName: "Wk1 B", LeagueId: 12},
					{Week: 16, HomeTeamID: sqlNullInt32(1), AwayTeamID: sqlNullInt32(2), HomeTeamName: "Champ", AwayTeamName: "Runner", HomeFinalStanding: 1, AwayFinalStanding: 2, IsPlayoff: true, MatchupType: "WINNERS_BRACKET", LeagueId: 12},
					{Week: 17, HomeTeamID: sqlNullInt32(3), AwayTeamID: sqlNullInt32(4), HomeTeamName: "P3", AwayTeamName: "P4", IsPlayoff: true, MatchupType: "WINNERS_BRACKET", LeagueId: 12},
				},
			},
		},
		matchupsSleeperStub{},
		matchupsSleeperTeamsStub{},
		matchupsSleeperBracketsStub{},
		"",
		0,
	)
	if err != nil {
		t.Fatalf("champ buildMatchupsPageData returned error: %v", err)
	}
	if champPage.ActiveWeek != 16 {
		t.Fatalf("ActiveWeek = %d, want championship week 16", champPage.ActiveWeek)
	}
	if champPage.FallbackWeek != 16 {
		t.Fatalf("FallbackWeek = %d, want 16", champPage.FallbackWeek)
	}
}

func TestBuildMatchupsPageDataHandlesSleeperUnavailableGracefully(t *testing.T) {
	page, err := buildMatchupsPageData(
		context.Background(),
		matchupsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues:          []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 2001, Season: 2022, Name: "Dynasty Ship"}},
				SleeperAvailable: true,
			},
		},
		matchupsESPNStub{},
		matchupsSleeperStub{err: errors.New("sleeper down")},
		matchupsSleeperTeamsStub{},
		matchupsSleeperBracketsStub{},
		"sleeper:2001",
		0,
	)
	if err != nil {
		t.Fatalf("buildMatchupsPageData returned error: %v", err)
	}

	if page.SleeperMessage != "Sleeper matchup data is temporarily unavailable." {
		t.Fatalf("SleeperMessage = %q, want temporary-unavailable notice", page.SleeperMessage)
	}
	if len(page.Matchups) != 0 {
		t.Fatalf("len(Matchups) = %d, want 0", len(page.Matchups))
	}
}

func TestNormalizeESPNMatchupsUsesExactFinalStandingsAndOfficialWinner(t *testing.T) {
	got := normalizeESPNMatchups([]db.GetMatchupsByLeagueIdRow{
		{
			Week: 16, HomeTeamID: sqlNullInt32(1), AwayTeamID: sqlNullInt32(2),
			HomeScore: 110, AwayScore: 110, IsPlayoff: true, MatchupType: "WINNERS_BRACKET",
			HomeTeamName: "Official Champion", HomeFinalStanding: 1,
			AwayTeamName: "Runner Up", AwayFinalStanding: 2,
		},
		{
			Week: 17, HomeTeamID: sqlNullInt32(3), AwayTeamID: sqlNullInt32(4),
			HomeScore: 130, AwayScore: 120, IsPlayoff: true, MatchupType: "WINNERS_BRACKET",
			HomeTeamName: "Placement Winner", HomeFinalStanding: 3,
			AwayTeamName: "Placement Loser", AwayFinalStanding: 4,
		},
	})

	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}
	if !got[0].IsChampionship || !got[0].HomeWinner || got[0].AwayWinner || got[0].TypeLabel != "Championship" {
		t.Fatalf("finalists row = %#v, want tied official standing-1 champion", got[0])
	}
	if got[1].IsChampionship {
		t.Fatalf("later placement row = %#v, should not be championship", got[1])
	}
}

func TestNormalizeSleeperMatchupsPairsRosterRows(t *testing.T) {
	got := normalizeSleeperMatchups(
		[]sleeperdb.Matchup{
			{Week: 14, MatchupID: 1, RosterID: 8, OpponentRosterID: sqlNullInt32(2), Points: "140.2", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 14, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(8), Points: "131.7", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		},
		[]sleeperdb.Team{
			{RosterID: 2, TeamName: "Lower Seed", DisplayName: sqlNullString("Taylor")},
			{RosterID: 8, TeamName: "Higher Seed", DisplayName: sqlNullString("Morgan")},
		},
		[]sleeperdb.PlayoffBracketMatchup{
			{
				BracketType:    "winners",
				Placement:      sqlNullInt32(1),
				WinnerRosterID: sqlNullInt32(8),
				LoserRosterID:  sqlNullInt32(2),
			},
		},
	)

	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1 paired matchup", len(got))
	}
	if got[0].HomeTeamName != "Lower Seed" || got[0].AwayTeamName != "Higher Seed" {
		t.Fatalf("paired matchup = %#v, want lower roster as home and higher roster as away", got[0])
	}
	if got[0].AwayWinner != true || got[0].TypeLabel != "Championship" {
		t.Fatalf("paired matchup = %#v, want away winner championship row", got[0])
	}
}

func TestNormalizeSleeperMatchupsDropsInactiveAllByeWeek(t *testing.T) {
	got := normalizeSleeperMatchups(
		[]sleeperdb.Matchup{
			{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "111.1", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "101.1", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 17, MatchupID: 0, RosterID: 3, Points: "0", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 18, MatchupID: 0, RosterID: 1, Points: "0", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 18, MatchupID: 0, RosterID: 2, Points: "0", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		},
		[]sleeperdb.Team{
			{RosterID: 1, TeamName: "Champion", FinalStanding: 1},
			{RosterID: 2, TeamName: "Runner Up", FinalStanding: 2},
			{RosterID: 3, TeamName: "Bye Team", FinalStanding: 3},
		},
		nil,
	)

	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want played matchup and same-week bye", len(got))
	}
	for _, matchup := range got {
		if matchup.Week != 17 {
			t.Fatalf("matchup = %#v, want trailing all-unpaired week 18 dropped", matchup)
		}
	}
	if got[0].TypeLabel != "BYE Week" && got[1].TypeLabel != "BYE Week" {
		t.Fatalf("matchups = %#v, want winners-bracket bye retained", got)
	}
}

func TestNormalizeSleeperMatchupsUsesBracketForChampionshipMatchOnly(t *testing.T) {
	got := normalizeSleeperMatchups(
		[]sleeperdb.Matchup{
			{Week: 5, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "101", IsPlayoff: false, MatchupType: "REGULAR_SEASON"},
			{Week: 5, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "100", IsPlayoff: false, MatchupType: "REGULAR_SEASON"},
			{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "121", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "120", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 17, MatchupID: 2, RosterID: 3, OpponentRosterID: sqlNullInt32(4), Points: "110", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 17, MatchupID: 2, RosterID: 4, OpponentRosterID: sqlNullInt32(3), Points: "109", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 18, MatchupID: 1, RosterID: 3, OpponentRosterID: sqlNullInt32(4), Points: "115", IsPlayoff: true, MatchupType: "LOSERS_BRACKET"},
			{Week: 18, MatchupID: 1, RosterID: 4, OpponentRosterID: sqlNullInt32(3), Points: "116", IsPlayoff: true, MatchupType: "LOSERS_BRACKET"},
		},
		[]sleeperdb.Team{
			{RosterID: 1, TeamName: "Finalist A"},
			{RosterID: 2, TeamName: "Finalist B"},
			{RosterID: 3, TeamName: "Third Place A"},
			{RosterID: 4, TeamName: "Third Place B"},
		},
		[]sleeperdb.PlayoffBracketMatchup{
			{
				BracketType:    "winners",
				Placement:      sqlNullInt32(1),
				WinnerRosterID: sqlNullInt32(1),
				LoserRosterID:  sqlNullInt32(2),
			},
		},
	)

	if len(got) != 4 {
		t.Fatalf("len(got) = %d, want 4 matchups including later consolation", len(got))
	}

	championshipCount := 0
	for _, matchup := range got {
		if matchup.Week == 5 && matchup.TypeLabel == "Championship" {
			t.Fatalf("regular-season rematch = %#v, should not be labeled Championship", matchup)
		}
		if matchup.TypeLabel == "Championship" {
			championshipCount++
			if matchup.Week != 17 || matchup.HomeTeamName != "Finalist A" {
				t.Fatalf("championship matchup = %#v, want week 17 Finalist A vs Finalist B", matchup)
			}
		}
		if matchup.Week == 18 && matchup.IsChampionship {
			t.Fatalf("later consolation matchup = %#v, should not be championship", matchup)
		}
	}
	if championshipCount != 1 {
		t.Fatalf("championshipCount = %d, want exactly 1", championshipCount)
	}
}

func TestNormalizeSleeperMatchupsFallsBackToUniqueFinalStandings(t *testing.T) {
	got := normalizeSleeperMatchups(
		[]sleeperdb.Matchup{
			{Week: 16, MatchupID: 1, RosterID: 5, OpponentRosterID: sqlNullInt32(9), Points: "101", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 16, MatchupID: 1, RosterID: 9, OpponentRosterID: sqlNullInt32(5), Points: "101", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		},
		[]sleeperdb.Team{
			{RosterID: 5, TeamName: "Runner", FinalStanding: 2},
			{RosterID: 9, TeamName: "Champion", FinalStanding: 1},
		},
		nil,
	)

	if len(got) != 1 || !got[0].IsChampionship || !got[0].AwayWinner || got[0].HomeWinner {
		t.Fatalf("got = %#v, want standings-resolved tied championship with roster 9 winner", got)
	}
}

func TestNormalizeSleeperMatchupsDoesNotGuessWithoutReliablePair(t *testing.T) {
	got := normalizeSleeperMatchups(
		[]sleeperdb.Matchup{
			{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "120", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "110", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		},
		[]sleeperdb.Team{
			{RosterID: 1, FinalStanding: 1},
			{RosterID: 2, FinalStanding: 1},
		},
		nil,
	)

	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want matchup retained", len(got))
	}
	if got[0].IsChampionship || got[0].TypeLabel == "Championship" {
		t.Fatalf("got = %#v, should not guess a championship from the final week", got[0])
	}
}

func TestNormalizeSleeperMatchupsReclassifiesLosersBracketAndIdleByes(t *testing.T) {
	got := normalizeSleeperMatchups(
		[]sleeperdb.Matchup{
			// Winners bracket game (tagged WINNERS_BRACKET)
			{Week: 15, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "140.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 15, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "120.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			// Losers bracket game erroneously tagged WINNERS_BRACKET in sleeper_archive
			{Week: 15, MatchupID: 2, RosterID: 3, OpponentRosterID: sqlNullInt32(4), Points: "90.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 15, MatchupID: 2, RosterID: 4, OpponentRosterID: sqlNullInt32(3), Points: "110.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			// Winners bye row
			{Week: 15, MatchupID: -5, RosterID: 5, Points: "130.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			// Non-playoff idle bye row (not in either bracket) erroneously tagged WINNERS_BRACKET
			{Week: 15, MatchupID: -6, RosterID: 6, Points: "80.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		},
		[]sleeperdb.Team{
			{RosterID: 1, TeamName: "W1"},
			{RosterID: 2, TeamName: "W2"},
			{RosterID: 3, TeamName: "L1"},
			{RosterID: 4, TeamName: "L2"},
			{RosterID: 5, TeamName: "WBye"},
			{RosterID: 6, TeamName: "Idle"},
		},
		[]sleeperdb.PlayoffBracketMatchup{
			{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1), LoserRosterID: sqlNullInt32(2)},
			{BracketType: "WINNERS_BRACKET", RoundNum: 2, MatchupID: 2, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(5), Slot2RosterID: sqlNullInt32(1), WinnerRosterID: sqlNullInt32(5), LoserRosterID: sqlNullInt32(1)},
			{BracketType: "LOSERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(3), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(3), LoserRosterID: sqlNullInt32(4)},
		},
	)

	byHome := make(map[string]matchupsview.MatchupRow, len(got))
	for _, m := range got {
		byHome[m.HomeTeamName] = m
	}
	if byHome["W1"].MatchupType != "WINNERS_BRACKET" {
		t.Fatalf("W1 MatchupType = %q, want WINNERS_BRACKET", byHome["W1"].MatchupType)
	}
	if byHome["L1"].MatchupType != "LOSERS_BRACKET" || byHome["L1"].TypeLabel != "Toilet Bowl" || !byHome["L1"].IsToiletBowl || !byHome["L1"].HomeToiletAdvance || byHome["L1"].HomeWinner || byHome["L1"].AwayWinner {
		t.Fatalf("L1 = %#v, want LOSERS_BRACKET / Toilet Bowl with lower scorer advancing", byHome["L1"])
	}
	if byHome["WBye"].MatchupType != "WINNERS_BRACKET" {
		t.Fatalf("WBye MatchupType = %q, want WINNERS_BRACKET", byHome["WBye"].MatchupType)
	}
	if byHome["Idle"].MatchupType != "LOSERS_BRACKET" {
		t.Fatalf("Idle MatchupType = %q, want LOSERS_BRACKET", byHome["Idle"].MatchupType)
	}

	// Non-Toilet-Bowl consolation (higher scorer advances) keeps standard Losers Bracket label.
	consolation := normalizeSleeperMatchups(
		[]sleeperdb.Matchup{
			{Week: 15, MatchupID: 1, RosterID: 3, OpponentRosterID: sqlNullInt32(4), Points: "125.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 15, MatchupID: 1, RosterID: 4, OpponentRosterID: sqlNullInt32(3), Points: "95.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		},
		[]sleeperdb.Team{
			{RosterID: 3, TeamName: "C1"},
			{RosterID: 4, TeamName: "C2"},
		},
		[]sleeperdb.PlayoffBracketMatchup{
			{BracketType: "LOSERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(3), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(3), LoserRosterID: sqlNullInt32(4)},
		},
	)
	if len(consolation) != 1 || consolation[0].TypeLabel != "Losers Bracket" || consolation[0].IsToiletBowl || !consolation[0].HomeWinner {
		t.Fatalf("consolation = %#v, want standard Losers Bracket with higher scorer winning", consolation)
	}
}

func TestLoadMatchupsForLeagueWarnsAndUsesStandingsWhenBracketQueryFails(t *testing.T) {
	rows, brackets, warning, err := loadMatchupsForLeague(
		context.Background(),
		archive.LeagueSummary{Provider: archive.ProviderSleeper, ID: 2001},
		nil,
		matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
			2001: {
				{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "100", IsPlayoff: true},
				{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "100", IsPlayoff: true},
			},
		}},
		matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{
			2001: {
				{RosterID: 1, FinalStanding: 1},
				{RosterID: 2, FinalStanding: 2},
			},
		}},
		matchupsSleeperBracketsStub{err: errors.New("bracket down")},
	)
	if err != nil {
		t.Fatalf("loadMatchupsForLeague returned error: %v", err)
	}
	if warning == "" {
		t.Fatal("warning is empty, want safe bracket warning")
	}
	if brackets.Available || !strings.Contains(brackets.Message, "temporarily unavailable") {
		t.Fatalf("brackets = %+v, want unavailable notice", brackets)
	}
	if len(rows) != 1 || !rows[0].IsChampionship || !rows[0].HomeWinner {
		t.Fatalf("rows = %#v, want matchup data retained with standings championship", rows)
	}
}

func TestBuildSleeperPlayoffBracketsOrganizesWinnersAndConsolationWithScores(t *testing.T) {
	teams := []sleeperdb.Team{
		{RosterID: 1, TeamName: "Alpha", DisplayName: sqlNullString("Alice")},
		{RosterID: 2, TeamName: "Beta", DisplayName: sqlNullString("Bob")},
		{RosterID: 3, TeamName: "Gamma", DisplayName: sqlNullString("Carol")},
		{RosterID: 4, TeamName: "Delta", DisplayName: sqlNullString("Dave")},
	}
	brackets := []sleeperdb.PlayoffBracketMatchup{
		{BracketType: "winners_bracket", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1)},
		{BracketType: "winners_bracket", RoundNum: 2, MatchupID: 2, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(3), WinnerRosterID: sqlNullInt32(1)},
		{BracketType: "winners_bracket", RoundNum: 2, MatchupID: 3, Placement: sqlNullInt32(3), Slot1SourceMatchupID: sqlNullInt32(1), Slot1SourceResult: sql.NullString{String: "l", Valid: true}, Slot2SourceMatchupID: sqlNullInt32(4), Slot2SourceResult: sql.NullString{String: "w", Valid: true}},
		{BracketType: "losers_bracket", RoundNum: 1, MatchupID: 10, Placement: sqlNullInt32(5), Slot1RosterID: sqlNullInt32(2), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(4)},
	}
	normalized := []matchupsview.MatchupRow{
		{Week: 16, HomeRosterID: 1, AwayRosterID: 2, HomeScore: "120.00", AwayScore: "100.00", HomePresent: true, AwayPresent: true, IsPlayoff: true},
		{Week: 17, HomeRosterID: 3, AwayRosterID: 1, HomeScore: "110.50", AwayScore: "135.25", HomePresent: true, AwayPresent: true, IsPlayoff: true},
	}

	got := buildSleeperPlayoffBrackets(brackets, teams, normalized)
	if !got.Available {
		t.Fatalf("expected Available=true, got %+v", got)
	}
	if len(got.Winners) != 2 || got.Winners[0].Label != "Semifinals" || got.Winners[1].Label != "Finals" {
		t.Fatalf("Winners rounds = %+v, want Semifinals -> Finals", got.Winners)
	}
	finals := got.Winners[1].Matchups
	if len(finals) != 2 || !finals[0].IsChampionship || finals[0].PlacementLabel != "Championship" {
		t.Fatalf("Finals matchups = %+v, want Championship first", finals)
	}
	if finals[0].Week != 17 || finals[0].Slot1Score != "135.25" || finals[0].Slot2Score != "110.50" || !finals[0].Slot1Winner {
		t.Fatalf("Championship card = %+v, want week 17 135.25 vs 110.50 slot1 winner", finals[0])
	}
	if finals[1].Slot1TeamName != "Loser of M1" || finals[1].Slot2TeamName != "Winner of M4" {
		t.Fatalf("3rd place card slots = %q vs %q, want Loser of M1 vs Winner of M4", finals[1].Slot1TeamName, finals[1].Slot2TeamName)
	}
	if len(got.Consolation) != 1 || got.Consolation[0].Label != "Round 1" || got.Consolation[0].Matchups[0].PlacementLabel != "Consolation #5" {
		t.Fatalf("Consolation = %+v, want Round 1 Consolation #5", got.Consolation)
	}
}

func TestBuildSleeperPlayoffBracketsOrdersSemifinalsBeforePlacementAndDetectsToiletBowl(t *testing.T) {
	teams := []sleeperdb.Team{
		{RosterID: 1, TeamName: "T1"},
		{RosterID: 2, TeamName: "T2"},
		{RosterID: 3, TeamName: "T3"},
		{RosterID: 4, TeamName: "T4"},
		{RosterID: 5, TeamName: "L1"},
		{RosterID: 6, TeamName: "L2"},
		{RosterID: 7, TeamName: "L3"},
		{RosterID: 8, TeamName: "L4"},
	}
	brackets := []sleeperdb.PlayoffBracketMatchup{
		// Round 2 includes a 5th place game (M5, p=5) AND two semifinals (M3, M4, p=NULL).
		{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1)},
		{BracketType: "WINNERS_BRACKET", RoundNum: 2, MatchupID: 5, Placement: sqlNullInt32(5), Slot1RosterID: sqlNullInt32(2), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(2)},
		{BracketType: "WINNERS_BRACKET", RoundNum: 2, MatchupID: 3, Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(3), WinnerRosterID: sqlNullInt32(1)},
		{BracketType: "WINNERS_BRACKET", RoundNum: 2, MatchupID: 4, Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(4)},
		{BracketType: "WINNERS_BRACKET", RoundNum: 3, MatchupID: 7, Placement: sqlNullInt32(3), Slot1RosterID: sqlNullInt32(2), Slot2RosterID: sqlNullInt32(3), WinnerRosterID: sqlNullInt32(3)},
		{BracketType: "WINNERS_BRACKET", RoundNum: 3, MatchupID: 6, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(1)},
		// Losers bracket where the LOWER scorer advances (Toilet Bowl).
		{BracketType: "LOSERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(5), Slot2RosterID: sqlNullInt32(6), WinnerRosterID: sqlNullInt32(5)},
		{BracketType: "LOSERS_BRACKET", RoundNum: 2, MatchupID: 3, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(5), Slot2RosterID: sqlNullInt32(7), WinnerRosterID: sqlNullInt32(7)},
		{BracketType: "LOSERS_BRACKET", RoundNum: 2, MatchupID: 4, Placement: sqlNullInt32(3), Slot1RosterID: sqlNullInt32(6), Slot2RosterID: sqlNullInt32(8), WinnerRosterID: sqlNullInt32(8)},
	}
	normalized := []matchupsview.MatchupRow{
		{Week: 15, HomeRosterID: 5, AwayRosterID: 6, HomeScore: "98.30", AwayScore: "134.34", HomePresent: true, AwayPresent: true, IsPlayoff: true},
		{Week: 16, HomeRosterID: 5, AwayRosterID: 7, HomeScore: "128.06", AwayScore: "57.80", HomePresent: true, AwayPresent: true, IsPlayoff: true},
		{Week: 16, HomeRosterID: 6, AwayRosterID: 8, HomeScore: "139.36", AwayScore: "106.90", HomePresent: true, AwayPresent: true, IsPlayoff: true},
	}

	got := buildSleeperPlayoffBrackets(brackets, teams, normalized)
	if !got.IsToiletBowl {
		t.Fatalf("expected IsToiletBowl=true, got %+v", got)
	}
	if got.Winners[1].Label != "Semifinals / Placement" {
		t.Fatalf("Round 2 label = %q, want Semifinals / Placement", got.Winners[1].Label)
	}
	round2 := got.Winners[1].Matchups
	if len(round2) != 3 || round2[0].MatchupID != 3 || round2[1].MatchupID != 4 || round2[2].MatchupID != 5 {
		t.Fatalf("Round 2 order = %+v, want M3, M4 (semifinals) before M5 (5th Place)", round2)
	}
	if round2[0].IsPlacementSubgroupStart || round2[1].IsPlacementSubgroupStart || !round2[2].IsPlacementSubgroupStart {
		t.Fatalf("Round 2 subgroup start flags = %v, %v, %v; want false, false, true", round2[0].IsPlacementSubgroupStart, round2[1].IsPlacementSubgroupStart, round2[2].IsPlacementSubgroupStart)
	}
	if round2[0].IsTerminal || !round2[2].IsTerminal {
		t.Fatalf("Round 2 IsTerminal flags = %v, %v; want false for semifinal, true for 5th Place", round2[0].IsTerminal, round2[2].IsTerminal)
	}
	finals := got.Winners[2].Matchups
	if len(finals) != 2 || !finals[0].IsChampionship || finals[1].PlacementLabel != "3rd Place" {
		t.Fatalf("Finals order = %+v, want Championship before 3rd Place", finals)
	}
	if got.Consolation[0].Matchups[0].IsTerminal {
		t.Fatalf("Losers Round 1 card should not be terminal: %+v", got.Consolation[0].Matchups[0])
	}
	losersR2 := got.Consolation[1].Matchups
	if losersR2[0].PlacementLabel != "Toilet Bowl (Last Place)" || losersR2[1].PlacementLabel != "3rd-to-Last" {
		t.Fatalf("Losers R2 labels = %q, %q; want Toilet Bowl (Last Place), 3rd-to-Last", losersR2[0].PlacementLabel, losersR2[1].PlacementLabel)
	}
	if !losersR2[0].IsTerminal || !losersR2[1].IsTerminal {
		t.Fatalf("Losers Round 2 cards must be terminal: %+v", losersR2)
	}
}

func TestBuildMatchupsPageDataBracketUnavailableStates(t *testing.T) {
	t.Run("ESPN season", func(t *testing.T) {
		_, brackets, _, err := loadMatchupsForLeague(
			context.Background(),
			archive.LeagueSummary{Provider: archive.ProviderESPN, ID: 10},
			matchupsESPNStub{rows: map[int32][]db.GetMatchupsByLeagueIdRow{10: {}}},
			nil, nil, nil,
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if brackets.Available || !strings.Contains(brackets.Message, "Sleeper") {
			t.Fatalf("brackets = %+v, want ESPN unavailable message", brackets)
		}
	})

	t.Run("Sleeper empty brackets", func(t *testing.T) {
		_, brackets, _, err := loadMatchupsForLeague(
			context.Background(),
			archive.LeagueSummary{Provider: archive.ProviderSleeper, ID: 2001},
			nil,
			matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{2001: {}}},
			matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{2001: {}}},
			matchupsSleeperBracketsStub{},
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if brackets.Available || !strings.Contains(brackets.Message, "No playoff bracket") {
			t.Fatalf("brackets = %+v, want empty bracket message", brackets)
		}
	})
}

func TestAppMatchupsBracketFragmentHandlerRendersBracketHTML(t *testing.T) {
	app := newTestApplication()
	app.authCheck = alwaysAuthenticated
	app.archive = archive.New(
		matchupsESPNLeagueStub{},
		nil,
		matchupsSleeperReportStub{reports: []sleeperdb.ListLeagueReportsRow{{LeagueID: 2001, SleeperLeagueID: "main-2024", CanonicalLeagueID: "main-2024", Season: 2024, Name: "Main 2024"}}},
		nil, nil, "",
	)
	app.sleeperQueries = matchupsLineupsFullSleeperStub{
		teams: []sleeperdb.Team{
			{RosterID: 1, TeamName: "Alpha"},
			{RosterID: 2, TeamName: "Beta"},
		},
		matchups: []sleeperdb.Matchup{
			{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "140.00", IsPlayoff: true},
			{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "120.00", IsPlayoff: true},
		},
		brackets: []sleeperdb.PlayoffBracketMatchup{
			{BracketType: "winners_bracket", RoundNum: 1, MatchupID: 1, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1)},
		},
	}

	handler := app.routes()

	req := httptest.NewRequest(http.MethodGet, "/app/fragments/matchups-bracket?id=sleeper:2001", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("fragment status = %d; want 200 (body: %s)", rr.Code, rr.Body.String())
	}
	for _, want := range []string{"Winners Bracket", "Finals", "Championship", "Alpha", "140.00", "Wk 17"} {
		if !strings.Contains(rr.Body.String(), want) {
			t.Fatalf("fragment missing %q", want)
		}
	}

	pageReq := httptest.NewRequest(http.MethodGet, "/app/matchups?id=sleeper:2001&view=bracket", nil)
	pageRR := httptest.NewRecorder()
	handler.ServeHTTP(pageRR, pageReq)
	if pageRR.Code != http.StatusOK {
		t.Fatalf("page status = %d; want 200", pageRR.Code)
	}
	for _, want := range []string{"Playoff Bracket", "Winners Bracket", "Championship", "140.00"} {
		if !strings.Contains(pageRR.Body.String(), want) {
			t.Fatalf("page missing %q", want)
		}
	}
}

type matchupsArchiveStub struct {
	leagueList archive.LeagueList
	err        error
}

func (s matchupsArchiveStub) ListCanonicalLeagueSummaries(context.Context) (archive.LeagueList, error) {
	return s.leagueList, s.err
}

type matchupsESPNStub struct {
	rows map[int32][]db.GetMatchupsByLeagueIdRow
	err  error
}

func (s matchupsESPNStub) GetMatchupsByLeagueId(_ context.Context, id int32) ([]db.GetMatchupsByLeagueIdRow, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.rows[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

type matchupsSleeperStub struct {
	rows map[int64][]sleeperdb.Matchup
	err  error
}

func (s matchupsSleeperStub) ListMatchupsByLeague(_ context.Context, id int64) ([]sleeperdb.Matchup, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.rows[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

type matchupsSleeperTeamsStub struct {
	rows map[int64][]sleeperdb.Team
	err  error
}

func (s matchupsSleeperTeamsStub) ListTeamsByLeague(_ context.Context, id int64) ([]sleeperdb.Team, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.rows[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

type matchupsSleeperBracketsStub struct {
	rows map[int64][]sleeperdb.PlayoffBracketMatchup
	err  error
}

func (s matchupsSleeperBracketsStub) ListPlayoffBracketMatchupsByLeague(_ context.Context, id int64) ([]sleeperdb.PlayoffBracketMatchup, error) {
	if s.err != nil {
		return nil, s.err
	}
	if rows, ok := s.rows[id]; ok {
		return rows, nil
	}
	return nil, sql.ErrNoRows
}

func TestBuildMatchupLineupsDataPartitionsStartersAndBench(t *testing.T) {
	rosterStub := &matchupsSleeperRostersStub{
		rows: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
			{LeagueID: 2001, Week: 5, RosterID: 1, PlayerName: "Bench WR", Position: sqlNullString("wr"), RosterSlot: "BN", IsStarter: false},
			{LeagueID: 2001, Week: 5, RosterID: 1, PlayerName: "Star RB", Position: sqlNullString("rb"), RosterSlot: "RB", IsStarter: true},
			{LeagueID: 2001, Week: 5, RosterID: 1, PlayerName: "Flex WR", Position: sqlNullString("wr"), RosterSlot: "FLEX", IsStarter: true},
			{LeagueID: 2001, Week: 5, RosterID: 1, PlayerName: "drakemaye", FirstName: sqlNullString("Drake"), LastName: sqlNullString("Maye"), Position: sqlNullString("qb"), RosterSlot: "QB", IsStarter: true},
			{LeagueID: 2001, Week: 5, RosterID: 2, PlayerName: "Away TE", Position: sqlNullString("te"), RosterSlot: "TE", IsStarter: true},
			{LeagueID: 2001, Week: 5, RosterID: 9, PlayerName: "Other Team", Position: sqlNullString("qb"), RosterSlot: "QB", IsStarter: true},
		},
	}

	data, err := buildMatchupLineupsData(
		context.Background(),
		matchupsArchiveStub{leagueList: archive.LeagueList{
			Leagues:          []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 2001, Season: 2024, Name: "Main 2024"}},
			SleeperAvailable: true,
		}},
		matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
			2001: {
				{Week: 5, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "120.50"},
				{Week: 5, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "98.25"},
			},
		}},
		matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{
			2001: {
				{RosterID: 1, TeamName: "Home Squad", DisplayName: sqlNullString("Alice")},
				{RosterID: 2, TeamName: "Away Squad", DisplayName: sqlNullString("Bob")},
			},
		}},
		matchupsSleeperBracketsStub{},
		rosterStub,
		"sleeper:2001",
		5,
		1,
		2,
	)
	if err != nil {
		t.Fatalf("buildMatchupLineupsData returned error: %v", err)
	}
	if data.Message != "" {
		t.Fatalf("unexpected Message: %q", data.Message)
	}
	if data.Home.TeamName != "Home Squad" || data.Home.Score != "120.50" || !data.Home.Winner {
		t.Fatalf("Home = %+v, want Home Squad 120.50 winner", data.Home)
	}
	if data.Away.TeamName != "Away Squad" || data.Away.Score != "98.25" || data.Away.Winner || !data.Away.Present {
		t.Fatalf("Away = %+v, want Away Squad 98.25 present non-winner", data.Away)
	}
	if len(data.Home.Starters) != 3 || data.Home.Starters[0].Name != "Drake Maye" || data.Home.Starters[1].Name != "Star RB" || data.Home.Starters[2].Name != "Flex WR" {
		t.Fatalf("Home.Starters = %#v, want Drake Maye (QB), Star RB (RB), Flex WR (FLEX) order", data.Home.Starters)
	}
	if len(data.Home.Bench) != 1 || data.Home.Bench[0].Name != "Bench WR" {
		t.Fatalf("Home.Bench = %#v, want Bench WR", data.Home.Bench)
	}
	if len(data.Away.Starters) != 1 || data.Away.Starters[0].Name != "Away TE" {
		t.Fatalf("Away.Starters = %#v, want Away TE", data.Away.Starters)
	}
}

func TestBuildMatchupLineupsDataHandlesESPNGracefully(t *testing.T) {
	rosterStub := &matchupsSleeperRostersStub{}
	data, err := buildMatchupLineupsData(
		context.Background(),
		matchupsArchiveStub{leagueList: archive.LeagueList{
			Leagues: []archive.LeagueSummary{{Provider: archive.ProviderESPN, ID: 7, Season: 2020, Name: "ESPN 2020"}},
		}},
		nil, nil, nil, rosterStub,
		"espn:7",
		3, 1, 2,
	)
	if err != nil {
		t.Fatalf("buildMatchupLineupsData returned error: %v", err)
	}
	if !strings.Contains(data.Message, "Sleeper") {
		t.Fatalf("Message = %q, want ESPN fallback notice mentioning Sleeper", data.Message)
	}
	if rosterStub.called {
		t.Fatal("Sleeper roster query should not be called for ESPN seasons")
	}
}

func TestBuildMatchupLineupsDataHandlesEmptyAndUnavailableRosters(t *testing.T) {
	archiveStub := matchupsArchiveStub{leagueList: archive.LeagueList{
		Leagues:          []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 2001, Season: 2024, Name: "Main 2024"}},
		SleeperAvailable: true,
	}}

	t.Run("nil store", func(t *testing.T) {
		data, err := buildMatchupLineupsData(context.Background(), archiveStub, nil, nil, nil, nil, "sleeper:2001", 1, 1, 2)
		if err != nil {
			t.Fatalf("returned error: %v", err)
		}
		if !strings.Contains(data.Message, "not configured") {
			t.Fatalf("Message = %q, want not configured", data.Message)
		}
	})

	t.Run("query error", func(t *testing.T) {
		data, err := buildMatchupLineupsData(context.Background(), archiveStub, nil, nil, nil, &matchupsSleeperRostersStub{err: errors.New("db down")}, "sleeper:2001", 1, 1, 2)
		if err != nil {
			t.Fatalf("returned error: %v", err)
		}
		if !strings.Contains(data.Message, "temporarily unavailable") {
			t.Fatalf("Message = %q, want temporarily unavailable", data.Message)
		}
	})

	t.Run("empty week", func(t *testing.T) {
		data, err := buildMatchupLineupsData(context.Background(), archiveStub, nil, nil, nil, &matchupsSleeperRostersStub{}, "sleeper:2001", 1, 1, 2)
		if err != nil {
			t.Fatalf("returned error: %v", err)
		}
		if !strings.Contains(data.Message, "not archived") {
			t.Fatalf("Message = %q, want not archived", data.Message)
		}
	})
}

func TestAppMatchupLineupsFragmentHandlerValidatesParamsAndRendersHTML(t *testing.T) {
	app := newTestApplication()
	app.authCheck = alwaysAuthenticated
	app.archive = archive.New(
		matchupsESPNLeagueStub{},
		nil,
		matchupsSleeperReportStub{reports: []sleeperdb.ListLeagueReportsRow{{LeagueID: 2001, SleeperLeagueID: "main-2024", CanonicalLeagueID: "main-2024", Season: 2024, Name: "Main 2024"}}},
		nil, nil, "",
	)
	app.sleeperQueries = matchupsLineupsFullSleeperStub{
		teams: []sleeperdb.Team{
			{RosterID: 1, TeamName: "Home Squad"},
			{RosterID: 2, TeamName: "Away Squad"},
		},
		matchups: []sleeperdb.Matchup{
			{Week: 2, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "110.00"},
			{Week: 2, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "95.00"},
		},
		rosters: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
			{LeagueID: 2001, Week: 2, RosterID: 1, PlayerName: "Josh Allen", Position: sqlNullString("QB"), RosterSlot: "QB", IsStarter: true},
			{LeagueID: 2001, Week: 2, RosterID: 1, PlayerName: "Backup RB", Position: sqlNullString("RB"), RosterSlot: "BN", IsStarter: false},
		},
	}

	handler := app.routes()

	for _, bad := range []string{
		"/app/fragments/matchups-lineups",
		"/app/fragments/matchups-lineups?id=invalid&week=2&home=1&away=2",
		"/app/fragments/matchups-lineups?id=sleeper:2001&week=0&home=1&away=2",
		"/app/fragments/matchups-lineups?id=sleeper:2001&week=2&home=0&away=2",
		"/app/fragments/matchups-lineups?id=sleeper:2001&week=2&home=1&away=-1",
	} {
		req := httptest.NewRequest(http.MethodGet, bad, nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("%s: got status %d; want 400", bad, rr.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/app/fragments/matchups-lineups?id=sleeper:2001&week=2&home=1&away=2", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("got status %d; want 200 (body: %s)", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q; want text/html; charset=utf-8", got)
	}
	body := rr.Body.String()
	for _, want := range []string{"Week 2 Lineups", "Home Squad", "Josh Allen", "Backup RB", "Starters", "Bench"} {
		if !strings.Contains(body, want) {
			t.Fatalf("response missing %q", want)
		}
	}
}

type matchupsSleeperRostersStub struct {
	rows   []sleeperdb.ListRosterEntriesByLeagueAndWeekRow
	err    error
	called bool
}

func (s *matchupsSleeperRostersStub) ListRosterEntriesByLeagueAndWeek(context.Context, sleeperdb.ListRosterEntriesByLeagueAndWeekParams) ([]sleeperdb.ListRosterEntriesByLeagueAndWeekRow, error) {
	s.called = true
	return s.rows, s.err
}

type matchupsESPNLeagueStub struct{}

func (matchupsESPNLeagueStub) GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error) {
	return nil, nil
}

type matchupsSleeperReportStub struct {
	reports []sleeperdb.ListLeagueReportsRow
}

func (s matchupsSleeperReportStub) ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	return s.reports, nil
}

type matchupsLineupsFullSleeperStub struct {
	teams    []sleeperdb.Team
	matchups []sleeperdb.Matchup
	brackets []sleeperdb.PlayoffBracketMatchup
	rosters  []sleeperdb.ListRosterEntriesByLeagueAndWeekRow
}

func (s matchupsLineupsFullSleeperStub) ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	return nil, nil
}

func (s matchupsLineupsFullSleeperStub) GetLeagueByID(context.Context, int64) (sleeperdb.League, error) {
	return sleeperdb.League{}, nil
}

func (s matchupsLineupsFullSleeperStub) ListPlayersBySleeperIDs(context.Context, []string) ([]sleeperdb.Player, error) {
	return nil, nil
}

func (s matchupsLineupsFullSleeperStub) ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error) {
	return s.teams, nil
}

func (s matchupsLineupsFullSleeperStub) ListDraftPicksByLeague(context.Context, int64) ([]sleeperdb.ListDraftPicksByLeagueRow, error) {
	return nil, nil
}

func (s matchupsLineupsFullSleeperStub) ListDraftHistoryByLeague(context.Context, int64) ([]sleeperdb.ListDraftHistoryByLeagueRow, error) {
	return nil, nil
}

func (s matchupsLineupsFullSleeperStub) ListPlayerPositionsByESPNIDs(context.Context, []string) ([]sleeperdb.PlayerPositionByESPNID, error) {
	return nil, nil
}

func (s matchupsLineupsFullSleeperStub) ListMatchupsByLeague(context.Context, int64) ([]sleeperdb.Matchup, error) {
	return s.matchups, nil
}

func (s matchupsLineupsFullSleeperStub) ListPlayoffBracketMatchupsByLeague(context.Context, int64) ([]sleeperdb.PlayoffBracketMatchup, error) {
	return s.brackets, nil
}

func (s matchupsLineupsFullSleeperStub) ListRosterEntriesByLeagueAndWeek(context.Context, sleeperdb.ListRosterEntriesByLeagueAndWeekParams) ([]sleeperdb.ListRosterEntriesByLeagueAndWeekRow, error) {
	return s.rosters, nil
}

func (s matchupsLineupsFullSleeperStub) ListRosterEntriesByLeagueWeekAndRoster(context.Context, sleeperdb.ListRosterEntriesByLeagueWeekAndRosterParams) ([]sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow, error) {
	return nil, nil
}

func sqlNullInt32(v int32) sql.NullInt32 {
	return sql.NullInt32{Int32: v, Valid: true}
}

func TestBuildMatchupsPageDataHandlesInProgressSeason(t *testing.T) {
	sleeper := matchupsLineupsFullSleeperStub{
		teams: []sleeperdb.Team{
			{RosterID: 1, TeamName: "Seed One", FinalStanding: 1},
			{RosterID: 2, TeamName: "Seed Two", FinalStanding: 2},
		},
		matchups: []sleeperdb.Matchup{
			{Week: 14, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "120.00", IsPlayoff: false, MatchupType: "REGULAR"},
			{Week: 14, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "100.00", IsPlayoff: false, MatchupType: "REGULAR"},
			{Week: 15, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "12.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			{Week: 15, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "18.00", IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
		},
		brackets: []sleeperdb.PlayoffBracketMatchup{
			{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(2), LoserRosterID: sqlNullInt32(1)},
		},
	}

	page, err := buildMatchupsPageData(
		context.Background(),
		matchupsArchiveStub{
			leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{{
					Provider:          archive.ProviderSleeper,
					ID:                5001,
					Season:            2026,
					Name:              "Main 2026",
					Status:            "in_season",
					InProgress:        true,
					LastCompletedWeek: 14,
					CurrentWeek:       15,
					TotalWeeks:        17,
				}},
				SleeperAvailable: true,
			},
		},
		nil,
		sleeper,
		sleeper,
		sleeper,
		"sleeper:5001",
		0,
	)
	if err != nil {
		t.Fatalf("buildMatchupsPageData: %v", err)
	}
	if page.ActiveWeek != 15 {
		t.Fatalf("ActiveWeek = %d; want 15 (current live week)", page.ActiveWeek)
	}
	for _, m := range page.Matchups {
		if m.IsChampionship {
			t.Fatalf("in-progress matchup should not be marked IsChampionship: %+v", m)
		}
		if m.Week == 15 && (!m.IsInProgress || m.HomeWinner || m.AwayWinner) {
			t.Fatalf("live week 15 matchup should be IsInProgress with no winners: %+v", m)
		}
	}
	if len(page.Weeks) != 4 {
		t.Fatalf("len(Weeks) = %d; want 4 (14, 15, 16, 17): %+v", len(page.Weeks), page.Weeks)
	}
	if !page.Weeks[1].IsInProgress || !page.Weeks[2].IsUpcoming || !page.Weeks[3].IsUpcoming {
		t.Fatalf("unexpected week tab statuses: %+v", page.Weeks)
	}
	if len(page.Brackets.Winners) == 1 && len(page.Brackets.Winners[0].Matchups) == 1 {
		card := page.Brackets.Winners[0].Matchups[0]
		if card.Slot1Winner || card.Slot2Winner {
			t.Fatalf("in-progress championship bracket card should not mark a winner: %+v", card)
		}
	}
}

func TestMatchupsCritiqueFixes(t *testing.T) {
	t.Run("in-progress lineup drawer suppresses winner badges", func(t *testing.T) {
		data, err := buildMatchupLineupsData(
			context.Background(),
			matchupsArchiveStub{leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{{
					Provider: archive.ProviderSleeper, ID: 5001, Season: 2026, Name: "Main 2026",
					InProgress: true, CurrentWeek: 9,
				}},
				SleeperAvailable: true,
			}},
			matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
				5001: {
					{Week: 9, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "74.30"},
					{Week: 9, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "68.15"},
				},
			}},
			matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{
				5001: {{RosterID: 1, TeamName: "Alpha", FinalStanding: 1}, {RosterID: 2, TeamName: "Beta", FinalStanding: 2}},
			}},
			matchupsSleeperBracketsStub{},
			&matchupsSleeperRostersStub{rows: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
				{LeagueID: 5001, Week: 9, RosterID: 1, PlayerName: "Saints", EspnID: sqlNullString("4040715"), Position: sqlNullString("DEF"), RosterSlot: "DEF", IsStarter: true},
			}},
			"sleeper:5001", 9, 1, 2,
		)
		if err != nil {
			t.Fatalf("buildMatchupLineupsData: %v", err)
		}
		if !data.IsInProgress || data.IsChampionship || data.Home.Winner || data.Away.Winner {
			t.Fatalf("in-progress lineup data leaked winner state: %+v", data)
		}
		if len(data.Home.Starters) != 1 || data.Home.Starters[0].ESPNID != "4040715" || data.Home.Starters[0].RosterSlot != "D/ST" {
			t.Fatalf("starter = %+v, want ESPNID=4040715 and RosterSlot=D/ST", data.Home.Starters)
		}
	})

	t.Run("championship lineup propagates IsChampionship", func(t *testing.T) {
		data, err := buildMatchupLineupsData(
			context.Background(),
			matchupsArchiveStub{leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 2001, Season: 2025, Name: "Main 2025"}},
			}},
			matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
				2001: {
					{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "150.00", IsPlayoff: true},
					{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "140.00", IsPlayoff: true},
				},
			}},
			matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{
				2001: {{RosterID: 1, TeamName: "Champ", FinalStanding: 1}, {RosterID: 2, TeamName: "Runner", FinalStanding: 2}},
			}},
			matchupsSleeperBracketsStub{},
			&matchupsSleeperRostersStub{rows: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
				{LeagueID: 2001, Week: 17, RosterID: 1, PlayerName: "QB1", Position: sqlNullString("QB"), RosterSlot: "QB", IsStarter: true},
			}},
			"sleeper:2001", 17, 1, 2,
		)
		if err != nil {
			t.Fatalf("buildMatchupLineupsData: %v", err)
		}
		if !data.IsChampionship || !data.Home.Winner {
			t.Fatalf("expected championship winner lineup, got %+v", data)
		}
	})

	t.Run("unknown league ID, out-of-range week, BYE lineups disabled, and week counts", func(t *testing.T) {
		page, err := buildMatchupsPageData(
			context.Background(),
			matchupsArchiveStub{leagueList: archive.LeagueList{
				Leagues: []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 3, Season: 2025, Name: "Archive Dynasty"}},
			}},
			nil,
			matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
				3: {
					{Week: 1, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "120.00"},
					{Week: 1, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "100.00"},
					{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "150.00", IsPlayoff: true},
					{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "140.00", IsPlayoff: true},
					{Week: 17, MatchupID: -3, RosterID: 3, Points: "90.00", IsPlayoff: true},
				},
			}},
			matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{
				3: {{RosterID: 1, TeamName: "Zebra"}, {RosterID: 2, TeamName: "Beta"}, {RosterID: 3, TeamName: "Alpha Bye"}},
			}},
			matchupsSleeperBracketsStub{rows: map[int64][]sleeperdb.PlayoffBracketMatchup{
				3: {{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1)}},
			}},
			"sleeper:999",
			99,
		)
		if err != nil {
			t.Fatalf("buildMatchupsPageData: %v", err)
		}
		if !strings.Contains(page.NoticeMessage, "sleeper:999") || strings.Contains(page.NoticeMessage, "Week 99") || !page.ActiveWeekInvalid {
			t.Fatalf("NoticeMessage=%q ActiveWeekInvalid=%v", page.NoticeMessage, page.ActiveWeekInvalid)
		}
		if !page.Weeks[1].StartsPlayoffs || page.Weeks[1].GameCount != 1 || page.Weeks[1].ByeCount != 1 {
			t.Fatalf("Week 17 tab = %+v, want StartsPlayoffs=true, GameCount=1, ByeCount=1", page.Weeks[1])
		}
		// Championship Zebra sorts before Alpha Bye; BYE disables CanInspectLineups.
		var w17 []matchupsview.MatchupRow
		for _, m := range page.Matchups {
			if m.Week == 17 {
				w17 = append(w17, m)
			}
		}
		if len(w17) != 2 || !w17[0].IsChampionship || !w17[1].CanInspectLineups {
			t.Fatalf("week 17 rows = %+v, want championship first and unpaired Sleeper row CanInspectLineups=true", w17)
		}
	})

	t.Run("week view uses bracket PlacementLabel for 3rd Place", func(t *testing.T) {
		rows := normalizeSleeperMatchups(
			[]sleeperdb.Matchup{
				{Week: 17, MatchupID: 1, RosterID: 3, OpponentRosterID: sqlNullInt32(4), Points: "120.00", IsPlayoff: true},
				{Week: 17, MatchupID: 1, RosterID: 4, OpponentRosterID: sqlNullInt32(3), Points: "100.00", IsPlayoff: true},
			},
			[]sleeperdb.Team{{RosterID: 3, TeamName: "C"}, {RosterID: 4, TeamName: "D"}},
			[]sleeperdb.PlayoffBracketMatchup{
				{BracketType: "WINNERS_BRACKET", RoundNum: 2, MatchupID: 7, Placement: sqlNullInt32(3), Slot1RosterID: sqlNullInt32(3), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(3)},
			},
		)
		if len(rows) != 1 || rows[0].TypeLabel != "3rd Place" {
			t.Fatalf("rows = %+v, want TypeLabel=3rd Place", rows)
		}
	})

	t.Run("bracket query failure with 0 matchups omits championship labels clause", func(t *testing.T) {
		_, _, warning, err := loadMatchupsForLeague(
			context.Background(),
			archive.LeagueSummary{Provider: archive.ProviderSleeper, ID: 2001},
			nil,
			matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{2001: {}}},
			matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{2001: {}}},
			matchupsSleeperBracketsStub{err: errors.New("boom")},
		)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if warning != "Sleeper playoff bracket data is temporarily unavailable." {
			t.Fatalf("warning = %q", warning)
		}
	})

	t.Run("ESPN view=bracket surfaces notice and invalid params return specific 400 copy", func(t *testing.T) {
		app := newTestApplication()
		app.authCheck = alwaysAuthenticated
		app.queries = nil
		app.archive = archive.New(
			matchupsESPNLeagueStub{},
			nil, nil, nil, nil, "",
		)
		handler := app.routes()

		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/app/matchups?id=bad", nil))
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "season ID") {
			t.Fatalf("bad id status=%d body=%s", rr.Code, rr.Body.String())
		}

		rrWeek := httptest.NewRecorder()
		handler.ServeHTTP(rrWeek, httptest.NewRequest(http.MethodGet, "/app/matchups?week=0", nil))
		if rrWeek.Code != http.StatusBadRequest || !strings.Contains(rrWeek.Body.String(), "week") {
			t.Fatalf("bad week status=%d body=%s", rrWeek.Code, rrWeek.Body.String())
		}

		// F8: Malformed /app/matchups error page preserves active nav and leads with plain title.
		badBody := rr.Body.String()
		for _, want := range []string{"Invalid matchup link", "Open Matchups", `enamel-btn-primary`} {
			if !strings.Contains(badBody, want) {
				t.Fatalf("bad /app/matchups body missing %q", want)
			}
		}
		if !strings.Contains(badBody, `href="/app/matchups"`) || !strings.Contains(badBody, `aria-current="page"`) {
			t.Fatalf("bad /app/matchups body should mark Matchups nav active")
		}

		// F25: Fragment route returns 400 (matching page route) for invalid week 0.
		rrFrag := httptest.NewRecorder()
		handler.ServeHTTP(rrFrag, httptest.NewRequest(http.MethodGet, "/app/fragments/matchups-week/0?id=espn:1", nil))
		if rrFrag.Code != http.StatusBadRequest || !strings.Contains(rrFrag.Body.String(), "HTTP 400") {
			t.Fatalf("fragment week 0 status=%d body=%s", rrFrag.Code, rrFrag.Body.String())
		}
	})

	t.Run("eliminated week 17 team is Season Complete while week 15 top seed stays BYE Week", func(t *testing.T) {
		rows := normalizeSleeperMatchups(
			[]sleeperdb.Matchup{
				{Week: 15, MatchupID: -1, RosterID: 1, Points: "120.00", IsPlayoff: true},
				{Week: 15, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(3), Points: "110.00", IsPlayoff: true},
				{Week: 15, MatchupID: 1, RosterID: 3, OpponentRosterID: sqlNullInt32(2), Points: "95.00", IsPlayoff: true},
				{Week: 16, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "130.00", IsPlayoff: true},
				{Week: 16, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "105.00", IsPlayoff: true},
				{Week: 17, MatchupID: -3, RosterID: 3, Points: "88.00", IsPlayoff: true},
				{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "145.00", IsPlayoff: true},
				{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "140.00", IsPlayoff: true},
			},
			[]sleeperdb.Team{
				{RosterID: 1, TeamName: "Seed 1"},
				{RosterID: 2, TeamName: "Seed 2"},
				{RosterID: 3, TeamName: "Seed 3"},
			},
			[]sleeperdb.PlayoffBracketMatchup{
				{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(2), Slot2RosterID: sqlNullInt32(3), WinnerRosterID: sqlNullInt32(2)},
				{BracketType: "WINNERS_BRACKET", RoundNum: 2, MatchupID: 2, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1)},
			},
		)
		var wk15Bye, wk17Done *matchupsview.MatchupRow
		for i := range rows {
			if rows[i].Week == 15 && !rows[i].AwayPresent {
				wk15Bye = &rows[i]
			}
			if rows[i].Week == 17 && !rows[i].AwayPresent {
				wk17Done = &rows[i]
			}
		}
		if wk15Bye == nil || wk15Bye.IsSeasonComplete || wk15Bye.TypeLabel != "BYE Week" || wk15Bye.AwayTeamName != "BYE" {
			t.Fatalf("wk15Bye = %+v, want genuine BYE Week", wk15Bye)
		}
		if wk17Done == nil || !wk17Done.IsSeasonComplete || wk17Done.TypeLabel != "Season Complete" || wk17Done.AwayTeamName != "No matchup" {
			t.Fatalf("wk17Done = %+v, want Season Complete / No matchup", wk17Done)
		}
		tabs := buildMatchupWeekTabsForLeague(rows, archive.LeagueSummary{Provider: archive.ProviderSleeper})
		if tabs[0].ByeCount != 1 || tabs[0].FinishedCount != 0 {
			t.Fatalf("week 15 tab = %+v, want ByeCount=1 FinishedCount=0", tabs[0])
		}
		if tabs[2].ByeCount != 0 || tabs[2].FinishedCount != 1 {
			t.Fatalf("week 17 tab = %+v, want ByeCount=0 FinishedCount=1", tabs[2])
		}
	})

	t.Run("bracket view suppresses missing week notice and splits multiple notices", func(t *testing.T) {
		archiveStub := matchupsArchiveStub{leagueList: archive.LeagueList{
			Leagues: []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 3, Season: 2025, Name: "Archive Dynasty"}},
		}}
		sleeperMatchups := matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
			3: {
				{Week: 15, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "120.00", IsPlayoff: true},
				{Week: 15, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "100.00", IsPlayoff: true},
			},
		}}
		sleeperTeams := matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{
			3: {{RosterID: 1, TeamName: "A"}, {RosterID: 2, TeamName: "B"}},
		}}
		sleeperBrackets := matchupsSleeperBracketsStub{rows: map[int64][]sleeperdb.PlayoffBracketMatchup{
			3: {{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1)}},
		}}

		bracketPage, err := buildMatchupsPageDataWithView(context.Background(), archiveStub, nil, sleeperMatchups, sleeperTeams, sleeperBrackets, "sleeper:3", 99, true)
		if err != nil {
			t.Fatalf("bracketPage err: %v", err)
		}
		if bracketPage.ActiveView != "bracket" || bracketPage.ActiveWeekInvalid || len(bracketPage.Notices) != 0 {
			t.Fatalf("bracketPage = view:%s invalid:%v notices:%v", bracketPage.ActiveView, bracketPage.ActiveWeekInvalid, bracketPage.Notices)
		}
		if card := bracketPage.Brackets.Winners[0].Matchups[0]; !card.CanInspectLineups || card.LeagueKey != "sleeper:3" || card.HomeRosterID != 1 || card.AwayRosterID != 2 {
			t.Fatalf("bracket card lineup metadata = %+v", card)
		}

		badPage, err := buildMatchupsPageDataWithView(context.Background(), archiveStub, nil, sleeperMatchups, sleeperTeams, sleeperBrackets, "sleeper:999", 99, false)
		if err != nil {
			t.Fatalf("badPage err: %v", err)
		}
		if len(badPage.Notices) != 1 || !badPage.ActiveWeekInvalid || !strings.Contains(badPage.Notices[0], "sleeper:999") || strings.Contains(badPage.Notices[0], "Week 99") {
			t.Fatalf("badPage Notices=%v ActiveWeekInvalid=%v, want single season-fallback notice", badPage.Notices, badPage.ActiveWeekInvalid)
		}
		validSeasonBadWeek, err := buildMatchupsPageDataWithView(context.Background(), archiveStub, nil, sleeperMatchups, sleeperTeams, sleeperBrackets, "sleeper:3", 99, false)
		if err != nil {
			t.Fatalf("validSeasonBadWeek err: %v", err)
		}
		if !validSeasonBadWeek.ActiveWeekInvalid || len(validSeasonBadWeek.Notices) != 0 {
			t.Fatalf("validSeasonBadWeek Notices=%v ActiveWeekInvalid=%v, want no duplicate week notice", validSeasonBadWeek.Notices, validSeasonBadWeek.ActiveWeekInvalid)
		}
	})

	t.Run("ESPN losers bracket suppresses winner flags, sets caveat flag, and humanizes consolation labels", func(t *testing.T) {
		got := normalizeESPNMatchups([]db.GetMatchupsByLeagueIdRow{
			{Week: 15, HomeTeamID: sqlNullInt32(1), AwayTeamID: sqlNullInt32(2), HomeTeamName: "L1", AwayTeamName: "L2", HomeScore: 130, AwayScore: 90, IsPlayoff: true, MatchupType: "LOSERS_CONSOLATION_LADDER"},
			{Week: 15, HomeTeamID: sqlNullInt32(3), AwayTeamID: sqlNullInt32(4), HomeTeamName: "W1", AwayTeamName: "W2", HomeScore: 120, AwayScore: 100, IsPlayoff: true, MatchupType: "WINNERS_CONSOLATION_LADDER"},
			{Week: 15, HomeTeamID: sqlNullInt32(5), AwayTeamID: sqlNullInt32(6), HomeTeamName: "U1", AwayTeamName: "U2", HomeScore: 110, AwayScore: 105, IsPlayoff: true, MatchupType: "CONSOLATION_FINAL"},
		})
		if len(got) != 3 {
			t.Fatalf("len(got) = %d, want 3", len(got))
		}
		if got[0].TypeLabel != "Consolation Final" || got[0].IsESPNLosersBracket || !got[0].HomeWinner {
			t.Fatalf("got[0] = %+v, want Consolation Final with winner flag", got[0])
		}
		if got[1].TypeLabel != "Winners Consolation" || got[1].IsESPNLosersBracket || !got[1].HomeWinner {
			t.Fatalf("got[1] = %+v, want Winners Consolation above losers consolation with winner flag", got[1])
		}
		if got[2].TypeLabel != "Losers Consolation" || !got[2].IsESPNLosersBracket || got[2].HomeWinner || got[2].AwayWinner {
			t.Fatalf("got[2] = %+v, want Losers Consolation sorted last with no winner flags", got[2])
		}
	})

	t.Run("rematch pairs resolve by round and week, bye markers and next notes populate, toilet bowl tie stays false", func(t *testing.T) {
		teams := []sleeperdb.Team{{RosterID: 1, TeamName: "A"}, {RosterID: 2, TeamName: "B"}, {RosterID: 3, TeamName: "C"}}
		brackets := []sleeperdb.PlayoffBracketMatchup{
			{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1)},
			{BracketType: "WINNERS_BRACKET", RoundNum: 2, MatchupID: 2, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), Slot1SourceMatchupID: sqlNullInt32(1), WinnerRosterID: sqlNullInt32(2)},
		}
		norm := normalizeSleeperMatchups(
			[]sleeperdb.Matchup{
				{Week: 15, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "111.00", IsPlayoff: true},
				{Week: 15, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "100.00", IsPlayoff: true},
				{Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "120.00", IsPlayoff: true},
				{Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "135.00", IsPlayoff: true},
			},
			teams, brackets,
		)
		if len(norm) != 2 || norm[0].IsChampionship || !norm[1].IsChampionship {
			t.Fatalf("rematch normalize = %+v, want wk15 non-championship and wk17 championship", norm)
		}
		br := buildSleeperPlayoffBrackets(brackets, teams, norm)
		r1 := br.Winners[0].Matchups[0]
		r2 := br.Winners[1].Matchups[0]
		if r1.Week != 15 || r1.Slot1Score != "111.00" || r1.NextMatchupNote != "Winner → Finals" {
			t.Fatalf("rematch r1 = %+v, want wk15 111.00 and Winner → Finals", r1)
		}
		if r2.Week != 17 || r2.Slot1Score != "120.00" || r2.Slot2Score != "135.00" {
			t.Fatalf("rematch r2 = %+v, want wk17 120.00 vs 135.00", r2)
		}

		// Toilet bowl round 1 next-note and round 2 label, plus 1st-round bye marker.
		tbTeams := []sleeperdb.Team{{RosterID: 1, TeamName: "S1"}, {RosterID: 2, TeamName: "S2"}, {RosterID: 3, TeamName: "S3"}, {RosterID: 4, TeamName: "S4"}, {RosterID: 5, TeamName: "L1"}, {RosterID: 6, TeamName: "L2"}, {RosterID: 7, TeamName: "L3"}, {RosterID: 8, TeamName: "L4"}}
		tbBrackets := []sleeperdb.PlayoffBracketMatchup{
			{BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(2), Slot2RosterID: sqlNullInt32(3), WinnerRosterID: sqlNullInt32(2)},
			{BracketType: "WINNERS_BRACKET", RoundNum: 2, MatchupID: 2, Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(2), WinnerRosterID: sqlNullInt32(1)},
			{BracketType: "WINNERS_BRACKET", RoundNum: 3, MatchupID: 3, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(1), Slot2RosterID: sqlNullInt32(4), WinnerRosterID: sqlNullInt32(1)},
			{BracketType: "LOSERS_BRACKET", RoundNum: 1, MatchupID: 10, Slot1RosterID: sqlNullInt32(5), Slot2RosterID: sqlNullInt32(6), WinnerRosterID: sqlNullInt32(5)},
			{BracketType: "LOSERS_BRACKET", RoundNum: 2, MatchupID: 11, Placement: sqlNullInt32(1), Slot1RosterID: sqlNullInt32(5), Slot2RosterID: sqlNullInt32(7), WinnerRosterID: sqlNullInt32(7)},
		}
		tbMatchups := []matchupsview.MatchupRow{
			{Week: 15, HomeRosterID: 5, AwayRosterID: 6, HomeScore: "80.00", AwayScore: "120.00", HomePresent: true, AwayPresent: true, IsPlayoff: true},
			{Week: 16, HomeRosterID: 5, AwayRosterID: 7, HomeScore: "110.00", AwayScore: "70.00", HomePresent: true, AwayPresent: true, IsPlayoff: true},
		}
		tbGot := buildSleeperPlayoffBrackets(tbBrackets, tbTeams, tbMatchups)
		if tbGot.Winners[1].Matchups[0].Slot1Note != "1st-round bye" {
			t.Fatalf("expected 1st-round bye on seed 1, got %+v", tbGot.Winners[1].Matchups[0])
		}
		if tbGot.Winners[0].Matchups[0].NextMatchupNote != "Winner → Semifinals" {
			t.Fatalf("expected Winner → Semifinals, got %q", tbGot.Winners[0].Matchups[0].NextMatchupNote)
		}
		if tbGot.Consolation[0].Matchups[0].NextMatchupNote != "Loser → Finals" || tbGot.Consolation[1].Label != "Finals / Placement" {
			t.Fatalf("unexpected toilet bowl labels: %+v", tbGot.Consolation)
		}

		// Tied toilet bowl detection stays conservatively false.
		tiedIdx := indexPlayoffMatchups([]matchupsview.MatchupRow{
			{Week: 15, HomeRosterID: 5, AwayRosterID: 6, HomeScore: "80.00", AwayScore: "120.00", HomePresent: true, AwayPresent: true, IsPlayoff: true},
			{Week: 15, HomeRosterID: 7, AwayRosterID: 8, HomeScore: "130.00", AwayScore: "90.00", HomePresent: true, AwayPresent: true, IsPlayoff: true},
		})
		isTB, isTied := detectToiletBowl([]sleeperdb.PlayoffBracketMatchup{
			{BracketType: "LOSERS_BRACKET", RoundNum: 1, MatchupID: 1, Slot1RosterID: sqlNullInt32(5), Slot2RosterID: sqlNullInt32(6), WinnerRosterID: sqlNullInt32(5)},
			{BracketType: "LOSERS_BRACKET", RoundNum: 1, MatchupID: 2, Slot1RosterID: sqlNullInt32(7), Slot2RosterID: sqlNullInt32(8), WinnerRosterID: sqlNullInt32(7)},
		}, tiedIdx)
		if isTB || !isTied {
			t.Fatalf("detectToiletBowl tie = (%v, %v); want (false, true)", isTB, isTied)
		}
	})
}

func TestBuildMatchupLineupsDataPlayerScoresTotalsAdjustmentsAndFallbacks(t *testing.T) {
	archiveStub := matchupsArchiveStub{leagueList: archive.LeagueList{
		Leagues:          []archive.LeagueSummary{{Provider: archive.ProviderSleeper, ID: 2001, Season: 2025, Name: "Main 2025"}},
		SleeperAvailable: true,
	}}
	teamsStub := matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{
		2001: {
			{RosterID: 1, TeamName: "Home Squad", DisplayName: sqlNullString("Alice")},
			{RosterID: 2, TeamName: "Away Squad", DisplayName: sqlNullString("Bob")},
		},
	}}

	t.Run("scores from rosters.points, starter ordering, bench DESC, empty slot, and commissioner adjustment", func(t *testing.T) {
		data, err := buildMatchupLineupsData(
			context.Background(),
			archiveStub,
			matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
				2001: {
					{
						Week: 17, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2),
						Points: "23.00", CustomPoints: sqlNullString("26.00"),
						Starters:       []byte(`["p-flex","0","p-qb","p-def"]`),
						StartersPoints: []byte(`[0.1,0,24.4,-1.5]`),
					},
					{
						Week: 17, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1),
						Points: "17.50", CustomPoints: sqlNullString("15.00"),
						Starters:       []byte(`["p-rb"]`),
						StartersPoints: []byte(`[17.5]`),
					},
				},
			}},
			teamsStub,
			matchupsSleeperBracketsStub{},
			&matchupsSleeperRostersStub{rows: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
				{LeagueID: 2001, Week: 17, RosterID: 1, SleeperID: "p-qb", PlayerName: "QB One", Position: sqlNullString("QB"), RosterSlot: "QB", IsStarter: true, Points: sqlNullString("24.40")},
				{LeagueID: 2001, Week: 17, RosterID: 1, SleeperID: "p-flex", PlayerName: "Flex WR", Position: sqlNullString("WR"), RosterSlot: "FLEX", IsStarter: true, Points: sqlNullString("0.10")},
				{LeagueID: 2001, Week: 17, RosterID: 1, SleeperID: "p-def", PlayerName: "Bad DEF", Position: sqlNullString("DEF"), RosterSlot: "SUPER_FLEX", IsStarter: true, Points: sqlNullString("-1.50")},
				{LeagueID: 2001, Week: 17, RosterID: 1, SleeperID: "p-b1", PlayerName: "Low Bench", Position: sqlNullString("WR"), RosterSlot: "bench", IsStarter: false, Points: sqlNullString("0.00")},
				{LeagueID: 2001, Week: 17, RosterID: 1, SleeperID: "p-b2", PlayerName: "High Bench", Position: sqlNullString("RB"), RosterSlot: "bench", IsStarter: false, Points: sqlNullString("14.20")},
				{LeagueID: 2001, Week: 17, RosterID: 1, SleeperID: "p-b3", PlayerName: "Unscored Bench", Position: sqlNullString("TE"), RosterSlot: "IR", IsStarter: false},
				{LeagueID: 2001, Week: 17, RosterID: 2, SleeperID: "p-rb", PlayerName: "Away RB", Position: sqlNullString("RB"), RosterSlot: "RB", IsStarter: true, Points: sqlNullString("17.50")},
			}},
			"sleeper:2001", 17, 1, 2,
		)
		if err != nil {
			t.Fatalf("buildMatchupLineupsData: %v", err)
		}
		if !data.HasAnyPlayerScores {
			t.Fatal("expected HasAnyPlayerScores=true")
		}
		// Starter order follows matchups.starters: p-flex (0), empty slot (1), p-qb (2), p-def (3).
		if len(data.Home.Starters) != 4 ||
			data.Home.Starters[0].Name != "Flex WR" ||
			!data.Home.Starters[1].IsEmptySlot || data.Home.Starters[1].Name != "Empty slot" || data.Home.Starters[1].Points != "0.00" ||
			data.Home.Starters[2].Name != "QB One" ||
			data.Home.Starters[3].Name != "Bad DEF" || data.Home.Starters[3].RosterSlot != "S-FLEX" || data.Home.Starters[3].Points != "-1.50" {
			t.Fatalf("unexpected Home.Starters: %+v", data.Home.Starters)
		}
		// Bench order: scored DESC (14.20 then 0.00), unscored last.
		if len(data.Home.Bench) != 3 ||
			data.Home.Bench[0].Name != "High Bench" || data.Home.Bench[0].Points != "14.20" ||
			data.Home.Bench[1].Name != "Low Bench" || data.Home.Bench[1].Points != "0.00" ||
			data.Home.Bench[2].Name != "Unscored Bench" || data.Home.Bench[2].HasPoints {
			t.Fatalf("unexpected Home.Bench: %+v", data.Home.Bench)
		}
		if !data.Home.HasStarterPoints || data.Home.StartersTotal != "23.00" ||
			!data.Home.HasBenchPoints || data.Home.BenchTotal != "14.20" ||
			!data.Home.HasScoreAdjustment || data.Home.ScoreAdjustmentLabel != "Commissioner adjustment" || data.Home.ScoreAdjustment != "+3.00" {
			t.Fatalf("unexpected Home totals/adjustment: %+v", data.Home)
		}
		if !data.Away.HasScoreAdjustment || data.Away.ScoreAdjustmentLabel != "Commissioner adjustment" || data.Away.ScoreAdjustment != "-2.50" {
			t.Fatalf("unexpected Away adjustment: %+v", data.Away)
		}
	})

	t.Run("fallback to matchup JSON points when rosters.points is NULL and scoring adjustment on exact drift", func(t *testing.T) {
		data, err := buildMatchupLineupsData(
			context.Background(),
			archiveStub,
			matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
				2001: {
					{
						Week: 3, MatchupID: 1, RosterID: 1, Points: "12.50",
						Starters:       []byte(`["p1","p2"]`),
						StartersPoints: []byte(`[10.1,0.2]`),
						PlayersPoints:  mapFallbackJSON(),
					},
				},
			}},
			nil, nil,
			&matchupsSleeperRostersStub{rows: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
				{LeagueID: 2001, Week: 3, RosterID: 1, SleeperID: "p1", PlayerName: "P1", Position: sqlNullString("QB"), RosterSlot: "QB", IsStarter: true},
				{LeagueID: 2001, Week: 3, RosterID: 1, SleeperID: "p2", PlayerName: "P2", Position: sqlNullString("RB"), RosterSlot: "RB", IsStarter: true},
				{LeagueID: 2001, Week: 3, RosterID: 1, SleeperID: "p3", PlayerName: "P3", Position: sqlNullString("WR"), RosterSlot: "bench", IsStarter: false},
			}},
			"sleeper:2001", 3, 1, 0,
		)
		if err != nil {
			t.Fatalf("buildMatchupLineupsData: %v", err)
		}
		if !data.HasAnyPlayerScores || data.Home.StartersTotal != "10.30" || data.Home.BenchTotal != "6.40" {
			t.Fatalf("unexpected fallback totals: %+v", data.Home)
		}
		if data.Home.Starters[0].Points != "10.10" || data.Home.Starters[1].Points != "0.20" || data.Home.Bench[0].Points != "6.40" {
			t.Fatalf("unexpected fallback player points: starters=%+v bench=%+v", data.Home.Starters, data.Home.Bench)
		}
	})

	t.Run("pre-backfill unscored week sets HasAnyPlayerScores=false without fabricating 0.00", func(t *testing.T) {
		data, err := buildMatchupLineupsData(
			context.Background(),
			archiveStub,
			matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
				2001: {{Week: 1, MatchupID: 1, RosterID: 1, Points: "100.00"}},
			}},
			teamsStub, nil,
			&matchupsSleeperRostersStub{rows: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
				{LeagueID: 2001, Week: 1, RosterID: 1, SleeperID: "p1", PlayerName: "Unscored", Position: sqlNullString("QB"), RosterSlot: "starter", IsStarter: true},
			}},
			"sleeper:2001", 1, 1, 0,
		)
		if err != nil {
			t.Fatalf("buildMatchupLineupsData: %v", err)
		}
		if data.HasAnyPlayerScores || data.Home.HasStarterPoints || data.Home.HasBenchPoints || data.Home.Starters[0].HasPoints {
			t.Fatalf("expected unscored week flags false, got %+v", data)
		}
	})
}

func mapFallbackJSON() []byte {
	return []byte(`{"p1":10.1,"p2":0.2,"p3":6.4}`)
}

type liveMatchupsLookupStub struct {
	calls int
	snap  LiveMatchupsSnapshot
	err   error
}

func (s *liveMatchupsLookupStub) GetWeekMatchups(context.Context, string, int32) (LiveMatchupsSnapshot, error) {
	s.calls++
	return s.snap, s.err
}

type sleeperPlayersStub struct {
	players []sleeperdb.Player
}

func (s sleeperPlayersStub) ListPlayersBySleeperIDs(context.Context, []string) ([]sleeperdb.Player, error) {
	return s.players, nil
}

type sleeperLeagueGetterStub struct {
	league sleeperdb.League
}

func (s sleeperLeagueGetterStub) GetLeagueByID(context.Context, int64) (sleeperdb.League, error) {
	return s.league, nil
}

func floatPtr(v float64) *float64 { return &v }

func TestLiveOverlayAndFutureWeekGuards(t *testing.T) {
	inProgressLeague := archive.LeagueSummary{
		Provider:          archive.ProviderSleeper,
		ID:                5001,
		ExternalID:        "live-2026",
		Season:            2026,
		Name:              "Main 2026",
		Status:            "in_season",
		InProgress:        true,
		LastCompletedWeek: 14,
		CurrentWeek:       15,
		TotalWeeks:        17,
	}
	archiveStub := matchupsArchiveStub{leagueList: archive.LeagueList{
		Leagues:          []archive.LeagueSummary{inProgressLeague},
		SleeperAvailable: true,
	}}
	teamsStub := matchupsSleeperTeamsStub{rows: map[int64][]sleeperdb.Team{
		5001: {{RosterID: 1, TeamName: "Alpha"}, {RosterID: 2, TeamName: "Beta"}},
	}}
	dbMatchups := matchupsSleeperStub{rows: map[int64][]sleeperdb.Matchup{
		5001: {
			{Week: 14, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "110.00"},
			{Week: 14, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "99.00"},
			{Week: 15, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "10.00"},
			{Week: 15, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "8.00"},
			// Future scheduled week shell must be filtered out.
			{Week: 16, MatchupID: 1, RosterID: 1, OpponentRosterID: sqlNullInt32(2), Points: "0.00"},
			{Week: 16, MatchupID: 1, RosterID: 2, OpponentRosterID: sqlNullInt32(1), Points: "0.00"},
		},
	}}
	live := &liveMatchupsLookupStub{
		snap: LiveMatchupsSnapshot{
			FetchedAt: time.Date(2027, 1, 3, 20, 14, 0, 0, time.UTC), // 3:14 PM EST
			Matchups: []sleeper.Matchup{
				{
					RosterID: 1, MatchupID: sleeper.FlexibleInt{Value: 1, Valid: true}, Points: 45.25,
					Starters:       []string{"p1", "99999", "0"},
					StartersPoints: []*float64{floatPtr(24.5), floatPtr(20.75), nil},
					Players:        []string{"p1", "99999", "p2"},
					PlayersPoints:  map[string]*float64{"p1": floatPtr(24.5), "99999": floatPtr(20.75), "p2": floatPtr(9.0)},
				},
				{
					RosterID: 2, MatchupID: sleeper.FlexibleInt{Value: 1, Valid: true}, Points: 31.0,
					Starters:       []string{"p2"},
					StartersPoints: []*float64{floatPtr(31.0)},
					Players:        []string{"p2"},
					PlayersPoints:  map[string]*float64{"p2": floatPtr(31.0)},
				},
			},
		},
	}

	t.Run("matchups page overlays current week and filters future week 16", func(t *testing.T) {
		live.calls = 0
		page, err := buildMatchupsPageDataWithLive(context.Background(), archiveStub, nil, dbMatchups, teamsStub, matchupsSleeperBracketsStub{}, nil, live, "sleeper:5001", 0, false)
		if err != nil {
			t.Fatalf("buildMatchupsPageDataWithLive: %v", err)
		}
		if live.calls != 1 || page.ActiveWeek != 15 || !strings.Contains(page.LiveUpdatedLabel, "3:14 PM EST") {
			t.Fatalf("unexpected live page metadata: calls=%d activeWeek=%d label=%q", live.calls, page.ActiveWeek, page.LiveUpdatedLabel)
		}
		if len(page.SelectedWeekRows) != 1 || page.SelectedWeekRows[0].HomeScore != "45.25" || page.SelectedWeekRows[0].AwayScore != "31.00" {
			t.Fatalf("expected live scores on week 15, got %+v", page.SelectedWeekRows)
		}
		// Week 16 must be marked upcoming with zero box score rows.
		for _, m := range page.Matchups {
			if m.Week == 16 {
				t.Fatalf("future week 16 matchup should be filtered out: %+v", m)
			}
		}
	})

	t.Run("past week 14 skips live lookup completely", func(t *testing.T) {
		live.calls = 0
		page, err := buildMatchupsPageDataWithLive(context.Background(), archiveStub, nil, dbMatchups, teamsStub, matchupsSleeperBracketsStub{}, nil, live, "sleeper:5001", 14, false)
		if err != nil {
			t.Fatalf("buildMatchupsPageDataWithLive: %v", err)
		}
		if live.calls != 0 || page.LiveUpdatedLabel != "" {
			t.Fatalf("past week 14 must not invoke live lookup: calls=%d label=%q", live.calls, page.LiveUpdatedLabel)
		}
	})

	t.Run("lineup overlay resolves players, fallback IDs, slots, empty slot, and falls back to DB on error", func(t *testing.T) {
		players := sleeperPlayersStub{players: []sleeperdb.Player{
			{SleeperID: "p1", FirstName: sqlNullString("Drake"), LastName: sqlNullString("Maye"), Position: sqlNullString("QB"), EspnID: sqlNullString("4040715")},
			{SleeperID: "p2", FirstName: sqlNullString("Chase"), LastName: sqlNullString("Brown"), Position: sqlNullString("RB")},
		}}
		leagueGetter := sleeperLeagueGetterStub{league: sleeperdb.League{
			RosterPositions: []byte(`["QB","FLEX","DEF","BN"]`),
		}}
		data, err := buildMatchupLineupsDataWithLive(
			context.Background(), archiveStub, dbMatchups, teamsStub, matchupsSleeperBracketsStub{}, &matchupsSleeperRostersStub{},
			players, leagueGetter, live, "sleeper:5001", 15, 1, 2,
		)
		if err != nil {
			t.Fatalf("buildMatchupLineupsDataWithLive: %v", err)
		}
		if !data.IsLiveSnapshot || !data.IsInProgress || data.Home.Score != "45.25" || data.Home.StartersTotal != "45.25" || data.Home.BenchTotal != "9.00" {
			t.Fatalf("unexpected live lineup: %+v", data)
		}
		if len(data.Home.Starters) != 3 || data.Home.Starters[0].Name != "Drake Maye" || data.Home.Starters[1].Name != "Player #99999" || data.Home.Starters[1].RosterSlot != "FLEX" || !data.Home.Starters[2].IsEmptySlot {
			t.Fatalf("unexpected live starters: %+v", data.Home.Starters)
		}
		if data.Home.Winner || data.Away.Winner || data.IsChampionship {
			t.Fatalf("live lineup must suppress winner/champion flags: %+v", data)
		}

		// Future week 16 returns clean message with zero live calls.
		live.calls = 0
		future, err := buildMatchupLineupsDataWithLive(
			context.Background(), archiveStub, dbMatchups, teamsStub, matchupsSleeperBracketsStub{}, &matchupsSleeperRostersStub{},
			players, leagueGetter, live, "sleeper:5001", 16, 1, 2,
		)
		if err != nil || live.calls != 0 || !strings.Contains(future.Message, "hasn't been played yet") {
			t.Fatalf("future week lineup = (%+v, err=%v, calls=%d)", future, err, live.calls)
		}

		// Live lookup error falls back seamlessly to Postgres rows.
		failing := &liveMatchupsLookupStub{err: errors.New("sleeper down")}
		dbFallback, err := buildMatchupLineupsDataWithLive(
			context.Background(), archiveStub, dbMatchups, teamsStub, matchupsSleeperBracketsStub{},
			&matchupsSleeperRostersStub{rows: []sleeperdb.ListRosterEntriesByLeagueAndWeekRow{
				{LeagueID: 5001, Week: 15, RosterID: 1, SleeperID: "p1", PlayerName: "DB Starter", Position: sqlNullString("QB"), RosterSlot: "QB", IsStarter: true, Points: sqlNullString("10.00")},
			}},
			players, leagueGetter, failing, "sleeper:5001", 15, 1, 2,
		)
		if err != nil || dbFallback.IsLiveSnapshot || dbFallback.Home.Score != "10.00" || dbFallback.Home.Starters[0].Name != "DB Starter" {
			t.Fatalf("expected DB fallback on live error, got %+v (err=%v)", dbFallback, err)
		}
	})
}
