-- Pin all rooms of one reservation to the original accommodation, including
-- partial amendments. Room-specific assignments remain in booking_record_routes.
CREATE TABLE booking_com_reservations (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    reservation_id text NOT NULL,
    property_id uuid NOT NULL REFERENCES properties,
    accommodation_id text NOT NULL,
    qualified boolean NOT NULL,
    PRIMARY KEY (connection_id,reservation_id)
);

-- A reconnect to another bridge must never redirect an old acknowledgment.
ALTER TABLE booking_outbox ADD COLUMN destination_hash bytea;

-- Existing verified room references retain their original property and
-- identity convention after the adapter upgrade.
INSERT INTO booking_com_reservations(connection_id,reservation_id,property_id,accommodation_id,qualified)
SELECT DISTINCT ON (e.connection_id,split_part(e.reference,'/',1))
       e.connection_id,split_part(e.reference,'/',1),u.property_id,e.listing_id,strpos(e.reference,'/')>0
FROM booking_source_links e JOIN booking_units u ON u.id=e.unit_id
WHERE e.channel='booking.com' AND e.result IN ('applied','linked') AND e.reference<>''
ORDER BY e.connection_id,split_part(e.reference,'/',1),e.received_at,e.id;
