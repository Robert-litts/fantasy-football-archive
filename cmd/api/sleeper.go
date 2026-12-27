package main

import (
	"net/http"

	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
	"github.com/Robert-litts/fantasy-football-archive/templates"
)

func (app *application) sleeperReportPageHandler(w http.ResponseWriter, r *http.Request) {
	reports, ok := app.sleeperReports(w, r)
	if !ok {
		return
	}

	app.renderAppPage(w, r, "/app/diagnostics/sleeper", templates.SleeperDiagnostics(reports))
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
