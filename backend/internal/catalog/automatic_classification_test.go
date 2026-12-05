package catalog

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type automaticFinder struct {
	calls   atomic.Int32
	missing bool
}

func (f *automaticFinder) FindRepo(context.Context, string, string, string) (string, bool, error) {
	f.calls.Add(1)
	return "example/library", !f.missing, nil
}

func TestDTAutomaticClassificationFlow(t *testing.T) {
	pool := startTestPostgres(t)
	s, ctx := NewStore(pool), context.Background()
	source, err := s.EnsureIntegrationSource(ctx, "automatic-installation")
	if err != nil {
		t.Fatal(err)
	}
	uuid := "11111111-1111-4111-8111-111111111111"
	project, err := s.SelectManagedProject(ctx, source, uuid, "Automatic test", "1", "architect")
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := ParseProjectInventory(strings.NewReader(fixtureProjectSBOMFullGraph))
	if err != nil {
		t.Fatal(err)
	}
	syncInventory := func() {
		t.Helper()
		if _, err := s.EnqueueProjectSync(ctx, source, uuid, "architect", nil); err != nil {
			t.Fatal(err)
		}
		run, err := s.ClaimProjectSync(ctx, source)
		if err != nil || run == nil {
			t.Fatal(run, err)
		}
		if err := s.FinalizeProjectSync(ctx, *run, "Automatic test", "1", inventory); err != nil {
			t.Fatal(err)
		}
	}
	syncInventory()
	purls := make([]string, 0)
	for _, lib := range inventory.Libraries {
		purls = append(purls, lib.Purl)
	}
	libs, err := s.LibrariesByPurls(ctx, purls)
	if err != nil || len(libs) != 3 {
		t.Fatal(libs, err)
	}
	categories, err := s.ListTaxonomy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	public, local, unknown := libs[0], libs[1], libs[2]
	publicClass, err := s.Classification(ctx, public.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyPublicClassification(ctx, publicClass.PackageKey, "release-1", []string{categories[0].ID}, false); err != nil {
		t.Fatal(err)
	}
	// Intentionally empty human decisions must never invoke AI.
	if err := s.OverrideClassification(ctx, local.ID, "library", []string{}, "admin", "No category applies"); err != nil {
		t.Fatal(err)
	}
	beforeLocal, _ := s.Classification(ctx, local.ID)
	var wg sync.WaitGroup
	var requested atomic.Int32
	for range 2 {
		wg.Go(func() {
			jobs, err := s.RequestDTClassifications(ctx, source)
			if err != nil {
				t.Error(err)
				return
			}
			requested.Add(int32(len(jobs)))
			for _, job := range jobs {
				if job.ID != unknown.ID {
					t.Errorf("scheduled known library: %s", job.ID)
				}
			}
		})
	}
	wg.Wait()
	if requested.Load() != 1 {
		t.Fatalf("requested %d jobs, want 1", requested.Load())
	}
	// Crash between durable request and Enqueue, followed by another import.
	syncInventory()
	pollUntilStatus(t, s, unknown.ID, unknown.UploadBatchID, "pending", time.Second)
	finder := &automaticFinder{}
	queue := NewAutomaticQueue(s, []RepoFinder{finder}, &fakeTopicsFetcher{}, &fakeCategorizer{categories: []string{categories[0].Name}, confident: true}, 1)
	t.Cleanup(func() { queue.Shutdown(context.Background()) })
	if n, err := queue.Sweep(ctx, 0); err != nil || n != 1 {
		t.Fatalf("recovery = %d, %v", n, err)
	}
	pollUntilStatus(t, s, unknown.ID, unknown.UploadBatchID, "categorized", 5*time.Second)
	if finder.calls.Load() != 1 {
		t.Fatalf("external calls = %d", finder.calls.Load())
	}
	for _, known := range []Library{public, local} {
		queue.process(known)
	}
	if finder.calls.Load() != 1 {
		t.Fatal("reclassified existing knowledge")
	}
	afterLocal, _ := s.Classification(ctx, local.ID)
	if *beforeLocal.RevisionID != *afterLocal.RevisionID {
		t.Fatal("replaced local decision")
	}
	syncInventory()
	if jobs, err := s.RequestDTClassifications(ctx, source); err != nil || len(jobs) != 0 {
		t.Fatal(jobs, err)
	}
	projects, err := s.ListManagedProjects(ctx, source)
	if err != nil || len(projects) != 1 || projects[0].ProjectID != project || projects[0].Classification.Categorized != 3 {
		t.Fatal(projects, err)
	}
	// A withdrawal is a known catalog decision, not a missing entry.
	if err := s.ApplyPublicClassification(ctx, publicClass.PackageKey, "release-2", nil, true); err != nil {
		t.Fatal(err)
	}
	queue.process(public)
	if finder.calls.Load() != 1 {
		t.Fatal("reclassified a withdrawn entry")
	}

	// Uncertain and failed attempts stay terminal across repeated imports.
	if _, err := pool.Exec(ctx, `DELETE FROM classification_revisions WHERE library_id=$1`, unknown.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE libraries SET automatic_classification_requested_at=NULL WHERE id=$1`, unknown.ID); err != nil {
		t.Fatal(err)
	}
	syncInventory()
	jobs, err := s.RequestDTClassifications(ctx, source)
	if err != nil || len(jobs) != 1 {
		t.Fatal(jobs, err)
	}
	missing := &automaticFinder{missing: true}
	uncertain := NewAutomaticQueue(s, []RepoFinder{missing}, &fakeTopicsFetcher{}, &fakeCategorizer{}, 1)
	t.Cleanup(func() { uncertain.Shutdown(context.Background()) })
	uncertain.process(jobs[0])
	uncertain.process(jobs[0]) // A delayed duplicate submission must not retry an uncertain result.
	if missing.calls.Load() != 1 {
		t.Fatal("stale submission repeated external work")
	}
	syncInventory()
	pollUntilStatus(t, s, unknown.ID, unknown.UploadBatchID, "needs_manual", time.Second)
	if again, err := s.RequestDTClassifications(ctx, source); err != nil || len(again) != 0 {
		t.Fatal(again, err)
	}
	failure := "Transport unavailable"
	if err := s.UpdateLibraryStatus(ctx, unknown.ID, "failed", nil, &failure); err != nil {
		t.Fatal(err)
	}
	syncInventory()
	got := pollUntilStatus(t, s, unknown.ID, unknown.UploadBatchID, "failed", time.Second)
	if got.ErrorDetail == nil || *got.ErrorDetail != failure {
		t.Fatal("import erased failure detail")
	}
	if err := s.UpdateLibraryStatus(ctx, unknown.ID, "processing", nil, nil); err != nil {
		t.Fatal(err)
	}
	syncInventory()
	pollUntilStatus(t, s, unknown.ID, unknown.UploadBatchID, "processing", time.Second)
	if _, err := pool.Exec(ctx, `UPDATE libraries SET updated_at=now()-interval '11 minutes' WHERE id=$1`, unknown.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := uncertain.Sweep(ctx, StuckLibraryAge); err != nil || n != 1 {
		t.Fatalf("processing recovery = %d, %v", n, err)
	}
	pollUntilStatus(t, s, unknown.ID, unknown.UploadBatchID, "needs_manual", 5*time.Second)
	if missing.calls.Load() != 2 {
		t.Fatal("orphaned processing job was not recovered")
	}
}
