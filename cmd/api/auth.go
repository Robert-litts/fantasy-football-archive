package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type oidcUserClaims struct {
	Email    string `json:"email"`
	Sub      string `json:"sub"`
	Name     string `json:"name"`
	Nickname string `json:"nickname"`
}

type OIDCProvider struct {
	Provider       *oidc.Provider
	Config         oauth2.Config
	Verifier       *oidc.IDTokenVerifier
	Name           string
	ClientID       string
	ClientSecret   string
	Issuer         string
	exchangeClaims func(context.Context, string) (oidcUserClaims, error)
}

func (p *OIDCProvider) exchangeAndVerify(ctx context.Context, code string) (oidcUserClaims, error) {
	if p.exchangeClaims != nil {
		return p.exchangeClaims(ctx, code)
	}

	oauth2Token, err := p.Config.Exchange(ctx, code)
	if err != nil {
		return oidcUserClaims{}, err
	}

	rawIDToken, ok := oauth2Token.Extra("id_token").(string)
	if !ok {
		return oidcUserClaims{}, errors.New("no id_token in token response")
	}

	idToken, err := p.Verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return oidcUserClaims{}, err
	}

	var claims oidcUserClaims
	if err := idToken.Claims(&claims); err != nil {
		return oidcUserClaims{}, err
	}
	return claims, nil
}

type AuthManager struct {
	providers map[string]*OIDCProvider
	mu        sync.RWMutex
}

func NewAuthManager() *AuthManager {
	return &AuthManager{
		providers: make(map[string]*OIDCProvider),
		mu:        sync.RWMutex{},
	}
}

func dedupeScopes(base, extra []string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, group := range [][]string{base, extra} {
		for _, scope := range group {
			scope = strings.TrimSpace(scope)
			if scope == "" {
				continue
			}
			if _, ok := seen[scope]; ok {
				continue
			}
			seen[scope] = struct{}{}
			out = append(out, scope)
		}
	}
	return out
}

func (am *AuthManager) RegisterProvider(ctx context.Context, config ProviderConfig) error {

	if am == nil {
		return fmt.Errorf("AuthManager is nil")
	}
	if am.providers == nil {
		am.providers = make(map[string]*OIDCProvider)
	}
	am.mu.Lock()
	defer am.mu.Unlock()

	provider, err := oidc.NewProvider(ctx, config.ExtraConfig["issuer"])
	if err != nil {
		return fmt.Errorf("failed to initialize provider: %w", err)
	}

	oidcConfig := &oidc.Config{
		ClientID: config.ClientID,
	}

	// Configure the OAuth2 config
	oauth2Config := oauth2.Config{
		ClientID:     config.ClientID,
		ClientSecret: config.ClientSecret,
		RedirectURL:  fmt.Sprintf("%s/auth/%s/callback", config.BaseCallbackURL, config.Name),
		Endpoint:     provider.Endpoint(),
		Scopes:       dedupeScopes([]string{oidc.ScopeOpenID, "profile", "email"}, config.Scopes),
	}

	am.providers[config.Name] = &OIDCProvider{
		Provider:     provider,
		Config:       oauth2Config,
		Verifier:     provider.Verifier(oidcConfig),
		Name:         config.Name,
		ClientID:     config.ClientID,
		ClientSecret: config.ClientSecret,
		Issuer:       config.ExtraConfig["issuer"],
	}

	return nil
}

func generateState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(b), nil
}

func (a *application) HandleAuth(w http.ResponseWriter, r *http.Request) {
	if a.authManager == nil {
		a.serverErrorResponse(w, r, errors.New("auth manager is not configured"))
		return
	}

	provider, err := a.readProviderParam(r)
	if err != nil {
		a.notFoundResponse(w, r)
		return
	}

	a.authManager.mu.RLock()
	p, exists := a.authManager.providers[provider]
	a.authManager.mu.RUnlock()

	if !exists {
		a.notFoundResponse(w, r)
		return
	}

	state, err := generateState()
	if err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}

	// Store state in session
	session, err := a.sessionStore.Get(r, "auth-session")
	if err != nil {
		a.logger.Warn("failed to load session during auth initiation", "error", err)
	}
	if session == nil {
		a.serverErrorResponse(w, r, errors.New("failed to initialize session"))
		return
	}
	session.Values["state"] = state
	if err := session.Save(r, w); err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}

	authURL := p.Config.AuthCodeURL(state)
	http.Redirect(w, r, authURL, http.StatusTemporaryRedirect)
}

