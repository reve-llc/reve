-- Historical is immutable at registration. Only the live statement command
-- can create a current source. Import approval cannot change this choice.
ALTER TABLE finance_sources ADD COLUMN historical boolean NOT NULL DEFAULT true;
CREATE TRIGGER immutable_source BEFORE UPDATE OF historical,account,original,preview,property_id,manager,coverage_start,coverage_end ON finance_sources
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();

CREATE TABLE finance_closes (
    id uuid PRIMARY KEY REFERENCES finance_operations,
    manager uuid NOT NULL REFERENCES users,
    account text NOT NULL,
    currency text NOT NULL,
    through date NOT NULL,
    balance bigint NOT NULL,
    evidence text NOT NULL,
    published_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(manager,account,currency,through)
);
CREATE TRIGGER immutable_close BEFORE UPDATE OR DELETE ON finance_closes
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();
CREATE TABLE finance_statements (
    closing uuid REFERENCES finance_closes,
    property_id uuid REFERENCES properties,
    owner_id uuid REFERENCES users,
    opening bigint NOT NULL,
    movement bigint NOT NULL,
    fees bigint NOT NULL,
    entries uuid[] NOT NULL,
    PRIMARY KEY(closing,property_id,owner_id)
);
CREATE TRIGGER immutable_snapshot BEFORE UPDATE OR DELETE ON finance_statements
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();

CREATE TABLE finance_receipt_matches (
    receipt uuid PRIMARY KEY REFERENCES income_receipts,
    item uuid NOT NULL REFERENCES finance_items
);
-- A simulated submission may share its source operation with other live
-- statement rows. Each journal still has its own provider idempotency key.
ALTER TABLE finance_outbox ADD COLUMN journal_item uuid REFERENCES finance_items,
    ADD COLUMN journal_operation uuid REFERENCES finance_operations;

CREATE TABLE finance_mock_sync (
    manager uuid NOT NULL REFERENCES users,
    account text NOT NULL CHECK(account LIKE 'mock:%'),
    cursor_value text NOT NULL,
    PRIMARY KEY(manager,account)
);
CREATE TABLE finance_mock_records (
    manager uuid NOT NULL REFERENCES users,
    account text NOT NULL,
    reference text NOT NULL,
    record jsonb NOT NULL,
    PRIMARY KEY(manager,account,reference),
    FOREIGN KEY(manager,account) REFERENCES finance_mock_sync
);

-- Keep purchase authorization separate from the total the owner approves.
ALTER TABLE spending_requests
    ADD COLUMN charge_terms uuid REFERENCES finance_terms,
    ADD COLUMN owner_charge numeric CHECK(owner_charge >= amount);

CREATE TABLE finance_recurring (
    template uuid PRIMARY KEY REFERENCES finance_bills,
    next_due date NOT NULL,
    ends date NOT NULL,
    paused boolean NOT NULL DEFAULT false
);

-- Bank rows and rules may span properties. Keep the whole row private if
-- access to any contributing property is lost, including after corrections.
CREATE VIEW finance_visible_items AS
SELECT i.* FROM finance_items i
WHERE NOT EXISTS (
    SELECT FROM (
        SELECT s.property_id FROM finance_sources s WHERE s.id=i.source
        UNION ALL
        SELECT j.property_id FROM finance_journal j WHERE j.item=i.id
    ) scope
    WHERE NOT EXISTS (SELECT FROM property_members m
        WHERE m.user_id=i.manager AND m.property_id=scope.property_id)
);
CREATE INDEX finance_events_subject ON finance_events(event);
