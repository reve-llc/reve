-- No token, webhook body or guest profile is persisted. Account credit limits
-- are shared across consent versions, connections and application instances.
CREATE TABLE beds_quota (
    account bigint PRIMARY KEY,
    retry_at timestamptz,
    failures integer NOT NULL DEFAULT 0
);
CREATE TABLE beds_requests (
    account bigint NOT NULL REFERENCES beds_quota,
    requested_at timestamptz NOT NULL,
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    version bigint NOT NULL,
    operation text NOT NULL
);
CREATE INDEX beds_requests_window ON beds_requests(account,requested_at);

CREATE TABLE beds_deliveries (
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    version bigint NOT NULL,
    booking bigint NOT NULL,
    modified bigint NOT NULL,
    reference text NOT NULL,
    fingerprint bytea NOT NULL,
    arrival date NOT NULL,
    departure date NOT NULL CHECK (departure>arrival),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    resolved_at timestamptz,
    stopped_at timestamptz,
    retry_at timestamptz,
    PRIMARY KEY(mapping_id,version,fingerprint)
);
CREATE INDEX beds_due ON beds_deliveries(mapping_id,received_at) WHERE resolved_at IS NULL;

-- Hold the upper bound fixed for every page. A partial nightly result is
-- never used as proof of absence. Old approvals cannot resume prior work.
CREATE TABLE beds_scans (
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    version bigint NOT NULL,
    full_scan boolean NOT NULL,
    page integer NOT NULL DEFAULT 1,
    through_at timestamptz,
    completed_through timestamptz,
    next_at timestamptz NOT NULL,
    failed boolean NOT NULL DEFAULT false,
    PRIMARY KEY(mapping_id,version,full_scan)
);
CREATE TABLE beds_seen (
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    version bigint NOT NULL,
    through_at timestamptz NOT NULL,
    reference text NOT NULL,
    PRIMARY KEY(mapping_id,version,through_at,reference)
);

CREATE VIEW beds_missing AS
SELECT DISTINCT h.connection_id,h.unit_id,h.mapping_id,b.arrival,b.departure,b.id
FROM booking_current_sources h JOIN booking_sync_stays b ON b.id=h.stay_id
JOIN beds_scans s ON s.mapping_id=h.mapping_id AND s.full_scan
JOIN beds_consents c ON c.mapping_id=h.mapping_id AND c.enabled AND c.version=s.version
WHERE s.completed_through IS NOT NULL AND b.identity LIKE 'stay:%'
    AND b.state NOT IN ('cancelled','no_show') AND h.received_at<=s.completed_through
    AND b.departure>=(s.completed_through AT TIME ZONE 'UTC')::date-1
    AND NOT EXISTS(SELECT FROM beds_seen v WHERE v.mapping_id=s.mapping_id
        AND v.version=s.version AND v.through_at=s.completed_through AND v.reference=substr(b.identity,6))
    AND NOT EXISTS(SELECT FROM booking_current_sources newer WHERE newer.stay_id=b.id
        AND newer.mapping_id=h.mapping_id AND newer.connector='beds24' AND newer.received_at>s.completed_through);

CREATE TABLE beds_event_refs (
    event_id uuid PRIMARY KEY REFERENCES booking_sync_events,
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    version bigint NOT NULL,
    account bigint NOT NULL,
    property bigint NOT NULL,
    room bigint NOT NULL,
    unit bigint NOT NULL,
    offer bigint NOT NULL,
    rate_plan text NOT NULL,
    booking bigint NOT NULL
);

-- A paginated scan can finish after the night's ordinary comparison.
-- Record this follow-up as scheduled work without impersonating an Admin.
ALTER TABLE booking_reconciliation_runs ADD COLUMN beds_mapping_id uuid REFERENCES booking_mappings;
DROP INDEX booking_nightly;
CREATE UNIQUE INDEX booking_nightly ON booking_reconciliation_runs(connection_id,run_date,beds_mapping_id)
    NULLS NOT DISTINCT WHERE requested_by IS NULL;

-- A restricted first night must not prevent later closures from advancing.
CREATE TABLE beds_checked_nights (
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    version bigint NOT NULL,
    night date NOT NULL,
    checked_at timestamptz NOT NULL,
    PRIMARY KEY(mapping_id,version,night)
);
