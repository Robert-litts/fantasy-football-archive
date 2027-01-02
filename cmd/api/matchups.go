package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	matchupsview "github.com/Robert-litts/fantasy-football-archive/internal/matchupsview"
	"github.com/Robert-litts/fantasy-football-archive/internal/playersview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeper"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/Robert-litts/fantasy-football-archive/templates"
)

type matchupsArchiveLister interface {
	ListCanonicalLeagueSummaries(context.Context) (archive.LeagueList, error)
}

type matchupsESPNLister interface {
	GetMatchupsByLeagueId(context.Context, int32) ([]db.GetMatchupsByLeagueIdRow, error)
}

type matchupsSleeperLister interface {
	ListMatchupsByLeague(context.Context, int64) ([]sleeperdb.Matchup, error)
}

type matchupsSleeperTeamLister interface {
	ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error)
}

type matchupsSleeperBracketLister interface {
	ListPlayoffBracketMatchupsByLeague(context.Context, int64) ([]sleeperdb.PlayoffBracketMatchup, error)
}

type matchupsSleeperRosterLister interface {
	ListRosterEntriesByLeagueAndWeek(context.Context, sleeperdb.ListRosterEntriesByLeagueAndWeekParams) ([]sleeperdb.ListRosterEntriesByLeagueAndWeekRow, error)
}

type matchupsSleeperPlayerLister interface {
	ListPlayersBySleeperIDs(context.Context, []string) ([]sleeperdb.Player, error)
}

type matchupsSleeperLeagueGetter interface {
	GetLeagueByID(context.Context, int64) (sleeperdb.League, error)
}

type sleeperChampionshipResolution struct {
	FirstRosterID          int32
	SecondRosterID         int32
	OfficialWinnerRosterID int32
}

var errInvalidMatchupsQuery = errors.New("invalid query parameters")

func (app *application) apiListLeagueMatchupsHandler(w http.ResponseWriter, r *http.Request) {
	id, err := app.readIDParam(r)
	if err != nil {
		app.notFoundResponse(w, r)
		return
	}

	matchups, err := app.queries.GetMatchupsByLeagueId(r.Context(), int32(id))
	if err != nil {
		app.logger.Error("database error", "error", err)
		if err == sql.ErrNoRows {
			app.notFoundResponse(w, r)
			return
		}
		app.serverErrorResponse(w, r, err)
		return
	}

	err = app.writeJSON(w, http.StatusOK, envelope{"matchups": matchups}, nil)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) appMatchupsPageHandler(w http.ResponseWriter, r *http.Request) {
	page, err := app.matchupsPageData(r, 0)
	if err != nil {
		app.handleMatchupsPageError(w, r, err)
		return
	}

	app.renderAppPage(w, r, "/app/matchups", templates.Matchups(page))
}

func (app *application) appMatchupsTableFragmentHandler(w http.ResponseWriter, r *http.Request) {
	page, err := app.matchupsPageData(r, 0)
	if err != nil {
		app.handleMatchupsPageError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if page.SelectedLeagueKey != "" {
		pushURL := "/app/matchups?id=" + url.QueryEscape(page.SelectedLeagueKey)
		if page.ActiveView == "bracket" {
			pushURL += "&view=bracket"
		} else if page.ActiveWeek > 0 {
			pushURL += "&week=" + strconv.Itoa(int(page.ActiveWeek))
		}
		w.Header().Set("HX-Push-Url", pushURL)
	}
	if err := templates.MatchupsContent(page).Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) appMatchupsWeekFragmentHandler(w http.ResponseWriter, r *http.Request) {
	week, err := app.readWeekParam(r)
	if err != nil {
		app.badRequestResponse(w, r, fmt.Errorf("%w: week parameter is not valid — open Matchups to choose a week", errInvalidMatchupsQuery))
		return
	}

	page, err := app.matchupsPageData(r, int32(week))
	if err != nil {
		app.handleMatchupsPageError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if page.SelectedLeagueKey != "" {
		w.Header().Set("HX-Push-Url", "/app/matchups?id="+url.QueryEscape(page.SelectedLeagueKey)+"&week="+strconv.Itoa(int(week)))
	}
	if err := templates.WeekTableView(matchupsWeekViewData(page)).Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func matchupsWeekViewData(page matchupsview.PageData) matchupsview.WeekViewData {
	return matchupsview.WeekViewData{
		LeagueKey:         page.SelectedLeagueKey,
		ActiveWeek:        page.ActiveWeek,
		IsUpcoming:        page.ActiveWeekIsUpcoming,
		NoWeeks:           !page.HasWeeks,
		ActiveWeekInvalid: page.ActiveWeekInvalid,
		HasBracket:        page.SelectedLeague.Provider == archive.ProviderSleeper,
		BracketAvailable:  page.Brackets.Available,
		FallbackWeek:      page.FallbackWeek,
		LiveUpdatedLabel:  page.LiveUpdatedLabel,
		Matchups:          page.SelectedWeekRows,
	}
}

func (app *application) appMatchupsBracketFragmentHandler(w http.ResponseWriter, r *http.Request) {
	page, err := app.matchupsPageData(r, 0)
	if err != nil {
		app.handleMatchupsPageError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if page.SelectedLeagueKey != "" {
		w.Header().Set("HX-Push-Url", "/app/matchups?id="+url.QueryEscape(page.SelectedLeagueKey)+"&view=bracket")
	}
	if err := templates.PlayoffBrackets(page.Brackets).Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) appMatchupLineupsFragmentHandler(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	leagueKey := strings.TrimSpace(qs.Get("id"))
	if leagueKey == "" {
		app.badRequestResponse(w, r, fmt.Errorf("%w: missing season ID — open Matchups to choose a season", errInvalidMatchupsQuery))
		return
	}
	if _, _, err := parseArchiveLeagueSelectionKey(leagueKey); err != nil {
		app.badRequestResponse(w, r, fmt.Errorf("%w: season ID %q is not valid — open Matchups to choose a season", errInvalidMatchupsQuery, leagueKey))
		return
	}

	weekRaw := strings.TrimSpace(qs.Get("week"))
	week, err := strconv.ParseInt(weekRaw, 10, 32)
	if err != nil || week < 1 {
		app.badRequestResponse(w, r, fmt.Errorf("%w: week %q is not valid — open Matchups to choose a week", errInvalidMatchupsQuery, weekRaw))
		return
	}

	homeRaw := strings.TrimSpace(qs.Get("home"))
	homeRosterID, err := strconv.ParseInt(homeRaw, 10, 32)
	if err != nil || homeRosterID < 1 {
		app.badRequestResponse(w, r, fmt.Errorf("%w: home roster ID %q is not valid — open Matchups to inspect a game", errInvalidMatchupsQuery, homeRaw))
		return
	}

	var awayRosterID int64
	if awayRaw := strings.TrimSpace(qs.Get("away")); awayRaw != "" {
		awayRosterID, err = strconv.ParseInt(awayRaw, 10, 32)
		if err != nil || awayRosterID < 0 {
			app.badRequestResponse(w, r, fmt.Errorf("%w: away roster ID %q is not valid — open Matchups to inspect a game", errInvalidMatchupsQuery, awayRaw))
			return
		}
	}

	data, err := buildMatchupLineupsDataWithLive(
		r.Context(),
		app.archive,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperLiveMatchups,
		leagueKey,
		int32(week),
		int32(homeRosterID),
		int32(awayRosterID),
	)
	if err != nil {
		app.handleMatchupsPageError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := templates.MatchupLineupsPanel(data).Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) matchupsPageData(r *http.Request, weekOverride int32) (matchupsview.PageData, error) {
	selectedLeagueKey := strings.TrimSpace(r.URL.Query().Get("id"))
	if selectedLeagueKey != "" {
		if _, _, err := parseArchiveLeagueSelectionKey(selectedLeagueKey); err != nil {
			return matchupsview.PageData{}, fmt.Errorf("%w: season ID %q is not valid — open Matchups to choose a season", errInvalidMatchupsQuery, selectedLeagueKey)
		}
	}

	selectedWeek := weekOverride
	if selectedWeek == 0 {
		weekValue := strings.TrimSpace(r.URL.Query().Get("week"))
		if weekValue != "" {
			week, err := strconv.ParseInt(weekValue, 10, 32)
			if err != nil || week < 1 {
				return matchupsview.PageData{}, fmt.Errorf("%w: week %q is not valid — open Matchups to choose a week", errInvalidMatchupsQuery, weekValue)
			}
			selectedWeek = int32(week)
		}
	}

	wantBracket := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("view")), "bracket")
	page, err := buildMatchupsPageDataWithLive(
		r.Context(),
		app.archive,
		app.queries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperLiveMatchups,
		selectedLeagueKey,
		selectedWeek,
		wantBracket,
	)
	if err != nil {
		return matchupsview.PageData{}, err
	}
	return page, nil
}

func appendPageNotice(page *matchupsview.PageData, msg string) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" {
		return
	}
	page.Notices = append(page.Notices, trimmed)
	page.NoticeMessage = strings.Join(page.Notices, " ")
}

func (app *application) handleMatchupsPageError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errInvalidMatchupsQuery) {
		app.badRequestResponse(w, r, err)
		return
	}
	app.serverErrorResponse(w, r, err)
}

func buildMatchupsPageData(
	ctx context.Context,
	archiveLister matchupsArchiveLister,
	espnLister matchupsESPNLister,
	sleeperLister matchupsSleeperLister,
	sleeperTeamLister matchupsSleeperTeamLister,
	sleeperBracketLister matchupsSleeperBracketLister,
	selectedLeagueKey string,
	selectedWeek int32,
) (matchupsview.PageData, error) {
	return buildMatchupsPageDataWithView(
		ctx,
		archiveLister,
		espnLister,
		sleeperLister,
		sleeperTeamLister,
		sleeperBracketLister,
		selectedLeagueKey,
		selectedWeek,
		false,
	)
}

func buildMatchupsPageDataWithView(
	ctx context.Context,
	archiveLister matchupsArchiveLister,
	espnLister matchupsESPNLister,
	sleeperLister matchupsSleeperLister,
	sleeperTeamLister matchupsSleeperTeamLister,
	sleeperBracketLister matchupsSleeperBracketLister,
	selectedLeagueKey string,
	selectedWeek int32,
	wantBracket bool,
) (matchupsview.PageData, error) {
	return buildMatchupsPageDataWithLive(
		ctx,
		archiveLister,
		espnLister,
		sleeperLister,
		sleeperTeamLister,
		sleeperBracketLister,
		nil,
		nil,
		selectedLeagueKey,
		selectedWeek,
		wantBracket,
	)
}

