package main

import (
	"strings"
	"testing"

	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/payment"
	"github.com/reve-llc/reve/server/reconciliation"
)

type postingFixture struct{ *bookFixture }

func newPostingFixture(t *testing.T) postingFixture {
	f := postingFixture{&bookFixture{reservationFixture: newReservationFixture(t)}}
	version := f.send(financeCommand{Action: "propose", Property: casaID, Owner: f.ownerID, Start: "2026-01-01",
		Record: integration.Transaction{Currency: "DOP"}, Terms: agreement.Terms{Support: "Signed", Limit: 10000, Management: 1000, Exclusions: []string{"income"}}}, 200)
	f.do("POST", "/api/v1/finance", financeCommand{Action: "confirm", Property: casaID, Operation: reservationID(7810), ID: version}, f.owner, nil, 200)
	return f
}

func (f postingFixture) record(ref, kind string, amount int64) string {
	f.t.Helper()
	op := f.send(financeCommand{Action: "record", Record: integration.Transaction{Reference: ref, Kind: kind, Date: "2026-05-07", Currency: "DOP", Counterparty: "Hardware", Amount: amount}}, 200)
	return f.one("SELECT id FROM finance_items WHERE operation=$1", op)
}

func (f postingFixture) receipt(property, ref string) string {
	f.t.Helper()
	return f.one(`WITH receipt AS (INSERT INTO income_receipts(property_id) VALUES($1) RETURNING id)
 INSERT INTO income_receipt_revisions(receipt_id,version,actor_id,operation_id,amount,currency,received_date,reference,reason)
 SELECT id,1,$2,gen_random_uuid(),100,'DOP','2026-05-07',$3,'' FROM receipt RETURNING receipt_id`, property, f.admin, ref)
}

func (f postingFixture) approval(amount int) string {
	f.t.Helper()
	return f.one(`WITH request AS (INSERT INTO spending_requests(property_id,requested_by,operation_id,category,amount,currency,reason)
 VALUES($1,$2,gen_random_uuid(),'supplies',$3,'DOP','paint') RETURNING id)
 INSERT INTO spending_decisions(request_id,decided_by,decision,operation_id)
 SELECT id,$4,'approved',gen_random_uuid() FROM request RETURNING request_id`, casaID, f.admin, amount, f.ownerID)
}

func (f postingFixture) part(category, evidence string, amount int64) reconciliation.Split {
	return reconciliation.Split{Property: casaID, Owner: f.ownerID, Category: category, Evidence: evidence, Amount: amount}
}

func (f postingFixture) bill(invoice string) string {
	return f.send(financeCommand{Action: "bill", Property: casaID, Owner: f.ownerID,
		Record: integration.Transaction{Date: "2026-05-01", Currency: "DOP", Amount: 10000, Reference: invoice},
		Rule:   payment.Rule{Supplier: "Hardware", Beneficiary: "123", Category: "supplies"}}, 200)
}

func TestPostingIncomeMatch(t *testing.T) {
	f := newPostingFixture(t)
	f.send(financeCommand{Action: "rule", Workflow: "bank", Mode: "automatic", Property: casaID}, 200)
	f.receipt(casaID, "IN-1")
	id := f.record("IN-1", "income", 10000)
	f.expect("SELECT count(*) FROM finance_journal WHERE item=$1 AND category='income' AND fee=0", 1, id)
}

func TestPostingConflictingReceipts(t *testing.T) {
	f := newPostingFixture(t)
	f.send(financeCommand{Action: "rule", Workflow: "bank", Mode: "automatic", Property: casaID}, 200)
	f.receipt(villaID, "Pay  42")
	f.receipt(casaID, "PAY 42")
	id := f.record("Pay  42", "income", 10000)
	f.expect("SELECT count(*) FROM finance_items WHERE id=$1 AND NOT posted AND review='Conflicting evidence'", 1, id)
}

func TestPostingReceiptSplits(t *testing.T) {
	f := newPostingFixture(t)
	a := f.receipt(casaID, "A")
	b := f.receipt(casaID, "B")
	id := f.record("COMBINED", "income", 20000)
	cmd := financeCommand{Action: "post", ID: id, Parts: []reconciliation.Split{f.part("income", a, 10000), f.part("income", strings.ToUpper(a), 10000)}}
	f.send(cmd, 409)
	f.expect("SELECT count(*) FROM finance_receipt_matches", 0)
	cmd.Parts[1].Evidence = b
	f.send(cmd, 200)
	cmd.Action, cmd.Note = "correct", "Retain both receipts"
	f.send(cmd, 200)
	f.expect("SELECT count(*) FROM finance_receipt_matches WHERE item=$1", 2, id)
	f.balanced()
}

