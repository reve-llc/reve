package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

type policyFixture struct {
	*syncFixture
	id, other, manager, owner string
	view                      bookingPolicyView
}

func newPolicyFixture(t *testing.T) *policyFixture {
	f := &policyFixture{syncFixture: newSyncFixture(t)}
	f.id = f.connect(casaID, "Casa Maré")
	f.other = f.connect(villaID, "Villa Jacaranda")
	login := workspaceTestSignIn(t, f.do, f.password)
	f.manager = login("manager@example.test")
	f.owner = login("ines@example.test")
	f.view = f.read(f.id, casaID)
	return f
}

func (f *policyFixture) request(connection, property, key string, body any, status int) *httptest.ResponseRecorder {
	f.t.Helper()
	method := "GET"
	if body != nil {
		method = "POST"
	}
	return f.do(method, "/api/v1/booking/accounts/"+connection+"/policy?propertyId="+property, body, key, map[string]string{"X-Reve-Profile": f.admin}, status)
}

func (f *policyFixture) read(connection, property string) bookingPolicyView {
	f.t.Helper()
	var view bookingPolicyView
	decodeSchedulingResponse(f.t, f.request(connection, property, f.manager, nil, 200), &view)
	return view
}

func (f *policyFixture) change(in bookingPolicyChange, status int) {
	f.t.Helper()
	in.Revision = f.view.Revision
	res := f.request(f.id, casaID, f.manager, in, status)
	if status == 200 {
		f.view = bookingPolicyView{}
		decodeSchedulingResponse(f.t, res, &f.view)
	}
}

func (f *policyFixture) rule(method b.ConnectionMethod, mode string, limit int) bookingPolicyChange {
	return bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpSendMessage, Method: method, Mode: mode, DailyLimit: limit}}
}
func (f *policyFixture) reply(index int, action string, ambiguous bool, want string) {
	f.t.Helper()
	id := fmt.Sprintf("50000000-0000-4000-8000-%012d", index)
	f.change(bookingPolicyChange{Action: action, Body: "Welcome", ID: id, Ambiguous: ambiguous}, 200)
	for _, a := range f.view.Proposals {
		if a.ID == id && a.Outcome == want {
			return
		}
	}
	f.t.Fatalf("want %s for %s, got %+v", want, id, f.view.Proposals)
}

func TestBookingPolicyCostAndAccess(t *testing.T) {
	f := newPolicyFixture(t)
	ctx := t.Context()
	if len(f.view.Choices) != 7 || len(f.view.Routes) != len(b.BookingOperations()) {
		t.Fatal("missing choices", f.view)
	}
	f.request(f.id, villaID, f.manager, nil, 404)
	f.do("POST", "/api/v1/booking/accounts/"+f.id+"/policy?propertyId="+casaID, bookingPolicyChange{Action: "accept", Offer: &f.view.Offer}, f.owner, nil, 403)
	f.change(f.rule(b.ChannelManager, "manual", 0), 409)
	f.change(bookingPolicyChange{Action: "accept"}, 409)
	_, err := f.db.Exec(ctx, `UPDATE booking_methods SET revoked_at=now() WHERE connection_id=$1 AND method='api'`, f.id)
	f.check(err)
	f.view = f.read(f.id, casaID)
	if f.view.Routes[b.OpAvailability].Effective != b.Calendar || f.view.Routes[b.OpReservations].Effective != b.Email {
		t.Fatal(f.view.Routes)
	}
	_, err = f.db.Exec(ctx, `UPDATE booking_methods SET revoked_at=now() WHERE connection_id=$1`, f.id)
	f.check(err)
	f.view = f.read(f.id, casaID)
	for _, op := range []b.Operation{b.OpAvailability, b.OpReservations} {
		if r := f.view.Routes[op]; r.Effective != "" || r.Reason == "" {
			t.Fatal("unexpected fallback", r)
		}
	}
	f.expect("SELECT count(*) FROM booking_mock_replies", 0)
	offer := f.view.Offer
	f.change(bookingPolicyChange{Action: "accept", Offer: &offer}, 200)
	if f.view.Accepted == nil || *f.view.Accepted != offer || f.read(f.other, villaID).Accepted != nil || f.view.Routes[b.OpAvailability].Effective != "" {
		t.Fatal("acceptance activated another route or account")
	}
	f.change(f.rule(b.ChannelManager, "automatic", 3), 200)
	f.reply(1, "propose", false, "confirmed")
	f.expect("SELECT count(*) FROM booking_mock_replies WHERE terms->>'version'='pilot-1'", 1)
	_, err = f.db.Exec(ctx, `UPDATE booking_offer SET amount=amount+1`)
	f.check(err)
	f.reply(2, "propose", false, "escalated")
	f.change(bookingPolicyChange{Action: "accept", Offer: &offer}, 409)
	f.change(bookingPolicyChange{Action: "accept", Offer: &f.view.Offer}, 200)
	f.reply(3, "propose", false, "confirmed")
	f.change(bookingPolicyChange{Action: "revoke"}, 200)
	f.reply(4, "propose", false, "escalated")
	f.expect("SELECT count(*) FROM booking_mock_replies", 2)
	f.expect("SELECT count(*) FROM booking_policy_history WHERE action='accept' AND actor=$1", 2, f.admin)
	f.expect("SELECT count(*) FROM booking_policy_history WHERE connection_id=$1 AND action='rule'", 1, f.id)
	f.request(f.id, casaID, f.manager, bookingPolicyChange{Action: "enable_simulator", Revision: 0}, 409)
	_, err = f.db.Exec(ctx, `DELETE FROM property_members WHERE user_id=$1 AND property_id=$2`, f.admin, casaID)
	f.check(err)
	f.request(f.id, casaID, f.manager, nil, 404)
}

