package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Robert-litts/fantasy-football-archive/internal/db"
)

type teamByIDStub struct {
	calledID int32
	team     db.GetTeamByIdRow
	err      error
}

func (s *teamByIDStub) GetTeamById(_ context.Context, id int32) (db.GetTeamByIdRow, error) {
	s.calledID = id
	return s.team, s.err
}

func TestRoutesCanBeBuilt(t *testing.T) {
	app := newTestApplication()

	defer func() {
		if err := recover(); err != nil {
			t.Fatalf("routes panicked while being built: %v", err)
		}
	}()

	_ = app.routes()
}

func TestHealthcheckRouteReturnsJSON(t *testing.T) {
	app := newTestApplication()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/healthcheck", nil)
	rr := httptest.NewRecorder()

	app.routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
	}

	if got := rr.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("got Content-Type %q; want application/json", got)
	}

	if !strings.Contains(rr.Body.String(), `"status": "available"`) {
		t.Fatalf("response body does not contain health status: %s", rr.Body.String())
	}
}

func TestUnauthenticatedAppRoutesRedirectToLogin(t *testing.T) {
	app := newTestApplication()

	tests := []string{
		"/app",
		"/app/index",
		"/app/home",
		"/app/leagues",
		"/app/teams",
		"/app/matchups",
		"/app/drafts",
		"/app/drafts/1",
		"/app/draftboard",
		"/app/players",
		"/app/stats",
		"/app/stats/owners/Alice",
		"/app/rules",
		"/app/diagnostics/sleeper",
		"/app/fragments/leagues-table",
		"/app/fragments/teams-table",
		"/app/fragments/teams-roster",
		"/app/fragments/matchups-table",
		"/app/fragments/matchups-week/1",
		"/app/fragments/matchups-lineups",
		"/app/fragments/matchups-bracket",
		"/app/fragments/draft-page",
		"/app/fragments/draft-board",
		"/app/fragments/draft-board/1",
		"/app/fragments/players-results",
	}

	for _, path := range tests {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rr := httptest.NewRecorder()

			app.routes().ServeHTTP(rr, req)

			if rr.Code != http.StatusSeeOther {
				t.Fatalf("got status %d; want %d", rr.Code, http.StatusSeeOther)
			}

			got := rr.Header().Get("Location")
			if path == "/app" || path == "/app/home" || strings.HasPrefix(path, "/app/fragments/") {
				if got != "/" {
					t.Fatalf("got Location %q; want /", got)
				}
			} else if !strings.HasPrefix(got, "/?next=") {
				t.Fatalf("got Location %q; want /?next=...", got)
			}
		})
	}
}

