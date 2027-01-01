package stats

import (
	"database/sql"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/Robert-litts/fantasy-football-archive/internal/db"
)

func TestBuildPageDataAggregatesOverviewAndPlayoffs(t *testing.T) {
	league := db.GetAllLeaguesRow{ID: 1, LeagueId: 2023, Year: 2023}
	teams := []db.GetTeamsByLeagueYearRow{
		{Owners: "Alice", Wins: 10, Losses: 4, PointsFor: 1600, PointsAgainst: 1450, FinalStanding: 1},
		{Owners: "Bob", Wins: 9, Losses: 5, PointsFor: 1550, PointsAgainst: 1500, FinalStanding: 2},
		{Owners: "Carol", Wins: 7, Losses: 7, PointsFor: 1480, PointsAgainst: 1495, FinalStanding: 3},
		{Owners: "Dave", Wins: 2, Losses: 12, PointsFor: 1200, PointsAgainst: 1385, FinalStanding: 4},
	}
	matchups := []db.GetMatchupsByLeagueIdRow{
		matchupRow(1, 3, 1, 4, 160, 70, false, "REGULAR_SEASON", "Alice Alpha", "Alice", "Dave Delta", "Dave", 2023, 1),
		matchupRow(2, 5, 3, 2, 88.4, 88.1, false, "REGULAR_SEASON", "Carol Comets", "Carol", "Bob Brigade", "Bob", 2023, 1),
		matchupRow(3, 8, 4, 1, 52, 101, false, "REGULAR_SEASON", "Dave Delta", "Dave", "Alice Alpha", "Alice", 2023, 1),
		matchupRow(4, 14, 1, 2, 120, 110, true, "WINNERS_BRACKET", "Alice Alpha", "Alice", "Bob Brigade", "Bob", 2023, 1),
		matchupRow(5, 14, 3, 4, 95, 90, true, "LOSERS_BRACKET", "Carol Comets", "Carol", "Dave Delta", "Dave", 2023, 1),
		matchupRow(6, 15, 1, 2, 130, 125, true, "WINNERS_BRACKET", "Alice Alpha", "Alice", "Bob Brigade", "Bob", 2023, 1),
	}

	pageData, err := BuildPageData(
		[]db.GetAllLeaguesRow{league},
		map[int32][]db.GetTeamsByLeagueYearRow{1: teams},
		map[int32][]db.GetMatchupsByLeagueIdRow{1: matchups},
		nil,
	)
	if err != nil {
		t.Fatalf("BuildPageData: %v", err)
	}

	if pageData.SeasonCount != 1 {
		t.Fatalf("SeasonCount = %d, want 1", pageData.SeasonCount)
	}
	if pageData.OwnerCount != 4 {
		t.Fatalf("OwnerCount = %d, want 4", pageData.OwnerCount)
	}
	if pageData.MatchupCount != 6 {
		t.Fatalf("MatchupCount = %d, want 6", pageData.MatchupCount)
	}

	highest := requireHighlightCard(t, pageData.HighlightCards, "Highest weekly score")
	if highest.Owner != "Alice" || !nearlyEqual(highest.Value, 160, 0.001) {
		t.Fatalf("highest weekly score = %#v, want owner Alice and value 160", highest)
	}

	lowest := requireHighlightCard(t, pageData.HighlightCards, "Lowest weekly score")
	if lowest.Owner != "Dave" || !nearlyEqual(lowest.Value, 52, 0.001) {
		t.Fatalf("lowest weekly score = %#v, want owner Dave and value 52", lowest)
	}

	closest := requireHighlightCard(t, pageData.HighlightCards, "Closest win")
	if closest.Owner != "Carol" || !nearlyEqual(closest.Value, 0.3, 0.001) {
		t.Fatalf("closest win = %#v, want owner Carol and value 0.3", closest)
	}

	biggest := requireHighlightCard(t, pageData.HighlightCards, "Biggest blowout")
	if biggest.Owner != "Alice" || !nearlyEqual(biggest.Value, 90, 0.001) {
		t.Fatalf("biggest blowout = %#v, want owner Alice and value 90", biggest)
	}

	alice := requireOwnerTotal(t, pageData.OwnerTotals, "Alice")
	if alice.Titles != 0 || alice.PlayoffAppearances != 1 || alice.Wins != 10 || !nearlyEqual(alice.AveragePointsFor, 1600, 0.001) {
		t.Fatalf("Alice owner total = %#v, want titles=0 appearances=1 wins=10 averagePointsFor=1600", alice)
	}

	bob := requireOwnerTotal(t, pageData.OwnerTotals, "Bob")
	if bob.PlayoffAppearances != 1 {
		t.Fatalf("Bob playoff appearances = %d, want 1", bob.PlayoffAppearances)
	}

	carol := requireOwnerTotal(t, pageData.OwnerTotals, "Carol")
	if carol.PlayoffAppearances != 0 {
		t.Fatalf("Carol playoff appearances = %d, want 0", carol.PlayoffAppearances)
	}

	if len(pageData.PlayoffOwnerTotals) != 2 {
		t.Fatalf("len(PlayoffOwnerTotals) = %d, want 2", len(pageData.PlayoffOwnerTotals))
	}

	playoffAlice := requirePlayoffOwnerTotal(t, pageData.PlayoffOwnerTotals, "Alice")
	if playoffAlice.Appearances != 1 || playoffAlice.FinalsAppearances != 0 || playoffAlice.Wins != 2 || playoffAlice.Losses != 0 || playoffAlice.Titles != 0 || !nearlyEqual(playoffAlice.TitleConversion, 0, 0.001) {
		t.Fatalf("Alice playoff total = %#v, want appearances=1 finals=0 wins=2 losses=0 titles=0 conversion=0", playoffAlice)
	}

	playoffBob := requirePlayoffOwnerTotal(t, pageData.PlayoffOwnerTotals, "Bob")
	if playoffBob.Appearances != 1 || playoffBob.FinalsAppearances != 0 || playoffBob.Wins != 0 || playoffBob.Losses != 2 || !nearlyEqual(playoffBob.TitleConversion, 0, 0.001) {
		t.Fatalf("Bob playoff total = %#v, want appearances=1 finals=0 wins=0 losses=2 conversion=0", playoffBob)
	}

	playoffHighest := requireHighlightCard(t, pageData.PlayoffHighlightCards, "Highest playoff score")
	if playoffHighest.Owner != "Alice" || !nearlyEqual(playoffHighest.Value, 130, 0.001) {
		t.Fatalf("highest playoff score = %#v, want owner Alice and value 130", playoffHighest)
	}

	if len(pageData.ChampionshipHighlightCards) != 0 || len(pageData.Champions) != 0 {
		t.Fatalf("legacy matchup data invented a championship: cards=%#v champions=%#v", pageData.ChampionshipHighlightCards, pageData.Champions)
	}

	if len(pageData.BestRegularSeasons) == 0 || pageData.BestRegularSeasons[0].Owner != "Alice" {
		t.Fatalf("best regular seasons first row = %#v, want Alice first", pageData.BestRegularSeasons)
	}
	if len(pageData.RegularSeasonOwnerTotals) == 0 || pageData.RegularSeasonOwnerTotals[0].Owner != "Alice" {
		t.Fatalf("regular season totals first row = %#v, want Alice first", pageData.RegularSeasonOwnerTotals)
	}
}

func TestBuildPageDataCountsWinnersBracketByeAsPlayoffAppearance(t *testing.T) {
	league := db.GetAllLeaguesRow{ID: 2, LeagueId: 2024, Year: 2024}
	teams := []db.GetTeamsByLeagueYearRow{
		{Owners: "Alice", Wins: 11, Losses: 3, PointsFor: 1650, PointsAgainst: 1400, FinalStanding: 1},
		{Owners: "Bob", Wins: 9, Losses: 5, PointsFor: 1500, PointsAgainst: 1475, FinalStanding: 2},
		{Owners: "Carol", Wins: 8, Losses: 6, PointsFor: 1490, PointsAgainst: 1455, FinalStanding: 3},
		{Owners: "Dave", Wins: 4, Losses: 10, PointsFor: 1310, PointsAgainst: 1505, FinalStanding: 4},
	}
	matchups := []db.GetMatchupsByLeagueIdRow{
		byeMatchupRow(10, 14, 1, 118, true, "WINNERS_BRACKET", "Alice Aces", "Alice", 2024, 2),
		matchupRow(11, 14, 2, 3, 115, 100, true, "WINNERS_BRACKET", "Bob Bolts", "Bob", "Carol Caps", "Carol", 2024, 2),
		byeMatchupRow(12, 14, 4, 90, true, "LOSERS_BRACKET", "Dave Darts", "Dave", 2024, 2),
	}

	pageData, err := BuildPageData(
		[]db.GetAllLeaguesRow{league},
		map[int32][]db.GetTeamsByLeagueYearRow{2: teams},
		map[int32][]db.GetMatchupsByLeagueIdRow{2: matchups},
		nil,
	)
	if err != nil {
		t.Fatalf("BuildPageData: %v", err)
	}

	alice := requireOwnerTotal(t, pageData.OwnerTotals, "Alice")
	if alice.PlayoffAppearances != 1 {
		t.Fatalf("Alice playoff appearances = %d, want 1", alice.PlayoffAppearances)
	}
	bob := requireOwnerTotal(t, pageData.OwnerTotals, "Bob")
	if bob.PlayoffAppearances != 1 {
		t.Fatalf("Bob playoff appearances = %d, want 1", bob.PlayoffAppearances)
	}
	carol := requireOwnerTotal(t, pageData.OwnerTotals, "Carol")
	if carol.PlayoffAppearances != 1 {
		t.Fatalf("Carol playoff appearances = %d, want 1", carol.PlayoffAppearances)
	}
	dave := requireOwnerTotal(t, pageData.OwnerTotals, "Dave")
	if dave.PlayoffAppearances != 0 {
		t.Fatalf("Dave playoff appearances = %d, want 0", dave.PlayoffAppearances)
	}

	if _, ok := findPlayoffOwnerTotal(pageData.PlayoffOwnerTotals, "Alice"); !ok {
		t.Fatal("expected Alice to appear in playoff owner totals because a winners-bracket bye counts as an appearance")
	}
	if _, ok := findPlayoffOwnerTotal(pageData.PlayoffOwnerTotals, "Dave"); ok {
		t.Fatal("did not expect Dave in playoff owner totals because losers-bracket byes should not count as appearances")
	}
}

