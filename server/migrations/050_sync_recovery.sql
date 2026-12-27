-- The open protection is also the incident group. Its unique index coalesces
-- repeated observations for the same cause, listing, unit and local dates.
ALTER TABLE booking_unit_protections
    ADD COLUMN acknowledged_by uuid REFERENCES users,
    ADD COLUMN acknowledged_at timestamptz,
    ADD COLUMN last_seen timestamptz NOT NULL DEFAULT clock_timestamp();
CREATE INDEX booking_unit_history ON booking_unit_protections(unit_id,recovered_at DESC);
CREATE TABLE booking_comparison_causes (
    protection_id uuid NOT NULL REFERENCES booking_unit_protections,
    connection_id uuid NOT NULL REFERENCES booking_connections,
    source text NOT NULL,
    reason text NOT NULL,
    PRIMARY KEY(protection_id,connection_id,source,reason)
);

-- Keep the operator's reference private. History exposes only the internal
-- incident and snapshot IDs. Acknowledgment cannot populate these fields.
ALTER TABLE booking_calendar_incidents
    ADD COLUMN verified_by uuid REFERENCES users,
    ADD COLUMN evidence text,
    ADD COLUMN verified_generation bigint,
    ADD FOREIGN KEY(mapping_id,verified_generation) REFERENCES booking_calendar_snapshots;
ALTER TABLE booking_streams ADD COLUMN last_attempt timestamptz;
UPDATE booking_streams SET last_attempt=last_success WHERE attempts=0;
