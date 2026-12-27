package main

import (
	"net/http"

	"github.com/Robert-litts/fantasy-football-archive/templates"
)

func (app *application) appDashboardPageHandler(w http.ResponseWriter, r *http.Request) {
	session, err := app.sessionStore.Get(r, "auth-session")
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}

	namePtr, emailPtr, providerPtr := dashboardSessionValues(session.Values)
	app.renderAppPage(w, r, "/app/dashboard", templates.Dashboard(namePtr, emailPtr, providerPtr))
}

func (app *application) appUserInfoFragmentHandler(w http.ResponseWriter, r *http.Request) {
	session, err := app.sessionStore.Get(r, "auth-session")
	if err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}

	namePtr, emailPtr, providerPtr := dashboardSessionValues(session.Values)
	err = templates.UserInfo(namePtr, emailPtr, providerPtr).Render(r.Context(), w)
	if err != nil {
		app.serverErrorResponse(w, r, err)
	}
}

func dashboardSessionValues(values map[interface{}]interface{}) (*string, *string, *string) {
	var name, email, provider string
	var namePtr, emailPtr, providerPtr *string

	if nameVal, ok := values["name"].(string); ok {
		name = nameVal
		namePtr = &name
	}

	if emailVal, ok := values["email"].(string); ok {
		email = emailVal
		emailPtr = &email
	}

	if providerVal, ok := values["provider"].(string); ok {
		provider = providerVal
		providerPtr = &provider
	}

	return namePtr, emailPtr, providerPtr
}
