package sleepersync

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

func intPtr(v int) *int { return &v }

func TestUpsertLeagueParamsIncludesLineageFields(t *testing.T) {
	params := upsertLeagueParams(sleeper.League{
		LeagueID:         "league-123",
		Season:           "2024",
		PreviousLeagueID: "league-122",
		Name:             "Main League",
		Status:           "complete",
		Sport:            "nfl",
		TotalRosters:     12,
	}, 2023)

	if params.SleeperLeagueID != "league-123" {
		t.Fatalf("SleeperLeagueID = %q, want %q", params.SleeperLeagueID, "league-123")
	}
	if !params.PreviousLeagueID.Valid || params.PreviousLeagueID.String != "league-122" {
		t.Fatalf("PreviousLeagueID = %#v, want league-122", params.PreviousLeagueID)
	}
	if params.CanonicalLeagueID.Valid {
		t.Fatalf("CanonicalLeagueID = %#v, want invalid before lineage sync", params.CanonicalLeagueID)
	}
	if params.Season != 2024 {
		t.Fatalf("Season = %d, want %d", params.Season, 2024)
	}
}

func TestUpsertPlayerAndTeamParamsHelpers(t *testing.T) {
	p := upsertPlayerParams(sleeper.Player{
		PlayerID:  "p1",
		ESPNID:    sleeper.FlexibleString{Value: "4040715", Valid: true},
		FirstName: "Patrick",
		LastName:  "Mahomes",
		Position:  "QB",
		Team:      "KC",
		Age:       sleeper.FlexibleInt{Value: 30, Valid: true},
	})
	if p.Name != "Patrick Mahomes" || !p.EspnID.Valid || p.EspnID.String != "4040715" || !p.Age.Valid || p.Age.Int32 != 30 {
		t.Fatalf("unexpected player params: %+v", p)
	}

	pFallback := upsertPlayerParams(sleeper.Player{PlayerID: "p-only"})
	if pFallback.Name != "p-only" {
		t.Fatalf("fallback player name = %q, want p-only", pFallback.Name)
	}

	team := upsertTeamParams(10, sleeper.Roster{
		RosterID: 3,
		OwnerID:  "",
		Settings: sleeper.RosterSettings{Wins: 9, Losses: 5, Fpts: 1450, FptsDecimal: 75, FptsAgainst: 1300, FptsAgainstDecimal: 5},
	}, sleeper.User{UserID: "u3", DisplayName: "Alice", Metadata: map[string]string{"team_name": "Team Alpha"}}, 1)
	if team.OwnerID != "roster-3" || team.TeamName != "Team Alpha" || team.PointsFor != "1450.75" || team.PointsAgainst != "1300.05" {
		t.Fatalf("unexpected team params: %+v", team)
	}
}

func TestRankRostersAndMatchupOpponentsAndBracketParams(t *testing.T) {
	standings := rankRosters([]sleeper.Roster{
		{RosterID: 1, Settings: sleeper.RosterSettings{Wins: 8, Losses: 6, Fpts: 1200, FptsDecimal: 50}},
		{RosterID: 2, Settings: sleeper.RosterSettings{Wins: 10, Losses: 4, Fpts: 1100, FptsDecimal: 0}},
		{RosterID: 3, Settings: sleeper.RosterSettings{Wins: 8, Losses: 6, Fpts: 1250, FptsDecimal: 25}},
	})
	if standings[2] != 1 || standings[3] != 2 || standings[1] != 3 {
		t.Fatalf("unexpected standings: %+v", standings)
	}

	opponents := matchupOpponents([]sleeper.Matchup{
		{RosterID: 1, MatchupID: sleeper.FlexibleInt{Value: 7, Valid: true}},
		{RosterID: 2, MatchupID: sleeper.FlexibleInt{Value: 7, Valid: true}},
		{RosterID: 3, MatchupID: sleeper.FlexibleInt{Value: 0, Valid: true}},
	})
	if opponents[1] != 2 || opponents[2] != 1 || opponents[3] != 0 {
		t.Fatalf("unexpected opponents: %+v", opponents)
	}

	bracketParams := upsertPlayoffBracketMatchupParams(99, "WINNERS_BRACKET", sleeper.BracketMatchup{
		Round:          2,
		MatchupID:      3,
		Team1:          sleeper.BracketTeamRef{Source: sleeper.BracketSource{WinnerOf: intPtr(1)}},
		Team2:          sleeper.BracketTeamRef{RosterID: intPtr(4)},
		Team2From:      sleeper.BracketSource{LoserOf: intPtr(2)},
		WinnerRosterID: intPtr(1),
		LoserRosterID:  intPtr(4),
		Placement:      intPtr(1),
	})
	if bracketParams.Slot1SourceResult.String != "WINNER" || bracketParams.Slot1SourceMatchupID.Int32 != 1 {
		t.Fatalf("unexpected slot1 source: %+v", bracketParams)
	}
	if bracketParams.Slot2RosterID.Int32 != 4 || bracketParams.Slot2SourceResult.String != "LOSER" {
		t.Fatalf("unexpected slot2 fallback source: %+v", bracketParams)
	}
}