func TestBuildPageDataFromSeasonsMergesProvidersAndAliases(t *testing.T) {
	pageData := BuildPageDataFromSeasons(
		[]SeasonInput{
			{
				Year: 2022,
				Teams: []TeamInput{
					{Owner: "Alice ESPN", Wins: 10, Losses: 4, PointsFor: PointsFromWhole(1600), PointsAgainst: PointsFromWhole(1450), FinalStanding: 1},
					{Owner: "Bob", Wins: 8, Losses: 6, PointsFor: PointsFromWhole(1500), PointsAgainst: PointsFromWhole(1475), FinalStanding: 2},
				},
				Matchups: []MatchupInput{
					{Week: 14, HomePresent: true, AwayPresent: true, HomeOwner: "Alice ESPN", HomeTeamName: "Aces", HomeScore: PointsFromWhole(120), AwayOwner: "Bob", AwayTeamName: "Bolts", AwayScore: PointsFromWhole(100), IsPlayoff: true, IsChampionship: true, ChampionshipWinner: MatchupWinnerHome, MatchupType: "WINNERS_BRACKET"},
				},
			},
			{
				Year: 2023,
				Teams: []TeamInput{
					{Owner: "Alice Sleeper", Wins: 9, Losses: 5, PointsFor: mustPoints(t, "1550.8"), PointsAgainst: mustPoints(t, "1499.4"), FinalStanding: 2},
					{Owner: "Carol", Wins: 11, Losses: 3, PointsFor: mustPoints(t, "1700.2"), PointsAgainst: mustPoints(t, "1425.7"), FinalStanding: 1},
				},
				Matchups: []MatchupInput{
					{Week: 15, HomePresent: true, AwayPresent: true, HomeOwner: "Carol", HomeTeamName: "Comets", HomeScore: mustPoints(t, "130.2"), AwayOwner: "Alice Sleeper", AwayTeamName: "Aces", AwayScore: mustPoints(t, "128.1"), IsPlayoff: true, IsChampionship: true, ChampionshipWinner: MatchupWinnerHome, MatchupType: "WINNERS_BRACKET"},
				},
			},
		},
		map[string]string{
			"Alice ESPN":    "Alice",
			"Alice Sleeper": "Alice",
		},
	)

	if pageData.SeasonCount != 2 {
		t.Fatalf("SeasonCount = %d, want 2", pageData.SeasonCount)
	}
	if pageData.OwnerCount != 3 {
		t.Fatalf("OwnerCount = %d, want 3 after alias rollup", pageData.OwnerCount)
	}

	alice := requireOwnerTotal(t, pageData.OwnerTotals, "Alice")
	if alice.Seasons != 2 || alice.Wins != 19 || alice.PlayoffAppearances != 2 || alice.Titles != 1 {
		t.Fatalf("Alice owner total = %#v, want merged seasons/wins/playoff appearances/title", alice)
	}

	carolPlayoffs := requirePlayoffOwnerTotal(t, pageData.PlayoffOwnerTotals, "Carol")
	if carolPlayoffs.Appearances != 1 || carolPlayoffs.FinalsAppearances != 1 || carolPlayoffs.Titles != 1 || carolPlayoffs.Wins != 1 {
		t.Fatalf("Carol playoff total = %#v, want sleeper championship totals", carolPlayoffs)
	}

	if len(pageData.Champions) != 2 {
		t.Fatalf("len(Champions) = %d, want 2", len(pageData.Champions))
	}
	if pageData.Champions[0].Year != 2023 || pageData.Champions[0].Owner != "Carol" {
		t.Fatalf("newest champion = %#v, want Carol 2023 first", pageData.Champions[0])
	}
	if pageData.Champions[1].Year != 2022 || pageData.Champions[1].Owner != "Alice" {
		t.Fatalf("older champion = %#v, want Alice 2022 second", pageData.Champions[1])
	}
}

func TestBuildPageDataFromSeasonsHandlesSleeperLikePartialPlayoffData(t *testing.T) {
	pageData := BuildPageDataFromSeasons(
		[]SeasonInput{
			{
				Year: 2024,
				Teams: []TeamInput{
					{Owner: "Alice", Wins: 10, Losses: 4, PointsFor: mustPoints(t, "1600.5"), PointsAgainst: mustPoints(t, "1500.5"), FinalStanding: 1},
					{Owner: "Bob", Wins: 9, Losses: 5, PointsFor: mustPoints(t, "1510.9"), PointsAgainst: mustPoints(t, "1490.1"), FinalStanding: 2},
				},
				Matchups: []MatchupInput{
					{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeTeamName: "Aces", HomeScore: mustPoints(t, "108.4"), AwayOwner: "Bob", AwayTeamName: "Bolts", AwayScore: mustPoints(t, "101.2"), MatchupType: "REGULAR_SEASON"},
					{Week: 15, HomePresent: true, AwayPresent: false, HomeOwner: "Alice", HomeTeamName: "Aces", HomeScore: mustPoints(t, "118.4"), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				},
			},
		},
		nil,
	)

	if pageData.MatchupCount != 1 {
		t.Fatalf("MatchupCount = %d, want only played matchups counted", pageData.MatchupCount)
	}
	alice := requireOwnerTotal(t, pageData.OwnerTotals, "Alice")
	if alice.PlayoffAppearances != 1 {
		t.Fatalf("Alice playoff appearances = %d, want bye to count as an appearance", alice.PlayoffAppearances)
	}
	if len(pageData.Champions) != 0 {
		t.Fatalf("len(Champions) = %d, want no invented champion from partial data", len(pageData.Champions))
	}
}

func TestBuildPageDataHandlesEmptyInput(t *testing.T) {
	pageData, err := BuildPageData(nil, map[int32][]db.GetTeamsByLeagueYearRow{}, map[int32][]db.GetMatchupsByLeagueIdRow{}, nil)
	if err != nil {
		t.Fatalf("BuildPageData: %v", err)
	}

	if pageData.SeasonCount != 0 || pageData.OwnerCount != 0 || pageData.MatchupCount != 0 {
		t.Fatalf("empty page data counts = %#v, want all zero", pageData)
	}
	if len(pageData.HighlightCards) != 0 {
		t.Fatalf("len(HighlightCards) = %d, want 0", len(pageData.HighlightCards))
	}
	if len(pageData.PlayoffHighlightCards) != 0 {
		t.Fatalf("len(PlayoffHighlightCards) = %d, want 0", len(pageData.PlayoffHighlightCards))
	}
}

func TestParsePoints(t *testing.T) {
	tests := []struct {
		input string
		want  Points
		text  string
	}{
		{input: "0", want: 0, text: "0"},
		{input: "+1", want: 100, text: "1"},
		{input: "-1", want: -100, text: "-1"},
		{input: "12.3", want: 1230, text: "12.3"},
		{input: "12.34", want: 1234, text: "12.34"},
		{input: "-0.01", want: -1, text: "-0.01"},
		{input: "0001.20", want: 120, text: "1.2"},
		{input: "92233720368547758.07", want: Points(math.MaxInt64), text: "92233720368547758.07"},
		{input: "-92233720368547758.08", want: Points(math.MinInt64), text: "-92233720368547758.08"},
	}

	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			got, err := ParsePoints(test.input)
			if err != nil {
				t.Fatalf("ParsePoints(%q): %v", test.input, err)
			}
			if got != test.want {
				t.Fatalf("ParsePoints(%q) = %d, want %d", test.input, got, test.want)
			}
			if got.String() != test.text {
				t.Fatalf("ParsePoints(%q).String() = %q, want %q", test.input, got.String(), test.text)
			}
		})
	}
}

