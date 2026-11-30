package catalog

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestDependencyTrackStore(t *testing.T) {
	pool := startTestPostgres(t)
	s := NewStore(pool)
	ctx := context.Background()
	source, err := s.EnsureIntegrationSource(ctx, "mock-installation")
	if err != nil {
		t.Fatal(err)
	}
	uuid := "11111111-1111-4111-8111-111111111111"
	project, err := s.SelectManagedProject(ctx, source, uuid, "Shared name", "1", "architect")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.SelectManagedProject(ctx, source, "22222222-2222-4222-8222-222222222222", "Shared name", "2", "architect")
	if err != nil || other == project {
		t.Fatal(other, err)
	}
	manual, err := s.FindOrCreateProject(ctx, "shared NAME", "architect")
	if err != nil || manual.ID == project {
		t.Fatal(manual, err)
	}
	var wg sync.WaitGroup
	ids := make([]string, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Go(func() { ids[i], errs[i] = s.EnqueueProjectSync(ctx, source, uuid, "architect", nil) })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || ids[0] != ids[1] {
		t.Fatal(ids, errs)
	}
	run, err := s.ClaimProjectSync(ctx, source)
	if err != nil || run == nil {
		t.Fatal(run, err)
	}
	if second, err := s.ClaimProjectSync(ctx, source); err != nil || second != nil {
		t.Fatal(second, err)
	}
	inventory, err := ParseProjectInventory(strings.NewReader(fixtureProjectSBOMFullGraph))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinalizeProjectSync(ctx, *run, "Renamed project", "new-version", inventory); err != nil {
		t.Fatal(err)
	}
	managed, err := s.ListManagedProjects(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	var selected ManagedProject
	for _, p := range managed {
		if p.UUID == uuid {
			selected = p
		}
	}
	if selected.ProjectID != project || selected.Name != "Renamed project" || selected.Version != "new-version" || selected.Status != "succeeded" || selected.Imported != 3 {
		t.Fatalf("unexpected metadata: %+v", selected)
	}
	before, err := s.ProjectReport(ctx, project)
	if err != nil || len(before) != 3 {
		t.Fatal(before, err)
	}
	libs, err := s.LibrariesByPurls(ctx, []string{inventory.Libraries[0].Purl})
	if err != nil {
		t.Fatal(err)
	}
	cats, err := s.ListTaxonomy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.OverrideClassification(ctx, libs[0].ID, "library", []string{cats[0].ID}, "admin", "Keep local decision"); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteProject(ctx, project); !errors.Is(err, ErrManagedProject) {
		t.Fatalf("deleted managed project: %v", err)
	}
	if err = s.ReplaceProjectLibraries(ctx, project, nil); !errors.Is(err, ErrManagedProject) {
		t.Fatalf("replaced managed project: %v", err)
	}

	enqueueClaim := func() *SyncRun {
		t.Helper()
		if _, err := s.EnqueueProjectSync(ctx, source, uuid, "architect", nil); err != nil {
			t.Fatal(err)
		}
		r, err := s.ClaimProjectSync(ctx, source)
		if err != nil || r == nil {
			t.Fatal(r, err)
		}
		return r
	}
	failed := enqueueClaim()
	if err = s.FailProjectSync(ctx, *failed, "unauthorized", nil); err != nil {
		t.Fatal(err)
	}
	after, err := s.ProjectReport(ctx, project)
	if err != nil || len(after) != len(before) {
		t.Fatal("failure changed inventory", after, err)
	}

	empty, err := ParseProjectInventory(strings.NewReader(`{"bomFormat":"CycloneDX","specVersion":"1.5","components":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	r := enqueueClaim()
	if err = s.FinalizeProjectSync(ctx, *r, "empty", "1", empty); !errors.Is(err, ErrEmptyInventory) {
		t.Fatal(err)
	}
	if err = s.FailProjectSync(ctx, *r, "empty_confirmation_required", &empty.Digest); err != nil {
		t.Fatal(err)
	}
	wrong := "wrong"
	if _, err = s.EnqueueProjectSync(ctx, source, uuid, "architect", &wrong); !errors.Is(err, ErrEmptyInventory) {
		t.Fatal("accepted unrelated empty confirmation", err)
	}
	// A nonempty but unsupported BOM can never be confirmed as empty.
	unsupported, err := ParseProjectInventory(strings.NewReader(`{"bomFormat":"CycloneDX","specVersion":"1.5","components":[{"type":"library","name":"unsupported","purl":"pkg:npm/pkg@1"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnqueueProjectSync(ctx, source, uuid, "architect", &empty.Digest); err != nil {
		t.Fatal(err)
	}
	r, err = s.ClaimProjectSync(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinalizeProjectSync(ctx, *r, "unsupported", "1", unsupported); !errors.Is(err, ErrUnsupportedInventory) {
		t.Fatal(err)
	}
	if err = s.FailProjectSync(ctx, *r, "no_supported_components", nil); err != nil {
		t.Fatal(err)
	}
	after, err = s.ProjectReport(ctx, project)
	if err != nil || len(after) != 3 {
		t.Fatal("unsupported inventory changed report", err)
	}

	stale := enqueueClaim()
	if _, err = pool.Exec(ctx, `UPDATE project_sync_runs SET lease_until=now()-interval '1 second' WHERE id=$1`, stale.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.RecoverProjectSyncs(ctx, source); err != nil {
		t.Fatal(err)
	}
	recovered, err := s.ClaimProjectSync(ctx, source)
	if err != nil || recovered == nil || recovered.ID == stale.ID {
		t.Fatal(recovered, err)
	}
	if err = s.FinalizeProjectSync(ctx, *stale, "stale", "1", inventory); !errors.Is(err, ErrStaleSync) {
		t.Fatal("stale overwrite", err)
	}
	if err = s.FinalizeProjectSync(ctx, *recovered, "Recovered", "2", inventory); err != nil {
		t.Fatal(err)
	}
	result, err := s.Classification(ctx, libs[0].ID)
	if err != nil || result.Origin == nil || *result.Origin != "local" {
		t.Fatal("lost local correction", result, err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM libraries`).Scan(&count); err != nil || count != 3 {
		t.Fatal("duplicate libraries", count, err)
	}

	r = enqueueClaim()
	if err = s.SetManagedProjectEnabled(ctx, source, uuid, false); err != nil {
		t.Fatal(err)
	}
	if err = s.SetManagedProjectEnabled(ctx, source, uuid, true); err != nil {
		t.Fatal(err)
	}
	if err = s.FinalizeProjectSync(ctx, *r, "disabled worker", "3", inventory); !errors.Is(err, ErrStaleSync) {
		t.Fatal("disabled in-flight update", err)
	}
	r = enqueueClaim()
	if err = s.FinalizeProjectSync(ctx, *r, "empty again", "3", empty); !errors.Is(err, ErrEmptyInventory) {
		t.Fatal(err)
	}
	if err = s.FailProjectSync(ctx, *r, "empty_confirmation_required", &empty.Digest); err != nil {
		t.Fatal(err)
	}
	// Explicit, project-bound empty confirmation succeeds only after re-fetch.
	if _, err = s.EnqueueProjectSync(ctx, source, uuid, "architect", &empty.Digest); err != nil {
		t.Fatal(err)
	}
	r, err = s.ClaimProjectSync(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinalizeProjectSync(ctx, *r, "Confirmed empty", "3", empty); err != nil {
		t.Fatal(err)
	}
	after, err = s.ProjectReport(ctx, project)
	if err != nil || len(after) != 0 {
		t.Fatal("empty confirmation did not apply", after, err)
	}
	runs, err := s.ProjectSyncRuns(ctx, project)
	if err != nil || len(runs) < 6 {
		t.Fatal(runs, err)
	}
}

func TestProjectImportRollbackAndUnknown(t *testing.T) {
	pool := startTestPostgres(t)
	s := NewStore(pool)
	ctx := context.Background()
	inventory, err := ParseProjectInventory(strings.NewReader(fixtureProjectSBOMNoDependencies))
	if err != nil {
		t.Fatal(err)
	}
	imported, err := s.ImportManualProject(ctx, "unknown roles", "architect", inventory)
	if err != nil {
		t.Fatal(err)
	}
	report, err := s.ProjectReport(ctx, imported.ProjectID)
	if err != nil || len(report) != 2 {
		t.Fatal(report, err)
	}
	cats, err := s.ListTaxonomy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range report {
		if row.DependencyRole != "unknown" {
			t.Fatal(row)
		}
		if err = s.AttachCategory(ctx, row.LibraryID, cats[0].ID, "manual"); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.MarkStrategic(ctx, report[0].LibraryID, cats[0].ID, "Standard", "architect"); err != nil {
		t.Fatal(err)
	}
	report, err = s.ProjectReport(ctx, imported.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range report {
		if row.RetireCandidate {
			t.Fatal("unknown flagged for retirement")
		}
	}
	// Force a later insert failure after the old membership was deleted.
	inventory.Libraries = append(inventory.Libraries, NewLibrary{Purl: "invalid", Name: "bad", Ecosystem: "maven"})
	if _, err = s.ImportManualProject(ctx, "unknown roles", "architect", inventory); err == nil {
		t.Fatal("invalid inventory committed")
	}
	report, err = s.ProjectReport(ctx, imported.ProjectID)
	if err != nil || len(report) != 2 {
		t.Fatal("rollback lost membership", report, err)
	}
}

func TestDependencyTrackMigration(t *testing.T) {
	pool := startTestPostgres(t)
	ctx := context.Background()
	read := func(direction string) string {
		t.Helper()
		b, err := os.ReadFile("../db/migrations/0009_dependency_track." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	down, up := read("down"), read("up")
	scheduleDown, err := os.ReadFile("../db/migrations/0010_dependency_track_schedule.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(scheduleDown)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, down); err != nil {
		t.Fatal(err)
	}
	s := NewStore(pool)
	// v8 columns: create the representative fixture without the new application queries.
	var project, lib string
	if err := pool.QueryRow(ctx, `INSERT INTO projects(name,created_by) VALUES('legacy','architect') RETURNING id`).Scan(&project); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO libraries(purl,name,upload_batch_id) VALUES('pkg:maven/com.example/legacy@1','legacy',gen_random_uuid()) RETURNING id`).Scan(&lib); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO project_libraries VALUES($1,$2,true)`, project, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
	scheduleUp, err := os.ReadFile("../db/migrations/0010_dependency_track_schedule.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(scheduleUp)); err != nil {
		t.Fatal(err)
	}
	report, err := s.ProjectReport(ctx, project)
	if err != nil || len(report) != 1 || report[0].RoleSource != "legacy" {
		t.Fatal(report, err)
	}
	source, err := s.EnsureIntegrationSource(ctx, "migration")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SelectManagedProject(ctx, source, "11111111-1111-4111-8111-111111111111", "legacy", "v2", "architect"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, down); err == nil {
		t.Fatal("downgrade silently accepted name collisions")
	}
}
