package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/db"
	"github.com/Robert-litts/fantasy-football-archive/internal/playersview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/Robert-litts/fantasy-football-archive/templates"
)

const playersCacheLoadTimeout = 30 * time.Second

type playersArchiveLister interface {
	ListCanonicalLeagueSummaries(context.Context) (archive.LeagueList, error)
}

type playersESPNStore interface {
	ListAllDraftHistory(context.Context) ([]db.ListAllDraftHistoryRow, error)
	ListAllRosterHistory(context.Context) ([]db.ListAllRosterHistoryRow, error)
}

type playersSleeperStore interface {
	ListDraftHistoryByLeague(context.Context, int64) ([]sleeperdb.ListDraftHistoryByLeagueRow, error)
	ListRosterEntriesByLeagueAndWeek(context.Context, sleeperdb.ListRosterEntriesByLeagueAndWeekParams) ([]sleeperdb.ListRosterEntriesByLeagueAndWeekRow, error)
	ListTeamsByLeague(context.Context, int64) ([]sleeperdb.Team, error)
	ListPlayerPositionsByESPNIDs(context.Context, []string) ([]sleeperdb.PlayerPositionByESPNID, error)
}

type playersCacheFlight struct {
	done chan struct{}
	data playersview.Index
	err  error
}

type playersIndexCache struct {
	ttl      time.Duration
	now      func() time.Time
	mu       sync.Mutex
	hasEntry bool
	entry    playersview.Index
	expires  time.Time
	inflight *playersCacheFlight
}

func newPlayersIndexCache(ttl time.Duration) *playersIndexCache {
	if ttl <= 0 {
		return nil
	}
	return &playersIndexCache{
		ttl: ttl,
		now: time.Now,
	}
}

func (c *playersIndexCache) GetOrLoad(ctx context.Context, load func(context.Context) (playersview.Index, error)) (playersview.Index, error) {
	if c == nil || c.ttl <= 0 {
		return load(ctx)
	}

	c.mu.Lock()
	if c.hasEntry && c.now().Before(c.expires) {
		entry := c.entry
		c.mu.Unlock()
		return entry, nil
	}
	if c.inflight != nil {
		flight := c.inflight
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return playersview.Index{}, ctx.Err()
		case <-flight.done:
			return flight.data, flight.err
		}
	}

	flight := &playersCacheFlight{done: make(chan struct{})}
	c.inflight = flight
	c.mu.Unlock()

	go func() {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), playersCacheLoadTimeout)
		defer cancel()

		data, err := load(loadCtx)
		flight.data = data
		flight.err = err

		c.mu.Lock()
		if err == nil && len(data.Warnings) == 0 {
			c.entry = data
			c.hasEntry = true
			c.expires = c.now().Add(c.ttl)
		}
		if c.inflight == flight {
			c.inflight = nil
		}
		c.mu.Unlock()
		close(flight.done)
	}()

	select {
	case <-ctx.Done():
		return playersview.Index{}, ctx.Err()
	case <-flight.done:
		return flight.data, flight.err
	}
}

func (c *playersIndexCache) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.hasEntry = false
	c.entry = playersview.Index{}
	c.expires = time.Time{}
	c.mu.Unlock()
}

func (app *application) loadPlayersIndex(ctx context.Context) (playersview.Index, error) {
	load := func(loadCtx context.Context) (playersview.Index, error) {
		var espn playersESPNStore
		if app.queries != nil {
			espn = app.queries
		}
		var sleeper playersSleeperStore
		if app.sleeperQueries != nil {
			sleeper = app.sleeperQueries
		}
		return buildPlayersIndex(loadCtx, app.archive, espn, sleeper, app.config.ownerAliases)
	}
	if app.playersCache != nil {
		return app.playersCache.GetOrLoad(ctx, load)
	}
	return load(ctx)
}

func playersFilterFromRequest(r *http.Request) playersview.FilterOptions {
	qs := r.URL.Query()
	return playersview.FilterOptions{
		Query:       strings.TrimSpace(qs.Get("q")),
		Position:    strings.TrimSpace(qs.Get("pos")),
		SelectedKey: strings.TrimSpace(qs.Get("player")),
		Limit:       playersview.DefaultSearchLimit,
	}
}

