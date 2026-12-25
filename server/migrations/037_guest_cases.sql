-- A case can predate the booking. Financial decisions never touch worker
-- reimbursements, spending requests, the ledger or the payment provider.
CREATE TABLE guest_cases (
    id uuid PRIMARY KEY,
    property_id uuid NOT NULL REFERENCES properties,
    connection_id uuid NOT NULL REFERENCES booking_connections,
    unit_id uuid NOT NULL REFERENCES booking_units,
    thread_id uuid,
    stay_id uuid REFERENCES booking_sync_stays,
    created_by uuid NOT NULL REFERENCES users,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    kind text NOT NULL CHECK (kind IN ('guest','host')),
    category text NOT NULL,
    severity text NOT NULL CHECK (severity IN ('minor','major','critical')),
    responsible text NOT NULL CHECK (responsible IN ('admin','host','channel','guest')),
    summary text NOT NULL,
    rule_version text NOT NULL,
    submit_until timestamptz NOT NULL,
    respond_until timestamptz,
    dispute_until timestamptz,
    basis text NOT NULL DEFAULT '',
    remedy text NOT NULL DEFAULT 'service' CHECK (remedy IN ('service','partial_refund','full_refund','recovery')),
    currency text NOT NULL DEFAULT 'USD' CHECK (currency IN ('USD','DOP')),
    requested bigint NOT NULL DEFAULT 0 CHECK (requested BETWEEN 0 AND 999999999999),
    approved bigint CHECK (approved BETWEEN 0 AND requested),
    state text NOT NULL DEFAULT 'open' CHECK (state IN ('open','submitted','decided','disputed','escalated','resolved')),
    external_id text,
    settlement text NOT NULL DEFAULT 'none' CHECK (settlement IN ('none','pending','partial','settled')),
    revision bigint NOT NULL DEFAULT 0,
    FOREIGN KEY(connection_id,thread_id) REFERENCES guest_threads(connection_id,id),
    CHECK (requested=0 OR stay_id IS NOT NULL OR basis<>''),
    CHECK ((remedy='service')=(requested=0)),
    CHECK (settlement='none' OR (state='resolved' AND approved>0)),
    UNIQUE (connection_id,external_id)
);
CREATE INDEX cases_by_property ON guest_cases(property_id,connection_id,created_at DESC);
CREATE INDEX cases_by_stay ON guest_cases(stay_id);

-- Only references to original evidence are stored. A photo stays with its
-- inspection and requires the same access checks on every read.
CREATE TABLE guest_case_events (
    operation_id uuid PRIMARY KEY,
    case_id uuid NOT NULL REFERENCES guest_cases,
    revision bigint NOT NULL,
    actor uuid NOT NULL REFERENCES users,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    action text NOT NULL,
    request jsonb NOT NULL,
    outcome text NOT NULL,
    reason text NOT NULL DEFAULT '',
    proposal_id uuid REFERENCES booking_proposals,
    inspection_event uuid REFERENCES inspection_events,
    worker_claim_id uuid REFERENCES worker_claims,
    UNIQUE (case_id,revision),
    UNIQUE (case_id,inspection_event),
    UNIQUE (case_id,worker_claim_id)
);

-- A simulator receipt survives a dropped response. Only a verified
-- receipt may advance the case. Reconciliation never calls submit.
CREATE TABLE guest_case_receipts (
    operation_id uuid PRIMARY KEY REFERENCES booking_proposals,
    case_id uuid NOT NULL REFERENCES guest_cases,
    operation text NOT NULL,
    external_id text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE UNIQUE INDEX one_case_submission ON guest_case_receipts(case_id) WHERE operation='claim.submit';
