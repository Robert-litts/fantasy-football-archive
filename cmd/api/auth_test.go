package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newPasscodeTestApp(passcode string, demoMode bool) *application {
	app := newTestApplication()
	app.config.demoMode = demoMode
	app.config.leaguePasscode = passcode
	app.config.sessionMaxAge = defaultSessionMaxAge
	if !demoMode {
		app.auth = newPasscodeAuth(passcode, defaultSessionMaxAge, false)
	}
	return app
}

func submitPasscode(handler http.Handler, passcode, nextPath, remoteAddr, xRealIP string) *httptest.ResponseRecorder {
	form := url.Values{}
	form.Set("passcode", passcode)
	if nextPath != "" {
		form.Set("next", nextPath)
	}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = remoteAddr
	if xRealIP != "" {
		req.Header.Set("X-Real-IP", xRealIP)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func TestPasscodeAuthCookieSigningTamperingExpirationAndRotation(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	auth := newPasscodeAuth("secret-league-code", 90*24*time.Hour, true)
	auth.now = func() time.Time { return now }

	if !auth.verifyPasscode("secret-league-code") {
		t.Fatal("expected valid passcode to match")
	}
	if !auth.verifyPasscode("  secret-league-code  ") {
		t.Fatal("expected trimmed passcode to match")
	}
	if auth.verifyPasscode("wrong-code") {
		t.Fatal("expected wrong passcode to fail")
	}

	cookie := auth.issueCookie()
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("unexpected cookie attributes: %+v", cookie)
	}
	if cookie.MaxAge != int(90*24*time.Hour/time.Second) {
		t.Fatalf("cookie MaxAge = %d; want %d", cookie.MaxAge, int(90*24*time.Hour/time.Second))
	}

	req := httptest.NewRequest(http.MethodGet, "/app/home", nil)
	req.AddCookie(cookie)
	if !auth.isAuthenticated(req) {
		t.Fatal("expected issued cookie to authenticate")
	}

	// Tampered signature must fail.
	tampered := *cookie
	tampered.Value = cookie.Value[:len(cookie.Value)-1] + "0"
	if tampered.Value == cookie.Value {
		tampered.Value = cookie.Value[:len(cookie.Value)-1] + "1"
	}
	tamperedReq := httptest.NewRequest(http.MethodGet, "/app/home", nil)
	tamperedReq.AddCookie(&tampered)
	if auth.isAuthenticated(tamperedReq) {
		t.Fatal("expected tampered cookie to fail authentication")
	}

	// Wrong version or malformed value must fail.
	for _, badVal := range []string{"", "v2.9999999999.abcd", "v1.notanumber.abcd", "v1.9999999999.nothex", "only.two"} {
		badReq := httptest.NewRequest(http.MethodGet, "/app/home", nil)
		badReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: badVal})
		if auth.isAuthenticated(badReq) {
			t.Fatalf("expected malformed cookie %q to fail", badVal)
		}
	}

	// Rotating passcode invalidates old cookies immediately.
	rotated := newPasscodeAuth("new-rotated-passcode", 90*24*time.Hour, true)
	rotated.now = func() time.Time { return now }
	if rotated.isAuthenticated(req) {
		t.Fatal("expected old cookie to be invalidated after passcode rotation")
	}

	// Expired cookie must fail.
	now = now.Add(90*24*time.Hour + time.Second)
	if auth.isAuthenticated(req) {
		t.Fatal("expected expired cookie to fail authentication")
	}
}

