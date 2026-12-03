package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func createDriftLibrary(t *testing.T, store *Store, purl string) Library {
	t.Helper()
	lib, err := ParsePurl(purl)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateLibraries(context.Background(), "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", []NewLibrary{lib}); err != nil {
		t.Fatal(err)
	}
	listed, err := store.ListLibraries(context.Background(), LibraryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range listed {
		if candidate.Purl == purl {
			return candidate
		}
	}
	t.Fatalf("created library missing: %s", purl)
	return Library{}
}

func TestDashboardStats_PackageIdentityAndVersionDrift(t *testing.T) {
	pool := startTestPostgres(t)
	store := NewStore(pool)
	ctx := context.Background()
	makeLib := func(purl string) Library { return createDriftLibrary(t, store, purl) }
	one := makeLib("pkg:maven/example/shared@1.0?type=jar")
	onePom := makeLib("pkg:maven/example/shared@1.0?type=pom")
	oneSubpath := makeLib("pkg:maven/example/shared@1.0#sources")
	two := makeLib("pkg:maven/example/shared@2.0")
	twoEncoded := makeLib("pkg:maven/example/shared@2%2E0?type=jar")
	other := makeLib("pkg:maven/another/shared@1.0") // Same artifact name, different package.
	category := newTestCategory(t, pool, "identity")
	attachTestCategory(t, store, category, one, onePom, oneSubpath, two, twoEncoded, other)
	rankCategory := newTestCategory(t, pool, "rank-first")
	rankLibraries := newTestLibraries(t, store, pool, "maven", "rank", 3)
	attachTestCategory(t, store, rankCategory, rankLibraries...)
	variant := makeLib("pkg:maven/example/variant@1.0?type=jar")
	variantPom := makeLib("pkg:maven/example/variant@1.0?type=pom")
	missing := makeLib("pkg:maven/example/missing")
	missingKnown := makeLib("pkg:maven/example/missing@1.0")
	indirectOne := makeLib("pkg:maven/example/indirect@1.0")
	indirectTwo := makeLib("pkg:maven/example/indirect@2.0")
	unknown := makeLib("pkg:maven/example/indirect@3.0")
	legacy := makeLib("pkg:maven/example/indirect@4.0")
	makeLib("pkg:maven/example/indirect@5.0") // Catalog-only version.
	alpha := newTestProject(t, store, "Alpha", append([]Library{one, onePom, oneSubpath, other, variant, variantPom, missing, missingKnown, indirectOne}, rankLibraries...), nil)
	beta := newTestProject(t, store, "Beta", []Library{two, twoEncoded, unknown, legacy}, []Library{indirectTwo})
	if _, err := pool.Exec(ctx, `UPDATE project_libraries SET is_direct=NULL,role_source='unknown' WHERE project_id=$1 AND library_id=$2`, beta, unknown.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE project_libraries SET role_source='legacy' WHERE project_id=$1 AND library_id=$2`, beta, legacy.ID); err != nil {
		t.Fatal(err)
	}
	stats := dashboardStats(t, store)
	hotspot, ok := hotspotByName(stats, "identity")
	if !ok || hotspot.PackageCount != 2 || hotspot.LibraryCount != 6 {
		t.Fatalf("expected two canonical packages / six records, got %+v", stats.Hotspots)
	}
	if stats.Hotspots[0].CategoryName != "rank-first" || stats.Hotspots[0].PackageCount != 3 {
		t.Fatalf("three packages must rank above two packages with more records: %+v", stats.Hotspots)
	}
	if stats.VersionDriftPackages != 1 || len(stats.VersionDrift) != 1 {
		t.Fatalf("expected only shared to have explicit direct version drift: %+v", stats.VersionDrift)
	}
	drift := stats.VersionDrift[0]
	if drift.PackageKey != "maven:example:shared" || drift.ProjectCount != 2 || len(drift.Versions) != 2 {
		t.Fatalf("unexpected drift: %+v", drift)
	}
	for i, version := range []string{"1.0", "2.0"} {
		usage := drift.Versions[i]
		if usage.Version != version || len(usage.Projects) != 1 {
			t.Fatalf("qualifier/escape variants must collapse per version and project: %+v", usage)
		}
	}
	if drift.Versions[0].Projects[0].ID != alpha || drift.Versions[1].Projects[0].ID != beta {
		t.Fatalf("version-to-project mapping lost: %+v", drift)
	}
	rec := httptest.NewRecorder()
	DashboardHandler(store)(rec, httptest.NewRequest(http.MethodGet, "/api/dashboard", nil))
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	assertNoNullArrays(t, rec.Body.Bytes())
	// Replacing membership removes old version observations, not the library records.
	if err := store.ReplaceProjectLibraries(ctx, beta, []ProjectLibraryEntry{{LibraryID: one.ID, IsDirect: true}}); err != nil {
		t.Fatal(err)
	}
	stats = dashboardStats(t, store)
	if stats.VersionDriftPackages != 0 || stats.VersionDrift == nil || len(stats.VersionDrift) != 0 {
		t.Fatalf("historic versions must not retain drift: %+v", stats.VersionDrift)
	}
	// Classification is unrelated to version identity, and a single package
	// must not generate a hotspot even with several recorded versions.
	if err := store.ReplaceProjectLibraries(ctx, alpha, []ProjectLibraryEntry{{LibraryID: one.ID, IsDirect: true}, {LibraryID: two.ID, IsDirect: true}}); err != nil {
		t.Fatal(err)
	}
	stats = dashboardStats(t, store)
	if len(stats.Hotspots) != 0 || stats.UnreviewedHotspots != 0 || stats.VersionDriftPackages != 1 {
		t.Fatalf("versions must be separate from functional redundancy: %+v", stats)
	}
}

func TestDashboardStats_VersionDriftTopFive(t *testing.T) {
	pool := startTestPostgres(t)
	store := NewStore(pool)
	direct := make([]Library, 0)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		for _, version := range []string{"1", "2"} {
			direct = append(direct, createDriftLibrary(t, store, "pkg:maven/example/"+name+"@"+version))
		}
	}
	direct = append(direct, createDriftLibrary(t, store, "pkg:maven/example/g@3"))
	newTestProject(t, store, "Alpha", direct, nil)
	stats := dashboardStats(t, store)
	if stats.VersionDriftPackages != 7 || len(stats.VersionDrift) != 5 {
		t.Fatalf("expected five entries and exact total seven, got %+v", stats)
	}
	for i, key := range []string{"maven:example:g", "maven:example:a", "maven:example:b", "maven:example:c", "maven:example:d"} {
		if stats.VersionDrift[i].PackageKey != key {
			t.Fatalf("expected deterministic version-count/key order, got %+v", stats.VersionDrift)
		}
	}
}

func TestProjectReport_VersionsOfStrategicPackage(t *testing.T) {
	pool := startTestPostgres(t)
	store := NewStore(pool)
	ctx := context.Background()
	one := createDriftLibrary(t, store, "pkg:maven/example/chosen@1")
	two := createDriftLibrary(t, store, "pkg:maven/example/chosen@2")
	other := createDriftLibrary(t, store, "pkg:maven/example/alternative@1")
	category := newTestCategory(t, pool, "choice")
	attachTestCategory(t, store, category, one, two, other)
	project := newTestProject(t, store, "Alpha", []Library{two, other}, nil)
	if err := store.MarkStrategic(ctx, one.ID, category, "Keep package; version is not copied", "architect"); err != nil {
		t.Fatal(err)
	}
	assertFlags := func(samePackage, alternative bool) {
		t.Helper()
		rows, err := store.ProjectReport(ctx, project)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 {
			t.Fatalf("expected both project libraries, got %d", len(rows))
		}
		for _, row := range rows {
			want := alternative
			if row.LibraryID == two.ID {
				want = samePackage
				if row.Strategic {
					t.Fatal("an unselected version must not acquire a strategic designation")
				}
			}
			if row.RetireCandidate != want {
				t.Fatalf("unexpected retirement flag: %+v", row)
			}
		}
	}
	assertFlags(false, true)
	if _, err := pool.Exec(ctx, `UPDATE strategic_marks SET requires_review=true WHERE library_id=$1`, one.ID); err != nil {
		t.Fatal(err)
	}
	assertFlags(false, false)
	if err := store.MarkStrategic(ctx, one.ID, category, "Confirmed again", "architect"); err != nil {
		t.Fatal(err)
	}
	assertFlags(false, true)
	if err := store.UnmarkStrategic(ctx, one.ID, category, "Withdrawn", "architect"); err != nil {
		t.Fatal(err)
	}
	assertFlags(false, false)
}
