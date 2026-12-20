ALTER TABLE properties ADD COLUMN fulfillment_policy jsonb NOT NULL
    DEFAULT '{"mode":"storage_only"}' CHECK (jsonb_typeof(fulfillment_policy) = 'object');

ALTER TABLE job_supply_operations ADD COLUMN accepted_at timestamptz DEFAULT now();

ALTER TABLE job_supply_pickups ADD COLUMN delivered jsonb
    CHECK (jsonb_typeof(delivered) = 'array');

ALTER TABLE media ADD COLUMN private_to_worker uuid REFERENCES users;

ALTER TABLE worker_claims
    DROP CONSTRAINT worker_claims_kind_check,
    ADD CHECK (kind IN ('supplies', 'service', 'repair')),
    ADD COLUMN tracked boolean NOT NULL DEFAULT false,
    ADD COLUMN storage_short boolean NOT NULL DEFAULT false,
    ADD COLUMN blocks_readiness boolean NOT NULL DEFAULT false,
    ADD COLUMN picked jsonb CHECK (jsonb_typeof(picked) = 'array'),
    ADD COLUMN delivered jsonb CHECK (jsonb_typeof(delivered) = 'array'),
    ADD COLUMN problem_photo_id uuid UNIQUE REFERENCES media;

UPDATE worker_claims SET tracked = true WHERE kind = 'supplies' AND resolution IS NULL;

-- Follow-up and approval links can coexist on tracked claims, which close on fulfillment.
DO $$
DECLARE existing record;
BEGIN
    FOR existing IN SELECT conname FROM pg_constraint
        WHERE conrelid = 'worker_claims'::regclass AND contype = 'c'
        AND (pg_get_constraintdef(oid) LIKE '%follow_up_job_id IS NOT NULL%'
            OR pg_get_constraintdef(oid) LIKE '%spending_request_id IS NOT NULL%')
    LOOP
        EXECUTE format('ALTER TABLE worker_claims DROP CONSTRAINT %I', existing.conname);
    END LOOP;
END $$;

ALTER TABLE worker_claims
    ADD CHECK (tracked OR COALESCE(resolution = 'follow_up', false) = (follow_up_job_id IS NOT NULL)),
    ADD CHECK (tracked OR COALESCE(resolution = 'spending_request', false) = (spending_request_id IS NOT NULL)),
    ADD UNIQUE (id, job_id, property_id),
    ADD UNIQUE (id, property_id, worker_id);

ALTER TABLE spending_requests
    ADD COLUMN fulfillment_claim_id uuid,
    ADD COLUMN worker_purchase boolean NOT NULL DEFAULT false,
    ADD COLUMN purchase_eligible jsonb CHECK (jsonb_typeof(purchase_eligible) = 'array'),
    ADD FOREIGN KEY (fulfillment_claim_id, job_id, property_id) REFERENCES worker_claims (id, job_id, property_id),
    ADD CHECK (NOT worker_purchase OR fulfillment_claim_id IS NOT NULL);

CREATE TABLE worker_reimbursements (
    authorization_id uuid PRIMARY KEY REFERENCES spending_requests,
    claim_id uuid UNIQUE NOT NULL,
    worker_id uuid NOT NULL,
    property_id uuid NOT NULL,
    receipt_media_id uuid UNIQUE NOT NULL REFERENCES media,
    amount numeric NOT NULL CHECK (amount > 0),
    quantities jsonb NOT NULL CHECK (jsonb_typeof(quantities) = 'array'),
    submitted_at timestamptz NOT NULL DEFAULT now(),
    reviewed_by uuid REFERENCES users,
    reviewed_at timestamptz,
    paid_by uuid REFERENCES users,
    paid_at timestamptz,
    FOREIGN KEY (claim_id, property_id, worker_id) REFERENCES worker_claims (id, property_id, worker_id),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK ((paid_by IS NULL) = (paid_at IS NULL)),
    CHECK (paid_at IS NULL OR reviewed_at IS NOT NULL)
);

CREATE OR REPLACE VIEW job_entry_status AS
SELECT dependency.job_id, dependency.prerequisite_job_id, dependency.requirement,
    CASE
        WHEN dependency.requirement = 'cleaning' AND EXISTS (
            SELECT FROM worker_claims claim WHERE claim.property_id = dependency.property_id
                AND claim.blocks_readiness AND claim.resolution IS NULL
        ) THEN NULL
        WHEN work.state = 'completed' THEN 'verification'
        WHEN work.state = 'exception' AND dependency.requirement = 'checkout' AND EXISTS (
            SELECT FROM job_work_operations decision
            WHERE decision.job_id = work.job_id AND decision.attempt = work.attempt
                AND decision.kind = 'exception_release' AND decision.accepted_at IS NOT NULL
        ) THEN 'exception'
    END AS released_by
FROM job_entry_requirements dependency
LEFT JOIN job_work work ON work.job_id = dependency.prerequisite_job_id;

CREATE INDEX worker_claims_property_blockers ON worker_claims (property_id)
    WHERE blocks_readiness AND resolution IS NULL;
