package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

const archiveCacheLoadTimeout = 30 * time.Second

type Provider string

const (
	ProviderESPN    Provider = "espn"
	ProviderSleeper Provider = "sleeper"
)

type LeagueSummary struct {
	Provider             Provider
	ID                   int64
	ExternalID           string
	Season               int32
	Name                 string
	TeamCount            int32
	Status               string
	InProgress           bool
	LastCompletedWeek    int32
	CurrentWeek          int32
	TotalWeeks           int32
	MatchupMaxWeek       int32
	Champion             string
	ChampionOwner        string
	RunnerUp             string
	RunnerUpOwner        string
	FinalWeek            int32
	HasChampionshipScore bool
	ChampionScore        string
	RunnerUpScore        string
	Margin               string
	HasChampionRecord    bool
	ChampionWins         int32
	ChampionLosses       int32
	ChampionTies         int32
	ChampionPointsFor    string
	ChampionTeamID       int64
	HasRunnerUpRecord    bool
	RunnerUpWins         int32
	RunnerUpLosses       int32
	RunnerUpTies         int32
	RunnerUpPointsFor    string
	RunnerUpTeamID       int64
	HasLastPlace         bool
	LastPlaceTeam        string
	LastPlaceOwner       string
	LastPlaceWins        int32
	LastPlaceLosses      int32
	LastPlaceTies        int32
}

type LeagueList struct {
	Leagues          []LeagueSummary
	SleeperAvailable bool
	SleeperMessage   string
}

type SeasonResultList struct {
	Seasons          []SeasonResult
	SleeperAvailable bool
	SleeperMessage   string
}

type SeasonResult struct {
	Provider             Provider
	LeagueID             int64
	Season               int32
	LeagueName           string
	TeamCount            int32
	Status               string
	InProgress           bool
	LastCompletedWeek    int32
	CurrentWeek          int32
	TotalWeeks           int32
	MatchupMaxWeek       int32
	Champion             string
	ChampionOwner        string
	RunnerUp             string
	RunnerUpOwner        string
	FinalWeek            int32
	HasChampionshipScore bool
	ChampionScore        string
	RunnerUpScore        string
	Margin               string
	HasChampionRecord    bool
	ChampionWins         int32
	ChampionLosses       int32
	ChampionTies         int32
	ChampionPointsFor    string
	ChampionTeamID       int64
	HasRunnerUpRecord    bool
	RunnerUpWins         int32
	RunnerUpLosses       int32
	RunnerUpTies         int32
	RunnerUpPointsFor    string
	RunnerUpTeamID       int64
	HasLastPlace         bool
	LastPlaceTeam        string
	LastPlaceOwner       string
	LastPlaceWins        int32
	LastPlaceLosses      int32
	LastPlaceTies        int32
}

type ESPNLeagueLister interface {
	GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error)
}

type ESPNMatchupLister interface {
	GetMatchupsByLeagueId(context.Context, int32) ([]db.GetMatchupsByLeagueIdRow, error)
}

type ESPNTeamLister interface {
	GetTeamsByLeagueYear(context.Context, int32) ([]db.GetTeamsByLeagueYearRow, error)
}

type SleeperLeagueReporter interface {
	ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error)
}

type SleeperTeamLister interface {
	ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error)
}

type SleeperMatchupLister interface {
	ListMatchupsByLeague(context.Context, int64) ([]sleeperdb.Matchup, error)
}

type SleeperBracketLister interface {
	ListPlayoffBracketMatchupsByLeague(context.Context, int64) ([]sleeperdb.PlayoffBracketMatchup, error)
}

type summaryFlight struct {
	done chan struct{}
	data LeagueList
	err  error
}

type summaryCacheSlot struct {
	hasEntry bool
	entry    LeagueList
	expires  time.Time
	inflight *summaryFlight
}

type Service struct {
	espn                ESPNLeagueLister
	espnMatchups        ESPNMatchupLister
	espnTeams           ESPNTeamLister
	sleeper             SleeperLeagueReporter
	sleeperTeams        SleeperTeamLister
	sleeperMatchups     SleeperMatchupLister
	sleeperBrackets     SleeperBracketLister
	ownerAliases        map[string]string
	mainSleeperLeagueID string

	mu         sync.Mutex
	logger     *slog.Logger
	cacheTTL   time.Duration
	now        func() time.Time
	fullCache  summaryCacheSlot
	canonCache summaryCacheSlot
}

