-- Scope describes an occurrence in a project, not the global library.
-- Historical rows have no retained scope evidence; never infer required.
ALTER TABLE project_libraries
    ADD COLUMN dependency_scope text NOT NULL DEFAULT 'unknown',
    ADD COLUMN scope_evidence text NOT NULL DEFAULT 'legacy',
    ADD CONSTRAINT project_libraries_scope_check CHECK (
        (dependency_scope IN ('required', 'optional', 'excluded') AND scope_evidence = 'explicit')
        OR (dependency_scope = 'unknown' AND scope_evidence IN ('missing', 'unrecognized', 'ambiguous', 'legacy'))
    );
