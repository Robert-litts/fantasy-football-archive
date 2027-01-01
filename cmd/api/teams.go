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
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	teamsview "github.com/Robert-litts/fantasy-football-archive/internal/teamsview"
	"github.com/Robert-litts/fantasy-football-archive/templates"
)

type teamsArchiveLister interface {
	ListCanonicalLeagueSummaries(context.Context) (archive.LeagueList, error)
}

type teamsESPNLister interface {
	GetTeamsByLeagueYear(context.Context, int32) ([]db.GetTeamsByLeagueYearRow, error)
}

type teamsSleeperLister interface {
	ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error)
}

type teamRosterESPNLister interface {
	GetRosterByTeamId(context.Context, int32) ([]db.GetRosterByTeamIdRow, error)
}

type teamRosterSleeperLister interface {
	ListRosterEntriesByLeagueWeekAndRoster(context.Context, sleeperdb.ListRosterEntriesByLeagueWeekAndRosterParams) ([]sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow, error)
}

var (
	errInvalidTeamsQuery  = errors.New("invalid query parameters")
	errTeamRosterNotFound = errors.New("team roster not found")
)

type teamByIDGetter interface {
	GetTeamById(context.Context, int32) (db.GetTeamByIdRow, error)
}

func (app *application) teamByIDStore() teamByIDGetter {
	if app.teamByID != nil {
		return app.teamByID
	}
	if app.queries != nil {
		return app.queries
	}
	return nil
}

func (app *application) showTeamHandler(w http.ResponseWriter, r *http.Request) {
	leagueID, err := app.readIDParam(r)
	if err != nil {
		app.notFoundResponse(w, r)
		return
	}

	teamID, err := app.readTeamIDParam(r)
	if err != nil {
		app.notFoundResponse(w, r)
		return
	}

	store := app.teamByIDStore()
	if store == nil {
		app.serverErrorResponse(w, r, sql.ErrConnDone)
		return
	}

	if app.logger != nil {
		app.logger.Info("attempting to fetch team", "league_id", leagueID, "team_id", teamID)
	}

	team, err := store.GetTeamById(r.Context(), int32(teamID))
	if err != nil {
		if app.logger != nil {
			app.logger.Error("database error", "error", err)
		}
		if errors.Is(err, sql.ErrNoRows) {
			app.notFoundResponse(w, r)
			return
		}
		app.serverErrorResponse(w, r, err)
		return
	}

	if int64(team.LeagueID) != leagueID {
		app.notFoundResponse(w, r)
		return
	}

	if err := app.writeJSON(w, http.StatusOK, envelope{"team": team}, nil); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) apiListLeagueTeamsHandler(w http.ResponseWriter, r *http.Request) {
	id, err := app.readIDParam(r)
	if err != nil {
		app.notFoundResponse(w, r)
		return
	}

	teams, err := app.queries.GetTeamsByLeagueYear(r.Context(), int32(id))
	if err != nil {
		app.logger.Error("database error", "error", err)
		if err == sql.ErrNoRows {
			app.notFoundResponse(w, r)
			return
		}
		app.serverErrorResponse(w, r, err)
		return
	}

	if err := app.writeJSON(w, http.StatusOK, envelope{"teams": teams}, nil); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) teamDisplayHandler(w http.ResponseWriter, r *http.Request) {
	page, err := app.teamsPageData(r)
	if err != nil {
		app.handleTeamsPageError(w, r, err)
		return
	}

	app.renderAppPage(w, r, "/app/teams", templates.Teams(page))
}

