package main

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/accounting"
	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/reconciliation"
)

type financeSettings struct {
	Parts        []reconciliation.Split `json:"parts"`
	Counterparty string                 `json:"counterparty"`
}

func (f *financeWork) saveRule() error {
	c := f.financeCommand
	if c.Property == "" || c.Account == "" {
		return invalidFinance
	}
	var settings any = c.Rule
	switch c.Workflow {
	case "booking":
		if c.Mode != "manual" && (c.Rule.Limit < 1 || c.Rule.Limit > agreement.Max || !bookingCurrency(c.Rule.Currency)) {
			return invalidFinance
		}
	case "payments":
		r := c.Rule
		if c.Mode != "manual" && (!validDay(r.Start) || !validDay(r.End) || r.Start > r.End || r.Supplier == "" || r.Category == "" || r.Beneficiary == "" || r.Limit <= 0 || r.Cumulative < r.Limit) {
			return invalidFinance
		}
	case "bank", "expenses", "markups", "statements", "accounting":
		for _, p := range c.Parts {
			if !f.member(p.Property, f.user.ID, "manager") || !f.member(p.Property, p.Owner, "owner") || p.Bill != "" {
				return invalidFinance
			}
		}
		settings = financeSettings{Parts: c.Parts, Counterparty: reconciliation.Normalize(c.Record.Counterparty)}
	default:
		return invalidFinance
	}
	return f.exec(`INSERT INTO finance_rules(id,manager,property_id,account,workflow,mode,settings,version)
 SELECT $1,$2,$3,$4,$5,$6,$7,coalesce(max(version),0)+1 FROM finance_rules WHERE manager=$2 AND property_id=$3 AND account=$4 AND workflow=$5`, c.Operation, f.user.ID, c.Property, c.Account, c.Workflow, c.Mode, settings)
}
func (f *financeWork) mode(property, workflow string) (string, string, error) {
	var mode, id string
	err := f.row(`SELECT mode,id FROM finance_rules WHERE property_id=$1 AND manager=$2 AND account=$3 AND workflow=$4 ORDER BY version DESC LIMIT 1`, property, f.user.ID, f.Account, workflow).Scan(&mode, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "manual", "", nil
	}
	return mode, id, err
}

