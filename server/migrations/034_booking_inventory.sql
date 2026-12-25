-- One slot per physical unit. More listings do not add capacity.
-- Keep local edits separate from channel observations and decisions.
CREATE TABLE booking_inventory_nights (
    unit_id uuid NOT NULL REFERENCES booking_units,
    night date NOT NULL,
    revision integer NOT NULL DEFAULT 0,
    settings jsonb NOT NULL DEFAULT '{}',
    changed_by uuid REFERENCES users,
    modified timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(unit_id,night)
);

-- Project incoming date ranges in bounded batches. A cancelled or moved
-- stay leaves its old nights in the work set until releases are confirmed.
CREATE TABLE booking_inventory_ranges (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    unit_id uuid NOT NULL REFERENCES booking_units,
    first_night date NOT NULL,
    departure date NOT NULL
);
CREATE FUNCTION queue_inventory_range() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='INSERT' OR (OLD.arrival,OLD.departure) IS DISTINCT FROM (NEW.arrival,NEW.departure) THEN
        INSERT INTO booking_inventory_ranges(unit_id,first_night,departure)
        VALUES(NEW.unit_id,NEW.arrival,NEW.departure);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER inventory_range AFTER INSERT OR UPDATE ON booking_sync_stays
    FOR EACH ROW EXECUTE FUNCTION queue_inventory_range();
INSERT INTO booking_inventory_ranges(unit_id,first_night,departure)
    SELECT unit_id,arrival,departure FROM booking_sync_stays;

-- The mock channel owns the current value. Immutable proposals retain
-- the complete origin, revision and operation ID of each dispatched change.
CREATE TABLE booking_inventory_observations (
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    night date NOT NULL,
    field text NOT NULL,
    value text NOT NULL,
    revision bigint NOT NULL,
    operation_id uuid REFERENCES booking_proposals,
    observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(mapping_id,night,field)
);
CREATE INDEX inventory_proposals ON booking_proposals
    ((request->>'mappingId'),(request->>'night'),(request->>'field'),created_at DESC)
    WHERE workflow='inventory';

-- Bound each scheduled pass under the unit lock. After the last known
-- date, the next pass starts again at the earliest touched night.
CREATE TABLE booking_inventory_scans (
    mapping_id uuid PRIMARY KEY REFERENCES booking_mappings,
    through_night date
);
CREATE TABLE booking_inventory_retries (
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    night date NOT NULL,
    field text NOT NULL,
    PRIMARY KEY(mapping_id,night,field)
);
