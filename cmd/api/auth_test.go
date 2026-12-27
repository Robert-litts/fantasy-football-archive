package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/sessions"
	"golang.org/x/oauth2"
)

type failingSaveSessionStore struct {
	base    sessions.Store
	saveErr error
	getErr  error
}

func (s failingSaveSessionStore) Get(r *http.Request, name string) (*sessions.Session, error) {
	sess, err := s.base.Get(r, name)
	if sess != nil && s.saveErr != nil {
		wrapped := sessions.NewSession(s, name)
		wrapped.ID = sess.ID
		wrapped.Values = sess.Values
		wrapped.Options = sess.Options
		wrapped.IsNew = sess.IsNew
		sess = wrapped
	}
	if s.getErr != nil {
		return sess, s.getErr
	}
	return sess, err
}

func (s failingSaveSessionStore) New(r *http.Request, name string) (*sessions.Session, error) {
	sess, err := s.base.New(r, name)
	if sess != nil && s.saveErr != nil {
		wrapped := sessions.NewSession(s, name)
		wrapped.ID = sess.ID
		wrapped.Values = sess.Values
		wrapped.Options = sess.Options
		wrapped.IsNew = sess.IsNew
		sess = wrapped
	}
	return sess, err
}

func (s failingSaveSessionStore) Save(r *http.Request, w http.ResponseWriter, sess *sessions.Session) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	return s.base.Save(r, w, sess)
}

func TestDedupeScopesRemovesDuplicatesAndEnsuresDefaults(t *testing.T) {
	got := dedupeScopes([]string{"openid", "profile", "email"}, []string{"openid", " email ", "", "offline_access", "profile"})
	want := []string{"openid", "profile", "email", "offline_access"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dedupeScopes() = %#v; want %#v", got, want)
	}
}

func TestHandleAuthSavesStateAndHandlesSaveError(t *testing.T) {
	makeApp := func(store sessions.Store) *application {
		app := newTestApplication()
		app.sessionStore = store
		app.authManager = NewAuthManager()
		app.authManager.providers["auth0"] = &OIDCProvider{
			Name:     "auth0",
			ClientID: "client-id",
			Issuer:   "https://tenant.example.com/",
			Config: oauth2.Config{
				ClientID:    "client-id",
				RedirectURL: "https://app.example.com/auth/auth0/callback",
				Endpoint: oauth2.Endpoint{
					AuthURL: "https://tenant.example.com/authorize",
				},
			},
		}
		return app
	}

	t.Run("unknown provider returns 404", func(t *testing.T) {
		app := makeApp(sessions.NewCookieStore([]byte("test-session-key")))
		req := httptest.NewRequest(http.MethodGet, "/auth/unknown", nil)
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("got status %d; want 404", rr.Code)
		}
	})

	t.Run("valid provider redirects with saved state", func(t *testing.T) {
		store := sessions.NewCookieStore([]byte("test-session-key"))
		app := makeApp(store)
		req := httptest.NewRequest(http.MethodGet, "/auth/auth0", nil)
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusTemporaryRedirect {
			t.Fatalf("got status %d; want 307", rr.Code)
		}
		loc, err := url.Parse(rr.Header().Get("Location"))
		if err != nil {
			t.Fatalf("parse Location: %v", err)
		}
		redirectState := loc.Query().Get("state")
		if redirectState == "" {
			t.Fatal("missing state parameter on redirect URL")
		}
		cookies := rr.Result().Cookies()
		if len(cookies) == 0 {
			t.Fatal("expected session cookie to be set")
		}
		verifyReq := httptest.NewRequest(http.MethodGet, "/auth/auth0/callback", nil)
		for _, c := range cookies {
			verifyReq.AddCookie(c)
		}
		sess, err := store.Get(verifyReq, "auth-session")
		if err != nil {
			t.Fatalf("load session: %v", err)
		}
		if got, _ := sess.Values["state"].(string); got != redirectState {
			t.Fatalf("session state = %q; want %q", got, redirectState)
		}
	})

	t.Run("session save error returns 500", func(t *testing.T) {
		app := makeApp(failingSaveSessionStore{
			base:    sessions.NewCookieStore([]byte("test-session-key")),
			saveErr: errors.New("redis unavailable"),
		})
		req := httptest.NewRequest(http.MethodGet, "/auth/auth0", nil)
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("got status %d; want 500", rr.Code)
		}
	})
}

