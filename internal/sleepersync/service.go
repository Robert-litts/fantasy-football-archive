package sleepersync

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

type Config struct {
	SleeperUserID       string
	SleeperMainLeagueID string
	SleeperSport        string
	StartSeason         int
	EndSeason           int
	PlayersRefreshTTL   time.Duration
}

type SeasonPlan struct {
	Season  int
	Leagues []sleeper.League
}

type Summary struct {
	Players                int
	Leagues                int
	Teams                  int
	CurrentRosterEntries   int
	DraftPicks             int
	MatchupEntries         int
	WeeklyRosterEntries    int
	PlayoffBracketMatchups int
	SkippedCompleteLeagues int
	PlayersRefreshed       bool
}

type Store interface {
	ListLeagues(context.Context) ([]sleeperdb.League, error)
	ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error)
	UpsertPlayer(context.Context, sleeperdb.UpsertPlayerParams) (sleeperdb.Player, error)
	GetPlayerBySleeperID(context.Context, string) (sleeperdb.Player, error)
	UpsertLeague(context.Context, sleeperdb.UpsertLeagueParams) (sleeperdb.League, error)
	GetLeagueBySleeperID(context.Context, string) (sleeperdb.League, error)
	UpdateLeagueCanonicalLeagueID(context.Context, sleeperdb.UpdateLeagueCanonicalLeagueIDParams) (sleeperdb.League, error)
	UpsertTeam(context.Context, sleeperdb.UpsertTeamParams) (sleeperdb.Team, error)
	GetTeamByLeagueAndRoster(context.Context, sleeperdb.GetTeamByLeagueAndRosterParams) (sleeperdb.Team, error)
	UpdateTeamFinalStanding(context.Context, sleeperdb.UpdateTeamFinalStandingParams) error
	ResetLeagueFinalStandings(context.Context, int64) error
	ClearLeagueFinalStandings(context.Context, int64) error
	UpsertRosterEntry(context.Context, sleeperdb.UpsertRosterEntryParams) (sleeperdb.Roster, error)
	DeleteStaleRosterEntries(context.Context, int64, int32, int32, []int64) error
	UpsertDraftPick(context.Context, sleeperdb.UpsertDraftPickParams) (sleeperdb.Draft, error)
	UpsertMatchup(context.Context, sleeperdb.UpsertMatchupParams) (sleeperdb.Matchup, error)
	DeleteStaleMatchupEntries(context.Context, sleeperdb.DeleteStaleMatchupEntriesParams) error
	UpsertPlayoffBracketMatchup(context.Context, sleeperdb.UpsertPlayoffBracketMatchupParams) (sleeperdb.PlayoffBracketMatchup, error)
	CreateSyncRun(context.Context, sleeperdb.CreateSyncRunParams) (sleeperdb.SleeperSyncRun, error)
	FinishSyncRun(context.Context, sleeperdb.FinishSyncRunParams) (sleeperdb.SleeperSyncRun, error)
	GetLatestSuccessfulPlayersSync(context.Context) (sleeperdb.SleeperSyncRun, error)
	ListRecentSyncRuns(context.Context, int32) ([]sleeperdb.SleeperSyncRun, error)
}

var _ Store = (*sleeperdb.Queries)(nil)

type leagueSettings struct {
	PlayoffWeekStart int `json:"playoff_week_start"`
	Leg              int `json:"leg"`
	LastScoredLeg    int `json:"last_scored_leg"`
}

const (
	defaultStartSeason       = 2022
	defaultPlayersRefreshTTL = 24 * time.Hour
	maxMatchupWeekProbeLimit = 30
)

type Service struct {
	cfg    Config
	client *sleeper.Client
	store  Store
	locker Locker
	now    func() time.Time
}

func NewService(cfg Config, client *sleeper.Client, store Store) *Service {
	if strings.TrimSpace(cfg.SleeperSport) == "" {
		cfg.SleeperSport = "nfl"
	}
	if cfg.StartSeason <= 0 {
		cfg.StartSeason = defaultStartSeason
	}
	if cfg.PlayersRefreshTTL <= 0 {
		cfg.PlayersRefreshTTL = defaultPlayersRefreshTTL
	}
	return &Service{
		cfg:    cfg,
		client: client,
		store:  store,
		now:    time.Now,
	}
}

func (s *Service) SetLocker(locker Locker) {
	s.locker = locker
}