func (app *application) appTeamsTableFragmentHandler(w http.ResponseWriter, r *http.Request) {
	page, err := app.teamsPageData(r)
	if err != nil {
		app.handleTeamsPageError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if page.SelectedLeagueKey != "" {
		w.Header().Set("HX-Push-Url", "/app/teams?id="+url.QueryEscape(page.SelectedLeagueKey))
	}
	if err := templates.TeamsTable(page).Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) appTeamRosterFragmentHandler(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	leagueKey := strings.TrimSpace(qs.Get("id"))
	teamRaw := strings.TrimSpace(qs.Get("team"))
	teamID, err := strconv.ParseInt(teamRaw, 10, 64)
	if leagueKey == "" || err != nil || teamID < 1 {
		app.badRequestResponse(w, r, errInvalidTeamsQuery)
		return
	}

	var espnRoster teamRosterESPNLister
	if app.queries != nil {
		espnRoster = app.queries
	}
	var sleeperRoster teamRosterSleeperLister
	var sleeperPos draftsSleeperPositionLister
	if app.sleeperQueries != nil {
		sleeperRoster = app.sleeperQueries
		sleeperPos = app.sleeperQueries
	}

	data, err := buildTeamRosterData(r.Context(), app.archive, app.queries, app.sleeperQueries, espnRoster, sleeperRoster, sleeperPos, leagueKey, teamID)
	if err != nil {
		app.handleTeamsPageError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := templates.TeamRosterPanel(data).Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func (app *application) teamsPageData(r *http.Request) (teamsview.PageData, error) {
	qs := r.URL.Query()
	selectedLeagueKey := strings.TrimSpace(qs.Get("id"))
	if selectedLeagueKey != "" {
		if _, _, err := parseArchiveLeagueSelectionKey(selectedLeagueKey); err != nil {
			return teamsview.PageData{}, errInvalidTeamsQuery
		}
	}

	return buildTeamsPageData(r.Context(), app.archive, app.queries, app.sleeperQueries, selectedLeagueKey)
}

func parseArchiveLeagueSelectionKey(value string) (archive.Provider, int64, error) {
	parts := strings.SplitN(strings.TrimSpace(value), ":", 2)
	if len(parts) != 2 {
		return "", 0, errors.New("invalid league selection key")
	}

	provider := archive.Provider(strings.TrimSpace(parts[0]))
	switch provider {
	case archive.ProviderESPN, archive.ProviderSleeper:
	default:
		return "", 0, errors.New("invalid league provider")
	}

	id, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil || id < 1 {
		return "", 0, errors.New("invalid league id")
	}

	return provider, id, nil
}

func archiveLeagueSelectionKey(league archive.LeagueSummary) string {
	return fmt.Sprintf("%s:%d", league.Provider, league.ID)
}

func findLeagueSummaryByKey(leagues []archive.LeagueSummary, selectionKey string) (archive.LeagueSummary, bool) {
	for _, league := range leagues {
		if archiveLeagueSelectionKey(league) == selectionKey {
			return league, true
		}
	}
	return archive.LeagueSummary{}, false
}

func (app *application) handleTeamsPageError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errInvalidTeamsQuery) {
		app.badRequestResponse(w, r, err)
		return
	}
	if errors.Is(err, errTeamRosterNotFound) {
		app.notFoundResponse(w, r)
		return
	}
	if errors.Is(err, sql.ErrConnDone) {
		app.serverErrorResponse(w, r, err)
		return
	}
	app.serverErrorResponse(w, r, err)
}

func buildTeamsPageData(
	ctx context.Context,
	archiveLister teamsArchiveLister,
	espnLister teamsESPNLister,
	sleeperLister teamsSleeperLister,
	selectedLeagueKey string,
) (teamsview.PageData, error) {
	page := teamsview.PageData{}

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

	teams, sleeperMessage, err := loadTeamsForLeague(ctx, selected, espnLister, sleeperLister)
	if sleeperMessage != "" {
		page.SleeperMessage = sleeperMessage
	}
	if err != nil {
		return page, err
	}

	page.Teams = teams
	return page, nil
}

func loadTeamsForLeague(
	ctx context.Context,
	league archive.LeagueSummary,
	espnLister teamsESPNLister,
	sleeperLister teamsSleeperLister,
) ([]teamsview.TeamRow, string, error) {
	switch league.Provider {
	case archive.ProviderESPN:
		if espnLister == nil {
			return nil, "", sql.ErrConnDone
		}

		rows, err := espnLister.GetTeamsByLeagueYear(ctx, int32(league.ID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, "", nil
			}
			return nil, "", err
		}

		teams := make([]teamsview.TeamRow, 0, len(rows))
		leagueKey := archiveLeagueSelectionKey(league)
		for _, row := range rows {
			team := normalizeESPNTeamRow(row)
			team.LeagueKey = leagueKey
			team.TeamID = int64(row.ID)
			team.CanInspectRoster = row.ID > 0
			teams = append(teams, team)
		}
		return teams, "", nil

	case archive.ProviderSleeper:
		if sleeperLister == nil {
			return nil, "Sleeper archive database is not configured", nil
		}

		rows, err := sleeperLister.ListTeamsByLeague(ctx, league.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, "", nil
			}
			return nil, "Sleeper team data is temporarily unavailable", nil
		}

		teams := make([]teamsview.TeamRow, 0, len(rows))
		leagueKey := archiveLeagueSelectionKey(league)
		for _, row := range rows {
			team := normalizeSleeperTeamRow(row, league.InProgress)
			team.LeagueKey = leagueKey
			team.TeamID = int64(row.RosterID)
			team.CanInspectRoster = row.RosterID > 0
			teams = append(teams, team)
		}
		if league.InProgress {
			sort.SliceStable(teams, func(i, j int) bool {
				li, lj := teams[i].Standing, teams[j].Standing
				if li <= 0 {
					li = 1 << 30
				}
				if lj <= 0 {
					lj = 1 << 30
				}
				if li != lj {
					return li < lj
				}
				return teams[i].TeamID < teams[j].TeamID
			})
		}
		return teams, "", nil
	default:
		return nil, "", fmt.Errorf("unsupported league provider %q", league.Provider)
	}
}

