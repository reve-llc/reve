-- A rule version is also the approved template and its exact variable list.
CREATE TABLE guest_rules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid NOT NULL REFERENCES booking_connections,
    property_id uuid NOT NULL REFERENCES properties,
    workflow text NOT NULL CHECK (workflow IN ('inquiry','confirmation','arrival','departure','follow_up')),
    version bigint NOT NULL CHECK (version>0),
    settings jsonb NOT NULL,
    actor uuid NOT NULL REFERENCES users,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE(connection_id,property_id,workflow,version)
);

-- One active decision per logical event. A replacement keeps its predecessor
-- for audit. The decision UUID doubles as the inbox operation ID.
CREATE TABLE guest_schedules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id uuid NOT NULL REFERENCES guest_rules,
    thread_id uuid NOT NULL REFERENCES guest_threads,
    workflow text NOT NULL,
    event_id uuid NOT NULL,
    context_hash bytea NOT NULL,
    recipient_hash bytea NOT NULL,
    due_at timestamptz NOT NULL,
    deadline timestamptz NOT NULL,
    decision text NOT NULL CHECK (decision IN ('scheduled','blocked','proposed','cancelled','replaced','dismissed')),
    reason text NOT NULL DEFAULT '',
    assigned_to uuid NOT NULL REFERENCES users,
    escalated_at timestamptz
);
CREATE UNIQUE INDEX guest_active_schedule ON guest_schedules(thread_id,workflow,event_id)
    WHERE decision NOT IN ('cancelled','replaced');
CREATE INDEX guest_schedule_rule ON guest_schedules(rule_id);
