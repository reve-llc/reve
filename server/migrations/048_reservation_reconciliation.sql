-- A record key belongs to one method. A pre-upgrade route can have
-- observations from several methods, all pinned to the original mapping.
ALTER TABLE booking_record_routes
    DROP CONSTRAINT booking_record_routes_pkey,
    ADD COLUMN method text NOT NULL DEFAULT '',
    ADD PRIMARY KEY (connection_id, method, kind, external_id);
INSERT INTO booking_record_routes(connection_id,kind,external_id,listing_id,external_unit_id,mapping_id,method)
    SELECT DISTINCT r.connection_id,r.kind,r.external_id,r.listing_id,r.external_unit_id,r.mapping_id,s.method
    FROM booking_record_routes r JOIN booking_streams s USING(connection_id,kind)
    JOIN booking_sync_events e ON e.stream_id=s.id AND e.record_key=r.external_id;
DELETE FROM booking_record_routes r WHERE method='' AND EXISTS (
    SELECT FROM booking_record_routes n WHERE n.connection_id=r.connection_id
    AND n.kind=r.kind AND n.external_id=r.external_id AND n.method<>'');
-- A route without a staged observation predates method attribution. Keep
-- it pinned for the first subsequent import.
ALTER TABLE booking_record_routes ALTER COLUMN method DROP DEFAULT;

-- Keep the original event, receipt and assignment as the audit trail. The
-- provider counter is never the version of another stream or a local edit.
CREATE VIEW booking_source_links AS
SELECT e.id,e.stay_id,s.connection_id,c.channel,c.external_id AS account,s.connector,s.method,s.kind,
    e.stream_id,e.position,e.event_key,e.record_key,e.data->>'reference' AS reference,
    e.data->>'listingId' AS listing_id,e.data->>'externalUnitId' AS external_unit_id,
    r.mapping_id,m.unit_id,(e.data->>'revision')::bigint AS revision,e.received_at,e.result,
    (e.data->>'arrival')::date AS arrival,(e.data->>'departure')::date AS departure,
    e.data->>'state' AS state,e.data
FROM booking_sync_events e JOIN booking_streams s ON s.id=e.stream_id
JOIN booking_connections c ON c.id=s.connection_id
LEFT JOIN booking_record_routes r ON r.connection_id=s.connection_id AND r.method=s.method
    AND r.kind=s.kind AND r.external_id=e.record_key
LEFT JOIN booking_mappings m ON m.id=r.mapping_id;
CREATE INDEX booking_latest_revision ON booking_sync_events
    (stream_id,record_key,((data->>'revision')::bigint) DESC,position DESC)
    WHERE result IN ('linked','applied');
CREATE VIEW booking_current_sources AS
SELECT h.* FROM booking_source_links h
WHERE h.result IN ('linked','applied') AND NOT EXISTS (
    SELECT FROM booking_sync_events n WHERE n.stream_id=h.stream_id AND n.record_key=h.record_key
    AND n.result IN ('linked','applied')
    AND ((n.data->>'revision')::bigint,n.position) > (h.revision,h.position)
);

-- One active manual request per account, and one scheduled request per
-- UTC date. A property snapshot and its completion always commit together.
ALTER TABLE booking_reconciliation_runs
    DROP CONSTRAINT booking_reconciliation_runs_pkey,
    ADD COLUMN id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ADD COLUMN requested_by uuid REFERENCES users,
    ADD COLUMN started_at timestamptz;
CREATE UNIQUE INDEX booking_nightly ON booking_reconciliation_runs(connection_id,run_date)
    WHERE requested_by IS NULL;
CREATE UNIQUE INDEX booking_manual ON booking_reconciliation_runs(connection_id)
    WHERE requested_by IS NOT NULL AND completed_at IS NULL;
CREATE TABLE booking_reconciliation_checks (
    run_id uuid NOT NULL REFERENCES booking_reconciliation_runs,
    property_id uuid NOT NULL REFERENCES properties,
    attempts integer NOT NULL DEFAULT 0,
    checked_at timestamptz,
    evidence jsonb,
    findings jsonb,
    PRIMARY KEY(run_id,property_id)
);