func New(espn ESPNLeagueLister, espnMatchups ESPNMatchupLister, sleeper SleeperLeagueReporter, sleeperTeams SleeperTeamLister, ownerAliases map[string]string, mainSleeperLeagueID string) *Service {
	return &Service{
		espn:                espn,
		espnMatchups:        espnMatchups,
		sleeper:             sleeper,
		sleeperTeams:        sleeperTeams,
		ownerAliases:        ownerAliases,
		mainSleeperLeagueID: strings.TrimSpace(mainSleeperLeagueID),
		now:                 time.Now,
	}
}

func (s *Service) SetBoxScoreSources(espnTeams ESPNTeamLister, sleeperMatchups SleeperMatchupLister, sleeperBrackets SleeperBracketLister) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.espnTeams = espnTeams
	s.sleeperMatchups = sleeperMatchups
	s.sleeperBrackets = sleeperBrackets
	s.fullCache = summaryCacheSlot{}
	s.canonCache = summaryCacheSlot{}
	s.mu.Unlock()
}

func (s *Service) SetLogger(logger *slog.Logger) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.logger = logger
	s.mu.Unlock()
}

func (s *Service) SetCacheTTL(ttl time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.cacheTTL = ttl
	if s.now == nil {
		s.now = time.Now
	}
	if ttl <= 0 {
		s.fullCache = summaryCacheSlot{}
		s.canonCache = summaryCacheSlot{}
	}
	s.mu.Unlock()
}

func (s *Service) InvalidateCache() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.fullCache = summaryCacheSlot{}
	s.canonCache = summaryCacheSlot{}
	s.mu.Unlock()
}

func cloneLeagueList(in LeagueList) LeagueList {
	out := in
	if in.Leagues != nil {
		out.Leagues = append([]LeagueSummary(nil), in.Leagues...)
	}
	return out
}

func (s *Service) ListLeagueSummaries(ctx context.Context) (LeagueList, error) {
	return s.cachedListLeagueSummaries(ctx, false)
}

func (s *Service) ListCanonicalLeagueSummaries(ctx context.Context) (LeagueList, error) {
	return s.cachedListLeagueSummaries(ctx, true)
}

func (s *Service) cachedListLeagueSummaries(ctx context.Context, canonicalOnly bool) (LeagueList, error) {
	if s == nil {
		return LeagueList{}, fmt.Errorf("archive service is not configured")
	}

	s.mu.Lock()
	ttl := s.cacheTTL
	nowFn := s.now
	if nowFn == nil {
		nowFn = time.Now
		s.now = nowFn
	}
	if ttl <= 0 {
		s.mu.Unlock()
		return s.listLeagueSummaries(ctx, canonicalOnly)
	}

	slot := &s.fullCache
	if canonicalOnly {
		slot = &s.canonCache
	}
	if slot.hasEntry && nowFn().Before(slot.expires) {
		entry := cloneLeagueList(slot.entry)
		s.mu.Unlock()
		return entry, nil
	}
	if slot.inflight != nil {
		flight := slot.inflight
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return LeagueList{}, ctx.Err()
		case <-flight.done:
			if flight.err != nil {
				return LeagueList{}, flight.err
			}
			return cloneLeagueList(flight.data), nil
		}
	}

	flight := &summaryFlight{done: make(chan struct{})}
	slot.inflight = flight
	s.mu.Unlock()

	go func() {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), archiveCacheLoadTimeout)
		defer cancel()

		data, err := s.listLeagueSummaries(loadCtx, canonicalOnly)
		flight.data = data
		flight.err = err

		s.mu.Lock()
		if err == nil && (s.sleeper == nil || data.SleeperAvailable) {
			slot.entry = cloneLeagueList(data)
			slot.hasEntry = true
			slot.expires = s.now().Add(s.cacheTTL)
		}
		if slot.inflight == flight {
			slot.inflight = nil
		}
		s.mu.Unlock()
		close(flight.done)
	}()

	select {
	case <-ctx.Done():
		return LeagueList{}, ctx.Err()
	case <-flight.done:
		if flight.err != nil {
			return LeagueList{}, flight.err
		}
		return cloneLeagueList(flight.data), nil
	}
}

