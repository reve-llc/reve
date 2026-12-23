-- A manager provisions a separate, single-property account. It cannot
-- acquire an email login or inherit another user's credentials.
ALTER TABLE users
    ADD COLUMN device_property_id uuid REFERENCES properties,
    ADD COLUMN device_issuer_id uuid REFERENCES users,
    ADD COLUMN device_code_hash bytea UNIQUE,
    ADD COLUMN device_code_expires_at timestamptz,
    DROP CONSTRAINT users_login_credentials,
    ADD CONSTRAINT users_login_credentials CHECK (
        (device_property_id IS NULL AND device_issuer_id IS NULL AND device_code_hash IS NULL
            AND device_code_expires_at IS NULL AND (
                (login_id IS NULL AND email IS NOT NULL AND password_hash IS NOT NULL)
                OR (login_id IS NOT NULL AND login_id <> id AND email IS NULL
                    AND password_hash IS NULL AND google_subject IS NULL)))
        OR (device_property_id IS NOT NULL AND device_issuer_id IS NOT NULL
            AND role IN ('owner','worker') AND login_id IS NULL AND email IS NULL
            AND password_hash IS NULL AND google_subject IS NULL
            AND (device_code_hash IS NULL) = (device_code_expires_at IS NULL))
    );
CREATE INDEX device_accounts_by_issuer ON users (device_issuer_id) WHERE device_issuer_id IS NOT NULL;
