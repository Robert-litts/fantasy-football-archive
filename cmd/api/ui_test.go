package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Robert-litts/fantasy-football-archive/internal/archive"
	"github.com/Robert-litts/fantasy-football-archive/internal/sleeperdb"
)

func newUITestApp() *application {
	app := newTestApplication()
	app.authCheck = alwaysAuthenticated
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
			if !strings.Contains(body, `<header id="app-nav"`) {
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
			if !strings.Contains(body, `<header id="app-nav"`) || !strings.Contains(body, `hx-swap-oob="outerHTML"`) {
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

func TestRequireAuthenticatedIsHTMXAwareAndFailsClosed(t *testing.T) {
	t.Run("htmx partial returns 200 HX-Redirect with empty body", func(t *testing.T) {
		app := newTestApplication()
		req := httptest.NewRequest(http.MethodGet, "/app/stats", nil)
		req.Header.Set("HX-Request", "true")
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("got status %d; want 200", rr.Code)
		}
		if got := rr.Header().Get("HX-Redirect"); got != "/" {
			t.Fatalf("HX-Redirect = %q; want /", got)
		}
		if !strings.Contains(rr.Header().Get("Vary"), "HX-Request") {
			t.Fatalf("Vary = %q; want HX-Request", rr.Header().Get("Vary"))
		}
		if rr.Body.Len() != 0 {
			t.Fatalf("expected empty body for HX-Redirect, got %q", rr.Body.String())
		}
	})

	t.Run("htmx history restore uses 303 redirect", func(t *testing.T) {
		app := newTestApplication()
		req := httptest.NewRequest(http.MethodGet, "/app/stats", nil)
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-History-Restore-Request", "true")
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/?next=%2Fapp%2Fstats" {
			t.Fatalf("got (%d, %q); want (303, /?next=%%2Fapp%%2Fstats)", rr.Code, rr.Header().Get("Location"))
		}
	})

	t.Run("missing auth config fails closed", func(t *testing.T) {
		app := newTestApplication()
		req := httptest.NewRequest(http.MethodGet, "/app/stats", nil)
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/?next=%2Fapp%2Fstats" {
			t.Fatalf("got (%d, %q); want (303, /?next=%%2Fapp%%2Fstats)", rr.Code, rr.Header().Get("Location"))
		}
	})
}

func TestStaticAppJSIsEmbeddedAndServed(t *testing.T) {
	app := newTestApplication()
	req := httptest.NewRequest(http.MethodGet, "/static/js/app.js", nil)
	rr := httptest.NewRecorder()
	app.routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("got status %d; want 200", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"setActiveStatsTab", "aria-selected", "updateScrollFades", "htmx:responseError", "data-stats-tab-button", "data-matchups-week-tab", "data-close-lineup-panel", "data-close-roster-panel", "data-draft-pos-pill", "data-draft-search", "data-draft-hide-toggle", "data-fallback-hide", "initHomeTimeline", "data-season-stop", "data-season-jump", "htmx:afterSwap"} {
		if !strings.Contains(body, want) {
			t.Fatalf("app.js missing %q", want)
		}
	}
}

func TestStaticFontsAreEmbeddedAndServed(t *testing.T) {
	app := newTestApplication()
	handler := app.routes()
	for _, fontPath := range []string{
		"/static/fonts/archivo-latin.woff2",
		"/static/fonts/barlow-condensed-700-latin.woff2",
		"/static/fonts/barlow-condensed-800-latin.woff2",
	} {
		req := httptest.NewRequest(http.MethodGet, fontPath, nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d; want 200", fontPath, rr.Code)
		}
		if rr.Body.Len() == 0 {
			t.Fatalf("GET %s returned empty body", fontPath)
		}
	}
}

func TestDockerignoreIncludesAppJSAndDockerfileVerifiesIt(t *testing.T) {
	dockerignoreBytes, err := os.ReadFile("../../.dockerignore")
	if err != nil {
		t.Fatalf("read .dockerignore: %v", err)
	}
	lines := strings.Split(string(dockerignoreBytes), "\n")
	ignoreJSIdx := -1
	includeAppJSIdx := -1
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "internal/static/js" {
			t.Fatalf(".dockerignore must not ignore internal/static/js wholesale (line %d)", i+1)
		}
		if line == "internal/static/js/*" {
			ignoreJSIdx = i
		}
		if line == "!internal/static/js/app.js" {
			includeAppJSIdx = i
		}
	}
	if ignoreJSIdx == -1 {
		t.Fatal(".dockerignore missing internal/static/js/*")
	}
	if includeAppJSIdx == -1 || includeAppJSIdx <= ignoreJSIdx {
		t.Fatalf(".dockerignore must contain !internal/static/js/app.js after internal/static/js/* (ignore=%d, include=%d)", ignoreJSIdx, includeAppJSIdx)
	}

	dockerfileBytes, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatalf("read Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)
	if !strings.Contains(dockerfile, "internal/static/js/app.js") {
		t.Fatal("Dockerfile must verify internal/static/js/app.js exists before building")
	}
}

func TestSecurityHeadersAppliedToHTMLStaticAndAPIRoutes(t *testing.T) {
	app := newUITestApp()
	handler := app.routes()

	paths := []string{
		"/",
		"/app/home",
		"/static/js/app.js",
		"/api/v1/healthcheck",
		"/api/v1/does-not-exist",
	}

	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			csp := rr.Header().Get("Content-Security-Policy")
			for _, want := range []string{
				"script-src 'self'",
				"style-src 'self' 'unsafe-inline'",
				"img-src 'self' data: https://a.espncdn.com",
			} {
				if !strings.Contains(csp, want) {
					t.Fatalf("CSP %q missing %q", csp, want)
				}
			}
			if strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
				t.Fatalf("CSP must not allow unsafe-inline scripts: %q", csp)
			}

			checks := map[string]string{
				"X-Frame-Options":        "SAMEORIGIN",
				"X-Content-Type-Options": "nosniff",
				"Referrer-Policy":        "strict-origin-when-cross-origin",
				"Permissions-Policy":     "camera=(), microphone=(), geolocation=()",
			}
			for header, want := range checks {
				if got := rr.Header().Get(header); got != want {
					t.Fatalf("%s = %q; want %q", header, got, want)
				}
			}
		})
	}
}