func buildMatchupsPageDataWithLive(
	ctx context.Context,
	archiveLister matchupsArchiveLister,
	espnLister matchupsESPNLister,
	sleeperLister matchupsSleeperLister,
	sleeperTeamLister matchupsSleeperTeamLister,
	sleeperBracketLister matchupsSleeperBracketLister,
	sleeperLeagueGetter matchupsSleeperLeagueGetter,
	liveLookup SleeperLiveMatchupsLookup,
	selectedLeagueKey string,
	selectedWeek int32,
	wantBracket bool,
) (matchupsview.PageData, error) {
	page := matchupsview.PageData{}

	if archiveLister == nil {
		return page, sql.ErrConnDone
	}

	leagueList, err := archiveLister.ListCanonicalLeagueSummaries(ctx)
	if err != nil {
		return page, err
	}

	page.Leagues = leagueList.Leagues
	page.SleeperAvailable = leagueList.SleeperAvailable
	page.SleeperMessage = leagueList.SleeperMessage

	if len(page.Leagues) == 0 {
		return page, nil
	}

	selected := page.Leagues[0]
	if selectedLeagueKey != "" {
		if found, ok := findLeagueSummaryByKey(page.Leagues, selectedLeagueKey); ok {
			selected = found
		} else {
			appendPageNotice(&page, fmt.Sprintf("Season %q isn't in the archive — showing %d %s instead.", selectedLeagueKey, selected.Season, selected.Name))
		}
	}

	page.SelectedLeague = selected
	page.SelectedLeagueKey = archiveLeagueSelectionKey(selected)

	wantLiveCurrentWeek := wantBracket || selectedWeek == 0 || (selected.CurrentWeek > 0 && selectedWeek == selected.CurrentWeek)
	matchups, brackets, liveUpdatedLabel, sleeperMessage, err := loadMatchupsForLeagueWithLive(
		ctx,
		selected,
		espnLister,
		sleeperLister,
		sleeperTeamLister,
		sleeperBracketLister,
		sleeperLeagueGetter,
		liveLookup,
		wantLiveCurrentWeek,
	)
	if sleeperMessage != "" {
		page.SleeperMessage = sleeperMessage
	}
	if err != nil {
		return page, err
	}

	for i := range matchups {
		matchups[i].LeagueKey = page.SelectedLeagueKey
		matchups[i].CanInspectLineups = selected.Provider == archive.ProviderSleeper && matchups[i].HomePresent && matchups[i].HomeRosterID > 0
	}

	brackets.LeagueKey = page.SelectedLeagueKey
	for ri := range brackets.Winners {
		for mi := range brackets.Winners[ri].Matchups {
			card := &brackets.Winners[ri].Matchups[mi]
			card.LeagueKey = page.SelectedLeagueKey
			card.CanInspectLineups = card.Week > 0 && card.HomeRosterID > 0 && card.AwayRosterID > 0
		}
	}
	for ri := range brackets.Consolation {
		for mi := range brackets.Consolation[ri].Matchups {
			card := &brackets.Consolation[ri].Matchups[mi]
			card.LeagueKey = page.SelectedLeagueKey
			card.CanInspectLineups = card.Week > 0 && card.HomeRosterID > 0 && card.AwayRosterID > 0
		}
	}

	page.Matchups = matchups
	page.Brackets = brackets
	page.BracketGameCount = countBracketMatchups(brackets)
	if wantBracket {
		if selected.Provider == archive.ProviderSleeper {
			page.ActiveView = "bracket"
		} else {
			page.ActiveView = "weeks"
			appendPageNotice(&page, "Playoff brackets are only archived for Sleeper seasons (2022–present) — showing weekly box scores instead.")
		}
	} else {
		page.ActiveView = "weeks"
	}

	page.Weeks = buildMatchupWeekTabsForLeague(matchups, selected)
	page.HasWeeks = len(page.Weeks) > 0
	for _, tab := range page.Weeks {
		if tab.IsChampionship {
			page.HasChampionshipWeek = true
			break
		}
	}
	defaultWeek := defaultCompletedSeasonWeek(page.Weeks)
	page.FallbackWeek = defaultWeek
	page.ActiveWeek = selectedWeek
	if page.ActiveWeek == 0 && len(page.Weeks) > 0 {
		if selected.InProgress && selected.CurrentWeek > 0 {
			page.ActiveWeek = selected.CurrentWeek
		} else if selected.InProgress && selected.LastCompletedWeek > 0 {
			page.ActiveWeek = selected.LastCompletedWeek
		} else {
			page.ActiveWeek = defaultWeek
		}
	}
	matchedWeek := false
	for _, tab := range page.Weeks {
		if tab.Week == page.ActiveWeek {
			matchedWeek = true
			page.ActiveWeekIsUpcoming = tab.IsUpcoming
			page.ActiveWeekInProgress = tab.IsInProgress
			page.ActiveWeekGameCount = tab.GameCount
			page.ActiveWeekByeCount = tab.ByeCount
			page.ActiveWeekFinishedCount = tab.FinishedCount
			break
		}
	}
	if page.ActiveView != "bracket" && page.ActiveWeek > 0 && len(page.Weeks) > 0 && !matchedWeek {
		page.ActiveWeekInvalid = true
	}
	if page.ActiveView == "bracket" {
		page.SelectedWeekRows = nil
		page.SelectedWeekLoaded = false
	} else {
		page.SelectedWeekRows = filterMatchupsByWeek(matchups, page.ActiveWeek)
		page.SelectedWeekLoaded = page.ActiveWeek > 0
		if page.SelectedLeague.CurrentWeek > 0 && page.ActiveWeek == page.SelectedLeague.CurrentWeek {
			page.LiveUpdatedLabel = liveUpdatedLabel
		}
	}

	return page, nil
}

func defaultCompletedSeasonWeek(weeks []matchupsview.WeekTab) int32 {
	if len(weeks) == 0 {
		return 0
	}
	for i := len(weeks) - 1; i >= 0; i-- {
		if weeks[i].IsChampionship {
			return weeks[i].Week
		}
	}
	return weeks[len(weeks)-1].Week
}

func countBracketMatchups(brackets matchupsview.PlayoffBracketsData) int {
	total := 0
	for _, r := range brackets.Winners {
		total += len(r.Matchups)
	}
	for _, r := range brackets.Consolation {
		total += len(r.Matchups)
	}
	return total
}

func buildMatchupLineupsData(
	ctx context.Context,
	archiveLister matchupsArchiveLister,
	sleeperLister matchupsSleeperLister,
	sleeperTeamLister matchupsSleeperTeamLister,
	sleeperBracketLister matchupsSleeperBracketLister,
	sleeperRosterLister matchupsSleeperRosterLister,
	selectedLeagueKey string,
	week int32,
	homeRosterID int32,
	awayRosterID int32,
) (matchupsview.MatchupLineupsData, error) {
	return buildMatchupLineupsDataWithLive(
		ctx,
		archiveLister,
		sleeperLister,
		sleeperTeamLister,
		sleeperBracketLister,
		sleeperRosterLister,
		nil,
		nil,
		nil,
		selectedLeagueKey,
		week,
		homeRosterID,
		awayRosterID,
	)
}