func (s *Service) SetNowFunc(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

func (s *Service) resolveSeasonRange(ctx context.Context) (int, int, error) {
	start := s.cfg.StartSeason
	if start <= 0 {
		start = defaultStartSeason
	}
	end := s.cfg.EndSeason
	if end <= 0 {
		state, err := s.client.GetSportState(ctx, s.cfg.SleeperSport)
		if err != nil {
			return 0, 0, fmt.Errorf("fetch %s sport state: %w", s.cfg.SleeperSport, err)
		}
		parsed, err := strconv.Atoi(strings.TrimSpace(state.Season))
		if err != nil || parsed <= 0 {
			return 0, 0, fmt.Errorf("invalid %s state season %q", s.cfg.SleeperSport, state.Season)
		}
		end = parsed
	}
	if start > end {
		return 0, 0, fmt.Errorf("start season %d must be less than or equal to end season %d", start, end)
	}
	return start, end, nil
}

func (s *Service) BuildBackfillPlan(ctx context.Context) ([]SeasonPlan, error) {
	startSeason, endSeason, err := s.resolveSeasonRange(ctx)
	if err != nil {
		return nil, err
	}
	plans := make([]SeasonPlan, 0, endSeason-startSeason+1)
	for season := startSeason; season <= endSeason; season++ {
		leagues, err := s.client.GetUserLeagues(ctx, s.cfg.SleeperUserID, s.cfg.SleeperSport, season)
		if err != nil {
			return nil, fmt.Errorf("fetch leagues for season %d: %w", season, err)
		}

		plans = append(plans, SeasonPlan{
			Season:  season,
			Leagues: leagues,
		})
	}

	return plans, nil
}

func (s *Service) LoadPlayers(ctx context.Context) (int, error) {
	players, err := s.client.GetPlayers(ctx, s.cfg.SleeperSport)
	if err != nil {
		return 0, err
	}
	return len(players), nil
}

func (s *Service) LeagueReports(ctx context.Context) ([]sleeperdb.ListLeagueReportsRow, error) {
	if s.store == nil {
		return nil, fmt.Errorf("database queries are not configured")
	}
	return s.store.ListLeagueReports(ctx)
}

func (s *Service) ArchivePlayers(ctx context.Context) (int, error) {
	if s.store == nil {
		return 0, fmt.Errorf("database queries are not configured")
	}

	players, err := s.client.GetPlayers(ctx, s.cfg.SleeperSport)
	if err != nil {
		return 0, err
	}

	count := 0
	for sleeperID, player := range players {
		if player.PlayerID == "" {
			player.PlayerID = sleeperID
		}
		if player.PlayerID == "" {
			continue
		}

		if _, err := s.store.UpsertPlayer(ctx, upsertPlayerParams(player)); err != nil {
			return count, fmt.Errorf("upsert player %s: %w", player.PlayerID, err)
		}
		count++
	}

	return count, nil
}

func (s *Service) ArchiveLeagues(ctx context.Context) (int, error) {
	if s.store == nil {
		return 0, fmt.Errorf("database queries are not configured")
	}

	plans, err := s.BuildBackfillPlan(ctx)
	if err != nil {
		return 0, err
	}

	count, _, err := s.archiveLeaguesFromPlans(ctx, plans)
	return count, err
}

func (s *Service) archiveLeaguesFromPlans(ctx context.Context, plans []SeasonPlan) (int, map[string]int64, error) {
	count := 0
	leagueIDs := make(map[string]int64)
	for _, plan := range plans {
		for _, league := range plan.Leagues {
			if league.LeagueID == "" {
				continue
			}

			dbLeague, err := s.store.UpsertLeague(ctx, upsertLeagueParams(league, plan.Season))
			if err != nil {
				return count, leagueIDs, fmt.Errorf("upsert league %s: %w", league.LeagueID, err)
			}
			leagueIDs[league.LeagueID] = dbLeague.ID
			count++
		}
	}

	if err := s.syncLeagueLineage(ctx); err != nil {
		return count, leagueIDs, err
	}

	return count, leagueIDs, nil
}

func (s *Service) ArchiveTeamsAndRosters(ctx context.Context) (int, int, error) {
	if s.store == nil {
		return 0, 0, fmt.Errorf("database queries are not configured")
	}

	plans, err := s.BuildBackfillPlan(ctx)
	if err != nil {
		return 0, 0, err
	}

	teamCount, rosterEntryCount, err := s.archiveTeamsAndRostersFromPlans(ctx, plans, nil)
	if err != nil {
		return teamCount, rosterEntryCount, err
	}
	if err := s.syncLeagueLineage(ctx); err != nil {
		return teamCount, rosterEntryCount, err
	}
	return teamCount, rosterEntryCount, nil
}

func (s *Service) archiveTeamsAndRostersFromPlans(ctx context.Context, plans []SeasonPlan, leagueIDs map[string]int64) (int, int, error) {
	teamCount := 0
	rosterEntryCount := 0
	for _, plan := range plans {
		for _, league := range plan.Leagues {
			if league.LeagueID == "" {
				continue
			}

			dbLeagueID, err := s.resolveLeagueID(ctx, league, plan.Season, leagueIDs)
			if err != nil {
				return teamCount, rosterEntryCount, err
			}

			users, err := s.client.GetLeagueUsers(ctx, league.LeagueID)
			if err != nil {
				return teamCount, rosterEntryCount, fmt.Errorf("fetch users for league %s: %w", league.LeagueID, err)
			}

			rosters, err := s.client.GetLeagueRosters(ctx, league.LeagueID)
			if err != nil {
				return teamCount, rosterEntryCount, fmt.Errorf("fetch rosters for league %s: %w", league.LeagueID, err)
			}

			usersByID := mapUsersByID(users)
			standings := rankRosters(rosters)
			isComplete := isLeagueComplete(league.Status)
			for _, roster := range rosters {
				user := usersByID[roster.OwnerID]
				if _, err := s.store.UpsertTeam(ctx, upsertTeamParams(dbLeagueID, roster, user, standings[roster.RosterID], isComplete)); err != nil {
					return teamCount, rosterEntryCount, fmt.Errorf("upsert team league %s roster %d: %w", league.LeagueID, roster.RosterID, err)
				}
				teamCount++

				inserted, err := s.archiveRosterEntries(ctx, dbLeagueID, roster, league.RosterPositions)
				if err != nil {
					return teamCount, rosterEntryCount, fmt.Errorf("archive roster entries league %s roster %d: %w", league.LeagueID, roster.RosterID, err)
				}
				rosterEntryCount += inserted
			}
		}
	}

	return teamCount, rosterEntryCount, nil
}

func (s *Service) ArchiveMatchups(ctx context.Context) (int, error) {
	if s.store == nil {
		return 0, fmt.Errorf("database queries are not configured")
	}

	plans, err := s.BuildBackfillPlan(ctx)
	if err != nil {
		return 0, err
	}

	count, _, err := s.archiveMatchupsFromPlans(ctx, plans, nil)
	if err != nil {
		return count, err
	}
	if err := s.syncLeagueLineage(ctx); err != nil {
		return count, err
	}
	return count, nil
}

func (s *Service) archiveMatchupsFromPlans(ctx context.Context, plans []SeasonPlan, leagueIDs map[string]int64) (int, map[string]map[int][]sleeper.Matchup, error) {
	count := 0
	cached := make(map[string]map[int][]sleeper.Matchup)
	for _, plan := range plans {
		for _, league := range plan.Leagues {
			if league.LeagueID == "" {
				continue
			}

			dbLeagueID, err := s.resolveLeagueID(ctx, league, plan.Season, leagueIDs)
			if err != nil {
				return count, cached, err
			}

			byWeek := make(map[int][]sleeper.Matchup)
			cached[league.LeagueID] = byWeek
			settings := parseLeagueSettings(league.Settings)
			maxWeek, bounded := inProgressMaxMatchupWeek(league.Status, settings)
			for week := 1; ; week++ {
				if bounded && week > maxWeek {
					break
				}
				if week > maxMatchupWeekProbeLimit {
					return count, cached, fmt.Errorf("stopped matchup probing for league %s after %d weeks without finding an empty response", league.LeagueID, maxMatchupWeekProbeLimit)
				}

				matchups, err := s.client.GetLeagueMatchups(ctx, league.LeagueID, week)
				if err != nil {
					return count, cached, fmt.Errorf("fetch matchups league %s week %d: %w", league.LeagueID, week, err)
				}
				if len(matchups) == 0 {
					break
				}
				byWeek[week] = matchups

				opponents := matchupOpponents(matchups)
				for _, matchup := range matchups {
					if matchup.RosterID == 0 {
						continue
					}

					isPlayoff := settings.PlayoffWeekStart > 0 && week >= settings.PlayoffWeekStart
					matchupType := "REGULAR"
					if isPlayoff {
						matchupType = "WINNERS_BRACKET"
					}
					matchupID := int32(normalizedMatchupID(matchup))

					if _, err := s.store.UpsertMatchup(ctx, sleeperdb.UpsertMatchupParams{
						LeagueID:         dbLeagueID,
						Week:             int32(week),
						MatchupID:        matchupID,
						RosterID:         int32(matchup.RosterID),
						OpponentRosterID: nullIntValue(opponents[matchup.RosterID]),
						Points:           formatPoints(matchup.Points),
						CustomPoints:     nullFloat(matchup.CustomPoints),
						IsPlayoff:        isPlayoff,
						MatchupType:      matchupType,
						Starters:         mustJSONSlice(matchup.Starters),
						Players:          mustJSONSlice(matchup.Players),
						StartersPoints:   mustJSONSlice(matchup.StartersPoints),
						PlayersPoints:    mustJSONMap(matchup.PlayersPoints),
					}); err != nil {
						return count, cached, fmt.Errorf("upsert matchup league %s week %d roster %d: %w", league.LeagueID, week, matchup.RosterID, err)
					}
					if err := s.store.DeleteStaleMatchupEntries(ctx, sleeperdb.DeleteStaleMatchupEntriesParams{
						LeagueID:  dbLeagueID,
						Week:      int32(week),
						RosterID:  int32(matchup.RosterID),
						MatchupID: matchupID,
					}); err != nil {
						return count, cached, fmt.Errorf("prune stale matchups league %s week %d roster %d: %w", league.LeagueID, week, matchup.RosterID, err)
					}
					count++
				}
			}
		}
	}

	return count, cached, nil
}

func (s *Service) ArchivePlayoffBrackets(ctx context.Context) (int, error) {
	if s.store == nil {
		return 0, fmt.Errorf("database queries are not configured")
	}

	plans, err := s.BuildBackfillPlan(ctx)
	if err != nil {
		return 0, err
	}

	count, err := s.archivePlayoffBracketsFromPlans(ctx, plans, nil)
	if err != nil {
		return count, err
	}
	if err := s.syncLeagueLineage(ctx); err != nil {
		return count, err
	}
	return count, nil
}

func (s *Service) archivePlayoffBracketsFromPlans(ctx context.Context, plans []SeasonPlan, leagueIDs map[string]int64) (int, error) {
	count := 0
	for _, plan := range plans {
		for _, league := range plan.Leagues {
			if league.LeagueID == "" {
				continue
			}

			dbLeagueID, err := s.resolveLeagueID(ctx, league, plan.Season, leagueIDs)
			if err != nil {
				return count, err
			}

			isComplete := isLeagueComplete(league.Status)
			if isComplete {
				if err := s.store.ResetLeagueFinalStandings(ctx, dbLeagueID); err != nil {
					return count, fmt.Errorf("reset final standings league %s: %w", league.LeagueID, err)
				}
			} else {
				if err := s.store.ClearLeagueFinalStandings(ctx, dbLeagueID); err != nil {
					return count, fmt.Errorf("clear final standings league %s: %w", league.LeagueID, err)
				}
			}

			inserted, err := s.archiveBracket(ctx, dbLeagueID, league.LeagueID, "WINNERS_BRACKET", isComplete, s.client.GetLeagueWinnersBracket)
			if err != nil {
				return count, err
			}
			count += inserted

			inserted, err = s.archiveBracket(ctx, dbLeagueID, league.LeagueID, "LOSERS_BRACKET", isComplete, s.client.GetLeagueLosersBracket)
			if err != nil {
				return count, err
			}
			count += inserted
		}
	}

	return count, nil
}

func (s *Service) ArchiveDrafts(ctx context.Context) (int, error) {
	if s.store == nil {
		return 0, fmt.Errorf("database queries are not configured")
	}

	plans, err := s.BuildBackfillPlan(ctx)
	if err != nil {
		return 0, err
	}

	count, err := s.archiveDraftsFromPlans(ctx, plans, nil, true)
	if err != nil {
		return count, err
	}
	if err := s.syncLeagueLineage(ctx); err != nil {
		return count, err
	}
	return count, nil
}

func (s *Service) archiveDraftsFromPlans(ctx context.Context, plans []SeasonPlan, leagueIDs map[string]int64, syncTeams bool) (int, error) {
	count := 0
	for _, plan := range plans {
		for _, league := range plan.Leagues {
			if league.LeagueID == "" {
				continue
			}

			dbLeagueID, err := s.resolveLeagueID(ctx, league, plan.Season, leagueIDs)
			if err != nil {
				return count, err
			}

			if syncTeams {
				if _, _, err := s.archiveTeamsForLeague(ctx, dbLeagueID, league.LeagueID, isLeagueComplete(league.Status)); err != nil {
					return count, fmt.Errorf("archive teams league %s: %w", league.LeagueID, err)
				}
			}

			drafts, err := s.client.GetLeagueDrafts(ctx, league.LeagueID)
			if err != nil {
				return count, fmt.Errorf("fetch drafts league %s: %w", league.LeagueID, err)
			}

			for _, draft := range drafts {
				if draft.DraftID == "" {
					continue
				}

				picks, err := s.client.GetDraftPicks(ctx, draft.DraftID)
				if err != nil {
					return count, fmt.Errorf("fetch draft picks draft %s: %w", draft.DraftID, err)
				}

				for _, pick := range picks {
					if pick.PickNo == 0 || pick.PlayerID == "" {
						continue
					}

					params, err := s.upsertDraftPickParams(ctx, dbLeagueID, league.TotalRosters, draft.DraftID, pick)
					if err != nil {
						return count, fmt.Errorf("map draft pick draft %s pick %d: %w", draft.DraftID, pick.PickNo, err)
					}

					if _, err := s.store.UpsertDraftPick(ctx, params); err != nil {
						return count, fmt.Errorf("upsert draft pick draft %s pick %d: %w", draft.DraftID, pick.PickNo, err)
					}
					count++
				}
			}
		}
	}

	return count, nil
}

func (s *Service) ArchiveWeeklyRosters(ctx context.Context) (int, error) {
	if s.store == nil {
		return 0, fmt.Errorf("database queries are not configured")
	}

	plans, err := s.BuildBackfillPlan(ctx)
	if err != nil {
		return 0, err
	}

	count, err := s.archiveWeeklyRostersFromPlans(ctx, plans, nil, nil)
	if err != nil {
		return count, err
	}
	if err := s.syncLeagueLineage(ctx); err != nil {
		return count, err
	}
	return count, nil
}

func (s *Service) archiveWeeklyRostersFromPlans(ctx context.Context, plans []SeasonPlan, leagueIDs map[string]int64, cachedMatchups map[string]map[int][]sleeper.Matchup) (int, error) {
	count := 0
	for _, plan := range plans {
		for _, league := range plan.Leagues {
			if league.LeagueID == "" {
				continue
			}

			dbLeagueID, err := s.resolveLeagueID(ctx, league, plan.Season, leagueIDs)
			if err != nil {
				return count, err
			}

			if cachedByWeek, ok := cachedMatchups[league.LeagueID]; ok && cachedMatchups != nil {
				weeks := make([]int, 0, len(cachedByWeek))
				for week := range cachedByWeek {
					weeks = append(weeks, week)
				}
				sort.Ints(weeks)
				for _, week := range weeks {
					for _, matchup := range cachedByWeek[week] {
						if matchup.RosterID == 0 {
							continue
						}
						inserted, err := s.archiveWeeklyRosterEntries(ctx, dbLeagueID, week, matchup, league.RosterPositions)
						if err != nil {
							return count, fmt.Errorf("archive weekly roster league %s week %d roster %d: %w", league.LeagueID, week, matchup.RosterID, err)
						}
						count += inserted
					}
				}
				continue
			}

			maxWeek, bounded := inProgressMaxMatchupWeek(league.Status, parseLeagueSettings(league.Settings))
			for week := 1; ; week++ {
				if bounded && week > maxWeek {
					break
				}
				if week > maxMatchupWeekProbeLimit {
					return count, fmt.Errorf("stopped weekly roster probing for league %s after %d weeks without finding an empty response", league.LeagueID, maxMatchupWeekProbeLimit)
				}

				matchups, err := s.client.GetLeagueMatchups(ctx, league.LeagueID, week)
				if err != nil {
					return count, fmt.Errorf("fetch matchups league %s week %d: %w", league.LeagueID, week, err)
				}
				if len(matchups) == 0 {
					break
				}

				for _, matchup := range matchups {
					if matchup.RosterID == 0 {
						continue
					}

					inserted, err := s.archiveWeeklyRosterEntries(ctx, dbLeagueID, week, matchup, league.RosterPositions)
					if err != nil {
						return count, fmt.Errorf("archive weekly roster league %s week %d roster %d: %w", league.LeagueID, week, matchup.RosterID, err)
					}
					count += inserted
				}
			}
		}
	}

	return count, nil
}

func (s *Service) ArchiveBasic(ctx context.Context) (Summary, error) {
	if s.store == nil {
		return Summary{}, fmt.Errorf("database queries are not configured")
	}

	var summary Summary

	playerCount, err := s.ArchivePlayers(ctx)
	if err != nil {
		return summary, err
	}
	summary.Players = playerCount
	summary.PlayersRefreshed = true

	plans, err := s.BuildBackfillPlan(ctx)
	if err != nil {
		return summary, err
	}

	return s.archiveFromPlans(ctx, summary, plans)
}

func (s *Service) SyncIncremental(ctx context.Context) (Summary, error) {
	if s.store == nil {
		return Summary{}, fmt.Errorf("database queries are not configured")
	}

	var summary Summary

	shouldRefreshPlayers, err := s.shouldRefreshPlayers(ctx)
	if err != nil {
		return summary, err
	}
	if shouldRefreshPlayers {
		playerCount, err := s.ArchivePlayers(ctx)
		if err != nil {
			return summary, err
		}
		summary.Players = playerCount
		summary.PlayersRefreshed = true
	}

	plans, err := s.BuildBackfillPlan(ctx)
	if err != nil {
		return summary, err
	}

	reports, err := s.store.ListLeagueReports(ctx)
	if err != nil {
		return summary, fmt.Errorf("list league reports: %w", err)
	}

	completeSet := make(map[string]bool, len(reports))
	for _, report := range reports {
		if strings.EqualFold(strings.TrimSpace(report.Status), "complete") && len(ReportWarnings(report)) == 0 {
			completeSet[report.SleeperLeagueID] = true
		}
	}

	activePlans := make([]SeasonPlan, 0, len(plans))
	for _, plan := range plans {
		activeLeagues := make([]sleeper.League, 0, len(plan.Leagues))
		for _, league := range plan.Leagues {
			if league.LeagueID == "" {
				continue
			}
			if completeSet[league.LeagueID] {
				summary.SkippedCompleteLeagues++
				continue
			}
			activeLeagues = append(activeLeagues, league)
		}
		if len(activeLeagues) > 0 {
			activePlans = append(activePlans, SeasonPlan{
				Season:  plan.Season,
				Leagues: activeLeagues,
			})
		}
	}

	if len(activePlans) == 0 {
		if err := s.syncLeagueLineage(ctx); err != nil {
			return summary, err
		}
		return summary, nil
	}

	return s.archiveFromPlans(ctx, summary, activePlans)
}

func (s *Service) shouldRefreshPlayers(ctx context.Context) (bool, error) {
	latest, err := s.store.GetLatestSuccessfulPlayersSync(ctx)
	if err != nil {
		if err == sql.ErrNoRows {
			return true, nil
		}
		return false, fmt.Errorf("load latest players sync run: %w", err)
	}
	if !latest.FinishedAt.Valid {
		return true, nil
	}
	return s.now().Sub(latest.FinishedAt.Time) >= s.cfg.PlayersRefreshTTL, nil
}

func (s *Service) archiveFromPlans(ctx context.Context, summary Summary, plans []SeasonPlan) (Summary, error) {
	leagueCount, leagueIDs, err := s.archiveLeaguesFromPlans(ctx, plans)
	summary.Leagues = leagueCount
	if err != nil {
		return summary, err
	}

	teamCount, rosterEntryCount, err := s.archiveTeamsAndRostersFromPlans(ctx, plans, leagueIDs)
	summary.Teams = teamCount
	summary.CurrentRosterEntries = rosterEntryCount
	if err != nil {
		return summary, err
	}

	draftCount, err := s.archiveDraftsFromPlans(ctx, plans, leagueIDs, false)
	summary.DraftPicks = draftCount
	if err != nil {
		return summary, err
	}

	matchupCount, cachedMatchups, err := s.archiveMatchupsFromPlans(ctx, plans, leagueIDs)
	summary.MatchupEntries = matchupCount
	if err != nil {
		return summary, err
	}

	weeklyRosterCount, err := s.archiveWeeklyRostersFromPlans(ctx, plans, leagueIDs, cachedMatchups)
	summary.WeeklyRosterEntries = weeklyRosterCount
	if err != nil {
		return summary, err
	}

	bracketCount, err := s.archivePlayoffBracketsFromPlans(ctx, plans, leagueIDs)
	summary.PlayoffBracketMatchups = bracketCount
	if err != nil {
		return summary, err
	}

	return summary, nil
}

func (s *Service) RunTracked(ctx context.Context, mode string) (Summary, error) {
	if s.store == nil {
		return Summary{}, fmt.Errorf("database queries are not configured")
	}

	var runFn func(context.Context) (Summary, error)
	switch mode {
	case "incremental":
		runFn = s.SyncIncremental
	case "backfill-basic":
		runFn = s.ArchiveBasic
	default:
		return Summary{}, fmt.Errorf("unsupported tracked sync mode %q", mode)
	}

	if s.locker != nil {
		unlock, locked, err := s.locker.TryLock(ctx)
		if err != nil {
			return Summary{}, err
		}
		if !locked {
			return Summary{}, ErrSyncLocked
		}
		defer unlock()
	}

	run, err := s.store.CreateSyncRun(ctx, sleeperdb.CreateSyncRunParams{
		Mode:   mode,
		Status: "running",
	})
	if err != nil {
		return Summary{}, fmt.Errorf("create sync run record: %w", err)
	}

	summary, runErr := runFn(ctx)

	status := "succeeded"
	errMsg := ""
	if runErr != nil {
		status = "failed"
		errMsg = runErr.Error()
	}

	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, finishErr := s.store.FinishSyncRun(finishCtx, sleeperdb.FinishSyncRunParams{
		ID:                           run.ID,
		Status:                       status,
		PlayersSynced:                int32(summary.Players),
		LeaguesSynced:                int32(summary.Leagues),
		TeamsSynced:                  int32(summary.Teams),
		CurrentRosterEntriesSynced:   int32(summary.CurrentRosterEntries),
		DraftPicksSynced:             int32(summary.DraftPicks),
		MatchupEntriesSynced:         int32(summary.MatchupEntries),
		WeeklyRosterEntriesSynced:    int32(summary.WeeklyRosterEntries),
		PlayoffBracketMatchupsSynced: int32(summary.PlayoffBracketMatchups),
		SkippedCompleteLeagues:       int32(summary.SkippedCompleteLeagues),
		PlayersRefreshed:             summary.PlayersRefreshed,
		ErrorMessage:                 errMsg,
	})
	if runErr != nil {
		return summary, runErr
	}
	if finishErr != nil {
		return summary, fmt.Errorf("finish sync run record: %w", finishErr)
	}
	return summary, nil
}

func (s *Service) RecentSyncRuns(ctx context.Context, limit int32) ([]sleeperdb.SleeperSyncRun, error) {
	if s.store == nil {
		return nil, fmt.Errorf("database queries are not configured")
	}
	if limit <= 0 {
		limit = 10
	}
	return s.store.ListRecentSyncRuns(ctx, limit)
}

func (s *Service) resolveLeagueID(ctx context.Context, league sleeper.League, fallbackSeason int, leagueIDs map[string]int64) (int64, error) {
	if id, ok := leagueIDs[league.LeagueID]; ok {
		return id, nil
	}
	dbLeague, err := s.store.UpsertLeague(ctx, upsertLeagueParams(league, fallbackSeason))
	if err != nil {
		return 0, fmt.Errorf("upsert league %s: %w", league.LeagueID, err)
	}
	return dbLeague.ID, nil
}

type bracketFetcher func(context.Context, string) ([]sleeper.BracketMatchup, error)

func upsertLeagueParams(league sleeper.League, fallbackSeason int) sleeperdb.UpsertLeagueParams {
	season := fallbackSeason
	if parsed, err := strconv.Atoi(league.Season); err == nil {
		season = parsed
	}

	return sleeperdb.UpsertLeagueParams{
		SleeperLeagueID:   league.LeagueID,
		PreviousLeagueID:  nullString(league.PreviousLeagueID),
		CanonicalLeagueID: sql.NullString{},
		Season:            int32(season),
		Name:              league.Name,
		Status:            league.Status,
		Sport:             valueOrDefault(league.Sport, "nfl"),
		TotalRosters:      int32(league.TotalRosters),
		DraftID:           nullString(league.DraftID),
		Avatar:            nullString(league.Avatar),
		RosterPositions:   mustJSON(league.RosterPositions, []byte("[]")),
		ScoringSettings:   mustRawJSON(league.ScoringSettings, []byte("{}")),
		LeagueSettings:    mustRawJSON(league.Settings, []byte("{}")),
	}
}

func (s *Service) syncLeagueLineage(ctx context.Context) error {
	seedLeagueID := strings.TrimSpace(s.cfg.SleeperMainLeagueID)
	if seedLeagueID == "" || s.store == nil {
		return nil
	}

	leagues, err := s.store.ListLeagues(ctx)
	if err != nil {
		return fmt.Errorf("list leagues for lineage sync: %w", err)
	}

	byID := make(map[string]sleeperdb.League, len(leagues))
	children := make(map[string][]string)
	for _, league := range leagues {
		id := strings.TrimSpace(league.SleeperLeagueID)
		if id == "" {
			continue
		}
		byID[id] = league
		if league.PreviousLeagueID.Valid {
			prevID := strings.TrimSpace(league.PreviousLeagueID.String)
			if prevID != "" {
				children[prevID] = append(children[prevID], id)
			}
		}
	}

	if _, ok := byID[seedLeagueID]; !ok {
		return nil
	}

	visited := make(map[string]struct{})
	chainSeen := make(map[string]struct{})
	currentLeagueID := seedLeagueID
	for currentLeagueID != "" {
		if _, ok := chainSeen[currentLeagueID]; ok {
			return fmt.Errorf("detected league lineage cycle at %s", currentLeagueID)
		}
		chainSeen[currentLeagueID] = struct{}{}

		league, ok := byID[currentLeagueID]
		if !ok {
			break
		}
		visited[currentLeagueID] = struct{}{}

		if !league.PreviousLeagueID.Valid {
			break
		}
		currentLeagueID = strings.TrimSpace(league.PreviousLeagueID.String)
	}

	queue := make([]string, 0, len(visited))
	for id := range visited {
		queue = append(queue, id)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, childID := range children[cur] {
			if _, seen := visited[childID]; seen {
				continue
			}
			visited[childID] = struct{}{}
			queue = append(queue, childID)
		}
	}

	ordered := make([]string, 0, len(visited))
	for id := range visited {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)

	for _, id := range ordered {
		league := byID[id]
		if league.CanonicalLeagueID.Valid && league.CanonicalLeagueID.String == seedLeagueID {
			continue
		}
		if _, err := s.store.UpdateLeagueCanonicalLeagueID(ctx, sleeperdb.UpdateLeagueCanonicalLeagueIDParams{
			SleeperLeagueID:   id,
			CanonicalLeagueID: sql.NullString{String: seedLeagueID, Valid: true},
		}); err != nil {
			return fmt.Errorf("update canonical league id for %s: %w", id, err)
		}
	}

	return nil
}

func upsertPlayerParams(player sleeper.Player) sleeperdb.UpsertPlayerParams {
	name := strings.TrimSpace(player.SearchFullName)
	if name == "" {
		name = strings.TrimSpace(player.FirstName + " " + player.LastName)
	}
	if name == "" {
		name = player.PlayerID
	}

	return sleeperdb.UpsertPlayerParams{
		SleeperID:        player.PlayerID,
		EspnID:           nullFlexibleString(player.ESPNID),
		Name:             name,
		FirstName:        nullString(player.FirstName),
		LastName:         nullString(player.LastName),
		Position:         nullString(player.Position),
		Team:             nullString(player.Team),
		Status:           nullString(player.Status),
		FantasyPositions: mustJSON(player.FantasyPositions, []byte("[]")),
		Age:              nullFlexibleInt(player.Age),
	}
}

func isLeagueComplete(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "complete")
}

