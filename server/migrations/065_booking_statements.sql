-- Link an approved statement line to the exact assignment and the revision
-- reviewed by the connecting Admin. A later move cannot rewrite its origin.
CREATE TABLE booking_statement_checks (
    line_id uuid PRIMARY KEY REFERENCES booking_financial_lines,
    mapping_id uuid NOT NULL REFERENCES booking_mappings,
    stay_revision bigint NOT NULL,
    authority text NOT NULL,
    evidence text NOT NULL,
    checked_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TRIGGER immutable_statement_check BEFORE UPDATE OR DELETE ON booking_statement_checks
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();

ALTER TABLE booking_financial_lines DROP CONSTRAINT booking_financial_lines_kind_check,
    ADD CONSTRAINT booking_financial_lines_kind_check CHECK (kind IN
    ('gross','direct','commission','invoice','tax','refund','cancellation','adjustment','recovery','fee'));
CREATE INDEX booking_lines_stay ON booking_financial_lines(stay_id,stage);
