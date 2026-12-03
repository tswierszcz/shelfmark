-- Do not leave an administrator identity manageable as an ordinary access request.
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM external_identities WHERE self_linked) THEN
        RAISE EXCEPTION 'Cannot downgrade while self-linked Google identities exist';
    END IF;
END $$;
DROP TABLE identity_link_events;
ALTER TABLE oauth_login_flows DROP CONSTRAINT oauth_link_target;
ALTER TABLE oauth_login_flows DROP COLUMN link_version;
ALTER TABLE oauth_login_flows DROP COLUMN link_session_hash;
ALTER TABLE oauth_login_flows DROP COLUMN link_user_id;
DROP INDEX external_identity_self_link;
ALTER TABLE external_identities DROP CONSTRAINT external_identity_link_target;
ALTER TABLE external_identities DROP COLUMN self_linked;