func upsertTeamParams(leagueID int64, roster sleeper.Roster, user sleeper.User, standing int, isComplete bool) sleeperdb.UpsertTeamParams {
	teamName := strings.TrimSpace(user.Metadata["team_name"])
	if teamName == "" {
		teamName = strings.TrimSpace(user.DisplayName)
	}
	if teamName == "" {
		teamName = strings.TrimSpace(user.Username)
	}
	if teamName == "" {
		teamName = fmt.Sprintf("Roster %d", roster.RosterID)
	}

	finalStanding := int32(0)
	if isComplete {
		finalStanding = int32(standing)
	}

	return sleeperdb.UpsertTeamParams{
		LeagueID:         leagueID,
		RosterID:         int32(roster.RosterID),
		OwnerID:          valueOrDefault(roster.OwnerID, fmt.Sprintf("roster-%d", roster.RosterID)),
		UserID:           nullString(user.UserID),
		DisplayName:      nullString(user.DisplayName),
		Username:         nullString(user.Username),
		TeamName:         teamName,
		Avatar:           nullString(user.Avatar),
		Wins:             int32(roster.Settings.Wins),
		Losses:           int32(roster.Settings.Losses),
		Ties:             int32(roster.Settings.Ties),
		PointsFor:        formatPoints(totalSleeperPoints(roster.Settings.Fpts, roster.Settings.FptsDecimal)),
		PointsAgainst:    formatPoints(totalSleeperPoints(roster.Settings.FptsAgainst, roster.Settings.FptsAgainstDecimal)),
		WaiverPosition:   int32(roster.Settings.WaiverPosition),
		WaiverBudgetUsed: int32(roster.Settings.WaiverBudgetUsed),
		TotalMoves:       int32(roster.Settings.TotalMoves),
		StreakType:       "",
		StreakLength:     0,
		Standing:         int32(standing),
		FinalStanding:    finalStanding,
	}
}

