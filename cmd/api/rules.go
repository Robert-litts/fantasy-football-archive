package main

import (
	"net/http"

	"github.com/Robert-litts/fantasy-football-archive/templates"
)

func (app *application) rulesHandler(w http.ResponseWriter, r *http.Request) {
	app.renderAppPage(w, r, "/app/rules", templates.Rules())
}
