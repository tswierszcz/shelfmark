DROP INDEX project_sync_finished_idx;
DROP INDEX project_sources_due_idx;
ALTER TABLE project_sync_runs DROP COLUMN recovery_count;
ALTER TABLE project_sources DROP COLUMN next_sync_at;
ALTER TABLE integration_sources DROP COLUMN sync_interval_seconds;
