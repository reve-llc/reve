package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/reconciliation"
)

type stockDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (r *stockDeadlineRecorder) SetReadDeadline(t time.Time) error {
	r.deadline = t
	return nil
}

func TestStockUploadDeadline(t *testing.T) {
	for _, family := range []string{"stock", "fulfillment"} {
		recorder := &stockDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequest("POST", "/api/v1/"+family, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		start := time.Now()
		(&app{}).stockEndpoint(family)(recorder, req, user{Role: "worker"})
		if recorder.deadline.Before(start.Add(2 * time.Minute)) {
			t.Errorf("%s did not extend the read deadline for photos", family)
		}
	}
}

func TestStockLifecycle(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	pass := token()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(migrate(ctx, db))
	check(seed(ctx, db, pass))
	handler := (&app{db: db, objects: &testStore{}}).handler()
	do := workspaceTestRequester(t, handler)
	login := workspaceTestSignIn(t, do, pass)
	admin, worker, owner := login("manager@example.test"), login("mateo@example.test"), login("ines@example.test")
	const stock = "/api/v1/stock"
	const queue = "/api/v1/fulfillment"
	const cash = "/api/v1/pocket-money"
	const day = "/api/v1/workday"
	var seq int
	id := func() string { seq++; return fmt.Sprintf("ae000000-0000-4000-8000-%012x", seq) }
	get := func(path, user string) []stockRow {
		t.Helper()
		var rows []stockRow
		decodeSchedulingResponse(t, do("GET", path, nil, user, nil, 200), &rows)
		return rows
	}
	run := func(path, user, action, match string, values ...string) stockCommand {
		t.Helper()
		rows := get(path, user)
		for _, r := range rows {
			if !strings.Contains(r.Title, match) && r.Subject != match {
				continue
			}
			for _, a := range r.Actions {
				if a.Action != action {
					continue
				}
				c := stockCommand{casaID, r.Revision, id(), r.Subject, action, map[string]string{}}
				for _, f := range a.Fields {
					c.Values[f.Key] = f.Value
				}
				for i := 0; i < len(values); i += 2 {
					c.Values[values[i]] = values[i+1]
				}
				do("POST", path, c, user, nil, 200)
				do("POST", path, c, user, nil, 200)
				return c
			}
		}
		t.Fatalf("missing action %s for %s in %+v", action, match, rows)
		return stockCommand{}
	}
	var person string
	check(db.QueryRow(ctx, "SELECT id FROM users WHERE role='worker' AND email='mateo@example.test'").Scan(&person))
	var manager string
	check(db.QueryRow(ctx, "SELECT id FROM users WHERE role='manager'").Scan(&manager))
	run(stock, admin, "setup", casaID)
	run(stock, admin, "join", casaID, "property", villaID)
	run(stock, admin, "room", casaID, "name", "Central", "sites", casaID+","+villaID, "staff", person+","+manager)
	run(cash, admin, "open", casaID, "person", person, "amount", "3500")
	run(cash, admin, "open", casaID, "person", person, "currency", "USD")
	run(cash, admin, "rule", casaID, "max", "5", "explain", "Optional", "review", "Automatic", "restriction", "None")
	run(cash, admin, "card", casaID, "person", person, "reference", "Office", "last", "1234")
	do("GET", cash, nil, owner, nil, 404)
	visitPath := "/api/v1/jobs/" + casaJob + "/visit"
	arrival := visitAction{ID: id(), Kind: "arrival", At: time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Millisecond)}
	hold := do("POST", visitPath, arrival, worker, nil, 409)
	if !strings.Contains(hold.Body.String(), "workday_hold") {
		t.Errorf("missing temporary workday code: %s", hold.Body)
	}
	if len(get(day, worker)) != 2 {
		t.Fatal("one declaration per currency")
	}
	run(day, worker, "declare", "", "amount", "3499")
	run(day, worker, "confirm", "")
	if len(get(day, worker)) != 0 {
		t.Fatal("duplicate day")
	}
	do("POST", visitPath, arrival, worker, nil, 200)
	do("POST", visitPath, arrival, worker, nil, 200)
	arrival.ID = id()
	if strings.Contains(do("POST", visitPath, arrival, worker, nil, 409).Body.String(), "workday_hold") {
		t.Error("duplicate visit treated as temporary")
	}
	var balance int64
	check(db.QueryRow(ctx, "SELECT sum(amount)::bigint FROM cash_ledger").Scan(&balance))
	if balance != 349900 {
		t.Fatal(balance)
	}
	const instructions = "Buy · Reserved · ضعها في الدرج"
	for _, i := range []struct{ name, qty, available string }{{"Toilet paper", "6", "4"}, {"Spoon", "8", "0"}} {
		item := run(stock, admin, "item", casaID, "name", i.name, "instructions", instructions, "placement", "Separate step")
		run(stock, admin, "bin", "Central", "item", item.Operation, "opening", i.available, "limit", "300")
		run(stock, admin, "target", casaID, "item", item.Operation, "location", "Main", "expected", i.qty, "found", i.qty)
	}
	if len(get(queue, worker)) > 0 {
		t.Fatal("disabled")
	}
	run(stock, admin, "enable", casaID)
	var version checklistVersion
	decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{"title": "Check readiness", "serviceType": "Guest check-in", "steps": []checklistStep{{Title: "Inspect entry", RequiredEvidence: []string{"photo"}}}}, admin, nil, 201), &version)
	start := time.Now().UTC().Add(120 * time.Hour).Truncate(time.Minute)
	visit := getScheduledJob(t, do("POST", "/api/v1/jobs", scheduleJobRequest{Title: "Check-in", PropertyID: casaID, WorkerID: person, ChecklistVersionID: version.ID, AccessStart: start, AccessEnd: start.Add(time.Hour), ScheduledAt: &start, CheckinMode: "self"}, admin, nil, 201))
	path := stock + "?job=" + visit.ID
	targets := get(path, worker)
	var counts []string
	for _, r := range targets {
		for _, a := range r.Actions {
			for _, f := range a.Fields {
				if len(f.LabelParts) != 2 || f.LabelParts[0].Label != "" || f.LabelParts[1] != (stockPart{Label: "Expected", Number: f.Value}) || f.Label != f.LabelParts[0].Text+" · Expected "+f.Value {
					t.Fatalf("count labels and legacy text disagree: %+v", f)
				}
				n := "2"
				if strings.Contains(f.Label, "Spoon") {
					n = "7"
				}
				counts = append(counts, f.Key, n)
			}
		}
	}
	run(path, worker, "count", visit.ID, counts...)
	run(stock, admin, "correct", "Spoon", "found", "7", "reason", "Recount")
	var reported jobWork
	decodeSchedulingResponse(t, do("POST", "/api/v1/jobs/"+visit.ID+"/supplies", supplyAction{ID: id(), Kind: "supplies", Items: []supplyItem{{Name: "Spoon", Quantity: 1}}}, worker, nil, 200), &reported)
	var target string
	check(db.QueryRow(ctx, `SELECT t.id FROM stock_targets t JOIN stock_catalog i ON i.id=t.item WHERE t.property=$1 AND i.name='Spoon'`, casaID).Scan(&target))
	run(stock, admin, "link", reported.Supplies.Claims[0].ID, "target", target)
	for _, actor := range []string{admin, worker} {
		var linked jobWork
		decodeSchedulingResponse(t, do("GET", "/api/v1/jobs/"+visit.ID+"/work", nil, actor, nil, 200), &linked)
		if c := linked.Supplies.Claims[0]; !c.InventoryLinked || c.AssignedHere || c.Linked || c.Resolution != "" {
			t.Fatalf("unexpected inventory status: %+v", c)
		}
	}
	assigned := get(queue, worker)
	if len(assigned) != 2 {
		t.Fatal(assigned)
	}
	for _, row := range assigned {
		if !strings.Contains(row.Detail, instructions) || !slices.Contains(row.DetailParts, stockPart{Text: instructions}) {
			t.Fatalf("stock instructions must remain verbatim in both responses: %+v", row)
		}
		if !slices.Contains(row.DetailParts, stockPart{Label: "Buy"}) && !slices.Contains(row.DetailParts, stockPart{Label: "Deliver"}) {
			t.Fatalf("missing task stage: %+v", row.DetailParts)
		}
	}
	complete := func(want bool) {
		t.Helper()
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return checkStockCompletion(ctx, tx, visit.ID, 1) })
		if (err == nil) != want {
			t.Fatal(err, want)
		}
	}
	complete(true)
	run(stock, admin, "policy", "Spoon", "hold", "Hold", "deadline", "urgent")
	complete(false)
	// An urgent target follows changes and cancellations of a reservation.
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(ctx, q, args...); check(err) }
	exec("INSERT INTO booking_connections(id,manager_id,simulated,channel,external_id) VALUES($1,$2,true,'test','stock')", casaID, manager)
	exec("INSERT INTO booking_units(id,property_id,name) VALUES($1,$1,'Home')", casaID)
	exec("INSERT INTO booking_sync_stays VALUES($1,$1,$1,'stock','reservation.read',1,current_date,current_date+3,'confirmed')", casaID)
	due := func() time.Time {
		var got time.Time
		check(db.QueryRow(ctx, "SELECT effective_due FROM stock_schedule WHERE deadline='urgent'").Scan(&got))
		return got
	}
	first := due()
	exec("UPDATE booking_sync_stays SET arrival=arrival+1,revision=2 WHERE id=$1", casaID)
	if !due().Equal(first.Add(24 * time.Hour)) {
		t.Fatal(first, due())
	}
	exec("UPDATE booking_sync_stays SET state='cancelled',revision=3 WHERE id=$1", casaID)
	if !due().Equal(start) {
		t.Fatal("expected scheduled check-in after cancellation", due())
	}
	run(stock, admin, "policy", "Toilet", "deadline", "strict", "due", "2020-01-01 15:00")
	check(stockAlerts(ctx, db))
	check(stockAlerts(ctx, db))
	var count int
	check(db.QueryRow(ctx, "SELECT count(*) FROM notifications WHERE kind='stock_overdue'").Scan(&count))
	if count != 1 {
		t.Fatal("deadline alert", count)
	}
	run(stock, admin, "except", "Spoon", "reason", "Spare in dining room")
	complete(true)
	// Two concurrent claims on the same revision can only reserve one slice.
	var task stockRow
	for _, r := range get(queue, worker) {
		if strings.Contains(r.Title, "Toilet") {
			task = r
		}
	}
	outcomes := make(chan int, 2)
	for _, who := range []string{worker, admin} {
		cmd := stockCommand{casaID, task.Revision, id(), task.Subject, "claim", map[string]string{"quantity": "2"}}
		body, _ := json.Marshal(cmd)
		go func() {
			req := httptest.NewRequest("POST", queue, bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+who)
			req.Header.Set("Content-Type", "application/json")
			resp := httptest.NewRecorder()
			handler.ServeHTTP(resp, req)
			outcomes <- resp.Code
		}()
	}
	statuses := []int{<-outcomes, <-outcomes}
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{200, 409}) {
		t.Fatal(statuses)
	}
	c := run(queue, admin, "assign", task.Subject, "quantity", "2", "actor", person)
	c.Operation = id()
	do("POST", queue, c, admin, nil, 409)
	c.Revision++
	c.Action = "collect"
	delete(c.Values, "actor")
	do("POST", queue, c, worker, nil, 409)
	run(queue, worker, "start", "Toilet")
	run(queue, worker, "collect", "Toilet")
	run(queue, worker, "return", "Toilet", "reason", "Wrong bundle")
	for range 2 {
		run(queue, worker, "claim", "Toilet", "quantity", "2")
		for _, a := range []string{"start", "collect", "depart", "deliver", "place"} {
			run(queue, worker, a, "Toilet")
		}
	}
	run(queue, worker, "claim", "Spoon")
	run(queue, worker, "cancel", "Spoon", "reason", "Shop shut")
	run(queue, worker, "claim", "Spoon")
	run(queue, worker, "start", "Spoon")
	var method string
	check(db.QueryRow(ctx, "SELECT id FROM cash_accounts WHERE currency='DOP'").Scan(&method))
	run(queue, worker, "purchase", "Spoon", "method", method, "cost", "22", "vendor", "Store", "photo", base64.StdEncoding.EncodeToString(evidenceJPEG(t, color.White)))
	run(queue, admin, "match", "Store", "amount", "22", "reference", "Cash-018")
	run(queue, admin, "spending", "Spoon")
	var spending string
	check(db.QueryRow(ctx, "SELECT spending FROM stock_permissions").Scan(&spending))
	// A linked owner must not approve the purchaser's own issue.
	linkedOwner := id()
	exec("INSERT INTO users(id,name,role,login_id) VALUES($1,'Mateo','owner',$2)", linkedOwner, person)
	exec("INSERT INTO property_members VALUES($1,$2)", casaID, linkedOwner)
	do("POST", "/api/v1/spending-requests/"+spending+"/decision", spendingDecision{OperationID: id(), Decision: "approved"}, worker, map[string]string{"X-Reve-Context": linkedOwner, "X-Reve-Profile": linkedOwner}, 409)
	do("POST", "/api/v1/spending-requests/"+spending+"/decision", spendingDecision{OperationID: id(), Decision: "approved"}, owner, nil, 200)
	run(queue, worker, "claim", "Spoon")
	for _, a := range []string{"start", "collect", "depart", "deliver", "place"} {
		run(queue, worker, a, "Spoon")
	}
	if slices.ContainsFunc(get(queue, worker), func(r stockRow) bool { return r.Section != "Supply alerts" }) {
		t.Fatal(get(queue, worker))
	}
	var valid bool
	check(db.QueryRow(ctx, `SELECT (SELECT count(*) FROM stock_issues)=1 AND (SELECT sum(amount) FROM cash_ledger)=347700 AND (SELECT sum(amount) FROM finance_items)=-2200 AND NOT EXISTS(SELECT FROM worker_reimbursements) AND NOT EXISTS(SELECT FROM stock_targets WHERE expected<>found)`).Scan(&valid))
	if !valid {
		t.Fatal("incorrect allocation")
	}

	// Publish the storage account exactly as selected from Reports.
	var issue, account, date, ownerID string
	check(db.QueryRow(ctx, "SELECT id,account,booked::text FROM finance_items").Scan(&issue, &account, &date))
	check(db.QueryRow(ctx, "SELECT id FROM users WHERE email='ines@example.test'").Scan(&ownerID))
	termsID := id()
	do("POST", "/api/v1/finance", financeCommand{Operation: termsID, Action: "propose", Property: casaID, Owner: ownerID, Start: date, Record: integration.Transaction{Currency: "DOP"}, Terms: agreement.Terms{Support: "Signed"}}, admin, nil, 200)
	do("POST", "/api/v1/finance", financeCommand{Operation: id(), Action: "confirm", Property: casaID, ID: termsID}, owner, nil, 200)
	do("POST", "/api/v1/finance", financeCommand{Operation: id(), Action: "post", ID: issue, Parts: []reconciliation.Split{{Property: casaID, Owner: ownerID, Category: "Supplies", Evidence: spending, Percent: 10000}}}, admin, nil, 200)
	do("POST", "/api/v1/finance", financeCommand{Operation: id(), Action: "close", Account: account, End: date, Note: "Storage", Record: integration.Transaction{Amount: -2200, Currency: "DOP"}}, admin, nil, 200)

	// A second purchase uses a company card and leaves cash untouched.
	run(stock, admin, "correct", "Spoon", "found", "7", "reason", "second visit")
	run(queue, worker, "claim", "Spoon")
	run(queue, worker, "start", "Spoon")
	var card string
	check(db.QueryRow(ctx, "SELECT id FROM company_cards").Scan(&card))
	run(queue, worker, "purchase", "Spoon", "method", card, "cost", "19", "vendor", "Station", "photo", base64.StdEncoding.EncodeToString(evidenceJPEG(t, color.Black)))
	check(db.QueryRow(ctx, "SELECT sum(amount)::bigint FROM cash_ledger").Scan(&balance))
	run(queue, admin, "match", "Station", "amount", "19", "reference", "Card-019")
	if balance != 347700 {
		t.Fatal(balance)
	}
	var receipt string
	check(db.QueryRow(ctx, "SELECT receipt FROM stock_purchases WHERE card IS NOT NULL").Scan(&receipt))
	do("GET", "/api/v1/stock/photos/"+receipt, nil, admin, nil, 200)
	do("GET", "/api/v1/stock/photos/"+receipt, nil, owner, nil, 404)
	do("GET", "/api/v1/media/"+receipt, nil, owner, nil, 404)
	// A linked Admin cannot approve their own cash discrepancy.
	invite, err := issueInvitation(ctx, db, "mateo@example.test", "manager", casaID, nil)
	check(err)
	do("POST", "/api/v1/invitations/accept", map[string]string{"token": invite.Token, "password": pass}, "", nil, 204)
	var linked string
	check(db.QueryRow(ctx, "SELECT id FROM users WHERE role='manager' AND login_id=$1", person).Scan(&linked))
	exec("INSERT INTO property_members VALUES($1,$2)", villaID, linked)
	headers := map[string]string{"X-Reve-Context": linked, "X-Reve-Profile": linked}
	run(cash, admin, "open", casaID, "person", person, "currency", "EUR")
	run(cash, admin, "rule", casaID, "currency", "EUR", "max", "100", "restriction", "Suspend work")
	decl := run(day, worker, "declare", "", "amount", "12", "reason", "Float")
	do("POST", "/api/v1/jobs", map[string]string{}, worker, headers, 409)
	charge := id()
	exec(`INSERT INTO finance_journal(id,item,operation,property_id,owner_id,category,evidence,bank,deduction,rate,fee,owner_delta)
		SELECT $1,id,operation,$2,$3,'expense','Receipt',amount,0,0,0,amount FROM finance_items`, charge, casaID, linkedOwner)
	note := financeCommand{Operation: id(), Action: "discuss", ID: charge, Property: casaID, Note: "What did we buy?"}
	do("POST", "/api/v1/finance", note, worker, headers, 409)
	var other []stockRow
	decodeSchedulingResponse(t, do("GET", day, nil, worker, headers, 200), &other)
	if len(other) != 0 {
		t.Fatal("linked profile must share confirmation")
	}
	review := stockCommand{casaID, decl.Revision + 1, id(), decl.Operation, "review", map[string]string{"decision": "Adjust", "reason": "Checked"}}
	do("POST", cash, review, worker, headers, 409)
	run(cash, admin, "review", decl.Operation, "decision", "Adjust", "reason", "Verified")
	check(checkWorkday(ctx, db, person, true))
	run(cash, admin, "open", casaID, "person", person, "currency", "CAD")
	run(day, worker, "declare", "", "amount", "12", "reason", "Float")
	do("POST", "/api/v1/finance", note, worker, headers, 200)
	blocked := do("POST", "/api/v1/finance", financeCommand{Operation: id(), Action: "evidence", ID: charge}, worker, headers, 409)
	if !strings.Contains(blocked.Body.String(), "workday_hold") {
		t.Error("spending restriction did not apply to a finance change")
	}
	if _, err := db.Exec(ctx, "DELETE FROM stock_movements WHERE operation=$1", decl.Operation); err == nil {
		t.Fatal("movement history changed")
	}
}
