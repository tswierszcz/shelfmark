-- Decisions are project-local, append-only snapshots, independent of user lifecycle.
CREATE TABLE finding_reviews (
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    category_id uuid NOT NULL,
    ecosystem text NOT NULL CHECK (length(ecosystem) BETWEEN 1 AND 64),
    revision integer NOT NULL CHECK (revision > 0),
    fingerprint text NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    context jsonb NOT NULL CHECK (jsonb_typeof(context) = 'object'),
    status text NOT NULL CHECK (status IN ('investigating','both_needed','migration_candidate','migration_rejected')),
    reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 4000),
    actor_id uuid NOT NULL,
    actor_email text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, category_id, ecosystem, revision)
);
