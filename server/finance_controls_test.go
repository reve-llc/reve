package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/payment"
	"github.com/reve-llc/reve/server/reconciliation"
	"github.com/reve-llc/reve/server/workflow"
)

func financeFixture(t *testing.T) *bookFixture {
	f := &bookFixture{reservationFixture: newReservationFixture(t)}
	f.termsFor(casaID, f.ownerID, f.owner, "DOP", "2020-01-01", 0)
	return f
}

func vendorBill(f *bookFixture, ref string) financeCommand {
	return financeCommand{Action: "bill", Property: casaID, Owner: f.ownerID, Record: integration.Transaction{Reference: ref, Currency: "DOP", Date: "2025-03-15", Amount: 1000}, Rule: payment.Rule{Supplier: "Local  Store", Beneficiary: "123", Category: "Supplies"}}
}

func TestStandingPaymentReview(t *testing.T) {
	f := financeFixture(t)
	// A confirmed agreement with a sufficient limit permits standing authorization.
	version := f.send(financeCommand{Action: "propose", Property: casaID, Owner: f.ownerID, Record: integration.Transaction{Currency: "DOP"}, Start: "2024-01-01", Terms: agreement.Terms{Support: "Signed", Limit: 5000}}, 200)
	f.do("POST", "/api/v1/finance", financeCommand{Action: "confirm", Operation: reservationID(9998), Property: casaID, ID: version}, f.owner, nil, 200)
	bill := vendorBill(f, "wire")
	r := bill.Rule
	r.Currency, r.Start, r.End, r.Limit, r.Cumulative = "DOP", "2025-03-01", "2025-03-31", 2000, 5000
	f.send(financeCommand{Action: "rule", Property: casaID, Workflow: "payments", Mode: "automatic", Rule: r}, 200)
	f.send(bill, 200)
	f.expect("SELECT count(*) FROM finance_bills WHERE state='scheduled'", 1)
	// Simulate a sweep that started in the last second of the rule's final day.
	stale := time.Date(2025, 4, 1, 3, 59, 59, 0, time.UTC)
	sim := &integration.Simulator{}
	f.check(workflow.Drain(t.Context(), f.db, stale, sim, sim))
	f.expect("SELECT count(*) FROM finance_bills b JOIN finance_outbox o ON o.operation=b.id WHERE b.state='needs review' AND o.checkpoint='held' AND o.attempts=0", 1)
}

func TestRecurringDuplicateIsolated(t *testing.T) {
	f := financeFixture(t)
	bill := vendorBill(f, "rent")
	bill.End = "2025-04-30"
	template := f.send(bill, 200)
	bill.Record.Reference, bill.Record.Date = "water", "2025-03-16"
	f.send(bill, 200)
	bill.Record.Reference, bill.Record.Date, bill.End = "rent/2025-04-15", "2025-04-15", ""
	f.send(bill, 200)
	for range 2 {
		f.check(runRecurring(t.Context(), f.db, time.Date(2025, 4, 20, 12, 0, 0, 0, time.UTC)))
	}
	f.expect("SELECT count(*) FROM finance_recurring WHERE template=$1 AND paused", 1, template)
	f.expect("SELECT count(*) FROM finance_bills WHERE invoice='WATER/2025-04-16'", 1)
	f.expect("SELECT count(*) FROM finance_events WHERE event=$1 AND outcome LIKE '%RENT/2025-04-15%'", 1, template)
}

func TestGroupedExternalReferences(t *testing.T) {
	f := financeFixture(t)
	g := financeCommand{Action: "settle", Note: "March payments"}
	for n := range 2 {
		ref := fmt.Sprintf("BANK-%d", n)
		id := f.send(vendorBill(f, fmt.Sprint(n)), 200)
		f.do("POST", "/api/v1/finance", financeCommand{Action: "approve", Property: casaID, Operation: reservationID(9900 + n), ID: id}, f.owner, nil, 200)
		f.send(financeCommand{Action: "external", Property: casaID, ID: id, Note: ref}, 200)
		f.send(financeCommand{Action: "record", Record: integration.Transaction{Reference: ref, Counterparty: "Local Store", Kind: "expense", Date: "2025-03-20", Amount: -1000, Currency: "DOP"}}, 200)
		g.Bills = append(g.Bills, id)
		g.IDs = append(g.IDs, f.one("SELECT id FROM finance_items WHERE reference=$1", ref))
	}
	other := f.send(vendorBill(f, "unrelated"), 200)
	f.do("POST", "/api/v1/finance", financeCommand{Action: "approve", Property: casaID, Operation: reservationID(9902), ID: other}, f.owner, nil, 200)
	f.send(financeCommand{Action: "settle", IDs: g.IDs[:1], Bills: []string{other}, Note: g.Note}, 409)
	g.IDs[0], g.IDs[1] = g.IDs[1], g.IDs[0]
	f.send(g, 409)
	f.expect("SELECT count(*) FROM finance_journal", 0)
	g.IDs[0], g.IDs[1] = g.IDs[1], g.IDs[0]
	f.send(g, 200)
	f.expect("SELECT count(*) FROM finance_journal j JOIN finance_items i ON i.id=j.item JOIN finance_bills b ON b.id=j.bill WHERE i.reference=b.payment_ref", 2)
}

