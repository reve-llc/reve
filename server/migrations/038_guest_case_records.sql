-- Append-only references. Content stays with its original source so that
-- revocation or a retention purge also applies to the case.
ALTER TABLE guest_cases ADD UNIQUE (id,property_id), ADD UNIQUE (id,connection_id);
CREATE TABLE guest_case_records (
    id uuid PRIMARY KEY,
    case_id uuid NOT NULL,
    property_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision>0),
    case_revision bigint NOT NULL,
    actor uuid NOT NULL REFERENCES users,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    action text NOT NULL CHECK (action IN ('link','repair','spend','share','revoke','match')),
    kind text NOT NULL CHECK (kind IN ('message','attachment','inspection','job','worker_claim',
        'media','worker_receipt','spending','receipt','journal','settlement')),
    source_id uuid NOT NULL,
    source_revision bigint NOT NULL,
    audience text NOT NULL CHECK (audience IN ('','guest','owner')),
    fingerprint bytea NOT NULL,
    FOREIGN KEY (case_id,property_id) REFERENCES guest_cases(id,property_id),
    CHECK ((audience<>'')=(action IN ('share','revoke'))),
    CHECK ((action='match')=(kind='settlement')),
    UNIQUE(case_id,revision),
    UNIQUE(id,case_id)
);
CREATE UNIQUE INDEX case_record_source ON guest_case_records(case_id,kind,source_id)
    WHERE action IN ('link','repair','spend');
CREATE INDEX case_record_disclosure ON guest_case_records(case_id,source_id,audience,revision DESC)
    WHERE audience<>'';
CREATE TRIGGER immutable_case_record BEFORE UPDATE OR DELETE ON guest_case_records
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();

-- Existing inspection and claim references are immediately usable without
-- duplicating their evidence or requiring a second link.
CREATE VIEW guest_case_links AS
    SELECT case_id,kind,source_id FROM guest_case_records WHERE action IN ('link','repair','spend')
    UNION SELECT case_id,'inspection',inspection_event FROM guest_case_events WHERE inspection_event IS NOT NULL
    UNION SELECT case_id,'worker_claim',worker_claim_id FROM guest_case_events WHERE worker_claim_id IS NOT NULL;

-- A match is a positive magnitude. The case kind determines its direction.
-- A spending approval, worker receipt or provider decision is never a match.
CREATE TABLE guest_case_matches (
    id uuid PRIMARY KEY,
    case_id uuid NOT NULL,
    connection_id uuid NOT NULL,
    reference text NOT NULL CHECK (reference<>''),
    currency text NOT NULL CHECK (currency IN ('USD','DOP')),
    amount bigint NOT NULL CHECK (amount>0),
    FOREIGN KEY (id,case_id) REFERENCES guest_case_records(id,case_id),
    FOREIGN KEY (case_id,connection_id) REFERENCES guest_cases(id,connection_id),
    UNIQUE(connection_id,reference)
);
CREATE INDEX case_match_totals ON guest_case_matches(case_id);
CREATE TRIGGER immutable_case_match BEFORE UPDATE OR DELETE ON guest_case_matches
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();
CREATE VIEW guest_case_settlements AS
    SELECT c.id AS case_id,'case:'||c.id AS reference,c.property_id,c.connection_id,c.stay_id,
        c.kind,c.currency,c.requested,c.approved,m.matched,c.approved-m.matched AS outstanding
    FROM guest_cases c CROSS JOIN LATERAL (
        SELECT coalesce(sum(amount),0)::bigint AS matched FROM guest_case_matches WHERE case_id=c.id
    ) m WHERE c.state='resolved' AND c.approved>0;
