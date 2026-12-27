-- A route needs both the operator's offer and a matching Admin decision.
-- Never persist credentials.
CREATE TABLE beds_consents (
    mapping_id uuid PRIMARY KEY REFERENCES booking_mappings,
    connection_id uuid NOT NULL REFERENCES booking_connections,
    property_id uuid NOT NULL REFERENCES properties,
    admin_id uuid NOT NULL REFERENCES users,
    version bigint NOT NULL CHECK (version>0),
    enabled boolean NOT NULL,
    digest bytea NOT NULL,
    operations text[] NOT NULL,
    offer jsonb NOT NULL,
    reason text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (NOT enabled OR cardinality(operations)>0)
);
CREATE INDEX beds_active_connection ON beds_consents(connection_id) WHERE enabled;
CREATE TABLE beds_decisions (
    mapping_id uuid NOT NULL REFERENCES beds_consents,
    version bigint NOT NULL,
    actor uuid REFERENCES users,
    operation_id uuid UNIQUE,
    enabled boolean NOT NULL,
    digest bytea NOT NULL,
    operations text[] NOT NULL,
    offer jsonb NOT NULL,
    reason text NOT NULL,
    decided_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(mapping_id,version)
);
CREATE TRIGGER immutable_beds_decisions BEFORE UPDATE OR DELETE ON beds_decisions
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();