func normalizeESPNTeamRow(row db.GetTeamsByLeagueYearRow) teamsview.TeamRow {
	return teamsview.TeamRow{
		OwnerLabel:    strings.TrimSpace(row.Owners),
		TeamLabel:     formatESPNTeamLabel(row.TeamAbbrv, row.TeamName),
		Wins:          row.Wins,
		Losses:        row.Losses,
		Ties:          row.Ties,
		FinalStanding: row.FinalStanding,
		PointsFor:     strconv.Itoa(int(row.PointsFor)),
		PointsAgainst: strconv.Itoa(int(row.PointsAgainst)),
	}
}

func normalizeSleeperTeamRow(row sleeperdb.Team, inProgress bool) teamsview.TeamRow {
	finalStanding := row.FinalStanding
	if inProgress {
		finalStanding = 0
	}
	return teamsview.TeamRow{
		OwnerLabel:    sleeperTeamOwnerLabel(row),
		TeamLabel:     sleeperTeamLabel(row),
		Wins:          row.Wins,
		Losses:        row.Losses,
		Ties:          row.Ties,
		Standing:      row.Standing,
		FinalStanding: finalStanding,
		InProgress:    inProgress,
		PointsFor:     row.PointsFor,
		PointsAgainst: row.PointsAgainst,
	}
}

func formatESPNTeamLabel(teamAbbrv, teamName string) string {
	teamAbbrv = strings.TrimSpace(teamAbbrv)
	teamName = strings.TrimSpace(teamName)

	switch {
	case teamName != "" && teamAbbrv != "":
		return fmt.Sprintf("%s (%s)", teamName, teamAbbrv)
	case teamName != "":
		return teamName
	default:
		return teamAbbrv
	}
}

func sleeperTeamOwnerLabel(team sleeperdb.Team) string {
	if name := strings.TrimSpace(team.DisplayName.String); name != "" {
		return name
	}
	if name := strings.TrimSpace(team.Username.String); name != "" {
		return name
	}
	return strings.TrimSpace(team.OwnerID)
}

func sleeperTeamLabel(team sleeperdb.Team) string {
	if name := strings.TrimSpace(team.TeamName); name != "" {
		return name
	}
	return fmt.Sprintf("Roster %d", team.RosterID)
}

