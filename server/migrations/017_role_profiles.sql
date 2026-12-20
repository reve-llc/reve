-- The original user row keeps its credentials and its existing workspace IDs.
-- Additional profiles share the login and have their own property memberships.
ALTER TABLE users
    ALTER COLUMN email DROP NOT NULL,
    ALTER COLUMN password_hash DROP NOT NULL,
    ADD COLUMN login_id uuid REFERENCES users,
    ADD CONSTRAINT users_login_role_key UNIQUE (login_id, role),
    ADD CONSTRAINT users_login_credentials CHECK (
        (login_id IS NULL AND email IS NOT NULL AND password_hash IS NOT NULL)
        OR (login_id IS NOT NULL AND login_id <> id AND email IS NULL
            AND password_hash IS NULL AND google_subject IS NULL)
    );
