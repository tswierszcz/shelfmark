package catalog

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	protocol "github.com/tswierszcz/shelfmark/backend/internal/catalogprotocol"
)

func TestPublicCatalogActivationAndRollback(t *testing.T) {
	pool := startTestPostgres(t)
	s := NewStore(pool)
	ctx := context.Background()
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	keys := map[string]ed25519.PublicKey{"key": public}
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	cats := []protocol.Category{{Key: "public:utility", Name: "utility"}}
	makeBundle := func(id string, seq int64, withdrawn bool) protocol.Bundle {
		t.Helper()
		classes := make([]protocol.Classification, 0)
		for _, key := range []string{"maven:example:a", "maven:example:b", "maven:example:cache-only"} {
			state := "reviewed"
			categoryKeys := []string{"public:utility"}
			if withdrawn {
				state = "withdrawn"
				categoryKeys = []string{}
			}
			classes = append(classes, protocol.Classification{PackageKey: key, RevisionID: "source-" + strings.ReplaceAll(key, ":", "-"), State: state, CategoryKeys: categoryKeys, Evidence: []protocol.Evidence{{URL: "https://example.test/fixture", Summary: "Synthetic fixture"}}, ReviewedBy: "synthetic-reviewer", ReviewedAt: at, Reason: "Synthetic reviewed classification"})
		}
		b, err := protocol.Build(protocol.Manifest{ReleaseID: id, ReleaseSeq: seq, KeyID: "key", CreatedAt: at}, cats, classes, private)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	r1, r2 := makeBundle("release-1", 1, false), makeBundle("release-2", 2, true)
	inventory, err := ParseProjectInventory(strings.NewReader(`{"bomFormat":"CycloneDX","specVersion":"1.5","metadata":{"component":{"type":"application","name":"fixture","bom-ref":"root"}},"components":[{"type":"library","name":"a","bom-ref":"a","purl":"pkg:maven/example/a@1"},{"type":"library","name":"b","bom-ref":"b","purl":"pkg:maven/example/b@1"}],"dependencies":[{"ref":"root","dependsOn":["a","b"]},{"ref":"a","dependsOn":[]},{"ref":"b","dependsOn":[]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	imported, err := s.ImportManualProject(ctx, "fixture", "architect", inventory)
	if err != nil {
		t.Fatal(err)
	}
	var before int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM libraries`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err = s.StagePublicCatalog(ctx, "central", r1, keys); err != nil {
		t.Fatal(err)
	}
	if err = s.StagePublicCatalog(ctx, "central", r1, keys); err != nil {
		t.Fatal("idempotent stage", err)
	}
	report, err := s.ProjectReport(ctx, imported.ProjectID)
	if err != nil || len(report) != 2 || report[0].CategoryID != nil {
		t.Fatal("staging changed report", report, err)
	}
	preview, err := s.PreviewPublicCatalog(ctx, "release-1", keys)
	if err != nil || preview.Changed != 2 || preview.PublicPackages != 3 {
		t.Fatal(preview, err)
	}
	activate := func(id string) {
		t.Helper()
		p, err := s.PreviewPublicCatalog(ctx, id, keys)
		if err != nil {
			t.Fatal(err)
		}
		active := ""
		if p.ActiveID != nil {
			active = *p.ActiveID
		}
		if err = s.ActivatePublicCatalog(ctx, id, active, p.Digest, "admin", "Reviewed preview", p.Rollback, keys); err != nil {
			t.Fatal(err)
		}
	}
	activate("release-1")
	report, err = s.ProjectReport(ctx, imported.ProjectID)
	if err != nil || len(report) != 2 || report[0].CategoryID == nil || report[0].CatalogReleaseID == nil || *report[0].CatalogReleaseID != "release-1" {
		t.Fatal(report, err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM libraries`).Scan(&count); err != nil || count != before {
		t.Fatal("cache inflated inventory", count, err)
	}
	stats, err := s.DashboardStats(ctx)
	if err != nil || stats.Libraries.Total != before {
		t.Fatal("cache changed dashboard inventory", stats, err)
	}
	// A future version uses the active cache without an external lookup.
	if err = s.CreateLibraries(ctx, "11111111-1111-4111-8111-111111111111", []NewLibrary{{Purl: "pkg:maven/example/a@2", Name: "example/a", Ecosystem: "maven"}}); err != nil {
		t.Fatal(err)
	}
	var categorized int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM libraries WHERE status='categorized'`).Scan(&categorized); err != nil || categorized != 3 {
		t.Fatal(categorized, err)
	}
	categoryID := *report[0].CategoryID
	libraryA, libraryB := report[0].LibraryID, report[1].LibraryID
	if err = s.MarkStrategic(ctx, libraryA, categoryID, "Synthetic standard", "architect"); err != nil {
		t.Fatal(err)
	}
	if err = s.StagePublicCatalog(ctx, "central", r2, keys); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewPublicCatalog(ctx, "release-2", keys)
	if err != nil || p.Suspended != 1 || p.Changed != 3 {
		t.Fatal(p, err)
	}
	// Override after preview invalidates activation; it cannot be silently lost.
	if err = s.OverrideClassification(ctx, libraryB, "library", []string{categoryID}, "admin", "Keep local choice"); err != nil {
		t.Fatal(err)
	}
	if err = s.ActivatePublicCatalog(ctx, "release-2", "release-1", p.Digest, "admin", "Stale preview", false, keys); !errors.Is(err, ErrCatalogPreview) {
		t.Fatal("accepted stale preview", err)
	}
	activate("release-2")
	classification, err := s.Classification(ctx, libraryB)
	if err != nil || classification.Origin == nil || *classification.Origin != "local" || len(classification.CategoryIDs) != 1 {
		t.Fatal(classification, err)
	}
	var review bool
	if err = pool.QueryRow(ctx, `SELECT requires_review FROM strategic_marks WHERE library_id=$1`, libraryA).Scan(&review); err != nil || !review {
		t.Fatal("standard not suspended", err)
	}
	report, err = s.ProjectReport(ctx, imported.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range report {
		if row.RetireCandidate {
			t.Fatal("withdrawal activated retire", row)
		}
	}
	if err = s.StagePublicCatalog(ctx, "central", r1, keys); !errors.Is(err, ErrCatalogRollback) {
		t.Fatal("accepted old latest", err)
	}
	rollback, err := s.PreviewPublicCatalog(ctx, "release-1", keys)
	if err != nil || !rollback.Rollback {
		t.Fatal(rollback, err)
	}
	if err = s.ActivatePublicCatalog(ctx, "release-1", "release-2", rollback.Digest, "admin", "Must explicitly rollback", false, keys); !errors.Is(err, ErrCatalogRollback) {
		t.Fatal(err)
	}
	activate("release-1")
	if err = pool.QueryRow(ctx, `SELECT requires_review FROM strategic_marks WHERE library_id=$1`, libraryA).Scan(&review); err != nil || !review {
		t.Fatal("rollback cleared review", err)
	}
	state, err := s.PublicCatalogStatus(ctx)
	if err != nil || state.HighestSeq != 2 || state.ActiveID == nil || *state.ActiveID != "release-1" {
		t.Fatal(state, err)
	}
	if err = s.StagePublicCatalog(ctx, "other", r2, keys); !errors.Is(err, ErrCatalogConflict) {
		t.Fatal("mixed catalog sources", err)
	}

	// A correction racing activation always survives: either it runs afterwards,
	// or its newer revision invalidates the activation's preview under the lock.
	racePreview, err := s.PreviewPublicCatalog(ctx, "release-2", keys)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var activationErr, overrideErr error
	wg.Go(func() {
		activationErr = s.ActivatePublicCatalog(ctx, "release-2", "release-1", racePreview.Digest, "admin", "Concurrent activation", false, keys)
	})
	wg.Go(func() {
		overrideErr = s.OverrideClassification(ctx, libraryA, "library", []string{categoryID}, "admin", "Concurrent local correction")
	})
	wg.Wait()
	if overrideErr != nil || (activationErr != nil && !errors.Is(activationErr, ErrCatalogPreview)) {
		t.Fatal(activationErr, overrideErr)
	}
	chosen, err := s.Classification(ctx, libraryA)
	if err != nil || chosen.Origin == nil || *chosen.Origin != "local" || len(chosen.CategoryIDs) != 1 {
		t.Fatal("racing correction lost", chosen, err)
	}
	activate("release-1")

	// Corrupt or untrusted content cannot stage, preview or activate over valid data.
	bad := r2
	bad.Envelope.Signature = []byte("corrupt")
	if err = s.StagePublicCatalog(ctx, "central", bad, keys); err == nil {
		t.Fatal("staged bad signature")
	}
	if _, err = pool.Exec(ctx, `UPDATE public_catalog_releases SET signature='corrupt' WHERE release_id='release-2'`); err != nil {
		t.Fatal(err)
	}
	if err = s.StagePublicCatalog(ctx, "central", r2, keys); !errors.Is(err, ErrCatalogConflict) {
		t.Fatal("claimed corrupted retained bytes were identical", err)
	}
	if _, err = s.PreviewPublicCatalog(ctx, "release-2", keys); err == nil {
		t.Fatal("preview accepted corrupt cache")
	}
	if err = s.ActivatePublicCatalog(ctx, "release-2", "release-1", "any", "admin", "Bad bytes", false, keys); err == nil {
		t.Fatal("activated corrupt cache")
	}
	// A name collision with a local category rolls back projection and active ID.
	if _, err = pool.Exec(ctx, `INSERT INTO categories(name,taxonomy_key) VALUES('local collision','local:fixture')`); err != nil {
		t.Fatal(err)
	}
	collisionCats := []protocol.Category{{Key: "public:new", Name: "local collision"}}
	collision, err := protocol.Build(protocol.Manifest{ReleaseID: "release-3", ReleaseSeq: 3, KeyID: "key", CreatedAt: at}, collisionCats, []protocol.Classification{}, private)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.StagePublicCatalog(ctx, "central", collision, keys); err != nil {
		t.Fatal(err)
	}
	cp, err := s.PreviewPublicCatalog(ctx, "release-3", keys)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ActivatePublicCatalog(ctx, "release-3", "release-1", cp.Digest, "admin", "Name conflict", false, keys); err == nil {
		t.Fatal("name conflict activated")
	}
	state, err = s.PublicCatalogStatus(ctx)
	if err != nil || *state.ActiveID != "release-1" {
		t.Fatal(state, err)
	}
}

func TestPublicCatalogConcurrentActivationAndMigration(t *testing.T) {
	pool := startTestPostgres(t)
	s := NewStore(pool)
	ctx := context.Background()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	keys := map[string]ed25519.PublicKey{"key": pub}
	b, err := protocol.Build(protocol.Manifest{ReleaseID: "one", ReleaseSeq: 1, KeyID: "key", CreatedAt: time.Now()}, []protocol.Category{}, []protocol.Classification{}, priv)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() { errs[i] = s.StagePublicCatalog(ctx, "central", b, keys) })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatal(errs)
	}
	p, err := s.PreviewPublicCatalog(ctx, "one", keys)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		wg.Go(func() {
			errs[i] = s.ActivatePublicCatalog(ctx, "one", "", p.Digest, "admin", "Concurrent activation", false, keys)
		})
	}
	wg.Wait()
	successes := 0
	for _, err := range errs {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrCatalogPreview) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatal(errs)
	}
	for _, direction := range []string{"down", "up"} {
		sql, err := os.ReadFile("../db/migrations/0011_public_catalog_cache." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	state, err := s.PublicCatalogStatus(ctx)
	if err != nil || state.Releases == nil || len(state.Releases) != 0 {
		t.Fatal(state, err)
	}
}