func (s *Service) ListSeasonResults(ctx context.Context) (SeasonResultList, error) {
	leagueList, err := s.ListCanonicalLeagueSummaries(ctx)
	if err != nil {
		return SeasonResultList{}, err
	}

	results := SeasonResultList{
		Seasons:          make([]SeasonResult, 0, len(leagueList.Leagues)),
		SleeperAvailable: leagueList.SleeperAvailable,
		SleeperMessage:   leagueList.SleeperMessage,
	}
	for _, league := range leagueList.Leagues {
		results.Seasons = append(results.Seasons, SeasonResult{
			Provider:             league.Provider,
			LeagueID:             league.ID,
			Season:               league.Season,
			LeagueName:           league.Name,
			TeamCount:            league.TeamCount,
			Status:               league.Status,
			InProgress:           league.InProgress,
			LastCompletedWeek:    league.LastCompletedWeek,
			CurrentWeek:          league.CurrentWeek,
			TotalWeeks:           league.TotalWeeks,
			MatchupMaxWeek:       league.MatchupMaxWeek,
			Champion:             league.Champion,
			ChampionOwner:        league.ChampionOwner,
			RunnerUp:             league.RunnerUp,
			RunnerUpOwner:        league.RunnerUpOwner,
			FinalWeek:            league.FinalWeek,
			HasChampionshipScore: league.HasChampionshipScore,
			ChampionScore:        league.ChampionScore,
			RunnerUpScore:        league.RunnerUpScore,
			Margin:               league.Margin,
			HasChampionRecord:    league.HasChampionRecord,
			ChampionWins:         league.ChampionWins,
			ChampionLosses:       league.ChampionLosses,
			ChampionTies:         league.ChampionTies,
			ChampionPointsFor:    league.ChampionPointsFor,
			ChampionTeamID:       league.ChampionTeamID,
			HasRunnerUpRecord:    league.HasRunnerUpRecord,
			RunnerUpWins:         league.RunnerUpWins,
			RunnerUpLosses:       league.RunnerUpLosses,
			RunnerUpTies:         league.RunnerUpTies,
			RunnerUpPointsFor:    league.RunnerUpPointsFor,
			RunnerUpTeamID:       league.RunnerUpTeamID,
			HasLastPlace:         league.HasLastPlace,
			LastPlaceTeam:        league.LastPlaceTeam,
			LastPlaceOwner:       league.LastPlaceOwner,
			LastPlaceWins:        league.LastPlaceWins,
			LastPlaceLosses:      league.LastPlaceLosses,
			LastPlaceTies:        league.LastPlaceTies,
		})
	}

	return results, nil
}

func (s *Service) listLeagueSummaries(ctx context.Context, canonicalOnly bool) (LeagueList, error) {
	result := LeagueList{
		Leagues: make([]LeagueSummary, 0),
	}

	if s == nil || s.espn == nil {
		return result, fmt.Errorf("archive service is not configured")
	}

	espnLeagues, err := s.espn.GetLeaguesAsc(ctx, defaultESPNLeagueParams())
	if err != nil {
		return result, err
	}

	var sleeperLeagues []sleeperdb.ListLeagueReportsRow
	if s.sleeper == nil {
		result.SleeperMessage = "Sleeper archive database is not configured"
	} else {
		sleeperLeagues, err = s.sleeper.ListLeagueReports(ctx)
		if err != nil {
			s.mu.Lock()
			logger := s.logger
			s.mu.Unlock()
			if logger != nil {
				logger.Warn("sleeper archive league reports unavailable", "error", err)
			}
			result.SleeperMessage = "Sleeper archive database is temporarily unavailable"
			sleeperLeagues = nil
		} else {
			result.SleeperAvailable = true
			if canonicalOnly {
				sleeperLeagues, err = s.canonicalSleeperLeagues(sleeperLeagues)
				if err != nil {
					return result, err
				}
			}
		}
	}

	sleeperSeasons := make(map[int32]bool, len(sleeperLeagues))
	if canonicalOnly {
		for _, league := range sleeperLeagues {
			sleeperSeasons[league.Season] = true
		}
	}

	for _, league := range espnLeagues {
		if sleeperSeasons[league.Year] {
			continue
		}
		summary := LeagueSummary{
			Provider:   ProviderESPN,
			ID:         int64(league.ID),
			ExternalID: strconv.Itoa(int(league.LeagueId)),
			Season:     league.Year,
			Name:       fmt.Sprintf("ESPN %d", league.LeagueId),
			TeamCount:  league.TeamCount,
			Status:     "complete",
		}

		if err := s.enrichESPNSummary(ctx, &summary, league.ID); err != nil {
			return result, err
		}

		result.Leagues = append(result.Leagues, summary)
	}

	for _, league := range sleeperLeagues {
		inProgress, lastCompletedWeek, currentWeek, totalWeeks := resolveSleeperWeekProgress(
			league.Status,
			league.LeagueSettings,
			league.WinnersBracketRounds,
			league.MatchupMaxWeek,
		)
		summary := LeagueSummary{
			Provider:          ProviderSleeper,
			ID:                league.LeagueID,
			ExternalID:        league.SleeperLeagueID,
			Season:            league.Season,
			Name:              league.Name,
			TeamCount:         int32(league.TeamCount),
			Status:            strings.ToLower(strings.TrimSpace(league.Status)),
			InProgress:        inProgress,
			LastCompletedWeek: lastCompletedWeek,
			CurrentWeek:       currentWeek,
			TotalWeeks:        totalWeeks,
			MatchupMaxWeek:    league.MatchupMaxWeek,
		}
		if !inProgress {
			summary.Champion = league.ChampionTeamName
			summary.RunnerUp = league.RunnerUpTeamName
		}
		s.enrichSleeperSummary(ctx, &summary, league.LeagueID)
		result.Leagues = append(result.Leagues, summary)
	}

	sortLeagueSummaries(result.Leagues)
	return result, nil
}

