-- A booking keeps the same property and room across independent sources.
-- A calendar or notice can arrive before retrieval verifies the rate plan.
CREATE TABLE booking_agoda_rooms (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    reference text NOT NULL,
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    plan jsonb,
    PRIMARY KEY(connection_id, reference)
);

INSERT INTO booking_agoda_rooms(connection_id,reference,mapping_id)
SELECT DISTINCT ON (connection_id,reference) connection_id,reference,mapping_id
FROM booking_source_links
WHERE channel='agoda' AND reference<>'' AND mapping_id IS NOT NULL AND result IN ('applied','linked')
ORDER BY connection_id,reference,received_at,id;

-- Verification is per conversation. A withheld action must not prevent
-- responding to a different guest. Non-thread actions remain room-wide.
DROP INDEX booking_host_pending;
CREATE UNIQUE INDEX booking_host_pending ON booking_host_actions(mapping_id,feature,thread_id) NULLS NOT DISTINCT
    WHERE started_at IS NOT NULL AND checked_at IS NULL;
