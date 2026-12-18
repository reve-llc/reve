CREATE TABLE checklist_templates (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    manager_id uuid NOT NULL REFERENCES users,
    title text NOT NULL,
    service_type text NOT NULL CHECK (service_type ~ '^[a-z][a-z0-9_]{0,47}$'),
    UNIQUE (manager_id, service_type, title)
);

CREATE TABLE checklist_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    template_id uuid NOT NULL REFERENCES checklist_templates,
    version integer NOT NULL CHECK (version > 0),
    steps jsonb NOT NULL CHECK (jsonb_typeof(steps) = 'array'),
    UNIQUE (template_id, version)
);

CREATE TABLE property_checklist_settings (
    property_id uuid NOT NULL REFERENCES properties ON DELETE CASCADE,
    service_type text NOT NULL CHECK (service_type ~ '^[a-z][a-z0-9_]{0,47}$'),
    instructions text NOT NULL,
    problem_spots text[] NOT NULL,
    PRIMARY KEY (property_id, service_type)
);

CREATE TABLE job_plans (
    job_id uuid PRIMARY KEY REFERENCES jobs ON DELETE CASCADE,
    checklist_version_id uuid NOT NULL REFERENCES checklist_versions,
    access_start timestamptz NOT NULL,
    access_end timestamptz NOT NULL CHECK (access_end > access_start),
    scheduled_at timestamptz,
    guest_arrival_at timestamptz,
    lead_minutes integer,
    due_at timestamptz,
    access_instructions text NOT NULL,
    property_instructions text NOT NULL,
    problem_spots text[] NOT NULL,
    CHECK (
        (scheduled_at IS NOT NULL AND scheduled_at >= access_start AND scheduled_at < access_end
            AND guest_arrival_at IS NULL AND lead_minutes IS NULL AND due_at IS NULL)
        OR
        (scheduled_at IS NULL AND guest_arrival_at IS NOT NULL AND lead_minutes IS NOT NULL AND lead_minutes > 0 AND due_at IS NOT NULL AND due_at >= access_start
            AND due_at = guest_arrival_at - lead_minutes * interval '1 minute')
    )
);
