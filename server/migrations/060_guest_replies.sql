-- Reuse the guide's action IDs, retention cleanup and pending-delivery lock.
-- Keep the approved mode and a digest of the recipient and deadline so a
-- stale draft cannot follow a changed participant or a new authorization.
ALTER TABLE booking_host_actions ADD COLUMN reply_policy jsonb;
ALTER TABLE booking_host_actions ADD COLUMN recipient_hash bytea;
CREATE INDEX guest_host_replies ON booking_host_actions(thread_id, prepared_at)
    WHERE thread_id IS NOT NULL;