func TestWeekRangeAndReportWarnings(t *testing.T) {
	if got := WeekRange(0, 0); got != "none" {
		t.Fatalf("WeekRange(0,0) = %q", got)
	}
	if got := WeekRange(5, 5); got != "5" {
		t.Fatalf("WeekRange(5,5) = %q", got)
	}
	if got := WeekRange(1, 17); got != "1-17" {
		t.Fatalf("WeekRange(1,17) = %q", got)
	}

	complete := sleeperdb.ListLeagueReportsRow{
		TotalRosters:               4,
		TeamCount:                  4,
		DraftPickCount:             8,
		MatchupEntryCount:          4,
		WeeklyRosterEntryCount:     8,
		PlayoffBracketMatchupCount: 2,
		ChampionTeamName:           "Alpha",
		RunnerUpTeamName:           "Beta",
	}
	if warnings := ReportWarnings(complete); len(warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", warnings)
	}

	empty := sleeperdb.ListLeagueReportsRow{
		TotalRosters:                4,
		MissingFinalStandingCount:   2,
		DuplicateFinalStandingCount: 1,
	}
	warnings := ReportWarnings(empty)
	if len(warnings) != 9 {
		t.Fatalf("expected 9 warnings, got %d: %v", len(warnings), warnings)
	}
}

type fakeStore struct {
	nextLeagueID int64
	nextTeamID   int64
	nextPlayerID int64

	players       map[string]sleeperdb.Player
	leagues       map[string]sleeperdb.League
	teams         map[string]sleeperdb.Team
	rosters       map[string]sleeperdb.Roster
	drafts        map[string]sleeperdb.Draft
	matchups      map[string]sleeperdb.Matchup
	brackets      map[string]sleeperdb.PlayoffBracketMatchup
	leagueByIDMap map[int64]string
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		players:       make(map[string]sleeperdb.Player),
		leagues:       make(map[string]sleeperdb.League),
		teams:         make(map[string]sleeperdb.Team),
		rosters:       make(map[string]sleeperdb.Roster),
		drafts:        make(map[string]sleeperdb.Draft),
		matchups:      make(map[string]sleeperdb.Matchup),
		brackets:      make(map[string]sleeperdb.PlayoffBracketMatchup),
		leagueByIDMap: make(map[int64]string),
	}
}

func (f *fakeStore) ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	return nil, nil
}

func (f *fakeStore) UpsertPlayer(_ context.Context, arg sleeperdb.UpsertPlayerParams) (sleeperdb.Player, error) {
	existing, ok := f.players[arg.SleeperID]
	id := existing.ID
	if !ok {
		f.nextPlayerID++
		id = f.nextPlayerID
	}
	p := sleeperdb.Player{
		ID:               id,
		SleeperID:        arg.SleeperID,
		EspnID:           arg.EspnID,
		Name:             arg.Name,
		FirstName:        arg.FirstName,
		LastName:         arg.LastName,
		Position:         arg.Position,
		Team:             arg.Team,
		Status:           arg.Status,
		FantasyPositions: arg.FantasyPositions,
		Age:              arg.Age,
	}
	f.players[arg.SleeperID] = p
	return p, nil
}

func (f *fakeStore) GetPlayerBySleeperID(_ context.Context, sleeperID string) (sleeperdb.Player, error) {
	p, ok := f.players[sleeperID]
	if !ok {
		return sleeperdb.Player{}, sql.ErrNoRows
	}
	return p, nil
}

func (f *fakeStore) UpsertLeague(_ context.Context, arg sleeperdb.UpsertLeagueParams) (sleeperdb.League, error) {
	existing, ok := f.leagues[arg.SleeperLeagueID]
	id := existing.ID
	if !ok {
		f.nextLeagueID++
		id = f.nextLeagueID
	}
	l := sleeperdb.League{
		ID:                id,
		SleeperLeagueID:   arg.SleeperLeagueID,
		PreviousLeagueID:  arg.PreviousLeagueID,
		CanonicalLeagueID: arg.CanonicalLeagueID,
		Season:            arg.Season,
		Name:              arg.Name,
		Status:            arg.Status,
		Sport:             arg.Sport,
		TotalRosters:      arg.TotalRosters,
		DraftID:           arg.DraftID,
		Avatar:            arg.Avatar,
		RosterPositions:   arg.RosterPositions,
		ScoringSettings:   arg.ScoringSettings,
		LeagueSettings:    arg.LeagueSettings,
	}
	f.leagues[arg.SleeperLeagueID] = l
	f.leagueByIDMap[id] = arg.SleeperLeagueID
	return l, nil
}

