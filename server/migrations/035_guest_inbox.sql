-- The connecting Admin and the guest are participants. Neither membership
-- alone nor access to an internal conversation confers guest inbox access.
CREATE TABLE guest_threads (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES booking_connections,
    unit_id uuid NOT NULL REFERENCES booking_units,
    external_id text NOT NULL,
    guest text NOT NULL,
    reference text NOT NULL DEFAULT '',
    reply_until timestamptz NOT NULL DEFAULT now()+interval '7 days',
    retain_until timestamptz NOT NULL DEFAULT now()+interval '90 days',
    window_at timestamptz,
    ambiguous boolean NOT NULL DEFAULT false,
    purged boolean NOT NULL DEFAULT false,
    UNIQUE(connection_id,external_id),
    UNIQUE(connection_id,id)
);

-- Create the thread even before the first reply, and keep its identity
-- through conversion. Do not overwrite an earlier, contradictory import.
INSERT INTO guest_threads(connection_id,unit_id,external_id,guest,reference)
    SELECT connection_id,unit_id,thread_id,guest,reference FROM booking_inquiries;
CREATE FUNCTION guest_inquiry_thread() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO guest_threads AS t(connection_id,unit_id,external_id,guest,reference)
    VALUES(NEW.connection_id,NEW.unit_id,NEW.thread_id,NEW.guest,NEW.reference)
    ON CONFLICT(connection_id,external_id) DO UPDATE SET
        ambiguous=t.ambiguous OR t.unit_id<>NEW.unit_id OR (t.reference<>'' AND t.reference<>NEW.reference)
            OR (t.guest<>'' AND t.guest<>NEW.guest),
        reference=CASE WHEN t.unit_id=NEW.unit_id AND t.reference='' THEN NEW.reference ELSE t.reference END,
        guest=CASE WHEN t.unit_id=NEW.unit_id AND t.guest='' AND NOT t.purged THEN NEW.guest ELSE t.guest END;
    RETURN NEW;
END $$;
CREATE TRIGGER guest_inquiry AFTER INSERT ON booking_inquiries
    FOR EACH ROW EXECUTE FUNCTION guest_inquiry_thread();

CREATE TABLE guest_messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL,
    thread_id uuid NOT NULL,
    external_id text NOT NULL,
    revision bigint NOT NULL CHECK (revision>0),
    author text NOT NULL,
    sent_at timestamptz NOT NULL,
    body text NOT NULL,
    source text NOT NULL CHECK (source IN ('api','email','reply')),
    read_at timestamptz,
    operation_id uuid UNIQUE REFERENCES booking_proposals,
    delivery text CHECK (delivery IN ('queued','uncertain','failed','confirmed')),
    FOREIGN KEY(connection_id,thread_id) REFERENCES guest_threads(connection_id,id),
    CHECK ((source='reply')=(operation_id IS NOT NULL))
);
CREATE UNIQUE INDEX guest_incoming ON guest_messages(connection_id,external_id,revision) WHERE operation_id IS NULL;
CREATE INDEX guest_message_history ON guest_messages(thread_id,sent_at,external_id,revision);
CREATE INDEX guest_queue ON guest_messages(delivery) WHERE delivery IN ('queued','uncertain');

CREATE TABLE guest_files (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id uuid NOT NULL REFERENCES guest_messages,
    source text NOT NULL,
    media_type text NOT NULL,
    fingerprint bytea NOT NULL,
    content bytea NOT NULL,
    UNIQUE(message_id,fingerprint)
);

-- A receipt identifies one accepted synthetic delivery including the file.
-- It contains no message content. Loss of a response never permits resending.
CREATE TABLE guest_receipts (
    operation_id uuid PRIMARY KEY REFERENCES booking_proposals,
    thread_id uuid NOT NULL REFERENCES guest_threads,
    method text NOT NULL,
    terms jsonb,
    fingerprint text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
ALTER TABLE booking_email_notices ADD COLUMN guest_message_id uuid REFERENCES guest_messages;
