package main

import (
	"strings"

	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/payment"
	"github.com/reve-llc/reve/server/reconciliation"
)

const duplicateInvoice = financeProblem("This invoice reference already exists for this supplier and property.")

func (f *financeWork) payment() error {
	c := f.financeCommand
	switch c.Action {
	case "approve":
		if f.user.Role != "owner" {
			return invalidFinance
		}
		if err := f.exec(`UPDATE finance_bills b SET owner_approved=true,state=CASE WHEN payment_ref IS NULL THEN 'validated' ELSE 'settled' END FROM finance_terms a
 WHERE b.agreement=a.id AND a.owner_id=$1 AND b.property_id=$2 AND b.id=$3 AND b.state IN ('awaiting owner','settled') AND NOT b.owner_approved AND independent_review(b.property_id,'approval',$1,b.manager)`, f.user.ID, c.Property, c.ID); err != nil {
			return err
		}
		return f.event(c.ID, "", "Owner approved invoice")
	case "external":
		ref := reconciliation.Normalize(c.Note)
		if ref == "" || strings.HasPrefix(ref, "MOCK:") {
			return invalidFinance
		}
		// The dispatcher locks the outbox before the bill. Keep this order here.
		if _, err := f.Exec(f.Context, `UPDATE finance_outbox SET completed=now(),checkpoint='external' WHERE operation=$1 AND completed IS NULL AND attempts=0`, c.ID); err != nil {
			return err
		}
		if err := f.exec(`UPDATE finance_bills SET state='settled',payment_ref=$1,simulated=false
 WHERE id=$2 AND manager=$3 AND property_id=$4 AND state IN ('validated','awaiting owner','scheduled','needs review')
 AND NOT EXISTS(SELECT FROM finance_outbox WHERE operation=$2 AND attempts>0)`, ref, c.ID, f.user.ID, c.Property); err != nil {
			return err
		}
		return f.event(c.ID, "", "Recorded externally")
	case "authorize":
		if len(c.IDs) == 0 {
			c.IDs = []string{c.ID}
		}
		for _, id := range c.IDs {
			if err := f.schedule(id, c.Operation, ""); err != nil {
				return err
			}
		}
		return nil
	}
	r := c.Rule
	r.Supplier = payment.SupplierName(r.Supplier)
	r.Category = strings.TrimSpace(r.Category)
	r.Beneficiary = strings.TrimSpace(r.Beneficiary)
	t := c.Record
	if c.Account == "" || strings.TrimSpace(t.Reference) == "" || r.Supplier == "" || r.Beneficiary == "" || r.Category == "" || t.Amount <= 0 || t.Amount > agreement.Max {
		return invalidFinance
	}
	version, terms, err := f.terms(c.Property, c.Owner, t.Currency, t.Date)
	if err != nil {
		return err
	}
	charge := t.Amount + agreement.Fee(t.Amount, terms.Rate(r.Category, false))
	state := "validated"
	approved := charge <= terms.Limit
	if approved {
		if err := f.row("SELECT independent_review($1,'approval',$2,$3)", c.Property, c.Owner, f.user.ID).Scan(&approved); err != nil {
			return err
		}
	}
	if !approved {
		state = "awaiting owner"
	}
	tag, err := f.Exec(f.Context, `INSERT INTO finance_bills(id,manager,property_id,agreement,account,supplier,beneficiary,category,invoice,currency,cost,charge,due,state,owner_approved)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) ON CONFLICT(property_id,supplier,invoice) DO NOTHING`, c.Operation, f.user.ID, c.Property, version, c.Account, r.Supplier, r.Beneficiary, r.Category, reconciliation.Normalize(t.Reference), t.Currency, t.Amount, charge, t.Date, state, approved)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return duplicateInvoice
	}
	if c.End != "" {
		if !validDay(c.End) || c.End <= t.Date || !validDay(t.Date) || t.Date[8:] > "28" {
			return financeProblem("Use a monthly due day from 1 to 28 and a later end date.")
		}
		if err := f.exec("INSERT INTO finance_recurring(template,next_due,ends) VALUES($1,$2::date+interval '1 month',$3)", c.Operation, t.Date, c.End); err != nil {
			return err
		}
	}
	if !approved {
		return f.event(c.Operation, "", state)
	}
	mode, id, err := f.mode(c.Property, "payments")
	if err != nil {
		return err
	}
	if mode == "manual" {
		return f.event(c.Operation, "", "Admin authorization needed")
	}
	var rule payment.Rule
	var used int64
	if err := f.row(`SELECT settings FROM finance_rules WHERE id=$1 FOR UPDATE`, id).Scan(&rule); err != nil {
		return err
	}
	if err := f.row(`SELECT coalesce(sum(cost),0) FROM finance_bills WHERE authorization_id=$1`, id).Scan(&used); err != nil {
		return err
	}
	if !rule.Allows(r.Supplier, r.Beneficiary, r.Category, t.Currency, t.Date, t.Amount, used) {
		return f.event(c.Operation, id, "Check beneficiary, dates and limits")
	}
	if mode != "automatic" {
		return f.event(c.Operation, id, "Eligible for standing authorization")
	}
	return f.schedule(c.Operation, id, id)
}
func (f *financeWork) schedule(id, auth, rule string) error {
	var property string
	if err := f.row(`UPDATE finance_bills SET authorization_id=$1,state='scheduled',simulated=true WHERE id=$2 AND manager=$3 AND owner_approved AND state='validated' RETURNING property_id`, auth, id, f.user.ID).Scan(&property); err != nil {
		return err
	}
	if !f.member(property, f.user.ID, "manager") {
		return invalidFinance
	}
	if err := f.exec(`INSERT INTO finance_outbox(operation,kind,available) SELECT id,'payment',due::timestamp AT TIME ZONE 'America/Santo_Domingo' FROM finance_bills WHERE id=$1`, id); err != nil {
		return err
	}
	return f.event(id, rule, "Scheduled mock payment")
}