func TestAccountCutoffAcrossAdmins(t *testing.T) {
	f := financeFixture(t)
	ctx := t.Context()
	invite, err := issueInvitation(ctx, f.db, "handover@example.test", "manager", casaID, nil)
	f.check(err)
	f.do("POST", "/api/v1/invitations/accept", map[string]string{"token": invite.Token, "password": f.password, "name": "New admin"}, "", nil, 204)
	next := workspaceTestSignIn(t, f.do, f.password)("handover@example.test")
	post := func(key string, c financeCommand, status int) {
		t.Helper()
		f.n++
		c.Operation = reservationID(7900 + f.n)
		c.Account = "PILOT-79"
		f.do("POST", "/api/v1/finance", c, key, nil, status)
	}
	entry := financeCommand{Action: "record", Record: integration.Transaction{Reference: "LATE", Counterparty: "Guest", Kind: "income", Amount: 5000, Currency: "DOP", Date: "2025-03-21"}}
	parts := []reconciliation.Split{{Property: casaID, Owner: f.ownerID, Category: "rent", Percent: 10000, Evidence: "receipt"}}
	source := f.send(financeCommand{Action: "statement", Property: casaID, Start: "2025-03-01", End: "2025-03-31", Filename: "private.csv", File: []byte("date,reference,amount,currency,counterparty,kind\n2025-03-21,EARLY,50,DOP,Guest,income")}, 200)
	f.send(financeCommand{Action: "import", Property: casaID, ID: source}, 200)
	early := f.one("SELECT id FROM finance_items")
	post(f.manager, financeCommand{Action: "post", ID: early, Parts: parts}, 200)
	post(f.manager, financeCommand{Action: "correct", ID: early, Parts: parts, Note: "Revised category"}, 200)
	closePeriod := financeCommand{Action: "close", Record: integration.Transaction{Amount: 5000, Currency: "DOP"}, End: "2025-03-31", Note: "March"}
	post(f.manager, closePeriod, 200)
	post(next, entry, 409)
	entry.Record.Date = "2025-04-01"
	post(next, entry, 200)
	closePeriod.End = "2025-04-30"
	post(f.manager, closePeriod, 409)
	post(next, financeCommand{Action: "post", ID: f.one("SELECT id FROM finance_items WHERE reference='LATE'"), Parts: parts}, 200)
	var view struct {
		Sources []any
		Items   []struct{ Reference string }
		Lines   []struct {
			Account, Currency string
			Amount            int64
		}
	}
	decodeSchedulingResponse(t, f.do("GET", "/api/v1/finance", nil, next, nil, 200), &view)
	if len(view.Sources) != 0 || len(view.Items) != 1 || view.Items[0].Reference != "LATE" {
		t.Fatal("previous Admin's private import entered the queue")
	}
	f.do("GET", "/api/v1/finance?source="+source, nil, next, nil, 404)
	var balance int64
	for _, line := range view.Lines {
		if line.Account == "bank/PILOT-79" && line.Currency == "DOP" {
			balance += line.Amount
		}
	}
	if balance != 10000 {
		t.Fatalf("bank movements after correction and handover = %d", balance)
	}
	closePeriod.Record.Amount = balance
	post(next, closePeriod, 200)
	f.expect("SELECT count(*) FROM finance_statements WHERE opening=5000 AND movement=5000", 1)
}

