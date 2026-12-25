-- A private inbound relay, scoped to one account and verified sender.
CREATE TABLE booking_email_sources (
    connection_id uuid PRIMARY KEY REFERENCES booking_connections,
    sender text NOT NULL,
    bearer_hash bytea NOT NULL
);
UPDATE booking_methods SET grants=grants || ARRAY['message.read','claim.read','payout.read','attachment.read']
WHERE connector='simulator' AND method='email';

-- Separate provider notices from transport deliveries. A forwarded copy can
-- have a different Message-ID without introducing a second provider event.
CREATE TABLE booking_email_notices (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES booking_connections,
    unit_id uuid NOT NULL REFERENCES booking_units,
    stay_id uuid REFERENCES booking_sync_stays,
    event_id uuid REFERENCES booking_sync_events,
    kind text NOT NULL CHECK (kind IN ('reservation','message','claim','payout')),
    record_key text NOT NULL,
    revision bigint NOT NULL,
    details jsonb NOT NULL,
    UNIQUE (connection_id,kind,record_key,revision)
);
CREATE TABLE booking_email_deliveries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES booking_connections,
    sender text NOT NULL,
    message_id text NOT NULL,
    fingerprint bytea NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0,
    notice_id uuid REFERENCES booking_email_notices,
    outcome text NOT NULL DEFAULT 'review',
    reason text NOT NULL DEFAULT '',
    original bytea,
    UNIQUE (connection_id,message_id)
);
CREATE INDEX booking_email_history ON booking_email_deliveries(connection_id,received_at DESC);
-- Quarantined originals are never served. Only supported files on a routed
-- notice can be downloaded by the importing Admin as private attachments.
CREATE TABLE booking_email_files (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    notice_id uuid NOT NULL REFERENCES booking_email_notices,
    fingerprint bytea NOT NULL,
    media_type text NOT NULL,
    content bytea NOT NULL,
    UNIQUE (notice_id,fingerprint)
);
