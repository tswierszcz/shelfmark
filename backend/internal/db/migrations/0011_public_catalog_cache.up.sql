CREATE TABLE public_catalog_releases (
 release_id text PRIMARY KEY,
 source_id text NOT NULL,
 release_seq bigint NOT NULL UNIQUE CHECK(release_seq>0),
 key_id text NOT NULL,
 manifest bytea NOT NULL,
 signature bytea NOT NULL,
 taxonomy bytea NOT NULL,
 classifications bytea NOT NULL,
 staged_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE public_catalog_state (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 source_id text NOT NULL,
 highest_seen_seq bigint NOT NULL DEFAULT 0,
 active_release_id text REFERENCES public_catalog_releases(release_id),
 last_checked_at timestamptz,
 last_error text
);
CREATE TABLE public_catalog_activations (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 from_release_id text REFERENCES public_catalog_releases(release_id),
 to_release_id text NOT NULL REFERENCES public_catalog_releases(release_id),
 actor text NOT NULL,
 reason text NOT NULL,
 rollback boolean NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
