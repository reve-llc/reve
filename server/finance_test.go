package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/payment"
	"github.com/reve-llc/reve/server/reconciliation"
	"github.com/reve-llc/reve/server/workflow"
)

func TestPropertyAccounting(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	pass := token()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, pass); err != nil {
		t.Fatal(err)
	}
	do := workspaceTestRequester(t, (&app{db: db}).handler())
	login := workspaceTestSignIn(t, do, pass)
	admin := login("manager@example.test")
	ines := login("ines@example.test")
	elena := login("elena@example.test")
	const path = "/api/v1/finance"
	scalar := func(query string) string {
		t.Helper()
		var value string
		if err := db.QueryRow(ctx, query).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	owner := scalar("SELECT id FROM users WHERE email='ines@example.test'")
	other := scalar("SELECT id FROM users WHERE email='elena@example.test'")
	seq := 0
	send := func(key string, c financeCommand, want int) string {
		t.Helper()
		seq++
		c.Operation = fmt.Sprintf("50000000-0000-4000-8000-%012d", seq)
		do("POST", path, c, key, nil, want)
		if want == 200 {
			do("POST", path, c, key, nil, want)
		}
		return c.Operation
	}
	propose := func(property, user, key, start string, rate int64) {
		t.Helper()
		id := send(admin, financeCommand{Action: "propose", Property: property, Owner: user, Start: start, Record: integration.Transaction{Currency: "DOP"}, Terms: agreement.Terms{Markup: rate, Support: "signed", Limit: 10000}}, 200)
		send(key, financeCommand{Action: "confirm", Property: property, ID: id}, 200)
	}
	propose(casaID, owner, ines, "2025-01-01", 1000)
	propose(villaID, other, elena, "2025-01-01", 2000)
	propose(casaID, owner, ines, "2026-01-01", 1500)
	csv := "date,amount,currency,reference,counterparty,kind,deduction\n2025-03-30,-10000,dop,A1,Hardware,expense,0\n2025-03-31,1940,DOP,B2,Booking,booking,60"
	for range 2 {
		id := send(admin, financeCommand{Action: "upload", Account: "Shared", Property: casaID, Start: "2025-03-01", End: "2025-03-31", File: []byte(csv), Filename: "pilot.csv"}, 200)
		send(admin, financeCommand{Action: "import", Property: casaID, ID: id}, 200)
	}
	if scalar("SELECT count(*)::text FROM finance_items") != "2" {
		t.Fatal("duplicate import")
	}
	split := financeCommand{Action: "post", ID: scalar("SELECT id FROM finance_items WHERE reference='A1'"), Parts: []reconciliation.Split{
		{Property: casaID, Owner: owner, Category: "supplies", Percent: 6000, Evidence: "R1"},
		{Property: villaID, Owner: other, Category: "supplies", Percent: 4000, Evidence: "R2"},
	}}
	send(admin, split, 200)
	send(admin, split, 409)
	if scalar("SELECT string_agg(owner_delta::text,',' ORDER BY owner_delta) FROM finance_journal") != "-660000,-480000" {
		t.Fatal("owner charges")
	}
	if scalar("SELECT sum(fee)::text FROM finance_journal") != "140000" {
		t.Fatal("markup")
	}
	view := do("GET", path, nil, ines, nil, 200).Body.String()
	if strings.Contains(view, villaID) || strings.Contains(view, "SHARED") || !strings.Contains(view, "-660000") {
		t.Fatal(view)
	}
	split.Action = "correct"
	split.Note = "Updated supporting records"
	send(admin, split, 200)
	send(admin, financeCommand{Action: "post", ID: scalar("SELECT id FROM finance_items WHERE reference='B2'"), Parts: []reconciliation.Split{{Property: casaID, Owner: owner, Category: "rent", Percent: 10000, Evidence: "stay"}}}, 200)
	if scalar("SELECT sum(bank)::text FROM finance_journal") != "-806000" || scalar("SELECT count(*)::text FROM finance_outbox") != "0" {
		t.Fatal("historical balances or side effects")
	}
	if _, err := db.Exec(ctx, "DELETE FROM finance_journal"); err == nil {
		t.Fatal("mutable ledger")
	}
	bill := financeCommand{Action: "bill", Property: casaID, Owner: owner, Account: "Shared", Record: integration.Transaction{Date: "2026-03-03", Currency: "DOP", Amount: 9000, Reference: "bill1"}, Rule: payment.Rule{Supplier: "Hardware", Beneficiary: "123", Category: "supplies"}}
	id := send(admin, bill, 200)
	send(admin, financeCommand{Action: "authorize", ID: id}, 409)
	send(ines, financeCommand{Action: "approve", ID: id, Property: casaID}, 200)
	send(admin, financeCommand{Action: "authorize", ID: id}, 200)
	send(admin, financeCommand{Action: "external", ID: id, Property: casaID, Note: "paid1"}, 200)
	send(admin, financeCommand{Action: "rule", Workflow: "bank", Mode: "automatic", Account: "Shared", Property: casaID}, 200)
	send(admin, financeCommand{Action: "record", Account: "Shared", Record: integration.Transaction{Date: "2026-03-03", Currency: "DOP", Amount: -9000, Reference: "paid1", Kind: "expense", Counterparty: "Hardware"}}, 200)
	if scalar("SELECT state FROM finance_bills") != "reconciled" {
		t.Fatal("external match")
	}
	bill.Record.Amount = 1000
	bill.Record.Reference = "bill2"
	id = send(admin, bill, 200)
	send(admin, financeCommand{Action: "authorize", ID: id}, 200)
	sim := &integration.Simulator{LoseResponse: true}
	for _, now := range []time.Time{time.Now().AddDate(2, 0, 0), time.Now().AddDate(2, 0, 1)} {
		if err := workflow.Drain(ctx, db, now, sim, sim); err != nil {
			t.Fatal(err)
		}
	}
	if scalar("SELECT state FROM finance_bills WHERE invoice='BILL2'") != "settled" {
		t.Fatal("unresolved payment")
	}
	if scalar("SELECT count(*)::text FROM (SELECT id FROM finance_lines GROUP BY id HAVING sum(amount)<>0) s") != "0" {
		t.Fatal("unbalanced")
	}
	do("GET", path, nil, admin, nil, 200)
}