func buildTeamRosterData(
	ctx context.Context,
	archiveLister teamsArchiveLister,
	espnTeams teamsESPNLister,
	sleeperTeams teamsSleeperLister,
	espnRoster teamRosterESPNLister,
	sleeperRoster teamRosterSleeperLister,
	sleeperPos draftsSleeperPositionLister,
	leagueKey string,
	teamID int64,
) (teamsview.TeamRosterData, error) {
	if teamID < 1 {
		return teamsview.TeamRosterData{}, errInvalidTeamsQuery
	}
	provider, parsedLeagueID, err := parseArchiveLeagueSelectionKey(leagueKey)
	if err != nil {
		return teamsview.TeamRosterData{}, errInvalidTeamsQuery
	}
	if archiveLister == nil {
		return teamsview.TeamRosterData{}, sql.ErrConnDone
	}

	leagueList, err := archiveLister.ListCanonicalLeagueSummaries(ctx)
	if err != nil {
		return teamsview.TeamRosterData{}, err
	}
	normalizedKey := fmt.Sprintf("%s:%d", provider, parsedLeagueID)
	league, ok := findLeagueSummaryByKey(leagueList.Leagues, normalizedKey)
	if !ok {
		return teamsview.TeamRosterData{}, errTeamRosterNotFound
	}

	data := teamsview.TeamRosterData{
		LeagueKey:  normalizedKey,
		LeagueName: league.Name,
		Season:     league.Season,
		Provider:   league.Provider,
	}

	switch league.Provider {
	case archive.ProviderESPN:
		if espnTeams == nil || espnRoster == nil {
			return teamsview.TeamRosterData{}, sql.ErrConnDone
		}
		teams, err := espnTeams.GetTeamsByLeagueYear(ctx, int32(league.ID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return teamsview.TeamRosterData{}, errTeamRosterNotFound
			}
			return teamsview.TeamRosterData{}, err
		}
		var matched *db.GetTeamsByLeagueYearRow
		for i := range teams {
			if int64(teams[i].ID) == teamID {
				matched = &teams[i]
				break
			}
		}
		if matched == nil {
			return teamsview.TeamRosterData{}, errTeamRosterNotFound
		}
		data.TeamName = formatESPNTeamLabel(matched.TeamAbbrv, matched.TeamName)
		data.OwnerLabel = strings.TrimSpace(matched.Owners)

		rows, err := espnRoster.GetRosterByTeamId(ctx, matched.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return teamsview.TeamRosterData{}, err
		}
		if len(rows) == 0 {
			data.Message = "No end-of-season roster archived for this team."
			return data, nil
		}

		players := normalizeESPNRosterRows(ctx, rows, sleeperPos)
		data.Starters, data.Bench, data.IR = bucketRosterPlayers(players, true)
		return data, nil

	case archive.ProviderSleeper:
		if sleeperTeams == nil || sleeperRoster == nil {
			data.Message = "Sleeper archive database is not configured."
			return data, nil
		}
		teams, err := sleeperTeams.ListTeamsByLeague(ctx, league.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return teamsview.TeamRosterData{}, errTeamRosterNotFound
			}
			data.Message = "Sleeper roster data is temporarily unavailable."
			return data, nil
		}
		var matched *sleeperdb.Team
		for i := range teams {
			if int64(teams[i].RosterID) == teamID {
				matched = &teams[i]
				break
			}
		}
		if matched == nil {
			return teamsview.TeamRosterData{}, errTeamRosterNotFound
		}
		data.TeamName = sleeperTeamLabel(*matched)
		data.OwnerLabel = sleeperTeamOwnerLabel(*matched)

		rows, err := sleeperRoster.ListRosterEntriesByLeagueWeekAndRoster(ctx, sleeperdb.ListRosterEntriesByLeagueWeekAndRosterParams{
			LeagueID: league.ID,
			Week:     0,
			RosterID: matched.RosterID,
		})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			data.Message = "Sleeper roster data is temporarily unavailable."
			return data, nil
		}
		if len(rows) == 0 {
			data.Message = "No end-of-season roster archived for this team."
			return data, nil
		}

		players := normalizeSleeperSeasonRosterRows(rows)
		data.Starters, data.Bench, data.IR = bucketRosterPlayers(players, false)
		return data, nil

	default:
		return teamsview.TeamRosterData{}, errTeamRosterNotFound
	}
}

func normalizeESPNRosterRows(ctx context.Context, rows []db.GetRosterByTeamIdRow, sleeperPos draftsSleeperPositionLister) []teamsview.RosterPlayer {
	missingIDs := make([]string, 0)
	seen := make(map[string]bool)
	for _, row := range rows {
		if strings.TrimSpace(row.PlayerPosition.String) == "" && row.PlayerEspnID > 0 {
			id := strconv.Itoa(int(row.PlayerEspnID))
			if !seen[id] {
				seen[id] = true
				missingIDs = append(missingIDs, id)
			}
		}
	}

	posMap := map[string]string{}
	if len(missingIDs) > 0 {
		posMap = loadSleeperPlayerPositions(ctx, sleeperPos, missingIDs)
	}

	players := make([]teamsview.RosterPlayer, 0, len(rows))
	for _, row := range rows {
		name := strings.TrimSpace(row.PlayerName)
		slot := strings.ToUpper(strings.TrimSpace(row.RosterSlot.String))
		espnID := ""
		if row.PlayerEspnID > 0 {
			espnID = strconv.Itoa(int(row.PlayerEspnID))
		}

		position := normalizeDraftPosition(row.PlayerPosition.String)
		if position == "" && espnID != "" {
			position = posMap[espnID]
		}
		if position == "" {
			position = inferSinglePositionFromSlot(slot)
		}
		if position == "" && strings.HasSuffix(strings.ToUpper(name), " D/ST") {
			position = "D/ST"
		}

		isIR := slot == "IR"
		isBench := slot == "BE" || slot == "BENCH"
		players = append(players, teamsview.RosterPlayer{
			Name:      name,
			Position:  position,
			Slot:      slot,
			ESPNID:    espnID,
			IsStarter: !isIR && !isBench,
			IsIR:      isIR,
		})
	}
	return players
}

