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
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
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

func TestBuildMatchupsPageDataDefaultsToFirstAvailableWeek(t *testing.T) {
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

	if page.ActiveWeek != 2 {
		t.Fatalf("ActiveWeek = %d, want first available week 2", page.ActiveWeek)
	}
	if len(page.SelectedWeekRows) != 1 || page.SelectedWeekRows[0].HomeTeamName != "Week 2 A" {
		t.Fatalf("SelectedWeekRows = %#v, want week 2 row", page.SelectedWeekRows)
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

	if page.SleeperMessage != "Sleeper matchup data is temporarily unavailable" {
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
	if byHome["L1"].MatchupType != "LOSERS_BRACKET" || byHome["L1"].TypeLabel != "Losers Bracket" {
		t.Fatalf("L1 = %#v, want LOSERS_BRACKET / Losers Bracket", byHome["L1"])
	}
	if byHome["WBye"].MatchupType != "WINNERS_BRACKET" {
		t.Fatalf("WBye MatchupType = %q, want WINNERS_BRACKET", byHome["WBye"].MatchupType)
	}
	if byHome["Idle"].MatchupType != "LOSERS_BRACKET" {
		t.Fatalf("Idle MatchupType = %q, want LOSERS_BRACKET", byHome["Idle"].MatchupType)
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
	round2 := got.Winners[1].Matchups
	if len(round2) != 3 || round2[0].MatchupID != 3 || round2[1].MatchupID != 4 || round2[2].MatchupID != 5 {
		t.Fatalf("Round 2 order = %+v, want M3, M4 (semifinals) before M5 (5th Place)", round2)
	}
	finals := got.Winners[2].Matchups
	if len(finals) != 2 || !finals[0].IsChampionship || finals[1].PlacementLabel != "3rd Place" {
		t.Fatalf("Finals order = %+v, want Championship before 3rd Place", finals)
	}
	losersR2 := got.Consolation[1].Matchups
	if losersR2[0].PlacementLabel != "Toilet Bowl (Last Place)" || losersR2[1].PlacementLabel != "3rd-to-Last" {
		t.Fatalf("Losers R2 labels = %q, %q; want Toilet Bowl (Last Place), 3rd-to-Last", losersR2[0].PlacementLabel, losersR2[1].PlacementLabel)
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
