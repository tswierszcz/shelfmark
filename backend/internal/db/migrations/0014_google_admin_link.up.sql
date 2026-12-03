ALTER TABLE external_identities ADD COLUMN self_linked boolean NOT NULL DEFAULT false;
ALTER TABLE external_identities ADD CONSTRAINT external_identity_link_target CHECK (NOT self_linked OR user_id IS NOT NULL);
CREATE UNIQUE INDEX external_identity_self_link ON external_identities(user_id) WHERE self_linked AND status = 'approved';

ALTER TABLE oauth_login_flows ADD COLUMN link_user_id uuid REFERENCES users(id);
ALTER TABLE oauth_login_flows ADD COLUMN link_session_hash text;
ALTER TABLE oauth_login_flows ADD COLUMN link_version bigint NOT NULL DEFAULT 0;
ALTER TABLE oauth_login_flows ADD CONSTRAINT oauth_link_target CHECK ((link_user_id IS NULL) = (link_session_hash IS NULL));

CREATE TABLE identity_link_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    identity_id uuid NOT NULL REFERENCES external_identities(id),
    user_id uuid NOT NULL REFERENCES users(id),
    action text NOT NULL CHECK (action IN ('linked', 'unlinked')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX identity_link_events_user ON identity_link_events(user_id);