func buildMatchupLineupsDataWithLive(
	ctx context.Context,
	archiveLister matchupsArchiveLister,
	sleeperLister matchupsSleeperLister,
	sleeperTeamLister matchupsSleeperTeamLister,
	sleeperBracketLister matchupsSleeperBracketLister,
	sleeperRosterLister matchupsSleeperRosterLister,
	sleeperPlayerLister matchupsSleeperPlayerLister,
	sleeperLeagueGetter matchupsSleeperLeagueGetter,
	liveLookup SleeperLiveMatchupsLookup,
	selectedLeagueKey string,
	week int32,
	homeRosterID int32,
	awayRosterID int32,
) (matchupsview.MatchupLineupsData, error) {
	if archiveLister == nil {
		return matchupsview.MatchupLineupsData{}, sql.ErrConnDone
	}

	leagueList, err := archiveLister.ListCanonicalLeagueSummaries(ctx)
	if err != nil {
		return matchupsview.MatchupLineupsData{}, err
	}

	selected, ok := findLeagueSummaryByKey(leagueList.Leagues, selectedLeagueKey)
	if !ok {
		return matchupsview.MatchupLineupsData{}, errInvalidMatchupsQuery
	}

	data := matchupsview.MatchupLineupsData{
		LeagueKey:  archiveLeagueSelectionKey(selected),
		LeagueName: selected.Name,
		Season:     selected.Season,
		Week:       week,
		Home: matchupsview.TeamLineup{
			TeamName: fmt.Sprintf("Roster %d", homeRosterID),
			RosterID: homeRosterID,
			Present:  true,
		},
		Away: matchupsview.TeamLineup{
			RosterID: awayRosterID,
			Present:  awayRosterID > 0,
		},
	}
	if awayRosterID > 0 {
		data.Away.TeamName = fmt.Sprintf("Roster %d", awayRosterID)
	}

	if selected.Provider == archive.ProviderESPN {
		data.Message = "Weekly lineups are only available for archived Sleeper seasons."
		return data, nil
	}
	if selected.Provider != archive.ProviderSleeper {
		return data, fmt.Errorf("unsupported league provider %q", selected.Provider)
	}
	if selected.InProgress && selected.CurrentWeek > 0 && week > selected.CurrentWeek {
		data.Message = fmt.Sprintf("Week %d hasn't been played yet.", week)
		return data, nil
	}
	if sleeperRosterLister == nil && liveLookup == nil {
		data.Message = "Sleeper archive database is not configured."
		return data, nil
	}

	// Best-effort team labels so both live and DB lineups match the scoreboard.
	var teams []sleeperdb.Team
	if sleeperTeamLister != nil {
		if loadedTeams, teamsErr := sleeperTeamLister.ListTeamsByLeague(ctx, selected.ID); teamsErr == nil {
			teams = loadedTeams
			teamsByRosterID := make(map[int32]sleeperdb.Team, len(teams))
			for _, team := range teams {
				teamsByRosterID[team.RosterID] = team
			}
			if team, found := teamsByRosterID[homeRosterID]; found {
				data.Home.TeamName = sleeperMatchupTeamLabel(team, homeRosterID)
				data.Home.Owner = sleeperTeamOwnerLabel(team)
			}
			if awayRosterID > 0 {
				if team, found := teamsByRosterID[awayRosterID]; found {
					data.Away.TeamName = sleeperMatchupTeamLabel(team, awayRosterID)
					data.Away.Owner = sleeperTeamOwnerLabel(team)
				}
			}
		}
	}

	// Bounded live overlay strictly for an in-progress season's current week.
	if liveLookup != nil && selected.InProgress && selected.CurrentWeek > 0 && week == selected.CurrentWeek && strings.TrimSpace(selected.ExternalID) != "" {
		if snap, liveErr := liveLookup.GetWeekMatchups(ctx, selected.ExternalID, week); liveErr == nil && len(snap.Matchups) > 0 {
			if applyLiveMatchupLineups(ctx, &data, selected, snap, week, homeRosterID, awayRosterID, sleeperPlayerLister, sleeperLeagueGetter) {
				return data, nil
			}
		}
	}

	if sleeperRosterLister == nil {
		data.Message = "Sleeper archive database is not configured."
		return data, nil
	}

	rosterRows, err := sleeperRosterLister.ListRosterEntriesByLeagueAndWeek(ctx, sleeperdb.ListRosterEntriesByLeagueAndWeekParams{
		LeagueID: selected.ID,
		Week:     week,
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		data.Message = "Sleeper weekly lineups are temporarily unavailable."
		return data, nil
	}

	weekMatchupByRoster := make(map[int32]sleeperMatchupLineupMeta)
	if sleeperLister != nil {
		if matchupRows, matchupsErr := sleeperLister.ListMatchupsByLeague(ctx, selected.ID); matchupsErr == nil {
			for _, m := range matchupRows {
				if m.Week == week {
					weekMatchupByRoster[m.RosterID] = parseSleeperMatchupLineupMeta(m)
				}
			}
			if len(teams) > 0 {
				var brackets []sleeperdb.PlayoffBracketMatchup
				if sleeperBracketLister != nil {
					if bracketRows, bracketErr := sleeperBracketLister.ListPlayoffBracketMatchupsByLeague(ctx, selected.ID); bracketErr == nil {
						brackets = bracketRows
					}
				}
				effectiveTeams := teams
				if selected.InProgress {
					effectiveTeams = make([]sleeperdb.Team, len(teams))
					copy(effectiveTeams, teams)
					for i := range effectiveTeams {
						effectiveTeams[i].FinalStanding = 0
					}
				}
				normalized := normalizeSleeperMatchups(matchupRows, effectiveTeams, brackets)
				applySleeperInProgressGuards(normalized, selected)
				for _, row := range normalized {
					if row.Week != week {
						continue
					}
					if row.HomeRosterID == homeRosterID && row.AwayRosterID == awayRosterID {
						data.IsChampionship = row.IsChampionship
						data.IsInProgress = row.IsInProgress
						data.Home.TeamName = row.HomeTeamName
						data.Home.Owner = row.HomeOwner
						data.Home.Score = row.HomeScore
						data.Home.Winner = row.HomeWinner
						data.Away.TeamName = row.AwayTeamName
						data.Away.Owner = row.AwayOwner
						data.Away.Score = row.AwayScore
						data.Away.Present = row.AwayPresent
						data.Away.Winner = row.AwayWinner
						break
					}
					if awayRosterID > 0 && row.HomeRosterID == awayRosterID && row.AwayRosterID == homeRosterID {
						data.IsChampionship = row.IsChampionship
						data.IsInProgress = row.IsInProgress
						data.Home.TeamName = row.AwayTeamName
						data.Home.Owner = row.AwayOwner
						data.Home.Score = row.AwayScore
						data.Home.Winner = row.AwayWinner
						data.Away.TeamName = row.HomeTeamName
						data.Away.Owner = row.HomeOwner
						data.Away.Score = row.HomeScore
						data.Away.Present = row.HomePresent
						data.Away.Winner = row.HomeWinner
						break
					}
				}
			}
		}
	}

	if selected.InProgress && selected.CurrentWeek > 0 && week == selected.CurrentWeek {
		data.IsInProgress = true
		data.IsChampionship = false
		data.Home.Winner = false
		data.Away.Winner = false
	}

	homeMeta := weekMatchupByRoster[homeRosterID]
	awayMeta := weekMatchupByRoster[awayRosterID]

	for _, row := range rosterRows {
		if row.RosterID != homeRosterID && !(awayRosterID > 0 && row.RosterID == awayRosterID) {
			continue
		}
		meta := homeMeta
		if awayRosterID > 0 && row.RosterID == awayRosterID {
			meta = awayMeta
		}

		starterOrder := -1
		if row.IsStarter {
			if idx, ok := meta.starterOrder[row.SleeperID]; ok {
				starterOrder = idx
			}
		}

		pointsVal, pointsStr, hasPoints := resolveLineupPlayerPoints(row.Points, row.SleeperID, row.IsStarter, meta)
		player := matchupsview.LineupPlayer{
			Name:         sleeperRosterPlayerName(row),
			ESPNID:       playersview.PositiveESPNID(row.EspnID.String),
			Position:     normalizeDraftPosition(row.Position.String),
			RosterSlot:   normalizeLineupSlot(row.RosterSlot),
			IsStarter:    row.IsStarter,
			StarterOrder: starterOrder,
			HasPoints:    hasPoints,
			Points:       pointsStr,
			PointsVal:    pointsVal,
		}
		if row.RosterID == homeRosterID {
			if row.IsStarter {
				data.Home.Starters = append(data.Home.Starters, player)
			} else {
				data.Home.Bench = append(data.Home.Bench, player)
			}
		} else {
			if row.IsStarter {
				data.Away.Starters = append(data.Away.Starters, player)
			} else {
				data.Away.Bench = append(data.Away.Bench, player)
			}
		}
	}

	appendEmptyStarterSlots(&data.Home, homeMeta)
	if awayRosterID > 0 {
		appendEmptyStarterSlots(&data.Away, awayMeta)
	}

	sortLineupStarters(data.Home.Starters)
	sortLineupBench(data.Home.Bench)
	sortLineupStarters(data.Away.Starters)
	sortLineupBench(data.Away.Bench)

	finalizeTeamLineupTotals(&data.Home, homeMeta)
	if data.Away.Present {
		finalizeTeamLineupTotals(&data.Away, awayMeta)
	}
	data.HasAnyPlayerScores = data.Home.HasStarterPoints || data.Home.HasBenchPoints || data.Away.HasStarterPoints || data.Away.HasBenchPoints

	if len(data.Home.Starters) == 0 && len(data.Home.Bench) == 0 && len(data.Away.Starters) == 0 && len(data.Away.Bench) == 0 {
		data.Message = "Weekly lineups were not archived for this Sleeper week."
	}

	return data, nil
}

type sleeperEmptyStarterSlot struct {
	index     int
	hasPoints bool
	pointsVal float64
	pointsStr string
}

type sleeperMatchupLineupMeta struct {
	present       bool
	matchup       sleeperdb.Matchup
	starterOrder  map[string]int
	starterPoints map[string]float64
	playerPoints  map[string]float64
	emptySlots    []sleeperEmptyStarterSlot
}

func parseSleeperMatchupLineupMeta(m sleeperdb.Matchup) sleeperMatchupLineupMeta {
	meta := sleeperMatchupLineupMeta{
		present:       true,
		matchup:       m,
		starterOrder:  make(map[string]int),
		starterPoints: make(map[string]float64),
		playerPoints:  make(map[string]float64),
	}

	var starters []string
	if len(m.Starters) > 0 && string(m.Starters) != "null" {
		_ = json.Unmarshal(m.Starters, &starters)
	}
	var startersPoints []*float64
	if len(m.StartersPoints) > 0 && string(m.StartersPoints) != "null" {
		_ = json.Unmarshal(m.StartersPoints, &startersPoints)
	}
	var playersPoints map[string]*float64
	if len(m.PlayersPoints) > 0 && string(m.PlayersPoints) != "null" {
		_ = json.Unmarshal(m.PlayersPoints, &playersPoints)
	}

	for pid, val := range playersPoints {
		if val == nil {
			continue
		}
		meta.playerPoints[pid] = normalizeLineupFloat(*val)
	}

	for i, rawID := range starters {
		id := strings.TrimSpace(rawID)
		if id == "" || id == "0" {
			slot := sleeperEmptyStarterSlot{index: i}
			if i < len(startersPoints) && startersPoints[i] != nil {
				val := normalizeLineupFloat(*startersPoints[i])
				slot.hasPoints = true
				slot.pointsVal = val
				slot.pointsStr = formatLineupPoints(val)
			}
			meta.emptySlots = append(meta.emptySlots, slot)
			continue
		}
		if _, exists := meta.starterOrder[id]; !exists {
			meta.starterOrder[id] = i
		}
		if i < len(startersPoints) && startersPoints[i] != nil {
			if _, exists := meta.starterPoints[id]; !exists {
				meta.starterPoints[id] = normalizeLineupFloat(*startersPoints[i])
			}
		}
	}

	return meta
}

func normalizeLineupFloat(val float64) float64 {
	if math.Abs(val) < 0.005 {
		return 0
	}
	return val
}

func formatLineupPoints(val float64) string {
	return strconv.FormatFloat(normalizeLineupFloat(val), 'f', 2, 64)
}

func resolveLineupPlayerPoints(dbPoints sql.NullString, sleeperID string, isStarter bool, meta sleeperMatchupLineupMeta) (float64, string, bool) {
	if dbPoints.Valid {
		trimmed := strings.TrimSpace(dbPoints.String)
		if trimmed != "" {
			if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil {
				val := normalizeLineupFloat(parsed)
				return val, formatLineupPoints(val), true
			}
		}
	}
	if !meta.present {
		return 0, "", false
	}
	if isStarter {
		if val, ok := meta.starterPoints[sleeperID]; ok {
			return val, formatLineupPoints(val), true
		}
	}
	if val, ok := meta.playerPoints[sleeperID]; ok {
		return val, formatLineupPoints(val), true
	}
	return 0, "", false
}

func appendEmptyStarterSlots(team *matchupsview.TeamLineup, meta sleeperMatchupLineupMeta) {
	for _, slot := range meta.emptySlots {
		team.Starters = append(team.Starters, matchupsview.LineupPlayer{
			Name:         "Empty slot",
			IsStarter:    true,
			IsEmptySlot:  true,
			StarterOrder: slot.index,
			HasPoints:    slot.hasPoints,
			Points:       slot.pointsStr,
			PointsVal:    slot.pointsVal,
		})
	}
}

func parseScoreCents(raw string) (int64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	val, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, false
	}
	return int64(math.Round(val * 100)), true
}

