package main

import (
	"fmt"
	"net/http"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/internal/diagnosticsview"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/Robert-litts/fantasy-football-archive/templates"
)

func formatDurationCompact(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}

func (app *application) sleeperReportPageHandler(w http.ResponseWriter, r *http.Request) {
	if app.config.demoMode {
		app.notFoundResponse(w, r)
		return
	}
	reports, ok := app.sleeperReports(w, r)
	if !ok {
		return
	}

	var espnLister ownerIdentitiesESPNLister
	if app.queries != nil {
		espnLister = app.queries
	}
	var sleeperLister ownerIdentitiesSleeperLister
	if app.sleeperQueries != nil {
		sleeperLister = app.sleeperQueries
	}
	ownerReport := buildOwnerIdentityDiagnostics(
		r.Context(),
		espnLister,
		sleeperLister,
		app.config.sleeperMainLeagueID,
		app.config.ownerAliases,
		app.config.ownerIdentitiesFile,
	)

	syncStatus := diagnosticsview.SleeperSyncStatus{
		Enabled:           app.config.sleeperSync.enabled,
		StartupError:      app.sleeperSyncStartupErr,
		Interval:          formatDurationCompact(app.config.sleeperSync.interval),
		StartSeason:       app.config.sleeperSync.startSeason,
		EndSeason:         app.config.sleeperSync.endSeason,
		PlayersRefreshTTL: formatDurationCompact(app.config.sleeperSync.playersRefreshTTL),
	}
	if app.sleeperSyncRuns != nil {
		runs, err := app.sleeperSyncRuns.ListRecentSyncRuns(r.Context(), 10)
		if err != nil {
			app.logger.Warn("failed to load sleeper sync run history", "error", err)
			syncStatus.HistoryAvailable = false
			syncStatus.HistoryMessage = "Sync run history is unavailable (ensure migration 00004_sync_runs.sql has been applied)."
		} else {
			syncStatus.HistoryAvailable = true
			syncStatus.RecentRuns = runs
		}
	} else {
		syncStatus.HistoryAvailable = false
		syncStatus.HistoryMessage = "Sync run history store is not configured."
	}

	page := diagnosticsview.SleeperDiagnosticsPage{
		Reports:         reports,
		SyncStatus:      syncStatus,
		OwnerIdentities: ownerReport,
	}
	app.renderAppPage(w, r, "/app/diagnostics/sleeper", templates.SleeperDiagnostics(page))
}

func (app *application) sleeperReports(w http.ResponseWriter, r *http.Request) ([]sleeperdb.ListLeagueReportsRow, bool) {
	if app.sleeperQueries == nil {
		app.errorResponse(w, r, http.StatusServiceUnavailable, "sleeper database is not configured; set SLEEPER_DATABASE_URL to enable diagnostics")
		return nil, false
	}

	reports, err := app.sleeperQueries.ListLeagueReports(r.Context())
	if err != nil {
		app.logger.Error("sleeper report database error", "error", err)
		app.serverErrorResponse(w, r, err)
		return nil, false
	}

	return reports, true
}
