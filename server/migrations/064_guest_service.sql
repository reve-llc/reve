-- An unlisting leaves the service history attached to the original assignment.
-- Reassigning a listing must never transfer that history to a replacement.
ALTER TABLE guest_reviews ADD COLUMN host_mapping uuid REFERENCES booking_mappings;
ALTER TABLE guest_cases ADD COLUMN host_mapping uuid REFERENCES booking_mappings,
    ADD COLUMN stay_revision bigint;
CREATE INDEX mapped_reviews ON guest_reviews(host_mapping) WHERE host_mapping IS NOT NULL;
CREATE INDEX mapped_cases ON guest_cases(host_mapping) WHERE host_mapping IS NOT NULL;

-- A receipt number belongs to the provider account, not the entire workspace.
ALTER TABLE guest_review_receipts DROP CONSTRAINT guest_review_receipts_external_id_key;
CREATE TABLE guest_service_receipts (
    connection_id uuid NOT NULL REFERENCES booking_connections,
    receipt text NOT NULL CHECK (receipt<>''),
    operation_id uuid NOT NULL UNIQUE,
    PRIMARY KEY(connection_id,receipt)
);
CREATE TRIGGER immutable_service_receipt BEFORE UPDATE OR DELETE ON guest_service_receipts
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();

INSERT INTO booking_rules(connection_id,property_id,operation,method,mode,daily_limit)
    SELECT p.connection_id,p.property_id,'review.respond','native','manual',0
    FROM booking_policy p JOIN booking_connections c ON c.id=p.connection_id
    WHERE c.direct_quote_key IS NOT NULL ON CONFLICT DO NOTHING;