func TestSpendingAgreementOwner(t *testing.T) {
	f := financeFixture(t)
	exec := func(q string, args ...any) { _, err := f.db.Exec(t.Context(), q, args...); f.check(err) }
	other := f.one("SELECT id FROM users WHERE email='elena@example.test'")
	elena := workspaceTestSignIn(t, f.do, f.password)("elena@example.test")
	exec("INSERT INTO property_members VALUES($1,$2)", casaID, other)
	f.termsFor(casaID, other, elena, "DOP", "2021-01-01", 0)
	propose := func(date string, term bool) {
		v := f.send(financeCommand{Action: "propose", Property: casaID, Owner: f.ownerID, Record: integration.Transaction{Currency: "DOP"}, Start: date, Terms: agreement.Terms{Support: "Signed", Markup: 1000, Limit: 10000, Terminated: term}}, 200)
		f.n++
		f.do("POST", "/api/v1/finance", financeCommand{Action: "confirm", Operation: reservationID(7900 + f.n), Property: casaID, ID: v}, f.owner, nil, 200)
	}
	propose("2022-01-01", false)
	const route = "/api/v1/spending-requests"
	request := func(n int) string {
		var req spendingRequest
		decodeSchedulingResponse(t, f.do("POST", route, spendingDraft{OperationID: reservationID(n), PropertyID: casaID, Category: "Supplies", Currency: "DOP", Amount: "50", Reason: "Repair"}, f.manager, nil, 201), &req)
		return route + "/" + req.ID
	}
	path := request(9880)
	f.do("GET", path, nil, elena, nil, 404)
	decision := spendingDecision{OperationID: reservationID(9881), Decision: "approved"}
	f.do("POST", path+"/decision", decision, elena, nil, 404)

	var out spendingRequest
	decodeSchedulingResponse(t, f.do("POST", path+"/decision", decision, f.owner, nil, 200), &out)
	if out.Amount != "55.00" {
		t.Fatal(out)
	}
	propose("2023-01-01", true)
	// A termination never reapplies an older rate. A co-owner's active terms still work.
	replacement := request(9883)
	f.do("GET", replacement, nil, elena, nil, 200)
	f.do("GET", replacement, nil, f.owner, nil, 404)
	decodeSchedulingResponse(t, f.do("GET", path, nil, f.owner, nil, 200), &out)
	if out.Amount != "55.00" || out.Status != "approved" {
		t.Fatal(out)
	}
	exec("DELETE FROM property_members WHERE property_id=$1 AND user_id=$2", casaID, other)
	exec("INSERT INTO spending_approval_rules(property_id,currency,amount_limit,configured_by) VALUES($1,'DOP',100,$2)", casaID, f.ownerID)
	path = request(9882)
	decodeSchedulingResponse(t, f.do("GET", path, nil, f.owner, nil, 200), &out)
	if out.Amount != "50.00" || out.Status != "pending" || strings.Contains(out.Reason, "markup") {
		t.Fatal(out)
	}
}

// Commit a separate transaction just after one of the dependent queries finishes.
type afterRead struct {
	matches func(string) bool
	commit  func()
}

func (h *afterRead) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if h.commit != nil && h.matches(q.SQL) {
		return context.WithValue(ctx, h, true)
	}
	return ctx
}

func (h *afterRead) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if ctx.Value(h) == true {
		run := h.commit
		h.commit = nil
		run()
	}
}

func (f *bookFixture) duringView(h *afterRead, path string, view any) {
	cfg := f.db.Config()
	cfg.ConnConfig.Tracer = h
	db, err := pgxpool.NewWithConfig(f.t.Context(), cfg)
	f.check(err)
	defer db.Close()
	do := workspaceTestRequester(f.t, (&app{db: db}).handler())
	decodeSchedulingResponse(f.t, do("GET", path, nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), view)
	if h.commit != nil {
		f.t.Fatal("did not exercise concurrent write")
	}
}

func TestBookingFinanceSnapshot(t *testing.T) {
	f := newBookFixture(t)
	p := f.payout("SNAP", 10000, f.line(f.casa, "gross", "USD", 10000))
	f.confirm(p, nil, 200)
	id := f.bank("SNAP", 10000)
	var view struct {
		Rows    []bookingMoneyRow
		Payouts []struct{ Outstanding int64 }
	}
	f.duringView(&afterRead{matches: func(q string) bool { return strings.Contains(q, "FROM booking_money b") }, commit: func() { f.match(id, p, 200) }}, "/api/v1/booking/finance", &view)
	var outstanding int64
	for _, row := range view.Rows {
		if row.Stage == "payout" {
			outstanding += row.Outstanding
		}
	}
	if len(view.Payouts) != 1 || outstanding != 10000 || view.Payouts[0].Outstanding != outstanding {
		t.Fatal(view)
	}
	f.expect("SELECT count(*) FROM booking_receipts", 1)
}

func TestFinanceSnapshot(t *testing.T) {
	f := financeFixture(t)
	bill := f.send(vendorBill(f, "bill"), 200)
	f.do("POST", "/api/v1/finance", financeCommand{Action: "approve", Property: casaID, Operation: reservationID(9999), ID: bill}, f.owner, nil, 200)
	f.send(financeCommand{Action: "record", Record: integration.Transaction{Reference: "SNAP", Counterparty: "Local Store", Kind: "expense", Date: "2025-03-20", Amount: -1000, Currency: "DOP"}}, 200)
	group := financeCommand{Action: "settle", Bills: []string{bill}, IDs: []string{f.one("SELECT id FROM finance_items")}, Note: "Paid"}
	var view struct {
		Bills   []struct{ State string }
		Entries []struct{ Bill string }
	}
	f.duringView(&afterRead{matches: func(q string) bool {
		return strings.Contains(q, "SELECT b.id,CASE WHEN $2 THEN b.payment_ref") || strings.Contains(q, "SELECT j.*,i.booked")
	}, commit: func() { f.send(group, 200) }}, "/api/v1/finance", &view)
	if len(view.Bills) != 1 || view.Bills[0].State != "validated" || len(view.Entries) != 0 {
		t.Fatal(view)
	}
	f.expect("SELECT count(*) FROM finance_journal", 1)
}