func (f *fakeStore) GetLeagueBySleeperID(_ context.Context, id string) (sleeperdb.League, error) {
	l, ok := f.leagues[id]
	if !ok {
		return sleeperdb.League{}, sql.ErrNoRows
	}
	return l, nil
}

func (f *fakeStore) UpdateLeagueCanonicalLeagueID(_ context.Context, arg sleeperdb.UpdateLeagueCanonicalLeagueIDParams) (sleeperdb.League, error) {
	l, ok := f.leagues[arg.SleeperLeagueID]
	if !ok {
		return sleeperdb.League{}, sql.ErrNoRows
	}
	l.CanonicalLeagueID = arg.CanonicalLeagueID
	f.leagues[arg.SleeperLeagueID] = l
	return l, nil
}

func (f *fakeStore) UpsertTeam(_ context.Context, arg sleeperdb.UpsertTeamParams) (sleeperdb.Team, error) {
	key := fmt.Sprintf("%d:%d", arg.LeagueID, arg.RosterID)
	existing, ok := f.teams[key]
	id := existing.ID
	finalStanding := existing.FinalStanding
	if !ok {
		f.nextTeamID++
		id = f.nextTeamID
		finalStanding = arg.FinalStanding
	}
	team := sleeperdb.Team{
		ID:               id,
		LeagueID:         arg.LeagueID,
		RosterID:         arg.RosterID,
		OwnerID:          arg.OwnerID,
		UserID:           arg.UserID,
		DisplayName:      arg.DisplayName,
		Username:         arg.Username,
		TeamName:         arg.TeamName,
		Avatar:           arg.Avatar,
		Wins:             arg.Wins,
		Losses:           arg.Losses,
		Ties:             arg.Ties,
		PointsFor:        arg.PointsFor,
		PointsAgainst:    arg.PointsAgainst,
		WaiverPosition:   arg.WaiverPosition,
		WaiverBudgetUsed: arg.WaiverBudgetUsed,
		TotalMoves:       arg.TotalMoves,
		StreakType:       arg.StreakType,
		StreakLength:     arg.StreakLength,
		Standing:         arg.Standing,
		FinalStanding:    finalStanding,
	}
	f.teams[key] = team
	return team, nil
}

func (f *fakeStore) GetTeamByLeagueAndRoster(_ context.Context, arg sleeperdb.GetTeamByLeagueAndRosterParams) (sleeperdb.Team, error) {
	team, ok := f.teams[fmt.Sprintf("%d:%d", arg.LeagueID, arg.RosterID)]
	if !ok {
		return sleeperdb.Team{}, sql.ErrNoRows
	}
	return team, nil
}

func (f *fakeStore) UpdateTeamFinalStanding(_ context.Context, arg sleeperdb.UpdateTeamFinalStandingParams) error {
	key := fmt.Sprintf("%d:%d", arg.LeagueID, arg.RosterID)
	team, ok := f.teams[key]
	if !ok {
		return sql.ErrNoRows
	}
	team.FinalStanding = arg.FinalStanding
	f.teams[key] = team
	return nil
}

func (f *fakeStore) ResetLeagueFinalStandings(_ context.Context, leagueID int64) error {
	prefix := fmt.Sprintf("%d:", leagueID)
	for key, team := range f.teams {
		if strings.HasPrefix(key, prefix) {
			team.FinalStanding = team.Standing
			f.teams[key] = team
		}
	}
	return nil
}

func (f *fakeStore) UpsertRosterEntry(_ context.Context, arg sleeperdb.UpsertRosterEntryParams) (sleeperdb.Roster, error) {
	key := fmt.Sprintf("%d:%d:%d:%d", arg.LeagueID, arg.Week, arg.RosterID, arg.PlayerID)
	r := sleeperdb.Roster{
		LeagueID:   arg.LeagueID,
		Week:       arg.Week,
		RosterID:   arg.RosterID,
		PlayerID:   arg.PlayerID,
		RosterSlot: arg.RosterSlot,
		IsStarter:  arg.IsStarter,
	}
	f.rosters[key] = r
	return r, nil
}

