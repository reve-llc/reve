package main

import (
	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/reconciliation"
)

// reconcileBills records an external settlement and applies multiple bank
// debits to multiple invoices in selection order. The transaction is atomic.
func (f *financeWork) reconcileBills() error {
	if len(f.IDs) == 0 || len(f.Bills) == 0 || len(f.IDs) > 100 || len(f.Bills) > 100 || f.Note == "" {
		return invalidFinance
	}
	type debit struct {
		id, day, ref string
		remaining    int64
		manual       bool
	}
	debits := make([]debit, len(f.IDs))
	var account, currency, supplier string
	var total int64
	seen := map[string]bool{}
	var references []string
	for n, id := range f.IDs {
		if !validID(id) || seen[id] {
			return invalidFinance
		}
		seen[id] = true
		d := &debits[n]
		d.id = id
		var a, c, s string
		if err := f.row(`SELECT i.account,i.currency,i.counterparty,i.booked::text,i.reference,-i.amount
 FROM finance_visible_items i LEFT JOIN finance_sources s ON s.id=i.source
 WHERE i.manager=$1 AND i.id=$2 AND NOT i.posted AND i.amount<0 AND i.kind='expense'
 AND NOT coalesce(s.historical,false) FOR UPDATE OF i`, f.user.ID, id).Scan(&a, &c, &s, &d.day, &d.ref, &d.remaining); err != nil {
			return err
		}
		s = reconciliation.Normalize(s)
		if n == 0 {
			account, currency, supplier = a, c, s
			f.Account = a
		}
		if a != account || c != currency || s != supplier {
			return financeProblem("Choose one account, currency and supplier.")
		}
		if err := f.checkPeriod(d.day, c); err != nil {
			return err
		}
		total += d.remaining
		references = append(references, d.ref)
	}
	position := 0
	for _, bill := range f.Bills {
		var property, owner, version, category, invoice, name string
		var amount, charge int64
		if err := f.row(`SELECT b.property_id,t.owner_id,b.agreement,b.category,b.invoice,b.supplier,b.cost,b.charge
 FROM finance_bills b JOIN finance_terms t ON t.id=b.agreement
 WHERE b.id=$1 AND b.manager=$2 AND b.account=$3 AND b.currency=$4 AND b.owner_approved
 AND b.state IN ('validated','settled') AND NOT b.simulated AND (b.payment_ref IS NULL OR b.payment_ref=ANY($5::text[]))
 FOR UPDATE OF b`, bill, f.user.ID, account, currency, references).Scan(&property, &owner, &version, &category, &invoice, &name, &amount, &charge); err != nil {
			return err
		}
		if reconciliation.Normalize(name) != supplier || amount > total {
			return invalidFinance
		}
		mode, _, err := f.mode(property, "accounting")
		if err != nil {
			return err
		}
		total -= amount
		var used, fees int64
		for used < amount {
			d := &debits[position]
			d.manual = d.manual || mode != "automatic"
			current, terms, err := f.terms(property, owner, currency, d.day)
			if err != nil {
				return err
			}
			if current != version {
				return financeProblem("Invoice and bank dates refer to different agreement versions.")
			}
			cost := min(amount-used, d.remaining)
			rate := terms.Rate(category, false)
			used += cost
			fee := agreement.Fee(used, rate) - fees
			fees += fee
			if err := f.exec(`INSERT INTO finance_journal(item,operation,property_id,owner_id,agreement,category,evidence,bill,bank,deduction,rate,fee,owner_delta)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,0,$10,$11,$12)`, d.id, f.Operation, property, owner, version, category, invoice, bill, -cost, rate, fee, -cost-fee); err != nil {
				return err
			}
			d.remaining -= cost
			if d.remaining == 0 {
				position++
			}
		}
		if fees+amount != charge {
			return invalidFinance
		}
		if err := f.exec("UPDATE finance_bills SET state='reconciled' WHERE id=$1", bill); err != nil {
			return err
		}
		if err := f.event(bill, "", "External settlement · "+f.Note); err != nil {
			return err
		}
	}
	if total != 0 {
		return financeProblem("Selected invoices and bank debits must balance exactly.")
	}
	for _, d := range debits {
		if err := f.exec("UPDATE finance_items SET posted=true,review='Posted' WHERE id=$1 AND NOT posted", d.id); err != nil {
			return err
		}
		if !d.manual {
			if err := f.enqueueJournal(d.id, ""); err != nil {
				return err
			}
		}
		if err := f.event(d.id, "", "Matched external settlement"); err != nil {
			return err
		}
	}
	return nil
}
