-- Keep the room binding across methods and remaps. External room types
-- can have many allocations. The itinerary alone cannot identify one.
CREATE TABLE booking_expedia_rooms (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    reference text NOT NULL,
    reservation_id text NOT NULL,
    property_id uuid NOT NULL REFERENCES properties,
    listing_id text NOT NULL,
    unit_id uuid NOT NULL REFERENCES booking_units,
    allocation text NOT NULL,
    room_type text,
    plan jsonb,
    PRIMARY KEY (connection_id, reference)
);
CREATE INDEX booking_expedia_itinerary ON booking_expedia_rooms(connection_id, reservation_id);
INSERT INTO booking_expedia_rooms(connection_id,reference,reservation_id,property_id,listing_id,unit_id,allocation)
SELECT DISTINCT ON (e.connection_id,e.reference)
    e.connection_id,e.reference,split_part(e.reference,'/',1),u.property_id,e.listing_id,e.unit_id,e.external_unit_id
FROM booking_source_links e JOIN booking_units u ON u.id=e.unit_id
WHERE e.channel='expedia' AND e.reference<>'' AND e.result IN ('applied','linked')
ORDER BY e.connection_id,e.reference,e.received_at,e.id;

-- A bridge request is reserved and committed once before any I/O. Only
-- its fingerprint and destination hash survive guest message expiration.
ALTER TABLE booking_host_actions ADD COLUMN bridge_hash bytea;
ALTER TABLE booking_host_actions ADD COLUMN request_hash bytea;
ALTER TABLE booking_sync_events ADD COLUMN webhook boolean NOT NULL DEFAULT false;

-- An unallocated room is evidence of a dispute on candidate units only.
-- Keep it out of canonical stays and operational jobs.
CREATE TABLE booking_expedia_holds (
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    room_type text NOT NULL,
    method text NOT NULL,
    reference text NOT NULL,
    revision bigint NOT NULL,
    arrival date NOT NULL,
    departure date NOT NULL,
    resolved_at timestamptz,
    PRIMARY KEY(mapping_id,method,reference,revision,arrival,departure)
);
