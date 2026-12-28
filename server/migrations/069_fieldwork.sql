-- Serialize enrollment with the first Default save. A second statement after
-- the lock sees the winner's profile under READ COMMITTED.
CREATE OR REPLACE FUNCTION inherit_job_profile() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM id FROM users WHERE id=NEW.user_id AND role='manager' FOR NO KEY UPDATE;
    IF FOUND AND EXISTS (SELECT FROM job_profiles WHERE manager_id=NEW.user_id AND name='Default') THEN
        INSERT INTO property_automation(manager_id,property_id) VALUES (NEW.user_id, NEW.property_id)
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NEW;
END;
$$;

INSERT INTO property_automation(manager_id,property_id)
SELECT m.user_id,m.property_id FROM property_members m
JOIN job_profiles p ON p.manager_id=m.user_id AND p.name='Default'
ON CONFLICT DO NOTHING;

-- Keep entry blocked until all claims close. A worker may confirm delivery
-- for the sole blocking claim on this job if everything else has cleared.
CREATE OR REPLACE VIEW job_entry_status AS
WITH prerequisites AS (
    SELECT dependency.*,
        CASE
            WHEN dependency.requirement = 'cleaning' AND EXISTS (
                SELECT FROM inspections i JOIN jobs j ON j.id=i.job_id
                LEFT JOIN reservation_jobs r ON r.inspection_id=i.id
                WHERE j.property_id=dependency.property_id AND i.required AND i.state<> 'passed'
                  AND j.withdrawn_at IS NULL AND (r.job_id IS NULL OR EXISTS (
                      SELECT FROM reservation_jobs source
                      WHERE source.job_id=dependency.prerequisite_job_id AND source.stay_id=r.stay_id
                        AND dependency.job_id<>r.job_id
                  ))
            ) THEN NULL
            WHEN work.state = 'completed' THEN 'verification'
            WHEN work.state = 'exception' AND dependency.requirement = 'checkout' AND EXISTS (
                SELECT FROM job_work_operations decision
                WHERE decision.job_id = work.job_id AND decision.attempt = work.attempt
                    AND decision.kind = 'exception_release' AND decision.accepted_at IS NOT NULL
            ) THEN 'exception'
        END AS release_method
    FROM job_entry_requirements dependency
    LEFT JOIN job_work work ON work.job_id = dependency.prerequisite_job_id
)
SELECT p.job_id, p.prerequisite_job_id, p.requirement,
    CASE WHEN blockers.total=0 THEN p.release_method END AS released_by,
    CASE WHEN p.release_method IS NOT NULL AND blockers.total=1 THEN blockers.delivery END AS delivery_claim_id
FROM prerequisites p
CROSS JOIN LATERAL (
    SELECT count(*) AS total,
        (array_agg(c.id) FILTER (WHERE c.job_id=p.job_id AND c.kind='supplies'
            AND c.follow_up_job_id IS NULL))[1] AS delivery
    FROM worker_claims c
    WHERE p.requirement='cleaning' AND c.property_id=p.property_id AND c.blocks_readiness AND c.resolution IS NULL
) blockers;
