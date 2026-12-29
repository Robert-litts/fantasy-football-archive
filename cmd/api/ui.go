package main

import (
	"net/http"

	"github.com/Robert-litts/fantasy-football-archive/templates"
	"github.com/a-h/templ"
)

func isHTMXPartialRequest(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
}

func (app *application) renderAppPage(w http.ResponseWriter, r *http.Request, activePath string, content templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Add("Vary", "HX-Request")

	component := templates.AppShell(activePath, app.config.demoMode, content)
	if isHTMXPartialRequest(r) {
		component = templates.AppPagePartial(activePath, app.config.demoMode, content)
	}

	if err := component.Render(r.Context(), w); err != nil {
		app.serverErrorResponse(w, r, err)
	}
}