func TestParsePointsRejectsInvalidValues(t *testing.T) {
	invalid := []string{
		"",
		" ",
		" 1",
		"1 ",
		"+",
		"-",
		".1",
		"1.",
		"1.234",
		"1..2",
		"1e2",
		"NaN",
		"Inf",
		"--1",
		"92233720368547758.08",
		"-92233720368547758.09",
	}

	for _, input := range invalid {
		t.Run(input, func(t *testing.T) {
			if _, err := ParsePoints(input); err == nil {
				t.Fatalf("ParsePoints(%q) succeeded, want error", input)
			}
		})
	}
}

func TestPointsConversions(t *testing.T) {
	got, err := PointsFromFloat64(123.45)
	if err != nil {
		t.Fatalf("PointsFromFloat64(123.45): %v", err)
	}
	if got != 12345 || got.Float64() != 123.45 {
		t.Fatalf("PointsFromFloat64(123.45) = %d (%v), want 12345 (123.45)", got, got.Float64())
	}
	if got := PointsFromWhole(-12); got != -1200 || got.String() != "-12" {
		t.Fatalf("PointsFromWhole(-12) = %d (%q), want -1200 (-12)", got, got.String())
	}

	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1.234, math.MaxFloat64} {
		if _, err := PointsFromFloat64(value); err == nil {
			t.Fatalf("PointsFromFloat64(%v) succeeded, want error", value)
		}
	}
}

func TestBuildPageDataRejectsOverpreciseLegacyScores(t *testing.T) {
	league := db.GetAllLeaguesRow{ID: 7, Year: 2025}
	matchup := matchupRow(1, 1, 1, 2, 100.001, 99, false, "REGULAR_SEASON", "A", "Alice", "B", "Bob", 2025, 7)

	if _, err := BuildPageData(
		[]db.GetAllLeaguesRow{league},
		map[int32][]db.GetTeamsByLeagueYearRow{},
		map[int32][]db.GetMatchupsByLeagueIdRow{7: {matchup}},
		nil,
	); err == nil {
		t.Fatal("BuildPageData accepted an overprecise legacy score")
	}
}

func TestBuildPageDataFromSeasonsUsesExactSumsSortingAndMargins(t *testing.T) {
	pageData := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2023,
			Teams: []TeamInput{
				{Owner: "Alice", Wins: 8, Losses: 6, PointsFor: mustPoints(t, "1000.01"), PointsAgainst: mustPoints(t, "900.01")},
				{Owner: "Bob", Wins: 8, Losses: 6, PointsFor: mustPoints(t, "1000"), PointsAgainst: mustPoints(t, "900")},
			},
			Matchups: []MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeTeamName: "Aces", HomeScore: mustPoints(t, "100.01"), AwayOwner: "Bob", AwayTeamName: "Bolts", AwayScore: mustPoints(t, "100"), MatchupType: "REGULAR_SEASON"},
			},
		},
		{
			Year: 2024,
			Teams: []TeamInput{
				{Owner: "Alice", Wins: 8, Losses: 6, PointsFor: mustPoints(t, "1000.02"), PointsAgainst: mustPoints(t, "900.02")},
				{Owner: "Bob", Wins: 8, Losses: 6, PointsFor: mustPoints(t, "1000.04"), PointsAgainst: mustPoints(t, "900.04")},
			},
		},
	}, nil)

	alice := requireOwnerTotal(t, pageData.OwnerTotals, "Alice")
	if alice.PointsFor != mustPoints(t, "2000.03") || alice.PointsAgainst != mustPoints(t, "1800.03") {
		t.Fatalf("Alice exact totals = %s/%s, want 2000.03/1800.03", alice.PointsFor, alice.PointsAgainst)
	}
	bob := requireOwnerTotal(t, pageData.OwnerTotals, "Bob")
	if bob.PointsFor != mustPoints(t, "2000.04") {
		t.Fatalf("Bob exact PF = %s, want 2000.04", bob.PointsFor)
	}
	if pageData.RegularSeasonOwnerTotals[0].Owner != "Bob" {
		t.Fatalf("regular season points tiebreak leader = %q, want Bob", pageData.RegularSeasonOwnerTotals[0].Owner)
	}
	closest := requireHighlightCard(t, pageData.HighlightCards, "Closest win")
	if closest.Value != 0.01 {
		t.Fatalf("closest margin = %v, want 0.01", closest.Value)
	}
}

func TestBuildPageDataFromSeasonsRequiresExplicitChampionship(t *testing.T) {
	pageData := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2024,
			Teams: []TeamInput{
				{Owner: "Alice", PointsFor: PointsFromWhole(1)},
				{Owner: "Bob", PointsFor: PointsFromWhole(1)},
			},
			Matchups: []MatchupInput{
				{Week: 16, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeTeamName: "Aces", HomeScore: PointsFromWhole(130), AwayOwner: "Bob", AwayTeamName: "Bolts", AwayScore: PointsFromWhole(120), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
	}, nil)

	if len(pageData.Champions) != 0 {
		t.Fatalf("Champions = %#v, want none without IsChampionship", pageData.Champions)
	}
	if requireOwnerTotal(t, pageData.OwnerTotals, "Alice").Titles != 0 {
		t.Fatal("unmarked winners-bracket matchup awarded a title")
	}
}

func TestBuildPageDataFromSeasonsOfficialWinnerOverridesTiedScore(t *testing.T) {
	pageData := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2025,
			Teams: []TeamInput{
				{Owner: "Alice", PointsFor: PointsFromWhole(1)},
				{Owner: "Bob", PointsFor: PointsFromWhole(1)},
			},
			Matchups: []MatchupInput{
				{
					Week:               17,
					HomePresent:        true,
					AwayPresent:        true,
					HomeOwner:          "Alice",
					HomeTeamName:       "Aces",
					HomeScore:          mustPoints(t, "121.25"),
					AwayOwner:          "Bob",
					AwayTeamName:       "Bolts",
					AwayScore:          mustPoints(t, "121.25"),
					IsPlayoff:          true,
					IsChampionship:     true,
					ChampionshipWinner: MatchupWinnerAway,
					MatchupType:        "WINNERS_BRACKET",
				},
			},
		},
	}, nil)

	if len(pageData.Champions) != 1 || pageData.Champions[0].Owner != "Bob" {
		t.Fatalf("Champions = %#v, want official away winner Bob", pageData.Champions)
	}
	if pageData.Champions[0].WinningScore != mustPoints(t, "121.25") || pageData.Champions[0].LosingScore != mustPoints(t, "121.25") {
		t.Fatalf("championship tied scores = %#v, want exact 121.25 scores", pageData.Champions[0])
	}
	bob := requirePlayoffOwnerTotal(t, pageData.PlayoffOwnerTotals, "Bob")
	alice := requirePlayoffOwnerTotal(t, pageData.PlayoffOwnerTotals, "Alice")
	if bob.Titles != 1 || bob.Wins != 1 || bob.FinalsAppearances != 1 || alice.Losses != 1 || alice.FinalsAppearances != 1 {
		t.Fatalf("official tied result totals: Bob=%#v Alice=%#v", bob, alice)
	}
	closest := requireHighlightCard(t, pageData.ChampionshipHighlightCards, "Closest championship win")
	if closest.Owner != "Bob" || closest.Value != 0 {
		t.Fatalf("official tied championship record = %#v, want Bob with zero-point margin", closest)
	}
}

func TestBuildPageDataFromSeasonsCountsAllWinnersBracketRoundsOnce(t *testing.T) {
	pageData := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2025,
			Teams: []TeamInput{
				{Owner: "Alice"}, {Owner: "Bob"}, {Owner: "Carol"}, {Owner: "Dave"}, {Owner: "Eve"},
			},
			Matchups: []MatchupInput{
				{Week: 14, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: PointsFromWhole(100), AwayOwner: "Bob", AwayScore: PointsFromWhole(90), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				{Week: 15, HomePresent: true, AwayPresent: true, HomeOwner: "Carol", HomeScore: PointsFromWhole(110), AwayOwner: "Alice", AwayScore: PointsFromWhole(105), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				{Week: 16, HomePresent: true, HomeOwner: "Dave", HomeScore: PointsFromWhole(115), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
				{Week: 16, HomePresent: true, HomeOwner: "Eve", HomeScore: PointsFromWhole(80), IsPlayoff: true, MatchupType: "LOSERS_BRACKET"},
			},
		},
	}, nil)

	for _, owner := range []string{"Alice", "Bob", "Carol", "Dave"} {
		if got := requireOwnerTotal(t, pageData.OwnerTotals, owner).PlayoffAppearances; got != 1 {
			t.Fatalf("%s playoff appearances = %d, want 1", owner, got)
		}
	}
	if got := requireOwnerTotal(t, pageData.OwnerTotals, "Eve").PlayoffAppearances; got != 0 {
		t.Fatalf("Eve playoff appearances = %d, want 0", got)
	}
}

