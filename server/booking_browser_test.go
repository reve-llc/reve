package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

func TestOwnerBrowser(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	sign := workspaceTestSignIn(t, f.do, f.password)
	admin := sign("manager@example.test")
	owner := sign("ines@example.test")
	villaOwner := sign("elena@example.test")
	profile := func(email string) map[string]string {
		var id string
		f.check(f.db.QueryRow(ctx, "SELECT id FROM users WHERE email=$1", email).Scan(&id))
		return map[string]string{"X-Reve-Profile": id}
	}
	adminHeader := profile("manager@example.test")
	ownerHeader := profile("ines@example.test")
	villaHeader := profile("elena@example.test")
	id := f.connect(casaID, "casa-browser")
	villa := f.connect(villaID, "villa-browser")
	const prefix = "/api/v1/booking/accounts/"
	const task = "/api/v1/booking/browser/"
	path := prefix + id + "/browser"
	authorize := map[string]any{"action": "authorize", "replies": true}
	readOnly := map[string]any{"action": "authorize"}
	grant := browserPermission{
		Account: b.BookingAccount{Channel: b.Airbnb, ExternalID: "casa-browser"}, Owner: ownerHeader["X-Reve-Profile"], Evidence: "Synthetic approval 123", Expires: time.Now().UTC().Add(time.Hour),
		Actions: []b.Operation{b.OpReservations, b.OpOperationStatus, b.OpSendMessage},
	}
	other := grant
	other.Owner = villaHeader["X-Reve-Profile"]
	other.Account.ExternalID = "villa-browser"
	other.Actions = []b.Operation{b.OpReservations}
	permissions := func(p browserPermission) {
		raw, err := json.Marshal(map[string]browserPermission{id: p, villa: other})
		f.check(err)
		t.Setenv("REVE_BROWSER_PERMISSIONS", string(raw))
	}
	state := func() browserState {
		var v browserState
		decodeSchedulingResponse(t, f.do("GET", path, nil, admin, adminHeader, 200), &v)
		if v.Pairing != "" {
			t.Fatal("pairing material returned to Admin")
		}
		return v
	}
	pair := func(connection string, body any, session string, headers map[string]string) string {
		var v browserState
		resp := f.do("POST", prefix+connection+"/browser", body, session, headers, 200)
		decodeSchedulingResponse(t, resp, &v)
		if resp.Header().Get("Cache-Control") != "no-store" || !validToken(v.Pairing) {
			t.Fatal("invalid pairing response")
		}
		return v.Pairing
	}
	run := func(connection, secret string, in browserReport) browserJob {
		var taskResult browserJob
		decodeSchedulingResponse(t, f.do("POST", task+connection, in, secret, nil, 200), &taskResult)
		return taskResult
	}
	t.Setenv("REVE_BROWSER_PERMISSIONS", "")
	if s := state(); s.Health != "restricted" || !strings.Contains(s.Guidance, "provider permission") {
		t.Fatal(s)
	}
	f.do("POST", path, authorize, owner, ownerHeader, 404)
	f.do("POST", prefix+id+"/sync", map[string]string{"action": "rotate", "method": "browser", "kind": "reservation.read"}, admin, adminHeader, 400)
	f.expect("SELECT count(*) FROM booking_methods WHERE method='browser'", 0)

	permissions(grant)
	f.do("POST", path, authorize, admin, adminHeader, 404)
	f.do("POST", path, authorize, villaOwner, villaHeader, 404)
	f.do("POST", prefix+villa+"/browser", authorize, villaOwner, villaHeader, 409)
	secret := pair(id, authorize, owner, ownerHeader)
	var syncStatus struct{ Monitor bookingMonitor }
	decodeSchedulingResponse(t, f.do("GET", prefix+id+"/sync", nil, admin, adminHeader, 200), &syncStatus)
	if expires := syncStatus.Monitor.AccessUntil; expires == nil || expires.Sub(grant.Expires).Abs() > time.Microsecond {
		t.Fatal("paired browser deadline missing")
	}
	key2 := pair(villa, readOnly, villaOwner, villaHeader)
	poll := browserReport{Action: "poll"}
	f.do("POST", task+villa, poll, secret, nil, 401)
	event := browserReport{Action: "read", Events: []bookingObservation{sampleObservation(1)}}
	run(id, secret, event)
	run(id, secret, event)
	run(villa, key2, event)
	run(villa, key2, browserReport{Action: "pause", Reason: "expired"})
	f.do("POST", task+villa, poll, key2, nil, 401)
	if got := run(id, secret, poll); got.Checkpoint != 1 || got.Account != grant.Account {
		t.Fatal(got)
	}
	key2 = pair(villa, readOnly, villaOwner, villaHeader)
	if got := run(villa, key2, poll); got.Checkpoint != 1 {
		t.Fatal(got)
	}
	run(villa, key2, event)
	f.check(runSchedules(ctx, f.db, time.Now().UTC()))
	f.expect("SELECT count(*) FROM booking_sync_stays", 2)
	f.expect("SELECT count(*) FROM booking_outbox WHERE operation='event.acknowledge' AND state='confirmed'", 2)

	const op = "40000000-0000-4000-8000-000000000003"
	reply := map[string]string{"action": "reply", "operation": op, "text": "Welcome"}
	f.do("POST", prefix+villa+"/browser", reply, admin, adminHeader, 404)
	f.do("POST", path, reply, admin, adminHeader, 200)
	f.do("POST", path, reply, admin, adminHeader, 200)
	claim := browserReport{Action: "claim"}
	if got := run(id, secret, claim); got.Action != "send" || got.Operation != op || got.Text != "Welcome" {
		t.Fatal(got)
	}
	if s := state(); s.Uncertain != 1 || s.Confirmed != 0 || s.Health != "healthy" {
		t.Fatal(s)
	}
	f.check(runSchedules(ctx, f.db, time.Now().UTC()))
	_, err := f.db.Exec(ctx, "UPDATE booking_outbox SET available=now() WHERE id=$1", op)
	f.check(err)
	if got := run(id, secret, claim); got.Action != "verify" || got.Operation != op {
		t.Fatal(got)
	}
	receipt := browserReport{Action: "verify", Receipt: &browserReceipt{Account: grant.Account, Thread: "pilot-thread", Operation: op, Text: "Wrong"}}
	f.do("POST", task+id, receipt, secret, nil, 409)
	receipt.Receipt.Text = "Welcome"
	run(id, secret, receipt)
	if s := state(); s.Uncertain != 0 || s.Confirmed != 1 || s.LastSuccess == nil || s.LastAction != "message.send" {
		t.Fatal(s)
	}
	f.expect("SELECT count(*) FROM booking_delivery_history WHERE operation_id=$1 AND outcome='send'", 1, op)
	// Verification has a finite retry budget. A fresh pairing can check
	// uncertain replies but cannot send them or revive queued work.
	reply["operation"] = "40000000-0000-4000-8000-000000000004"
	f.do("POST", path, reply, admin, adminHeader, 200)
	if got := run(id, secret, claim); got.Action != "send" {
		t.Fatal(got)
	}
	for n := 1; n <= bookingRetryLimit; n++ {
		_, err = f.db.Exec(ctx, "UPDATE booking_outbox SET available=now() WHERE id=$1", reply["operation"])
		f.check(err)
		got := run(id, secret, claim)
		if n < bookingRetryLimit && got.Action != "verify" || n == bookingRetryLimit && got.Action != "idle" {
			t.Fatal(n, got)
		}
	}
	if s := state(); s.Review != 1 {
		t.Fatal(s)
	}
	reply["operation"] = "40000000-0000-4000-8000-000000000005"
	f.do("POST", path, reply, admin, adminHeader, 409)
	// Simulate an unsent operation that predates the routing policy.
	_, err = f.db.Exec(ctx, `INSERT INTO booking_outbox(id,browser_id,operation,reply) VALUES($1,$2,'message.send',$3)`, reply["operation"], id, reply["text"])
	f.check(err)
	var rev int64
	f.check(f.db.QueryRow(ctx, "SELECT revision FROM booking_connections WHERE id=$1", id).Scan(&rev))
	f.do("POST", "/api/v1/booking/accounts", bookingChange{Action: "disconnect", ConnectionID: id, Revision: rev}, admin, adminHeader, 200)
	f.do("POST", task+id, poll, secret, nil, 401)
	f.expect("SELECT COUNT(*) FROM booking_browsers WHERE connection_id=$1 AND secret_hash IS NULL", 1, id)
	secret = pair(id, authorize, owner, ownerHeader)
	if got := run(id, secret, claim); got.Action != "idle" {
		t.Fatal(got)
	}
	if s := state(); s.Review != 1 || s.Held != 1 {
		t.Fatal(s)
	}
	f.do("POST", path, map[string]string{"action": "recheck"}, admin, adminHeader, 200)
	if got := run(id, secret, claim); got.Action != "verify" || got.Operation == reply["operation"] {
		t.Fatal(got)
	}
	// A changed policy cannot silently widen or revive existing consent.
	limited := grant
	limited.Actions = []b.Operation{b.OpReservations}
	permissions(limited)
	f.do("POST", task+id, poll, secret, nil, 401)
	if s := state(); s.Health != "expired" {
		t.Fatal(s)
	}
	secret = pair(id, readOnly, owner, ownerHeader)
	f.do("POST", path, reply, admin, adminHeader, 404)
	f.do("POST", path, map[string]string{"action": "revoke"}, owner, ownerHeader, 200)
	f.do("POST", task+id, poll, secret, nil, 401)
	if s := state(); s.Health != "revoked" {
		t.Fatal(s)
	}
	// A same-property change still replaces the physical assignment.
	// Consent on the old unit cannot authorize the replacement.
	secret = pair(id, readOnly, owner, ownerHeader)
	var key string
	f.check(f.db.QueryRow(ctx, `SELECT c.revision,l.id FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id WHERE c.id=$1`, id).Scan(&rev, &key))
	move := bookingChange{ConnectionID: id, Action: "preview", Revision: rev, Key: key, PropertyID: casaID, NewUnit: "Other room"}
	var preview bookingDirectory
	decodeSchedulingResponse(t, f.do("POST", "/api/v1/booking/accounts", move, admin, adminHeader, 200), &preview)
	move.Action, move.PreviewID = "confirm", preview.Preview.ID
	f.do("POST", "/api/v1/booking/accounts", move, admin, adminHeader, 200)
	f.do("POST", task+id, poll, secret, nil, 401)
	f.do("POST", task+villa, poll, key2, nil, 200)
	_, err = f.db.Exec(ctx, "DELETE FROM property_members WHERE property_id=$1 AND user_id=$2", villaID, other.Owner)
	f.check(err)
	f.do("POST", task+villa, poll, key2, nil, 401)
}
