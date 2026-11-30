CREATE TABLE catalog_taxonomy (
    taxonomy_key text PRIMARY KEY,
    name text NOT NULL
);
CREATE TABLE catalog_proposals (
    package_key text PRIMARY KEY,
    category_keys text[] NOT NULL,
    evidence jsonb NOT NULL,
    submitted_by text NOT NULL,
    generation bigint NOT NULL DEFAULT 1
);
CREATE TABLE catalog_reviews (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    package_key text NOT NULL,
    state text NOT NULL CHECK(state IN ('reviewed','withdrawn')),
    category_keys text[] NOT NULL,
    evidence jsonb NOT NULL,
    reviewer text NOT NULL,
    reason text NOT NULL,
    reviewed_at timestamptz NOT NULL
);
CREATE TABLE catalog_heads (
    package_key text PRIMARY KEY,
    revision_id uuid NOT NULL REFERENCES catalog_reviews(id)
);
CREATE TABLE catalog_published_releases (
    release_id text PRIMARY KEY,
    release_seq bigint NOT NULL UNIQUE CHECK(release_seq>0),
    key_id text NOT NULL,
    manifest bytea NOT NULL,
    signature bytea NOT NULL,
    taxonomy bytea NOT NULL,
    classifications bytea NOT NULL
);
CREATE FUNCTION catalog_release_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Published catalog releases are immutable'; END $$;
CREATE TRIGGER catalog_release_immutable BEFORE UPDATE OR DELETE ON catalog_published_releases FOR EACH ROW EXECUTE FUNCTION catalog_release_immutable();
CREATE TABLE catalog_installations (
    id text PRIMARY KEY,
    enabled boolean NOT NULL DEFAULT true
);
CREATE TABLE catalog_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    installation_id text NOT NULL REFERENCES catalog_installations(id),
    token_hash bytea NOT NULL UNIQUE CHECK(octet_length(token_hash)=32),
    scopes text[] NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