func formatCents(cents int64) string {
	if cents == 0 {
		return "0.00"
	}
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

func formatSignedCents(cents int64) string {
	if cents > 0 {
		return "+" + formatCents(cents)
	}
	return formatCents(cents)
}

func finalizeTeamLineupTotals(team *matchupsview.TeamLineup, meta sleeperMatchupLineupMeta) {
	var starterCents int64
	starterScored := 0
	for _, p := range team.Starters {
		if p.HasPoints {
			starterCents += int64(math.Round(p.PointsVal * 100))
			starterScored++
		}
	}
	if starterScored > 0 {
		team.HasStarterPoints = true
		team.StartersTotal = formatCents(starterCents)
	}

	var benchCents int64
	benchScored := 0
	for _, p := range team.Bench {
		if p.HasPoints {
			benchCents += int64(math.Round(p.PointsVal * 100))
			benchScored++
		}
	}
	if benchScored > 0 {
		team.HasBenchPoints = true
		team.BenchTotal = formatCents(benchCents)
	}

	if team.HasStarterPoints && strings.TrimSpace(team.Score) != "" {
		if finalCents, ok := parseScoreCents(team.Score); ok {
			diffCents := finalCents - starterCents
			if diffCents != 0 {
				if meta.present && meta.matchup.CustomPoints.Valid && strings.TrimSpace(meta.matchup.CustomPoints.String) != "" {
					team.HasScoreAdjustment = true
					team.ScoreAdjustmentLabel = "Commissioner adjustment"
					team.ScoreAdjustment = formatSignedCents(diffCents)
				} else if starterScored == len(team.Starters) {
					team.HasScoreAdjustment = true
					team.ScoreAdjustmentLabel = "Scoring adjustment"
					team.ScoreAdjustment = formatSignedCents(diffCents)
				}
			}
		}
	}
}

func normalizeLineupSlot(raw string) string {
	slot := strings.ToUpper(strings.TrimSpace(raw))
	switch slot {
	case "DEF", "DST", "D/ST":
		return "D/ST"
	case "BN", "BENCH":
		return "BN"
	case "FLEX", "W/R/T", "WR/RB/TE":
		return "FLEX"
	case "SUPER_FLEX":
		return "S-FLEX"
	case "REC_FLEX":
		return "REC FLEX"
	case "WRRB_FLEX":
		return "W/R"
	default:
		return slot
	}
}

func applySleeperInProgressGuards(matchups []matchupsview.MatchupRow, league archive.LeagueSummary) {
	if !league.InProgress {
		return
	}
	for i := range matchups {
		m := &matchups[i]
		m.IsChampionship = false
		if league.CurrentWeek > 0 && m.Week == league.CurrentWeek {
			m.IsInProgress = true
			m.HomeWinner = false
			m.AwayWinner = false
			m.HomeToiletAdvance = false
			m.AwayToiletAdvance = false
		}
	}
}

func sleeperRosterPlayerName(row sleeperdb.ListRosterEntriesByLeagueAndWeekRow) string {
	firstName := strings.TrimSpace(row.FirstName.String)
	lastName := strings.TrimSpace(row.LastName.String)
	if firstName != "" || lastName != "" {
		return strings.TrimSpace(strings.Join([]string{firstName, lastName}, " "))
	}
	return strings.TrimSpace(row.PlayerName)
}

func sortLineupStarters(players []matchupsview.LineupPlayer) {
	sort.Slice(players, func(i, j int) bool {
		oi, oj := players[i].StarterOrder, players[j].StarterOrder
		if oi >= 0 && oj >= 0 && oi != oj {
			return oi < oj
		}
		if (oi >= 0) != (oj >= 0) {
			return oi >= 0
		}
		pi := lineupPositionOrder(players[i])
		pj := lineupPositionOrder(players[j])
		if pi != pj {
			return pi < pj
		}
		return players[i].Name < players[j].Name
	})
}

func sortLineupBench(players []matchupsview.LineupPlayer) {
	sort.Slice(players, func(i, j int) bool {
		if players[i].HasPoints != players[j].HasPoints {
			return players[i].HasPoints
		}
		if players[i].HasPoints && players[i].PointsVal != players[j].PointsVal {
			return players[i].PointsVal > players[j].PointsVal
		}
		pi := lineupPositionOrder(players[i])
		pj := lineupPositionOrder(players[j])
		if pi != pj {
			return pi < pj
		}
		return players[i].Name < players[j].Name
	})
}

func lineupPositionOrder(player matchupsview.LineupPlayer) int {
	slot := strings.ToUpper(strings.TrimSpace(player.RosterSlot))
	if player.IsStarter && (slot == "FLEX" || slot == "W/R/T" || slot == "WR/RB/TE" || slot == "SUPER_FLEX" || slot == "S-FLEX" || slot == "REC_FLEX" || slot == "REC FLEX" || slot == "WRRB_FLEX" || slot == "W/R") {
		return 5
	}
	switch strings.ToUpper(strings.TrimSpace(player.Position)) {
	case "QB":
		return 1
	case "RB":
		return 2
	case "WR":
		return 3
	case "TE":
		return 4
	case "FLEX":
		return 5
	case "K":
		return 6
	case "D/ST", "DEF", "DST":
		return 7
	default:
		return 8
	}
}

func loadMatchupsForLeague(
	ctx context.Context,
	league archive.LeagueSummary,
	espnLister matchupsESPNLister,
	sleeperLister matchupsSleeperLister,
	sleeperTeamLister matchupsSleeperTeamLister,
	sleeperBracketLister matchupsSleeperBracketLister,
) ([]matchupsview.MatchupRow, matchupsview.PlayoffBracketsData, string, error) {
	rows, brackets, _, warning, err := loadMatchupsForLeagueWithLive(
		ctx,
		league,
		espnLister,
		sleeperLister,
		sleeperTeamLister,
		sleeperBracketLister,
		nil,
		nil,
		false,
	)
	return rows, brackets, warning, err
}

func loadMatchupsForLeagueWithLive(
	ctx context.Context,
	league archive.LeagueSummary,
	espnLister matchupsESPNLister,
	sleeperLister matchupsSleeperLister,
	sleeperTeamLister matchupsSleeperTeamLister,
	sleeperBracketLister matchupsSleeperBracketLister,
	sleeperLeagueGetter matchupsSleeperLeagueGetter,
	liveLookup SleeperLiveMatchupsLookup,
	wantLiveCurrentWeek bool,
) ([]matchupsview.MatchupRow, matchupsview.PlayoffBracketsData, string, string, error) {
	switch league.Provider {
	case archive.ProviderESPN:
		espnBrackets := matchupsview.PlayoffBracketsData{
			Available: false,
			Message:   "Playoff brackets are only archived for Sleeper seasons (2022+).",
		}
		if espnLister == nil {
			return nil, espnBrackets, "", "", sql.ErrConnDone
		}

		rows, err := espnLister.GetMatchupsByLeagueId(ctx, int32(league.ID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, espnBrackets, "", "", nil
			}
			return nil, espnBrackets, "", "", err
		}
		return normalizeESPNMatchups(rows), espnBrackets, "", "", nil

	case archive.ProviderSleeper:
		if sleeperLister == nil || sleeperTeamLister == nil {
			return nil, matchupsview.PlayoffBracketsData{
				Available: false,
				Message:   "Sleeper archive database is not configured.",
			}, "", "Sleeper archive database is not configured.", nil
		}

		matchups, err := sleeperLister.ListMatchupsByLeague(ctx, league.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				matchups = nil
			} else {
				return nil, matchupsview.PlayoffBracketsData{
					Available: false,
					Message:   "Sleeper playoff bracket data is temporarily unavailable.",
				}, "", "Sleeper matchup data is temporarily unavailable.", nil
			}
		}

		matchups = filterInProgressFutureMatchups(matchups, league)

		liveUpdatedLabel := ""
		if liveLookup != nil && league.InProgress && league.CurrentWeek > 0 && strings.TrimSpace(league.ExternalID) != "" && wantLiveCurrentWeek {
			if snap, liveErr := liveLookup.GetWeekMatchups(ctx, league.ExternalID, league.CurrentWeek); liveErr == nil && len(snap.Matchups) > 0 {
				isPlayoff := inferSleeperWeekIsPlayoff(ctx, matchups, league, sleeperLeagueGetter)
				liveRows := convertLiveSleeperMatchups(league.ID, league.CurrentWeek, isPlayoff, snap.Matchups)
				replaced := make([]sleeperdb.Matchup, 0, len(matchups)+len(liveRows))
				for _, m := range matchups {
					if m.Week != league.CurrentWeek {
						replaced = append(replaced, m)
					}
				}
				replaced = append(replaced, liveRows...)
				matchups = replaced
				liveUpdatedLabel = formatLiveUpdatedET(snap.FetchedAt)
			}
		}

		if len(matchups) == 0 && errors.Is(err, sql.ErrNoRows) {
			return nil, matchupsview.PlayoffBracketsData{
				Available: false,
				Message:   "No playoff bracket has been archived for this Sleeper season yet.",
			}, liveUpdatedLabel, "", nil
		}

		teams, err := sleeperTeamLister.ListTeamsByLeague(ctx, league.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, matchupsview.PlayoffBracketsData{
				Available: false,
				Message:   "Sleeper playoff bracket data is temporarily unavailable.",
			}, "", "Sleeper team labels are temporarily unavailable.", nil
		}

		var brackets []sleeperdb.PlayoffBracketMatchup
		warning := ""
		bracketUnavailableMsg := ""
		if sleeperBracketLister != nil {
			brackets, err = sleeperBracketLister.ListPlayoffBracketMatchupsByLeague(ctx, league.ID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				brackets = nil
				warning = "Sleeper playoff bracket data is temporarily unavailable."
				bracketUnavailableMsg = "Sleeper playoff bracket data is temporarily unavailable."
			}
		}

		effectiveTeams := teams
		if league.InProgress {
			effectiveTeams = make([]sleeperdb.Team, len(teams))
			copy(effectiveTeams, teams)
			for i := range effectiveTeams {
				effectiveTeams[i].FinalStanding = 0
			}
		}

		normalized := normalizeSleeperMatchups(matchups, effectiveTeams, brackets)
		if warning != "" && len(normalized) > 0 {
			warning = "Sleeper playoff bracket data is temporarily unavailable; championship labels may use final standings."
		}
		applySleeperInProgressGuards(normalized, league)
		var bracketData matchupsview.PlayoffBracketsData
		if bracketUnavailableMsg != "" {
			bracketData = matchupsview.PlayoffBracketsData{
				Available: false,
				Message:   bracketUnavailableMsg,
			}
		} else {
			bracketData = buildSleeperPlayoffBrackets(brackets, effectiveTeams, normalized)
			if league.InProgress {
				for ri := range bracketData.Winners {
					for mi := range bracketData.Winners[ri].Matchups {
						card := &bracketData.Winners[ri].Matchups[mi]
						if card.IsChampionship {
							card.Slot1Winner = false
							card.Slot2Winner = false
						}
					}
				}
			}
		}

		return normalized, bracketData, liveUpdatedLabel, warning, nil
	default:
		return nil, matchupsview.PlayoffBracketsData{}, "", "", fmt.Errorf("unsupported league provider %q", league.Provider)
	}
}

func filterInProgressFutureMatchups(rows []sleeperdb.Matchup, league archive.LeagueSummary) []sleeperdb.Matchup {
	if !league.InProgress {
		return rows
	}
	var maxWeek int32
	if league.CurrentWeek > 0 {
		maxWeek = league.CurrentWeek
	} else if league.LastCompletedWeek > 0 {
		maxWeek = league.LastCompletedWeek
	} else {
		status := strings.ToLower(strings.TrimSpace(league.Status))
		if status == "pre_draft" || status == "drafting" {
			return nil
		}
		return rows
	}
	filtered := make([]sleeperdb.Matchup, 0, len(rows))
	for _, m := range rows {
		if m.Week > 0 && m.Week <= maxWeek {
			filtered = append(filtered, m)
		}
	}
	return filtered
}

func inferSleeperWeekIsPlayoff(ctx context.Context, existing []sleeperdb.Matchup, league archive.LeagueSummary, leagueGetter matchupsSleeperLeagueGetter) bool {
	for _, m := range existing {
		if m.Week == league.CurrentWeek && m.IsPlayoff {
			return true
		}
	}
	if leagueGetter != nil {
		if dbLeague, err := leagueGetter.GetLeagueByID(ctx, league.ID); err == nil && len(dbLeague.LeagueSettings) > 0 {
			var settings struct {
				PlayoffWeekStart int32 `json:"playoff_week_start"`
			}
			if json.Unmarshal(dbLeague.LeagueSettings, &settings) == nil && settings.PlayoffWeekStart > 0 && league.CurrentWeek >= settings.PlayoffWeekStart {
				return true
			}
		}
	}
	return false
}

func liveSleeperMatchupOpponents(matchups []sleeper.Matchup) map[int]int {
	byMatchupID := make(map[int][]int)
	for _, m := range matchups {
		if m.RosterID == 0 {
			continue
		}
		mid := -m.RosterID
		if m.MatchupID.Valid && m.MatchupID.Value != 0 {
			mid = m.MatchupID.Value
		}
		byMatchupID[mid] = append(byMatchupID[mid], m.RosterID)
	}
	opponents := make(map[int]int)
	for _, ids := range byMatchupID {
		if len(ids) != 2 {
			continue
		}
		opponents[ids[0]] = ids[1]
		opponents[ids[1]] = ids[0]
	}
	return opponents
}

func marshalLiveJSON(v any, fallback json.RawMessage) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return fallback
	}
	return raw
}

func convertLiveSleeperMatchup(leagueID int64, week int32, isPlayoff bool, m sleeper.Matchup, opponentRosterID int) sleeperdb.Matchup {
	mid := -m.RosterID
	if m.MatchupID.Valid && m.MatchupID.Value != 0 {
		mid = m.MatchupID.Value
	}
	matchupType := "REGULAR"
	if isPlayoff {
		matchupType = "WINNERS_BRACKET"
	}
	var opp sql.NullInt32
	if opponentRosterID > 0 {
		opp = sql.NullInt32{Int32: int32(opponentRosterID), Valid: true}
	}
	var custom sql.NullString
	if m.CustomPoints != nil {
		custom = sql.NullString{String: formatLineupPoints(*m.CustomPoints), Valid: true}
	}
	return sleeperdb.Matchup{
		LeagueID:         leagueID,
		Week:             week,
		MatchupID:        int32(mid),
		RosterID:         int32(m.RosterID),
		OpponentRosterID: opp,
		Points:           formatLineupPoints(m.Points),
		CustomPoints:     custom,
		IsPlayoff:        isPlayoff,
		MatchupType:      matchupType,
		Starters:         marshalLiveJSON(m.Starters, []byte("[]")),
		Players:          marshalLiveJSON(m.Players, []byte("[]")),
		StartersPoints:   marshalLiveJSON(m.StartersPoints, []byte("[]")),
		PlayersPoints:    marshalLiveJSON(m.PlayersPoints, []byte("{}")),
	}
}

func convertLiveSleeperMatchups(leagueID int64, week int32, isPlayoff bool, live []sleeper.Matchup) []sleeperdb.Matchup {
	opponents := liveSleeperMatchupOpponents(live)
	out := make([]sleeperdb.Matchup, 0, len(live))
	for _, m := range live {
		if m.RosterID == 0 {
			continue
		}
		out = append(out, convertLiveSleeperMatchup(leagueID, week, isPlayoff, m, opponents[m.RosterID]))
	}
	return out
}

func formatLiveUpdatedET(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return t.UTC().Format("3:04 PM MST")
	}
	return t.In(loc).Format("3:04 PM MST")
}

func sleeperPlayerDisplayName(p sleeperdb.Player, fallbackID string) string {
	first := strings.TrimSpace(p.FirstName.String)
	last := strings.TrimSpace(p.LastName.String)
	if first != "" || last != "" {
		return strings.TrimSpace(strings.Join([]string{first, last}, " "))
	}
	if name := strings.TrimSpace(p.Name); name != "" {
		return name
	}
	return "Player #" + fallbackID
}

