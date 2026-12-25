-- A provider account belongs to one connecting Admin. Synthetic accounts can
-- never reserve the same identity in the live namespace.
CREATE TABLE booking_connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    manager_id uuid NOT NULL REFERENCES users,
    simulated boolean NOT NULL,
    channel text NOT NULL,
    external_id text NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    UNIQUE (simulated, channel, external_id)
);
CREATE INDEX booking_connections_by_manager ON booking_connections(manager_id);

CREATE TABLE booking_methods (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    method text NOT NULL,
    connector text NOT NULL,
    grants text[] NOT NULL,
    health text NOT NULL,
    revoked_at timestamptz,
    PRIMARY KEY (connection_id, method, connector)
);

CREATE TABLE booking_units (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    property_id uuid NOT NULL REFERENCES properties,
    name text NOT NULL,
    UNIQUE (property_id, name)
);

-- An imported unit starts in review. A conflicting suggestion never
-- replaces the confirmed assignment without an explicit decision.
CREATE TABLE booking_listings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES booking_connections,
    listing_id text NOT NULL,
    external_unit_id text NOT NULL,
    title text NOT NULL,
    unit_name text NOT NULL,
    amenities text[] NOT NULL,
    review_property_id uuid NOT NULL REFERENCES properties,
    state text NOT NULL CHECK (state IN ('pending','conflict','confirmed')),
    UNIQUE (connection_id, listing_id, external_unit_id)
);

-- Keep the precise assignment used for a stay, even after reassignment.
CREATE TABLE booking_mappings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    listing_key uuid NOT NULL REFERENCES booking_listings,
    unit_id uuid NOT NULL REFERENCES booking_units,
    confirmed_by uuid NOT NULL REFERENCES users,
    confirmed_at timestamptz NOT NULL DEFAULT now(),
    ended_at timestamptz
);
CREATE UNIQUE INDEX booking_current_mapping ON booking_mappings(listing_key) WHERE ended_at IS NULL;

-- Unrouted records carry only provider references, never guest details.
CREATE TABLE booking_record_routes (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    kind text NOT NULL,
    external_id text NOT NULL,
    listing_id text NOT NULL,
    external_unit_id text NOT NULL,
    mapping_id uuid REFERENCES booking_mappings,
    PRIMARY KEY (connection_id, kind, external_id)
);