func (s *Service) archiveTeamsForLeague(ctx context.Context, dbLeagueID int64, sleeperLeagueID string, isComplete bool) (int, []sleeper.Roster, error) {
	users, err := s.client.GetLeagueUsers(ctx, sleeperLeagueID)
	if err != nil {
		return 0, nil, fmt.Errorf("fetch users: %w", err)
	}

	rosters, err := s.client.GetLeagueRosters(ctx, sleeperLeagueID)
	if err != nil {
		return 0, nil, fmt.Errorf("fetch rosters: %w", err)
	}

	usersByID := mapUsersByID(users)
	standings := rankRosters(rosters)
	count := 0
	for _, roster := range rosters {
		user := usersByID[roster.OwnerID]
		if _, err := s.store.UpsertTeam(ctx, upsertTeamParams(dbLeagueID, roster, user, standings[roster.RosterID], isComplete)); err != nil {
			return count, rosters, fmt.Errorf("upsert team roster %d: %w", roster.RosterID, err)
		}
		count++
	}

	return count, rosters, nil
}

func (s *Service) archiveRosterEntries(ctx context.Context, leagueID int64, roster sleeper.Roster, rosterPositions []string) (int, error) {
	starterIdx := starterIndexMap(roster.Starters)
	starterSlots := starterSlotNames(rosterPositions)
	keepPlayerIDs := make([]int64, 0, len(roster.Players))

	count := 0
	for _, sleeperPlayerID := range roster.Players {
		if !validSleeperPlayerID(sleeperPlayerID) {
			continue
		}

		player, err := s.store.GetPlayerBySleeperID(ctx, sleeperPlayerID)
		if err != nil {
			if err == sql.ErrNoRows {
				continue
			}
			return count, err
		}

		idx, isStarter := starterIdx[sleeperPlayerID]
		slot := "bench"
		if isStarter {
			slot = "starter"
			if idx < len(starterSlots) {
				slot = starterSlots[idx]
			}
		}

		if _, err := s.store.UpsertRosterEntry(ctx, sleeperdb.UpsertRosterEntryParams{
			LeagueID:   leagueID,
			Week:       0,
			RosterID:   int32(roster.RosterID),
			PlayerID:   player.ID,
			RosterSlot: slot,
			IsStarter:  isStarter,
			Points:     sql.NullString{},
		}); err != nil {
			return count, err
		}
		keepPlayerIDs = append(keepPlayerIDs, player.ID)
		count++
	}

	if err := s.store.DeleteStaleRosterEntries(ctx, leagueID, 0, int32(roster.RosterID), keepPlayerIDs); err != nil {
		return count, err
	}

	return count, nil
}

