package auth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

const linkPassword = "admin-password-for-tests"

func localAdminBrowser(t *testing.T, h *googleHarness, email string) *http.Client {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(linkPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.store.Create(context.Background(), email, string(hash), RoleAdmin); err != nil {
		t.Fatal(err)
	}
	client := testBrowser()
	req, _ := http.NewRequest("POST", h.server.URL+"/api/login", strings.NewReader(`{"email":"`+email+`","password":"`+linkPassword+`"}`))
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal("local login", res.StatusCode)
	}
	return client
}

func linkPost(t *testing.T, h *googleHarness, c *http.Client, path, password, origin, media string) *http.Response {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"password": password})
	req, _ := http.NewRequest("POST", h.server.URL+path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", media)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func beginAdminLink(t *testing.T, h *googleHarness, c *http.Client) string {
	t.Helper()
	res := linkPost(t, h, c, "/api/auth/google/link", linkPassword, h.server.URL, "application/json")
	defer res.Body.Close()
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil || res.StatusCode != 200 || body.URL == "" {
		t.Fatalf("begin %d: %+v %v", res.StatusCode, body, err)
	}
	u, _ := url.Parse(body.URL)
	if u.Query().Get("prompt") != "select_account" {
		t.Fatal("missing account picker")
	}
	return body.URL
}

func finishAdminLink(t *testing.T, c *http.Client, location, want string) {
	t.Helper()
	res, err := c.Get(location)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Request.URL.Path != "/users" || res.Request.URL.Query().Get("google_link") != want {
		t.Fatal("link redirect", res.Request.URL)
	}
}

func TestGoogleAdminLink(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	admin := localAdminBrowser(t, h, "new@example.test")
	other := localAdminBrowser(t, h, "other@example.test")
	// Matching emails on the public flow still never link automatically.
	h.login(t, testBrowser())
	requests, err := h.store.ListAccessRequests(ctx)
	if err != nil || len(requests) != 1 || requests[0].Status != "pending" {
		t.Fatal(requests, err)
	}
	for _, tc := range []struct {
		name, password, origin, media string
		client                        *http.Client
		status                        int
	}{
		{"wrong password", "wrong", h.server.URL, "application/json", admin, 403},
		{"cross origin", linkPassword, "https://evil.invalid", "application/json", admin, 403},
		{"form post", linkPassword, "", "application/x-www-form-urlencoded", admin, 415},
		{"anonymous", linkPassword, "", "application/json", testBrowser(), 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := linkPost(t, h, tc.client, "/api/auth/google/link", tc.password, tc.origin, tc.media)
			res.Body.Close()
			if res.StatusCode != tc.status {
				t.Fatal(res.StatusCode)
			}
		})
	}
	t.Run("changed session", func(t *testing.T) {
		location := beginAdminLink(t, h, admin)
		app, _ := url.Parse(h.server.URL)
		original := admin.Jar.Cookies(app)
		// Keep the flow cookie but switch the authenticated account.
		for _, cookie := range other.Jar.Cookies(app) {
			if cookie.Name == SessionCookieName {
				admin.Jar.SetCookies(app, []*http.Cookie{cookie})
			}
		}
		finishAdminLink(t, admin, location, "error")
		admin.Jar.SetCookies(app, original)
	})
	for _, fault := range []string{"nonce", "unverified", "signature"} {
		h.provider.mu.Lock()
		h.provider.fault = fault
		h.provider.mu.Unlock()
		finishAdminLink(t, admin, beginAdminLink(t, h, admin), "error")
	}
	h.provider.mu.Lock()
	h.provider.fault = ""
	h.provider.mu.Unlock()
	location := beginAdminLink(t, h, admin)
	finishAdminLink(t, admin, location, "linked")
	// Public login now resolves the existing UUID and admin role.
	google := testBrowser()
	res := h.login(t, google)
	if res.Request.URL.Path != "/dashboard" {
		t.Fatal(res.Request.URL)
	}
	res, err = google.Get(h.server.URL + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	var me meResponse
	json.NewDecoder(res.Body).Decode(&me)
	res.Body.Close()
	if me.Role != RoleAdmin || me.Email != "new@example.test" {
		t.Fatal(me)
	}
	count, _ := h.store.Count(ctx)
	if count != 2 {
		t.Fatal("created a duplicate user", count)
	}
	a, err := h.store.ExternalIdentity(ctx, requests[0].ID)
	if err != nil || !a.SelfLinked {
		t.Fatal(a, err)
	}
	if err = h.store.ReviewAccess(ctx, a.ID, a.Status, "revoked", "", "other@example.test", a.Revision); err != ErrAccessConflict {
		t.Fatal("review modified linked admin", err)
	}
	res = linkPost(t, h, google, "/api/auth/google/unlink", linkPassword, "", "application/json")
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal("external session changed link", res.StatusCode)
	}
	res = linkPost(t, h, admin, "/api/auth/google/unlink", "wrong", "", "application/json")
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal(res.StatusCode)
	}
	res = linkPost(t, h, admin, "/api/auth/google/unlink", linkPassword, "", "application/json")
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatal(res.StatusCode)
	}
	if got := h.sessionStatus(t, google, "/api/me", "GET"); got != 401 {
		t.Fatal("detached session valid", got)
	}
	if got := h.sessionStatus(t, admin, "/api/me", "GET"); got != 200 {
		t.Fatal("password session lost", got)
	}
	finishAdminLink(t, admin, beginAdminLink(t, h, admin), "linked")
	if got := h.sessionStatus(t, google, "/api/me", "GET"); got != 401 {
		t.Fatal("old session revived", got)
	}
	finishAdminLink(t, other, beginAdminLink(t, h, other), "error")
	var events int
	if err = h.store.pool.QueryRow(ctx, `SELECT count(*) FROM identity_link_events`).Scan(&events); err != nil || events != 3 {
		t.Fatal("audit", events, err)
	}
	// Migration rollback must not discard a privileged identity's management mode.
	down, _ := os.ReadFile("../db/migrations/0014_google_admin_link.down.sql")
	if _, err = h.store.pool.Exec(ctx, string(down)); err == nil {
		t.Fatal("unsafe downgrade accepted")
	}
}