func (f *fakeStore) UpsertDraftPick(_ context.Context, arg sleeperdb.UpsertDraftPickParams) (sleeperdb.Draft, error) {
	key := fmt.Sprintf("%s:%d", arg.DraftID, arg.OverallPick)
	d := sleeperdb.Draft{
		LeagueID:     arg.LeagueID,
		DraftID:      arg.DraftID,
		TeamID:       arg.TeamID,
		PlayerID:     arg.PlayerID,
		OverallPick:  arg.OverallPick,
		RoundNum:     arg.RoundNum,
		RoundPick:    arg.RoundPick,
		DraftSlot:    arg.DraftSlot,
		PickedBy:     arg.PickedBy,
		KeeperStatus: arg.KeeperStatus,
	}
	f.drafts[key] = d
	return d, nil
}

func (f *fakeStore) UpsertMatchup(_ context.Context, arg sleeperdb.UpsertMatchupParams) (sleeperdb.Matchup, error) {
	key := fmt.Sprintf("%d:%d:%d:%d", arg.LeagueID, arg.Week, arg.MatchupID, arg.RosterID)
	m := sleeperdb.Matchup{
		LeagueID:         arg.LeagueID,
		Week:             arg.Week,
		MatchupID:        arg.MatchupID,
		RosterID:         arg.RosterID,
		OpponentRosterID: arg.OpponentRosterID,
		Points:           arg.Points,
		CustomPoints:     arg.CustomPoints,
		IsPlayoff:        arg.IsPlayoff,
		MatchupType:      arg.MatchupType,
		Starters:         arg.Starters,
		Players:          arg.Players,
	}
	f.matchups[key] = m
	return m, nil
}

func (f *fakeStore) UpsertPlayoffBracketMatchup(_ context.Context, arg sleeperdb.UpsertPlayoffBracketMatchupParams) (sleeperdb.PlayoffBracketMatchup, error) {
	key := fmt.Sprintf("%d:%s:%d", arg.LeagueID, arg.BracketType, arg.MatchupID)
	b := sleeperdb.PlayoffBracketMatchup{
		LeagueID:             arg.LeagueID,
		BracketType:          arg.BracketType,
		RoundNum:             arg.RoundNum,
		MatchupID:            arg.MatchupID,
		Placement:            arg.Placement,
		Slot1RosterID:        arg.Slot1RosterID,
		Slot2RosterID:        arg.Slot2RosterID,
		Slot1SourceMatchupID: arg.Slot1SourceMatchupID,
		Slot1SourceResult:    arg.Slot1SourceResult,
		Slot2SourceMatchupID: arg.Slot2SourceMatchupID,
		Slot2SourceResult:    arg.Slot2SourceResult,
		WinnerRosterID:       arg.WinnerRosterID,
		LoserRosterID:        arg.LoserRosterID,
		RawPayload:           arg.RawPayload,
	}
	f.brackets[key] = b
	return b, nil
}

