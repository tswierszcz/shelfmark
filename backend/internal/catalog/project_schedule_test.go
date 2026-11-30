package catalog

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestProjectSyncScheduling(t *testing.T) {
	pool := startTestPostgres(t)
	s := NewStore(pool)
	ctx := context.Background()
	source, err := s.EnsureIntegrationSource(ctx, "schedule")
	if err != nil {
		t.Fatal(err)
	}
	uuid := "11111111-1111-4111-8111-111111111111"
	project, err := s.SelectManagedProject(ctx, source, uuid, "Scheduled", "1", "architect")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	schedule := func(at time.Time, want int64) {
		t.Helper()
		n, err := s.ScheduleProjectSyncs(ctx, source, at)
		if err != nil || n != want {
			t.Fatalf("scheduled %d, want %d: %v", n, want, err)
		}
	}
	schedule(now, 0) // opt-in required
	if err := s.ConfigureProjectSyncSchedule(ctx, source, 24*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	schedule(now.Add(24*time.Hour-time.Second), 0)
	// Multiple processes, several missed days: still only one queued run.
	var wg sync.WaitGroup
	counts := make([]int64, 2)
	errs := make([]error, 2)
	due := now.Add(7 * 24 * time.Hour)
	for i := range 2 {
		wg.Go(func() { counts[i], errs[i] = s.ScheduleProjectSyncs(ctx, source, due) })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || counts[0]+counts[1] != 1 {
		t.Fatal(counts, errs)
	}
	schedule(due, 0)
	// Race two workers against the same durable job.
	claims := make([]*SyncRun, 2)
	for i := range 2 {
		wg.Go(func() { claims[i], errs[i] = s.ClaimProjectSync(ctx, source) })
	}
	wg.Wait()
	var run *SyncRun
	for i, claim := range claims {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if claim != nil {
			if run != nil {
				t.Fatal("two workers claimed the same project", claims)
			}
			run = claim
		}
	}
	if run == nil || run.Reason != "scheduled" || run.AcceptedEmpty != nil {
		t.Fatal(run)
	}
	inventory, err := ParseProjectInventory(strings.NewReader(fixtureProjectSBOMFullGraph))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FinalizeProjectSync(ctx, *run, "Scheduled", "2", inventory); err != nil {
		t.Fatal(err)
	}
	// Running manual work consumes the deadline instead of creating backlog.
	if _, err = s.EnqueueProjectSync(ctx, source, uuid, "architect", nil); err != nil {
		t.Fatal(err)
	}
	manual, err := s.ClaimProjectSync(ctx, source)
	if err != nil || manual == nil || manual.Reason != "manual" {
		t.Fatal(manual, err)
	}
	schedule(due.Add(24*time.Hour), 0)
	empty, err := ParseProjectInventory(strings.NewReader(`{"bomFormat":"CycloneDX","specVersion":"1.5","components":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.FailProjectSync(ctx, *manual, "empty_confirmation_required", &empty.Digest); err != nil {
		t.Fatal(err)
	}
	schedule(due.Add(48*time.Hour), 1)
	scheduled, err := s.ClaimProjectSync(ctx, source)
	if err != nil || scheduled == nil {
		t.Fatal(scheduled, err)
	}
	// Even an injected confirmation cannot authorize a scheduled empty import.
	scheduled.AcceptedEmpty = &empty.Digest
	if err = s.FinalizeProjectSync(ctx, *scheduled, "Empty", "3", empty); !errors.Is(err, ErrEmptyInventory) {
		t.Fatal(err)
	}
	report, err := s.ProjectReport(ctx, project)
	if err != nil || len(report) != 3 {
		t.Fatal(report, err)
	}
	// Repeated crashes preserve reason but stop recovering after three attempts.
	for attempt := 0; attempt < 3; attempt++ {
		if scheduled.RecoveryCount != attempt || scheduled.Reason != "scheduled" {
			t.Fatal(scheduled)
		}
		if _, err = pool.Exec(ctx, `UPDATE project_sync_runs SET lease_until=now()-interval '1 second' WHERE id=$1`, scheduled.ID); err != nil {
			t.Fatal(err)
		}
		if err = s.RecoverProjectSyncs(ctx, source); err != nil {
			t.Fatal(err)
		}
		if err = s.FinalizeProjectSync(ctx, *scheduled, "Stale", "3", inventory); !errors.Is(err, ErrStaleSync) {
			t.Fatal(err)
		}
		scheduled, err = s.ClaimProjectSync(ctx, source)
		if err != nil {
			t.Fatal(err)
		}
		if attempt < 2 && scheduled == nil {
			t.Fatal("lost recovery")
		}
	}
	if scheduled != nil {
		t.Fatal("unbounded recovery", scheduled)
	}
	runs, err := s.ProjectSyncRuns(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range runs {
		if r.ErrorCode != nil && *r.ErrorCode == "recovery_exhausted" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing exhausted outcome", runs)
	}
	// Disabled projects never run; re-enabling starts a fresh interval.
	if err = s.SetManagedProjectEnabled(ctx, source, uuid, false); err != nil {
		t.Fatal(err)
	}
	schedule(due.Add(100*24*time.Hour), 0)
	if err = s.SetManagedProjectEnabled(ctx, source, uuid, true); err != nil {
		t.Fatal(err)
	}
	schedule(due.Add(101*24*time.Hour), 0)
	schedule(due.Add(102*24*time.Hour), 1)
	// Global scheduling off retains existing jobs for manual processing.
	if err = s.ConfigureProjectSyncSchedule(ctx, source, 0, now); err != nil {
		t.Fatal(err)
	}
	schedule(due.Add(200*24*time.Hour), 0)
	managed, err := s.ListManagedProjects(ctx, source)
	if err != nil || len(managed) != 1 || managed[0].NextSync != nil {
		t.Fatal(managed, err)
	}
	// A different interval resets the deadline; an unchanged interval preserves it.
	if err = s.ConfigureProjectSyncSchedule(ctx, source, time.Hour, now); err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureProjectSyncSchedule(ctx, source, time.Hour, now.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	managed, err = s.ListManagedProjects(ctx, source)
	if err != nil || managed[0].NextSync == nil || !managed[0].NextSync.Equal(now.Add(time.Hour)) {
		t.Fatal(managed, err)
	}
}

func TestProjectSyncRetentionAndScheduleMigration(t *testing.T) {
	pool := startTestPostgres(t)
	ctx := context.Background()
	s := NewStore(pool)
	source, err := s.EnsureIntegrationSource(ctx, "retention")
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.SelectManagedProject(ctx, source, "11111111-1111-4111-8111-111111111111", "Retained", "1", "architect")
	if err != nil {
		t.Fatal(err)
	}
	var ps string
	if err = pool.QueryRow(ctx, `SELECT id FROM project_sources WHERE project_id=$1`, project).Scan(&ps); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	// Old terminal runs expire, with the newest result retained, and active work intact.
	if _, err = pool.Exec(ctx, `INSERT INTO project_sync_runs(project_source_id,requested_by,status,created_at,finished_at)
 SELECT $1,'test','failed',$2::timestamptz-interval '100 days'+i*interval '1 second',$2::timestamptz-interval '99 days' FROM generate_series(1,1002)i`, ps, now); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnqueueProjectSync(ctx, source, "11111111-1111-4111-8111-111111111111", "architect", nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{1000, 1, 0} {
		n, err := s.PruneProjectSyncRuns(ctx, source, now)
		if err != nil || n != want {
			t.Fatal(n, want, err)
		}
	}
	runs, err := s.ProjectSyncRuns(ctx, project)
	if err != nil || len(runs) != 2 {
		t.Fatal(runs, err)
	}
	// The migration reverses independently, preserving inventories and history.
	for _, direction := range []string{"down", "up"} {
		b, err := os.ReadFile("../db/migrations/0010_dependency_track_schedule." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(b)); err != nil {
			t.Fatal(err)
		}
	}
	runs, err = s.ProjectSyncRuns(ctx, project)
	if err != nil || len(runs) != 2 {
		t.Fatal(runs, err)
	}
}