func TestBuildPageDataFromSeasonsByeDoesNotCreatePlayedResultOrRecord(t *testing.T) {
	pageData := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year:  2025,
			Teams: []TeamInput{{Owner: "Alice"}},
			Matchups: []MatchupInput{
				{Week: 14, HomePresent: true, HomeOwner: "Alice", HomeTeamName: "Aces", HomeScore: PointsFromWhole(125), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
	}, nil)

	if pageData.MatchupCount != 0 {
		t.Fatalf("MatchupCount = %d, want 0 for a bye", pageData.MatchupCount)
	}
	// Aggregate leader cards still exist because a team exists; no score record cards may exist.
	for _, card := range append(pageData.HighlightCards, pageData.PlayoffHighlightCards...) {
		if card.Year != 0 {
			t.Fatalf("bye created game record card %#v", card)
		}
	}
	playoff := requirePlayoffOwnerTotal(t, pageData.PlayoffOwnerTotals, "Alice")
	if playoff.Appearances != 1 || playoff.Wins != 0 || playoff.Losses != 0 {
		t.Fatalf("bye playoff totals = %#v, want appearance only", playoff)
	}
}

func TestBuildPageDataFromSeasonsNormalizesAliasesOnceWithoutMutation(t *testing.T) {
	seasons := []SeasonInput{
		{
			Year: 2025,
			Teams: []TeamInput{
				{Owner: "  Alice Old  ", PointsFor: mustPoints(t, "100.01")},
				{Owner: "Bob", PointsFor: mustPoints(t, "99.99")},
			},
			Matchups: []MatchupInput{
				{Week: 17, HomePresent: true, AwayPresent: true, HomeOwner: "  Alice Old  ", HomeScore: PointsFromWhole(100), AwayOwner: "Bob", AwayScore: PointsFromWhole(90), IsPlayoff: true, IsChampionship: true, ChampionshipWinner: MatchupWinnerHome, MatchupType: "WINNERS_BRACKET"},
			},
		},
	}
	beforeTeams := append([]TeamInput(nil), seasons[0].Teams...)
	beforeMatchups := append([]MatchupInput(nil), seasons[0].Matchups...)

	pageData := BuildPageDataFromSeasons(seasons, map[string]string{
		"Alice Old": "Alice",
		"Alice":     "Wrong second alias",
	})

	if !reflect.DeepEqual(seasons[0].Teams, beforeTeams) || !reflect.DeepEqual(seasons[0].Matchups, beforeMatchups) {
		t.Fatalf("BuildPageDataFromSeasons mutated caller input: %#v", seasons)
	}
	if pageData.OwnerCount != 2 || requireOwnerTotal(t, pageData.OwnerTotals, "Alice").Titles != 1 {
		t.Fatalf("canonical Alice total missing or incorrect: %#v", pageData.OwnerTotals)
	}
	if _, ok := findOwnerTotal(pageData.OwnerTotals, "Wrong second alias"); ok {
		t.Fatalf("aliases were applied more than once: %#v", pageData.OwnerTotals)
	}
	if len(pageData.Champions) != 1 || pageData.Champions[0].Owner != "Alice" {
		t.Fatalf("champion identity = %#v, want canonical Alice", pageData.Champions)
	}
}

func matchupRow(id, week, homeID, awayID int32, homeScore, awayScore float64, isPlayoff bool, matchupType, homeTeamName, homeOwner, awayTeamName, awayOwner string, year, leagueID int32) db.GetMatchupsByLeagueIdRow {
	return db.GetMatchupsByLeagueIdRow{
		ID:             id,
		Week:           week,
		HomeTeamID:     validID(homeID),
		AwayTeamID:     validID(awayID),
		HomeScore:      homeScore,
		AwayScore:      awayScore,
		IsPlayoff:      isPlayoff,
		MatchupType:    matchupType,
		HomeTeamName:   homeTeamName,
		HomeTeamOwners: homeOwner,
		AwayTeamName:   awayTeamName,
		AwayTeamOwners: awayOwner,
		LeagueYear:     year,
		LeagueId:       leagueID,
	}
}

func byeMatchupRow(id, week, homeID int32, homeScore float64, isPlayoff bool, matchupType, homeTeamName, homeOwner string, year, leagueID int32) db.GetMatchupsByLeagueIdRow {
	return db.GetMatchupsByLeagueIdRow{
		ID:             id,
		Week:           week,
		HomeTeamID:     validID(homeID),
		AwayTeamID:     sql.NullInt32{},
		HomeScore:      homeScore,
		AwayScore:      0,
		IsPlayoff:      isPlayoff,
		MatchupType:    matchupType,
		HomeTeamName:   homeTeamName,
		HomeTeamOwners: homeOwner,
		AwayTeamName:   "",
		AwayTeamOwners: "",
		LeagueYear:     year,
		LeagueId:       leagueID,
	}
}

func validID(id int32) sql.NullInt32 {
	return sql.NullInt32{Int32: id, Valid: true}
}

func requireHighlightCard(t *testing.T, cards []HighlightCard, label string) HighlightCard {
	t.Helper()
	for _, card := range cards {
		if card.Label == label {
			return card
		}
	}
	t.Fatalf("missing highlight card %q in %#v", label, cards)
	return HighlightCard{}
}

func requireOwnerTotal(t *testing.T, totals []OwnerTotal, owner string) OwnerTotal {
	t.Helper()
	total, ok := findOwnerTotal(totals, owner)
	if ok {
		return total
	}
	t.Fatalf("missing owner total %q in %#v", owner, totals)
	return OwnerTotal{}
}

func findOwnerTotal(totals []OwnerTotal, owner string) (OwnerTotal, bool) {
	for _, total := range totals {
		if total.Owner == owner {
			return total, true
		}
	}
	return OwnerTotal{}, false
}

func requirePlayoffOwnerTotal(t *testing.T, totals []PlayoffOwnerTotal, owner string) PlayoffOwnerTotal {
	t.Helper()
	total, ok := findPlayoffOwnerTotal(totals, owner)
	if !ok {
		t.Fatalf("missing playoff owner total %q in %#v", owner, totals)
	}
	return total
}

func findPlayoffOwnerTotal(totals []PlayoffOwnerTotal, owner string) (PlayoffOwnerTotal, bool) {
	for _, total := range totals {
		if total.Owner == owner {
			return total, true
		}
	}
	return PlayoffOwnerTotal{}, false
}

func nearlyEqual(a, b, tolerance float64) bool {
	return math.Abs(a-b) <= tolerance
}

func mustPoints(t *testing.T, value string) Points {
	t.Helper()
	points, err := ParsePoints(value)
	if err != nil {
		t.Fatalf("ParsePoints(%q): %v", value, err)
	}
	return points
}

