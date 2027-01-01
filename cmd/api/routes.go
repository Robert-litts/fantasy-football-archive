package main

import (
	"io/fs"
	"net/http"

	embed "github.com/Robert-litts/fantasy-football-archive/internal"
	"github.com/julienschmidt/httprouter"
)

func (app *application) routes() http.Handler {
	router := httprouter.New()
	router.NotFound = http.HandlerFunc(app.notFoundResponse)                 // 404
	router.MethodNotAllowed = http.HandlerFunc(app.methodNotAllowedResponse) // 405

	router.HandlerFunc(http.MethodGet, "/", app.loginHandler)
	router.HandlerFunc(http.MethodPost, "/login", app.handleLoginSubmit)
	router.HandlerFunc(http.MethodPost, "/logout", app.handleLogout)
	router.HandlerFunc(http.MethodGet, "/robots.txt", app.robotsHandler)

	staticFS, err := fs.Sub(embed.StaticFiles, "static")
	if err != nil {
		app.logger.Error("failed to get static filesystem", "error", err)
	} else {
		router.ServeFiles("/static/*filepath", http.FS(staticFS))
	}

	// Health and readiness probes stay public.
	router.HandlerFunc(http.MethodGet, "/api/v1/healthcheck", app.healthcheckHandler)
	router.HandlerFunc(http.MethodGet, "/api/v1/readyz", app.readyzHandler)
	router.HandlerFunc(http.MethodGet, "/v1/healthcheck", app.healthcheckHandler)

	// API routes return JSON; gated on private instances, open in DEMO_MODE.
	router.HandlerFunc(http.MethodGet, "/api/v1/leagues", app.requireAuthenticatedAPI(app.listLeaguesHandler))
	router.HandlerFunc(http.MethodGet, "/api/v1/leagues/:id", app.requireAuthenticatedAPI(app.showLeagueHandler))
	router.HandlerFunc(http.MethodGet, "/api/v1/leagues/:id/teams", app.requireAuthenticatedAPI(app.apiListLeagueTeamsHandler))
	router.HandlerFunc(http.MethodGet, "/api/v1/leagues/:id/teams/:teamId", app.requireAuthenticatedAPI(app.showTeamHandler))
	router.HandlerFunc(http.MethodGet, "/api/v1/leagues/:id/drafts", app.requireAuthenticatedAPI(app.apiListLeagueDraftsHandler))
	router.HandlerFunc(http.MethodGet, "/api/v1/leagues/:id/matchups", app.requireAuthenticatedAPI(app.apiListLeagueMatchupsHandler))

	// Compatibility aliases for the original JSON API routes.
	router.HandlerFunc(http.MethodGet, "/v1/leagues", app.requireAuthenticatedAPI(app.listLeaguesHandler))
	router.HandlerFunc(http.MethodGet, "/v1/leagues/:id", app.requireAuthenticatedAPI(app.showLeagueHandler))
	router.HandlerFunc(http.MethodGet, "/v1/leagues/:id/teams", app.requireAuthenticatedAPI(app.apiListLeagueTeamsHandler))
	router.HandlerFunc(http.MethodGet, "/v1/leagues/:id/teams/:teamId", app.requireAuthenticatedAPI(app.showTeamHandler))
	router.HandlerFunc(http.MethodGet, "/v1/leagues/:id/drafts", app.requireAuthenticatedAPI(app.apiListLeagueDraftsHandler))
	router.HandlerFunc(http.MethodGet, "/v1/leagues/:id/matchups", app.requireAuthenticatedAPI(app.apiListLeagueMatchupsHandler))

	// App shell and page routes render user-visible HTML.
	router.HandlerFunc(http.MethodGet, "/app", app.requireAuthenticated(app.leaguesIndexHandler))
	router.HandlerFunc(http.MethodGet, "/app/index", app.requireAuthenticated(app.leaguesIndexHandler))
	router.HandlerFunc(http.MethodGet, "/app/home", app.requireAuthenticated(app.homeHandler))
	router.HandlerFunc(http.MethodGet, "/app/leagues", app.requireAuthenticated(app.appLeaguesPageHandler))
	router.HandlerFunc(http.MethodGet, "/app/teams", app.requireAuthenticated(app.teamDisplayHandler))
	router.HandlerFunc(http.MethodGet, "/app/matchups", app.requireAuthenticated(app.appMatchupsPageHandler))
	router.HandlerFunc(http.MethodGet, "/app/drafts", app.requireAuthenticated(app.appDraftsPageHandler))
	router.HandlerFunc(http.MethodGet, "/app/drafts/:id", app.requireAuthenticated(app.draftBoardHandler))
	router.HandlerFunc(http.MethodGet, "/app/draftboard", app.requireAuthenticated(app.appDraftBoardFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/players", app.requireAuthenticated(app.playersPageHandler))
	router.HandlerFunc(http.MethodGet, "/app/stats", app.requireAuthenticated(app.statsHandler))
	router.HandlerFunc(http.MethodGet, "/app/stats/compare", app.requireAuthenticated(app.compareOwnersHandler))
	router.HandlerFunc(http.MethodGet, "/app/stats/owners/:owner", app.requireAuthenticated(app.ownerProfileHandler))
	router.HandlerFunc(http.MethodGet, "/app/rules", app.requireAuthenticated(app.rulesHandler))
	router.HandlerFunc(http.MethodGet, "/app/diagnostics/sleeper", app.requireAuthenticated(app.sleeperReportPageHandler))

	// App fragment routes render HTMX partials.
	router.HandlerFunc(http.MethodGet, "/app/fragments/leagues-table", app.requireAuthenticated(app.appLeaguesTableFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/teams-table", app.requireAuthenticated(app.appTeamsTableFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/teams-roster", app.requireAuthenticated(app.appTeamRosterFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/matchups-table", app.requireAuthenticated(app.appMatchupsTableFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/matchups-week/:week", app.requireAuthenticated(app.appMatchupsWeekFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/matchups-lineups", app.requireAuthenticated(app.appMatchupLineupsFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/matchups-bracket", app.requireAuthenticated(app.appMatchupsBracketFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/draft-page", app.requireAuthenticated(app.appDraftsPageFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/draft-board", app.requireAuthenticated(app.appDraftBoardFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/draft-board/:id", app.requireAuthenticated(app.appDraftBoardByIDFragmentHandler))
	router.HandlerFunc(http.MethodGet, "/app/fragments/players-results", app.requireAuthenticated(app.appPlayersResultsFragmentHandler))

	return app.logRequest(app.recoverPanic(app.securityHeaders(router)))
}
