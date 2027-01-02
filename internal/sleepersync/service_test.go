package sleepersync

import (
	"context"
	"database/sql"
	"errors"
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
	}, sleeper.User{UserID: "u3", DisplayName: "Alice", Metadata: map[string]string{"team_name": "Team Alpha"}}, 1, true)
	if team.OwnerID != "roster-3" || team.TeamName != "Team Alpha" || team.PointsFor != "1450.75" || team.PointsAgainst != "1300.05" {
		t.Fatalf("unexpected team params: %+v", team)
	}
	inProgTeam := upsertTeamParams(10, sleeper.Roster{
		RosterID: 4,
		OwnerID:  "u4",
	}, sleeper.User{UserID: "u4", DisplayName: "Bob"}, 1, false)
	if inProgTeam.Standing != 1 || inProgTeam.FinalStanding != 0 {
		t.Fatalf("in-progress team Standing=%d FinalStanding=%d; want 1 and 0", inProgTeam.Standing, inProgTeam.FinalStanding)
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
		TotalRosters:                 4,
		TeamCount:                    4,
		DraftPickCount:               8,
		MatchupEntryCount:            4,
		WeeklyRosterEntryCount:       8,
		WeeklyRosterScoredEntryCount: 8,
		PlayoffBracketMatchupCount:   2,
		ChampionTeamName:             "Alpha",
		RunnerUpTeamName:             "Beta",
	}
	if warnings := ReportWarnings(complete); len(warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", warnings)
	}

	unscored := complete
	unscored.WeeklyRosterScoredEntryCount = 0
	if warnings := ReportWarnings(unscored); len(warnings) != 1 || warnings[0] != "no weekly player scores archived" {
		t.Fatalf("expected unscored weekly roster warning, got %v", warnings)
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
	nextRunID    int64
	now          func() time.Time

	players       map[string]sleeperdb.Player
	leagues       map[string]sleeperdb.League
	teams         map[string]sleeperdb.Team
	rosters       map[string]sleeperdb.Roster
	drafts        map[string]sleeperdb.Draft
	matchups      map[string]sleeperdb.Matchup
	brackets      map[string]sleeperdb.PlayoffBracketMatchup
	leagueByIDMap map[int64]string
	syncRuns      []sleeperdb.SleeperSyncRun
}