func TestHandleCallbackValidatesStateSingleUseDoesNotLogRawStateAndRedirectsHome(t *testing.T) {
	rawState := "super-secret-oauth-state-value"
	store := sessions.NewCookieStore([]byte("test-session-key"))
	var logBuf bytes.Buffer
	app := newTestApplication()
	app.logger = slog.New(slog.NewTextHandler(&logBuf, nil))
	app.sessionStore = store
	app.authManager = NewAuthManager()
	app.authManager.providers["auth0"] = &OIDCProvider{
		Name:     "auth0",
		ClientID: "client-id",
		Issuer:   "https://tenant.example.com/",
		exchangeClaims: func(context.Context, string) (oidcUserClaims, error) {
			return oidcUserClaims{
				Sub:   "user-123",
				Email: "alice@example.com",
				Name:  "Alice",
			}, nil
		},
	}

	makeStateCookies := func(state string) []*http.Cookie {
		r := httptest.NewRequest(http.MethodGet, "/auth/auth0", nil)
		w := httptest.NewRecorder()
		sess, _ := store.Get(r, "auth-session")
		sess.Values["state"] = state
		if err := sess.Save(r, w); err != nil {
			t.Fatalf("save state cookie: %v", err)
		}
		return w.Result().Cookies()
	}

	t.Run("missing or mismatched state returns 401 and does not log raw state", func(t *testing.T) {
		logBuf.Reset()
		req := httptest.NewRequest(http.MethodGet, "/auth/auth0/callback?state="+url.QueryEscape(rawState)+"&code=abc", nil)
		for _, c := range makeStateCookies("different-state") {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("got status %d; want 401", rr.Code)
		}
		if strings.Contains(logBuf.String(), rawState) {
			t.Fatalf("logs leaked raw oauth state: %s", logBuf.String())
		}
	})

	t.Run("valid callback clears state sets session redirects to /app/home and blocks replay", func(t *testing.T) {
		logBuf.Reset()
		cookies := makeStateCookies(rawState)
		req := httptest.NewRequest(http.MethodGet, "/auth/auth0/callback?state="+url.QueryEscape(rawState)+"&code=valid-code", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("got status %d; want 303 (body: %s)", rr.Code, rr.Body.String())
		}
		if got := rr.Header().Get("Location"); got != "/app/home" {
			t.Fatalf("Location = %q; want /app/home", got)
		}
		if strings.Contains(logBuf.String(), rawState) {
			t.Fatalf("logs leaked raw oauth state: %s", logBuf.String())
		}

		updatedCookies := rr.Result().Cookies()
		verifyReq := httptest.NewRequest(http.MethodGet, "/app/home", nil)
		for _, c := range updatedCookies {
			verifyReq.AddCookie(c)
		}
		sess, err := store.Get(verifyReq, "auth-session")
		if err != nil {
			t.Fatalf("load session: %v", err)
		}
		if _, hasState := sess.Values["state"]; hasState {
			t.Fatalf("expected oauth state to be deleted after use, got %v", sess.Values["state"])
		}
		if authed, _ := sess.Values["authenticated"].(bool); !authed {
			t.Fatalf("expected authenticated=true in session")
		}

		// Replaying the same state with the updated session cookie must fail with 401.
		replayReq := httptest.NewRequest(http.MethodGet, "/auth/auth0/callback?state="+url.QueryEscape(rawState)+"&code=valid-code", nil)
		for _, c := range updatedCookies {
			replayReq.AddCookie(c)
		}
		replayRR := httptest.NewRecorder()
		app.routes().ServeHTTP(replayRR, replayReq)
		if replayRR.Code != http.StatusUnauthorized {
			t.Fatalf("replay got status %d; want 401", replayRR.Code)
		}
	})

	t.Run("session save error returns 500", func(t *testing.T) {
		baseStore := sessions.NewCookieStore([]byte("test-session-key"))
		app.sessionStore = failingSaveSessionStore{
			base:    baseStore,
			saveErr: errors.New("redis write failed"),
		}
		seedReq := httptest.NewRequest(http.MethodGet, "/auth/auth0", nil)
		seedRR := httptest.NewRecorder()
		sess, _ := baseStore.Get(seedReq, "auth-session")
		sess.Values["state"] = rawState
		_ = sess.Save(seedReq, seedRR)

		req := httptest.NewRequest(http.MethodGet, "/auth/auth0/callback?state="+url.QueryEscape(rawState)+"&code=valid-code", nil)
		for _, c := range seedRR.Result().Cookies() {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusInternalServerError {
			t.Fatalf("got status %d; want 500", rr.Code)
		}
	})

	// Silence unused import guard if logger is swapped later.
	_ = io.Discard
}

func TestHandleLogoutClearsSessionAndUsesProviderConfig(t *testing.T) {
	t.Run("uses configured provider issuer and client id without env vars", func(t *testing.T) {
		t.Setenv("AUTH0_DOMAIN", "wrong-env-domain.example.com")
		t.Setenv("AUTH0_CLIENT_ID", "wrong-env-client")

		store := sessions.NewCookieStore([]byte("test-session-key"))
		app := newTestApplication()
		app.sessionStore = store
		app.config.auth.baseCallbackURL = "https://archive.example.com"
		app.config.auth.providers = map[string]ProviderConfig{
			"auth0": {
				Name:     "auth0",
				ClientID: "cfg-client-id",
				ExtraConfig: map[string]string{
					"issuer": "https://cfg-tenant.example.com/",
				},
			},
		}

		seedReq := httptest.NewRequest(http.MethodGet, "/", nil)
		seedRR := httptest.NewRecorder()
		sess, _ := store.Get(seedReq, "auth-session")
		sess.Values["authenticated"] = true
		_ = sess.Save(seedReq, seedRR)

		req := httptest.NewRequest(http.MethodGet, "/auth/auth0/logout", nil)
		for _, c := range seedRR.Result().Cookies() {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)

		if rr.Code != http.StatusSeeOther {
			t.Fatalf("got status %d; want 303", rr.Code)
		}
		want := "https://cfg-tenant.example.com/oidc/logout?client_id=cfg-client-id&post_logout_redirect_uri=https%3A%2F%2Farchive.example.com"
		if got := rr.Header().Get("Location"); got != want {
			t.Fatalf("Location = %q; want %q", got, want)
		}
		verifyReq := httptest.NewRequest(http.MethodGet, "/", nil)
		for _, c := range rr.Result().Cookies() {
			verifyReq.AddCookie(c)
		}
		afterSess, _ := store.Get(verifyReq, "auth-session")
		if authed, _ := afterSess.Values["authenticated"].(bool); authed {
			t.Fatal("expected session authenticated flag to be cleared")
		}
	})

	t.Run("falls back to root when issuer or client id unset", func(t *testing.T) {
		app := newTestApplication()
		app.config.auth.baseCallbackURL = "https://archive.example.com"
		app.config.auth.providers = map[string]ProviderConfig{
			"auth0": {Name: "auth0", ExtraConfig: map[string]string{"issuer": "https://"}},
		}
		req := httptest.NewRequest(http.MethodGet, "/auth/auth0/logout", nil)
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/" {
			t.Fatalf("got (%d, %q); want (303, /)", rr.Code, rr.Header().Get("Location"))
		}
	})

	t.Run("unknown provider returns 404", func(t *testing.T) {
		app := newTestApplication()
		req := httptest.NewRequest(http.MethodGet, "/auth/unknown/logout", nil)
		rr := httptest.NewRecorder()
		app.routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("got status %d; want 404", rr.Code)
		}
	})
}

