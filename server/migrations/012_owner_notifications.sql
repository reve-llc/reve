CREATE TABLE owner_notification_preferences (
    property_id uuid NOT NULL,
    user_id uuid NOT NULL,
    income_enabled boolean NOT NULL,
    service_mode text NOT NULL CHECK (service_mode IN ('none', 'all', 'selected')),
    service_types text[] NOT NULL,
    PRIMARY KEY (property_id, user_id),
    FOREIGN KEY (property_id, user_id) REFERENCES property_members ON DELETE CASCADE,
    CHECK ((service_mode = 'selected') = (cardinality(service_types) > 0))
);

CREATE TABLE notifications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    recipient_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    property_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('income_received', 'service_completed')),
    record_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    FOREIGN KEY (property_id, recipient_id) REFERENCES property_members ON DELETE CASCADE,
    UNIQUE (recipient_id, kind, record_id)
);
CREATE INDEX notifications_by_recipient ON notifications (recipient_id, created_at DESC, id DESC);

CREATE TABLE android_push_devices (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_hash bytea NOT NULL UNIQUE REFERENCES sessions (token_hash) ON DELETE CASCADE,
    installation_id text NOT NULL UNIQUE,
    refreshed_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE notification_push_outbox (
    notification_id uuid NOT NULL REFERENCES notifications ON DELETE CASCADE,
    device_id uuid NOT NULL REFERENCES android_push_devices ON DELETE CASCADE,
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (notification_id, device_id)
);
CREATE INDEX notification_push_due ON notification_push_outbox (next_attempt_at);
