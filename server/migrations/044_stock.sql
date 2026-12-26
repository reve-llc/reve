-- A company is anchored at its first property. Joining another property
-- requires administration of every property in the group.
CREATE TABLE stock_groups (
    id uuid PRIMARY KEY REFERENCES properties,
    zone text NOT NULL,
    revision bigint NOT NULL DEFAULT 0
);
CREATE TABLE stock_sites (
    property uuid PRIMARY KEY REFERENCES properties,
    company uuid NOT NULL REFERENCES stock_groups,
    enabled boolean NOT NULL DEFAULT false
);
CREATE TABLE stock_movements (
    operation uuid PRIMARY KEY,
    company uuid NOT NULL REFERENCES stock_groups,
    actor uuid NOT NULL REFERENCES users,
    revision bigint NOT NULL,
    action text NOT NULL,
    subject text NOT NULL,
    details jsonb NOT NULL,
    fingerprint bytea NOT NULL,
    recorded timestamptz NOT NULL DEFAULT now(),
    UNIQUE(company,revision)
);
CREATE TABLE stock_catalog (
    id uuid PRIMARY KEY,
    company uuid NOT NULL REFERENCES stock_groups,
    name text NOT NULL, unit text NOT NULL, category text NOT NULL,
    instructions text NOT NULL, photo uuid REFERENCES media,
    combined boolean NOT NULL,
    UNIQUE(company,name)
);
CREATE TABLE storerooms (
    id uuid PRIMARY KEY,
    company uuid NOT NULL REFERENCES stock_groups,
    name text NOT NULL,
    properties uuid[] NOT NULL, staff uuid[] NOT NULL,
    UNIQUE(company,name)
);
CREATE TABLE stock_bins (
    id uuid PRIMARY KEY, room uuid NOT NULL REFERENCES storerooms,
    item uuid NOT NULL REFERENCES stock_catalog,
    minimum integer NOT NULL, refill integer NOT NULL,
    automatic boolean NOT NULL, currency text NOT NULL, purchase_limit bigint NOT NULL,
    UNIQUE(room,item)
);
CREATE TABLE stock_targets (
    id uuid PRIMARY KEY, property uuid NOT NULL REFERENCES stock_sites,
    item uuid NOT NULL REFERENCES stock_catalog, location text NOT NULL,
    expected integer NOT NULL CHECK(expected>=0), found integer NOT NULL CHECK(found>=0),
    deadline text NOT NULL, due timestamptz, hold boolean NOT NULL,
    exception uuid REFERENCES stock_movements,
    UNIQUE(property,item,location)
);
CREATE TABLE stock_counts (
    operation uuid REFERENCES stock_movements,
    target uuid REFERENCES stock_targets, job uuid REFERENCES jobs,
    attempt integer, found integer NOT NULL, PRIMARY KEY(operation,target)
);
CREATE TABLE stock_lots (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    bin uuid NOT NULL REFERENCES stock_bins, available integer NOT NULL CHECK(available>=0),
    purchased uuid REFERENCES stock_movements, acquired timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE fulfillment_tasks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    bin uuid NOT NULL REFERENCES stock_bins, target uuid REFERENCES stock_targets,
    lot uuid REFERENCES stock_lots, quantity integer NOT NULL CHECK(quantity>=0),
    stage text NOT NULL CHECK(stage IN ('buy','reserved','collected','in transit','delivered','installed','returned','cancelled','lost')),
    assignee uuid REFERENCES users, started boolean NOT NULL DEFAULT false,
    authorized bigint NOT NULL DEFAULT 0, spending uuid UNIQUE REFERENCES spending_requests,
    created timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX open_fulfillment ON fulfillment_tasks(target,stage);
CREATE TABLE stock_claim_links (
    claim uuid PRIMARY KEY REFERENCES worker_claims,
    target uuid NOT NULL REFERENCES stock_targets, operation uuid UNIQUE REFERENCES stock_movements
);
CREATE TABLE company_cards (
    id uuid PRIMARY KEY, company uuid NOT NULL REFERENCES stock_groups,
    person uuid NOT NULL REFERENCES users, reference text NOT NULL, last_four text NOT NULL,
    active boolean NOT NULL DEFAULT true, UNIQUE(company,reference)
);
CREATE TABLE cash_accounts (
    id uuid PRIMARY KEY, company uuid NOT NULL REFERENCES stock_groups,
    person uuid NOT NULL REFERENCES users, currency text NOT NULL, UNIQUE(company,person,currency)
);
CREATE TABLE cash_rules (
    id uuid PRIMARY KEY, company uuid NOT NULL REFERENCES stock_groups,
    currency text NOT NULL, minimum bigint NOT NULL, maximum bigint NOT NULL,
    explain boolean NOT NULL, review boolean NOT NULL, restriction text NOT NULL,
    UNIQUE(company,currency,minimum)
);
CREATE TABLE cash_declarations (
    id uuid PRIMARY KEY REFERENCES stock_movements, account uuid NOT NULL REFERENCES cash_accounts,
    business_day date NOT NULL, expected bigint NOT NULL, reported bigint NOT NULL,
    restriction text NOT NULL, pending boolean NOT NULL, UNIQUE(account,business_day)
);
CREATE TABLE cash_reviews (
    operation uuid PRIMARY KEY REFERENCES stock_movements, declaration uuid UNIQUE REFERENCES cash_declarations,
    accepted boolean NOT NULL
);
CREATE TABLE cash_ledger (
    operation uuid REFERENCES stock_movements, account uuid REFERENCES cash_accounts,
    amount bigint NOT NULL, PRIMARY KEY(operation,account)
);
CREATE TABLE stock_purchases (
    operation uuid PRIMARY KEY REFERENCES stock_movements,
    bin uuid NOT NULL REFERENCES stock_bins, vendor text NOT NULL, receipt uuid UNIQUE NOT NULL REFERENCES media,
    quantity integer NOT NULL, unit_cost bigint NOT NULL, currency text NOT NULL,
    card uuid REFERENCES company_cards, cash uuid REFERENCES cash_accounts,
    CHECK((card IS NULL) <> (cash IS NULL))
);
CREATE TABLE stock_issues (
    operation uuid PRIMARY KEY REFERENCES stock_movements,
    purchase uuid NOT NULL REFERENCES stock_purchases,
    spending uuid UNIQUE NOT NULL REFERENCES spending_requests,
    quantity integer NOT NULL, finance_item uuid UNIQUE NOT NULL REFERENCES finance_items
);
CREATE FUNCTION reject_stock_edit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'Append a correction instead of changing history';
END $$;
DO $$
DECLARE relation_name text;
BEGIN
    FOREACH relation_name IN ARRAY ARRAY['stock_movements','stock_counts','cash_declarations','cash_reviews','cash_ledger','stock_purchases','stock_issues'] LOOP
        EXECUTE format('CREATE TRIGGER immutable BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION reject_stock_edit()',relation_name);
    END LOOP;
END $$;
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check,
    ADD CHECK(kind IN ('income_received','service_completed','chat_message','schedule_changed','stock_assigned','stock_handoff','stock_due','stock_overdue'));

-- Re-evaluate the linked stay on every read, including after a change or cancellation.
CREATE VIEW stock_schedule AS
SELECT t.*, CASE WHEN t.deadline='urgent' AND t.due IS NULL THEN
    (SELECT min(arrival) FROM (
        SELECT coalesce(plan.due_at,plan.guest_arrival_at,plan.scheduled_at) arrival
        FROM jobs j JOIN job_plans plan ON plan.job_id=j.id
        LEFT JOIN reservation_jobs r ON r.job_id=j.id
        LEFT JOIN booking_sync_stays s ON s.id=r.stay_id
        LEFT JOIN job_work w ON w.job_id=j.id
        WHERE j.property_id=t.property AND plan.checkin_mode IS NOT NULL AND j.withdrawn_at IS NULL
        AND r.job_id IS NULL AND coalesce(w.state,'') NOT IN ('completed','exception')
        UNION ALL
        SELECT (s.arrival+coalesce((plan.scheduled_at AT TIME ZONE g.zone)::time,time '15:00')) AT TIME ZONE g.zone
        FROM booking_sync_stays s JOIN booking_units u ON u.id=s.unit_id
        LEFT JOIN reservation_jobs r ON r.stay_id=s.id AND r.service='guest_checkin'
        LEFT JOIN job_plans plan ON plan.job_id=r.job_id
        WHERE u.property_id=t.property AND s.kind='reservation.read' AND s.state IN ('confirmed','active') AND s.arrival >= (now() AT TIME ZONE g.zone)::date
    ) arrivals) ELSE t.due END AS effective_due
FROM stock_targets t JOIN stock_sites site ON site.property=t.property JOIN stock_groups g ON g.id=site.company;
CREATE VIEW pending_cash AS SELECT d.*,a.person,a.company,a.currency
FROM cash_declarations d JOIN cash_accounts a ON a.id=d.account
WHERE d.pending AND NOT EXISTS(SELECT FROM cash_reviews r WHERE r.declaration=d.id);
CREATE FUNCTION guard_stock_claim() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS(SELECT FROM stock_claim_links l JOIN stock_targets t ON t.id=l.target WHERE l.claim=OLD.id AND t.found<t.expected) THEN
        RAISE EXCEPTION 'Claim is being fulfilled from stock' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER stock_claim_guard BEFORE UPDATE ON worker_claims FOR EACH ROW EXECUTE FUNCTION guard_stock_claim();
-- Only the storage issue can consume this permission in Finance, even
-- when a request is subsequently withdrawn or replaced.
CREATE TABLE stock_permissions (
    spending uuid PRIMARY KEY REFERENCES spending_requests,
    task uuid NOT NULL REFERENCES fulfillment_tasks
);
CREATE VIEW stock_alerts AS
SELECT w.id, t.property, w.assignee,
 CASE WHEN t.effective_due<=now() THEN 'stock_overdue' ELSE 'stock_due' END kind
FROM fulfillment_tasks w JOIN stock_schedule t ON t.id=w.target
WHERE w.stage IN ('buy','reserved','collected','in transit','delivered')
AND t.effective_due<=now()+interval '24 hours';

-- Record derived movements (including automatic reservations and releases)
-- against the same operation and actor as the observation that caused them.
CREATE TABLE stock_changes (
    sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    operation uuid NOT NULL REFERENCES stock_movements,
    entity text NOT NULL, record_id uuid NOT NULL,
    previous jsonb, current_value jsonb NOT NULL
);
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE ON stock_changes
    FOR EACH ROW EXECUTE FUNCTION reject_stock_edit();
CREATE FUNCTION record_stock_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD IS DISTINCT FROM NEW THEN
        INSERT INTO stock_changes(operation,entity,record_id,previous,current_value)
        VALUES(current_setting('reve.stock_operation')::uuid,TG_TABLE_NAME,NEW.id,to_jsonb(OLD),to_jsonb(NEW));
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER lot_change AFTER INSERT OR UPDATE ON stock_lots FOR EACH ROW EXECUTE FUNCTION record_stock_change();
CREATE TRIGGER task_change AFTER INSERT OR UPDATE ON fulfillment_tasks FOR EACH ROW EXECUTE FUNCTION record_stock_change();
CREATE TRIGGER target_change AFTER INSERT OR UPDATE ON stock_targets FOR EACH ROW EXECUTE FUNCTION record_stock_change();

CREATE TABLE stock_matches (
    purchase uuid PRIMARY KEY REFERENCES stock_purchases,
    operation uuid UNIQUE NOT NULL REFERENCES stock_movements,
    company uuid NOT NULL REFERENCES stock_groups,
    reference text NOT NULL, UNIQUE(company,reference)
);
CREATE TRIGGER immutable BEFORE UPDATE OR DELETE ON stock_matches
    FOR EACH ROW EXECUTE FUNCTION reject_stock_edit();

-- A former staff member must not be blocked from work for a different
-- company by a declaration they no longer have permission to submit.
CREATE VIEW active_cash AS
SELECT a.* FROM cash_accounts a WHERE EXISTS (
    SELECT FROM stock_sites s JOIN property_members m ON m.property_id=s.property
    JOIN users u ON u.id=m.user_id WHERE s.company=a.company
    AND u.role IN ('worker','manager') AND coalesce(u.login_id,u.id)=a.person
);

CREATE FUNCTION independent_stock_approval(request uuid,home uuid,reviewer uuid)
RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT NOT EXISTS (
        SELECT FROM stock_permissions p JOIN fulfillment_tasks task ON task.id=p.task
        JOIN stock_lots lot ON lot.id=task.lot JOIN stock_movements purchase ON purchase.operation=lot.purchased
        WHERE p.spending=request AND NOT independent_review(home,'approval',reviewer,purchase.actor)
    )
$$;