func TestGoogleAdminLinkFlowGuards(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	admin := localAdminBrowser(t, h, "admin@example.test")
	for _, tc := range []struct {
		name   string
		change func()
	}{
		{"expired", func() {
			_, err := h.store.pool.Exec(ctx, `UPDATE oauth_login_flows SET expires_at=now()-interval '1 second'`)
			if err != nil {
				t.Fatal(err)
			}
		}},
		{"password changed", func() {
			_, err := h.store.pool.Exec(ctx, `UPDATE users SET password_hash=password_hash || 'changed'`)
			if err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			location := beginAdminLink(t, h, admin)
			_, hash, err := h.store.localAdmin(ctx, "admin@example.test")
			if err != nil {
				t.Fatal(err)
			}
			tc.change()
			res, err := admin.Get(location)
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if res.Request.URL.Query().Get("google_link") == "linked" {
				t.Fatal("invalid flow linked")
			}
			h.store.pool.Exec(ctx, `UPDATE users SET password_hash=$1`, hash)
		})
	}
	id, hash, _ := h.store.localAdmin(ctx, "admin@example.test")
	if err := h.store.linkGoogle(ctx, id, h.google.issuer, "sub", "google@example.test", hash, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.store.unlinkGoogle(ctx, id, hash); err != nil {
		t.Fatal(err)
	}
	if err := h.store.linkGoogle(ctx, id, h.google.issuer, "sub", "google@example.test", hash, 0); err != ErrAccessConflict {
		t.Fatal("stale flow reattached", err)
	}
	if err := h.store.linkGoogle(ctx, id, h.google.issuer, "sub", "google@example.test", hash, 2); err != nil {
		t.Fatal(err)
	}
	if err := h.store.linkGoogle(ctx, id, h.google.issuer, "another-sub", "google2@example.test", hash, 3); err != ErrAccessConflict {
		t.Fatal("second active identity", err)
	}
}

func TestGoogleAdminLinkMigration(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	localAdminBrowser(t, h, "preserved@example.test")
	id, hash, err := h.store.localAdmin(ctx, "preserved@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if err = h.store.CreateLoginFlow(ctx, "old-state", "old-nonce", "old-verifier"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0014_google_admin_link.down.sql", "0014_google_admin_link.up.sql"} {
		sql, err := os.ReadFile("../db/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.store.pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	afterID, afterHash, err := h.store.localAdmin(ctx, "preserved@example.test")
	if err != nil || afterID != id || afterHash != hash {
		t.Fatal("migration changed existing account", err)
	}
	nonce, verifier, err := h.store.ConsumeLoginFlow(ctx, "old-state")
	if err != nil || nonce != "old-nonce" || verifier != "old-verifier" {
		t.Fatal("migration changed public login flow", err)
	}
}

// Different local accounts must not concurrently claim the same Google subject.
func TestGoogleAdminLinkConcurrentClaim(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	localAdminBrowser(t, h, "first@example.test")
	localAdminBrowser(t, h, "second@example.test")
	ids := make([]string, 2)
	hashes := make([]string, 2)
	for i, email := range []string{"first@example.test", "second@example.test"} {
		ids[i], hashes[i], _ = h.store.localAdmin(ctx, email)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results <- h.store.linkGoogle(ctx, ids[i], h.google.issuer, "same-subject", "shared@example.test", hashes[i], 0)
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if err == ErrAccessConflict {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("claims: success=%d conflict=%d", success, conflict)
	}
	var events int
	if err := h.store.pool.QueryRow(ctx, `SELECT count(*) FROM identity_link_events`).Scan(&events); err != nil || events != 1 {
		t.Fatal("non-atomic audit", events, err)
	}
}
