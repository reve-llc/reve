-- Financial dates are local business dates. All amounts are signed hundredths.
CREATE TABLE finance_operations (
    id uuid PRIMARY KEY,
    actor uuid NOT NULL REFERENCES users,
    action text NOT NULL,
    fingerprint bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE finance_terms (
    id uuid PRIMARY KEY REFERENCES finance_operations,
    property_id uuid NOT NULL REFERENCES properties,
    owner_id uuid NOT NULL REFERENCES users,
    currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),
    effective date NOT NULL,
    terms jsonb NOT NULL,
    confirmed_at timestamptz,
    UNIQUE(property_id,owner_id,currency,effective)
);
CREATE TABLE finance_sources (
    id uuid PRIMARY KEY REFERENCES finance_operations,
    manager uuid NOT NULL REFERENCES users,
    property_id uuid NOT NULL REFERENCES properties,
    account text NOT NULL,
    filename text NOT NULL,
    original bytea NOT NULL,
    preview jsonb NOT NULL,
    coverage_start date NOT NULL,
    coverage_end date NOT NULL CHECK (coverage_end >= coverage_start),
    approved_at timestamptz
);
CREATE TABLE finance_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    manager uuid NOT NULL REFERENCES users,
    operation uuid NOT NULL REFERENCES finance_operations,
    source uuid REFERENCES finance_sources,
    account text NOT NULL,
    reference text NOT NULL,
    counterparty text NOT NULL,
    booked date NOT NULL,
    currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),
    amount bigint NOT NULL CHECK(amount <> 0),
    deduction bigint NOT NULL DEFAULT 0 CHECK(deduction >= 0),
    kind text NOT NULL,
    review text NOT NULL DEFAULT 'Allocation needed',
    posted boolean NOT NULL DEFAULT false,
    UNIQUE(account,currency,reference)
);
CREATE INDEX finance_queue ON finance_items(manager,posted,booked);
CREATE TABLE finance_bills (
    id uuid PRIMARY KEY REFERENCES finance_operations,
    manager uuid NOT NULL REFERENCES users,
    property_id uuid NOT NULL REFERENCES properties,
    agreement uuid NOT NULL REFERENCES finance_terms,
    account text NOT NULL,
    supplier text NOT NULL,
    beneficiary text NOT NULL,
    category text NOT NULL,
    invoice text NOT NULL,
    currency text NOT NULL,
    cost bigint NOT NULL CHECK(cost > 0),
    charge bigint NOT NULL CHECK(charge >= cost),
    due date NOT NULL,
    state text NOT NULL,
    owner_approved boolean NOT NULL,
    authorization_id uuid REFERENCES finance_operations,
    payment_ref text,
    simulated boolean NOT NULL DEFAULT false,
    UNIQUE(property_id,supplier,invoice),
    UNIQUE(account,currency,payment_ref)
);
CREATE TABLE finance_rules (
    id uuid PRIMARY KEY REFERENCES finance_operations,
    manager uuid NOT NULL REFERENCES users,
    property_id uuid NOT NULL REFERENCES properties,
    account text NOT NULL,
    workflow text NOT NULL,
    version integer NOT NULL,
    mode text NOT NULL CHECK(mode IN ('manual','observe','assisted','automatic')),
    settings jsonb NOT NULL,
    UNIQUE(manager,property_id,account,workflow,version)
);
CREATE TABLE finance_journal (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item uuid NOT NULL REFERENCES finance_items,
    operation uuid NOT NULL REFERENCES finance_operations,
    property_id uuid NOT NULL REFERENCES properties,
    owner_id uuid NOT NULL REFERENCES users,
    agreement uuid REFERENCES finance_terms,
    category text NOT NULL,
    evidence text NOT NULL CHECK (evidence <> ''),
    bill uuid REFERENCES finance_bills,
    bank bigint NOT NULL,
    deduction bigint NOT NULL,
    rate integer NOT NULL CHECK(rate BETWEEN 0 AND 10000),
    fee bigint NOT NULL,
    owner_delta bigint NOT NULL,
    reversal_of uuid UNIQUE REFERENCES finance_journal,
    CHECK(bank - fee = owner_delta OR (owner_delta=0 AND fee=0 AND category IN ('transfer','card repayment')))
);
CREATE INDEX finance_statement ON finance_journal(property_id,owner_id);
CREATE INDEX finance_trace ON finance_journal(item);
-- Each allocation is an atomic, balanced voucher. A positive line is a debit.
CREATE VIEW finance_lines AS
SELECT j.id,j.operation,j.property_id,j.owner_id,i.booked,i.currency,x.account,x.amount
FROM finance_journal j JOIN finance_items i ON i.id=j.item
CROSS JOIN LATERAL (VALUES
    ('bank/'||i.account,j.bank),('management revenue',-j.fee),
    ('owner funds',-j.owner_delta),('transfer clearing',j.owner_delta+j.fee-j.bank),
    ('booking deductions',j.deduction),('booking clearing',-j.deduction)
) x(account,amount) WHERE x.amount<>0;

CREATE TABLE finance_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    operation uuid NOT NULL REFERENCES finance_operations,
    event uuid NOT NULL,
    rule uuid REFERENCES finance_rules,
    outcome text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE finance_outbox (
    operation uuid PRIMARY KEY REFERENCES finance_operations,
    kind text NOT NULL CHECK(kind IN ('payment','accounting')),
    available timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0,
    checkpoint text,
    completed timestamptz
);
CREATE FUNCTION protect_finance_history() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'Financial history is append only';
END $$;
CREATE TRIGGER immutable_journal BEFORE UPDATE OR DELETE ON finance_journal
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();
CREATE TRIGGER immutable_events BEFORE UPDATE OR DELETE ON finance_events
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();
CREATE TRIGGER immutable_terms BEFORE UPDATE OR DELETE ON finance_terms
    FOR EACH ROW WHEN (OLD.confirmed_at IS NOT NULL) EXECUTE FUNCTION protect_finance_history();
CREATE TRIGGER immutable_rules BEFORE UPDATE OR DELETE ON finance_rules
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();
CREATE TRIGGER immutable_statement BEFORE UPDATE OR DELETE ON finance_items
    FOR EACH ROW WHEN (OLD.posted) EXECUTE FUNCTION protect_finance_history();
CREATE TABLE finance_approvals (
    request uuid PRIMARY KEY REFERENCES spending_requests,
    item uuid NOT NULL REFERENCES finance_items
);