func TestBookingPolicyAutomation(t *testing.T) {
	f := newPolicyFixture(t)
	f.change(bookingPolicyChange{Action: "enable_simulator"}, 200)
	f.change(f.rule(b.Simulation, "manual", 0), 200)
	f.reply(1, "propose", false, "manual")
	f.expect("SELECT count(*) FROM booking_mock_replies", 0)
	f.reply(1, "decide", false, "confirmed")
	f.change(f.rule(b.Simulation, "observation", 0), 200)
	f.reply(2, "propose", false, "observed")
	f.change(bookingPolicyChange{Action: "approve", ID: f.view.Proposals[0].ID}, 409)
	f.change(f.rule(b.Simulation, "assisted", 0), 200)
	f.reply(3, "propose", false, "approval")
	f.expect("SELECT count(*) FROM booking_mock_replies", 1)
	f.reply(3, "approve", false, "confirmed")
	f.reply(3, "approve", false, "confirmed")
	f.reply(4, "propose", false, "approval")
	f.change(f.rule(b.Simulation, "automatic", 0), 400)
	f.change(f.rule(b.Simulation, "automatic", 1), 200)
	f.reply(4, "approve", false, "escalated")
	f.reply(5, "propose", true, "escalated")
	f.reply(6, "propose", false, "confirmed")
	f.reply(6, "propose", false, "confirmed")
	f.reply(7, "propose", false, "escalated")
	f.change(bookingPolicyChange{Action: "disable_simulator"}, 200)
	f.reply(8, "propose", false, "escalated")
	f.expect("SELECT count(*) FROM booking_mock_replies WHERE terms IS NULL", 3)
	f.expect("SELECT count(*) FROM booking_mock_replies WHERE terms IS NOT NULL", 0)
}

func TestBookingPolicyReconcileBeforeSwitch(t *testing.T) {
	f := newPolicyFixture(t)
	f.change(bookingPolicyChange{Action: "enable_simulator"}, 200)
	f.change(f.rule(b.Simulation, "automatic", 3), 200)
	f.reply(1, "propose", false, "confirmed")
	// A simulated provider persisted a receipt but the acknowledgment was lost.
	_, err := f.db.Exec(t.Context(), `UPDATE booking_proposals SET outcome='pending'`)
	f.check(err)
	f.change(bookingPolicyChange{Action: "accept", Offer: &f.view.Offer}, 200)
	f.change(f.rule(b.ChannelManager, "manual", 0), 409)
	f.reply(2, "propose", false, "escalated")
	f.reply(1, "reconcile", false, "confirmed")
	f.change(f.rule(b.ChannelManager, "manual", 0), 200)
	f.expect("SELECT count(*) FROM booking_mock_replies", 1)
	f.do("POST", "/api/v1/booking/accounts", bookingChange{Action: "disconnect", ConnectionID: f.id, Revision: 5}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	f.view = f.read(f.id, casaID)
	if f.view.Accepted != nil || f.view.Simulator || f.view.Routes[b.OpSendMessage].Effective != "" {
		t.Fatal("disconnect retained access")
	}
}

func TestBookingPolicyBrowserApproval(t *testing.T) {
	f := newPolicyFixture(t)
	var ownerID string
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM users WHERE email='ines@example.test'").Scan(&ownerID))
	grant := browserPermission{
		Account: b.BookingAccount{Channel: b.Airbnb, ExternalID: "Casa Maré"}, Owner: ownerID,
		Evidence: "mock", Expires: time.Now().UTC().Add(time.Hour),
		Actions: []b.Operation{b.OpReservations, b.OpOperationStatus, b.OpSendMessage},
	}
	raw, err := json.Marshal(map[string]browserPermission{f.id: grant})
	f.check(err)
	t.Setenv("REVE_BROWSER_PERMISSIONS", string(raw))
	path := "/api/v1/booking/accounts/" + f.id + "/browser"
	task := "/api/v1/booking/browser/" + f.id
	owner := map[string]string{"X-Reve-Profile": ownerID}
	var paired browserState
	decodeSchedulingResponse(t, f.do("POST", path, map[string]any{"action": "authorize", "replies": true}, f.owner, owner, 200), &paired)
	f.do("POST", task, browserReport{Action: "poll"}, paired.Pairing, nil, 200)
	f.change(f.rule(b.Browser, "automatic", 1), 409)
	f.change(f.rule(b.Browser, "assisted", 0), 200)
	f.do("POST", path, map[string]string{"action": "reply", "operation": "40000000-0000-4000-8000-000000000058", "text": "Welcome"}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 409)
	f.reply(1, "propose", false, "approval")
	f.reply(1, "approve", false, "pending")
	f.reply(1, "reconcile", false, "pending")
	var job browserJob
	decodeSchedulingResponse(t, f.do("POST", task, browserReport{Action: "claim"}, paired.Pairing, nil, 200), &job)
	f.do("POST", task, browserReport{Action: "verify", Receipt: &browserReceipt{Operation: job.Operation, Text: job.Text, Account: grant.Account, Thread: "pilot-thread"}}, paired.Pairing, nil, 200)
	f.reply(1, "reconcile", false, "confirmed")
	f.reply(2, "propose", false, "approval")
	f.reply(2, "approve", false, "pending")
	f.do("POST", path, map[string]string{"action": "revoke"}, f.owner, owner, 200)
	f.reply(2, "reconcile", false, "escalated")
}