func liveStarterSlotNames(rawPositions json.RawMessage) []string {
	var raw []string
	if len(rawPositions) == 0 || string(rawPositions) == "null" {
		return nil
	}
	if err := json.Unmarshal(rawPositions, &raw); err != nil {
		return nil
	}
	slots := make([]string, 0, len(raw))
	for _, s := range raw {
		slot := strings.ToUpper(strings.TrimSpace(s))
		if slot == "" || slot == "BN" || slot == "BENCH" || slot == "IR" || slot == "TAXI" {
			continue
		}
		slots = append(slots, slot)
	}
	return slots
}

func applyLiveMatchupLineups(
	ctx context.Context,
	data *matchupsview.MatchupLineupsData,
	selected archive.LeagueSummary,
	snap LiveMatchupsSnapshot,
	week int32,
	homeRosterID int32,
	awayRosterID int32,
	playerLister matchupsSleeperPlayerLister,
	leagueGetter matchupsSleeperLeagueGetter,
) bool {
	var homeLive, awayLive sleeper.Matchup
	var hasHome, hasAway bool
	for _, m := range snap.Matchups {
		if int32(m.RosterID) == homeRosterID {
			homeLive = m
			hasHome = true
		} else if awayRosterID > 0 && int32(m.RosterID) == awayRosterID {
			awayLive = m
			hasAway = true
		}
	}
	if !hasHome && !hasAway {
		return false
	}

	idSet := make(map[string]bool)
	collectIDs := func(m sleeper.Matchup, ok bool) {
		if !ok {
			return
		}
		for _, id := range m.Players {
			trimmed := strings.TrimSpace(id)
			if trimmed != "" && trimmed != "0" {
				idSet[trimmed] = true
			}
		}
		for _, id := range m.Starters {
			trimmed := strings.TrimSpace(id)
			if trimmed != "" && trimmed != "0" {
				idSet[trimmed] = true
			}
		}
	}
	collectIDs(homeLive, hasHome)
	collectIDs(awayLive, hasAway)

	playersByID := make(map[string]sleeperdb.Player, len(idSet))
	if playerLister != nil && len(idSet) > 0 {
		ids := make([]string, 0, len(idSet))
		for id := range idSet {
			ids = append(ids, id)
		}
		if rows, err := playerLister.ListPlayersBySleeperIDs(ctx, ids); err == nil {
			for _, p := range rows {
				playersByID[p.SleeperID] = p
			}
		}
	}

	var starterSlots []string
	if leagueGetter != nil {
		if dbLeague, err := leagueGetter.GetLeagueByID(ctx, selected.ID); err == nil {
			starterSlots = liveStarterSlotNames(dbLeague.RosterPositions)
		}
	}

	buildTeam := func(team *matchupsview.TeamLineup, m sleeper.Matchup, oppID int) {
		dbm := convertLiveSleeperMatchup(selected.ID, week, false, m, oppID)
		meta := parseSleeperMatchupLineupMeta(dbm)
		if m.CustomPoints != nil {
			team.Score = formatLineupPoints(*m.CustomPoints)
		} else {
			team.Score = formatLineupPoints(m.Points)
		}

		seen := make(map[string]bool, len(m.Players)+len(m.Starters))
		orderedIDs := make([]string, 0, len(m.Players)+len(m.Starters))
		for _, raw := range m.Players {
			id := strings.TrimSpace(raw)
			if id == "" || id == "0" || seen[id] {
				continue
			}
			seen[id] = true
			orderedIDs = append(orderedIDs, id)
		}
		for _, raw := range m.Starters {
			id := strings.TrimSpace(raw)
			if id == "" || id == "0" || seen[id] {
				continue
			}
			seen[id] = true
			orderedIDs = append(orderedIDs, id)
		}

		for _, id := range orderedIDs {
			idx, isStarter := meta.starterOrder[id]
			slot := "BN"
			starterOrder := -1
			if isStarter {
				starterOrder = idx
				slot = "starter"
				if idx < len(starterSlots) {
					slot = starterSlots[idx]
				}
			}
			name := "Player #" + id
			pos := ""
			espnID := ""
			if p, ok := playersByID[id]; ok {
				name = sleeperPlayerDisplayName(p, id)
				pos = normalizeDraftPosition(p.Position.String)
				espnID = playersview.PositiveESPNID(p.EspnID.String)
			}
			ptsVal, ptsStr, hasPts := resolveLineupPlayerPoints(sql.NullString{}, id, isStarter, meta)
			lp := matchupsview.LineupPlayer{
				Name:         name,
				ESPNID:       espnID,
				Position:     pos,
				RosterSlot:   normalizeLineupSlot(slot),
				IsStarter:    isStarter,
				StarterOrder: starterOrder,
				HasPoints:    hasPts,
				Points:       ptsStr,
				PointsVal:    ptsVal,
			}
			if isStarter {
				team.Starters = append(team.Starters, lp)
			} else {
				team.Bench = append(team.Bench, lp)
			}
		}

		appendEmptyStarterSlots(team, meta)
		sortLineupStarters(team.Starters)
		sortLineupBench(team.Bench)
		finalizeTeamLineupTotals(team, meta)
	}

	if hasHome {
		buildTeam(&data.Home, homeLive, int(awayRosterID))
	}
	if hasAway {
		data.Away.Present = true
		buildTeam(&data.Away, awayLive, int(homeRosterID))
	}

	data.IsInProgress = true
	data.IsChampionship = false
	data.Home.Winner = false
	data.Away.Winner = false
	data.IsLiveSnapshot = true
	data.LiveUpdatedLabel = formatLiveUpdatedET(snap.FetchedAt)
	data.HasAnyPlayerScores = data.Home.HasStarterPoints || data.Home.HasBenchPoints || data.Away.HasStarterPoints || data.Away.HasBenchPoints
	if len(data.Home.Starters) == 0 && len(data.Home.Bench) == 0 && len(data.Away.Starters) == 0 && len(data.Away.Bench) == 0 {
		data.Message = "Live lineups are not available yet for this week."
	}
	return true
}

func buildSleeperPlayoffBrackets(brackets []sleeperdb.PlayoffBracketMatchup, teams []sleeperdb.Team, matchups []matchupsview.MatchupRow) matchupsview.PlayoffBracketsData {
	if len(brackets) == 0 {
		return matchupsview.PlayoffBracketsData{
			Available: false,
			Message:   "No playoff bracket has been archived for this Sleeper season yet.",
		}
	}

	teamsByRosterID := make(map[int32]sleeperdb.Team, len(teams))
	for _, team := range teams {
		teamsByRosterID[team.RosterID] = team
	}

	playoffIndex := indexPlayoffMatchups(matchups)

	var winnersRaw, consolationRaw []sleeperdb.PlayoffBracketMatchup
	for _, b := range brackets {
		if isSleeperWinnersBracket(b.BracketType) {
			winnersRaw = append(winnersRaw, b)
		} else {
			consolationRaw = append(consolationRaw, b)
		}
	}

	isToiletBowl, _ := detectToiletBowl(consolationRaw, playoffIndex)
	winners := groupBracketRounds(winnersRaw, true, false, teamsByRosterID, playoffIndex)
	consolation := groupBracketRounds(consolationRaw, false, isToiletBowl, teamsByRosterID, playoffIndex)
	if len(winners) == 0 && len(consolation) == 0 {
		return matchupsview.PlayoffBracketsData{
			Available: false,
			Message:   "No playoff bracket has been archived for this Sleeper season yet.",
		}
	}

	return matchupsview.PlayoffBracketsData{
		Available:    true,
		IsToiletBowl: isToiletBowl,
		Winners:      winners,
		Consolation:  consolation,
	}
}

type playoffMatchupIndex struct {
	weeks      []int32
	byPairWeek map[string]matchupsview.MatchupRow
	byPair     map[string][]matchupsview.MatchupRow
}

func indexPlayoffMatchups(matchups []matchupsview.MatchupRow) playoffMatchupIndex {
	idx := playoffMatchupIndex{
		byPairWeek: make(map[string]matchupsview.MatchupRow),
		byPair:     make(map[string][]matchupsview.MatchupRow),
	}
	weekSeen := make(map[int32]bool)
	for _, m := range matchups {
		if !m.IsPlayoff || !m.HomePresent || !m.AwayPresent {
			continue
		}
		if !weekSeen[m.Week] {
			weekSeen[m.Week] = true
			idx.weeks = append(idx.weeks, m.Week)
		}
		pwKey := rosterPairWeekKey(m.HomeRosterID, m.AwayRosterID, m.Week)
		idx.byPairWeek[pwKey] = m
		pKey := rosterPairKey(m.HomeRosterID, m.AwayRosterID)
		idx.byPair[pKey] = append(idx.byPair[pKey], m)
	}
	sort.Slice(idx.weeks, func(i, j int) bool {
		return idx.weeks[i] < idx.weeks[j]
	})
	for pKey := range idx.byPair {
		rows := idx.byPair[pKey]
		sort.Slice(rows, func(i, j int) bool {
			return rows[i].Week < rows[j].Week
		})
		idx.byPair[pKey] = rows
	}
	return idx
}

func mapBracketRoundsToWeeks(rows []sleeperdb.PlayoffBracketMatchup, playoffWeeks []int32) map[int32]int32 {
	out := make(map[int32]int32)
	if len(rows) == 0 || len(playoffWeeks) == 0 {
		return out
	}
	roundSeen := make(map[int32]bool)
	var rounds []int32
	for _, b := range rows {
		if !roundSeen[b.RoundNum] {
			roundSeen[b.RoundNum] = true
			rounds = append(rounds, b.RoundNum)
		}
	}
	sort.Slice(rounds, func(i, j int) bool {
		return rounds[i] < rounds[j]
	})
	for i, rn := range rounds {
		if i < len(playoffWeeks) {
			out[rn] = playoffWeeks[i]
		}
	}
	return out
}

func (idx playoffMatchupIndex) lookup(r1, r2 int32, roundWeek int32) (matchupsview.MatchupRow, bool) {
	if roundWeek > 0 {
		if m, ok := idx.byPairWeek[rosterPairWeekKey(r1, r2, roundWeek)]; ok {
			return m, true
		}
	}
	candidates := idx.byPair[rosterPairKey(r1, r2)]
	if len(candidates) == 0 {
		return matchupsview.MatchupRow{}, false
	}
	return candidates[len(candidates)-1], true
}

func detectToiletBowl(rows []sleeperdb.PlayoffBracketMatchup, idx playoffMatchupIndex) (isToiletBowl bool, tied bool) {
	roundToWeek := mapBracketRoundsToWeeks(rows, idx.weeks)
	lowerScoreAdvances := 0
	higherScoreAdvances := 0
	for _, b := range rows {
		if !b.Slot1RosterID.Valid || !b.Slot2RosterID.Valid || !b.WinnerRosterID.Valid {
			continue
		}
		m, ok := idx.lookup(b.Slot1RosterID.Int32, b.Slot2RosterID.Int32, roundToWeek[b.RoundNum])
		if !ok {
			continue
		}
		cmp := compareScoreStrings(m.HomeScore, m.AwayScore)
		if cmp == 0 {
			continue
		}
		higherRosterID := m.HomeRosterID
		if cmp < 0 {
			higherRosterID = m.AwayRosterID
		}
		if b.WinnerRosterID.Int32 == higherRosterID {
			higherScoreAdvances++
		} else {
			lowerScoreAdvances++
		}
	}
	// On an exact tie, do not guess Toilet Bowl; keep standard consolation rules.
	if lowerScoreAdvances > 0 && lowerScoreAdvances == higherScoreAdvances {
		return false, true
	}
	return lowerScoreAdvances > higherScoreAdvances, false
}

