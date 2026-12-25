-- Remapping creates a new mapping ID. Neither import permission nor a private
-- export link can follow a listing to a different unit.
CREATE TABLE booking_calendars (
    mapping_id uuid PRIMARY KEY REFERENCES booking_mappings,
    source_hash bytea,
    export_hash bytea UNIQUE,
    refresh_after timestamptz,
    last_success timestamptz,
    problem text NOT NULL DEFAULT '',
    generation bigint NOT NULL DEFAULT 0
);

-- Preserve the latest provider revision even when the block has subsequently
-- been linked to a reservation. Store no calendar description or guest data.
CREATE TABLE booking_calendar_events (
    mapping_id uuid NOT NULL REFERENCES booking_calendars,
    record_key text NOT NULL,
    sequence integer NOT NULL,
    modified bigint NOT NULL,
    observation jsonb NOT NULL,
    PRIMARY KEY (mapping_id,record_key)
);

CREATE INDEX booking_calendar_origins ON booking_sync_events(stay_id) WHERE stay_id IS NOT NULL;

-- An imported stay can change source (calendar -> API). Its export sequence
-- must remain monotonic even if the new source has a lower revision.
ALTER TABLE booking_sync_stays
    ADD COLUMN calendar_sequence integer NOT NULL DEFAULT 0,
    ADD COLUMN calendar_modified timestamptz NOT NULL DEFAULT now();
CREATE FUNCTION revise_exported_occupancy() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.calendar_sequence := OLD.calendar_sequence + 1;
    NEW.calendar_modified := now();
    RETURN NEW;
END $$;
CREATE TRIGGER revise_exported_occupancy BEFORE UPDATE ON booking_sync_stays
    FOR EACH ROW WHEN ((OLD.arrival,OLD.departure,OLD.state) IS DISTINCT FROM
                       (NEW.arrival,NEW.departure,NEW.state))
    EXECUTE FUNCTION revise_exported_occupancy();