func TestPasscodeLoginFlowLogoutAndNoSecretLogging(t *testing.T) {
	var logBuf bytes.Buffer
	app := newPasscodeTestApp("dem-boys-2026", false)
	app.logger = slog.New(slog.NewTextHandler(&logBuf, nil))
	handler := app.routes()

	// Unauthenticated GET / renders passcode form with X-Robots-Tag.
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET / status = %d; want 200", rr.Code)
	}
	if got := rr.Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
		t.Fatalf("X-Robots-Tag = %q; want noindex, nofollow", got)
	}
	if !strings.Contains(rr.Body.String(), "Enter the league passcode to continue") {
		t.Fatalf("login page missing passcode prompt: %s", rr.Body.String())
	}

	// Wrong passcode returns 401 and never logs the submitted secret.
	wrongRR := submitPasscode(handler, "SUPER_WRONG_PASSCODE_999", "/app/drafts?id=sleeper:3", "203.0.113.10:1234", "")
	if wrongRR.Code != http.StatusUnauthorized {
		t.Fatalf("wrong passcode status = %d; want 401", wrongRR.Code)
	}
	if !strings.Contains(wrongRR.Body.String(), "Incorrect league passcode.") {
		t.Fatalf("wrong passcode response missing error alert")
	}
	if strings.Contains(logBuf.String(), "SUPER_WRONG_PASSCODE_999") {
		t.Fatalf("log output leaked submitted passcode: %s", logBuf.String())
	}

	// Valid passcode sets cookie and redirects to sanitized next path.
	okRR := submitPasscode(handler, "dem-boys-2026", "/app/drafts?id=sleeper:3", "203.0.113.10:1234", "")
	if okRR.Code != http.StatusSeeOther || okRR.Header().Get("Location") != "/app/drafts?id=sleeper:3" {
		t.Fatalf("valid login got (%d, %q); want (303, /app/drafts?id=sleeper:3)", okRR.Code, okRR.Header().Get("Location"))
	}
	cookies := okRR.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName {
		t.Fatalf("expected single %s cookie, got %+v", sessionCookieName, cookies)
	}

	// Authenticated GET / redirects straight to /app/home.
	authedRootReq := httptest.NewRequest(http.MethodGet, "/", nil)
	authedRootReq.AddCookie(cookies[0])
	authedRootRR := httptest.NewRecorder()
	handler.ServeHTTP(authedRootRR, authedRootReq)
	if authedRootRR.Code != http.StatusSeeOther || authedRootRR.Header().Get("Location") != "/app/home" {
		t.Fatalf("authenticated GET / got (%d, %q); want (303, /app/home)", authedRootRR.Code, authedRootRR.Header().Get("Location"))
	}

	// POST /logout clears the cookie and redirects to /.
	logoutReq := httptest.NewRequest(http.MethodPost, "/logout", nil)
	logoutReq.AddCookie(cookies[0])
	logoutRR := httptest.NewRecorder()
	handler.ServeHTTP(logoutRR, logoutReq)
	if logoutRR.Code != http.StatusSeeOther || logoutRR.Header().Get("Location") != "/" {
		t.Fatalf("POST /logout got (%d, %q); want (303, /)", logoutRR.Code, logoutRR.Header().Get("Location"))
	}
	logoutCookies := logoutRR.Result().Cookies()
	if len(logoutCookies) != 1 || logoutCookies[0].MaxAge != -1 {
		t.Fatalf("expected cleared cookie on logout, got %+v", logoutCookies)
	}
}

func TestPasscodeRateLimiterBlocksAfterMaxFailuresAndResetsOnSuccess(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	app := newPasscodeTestApp("correct-pass", false)
	app.auth.now = func() time.Time { return now }
	handler := app.routes()

	for i := 0; i < loginRateLimitMaxFailures; i++ {
		rr := submitPasscode(handler, "bad", "", "198.51.100.1:5000", "203.0.113.50")
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d; want 401", i+1, rr.Code)
		}
	}

	// Even the right passcode is blocked with 429 once the IP hits the threshold.
	blockedRR := submitPasscode(handler, "correct-pass", "", "198.51.100.1:5000", "203.0.113.50")
	if blockedRR.Code != http.StatusTooManyRequests {
		t.Fatalf("blocked attempt status = %d; want 429", blockedRR.Code)
	}
	if blockedRR.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429")
	}

	// Different X-Real-IP is unaffected and resets its own entry on success.
	otherRR := submitPasscode(handler, "correct-pass", "", "198.51.100.1:5000", "203.0.113.51")
	if otherRR.Code != http.StatusSeeOther {
		t.Fatalf("other IP status = %d; want 303", otherRR.Code)
	}

	// After the window expires, the previously blocked IP can log in again.
	now = now.Add(loginRateLimitWindow + time.Second)
	afterWindowRR := submitPasscode(handler, "correct-pass", "", "198.51.100.1:5000", "203.0.113.50")
	if afterWindowRR.Code != http.StatusSeeOther {
		t.Fatalf("post-window status = %d; want 303", afterWindowRR.Code)
	}
}

func TestPasscodeCrossOriginProtectionBlocksForeignPost(t *testing.T) {
	app := newPasscodeTestApp("correct-pass", false)
	handler := app.routes()

	for _, path := range []string{"/login", "/logout"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("passcode=correct-pass"))
		req.Host = "demboys.litts.xyz"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "https://evil.example.com")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("cross-site POST %s status = %d; want 403", path, rr.Code)
		}
	}
}

