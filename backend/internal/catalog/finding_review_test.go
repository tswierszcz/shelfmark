package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/tswierszcz/shelfmark/backend/internal/auth"
	"golang.org/x/crypto/bcrypt"
)

func TestFindingReviewsLifecycle(t *testing.T) {
	pool := startTestPostgres(t)
	store := NewStore(pool)
	ctx := context.Background()
	t.Setenv("SESSION_SECRET", "finding-review-tests")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	must(err)
	users := auth.NewUsersStore(pool)
	must(users.Create(ctx, "reviewer@example.test", string(hash), auth.RoleArchitect))
	must(users.Create(ctx, "viewer@example.test", string(hash), auth.RoleViewer))
	var actor string
	must(pool.QueryRow(ctx, `SELECT id FROM users WHERE email='reviewer@example.test'`).Scan(&actor))
	inventory, err := ParseProjectInventory(strings.NewReader(reportAlphaSBOM))
	must(err)
	project, err := store.ImportManualProject(ctx, "Review Alpha", "reviewer@example.test", inventory)
	must(err)
	other, err := store.ImportManualProject(ctx, "Review Other", "reviewer@example.test", inventory)
	must(err)
	categories, err := store.ListTaxonomy(ctx)
	must(err)
	category := categories[0]
	libs, err := store.LibrariesByPurls(ctx, []string{reportPurlA, reportPurlB})
	must(err)
	for _, lib := range libs {
		must(store.AttachCategory(ctx, lib.ID, category.ID, "manual"))
	}
	get := func(id string) []Finding { t.Helper(); f, err := store.ProjectFindings(ctx, id); must(err); return f }
	first := get(project.ProjectID)
	if len(first) != 1 || !first[0].Current || len(first[0].History) != 0 {
		t.Fatalf("initial: %+v", first)
	}
	input := func(f Finding, status string) FindingReviewInput {
		revision := 0
		if len(f.History) > 0 {
			revision = f.History[0].Revision
		}
		return FindingReviewInput{CategoryID: f.CategoryID, Ecosystem: f.Ecosystem, Fingerprint: f.Fingerprint, ExpectedRevision: revision, Status: status, Reason: "Different workloads need separate providers."}
	}
	in := input(first[0], "both_needed")
	must(store.ReviewFinding(ctx, project.ProjectID, actor, in))
	f := get(project.ProjectID)[0]
	if f.NeedsReview || len(f.History) != 1 || f.History[0].ActorID != actor || f.History[0].Status != "both_needed" {
		t.Fatalf("saved: %+v", f)
	}
	if len(get(other.ProjectID)[0].History) != 0 {
		t.Fatal("decision leaked across projects")
	}
	if err = store.ReviewFinding(ctx, project.ProjectID, actor, in); !errors.Is(err, ErrReviewConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	_, err = store.ImportManualProject(ctx, "Review Alpha", "reviewer@example.test", inventory)
	must(err)
	if get(project.ProjectID)[0].NeedsReview {
		t.Fatal("idempotent import invalidated decision")
	}
	current := get(project.ProjectID)[0]
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- store.ReviewFinding(ctx, project.ProjectID, actor, input(current, "investigating"))
		}()
	}
	wg.Wait()
	close(results)
	success, conflicts := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, ErrReviewConflict) {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("concurrency %d/%d", success, conflicts)
	}
	beforeScope := get(project.ProjectID)[0]
	_, err = pool.Exec(ctx, `UPDATE project_libraries SET dependency_scope='optional',scope_evidence='explicit' WHERE project_id=$1`, project.ProjectID)
	must(err)
	changed := get(project.ProjectID)[0]
	if !changed.NeedsReview || changed.Fingerprint == beforeScope.Fingerprint {
		t.Fatal("scope change not detected")
	}
	if err = store.ReviewFinding(ctx, project.ProjectID, actor, input(beforeScope, "migration_candidate")); !errors.Is(err, ErrReviewConflict) {
		t.Fatalf("old context: %v", err)
	}
	must(store.ReviewFinding(ctx, project.ProjectID, actor, input(changed, "migration_candidate")))
	login := func(email string) *http.Cookie {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"email":"`+email+`","password":"test-password"}`))
		auth.LoginHandler(users)(rec, req)
		if rec.Code != 200 {
			t.Fatalf("login %d %s", rec.Code, rec.Body.String())
		}
		return rec.Result().Cookies()[0]
	}
	architectCookie, viewerCookie := login("reviewer@example.test"), login("viewer@example.test")
	handler := auth.RequireRoleWithStore(users, auth.RoleArchitect)(ReviewFindingHandler(store))
	send := func(cookie *http.Cookie, origin, media string, body []byte) int {
		t.Helper()
		req := httptest.NewRequest("POST", "http://example.test/api/projects/"+project.ProjectID+"/finding-reviews", bytes.NewReader(body))
		req.SetPathValue("projectID", project.ProjectID)
		req.Header.Set("Content-Type", media)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec.Code
	}
	current = get(project.ProjectID)[0]
	body, _ := json.Marshal(input(current, "migration_rejected"))
	for _, tc := range []struct {
		name          string
		cookie        *http.Cookie
		origin, media string
		body          []byte
		want          int
	}{
		{"anonymous", nil, "", "application/json", body, 401}, {"viewer", viewerCookie, "", "application/json", body, 403},
		{"origin", architectCookie, "https://evil.test", "application/json", body, 403}, {"scheme", architectCookie, "https://example.test", "application/json", body, 403},
		{"format", architectCookie, "", "text/plain", body, 415}, {"trailing", architectCookie, "", "application/json", append(append([]byte{}, body...), []byte(` {}`)...), 400},
		{"unknown", architectCookie, "", "application/json", []byte(`{"unexpected":true}`), 400}, {"blank", architectCookie, "", "application/json", []byte(strings.Replace(string(body), in.Reason, "  ", 1)), 400},
		{"save", architectCookie, "http://example.test", "application/json", body, 204}, {"conflict", architectCookie, "http://example.test", "application/json", body, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code := send(tc.cookie, tc.origin, tc.media, tc.body); code != tc.want {
				t.Fatalf("got %d want %d", code, tc.want)
			}
		})
	}
	req := httptest.NewRequest("GET", "/findings", nil)
	req.SetPathValue("projectID", project.ProjectID)
	req.AddCookie(viewerCookie)
	rec := httptest.NewRecorder()
	auth.RequireRoleWithStore(users, auth.RoleViewer)(ProjectFindingsHandler(store))(rec, req)
	if rec.Code != 200 {
		t.Fatalf("viewer read %d", rec.Code)
	}
	assertNoNullArrays(t, rec.Body.Bytes(), "is_direct")
	beforeStandard := get(project.ProjectID)[0]
	must(store.MarkStrategic(ctx, libs[0].ID, category.ID, "Common engine", "reviewer@example.test"))
	afterStandard := get(project.ProjectID)[0]
	if !afterStandard.NeedsReview || afterStandard.Fingerprint == beforeStandard.Fingerprint {
		t.Fatal("standard change not detected")
	}
	must(store.ReviewFinding(ctx, project.ProjectID, actor, input(afterStandard, "investigating")))
	must(store.OverrideClassification(ctx, libs[0].ID, "library", []string{category.ID}, "admin@example.test", "More precise evidence"))
	if !get(project.ProjectID)[0].NeedsReview {
		t.Fatal("classification revision not detected")
	}
	nextInventory, err := ParseProjectInventory(strings.NewReader(strings.ReplaceAll(reportAlphaSBOM, reportPurlA, "pkg:maven/com.example/lib-a@2.0.0")))
	must(err)
	_, err = store.ImportManualProject(ctx, "Review Alpha", "reviewer@example.test", nextInventory)
	must(err)
	nextLibs, err := store.LibrariesByPurls(ctx, []string{"pkg:maven/com.example/lib-a@2.0.0"})
	must(err)
	must(store.AttachCategory(ctx, nextLibs[0].ID, category.ID, "manual"))
	if !get(project.ProjectID)[0].NeedsReview {
		t.Fatal("version change not detected")
	}
	must(store.UnmarkStrategic(ctx, libs[0].ID, category.ID, "reviewer@example.test", "Review complete"))
	emptyInventory, err := ParseProjectInventory(strings.NewReader(reportBetaSBOM))
	must(err)
	_, err = store.ImportManualProject(ctx, "Review Alpha", "reviewer@example.test", emptyInventory)
	must(err)
	archived := get(project.ProjectID)
	if len(archived) != 1 || archived[0].Current || len(archived[0].History) != 5 {
		t.Fatalf("archive %+v", archived)
	}
	_, err = pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, actor)
	must(err)
	if get(project.ProjectID)[0].History[0].ActorEmail != "reviewer@example.test" {
		t.Fatal("deleting author lost audit")
	}
	versions, err := ParseProjectInventory(strings.NewReader(strings.ReplaceAll(reportAlphaSBOM, reportPurlB, "pkg:maven/com.example/lib-a@2.0.0")))
	must(err)
	versionProject, err := store.ImportManualProject(ctx, "Versions only", "reviewer@example.test", versions)
	must(err)
	if len(get(versionProject.ProjectID)) != 0 {
		t.Fatal("version drift treated as redundancy")
	}
	emptyProject, err := store.FindOrCreateProject(ctx, "Empty findings", "test")
	must(err)
	req = httptest.NewRequest("GET", "/findings", nil)
	req.SetPathValue("projectID", emptyProject.ID)
	rec = httptest.NewRecorder()
	ProjectFindingsHandler(store)(rec, req)
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty: %s", rec.Body.String())
	}
	must(store.DeleteProject(ctx, project.ProjectID))
	var count int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM finding_reviews WHERE project_id=$1`, project.ProjectID).Scan(&count))
	if count != 0 {
		t.Fatal("project history not removed")
	}
	for _, direction := range []string{"down", "up"} {
		sql, err := os.ReadFile("../db/migrations/0016_finding_reviews." + direction + ".sql")
		must(err)
		_, err = pool.Exec(ctx, string(sql))
		must(err)
	}
}

func TestFindingReviewInput(t *testing.T) {
	for _, in := range []FindingReviewInput{{Status: "approved", Reason: "ok"}, {Status: "both_needed", Reason: "  "}, {Status: "investigating", Reason: strings.Repeat("a", 4001)}} {
		if err := (*Store)(nil).ReviewFinding(context.Background(), "", "", in); !errors.Is(err, ErrReviewInput) {
			t.Fatalf("got %v", err)
		}
	}
}