func groupBracketRounds(
	rows []sleeperdb.PlayoffBracketMatchup,
	isWinners bool,
	isToiletBowl bool,
	teamsByRosterID map[int32]sleeperdb.Team,
	playoffIndex playoffMatchupIndex,
) []matchupsview.BracketRound {
	if len(rows) == 0 {
		return nil
	}

	byRound := make(map[int32][]matchupsview.BracketMatchupCard)
	var maxRound int32
	round1Rosters := make(map[int32]bool)
	for _, b := range rows {
		if b.RoundNum > maxRound {
			maxRound = b.RoundNum
		}
		if b.RoundNum == 1 {
			if b.Slot1RosterID.Valid && b.Slot1RosterID.Int32 > 0 {
				round1Rosters[b.Slot1RosterID.Int32] = true
			}
			if b.Slot2RosterID.Valid && b.Slot2RosterID.Int32 > 0 {
				round1Rosters[b.Slot2RosterID.Int32] = true
			}
		}
	}
	roundToWeek := mapBracketRoundsToWeeks(rows, playoffIndex.weeks)

	for _, b := range rows {
		slot1Name, slot1Owner := bracketSlotLabel(b.Slot1RosterID, b.Slot1SourceMatchupID, b.Slot1SourceResult, teamsByRosterID)
		slot2Name, slot2Owner := bracketSlotLabel(b.Slot2RosterID, b.Slot2SourceMatchupID, b.Slot2SourceResult, teamsByRosterID)
		isTerminal := (b.Placement.Valid && b.Placement.Int32 > 0) || b.RoundNum == maxRound
		card := matchupsview.BracketMatchupCard{
			MatchupID:      b.MatchupID,
			Placement:      b.Placement.Int32,
			PlacementLabel: bracketPlacementLabel(isWinners, isToiletBowl, b.Placement),
			IsChampionship: isWinners && b.Placement.Valid && b.Placement.Int32 == 1,
			IsTerminal:     isTerminal,
			Slot1TeamName:  slot1Name,
			Slot1Owner:     slot1Owner,
			Slot2TeamName:  slot2Name,
			Slot2Owner:     slot2Owner,
		}
		if isWinners && b.RoundNum == 2 && len(round1Rosters) > 0 && !b.Placement.Valid {
			if b.Slot1RosterID.Valid && b.Slot1RosterID.Int32 > 0 && !round1Rosters[b.Slot1RosterID.Int32] {
				card.Slot1Note = "1st-round bye"
			}
			if b.Slot2RosterID.Valid && b.Slot2RosterID.Int32 > 0 && !round1Rosters[b.Slot2RosterID.Int32] {
				card.Slot2Note = "1st-round bye"
			}
		}
		if !isTerminal {
			card.NextMatchupNote = bracketNextMatchupNote(b, rows, isWinners, isToiletBowl, maxRound)
		}
		if b.WinnerRosterID.Valid {
			card.Slot1Winner = b.Slot1RosterID.Valid && b.Slot1RosterID.Int32 == b.WinnerRosterID.Int32
			card.Slot2Winner = b.Slot2RosterID.Valid && b.Slot2RosterID.Int32 == b.WinnerRosterID.Int32
		}
		if b.Slot1RosterID.Valid && b.Slot2RosterID.Valid {
			card.HomeRosterID = b.Slot1RosterID.Int32
			card.AwayRosterID = b.Slot2RosterID.Int32
			if m, ok := playoffIndex.lookup(b.Slot1RosterID.Int32, b.Slot2RosterID.Int32, roundToWeek[b.RoundNum]); ok {
				card.Week = m.Week
				card.HomeRosterID = m.HomeRosterID
				card.AwayRosterID = m.AwayRosterID
				if m.HomeRosterID == b.Slot1RosterID.Int32 {
					card.Slot1Score = m.HomeScore
					card.Slot2Score = m.AwayScore
				} else {
					card.Slot1Score = m.AwayScore
					card.Slot2Score = m.HomeScore
				}
			}
		}
		byRound[b.RoundNum] = append(byRound[b.RoundNum], card)
	}

	roundNums := make([]int32, 0, len(byRound))
	for rn := range byRound {
		roundNums = append(roundNums, rn)
	}
	sort.Slice(roundNums, func(i, j int) bool {
		return roundNums[i] < roundNums[j]
	})

	rounds := make([]matchupsview.BracketRound, 0, len(roundNums))
	for _, rn := range roundNums {
		cards := byRound[rn]
		sort.Slice(cards, func(i, j int) bool {
			if cards[i].IsChampionship != cards[j].IsChampionship {
				return cards[i].IsChampionship
			}
			pi, pj := cards[i].Placement, cards[j].Placement
			if (pi == 0) != (pj == 0) {
				return pi == 0
			}
			if pi != pj {
				return pi < pj
			}
			return cards[i].MatchupID < cards[j].MatchupID
		})
		hasNonPlacement := false
		hasPlacement := false
		for _, c := range cards {
			if c.Placement > 0 {
				hasPlacement = true
			} else {
				hasNonPlacement = true
			}
		}
		isMixedRound := isWinners && hasNonPlacement && hasPlacement
		if isMixedRound {
			for i := range cards {
				if cards[i].Placement > 0 {
					cards[i].IsPlacementSubgroupStart = true
					break
				}
			}
		}
		label := bracketRoundLabel(isWinners, isToiletBowl, rn, maxRound)
		if isMixedRound && rn == maxRound-1 {
			label = "Semifinals / Placement"
		}
		rounds = append(rounds, matchupsview.BracketRound{
			RoundNum: rn,
			Label:    label,
			Matchups: cards,
		})
	}
	return rounds
}

func bracketNextMatchupNote(b sleeperdb.PlayoffBracketMatchup, allRows []sleeperdb.PlayoffBracketMatchup, isWinners, isToiletBowl bool, maxRound int32) string {
	nextRound := b.RoundNum + 1
	if nextRound > maxRound {
		return ""
	}
	for _, target := range allRows {
		if target.RoundNum <= b.RoundNum {
			continue
		}
		if (target.Slot1SourceMatchupID.Valid && target.Slot1SourceMatchupID.Int32 == b.MatchupID) ||
			(target.Slot2SourceMatchupID.Valid && target.Slot2SourceMatchupID.Int32 == b.MatchupID) {
			if isToiletBowl {
				return "Loser → Finals"
			}
			if target.Placement.Valid && target.Placement.Int32 == 1 {
				return "Winner → Finals"
			}
			if target.RoundNum == maxRound {
				return "Winner → Finals"
			}
			return "Winner → Semifinals"
		}
	}
	if isToiletBowl {
		return "Loser → Finals"
	}
	if isWinners && nextRound == maxRound {
		return "Winner → Finals"
	}
	if isWinners && maxRound >= 3 && nextRound == maxRound-1 {
		return "Winner → Semifinals"
	}
	if nextRound == maxRound {
		return "Winner → Finals"
	}
	return fmt.Sprintf("Winner → Round %d", nextRound)
}

func bracketSlotLabel(rosterID sql.NullInt32, sourceMatchupID sql.NullInt32, sourceResult sql.NullString, teamsByRosterID map[int32]sleeperdb.Team) (string, string) {
	if rosterID.Valid {
		team := teamsByRosterID[rosterID.Int32]
		return sleeperMatchupTeamLabel(team, rosterID.Int32), sleeperTeamOwnerLabel(team)
	}
	if sourceMatchupID.Valid {
		result := strings.ToLower(strings.TrimSpace(sourceResult.String))
		switch result {
		case "l", "loser":
			return fmt.Sprintf("Loser of M%d", sourceMatchupID.Int32), ""
		default:
			return fmt.Sprintf("Winner of M%d", sourceMatchupID.Int32), ""
		}
	}
	return "TBD", ""
}

func bracketRoundLabel(isWinners, isToiletBowl bool, roundNum, maxRound int32) string {
	if isWinners {
		if roundNum == maxRound {
			return "Finals"
		}
		if maxRound >= 2 && roundNum == maxRound-1 {
			return "Semifinals"
		}
	}
	if isToiletBowl && maxRound >= 2 && roundNum == maxRound {
		return "Finals / Placement"
	}
	return fmt.Sprintf("Round %d", roundNum)
}

func bracketPlacementLabel(isWinners, isToiletBowl bool, placement sql.NullInt32) string {
	if !placement.Valid || placement.Int32 <= 0 {
		return ""
	}
	if isWinners {
		switch placement.Int32 {
		case 1:
			return "Championship"
		case 3:
			return "3rd Place"
		case 5:
			return "5th Place"
		default:
			return fmt.Sprintf("Placement #%d", placement.Int32)
		}
	}
	if isToiletBowl {
		switch placement.Int32 {
		case 1:
			return "Toilet Bowl (Last Place)"
		case 3:
			return "3rd-to-Last"
		default:
			return fmt.Sprintf("Losers Placement #%d", placement.Int32)
		}
	}
	if placement.Int32 == 1 {
		return "Consolation Final"
	}
	return fmt.Sprintf("Consolation #%d", placement.Int32)
}

func normalizeESPNMatchups(rows []db.GetMatchupsByLeagueIdRow) []matchupsview.MatchupRow {
	lastWeek := lastESPNWeek(rows)
	championshipIndex := -1
	for i, row := range rows {
		if isESPNChampionshipMatchupRow(row) && (championshipIndex == -1 || row.Week > rows[championshipIndex].Week) {
			championshipIndex = i
		}
	}
	matchups := make([]matchupsview.MatchupRow, 0, len(rows))

	for i, row := range rows {
		homePresent := row.HomeTeamID.Valid
		awayPresent := row.AwayTeamID.Valid
		isESPNLosers := row.IsPlayoff && (row.MatchupType == "LOSERS_BRACKET" || strings.Contains(strings.ToUpper(row.MatchupType), "LOSERS"))
		homeWinner := !isESPNLosers && homePresent && awayPresent && row.HomeScore > row.AwayScore
		awayWinner := !isESPNLosers && homePresent && awayPresent && row.AwayScore > row.HomeScore
		isChampionship := i == championshipIndex
		if isChampionship {
			homeWinner = row.HomeFinalStanding == 1
			awayWinner = row.AwayFinalStanding == 1
		}

		matchups = append(matchups, matchupsview.MatchupRow{
			Week:                row.Week,
			HomeTeamName:        fallback(row.HomeTeamName, "BYE"),
			HomeOwner:           strings.TrimSpace(row.HomeTeamOwners),
			HomeScore:           formatFloatScore(row.HomeScore),
			HomePresent:         homePresent,
			HomeWinner:          homeWinner,
			AwayTeamName:        fallback(row.AwayTeamName, "BYE"),
			AwayOwner:           strings.TrimSpace(row.AwayTeamOwners),
			AwayScore:           formatFloatScore(row.AwayScore),
			AwayPresent:         awayPresent,
			AwayWinner:          awayWinner,
			IsPlayoff:           row.IsPlayoff,
			IsChampionship:      isChampionship,
			IsESPNLosersBracket: isESPNLosers,
			MatchupType:         row.MatchupType,
			TypeLabel:           matchupTypeLabel(row.IsPlayoff, isChampionship, row.MatchupType, row.Week, lastWeek, homePresent && awayPresent),
		})
	}

	sortMatchupRows(matchups)
	return matchups
}

