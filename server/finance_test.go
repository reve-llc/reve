package main

import (
	"archive/zip"
	"bytes"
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
	for range 3 {
		send(admin, financeCommand{Action: "simulate"}, 200)
	}
	if scalar("SELECT count(*)::text FROM finance_mock_records") != "2" || scalar("SELECT count(*)::text FROM finance_items") != "3" {
		t.Fatal("simulator was not isolated")
	}
	send(admin, financeCommand{Action: "simulate", Mode: "offline"}, 409)
	closePeriod := financeCommand{Action: "close", Account: "Shared", End: "2025-03-31", Note: "March statement", Record: integration.Transaction{Currency: "DOP", Amount: 1}}
	send(admin, closePeriod, 409)
	closePeriod.Record.Amount = -806000
	send(admin, closePeriod, 200)
	send(admin, split, 409)
	if scalar("SELECT count(*)::text FROM finance_statements") != "2" {
		t.Fatal("missing owner statements")
	}
	send(admin, financeCommand{Action: "rule", Workflow: "accounting", Property: casaID, Account: "Shared", Mode: "automatic"}, 200)
	source := send(admin, financeCommand{Action: "statement", Property: casaID, Account: "Shared", Start: "2026-01-01", End: "2026-02-01", Filename: "live.csv", File: []byte("date,reference,amount,currency,counterparty,kind\n2026-01-23,L1,100,DOP,Guest,income\n2026-01-24,L2,100,DOP,Guest,income")}, 200)
	send(admin, financeCommand{Action: "import", ID: source, Property: casaID}, 200)
	closePeriod.End = "2026-01-31"
	send(admin, closePeriod, 409)
	send(admin, financeCommand{Action: "batch", IDs: []string{scalar("SELECT id FROM finance_items WHERE reference='L1'"), scalar("SELECT id FROM finance_items WHERE reference='L2'")}, Parts: []reconciliation.Split{{Property: casaID, Owner: owner, Category: "rent", Evidence: "booking breakdown", Percent: 10000}}}, 200)
	sim.LoseResponse = false
	sim.FailSync = true
	if err := workflow.Drain(ctx, db, time.Now().AddDate(1, 0, 0), sim, sim); err != nil {
		t.Fatal(err)
	}
	sim.FailSync = false
	if err := workflow.Drain(ctx, db, time.Now().AddDate(1, 0, 1), sim, sim); err != nil {
		t.Fatal(err)
	}
	if scalar("SELECT count(*)::text FROM finance_outbox WHERE kind='accounting' AND completed IS NOT NULL AND attempts=2") != "2" {
		t.Fatal("lost accounting retry")
	}
	group := financeCommand{Action: "settle", Note: "two debits recorded outside Reve"}
	for n, cost := range []int64{2222, 3333} {
		bill.Record.Reference = fmt.Sprintf("bundle-%d", n)
		bill.Record.Amount = cost
		group.Bills = append(group.Bills, send(admin, bill, 200))
	}
	for n, cost := range []int64{1234, 4321} {
		ref := fmt.Sprintf("WIRE-%d", n)
		send(admin, financeCommand{Action: "record", Account: "Shared", Record: integration.Transaction{Date: "2026-03-11", Currency: "DOP", Amount: -cost, Reference: ref, Kind: "expense", Counterparty: "Hardware"}}, 200)
		group.IDs = append(group.IDs, scalar("SELECT id FROM finance_items WHERE reference='"+ref+"'"))
	}
	send(admin, financeCommand{Action: "settle", Note: group.Note, IDs: group.IDs[:1], Bills: group.Bills}, 409)
	send(admin, group, 200)
	if scalar("SELECT sum(bank)::text FROM finance_journal j JOIN finance_items i ON i.id=j.item WHERE i.reference LIKE 'WIRE-%'") != "-5555" {
		t.Fatal("group lost money")
	}
	if scalar("SELECT count(*)::text FROM finance_bills WHERE state='reconciled'") != "3" {
		t.Fatal("group settlement")
	}
	rule := bill.Rule
	rule.Start = "2026-03-01"
	rule.End = "2026-03-31"
	rule.Limit = 3000
	rule.Cumulative = 4000
	rule.Currency = "DOP"
	send(admin, financeCommand{Action: "rule", Property: casaID, Account: "Shared", Workflow: "payments", Mode: "automatic", Rule: rule}, 200)
	for n := range 3 {
		bill.Record.Amount = 2300
		bill.Record.Reference = fmt.Sprintf("standing-%d", n)
		if n == 2 {
			bill.Rule.Beneficiary = "other"
		}
		send(admin, bill, 200)
	}
	if scalar("SELECT count(*)::text FROM finance_bills WHERE state='scheduled'") != "1" {
		t.Fatal("standing limit")
	}
	send(admin, financeCommand{Action: "rule", Property: casaID, Account: "Shared", Workflow: "payments", Mode: "manual"}, 200)
	if err := workflow.Drain(ctx, db, time.Date(2026, 3, 11, 12, 0, 0, 0, time.UTC), sim, sim); err != nil {
		t.Fatal(err)
	}
	if scalar("SELECT count(*)::text FROM finance_bills WHERE state='needs review'") != "1" {
		t.Fatal("revoked rule was executed")
	}
	bill.Record.Reference = "maintenance"
	bill.Record.Date = "2026-04-12"
	bill.End = "2026-06-12"
	send(admin, bill, 200)
	for range 2 {
		if err := runRecurring(ctx, db, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	if scalar("SELECT count(*)::text FROM finance_bills WHERE invoice LIKE 'MAINTENANCE%'") != "3" {
		t.Fatal("recurring replay")
	}
	if _, err := db.Exec(ctx, "INSERT INTO spending_approval_rules(property_id,currency,amount_limit,configured_by) VALUES($1,'DOP',100,$2)", casaID, owner); err != nil {
		t.Fatal(err)
	}
	draft := spendingDraft{OperationID: casaID, PropertyID: casaID, Category: "supplies", Amount: "90", Currency: "DOP", Reason: "paint"}
	do("POST", "/api/v1/spending-requests", draft, admin, nil, 201)
	if scalar("SELECT owner_charge::text FROM spending_requests WHERE operation_id='"+casaID+"'") != "103.50" || scalar("SELECT count(*)::text FROM spending_decisions") != "0" {
		t.Fatal("threshold must include markup")
	}
	before := scalar("SELECT count(*)::text FROM finance_outbox")
	for range 2 {
		source := send(admin, financeCommand{Action: "upload", Account: "Shared", Property: casaID, Start: "2025-09-01", End: "2026-04-01", File: []byte("date,amount,currency,reference,counterparty,kind\n2026-01-17,-100,DOP,NEW,Paint,expense\n2025-12-17,-100,DOP,OLD,Paint,expense"), Filename: "paint.csv"}, 200)
		cmd := financeCommand{Action: "import", ID: source, Property: casaID, Mappings: []sourceMapping{{Property: casaID, Owner: other, Counterparty: "Paint", Kind: "expense", Category: "supplies"}}}
		send(admin, cmd, 409)
		cmd.Mappings[0].Owner = owner
		send(admin, cmd, 200)
	}
	if scalar("SELECT string_agg(j.fee::text,',' ORDER BY i.booked) FROM finance_journal j JOIN finance_items i ON i.id=j.item WHERE i.counterparty='Paint'") != "1000,1500" || before != scalar("SELECT count(*)::text FROM finance_outbox") {
		t.Fatal("historical group replay, rate or side effect")
	}
	if _, err := db.Exec(ctx, `WITH receipt AS (INSERT INTO income_receipts(property_id) VALUES($1) RETURNING id)
        INSERT INTO income_receipt_revisions(receipt_id,version,actor_id,operation_id,amount,currency,received_date,reference,reason)
        SELECT id,1,$2,gen_random_uuid(),2000,'DOP','2026-04-06','STAY-06','' FROM receipt`, casaID, owner); err != nil {
		t.Fatal(err)
	}
	stay := financeCommand{Action: "record", Account: "Shared", Record: integration.Transaction{Date: "2026-04-06", Reference: "STAY-06", Kind: "booking", Amount: 194000, Deduction: 6000, Currency: "DOP", Counterparty: "Booking site"}}
	send(admin, stay, 200)
	send(admin, stay, 200)
	if scalar("SELECT count(*)::text FROM finance_journal j JOIN finance_items i ON j.item=i.id WHERE i.reference='STAY-06' AND j.bank=194000 AND j.deduction=6000") != "1" {
		t.Fatal("booking gross to net match")
	}
	request := scalar("SELECT id FROM spending_requests WHERE operation_id='" + casaID + "'")
	if _, err := db.Exec(ctx, "INSERT INTO spending_decisions(request_id,decided_by,decision,operation_id) VALUES($1,$2,'approved',gen_random_uuid())", request, owner); err != nil {
		t.Fatal(err)
	}
	send(admin, financeCommand{Action: "rule", Workflow: "expenses", Mode: "automatic", Property: casaID, Account: "Shared"}, 200)
	purchase := financeCommand{Action: "record", Account: "Shared", Record: integration.Transaction{Date: "2026-04-07", Reference: request, Kind: "expense", Amount: -9000, Currency: "DOP", Counterparty: "Paint shop"}}
	send(admin, purchase, 200)
	if scalar("SELECT count(*)::text FROM finance_journal WHERE evidence='"+request+"' AND owner_delta=-10350") != "1" {
		t.Fatal("approved expense match")
	}
	var chat bytes.Buffer
	archive := zip.NewWriter(&chat)
	for name, body := range map[string]string{"chat.txt": "[23/12/2026, 15:00:12] Rosa: agreed 10%\n12/23/26, 3:05 PM - Maria: invoice.jpg (file attached)", "media/invoice.jpg": "sample attachment"} {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	count := scalar("SELECT count(*)::text FROM chat_messages")
	chatSource := send(admin, financeCommand{Action: "upload", Account: "Shared", Property: casaID, Start: "2026-12-01", End: "2026-12-31", File: chat.Bytes(), Filename: "history.zip"}, 200)
	confirm := financeCommand{Action: "import", Property: casaID, ID: chatSource}
	send(admin, confirm, 409)
	confirm.Participants = map[string]string{"Rosa": other, "Maria": "external"}
	send(admin, confirm, 409)
	confirm.Participants["Rosa"] = owner
	send(admin, confirm, 200)
	if scalar("SELECT count(*)::text FROM finance_participants") != "2" || scalar("SELECT count(*)::text FROM chat_messages") != count {
		t.Fatal("historical participant isolation")
	}
	photo := path + "?source=" + chatSource + "&attachment=invoice.jpg"
	if do("GET", photo, nil, admin, nil, 200).Body.String() != "sample attachment" {
		t.Fatal("lost attachment")
	}
	do("GET", photo, nil, ines, nil, 404)
	do("GET", path+"?source="+chatSource+"&attachment=chat.txt", nil, admin, nil, 404)
	audit := do("GET", path, nil, admin, nil, 200).Body.String()
	if !strings.Contains(audit, "Agreement confirmed") || !strings.Contains(audit, "Owner approved invoice") || !strings.Contains(audit, "Posted · supplies") || strings.Contains(view, "timeline") {
		t.Fatal("timeline visibility")
	}
	if _, err := db.Exec(ctx, "DELETE FROM property_members WHERE property_id=$1 AND user_id=(SELECT id FROM users WHERE email='manager@example.test')", casaID); err != nil {
		t.Fatal(err)
	}
	revoked := do("GET", path, nil, admin, nil, 200).Body.String()
	if strings.Contains(revoked, "pilot.csv") || strings.Contains(revoked, "Owner approved invoice") || strings.Contains(revoked, "live.csv") || strings.Contains(revoked, "WIRE-0") {
		t.Fatal("retained finance access after removal")
	}
	do("GET", path+"?source="+source, nil, admin, nil, 404)
}