func TestHeadToHeadCountsRegularSeasonAndWinnersBracketOnly(t *testing.T) {
	seasons := []SeasonInput{
		{
			Year: 2021,
			Teams: []TeamInput{
				{Owner: "Alice ESPN", Wins: 1, Losses: 0, PointsFor: mustPoints(t, "100"), PointsAgainst: mustPoints(t, "90"), FinalStanding: 1},
				{Owner: "Bob ESPN", Wins: 0, Losses: 1, PointsFor: mustPoints(t, "90"), PointsAgainst: mustPoints(t, "100"), FinalStanding: 2},
				{Owner: "Carol", Wins: 0, Losses: 0, PointsFor: mustPoints(t, "0"), PointsAgainst: mustPoints(t, "0"), FinalStanding: 3},
			},
			Matchups: []MatchupInput{
				// Regular season win for Alice.
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice ESPN", HomeScore: mustPoints(t, "120"), AwayOwner: "Bob ESPN", AwayScore: mustPoints(t, "100")},
				// Regular season tie.
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Alice ESPN", HomeScore: mustPoints(t, "105"), AwayOwner: "Bob ESPN", AwayScore: mustPoints(t, "105")},
				// Winners bracket championship tie decided by official winner.
				{Week: 16, HomePresent: true, AwayPresent: true, HomeOwner: "Alice ESPN", HomeScore: mustPoints(t, "110"), AwayOwner: "Bob ESPN", AwayScore: mustPoints(t, "110"), IsPlayoff: true, IsChampionship: true, ChampionshipWinner: MatchupWinnerHome, MatchupType: "WINNERS_BRACKET"},
				// Losers/consolation bracket should be excluded from H2H.
				{Week: 16, HomePresent: true, AwayPresent: true, HomeOwner: "Carol", HomeScore: mustPoints(t, "130"), AwayOwner: "Bob ESPN", AwayScore: mustPoints(t, "80"), IsPlayoff: true, MatchupType: "LOSERS_BRACKET"},
				// BYE week should be excluded.
				{Week: 15, HomePresent: true, AwayPresent: false, HomeOwner: "Alice ESPN", HomeScore: mustPoints(t, "100"), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
		{
			Year: 2022,
			Teams: []TeamInput{
				{Owner: "Alice Sleeper", Wins: 0, Losses: 1, PointsFor: mustPoints(t, "90"), PointsAgainst: mustPoints(t, "120"), FinalStanding: 2},
				{Owner: "Bob Sleeper", Wins: 1, Losses: 0, PointsFor: mustPoints(t, "120"), PointsAgainst: mustPoints(t, "90"), FinalStanding: 1},
			},
			Matchups: []MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice Sleeper", HomeScore: mustPoints(t, "90"), AwayOwner: "Bob Sleeper", AwayScore: mustPoints(t, "120")},
			},
		},
	}
	aliases := map[string]string{
		"Alice ESPN":    "Alice",
		"Alice Sleeper": "Alice",
		"Bob ESPN":      "Bob",
		"Bob Sleeper":   "Bob",
	}

	page := BuildPageDataFromSeasons(seasons, aliases)
	aliceProfile, ok := page.FindOwnerProfile("alice")
	if !ok {
		t.Fatal("expected FindOwnerProfile(alice) to succeed case-insensitively")
	}
	var vsBob HeadToHeadCell
	for _, cell := range aliceProfile.HeadToHead {
		if cell.Opponent == "Bob" {
			vsBob = cell
		}
		if cell.Opponent == "Carol" {
			t.Fatalf("unexpected losers-bracket opponent Carol in Alice H2H: %+v", cell)
		}
	}
	if vsBob.Wins != 2 || vsBob.Losses != 1 || vsBob.Ties != 1 || vsBob.Games != 4 {
		t.Fatalf("Alice vs Bob = %+v; want 2-1-1 (4 games)", vsBob)
	}
	if vsBob.PlayoffWins != 1 || vsBob.PlayoffLosses != 0 {
		t.Fatalf("Alice playoff split vs Bob = %d-%d; want 1-0", vsBob.PlayoffWins, vsBob.PlayoffLosses)
	}
	if vsBob.PointsFor.String() != "425" || vsBob.PointsAgainst.String() != "435" {
		t.Fatalf("Alice vs Bob points = %s-%s; want 425-435", vsBob.PointsFor, vsBob.PointsAgainst)
	}

	// Matrix symmetry check.
	bobProfile, ok := page.FindOwnerProfile("Bob")
	if !ok {
		t.Fatal("expected Bob profile")
	}
	if len(bobProfile.HeadToHead) != 1 || bobProfile.HeadToHead[0].Opponent != "Alice" || bobProfile.HeadToHead[0].Wins != 1 || bobProfile.HeadToHead[0].Losses != 2 || bobProfile.HeadToHead[0].Ties != 1 {
		t.Fatalf("Bob H2H = %+v; want 1-2-1 vs Alice", bobProfile.HeadToHead)
	}
}

func TestOwnerProfilesIncludeAllSeasonsRecordsAndRivals(t *testing.T) {
	seasons := make([]SeasonInput, 0, 12)
	for year := 2013; year < 2025; year++ {
		seasons = append(seasons, SeasonInput{
			Year: year,
			Teams: []TeamInput{
				{Owner: "Alice", Wins: 8, Losses: 6, FinalStanding: 1, PointsFor: mustPoints(t, "1200"), PointsAgainst: mustPoints(t, "1100")},
				{Owner: "Bob", Wins: 6, Losses: 8, FinalStanding: 2, PointsFor: mustPoints(t, "1100"), PointsAgainst: mustPoints(t, "1200")},
				{Owner: "Carol", Wins: 7, Losses: 7, FinalStanding: 3, PointsFor: mustPoints(t, "1150"), PointsAgainst: mustPoints(t, "1150")},
			},
			Matchups: []MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: mustPoints(t, "130"), AwayOwner: "Bob", AwayScore: mustPoints(t, "100")},
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: mustPoints(t, "90"), AwayOwner: "Carol", AwayScore: mustPoints(t, "140")},
			},
		})
	}

	page := BuildPageDataFromSeasons(seasons, nil)
	alice, ok := page.FindOwnerProfile("Alice")
	if !ok {
		t.Fatal("missing Alice profile")
	}
	if len(alice.Seasons) != 12 {
		t.Fatalf("len(alice.Seasons) = %d; want all 12 seasons uncapped", len(alice.Seasons))
	}
	if alice.Seasons[0].Year != 2024 || alice.Seasons[11].Year != 2013 {
		t.Fatalf("seasons order = %d..%d; want 2024..2013", alice.Seasons[0].Year, alice.Seasons[11].Year)
	}
	if alice.FavoriteOpponent == nil || alice.FavoriteOpponent.Opponent != "Bob" {
		t.Fatalf("FavoriteOpponent = %+v; want Bob", alice.FavoriteOpponent)
	}
	if alice.Nemesis == nil || alice.Nemesis.Opponent != "Carol" {
		t.Fatalf("Nemesis = %+v; want Carol", alice.Nemesis)
	}
	if alice.BestWeek == nil || alice.BestWeek.Value != 130 || alice.WorstWeek == nil || alice.WorstWeek.Value != 90 {
		t.Fatalf("Best/Worst week = (%+v, %+v); want 130/90", alice.BestWeek, alice.WorstWeek)
	}
	if alice.BiggestWin == nil || alice.BiggestWin.Value != 30 {
		t.Fatalf("BiggestWin = %+v; want 30", alice.BiggestWin)
	}
}

func TestRivalryHighlightsDeterministic(t *testing.T) {
	seasons := []SeasonInput{
		{
			Year: 2024,
			Teams: []TeamInput{
				{Owner: "Alice", Wins: 3, Losses: 0},
				{Owner: "Bob", Wins: 2, Losses: 2},
				{Owner: "Carol", Wins: 1, Losses: 4},
			},
			Matchups: []MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: mustPoints(t, "120"), AwayOwner: "Carol", AwayScore: mustPoints(t, "80")},
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: mustPoints(t, "125"), AwayOwner: "Carol", AwayScore: mustPoints(t, "90")},
				{Week: 3, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: mustPoints(t, "115"), AwayOwner: "Carol", AwayScore: mustPoints(t, "100")},
				{Week: 4, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeScore: mustPoints(t, "105"), AwayOwner: "Carol", AwayScore: mustPoints(t, "100")},
				{Week: 5, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeScore: mustPoints(t, "99"), AwayOwner: "Carol", AwayScore: mustPoints(t, "102")},
				{Week: 6, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeScore: mustPoints(t, "101"), AwayOwner: "Carol", AwayScore: mustPoints(t, "99")},
				{Week: 7, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeScore: mustPoints(t, "98"), AwayOwner: "Carol", AwayScore: mustPoints(t, "104")},
			},
		},
	}

	page1 := BuildPageDataFromSeasons(seasons, nil)
	page2 := BuildPageDataFromSeasons(seasons, nil)
	if len(page1.RivalryHighlights) != 3 {
		t.Fatalf("len(RivalryHighlights) = %d; want 3", len(page1.RivalryHighlights))
	}
	for i := range page1.RivalryHighlights {
		if page1.RivalryHighlights[i] != page2.RivalryHighlights[i] {
			t.Fatalf("non-deterministic rivalry highlight at %d: %+v vs %+v", i, page1.RivalryHighlights[i], page2.RivalryHighlights[i])
		}
	}
	if page1.RivalryHighlights[0].Label != "Most played rivalry" || page1.RivalryHighlights[0].Summary != "4 games" {
		t.Fatalf("most played = %+v; want Bob vs Carol 4 games", page1.RivalryHighlights[0])
	}
	if page1.RivalryHighlights[1].Label != "Most lopsided rivalry" || page1.RivalryHighlights[1].OwnerA != "Alice" {
		t.Fatalf("most lopsided = %+v; want Alice vs Carol", page1.RivalryHighlights[1])
	}
	if page1.RivalryHighlights[2].Label != "Closest rivalry" || page1.RivalryHighlights[2].Summary != "2-2" {
		t.Fatalf("closest = %+v; want 2-2", page1.RivalryHighlights[2])
	}
}

func TestFindOwnerProfileResolvesNormalizedNamesAliasesAndAlternateNames(t *testing.T) {
	page := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2024,
			Teams: []TeamInput{
				{
					Owner:          "owner-1001",
					AlternateNames: []string{"WLee", "wlee_user"},
					Wins:           10,
					Losses:         4,
					FinalStanding:  1,
					PointsFor:      PointsFromWhole(1500),
					PointsAgainst:  PointsFromWhole(1300),
				},
				{
					Owner:         "Eric  Gineros",
					Wins:          7,
					Losses:        7,
					FinalStanding: 2,
				},
			},
		},
	}, map[string]string{
		"owner-1001": "Wally Leecock",
		"Old Name":   "Wally Leecock",
	})

	for _, query := range []string{"Wally Leecock", "wally leecock", "Wally   Leecock", "Old Name", "WLee", "wlee", "wlee_user", "owner-1001"} {
		profile, ok := page.FindOwnerProfile(query)
		if !ok || profile.Owner != "Wally Leecock" {
			t.Fatalf("FindOwnerProfile(%q) = (%q, %v); want (Wally Leecock, true)", query, profile.Owner, ok)
		}
	}
	if profile, ok := page.FindOwnerProfile("Eric  Gineros"); !ok || profile.Owner != "Eric Gineros" {
		t.Fatalf("FindOwnerProfile(Eric  Gineros) = (%q, %v); want (Eric Gineros, true)", profile.Owner, ok)
	}
	if _, ok := page.FindOwnerProfile("Unknown Person"); ok {
		t.Fatal("expected Unknown Person lookup to return false")
	}
}

