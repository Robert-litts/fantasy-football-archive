package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppHTMLErrorResponsesAndJSONPreservedForAPIs(t *testing.T) {
	app := newUITestApp()
	handler := app.routes()

	t.Run("unknown /app path renders full HTML error shell", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/does-not-exist", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusNotFound {
			t.Fatalf("status = %d; want 404", rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("Content-Type = %q; want text/html", ct)
		}
		if body := rr.Body.String(); !strings.Contains(strings.ToLower(body), "<!doctype html>") || !strings.Contains(body, "HTTP 404") || !strings.Contains(body, "Back to Home") {
			t.Fatalf("unexpected HTML error body: %s", body[:min(300, len(body))])
		}
	})

	t.Run("unknown /app path with HX-Request renders partial HTML error", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/does-not-exist", nil)
		req.Header.Set("HX-Request", "true")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusNotFound {
			t.Fatalf("status = %d; want 404", rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("Content-Type = %q; want text/html", ct)
		}
		body := rr.Body.String()
		if strings.Contains(strings.ToLower(body), "<!doctype html>") {
			t.Fatal("HTMX partial error must not include <!doctype html>")
		}
		if !strings.Contains(body, "HTTP 404") || !strings.Contains(body, `hx-swap-oob="outerHTML"`) {
			t.Fatalf("unexpected partial error body: %s", body[:min(300, len(body))])
		}
	})

	t.Run("/app/fragments error renders compact alert fragment", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/app/fragments/teams-roster?id=bad&team=1", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d; want 400", rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("Content-Type = %q; want text/html", ct)
		}
		body := rr.Body.String()
		if strings.Contains(strings.ToLower(body), "<!doctype html>") || !strings.Contains(body, `role="alert"`) || !strings.Contains(body, "HTTP 400") {
			t.Fatalf("unexpected fragment error body: %s", body)
		}
	})

	t.Run("/api/v1 and /v1 remain JSON even with HX-Request", func(t *testing.T) {
		for _, path := range []string{"/api/v1/does-not-exist", "/v1/leagues/invalid/drafts"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("HX-Request", "true")
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusNotFound {
				t.Fatalf("%s status = %d; want 404", path, rr.Code)
			}
			if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("%s Content-Type = %q; want application/json", path, ct)
			}
		}
	})
}

func TestLogRequestLogsMetadataAndOmitsQueryString(t *testing.T) {
	var buf bytes.Buffer
	app := newUITestApp()
	app.logger = slog.New(slog.NewTextHandler(&buf, nil))

	req := httptest.NewRequest(http.MethodGet, "/auth/auth0/callback?code=SUPERSECRET&state=TOPSECRET", nil)
	rr := httptest.NewRecorder()
	app.routes().ServeHTTP(rr, req)

	logged := buf.String()
	for _, want := range []string{"http request", "method=GET", "path=/auth/auth0/callback", "status=", "duration_ms="} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log output %q missing %q", logged, want)
		}
	}
	for _, secret := range []string{"SUPERSECRET", "TOPSECRET", "code=", "state="} {
		if strings.Contains(logged, secret) {
			t.Fatalf("log output leaked query parameter %q: %s", secret, logged)
		}
	}
}

func TestReadyzHandler(t *testing.T) {
	okPing := func(context.Context) error { return nil }
	failPing := func(context.Context) error { return errors.New("postgres://secret:pass@host/db connection refused") }

	tests := []struct {
		name       string
		espn       dependencyPinger
		sleeper    dependencyPinger
		redis      dependencyPinger
		wantStatus int
		wantState  string
		wantChecks map[string]string
	}{
		{
			name:       "all healthy",
			espn:       okPing,
			sleeper:    okPing,
			redis:      okPing,
			wantStatus: http.StatusOK,
			wantState:  "ready",
			wantChecks: map[string]string{"espn_db": "ok", "sleeper_db": "ok", "redis": "ok"},
		},
		{
			name:       "sleeper not configured stays ready",
			espn:       okPing,
			sleeper:    nil,
			redis:      okPing,
			wantStatus: http.StatusOK,
			wantState:  "ready",
			wantChecks: map[string]string{"espn_db": "ok", "sleeper_db": "not_configured", "redis": "ok"},
		},
		{
			name:       "espn down returns 503",
			espn:       failPing,
			sleeper:    okPing,
			redis:      okPing,
			wantStatus: http.StatusServiceUnavailable,
			wantState:  "degraded",
			wantChecks: map[string]string{"espn_db": "error", "sleeper_db": "ok", "redis": "ok"},
		},
		{
			name:       "sleeper configured and down returns 503",
			espn:       okPing,
			sleeper:    failPing,
			redis:      okPing,
			wantStatus: http.StatusServiceUnavailable,
			wantState:  "degraded",
			wantChecks: map[string]string{"espn_db": "ok", "sleeper_db": "error", "redis": "ok"},
		},
		{
			name:       "redis down returns 503",
			espn:       okPing,
			sleeper:    okPing,
			redis:      failPing,
			wantStatus: http.StatusServiceUnavailable,
			wantState:  "degraded",
			wantChecks: map[string]string{"espn_db": "ok", "sleeper_db": "ok", "redis": "error"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := newTestApplication()
			app.espnPing = tc.espn
			app.sleeperPing = tc.sleeper
			app.redisPing = tc.redis

			rr := httptest.NewRecorder()
			app.routes().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/readyz", nil))

			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d; want %d (body=%s)", rr.Code, tc.wantStatus, rr.Body.String())
			}
			if strings.Contains(rr.Body.String(), "secret") {
				t.Fatalf("readyz leaked raw error details: %s", rr.Body.String())
			}
			var payload struct {
				Status string            `json:"status"`
				Checks map[string]string `json:"checks"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode readyz json: %v", err)
			}
			if payload.Status != tc.wantState {
				t.Fatalf("payload.Status = %q; want %q", payload.Status, tc.wantState)
			}
			for k, want := range tc.wantChecks {
				if payload.Checks[k] != want {
					t.Fatalf("check[%s] = %q; want %q", k, payload.Checks[k], want)
				}
			}
		})
	}
}
