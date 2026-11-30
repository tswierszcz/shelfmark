ALTER TABLE integration_sources ADD COLUMN sync_interval_seconds integer NOT NULL DEFAULT 0 CHECK(sync_interval_seconds >= 0);
ALTER TABLE project_sources ADD COLUMN next_sync_at timestamptz;
ALTER TABLE project_sync_runs ADD COLUMN recovery_count integer NOT NULL DEFAULT 0 CHECK(recovery_count BETWEEN 0 AND 2);
CREATE INDEX project_sources_due_idx ON project_sources(source_id,next_sync_at) WHERE enabled;
CREATE INDEX project_sync_finished_idx ON project_sync_runs(finished_at) WHERE status IN ('succeeded','failed','interrupted');
