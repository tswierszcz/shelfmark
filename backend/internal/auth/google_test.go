package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

type oidcCode struct{ nonce, challenge, fault string }
type testOIDC struct {
	server                     *httptest.Server
	key, other                 *rsa.PrivateKey
	mu                         sync.Mutex
	codes                      map[string]oidcCode
	fault, lastCode, lastState string
	tokenCalls                 int
}

func newTestOIDC(t *testing.T) *testOIDC {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &testOIDC{key: key, other: other, codes: map[string]oidcCode{}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{"issuer": f.server.URL, "authorization_endpoint": f.server.URL + "/authorize", "token_endpoint": f.server.URL + "/token", "jwks_uri": f.server.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/keys":
			json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test-key", Algorithm: "RS256", Use: "sig"}}})
		case "/authorize":
			q := r.URL.Query()
			if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("scope") != "openid email" {
				http.Error(w, "invalid authorization", 400)
				return
			}
			code := oauth2.GenerateVerifier()
			f.mu.Lock()
			f.codes[code] = oidcCode{q.Get("nonce"), q.Get("code_challenge"), f.fault}
			f.lastCode = code
			f.lastState = q.Get("state")
			f.mu.Unlock()
			u, _ := url.Parse(q.Get("redirect_uri"))
			u.RawQuery = url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
			http.Redirect(w, r, u.String(), http.StatusSeeOther)
		case "/token":
			r.ParseForm()
			f.mu.Lock()
			f.tokenCalls++
			c, ok := f.codes[r.Form.Get("code")]
			delete(f.codes, r.Form.Get("code"))
			f.mu.Unlock()
			id, secret, hasBasic := r.BasicAuth()
			if !hasBasic {
				id = r.Form.Get("client_id")
				secret = r.Form.Get("client_secret")
			}
			if !ok || id != "test-client" || secret != "test-secret" || oauth2.S256ChallengeFromVerifier(r.Form.Get("code_verifier")) != c.challenge {
				http.Error(w, "bad exchange", 400)
				return
			}
			claims := map[string]any{"iss": f.server.URL, "aud": "test-client", "sub": "google-subject-1", "email": "new@example.test", "email_verified": true, "nonce": c.nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
			signingKey := key
			switch c.fault {
			case "audience":
				claims["aud"] = "other-client"
			case "issuer":
				claims["iss"] = "https://other.invalid"
			case "expired":
				claims["exp"] = time.Now().Add(-time.Hour).Unix()
			case "future":
				claims["iat"] = time.Now().Add(time.Hour).Unix()
			case "nonce":
				claims["nonce"] = "wrong"
			case "unverified":
				claims["email_verified"] = false
			case "signature":
				signingKey = other
			}
			signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: signingKey}, (&jose.SignerOptions{}).WithHeader("kid", "test-key"))
			if err != nil {
				t.Error(err)
				return
			}
			raw, _ := json.Marshal(claims)
			signed, err := signer.Sign(raw)
			if err != nil {
				t.Error(err)
				return
			}
			jwt, _ := signed.CompactSerialize()
			json.NewEncoder(w).Encode(map[string]any{"access_token": "local-fake-access-token", "token_type": "Bearer", "id_token": jwt, "expires_in": 3600})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

type googleHarness struct {
	store    *UsersStore
	google   *GoogleAuth
	provider *testOIDC
	server   *httptest.Server
}

func newGoogleHarness(t *testing.T) *googleHarness {
	return newGoogleHarnessUI(t, false)
}
func newGoogleHarnessUI(t *testing.T, serveUI bool) *googleHarness {
	t.Helper()
	t.Setenv("SESSION_SECRET", "google-tests-session-secret")
	store := NewUsersStore(startTestPostgres(t))
	provider := newTestOIDC(t)
	mux := http.NewServeMux()
	webDir, err := filepath.Abs("../../../web/build/client")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveUI && !strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/write" {
			if strings.HasPrefix(r.URL.Path, "/assets/") {
				http.FileServer(http.Dir(webDir)).ServeHTTP(w, r)
				return
			}
			http.ServeFile(w, r, filepath.Join(webDir, "index.html"))
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	g := NewGoogleAuth(GoogleConfig{"test-client", "test-secret", server.URL + "/api/auth/google/callback"}, store)
	g.issuer = provider.server.URL
	mux.HandleFunc("GET /api/auth/google", g.Begin)
	mux.HandleFunc("GET /api/auth/google/callback", g.Callback)
	mux.HandleFunc("GET /api/auth/providers", g.Providers)
	mux.Handle("GET /api/auth/google/link", RequireRoleWithStore(store, RoleAdmin)(g.LinkStatus))
	mux.Handle("POST /api/auth/google/link", RequireRoleWithStore(store, RoleAdmin)(g.LinkBegin))
	mux.Handle("POST /api/auth/google/unlink", RequireRoleWithStore(store, RoleAdmin)(g.Unlink))
	mux.Handle("DELETE /api/users/{userID}", RequireRoleWithStore(store, RoleAdmin)(DeleteUserHandler(store)))
	mux.Handle("POST /api/users", RequireRoleWithStore(store, RoleAdmin)(CreateUserHandler(store)))
	mux.Handle("GET /api/users", RequireRoleWithStore(store, RoleAdmin)(ListUsersHandler(store)))
	mux.Handle("GET /api/me", RequireRoleWithStore(store, RoleViewer, RoleArchitect, RoleAdmin)(MeHandler()))
	mux.Handle("GET /api/access-requests", RequireRoleWithStore(store, RoleAdmin)(ListAccessRequestsHandler(store)))
	mux.Handle("POST /api/access-requests/{identityID}/review", RequireRoleWithStore(store, RoleAdmin)(ReviewAccessHandler(store)))
	mux.Handle("POST /api/login", LoginHandler(store))
	mux.HandleFunc("POST /api/logout", LogoutHandler())
	mux.Handle("POST /write", RequireRoleWithStore(store, RoleArchitect)(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, path := range []string{"/login", "/dashboard", "/access-request", "/users"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.URL.Path) })
	}
	return &googleHarness{store, g, provider, server}
}
func (h *googleHarness) login(t *testing.T, client *http.Client) *http.Response {
	t.Helper()
	res, err := client.Get(h.server.URL + "/api/auth/google")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res
}
func testBrowser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: 15 * time.Second}
}
func (h *googleHarness) sessionStatus(t *testing.T, client *http.Client, path, method string) int {
	t.Helper()
	r, _ := http.NewRequest(method, h.server.URL+path, nil)
	res, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}

