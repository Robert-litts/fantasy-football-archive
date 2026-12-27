package archive

import (
	"context"
	"fmt"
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
	Provider      Provider
	ID            int64
	ExternalID    string
	Season        int32
	Name          string
	TeamCount     int32
	Champion      string
	ChampionOwner string
	RunnerUp      string
	RunnerUpOwner string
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
	Provider      Provider
	LeagueID      int64
	Season        int32
	LeagueName    string
	TeamCount     int32
	Champion      string
	ChampionOwner string
	RunnerUp      string
	RunnerUpOwner string
}

type ESPNLeagueLister interface {
	GetLeaguesAsc(context.Context, db.GetLeaguesAscParams) ([]db.League, error)
}

type ESPNMatchupLister interface {
	GetMatchupsByLeagueId(context.Context, int32) ([]db.GetMatchupsByLeagueIdRow, error)
}

type SleeperLeagueReporter interface {
	ListLeagueReports(context.Context) ([]sleeperdb.ListLeagueReportsRow, error)
}

type SleeperTeamLister interface {
	ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error)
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
	sleeper             SleeperLeagueReporter
	sleeperTeams        SleeperTeamLister
	ownerAliases        map[string]string
	mainSleeperLeagueID string

	mu            sync.Mutex
	cacheTTL      time.Duration
	now           func() time.Time
	fullCache     summaryCacheSlot
	canonCache    summaryCacheSlot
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
			Provider:      league.Provider,
			LeagueID:      league.ID,
			Season:        league.Season,
			LeagueName:    league.Name,
			TeamCount:     league.TeamCount,
			Champion:      league.Champion,
			ChampionOwner: league.ChampionOwner,
			RunnerUp:      league.RunnerUp,
			RunnerUpOwner: league.RunnerUpOwner,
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
		}

		if s.espnMatchups != nil {
			if champion, championOwner, runnerUp, runnerUpOwner, ok, err := s.espnFinalists(ctx, league.ID); err != nil {
				return result, err
			} else if ok {
				summary.Champion = champion
				summary.ChampionOwner = championOwner
				summary.RunnerUp = runnerUp
				summary.RunnerUpOwner = runnerUpOwner
			}
		}

		result.Leagues = append(result.Leagues, summary)
	}

	for _, league := range sleeperLeagues {
		championOwner, runnerUpOwner := "", ""
		if s.sleeperTeams != nil {
			championOwner, runnerUpOwner = s.sleeperFinalists(ctx, league.LeagueID)
		}
		result.Leagues = append(result.Leagues, LeagueSummary{
			Provider:      ProviderSleeper,
			ID:            league.LeagueID,
			ExternalID:    league.SleeperLeagueID,
			Season:        league.Season,
			Name:          league.Name,
			TeamCount:     int32(league.TeamCount),
			Champion:      league.ChampionTeamName,
			ChampionOwner: championOwner,
			RunnerUp:      league.RunnerUpTeamName,
			RunnerUpOwner: runnerUpOwner,
		})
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

func (s *Service) espnFinalists(ctx context.Context, leagueID int32) (champion, championOwner, runnerUp, runnerUpOwner string, ok bool, err error) {
	matchups, err := s.espnMatchups.GetMatchupsByLeagueId(ctx, leagueID)
	if err != nil {
		return "", "", "", "", false, err
	}

	championship := findChampionshipMatch(matchups)
	if championship == nil {
		return "", "", "", "", false, nil
	}

	if championship.HomeFinalStanding == 1 {
		return championship.HomeTeamName,
			s.normalizeOwner(championship.HomeTeamOwners),
			championship.AwayTeamName,
			s.normalizeOwner(championship.AwayTeamOwners),
			true,
			nil
	}
	return championship.AwayTeamName,
		s.normalizeOwner(championship.AwayTeamOwners),
		championship.HomeTeamName,
		s.normalizeOwner(championship.HomeTeamOwners),
		true,
		nil
}

func (s *Service) sleeperFinalists(ctx context.Context, leagueID int64) (championOwner, runnerUpOwner string) {
	teams, err := s.sleeperTeams.ListTeamsByLeague(ctx, leagueID)
	if err != nil {
		return "", ""
	}
	for _, team := range teams {
		switch team.FinalStanding {
		case 1:
			championOwner = s.sleeperTeamOwnerLabel(team)
		case 2:
			runnerUpOwner = s.sleeperTeamOwnerLabel(team)
		}
	}
	return championOwner, runnerUpOwner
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
