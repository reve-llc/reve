package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/reve-llc/reve/server/agreement"
	"github.com/reve-llc/reve/server/integration"
)

// TestPilotReplay exercises the sample queue size. Exactly 52 deposits lack a
// receipt by construction. This verifies routing, not a real-world match rate.
func TestPilotReplay(t *testing.T) {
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
	admin, ines := login("manager@example.test"), login("ines@example.test")
	var owner string
	if err := db.QueryRow(ctx, "SELECT id FROM users WHERE email='ines@example.test'").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	var seq int
	send := func(key string, c financeCommand) string {
		t.Helper()
		seq++
		c.Operation = fmt.Sprintf("50000000-0000-4000-8000-%012d", seq)
		do("POST", "/api/v1/finance", c, key, nil, 200)
		return c.Operation
	}
	proposal := send(admin, financeCommand{Action: "propose", Property: casaID, Owner: owner, Start: "2026-01-01", Record: integration.Transaction{Currency: "DOP"}, Terms: agreement.Terms{Management: 1000, Support: "Synthetic pilot"}})
	send(ines, financeCommand{Action: "confirm", Property: casaID, ID: proposal})
	send(admin, financeCommand{Action: "rule", Workflow: "bank", Mode: "automatic", Account: "Pilot", Property: casaID})
	_, err := db.Exec(ctx, `WITH inserted AS (INSERT INTO income_receipts(property_id) SELECT $1 FROM generate_series(1,1196) RETURNING id)
 INSERT INTO income_receipt_revisions(receipt_id,version,actor_id,operation_id,amount,currency,received_date,reference,reason)
 SELECT id,1,$2,gen_random_uuid(),2000,'DOP','2026-12-03','PAID-'||row_number() over(),'' FROM inserted`, casaID, owner)
	if err != nil {
		t.Fatal(err)
	}
	var csv strings.Builder
	csv.WriteString("date,reference,currency,counterparty,amount,kind,deduction\n")
	for i := 1; i <= 1248; i++ {
		fmt.Fprintf(&csv, "2026-12-03,PAID-%d,DOP,Guest,1940,booking,60\n", i)
	}
	for round := 1; round <= 2; round++ {
		source := send(admin, financeCommand{Action: "statement", Account: "Pilot", Property: casaID, Start: "2026-12-01", End: "2026-12-31", File: []byte(csv.String()), Filename: "pilot.csv"})
		send(admin, financeCommand{Action: "import", ID: source, Property: casaID})
		var n, p, j, correct int
		if err := db.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE i.posted),count(j.id),
 count(j.id) FILTER(WHERE j.agreement=$1 AND j.fee=20000 AND j.bank=194000
 AND j.deduction=6000 AND j.owner_delta=174000 AND i.source IS NOT NULL)
 FROM finance_items i LEFT JOIN finance_journal j ON j.item=i.id`, proposal).Scan(&n, &p, &j, &correct); err != nil {
			t.Fatal(err)
		}
		if n != 1248 || p != 1196 || j != 1196 || correct != 1196 {
			t.Fatalf("pass %d got %d rows, %d posted, %d journals, %d verified", round, n, p, j, correct)
		}
	}
	do("GET", "/api/v1/finance", nil, admin, nil, 200)
}