func TestGoogleApprovalFlow(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	client := testBrowser()
	for _, fault := range []string{"audience", "issuer", "expired", "future", "nonce", "unverified", "signature"} {
		t.Run(fault, func(t *testing.T) {
			h.provider.mu.Lock()
			h.provider.fault = fault
			h.provider.mu.Unlock()
			res := h.login(t, client)
			if res.Request.URL.Path != "/login" || res.Request.URL.Query().Get("google") != "error" {
				t.Fatalf("invalid token accepted: %s", res.Request.URL.Path)
			}
			rows, err := h.store.ListAccessRequests(ctx)
			if err != nil || len(rows) != 0 {
				t.Fatalf("invalid claims created request: %v", err)
			}
		})
	}
	h.provider.mu.Lock()
	h.provider.fault = ""
	h.provider.mu.Unlock()
	res := h.login(t, client)
	if res.Request.URL.Path != "/access-request" {
		t.Fatalf("first login: %s", res.Request.URL.Path)
	}
	if got := h.sessionStatus(t, client, "/api/me", "GET"); got != 401 {
		t.Fatalf("pending session got %d", got)
	}
	requests, err := h.store.ListAccessRequests(ctx)
	if err != nil || len(requests) != 1 {
		t.Fatalf("requests: %v", err)
	}
	a := requests[0]
	if a.Status != "pending" {
		t.Fatal(a.Status)
	}
	if err = h.store.ReviewAccess(ctx, a.ID, a.Status, "approved", RoleAdmin, "operator@example.test", a.Revision); err == nil {
		t.Fatal("Google admin approval must be rejected")
	}
	if err = h.store.ReviewAccess(ctx, a.ID, a.Status, "approved", RoleViewer, "operator@example.test", a.Revision); err != nil {
		t.Fatal(err)
	}
	if err = h.store.ReviewAccess(ctx, a.ID, a.Status, "approved", RoleArchitect, "operator@example.test", a.Revision); err != ErrAccessConflict {
		t.Fatal("stale approval accepted", err)
	}
	res = h.login(t, client)
	if res.Request.URL.Path != "/dashboard" {
		t.Fatal(res.Request.URL.Path)
	}
	if got := h.sessionStatus(t, client, "/api/me", "GET"); got != 200 {
		t.Fatal(got)
	}
	if got := h.sessionStatus(t, client, "/write", "POST"); got != 403 {
		t.Fatalf("viewer wrote: %d", got)
	}
	if got := h.sessionStatus(t, client, "/api/access-requests", "GET"); got != 403 {
		t.Fatalf("viewer listed requests: %d", got)
	}
	appURL, _ := url.Parse(h.server.URL)
	cookies := client.Jar.Cookies(appURL)
	a, _ = h.store.ExternalIdentity(ctx, a.ID)
	if err = h.store.ReviewAccess(ctx, a.ID, a.Status, "revoked", "", "operator@example.test", a.Revision); err != nil {
		t.Fatal(err)
	}
	if got := h.sessionStatus(t, client, "/api/me", "GET"); got != 401 {
		t.Fatalf("revocation failed: %d", got)
	}
	a, _ = h.store.ExternalIdentity(ctx, a.ID)
	if err = h.store.ReviewAccess(ctx, a.ID, a.Status, "approved", RoleArchitect, "operator@example.test", a.Revision); err != nil {
		t.Fatal(err)
	}
	client.Jar.SetCookies(appURL, cookies)
	if got := h.sessionStatus(t, client, "/api/me", "GET"); got != 401 {
		t.Fatalf("old session revived: %d", got)
	}
	h.login(t, client)
	if got := h.sessionStatus(t, client, "/write", "POST"); got != 204 {
		t.Fatalf("approved architect denied: %d", got)
	}
	var audit int
	h.store.pool.QueryRow(ctx, `SELECT count(*) FROM access_request_reviews`).Scan(&audit)
	if audit != 3 {
		t.Fatalf("audit=%d", audit)
	}

	t.Run("replay", func(t *testing.T) {
		h.provider.mu.Lock()
		code, state, calls := h.provider.lastCode, h.provider.lastState, h.provider.tokenCalls
		h.provider.mu.Unlock()
		r := httptest.NewRequest("GET", h.server.URL+"/api/auth/google/callback?"+url.Values{"code": {code}, "state": {state}}.Encode(), nil)
		r.AddCookie(&http.Cookie{Name: flowCookieName, Value: state})
		rec := httptest.NewRecorder()
		h.google.Callback(rec, r)
		if rec.Header().Get("Location") != "/login?google=error" {
			t.Fatal("flow replay accepted")
		}
		h.provider.mu.Lock()
		defer h.provider.mu.Unlock()
		if h.provider.tokenCalls != calls {
			t.Fatal("replay reached token endpoint")
		}
	})
	t.Run("expired-state", func(t *testing.T) {
		state := oauth2.GenerateVerifier()
		if err := h.store.CreateLoginFlow(ctx, state, "nonce", "verifier"); err != nil {
			t.Fatal(err)
		}
		h.store.pool.Exec(ctx, `UPDATE oauth_login_flows SET expires_at=now()-interval '1 second'`)
		_, _, err := h.store.ConsumeLoginFlow(ctx, state)
		if err != ErrFlowUnavailable {
			t.Fatal(err)
		}
	})
	t.Run("state-mismatch", func(t *testing.T) {
		r := httptest.NewRequest("GET", "/api/auth/google/callback?state="+oauth2.GenerateVerifier()+"&code=secret-code", nil)
		r.AddCookie(&http.Cookie{Name: flowCookieName, Value: oauth2.GenerateVerifier()})
		rec := httptest.NewRecorder()
		h.google.Callback(rec, r)
		if rec.Header().Get("Location") != "/login?google=error" {
			t.Fatal("state accepted")
		}
		if strings.Contains(rec.Body.String(), "secret-code") {
			t.Fatal("code reflected")
		}
	})
}