func TestOwnerFallbackResolutionAcrossSeasonsAndAliases(t *testing.T) {
	t.Run("unmapped owner_id falls back to latest display name and preserves raw ID lookup", func(t *testing.T) {
		page := BuildPageDataFromSeasons([]SeasonInput{
			{
				Year: 2024,
				Teams: []TeamInput{
					{Owner: "1397694491007188992", FallbackOwner: "OldNick", AlternateNames: []string{"OldNick", "nick_user"}, Wins: 8, Losses: 6, FinalStanding: 2},
					{Owner: "owner-2", FallbackOwner: "Rival", AlternateNames: []string{"Rival"}, Wins: 10, Losses: 4, FinalStanding: 1},
				},
				Matchups: []MatchupInput{
					{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "1397694491007188992", HomeFallbackOwner: "OldNick", HomeScore: PointsFromWhole(110), AwayOwner: "owner-2", AwayFallbackOwner: "Rival", AwayScore: PointsFromWhole(100)},
				},
			},
			{
				Year: 2025,
				Teams: []TeamInput{
					{Owner: "1397694491007188992", FallbackOwner: "NewNick", AlternateNames: []string{"NewNick", "nick_user"}, Wins: 11, Losses: 3, FinalStanding: 1},
					{Owner: "owner-2", FallbackOwner: "Rival", AlternateNames: []string{"Rival"}, Wins: 9, Losses: 5, FinalStanding: 2},
				},
				Matchups: []MatchupInput{
					{Week: 17, HomePresent: true, AwayPresent: true, HomeOwner: "1397694491007188992", HomeFallbackOwner: "NewNick", HomeScore: PointsFromWhole(140), AwayOwner: "owner-2", AwayFallbackOwner: "Rival", AwayScore: PointsFromWhole(120), IsPlayoff: true, IsChampionship: true, ChampionshipWinner: MatchupWinnerHome, MatchupType: "WINNERS_BRACKET"},
				},
			},
		}, nil)

		if _, ok := findOwnerTotal(page.OwnerTotals, "1397694491007188992"); ok {
			t.Fatalf("raw owner_id should not appear in OwnerTotals: %#v", page.OwnerTotals)
		}
		if _, ok := findOwnerTotal(page.OwnerTotals, "OldNick"); ok {
			t.Fatalf("stale FallbackOwner should merge into latest name: %#v", page.OwnerTotals)
		}
		nick := requireOwnerTotal(t, page.OwnerTotals, "NewNick")
		if nick.Seasons != 2 || nick.Wins != 19 || nick.Titles != 1 {
			t.Fatalf("NewNick total = %#v; want 2 seasons, 19 wins, 1 title", nick)
		}
		if len(page.Champions) != 1 || page.Champions[0].Owner != "NewNick" {
			t.Fatalf("Champions = %#v; want NewNick", page.Champions)
		}
		profile, ok := page.FindOwnerProfile("1397694491007188992")
		if !ok || profile.Owner != "NewNick" {
			t.Fatalf("FindOwnerProfile(raw id) = (%q, %v); want (NewNick, true)", profile.Owner, ok)
		}
		if len(profile.HeadToHead) != 1 || profile.HeadToHead[0].Opponent != "Rival" || profile.HeadToHead[0].Wins != 2 {
			t.Fatalf("NewNick H2H = %#v; want 2 wins vs Rival", profile.HeadToHead)
		}
	})

	t.Run("explicit owner_id alias beats fallback and alternate name alias resolves across seasons", func(t *testing.T) {
		page := BuildPageDataFromSeasons([]SeasonInput{
			{
				Year: 2024,
				Teams: []TeamInput{
					{Owner: "id-explicit", FallbackOwner: "DisplayIgnored", AlternateNames: []string{"DisplayIgnored"}, Wins: 1, Losses: 0},
					{Owner: "id-alt", FallbackOwner: "AltOld", AlternateNames: []string{"AltOld"}, Wins: 0, Losses: 1},
				},
			},
			{
				Year: 2025,
				Teams: []TeamInput{
					{Owner: "id-alt", FallbackOwner: "AltMatch", AlternateNames: []string{"AltMatch", "alt_user"}, Wins: 1, Losses: 0},
				},
			},
		}, map[string]string{
			"id-explicit":    "Explicit Canonical",
			"DisplayIgnored": "Wrong Alias",
			"alt_user":       "Alt Canonical",
		})

		requireOwnerTotal(t, page.OwnerTotals, "Explicit Canonical")
		alt := requireOwnerTotal(t, page.OwnerTotals, "Alt Canonical")
		if alt.Seasons != 2 {
			t.Fatalf("Alt Canonical seasons = %d; want 2", alt.Seasons)
		}
	})

	t.Run("empty fallback retains raw owner_id", func(t *testing.T) {
		page := BuildPageDataFromSeasons([]SeasonInput{
			{
				Year: 2025,
				Teams: []TeamInput{
					{Owner: "999000111222333444", Wins: 5, Losses: 9},
				},
			},
		}, nil)

		requireOwnerTotal(t, page.OwnerTotals, "999000111222333444")
	})
}

func TestDualOwnerTeamCreditsBothCoOwnersWithoutDuplicatingLeagueRecords(t *testing.T) {
	seasons := []SeasonInput{
		{
			Year: 2019,
			Teams: []TeamInput{
				{
					Owner:         "Robert Litts, Nate Geraci",
					Wins:          11,
					Losses:        2,
					FinalStanding: 1,
					PointsFor:     PointsFromWhole(1650),
					PointsAgainst: PointsFromWhole(1400),
				},
				{
					Owner:         "Opponent A",
					Wins:          8,
					Losses:        5,
					FinalStanding: 2,
					PointsFor:     PointsFromWhole(1450),
					PointsAgainst: PointsFromWhole(1500),
				},
			},
			Matchups: []MatchupInput{
				{
					Week:               16,
					HomePresent:        true,
					AwayPresent:        true,
					HomeOwner:          "Robert Litts, Nate Geraci",
					HomeTeamName:       "The Lord Is My Shepard",
					HomeScore:          PointsFromWhole(150),
					AwayOwner:          "Opponent A",
					AwayTeamName:       "Opp Squad",
					AwayScore:          PointsFromWhole(120),
					IsPlayoff:          true,
					IsChampionship:     true,
					ChampionshipWinner: MatchupWinnerHome,
					MatchupType:        "WINNERS_BRACKET",
				},
			},
		},
		{
			Year: 2020,
			Teams: []TeamInput{
				{Owner: "Robert Litts", Wins: 8, Losses: 5, FinalStanding: 2, PointsFor: PointsFromWhole(1500), PointsAgainst: PointsFromWhole(1450)},
				{Owner: "Nathanael Geraci", Wins: 7, Losses: 6, FinalStanding: 3, PointsFor: PointsFromWhole(1420), PointsAgainst: PointsFromWhole(1430)},
			},
		},
	}

	aliases := map[string]string{
		"Robert Litts, Nate Geraci": "Robert Litts, Nate Geraci",
		"Nate Geraci":               "Nathanael Geraci",
	}

	page := BuildPageDataFromSeasons(seasons, aliases)
	if !page.HasCoOwnedSeasons {
		t.Fatal("expected HasCoOwnedSeasons=true")
	}
	for _, banned := range []string{"Robert Litts, Nate Geraci", "Robert Litts, Nathanael Geraci", "Nate Geraci"} {
		if _, ok := findOwnerTotal(page.OwnerTotals, banned); ok {
			t.Fatalf("unexpected combined/unaliased owner %q in OwnerTotals: %#v", banned, page.OwnerTotals)
		}
		if _, ok := findPlayoffOwnerTotal(page.PlayoffOwnerTotals, banned); ok {
			t.Fatalf("unexpected combined/unaliased owner %q in PlayoffOwnerTotals: %#v", banned, page.PlayoffOwnerTotals)
		}
		for _, h := range page.HeadToHeadOwners {
			if h == banned {
				t.Fatalf("unexpected combined/unaliased owner %q in HeadToHeadOwners: %#v", banned, page.HeadToHeadOwners)
			}
		}
	}

	rob := requireOwnerTotal(t, page.OwnerTotals, "Robert Litts")
	nate := requireOwnerTotal(t, page.OwnerTotals, "Nathanael Geraci")
	if rob.Seasons != 2 || rob.Titles != 1 || rob.PlayoffAppearances != 1 || rob.Wins != 19 {
		t.Fatalf("Robert Litts total = %#v; want 2 seasons, 1 title, 1 playoff app, 19 wins", rob)
	}
	if nate.Seasons != 2 || nate.Titles != 1 || nate.PlayoffAppearances != 1 || nate.Wins != 18 {
		t.Fatalf("Nathanael Geraci total = %#v; want 2 seasons, 1 title, 1 playoff app, 18 wins", nate)
	}
	robPO := requirePlayoffOwnerTotal(t, page.PlayoffOwnerTotals, "Robert Litts")
	natePO := requirePlayoffOwnerTotal(t, page.PlayoffOwnerTotals, "Nathanael Geraci")
	if robPO.FinalsAppearances != 1 || robPO.Wins != 1 || robPO.Titles != 1 {
		t.Fatalf("Robert Litts playoff = %#v; want 1 finals, 1 win, 1 title", robPO)
	}
	if natePO.FinalsAppearances != 1 || natePO.Wins != 1 || natePO.Titles != 1 {
		t.Fatalf("Nathanael Geraci playoff = %#v; want 1 finals, 1 win, 1 title", natePO)
	}

	robProf, ok := page.FindOwnerProfile("Robert Litts")
	if !ok || robProf.BestWeek == nil || robProf.BestWeek.Value != 150 || robProf.BiggestWin == nil || robProf.BiggestWin.Value != 30 {
		t.Fatalf("Robert Litts profile records = %+v", robProf)
	}
	if len(robProf.Seasons) != 2 || robProf.Seasons[1].Year != 2019 || !reflect.DeepEqual(robProf.Seasons[1].CoOwners, []string{"Nathanael Geraci"}) {
		t.Fatalf("Robert Litts 2019 CoOwners = %#v", robProf.Seasons)
	}
	if len(robProf.HeadToHead) != 1 || robProf.HeadToHead[0].Opponent != "Opponent A" || robProf.HeadToHead[0].PlayoffWins != 1 {
		t.Fatalf("Robert Litts H2H = %#v", robProf.HeadToHead)
	}

	nateProf, ok := page.FindOwnerProfile("Nate Geraci")
	if !ok || nateProf.Owner != "Nathanael Geraci" {
		t.Fatalf("FindOwnerProfile(Nate Geraci) = (%q, %v); want Nathanael Geraci", nateProf.Owner, ok)
	}
	if len(nateProf.Seasons) != 2 || nateProf.Seasons[1].Year != 2019 || !reflect.DeepEqual(nateProf.Seasons[1].CoOwners, []string{"Robert Litts"}) {
		t.Fatalf("Nathanael Geraci 2019 CoOwners = %#v", nateProf.Seasons)
	}

	oppProf, ok := page.FindOwnerProfile("Opponent A")
	if !ok || len(oppProf.HeadToHead) != 2 {
		t.Fatalf("Opponent A H2H = %#v; want 2 individual entries (Robert, Nathanael)", oppProf.HeadToHead)
	}

	if len(page.Champions) != 1 || page.Champions[0].Owner != "Robert Litts, Nathanael Geraci" {
		t.Fatalf("Champions = %#v; want single 2019 entry with both names", page.Champions)
	}
	count2019 := 0
	for _, s := range page.BestRegularSeasons {
		if s.Year == 2019 && s.FinalStanding == 1 {
			count2019++
		}
	}
	if count2019 != 1 {
		t.Fatalf("2019 champion count in BestRegularSeasons = %d; want 1", count2019)
	}
}