func playersPageURL(opts playersview.FilterOptions) string {
	v := url.Values{}
	if opts.Query != "" {
		v.Set("q", opts.Query)
	}
	if pos := playersview.NormalizePosition(opts.Position); pos != "" && pos != "ALL" {
		v.Set("pos", pos)
	}
	if opts.SelectedKey != "" {
		v.Set("player", opts.SelectedKey)
	}
	if encoded := v.Encode(); encoded != "" {
		return "/app/players?" + encoded
	}
	return "/app/players"
}

func (app *application) playersPageHandler(w http.ResponseWriter, r *http.Request) {
	idx, err := app.loadPlayersIndex(r.Context())
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}
	for _, warning := range idx.Warnings {
		app.logger.Warn("players index warning", "warning", warning)
	}

	page := idx.Search(playersFilterFromRequest(r))
	app.renderAppPage(w, r, "/app/players", templates.Players(page))
}

func (app *application) appPlayersResultsFragmentHandler(w http.ResponseWriter, r *http.Request) {
	idx, err := app.loadPlayersIndex(r.Context())
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}
	for _, warning := range idx.Warnings {
		app.logger.Warn("players index warning", "warning", warning)
	}

	opts := playersFilterFromRequest(r)
	page := idx.Search(opts)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.URL.Query().Get("push") == "1" {
		w.Header().Set("HX-Push-Url", playersPageURL(opts))
	} else {
		w.Header().Set("HX-Replace-Url", playersPageURL(opts))
	}
	if err := templates.PlayersResults(page).Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func buildPlayersIndex(
	ctx context.Context,
	archiveLister playersArchiveLister,
	espn playersESPNStore,
	sleeper playersSleeperStore,
	ownerAliases map[string]string,
) (playersview.Index, error) {
	if archiveLister == nil {
		return playersview.Index{}, sql.ErrConnDone
	}

	leagueList, err := archiveLister.ListCanonicalLeagueSummaries(ctx)
	if err != nil {
		return playersview.Index{}, err
	}

	canonicalKeys := make(map[string]bool, len(leagueList.Leagues))
	espnSeasons := make(map[int64]int32)
	sleeperLeagues := make([]archive.LeagueSummary, 0)
	seasonsCovered := make([]int32, 0, len(leagueList.Leagues))
	for _, league := range leagueList.Leagues {
		canonicalKeys[archiveLeagueSelectionKey(league)] = true
		seasonsCovered = append(seasonsCovered, league.Season)
		switch league.Provider {
		case archive.ProviderESPN:
			espnSeasons[league.ID] = league.Season
		case archive.ProviderSleeper:
			sleeperLeagues = append(sleeperLeagues, league)
		}
	}

	normalizeOwner := func(raw string) string {
		if strings.Contains(raw, ",") {
			parts := strings.Split(raw, ",")
			out := make([]string, 0, len(parts))
			seen := make(map[string]bool, len(parts))
			for _, part := range parts {
				cleaned := cleanOwnerIdentityValue(part)
				if cleaned == "" {
					continue
				}
				if canonical, ok := ownerAliases[cleaned]; ok {
					cleaned = cleanOwnerIdentityValue(canonical)
				}
				key := strings.ToLower(cleaned)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, cleaned)
			}
			return strings.Join(out, ", ")
		}
		cleaned := cleanOwnerIdentityValue(raw)
		if cleaned == "" {
			return ""
		}
		if canonical, ok := ownerAliases[cleaned]; ok {
			return canonical
		}
		return cleaned
	}

	sleeperTeamOwner := func(ownerID, displayName, username string) string {
		if oid := cleanOwnerIdentityValue(ownerID); oid != "" {
			if canonical, ok := ownerAliases[oid]; ok {
				return canonical
			}
		}
		if dn := cleanOwnerIdentityValue(displayName); dn != "" {
			return normalizeOwner(dn)
		}
		if un := cleanOwnerIdentityValue(username); un != "" {
			return normalizeOwner(un)
		}
		return normalizeOwner(ownerID)
	}

	var warnings []string
	var sleeperMessage = leagueList.SleeperMessage
	sleeperAvailable := leagueList.SleeperAvailable

	draftEntries := make([]playersview.DraftEntry, 0)
	rosterEntries := make([]playersview.RosterEntry, 0)
	espnMissingPosIDs := make([]string, 0)
	seenMissing := make(map[string]bool)

	if espn != nil {
		espnDrafts, err := espn.ListAllDraftHistory(ctx)
		if err != nil && err != sql.ErrNoRows {
			return playersview.Index{}, err
		}
		for _, row := range espnDrafts {
			season := espnSeasons[int64(row.LeagueID)]
			if season == 0 {
				continue
			}
			espnID := ""
			if row.PlayerEspnID > 0 {
				espnID = strconv.Itoa(int(row.PlayerEspnID))
			}
			pos := playersview.NormalizePosition(row.PlayerPosition.String)
			if pos == "" && strings.HasSuffix(strings.ToUpper(strings.TrimSpace(row.PlayerName)), " D/ST") {
				pos = "D/ST"
			}
			if pos == "" && espnID != "" && !seenMissing[espnID] {
				seenMissing[espnID] = true
				espnMissingPosIDs = append(espnMissingPosIDs, espnID)
			}
			draftEntries = append(draftEntries, playersview.DraftEntry{
				Provider:     archive.ProviderESPN,
				LeagueID:     int64(row.LeagueID),
				Season:       season,
				TeamID:       int64(row.TeamID),
				TeamName:     strings.TrimSpace(row.TeamName),
				Owner:        normalizeOwner(row.Owners),
				ESPNID:       espnID,
				PlayerName:   strings.TrimSpace(row.PlayerName),
				Position:     pos,
				OverallPick:  row.OverallPick,
				RoundNum:     row.RoundNum,
				RoundPick:    row.RoundPick,
				KeeperStatus: row.KeeperStatus,
			})
		}

		espnRosters, err := espn.ListAllRosterHistory(ctx)
		if err != nil && err != sql.ErrNoRows {
			return playersview.Index{}, err
		}
		for _, row := range espnRosters {
			season := espnSeasons[int64(row.LeagueID)]
			if season == 0 {
				continue
			}
			espnID := ""
			if row.PlayerEspnID > 0 {
				espnID = strconv.Itoa(int(row.PlayerEspnID))
			}
			slot := strings.ToUpper(strings.TrimSpace(row.RosterSlot.String))
			pos := playersview.NormalizePosition(row.PlayerPosition.String)
			if pos == "" {
				pos = inferSinglePositionFromSlot(slot)
			}
			if pos == "" && strings.HasSuffix(strings.ToUpper(strings.TrimSpace(row.PlayerName)), " D/ST") {
				pos = "D/ST"
			}
			if pos == "" && espnID != "" && !seenMissing[espnID] {
				seenMissing[espnID] = true
				espnMissingPosIDs = append(espnMissingPosIDs, espnID)
			}
			rosterEntries = append(rosterEntries, playersview.RosterEntry{
				Provider:   archive.ProviderESPN,
				LeagueID:   int64(row.LeagueID),
				Season:     season,
				TeamID:     int64(row.TeamID),
				TeamName:   strings.TrimSpace(row.TeamName),
				Owner:      normalizeOwner(row.Owners),
				ESPNID:     espnID,
				PlayerName: strings.TrimSpace(row.PlayerName),
				Position:   pos,
				RosterSlot: slot,
			})
		}
	}

	if sleeper != nil && len(sleeperLeagues) > 0 {
		for _, league := range sleeperLeagues {
			draftRows, err := sleeper.ListDraftHistoryByLeague(ctx, league.ID)
			if err != nil && err != sql.ErrNoRows {
				warnings = append(warnings, "sleeper draft history unavailable for "+archiveLeagueSelectionKey(league)+": "+err.Error())
				sleeperAvailable = false
				sleeperMessage = "Sleeper player history is temporarily unavailable"
				continue
			}
			for _, row := range draftRows {
				name := strings.TrimSpace(strings.Join([]string{strings.TrimSpace(row.FirstName.String), strings.TrimSpace(row.LastName.String)}, " "))
				if name == "" {
					name = strings.TrimSpace(row.PlayerName)
				}
				draftEntries = append(draftEntries, playersview.DraftEntry{
					Provider:     archive.ProviderSleeper,
					LeagueID:     league.ID,
					Season:       league.Season,
					TeamID:       int64(row.RosterID),
					TeamName:     strings.TrimSpace(row.TeamName),
					Owner:        sleeperTeamOwner(row.OwnerID, row.DisplayName.String, row.Username.String),
					ESPNID:       playersview.PositiveESPNID(row.EspnID.String),
					PlayerName:   name,
					Position:     playersview.NormalizePosition(row.Position.String),
					NFLTeam:      strings.ToUpper(strings.TrimSpace(row.NflTeam.String)),
					OverallPick:  row.OverallPick,
					RoundNum:     row.RoundNum,
					RoundPick:    row.RoundPick,
					KeeperStatus: row.KeeperStatus,
				})
			}

			teams, err := sleeper.ListTeamsByLeague(ctx, league.ID)
			if err != nil && err != sql.ErrNoRows {
				warnings = append(warnings, "sleeper teams unavailable for "+archiveLeagueSelectionKey(league)+": "+err.Error())
				sleeperAvailable = false
				sleeperMessage = "Sleeper player history is temporarily unavailable"
				continue
			}
			teamByRoster := make(map[int32]sleeperdb.Team, len(teams))
			for _, tm := range teams {
				teamByRoster[tm.RosterID] = tm
			}

			rosterRows, err := sleeper.ListRosterEntriesByLeagueAndWeek(ctx, sleeperdb.ListRosterEntriesByLeagueAndWeekParams{
				LeagueID: league.ID,
				Week:     0,
			})
			if err != nil && err != sql.ErrNoRows {
				warnings = append(warnings, "sleeper rosters unavailable for "+archiveLeagueSelectionKey(league)+": "+err.Error())
				sleeperAvailable = false
				sleeperMessage = "Sleeper player history is temporarily unavailable"
				continue
			}
			for _, row := range rosterRows {
				tm := teamByRoster[row.RosterID]
				name := sleeperRosterPlayerName(row)
				rosterEntries = append(rosterEntries, playersview.RosterEntry{
					Provider:   archive.ProviderSleeper,
					LeagueID:   league.ID,
					Season:     league.Season,
					TeamID:     int64(row.RosterID),
					TeamName:   sleeperTeamLabel(tm),
					Owner:      sleeperTeamOwner(tm.OwnerID, tm.DisplayName.String, tm.Username.String),
					ESPNID:     playersview.PositiveESPNID(row.EspnID.String),
					PlayerName: name,
					Position:   playersview.NormalizePosition(row.Position.String),
					RosterSlot: strings.ToUpper(strings.TrimSpace(row.RosterSlot)),
				})
			}
		}

		// DB-only position enrichment for ESPN-only players with missing positions.
		if len(espnMissingPosIDs) > 0 {
			posMap := loadSleeperPlayerPositions(ctx, sleeper, espnMissingPosIDs)
			for i := range draftEntries {
				if draftEntries[i].Position == "" && draftEntries[i].ESPNID != "" {
					draftEntries[i].Position = posMap[draftEntries[i].ESPNID]
				}
			}
			for i := range rosterEntries {
				if rosterEntries[i].Position == "" && rosterEntries[i].ESPNID != "" {
					rosterEntries[i].Position = posMap[rosterEntries[i].ESPNID]
				}
			}
		}
	}

	idx := playersview.BuildIndex(playersview.BuildInput{
		Drafts:          draftEntries,
		Rosters:         rosterEntries,
		CanonicalLeague: canonicalKeys,
		SeasonsCovered:  seasonsCovered,
		SleeperAvail:    sleeperAvailable,
		SleeperMessage:  sleeperMessage,
	})
	idx.Warnings = warnings
	return idx, nil
}
