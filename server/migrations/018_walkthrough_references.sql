CREATE TABLE walkthrough_references (
    property_id uuid NOT NULL REFERENCES properties ON DELETE CASCADE,
    checklist_version_id uuid NOT NULL REFERENCES checklist_versions,
    source_job_id uuid NOT NULL REFERENCES job_plans(job_id) ON DELETE CASCADE,
    selected_by uuid NOT NULL REFERENCES users,
    selected_at timestamptz NOT NULL DEFAULT now(),
    steps jsonb NOT NULL CHECK (jsonb_typeof(steps) = 'array'),
    positions jsonb NOT NULL CHECK (jsonb_typeof(positions) = 'array'),
    examples jsonb NOT NULL CHECK (jsonb_typeof(examples) = 'array'),
    PRIMARY KEY (property_id, checklist_version_id)
);