func TestBuildPageDataAllPlayLuckVolatilityAndStreaks(t *testing.T) {
	page := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2025,
			Teams: []TeamInput{
				{Owner: "Dominant"},
				{Owner: "Robbed"},
				{Owner: "Lucky"},
				{Owner: "Cellar"},
			},
			Matchups: []MatchupInput{
				// Week 1: Dominant (140) beats Robbed (130); Lucky (90) beats Cellar (80)
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Dominant", HomeScore: PointsFromWhole(140), AwayOwner: "Robbed", AwayScore: PointsFromWhole(130)},
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Lucky", HomeScore: PointsFromWhole(90), AwayOwner: "Cellar", AwayScore: PointsFromWhole(80)},
				// Week 2: Dominant (150) beats Robbed (120); Lucky (85) beats Cellar (70)
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Dominant", HomeScore: PointsFromWhole(150), AwayOwner: "Robbed", AwayScore: PointsFromWhole(120)},
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Lucky", HomeScore: PointsFromWhole(85), AwayOwner: "Cellar", AwayScore: PointsFromWhole(70)},
				// Week 3: Robbed (160) beats Dominant (110); Cellar (100) beats Lucky (80)
				{Week: 3, HomePresent: true, AwayPresent: true, HomeOwner: "Robbed", HomeScore: PointsFromWhole(160), AwayOwner: "Dominant", AwayScore: PointsFromWhole(110)},
				{Week: 3, HomePresent: true, AwayPresent: true, HomeOwner: "Cellar", HomeScore: PointsFromWhole(100), AwayOwner: "Lucky", AwayScore: PointsFromWhole(80)},
				// Playoff game must NOT affect regular-season All-Play, luck, or streaks.
				{Week: 15, HomePresent: true, AwayPresent: true, HomeOwner: "Dominant", HomeScore: PointsFromWhole(200), AwayOwner: "Lucky", AwayScore: PointsFromWhole(50), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
	}, nil)

	if len(page.LuckAndStreaks) != 4 {
		t.Fatalf("len(LuckAndStreaks) = %d; want 4", len(page.LuckAndStreaks))
	}
	byOwner := make(map[string]OwnerLuckAndStreaks, len(page.LuckAndStreaks))
	for _, r := range page.LuckAndStreaks {
		byOwner[r.Owner] = r
	}

	// Robbed scored 2nd best wk 1 & 2, 1st best wk 3 -> All-Play 7-2 (0.7778), exp 2.333, actual 1-2 (-1.333 luck)
	robbed := byOwner["Robbed"]
	if robbed.AllPlayWins != 7 || robbed.AllPlayLosses != 2 || robbed.ActualWins != 1 || robbed.ActualLosses != 2 {
		t.Fatalf("Robbed = %+v; want AP 7-2, actual 1-2", robbed)
	}
	if robbed.LuckWins > -1.3 || robbed.LuckWins < -1.36 {
		t.Fatalf("Robbed LuckWins = %.4f; want ~-1.333", robbed.LuckWins)
	}
	if robbed.LongestLossStreak.Length != 2 || robbed.LongestLossStreak.WeekStart != 1 || robbed.LongestLossStreak.WeekEnd != 2 {
		t.Fatalf("Robbed LongestLossStreak = %+v; want len 2 (wk 1-2)", robbed.LongestLossStreak)
	}
	if robbed.CurrentStreakType != "W" || robbed.CurrentStreakLen != 1 {
		t.Fatalf("Robbed current streak = %s%d; want W1", robbed.CurrentStreakType, robbed.CurrentStreakLen)
	}

	// Lucky scored 3rd wk 1 & 2, 4th wk 3 -> All-Play 2-7 (0.2222), exp 0.667, actual 2-1 (+1.333 luck)
	lucky := byOwner["Lucky"]
	if lucky.AllPlayWins != 2 || lucky.AllPlayLosses != 7 || lucky.ActualWins != 2 || lucky.ActualLosses != 1 {
		t.Fatalf("Lucky = %+v; want AP 2-7, actual 2-1", lucky)
	}
	if page.LuckAndStreaks[0].Owner != "Lucky" || page.LuckAndStreaks[len(page.LuckAndStreaks)-1].Owner != "Robbed" {
		t.Fatalf("expected Lucky first and Robbed last in LuckAndStreaks: %+v", page.LuckAndStreaks)
	}
	if lucky.LongestWinStreak.Length != 2 || lucky.CurrentStreakType != "L" || lucky.CurrentStreakLen != 1 {
		t.Fatalf("Lucky streaks = %+v; want 2W best, L1 current", lucky)
	}
	if len(page.LuckHighlightCards) < 5 {
		t.Fatalf("expected >=5 LuckHighlightCards, got %d: %+v", len(page.LuckHighlightCards), page.LuckHighlightCards)
	}
	if prof, ok := page.FindOwnerProfile("Robbed"); !ok || prof.LuckAndStreaks == nil || prof.LuckAndStreaks.AllPlayWins != 7 {
		t.Fatalf("expected Robbed OwnerProfile.LuckAndStreaks populated, got %+v", prof.LuckAndStreaks)
	}
}