func (s *Service) canonicalSleeperLeagues(leagues []sleeperdb.ListLeagueReportsRow) ([]sleeperdb.ListLeagueReportsRow, error) {
	canonicalLeagueID := s.mainSleeperLeagueID
	if canonicalLeagueID == "" {
		canonicalIDs := make(map[string]bool)
		for _, league := range leagues {
			if id := strings.TrimSpace(league.CanonicalLeagueID); id != "" {
				canonicalIDs[id] = true
			}
		}
		if len(canonicalIDs) > 1 {
			return nil, fmt.Errorf("multiple canonical Sleeper lineages found; set SLEEPER_MAIN_LEAGUE_ID")
		}
		for id := range canonicalIDs {
			canonicalLeagueID = id
		}
	}

	if canonicalLeagueID == "" {
		return nil, nil
	}

	selected := make([]sleeperdb.ListLeagueReportsRow, 0)
	seasonSeen := make(map[int32]bool)
	for _, league := range leagues {
		if strings.TrimSpace(league.CanonicalLeagueID) != canonicalLeagueID {
			continue
		}
		if seasonSeen[league.Season] {
			return nil, fmt.Errorf("multiple canonical Sleeper leagues found for season %d", league.Season)
		}
		seasonSeen[league.Season] = true
		selected = append(selected, league)
	}
	return selected, nil
}

