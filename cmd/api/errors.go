package main

import (
	"bytes"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/Robert-litts/fantasy-football-archive/templates"
)

func (app *application) failedValidationResponse(w http.ResponseWriter, r *http.Request, errors map[string]string) {
	app.errorResponse(w, r, http.StatusUnprocessableEntity, errors)
}

func (app *application) badRequestResponse(w http.ResponseWriter, r *http.Request, err error) {
	app.errorResponse(w, r, http.StatusBadRequest, err.Error())
}

func (app *application) logError(r *http.Request, err error) {
	if app.logger == nil {
		return
	}
	app.logger.Error(err.Error(), "method", r.Method, "path", r.URL.Path)
}

func isAppHTMLRoute(r *http.Request) bool {
	return r.URL.Path == "/app" || strings.HasPrefix(r.URL.Path, "/app/")
}

func isAppFragmentRoute(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/app/fragments/")
}

func formatErrorMessage(message any) string {
	switch v := message.(type) {
	case string:
		return v
	case map[string]string:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s: %s", k, v[k]))
		}
		return strings.Join(parts, "; ")
	default:
		return fmt.Sprint(message)
	}
}

func activeNavPathForError(path string) string {
	switch {
	case strings.HasPrefix(path, "/app/matchups"):
		return "/app/matchups"
	case strings.HasPrefix(path, "/app/teams"):
		return "/app/teams"
	case strings.HasPrefix(path, "/app/drafts"):
		return "/app/drafts"
	case strings.HasPrefix(path, "/app/stats"):
		return "/app/stats"
	case strings.HasPrefix(path, "/app/players"):
		return "/app/players"
	case strings.HasPrefix(path, "/app/leagues"):
		return "/app/leagues"
	case strings.HasPrefix(path, "/app/rules"):
		return "/app/rules"
	case strings.HasPrefix(path, "/app/home"):
		return "/app/home"
	default:
		return ""
	}
}

func (app *application) errorResponse(w http.ResponseWriter, r *http.Request, status int, message any) {
	if isAppHTMLRoute(r) {
		title := http.StatusText(status)
		if title == "" {
			title = "Error"
		}
		if status == http.StatusBadRequest && strings.HasPrefix(r.URL.Path, "/app/matchups") {
			title = "Invalid matchup link"
		}
		detail := formatErrorMessage(message)
		activePath := activeNavPathForError(r.URL.Path)

		component := templates.AppShell(activePath, app.config.demoMode, templates.ErrorPage(status, title, detail))
		if isAppFragmentRoute(r) {
			component = templates.ErrorFragment(status, title, detail)
		} else if isHTMXPartialRequest(r) {
			component = templates.AppPagePartial(activePath, app.config.demoMode, templates.ErrorPage(status, title, detail))
		}

		var buf bytes.Buffer
		if err := component.Render(r.Context(), &buf); err != nil {
			app.logError(r, err)
			http.Error(w, detail, status)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Add("Vary", "HX-Request")
		w.WriteHeader(status)
		_, _ = buf.WriteTo(w)
		return
	}

	env := envelope{"error": message}

	err := app.writeJSON(w, status, env, nil)
	if err != nil {
		app.logError(r, err)
		w.WriteHeader(http.StatusInternalServerError)
	}
}

func (app *application) serverErrorResponse(w http.ResponseWriter, r *http.Request, err error) {
	app.logError(r, err)

	message := "the server encountered a problem and could not process your request"
	app.errorResponse(w, r, http.StatusInternalServerError, message)
}

func (app *application) notFoundResponse(w http.ResponseWriter, r *http.Request) {
	message := "the requested resource could not be found"
	app.errorResponse(w, r, http.StatusNotFound, message)
}

func (app *application) methodNotAllowedResponse(w http.ResponseWriter, r *http.Request) {
	message := fmt.Sprintf("the %s method is not supported for this resource", r.Method)
	app.errorResponse(w, r, http.StatusMethodNotAllowed, message)
}
