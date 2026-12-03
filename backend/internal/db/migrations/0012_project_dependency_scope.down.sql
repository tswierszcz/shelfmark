-- Downgrade loses retained project scope/evidence. Library identity,
-- memberships, classifications and strategic decisions are preserved.
ALTER TABLE project_libraries
    DROP CONSTRAINT project_libraries_scope_check,
    DROP COLUMN scope_evidence,
    DROP COLUMN dependency_scope;
