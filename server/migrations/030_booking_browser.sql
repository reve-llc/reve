-- The owner pairs a dedicated local browser. Never store a provider login,
-- its cookies or the raw pairing token.
CREATE TABLE booking_browsers (
    connection_id uuid PRIMARY KEY REFERENCES booking_connections,
    owner_id uuid NOT NULL REFERENCES users,
    permission jsonb NOT NULL,
    approved_at timestamptz NOT NULL DEFAULT now(),
    secret_hash bytea,
    seen_at timestamptz,
    success_at timestamptz,
    last_action text NOT NULL DEFAULT ''
);

-- Browser replies share the outbox's operation IDs, states and audit history.
-- A reply can exist before an incoming reservation event.
ALTER TABLE booking_outbox ALTER COLUMN event_id DROP NOT NULL;
ALTER TABLE booking_outbox ADD COLUMN browser_id uuid REFERENCES booking_browsers(connection_id);
ALTER TABLE booking_outbox ADD COLUMN reply text;
ALTER TABLE booking_outbox ADD CONSTRAINT booking_outbox_source CHECK (
    (event_id IS NOT NULL AND browser_id IS NULL AND reply IS NULL)
    OR (event_id IS NULL AND browser_id IS NOT NULL AND operation='message.send' AND reply IS NOT NULL)
);
CREATE INDEX booking_browser_queue ON booking_outbox(browser_id, state, available) WHERE browser_id IS NOT NULL;
