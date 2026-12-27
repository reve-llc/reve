-- The host ledger is also the durable intent for single-night changes.
-- Two fields on a plan, or two plans on a room, can progress independently.
ALTER TABLE booking_host_actions ADD COLUMN night_field text;
ALTER TABLE booking_host_actions ADD COLUMN observed_value text;
ALTER TABLE booking_host_actions ADD COLUMN reservation_scope jsonb;
DROP INDEX booking_host_pending;
CREATE UNIQUE INDEX booking_host_pending ON booking_host_actions(mapping_id,feature,thread_id) NULLS NOT DISTINCT
    WHERE started_at IS NOT NULL AND checked_at IS NULL AND night_field IS NULL;
CREATE UNIQUE INDEX booking_night_pending ON booking_host_actions
    (mapping_id,(fields->>'arrival'),(fields->>'plan'),night_field)
    WHERE checked_at IS NULL AND night_field IS NOT NULL;
CREATE INDEX booking_night_history ON booking_host_actions
    (mapping_id,(fields->>'arrival'),prepared_at DESC) WHERE night_field IS NOT NULL;

-- Exclude expired Direct holds from reads even between expiration sweeps.
CREATE VIEW booking_calendar_stays AS
SELECT s.* FROM booking_sync_stays s WHERE NOT (s.kind='availability.read' AND s.state='blocked'
    AND EXISTS(SELECT FROM booking_inquiries i JOIN direct_trips d ON d.inquiry_id=i.id
        WHERE i.connection_id=s.connection_id AND i.unit_id=s.unit_id AND s.identity='stay:'||i.reference
        AND i.state='request' AND i.expires_at<=statement_timestamp()));
