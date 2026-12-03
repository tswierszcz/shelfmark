ALTER TABLE projects ADD COLUMN origin text NOT NULL DEFAULT 'manual' CHECK(origin IN ('manual','dependency_track'));
DROP INDEX projects_name_lower_idx;
CREATE UNIQUE INDEX projects_manual_name_idx ON projects(lower(name)) WHERE origin = 'manual';
ALTER TABLE project_libraries ALTER COLUMN is_direct DROP NOT NULL;
ALTER TABLE project_libraries ADD COLUMN role_source text NOT NULL DEFAULT 'legacy' CHECK(role_source IN ('legacy','graph','unknown'));
ALTER TABLE project_libraries ALTER COLUMN role_source SET DEFAULT 'graph';
CREATE TABLE integration_sources (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind text NOT NULL CHECK(kind = 'dependency_track'),
    instance_id text NOT NULL UNIQUE
);
CREATE TABLE project_sources (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id uuid NOT NULL REFERENCES integration_sources(id),
    external_uuid uuid NOT NULL,
    project_id uuid NOT NULL UNIQUE REFERENCES projects(id),
    source_name text NOT NULL,
    source_version text NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT true,
    last_success_at timestamptz,
    inventory_digest text,
    imported_count integer NOT NULL DEFAULT 0,
    skipped_count integer NOT NULL DEFAULT 0,
    unknown_count integer NOT NULL DEFAULT 0,
    empty_digest text,
    UNIQUE(source_id,external_uuid)
);
CREATE TABLE project_sync_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_source_id uuid NOT NULL REFERENCES project_sources(id),
    requested_by text NOT NULL,
    reason text NOT NULL DEFAULT 'manual' CHECK(reason IN ('manual','scheduled')),
    status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','running','succeeded','failed','interrupted')),
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    lease_token uuid,
    lease_until timestamptz,
    error_code text,
    accepted_empty_digest text,
    imported_count integer NOT NULL DEFAULT 0,
    skipped_count integer NOT NULL DEFAULT 0,
    unknown_count integer NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX project_sync_active_idx ON project_sync_runs(project_source_id) WHERE status IN ('queued','running');
CREATE INDEX project_sync_queued_idx ON project_sync_runs(created_at) WHERE status = 'queued';
