package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func roleBrowser(t *testing.T, h *googleHarness, email string, role Role) *http.Client {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(linkPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.store.Create(context.Background(), email, string(hash), role); err != nil {
		t.Fatal(err)
	}
	client := testBrowser()
	body, _ := json.Marshal(map[string]string{"email": email, "password": linkPassword})
	res, err := client.Post(h.server.URL+"/api/login", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal("login", res.StatusCode)
	}
	return client
}

func deleteRequest(t *testing.T, h *googleHarness, c *http.Client, id, email, origin, media string) int {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email})
	req, _ := http.NewRequest("DELETE", h.server.URL+"/api/users/"+id, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", media)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}

func TestDeleteUserLocalSessions(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	admin := roleBrowser(t, h, "admin@example.test", RoleAdmin)
	victim := roleBrowser(t, h, "victim@example.test", RoleViewer)
	target, _, _ := h.store.GetByEmail(ctx, "victim@example.test")
	actor, _, _ := h.store.GetByEmail(ctx, "admin@example.test")
	if _, err := h.store.pool.Exec(ctx, `INSERT INTO projects(name,created_by) VALUES('shared-project','victim@example.test')`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, id, email, origin, media string
		client                         *http.Client
		status                         int
	}{
		{"anonymous", target.ID, "victim@example.test", "", "application/json", testBrowser(), 401},
		{"viewer", actor.ID, "admin@example.test", "", "application/json", victim, 403},
		{"origin", target.ID, "victim@example.test", "https://evil.invalid", "application/json", admin, 403},
		{"form", target.ID, "victim@example.test", "", "text/plain", admin, 415},
		{"invalid ID", "not-a-uuid", "victim@example.test", "", "application/json", admin, 400},
		{"missing confirmation", target.ID, "", "", "application/json", admin, 400},
		{"wrong confirmation", target.ID, "another@example.test", "", "application/json", admin, 409},
		{"self", actor.ID, "admin@example.test", "", "application/json", admin, 409},
		{"not found", "11111111-1111-1111-1111-111111111111", "missing@example.test", "", "application/json", admin, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := deleteRequest(t, h, tc.client, tc.id, tc.email, tc.origin, tc.media); got != tc.status {
				t.Fatalf("got %d want %d", got, tc.status)
			}
		})
	}
	if count, _ := h.store.Count(ctx); count != 2 {
		t.Fatal("rejected request deleted user", count)
	}
	if got := deleteRequest(t, h, admin, target.ID, "victim@example.test", h.server.URL, "application/json"); got != 204 {
		t.Fatal(got)
	}
	if got := h.sessionStatus(t, victim, "/api/me", "GET"); got != 401 {
		t.Fatal("deleted session", got)
	}
	if got := h.sessionStatus(t, admin, "/api/me", "GET"); got != 200 {
		t.Fatal("admin session", got)
	}
	res, err := victim.Post(h.server.URL+"/api/login", "application/json", strings.NewReader(`{"email":"victim@example.test","password":"`+linkPassword+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal("deleted password accepted")
	}
	var projects int
	if err := h.store.pool.QueryRow(ctx, `SELECT count(*) FROM projects WHERE name='shared-project'`).Scan(&projects); err != nil || projects != 1 {
		t.Fatal("shared project removed", projects, err)
	}
	replacement := roleBrowser(t, h, "victim@example.test", RoleViewer)
	if got := h.sessionStatus(t, victim, "/api/me", "GET"); got != 401 {
		t.Fatal("old session revived", got)
	}
	if got := h.sessionStatus(t, replacement, "/api/me", "GET"); got != 200 {
		t.Fatal(got)
	}
	if got := deleteRequest(t, h, admin, target.ID, "victim@example.test", "", "application/json"); got != 404 {
		t.Fatal("stale UI deleted replacement", got)
	}
	var auditCount int
	var history string
	if err = h.store.pool.QueryRow(ctx, `SELECT count(*),max(google_history::text) FROM user_deletions WHERE user_id=$1 AND actor_id=$2`, target.ID, actor.ID).Scan(&auditCount, &history); err != nil || auditCount != 1 {
		t.Fatal("audit", auditCount, err)
	}
	if strings.Contains(history, "password") || strings.Contains(history, "verifier") {
		t.Fatal("credentials copied to audit")
	}
	// Legacy email-only cookies are never allowed to authenticate a replacement.
	legacy := issueAndExtractCookie(t, "victim@example.test", RoleViewer)
	app, _ := url.Parse(h.server.URL)
	victim.Jar.SetCookies(app, []*http.Cookie{legacy})
	if got := h.sessionStatus(t, victim, "/api/me", "GET"); got != 401 {
		t.Fatal("legacy session accepted", got)
	}
}

func TestDeleteUserGoogleSessions(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	admin := roleBrowser(t, h, "admin@example.test", RoleAdmin)
	linked := roleBrowser(t, h, "linked@example.test", RoleAdmin)
	finishAdminLink(t, linked, beginAdminLink(t, h, linked), "linked")
	google := testBrowser()
	h.login(t, google)
	account, _, _ := h.store.GetByEmail(ctx, "linked@example.test")
	if got := deleteRequest(t, h, google, account.ID, "linked@example.test", "", "application/json"); got != 409 {
		t.Fatal("Google admin deleted own account", got)
	}
	// An in-flight linking attempt is removed together with the target account.
	beginAdminLink(t, h, linked)
	if _, err := h.store.pool.Exec(ctx, `CREATE FUNCTION refuse_delete_user() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test delete failure'; END $$; CREATE TRIGGER refuse_delete BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION refuse_delete_user()`); err != nil {
		t.Fatal(err)
	}
	if got := deleteRequest(t, h, admin, account.ID, "linked@example.test", "", "application/json"); got != 500 {
		t.Fatal("injected failure", got)
	}
	if got := h.sessionStatus(t, google, "/api/me", "GET"); got != 200 {
		t.Fatal("failed deletion changed identity", got)
	}
	if _, err := h.store.pool.Exec(ctx, `DROP TRIGGER refuse_delete ON users; DROP FUNCTION refuse_delete_user()`); err != nil {
		t.Fatal(err)
	}
	if got := deleteRequest(t, h, admin, account.ID, "linked@example.test", "", "application/json"); got != 204 {
		t.Fatal(got)
	}
	for _, c := range []*http.Client{linked, google} {
		if got := h.sessionStatus(t, c, "/api/me", "GET"); got != 401 {
			t.Fatal("deleted linked admin still authorized", got)
		}
	}
	var flows, identities int
	if err := h.store.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM oauth_login_flows WHERE link_user_id=$1),(SELECT count(*) FROM external_identities WHERE user_id=$1)`, account.ID).Scan(&flows, &identities); err != nil || flows != 0 || identities != 0 {
		t.Fatal(flows, identities, err)
	}
	var links int
	if err := h.store.pool.QueryRow(ctx, `SELECT jsonb_array_length(google_history->'links') FROM user_deletions WHERE user_id=$1`, account.ID).Scan(&links); err != nil || links != 1 {
		t.Fatal("link history not preserved", links, err)
	}
	// Returning Google users start a new pending request and cannot revive access.
	res := h.login(t, testBrowser())
	if res.Request.URL.Path != "/access-request" {
		t.Fatal(res.Request.URL)
	}
	rows, err := h.store.ListAccessRequests(ctx)
	if err != nil || len(rows) != 1 || rows[0].Status != "pending" {
		t.Fatal(rows, err)
	}
	if err = h.store.ReviewAccess(ctx, rows[0].ID, rows[0].Status, "approved", RoleViewer, "admin@example.test", rows[0].Revision); err != nil {
		t.Fatal(err)
	}
	if got := h.sessionStatus(t, google, "/api/me", "GET"); got != 401 {
		t.Fatal("old Google identity revived", got)
	}
	newGoogle := testBrowser()
	h.login(t, newGoogle)
	newAccount, _, _ := h.store.GetByEmail(ctx, "new@example.test")
	if got := deleteRequest(t, h, admin, newAccount.ID, "new@example.test", "", "application/json"); got != 204 {
		t.Fatal("Google-only user deletion", got)
	}
	var reviews int
	if err = h.store.pool.QueryRow(ctx, `SELECT jsonb_array_length(google_history->'reviews') FROM user_deletions WHERE user_id=$1`, newAccount.ID).Scan(&reviews); err != nil || reviews != 1 {
		t.Fatal("review history", reviews, err)
	}
}

func TestDeleteUserConcurrentAdministrators(t *testing.T) {
	h := newGoogleHarness(t)
	ctx := context.Background()
	roleBrowser(t, h, "first@example.test", RoleAdmin)
	roleBrowser(t, h, "second@example.test", RoleAdmin)
	first, _, _ := h.store.GetByEmail(ctx, "first@example.test")
	second, _, _ := h.store.GetByEmail(ctx, "second@example.test")
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, pair := range [][3]string{{first.ID, "first@example.test", second.ID}, {second.ID, "second@example.test", first.ID}} {
		wg.Add(1)
		go func(pair [3]string) {
			defer wg.Done()
			<-start
			results <- h.store.DeleteUser(ctx, pair[0], pair[1], pair[2])
		}(pair)
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if err != ErrUserDeleteConflict {
			t.Fatal(err)
		}
	}
	if count, _ := h.store.Count(ctx); count != 1 || success != 1 {
		t.Fatal("lost all admins", count, success)
	}
	users, err := h.store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.store.DeleteUser(ctx, users[0].ID, users[0].Email, users[0].ID); err != ErrDeleteSelf {
		t.Fatal("last admin self deletion", err)
	}
}
