ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;

CREATE TABLE external_identities (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    issuer text NOT NULL,
    subject text NOT NULL,
    email text NOT NULL,
    access_version bigint NOT NULL DEFAULT 1,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','denied','revoked')),
    user_id uuid REFERENCES users(id),
    requested_at timestamptz NOT NULL DEFAULT now(),
    reviewed_at timestamptz,
    reviewed_by text,
    UNIQUE (issuer, subject),
    CHECK (status <> 'approved' OR user_id IS NOT NULL)
);

CREATE TABLE access_request_reviews (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_id uuid NOT NULL REFERENCES external_identities(id),
    action text NOT NULL CHECK (action IN ('approved','denied','revoked')),
    role text CHECK (role IN ('viewer','architect')),
    actor text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE oauth_login_flows (
    state_hash text PRIMARY KEY,
    nonce text NOT NULL,
    verifier text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX oauth_login_flows_expiry ON oauth_login_flows(expires_at);
