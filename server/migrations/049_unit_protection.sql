-- A guard overrides acceptance for one physical unit. Keep the configured
-- routing policies and all previous incidents intact. A null range requires
-- approval on the unit without inventing dates for an outage.
CREATE TABLE booking_unit_protections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    unit_id uuid NOT NULL REFERENCES booking_units,
    mapping_id uuid REFERENCES booking_mappings,
    reason text NOT NULL,
    arrival date,
    departure date,
    opened_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    verified_at timestamptz,
    recovered_at timestamptz,
    CHECK ((arrival IS NULL) = (departure IS NULL) AND arrival < departure)
);
CREATE UNIQUE INDEX booking_active_protection ON booking_unit_protections
    (unit_id,reason,mapping_id,arrival,departure) NULLS NOT DISTINCT WHERE recovered_at IS NULL;

-- Scope a verification to this assignment and night. An operator check
-- is distinct from both the exported calendar and an adapter receipt.
CREATE TABLE booking_closure_verifications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    night date NOT NULL,
    actor uuid NOT NULL REFERENCES users,
    evidence text NOT NULL,
    operation_id uuid REFERENCES booking_proposals,
    verified_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
ALTER TABLE booking_inventory_observations ADD COLUMN verification_id uuid REFERENCES booking_closure_verifications;
ALTER TABLE booking_inventory_retries ADD COLUMN operation_id uuid NOT NULL DEFAULT gen_random_uuid();

-- Staging can precede the checkpoint by several scheduler runs. A known
-- assignment and credible dates already prevent a competing acceptance.
CREATE INDEX booking_unapplied ON booking_sync_events(stream_id) WHERE result IN ('received','waiting');
CREATE VIEW booking_unapplied_dates AS
SELECT m.unit_id,m.id AS mapping_id,(e.data->>'arrival')::date arrival,(e.data->>'departure')::date departure
FROM booking_sync_events e JOIN booking_streams s ON s.id=e.stream_id
JOIN booking_listings l ON l.connection_id=s.connection_id AND l.listing_id=e.data->>'listingId'
    AND l.external_unit_id=e.data->>'externalUnitId'
JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
WHERE e.result IN ('received','waiting') AND e.data->>'state' NOT IN ('cancelled','no_show');

-- The current channel value must belong to the exact dispatched operation.
-- A lost receipt must not look like permission to issue a new operation.
CREATE VIEW booking_inventory_deliveries AS
SELECT DISTINCT ON (request->>'mappingId',request->>'night')
    (request->>'mappingId')::uuid mapping_id,(request->>'night')::date night,
    id,request->>'value' AS value,outcome
FROM booking_proposals WHERE workflow='inventory' AND request->>'field'='remaining'
    AND outcome IN ('confirmed','pending')
ORDER BY request->>'mappingId',request->>'night',created_at DESC,id;

CREATE VIEW booking_guarded_dates AS
SELECT unit_id,arrival,departure FROM booking_unit_protections WHERE recovered_at IS NULL AND arrival IS NOT NULL
UNION ALL SELECT unit_id,arrival,departure FROM booking_unapplied_dates
UNION ALL SELECT m.unit_id,i.arrival,i.departure FROM booking_calendar_incidents i
    JOIN booking_mappings m ON m.id=i.mapping_id WHERE i.resolved_at IS NULL AND i.arrival IS NOT NULL
UNION ALL SELECT m.unit_id,o.night,o.night+1 FROM booking_inventory_observations o
    JOIN booking_mappings m ON m.id=o.mapping_id WHERE o.field='remaining' AND o.value='0'
    AND o.operation_id IS NULL AND o.verification_id IS NULL AND m.ended_at IS NULL;

-- Save the exact mapping set and protection state the Admin is deciding on.
ALTER TABLE booking_proposals ADD COLUMN acceptance_scope jsonb;
