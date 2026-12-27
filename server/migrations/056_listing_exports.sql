-- A one-time approval cannot survive a grant, connection or assignment change.
CREATE TABLE booking_listing_exports (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES booking_connections,
    revision bigint NOT NULL,
    permission jsonb NOT NULL,
    approved_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    secret_hash bytea,
    started_at timestamptz,
    stopped_at timestamptz,
    imported integer
);
CREATE UNIQUE INDEX booking_active_export ON booking_listing_exports(connection_id)
    WHERE stopped_at IS NULL;