func TestArchiveBasicEndToEndAndIdempotent(t *testing.T) {
	var userLeagueCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/players/nfl":
			_, _ = w.Write([]byte(`{
				"p1":{"player_id":"p1","espn_id":"1001","first_name":"Pat","last_name":"One","position":"QB","team":"KC"},
				"p2":{"player_id":"p2","espn_id":"1002","first_name":"Sam","last_name":"Two","position":"RB","team":"SF"}
			}`))
		case "/user/u1/leagues/nfl/2024":
			userLeagueCalls.Add(1)
			_, _ = w.Write([]byte(`[{"league_id":"l2024","season":"2024","name":"Main 2024","status":"complete","sport":"nfl","total_rosters":2,"settings":{"playoff_week_start":2}}]`))
		case "/user/u1/leagues/nfl/2025":
			userLeagueCalls.Add(1)
			_, _ = w.Write([]byte(`[{"league_id":"l2025","previous_league_id":"l2024","season":"2025","name":"Main 2025","status":"complete","sport":"nfl","total_rosters":2,"settings":{"playoff_week_start":2}}]`))
		case "/league/l2024/users", "/league/l2025/users":
			_, _ = w.Write([]byte(`[
				{"user_id":"u1","username":"alice","display_name":"Alice","metadata":{"team_name":"Alpha"}},
				{"user_id":"u2","username":"bob","display_name":"Bob","metadata":{"team_name":"Beta"}}
			]`))
		case "/league/l2024/rosters", "/league/l2025/rosters":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"owner_id":"u1","players":["p1"],"starters":["p1"],"settings":{"wins":10,"losses":4,"fpts":1200,"fpts_decimal":50}},
				{"roster_id":2,"owner_id":"u2","players":["p2"],"starters":["p2"],"settings":{"wins":8,"losses":6,"fpts":1100,"fpts_decimal":25}}
			]`))
		case "/league/l2024/drafts":
			_, _ = w.Write([]byte(`[{"draft_id":"d2024","league_id":"l2024"}]`))
		case "/league/l2025/drafts":
			_, _ = w.Write([]byte(`[{"draft_id":"d2025","league_id":"l2025"}]`))
		case "/draft/d2024/picks", "/draft/d2025/picks":
			_, _ = w.Write([]byte(`[
				{"player_id":"p1","roster_id":1,"picked_by":"u1","round":1,"draft_slot":1,"pick_no":1},
				{"player_id":"p2","roster_id":2,"picked_by":"u2","round":1,"draft_slot":2,"pick_no":2}
			]`))
		case "/league/l2024/matchups/1", "/league/l2025/matchups/1":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"matchup_id":1,"points":100.5,"players":["p1"],"starters":["p1"]},
				{"roster_id":2,"matchup_id":1,"points":95.25,"players":["p2"],"starters":["p2"]}
			]`))
		case "/league/l2024/matchups/2", "/league/l2025/matchups/2":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"matchup_id":1,"points":80.0,"players":["p1"],"starters":["p1"]},
				{"roster_id":2,"matchup_id":1,"points":110.0,"players":["p2"],"starters":["p2"]}
			]`))
		case "/league/l2024/matchups/3", "/league/l2025/matchups/3":
			_, _ = w.Write([]byte(`[]`))
		case "/league/l2024/winners_bracket", "/league/l2025/winners_bracket":
			_, _ = w.Write([]byte(`[{"r":1,"m":1,"t1":1,"t2":2,"w":2,"l":1,"p":1}]`))
		case "/league/l2024/losers_bracket", "/league/l2025/losers_bracket":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := newFakeStore()
	svc := NewService(Config{
		SleeperUserID:       "u1",
		SleeperMainLeagueID: "l2025",
		StartSeason:         2024,
		EndSeason:           2025,
	}, sleeper.NewClient(srv.URL, 5*time.Second), store)

	ctx := context.Background()
	first, err := svc.ArchiveBasic(ctx)
	if err != nil {
		t.Fatalf("first ArchiveBasic: %v", err)
	}
	want := Summary{
		Players:                2,
		Leagues:                2,
		Teams:                  4,
		CurrentRosterEntries:   4,
		DraftPicks:             4,
		MatchupEntries:         8,
		WeeklyRosterEntries:    8,
		PlayoffBracketMatchups: 2,
	}
	if first != want {
		t.Fatalf("first summary = %+v, want %+v", first, want)
	}
	// Backfill plan is fetched once per ArchiveBasic call (2 seasons).
	if got := userLeagueCalls.Load(); got != 2 {
		t.Fatalf("user league calls = %d, want 2", got)
	}

	// Verify lineage stamped both seasons with canonical id l2025.
	for _, lid := range []string{"l2024", "l2025"} {
		l := store.leagues[lid]
		if !l.CanonicalLeagueID.Valid || l.CanonicalLeagueID.String != "l2025" {
			t.Fatalf("league %s CanonicalLeagueID = %#v, want l2025", lid, l.CanonicalLeagueID)
		}
	}

	// Verify bracket placement flipped final standings (roster 2 won championship!).
	l2025ID := store.leagues["l2025"].ID
	t1 := store.teams[fmt.Sprintf("%d:1", l2025ID)]
	t2 := store.teams[fmt.Sprintf("%d:2", l2025ID)]
	if t2.FinalStanding != 1 || t1.FinalStanding != 2 {
		t.Fatalf("final standings: roster1=%d roster2=%d; want 2, 1", t1.FinalStanding, t2.FinalStanding)
	}

	// Run a second time to verify idempotency.
	second, err := svc.ArchiveBasic(ctx)
	if err != nil {
		t.Fatalf("second ArchiveBasic: %v", err)
	}
	if second != want {
		t.Fatalf("second summary = %+v, want %+v", second, want)
	}
	if len(store.players) != 2 || len(store.leagues) != 2 || len(store.teams) != 4 ||
		len(store.drafts) != 4 || len(store.matchups) != 8 || len(store.brackets) != 2 ||
		len(store.rosters) != 12 {
		t.Fatalf("unexpected store sizes after rerun: players=%d leagues=%d teams=%d drafts=%d matchups=%d brackets=%d rosters=%d",
			len(store.players), len(store.leagues), len(store.teams), len(store.drafts), len(store.matchups), len(store.brackets), len(store.rosters))
	}
}