func (s *Service) archiveWeeklyRosterEntries(ctx context.Context, leagueID int64, week int, matchup sleeper.Matchup, rosterPositions []string) (int, error) {
	starterIdx := starterIndexMap(matchup.Starters)
	starterSlots := starterSlotNames(rosterPositions)

	playerIDs := append([]string(nil), matchup.Players...)
	for _, sleeperPlayerID := range matchup.Starters {
		if !containsString(playerIDs, sleeperPlayerID) {
			playerIDs = append(playerIDs, sleeperPlayerID)
		}
	}
	keepPlayerIDs := make([]int64, 0, len(playerIDs))

	count := 0
	for _, sleeperPlayerID := range playerIDs {
		if !validSleeperPlayerID(sleeperPlayerID) {
			continue
		}

		player, err := s.store.GetPlayerBySleeperID(ctx, sleeperPlayerID)
		if err != nil {
			if err == sql.ErrNoRows {
				return count, fmt.Errorf("player %s is not archived; run players first", sleeperPlayerID)
			}
			return count, err
		}

		idx, isStarter := starterIdx[sleeperPlayerID]
		slot := "bench"
		lookupIdx := -1
		if isStarter {
			lookupIdx = idx
			slot = "starter"
			if idx < len(starterSlots) {
				slot = starterSlots[idx]
			}
		}

		if _, err := s.store.UpsertRosterEntry(ctx, sleeperdb.UpsertRosterEntryParams{
			LeagueID:   leagueID,
			Week:       int32(week),
			RosterID:   int32(matchup.RosterID),
			PlayerID:   player.ID,
			RosterSlot: slot,
			IsStarter:  isStarter,
			Points:     matchupPlayerPoints(matchup, sleeperPlayerID, lookupIdx),
		}); err != nil {
			return count, err
		}
		keepPlayerIDs = append(keepPlayerIDs, player.ID)
		count++
	}

	if err := s.store.DeleteStaleRosterEntries(ctx, leagueID, int32(week), int32(matchup.RosterID), keepPlayerIDs); err != nil {
		return count, err
	}

	return count, nil
}

