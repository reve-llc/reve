-- Counters begin at rollout. Keep duplicate payloads out of the database.
ALTER TABLE booking_streams
    ADD COLUMN started_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN duplicate_deliveries bigint NOT NULL DEFAULT 0;
-- Retry scheduling changes available, so retain the original enqueue time.
ALTER TABLE booking_outbox ADD COLUMN queued_at timestamptz NOT NULL DEFAULT now();
