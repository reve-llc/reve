-- One key per native account keeps short-lived public offers stateless.
-- Never include this value in the booking directory or listing snapshot.
ALTER TABLE booking_connections ADD COLUMN direct_quote_key bytea
    CHECK (direct_quote_key IS NULL OR
        (channel='direct' AND NOT simulated AND octet_length(direct_quote_key)=32));
ALTER TABLE direct_trips ADD COLUMN quote_expires_at timestamptz,
    ADD COLUMN policies text;