func newFakeStore(now func() time.Time) *fakeStore {
	if now == nil {
		now = time.Now
	}
	return &fakeStore{
		now:           now,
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

func (f *fakeStore) ListLeagues(context.Context) ([]sleeperdb.League, error) {
	out := make([]sleeperdb.League, 0, len(f.leagues))
	for _, l := range f.leagues {
		out = append(out, l)
	}
	return out, nil
}

func (f *fakeStore) ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	out := make([]sleeperdb.ListLeagueReportsRow, 0, len(f.leagues))
	for _, l := range f.leagues {
		r := sleeperdb.ListLeagueReportsRow{
			LeagueID:          l.ID,
			SleeperLeagueID:   l.SleeperLeagueID,
			CanonicalLeagueID: l.CanonicalLeagueID.String,
			Season:            l.Season,
			Name:              l.Name,
			Status:            l.Status,
			TotalRosters:      l.TotalRosters,
		}
		standingCounts := make(map[int32]int)
		for _, t := range f.teams {
			if t.LeagueID != l.ID {
				continue
			}
			r.TeamCount++
			if t.FinalStanding == 1 && r.ChampionTeamName == "" {
				r.ChampionTeamName = t.TeamName
			}
			if t.FinalStanding == 2 && r.RunnerUpTeamName == "" {
				r.RunnerUpTeamName = t.TeamName
			}
			if t.FinalStanding == 0 {
				r.MissingFinalStandingCount++
			} else {
				standingCounts[t.FinalStanding]++
			}
		}
		for _, c := range standingCounts {
			if c > 1 {
				r.DuplicateFinalStandingCount++
			}
		}
		for _, d := range f.drafts {
			if d.LeagueID == l.ID {
				r.DraftPickCount++
			}
		}
		for _, m := range f.matchups {
			if m.LeagueID != l.ID {
				continue
			}
			r.MatchupEntryCount++
			if r.MatchupMinWeek == 0 || m.Week < r.MatchupMinWeek {
				r.MatchupMinWeek = m.Week
			}
			if m.Week > r.MatchupMaxWeek {
				r.MatchupMaxWeek = m.Week
			}
		}
		for _, re := range f.rosters {
			if re.LeagueID != l.ID {
				continue
			}
			if re.Week == 0 {
				r.CurrentRosterEntryCount++
			} else {
				r.WeeklyRosterEntryCount++
				if re.Points.Valid {
					r.WeeklyRosterScoredEntryCount++
				}
			}
		}
		for _, b := range f.brackets {
			if b.LeagueID == l.ID {
				r.PlayoffBracketMatchupCount++
			}
		}
		out = append(out, r)
	}
	return out, nil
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
	prev := arg.PreviousLeagueID
	canon := arg.CanonicalLeagueID
	if !ok {
		f.nextLeagueID++
		id = f.nextLeagueID
	} else {
		if !prev.Valid {
			prev = existing.PreviousLeagueID
		}
		if !canon.Valid {
			canon = existing.CanonicalLeagueID
		}
	}
	l := sleeperdb.League{
		ID:                id,
		SleeperLeagueID:   arg.SleeperLeagueID,
		PreviousLeagueID:  prev,
		CanonicalLeagueID: canon,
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

func (f *fakeStore) ClearLeagueFinalStandings(_ context.Context, leagueID int64) error {
	prefix := fmt.Sprintf("%d:", leagueID)
	for key, team := range f.teams {
		if strings.HasPrefix(key, prefix) {
			team.FinalStanding = 0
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
		Points:     arg.Points,
	}
	f.rosters[key] = r
	return r, nil
}

func (f *fakeStore) DeleteStaleRosterEntries(_ context.Context, leagueID int64, week, rosterID int32, keepPlayerIDs []int64) error {
	keep := make(map[int64]bool, len(keepPlayerIDs))
	for _, id := range keepPlayerIDs {
		keep[id] = true
	}
	for k, r := range f.rosters {
		if r.LeagueID == leagueID && r.Week == week && r.RosterID == rosterID && !keep[r.PlayerID] {
			delete(f.rosters, k)
		}
	}
	return nil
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
		StartersPoints:   arg.StartersPoints,
		PlayersPoints:    arg.PlayersPoints,
	}
	f.matchups[key] = m
	return m, nil
}

func (f *fakeStore) DeleteStaleMatchupEntries(_ context.Context, arg sleeperdb.DeleteStaleMatchupEntriesParams) error {
	for k, m := range f.matchups {
		if m.LeagueID == arg.LeagueID && m.Week == arg.Week && m.RosterID == arg.RosterID && m.MatchupID != arg.MatchupID {
			delete(f.matchups, k)
		}
	}
	return nil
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

func (f *fakeStore) CreateSyncRun(_ context.Context, arg sleeperdb.CreateSyncRunParams) (sleeperdb.SleeperSyncRun, error) {
	f.nextRunID++
	run := sleeperdb.SleeperSyncRun{
		ID:        f.nextRunID,
		Mode:      arg.Mode,
		Status:    arg.Status,
		StartedAt: f.now(),
	}
	f.syncRuns = append(f.syncRuns, run)
	return run, nil
}

func (f *fakeStore) FinishSyncRun(_ context.Context, arg sleeperdb.FinishSyncRunParams) (sleeperdb.SleeperSyncRun, error) {
	for i := range f.syncRuns {
		if f.syncRuns[i].ID == arg.ID {
			f.syncRuns[i].Status = arg.Status
			f.syncRuns[i].FinishedAt = sql.NullTime{Time: f.now(), Valid: true}
			f.syncRuns[i].PlayersSynced = arg.PlayersSynced
			f.syncRuns[i].LeaguesSynced = arg.LeaguesSynced
			f.syncRuns[i].TeamsSynced = arg.TeamsSynced
			f.syncRuns[i].CurrentRosterEntriesSynced = arg.CurrentRosterEntriesSynced
			f.syncRuns[i].DraftPicksSynced = arg.DraftPicksSynced
			f.syncRuns[i].MatchupEntriesSynced = arg.MatchupEntriesSynced
			f.syncRuns[i].WeeklyRosterEntriesSynced = arg.WeeklyRosterEntriesSynced
			f.syncRuns[i].PlayoffBracketMatchupsSynced = arg.PlayoffBracketMatchupsSynced
			f.syncRuns[i].SkippedCompleteLeagues = arg.SkippedCompleteLeagues
			f.syncRuns[i].PlayersRefreshed = arg.PlayersRefreshed
			f.syncRuns[i].ErrorMessage = arg.ErrorMessage
			return f.syncRuns[i], nil
		}
	}
	return sleeperdb.SleeperSyncRun{}, sql.ErrNoRows
}

func (f *fakeStore) GetLatestSuccessfulPlayersSync(context.Context) (sleeperdb.SleeperSyncRun, error) {
	for i := len(f.syncRuns) - 1; i >= 0; i-- {
		r := f.syncRuns[i]
		if r.Status == "succeeded" && r.PlayersRefreshed && r.FinishedAt.Valid {
			return r, nil
		}
	}
	return sleeperdb.SleeperSyncRun{}, sql.ErrNoRows
}

func (f *fakeStore) ListRecentSyncRuns(_ context.Context, limit int32) ([]sleeperdb.SleeperSyncRun, error) {
	out := make([]sleeperdb.SleeperSyncRun, 0, len(f.syncRuns))
	for i := len(f.syncRuns) - 1; i >= 0 && int32(len(out)) < limit; i-- {
		out = append(out, f.syncRuns[i])
	}
	return out, nil
}

type fakeLocker struct {
	locked   bool
	lockErr  error
	unlocks  int
	tryCalls int
}

func (l *fakeLocker) TryLock(context.Context) (func(), bool, error) {
	l.tryCalls++
	if l.lockErr != nil {
		return nil, false, l.lockErr
	}
	if !l.locked {
		return nil, false, nil
	}
	return func() { l.unlocks++ }, true, nil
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
				{"roster_id":1,"matchup_id":1,"points":100.5,"players":["p1"],"starters":["p1"],"starters_points":[100.5],"players_points":{"p1":100.5}},
				{"roster_id":2,"matchup_id":1,"points":95.25,"players":["p2"],"starters":["p2"],"starters_points":[95.25],"players_points":{"p2":95.25}}
			]`))
		case "/league/l2024/matchups/2", "/league/l2025/matchups/2":
			_, _ = w.Write([]byte(`[
				{"roster_id":1,"matchup_id":1,"points":80.0,"players":["p1"],"starters":["p1"],"starters_points":[80.0],"players_points":{"p1":80.0}},
				{"roster_id":2,"matchup_id":1,"points":110.0,"players":["p2"],"starters":["p2"],"starters_points":[110.0],"players_points":{"p2":110.0}}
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

	store := newFakeStore(nil)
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
		PlayersRefreshed:       true,
	}
	if first != want {
		t.Fatalf("first summary = %+v, want %+v", first, want)
	}
	if got := userLeagueCalls.Load(); got != 2 {
		t.Fatalf("user league calls = %d, want 2", got)
	}

	for _, lid := range []string{"l2024", "l2025"} {
		l := store.leagues[lid]
		if !l.CanonicalLeagueID.Valid || l.CanonicalLeagueID.String != "l2025" {
			t.Fatalf("league %s CanonicalLeagueID = %#v, want l2025", lid, l.CanonicalLeagueID)
		}
	}

	l2025ID := store.leagues["l2025"].ID
	t1 := store.teams[fmt.Sprintf("%d:1", l2025ID)]
	t2 := store.teams[fmt.Sprintf("%d:2", l2025ID)]
	if t2.FinalStanding != 1 || t1.FinalStanding != 2 {
		t.Fatalf("final standings: roster1=%d roster2=%d; want 2, 1", t1.FinalStanding, t2.FinalStanding)
	}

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

func TestBidirectionalLineageStampsAncestorsAndDescendantsOnly(t *testing.T) {
	store := newFakeStore(nil)
	ctx := context.Background()
	leagues := []sleeper.League{
		{LeagueID: "l2024", Season: "2024", Name: "2024"},
		{LeagueID: "l2025", Season: "2025", PreviousLeagueID: "l2024", Name: "2025"},
		{LeagueID: "l2026", Season: "2026", PreviousLeagueID: "l2025", Name: "2026"},
		{LeagueID: "l2027", Season: "2027", PreviousLeagueID: "l2026", Name: "2027"},
		{LeagueID: "side-2026", Season: "2026", Name: "Side League"},
	}
	for _, l := range leagues {
		if _, err := store.UpsertLeague(ctx, upsertLeagueParams(l, 2024)); err != nil {
			t.Fatalf("upsert %s: %v", l.LeagueID, err)
		}
	}

	svc := NewService(Config{SleeperMainLeagueID: "l2025"}, nil, store)
	if err := svc.syncLeagueLineage(ctx); err != nil {
		t.Fatalf("syncLeagueLineage: %v", err)
	}

	for _, id := range []string{"l2024", "l2025", "l2026", "l2027"} {
		l := store.leagues[id]
		if !l.CanonicalLeagueID.Valid || l.CanonicalLeagueID.String != "l2025" {
			t.Fatalf("%s CanonicalLeagueID = %#v, want l2025", id, l.CanonicalLeagueID)
		}
	}
	if store.leagues["side-2026"].CanonicalLeagueID.Valid {
		t.Fatalf("side-2026 should stay unstamped, got %#v", store.leagues["side-2026"].CanonicalLeagueID)
	}
}

func TestIncrementalSyncAutoDiscoveryTTLFreezingAndPreDraft(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	var (
		league2025Status atomic.Value
		league2024Calls  atomic.Int32
		league2025Calls  atomic.Int32
		playersCalls     atomic.Int32
	)
	league2025Status.Store("in_season")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/state/nfl":
			_, _ = w.Write([]byte(`{"season":"2026","season_type":"pre","week":0}`))
		case "/players/nfl":
			playersCalls.Add(1)
			_, _ = w.Write([]byte(`{
				"p1":{"player_id":"p1","first_name":"Pat","last_name":"One","position":"QB"},
				"p2":{"player_id":"p2","first_name":"Sam","last_name":"Two","position":"RB"}
			}`))
		case "/user/u1/leagues/nfl/2024":
			_, _ = w.Write([]byte(`[{"league_id":"l2024","season":"2024","name":"Main 2024","status":"complete","total_rosters":2,"settings":{"playoff_week_start":2}}]`))
		case "/user/u1/leagues/nfl/2025":
			status := league2025Status.Load().(string)
			_, _ = fmt.Fprintf(w, `[{"league_id":"l2025","previous_league_id":"l2024","season":"2025","name":"Main 2025","status":%q,"total_rosters":2,"settings":{"playoff_week_start":2}}]`, status)
		case "/user/u1/leagues/nfl/2026":
			_, _ = w.Write([]byte(`[{"league_id":"l2026","previous_league_id":"l2025","season":"2026","name":"Main 2026","status":"pre_draft","total_rosters":2}]`))
		case "/league/l2024/users":
			league2024Calls.Add(1)
			_, _ = w.Write([]byte(`[{"user_id":"u1","display_name":"Alice"},{"user_id":"u2","display_name":"Bob"}]`))
		case "/league/l2024/rosters":
			league2024Calls.Add(1)
			_, _ = w.Write([]byte(`[{"roster_id":1,"owner_id":"u1","players":["p1"],"starters":["p1"],"settings":{"wins":10,"losses":4}},{"roster_id":2,"owner_id":"u2","players":["p2"],"starters":["p2"],"settings":{"wins":4,"losses":10}}]`))
		case "/league/l2024/drafts":
			league2024Calls.Add(1)
			_, _ = w.Write([]byte(`[{"draft_id":"d2024"}]`))
		case "/draft/d2024/picks":
			league2024Calls.Add(1)
			_, _ = w.Write([]byte(`[{"player_id":"p1","roster_id":1,"round":1,"pick_no":1},{"player_id":"p2","roster_id":2,"round":1,"pick_no":2}]`))
		case "/league/l2024/matchups/1":
			league2024Calls.Add(1)
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":100,"players":["p1"],"starters":["p1"],"starters_points":[100.0],"players_points":{"p1":100.0}},{"roster_id":2,"matchup_id":1,"points":90,"players":["p2"],"starters":["p2"],"starters_points":[90.0],"players_points":{"p2":90.0}}]`))
		case "/league/l2024/matchups/2":
			league2024Calls.Add(1)
			_, _ = w.Write([]byte(`[]`))
		case "/league/l2024/winners_bracket":
			league2024Calls.Add(1)
			_, _ = w.Write([]byte(`[{"r":1,"m":1,"t1":1,"t2":2,"w":1,"l":2,"p":1}]`))
		case "/league/l2024/losers_bracket":
			league2024Calls.Add(1)
			_, _ = w.Write([]byte(`[]`))
		case "/league/l2025/users":
			league2025Calls.Add(1)
			_, _ = w.Write([]byte(`[{"user_id":"u1","display_name":"Alice"},{"user_id":"u2","display_name":"Bob"}]`))
		case "/league/l2025/rosters":
			league2025Calls.Add(1)
			_, _ = w.Write([]byte(`[{"roster_id":1,"owner_id":"u1","players":["p1"],"starters":["p1"],"settings":{"wins":8,"losses":6}},{"roster_id":2,"owner_id":"u2","players":["p2"],"starters":["p2"],"settings":{"wins":6,"losses":8}}]`))
		case "/league/l2025/drafts":
			league2025Calls.Add(1)
			_, _ = w.Write([]byte(`[{"draft_id":"d2025"}]`))
		case "/draft/d2025/picks":
			league2025Calls.Add(1)
			_, _ = w.Write([]byte(`[{"player_id":"p1","roster_id":1,"round":1,"pick_no":1},{"player_id":"p2","roster_id":2,"round":1,"pick_no":2}]`))
		case "/league/l2025/matchups/1":
			league2025Calls.Add(1)
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":110,"players":["p1"],"starters":["p1"],"starters_points":[110.0],"players_points":{"p1":110.0}},{"roster_id":2,"matchup_id":1,"points":95,"players":["p2"],"starters":["p2"],"starters_points":[95.0],"players_points":{"p2":95.0}}]`))
		case "/league/l2025/matchups/2":
			league2025Calls.Add(1)
			_, _ = w.Write([]byte(`[]`))
		case "/league/l2025/winners_bracket":
			league2025Calls.Add(1)
			if league2025Status.Load().(string) == "complete" {
				_, _ = w.Write([]byte(`[{"r":1,"m":1,"t1":1,"t2":2,"w":2,"l":1,"p":1}]`))
			} else {
				_, _ = w.Write([]byte(`[]`))
			}
		case "/league/l2025/losers_bracket":
			league2025Calls.Add(1)
			_, _ = w.Write([]byte(`[]`))
		case "/league/l2026/users", "/league/l2026/rosters", "/league/l2026/drafts",
			"/league/l2026/matchups/1", "/league/l2026/winners_bracket", "/league/l2026/losers_bracket":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := newFakeStore(func() time.Time { return now })
	svc := NewService(Config{
		SleeperUserID:       "u1",
		SleeperMainLeagueID: "l2025",
		StartSeason:         2024,
		EndSeason:           0, // auto-discover 2026 via /state/nfl
		PlayersRefreshTTL:   24 * time.Hour,
	}, sleeper.NewClient(srv.URL, 5*time.Second), store)
	svc.SetNowFunc(func() time.Time { return now })

	ctx := context.Background()

	// Run 1: refreshes players, syncs l2024 (complete), l2025 (in_season), l2026 (pre_draft).
	r1, err := svc.RunTracked(ctx, "incremental")
	if err != nil {
		t.Fatalf("run 1: %v", err)
	}
	if !r1.PlayersRefreshed || r1.Players != 2 || r1.Leagues != 3 || r1.SkippedCompleteLeagues != 0 {
		t.Fatalf("unexpected run 1 summary: %+v", r1)
	}
	if store.leagues["l2026"].CanonicalLeagueID.String != "l2025" {
		t.Fatalf("expected l2026 to auto-inherit canonical id l2025, got %#v", store.leagues["l2026"].CanonicalLeagueID)
	}

	// Run 2 (+1h): skips players & l2024, completes l2025, re-checks pre_draft l2026.
	now = now.Add(1 * time.Hour)
	league2025Status.Store("complete")
	league2024Calls.Store(0)
	league2025Calls.Store(0)

	r2, err := svc.RunTracked(ctx, "incremental")
	if err != nil {
		t.Fatalf("run 2: %v", err)
	}
	if r2.PlayersRefreshed || playersCalls.Load() != 1 {
		t.Fatalf("expected players refresh skipped on run 2; refreshed=%t calls=%d", r2.PlayersRefreshed, playersCalls.Load())
	}
	if r2.SkippedCompleteLeagues != 1 || r2.Leagues != 2 || league2024Calls.Load() != 0 || league2025Calls.Load() == 0 {
		t.Fatalf("unexpected run 2 summary=%+v l2024Calls=%d l2025Calls=%d", r2, league2024Calls.Load(), league2025Calls.Load())
	}

	// Run 3 (+25h): refreshes players again, skips both completed l2024 & l2025.
	now = now.Add(25 * time.Hour)
	league2024Calls.Store(0)
	league2025Calls.Store(0)

	r3, err := svc.RunTracked(ctx, "incremental")
	if err != nil {
		t.Fatalf("run 3: %v", err)
	}
	if !r3.PlayersRefreshed || playersCalls.Load() != 2 {
		t.Fatalf("expected players refresh on run 3; refreshed=%t calls=%d", r3.PlayersRefreshed, playersCalls.Load())
	}
	if r3.SkippedCompleteLeagues != 2 || r3.Leagues != 1 || league2024Calls.Load() != 0 || league2025Calls.Load() != 0 {
		t.Fatalf("unexpected run 3 summary=%+v l2024Calls=%d l2025Calls=%d", r3, league2024Calls.Load(), league2025Calls.Load())
	}
}

func TestRunTrackedLockContentionAndOutagePreservesArchive(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	var apiCalls atomic.Int32
	var outage atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		if outage.Load() {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/players/nfl":
			_, _ = w.Write([]byte(`{"p1":{"player_id":"p1","first_name":"Pat","last_name":"One"}}`))
		case "/user/u1/leagues/nfl/2025":
			_, _ = w.Write([]byte(`[{"league_id":"l2025","season":"2025","name":"Main 2025","status":"in_season","total_rosters":1}]`))
		case "/league/l2025/users":
			_, _ = w.Write([]byte(`[{"user_id":"u1","display_name":"Alice"}]`))
		case "/league/l2025/rosters":
			_, _ = w.Write([]byte(`[{"roster_id":1,"owner_id":"u1","players":["p1"],"starters":["p1"],"settings":{"wins":1,"losses":0}}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	store := newFakeStore(func() time.Time { return now })
	svc := NewService(Config{
		SleeperUserID:       "u1",
		SleeperMainLeagueID: "l2025",
		StartSeason:         2025,
		EndSeason:           2025,
	}, sleeper.NewClient(srv.URL, 5*time.Second), store)
	svc.SetNowFunc(func() time.Time { return now })

	// Lock held elsewhere: returns ErrSyncLocked with zero API calls and zero run rows.
	contended := &fakeLocker{locked: false}
	svc.SetLocker(contended)
	if _, err := svc.RunTracked(context.Background(), "incremental"); !errors.Is(err, ErrSyncLocked) {
		t.Fatalf("expected ErrSyncLocked, got %v", err)
	}
	if apiCalls.Load() != 0 || len(store.syncRuns) != 0 {
		t.Fatalf("contended run touched API (%d) or recorded run (%d)", apiCalls.Load(), len(store.syncRuns))
	}

	// Acquire lock and archive initial data.
	free := &fakeLocker{locked: true}
	svc.SetLocker(free)
	if _, err := svc.RunTracked(context.Background(), "incremental"); err != nil {
		t.Fatalf("initial run: %v", err)
	}
	if free.unlocks != 1 || len(store.leagues) != 1 || len(store.teams) != 1 {
		t.Fatalf("unexpected state after initial run: unlocks=%d leagues=%d teams=%d", free.unlocks, len(store.leagues), len(store.teams))
	}

	// Simulate Sleeper outage: run fails, records error, existing archive preserved intact.
	outage.Store(true)
	if _, err := svc.RunTracked(context.Background(), "incremental"); err == nil {
		t.Fatal("expected outage run to return error")
	}
	if free.unlocks != 2 {
		t.Fatalf("expected unlock on failure, got %d", free.unlocks)
	}
	runs, err := svc.RecentSyncRuns(context.Background(), 5)
	if err != nil || len(runs) != 2 {
		t.Fatalf("RecentSyncRuns = (len=%d, err=%v), want 2", len(runs), err)
	}
	if runs[0].Status != "failed" || !strings.Contains(runs[0].ErrorMessage, "503") {
		t.Fatalf("expected latest run failed with 503, got %+v", runs[0])
	}
	if len(store.leagues) != 1 || len(store.teams) != 1 || len(store.players) != 1 {
		t.Fatalf("outage altered preserved archive: leagues=%d teams=%d players=%d", len(store.leagues), len(store.teams), len(store.players))
	}
}

func TestInProgressLeagueKeepsFinalStandingsZeroUntilComplete(t *testing.T) {
	var status atomic.Value
	status.Store("in_season")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/players/nfl":
			_, _ = w.Write([]byte(`{"p1":{"player_id":"p1","first_name":"Pat","last_name":"One"}}`))
		case "/user/u1/leagues/nfl/2026":
			_, _ = fmt.Fprintf(w, `[{"league_id":"l2026","season":"2026","name":"Main 2026","status":%q,"total_rosters":2,"settings":{"playoff_week_start":15,"leg":17,"last_scored_leg":16}}]`, status.Load().(string))
		case "/league/l2026/users":
			_, _ = w.Write([]byte(`[{"user_id":"u1","display_name":"SeedOne"},{"user_id":"u2","display_name":"SeedTwo"}]`))
		case "/league/l2026/rosters":
			_, _ = w.Write([]byte(`[{"roster_id":1,"owner_id":"u1","settings":{"wins":12,"losses":2}},{"roster_id":2,"owner_id":"u2","settings":{"wins":9,"losses":5}}]`))
		case "/league/l2026/winners_bracket":
			if status.Load().(string) == "complete" {
				_, _ = w.Write([]byte(`[{"r":1,"m":1,"t1":1,"t2":2,"w":2,"l":1,"p":1}]`))
			} else {
				_, _ = w.Write([]byte(`[{"r":1,"m":1,"t1":1,"t2":2,"w":2,"l":1,"p":1}]`))
			}
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	store := newFakeStore(time.Now)
	svc := NewService(Config{
		SleeperUserID:       "u1",
		SleeperMainLeagueID: "l2026",
		StartSeason:         2026,
		EndSeason:           2026,
	}, sleeper.NewClient(srv.URL, 5*time.Second), store)

	if _, err := svc.ArchiveBasic(context.Background()); err != nil {
		t.Fatalf("ArchiveBasic (in_season): %v", err)
	}
	dbLeague := store.leagues["l2026"]
	t1 := store.teams[fmt.Sprintf("%d:1", dbLeague.ID)]
	t2 := store.teams[fmt.Sprintf("%d:2", dbLeague.ID)]
	if t1.Standing != 1 || t2.Standing != 2 {
		t.Fatalf("expected live standings 1/2, got %d/%d", t1.Standing, t2.Standing)
	}
	if t1.FinalStanding != 0 || t2.FinalStanding != 0 {
		t.Fatalf("expected final_standing 0 while in_season, got %d/%d", t1.FinalStanding, t2.FinalStanding)
	}

	// Once Sleeper marks status complete, bracket placement writes final standings.
	status.Store("complete")
	if _, err := svc.SyncIncremental(context.Background()); err != nil {
		t.Fatalf("SyncIncremental (complete): %v", err)
	}
	t1 = store.teams[fmt.Sprintf("%d:1", dbLeague.ID)]
	t2 = store.teams[fmt.Sprintf("%d:2", dbLeague.ID)]
	if t2.FinalStanding != 1 || t1.FinalStanding != 2 {
		t.Fatalf("expected completed final standings roster2=1 roster1=2, got roster2=%d roster1=%d", t2.FinalStanding, t1.FinalStanding)
	}
}

func TestPlayerPointsAndStarterSlotsAndNilSafeJSON(t *testing.T) {
	store := newFakeStore(nil)
	ctx := context.Background()

	for _, id := range []string{"p1", "p2", "p3", "p4", "p5", "p6"} {
		if _, err := store.UpsertPlayer(ctx, sleeperdb.UpsertPlayerParams{SleeperID: id, Name: id}); err != nil {
			t.Fatalf("upsert player %s: %v", id, err)
		}
	}

	league := sleeper.League{
		LeagueID:        "l1",
		Season:          "2025",
		Name:            "Slots League",
		Status:          "complete",
		TotalRosters:    1,
		RosterPositions: []string{"QB", "RB", "FLEX", "DEF", "BN", "IR", "TAXI"},
	}
	emptyPosLeague := sleeper.League{
		LeagueID:     "l2",
		Season:       "2024",
		Name:         "No Slots League",
		Status:       "complete",
		TotalRosters: 1,
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/league/l1/matchups/1":
			_, _ = w.Write([]byte(`[{
				"roster_id":1,"matchup_id":1,"points":31.50,
				"starters":["p1","p2","p3","p4"],
				"starters_points":[24.5,0.0,-0.001,-1.5],
				"players":["p1","p2","p3","p4","p5","p6"],
				"players_points":{"p1":24.5,"p2":0.0,"p3":-0.001,"p4":-1.5,"p5":8.5,"p6":null}
			}]`))
		case "/league/l1/matchups/2", "/league/l2/matchups/2":
			_, _ = w.Write([]byte(`[]`))
		case "/league/l2/matchups/1":
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":10.0,"starters":["p1"],"players":["p1"]}]`))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := NewService(Config{SleeperUserID: "u1", StartSeason: 2024, EndSeason: 2025}, sleeper.NewClient(srv.URL, 5*time.Second), store)
	plans := []SeasonPlan{
		{Season: 2025, Leagues: []sleeper.League{league}},
		{Season: 2024, Leagues: []sleeper.League{emptyPosLeague}},
	}
	summary, err := func() (Summary, error) {
		_, leagueIDs, err := svc.archiveLeaguesFromPlans(ctx, plans)
		if err != nil {
			return Summary{}, err
		}
		mCount, cached, err := svc.archiveMatchupsFromPlans(ctx, plans, leagueIDs)
		if err != nil {
			return Summary{}, err
		}
		rCount, err := svc.archiveWeeklyRostersFromPlans(ctx, plans, leagueIDs, cached)
		return Summary{MatchupEntries: mCount, WeeklyRosterEntries: rCount}, err
	}()
	if err != nil {
		t.Fatalf("archive failed: %v", err)
	}
	if summary.MatchupEntries != 2 || summary.WeeklyRosterEntries != 7 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	l1ID := store.leagues["l1"].ID
	byPlayer := make(map[string]sleeperdb.Roster)
	for _, r := range store.rosters {
		if r.LeagueID != l1ID || r.Week != 1 {
			continue
		}
		for _, p := range store.players {
			if p.ID == r.PlayerID {
				byPlayer[p.SleeperID] = r
			}
		}
	}
	want := map[string]struct {
		slot    string
		starter bool
		valid   bool
		points  string
	}{
		"p1": {"QB", true, true, "24.50"},
		"p2": {"RB", true, true, "0.00"},
		"p3": {"FLEX", true, true, "0.00"},
		"p4": {"DEF", true, true, "-1.50"},
		"p5": {"bench", false, true, "8.50"},
		"p6": {"bench", false, false, ""},
	}
	for pid, w := range want {
		got, ok := byPlayer[pid]
		if !ok {
			t.Fatalf("missing roster row for %s", pid)
		}
		if got.RosterSlot != w.slot || got.IsStarter != w.starter || got.Points.Valid != w.valid || got.Points.String != w.points {
			t.Fatalf("%s got=%+v want=%+v", pid, got, w)
		}
	}

	l2ID := store.leagues["l2"].ID
	l2Matchup := store.matchups[fmt.Sprintf("%d:1:1:1", l2ID)]
	if string(l2Matchup.StartersPoints) != "[]" || string(l2Matchup.PlayersPoints) != "{}" {
		t.Fatalf("nil JSON fields must serialize to [] and {}, got starters_points=%s players_points=%s", l2Matchup.StartersPoints, l2Matchup.PlayersPoints)
	}
	l2Roster := store.rosters[fmt.Sprintf("%d:1:1:%d", l2ID, store.players["p1"].ID)]
	if l2Roster.RosterSlot != "starter" || l2Roster.Points.Valid {
		t.Fatalf("empty roster_positions starter fallback got=%+v, want slot=starter points=NULL", l2Roster)
	}
}

func TestIncrementalSyncUnfreezesCompletedLeagueWithoutPlayerScoresThenRefreezes(t *testing.T) {
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	var matchupCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/players/nfl":
			_, _ = w.Write([]byte(`{"p1":{"player_id":"p1","first_name":"Pat","last_name":"One","position":"QB"}}`))
		case "/user/u1/leagues/nfl/2024":
			_, _ = w.Write([]byte(`[{"league_id":"l2024","season":"2024","name":"Main 2024","status":"complete","total_rosters":2,"roster_positions":["QB","BN"],"settings":{"playoff_week_start":1}}]`))
		case "/league/l2024/users":
			_, _ = w.Write([]byte(`[{"user_id":"u1","display_name":"Alice"},{"user_id":"u2","display_name":"Bob"}]`))
		case "/league/l2024/rosters":
			_, _ = w.Write([]byte(`[{"roster_id":1,"owner_id":"u1","players":["p1"],"starters":["p1"],"settings":{"wins":10,"losses":4}},{"roster_id":2,"owner_id":"u2","settings":{"wins":4,"losses":10}}]`))
		case "/league/l2024/drafts":
			_, _ = w.Write([]byte(`[{"draft_id":"d2024"}]`))
		case "/draft/d2024/picks":
			_, _ = w.Write([]byte(`[{"player_id":"p1","roster_id":1,"round":1,"pick_no":1}]`))
		case "/league/l2024/matchups/1":
			matchupCalls.Add(1)
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":24.5,"players":["p1"],"starters":["p1"],"starters_points":[24.5],"players_points":{"p1":24.5}},{"roster_id":2,"matchup_id":1,"points":0,"players":[],"starters":[],"starters_points":[],"players_points":{}}]`))
		case "/league/l2024/matchups/2":
			_, _ = w.Write([]byte(`[]`))
		case "/league/l2024/winners_bracket":
			_, _ = w.Write([]byte(`[{"r":1,"m":1,"t1":1,"t2":2,"w":1,"l":2,"p":1}]`))
		case "/league/l2024/losers_bracket":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := newFakeStore(func() time.Time { return now })
	ctx := context.Background()
	l, _ := store.UpsertLeague(ctx, sleeperdb.UpsertLeagueParams{SleeperLeagueID: "l2024", Season: 2024, Name: "Main 2024", Status: "complete", TotalRosters: 2})
	p, _ := store.UpsertPlayer(ctx, sleeperdb.UpsertPlayerParams{SleeperID: "p1", Name: "Pat One"})
	t1, _ := store.UpsertTeam(ctx, sleeperdb.UpsertTeamParams{LeagueID: l.ID, RosterID: 1, OwnerID: "u1", TeamName: "Alpha", FinalStanding: 1})
	_, _ = store.UpsertTeam(ctx, sleeperdb.UpsertTeamParams{LeagueID: l.ID, RosterID: 2, OwnerID: "u2", TeamName: "Beta", FinalStanding: 2})
	_, _ = store.UpsertDraftPick(ctx, sleeperdb.UpsertDraftPickParams{LeagueID: l.ID, DraftID: "d2024", TeamID: t1.ID, PlayerID: p.ID, OverallPick: 1, RoundNum: 1, RoundPick: 1})
	_, _ = store.UpsertMatchup(ctx, sleeperdb.UpsertMatchupParams{LeagueID: l.ID, Week: 1, MatchupID: 1, RosterID: 1, Points: "24.50", Starters: []byte(`["p1"]`), Players: []byte(`["p1"]`), StartersPoints: []byte(`[]`), PlayersPoints: []byte(`{}`)})
	_, _ = store.UpsertPlayoffBracketMatchup(ctx, sleeperdb.UpsertPlayoffBracketMatchupParams{LeagueID: l.ID, BracketType: "WINNERS_BRACKET", RoundNum: 1, MatchupID: 1, Placement: sql.NullInt32{Int32: 1, Valid: true}, WinnerRosterID: sql.NullInt32{Int32: 1, Valid: true}, LoserRosterID: sql.NullInt32{Int32: 2, Valid: true}})
	// Pre-migration weekly roster entry with NULL points.
	_, _ = store.UpsertRosterEntry(ctx, sleeperdb.UpsertRosterEntryParams{LeagueID: l.ID, Week: 1, RosterID: 1, PlayerID: p.ID, RosterSlot: "starter", IsStarter: true, Points: sql.NullString{}})

	svc := NewService(Config{SleeperUserID: "u1", SleeperMainLeagueID: "l2024", StartSeason: 2024, EndSeason: 2024, PlayersRefreshTTL: 24 * time.Hour}, sleeper.NewClient(srv.URL, 5*time.Second), store)
	svc.SetNowFunc(func() time.Time { return now })

	r1, err := svc.RunTracked(ctx, "incremental")
	if err != nil {
		t.Fatalf("run 1: %v", err)
	}
	if r1.SkippedCompleteLeagues != 0 || r1.Leagues != 1 || matchupCalls.Load() != 1 {
		t.Fatalf("expected unscored complete league to backfill once (single matchup fetch); summary=%+v matchupCalls=%d", r1, matchupCalls.Load())
	}
	updatedRoster := store.rosters[fmt.Sprintf("%d:1:1:%d", l.ID, p.ID)]
	if !updatedRoster.Points.Valid || updatedRoster.Points.String != "24.50" || updatedRoster.RosterSlot != "QB" {
		t.Fatalf("expected backfilled score 24.50 and slot QB, got %+v", updatedRoster)
	}

	matchupCalls.Store(0)
	r2, err := svc.RunTracked(ctx, "incremental")
	if err != nil {
		t.Fatalf("run 2: %v", err)
	}
	if r2.SkippedCompleteLeagues != 1 || r2.Leagues != 0 || matchupCalls.Load() != 0 {
		t.Fatalf("expected backfilled complete league to freeze on run 2; summary=%+v matchupCalls=%d", r2, matchupCalls.Load())
	}
}

func TestInProgressHygienePrunesDroppedPlayersStaleMatchupIDsAndBoundsFutureWeeks(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore(nil)
	p1, _ := store.UpsertPlayer(ctx, sleeperdb.UpsertPlayerParams{SleeperID: "p1", Name: "Keep Player"})
	p2, _ := store.UpsertPlayer(ctx, sleeperdb.UpsertPlayerParams{SleeperID: "p2", Name: "Dropped Player"})

	var week6Calls atomic.Int32
	var preDraftMatchupCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/league/live/users":
			_, _ = w.Write([]byte(`[{"user_id":"u1","display_name":"Alice"}]`))
		case "/league/live/rosters":
			_, _ = w.Write([]byte(`[{"roster_id":1,"owner_id":"u1","players":["p1"],"starters":["p1"],"settings":{"wins":3,"losses":1}}]`))
		case "/league/live/matchups/1", "/league/live/matchups/2", "/league/live/matchups/3", "/league/live/matchups/4":
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":100.0,"players":["p1"],"starters":["p1"],"starters_points":[100.0],"players_points":{"p1":100.0}}]`))
		case "/league/live/matchups/5":
			// Transitioned from matchup_id=null (-1) to matchup_id=1 and dropped p2.
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":24.0,"players":["p1"],"starters":["p1"],"starters_points":[24.0],"players_points":{"p1":24.0}}]`))
		case "/league/live/matchups/6":
			week6Calls.Add(1)
			_, _ = w.Write([]byte(`[{"roster_id":1,"matchup_id":1,"points":0.0}]`))
		default:
			if strings.HasPrefix(r.URL.Path, "/league/pre/matchups/") {
				preDraftMatchupCalls.Add(1)
				_, _ = w.Write([]byte(`[]`))
				return
			}
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	l, _ := store.UpsertLeague(ctx, sleeperdb.UpsertLeagueParams{SleeperLeagueID: "live", Season: 2026, Name: "Live", Status: "in_season", TotalRosters: 1})
	// Pre-existing ghost rows: p2 on week 0 and week 5, and negative matchup_id placeholder on week 5.
	_, _ = store.UpsertRosterEntry(ctx, sleeperdb.UpsertRosterEntryParams{LeagueID: l.ID, Week: 0, RosterID: 1, PlayerID: p2.ID, RosterSlot: "bench"})
	_, _ = store.UpsertRosterEntry(ctx, sleeperdb.UpsertRosterEntryParams{LeagueID: l.ID, Week: 5, RosterID: 1, PlayerID: p2.ID, RosterSlot: "WR", IsStarter: true, Points: sql.NullString{String: "15.00", Valid: true}})
	_, _ = store.UpsertMatchup(ctx, sleeperdb.UpsertMatchupParams{LeagueID: l.ID, Week: 5, MatchupID: -1, RosterID: 1, Points: "0.00"})

	liveLeague := sleeper.League{
		LeagueID:        "live",
		Season:          "2026",
		Name:            "Live",
		Status:          "in_season",
		TotalRosters:    1,
		RosterPositions: []string{"QB", "BN"},
		Settings:        []byte(`{"leg":5,"last_scored_leg":4}`),
	}
	preLeague := sleeper.League{
		LeagueID:     "pre",
		Season:       "2027",
		Name:         "Pre",
		Status:       "pre_draft",
		TotalRosters: 1,
	}

	svc := NewService(Config{SleeperUserID: "u1", StartSeason: 2026, EndSeason: 2027}, sleeper.NewClient(srv.URL, 5*time.Second), store)
	plans := []SeasonPlan{
		{Season: 2026, Leagues: []sleeper.League{liveLeague}},
		{Season: 2027, Leagues: []sleeper.League{preLeague}},
	}
	_, leagueIDs, err := svc.archiveLeaguesFromPlans(ctx, plans)
	if err != nil {
		t.Fatalf("archiveLeaguesFromPlans: %v", err)
	}
	if _, _, err := svc.archiveTeamsAndRostersFromPlans(ctx, plans[:1], leagueIDs); err != nil {
		t.Fatalf("archiveTeamsAndRostersFromPlans: %v", err)
	}
	_, cached, err := svc.archiveMatchupsFromPlans(ctx, plans, leagueIDs)
	if err != nil {
		t.Fatalf("archiveMatchupsFromPlans: %v", err)
	}
	if _, err := svc.archiveWeeklyRostersFromPlans(ctx, plans, leagueIDs, cached); err != nil {
		t.Fatalf("archiveWeeklyRostersFromPlans: %v", err)
	}

	if week6Calls.Load() != 0 {
		t.Fatalf("expected sync to stop after leg=5, got %d week-6 requests", week6Calls.Load())
	}
	if preDraftMatchupCalls.Load() != 0 {
		t.Fatalf("expected pre_draft league to skip /matchups/, got %d requests", preDraftMatchupCalls.Load())
	}
	if _, ok := store.rosters[fmt.Sprintf("%d:0:1:%d", l.ID, p2.ID)]; ok {
		t.Fatal("expected dropped player p2 pruned from week 0 roster")
	}
	if _, ok := store.rosters[fmt.Sprintf("%d:5:1:%d", l.ID, p2.ID)]; ok {
		t.Fatal("expected dropped player p2 pruned from week 5 roster")
	}
	if _, ok := store.rosters[fmt.Sprintf("%d:5:1:%d", l.ID, p1.ID)]; !ok {
		t.Fatal("expected active player p1 retained on week 5 roster")
	}
	if _, ok := store.matchups[fmt.Sprintf("%d:5:-1:1", l.ID)]; ok {
		t.Fatal("expected stale placeholder matchup_id=-1 pruned for week 5")
	}
	if _, ok := store.matchups[fmt.Sprintf("%d:5:1:1", l.ID)]; !ok {
		t.Fatal("expected active matchup_id=1 retained for week 5")
	}
}

func TestSchemaChecksRejectNilDB(t *testing.T) {
	ctx := context.Background()
	if _, err := HasSyncRunsSchema(ctx, nil); err == nil {
		t.Fatal("HasSyncRunsSchema(nil) = nil, want error")
	}
	if _, err := HasMatchupPlayerScoresSchema(ctx, nil); err == nil {
		t.Fatal("HasMatchupPlayerScoresSchema(nil) = nil, want error")
	}
}
