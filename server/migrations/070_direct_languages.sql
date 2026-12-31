-- Keep the same approved terms after edits, withdrawal or a trip transfer.
-- Existing trips retain their original title and policies.
ALTER TABLE direct_trips ADD COLUMN translations jsonb;
