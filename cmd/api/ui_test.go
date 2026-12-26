package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

func newUITestApp() *application {
	app := newTestApplication()
	app.sessionStore = authenticatedTestStore{}
	app.seasonResults = stubSeasonResults(archive.SeasonResultList{}, nil)
	app.sleeperQueries = diagnosticsSleeperStub{
		reports: []sleeperdb.ListLeagueReportsRow{
			{
				LeagueID:         1,
				Season:           2024,
				Name:             "Sleeper 2024",
				TeamCount:        12,
				TotalRosters:     12,
				MatchupMinWeek:   1,
				MatchupMaxWeek:   17,
				ChampionTeamName: "Champ",
				RunnerUpTeamName: "Runner",
			},
		},
	}
	return app
}

func TestAppPagesRenderFullShellOnDirectAndPartialOnHTMX(t *testing.T) {
	app := newUITestApp()
	handler := app.routes()

	pages := []struct {
		path       string
		marker     string
		navCurrent bool
	}{
		{path: "/app/home", marker: "Dem Boys Fantasy Football League", navCurrent: true},
		{path: "/app/rules", marker: "League Constitution", navCurrent: true},
		{path: "/app/dashboard", marker: "Welcome to Your Dashboard", navCurrent: false},
		{path: "/app/diagnostics/sleeper", marker: "Sleeper Archive Report", navCurrent: false},
	}

	for _, tc := range pages {
		t.Run(tc.path+"/direct", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
			}
			if got := rr.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Fatalf("Content-Type = %q; want text/html; charset=utf-8", got)
			}
			if !strings.Contains(rr.Header().Get("Vary"), "HX-Request") {
				t.Fatalf("Vary header %q missing HX-Request", rr.Header().Get("Vary"))
			}

			body := rr.Body.String()
			if count := strings.Count(body, "<!doctype html>"); count != 1 {
				t.Fatalf("doctype count = %d; want 1 (no nested documents)", count)
			}
			if !strings.Contains(body, `<nav id="app-nav"`) {
				t.Fatalf("response missing app-nav shell")
			}
			if strings.Contains(body, `hx-swap-oob="outerHTML"`) {
				t.Fatalf("direct page response should not emit hx-swap-oob nav")
			}
			if !strings.Contains(body, `<main id="app-main"`) {
				t.Fatalf("response missing app-main container")
			}
			if !strings.Contains(body, tc.marker) {
				t.Fatalf("response missing page marker %q", tc.marker)
			}
			if tc.navCurrent && !strings.Contains(body, `href="`+tc.path+`"`) {
				t.Fatalf("response missing nav link for %s", tc.path)
			}
			if tc.navCurrent && !strings.Contains(body, `aria-current="page"`) {
				t.Fatalf("response missing aria-current=\"page\" for %s", tc.path)
			}
			if !tc.navCurrent && strings.Contains(body, `aria-current="page"`) {
				t.Fatalf("non-nav route %s should not mark a nav link active", tc.path)
			}
		})

		t.Run(tc.path+"/htmx-partial", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("HX-Request", "true")
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
			}
			if got := rr.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Fatalf("Content-Type = %q; want text/html; charset=utf-8", got)
			}
			if !strings.Contains(rr.Header().Get("Vary"), "HX-Request") {
				t.Fatalf("Vary header %q missing HX-Request", rr.Header().Get("Vary"))
			}

			body := rr.Body.String()
			if strings.Contains(strings.ToLower(body), "<!doctype html>") {
				t.Fatalf("HTMX partial response must not contain <!doctype html>")
			}
			if !strings.Contains(body, tc.marker) {
				t.Fatalf("partial response missing page marker %q", tc.marker)
			}
			if !strings.Contains(body, `<nav id="app-nav"`) || !strings.Contains(body, `hx-swap-oob="outerHTML"`) {
				t.Fatalf("partial response missing OOB nav update")
			}
		})

		t.Run(tc.path+"/htmx-history-restore", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("HX-Request", "true")
			req.Header.Set("HX-History-Restore-Request", "true")
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
			}
			body := rr.Body.String()
			if count := strings.Count(body, "<!doctype html>"); count != 1 {
				t.Fatalf("history restore doctype count = %d; want 1", count)
			}
			if !strings.Contains(body, tc.marker) {
				t.Fatalf("history restore response missing page marker %q", tc.marker)
			}
		})
	}
}

func TestAuthenticatedAppIndexRedirectsToHome(t *testing.T) {
	app := newUITestApp()
	handler := app.routes()

	for _, path := range []string{"/app", "/app/index"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusSeeOther {
				t.Fatalf("got status %d; want %d", rr.Code, http.StatusSeeOther)
			}
			if got := rr.Header().Get("Location"); got != "/app/home" {
				t.Fatalf("Location = %q; want /app/home", got)
			}
		})
	}
}
