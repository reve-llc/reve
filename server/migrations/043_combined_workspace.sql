CREATE TABLE workspace_favorites (
    login_id uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    sections text[] NOT NULL CHECK (cardinality(sections) <= 3)
);

-- Operator CLI only. A revocation is a new event, never a deletion.
CREATE TABLE review_policy_events (
    revision bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    property_id uuid NOT NULL REFERENCES properties,
    operation text NOT NULL CHECK (operation IN ('inspection','approval','reimbursement')),
    allowed boolean NOT NULL,
    operator_name text NOT NULL DEFAULT session_user,
    reason text NOT NULL CHECK (btrim(reason) <> ''),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX review_policy_lookup ON review_policy_events(property_id,operation,revision DESC);

CREATE FUNCTION independent_review(home uuid, kind text, actor uuid, subject uuid)
RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT subject IS NULL OR EXISTS (
        SELECT FROM users a, users b WHERE a.id=actor AND b.id=subject
        AND (coalesce(a.login_id,a.id) <> coalesce(b.login_id,b.id)
          OR coalesce((SELECT allowed FROM review_policy_events
                       WHERE property_id=home AND operation=kind ORDER BY revision DESC LIMIT 1),false))
    )
$$;

-- Existing registrations continue delivering to the original session actor.
ALTER TABLE android_push_devices ADD COLUMN recipient_id uuid REFERENCES users ON DELETE CASCADE;
