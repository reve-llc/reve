-- Sales and publication are independent of the connection, physical
-- assignment, incoming evidence and services for existing reservations.
ALTER TABLE booking_listings
    ADD COLUMN sales_state text NOT NULL DEFAULT 'unknown'
        CHECK (sales_state IN ('unknown','draft','published','paused','unlisted')),
    ADD COLUMN published_content jsonb;
UPDATE booking_listings SET sales_state='published'
WHERE connection_id IN (SELECT id FROM booking_connections WHERE channel='direct' AND simulated);

CREATE TABLE booking_listing_revisions (
    admin_id uuid NOT NULL REFERENCES users,
    property_id uuid NOT NULL REFERENCES properties,
    target text NOT NULL,
    revision bigint NOT NULL,
    action text NOT NULL,
    snapshot jsonb NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (admin_id,property_id,target,revision)
);
CREATE VIEW booking_listing_heads AS
SELECT DISTINCT ON (admin_id,property_id,target) *
FROM booking_listing_revisions ORDER BY admin_id,property_id,target,revision DESC;

CREATE TABLE booking_listing_photos (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    property_id uuid NOT NULL REFERENCES properties,
    admin_id uuid NOT NULL REFERENCES users,
    jpeg bytea NOT NULL
);

-- Trip history keeps the public name shown when the guest first contacted us.
ALTER TABLE direct_trips ADD COLUMN listing_title text;
