CREATE TABLE reservation_rules (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    property_id uuid NOT NULL REFERENCES properties,
    revision bigint NOT NULL DEFAULT 1,
    settings jsonb NOT NULL,
    PRIMARY KEY (connection_id,property_id)
);

-- The latest decision for each event and rule version doubles as the
-- scheduler receipt. Older events remain available for audit.
CREATE TABLE reservation_decisions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id uuid NOT NULL REFERENCES booking_reservation_events,
    revision bigint NOT NULL,
    outcome text NOT NULL CHECK (outcome IN ('observed','proposed','applied','exception','dismissed')),
    -- NULL until a schedule has actually been applied.
    turnover_blocked boolean,
    changes text[] NOT NULL,
    exceptions text[] NOT NULL,
    UNIQUE(event_id,revision)
);

-- Withdrawal keeps the job, its immutable checklist and all references.
-- Keep the original assignment and window to detect manual overrides.
ALTER TABLE jobs ADD COLUMN withdrawn_at timestamptz;
CREATE TABLE reservation_jobs (
    stay_id uuid NOT NULL REFERENCES booking_sync_stays,
    service text NOT NULL CHECK (service IN ('guest_checkin','guest_checkout','cleaning','inspection','housekeeping')),
    occurrence integer NOT NULL,
    job_id uuid NOT NULL UNIQUE REFERENCES job_plans,
    worker_id uuid NOT NULL REFERENCES users,
    scheduled_at timestamptz NOT NULL,
    access_end timestamptz NOT NULL,
    inspection_id uuid UNIQUE REFERENCES inspections,
    PRIMARY KEY (stay_id,service,occurrence)
);
-- A pending check-in may be waiting for a cleaning job that could
-- not yet be assigned. An absent prerequisite never releases this gate.
ALTER TABLE job_entry_requirements ALTER COLUMN prerequisite_job_id DROP NOT NULL,
    ADD CHECK (prerequisite_job_id IS NOT NULL OR requirement='cleaning');

ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check,
    ADD CHECK (kind IN ('income_received','service_completed','chat_message','schedule_changed'));

-- A future stay's inspection must not block today's turnover. Existing
-- property-wide inspections still apply to all check-ins.
CREATE OR REPLACE VIEW job_entry_status AS
SELECT dependency.job_id, dependency.prerequisite_job_id, dependency.requirement,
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
