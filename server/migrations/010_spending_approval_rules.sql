CREATE TABLE spending_approval_rules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    property_id uuid NOT NULL REFERENCES properties,
    currency text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    category text NOT NULL DEFAULT '' CHECK (octet_length(category) <= 80),
    category_key text GENERATED ALWAYS AS (lower(category)) STORED,
    amount_limit numeric NOT NULL CHECK (amount_limit > 0 AND amount_limit < 100000000000000 AND scale(amount_limit) <= 4),
    configured_by uuid NOT NULL REFERENCES users,
    UNIQUE (property_id, currency, category_key)
);

-- Keep the selected rule's identity and terms after the live rule is changed or removed.
ALTER TABLE spending_requests
    ADD COLUMN approval_rule_id uuid,
    ADD COLUMN approval_rule_category text,
    ADD COLUMN approval_rule_limit numeric,
    ADD COLUMN approval_rule_owner uuid REFERENCES users,
    ADD CHECK (num_nonnulls(approval_rule_id, approval_rule_category, approval_rule_limit, approval_rule_owner) IN (0, 4));

ALTER TABLE spending_decisions
    ALTER COLUMN operation_id DROP NOT NULL,
    ADD CHECK (operation_id IS NOT NULL OR decision = 'approved');
