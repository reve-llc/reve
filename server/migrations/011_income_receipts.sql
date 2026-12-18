CREATE TABLE income_receipts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    property_id uuid NOT NULL REFERENCES properties,
    UNIQUE (id, property_id)
);

CREATE INDEX income_receipts_by_property ON income_receipts (property_id);

CREATE TABLE income_receipt_revisions (
    receipt_id uuid NOT NULL REFERENCES income_receipts,
    version integer NOT NULL CHECK (version > 0),
    actor_id uuid NOT NULL REFERENCES users,
    operation_id uuid NOT NULL,
    amount numeric NOT NULL CHECK (amount > 0 AND amount < 100000000000000 AND scale(amount) <= 4),
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    received_date date NOT NULL,
    reference text NOT NULL CHECK (reference <> ''),
    reason text NOT NULL CHECK ((version = 1) = (reason = '')),
    recorded_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (receipt_id, version),
    UNIQUE (actor_id, operation_id)
);

-- Keep every reference claimed by this receipt, so replaying an imported
-- transaction cannot create another receipt after a reference correction.
CREATE TABLE income_receipt_references (
    property_id uuid NOT NULL,
    reference_key text NOT NULL CHECK (reference_key <> ''),
    receipt_id uuid NOT NULL,
    PRIMARY KEY (property_id, reference_key),
    FOREIGN KEY (receipt_id, property_id) REFERENCES income_receipts (id, property_id)
);
