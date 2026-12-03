DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE password_hash IS NULL) THEN
        RAISE EXCEPTION 'Cannot downgrade while Google-only accounts exist; provision local credentials explicitly first';
    END IF;
END $$;
DROP TABLE oauth_login_flows;
DROP TABLE access_request_reviews;
DROP TABLE external_identities;
ALTER TABLE users ALTER COLUMN password_hash SET NOT NULL;
