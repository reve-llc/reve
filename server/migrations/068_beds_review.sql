-- A stopped webhook remains protected until an independent confirmation
-- and a matching manual check are recorded against its original assignment.
ALTER TABLE beds_deliveries ADD COLUMN id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid();

CREATE TABLE beds_reviews (
    id uuid PRIMARY KEY,
    delivery_id uuid UNIQUE NOT NULL REFERENCES beds_deliveries(id),
    admin_id uuid NOT NULL REFERENCES users,
    event_id uuid NOT NULL REFERENCES booking_sync_events,
    receipt text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER immutable_beds_reviews BEFORE UPDATE OR DELETE ON beds_reviews
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();

CREATE VIEW beds_review_candidates AS
SELECT d.id,d.mapping_id,d.reference,d.arrival,d.departure,h.id AS evidence,
    h.arrival AS current_arrival,h.departure AS current_departure,h.state
FROM beds_deliveries d LEFT JOIN LATERAL (
    SELECT s.id,s.arrival,s.departure,s.state FROM booking_current_sources s
    JOIN booking_sync_stays b ON b.id=s.stay_id AND b.unit_id=s.unit_id
        AND (b.arrival,b.departure,b.state)=(s.arrival,s.departure,s.state)
    JOIN booking_methods m ON m.connection_id=s.connection_id AND m.method=s.method AND m.connector=s.connector
    WHERE s.mapping_id=d.mapping_id AND s.reference=d.reference AND s.kind='reservation.read'
    AND s.connector='production' AND s.method IN ('email','api')
    AND m.revoked_at IS NULL AND m.health='healthy' AND 'reservation.read'=ANY(m.grants)
    ORDER BY s.received_at DESC,s.id LIMIT 1
) h ON true
WHERE d.stopped_at IS NOT NULL AND d.resolved_at IS NULL;
