-- Keep every attempt, sharing unchanged sets of normalized UID digests,
-- local dates and provider revisions across polls. Never store a URL or ICS.
CREATE TABLE booking_calendar_contents (
    mapping_id uuid NOT NULL REFERENCES booking_calendars,
    digest bytea NOT NULL,
    events jsonb NOT NULL,
    PRIMARY KEY (mapping_id,digest)
);

CREATE TABLE booking_calendar_snapshots (
    mapping_id uuid NOT NULL REFERENCES booking_calendars,
    generation bigint NOT NULL,
    fetched_at timestamptz NOT NULL,
    coverage_start date NOT NULL,
    coverage_end date NOT NULL CHECK (coverage_start < coverage_end),
    digest bytea,
    health text NOT NULL CHECK (health IN ('current','incomplete','stale','inconsistent')),
    reasons text[] NOT NULL,
    PRIMARY KEY (mapping_id,generation),
    FOREIGN KEY (mapping_id,digest) REFERENCES booking_calendar_contents
);

-- Each finding stays open across successful retries, pauses and restarts.
-- The mapping permanently identifies the affected unit, even after remapping.
CREATE TABLE booking_calendar_incidents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    mapping_id uuid NOT NULL REFERENCES booking_calendars,
    reason text NOT NULL,
    record_key text NOT NULL,
    arrival date,
    departure date,
    first_seen timestamptz NOT NULL,
    last_seen timestamptz NOT NULL,
    resolved_at timestamptz,
    CHECK ((arrival IS NULL) = (departure IS NULL) AND arrival < departure)
);
CREATE UNIQUE INDEX booking_calendar_open ON booking_calendar_incidents
    (mapping_id, reason, record_key, arrival, departure) NULLS NOT DISTINCT WHERE resolved_at IS NULL;

-- Carry forward existing blocks on upgrade. Only compare dates common to
-- both observed windows. A dispute is a separate block, never a reservation.
ALTER TABLE booking_calendar_events
    ADD COLUMN coverage_start date NOT NULL DEFAULT '0001-01-01',
    ADD COLUMN coverage_end date NOT NULL DEFAULT '9999-12-31',
    ADD COLUMN disputed_for text,
    ADD COLUMN detached boolean NOT NULL DEFAULT false;

-- Reauthorization never certifies the newly configured source.
ALTER TABLE booking_calendars ADD COLUMN pending boolean NOT NULL DEFAULT false;
