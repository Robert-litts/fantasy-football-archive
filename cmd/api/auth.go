package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Robert-litts/fantasy-football-archive/templates"
)

const (
	sessionCookieName         = "ffa_session"
	sessionCookieVersion      = "v1"
	defaultSessionMaxAge      = 90 * 24 * time.Hour
	loginRateLimitMaxFailures = 10
	loginRateLimitWindow      = 15 * time.Minute
	loginRateLimitMaxIPs      = 4096
)

type rateLimitEntry struct {
	failures []time.Time
}

type loginRateLimiter struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	maxIPs      int
	entries     map[string]rateLimitEntry
}

func newLoginRateLimiter(maxFailures int, window time.Duration, maxIPs int) *loginRateLimiter {
	return &loginRateLimiter{
		maxFailures: maxFailures,
		window:      window,
		maxIPs:      maxIPs,
		entries:     make(map[string]rateLimitEntry),
	}
}

func (l *loginRateLimiter) pruneEntry(ip string, cutoff time.Time) []time.Time {
	entry, ok := l.entries[ip]
	if !ok {
		return nil
	}
	kept := entry.failures[:0]
	for _, ts := range entry.failures {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(l.entries, ip)
		return nil
	}
	entry.failures = kept
	l.entries[ip] = entry
	return kept
}

func (l *loginRateLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-l.window)
	failures := l.pruneEntry(ip, cutoff)
	return len(failures) < l.maxFailures
}

func (l *loginRateLimiter) recordFailure(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-l.window)
	failures := l.pruneEntry(ip, cutoff)
	if failures == nil && len(l.entries) >= l.maxIPs {
		// Sweep expired entries first; if still full, evict the stalest IP.
		for k := range l.entries {
			l.pruneEntry(k, cutoff)
		}
		if len(l.entries) >= l.maxIPs {
			var oldestIP string
			var oldestTime time.Time
			for k, v := range l.entries {
				latest := v.failures[len(v.failures)-1]
				if oldestIP == "" || latest.Before(oldestTime) {
					oldestIP = k
					oldestTime = latest
				}
			}
			if oldestIP != "" {
				delete(l.entries, oldestIP)
			}
		}
	}
	failures = append(failures, now)
	l.entries[ip] = rateLimitEntry{failures: failures}
}

func (l *loginRateLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, ip)
}

func extractClientIP(r *http.Request) string {
	if raw := strings.TrimSpace(r.Header.Get("X-Real-IP")); raw != "" {
		if parsed := net.ParseIP(raw); parsed != nil {
			return parsed.String()
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

type passcodeAuth struct {
	passcodeHash [32]byte
	signingKey   [32]byte
	ttl          time.Duration
	secure       bool
	now          func() time.Time
	limiter      *loginRateLimiter
	crossOrigin  *http.CrossOriginProtection
}

func newPasscodeAuth(passcode string, ttl time.Duration, secure bool) *passcodeAuth {
	trimmed := strings.TrimSpace(passcode)
	if ttl <= 0 {
		ttl = defaultSessionMaxAge
	}
	return &passcodeAuth{
		passcodeHash: sha256.Sum256([]byte(trimmed)),
		signingKey:   sha256.Sum256([]byte("ff-archive-passcode-v1:" + trimmed)),
		ttl:          ttl,
		secure:       secure,
		now:          time.Now,
		limiter:      newLoginRateLimiter(loginRateLimitMaxFailures, loginRateLimitWindow, loginRateLimitMaxIPs),
		crossOrigin:  http.NewCrossOriginProtection(),
	}
}

func (a *passcodeAuth) currentTime() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *passcodeAuth) verifyPasscode(candidate string) bool {
	sum := sha256.Sum256([]byte(strings.TrimSpace(candidate)))
	return subtle.ConstantTimeCompare(sum[:], a.passcodeHash[:]) == 1
}

func (a *passcodeAuth) sign(payload string) string {
	mac := hmac.New(sha256.New, a.signingKey[:])
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *passcodeAuth) issueCookie() *http.Cookie {
	exp := a.currentTime().UTC().Add(a.ttl)
	payload := sessionCookieVersion + "." + strconv.FormatInt(exp.Unix(), 10)
	sig := a.sign(payload)
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    payload + "." + sig,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(a.ttl / time.Second),
		Expires:  exp,
	}
}

func (a *passcodeAuth) clearCookie() *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	}
}