func TestOIDCProviderFullFlowWithLocalIssuer(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	const kid = "test-kid-1"
	const clientID = "local-client-id"
	const clientSecret = "local-client-secret"

	var mu sync.Mutex
	codes := make(map[string]bool)
	var oidcSrv *httptest.Server
	oidcSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := oidcSrv.URL
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                                issuer,
				"authorization_endpoint":                issuer + "/authorize",
				"token_endpoint":                        issuer + "/oauth/token",
				"jwks_uri":                              issuer + "/jwks",
				"end_session_endpoint":                  issuer + "/oidc/logout",
				"id_token_signing_alg_values_supported": []string{"RS256"},
				"response_types_supported":              []string{"code"},
				"subject_types_supported":               []string{"public"},
			})
		case "/jwks":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA",
					"kid": kid,
					"alg": "RS256",
					"use": "sig",
					"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
				}},
			})
		case "/authorize":
			redirectURI := r.URL.Query().Get("redirect_uri")
			state := r.URL.Query().Get("state")
			code := "code-123"
			mu.Lock()
			codes[code] = true
			mu.Unlock()
			u, _ := url.Parse(redirectURI)
			q := u.Query()
			q.Set("code", code)
			q.Set("state", state)
			u.RawQuery = q.Encode()
			http.Redirect(w, r, u.String(), http.StatusFound)
		case "/oauth/token":
			_ = r.ParseForm()
			code := r.Form.Get("code")
			mu.Lock()
			valid := codes[code]
			delete(codes, code)
			mu.Unlock()
			if !valid {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			now := time.Now().Unix()
			hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": kid})
			claims, _ := json.Marshal(map[string]any{
				"iss":   issuer,
				"aud":   clientID,
				"sub":   "oidc-user-1",
				"email": "tester@example.local",
				"name":  "Local Tester",
				"iat":   now,
				"exp":   now + 3600,
			})
			signingInput := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(claims)
			sum := sha256.Sum256([]byte(signingInput))
			sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
			if err != nil {
				t.Fatalf("SignPKCS1v15: %v", err)
			}
			idToken := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-123",
				"token_type":   "Bearer",
				"expires_in":   3600,
				"id_token":     idToken,
			})
		case "/oidc/logout":
			http.Redirect(w, r, r.URL.Query().Get("post_logout_redirect_uri"), http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer oidcSrv.Close()

	app := newTestApplication()
	app.sessionStore = sessions.NewCookieStore([]byte("oidc-flow-test-key"))
	app.authManager = NewAuthManager()
	app.config.auth.baseCallbackURL = "http://127.0.0.1:4000"
	provCfg := ProviderConfig{
		Name:            "auth0",
		ClientID:        clientID,
		ClientSecret:    clientSecret,
		Scopes:          []string{"openid", "profile", "email"},
		BaseCallbackURL: app.config.auth.baseCallbackURL,
		ExtraConfig:     map[string]string{"issuer": oidcSrv.URL},
	}
	app.config.auth.providers = map[string]ProviderConfig{"auth0": provCfg}
	if err := app.authManager.RegisterProvider(context.Background(), provCfg); err != nil {
		t.Fatalf("RegisterProvider: %v", err)
	}
	handler := app.routes()

	// Step 1: /auth/auth0 redirects to local mock /authorize with state and sets cookie.
	authReq := httptest.NewRequest(http.MethodGet, "/auth/auth0", nil)
	authRR := httptest.NewRecorder()
	handler.ServeHTTP(authRR, authReq)
	if authRR.Code != http.StatusTemporaryRedirect {
		t.Fatalf("/auth/auth0 status = %d; want 307", authRR.Code)
	}
	authzResp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(authRR.Header().Get("Location"))
	if err != nil {
		t.Fatalf("GET mock /authorize: %v", err)
	}
	_ = authzResp.Body.Close()
	if authzResp.StatusCode != http.StatusFound {
		t.Fatalf("mock /authorize status = %d; want 302", authzResp.StatusCode)
	}

	// Step 2: /auth/auth0/callback exchanges code, verifies RS256 ID token, sets authenticated session.
	cbURL, _ := url.Parse(authzResp.Header.Get("Location"))
	cbReq := httptest.NewRequest(http.MethodGet, cbURL.RequestURI(), nil)
	for _, c := range authRR.Result().Cookies() {
		cbReq.AddCookie(c)
	}
	cbRR := httptest.NewRecorder()
	handler.ServeHTTP(cbRR, cbReq)
	if cbRR.Code != http.StatusSeeOther || cbRR.Header().Get("Location") != "/app/home" {
		t.Fatalf("callback = (%d, %q); want (303, /app/home) body=%s", cbRR.Code, cbRR.Header().Get("Location"), cbRR.Body.String())
	}

	// Step 3: /auth/auth0/logout clears session and redirects to mock /oidc/logout.
	logoutReq := httptest.NewRequest(http.MethodGet, "/auth/auth0/logout", nil)
	for _, c := range cbRR.Result().Cookies() {
		logoutReq.AddCookie(c)
	}
	logoutRR := httptest.NewRecorder()
	handler.ServeHTTP(logoutRR, logoutReq)
	wantLogout := oidcSrv.URL + "/oidc/logout?client_id=" + clientID + "&post_logout_redirect_uri=" + url.QueryEscape(app.config.auth.baseCallbackURL)
	if logoutRR.Code != http.StatusSeeOther || logoutRR.Header().Get("Location") != wantLogout {
		t.Fatalf("logout = (%d, %q); want (303, %q)", logoutRR.Code, logoutRR.Header().Get("Location"), wantLogout)
	}
}