func (s *Service) enrichESPNSummary(ctx context.Context, summary *LeagueSummary, leagueID int32) error {
	if s.espnMatchups != nil {
		matchups, err := s.espnMatchups.GetMatchupsByLeagueId(ctx, leagueID)
		if err != nil {
			return err
		}
		if championship := findChampionshipMatch(matchups); championship != nil {
			summary.FinalWeek = championship.Week
			var champScore, runnerScore float64
			if championship.HomeFinalStanding == 1 {
				summary.Champion = championship.HomeTeamName
				summary.ChampionOwner = s.normalizeOwner(championship.HomeTeamOwners)
				summary.RunnerUp = championship.AwayTeamName
				summary.RunnerUpOwner = s.normalizeOwner(championship.AwayTeamOwners)
				if championship.HomeTeamID.Valid {
					summary.ChampionTeamID = int64(championship.HomeTeamID.Int32)
				}
				if championship.AwayTeamID.Valid {
					summary.RunnerUpTeamID = int64(championship.AwayTeamID.Int32)
				}
				champScore = championship.HomeScore
				runnerScore = championship.AwayScore
			} else {
				summary.Champion = championship.AwayTeamName
				summary.ChampionOwner = s.normalizeOwner(championship.AwayTeamOwners)
				summary.RunnerUp = championship.HomeTeamName
				summary.RunnerUpOwner = s.normalizeOwner(championship.HomeTeamOwners)
				if championship.AwayTeamID.Valid {
					summary.ChampionTeamID = int64(championship.AwayTeamID.Int32)
				}
				if championship.HomeTeamID.Valid {
					summary.RunnerUpTeamID = int64(championship.HomeTeamID.Int32)
				}
				champScore = championship.AwayScore
				runnerScore = championship.HomeScore
			}
			if champScore > 0 || runnerScore > 0 {
				summary.HasChampionshipScore = true
				summary.ChampionScore = strconv.FormatFloat(champScore, 'f', 2, 64)
				summary.RunnerUpScore = strconv.FormatFloat(runnerScore, 'f', 2, 64)
				if champScore > runnerScore {
					summary.Margin = strconv.FormatFloat(champScore-runnerScore, 'f', 2, 64)
				}
			}
		}
	}

	if s.espnTeams == nil {
		return nil
	}
	teams, err := s.espnTeams.GetTeamsByLeagueYear(ctx, leagueID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}

	var lastPlace *db.GetTeamsByLeagueYearRow
	for i := range teams {
		team := &teams[i]
		isChamp := (summary.ChampionTeamID > 0 && int64(team.ID) == summary.ChampionTeamID) ||
			(summary.ChampionTeamID == 0 && team.FinalStanding == 1)
		isRunner := (summary.RunnerUpTeamID > 0 && int64(team.ID) == summary.RunnerUpTeamID) ||
			(summary.RunnerUpTeamID == 0 && team.FinalStanding == 2)
		if isChamp {
			summary.HasChampionRecord = true
			summary.ChampionWins = team.Wins
			summary.ChampionLosses = team.Losses
			summary.ChampionTies = team.Ties
			summary.ChampionPointsFor = formatWholeWithCommas(int64(team.PointsFor))
			if summary.ChampionTeamID == 0 {
				summary.ChampionTeamID = int64(team.ID)
			}
		} else if isRunner {
			summary.HasRunnerUpRecord = true
			summary.RunnerUpWins = team.Wins
			summary.RunnerUpLosses = team.Losses
			summary.RunnerUpTies = team.Ties
			summary.RunnerUpPointsFor = formatWholeWithCommas(int64(team.PointsFor))
			if summary.RunnerUpTeamID == 0 {
				summary.RunnerUpTeamID = int64(team.ID)
			}
		} else if team.FinalStanding > 2 {
			if lastPlace == nil || team.FinalStanding > lastPlace.FinalStanding {
				lastPlace = team
			}
		}
	}
	if lastPlace != nil {
		summary.HasLastPlace = true
		summary.LastPlaceTeam = strings.TrimSpace(lastPlace.TeamName)
		if summary.LastPlaceTeam == "" {
			summary.LastPlaceTeam = strings.TrimSpace(lastPlace.TeamAbbrv)
		}
		summary.LastPlaceOwner = s.normalizeOwner(lastPlace.Owners)
		summary.LastPlaceWins = lastPlace.Wins
		summary.LastPlaceLosses = lastPlace.Losses
		summary.LastPlaceTies = lastPlace.Ties
	}
	return nil
}

type sleeperLeagueSettings struct {
	PlayoffWeekStart int32 `json:"playoff_week_start"`
	PlayoffTeams     int32 `json:"playoff_teams"`
	Leg              int32 `json:"leg"`
	LastScoredLeg    int32 `json:"last_scored_leg"`
}

func resolveSleeperWeekProgress(status string, rawSettings json.RawMessage, winnersBracketRounds, matchupMaxWeek int32) (inProgress bool, lastCompletedWeek, currentWeek, totalWeeks int32) {
	trimmedStatus := strings.ToLower(strings.TrimSpace(status))
	if trimmedStatus == "" || trimmedStatus == "complete" {
		return false, matchupMaxWeek, 0, matchupMaxWeek
	}

	inProgress = true
	var settings sleeperLeagueSettings
	if len(rawSettings) > 0 {
		_ = json.Unmarshal(rawSettings, &settings)
	}

	if settings.LastScoredLeg > 0 {
		lastCompletedWeek = settings.LastScoredLeg
	} else if settings.Leg > 1 {
		lastCompletedWeek = settings.Leg - 1
	}

	if settings.PlayoffWeekStart > 0 && winnersBracketRounds > 0 {
		totalWeeks = settings.PlayoffWeekStart + winnersBracketRounds - 1
	} else if settings.PlayoffWeekStart > 0 && settings.PlayoffTeams > 0 {
		rounds := int32(0)
		for teams := int32(1); teams < settings.PlayoffTeams; teams *= 2 {
			rounds++
		}
		totalWeeks = settings.PlayoffWeekStart + rounds - 1
	}
	if matchupMaxWeek > totalWeeks {
		totalWeeks = matchupMaxWeek
	}

	if totalWeeks > 0 && lastCompletedWeek > totalWeeks {
		lastCompletedWeek = totalWeeks
	}

	switch trimmedStatus {
	case "pre_draft", "drafting":
		lastCompletedWeek = 0
		currentWeek = 0
	default:
		if settings.Leg > 0 && (totalWeeks == 0 || settings.Leg <= totalWeeks) && settings.Leg > lastCompletedWeek {
			currentWeek = settings.Leg
		} else if totalWeeks == 0 || lastCompletedWeek < totalWeeks {
			currentWeek = lastCompletedWeek + 1
		} else {
			currentWeek = 0
		}
		if currentWeek > totalWeeks && currentWeek > 0 {
			totalWeeks = currentWeek
		}
	}

	return inProgress, lastCompletedWeek, currentWeek, totalWeeks
}

