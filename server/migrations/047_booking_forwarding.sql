-- A pre-upgrade production bearer has no destination or relay attestation.
-- Require fresh authorization and never replay an unattested original.
DELETE FROM booking_email_sources s USING booking_connections c
    WHERE c.id=s.connection_id AND NOT c.simulated;
-- Preserve untrusted originals until retention expires. Their NULL recipient
-- cannot match any newly authorized address for replay.
UPDATE booking_email_deliveries d SET reason='Forward the original through the verified relay with a new Message-ID.'
    FROM booking_connections c WHERE c.id=d.connection_id AND NOT c.simulated AND d.original IS NOT NULL;

ALTER TABLE booking_email_sources
    ADD COLUMN address text UNIQUE,
    ADD COLUMN tested_at timestamptz,
    ADD COLUMN verified_at timestamptz,
    ADD COLUMN problem text NOT NULL DEFAULT '';
UPDATE booking_email_sources SET address='booking-' || gen_random_uuid() || '@relay.example.test';
ALTER TABLE booking_email_sources ALTER COLUMN address SET NOT NULL;

ALTER TABLE booking_email_deliveries
    ADD COLUMN recipient text,
    ADD COLUMN parser text NOT NULL DEFAULT 'synthetic/v1';
UPDATE booking_email_deliveries d SET recipient=s.address
    FROM booking_email_sources s WHERE s.connection_id=d.connection_id AND s.sender=d.sender;
UPDATE booking_email_deliveries d SET parser='legacy'
    FROM booking_connections c WHERE c.id=d.connection_id AND NOT c.simulated;
CREATE INDEX booking_mail_expiry ON booking_email_deliveries(received_at) WHERE original IS NOT NULL;