// Only corroborated records can post unattended. A saved distribution alone
// cannot prove that an invoice was paid.
func (f *financeWork) match(id string, t integration.Transaction) error {
	if t.Kind == "booking" || t.Kind == "refund" {
		if found, err := f.autoPayout(id, t); found || err != nil {
			return err
		}
	}
	rows, err := f.Query(f.Context, `SELECT b.property_id::text,a.owner_id::text,b.category,b.invoice,b.id::text,b.payment_ref
 FROM finance_bills b JOIN finance_terms a ON a.id=b.agreement
 WHERE $9='expense' AND b.manager=$1 AND b.account=$2 AND b.payment_ref=$3 AND b.currency=$4 AND b.cost= -$5::bigint
 AND b.owner_approved AND b.state='settled' AND NOT b.simulated AND lower(b.supplier)=lower($6)
 UNION ALL
 SELECT i.property_id::text,u.id::text,CASE WHEN $9='income' THEN 'income' ELSE 'rent' END,i.id::text,'',r.reference FROM income_receipts i
 JOIN LATERAL (SELECT * FROM income_receipt_revisions WHERE receipt_id=i.id ORDER BY version DESC LIMIT 1) r ON true
 JOIN property_members m ON m.property_id=i.property_id JOIN users u ON u.id=m.user_id AND u.role='owner'
 WHERE r.currency=$4 AND r.amount*100=$5::bigint+$8::bigint AND r.received_date=$7 AND $9 IN ('income','booking')
 AND EXISTS(SELECT FROM property_members WHERE property_id=i.property_id AND user_id=$1)
 AND NOT EXISTS(SELECT FROM finance_receipt_matches WHERE receipt=i.id)
 UNION ALL
 SELECT s.property_id::text,d.decided_by::text,s.category,s.id::text,'',s.id::text FROM spending_requests s
 JOIN spending_decisions d ON d.request_id=s.id AND d.decision='approved'
 JOIN property_members m ON m.property_id=s.property_id AND m.user_id=$1
 LEFT JOIN worker_reimbursements w ON w.authorization_id=s.id
 WHERE upper(s.id::text)=$3 AND s.currency=$4 AND coalesce(w.amount,s.amount)*100= -$5::bigint
 AND ((NOT s.worker_purchase AND $9='expense') OR (s.worker_purchase AND $9='reimbursement'
 AND w.paid_at IS NOT NULL AND (w.paid_at AT TIME ZONE 'America/Santo_Domingo')::date=$7))
 AND NOT EXISTS(SELECT FROM finance_approvals WHERE request=s.id)`, f.user.ID, f.Account, t.Reference, t.Currency, t.Amount, t.Counterparty, t.Date, t.Deduction, t.Kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	var parts []reconciliation.Split
	for rows.Next() {
		p := reconciliation.Split{Percent: 10000}
		var ref string
		if err := rows.Scan(&p.Property, &p.Owner, &p.Category, &p.Evidence, &p.Bill, &ref); err != nil {
			return err
		}
		// Use the same Unicode whitespace and case normalization as bank intake.
		if reconciliation.Normalize(ref) == t.Reference {
			parts = append(parts, p)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	reason := "Allocation needed"
	rule := ""
	if len(parts) > 1 {
		reason = "Conflicting evidence"
	}
	if len(parts) == 1 && ((t.Kind == "income" || t.Kind == "booking") && t.Amount > 0 || (t.Kind == "expense" || t.Kind == "reimbursement") && t.Amount < 0) {
		workflow := "bank"
		if t.Amount < 0 && parts[0].Bill == "" {
			workflow = "expenses"
		}
		mode, r, err := f.mode(parts[0].Property, workflow)
		if err != nil {
			return err
		}
		rule = r
		reason = "Matched"
		if mode == "observe" {
			reason = "Observed match"
		}
		if mode == "automatic" {
			// Roll back partial allocations before routing a failed proposal to review.
			err = pgx.BeginFunc(f.Context, f.Tx, func(tx pgx.Tx) error { child := *f; child.Tx = tx; return child.post(id, parts, rule) })
			if err == nil {
				return nil
			}
			var problem financeProblem
			if !errors.As(err, &problem) && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			reason = "Check agreement or approval"
		}
	}
	if err := f.exec(`UPDATE finance_items SET review=$1 WHERE id=$2`, reason, id); err != nil {
		return err
	}
	return f.event(id, rule, reason)
}

func (f *financeWork) post(id string, parts []reconciliation.Split, rule string) error {
	var t integration.Transaction
	var history, posted bool
	if err := f.row(`SELECT account,reference,booked::text,currency,amount,deduction,kind,coalesce((SELECT historical FROM finance_sources WHERE id=source),false),posted FROM finance_visible_items WHERE manager=$1 AND id=$2 FOR UPDATE`, f.user.ID, id).Scan(&f.Account, &t.Reference, &t.Date, &t.Currency, &t.Amount, &t.Deduction, &t.Kind, &history, &posted); err != nil {
		return err
	}
	if err := f.checkPeriod(t.Date, t.Currency); err != nil {
		return err
	}
	if posted != (f.Action == "correct") {
		return invalidFinance
	}
	if posted {
		if err := f.reversePosting(id); err != nil {
			return err
		}
	}
	splits, err := reconciliation.Allocate(t.Amount, parts)
	if err != nil {
		return financeProblem(err.Error())
	}
	if t.Deduction != 0 && len(parts) != 1 {
		return financeProblem("Allocate each booking separately.")
	}
	if !history && t.Kind == "expense" {
		if err := f.matchExternalBills(id, t, splits, rule == ""); err != nil {
			return err
		}
	}
	sync := true
	charges := postingCharges{agreements: map[string]agreementCharge{}, requests: map[string]int64{}}
	for _, p := range splits {
		p.Evidence = strings.TrimSpace(p.Evidence)
		var invalidIssue bool
		if err := f.row(`SELECT EXISTS(SELECT FROM stock_permissions a LEFT JOIN stock_issues i ON i.spending=a.spending
 WHERE (upper(a.spending::text)=upper($1) OR i.finance_item=$2) AND (i.finance_item IS DISTINCT FROM $2 OR upper(a.spending::text)<>upper($1) OR $3<>1))
 OR EXISTS(SELECT FROM stock_purchases p WHERE upper(p.operation::text)=upper($1))`, p.Evidence, id, len(splits)).Scan(&invalidIssue); err != nil {
			return err
		}
		if invalidIssue {
			return financeProblem("Reconcile this stock issue once, against its original spending request.")
		}
		if p.Category == "" || p.Evidence == "" {
			return financeProblem("Add a category and supporting evidence.")
		}
		version, terms, err := f.terms(p.Property, p.Owner, t.Currency, t.Date)
		if err != nil {
			return err
		}
		bank := p.Amount
		if t.Amount < 0 {
			bank = -bank
		}
		v, err := accounting.Calculate(t.Kind, p.Category, bank, t.Deduction, terms)
		if err != nil {
			return financeProblem(err.Error())
		}
		if t.Kind == "income" || t.Kind == "booking" {
			if err := f.claimReceipt(p.Evidence, p.Property, id, t.Currency, p.Amount+t.Deduction); err != nil {
				return err
			}
		}
		if p.Bill != "" {
			if history || t.Kind != "expense" {
				return invalidFinance
			}
			// A grouped settlement may have no external reference. Only
			// reapply that invoice when this correction just reversed it.
			if err := f.exec(`UPDATE finance_bills SET state='reconciled'
 WHERE id=$1 AND manager=$2 AND account=$3 AND currency=$4 AND cost=$5 AND charge=$6
 AND agreement=$7 AND category=$8 AND owner_approved AND state='settled' AND NOT simulated
 AND (payment_ref=$9 OR (payment_ref IS NULL AND EXISTS(
 SELECT FROM finance_journal WHERE operation=$10 AND item=$11 AND bill=$1 AND reversal_of IS NOT NULL)))`,
				p.Bill, f.user.ID, f.Account, t.Currency, p.Amount, -v.OwnerDelta, version, p.Category, t.Reference, f.Operation, id); err != nil {
				return err
			}
		} else if !history && (t.Kind == "expense" || t.Kind == "reimbursement") {
			if err := f.checkApproval(id, t, p, version, terms.Limit, -v.OwnerDelta, charges); err != nil {
				return err
			}
		}
		if err := f.exec(`INSERT INTO finance_journal(item,operation,property_id,owner_id,agreement,category,evidence,bill,bank,deduction,rate,fee,owner_delta)
 VALUES($1,$2,$3,$4,$5,$6,$7,nullif($8,'')::uuid,$9,$10,$11,$12,$13)`, id, f.Operation, p.Property, p.Owner, version, p.Category, p.Evidence, p.Bill, v.Bank, v.Deduction, v.Rate, v.Fee, v.OwnerDelta); err != nil {
			return err
		}
		if !history {
			mode, _, err := f.mode(p.Property, "accounting")
			if err != nil {
				return err
			}
			if mode != "automatic" {
				sync = false
			}
		}
	}
	if !posted {
		if err := f.exec(`UPDATE finance_items SET posted=true,review='Posted' WHERE id=$1`, id); err != nil {
			return err
		}
	}
	if sync && !history {
		return f.enqueueJournal(id, rule)
	}
	return f.event(id, rule, "Posted")
}

// Reverse the vouchers and rebuild the current evidence claims in the same
// transaction. A failed replacement rolls back both the reversal and releases.
func (f *financeWork) reversePosting(id string) error {
	var booking bool
	if err := f.row("SELECT EXISTS(SELECT FROM booking_receipts WHERE item_id=$1)", id).Scan(&booking); err != nil {
		return err
	}
	if booking {
		return financeProblem("Correct each matched allocation in Booking accounting.")
	}
	if f.Note == "" {
		return financeProblem("Explain the correction.")
	}
	if err := f.exec(`INSERT INTO finance_journal(item,operation,property_id,owner_id,agreement,category,evidence,bill,bank,deduction,rate,fee,owner_delta,reversal_of)
 SELECT item,$1,property_id,owner_id,agreement,category,evidence,bill,-bank,-deduction,rate,-fee,-owner_delta,id FROM finance_journal j
 WHERE item=$2 AND reversal_of IS NULL AND NOT EXISTS(SELECT FROM finance_journal r WHERE r.reversal_of=j.id)`, f.Operation, id); err != nil {
		return err
	}

	if _, err := f.Exec(f.Context, "DELETE FROM finance_receipt_matches WHERE item=$1", id); err != nil {
		return err
	}
	if _, err := f.Exec(f.Context, "DELETE FROM finance_approvals WHERE item=$1", id); err != nil {
		return err
	}
	// An external payment remains paid. Reopen it for matching only when
	// this correction reverses the entire invoice, never one of several debits.
	var partial bool
	if err := f.row(`WITH reopened AS (
 UPDATE finance_bills b SET state='settled' FROM finance_journal j
 WHERE j.operation=$1 AND j.item=$2 AND j.reversal_of IS NOT NULL AND b.id=j.bill
 RETURNING b.cost,j.bank)
 SELECT EXISTS(SELECT FROM reopened WHERE cost<>bank)`, f.Operation, id).Scan(&partial); err != nil {
		return err
	}
	if partial {
		return financeProblem("An invoice spans several debits. It cannot be reversed one debit at a time.")
	}
	return f.event(id, "", f.Note)
}

// Saved distributions and corrections can omit the bill IDs. Restore a link
// only from an explicit invoice reference on the matching property. The normal
// posting checks still verify the owner, terms, category and charge.
func (f *financeWork) matchExternalBills(id string, t integration.Transaction, splits []reconciliation.Split, manual bool) error {
	rows, err := f.Query(f.Context, `SELECT b.id,b.property_id,b.invoice,b.payment_ref IS NOT NULL
 FROM finance_bills b WHERE b.manager=$1 AND b.account=$2 AND b.currency=$3 AND b.state='settled' AND NOT b.simulated
 AND (b.payment_ref=$4 OR (b.payment_ref IS NULL AND EXISTS(
 SELECT FROM finance_journal j WHERE j.operation=$5 AND j.item=$6 AND j.bill=b.id AND j.reversal_of IS NOT NULL)))`,
		f.user.ID, f.Account, t.Currency, t.Reference, f.Operation, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var bill, property, invoice string
		var recorded, matched bool
		if err := rows.Scan(&bill, &property, &invoice, &recorded); err != nil {
			return err
		}
		for i, p := range splits {
			if manual && p.Bill == "" && strings.EqualFold(p.Property, property) && reconciliation.Normalize(p.Evidence) == invoice {
				splits[i].Bill = bill
			}
			if strings.EqualFold(splits[i].Bill, bill) {
				matched = true
				break
			}
		}
		if recorded && !matched {
			return financeProblem("Match the externally paid invoice to this debit using its invoice reference.")
		}
	}
	return rows.Err()
}

type postingCharges struct {
	agreements map[string]agreementCharge
	requests   map[string]int64
}

type agreementCharge struct {
	total      int64
	unapproved bool
}

func (f *financeWork) checkApproval(id string, t integration.Transaction, p reconciliation.Split, version string, limit, charge int64, charges postingCharges) error {
	var request bool
	if validID(p.Evidence) {
		if err := f.row("SELECT EXISTS(SELECT FROM spending_requests WHERE id=$1)", p.Evidence).Scan(&request); err != nil {
			return err
		}
	}
	// Apply the limit to the whole agreement, but never count one approved
	// purchase against another request's authorization.
	sum := charges.agreements[version]
	sum.total += charge
	sum.unapproved = sum.unapproved || !request
	charges.agreements[version] = sum
	if sum.total > limit && sum.unapproved {
		return financeProblem("Owner approval for the full charge is required.")
	}
	if !request {
		return nil
	}
	key := strings.ToLower(p.Evidence)
	charges.requests[key] += charge
	return f.exec(`INSERT INTO finance_approvals(request,item) SELECT s.id,$1 FROM spending_requests s JOIN spending_decisions d ON d.request_id=s.id
 WHERE s.id=$2 AND s.property_id=$3 AND s.currency=$4 AND coalesce(s.owner_charge,s.amount)*100 >= $5 AND (s.charge_terms IS NULL OR s.charge_terms=$8) AND d.decision='approved' AND d.decided_by=$6 AND s.category=$7
 AND ((NOT s.worker_purchase AND $10='expense') OR (s.worker_purchase AND $10='reimbursement' AND EXISTS (
 SELECT FROM worker_reimbursements w WHERE w.authorization_id=s.id AND w.amount*100=$9
 AND (w.paid_at AT TIME ZONE 'America/Santo_Domingo')::date=$11)))
 ON CONFLICT(request) DO UPDATE SET item=excluded.item WHERE finance_approvals.item=excluded.item AND $10='expense'`,
		id, p.Evidence, p.Property, t.Currency, charges.requests[key], p.Owner, p.Category, version, p.Amount, t.Kind, t.Date)
}

func (f *financeWork) enqueueJournal(id, rule string) error {
	if err := f.exec(`WITH intent AS (
 INSERT INTO finance_operations(id,actor,action,fingerprint) SELECT gen_random_uuid(),$1,'sync',fingerprint FROM finance_operations WHERE id=$2 RETURNING id)
 INSERT INTO finance_outbox(operation,kind,journal_item,journal_operation) SELECT id,'accounting',$3,$2 FROM intent`, f.user.ID, f.Operation, id); err != nil {
		return err
	}
	return f.event(id, rule, "Posted and queued")
}
