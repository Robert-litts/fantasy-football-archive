package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	matchupsview "github.com/Robert-litts/fantasy-football-archive/internal/matchupsview"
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
		app.notFoundResponse(w, r)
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
	if err := templates.WeekTable(page.SelectedWeekRows).Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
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
		app.badRequestResponse(w, r, errInvalidMatchupsQuery)
		return
	}
	if _, _, err := parseArchiveLeagueSelectionKey(leagueKey); err != nil {
		app.badRequestResponse(w, r, errInvalidMatchupsQuery)
		return
	}

	week, err := strconv.ParseInt(strings.TrimSpace(qs.Get("week")), 10, 32)
	if err != nil || week < 1 {
		app.badRequestResponse(w, r, errInvalidMatchupsQuery)
		return
	}

	homeRosterID, err := strconv.ParseInt(strings.TrimSpace(qs.Get("home")), 10, 32)
	if err != nil || homeRosterID < 1 {
		app.badRequestResponse(w, r, errInvalidMatchupsQuery)
		return
	}

	var awayRosterID int64
	if awayRaw := strings.TrimSpace(qs.Get("away")); awayRaw != "" {
		awayRosterID, err = strconv.ParseInt(awayRaw, 10, 32)
		if err != nil || awayRosterID < 0 {
			app.badRequestResponse(w, r, errInvalidMatchupsQuery)
			return
		}
	}

	data, err := buildMatchupLineupsData(
		r.Context(),
		app.archive,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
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
			return matchupsview.PageData{}, errInvalidMatchupsQuery
		}
	}

	selectedWeek := weekOverride
	if selectedWeek == 0 {
		weekValue := strings.TrimSpace(r.URL.Query().Get("week"))
		if weekValue != "" {
			week, err := strconv.ParseInt(weekValue, 10, 32)
			if err != nil || week < 1 {
				return matchupsview.PageData{}, errInvalidMatchupsQuery
			}
			selectedWeek = int32(week)
		}
	}

	page, err := buildMatchupsPageData(
		r.Context(),
		app.archive,
		app.queries,
		app.sleeperQueries,
		app.sleeperQueries,
		app.sleeperQueries,
		selectedLeagueKey,
		selectedWeek,
	)
	if err != nil {
		return matchupsview.PageData{}, err
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("view")), "bracket") && page.SelectedLeague.Provider == archive.ProviderSleeper {
		page.ActiveView = "bracket"
	} else {
		page.ActiveView = "weeks"
	}
	return page, nil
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
		}
	}

	page.SelectedLeague = selected
	page.SelectedLeagueKey = archiveLeagueSelectionKey(selected)

	matchups, brackets, sleeperMessage, err := loadMatchupsForLeague(ctx, selected, espnLister, sleeperLister, sleeperTeamLister, sleeperBracketLister)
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

	page.Matchups = matchups
	page.Brackets = brackets
	page.ActiveView = "weeks"
	page.Weeks = buildMatchupWeekTabsForLeague(matchups, selected)
	page.ActiveWeek = selectedWeek
	if page.ActiveWeek == 0 && len(page.Weeks) > 0 {
		if selected.InProgress && selected.CurrentWeek > 0 {
			page.ActiveWeek = selected.CurrentWeek
		} else if selected.InProgress && selected.LastCompletedWeek > 0 {
			page.ActiveWeek = selected.LastCompletedWeek
		} else {
			page.ActiveWeek = page.Weeks[0].Week
		}
	}
	page.SelectedWeekRows = filterMatchupsByWeek(matchups, page.ActiveWeek)
	page.SelectedWeekLoaded = page.ActiveWeek > 0

	return page, nil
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

	// Best-effort team/matchup metadata enrichment so headers match the scoreboard.
	if sleeperTeamLister != nil {
		if teams, teamsErr := sleeperTeamLister.ListTeamsByLeague(ctx, selected.ID); teamsErr == nil {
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

			if sleeperLister != nil {
				if matchupRows, matchupsErr := sleeperLister.ListMatchupsByLeague(ctx, selected.ID); matchupsErr == nil {
					var brackets []sleeperdb.PlayoffBracketMatchup
					if sleeperBracketLister != nil {
						if bracketRows, bracketErr := sleeperBracketLister.ListPlayoffBracketMatchupsByLeague(ctx, selected.ID); bracketErr == nil {
							brackets = bracketRows
						}
					}
					for _, row := range normalizeSleeperMatchups(matchupRows, teams, brackets) {
						if row.Week != week {
							continue
						}
						if row.HomeRosterID == homeRosterID && row.AwayRosterID == awayRosterID {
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
	}

	for _, row := range rosterRows {
		player := matchupsview.LineupPlayer{
			Name:       sleeperRosterPlayerName(row),
			Position:   normalizeDraftPosition(row.Position.String),
			RosterSlot: strings.TrimSpace(row.RosterSlot),
			IsStarter:  row.IsStarter,
		}
		if row.RosterID == homeRosterID {
			if row.IsStarter {
				data.Home.Starters = append(data.Home.Starters, player)
			} else {
				data.Home.Bench = append(data.Home.Bench, player)
			}
		} else if awayRosterID > 0 && row.RosterID == awayRosterID {
			if row.IsStarter {
				data.Away.Starters = append(data.Away.Starters, player)
			} else {
				data.Away.Bench = append(data.Away.Bench, player)
			}
		}
	}

	sortLineupPlayers(data.Home.Starters)
	sortLineupPlayers(data.Home.Bench)
	sortLineupPlayers(data.Away.Starters)
	sortLineupPlayers(data.Away.Bench)

	if len(data.Home.Starters) == 0 && len(data.Home.Bench) == 0 && len(data.Away.Starters) == 0 && len(data.Away.Bench) == 0 {
		data.Message = "Weekly lineups were not archived for this Sleeper week."
	}

	return data, nil
}

func sleeperRosterPlayerName(row sleeperdb.ListRosterEntriesByLeagueAndWeekRow) string {
	firstName := strings.TrimSpace(row.FirstName.String)
	lastName := strings.TrimSpace(row.LastName.String)
	if firstName != "" || lastName != "" {
		return strings.TrimSpace(strings.Join([]string{firstName, lastName}, " "))
	}
	return strings.TrimSpace(row.PlayerName)
}

func sortLineupPlayers(players []matchupsview.LineupPlayer) {
	sort.Slice(players, func(i, j int) bool {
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
	if player.IsStarter && (slot == "FLEX" || slot == "W/R/T" || slot == "WR/RB/TE" || slot == "SUPER_FLEX" || slot == "REC_FLEX") {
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
	switch league.Provider {
	case archive.ProviderESPN:
		espnBrackets := matchupsview.PlayoffBracketsData{
			Available: false,
			Message:   "Playoff brackets are only archived for Sleeper seasons (2022+).",
		}
		if espnLister == nil {
			return nil, espnBrackets, "", sql.ErrConnDone
		}

		rows, err := espnLister.GetMatchupsByLeagueId(ctx, int32(league.ID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, espnBrackets, "", nil
			}
			return nil, espnBrackets, "", err
		}
		return normalizeESPNMatchups(rows), espnBrackets, "", nil

	case archive.ProviderSleeper:
		if sleeperLister == nil || sleeperTeamLister == nil {
			return nil, matchupsview.PlayoffBracketsData{
				Available: false,
				Message:   "Sleeper archive database is not configured.",
			}, "Sleeper archive database is not configured", nil
		}

		matchups, err := sleeperLister.ListMatchupsByLeague(ctx, league.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, matchupsview.PlayoffBracketsData{
					Available: false,
					Message:   "No playoff bracket has been archived for this Sleeper season yet.",
				}, "", nil
			}
			return nil, matchupsview.PlayoffBracketsData{
				Available: false,
				Message:   "Sleeper playoff bracket data is temporarily unavailable.",
			}, "Sleeper matchup data is temporarily unavailable", nil
		}

		teams, err := sleeperTeamLister.ListTeamsByLeague(ctx, league.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, matchupsview.PlayoffBracketsData{
				Available: false,
				Message:   "Sleeper playoff bracket data is temporarily unavailable.",
			}, "Sleeper team labels are temporarily unavailable", nil
		}

		var brackets []sleeperdb.PlayoffBracketMatchup
		warning := ""
		bracketUnavailableMsg := ""
		if sleeperBracketLister != nil {
			brackets, err = sleeperBracketLister.ListPlayoffBracketMatchupsByLeague(ctx, league.ID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				brackets = nil
				warning = "Sleeper playoff bracket data is temporarily unavailable; championship labels may use final standings"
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
		if league.InProgress {
			for i := range normalized {
				m := &normalized[i]
				m.IsChampionship = false
				if league.CurrentWeek > 0 && m.Week == league.CurrentWeek {
					m.IsInProgress = true
					m.HomeWinner = false
					m.AwayWinner = false
				}
			}
		}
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

		return normalized, bracketData, warning, nil
	default:
		return nil, matchupsview.PlayoffBracketsData{}, "", fmt.Errorf("unsupported league provider %q", league.Provider)
	}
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

	playoffMatchupByPair := make(map[string]matchupsview.MatchupRow)
	for _, m := range matchups {
		if !m.IsPlayoff || !m.HomePresent || !m.AwayPresent {
			continue
		}
		key := rosterPairKey(m.HomeRosterID, m.AwayRosterID)
		if existing, ok := playoffMatchupByPair[key]; !ok || m.Week >= existing.Week {
			playoffMatchupByPair[key] = m
		}
	}

	var winnersRaw, consolationRaw []sleeperdb.PlayoffBracketMatchup
	for _, b := range brackets {
		if isSleeperWinnersBracket(b.BracketType) {
			winnersRaw = append(winnersRaw, b)
		} else {
			consolationRaw = append(consolationRaw, b)
		}
	}

	isToiletBowl := detectToiletBowl(consolationRaw, playoffMatchupByPair)
	winners := groupBracketRounds(winnersRaw, true, false, teamsByRosterID, playoffMatchupByPair)
	consolation := groupBracketRounds(consolationRaw, false, isToiletBowl, teamsByRosterID, playoffMatchupByPair)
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

func detectToiletBowl(rows []sleeperdb.PlayoffBracketMatchup, playoffMatchupByPair map[string]matchupsview.MatchupRow) bool {
	lowerScoreAdvances := 0
	higherScoreAdvances := 0
	for _, b := range rows {
		if !b.Slot1RosterID.Valid || !b.Slot2RosterID.Valid || !b.WinnerRosterID.Valid {
			continue
		}
		m, ok := playoffMatchupByPair[rosterPairKey(b.Slot1RosterID.Int32, b.Slot2RosterID.Int32)]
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
	return lowerScoreAdvances > higherScoreAdvances
}

func groupBracketRounds(
	rows []sleeperdb.PlayoffBracketMatchup,
	isWinners bool,
	isToiletBowl bool,
	teamsByRosterID map[int32]sleeperdb.Team,
	playoffMatchupByPair map[string]matchupsview.MatchupRow,
) []matchupsview.BracketRound {
	if len(rows) == 0 {
		return nil
	}

	byRound := make(map[int32][]matchupsview.BracketMatchupCard)
	var maxRound int32
	for _, b := range rows {
		if b.RoundNum > maxRound {
			maxRound = b.RoundNum
		}
		slot1Name, slot1Owner := bracketSlotLabel(b.Slot1RosterID, b.Slot1SourceMatchupID, b.Slot1SourceResult, teamsByRosterID)
		slot2Name, slot2Owner := bracketSlotLabel(b.Slot2RosterID, b.Slot2SourceMatchupID, b.Slot2SourceResult, teamsByRosterID)
		card := matchupsview.BracketMatchupCard{
			MatchupID:      b.MatchupID,
			Placement:      b.Placement.Int32,
			PlacementLabel: bracketPlacementLabel(isWinners, isToiletBowl, b.Placement),
			IsChampionship: isWinners && b.Placement.Valid && b.Placement.Int32 == 1,
			Slot1TeamName:  slot1Name,
			Slot1Owner:     slot1Owner,
			Slot2TeamName:  slot2Name,
			Slot2Owner:     slot2Owner,
		}
		if b.WinnerRosterID.Valid {
			card.Slot1Winner = b.Slot1RosterID.Valid && b.Slot1RosterID.Int32 == b.WinnerRosterID.Int32
			card.Slot2Winner = b.Slot2RosterID.Valid && b.Slot2RosterID.Int32 == b.WinnerRosterID.Int32
		}
		if b.Slot1RosterID.Valid && b.Slot2RosterID.Valid {
			key := rosterPairKey(b.Slot1RosterID.Int32, b.Slot2RosterID.Int32)
			if m, ok := playoffMatchupByPair[key]; ok {
				card.Week = m.Week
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
		rounds = append(rounds, matchupsview.BracketRound{
			RoundNum: rn,
			Label:    bracketRoundLabel(isWinners, rn, maxRound),
			Matchups: cards,
		})
	}
	return rounds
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

func bracketRoundLabel(isWinners bool, roundNum, maxRound int32) string {
	if isWinners {
		if roundNum == maxRound {
			return "Finals"
		}
		if maxRound >= 2 && roundNum == maxRound-1 {
			return "Semifinals"
		}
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
		homeWinner := homePresent && awayPresent && row.HomeScore > row.AwayScore
		awayWinner := homePresent && awayPresent && row.AwayScore > row.HomeScore
		isChampionship := i == championshipIndex
		if isChampionship {
			homeWinner = row.HomeFinalStanding == 1
			awayWinner = row.AwayFinalStanding == 1
		}

		matchups = append(matchups, matchupsview.MatchupRow{
			Week:           row.Week,
			HomeTeamName:   fallback(row.HomeTeamName, "BYE"),
			HomeOwner:      strings.TrimSpace(row.HomeTeamOwners),
			HomeScore:      formatFloatScore(row.HomeScore),
			HomePresent:    homePresent,
			HomeWinner:     homeWinner,
			AwayTeamName:   fallback(row.AwayTeamName, "BYE"),
			AwayOwner:      strings.TrimSpace(row.AwayTeamOwners),
			AwayScore:      formatFloatScore(row.AwayScore),
			AwayPresent:    awayPresent,
			AwayWinner:     awayWinner,
			IsPlayoff:      row.IsPlayoff,
			IsChampionship: isChampionship,
			MatchupType:    row.MatchupType,
			TypeLabel:      matchupTypeLabel(row.IsPlayoff, isChampionship, row.MatchupType, row.Week, lastWeek, homePresent && awayPresent),
		})
	}

	return matchups
}

func normalizeSleeperMatchups(rows []sleeperdb.Matchup, teams []sleeperdb.Team, brackets []sleeperdb.PlayoffBracketMatchup) []matchupsview.MatchupRow {
	teamsByRosterID := make(map[int32]sleeperdb.Team, len(teams))
	for _, team := range teams {
		teamsByRosterID[team.RosterID] = team
	}

	championship := resolveSleeperChampionship(brackets, teams)
	bracketClass := classifySleeperBracketMatchupType(brackets)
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
			MatchupType:  bracketClass.matchupTypeFor(home.RosterID, away.RosterID, awayPresent, home.IsPlayoff, home.MatchupType),
		})
	}

	matchups = filterSleeperInactiveWeeks(matchups)
	finalizeSleeperMatchupLabels(matchups, championship)

	sort.Slice(matchups, func(i, j int) bool {
		if matchups[i].Week != matchups[j].Week {
			return matchups[i].Week < matchups[j].Week
		}
		return matchups[i].HomeTeamName < matchups[j].HomeTeamName
	})

	return matchups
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

func finalizeSleeperMatchupLabels(matchups []matchupsview.MatchupRow, championship sleeperChampionshipResolution) {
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
		matchup.TypeLabel = matchupTypeLabel(matchup.IsPlayoff, isChampionship, matchup.MatchupType, matchup.Week, lastWeek, matchup.HomePresent && matchup.AwayPresent)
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

type sleeperBracketClassification struct {
	hasBrackets    bool
	winnersPairs   map[string]bool
	losersPairs    map[string]bool
	winnersRosters map[int32]bool
	losersRosters  map[int32]bool
}

func classifySleeperBracketMatchupType(brackets []sleeperdb.PlayoffBracketMatchup) sleeperBracketClassification {
	c := sleeperBracketClassification{
		hasBrackets:    len(brackets) > 0,
		winnersPairs:   make(map[string]bool),
		losersPairs:    make(map[string]bool),
		winnersRosters: make(map[int32]bool),
		losersRosters:  make(map[int32]bool),
	}
	for _, b := range brackets {
		pairs := c.losersPairs
		rosters := c.losersRosters
		if isSleeperWinnersBracket(b.BracketType) {
			pairs = c.winnersPairs
			rosters = c.winnersRosters
		}
		if b.Slot1RosterID.Valid && b.Slot2RosterID.Valid {
			pairs[rosterPairKey(b.Slot1RosterID.Int32, b.Slot2RosterID.Int32)] = true
		}
		if b.WinnerRosterID.Valid && b.LoserRosterID.Valid {
			pairs[rosterPairKey(b.WinnerRosterID.Int32, b.LoserRosterID.Int32)] = true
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
	if isPlayoff && matchupType == "WINNERS_BRACKET" {
		round := playoffRound(int(currentWeek), int(lastWeek))
		if round == 0 {
			return "Placement Game"
		}
		return fmt.Sprintf("Playoffs Round %d", round)
	}
	if isPlayoff && matchupType == "LOSERS_BRACKET" {
		return "Losers Bracket"
	}
	if isPlayoff {
		return fallback(matchupType, "Playoffs")
	}
	return "Regular Season"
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