func (s *Service) enrichSleeperSummary(ctx context.Context, summary *LeagueSummary, leagueID int64) {
	if summary.InProgress {
		return
	}
	if s.sleeperTeams == nil {
		return
	}
	teams, err := s.sleeperTeams.ListTeamsByLeague(ctx, leagueID)
	if err != nil || len(teams) == 0 {
		return
	}

	var brackets []sleeperdb.PlayoffBracketMatchup
	if s.sleeperBrackets != nil {
		if rows, bErr := s.sleeperBrackets.ListPlayoffBracketMatchupsByLeague(ctx, leagueID); bErr == nil {
			brackets = rows
		}
	}

	champRosterID, runnerRosterID := resolveSleeperFinalistRosters(brackets, teams)
	teamsByRoster := make(map[int32]sleeperdb.Team, len(teams))
	var lastPlace *sleeperdb.Team
	for i := range teams {
		team := &teams[i]
		teamsByRoster[team.RosterID] = *team
		if team.FinalStanding > 2 && team.RosterID != champRosterID && team.RosterID != runnerRosterID {
			if lastPlace == nil || team.FinalStanding > lastPlace.FinalStanding {
				lastPlace = team
			}
		}
	}

	if champRosterID > 0 {
		if team, ok := teamsByRoster[champRosterID]; ok {
			summary.ChampionOwner = s.sleeperTeamOwnerLabel(team)
			if summary.Champion == "" {
				summary.Champion = sleeperDisplayTeamName(team)
			}
			summary.ChampionTeamID = int64(team.RosterID)
			summary.HasChampionRecord = true
			summary.ChampionWins = team.Wins
			summary.ChampionLosses = team.Losses
			summary.ChampionTies = team.Ties
			summary.ChampionPointsFor = formatDecimalWithCommas(team.PointsFor)
		}
	}
	if runnerRosterID > 0 {
		if team, ok := teamsByRoster[runnerRosterID]; ok {
			summary.RunnerUpOwner = s.sleeperTeamOwnerLabel(team)
			if summary.RunnerUp == "" {
				summary.RunnerUp = sleeperDisplayTeamName(team)
			}
			summary.RunnerUpTeamID = int64(team.RosterID)
			summary.HasRunnerUpRecord = true
			summary.RunnerUpWins = team.Wins
			summary.RunnerUpLosses = team.Losses
			summary.RunnerUpTies = team.Ties
			summary.RunnerUpPointsFor = formatDecimalWithCommas(team.PointsFor)
		}
	}
	if summary.ChampionOwner == "" || summary.RunnerUpOwner == "" {
		for _, team := range teams {
			switch team.FinalStanding {
			case 1:
				if summary.ChampionOwner == "" {
					summary.ChampionOwner = s.sleeperTeamOwnerLabel(team)
				}
			case 2:
				if summary.RunnerUpOwner == "" {
					summary.RunnerUpOwner = s.sleeperTeamOwnerLabel(team)
				}
			}
		}
	}
	if lastPlace != nil {
		summary.HasLastPlace = true
		summary.LastPlaceTeam = sleeperDisplayTeamName(*lastPlace)
		summary.LastPlaceOwner = s.sleeperTeamOwnerLabel(*lastPlace)
		summary.LastPlaceWins = lastPlace.Wins
		summary.LastPlaceLosses = lastPlace.Losses
		summary.LastPlaceTies = lastPlace.Ties
	}

	if s.sleeperMatchups == nil || champRosterID <= 0 || runnerRosterID <= 0 {
		return
	}
	matchups, err := s.sleeperMatchups.ListMatchupsByLeague(ctx, leagueID)
	if err != nil {
		s.mu.Lock()
		logger := s.logger
		s.mu.Unlock()
		if logger != nil {
			logger.Warn("sleeper archive matchups unavailable for season summary", "league_id", leagueID, "error", err)
		}
		return
	}
	if len(matchups) == 0 {
		return
	}
	if week, champScore, runnerScore, ok := findSleeperChampionshipScore(matchups, champRosterID, runnerRosterID); ok {
		summary.FinalWeek = week
		summary.HasChampionshipScore = true
		summary.ChampionScore = strconv.FormatFloat(champScore, 'f', 2, 64)
		summary.RunnerUpScore = strconv.FormatFloat(runnerScore, 'f', 2, 64)
		if champScore > runnerScore {
			summary.Margin = strconv.FormatFloat(champScore-runnerScore, 'f', 2, 64)
		}
	}
}

