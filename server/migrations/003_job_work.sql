ALTER TABLE property_checklist_settings
    ADD COLUMN evidence_steps jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(evidence_steps) = 'array');
ALTER TABLE job_plans
    ADD COLUMN evidence_steps jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(evidence_steps) = 'array');

CREATE TABLE job_work (
    job_id uuid PRIMARY KEY REFERENCES job_plans(job_id) ON DELETE CASCADE,
    attempt integer NOT NULL CHECK (attempt > 0),
    state text NOT NULL CHECK (state IN ('in_progress', 'blocked', 'flagged', 'completed', 'exception')),
    completed_steps integer NOT NULL CHECK (completed_steps >= 0),
    completed_at timestamptz,
    CHECK ((state = 'completed') = (completed_at IS NOT NULL))
);

CREATE TABLE job_work_operations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id uuid NOT NULL REFERENCES users,
    operation_id uuid NOT NULL,
    job_id uuid NOT NULL REFERENCES job_plans(job_id) ON DELETE CASCADE,
    attempt integer NOT NULL CHECK (attempt > 0),
    kind text NOT NULL,
    fingerprint bytea NOT NULL CHECK (length(fingerprint) = 32),
    step_index integer,
    evidence_kind text CHECK (evidence_kind IN ('photo', 'video')),
    note text NOT NULL,
    accepted_at timestamptz,
    UNIQUE (actor_id, operation_id),
    CHECK ((kind = 'evidence') = (evidence_kind IS NOT NULL)),
    CHECK ((kind IN ('evidence', 'step')) = (step_index IS NOT NULL))
);
CREATE INDEX job_work_operations_job ON job_work_operations (job_id, id) WHERE accepted_at IS NOT NULL;

CREATE TABLE job_work_evidence (
    operation_id bigint PRIMARY KEY REFERENCES job_work_operations(id) ON DELETE CASCADE,
    media_id uuid NOT NULL UNIQUE REFERENCES media(id)
);
