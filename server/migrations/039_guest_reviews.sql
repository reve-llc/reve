-- Each account owns its review identifiers. Assignment and internal work
-- survive a provider edit, withdrawal or public response.
CREATE TABLE guest_reviews (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES booking_connections,
    unit_id uuid NOT NULL REFERENCES booking_units,
    external_id text NOT NULL,
    revision bigint NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    reference text NOT NULL,
    assignee uuid NOT NULL REFERENCES users,
    resolved boolean NOT NULL DEFAULT false,
    draft text NOT NULL DEFAULT '',
    proposal uuid UNIQUE REFERENCES booking_proposals,
    UNIQUE(connection_id,external_id)
);

CREATE TABLE guest_review_history (
    review_id uuid NOT NULL REFERENCES guest_reviews,
    revision bigint NOT NULL CHECK (revision>0),
    actor uuid NOT NULL REFERENCES users,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    reviewed_at timestamptz NOT NULL,
    reply_until timestamptz,
    rating int,
    scale int,
    body text,
    withdrawn boolean NOT NULL,
    digest bytea NOT NULL,
    PRIMARY KEY(review_id,revision)
);

CREATE TABLE guest_review_actions (
    id uuid PRIMARY KEY,
    review_id uuid NOT NULL REFERENCES guest_reviews,
    version bigint NOT NULL,
    revision bigint NOT NULL,
    actor uuid NOT NULL REFERENCES users,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    action text NOT NULL,
    detail text NOT NULL,
    digest bytea NOT NULL,
    UNIQUE(review_id,version),
    FOREIGN KEY(review_id,revision) REFERENCES guest_review_history
);

-- Exact simulator acknowledgment. The external payload contains only a
-- separately approved public response, never the follow-up notes.
CREATE TABLE guest_review_receipts (
    operation_id uuid PRIMARY KEY REFERENCES booking_proposals,
    review_id uuid NOT NULL UNIQUE REFERENCES guest_reviews,
    revision bigint NOT NULL,
    published_by uuid NOT NULL REFERENCES users,
    published_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    external_id text NOT NULL UNIQUE,
    response text NOT NULL,
    FOREIGN KEY(review_id,revision) REFERENCES guest_review_history
);