func TestLuckHelpersTiesAndIncompleteMatchups(t *testing.T) {
	if got := RoundLuckWins(-0.04); got != 0 {
		t.Fatalf("RoundLuckWins(-0.04) = %v; want 0", got)
	}
	if got := FormatLuckWins(0.03); got != "0.0" {
		t.Fatalf("FormatLuckWins(0.03) = %q; want 0.0", got)
	}
	if got := FormatLuckWins(0.05); got != "+0.1" {
		t.Fatalf("FormatLuckWins(0.05) = %q; want +0.1", got)
	}
	if got := FormatLuckWins(-0.05); got != "-0.1" {
		t.Fatalf("FormatLuckWins(-0.05) = %q; want -0.1", got)
	}
	if got := FormatRecordWithTies(5, 3, 0); got != "5–3" {
		t.Fatalf("FormatRecordWithTies(5,3,0) = %q; want 5–3", got)
	}
	if got := FormatRecordWithTies(5, 3, 1); got != "5–3–1" {
		t.Fatalf("FormatRecordWithTies(5,3,1) = %q; want 5–3–1", got)
	}

	page := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2025,
			Teams: []TeamInput{
				{Owner: "Alice"},
				{Owner: "Bob"},
				{Owner: "Carol"},
				{Owner: "Dave"},
			},
			Matchups: []MatchupInput{
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: PointsFromWhole(100), AwayOwner: "Bob", AwayScore: PointsFromWhole(100)},
				{Week: 1, HomePresent: true, AwayPresent: true, HomeOwner: "Carol", HomeScore: PointsFromWhole(120), AwayOwner: "Dave", AwayScore: PointsFromWhole(80)},
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: PointsFromWhole(110), AwayOwner: "Carol", AwayScore: PointsFromWhole(90)},
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeScore: PointsFromWhole(115), AwayOwner: "Dave", AwayScore: PointsFromWhole(85)},
				// Unplayed future matchup must not affect luck/streaks or add ties.
				{Week: 3, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeScore: PointsFromWhole(0), AwayOwner: "Dave", AwayScore: PointsFromWhole(0), Incomplete: true},
			},
		},
	}, nil)

	byOwner := make(map[string]OwnerLuckAndStreaks, len(page.LuckAndStreaks))
	for _, r := range page.LuckAndStreaks {
		byOwner[r.Owner] = r
	}
	if alice := byOwner["Alice"]; alice.Games != 2 || alice.ActualTies != 1 {
		t.Fatalf("Alice = %+v; want 2 completed games with 1 tie (incomplete game excluded)", alice)
	}

	var foundWinTie, foundTieRecord bool
	for _, c := range page.LuckHighlightCards {
		if c.Label == "Longest win streak" && strings.Contains(c.Detail, "tied with") {
			foundWinTie = true
		}
		if (c.Label == "Luckiest schedule" || c.Label == "Unluckiest schedule") && strings.Contains(c.Detail, "–1 ") {
			foundTieRecord = true
		}
	}
	if !foundWinTie {
		t.Fatalf("expected tied Longest win streak detail, got %+v", page.LuckHighlightCards)
	}
	if !foundTieRecord {
		t.Fatalf("expected tie included in luck card record detail, got %+v", page.LuckHighlightCards)
	}
}

func TestBuildRivalryComparisonNormalizesPerspectiveAndTracksPlayoffsAndStreaks(t *testing.T) {
	page := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2024,
			Teams: []TeamInput{
				{Owner: "Alice", Wins: 10, Losses: 4, FinalStanding: 1},
				{Owner: "Bob", Wins: 8, Losses: 6, FinalStanding: 2},
			},
			Matchups: []MatchupInput{
				{Week: 2, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeTeamName: "Aces", HomeScore: PointsFromWhole(120), AwayOwner: "Bob", AwayTeamName: "Bears", AwayScore: PointsFromWhole(100)},
				{Week: 10, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeTeamName: "Bears", HomeScore: PointsFromWhole(140), AwayOwner: "Alice", AwayTeamName: "Aces", AwayScore: PointsFromWhole(110)},
				{Week: 16, HomePresent: true, AwayPresent: true, HomeOwner: "Alice", HomeTeamName: "Aces", HomeScore: PointsFromWhole(130), AwayOwner: "Bob", AwayTeamName: "Bears", AwayScore: PointsFromWhole(128), IsPlayoff: true, IsChampionship: true, ChampionshipWinner: MatchupWinnerHome, MatchupType: "WINNERS_BRACKET"},
				// Consolation game excluded from H2H
				{Week: 17, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeTeamName: "Bears", HomeScore: PointsFromWhole(150), AwayOwner: "Alice", AwayTeamName: "Aces", AwayScore: PointsFromWhole(90), IsPlayoff: true, MatchupType: "LOSERS_BRACKET"},
			},
		},
	}, nil)

	comp, ok := page.BuildRivalryComparison("Bob", "Alice")
	if !ok {
		t.Fatal("expected valid comparison for Bob vs Alice")
	}
	if comp.Games != 3 || comp.WinsA != 1 || comp.WinsB != 2 || comp.PlayoffWinsB != 1 || comp.ChampWinsB != 1 {
		t.Fatalf("unexpected series totals: %+v", comp)
	}
	if comp.CurrentStreak != "Alice W1" {
		t.Fatalf("CurrentStreak = %q; want Alice W1", comp.CurrentStreak)
	}
	if comp.BiggestWinA == nil || comp.BiggestWinA.Margin.String() != "30" {
		t.Fatalf("BiggestWinA = %+v; want margin 30", comp.BiggestWinA)
	}
	if comp.BiggestWinB == nil || comp.BiggestWinB.Margin.String() != "-20" {
		t.Fatalf("BiggestWinB = %+v; want margin -20 (from Bob perspective)", comp.BiggestWinB)
	}
	if comp.ClosestGame == nil || comp.ClosestGame.Week != 16 {
		t.Fatalf("ClosestGame = %+v; want week 16", comp.ClosestGame)
	}
	if _, ok := page.BuildRivalryComparison("Alice", "Alice"); ok {
		t.Fatal("self comparison should return false")
	}
}

func TestBuildPlayoffLoreTracksTrophyCaseTopSeedAndDefendingChamp(t *testing.T) {
	page := BuildPageDataFromSeasons([]SeasonInput{
		{
			Year: 2024,
			Teams: []TeamInput{
				{Owner: "Alice", Wins: 11, Losses: 3, FinalStanding: 2, PointsFor: PointsFromWhole(1650)},
				{Owner: "Bob", Wins: 9, Losses: 5, FinalStanding: 1, PointsFor: PointsFromWhole(1500)},
				{Owner: "Carol", Wins: 7, Losses: 7, FinalStanding: 3, PointsFor: PointsFromWhole(1400)},
				{Owner: "Dave", Wins: 4, Losses: 10, FinalStanding: 4, PointsFor: PointsFromWhole(1200)},
			},
			Matchups: []MatchupInput{
				{Week: 15, HomePresent: true, AwayPresent: true, HomeOwner: "Bob", HomeScore: PointsFromWhole(130), AwayOwner: "Carol", AwayScore: PointsFromWhole(100), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
		{
			Year: 2025,
			Teams: []TeamInput{
				{Owner: "Alice", Wins: 10, Losses: 4, FinalStanding: 2, PointsFor: PointsFromWhole(1600)},
				{Owner: "Bob", Wins: 5, Losses: 9, FinalStanding: 4, PointsFor: PointsFromWhole(1250)},
				{Owner: "Carol", Wins: 10, Losses: 4, FinalStanding: 1, PointsFor: PointsFromWhole(1620)},
				{Owner: "Dave", Wins: 6, Losses: 8, FinalStanding: 3, PointsFor: PointsFromWhole(1350)},
			},
			Matchups: []MatchupInput{
				{Week: 15, HomePresent: true, AwayPresent: true, HomeOwner: "Carol", HomeScore: PointsFromWhole(140), AwayOwner: "Alice", AwayScore: PointsFromWhole(120), IsPlayoff: true, MatchupType: "WINNERS_BRACKET"},
			},
		},
		{
			// In-progress 2026 must be excluded from Trophy Case & defending champ lore!
			Year:       2026,
			InProgress: true,
			Teams: []TeamInput{
				{Owner: "Dave", Wins: 12, Losses: 2, FinalStanding: 1, PointsFor: PointsFromWhole(1700)},
			},
		},
	}, nil)

	lore := page.PlayoffLore
	if lore.TopSeedSeasons != 2 || lore.TopSeedTitles != 1 {
		t.Fatalf("TopSeed = %d/%d; want 1/2", lore.TopSeedTitles, lore.TopSeedSeasons)
	}
	if len(lore.DefendingChamps) != 1 || lore.DefendingChamps[0].Owner != "Bob" || lore.DefendingChamps[0].DefenseFinish != 4 || lore.DefendingChamps[0].MadePlayoffs {
		t.Fatalf("DefendingChamps = %+v; want Bob finished 4th in 2025 (missed)", lore.DefendingChamps)
	}
	byOwner := make(map[string]TrophyCaseRow, len(lore.TrophyCase))
	for _, r := range lore.TrophyCase {
		byOwner[r.Owner] = r
	}
	if byOwner["Alice"].RunnerUps != 2 || byOwner["Bob"].Titles != 1 || byOwner["Bob"].LastPlaces != 1 || byOwner["Dave"].Titles != 0 {
		t.Fatalf("unexpected TrophyCase: %+v", byOwner)
	}
	if len(lore.Cards) < 4 {
		t.Fatalf("expected >=4 lore cards, got %+v", lore.Cards)
	}
}
