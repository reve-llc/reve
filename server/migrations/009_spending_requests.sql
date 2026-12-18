CREATE TABLE spending_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    property_id uuid NOT NULL REFERENCES properties,
    job_id uuid,
    requested_by uuid NOT NULL REFERENCES users,
    operation_id uuid NOT NULL,
    category text NOT NULL CHECK (category <> ''),
    amount numeric NOT NULL CHECK (amount > 0 AND amount < 100000000000000 AND scale(amount) <= 4),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    reason text NOT NULL CHECK (reason <> ''),
    quote text NOT NULL DEFAULT '',
    requested_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (requested_by, operation_id),
    UNIQUE (id, job_id, property_id),
    FOREIGN KEY (job_id, property_id) REFERENCES jobs (id, property_id)
);

CREATE INDEX spending_requests_by_property ON spending_requests (property_id, requested_at DESC);

CREATE TABLE spending_decisions (
    request_id uuid PRIMARY KEY REFERENCES spending_requests (id),
    decided_by uuid NOT NULL REFERENCES users,
    operation_id uuid NOT NULL,
    decision text NOT NULL CHECK (decision IN ('approved', 'declined')),
    note text NOT NULL DEFAULT '',
    decided_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (decided_by, operation_id)
);

ALTER TABLE worker_claims
    DROP CONSTRAINT worker_claims_resolution_check,
    ADD CHECK (resolution IN ('resolved', 'follow_up', 'spending_request')),
    ADD COLUMN spending_request_id uuid UNIQUE,
    ADD FOREIGN KEY (spending_request_id, job_id, property_id) REFERENCES spending_requests (id, job_id, property_id),
    ADD CHECK (COALESCE(resolution = 'spending_request', false) = (spending_request_id IS NOT NULL));