func (a *passcodeAuth) isAuthenticated(r *http.Request) bool {
	if a == nil {
		return false
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 3 || parts[0] != sessionCookieVersion {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || expUnix <= a.currentTime().UTC().Unix() {
		return false
	}
	gotSig, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	payload := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, a.signingKey[:])
	mac.Write([]byte(payload))
	wantSig := mac.Sum(nil)
	return hmac.Equal(gotSig, wantSig)
}

func sanitizeNextPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "\\\r\n") {
		return ""
	}
	if trimmed != "/app" && !strings.HasPrefix(trimmed, "/app/") {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return ""
	}
	if parsed.Path != "/app" && !strings.HasPrefix(parsed.Path, "/app/") {
		return ""
	}
	return trimmed
}

func loginRedirectTarget(r *http.Request) string {
	if r.Method != http.MethodGet {
		return "/"
	}
	if r.URL.Path == "/app" || r.URL.Path == "/app/home" || strings.HasPrefix(r.URL.Path, "/app/fragments/") {
		return "/"
	}
	safeNext := sanitizeNextPath(r.URL.RequestURI())
	if safeNext == "" {
		return "/"
	}
	return "/?next=" + url.QueryEscape(safeNext)
}

func (app *application) renderLoginPage(w http.ResponseWriter, r *http.Request, status int, errorMsg, nextPath string) {
	var buf bytes.Buffer
	if err := templates.Login(errorMsg, nextPath).Render(r.Context(), &buf); err != nil {
		app.serverErrorResponse(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (app *application) loginHandler(w http.ResponseWriter, r *http.Request) {
	if app.config.demoMode || app.isAuthenticated(r) {
		http.Redirect(w, r, "/app/home", http.StatusSeeOther)
		return
	}
	nextPath := sanitizeNextPath(r.URL.Query().Get("next"))
	app.renderLoginPage(w, r, http.StatusOK, "", nextPath)
}

func (app *application) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if app.config.demoMode {
		http.Redirect(w, r, "/app/home", http.StatusSeeOther)
		return
	}
	if app.auth == nil {
		app.serverErrorResponse(w, r, errors.New("passcode authentication is not configured"))
		return
	}
	if err := app.auth.crossOrigin.Check(r); err != nil {
		app.errorResponse(w, r, http.StatusForbidden, "cross-origin request blocked")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		app.renderLoginPage(w, r, http.StatusBadRequest, "Invalid login request.", "")
		return
	}

	nextPath := sanitizeNextPath(r.FormValue("next"))
	passcode := r.FormValue("passcode")
	ip := extractClientIP(r)
	now := app.auth.currentTime()

	if !app.auth.limiter.allow(ip, now) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginRateLimitWindow/time.Second)))
		app.renderLoginPage(w, r, http.StatusTooManyRequests, "Too many failed attempts. Please wait a few minutes and try again.", nextPath)
		return
	}

	if !app.auth.verifyPasscode(passcode) {
		app.auth.limiter.recordFailure(ip, now)
		if app.logger != nil {
			app.logger.Warn("failed league passcode login attempt", "client_ip", ip)
		}
		app.renderLoginPage(w, r, http.StatusUnauthorized, "Incorrect league passcode.", nextPath)
		return
	}

	app.auth.limiter.reset(ip)
	http.SetCookie(w, app.auth.issueCookie())

	target := "/app/home"
	if nextPath != "" {
		target = nextPath
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (app *application) handleLogout(w http.ResponseWriter, r *http.Request) {
	if app.config.demoMode {
		http.Redirect(w, r, "/app/home", http.StatusSeeOther)
		return
	}
	if app.auth != nil {
		if err := app.auth.crossOrigin.Check(r); err != nil {
			app.errorResponse(w, r, http.StatusForbidden, "cross-origin request blocked")
			return
		}
		http.SetCookie(w, app.auth.clearCookie())
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (app *application) robotsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if app.config.demoMode {
		_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
		return
	}
	_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
}
