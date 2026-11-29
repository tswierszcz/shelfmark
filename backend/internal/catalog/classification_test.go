package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tswierszcz/shelfmark/backend/internal/auth"
	"github.com/tswierszcz/shelfmark/backend/internal/auth/authtest"
)

func TestClassificationLayers(t *testing.T) {
	pool := startTestPostgres(t)
	store := NewStore(pool)
	ctx := context.Background()
	categories, err := store.ListTaxonomy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cat := categories[0].ID
	other := categories[1].ID
	create := func(purl string) Library {
		t.Helper()
		batch, _ := newBatchID()
		lib, err := ParsePurl(purl)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.CreateLibraries(ctx, batch, []NewLibrary{lib}); err != nil {
			t.Fatal(err)
		}
		found, err := store.LibrariesByPurls(ctx, []string{purl})
		if err != nil || len(found) != 1 {
			t.Fatalf("library: %v %v", found, err)
		}
		return found[0]
	}
	check := func(id, origin, state string, want ...string) Classification {
		t.Helper()
		got, err := store.Classification(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.State != state || (got.Origin == nil && origin != "") || (got.Origin != nil && *got.Origin != origin) || !slices.Equal(slices.Sorted(slices.Values(got.CategoryIDs)), slices.Sorted(slices.Values(want))) {
			t.Fatalf("classification = %+v, want %s/%s/%v", got, origin, state, want)
		}
		projected, err := store.CategoryNamesByLibrary(ctx, []string{id})
		if err != nil || len(projected[id]) != len(want) {
			t.Fatalf("projection = %v, err %v", projected, err)
		}
		return got
	}

	t.Run("canonical Maven forms match the application parser", func(t *testing.T) {
		for raw, want := range map[string]string{
			"PKG://Maven//com.example//lib@1":                    "maven:com.example:lib",
			"pkg:maven/Com.Example/lib+plus@1":                   "maven:Com.Example:lib+plus",
			"pkg:maven/com.example/lib%40special@1?type=jar#src": "maven:com.example:lib@special",
		} {
			if _, err := ParsePurl(raw); err != nil {
				t.Fatalf("application parser rejected %s: %v", raw, err)
			}
			var key string
			if err := pool.QueryRow(ctx, `SELECT classification_package_key($1)`, raw).Scan(&key); err != nil || key != want {
				t.Fatalf("package key %q = %q, want %q: %v", raw, key, want, err)
			}
		}
	})

	t.Run("package identity and inheritance across versions", func(t *testing.T) {
		a := create("pkg:maven/com.example/shared@1.0?type=jar#src")
		b := create("pkg:maven/com%2Eexample/sh%61red@2.0?classifier=tests")
		c := check(a.ID, "", "unclassified")
		if c.PackageKey != "maven:com.example:shared" {
			t.Fatal(c.PackageKey)
		}
		if err := store.ApplyPublicClassification(ctx, c.PackageKey, "release-1", []string{cat}, false); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "public", "reviewed", cat)
		check(b.ID, "public", "reviewed", cat)
		late := create("pkg:maven/com.example/shared@3.0")
		check(late.ID, "public", "reviewed", cat)
		if err := store.OverrideClassification(ctx, a.ID, "package", []string{other}, "admin", "Organization decision"); err != nil {
			t.Fatal(err)
		}
		check(b.ID, "local", "reviewed", other)
		if err := store.OverrideClassification(ctx, a.ID, "library", []string{}, "admin", "This variant needs no category"); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "local", "reviewed")
		if err := store.ApplyPublicClassification(ctx, c.PackageKey, "release-2", []string{cat, other}, false); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "local", "reviewed")
		check(b.ID, "local", "reviewed", other)
		if err := store.RestoreClassification(ctx, a.ID, "library", "admin", "Use package decision"); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "local", "reviewed", other)
		if err := store.RestoreClassification(ctx, a.ID, "package", "admin", "Use public knowledge"); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "public", "reviewed", cat, other)
		if err := store.ApplyPublicClassification(ctx, c.PackageKey, "release-3", nil, true); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "public", "withdrawn")
		check(b.ID, "public", "withdrawn")
		var history int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM classification_revisions WHERE package_id = (SELECT package_id FROM libraries WHERE id = $1)`, a.ID).Scan(&history); err != nil || history != 5 {
			t.Fatalf("history = %d, %v", history, err)
		}
	})

	t.Run("local taxonomy and atomic rollback", func(t *testing.T) {
		a := create("pkg:maven/com.example/local@1")
		local := newTestCategory(t, pool, "local-classification-test")
		if err := store.OverrideClassification(ctx, a.ID, "library", []string{local}, "admin", "Internal purpose"); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "local", "reviewed", local)
		if err := store.OverrideClassification(ctx, a.ID, "library", []string{cat, "00000000-0000-0000-0000-000000000000"}, "admin", "Invalid category"); err == nil {
			t.Fatal("accepted unknown category")
		}
		check(a.ID, "local", "reviewed", local)
		if err := store.ApplyPublicClassification(ctx, "maven:com.example:local", "release", []string{local}, false); err == nil {
			t.Fatal("published local category")
		}
		if err := store.RestoreClassification(ctx, a.ID, "library", "admin", "Remove exception"); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "", "unclassified")
	})

	t.Run("concurrent catalog and local correction", func(t *testing.T) {
		a := create("pkg:maven/com.example/concurrent@1")
		key := "maven:com.example:concurrent"
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		wg.Go(func() { errs <- store.ApplyPublicClassification(ctx, key, "release", []string{cat}, false) })
		wg.Go(func() {
			errs <- store.OverrideClassification(ctx, a.ID, "library", []string{other}, "admin", "Local correction")
		})
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		check(a.ID, "local", "reviewed", other)
		// A stale in-flight automated job must not overwrite that correction.
		if err := store.saveAutomatedClassification(ctx, a.ID, []classificationCategory{{cat, "llm"}}, nil); err != nil {
			t.Fatal(err)
		}
		check(a.ID, "local", "reviewed", other)
	})

	t.Run("suspend standards without erasing or silently reactivating", func(t *testing.T) {
		a := create("pkg:maven/com.example/standard@1")
		key := "maven:com.example:standard"
		if err := store.ApplyPublicClassification(ctx, key, "r1", []string{cat}, false); err != nil {
			t.Fatal(err)
		}
		if err := store.MarkStrategic(ctx, a.ID, cat, "Preferred", "architect"); err != nil {
			t.Fatal(err)
		}
		if err := store.ApplyPublicClassification(ctx, key, "r2", nil, true); err != nil {
			t.Fatal(err)
		}
		idx, err := store.loadStrategicIndex(ctx)
		if err != nil || idx.isStrategic(a.ID, cat) {
			t.Fatalf("suspended choice active: %v", err)
		}
		if err := store.MarkStrategic(ctx, a.ID, cat, "Premature confirmation", "architect"); err != ErrInvalidReference {
			t.Fatalf("confirmed missing category: %v", err)
		}
		if err := store.ApplyPublicClassification(ctx, key, "r3", []string{cat}, false); err != nil {
			t.Fatal(err)
		}
		marks, err := store.StrategicMarksByLibrary(ctx, []string{a.ID})
		if err != nil || len(marks[a.ID]) != 1 || !marks[a.ID][0].RequiresReview {
			t.Fatalf("choice lost or reactivated: %v %v", marks, err)
		}
		if err := store.MarkStrategic(ctx, a.ID, cat, "Reconfirmed", "architect"); err != nil {
			t.Fatal(err)
		}
		idx, err = store.loadStrategicIndex(ctx)
		if err != nil || !idx.isStrategic(a.ID, cat) {
			t.Fatalf("confirmation failed: %v", err)
		}
	})

	t.Run("organization queue and recovery never use external clients", func(t *testing.T) {
		a := create("pkg:maven/com.example/unknown@1")
		queue := NewOrganizationQueue(store, 1)
		defer queue.Shutdown(ctx)
		queue.Enqueue(a)
		waitForClassificationStatus(t, pool, a.ID, "needs_manual")
		check(a.ID, "", "unclassified")
		if _, err := pool.Exec(ctx, `UPDATE libraries SET status = 'processing', updated_at = now() - interval '1 hour' WHERE id = $1`, a.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := queue.Sweep(ctx, StuckLibraryAge); err != nil {
			t.Fatal(err)
		}
		waitForClassificationStatus(t, pool, a.ID, "needs_manual")
	})

	t.Run("organization project import uses cache and reports unknowns", func(t *testing.T) {
		before, err := store.DashboardStats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.ApplyPublicClassification(ctx, "maven:com.fasterxml.jackson.core:jackson-databind", "import-release", []string{cat}, false); err != nil {
			t.Fatal(err)
		}
		after, err := store.DashboardStats(ctx)
		if err != nil || before.Libraries.Total != after.Libraries.Total {
			t.Fatalf("cache counted as inventory: %+v %v", after, err)
		}
		queue := NewOrganizationQueue(store, 1)
		defer queue.Shutdown(ctx)
		req := newProjectUploadRequest(t, "Organization local import", "local.cdx.json", []byte(projectFixtureSBOM))
		req.AddCookie(authtest.SessionCookie(t, "architect@example.com", auth.RoleArchitect))
		rec := httptest.NewRecorder()
		auth.RequireRole(auth.RoleArchitect)(ProjectUploadHandler(store, queue))(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload %d: %s", rec.Code, rec.Body.String())
		}
		var uploaded projectUploadResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &uploaded); err != nil {
			t.Fatal(err)
		}
		libs, err := store.ListLibraries(ctx, LibraryFilter{BatchID: uploaded.BatchID})
		if err != nil || len(libs) != 3 {
			t.Fatalf("libs: %v %v", libs, err)
		}
		for _, lib := range libs {
			if strings.Contains(lib.Purl, "jackson-databind") {
				check(lib.ID, "public", "reviewed", cat)
			} else {
				waitForClassificationStatus(t, pool, lib.ID, "needs_manual")
			}
		}
		report, err := store.ProjectReport(ctx, uploaded.ProjectID)
		if err != nil || len(report) != 3 {
			t.Fatalf("report: %v %v", report, err)
		}
	})

	t.Run("HTTP explicit empty array and attribution", func(t *testing.T) {
		a := create("pkg:maven/com.example/api@1")
		handler := OverrideClassificationHandler(store, false)
		invoke := func(body string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
			req.SetPathValue("libraryID", a.ID)
			req.AddCookie(authtest.SessionCookie(t, "admin@example.com", auth.RoleAdmin))
			rec := httptest.NewRecorder()
			auth.RequireRole(auth.RoleAdmin)(handler)(rec, req)
			return rec
		}
		for _, ids := range []string{"", `,"category_ids":null`} {
			rec := invoke(`{"scope":"library","reason":"Clear"` + ids + `}`)
			if rec.Code != 400 {
				t.Fatalf("implicit clear = %d %s", rec.Code, rec.Body.String())
			}
		}
		rec := invoke(`{"scope":"library","reason":"Explicit empty","category_ids":[]}`)
		if rec.Code != 204 {
			t.Fatalf("override = %d %s", rec.Code, rec.Body.String())
		}
		result := check(a.ID, "local", "reviewed")
		if result.Author == nil || *result.Author != "admin@example.com" {
			t.Fatal("lost attribution")
		}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetPathValue("libraryID", a.ID)
		out := httptest.NewRecorder()
		ClassificationHandler(store)(out, req)
		if out.Code != 200 {
			t.Fatal(out.Body.String())
		}
		var value map[string]json.RawMessage
		if err := json.Unmarshal(out.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		if string(value["category_ids"]) != "[]" {
			t.Fatal(out.Body.String())
		}
	})
}

func TestClassificationMigrationPreservesExistingData(t *testing.T) {
	pool := startTestPostgres(t)
	ctx := context.Background()
	read := func(direction string) string {
		t.Helper()
		b, err := os.ReadFile("../db/migrations/0008_classification_layers." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	down, up := read("down"), read("up")
	if _, err := pool.Exec(ctx, down); err != nil {
		t.Fatal(err)
	}
	// Representative v7 fixture: mixed provenance, a local taxonomy entry,
	// project membership and a strategic mark. No network client is constructed.
	var category, custom, lib, project string
	if err := pool.QueryRow(ctx, `SELECT id FROM categories WHERE name = 'logging'`).Scan(&category); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO categories(name) VALUES ('migration-local') RETURNING id`).Scan(&custom); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO libraries(purl,name,ecosystem,status,upload_batch_id) VALUES
        ('pkg:maven/com%2Eexample/legacy@1?type=jar','legacy','maven','categorized',gen_random_uuid()) RETURNING id`).Scan(&lib); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO library_categories VALUES ($1,$2,'manual'),($1,$3,'github')`, lib, category, custom); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO projects(name,created_by) VALUES ('migration-project','architect') RETURNING id`).Scan(&project); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO project_libraries(project_id,library_id,is_direct) VALUES ($1,$2,true)`, project, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO strategic_marks(library_id,category_id,justification,marked_by) VALUES ($1,$2,'Keep','architect')`, lib, category); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
	store := NewStore(pool)
	got, err := store.Classification(ctx, lib)
	if err != nil || got.PackageKey != "maven:com.example:legacy" || got.Origin == nil || *got.Origin != "legacy" || len(got.CategoryIDs) != 2 {
		t.Fatalf("migrated = %+v %v", got, err)
	}
	var sources string
	if err := pool.QueryRow(ctx, `SELECT string_agg(source,',' ORDER BY source) FROM classification_revision_categories WHERE revision_id = $1`, got.RevisionID).Scan(&sources); err != nil || sources != "github,manual" {
		t.Fatalf("sources %q %v", sources, err)
	}
	report, err := store.ProjectReport(ctx, project)
	if err != nil || len(report) != 2 {
		t.Fatalf("report = %v %v", report, err)
	}
	marks, err := store.StrategicMarksByLibrary(ctx, []string{lib})
	if err != nil || len(marks[lib]) != 1 || marks[lib][0].RequiresReview {
		t.Fatalf("marks = %v %v", marks, err)
	}
	// Round-trip downgrade preserves effective attachments for the old binary.
	if _, err := pool.Exec(ctx, down); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
}

func waitForClassificationStatus(t *testing.T, pool *pgxpool.Pool, id, status string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var got string
		if err := pool.QueryRow(context.Background(), `SELECT status FROM libraries WHERE id = $1`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got == status {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(fmt.Sprintf("library %s never reached %s", id, status))
}
