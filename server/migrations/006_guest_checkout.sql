ALTER TABLE job_plans ADD COLUMN checkout_access_method text
    CHECK (checkout_access_method IN ('concierge', 'lockbox'));
ALTER TABLE job_plans ADD COLUMN checkout_steps jsonb
    CHECK (jsonb_typeof(checkout_steps) = 'array');
ALTER TABLE job_plans ADD CHECK ((checkout_access_method IS NULL) = (checkout_steps IS NULL));

CREATE TABLE job_entry_requirements (
    job_id uuid PRIMARY KEY REFERENCES job_plans(job_id) ON DELETE CASCADE,
    prerequisite_job_id uuid NOT NULL REFERENCES job_plans(job_id),
    property_id uuid NOT NULL,
    requirement text NOT NULL CHECK (requirement = 'checkout'),
    FOREIGN KEY (job_id, property_id) REFERENCES jobs(id, property_id) ON DELETE CASCADE,
    FOREIGN KEY (prerequisite_job_id, property_id) REFERENCES jobs(id, property_id),
    CHECK (job_id <> prerequisite_job_id)
);

CREATE INDEX job_entry_requirements_prerequisite ON job_entry_requirements (prerequisite_job_id);

CREATE VIEW job_entry_status AS
SELECT dependency.job_id, dependency.prerequisite_job_id, dependency.requirement,
    CASE
        WHEN work.state = 'completed' THEN 'verification'
        WHEN work.state = 'exception' AND dependency.requirement = 'checkout' AND EXISTS (
            SELECT 1 FROM job_work_operations decision
            WHERE decision.job_id = work.job_id AND decision.attempt = work.attempt
                AND decision.kind = 'exception_release' AND decision.accepted_at IS NOT NULL
        ) THEN 'exception'
    END AS released_by
FROM job_entry_requirements dependency
LEFT JOIN job_work work ON work.job_id = dependency.prerequisite_job_id;
