-- Only the authenticated browser can create a recovery code. A transfer
-- changes the owner of one trip and consumes its code in the same update.
ALTER TABLE direct_trips
    ADD COLUMN recovery_hash bytea UNIQUE,
    ADD COLUMN recovery_until timestamptz,
    ADD CONSTRAINT complete_recovery CHECK ((recovery_hash IS NULL) = (recovery_until IS NULL));

CREATE TABLE direct_access_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    inquiry_id uuid NOT NULL REFERENCES direct_trips,
    action text NOT NULL CHECK (action IN ('issue','revoke','recover')),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- Register the guest's exact proposed terms before the policy engine runs.
-- Automatic and reviewed decisions go through the same locked recheck.
CREATE TABLE direct_change_requests (
    operation_id uuid PRIMARY KEY REFERENCES booking_proposals DEFERRABLE INITIALLY DEFERRED,
    inquiry_id uuid NOT NULL REFERENCES direct_trips,
    quote_id text,
    expires_at timestamptz,
    requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((quote_id IS NULL)=(expires_at IS NULL))
);
CREATE INDEX direct_change_history ON direct_change_requests(inquiry_id,requested_at DESC);
