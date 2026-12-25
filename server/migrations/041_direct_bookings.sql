-- A private browser session is independent of all workspace profiles.
CREATE TABLE direct_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea UNIQUE,
    expires_at timestamptz NOT NULL DEFAULT now()+interval '90 days'
);

CREATE TABLE direct_trips (
    inquiry_id uuid PRIMARY KEY REFERENCES booking_inquiries,
    session_id uuid NOT NULL REFERENCES direct_sessions,
    guests integer NOT NULL CHECK (guests BETWEEN 1 AND 10),
    currency text NOT NULL CHECK (currency IN ('USD','DOP')),
    amount bigint NOT NULL CHECK (amount>0)
);
CREATE INDEX direct_guest ON direct_trips(session_id);
CREATE TABLE direct_operations (
    session_id uuid NOT NULL REFERENCES direct_sessions,
    operation_id uuid NOT NULL,
    fingerprint bytea NOT NULL,
    inquiry_id uuid NOT NULL REFERENCES direct_trips,
    PRIMARY KEY(session_id,operation_id)
);

ALTER TABLE guest_messages DROP CONSTRAINT guest_messages_source_check;
ALTER TABLE guest_messages ADD CHECK (source IN ('api','email','reply','direct'));

-- A direct hold is an ordinary occupancy block. Conversion updates the
-- same row to reservation.read. Only expiry or decline releases the block.
CREATE FUNCTION release_direct_hold() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE booking_sync_stays SET state='cancelled',revision=revision+1
        WHERE connection_id=NEW.connection_id AND unit_id=NEW.unit_id
        AND identity='stay:'||NEW.reference AND kind='availability.read' AND state='blocked'
        AND EXISTS (SELECT FROM direct_trips WHERE inquiry_id=NEW.id);
    RETURN NEW;
END $$;
CREATE TRIGGER release_direct_hold AFTER UPDATE OF state ON booking_inquiries
    FOR EACH ROW WHEN (OLD.state='request' AND NEW.state IN ('expired','declined'))
    EXECUTE FUNCTION release_direct_hold();
