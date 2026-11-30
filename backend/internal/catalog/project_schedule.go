package catalog

import (
	"context"
	"time"
)

// ConfigureProjectSyncSchedule is local-only. Changing the interval resets due
// dates, so enabling scheduling starts a full interval after operator opt-in.
func (s *Store) ConfigureProjectSyncSchedule(ctx context.Context, source string, interval time.Duration, now time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var previous int
	if err = tx.QueryRow(ctx, `SELECT sync_interval_seconds FROM integration_sources WHERE id=$1 FOR UPDATE`, source).Scan(&previous); err != nil {
		return err
	}
	seconds := int(interval / time.Second)
	if previous != seconds {
		if _, err = tx.Exec(ctx, `UPDATE integration_sources SET sync_interval_seconds=$2 WHERE id=$1`, source, seconds); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE project_sources SET next_sync_at=CASE WHEN $2::integer>0 AND enabled THEN $3::timestamptz+make_interval(secs=>$2) ELSE NULL END WHERE source_id=$1`, source, seconds, now); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ScheduleProjectSyncs serializes schedulers on the source row. Missed deadlines
// become one run; active manual/recovered work satisfies the current deadline.
// Passing time explicitly allows deadline tests without wall-clock sleeps.
func (s *Store) ScheduleProjectSyncs(ctx context.Context, source string, now time.Time) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var seconds int
	if err = tx.QueryRow(ctx, `SELECT sync_interval_seconds FROM integration_sources WHERE id=$1 FOR UPDATE`, source).Scan(&seconds); err != nil {
		return 0, err
	}
	if seconds == 0 {
		return 0, tx.Commit(ctx)
	}
	// Newly selected/re-enabled projects wait one full interval.
	if _, err = tx.Exec(ctx, `UPDATE project_sources SET next_sync_at=$2::timestamptz+make_interval(secs=>$3) WHERE source_id=$1 AND enabled AND next_sync_at IS NULL`, source, now, seconds); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `WITH due AS MATERIALIZED (
 SELECT id FROM project_sources WHERE source_id=$1 AND enabled AND next_sync_at<=$2 ORDER BY next_sync_at,id LIMIT 100 FOR UPDATE
 ), advanced AS (
 UPDATE project_sources ps SET next_sync_at=$2::timestamptz+make_interval(secs=>$3) FROM due WHERE ps.id=due.id RETURNING ps.id
 ) INSERT INTO project_sync_runs(project_source_id,requested_by,reason)
 SELECT id,'scheduler','scheduled' FROM advanced
 ON CONFLICT(project_source_id) WHERE status IN ('queued','running') DO NOTHING`, source, now, seconds)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

// PruneProjectSyncRuns bounds cleanup per pass and retains the latest outcome
// per project so status remains meaningful even for stopped projects.
func (s *Store) PruneProjectSyncRuns(ctx context.Context, source string, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM project_sync_runs WHERE id IN (
 SELECT r.id FROM project_sync_runs r JOIN project_sources ps ON ps.id=r.project_source_id
 WHERE ps.source_id=$1 AND r.status IN ('succeeded','failed','interrupted') AND r.finished_at<$2
 AND EXISTS(SELECT 1 FROM project_sync_runs newer WHERE newer.project_source_id=r.project_source_id
 AND newer.status IN ('succeeded','failed','interrupted') AND (newer.created_at,newer.id)>(r.created_at,r.id))
 ORDER BY r.finished_at LIMIT 1000 FOR UPDATE OF r SKIP LOCKED)`, source, now.Add(-90*24*time.Hour))
	return tag.RowsAffected(), err
}
