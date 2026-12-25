-- One independently recoverable cursor per adapter stream.
CREATE TABLE booking_streams (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL,
    method text NOT NULL,
    connector text NOT NULL,
    kind text NOT NULL,
    checkpoint bigint NOT NULL DEFAULT 0,
    last_success timestamptz,
    attempts integer NOT NULL DEFAULT 0,
    retry_at timestamptz,
    problem text NOT NULL DEFAULT '',
    webhook_hash bytea,
    UNIQUE (connection_id, method, connector, kind),
    FOREIGN KEY (connection_id, method, connector)
        REFERENCES booking_methods(connection_id, method, connector)
);

-- The provider reference is scoped to the originating account. A calendar
-- UID without a corroborating reference identifies only a block.
CREATE TABLE booking_sync_stays (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES booking_connections,
    unit_id uuid NOT NULL REFERENCES booking_units,
    identity text NOT NULL,
    kind text NOT NULL,
    revision bigint NOT NULL,
    arrival date NOT NULL,
    departure date NOT NULL CHECK (arrival < departure),
    state text NOT NULL,
    UNIQUE(connection_id, identity)
);
CREATE INDEX booking_sync_occupancy ON booking_sync_stays(unit_id, arrival, departure) WHERE state <> 'cancelled';

-- The simulator exposes a durable, ordered change feed. Keep each
-- normalized observation even when an older revision has no effect.
CREATE TABLE booking_sync_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    stream_id uuid NOT NULL REFERENCES booking_streams,
    position bigint NOT NULL CHECK(position > 0),
    event_key text NOT NULL,
    record_key text NOT NULL,
    data jsonb NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    replayed_at timestamptz,
    result text NOT NULL DEFAULT 'received',
    stay_id uuid REFERENCES booking_sync_stays,
    UNIQUE (stream_id, position),
    UNIQUE (stream_id, event_key)
);
CREATE INDEX booking_source_history ON booking_sync_events(stream_id,record_key);

CREATE TABLE booking_outbox (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id uuid NOT NULL UNIQUE REFERENCES booking_sync_events,
    operation text NOT NULL,
    state text NOT NULL DEFAULT 'queued'
        CHECK(state IN ('queued','checking','review','confirmed')),
    attempts integer NOT NULL DEFAULT 0,
    available timestamptz NOT NULL DEFAULT now(),
    generation bigint NOT NULL DEFAULT 0
);
CREATE INDEX booking_next_delivery ON booking_outbox(available) WHERE state IN ('queued','checking');
CREATE TABLE booking_delivery_history (
    operation_id uuid NOT NULL REFERENCES booking_outbox,
    at timestamptz NOT NULL DEFAULT now(),
    outcome text NOT NULL
);
-- Simulated provider state is committed independently of Reve's queue.
CREATE TABLE booking_simulated_receipts (
    operation_id uuid PRIMARY KEY,
    result jsonb NOT NULL
);
UPDATE booking_methods SET grants=grants || ARRAY['event.acknowledge','operation.status']
WHERE connector='simulator' AND method IN ('api','calendar','email');
