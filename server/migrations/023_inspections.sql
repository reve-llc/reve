ALTER TABLE users DROP CONSTRAINT users_role_check,
    ADD CHECK (role IN ('owner','worker','manager','inspector'));
ALTER TABLE invitations DROP CONSTRAINT invitations_role_check,
    ADD CHECK (role IN ('owner','worker','manager','inspector'));
ALTER TABLE users DROP CONSTRAINT users_login_credentials,
    ADD CONSTRAINT users_login_credentials CHECK (
        (device_property_id IS NULL AND device_issuer_id IS NULL AND device_code_hash IS NULL
            AND device_code_expires_at IS NULL AND (
                (login_id IS NULL AND email IS NOT NULL AND password_hash IS NOT NULL)
                OR (login_id IS NOT NULL AND login_id <> id AND email IS NULL
                    AND password_hash IS NULL AND google_subject IS NULL)))
        OR (device_property_id IS NOT NULL AND device_issuer_id IS NOT NULL
            AND role IN ('owner','worker','inspector') AND login_id IS NULL AND email IS NULL
            AND password_hash IS NULL AND google_subject IS NULL
            AND (device_code_hash IS NULL) = (device_code_expires_at IS NULL))
    );

CREATE TABLE inspections (
    id uuid PRIMARY KEY,
    job_id uuid NOT NULL REFERENCES jobs,
    assigned_by uuid NOT NULL REFERENCES users,
    inspector uuid NOT NULL REFERENCES users,
    standards text NOT NULL CHECK(standards <> ''),
    required boolean NOT NULL,
    state text NOT NULL DEFAULT 'assigned' CHECK(state IN ('assigned','returned','corrected','passed')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX inspection_queue ON inspections(inspector,created_at);
CREATE INDEX readiness_checks ON inspections(job_id) WHERE required AND state<>'passed';
CREATE TABLE inspection_events (
    operation uuid PRIMARY KEY,
    inspection uuid NOT NULL REFERENCES inspections,
    actor uuid NOT NULL REFERENCES users,
    action text NOT NULL CHECK(action IN ('returned','passed','corrected','message','maintenance')),
    severity text NOT NULL CHECK(severity IN ('minor','major','critical')),
    note text NOT NULL CHECK(note <> ''),
    photo bytea,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX inspection_history ON inspection_events(inspection,created_at);

CREATE OR REPLACE VIEW job_entry_status AS
SELECT dependency.job_id, dependency.prerequisite_job_id, dependency.requirement,
    CASE
        WHEN dependency.requirement = 'cleaning' AND EXISTS (
            SELECT FROM inspections i JOIN jobs j ON j.id=i.job_id
            WHERE j.property_id=dependency.property_id AND i.required AND i.state<> 'passed'
        ) THEN NULL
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