func normalizeSleeperSeasonRosterRows(rows []sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow) []teamsview.RosterPlayer {
	players := make([]teamsview.RosterPlayer, 0, len(rows))
	for _, row := range rows {
		name := sleeperSeasonRosterPlayerName(row)
		slot := strings.ToUpper(strings.TrimSpace(row.RosterSlot))
		isIR := !row.IsStarter && slot == "IR"

		espnID := ""
		if row.EspnID.Valid {
			trimmed := strings.TrimSpace(row.EspnID.String)
			if parsed, err := strconv.ParseInt(trimmed, 10, 64); err == nil && parsed > 0 {
				espnID = trimmed
			}
		}

		players = append(players, teamsview.RosterPlayer{
			Name:      name,
			Position:  normalizeDraftPosition(row.Position.String),
			Slot:      slot,
			NFLTeam:   strings.ToUpper(strings.TrimSpace(row.NflTeam.String)),
			ESPNID:    espnID,
			IsStarter: row.IsStarter,
			IsIR:      isIR,
		})
	}
	return players
}

func sleeperSeasonRosterPlayerName(row sleeperdb.ListRosterEntriesByLeagueWeekAndRosterRow) string {
	first := strings.TrimSpace(row.FirstName.String)
	last := strings.TrimSpace(row.LastName.String)
	if first != "" || last != "" {
		return strings.TrimSpace(strings.Join([]string{first, last}, " "))
	}
	return strings.TrimSpace(row.PlayerName)
}

func inferSinglePositionFromSlot(slot string) string {
	switch normalizeDraftPosition(slot) {
	case "QB", "RB", "WR", "TE", "K", "D/ST":
		return normalizeDraftPosition(slot)
	default:
		return ""
	}
}

func bucketRosterPlayers(players []teamsview.RosterPlayer, sortStartersBySlot bool) (starters, bench, ir []teamsview.RosterPlayer) {
	for _, p := range players {
		switch {
		case p.IsStarter:
			starters = append(starters, p)
		case p.IsIR:
			ir = append(ir, p)
		default:
			bench = append(bench, p)
		}
	}

	sort.SliceStable(starters, func(i, j int) bool {
		if sortStartersBySlot {
			ri, rj := rosterSlotSortRank(starters[i].Slot), rosterSlotSortRank(starters[j].Slot)
			if ri != rj {
				return ri < rj
			}
		} else {
			ri, rj := rosterPositionSortRank(starters[i].Position), rosterPositionSortRank(starters[j].Position)
			if ri != rj {
				return ri < rj
			}
		}
		return starters[i].Name < starters[j].Name
	})

	sortByPos := func(list []teamsview.RosterPlayer) {
		sort.SliceStable(list, func(i, j int) bool {
			ri, rj := rosterPositionSortRank(list[i].Position), rosterPositionSortRank(list[j].Position)
			if ri != rj {
				return ri < rj
			}
			return list[i].Name < list[j].Name
		})
	}
	sortByPos(bench)
	sortByPos(ir)
	return starters, bench, ir
}

func rosterSlotSortRank(slot string) int {
	switch strings.ToUpper(strings.TrimSpace(slot)) {
	case "QB":
		return 1
	case "RB":
		return 2
	case "WR":
		return 3
	case "TE":
		return 4
	case "RB/WR/TE", "FLEX":
		return 5
	case "OP", "SUPERFLEX":
		return 6
	case "D/ST", "DEF", "DST":
		return 7
	case "K":
		return 8
	default:
		return 9
	}
}

func rosterPositionSortRank(pos string) int {
	switch strings.ToUpper(strings.TrimSpace(pos)) {
	case "QB":
		return 1
	case "RB":
		return 2
	case "WR":
		return 3
	case "TE":
		return 4
	case "K":
		return 5
	case "D/ST", "DEF", "DST":
		return 6
	default:
		return 7
	}
}