func resolveSleeperFinalistRosters(brackets []sleeperdb.PlayoffBracketMatchup, teams []sleeperdb.Team) (champRosterID, runnerRosterID int32) {
	foundPlacement := false
	found := false
	var resolvedChamp, resolvedRunner int32
	for _, b := range brackets {
		normalized := strings.ToLower(strings.TrimSpace(b.BracketType))
		if !strings.Contains(normalized, "winner") || !b.Placement.Valid || b.Placement.Int32 != 1 {
			continue
		}
		foundPlacement = true
		if !b.WinnerRosterID.Valid {
			continue
		}
		cID := b.WinnerRosterID.Int32
		var rID int32
		if b.LoserRosterID.Valid {
			rID = b.LoserRosterID.Int32
		} else if b.Slot1RosterID.Valid && b.Slot2RosterID.Valid {
			if b.Slot1RosterID.Int32 == cID {
				rID = b.Slot2RosterID.Int32
			} else if b.Slot2RosterID.Int32 == cID {
				rID = b.Slot1RosterID.Int32
			}
		}
		if cID <= 0 || rID <= 0 || cID == rID {
			continue
		}
		if found && (resolvedChamp != cID || resolvedRunner != rID) {
			return 0, 0
		}
		resolvedChamp, resolvedRunner = cID, rID
		found = true
	}
	if found {
		return resolvedChamp, resolvedRunner
	}
	if foundPlacement {
		return 0, 0
	}

	champCount, runnerCount := 0, 0
	for _, team := range teams {
		switch team.FinalStanding {
		case 1:
			resolvedChamp = team.RosterID
			champCount++
		case 2:
			resolvedRunner = team.RosterID
			runnerCount++
		}
	}
	if champCount == 1 && runnerCount == 1 && resolvedChamp > 0 && resolvedRunner > 0 && resolvedChamp != resolvedRunner {
		return resolvedChamp, resolvedRunner
	}
	if champCount == 1 && resolvedChamp > 0 {
		return resolvedChamp, 0
	}
	if runnerCount == 1 && resolvedRunner > 0 {
		return 0, resolvedRunner
	}
	return 0, 0
}

func findSleeperChampionshipScore(matchups []sleeperdb.Matchup, champRosterID, runnerRosterID int32) (week int32, champScore, runnerScore float64, ok bool) {
	bestWeek := int32(-1)
	var bestChamp, bestRunner float64
	for i := range matchups {
		a := matchups[i]
		if !a.IsPlayoff || a.RosterID != champRosterID {
			continue
		}
		for j := range matchups {
			if i == j {
				continue
			}
			b := matchups[j]
			if !b.IsPlayoff || b.Week != a.Week || b.RosterID != runnerRosterID {
				continue
			}
			sameMatchup := (a.MatchupID > 0 && a.MatchupID == b.MatchupID) ||
				(a.OpponentRosterID.Valid && a.OpponentRosterID.Int32 == runnerRosterID && b.OpponentRosterID.Valid && b.OpponentRosterID.Int32 == champRosterID)
			if !sameMatchup {
				continue
			}
			cs, cErr := parseSleeperMatchupPoints(a)
			rs, rErr := parseSleeperMatchupPoints(b)
			if cErr != nil || rErr != nil {
				continue
			}
			if (cs > 0 || rs > 0) && a.Week > bestWeek {
				bestWeek = a.Week
				bestChamp = cs
				bestRunner = rs
			}
		}
	}
	if bestWeek < 0 {
		return 0, 0, 0, false
	}
	return bestWeek, bestChamp, bestRunner, true
}

func parseSleeperMatchupPoints(m sleeperdb.Matchup) (float64, error) {
	raw := strings.TrimSpace(m.Points)
	if m.CustomPoints.Valid && strings.TrimSpace(m.CustomPoints.String) != "" {
		raw = strings.TrimSpace(m.CustomPoints.String)
	}
	if raw == "" {
		return 0, nil
	}
	return strconv.ParseFloat(raw, 64)
}

func sleeperDisplayTeamName(team sleeperdb.Team) string {
	if name := strings.TrimSpace(team.TeamName); name != "" {
		return name
	}
	return fmt.Sprintf("Roster %d", team.RosterID)
}

