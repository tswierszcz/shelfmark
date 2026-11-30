-- Refuse ambiguous downgrade: never delete/rename colliding projects automatically.
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM projects GROUP BY lower(name) HAVING count(*) > 1) THEN
  RAISE EXCEPTION 'Resolve duplicate project names before downgrading 0009';
 END IF;
END $$;
DROP TABLE project_sync_runs;
DROP TABLE project_sources;
DROP TABLE integration_sources;
-- Unknown roles and provenance are lost on downgrade.
UPDATE project_libraries SET is_direct = false WHERE is_direct IS NULL;
ALTER TABLE project_libraries ALTER COLUMN is_direct SET NOT NULL;
ALTER TABLE project_libraries DROP COLUMN role_source;
DROP INDEX projects_manual_name_idx;
ALTER TABLE projects DROP COLUMN origin;
CREATE UNIQUE INDEX projects_name_lower_idx ON projects(lower(name));