func inProgressMaxMatchupWeek(status string, settings leagueSettings) (maxWeek int, bounded bool) {
	if isLeagueComplete(status) {
		return 0, false
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pre_draft", "drafting":
		return 0, true
	}
	maxW := settings.Leg
	if settings.LastScoredLeg > maxW {
		maxW = settings.LastScoredLeg
	}
	if maxW > 0 {
		return maxW, true
	}
	return 0, false
}

func starterIndexMap(starters []string) map[string]int {
	index := make(map[string]int, len(starters))
	for i, sleeperPlayerID := range starters {
		if !validSleeperPlayerID(sleeperPlayerID) {
			continue
		}
		if _, exists := index[sleeperPlayerID]; !exists {
			index[sleeperPlayerID] = i
		}
	}
	return index
}

func starterSlotNames(rosterPositions []string) []string {
	slots := make([]string, 0, len(rosterPositions))
	for _, raw := range rosterPositions {
		slot := strings.ToUpper(strings.TrimSpace(raw))
		if slot == "" || slot == "BN" || slot == "BENCH" || slot == "IR" || slot == "TAXI" {
			continue
		}
		slots = append(slots, slot)
	}
	return slots
}

func matchupPlayerPoints(matchup sleeper.Matchup, sleeperPlayerID string, starterIndex int) sql.NullString {
	if starterIndex >= 0 && starterIndex < len(matchup.StartersPoints) && matchup.StartersPoints[starterIndex] != nil {
		return sql.NullString{String: formatPoints(*matchup.StartersPoints[starterIndex]), Valid: true}
	}
	if matchup.PlayersPoints != nil {
		if pts, ok := matchup.PlayersPoints[sleeperPlayerID]; ok && pts != nil {
			return sql.NullString{String: formatPoints(*pts), Valid: true}
		}
	}
	return sql.NullString{}
}

