ALTER TABLE property_checklist_settings
    ADD COLUMN supplies jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(supplies) = 'array');
ALTER TABLE job_plans
    ADD COLUMN pick_list jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(pick_list) = 'array');

CREATE TABLE job_supply_pickups (
    job_id uuid PRIMARY KEY REFERENCES jobs ON DELETE CASCADE,
    picked jsonb NOT NULL CHECK (jsonb_typeof(picked) = 'array'),
    confirmed_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE job_supply_operations (
    actor_id uuid NOT NULL REFERENCES users,
    operation_id uuid NOT NULL,
    job_id uuid NOT NULL REFERENCES jobs ON DELETE CASCADE,
    fingerprint bytea NOT NULL CHECK (length(fingerprint) = 32),
    PRIMARY KEY (actor_id, operation_id)
);

CREATE TABLE worker_claims (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id uuid NOT NULL,
    property_id uuid NOT NULL,
    worker_id uuid NOT NULL REFERENCES users,
    kind text NOT NULL CHECK (kind IN ('supplies', 'service')),
    items jsonb NOT NULL CHECK (jsonb_typeof(items) = 'array'),
    note text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    resolution text CHECK (resolution IN ('resolved', 'follow_up')),
    resolution_note text NOT NULL DEFAULT '',
    resolved_by uuid REFERENCES users,
    resolved_at timestamptz,
    follow_up_job_id uuid UNIQUE,
    FOREIGN KEY (job_id, property_id) REFERENCES jobs (id, property_id) ON DELETE CASCADE,
    FOREIGN KEY (follow_up_job_id, property_id) REFERENCES jobs (id, property_id),
    CHECK (job_id <> follow_up_job_id),
    CHECK ((resolution IS NULL) = (resolved_at IS NULL)),
    CHECK ((resolved_by IS NULL) = (resolved_at IS NULL)),
    CHECK (COALESCE(resolution = 'follow_up', false) = (follow_up_job_id IS NOT NULL))
);

CREATE INDEX worker_claims_by_job ON worker_claims (job_id, created_at, id);