func normalizeSleeperMatchups(rows []sleeperdb.Matchup, teams []sleeperdb.Team, brackets []sleeperdb.PlayoffBracketMatchup) []matchupsview.MatchupRow {
	teamsByRosterID := make(map[int32]sleeperdb.Team, len(teams))
	for _, team := range teams {
		teamsByRosterID[team.RosterID] = team
	}

	championship := resolveSleeperChampionship(brackets, teams)
	rowsByKey := make(map[string]sleeperdb.Matchup, len(rows))
	for _, row := range rows {
		rowsByKey[sleeperMatchupRosterKey(row.Week, row.MatchupID, row.RosterID)] = row
	}

	handled := make(map[string]bool, len(rows))
	matchups := make([]matchupsview.MatchupRow, 0, len(rows)/2)
	for _, row := range rows {
		rowKey := sleeperMatchupRosterKey(row.Week, row.MatchupID, row.RosterID)
		if handled[rowKey] {
			continue
		}

		var opponent sleeperdb.Matchup
		opponentPresent := false
		if row.OpponentRosterID.Valid {
			if found, ok := rowsByKey[sleeperMatchupRosterKey(row.Week, row.MatchupID, row.OpponentRosterID.Int32)]; ok {
				opponent = found
				opponentPresent = true
			}
		}
		if !opponentPresent && row.MatchupID > 0 {
			for _, candidate := range rows {
				if candidate.Week == row.Week && candidate.MatchupID == row.MatchupID && candidate.RosterID != row.RosterID {
					opponent = candidate
					opponentPresent = true
					break
				}
			}
		}

		home := row
		away := opponent
		awayPresent := opponentPresent
		if opponentPresent && opponent.RosterID < row.RosterID {
			home = opponent
			away = row
		}

		if opponentPresent {
			handled[sleeperMatchupRosterKey(opponent.Week, opponent.MatchupID, opponent.RosterID)] = true
		}
		handled[rowKey] = true
		homeTeam := teamsByRosterID[home.RosterID]
		awayTeam := teamsByRosterID[away.RosterID]
		homeScore, awayScore := sleeperScore(home), sleeperScore(away)
		homeWinner := awayPresent && compareScoreStrings(homeScore, awayScore) > 0
		awayWinner := awayPresent && compareScoreStrings(awayScore, homeScore) > 0

		matchups = append(matchups, matchupsview.MatchupRow{
			Week:         home.Week,
			HomeTeamName: sleeperMatchupTeamLabel(homeTeam, home.RosterID),
			HomeOwner:    sleeperTeamOwnerLabel(homeTeam),
			HomeScore:    homeScore,
			HomeRosterID: home.RosterID,
			HomePresent:  true,
			HomeWinner:   homeWinner,
			AwayTeamName: sleeperAwayTeamName(awayTeam, away, awayPresent),
			AwayOwner:    sleeperAwayOwner(awayTeam, awayPresent),
			AwayScore:    awayScore,
			AwayRosterID: away.RosterID,
			AwayPresent:  awayPresent,
			AwayWinner:   awayWinner,
			IsPlayoff:    home.IsPlayoff,
			MatchupType:  home.MatchupType,
		})
	}

	matchups = filterSleeperInactiveWeeks(matchups)

	var consolationRaw []sleeperdb.PlayoffBracketMatchup
	for _, b := range brackets {
		if !isSleeperWinnersBracket(b.BracketType) {
			consolationRaw = append(consolationRaw, b)
		}
	}
	playoffIndex := indexPlayoffMatchups(matchups)
	isToiletBowl, _ := detectToiletBowl(consolationRaw, playoffIndex)
	bracketClass := classifySleeperBracketMatchupType(brackets, playoffIndex.weeks, isToiletBowl)
	for i := range matchups {
		matchups[i].MatchupType = bracketClass.matchupTypeFor(matchups[i].HomeRosterID, matchups[i].AwayRosterID, matchups[i].AwayPresent, matchups[i].IsPlayoff, matchups[i].MatchupType)
	}

	if len(brackets) > 0 {
		maxPairedPlayoffWeek := make(map[int32]int32)
		var lastPlayoffWeek int32
		playoffWeekSet := make(map[int32]bool)
		for _, m := range matchups {
			if !m.IsPlayoff || !m.HomePresent || !m.AwayPresent {
				continue
			}
			playoffWeekSet[m.Week] = true
			if m.Week > lastPlayoffWeek {
				lastPlayoffWeek = m.Week
			}
			if m.Week > maxPairedPlayoffWeek[m.HomeRosterID] {
				maxPairedPlayoffWeek[m.HomeRosterID] = m.Week
			}
			if m.Week > maxPairedPlayoffWeek[m.AwayRosterID] {
				maxPairedPlayoffWeek[m.AwayRosterID] = m.Week
			}
		}
		hasMultiplePlayoffWeeks := len(playoffWeekSet) > 1
		for i := range matchups {
			m := &matchups[i]
			if !m.IsPlayoff || !m.HomePresent || m.AwayPresent {
				continue
			}
			maxPlayed, played := maxPairedPlayoffWeek[m.HomeRosterID]
			if (played && maxPlayed < m.Week) || (hasMultiplePlayoffWeeks && !played && m.Week == lastPlayoffWeek) {
				m.IsSeasonComplete = true
				m.AwayTeamName = "No matchup"
			}
		}
	}

	finalizeSleeperMatchupLabels(matchups, championship, bracketClass, isToiletBowl)
	sortMatchupRows(matchups)

	return matchups
}

func sortMatchupRows(matchups []matchupsview.MatchupRow) {
	sort.Slice(matchups, func(i, j int) bool {
		if matchups[i].Week != matchups[j].Week {
			return matchups[i].Week < matchups[j].Week
		}
		if matchups[i].IsChampionship != matchups[j].IsChampionship {
			return matchups[i].IsChampionship
		}
		iPaired := matchups[i].HomePresent && matchups[i].AwayPresent
		jPaired := matchups[j].HomePresent && matchups[j].AwayPresent
		if iPaired != jPaired {
			return iPaired
		}
		if matchups[i].IsPlayoff != matchups[j].IsPlayoff {
			return matchups[i].IsPlayoff
		}
		iLosers := matchups[i].IsToiletBowl || matchups[i].IsESPNLosersBracket || matchups[i].MatchupType == "LOSERS_BRACKET"
		jLosers := matchups[j].IsToiletBowl || matchups[j].IsESPNLosersBracket || matchups[j].MatchupType == "LOSERS_BRACKET"
		if iLosers != jLosers {
			return !iLosers
		}
		pi, pj := matchups[i].Placement, matchups[j].Placement
		if pi > 0 && pj > 0 && pi != pj {
			return pi < pj
		}
		return matchups[i].HomeTeamName < matchups[j].HomeTeamName
	})
}

func filterSleeperInactiveWeeks(matchups []matchupsview.MatchupRow) []matchupsview.MatchupRow {
	hasPlayedMatchupByWeek := make(map[int32]bool)
	for _, matchup := range matchups {
		if matchup.HomePresent && matchup.AwayPresent {
			hasPlayedMatchupByWeek[matchup.Week] = true
		}
	}

	filtered := make([]matchupsview.MatchupRow, 0, len(matchups))
	for _, matchup := range matchups {
		if hasPlayedMatchupByWeek[matchup.Week] {
			filtered = append(filtered, matchup)
		}
	}
	return filtered
}

func finalizeSleeperMatchupLabels(matchups []matchupsview.MatchupRow, championship sleeperChampionshipResolution, bracketClass sleeperBracketClassification, isToiletBowl bool) {
	lastWeek := lastMatchupRowWeek(matchups)
	championshipIndex := -1
	if championship.valid() {
		for i, matchup := range matchups {
			if !matchup.HomePresent || !matchup.AwayPresent || !matchup.IsPlayoff {
				continue
			}
			if rosterPairKey(matchup.HomeRosterID, matchup.AwayRosterID) != rosterPairKey(championship.FirstRosterID, championship.SecondRosterID) {
				continue
			}
			if championshipIndex == -1 || matchup.Week > matchups[championshipIndex].Week {
				championshipIndex = i
			}
		}
	}

	for i := range matchups {
		matchup := &matchups[i]
		isChampionship := i == championshipIndex
		if isChampionship {
			matchup.HomeWinner = matchup.HomeRosterID == championship.OfficialWinnerRosterID
			matchup.AwayWinner = matchup.AwayRosterID == championship.OfficialWinnerRosterID
		}

		matchup.IsChampionship = isChampionship
		if matchup.IsSeasonComplete {
			matchup.TypeLabel = "Season Complete"
		} else {
			matchup.TypeLabel = matchupTypeLabel(matchup.IsPlayoff, isChampionship, matchup.MatchupType, matchup.Week, lastWeek, matchup.HomePresent && matchup.AwayPresent)
		}

		if matchup.IsPlayoff && matchup.HomePresent && matchup.AwayPresent {
			meta, ok := bracketClass.pairWeekMeta[rosterPairWeekKey(matchup.HomeRosterID, matchup.AwayRosterID, matchup.Week)]
			if !ok {
				meta, ok = bracketClass.pairMeta[rosterPairKey(matchup.HomeRosterID, matchup.AwayRosterID)]
			}
			if ok {
				matchup.Placement = meta.placement
				matchup.IsTerminalPlacement = meta.isTerminal
				if !isChampionship && meta.placementLabel != "" {
					matchup.TypeLabel = meta.placementLabel
				}
				if !meta.isWinners && isToiletBowl {
					matchup.IsToiletBowl = true
					matchup.HomeWinner = false
					matchup.AwayWinner = false
					matchup.HomeToiletAdvance = meta.winnerRosterID > 0 && meta.winnerRosterID == matchup.HomeRosterID
					matchup.AwayToiletAdvance = meta.winnerRosterID > 0 && meta.winnerRosterID == matchup.AwayRosterID
					if meta.placementLabel == "" {
						matchup.TypeLabel = "Toilet Bowl"
					}
				}
			}
		}
	}
}

func resolveSleeperChampionship(brackets []sleeperdb.PlayoffBracketMatchup, teams []sleeperdb.Team) sleeperChampionshipResolution {
	var bracketResolution sleeperChampionshipResolution
	foundPlacement := false
	foundResolution := false
	for _, bracket := range brackets {
		if !isSleeperWinnersBracket(bracket.BracketType) || !bracket.Placement.Valid || bracket.Placement.Int32 != 1 {
			continue
		}
		foundPlacement = true

		resolution, ok := sleeperBracketChampionship(bracket)
		if !ok {
			continue
		}
		if foundResolution && resolution != bracketResolution {
			return sleeperChampionshipResolution{}
		}
		bracketResolution = resolution
		foundResolution = true
	}
	if foundResolution {
		return bracketResolution
	}
	if foundPlacement {
		return sleeperChampionshipResolution{}
	}

	return sleeperChampionshipFromStandings(teams)
}

func sleeperBracketChampionship(bracket sleeperdb.PlayoffBracketMatchup) (sleeperChampionshipResolution, bool) {
	if !bracket.WinnerRosterID.Valid {
		return sleeperChampionshipResolution{}, false
	}

	resolution := sleeperChampionshipResolution{OfficialWinnerRosterID: bracket.WinnerRosterID.Int32}
	if bracket.WinnerRosterID.Valid && bracket.LoserRosterID.Valid {
		resolution.FirstRosterID = bracket.WinnerRosterID.Int32
		resolution.SecondRosterID = bracket.LoserRosterID.Int32
	} else if bracket.Slot1RosterID.Valid && bracket.Slot2RosterID.Valid {
		resolution.FirstRosterID = bracket.Slot1RosterID.Int32
		resolution.SecondRosterID = bracket.Slot2RosterID.Int32
	}
	return resolution, resolution.valid()
}

func sleeperChampionshipFromStandings(teams []sleeperdb.Team) sleeperChampionshipResolution {
	resolution := sleeperChampionshipResolution{}
	championCount, runnerUpCount := 0, 0
	for _, team := range teams {
		switch team.FinalStanding {
		case 1:
			resolution.FirstRosterID = team.RosterID
			resolution.OfficialWinnerRosterID = team.RosterID
			championCount++
		case 2:
			resolution.SecondRosterID = team.RosterID
			runnerUpCount++
		}
	}
	if championCount != 1 || runnerUpCount != 1 || !resolution.valid() {
		return sleeperChampionshipResolution{}
	}
	return resolution
}

func (r sleeperChampionshipResolution) valid() bool {
	if r.FirstRosterID < 1 || r.SecondRosterID < 1 || r.FirstRosterID == r.SecondRosterID {
		return false
	}
	return r.OfficialWinnerRosterID == r.FirstRosterID || r.OfficialWinnerRosterID == r.SecondRosterID
}

type bracketPairMeta struct {
	isWinners      bool
	placement      int32
	placementLabel string
	winnerRosterID int32
	isTerminal     bool
}

type sleeperBracketClassification struct {
	hasBrackets    bool
	winnersPairs   map[string]bool
	losersPairs    map[string]bool
	winnersRosters map[int32]bool
	losersRosters  map[int32]bool
	pairMeta       map[string]bracketPairMeta
	pairWeekMeta   map[string]bracketPairMeta
}

