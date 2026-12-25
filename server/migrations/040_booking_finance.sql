-- Financial stages have their own evidence and dates. All source amounts
-- are signed minor units. Only earned components can enter a payout.
CREATE TABLE booking_financial_lines (
    id uuid PRIMARY KEY REFERENCES finance_operations,
    stay_id uuid NOT NULL REFERENCES booking_sync_stays,
    connection_id uuid NOT NULL REFERENCES booking_connections,
    property_id uuid NOT NULL REFERENCES properties,
    stage text NOT NULL CHECK (stage IN ('projected','confirmed','earned')),
    kind text NOT NULL CHECK (kind IN ('gross','direct','commission','invoice','tax','refund','cancellation','adjustment','recovery')),
    day date NOT NULL,
    currency text NOT NULL CHECK (currency IN ('USD','DOP')),
    amount bigint NOT NULL CHECK (amount<>0),
    reference text NOT NULL,
    case_match uuid UNIQUE REFERENCES guest_case_matches,
    UNIQUE (connection_id,stage,reference)
);
CREATE TABLE booking_financial_shares (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    line_id uuid NOT NULL REFERENCES booking_financial_lines,
    owner_id uuid NOT NULL REFERENCES users,
    amount bigint NOT NULL CHECK (amount<>0),
    UNIQUE (line_id,owner_id)
);
CREATE TABLE booking_payouts (
    id uuid PRIMARY KEY REFERENCES finance_operations,
    manager uuid NOT NULL REFERENCES users,
    account text NOT NULL,
    reference text NOT NULL,
    day date NOT NULL,
    currency text NOT NULL CHECK (currency IN ('USD','DOP')),
    amount bigint NOT NULL CHECK (amount<>0),
    UNIQUE (manager,account,currency,reference)
);
-- A proposal reserves a portion of an earned share but proves no transfer.
CREATE TABLE booking_payout_parts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    payout_id uuid NOT NULL REFERENCES booking_payouts,
    share_id uuid NOT NULL REFERENCES booking_financial_shares,
    amount bigint NOT NULL CHECK (amount<>0),
    position integer NOT NULL,
    UNIQUE (payout_id,share_id),
    UNIQUE (payout_id,position)
);
CREATE INDEX booking_parts_share ON booking_payout_parts(share_id);
CREATE TABLE booking_payout_withdrawals (
    payout_id uuid PRIMARY KEY REFERENCES booking_payouts,
    operation uuid UNIQUE NOT NULL REFERENCES finance_operations
);
CREATE TABLE booking_payout_confirmations (
    payout_id uuid PRIMARY KEY REFERENCES booking_payouts,
    operation uuid UNIQUE NOT NULL REFERENCES finance_operations,
    conversion jsonb
);
CREATE TABLE booking_converted_parts (
    part_id uuid PRIMARY KEY REFERENCES booking_payout_parts,
    amount bigint NOT NULL CHECK (amount<>0)
);
CREATE TABLE booking_receipts (
    item_id uuid PRIMARY KEY REFERENCES finance_items,
    payout_id uuid NOT NULL REFERENCES booking_payout_confirmations,
    operation uuid NOT NULL REFERENCES finance_operations,
    automatic boolean NOT NULL
);
CREATE INDEX booking_receipts_payout ON booking_receipts(payout_id);
CREATE TABLE booking_journal_links (
    journal_id uuid PRIMARY KEY REFERENCES finance_journal,
    part_id uuid NOT NULL REFERENCES booking_payout_parts
);
CREATE INDEX booking_journal_part ON booking_journal_links(part_id);
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['booking_financial_lines','booking_financial_shares','booking_payouts','booking_payout_parts',
        'booking_payout_withdrawals','booking_payout_confirmations','booking_converted_parts','booking_receipts','booking_journal_links']
    LOOP
        EXECUTE format('CREATE TRIGGER immutable_booking_record BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION protect_finance_history()', t);
    END LOOP;
END $$;

CREATE VIEW booking_money AS
WITH components AS (
    SELECT s.id,s.owner_id,s.amount,l.property_id,l.stay_id,l.stage,l.kind,l.day,l.currency,l.reference,
        m.case_id,l.connection_id
    FROM booking_financial_shares s JOIN booking_financial_lines l ON l.id=s.line_id
    LEFT JOIN guest_case_matches m ON m.id=l.case_match
)
SELECT c.id,c.property_id,c.stay_id,c.owner_id,c.stage,c.kind,c.day AS date,c.currency,c.amount,
    0::bigint AS fee,0::bigint AS owner_delta,
    CASE WHEN c.stage='earned' THEN c.amount-coalesce((SELECT sum(amount)::bigint FROM booking_payout_parts a WHERE share_id=c.id AND NOT EXISTS(SELECT FROM booking_payout_withdrawals WHERE payout_id=a.payout_id)),0) ELSE 0 END AS outstanding,
    c.case_id,NULL::uuid AS payout_id,NULL::uuid AS item_id,NULL::uuid AS journal_id,
    NULL::uuid AS agreement_id,NULL::uuid AS reversal_of,c.reference,c.connection_id
FROM components c
UNION ALL
SELECT a.id,c.property_id,c.stay_id,c.owner_id,CASE WHEN x.amount IS NULL THEN 'proposed' ELSE 'payout' END,c.kind,p.day,
    CASE WHEN x.amount IS NULL THEN c.currency ELSE p.currency END,coalesce(x.amount,a.amount),0,0,
    coalesce(x.amount-(SELECT coalesce(sum(j.bank),0)::bigint FROM booking_journal_links k JOIN finance_journal j ON j.id=k.journal_id WHERE k.part_id=a.id),a.amount),
    c.case_id,p.id,NULL,NULL,NULL,NULL,p.reference,c.connection_id
FROM booking_payout_parts a JOIN components c ON c.id=a.share_id JOIN booking_payouts p ON p.id=a.payout_id
LEFT JOIN booking_converted_parts x ON x.part_id=a.id
WHERE NOT EXISTS(SELECT FROM booking_payout_withdrawals WHERE payout_id=a.payout_id)
UNION ALL
SELECT j.id,j.property_id,c.stay_id,j.owner_id,'received',c.kind,i.booked,i.currency,j.bank,j.fee,j.owner_delta,
    0,c.case_id,a.payout_id,j.item,j.id,j.agreement,j.reversal_of,i.reference,c.connection_id
FROM booking_journal_links k JOIN finance_journal j ON j.id=k.journal_id JOIN finance_items i ON i.id=j.item
JOIN booking_payout_parts a ON a.id=k.part_id JOIN components c ON c.id=a.share_id;