func TestGoogleExistingAccountNotLinked(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	if err := h.store.Create(ctx, "new@example.test", "local-password-hash", RoleAdmin); err != nil {
		t.Fatal(err)
	}
	h.login(t, testBrowser())
	rows, _ := h.store.ListAccessRequests(ctx)
	a := rows[0]
	if err := h.store.ReviewAccess(ctx, a.ID, "pending", "approved", RoleViewer, "operator", a.Revision); err != ErrEmailTaken {
		t.Fatal("existing account linked", err)
	}
	a, _ = h.store.ExternalIdentity(ctx, a.ID)
	if a.Status != "pending" || a.UserEmail != "" {
		t.Fatal("identity attached to existing account")
	}
	changed, err := h.store.ObserveIdentity(ctx, h.provider.server.URL, "google-subject-1", "changed@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if changed.Revision == a.Revision {
		t.Fatal("email change did not invalidate review")
	}
	if err = h.store.ReviewAccess(ctx, a.ID, "pending", "approved", RoleViewer, "operator", a.Revision); err != ErrAccessConflict {
		t.Fatal("stale email review accepted", err)
	}
}

func TestGoogleConfig(t *testing.T) {
	for _, name := range []string{"GOOGLE_OIDC_CLIENT_ID", "GOOGLE_OIDC_CLIENT_SECRET", "GOOGLE_OIDC_REDIRECT_URL", "GOOGLE_OIDC_ALLOW_LOCAL_HTTP"} {
		t.Setenv(name, "")
	}
	if c, err := GoogleConfigFromEnv(); err != nil || c.ClientID != "" {
		t.Fatal(err)
	}
	t.Setenv("GOOGLE_OIDC_CLIENT_ID", "client")
	if _, err := GoogleConfigFromEnv(); err == nil {
		t.Fatal("partial config accepted")
	}
	t.Setenv("GOOGLE_OIDC_CLIENT_SECRET", "secret")
	for _, value := range []string{"http://example.test/api/auth/google/callback", "https://example.test/wrong", "https://example.test/api/auth/google/callback?redirect=evil"} {
		t.Setenv("GOOGLE_OIDC_REDIRECT_URL", value)
		if _, err := GoogleConfigFromEnv(); err == nil {
			t.Fatalf("bad redirect accepted: %s", value)
		}
	}
	t.Setenv("GOOGLE_OIDC_REDIRECT_URL", "https://example.test/api/auth/google/callback")
	if _, err := GoogleConfigFromEnv(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOOGLE_OIDC_REDIRECT_URL", "http://127.0.0.1:8080/api/auth/google/callback")
	t.Setenv("GOOGLE_OIDC_ALLOW_LOCAL_HTTP", "true")
	if _, err := GoogleConfigFromEnv(); err != nil {
		t.Fatal(err)
	}
}

// Opt-in browser test: actual built SPA, actual auth handlers and Postgres,
// local signing provider. Product dashboard data is stubbed by Playwright.
func TestGoogleBrowser(t *testing.T) {
	runGoogleBrowser(t, "Google request")
}

func TestGoogleAdminLinkBrowser(t *testing.T) {
	runGoogleBrowser(t, "administrator connects")
}

func TestUserDeleteBrowser(t *testing.T) {
	runGoogleBrowser(t, "administrator deletes")
}

func runGoogleBrowser(t *testing.T, pattern string) {
	if os.Getenv("GOOGLE_APPROVAL_BROWSER") != "1" {
		t.Skip("set GOOGLE_APPROVAL_BROWSER=1 after building web")
	}
	h := newGoogleHarnessUI(t, true)
	password := "local-browser-test-password"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.store.Create(context.Background(), "admin@example.test", string(hash), RoleAdmin); err != nil {
		t.Fatal(err)
	}
	webDir, err := filepath.Abs("../../../web")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "playwright.google.config.ts", "--grep", pattern)
	cmd.Dir = webDir
	cmd.Env = append(os.Environ(), "CI=1", "GOOGLE_APPROVAL_URL="+h.server.URL, "GOOGLE_APPROVAL_PASSWORD="+password, "GOOGLE_APPROVAL_ARTIFACTS="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Google approval browser failed: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}

func TestGoogleStoreAndReviewControls(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	rows, err := h.store.ListAccessRequests(ctx)
	if err != nil || rows == nil || len(rows) != 0 {
		t.Fatal("list must be []", err)
	}
	h.login(t, testBrowser())
	rows, _ = h.store.ListAccessRequests(ctx)
	a := rows[0]
	admin := localAdminBrowser(t, h, "operator@example.test")
	appURL, _ := url.Parse(h.server.URL)
	var adminCookie *http.Cookie
	for _, cookie := range admin.Jar.Cookies(appURL) {
		if cookie.Name == SessionCookieName {
			adminCookie = cookie
		}
	}
	for _, tc := range []struct {
		name, origin, content, body string
		status                      int
	}{
		{"cross-origin", "https://evil.invalid", "application/json", `{}`, 403},
		{"form", "", "text/plain", `{}`, 415},
		{"public-admin", "", "application/json", fmt.Sprintf(`{"action":"approved","role":"admin","expected_status":"pending","expected_revision":%d}`, a.Revision), 400},
		{"stale", "", "application/json", `{"action":"approved","role":"viewer","expected_status":"pending","expected_revision":0}`, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest("POST", h.server.URL+"/api/access-requests/"+a.ID+"/review", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.content)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			req.AddCookie(adminCookie)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tc.status {
				t.Fatalf("status=%d want %d", res.StatusCode, tc.status)
			}
		})
	}
	if err = h.store.ReviewAccess(ctx, a.ID, a.Status, "denied", "", "operator", a.Revision); err != nil {
		t.Fatal(err)
	}
	res := h.login(t, testBrowser())
	if res.Request.URL.Query().Get("status") != "denied" {
		t.Fatal("denied account reopened")
	}
	a, _ = h.store.ExternalIdentity(ctx, a.ID)
	if err = h.store.ReviewAccess(ctx, a.ID, a.Status, "approved", RoleViewer, "operator", a.Revision); err != nil {
		t.Fatal(err)
	}
	account, found, err := h.store.GetByEmail(ctx, a.Email)
	if err != nil || !found || account.PasswordHash != "" {
		t.Fatal("Google-only password", err)
	}
	req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"email":"new@example.test","password":"anything"}`))
	rec := httptest.NewRecorder()
	LoginHandler(h.store)(rec, req)
	if rec.Code != 401 {
		t.Fatal("Google-only password login accepted", rec.Code)
	}
	if _, err = h.store.pool.Exec(ctx, `INSERT INTO oauth_login_flows(state_hash,nonce,verifier,expires_at) SELECT md5(i::text),'nonce','verifier',now()+interval '10 minutes' FROM generate_series(1,1000)i`); err != nil {
		t.Fatal(err)
	}
	if err = h.store.CreateLoginFlow(ctx, "state", "nonce", "verifier"); err != ErrFlowUnavailable {
		t.Fatal("flow cap not enforced", err)
	}
	h.store.pool.Exec(ctx, `UPDATE oauth_login_flows SET expires_at=now()-interval '1 second'`)
	if err = h.store.CreateLoginFlow(ctx, "state", "nonce", "verifier"); err != nil {
		t.Fatal("expired flows not pruned", err)
	}
}

func TestGoogleMigrationRoundtrip(t *testing.T) {
	pool := startTestPostgres(t)
	store := NewUsersStore(pool)
	ctx := context.Background()
	if err := store.Create(ctx, "local@example.test", "preserved-local-hash", RoleAdmin); err != nil {
		t.Fatal(err)
	}
	downLink, err := os.ReadFile("../db/migrations/0014_google_admin_link.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(downLink)); err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../db/migrations/0013_google_account_approval.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile("../db/migrations/0013_google_account_approval.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	var identityID string
	if err = pool.QueryRow(ctx, `WITH u AS (INSERT INTO users(email,role) VALUES('only-google@example.test','viewer') RETURNING id) INSERT INTO external_identities(issuer,subject,email,status,user_id) SELECT $1,'sub','only-google@example.test','approved',id FROM u RETURNING id::text`, googleIssuer).Scan(&identityID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(down)); err == nil {
		t.Fatal("downgrade deleted Google-only access")
	}
	if err = pool.QueryRow(ctx, `SELECT id::text FROM external_identities WHERE id=$1`, identityID).Scan(&identityID); err != nil {
		t.Fatal("failed downgrade changed data", err)
	}
	// Remove only disposable test fixtures to exercise the permitted downgrade.
	if _, err = pool.Exec(ctx, `DELETE FROM access_request_reviews;DELETE FROM external_identities;DELETE FROM users WHERE password_hash IS NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(down)); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(up)); err != nil {
		t.Fatal(err)
	}
	local, found, err := store.GetByEmail(ctx, "local@example.test")
	if err != nil || !found || local.PasswordHash != "preserved-local-hash" || local.Role != RoleAdmin {
		t.Fatal("local account not preserved", err)
	}
}
