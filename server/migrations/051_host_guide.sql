-- Every human action belongs to the exact assignment the Admin reviewed.
-- Nothing here is a remote dispatch or a payment instruction.
CREATE TABLE booking_host_actions (
    id uuid PRIMARY KEY,
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    actor uuid NOT NULL REFERENCES users,
    feature integer NOT NULL,
    fields jsonb NOT NULL,
    thread_id uuid REFERENCES guest_threads,
    stay_id uuid REFERENCES booking_sync_stays,
    revision bigint,
    prepared_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    started_at timestamptz,
    checked_at timestamptz,
    outcome text CHECK (outcome IN ('verified','unchanged','discarded','expired')),
    receipt text,
    CHECK ((checked_at IS NULL) = (outcome IS NULL)),
    CHECK (outcome IS NULL OR outcome IN ('discarded','expired') OR (started_at IS NOT NULL AND receipt IS NOT NULL))
);
CREATE INDEX booking_host_history ON booking_host_actions(mapping_id,prepared_at DESC);
CREATE UNIQUE INDEX booking_host_pending ON booking_host_actions(mapping_id,feature)
    WHERE checked_at IS NULL AND started_at IS NOT NULL;

-- A host check explicitly corroborates one anonymous UID with one
-- independently received reservation. Keep both original source events.
CREATE TABLE booking_host_links (
    calendar_event uuid PRIMARY KEY REFERENCES booking_sync_events,
    reservation_event uuid NOT NULL REFERENCES booking_sync_events,
    actor uuid NOT NULL REFERENCES users,
    evidence text NOT NULL,
    verified_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- A production conversation is pinned to the listing which supplied it,
-- even where two listings on the same account share a physical unit.
ALTER TABLE guest_threads ADD COLUMN host_mapping uuid REFERENCES booking_mappings;