func (s *Service) upsertDraftPickParams(ctx context.Context, leagueID int64, totalRosters int, draftID string, pick sleeper.DraftPick) (sleeperdb.UpsertDraftPickParams, error) {
	rosterID, err := strconv.Atoi(pick.RosterID.Value)
	if err != nil || rosterID == 0 {
		return sleeperdb.UpsertDraftPickParams{}, fmt.Errorf("invalid roster id %q", pick.RosterID.Value)
	}

	team, err := s.store.GetTeamByLeagueAndRoster(ctx, sleeperdb.GetTeamByLeagueAndRosterParams{
		LeagueID: leagueID,
		RosterID: int32(rosterID),
	})
	if err != nil {
		if err == sql.ErrNoRows {
			return sleeperdb.UpsertDraftPickParams{}, fmt.Errorf("team roster %d is not archived; run teams first", rosterID)
		}
		return sleeperdb.UpsertDraftPickParams{}, fmt.Errorf("find team roster %d: %w", rosterID, err)
	}

	player, err := s.store.GetPlayerBySleeperID(ctx, pick.PlayerID)
	if err != nil {
		if err == sql.ErrNoRows {
			return sleeperdb.UpsertDraftPickParams{}, fmt.Errorf("player %s is not archived; run players first", pick.PlayerID)
		}
		return sleeperdb.UpsertDraftPickParams{}, fmt.Errorf("find player %s: %w", pick.PlayerID, err)
	}

	roundPick := pick.PickNo
	if totalRosters > 0 && pick.Round > 0 {
		roundPick = pick.PickNo - ((pick.Round - 1) * totalRosters)
	}

	return sleeperdb.UpsertDraftPickParams{
		LeagueID:     leagueID,
		DraftID:      draftID,
		TeamID:       team.ID,
		PlayerID:     player.ID,
		OverallPick:  int32(pick.PickNo),
		RoundNum:     int32(pick.Round),
		RoundPick:    int32(roundPick),
		DraftSlot:    nullIntValue(pick.DraftSlot),
		PickedBy:     nullFlexibleString(pick.PickedBy),
		KeeperStatus: boolValue(pick.IsKeeper),
	}, nil
}

func (s *Service) archiveBracket(ctx context.Context, dbLeagueID int64, sleeperLeagueID, bracketType string, isComplete bool, fetch bracketFetcher) (int, error) {
	bracketMatchups, err := fetch(ctx, sleeperLeagueID)
	if err != nil {
		return 0, fmt.Errorf("fetch %s league %s: %w", strings.ToLower(bracketType), sleeperLeagueID, err)
	}

	count := 0
	for _, matchup := range bracketMatchups {
		if matchup.MatchupID == 0 {
			continue
		}

		if _, err := s.store.UpsertPlayoffBracketMatchup(ctx, upsertPlayoffBracketMatchupParams(dbLeagueID, bracketType, matchup)); err != nil {
			return count, fmt.Errorf("upsert %s league %s matchup %d: %w", strings.ToLower(bracketType), sleeperLeagueID, matchup.MatchupID, err)
		}

		if isComplete && bracketType == "WINNERS_BRACKET" && isCompletedPlacementMatchup(matchup) {
			if err := s.updateFinalStandingsFromBracketMatchup(ctx, dbLeagueID, matchup); err != nil {
				return count, fmt.Errorf("update final standings league %s matchup %d: %w", sleeperLeagueID, matchup.MatchupID, err)
			}
		}

		count++
	}

	return count, nil
}

func isCompletedPlacementMatchup(matchup sleeper.BracketMatchup) bool {
	return matchup.Placement != nil && matchup.WinnerRosterID != nil && matchup.LoserRosterID != nil
}

