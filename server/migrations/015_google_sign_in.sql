ALTER TABLE users ADD COLUMN google_subject text UNIQUE;

CREATE TABLE google_sign_ins (
    browser_hash bytea PRIMARY KEY,
    state_hash bytea NOT NULL,
    verifier text NOT NULL,
    nonce text NOT NULL,
    return_to text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX google_sign_ins_expiry ON google_sign_ins (expires_at);

CREATE TABLE google_account_links (
    browser_hash bytea PRIMARY KEY,
    email text NOT NULL,
    subject text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX google_account_links_expiry ON google_account_links (expires_at);