func formatWholeWithCommas(v int64) string {
	neg := v < 0
	s := strconv.FormatInt(v, 10)
	if neg {
		s = s[1:]
	}
	n := len(s)
	if n <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := n % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if n > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < n; i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < n {
			b.WriteByte(',')
		}
	}
	return b.String()
}

func formatDecimalWithCommas(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if _, err := strconv.ParseFloat(trimmed, 64); err != nil {
		return trimmed
	}
	neg := strings.HasPrefix(trimmed, "-")
	unsigned := strings.TrimPrefix(trimmed, "-")
	whole, frac, hasDot := strings.Cut(unsigned, ".")
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return trimmed
	}
	out := formatWholeWithCommas(w)
	if neg && out != "0" {
		out = "-" + out
	}
	if hasDot {
		frac = strings.TrimRight(frac, "0")
		if frac != "" {
			return out + "." + frac
		}
	}
	return out
}

func defaultESPNLeagueParams() db.GetLeaguesAscParams {
	return db.GetLeaguesAscParams{
		Limit:       1000,
		Offset:      0,
		Column9:     "year",
		ID:          -1,
		LeagueId:    -1,
		Year:        -1,
		TeamCount:   -1,
		CurrentWeek: -1,
		NflWeek:     -1,
	}
}

func sortLeagueSummaries(leagues []LeagueSummary) {
	sort.SliceStable(leagues, func(i, j int) bool {
		if leagues[i].Season != leagues[j].Season {
			return leagues[i].Season < leagues[j].Season
		}
		if leagues[i].Provider != leagues[j].Provider {
			return leagues[i].Provider < leagues[j].Provider
		}
		if leagues[i].Name != leagues[j].Name {
			return leagues[i].Name < leagues[j].Name
		}
		if leagues[i].ExternalID != leagues[j].ExternalID {
			return leagues[i].ExternalID < leagues[j].ExternalID
		}
		return leagues[i].ID < leagues[j].ID
	})
}

func findChampionshipMatch(matchups []db.GetMatchupsByLeagueIdRow) *db.GetMatchupsByLeagueIdRow {
	var championship *db.GetMatchupsByLeagueIdRow
	for i := range matchups {
		matchup := &matchups[i]
		if !isESPNChampionshipMatch(*matchup) {
			continue
		}
		if championship == nil || matchup.Week > championship.Week {
			championship = matchup
		}
	}
	return championship
}

func isESPNChampionshipMatch(matchup db.GetMatchupsByLeagueIdRow) bool {
	if !matchup.HomeTeamID.Valid || !matchup.AwayTeamID.Valid || !matchup.IsPlayoff || matchup.MatchupType != "WINNERS_BRACKET" {
		return false
	}
	return matchup.HomeFinalStanding == 1 && matchup.AwayFinalStanding == 2 ||
		matchup.HomeFinalStanding == 2 && matchup.AwayFinalStanding == 1
}

func (s *Service) normalizeOwner(owner string) string {
	if owner == "" {
		return ""
	}
	if strings.Contains(owner, ",") {
		parts := strings.Split(owner, ",")
		out := make([]string, 0, len(parts))
		seen := make(map[string]bool, len(parts))
		for _, part := range parts {
			normalized := strings.Join(strings.Fields(strings.TrimSpace(part)), " ")
			if normalized == "" {
				continue
			}
			if canonical, ok := s.ownerAliases[normalized]; ok {
				normalized = strings.Join(strings.Fields(strings.TrimSpace(canonical)), " ")
			}
			key := strings.ToLower(normalized)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, normalized)
		}
		return strings.Join(out, ", ")
	}
	normalized := strings.Join(strings.Fields(strings.TrimSpace(owner)), " ")
	if canonical, ok := s.ownerAliases[normalized]; ok {
		return canonical
	}
	return normalized
}

func (s *Service) sleeperTeamOwnerLabel(team sleeperdb.Team) string {
	if ownerID := strings.TrimSpace(team.OwnerID); ownerID != "" {
		if canonical, ok := s.ownerAliases[ownerID]; ok {
			return strings.Join(strings.Fields(strings.TrimSpace(canonical)), " ")
		}
	}

	if name := strings.TrimSpace(team.DisplayName.String); name != "" {
		return s.normalizeOwner(name)
	}
	if name := strings.TrimSpace(team.Username.String); name != "" {
		return s.normalizeOwner(name)
	}
	return s.normalizeOwner(team.OwnerID)
}