func upsertPlayoffBracketMatchupParams(leagueID int64, bracketType string, matchup sleeper.BracketMatchup) sleeperdb.UpsertPlayoffBracketMatchupParams {
	t1Source := mergeBracketSource(matchup.Team1.Source, matchup.Team1From)
	t2Source := mergeBracketSource(matchup.Team2.Source, matchup.Team2From)

	return sleeperdb.UpsertPlayoffBracketMatchupParams{
		LeagueID:             leagueID,
		BracketType:          bracketType,
		RoundNum:             int32(matchup.Round),
		MatchupID:            int32(matchup.MatchupID),
		Placement:            nullInt(matchup.Placement),
		Slot1RosterID:        nullInt(matchup.Team1.RosterID),
		Slot2RosterID:        nullInt(matchup.Team2.RosterID),
		Slot1SourceMatchupID: nullInt(bracketSourceMatchupID(t1Source)),
		Slot1SourceResult:    nullString(bracketSourceResult(t1Source)),
		Slot2SourceMatchupID: nullInt(bracketSourceMatchupID(t2Source)),
		Slot2SourceResult:    nullString(bracketSourceResult(t2Source)),
		WinnerRosterID:       nullInt(matchup.WinnerRosterID),
		LoserRosterID:        nullInt(matchup.LoserRosterID),
		RawPayload:           mustJSON(matchup, []byte("{}")),
	}
}

func (s *Service) updateFinalStandingsFromBracketMatchup(ctx context.Context, leagueID int64, matchup sleeper.BracketMatchup) error {
	if !isCompletedPlacementMatchup(matchup) {
		return nil
	}

	if err := s.store.UpdateTeamFinalStanding(ctx, sleeperdb.UpdateTeamFinalStandingParams{
		LeagueID:      leagueID,
		RosterID:      int32(*matchup.WinnerRosterID),
		FinalStanding: int32(*matchup.Placement),
	}); err != nil {
		return err
	}

	return s.store.UpdateTeamFinalStanding(ctx, sleeperdb.UpdateTeamFinalStandingParams{
		LeagueID:      leagueID,
		RosterID:      int32(*matchup.LoserRosterID),
		FinalStanding: int32(*matchup.Placement + 1),
	})
}

func mapUsersByID(users []sleeper.User) map[string]sleeper.User {
	usersByID := make(map[string]sleeper.User, len(users))
	for _, user := range users {
		usersByID[user.UserID] = user
	}
	return usersByID
}

func rankRosters(rosters []sleeper.Roster) map[int]int {
	sorted := append([]sleeper.Roster(nil), rosters...)
	sort.Slice(sorted, func(i, j int) bool {
		left := sorted[i]
		right := sorted[j]
		if left.Settings.Wins != right.Settings.Wins {
			return left.Settings.Wins > right.Settings.Wins
		}
		leftPoints := totalSleeperPoints(left.Settings.Fpts, left.Settings.FptsDecimal)
		rightPoints := totalSleeperPoints(right.Settings.Fpts, right.Settings.FptsDecimal)
		if leftPoints != rightPoints {
			return leftPoints > rightPoints
		}
		if left.Settings.Losses != right.Settings.Losses {
			return left.Settings.Losses < right.Settings.Losses
		}
		return left.RosterID < right.RosterID
	})

	standings := make(map[int]int, len(sorted))
	for i, roster := range sorted {
		standings[roster.RosterID] = i + 1
	}
	return standings
}

func totalSleeperPoints(points, decimal float64) float64 {
	return points + decimal/100
}

func formatPoints(points float64) string {
	if math.Abs(points) < 0.005 {
		points = 0
	}
	return strconv.FormatFloat(points, 'f', 2, 64)
}

func parseLeagueSettings(raw json.RawMessage) leagueSettings {
	var settings leagueSettings
	if len(raw) == 0 {
		return settings
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return leagueSettings{}
	}
	return settings
}

func matchupOpponents(matchups []sleeper.Matchup) map[int]int {
	byMatchupID := make(map[int][]int)
	for _, matchup := range matchups {
		if matchup.RosterID == 0 {
			continue
		}
		matchupID := normalizedMatchupID(matchup)
		byMatchupID[matchupID] = append(byMatchupID[matchupID], matchup.RosterID)
	}

	opponents := make(map[int]int)
	for _, rosterIDs := range byMatchupID {
		if len(rosterIDs) != 2 {
			continue
		}
		opponents[rosterIDs[0]] = rosterIDs[1]
		opponents[rosterIDs[1]] = rosterIDs[0]
	}
	return opponents
}

func normalizedMatchupID(matchup sleeper.Matchup) int {
	if matchup.MatchupID.Valid && matchup.MatchupID.Value != 0 {
		return matchup.MatchupID.Value
	}
	return -matchup.RosterID
}

func mergeBracketSource(primary, fallback sleeper.BracketSource) sleeper.BracketSource {
	if primary.WinnerOf != nil || primary.LoserOf != nil {
		return primary
	}
	return fallback
}

func bracketSourceMatchupID(source sleeper.BracketSource) *int {
	if source.WinnerOf != nil {
		return source.WinnerOf
	}
	return source.LoserOf
}

func bracketSourceResult(source sleeper.BracketSource) string {
	if source.WinnerOf != nil {
		return "WINNER"
	}
	if source.LoserOf != nil {
		return "LOSER"
	}
	return ""
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func validSleeperPlayerID(value string) bool {
	return value != "" && value != "0"
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func nullFlexibleString(value sleeper.FlexibleString) sql.NullString {
	return sql.NullString{String: value.Value, Valid: value.Valid && value.Value != ""}
}

func nullInt(value *int) sql.NullInt32 {
	if value == nil {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: int32(*value), Valid: true}
}

func nullFlexibleInt(value sleeper.FlexibleInt) sql.NullInt32 {
	return sql.NullInt32{Int32: int32(value.Value), Valid: value.Valid}
}

func nullIntValue(value int) sql.NullInt32 {
	if value == 0 {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: int32(value), Valid: true}
}

func nullFloat(value *float64) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: formatPoints(*value), Valid: true}
}

func boolValue(value *bool) bool {
	return value != nil && *value
}

func valueOrDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func mustJSON(value any, fallback json.RawMessage) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil || len(data) == 0 || string(data) == "null" {
		return fallback
	}
	return data
}

func mustJSONSlice(value any) json.RawMessage {
	return mustJSON(value, []byte("[]"))
}

func mustJSONMap(value any) json.RawMessage {
	return mustJSON(value, []byte("{}"))
}

func mustRawJSON(value json.RawMessage, fallback json.RawMessage) json.RawMessage {
	if len(value) == 0 || string(value) == "null" {
		return fallback
	}
	return value
}
