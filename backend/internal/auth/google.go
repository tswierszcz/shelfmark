package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const googleIssuer = "https://accounts.google.com"
const flowCookieName = "shelfmark_google_flow"

var identityIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type GoogleConfig struct{ ClientID, ClientSecret, RedirectURL string }

func GoogleConfigFromEnv() (GoogleConfig, error) {
	c := GoogleConfig{os.Getenv("GOOGLE_OIDC_CLIENT_ID"), os.Getenv("GOOGLE_OIDC_CLIENT_SECRET"), os.Getenv("GOOGLE_OIDC_REDIRECT_URL")}
	if c.ClientID == "" && c.ClientSecret == "" && c.RedirectURL == "" {
		return c, nil
	}
	u, err := url.Parse(c.RedirectURL)
	local, _ := strconv.ParseBool(os.Getenv("GOOGLE_OIDC_ALLOW_LOCAL_HTTP"))
	validHTTP := err == nil && local && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
	if c.ClientID == "" || c.ClientSecret == "" || err != nil || u.Host == "" || (u.Scheme != "https" && !validHTTP) || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/api/auth/google/callback" {
		return GoogleConfig{}, errors.New("Google login requires client ID, secret and an HTTPS callback at /api/auth/google/callback")
	}
	return c, nil
}

type GoogleAuth struct {
	config   GoogleConfig
	store    *UsersStore
	issuer   string
	client   *http.Client
	mu       sync.Mutex
	provider *oidc.Provider
}

func NewGoogleAuth(config GoogleConfig, store *UsersStore) *GoogleAuth {
	return &GoogleAuth{config: config, store: store, issuer: googleIssuer, client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (g *GoogleAuth) enabled() bool { return g != nil && g.config.ClientID != "" }

// Discovery is lazy: an unavailable identity provider never prevents app boot.
// Its key cache uses a long-lived context and bounded HTTP client, not the first
// request's context, which would cancel verification on subsequent logins.
func (g *GoogleAuth) oidcProvider() (*oidc.Provider, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.provider != nil {
		return g.provider, nil
	}
	p, err := oidc.NewProvider(oidc.ClientContext(context.Background(), g.client), g.issuer)
	if err != nil {
		return nil, err
	}
	g.provider = p
	return p, nil
}

func (g *GoogleAuth) Providers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]bool{"google_enabled": g.enabled()})
}

func (g *GoogleAuth) cookie(w http.ResponseWriter, state string, age int) {
	u, _ := url.Parse(g.config.RedirectURL)
	http.SetCookie(w, &http.Cookie{Name: flowCookieName, Value: state, Path: "/api/auth/google", HttpOnly: true, Secure: u.Scheme == "https", SameSite: http.SameSiteLaxMode, MaxAge: age})
}

func (g *GoogleAuth) Begin(w http.ResponseWriter, r *http.Request) {
	if !g.enabled() {
		http.NotFound(w, r)
		return
	}
	location, err := g.authorizationURL(w, r, "", "")
	if err != nil {
		location = "/login?google=unavailable"
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func (g *GoogleAuth) authorizationURL(w http.ResponseWriter, r *http.Request, userID, sessionHash string) (string, error) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	p, err := g.oidcProvider()
	if err != nil {
		return "", err
	}
	state, nonce, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	if err = g.store.createOAuthFlow(r.Context(), state, nonce, verifier, userID, sessionHash); err != nil {
		return "", err
	}
	g.cookie(w, state, 600)
	c := oauth2.Config{ClientID: g.config.ClientID, ClientSecret: g.config.ClientSecret, RedirectURL: g.config.RedirectURL, Endpoint: p.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email"}}
	options := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)}
	if userID != "" {
		options = append(options, oauth2.SetAuthURLParam("prompt", "select_account"))
	}
	return c.AuthCodeURL(state, options...), nil
}