func (a *application) HandleCallback(w http.ResponseWriter, r *http.Request) {
	if a.authManager == nil {
		a.serverErrorResponse(w, r, errors.New("auth manager is not configured"))
		return
	}

	provider, err := a.readProviderParam(r)
	if err != nil {
		a.notFoundResponse(w, r)
		return
	}

	gotState := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	a.logger.Info("auth callback received",
		"provider", provider,
		"has_state", gotState != "",
		"has_code", code != "")

	a.authManager.mu.RLock()
	p, exists := a.authManager.providers[provider]
	a.authManager.mu.RUnlock()

	if !exists {
		a.logger.Error("provider not found", "provider", provider)
		a.notFoundResponse(w, r)
		return
	}

	// Verify state using constant-time comparison and enforce single-use.
	session, err := a.sessionStore.Get(r, "auth-session")
	if err != nil {
		a.logger.Warn("failed to load session during auth callback", "error", err)
	}
	if session == nil {
		a.invalidAuthenticationTokenResponse(w, r)
		return
	}
	expectedState, ok := session.Values["state"].(string)
	if !ok || expectedState == "" || gotState == "" || subtle.ConstantTimeCompare([]byte(gotState), []byte(expectedState)) != 1 {
		a.invalidAuthenticationTokenResponse(w, r)
		return
	}
	delete(session.Values, "state")

	if code == "" {
		if saveErr := session.Save(r, w); saveErr != nil {
			a.logger.Warn("failed to clear used oauth state", "error", saveErr)
		}
		a.invalidAuthenticationTokenResponse(w, r)
		return
	}

	// Exchange code for token and verify ID token claims.
	claims, err := p.exchangeAndVerify(r.Context(), code)
	if err != nil {
		if saveErr := session.Save(r, w); saveErr != nil {
			a.logger.Warn("failed to clear used oauth state", "error", saveErr)
		}
		a.logger.Error("token exchange failed",
			"error", err,
			"provider", provider,
			"error_type", fmt.Sprintf("%T", err))

		var oauthError *oauth2.RetrieveError
		if errors.As(err, &oauthError) {
			a.logger.Error("oauth2 retrieve error details",
				"status_code", oauthError.Response.StatusCode,
				"body", string(oauthError.Body))
		}
		a.serverErrorResponse(w, r, err)
		return
	}

	// Store user info in session
	session.Values["user_id"] = claims.Sub
	session.Values["email"] = claims.Email
	session.Values["name"] = claims.Name
	session.Values["provider"] = provider
	session.Values["authenticated"] = true
	if err := session.Save(r, w); err != nil {
		a.serverErrorResponse(w, r, err)
		return
	}

	http.Redirect(w, r, "/app/home", http.StatusSeeOther)
}

func (a *application) lookupProviderLogoutConfig(provider string) (issuer, clientID string, ok bool) {
	if cfg, exists := a.config.auth.providers[provider]; exists {
		return strings.TrimRight(strings.TrimSpace(cfg.ExtraConfig["issuer"]), "/"), strings.TrimSpace(cfg.ClientID), true
	}
	if a.authManager != nil {
		a.authManager.mu.RLock()
		p, exists := a.authManager.providers[provider]
		a.authManager.mu.RUnlock()
		if exists {
			return strings.TrimRight(strings.TrimSpace(p.Issuer), "/"), strings.TrimSpace(p.ClientID), true
		}
	}
	return "", "", false
}

func (a *application) HandleLogout(w http.ResponseWriter, r *http.Request) {
	provider, err := a.readProviderParam(r)
	if err != nil {
		a.notFoundResponse(w, r)
		return
	}

	issuer, clientID, exists := a.lookupProviderLogoutConfig(provider)
	if !exists {
		a.notFoundResponse(w, r)
		return
	}

	session, err := a.sessionStore.Get(r, "auth-session")
	if err != nil {
		a.logger.Warn("failed to load session during logout", "error", err)
	}
	if session != nil {
		session.Values = map[interface{}]interface{}{}
		session.Options.MaxAge = -1
		if err := session.Save(r, w); err != nil {
			a.logger.Error("failed to clear session during logout", "error", err)
		}
	}

	postLogoutRedirectURI := strings.TrimSpace(a.config.auth.baseCallbackURL)
	if issuer == "" || issuer == "https://" || issuer == "http://" || clientID == "" || postLogoutRedirectURI == "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	logoutURL := fmt.Sprintf(
		"%s/oidc/logout?client_id=%s&post_logout_redirect_uri=%s",
		issuer,
		url.QueryEscape(clientID),
		url.QueryEscape(postLogoutRedirectURI),
	)

	http.Redirect(w, r, logoutURL, http.StatusSeeOther)
}