func TestPostingReplacementEvidence(t *testing.T) {
	f := newPostingFixture(t)
	receipt := f.receipt(casaID, "PAY")
	deposit := f.record("OTHER", "income", 10000)
	cmd := financeCommand{Action: "post", ID: deposit, Parts: []reconciliation.Split{f.part("income", receipt, 10000)}}
	f.send(cmd, 200)
	cmd.Action, cmd.Note, cmd.Parts[0].Evidence = "correct", "Wrong receipt", ""
	f.send(cmd, 409)
	f.expect("SELECT count(*) FROM finance_receipt_matches WHERE receipt=$1 AND item=$2", 1, receipt, deposit)
	cmd.Parts[0].Evidence = f.receipt(casaID, "OTHER")
	f.send(cmd, 200)
	f.send(financeCommand{Action: "rule", Workflow: "bank", Mode: "automatic", Property: casaID}, 200)
	actual := f.record("PAY", "income", 10000)
	f.expect("SELECT count(*) FROM finance_receipt_matches WHERE receipt=$1 AND item=$2", 1, receipt, actual)

	request := f.approval(100)
	debit := f.record("PURCHASE", "expense", -10000)
	cmd = financeCommand{Action: "post", ID: debit, Parts: []reconciliation.Split{f.part("supplies", request, 10000)}}
	f.send(cmd, 200)
	cmd.Action, cmd.Note, cmd.Parts[0].Evidence = "correct", "Wrong purchase", f.approval(100)
	f.send(cmd, 200)
	f.send(financeCommand{Action: "rule", Workflow: "expenses", Mode: "automatic", Property: casaID}, 200)
	actual = f.record(request, "expense", -10000)
	f.expect("SELECT count(*) FROM finance_approvals WHERE request=$1 AND item=$2", 1, request, actual)
	f.balanced()
}

func TestPostingBillCorrection(t *testing.T) {
	f := newPostingFixture(t)
	bill := f.bill("INV-1")
	id := f.record("WIRE-1", "expense", -10000)
	settle := financeCommand{Action: "settle", IDs: []string{id}, Bills: []string{bill}, Note: "Paid by wire"}
	f.send(settle, 200)
	same := f.part("supplies", "Revised invoice evidence", 10000)
	same.Bill = bill
	f.send(financeCommand{Action: "correct", ID: id, Note: "Retain invoice", Parts: []reconciliation.Split{same}}, 200)
	f.send(financeCommand{Action: "correct", ID: id, Note: "Wrong invoice", Parts: []reconciliation.Split{f.part("supplies", "other purchase", 10000)}}, 200)
	f.expect("SELECT count(*) FROM finance_bills WHERE id=$1 AND state='settled'", 1, bill)
	settle.IDs[0] = f.record("WIRE-2", "expense", -10000)
	f.send(settle, 200)
	f.expect("SELECT sum(bank) FROM finance_journal WHERE bill=$1", -10000, bill)
	f.balanced()
}

func TestPostingGroupedInvoiceEvidence(t *testing.T) {
	f := newPostingFixture(t)
	a, b := f.bill("INV-1"), f.bill("INV-2")
	f.send(financeCommand{Action: "external", Property: casaID, ID: a, Note: "WIRE"}, 200)
	id := f.record("WIRE", "expense", -20000)
	f.send(financeCommand{Action: "settle", IDs: []string{id}, Bills: []string{a, b}, Note: "Paid together"}, 200)
	// The editor sends invoice numbers as evidence without the old bill IDs.
	cmd := financeCommand{Action: "correct", ID: id, Note: "Review invoice references",
		Parts: []reconciliation.Split{f.part("supplies", "INV-1", 10000), f.part("supplies", "INV-2", 10000)}}
	f.send(cmd, 200)
	f.expect("SELECT count(*) FROM finance_bills WHERE state='reconciled'", 2)
	cmd.Parts[0].Evidence = "Different expense"
	f.send(cmd, 409)
	cmd.Parts[0].Evidence, cmd.Parts[1].Evidence = "INV-1", "Different expense"
	f.send(cmd, 200)
	f.expect("SELECT count(*) FROM finance_bills WHERE id=$1 AND state='settled'", 1, b)
	f.expect("SELECT sum(bank) FROM finance_journal WHERE bill=$1", -10000, a)
	f.balanced()
}

func TestPostingPartialBillCorrection(t *testing.T) {
	f := newPostingFixture(t)
	bill := f.bill("INV-1")
	ids := []string{f.record("ONE", "expense", -5000), f.record("TWO", "expense", -5000)}
	f.send(financeCommand{Action: "settle", IDs: ids, Bills: []string{bill}, Note: "Paid in two parts"}, 200)
	f.send(financeCommand{Action: "correct", ID: ids[0], Note: "Wrong invoice", Parts: []reconciliation.Split{f.part("supplies", "other purchase", 5000)}}, 409)
	f.expect("SELECT sum(bank) FROM finance_journal WHERE bill=$1", -10000, bill)
	f.balanced()
}

