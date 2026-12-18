CREATE TABLE job_visit_events (
    job_id uuid NOT NULL REFERENCES jobs ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('arrival', 'departure')),
    actor_id uuid NOT NULL REFERENCES users,
    operation_id uuid NOT NULL,
    occurred_at timestamptz(3) NOT NULL,
    PRIMARY KEY (job_id, kind),
    UNIQUE (actor_id, operation_id)
);
