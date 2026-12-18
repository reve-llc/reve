CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email text UNIQUE NOT NULL CHECK (email = lower(email)),
    name text NOT NULL,
    role text NOT NULL CHECK (role IN ('owner', 'worker', 'manager')),
    password_hash bytea NOT NULL
);

CREATE TABLE properties (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    access_instructions text NOT NULL
);

CREATE TABLE property_members (
    property_id uuid NOT NULL REFERENCES properties ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    PRIMARY KEY (property_id, user_id)
);
CREATE INDEX property_members_by_user ON property_members (user_id, property_id);

CREATE TABLE jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    property_id uuid NOT NULL REFERENCES properties,
    worker_id uuid NOT NULL REFERENCES users,
    title text NOT NULL,
    UNIQUE (id, property_id),
    FOREIGN KEY (property_id, worker_id) REFERENCES property_members
);
CREATE INDEX jobs_by_worker ON jobs (worker_id, property_id);
CREATE INDEX jobs_by_property ON jobs (property_id);

CREATE TABLE conversations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    property_id uuid NOT NULL REFERENCES properties,
    job_id uuid,
    subject text NOT NULL,
    FOREIGN KEY (job_id, property_id) REFERENCES jobs (id, property_id)
);

CREATE TABLE media (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    property_id uuid NOT NULL REFERENCES properties,
    job_id uuid,
    object_key text UNIQUE NOT NULL,
    content_type text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp', 'video/mp4', 'video/webm')),
    FOREIGN KEY (job_id, property_id) REFERENCES jobs (id, property_id)
);

CREATE TABLE invitations (
    token_hash bytea PRIMARY KEY,
    email text NOT NULL CHECK (email = lower(email)),
    role text NOT NULL CHECK (role IN ('owner', 'worker', 'manager')),
    property_id uuid NOT NULL REFERENCES properties,
    issued_by uuid REFERENCES users,
    expires_at timestamptz NOT NULL,
    accepted_at timestamptz
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