func TestPostingExternalBill(t *testing.T) {
	f := newPostingFixture(t)
	bill := f.bill("INV-1")
	f.send(financeCommand{Action: "external", Property: casaID, ID: bill, Note: "WIRE"}, 200)
	id := f.record("WIRE", "expense", -10000)
	cmd := financeCommand{Action: "post", ID: id, Parts: []reconciliation.Split{f.part("supplies", "Other purchase", 10000)}}
	f.send(cmd, 409)
	f.expect("SELECT count(*) FROM finance_journal WHERE item=$1", 0, id)
	cmd.Parts[0].Evidence = "inv-1"
	f.send(cmd, 200)
	f.expect("SELECT count(*) FROM finance_bills WHERE id=$1 AND state='reconciled'", 1, bill)
	cmd.Action, cmd.Note = "correct", "Update evidence"
	cmd.Parts[0].Evidence = "Other purchase"
	f.send(cmd, 409)
	f.expect("SELECT count(*) FROM finance_bills WHERE id=$1 AND state='reconciled'", 1, bill)
	cmd.Parts[0].Bill = bill
	cmd.Parts[0].Evidence = "INV-1 copy"
	f.send(cmd, 200)
	f.expect("SELECT sum(bank) FROM finance_journal WHERE bill=$1", -10000, bill)
	f.balanced()
}

func TestPostingApprovalSplits(t *testing.T) {
	f := newPostingFixture(t)
	a, b := f.approval(40), f.approval(60)
	id := f.record("TWO PURCHASES", "expense", -10000)
	cmd := financeCommand{Action: "post", ID: id, Parts: []reconciliation.Split{f.part("supplies", a, 4000), f.part("supplies", b, 6000)}}
	f.send(cmd, 200)
	f.expect("SELECT count(*) FROM finance_approvals WHERE item=$1", 2, id)
	cmd.Action, cmd.Note = "correct", "Same request"
	cmd.Parts = []reconciliation.Split{f.part("supplies", b, 5000), f.part("supplies", strings.ToUpper(b), 5000)}
	f.send(cmd, 409)
	f.expect("SELECT count(*) FROM finance_approvals WHERE item=$1", 2, id)
	f.balanced()
}

func TestPostingAgreementLimit(t *testing.T) {
	f := newPostingFixture(t)
	id := f.record("LARGE PURCHASE", "expense", -12000)
	a, b := f.approval(60), f.approval(60)
	cmd := financeCommand{Action: "post", ID: id, Parts: []reconciliation.Split{f.part("supplies", "unapproved", 6000), f.part("supplies", b, 6000)}}
	f.send(cmd, 409)
	cmd.Parts[0].Evidence = a
	f.send(cmd, 200)
	f.expect("SELECT count(*) FROM finance_approvals WHERE item=$1", 2, id)
	f.balanced()
}

func TestPostingWorkerPurchase(t *testing.T) {
	f := newPostingFixture(t)
	request := f.approval(100)
	worker := f.one("SELECT worker_id FROM jobs WHERE id=$1", casaJob)
	claim := f.one(`INSERT INTO worker_claims(job_id,property_id,worker_id,kind,items,note)
 VALUES($1,$2,$3,'supplies','[]','paint') RETURNING id`, casaJob, casaID, worker)
	receipt := f.one(`INSERT INTO media(id,property_id,job_id,object_key,content_type,private_to_worker)
 VALUES(gen_random_uuid(),$1,$2,'receipt.jpg','image/jpeg',$3) RETURNING id`, casaID, casaJob, worker)
	f.one("UPDATE spending_requests SET worker_purchase=true,fulfillment_claim_id=$1,job_id=$2 WHERE id=$3 RETURNING id", claim, casaJob, request)
	f.one(`INSERT INTO worker_reimbursements(authorization_id,claim_id,worker_id,property_id,receipt_media_id,amount,quantities,reviewed_by,reviewed_at,paid_by,paid_at)
 VALUES($1,$2,$3,$4,$5,90,'[1]',$6,'2026-05-07T20:00Z',$6,'2026-05-08T02:00Z') RETURNING authorization_id`, request, claim, worker, casaID, receipt, f.admin)
	cmd := financeCommand{Action: "post", ID: f.record("SHOP", "expense", -9000), Parts: []reconciliation.Split{f.part("supplies", request, 9000)}}
	f.send(cmd, 409)
	bad := f.send(financeCommand{Action: "record", Record: integration.Transaction{Reference: "UTC", Kind: "reimbursement", Date: "2026-05-08", Currency: "DOP", Counterparty: "Worker", Amount: -9000}}, 200)
	cmd.ID = f.one("SELECT id FROM finance_items WHERE operation=$1", bad)
	f.send(cmd, 409)
	cmd.ID = f.record("LOCAL", "reimbursement", -9000)
	f.send(cmd, 200)
	f.expect("SELECT count(*) FROM finance_approvals WHERE item=$1", 1, cmd.ID)
}