func TestShowTeamRouteUsesTeamIDParamAndChecksLeague(t *testing.T) {
	for _, prefix := range []string{"/api/v1", "/v1"} {
		t.Run(prefix+"/matching league", func(t *testing.T) {
			stub := &teamByIDStub{
				team: db.GetTeamByIdRow{
					ID:       42,
					LeagueID: 7,
					Year:     2021,
				},
			}
			app := newTestApplication()
			app.authCheck = alwaysAuthenticated
			app.teamByID = stub

			req := httptest.NewRequest(http.MethodGet, prefix+"/leagues/7/teams/42", nil)
			rr := httptest.NewRecorder()

			app.routes().ServeHTTP(rr, req)

			if stub.calledID != 42 {
				t.Fatalf("GetTeamById called with %d; want 42", stub.calledID)
			}
			if rr.Code != http.StatusOK {
				t.Fatalf("got status %d; want %d (body: %s)", rr.Code, http.StatusOK, rr.Body.String())
			}
			if got := rr.Header().Get("Content-Type"); got != "application/json" {
				t.Fatalf("got Content-Type %q; want application/json", got)
			}
			var payload struct {
				Team db.GetTeamByIdRow `json:"team"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode response JSON: %v", err)
			}
			if payload.Team.ID != 42 || payload.Team.LeagueID != 7 {
				t.Fatalf("got team %+v; want id=42 league_id=7", payload.Team)
			}
		})

		t.Run(prefix+"/mismatched league returns 404", func(t *testing.T) {
			stub := &teamByIDStub{
				team: db.GetTeamByIdRow{
					ID:       42,
					LeagueID: 7,
				},
			}
			app := newTestApplication()
			app.authCheck = alwaysAuthenticated
			app.teamByID = stub

			req := httptest.NewRequest(http.MethodGet, prefix+"/leagues/99/teams/42", nil)
			rr := httptest.NewRecorder()

			app.routes().ServeHTTP(rr, req)

			if stub.calledID != 42 {
				t.Fatalf("GetTeamById called with %d; want 42", stub.calledID)
			}
			if rr.Code != http.StatusNotFound {
				t.Fatalf("got status %d; want %d", rr.Code, http.StatusNotFound)
			}
		})

		t.Run(prefix+"/not found returns 404", func(t *testing.T) {
			stub := &teamByIDStub{err: sql.ErrNoRows}
			app := newTestApplication()
			app.authCheck = alwaysAuthenticated
			app.teamByID = stub

			req := httptest.NewRequest(http.MethodGet, prefix+"/leagues/7/teams/42", nil)
			rr := httptest.NewRecorder()

			app.routes().ServeHTTP(rr, req)

			if rr.Code != http.StatusNotFound {
				t.Fatalf("got status %d; want %d", rr.Code, http.StatusNotFound)
			}
		})

		t.Run(prefix+"/invalid params return 404", func(t *testing.T) {
			stub := &teamByIDStub{}
			app := newTestApplication()
			app.authCheck = alwaysAuthenticated
			app.teamByID = stub

			for _, path := range []string{
				prefix + "/leagues/abc/teams/42",
				prefix + "/leagues/7/teams/0",
			} {
				req := httptest.NewRequest(http.MethodGet, path, nil)
				rr := httptest.NewRecorder()

				app.routes().ServeHTTP(rr, req)

				if rr.Code != http.StatusNotFound {
					t.Fatalf("%s: got status %d; want %d", path, rr.Code, http.StatusNotFound)
				}
			}
		})
	}
}

func TestRetiredCompatibilityRoutesReturnNotFound(t *testing.T) {
	app := newTestApplication()
	app.authCheck = alwaysAuthenticated

	retiredPaths := []string{
		"/login",
		"/auth/auth0",
		"/auth/auth0/callback",
		"/auth/auth0/logout",
		"/app/dashboard",
		"/app/fragments/user-info",
		"/v1/auth/auth0",
		"/v1/auth/auth0/callback",
		"/v1/auth/auth0/logout",
		"/v1/dashboard",
		"/v1/dashboard/refresh",
		"/v1/dashboard/leagues",
		"/v1/dashboard/leagues/refresh",
		"/v1/dashboard/index",
		"/home",
		"/leagues",
		"/teams",
		"/teamboard",
		"/matchups",
		"/matchups/week/1",
		"/drafts",
		"/drafts/1",
		"/draftboard",
		"/stats",
		"/rules",
	}

	for _, path := range retiredPaths {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rr := httptest.NewRecorder()

			app.routes().ServeHTTP(rr, req)

			if rr.Code != http.StatusNotFound && rr.Code != http.StatusMethodNotAllowed {
				t.Fatalf("got status %d; want 404 (or 405 for POST-only /login)", rr.Code)
			}
			if !strings.HasPrefix(path, "/app/") {
				if got := rr.Header().Get("Content-Type"); got != "application/json" {
					t.Fatalf("got Content-Type %q; want application/json", got)
				}
			}
		})
	}
}

func TestV1JSONAPIAliasesRemainAvailable(t *testing.T) {
	t.Run("/v1/healthcheck", func(t *testing.T) {
		app := newTestApplication()
		req := httptest.NewRequest(http.MethodGet, "/v1/healthcheck", nil)
		rr := httptest.NewRecorder()

		app.routes().ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
		}
		if got := rr.Header().Get("Content-Type"); got != "application/json" {
			t.Fatalf("got Content-Type %q; want application/json", got)
		}
		if !strings.Contains(rr.Body.String(), `"status": "available"`) {
			t.Fatalf("response body does not contain health status: %s", rr.Body.String())
		}
	})

	t.Run("/v1/leagues/7/teams/42", func(t *testing.T) {
		stub := &teamByIDStub{
			team: db.GetTeamByIdRow{
				ID:       42,
				LeagueID: 7,
			},
		}
		app := newTestApplication()
		app.authCheck = alwaysAuthenticated
		app.teamByID = stub

		req := httptest.NewRequest(http.MethodGet, "/v1/leagues/7/teams/42", nil)
		rr := httptest.NewRecorder()

		app.routes().ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
		}
		if got := rr.Header().Get("Content-Type"); got != "application/json" {
			t.Fatalf("got Content-Type %q; want application/json", got)
		}
		if stub.calledID != 42 {
			t.Fatalf("GetTeamById called with %d; want 42", stub.calledID)
		}
	})

	t.Run("/v1/leagues/invalid/drafts ignores HX-Request and returns JSON 404", func(t *testing.T) {
		app := newTestApplication()
		app.authCheck = alwaysAuthenticated
		req := httptest.NewRequest(http.MethodGet, "/v1/leagues/invalid/drafts", nil)
		req.Header.Set("HX-Request", "true")
		rr := httptest.NewRecorder()

		app.routes().ServeHTTP(rr, req)

		if rr.Code != http.StatusNotFound {
			t.Fatalf("got status %d; want %d", rr.Code, http.StatusNotFound)
		}
		if got := rr.Header().Get("Content-Type"); got != "application/json" {
			t.Fatalf("got Content-Type %q; want application/json", got)
		}
	})
}

func TestUnknownRouteReturnsJSONNotFound(t *testing.T) {
	app := newTestApplication()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil)
	rr := httptest.NewRecorder()

	app.routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("got status %d; want %d", rr.Code, http.StatusNotFound)
	}

	if got := rr.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("got Content-Type %q; want application/json", got)
	}
}

func newTestApplication() *application {
	return &application{
		config: config{
			env: "test",
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}
