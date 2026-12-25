-- Operator-maintained synthetic offer. Production prices and chargeable
-- transports are deliberately absent from the pilot.
CREATE TABLE booking_offer (
    method text PRIMARY KEY CHECK (method='channel_manager'),
    version text NOT NULL,
    currency text NOT NULL CHECK (currency IN ('USD','DOP')),
    amount bigint NOT NULL CHECK (amount BETWEEN 1 AND 999999999999),
    basis text NOT NULL
);
INSERT INTO booking_offer VALUES ('channel_manager','pilot-1','USD',1200,'per connection per month');

CREATE TABLE booking_policy (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    property_id uuid NOT NULL REFERENCES properties,
    revision bigint NOT NULL DEFAULT 0,
    simulator boolean NOT NULL DEFAULT false,
    accepted jsonb,
    PRIMARY KEY(connection_id, property_id)
);

CREATE TABLE booking_rules (
    connection_id uuid NOT NULL,
    property_id uuid NOT NULL,
    operation text NOT NULL,
    method text NOT NULL,
    mode text NOT NULL CHECK (mode IN ('manual','observation','assisted','automatic')),
    daily_limit int NOT NULL CHECK (daily_limit BETWEEN 0 AND 10000),
    PRIMARY KEY(connection_id, property_id, operation),
    FOREIGN KEY(connection_id, property_id) REFERENCES booking_policy
);

CREATE TABLE booking_policy_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    connection_id uuid NOT NULL REFERENCES booking_connections,
    property_id uuid REFERENCES properties,
    actor uuid NOT NULL REFERENCES users,
    action text NOT NULL,
    detail jsonb NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX booking_policy_recent ON booking_policy_history(connection_id, id DESC);

-- Capture changes from the account controls too. A grant or health change
-- can change an effective read route without changing the stored preference.
CREATE FUNCTION booking_method_history() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' OR OLD IS DISTINCT FROM NEW THEN
        INSERT INTO booking_policy_history(connection_id, actor, action, detail)
        SELECT id,manager_id,'access',jsonb_build_object('method',NEW.method,'health',NEW.health,
            'grants',NEW.grants,'revoked',NEW.revoked_at IS NOT NULL)
        FROM booking_connections WHERE id=NEW.connection_id;
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER booking_method_changes AFTER INSERT OR UPDATE ON booking_methods
    FOR EACH ROW EXECUTE FUNCTION booking_method_history();

-- One logical operation keeps its ID across decisions and status checks.
CREATE TABLE booking_proposals (
    id uuid PRIMARY KEY,
    connection_id uuid NOT NULL,
    property_id uuid NOT NULL,
    operation text NOT NULL,
    method text NOT NULL,
    mode text NOT NULL,
    revision bigint NOT NULL,
    workflow text NOT NULL,
    request jsonb NOT NULL,
    outcome text NOT NULL CHECK (outcome IN ('manual','observed','approval','escalated','declined','pending','confirmed')),
    reason text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    dispatched_at timestamptz,
    FOREIGN KEY(connection_id, property_id) REFERENCES booking_policy
);
CREATE INDEX booking_policy_activity ON booking_proposals(connection_id,property_id,operation,dispatched_at);
CREATE TABLE booking_mock_replies (
    operation_id uuid PRIMARY KEY REFERENCES booking_proposals,
    method text NOT NULL,
    terms jsonb,
    body text NOT NULL
);
