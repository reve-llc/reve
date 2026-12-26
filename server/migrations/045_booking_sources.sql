-- Existing accounts and units continue to use the pilot namespace. Reusing
-- a channel ID, unit name or event key cannot join the two environments.
ALTER TABLE booking_units ADD COLUMN simulated boolean NOT NULL DEFAULT true,
    DROP CONSTRAINT booking_units_property_id_name_key,
    ADD UNIQUE (property_id, simulated, name);

-- Keep the existing cursor, source events and delivery history in place.
-- Quota delays are independent of the import retry budget and webhook traffic.
ALTER TABLE booking_streams ADD COLUMN next_poll_at timestamptz,
    ADD COLUMN poll_failures integer NOT NULL DEFAULT 0;
CREATE INDEX booking_due_polls ON booking_streams(next_poll_at) WHERE next_poll_at IS NOT NULL;

-- Calendar reads and inbound relay/webhook requests have no asynchronous
-- provider write. Record acceptance once, in the transaction that imported
-- the observation. Never send a synthetic acknowledgment on their behalf.
CREATE TABLE booking_source_receipts (
    event_id uuid PRIMARY KEY REFERENCES booking_sync_events,
    accepted_at timestamptz NOT NULL DEFAULT now()
);

-- Independent of individual method health. A queued date is not evidence
-- that a reconciliation completed or that a unit is safe to reopen.
CREATE TABLE booking_reconciliation_runs (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    run_date date NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    PRIMARY KEY (connection_id, run_date)
);