func (g *GoogleAuth) Callback(w http.ResponseWriter, r *http.Request) {
	if !g.enabled() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	fail := func() { http.Redirect(w, r, "/login?google=error", http.StatusSeeOther) }
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(flowCookieName)
	if err != nil || len(state) > 256 || len(state) < 32 || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		fail()
		return
	}
	flow, err := g.store.consumeOAuthFlow(r.Context(), state)
	if flow.UserID != "" {
		fail = func() { http.Redirect(w, r, "/users?google_link=error", http.StatusSeeOther) }
	}
	g.cookie(w, "", -1)
	if err != nil || r.URL.Query().Get("code") == "" || r.URL.Query().Get("error") != "" {
		fail()
		return
	}
	p, err := g.oidcProvider()
	if err != nil {
		fail()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, oauth2.HTTPClient, g.client)
	c := oauth2.Config{ClientID: g.config.ClientID, ClientSecret: g.config.ClientSecret, RedirectURL: g.config.RedirectURL, Endpoint: p.Endpoint()}
	token, err := c.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		fail()
		return
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		fail()
		return
	}
	id, err := p.Verifier(&oidc.Config{ClientID: g.config.ClientID, SupportedSigningAlgs: []string{"RS256"}}).Verify(ctx, raw)
	if err != nil || id.Subject == "" || len(id.Subject) > 255 || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(flow.Nonce)) != 1 {
		fail()
		return
	}
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
	}
	if id.Claims(&claims) != nil || !claims.Verified {
		fail()
		return
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 || strings.ContainsAny(email, "|\r\n") {
		fail()
		return
	}
	if flow.UserID != "" {
		session, sessionErr := VerifySession(r)
		targetID, hash, targetErr := g.store.localAdmin(ctx, session.Email)
		cookie, cookieErr := r.Cookie(SessionCookieName)
		if sessionErr != nil || session.ExternalIdentityID != "" || session.Role != RoleAdmin || targetErr != nil || targetID != flow.UserID || cookieErr != nil || subtle.ConstantTimeCompare([]byte(flow.SessionHash), []byte(flowHash(cookie.Value+"|"+hash))) != 1 {
			fail()
			return
		}
		if g.store.linkGoogle(ctx, targetID, g.issuer, id.Subject, email, hash, flow.LinkVersion) != nil {
			fail()
			return
		}
		http.Redirect(w, r, "/users?google_link=linked", http.StatusSeeOther)
		return
	}
	identity, err := g.store.ObserveIdentity(ctx, g.issuer, id.Subject, email)
	if err != nil {
		fail()
		return
	}
	ClearSession(w, r)
	if identity.Status != "approved" {
		status := "pending"
		if identity.Status == "denied" || identity.Status == "revoked" {
			status = "denied"
		}
		http.Redirect(w, r, "/access-request?status="+status, http.StatusSeeOther)
		return
	}
	if issueExternalSession(w, r, identity.UserEmail, identity.Role, identity.ID, identity.Revision) != nil {
		fail()
		return
	}
	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

func ListAccessRequestsHandler(store *UsersStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requests, err := store.ListAccessRequests(r.Context())
		if err != nil {
			writeUserError(w, r, 500, "could not list access requests", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(requests)
	}
}

func ReviewAccessHandler(store *UsersStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			scheme := "http"
			if requestIsHTTPS(r) {
				scheme = "https"
			}
			if err != nil || u.Scheme != scheme || !strings.EqualFold(u.Host, r.Host) {
				writeUserError(w, r, 403, "cross-origin review denied", nil)
				return
			}
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			writeUserError(w, r, 415, "JSON content type required", nil)
			return
		}
		id := r.PathValue("identityID")
		if !identityIDPattern.MatchString(id) {
			writeUserError(w, r, 400, "invalid request ID", nil)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var body struct {
			ExpectedStatus string `json:"expected_status"`
			Action         string `json:"action"`
			Role           Role   `json:"role"`
			Revision       int64  `json:"expected_revision"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			writeUserError(w, r, 400, "invalid request body", nil)
			return
		}
		if (body.Action != "approved" && body.Action != "denied" && body.Action != "revoked") || (body.Action == "approved" && body.Role != RoleViewer && body.Role != RoleArchitect) {
			writeUserError(w, r, 400, "choose approve, deny or revoke; approved roles are viewer or architect", nil)
			return
		}
		session, _ := SessionFromContext(r.Context())
		err = store.ReviewAccess(r.Context(), id, body.ExpectedStatus, body.Action, body.Role, session.Email, body.Revision)
		if errors.Is(err, ErrEmailTaken) {
			writeUserError(w, r, 409, "An account with this email already exists. Account linking requires a separate identity check.", nil)
			return
		}
		if errors.Is(err, ErrAccessConflict) {
			writeUserError(w, r, 409, "Access request changed. Refresh and review again.", nil)
			return
		}
		if err != nil {
			writeUserError(w, r, 500, "could not review access request", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
