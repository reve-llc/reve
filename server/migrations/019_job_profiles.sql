CREATE TABLE job_profiles (
    manager_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    name text NOT NULL,
    revision integer NOT NULL DEFAULT 1,
    zone text NOT NULL,
    rules jsonb NOT NULL CHECK (jsonb_typeof(rules) = 'array'),
    PRIMARY KEY (manager_id, name)
);

-- An absent profile selection inherits Default, including for new properties.
-- A property can override the profile time zone and service workflows.
CREATE TABLE property_automation (
    manager_id uuid NOT NULL,
    property_id uuid NOT NULL,
    profile text,
    settings jsonb NOT NULL DEFAULT '{"assignments":{},"stays":[]}',
    revision integer NOT NULL DEFAULT 0,
    checked_through timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (manager_id, property_id),
    FOREIGN KEY (property_id, manager_id) REFERENCES property_members ON DELETE CASCADE,
    FOREIGN KEY (manager_id, profile) REFERENCES job_profiles
);

CREATE TABLE automatic_jobs (
    property_id uuid NOT NULL,
    manager_id uuid NOT NULL,
    profile text NOT NULL,
    rule_id uuid NOT NULL,
    occurrence text NOT NULL,
    job_id uuid NOT NULL UNIQUE,
    PRIMARY KEY (property_id, manager_id, profile, rule_id, occurrence),
    FOREIGN KEY (job_id, property_id) REFERENCES jobs(id, property_id),
    FOREIGN KEY (manager_id, profile) REFERENCES job_profiles
);

-- Tasks share the work/evidence log, but never require a checklist version.
ALTER TABLE job_plans
    ALTER COLUMN checklist_version_id DROP NOT NULL,
    ADD COLUMN task_instructions text,
    ADD CHECK ((checklist_version_id IS NULL) = (task_instructions IS NOT NULL));

ALTER TABLE jobs ALTER COLUMN worker_id DROP NOT NULL;

-- Start the clock when a manager gains a property, including between sweeps.
CREATE FUNCTION inherit_job_profile() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT FROM job_profiles WHERE manager_id=NEW.user_id AND name='Default') THEN
        INSERT INTO property_automation(manager_id,property_id) VALUES (NEW.user_id, NEW.property_id)
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER inherit_profile AFTER INSERT ON property_members
FOR EACH ROW EXECUTE FUNCTION inherit_job_profile();