func TestSanitizeNextPathRejectsOpenRedirects(t *testing.T) {
	cases := map[string]string{
		"":                         "",
		"/":                        "",
		"/app":                     "/app",
		"/app/home":                "/app/home",
		"/app/drafts?id=sleeper:3": "/app/drafts?id=sleeper:3",
		"/app/players?pos=WR":      "/app/players?pos=WR",
		"//evil.example.com/app":   "",
		"https://evil.example.com": "",
		"/app\\evil":               "",
		"/app/home\r\nEvil: 1":     "",
		"/application":             "",
		"/login":                   "",
	}
	for input, want := range cases {
		if got := sanitizeNextPath(input); got != want {
			t.Fatalf("sanitizeNextPath(%q) = %q; want %q", input, got, want)
		}
	}
}

func TestDemoModeAndRobotsAndPrivateAPIGating(t *testing.T) {
	t.Run("private mode gates JSON league APIs and disallows robots", func(t *testing.T) {
		app := newPasscodeTestApp("secret", false)
		handler := app.routes()

		robotsRR := httptest.NewRecorder()
		handler.ServeHTTP(robotsRR, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
		if robotsRR.Code != http.StatusOK || !strings.Contains(robotsRR.Body.String(), "Disallow: /") {
			t.Fatalf("private /robots.txt = (%d, %q)", robotsRR.Code, robotsRR.Body.String())
		}

		for _, path := range []string{
			"/api/v1/leagues",
			"/api/v1/leagues/7/teams/42",
			"/v1/leagues",
			"/v1/leagues/7/teams/42",
		} {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
			if rr.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated %s status = %d; want 401", path, rr.Code)
			}
			if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("unauthenticated %s Content-Type = %q; want application/json", path, ct)
			}
		}
	})

	t.Run("demo mode bypasses auth, opens API, hides diagnostics, allows robots", func(t *testing.T) {
		app := newPasscodeTestApp("", true)
		app.teamByID = &teamByIDStub{}
		handler := app.routes()

		rootRR := httptest.NewRecorder()
		handler.ServeHTTP(rootRR, httptest.NewRequest(http.MethodGet, "/", nil))
		if rootRR.Code != http.StatusSeeOther || rootRR.Header().Get("Location") != "/app/home" {
			t.Fatalf("demo GET / = (%d, %q); want (303, /app/home)", rootRR.Code, rootRR.Header().Get("Location"))
		}
		if got := rootRR.Header().Get("X-Robots-Tag"); got != "" {
			t.Fatalf("demo mode should omit X-Robots-Tag, got %q", got)
		}

		robotsRR := httptest.NewRecorder()
		handler.ServeHTTP(robotsRR, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
		if robotsRR.Code != http.StatusOK || !strings.Contains(robotsRR.Body.String(), "Allow: /") {
			t.Fatalf("demo /robots.txt = (%d, %q)", robotsRR.Code, robotsRR.Body.String())
		}

		diagRR := httptest.NewRecorder()
		handler.ServeHTTP(diagRR, httptest.NewRequest(http.MethodGet, "/app/diagnostics/sleeper", nil))
		if diagRR.Code != http.StatusNotFound {
			t.Fatalf("demo /app/diagnostics/sleeper status = %d; want 404", diagRR.Code)
		}

		rulesRR := httptest.NewRecorder()
		handler.ServeHTTP(rulesRR, httptest.NewRequest(http.MethodGet, "/app/rules", nil))
		if rulesRR.Code != http.StatusOK {
			t.Fatalf("demo /app/rules status = %d; want 200", rulesRR.Code)
		}
		body := rulesRR.Body.String()
		if !strings.Contains(body, "Demo Mode") {
			t.Fatal("demo shell missing Demo Mode banner")
		}
		if strings.Contains(body, `action="/logout"`) {
			t.Fatal("demo shell should omit Logout form")
		}

		apiRR := httptest.NewRecorder()
		handler.ServeHTTP(apiRR, httptest.NewRequest(http.MethodGet, "/api/v1/leagues/7/teams/42", nil))
		if apiRR.Code != http.StatusNotFound {
			// Stub has LeagueID=0 vs 7, proving auth passed and handler ran.
			t.Fatalf("demo /api/v1/leagues/7/teams/42 status = %d; want 404 from handler (not 401)", apiRR.Code)
		}
	})
}