func classifySleeperBracketMatchupType(brackets []sleeperdb.PlayoffBracketMatchup, playoffWeeks []int32, isToiletBowl bool) sleeperBracketClassification {
	c := sleeperBracketClassification{
		hasBrackets:    len(brackets) > 0,
		winnersPairs:   make(map[string]bool),
		losersPairs:    make(map[string]bool),
		winnersRosters: make(map[int32]bool),
		losersRosters:  make(map[int32]bool),
		pairMeta:       make(map[string]bracketPairMeta),
		pairWeekMeta:   make(map[string]bracketPairMeta),
	}
	var winnersRows, losersRows []sleeperdb.PlayoffBracketMatchup
	var maxWinnersRound, maxLosersRound int32
	for _, b := range brackets {
		if isSleeperWinnersBracket(b.BracketType) {
			winnersRows = append(winnersRows, b)
			if b.RoundNum > maxWinnersRound {
				maxWinnersRound = b.RoundNum
			}
		} else {
			losersRows = append(losersRows, b)
			if b.RoundNum > maxLosersRound {
				maxLosersRound = b.RoundNum
			}
		}
	}
	winnersRoundWeek := mapBracketRoundsToWeeks(winnersRows, playoffWeeks)
	losersRoundWeek := mapBracketRoundsToWeeks(losersRows, playoffWeeks)
	for _, b := range brackets {
		isWinners := isSleeperWinnersBracket(b.BracketType)
		pairs := c.losersPairs
		rosters := c.losersRosters
		maxRound := maxLosersRound
		week := losersRoundWeek[b.RoundNum]
		if isWinners {
			pairs = c.winnersPairs
			rosters = c.winnersRosters
			maxRound = maxWinnersRound
			week = winnersRoundWeek[b.RoundNum]
		}
		meta := bracketPairMeta{
			isWinners:      isWinners,
			placement:      b.Placement.Int32,
			placementLabel: bracketPlacementLabel(isWinners, !isWinners && isToiletBowl, b.Placement),
			winnerRosterID: b.WinnerRosterID.Int32,
			isTerminal:     (b.Placement.Valid && b.Placement.Int32 > 0) || b.RoundNum == maxRound,
		}
		if b.Slot1RosterID.Valid && b.Slot2RosterID.Valid {
			pair := rosterPairKey(b.Slot1RosterID.Int32, b.Slot2RosterID.Int32)
			pairs[pair] = true
			if _, exists := c.pairMeta[pair]; !exists || meta.placement > 0 {
				c.pairMeta[pair] = meta
			}
			if week > 0 {
				c.pairWeekMeta[rosterPairWeekKey(b.Slot1RosterID.Int32, b.Slot2RosterID.Int32, week)] = meta
			}
		}
		if b.WinnerRosterID.Valid && b.LoserRosterID.Valid {
			pair := rosterPairKey(b.WinnerRosterID.Int32, b.LoserRosterID.Int32)
			pairs[pair] = true
			if _, exists := c.pairMeta[pair]; !exists || meta.placement > 0 {
				c.pairMeta[pair] = meta
			}
			if week > 0 {
				c.pairWeekMeta[rosterPairWeekKey(b.WinnerRosterID.Int32, b.LoserRosterID.Int32, week)] = meta
			}
		}
		for _, id := range []sql.NullInt32{b.Slot1RosterID, b.Slot2RosterID, b.WinnerRosterID, b.LoserRosterID} {
			if id.Valid && id.Int32 > 0 {
				rosters[id.Int32] = true
			}
		}
	}
	return c
}

func (c sleeperBracketClassification) matchupTypeFor(homeRosterID, awayRosterID int32, awayPresent, isPlayoff bool, rawType string) string {
	if !isPlayoff || !c.hasBrackets {
		return rawType
	}
	if awayPresent {
		pair := rosterPairKey(homeRosterID, awayRosterID)
		if c.winnersPairs[pair] {
			return "WINNERS_BRACKET"
		}
		if c.losersPairs[pair] {
			return "LOSERS_BRACKET"
		}
		if len(c.losersRosters) > 0 && c.losersRosters[homeRosterID] && c.losersRosters[awayRosterID] && !c.winnersRosters[homeRosterID] && !c.winnersRosters[awayRosterID] {
			return "LOSERS_BRACKET"
		}
		return rawType
	}
	if c.winnersRosters[homeRosterID] {
		return "WINNERS_BRACKET"
	}
	if c.losersRosters[homeRosterID] || (len(c.winnersRosters) > 0 && len(c.losersRosters) > 0) {
		return "LOSERS_BRACKET"
	}
	return rawType
}

func isSleeperWinnersBracket(bracketType string) bool {
	normalized := strings.ToLower(strings.TrimSpace(bracketType))
	return strings.Contains(normalized, "winner")
}

func rosterPairKey(first, second int32) string {
	if first > second {
		first, second = second, first
	}
	return fmt.Sprintf("%d:%d", first, second)
}

func rosterPairWeekKey(first, second, week int32) string {
	return fmt.Sprintf("%s@%d", rosterPairKey(first, second), week)
}

func lastMatchupRowWeek(matchups []matchupsview.MatchupRow) int32 {
	var lastWeek int32
	for _, matchup := range matchups {
		if matchup.Week > lastWeek {
			lastWeek = matchup.Week
		}
	}
	return lastWeek
}

func sleeperMatchupRosterKey(week, matchupID, rosterID int32) string {
	return fmt.Sprintf("%d:%d:%d", week, matchupID, rosterID)
}

func sleeperScore(row sleeperdb.Matchup) string {
	if row.CustomPoints.Valid && strings.TrimSpace(row.CustomPoints.String) != "" {
		return strings.TrimSpace(row.CustomPoints.String)
	}
	return strings.TrimSpace(row.Points)
}

func sleeperAwayTeamName(team sleeperdb.Team, row sleeperdb.Matchup, present bool) string {
	if !present {
		return "BYE"
	}
	return sleeperMatchupTeamLabel(team, row.RosterID)
}

func sleeperAwayOwner(team sleeperdb.Team, present bool) string {
	if !present {
		return ""
	}
	return sleeperTeamOwnerLabel(team)
}

func sleeperMatchupTeamLabel(team sleeperdb.Team, rosterID int32) string {
	if strings.TrimSpace(team.TeamName) != "" || team.RosterID != 0 {
		return sleeperTeamLabel(team)
	}
	return fmt.Sprintf("Roster %d", rosterID)
}

func buildMatchupWeekTabsForLeague(matchups []matchupsview.MatchupRow, league archive.LeagueSummary) []matchupsview.WeekTab {
	tabsByWeek := make(map[int32]matchupsview.WeekTab)
	for _, matchup := range matchups {
		tab := tabsByWeek[matchup.Week]
		tab.Week = matchup.Week
		tab.IsPlayoff = tab.IsPlayoff || matchup.IsPlayoff
		tab.IsChampionship = tab.IsChampionship || matchup.IsChampionship
		tab.IsInProgress = tab.IsInProgress || matchup.IsInProgress
		if matchup.HomePresent && matchup.AwayPresent {
			tab.GameCount++
		} else if matchup.IsSeasonComplete {
			tab.FinishedCount++
		} else {
			tab.ByeCount++
		}
		tabsByWeek[matchup.Week] = tab
	}

	if league.InProgress {
		if league.CurrentWeek > 0 {
			tab := tabsByWeek[league.CurrentWeek]
			tab.Week = league.CurrentWeek
			tab.IsInProgress = true
			tabsByWeek[league.CurrentWeek] = tab
		}
		startUpcoming := league.LastCompletedWeek + 1
		if league.CurrentWeek >= startUpcoming {
			startUpcoming = league.CurrentWeek + 1
		}
		if startUpcoming < 1 {
			startUpcoming = 1
		}
		if league.TotalWeeks > 0 {
			for w := startUpcoming; w <= league.TotalWeeks; w++ {
				if _, exists := tabsByWeek[w]; !exists {
					tabsByWeek[w] = matchupsview.WeekTab{
						Week:       w,
						IsUpcoming: true,
					}
				}
			}
		}
	}

	tabs := make([]matchupsview.WeekTab, 0, len(tabsByWeek))
	for _, tab := range tabsByWeek {
		tabs = append(tabs, tab)
	}
	sort.Slice(tabs, func(i, j int) bool {
		return tabs[i].Week < tabs[j].Week
	})
	sawRegular := false
	markedPlayoffStart := false
	for i := range tabs {
		if !tabs[i].IsPlayoff {
			sawRegular = true
		} else if sawRegular && !markedPlayoffStart {
			tabs[i].StartsPlayoffs = true
			markedPlayoffStart = true
		}
	}
	return tabs
}

func filterMatchupsByWeek(matchups []matchupsview.MatchupRow, week int32) []matchupsview.MatchupRow {
	filtered := make([]matchupsview.MatchupRow, 0)
	for _, matchup := range matchups {
		if matchup.Week == week {
			filtered = append(filtered, matchup)
		}
	}
	return filtered
}

func lastESPNWeek(rows []db.GetMatchupsByLeagueIdRow) int32 {
	var lastWeek int32
	for _, row := range rows {
		if row.Week > lastWeek {
			lastWeek = row.Week
		}
	}
	return lastWeek
}

func isESPNChampionshipMatchupRow(row db.GetMatchupsByLeagueIdRow) bool {
	if !row.HomeTeamID.Valid || !row.AwayTeamID.Valid || !row.IsPlayoff || row.MatchupType != "WINNERS_BRACKET" {
		return false
	}
	return row.HomeFinalStanding == 1 && row.AwayFinalStanding == 2 ||
		row.HomeFinalStanding == 2 && row.AwayFinalStanding == 1
}

func matchupTypeLabel(isPlayoff, isChampionship bool, matchupType string, currentWeek, lastWeek int32, hasOpponent bool) string {
	if !hasOpponent {
		return "BYE Week"
	}
	if isChampionship {
		return "Championship"
	}
	if isPlayoff {
		normalized := strings.ToUpper(strings.TrimSpace(matchupType))
		switch normalized {
		case "WINNERS_BRACKET":
			round := playoffRound(int(currentWeek), int(lastWeek))
			if round == 0 {
				return "Placement Game"
			}
			return fmt.Sprintf("Playoffs Round %d", round)
		case "WINNERS_CONSOLATION_LADDER":
			return "Winners Consolation"
		case "LOSERS_BRACKET":
			return "Losers Bracket"
		case "LOSERS_CONSOLATION_LADDER":
			return "Losers Consolation"
		default:
			return humanizeMatchupType(normalized)
		}
	}
	return "Regular Season"
}

func humanizeMatchupType(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "NONE") {
		return "Playoffs"
	}
	parts := strings.Fields(strings.ReplaceAll(trimmed, "_", " "))
	if len(parts) == 0 {
		return "Playoffs"
	}
	for i, part := range parts {
		lower := strings.ToLower(part)
		parts[i] = strings.ToUpper(lower[:1]) + lower[1:]
	}
	return strings.Join(parts, " ")
}

func compareScoreStrings(left, right string) int {
	leftScore, leftErr := strconv.ParseFloat(strings.TrimSpace(left), 64)
	rightScore, rightErr := strconv.ParseFloat(strings.TrimSpace(right), 64)
	if leftErr != nil || rightErr != nil {
		return 0
	}
	switch {
	case leftScore > rightScore:
		return 1
	case leftScore < rightScore:
		return -1
	default:
		return 0
	}
}

func formatFloatScore(score float64) string {
	return strconv.FormatFloat(score, 'f', 2, 64)
}

func fallback(value, fallbackValue string) string {
	if strings.TrimSpace(value) == "" {
		return fallbackValue
	}
	return strings.TrimSpace(value)
}

func playoffRound(currentWeek, lastWeek int) int {
	if lastWeek-currentWeek == 2 {
		return 1
	}
	if lastWeek-currentWeek == 1 {
		return 2
	}
	return 0
}
