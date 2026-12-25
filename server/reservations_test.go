package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

type reservationFixture struct {
	*policyFixture
	unit, ownerID string
}

func newReservationFixture(t *testing.T) *reservationFixture {
	f := &reservationFixture{policyFixture: newPolicyFixture(t)}
	f.check(f.db.QueryRow(t.Context(), `SELECT id FROM users WHERE email='ines@example.test'`).Scan(&f.ownerID))
	f.change(bookingPolicyChange{Action: "enable_simulator"}, 200)
	for _, op := range []b.Operation{b.OpCreateReservation, b.OpAcceptReservation, b.OpDeclineReservation, b.OpCancelReservation, b.OpModifyReservation} {
		f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: op, Method: b.Simulation, Mode: "automatic", DailyLimit: 20}}, 200)
	}
	v := f.calendar(casaID)
	if len(v.Accounts) != 1 || len(v.Units) != 1 || !v.Accounts[0].Simulator {
		t.Fatalf("calendar setup: %+v", v)
	}
	f.unit = v.Units[0].ID
	return f
}
func reservationPath(property string) string {
	return "/api/v1/properties/" + property + "/reservations"
}
func (f *reservationFixture) calendar(property string) reservationCalendar {
	var v reservationCalendar
	decodeSchedulingResponse(f.t, f.do("GET", reservationPath(property), nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &v)
	return v
}
func reservationID(index int) string { return fmt.Sprintf("71000000-0000-4000-8000-%012d", index) }
func (f *reservationFixture) act(index int, action string, c reservationCommand, status int) {
	f.t.Helper()
	if c.UnitID == "" {
		c.UnitID = f.unit
	}
	f.do("POST", reservationPath(casaID), reservationChange{ID: reservationID(index), ConnectionID: f.id, Action: action, Command: c},
		f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
}
func newInquiry(ref string) reservationCommand {
	return reservationCommand{Kind: "inquire", Reference: ref, Thread: "thread-" + ref, Guest: "Guest " + ref, Arrival: "2027-05-01", Departure: "2027-05-05"}
}
func (f *reservationFixture) startRequest(index int, ref string) reservationCommand {
	f.t.Helper()
	f.act(index, "propose", newInquiry(ref), 200)
	until := time.Now().Add(time.Hour)
	f.act(index+1, "propose", reservationCommand{Kind: "request", Target: reservationID(index), Revision: 1, ExpiresAt: &until}, 200)
	return reservationCommand{Kind: "accept", Target: reservationID(index), Revision: 2}
}

func TestReservationLifecycleAndRedelivery(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	accept := f.startRequest(1, "ABC")
	f.act(3, "propose", accept, 200)
	f.act(3, "propose", accept, 200)
	for _, method := range []b.ConnectionMethod{b.OfficialAPI, b.Calendar, b.Email} {
		e := sampleObservation(1)
		if method == b.Calendar {
			e.State = "blocked"
		}
		f.stage(f.id, method, e)
	}
	f.check(runBookingSync(ctx, f.db, time.Now()))
	v := f.calendar(casaID)
	if len(v.Stays) != 1 || len(v.Inquiries) != 1 || v.Inquiries[0].StayID == nil || *v.Inquiries[0].StayID != v.Stays[0].ID ||
		v.Inquiries[0].Thread != "thread-ABC" || v.Inquiries[0].State != "converted" || v.Stays[0].Conflict {
		t.Fatalf("inquiry link: %+v", v)
	}
	// Lost responses can be retried even after both inbound actions advanced.
	f.act(1, "propose", newInquiry("ABC"), 200)
	f.act(1, "propose", newInquiry("different"), 409)
	f.act(2, "propose", reservationCommand{Kind: "request", Target: reservationID(1), Revision: 1, ExpiresAt: v.Inquiries[0].ExpiresAt}, 200)
	changedExpiry := time.Now().Add(time.Hour * 4)
	f.act(2, "propose", reservationCommand{Kind: "request", Target: reservationID(1), Revision: 1, ExpiresAt: &changedExpiry}, 409)
	stay := v.Stays[0].ID
	f.expect("SELECT count(*) FROM booking_sync_events WHERE stay_id=$1", 3, stay)
	f.expect("SELECT count(*) FROM booking_reservation_events WHERE kind='confirmed'", 1)
	f.expect("SELECT count(*) FROM booking_inquiry_events", 3)

	move := reservationCommand{Kind: "modify", Target: stay, Revision: 1, Arrival: "2027-05-01", Departure: "2027-05-06"}
	f.act(4, "propose", move, 200)
	f.act(4, "propose", move, 200)
	f.act(5, "propose", move, 409)
	update := sampleObservation(2)
	update.Departure = move.Departure
	f.stage(f.id, b.OfficialAPI, update)
	block := sampleObservation(2)
	block.RecordID, block.Reference, block.State, block.Arrival = "independent", "", "blocked", "2027-05-04"
	f.stage(f.id, b.Calendar, block)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	v = f.calendar(casaID)
	if len(v.Stays) != 2 || !v.Stays[0].Conflict || !v.Stays[1].Conflict || v.Stays[1].Kind != "availability.read" {
		t.Fatal(v.Stays)
	}
	f.act(6, "propose", reservationCommand{Kind: "cancel", Revision: 2, Target: stay}, 200)
	older := sampleObservation(3)
	older.Revision = 1
	reopen := sampleObservation(4)
	f.stage(f.id, b.OfficialAPI, older, reopen)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	v = f.calendar(casaID)
	if v.Stays[0].State != "cancelled" || v.Stays[0].Conflict || v.Stays[1].State != "blocked" || v.Stays[1].Conflict {
		t.Fatal(v.Stays)
	}
	f.expect("SELECT count(*) FROM booking_reservation_events", 3)
	f.expect("SELECT count(*) FROM booking_reservation_events WHERE revision=2 AND kind='modified' AND departure='2027-05-06'", 1)
	f.expect("SELECT count(*) FROM booking_reservation_events WHERE revision=3 AND kind='cancelled'", 1)
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result IN ('stale','review')", 2)
	create := newInquiry("hold")
	create.Kind = "create"
	f.act(7, "propose", create, 409)
	create.Departure = "2027-05-04"
	f.act(8, "propose", create, 200)
}

func TestReservationRequestExpiryAndTerminalStates(t *testing.T) {
	f := newReservationFixture(t)
	decline := f.startRequest(10, "decline")
	decline.Kind = "decline"
	f.act(12, "propose", decline, 200)
	accept := f.startRequest(13, "expire")
	f.check(expireBookingRequests(t.Context(), f.db, time.Now().Add(2*time.Hour)))
	f.act(15, "propose", accept, 409)
	f.expect("SELECT count(*) FROM booking_inquiries WHERE state IN ('declined','expired')", 2)
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	f.expect("SELECT count(*) FROM booking_reservation_events", 0)

	create := newInquiry("absent")
	create.Kind = "create"
	f.act(16, "propose", create, 200)
	id := f.calendar(casaID).Stays[0].ID
	f.act(17, "propose", reservationCommand{Kind: "complete", Target: id, Revision: 1}, 409)
	f.act(18, "propose", reservationCommand{Kind: "no_show", Target: id, Revision: 1}, 200)
	f.act(19, "propose", reservationCommand{Kind: "check_in", Target: id, Revision: 2}, 409)
	create = newInquiry("present")
	create.Kind = "create"
	f.act(20, "propose", create, 200)
	for _, stay := range f.calendar(casaID).Stays {
		if stay.ID != id {
			f.act(21, "propose", reservationCommand{Kind: "check_in", Target: stay.ID, Revision: 1}, 200)
			f.act(22, "propose", reservationCommand{Kind: "no_show", Target: stay.ID, Revision: 2}, 409)
			f.act(23, "propose", reservationCommand{Kind: "complete", Target: stay.ID, Revision: 2}, 200)
		}
	}
	f.expect("SELECT count(*) FROM booking_reservation_events WHERE state='no_show' AND stay_id=$1", 1, id)
	f.expect("SELECT count(*) FROM booking_reservation_events WHERE state IN ('active','completed') AND stay_id<>$1", 2, id)
}

func TestReservationAccessConflictAndApproval(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	request := f.startRequest(30, "ABC")
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Method: b.Simulation, Mode: "assisted", Operation: b.OpAcceptReservation}}, 200)
	f.act(32, "propose", request, 200)
	if v := f.calendar(casaID); len(v.Stays) != 0 || len(v.Decisions) != 1 || v.Decisions[0].Outcome != "approval" {
		t.Fatal(v)
	}
	f.act(32, "approve", reservationCommand{Kind: "accept"}, 200)
	f.act(32, "approve", reservationCommand{Kind: "accept"}, 200)
	f.expect("SELECT count(*) FROM booking_reservation_receipts", 1)
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Method: b.Simulation, Mode: "manual", Operation: b.OpCancelReservation}}, 200)
	stay := f.calendar(casaID).Stays[0]
	f.act(33, "propose", reservationCommand{Kind: "cancel", Target: stay.ID, Revision: 1}, 200)
	changed := sampleObservation(1)
	changed.Departure, changed.Revision = "2027-05-07", 2
	f.stage(f.id, b.OfficialAPI, changed)
	f.request(f.other, villaID, f.manager, bookingPolicyChange{Action: "enable_simulator"}, 200)
	villaUnit := f.calendar(villaID).Units[0].ID
	for i, ref := range []string{"ABC", "guestB"} {
		lead := newInquiry(ref)
		lead.UnitID = villaUnit
		f.do("POST", reservationPath(villaID), reservationChange{ID: reservationID(40 + i), ConnectionID: f.other, Action: "propose", Command: lead},
			f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	}
	one, two := sampleObservation(1), sampleObservation(2)
	two.RecordID, two.Reference = "other", "guestB"
	f.stage(f.other, b.OfficialAPI, one, two)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	f.act(33, "decide", reservationCommand{Kind: "cancel"}, 409)
	f.act(33, "decline", reservationCommand{Kind: "cancel"}, 200)
	villa := f.calendar(villaID)
	if len(villa.Inquiries) != 2 || villa.Inquiries[0].StayID == nil || villa.Inquiries[1].StayID == nil {
		t.Fatal(villa.Inquiries)
	}
	if len(villa.Stays) != 2 || !villa.Stays[0].Conflict || !villa.Stays[1].Conflict {
		t.Fatal(villa.Stays)
	}
	forged := newInquiry("foreign")
	forged.UnitID = villa.Units[0].ID
	f.act(34, "propose", forged, 404)
	f.act(35, "propose", reservationCommand{Kind: "modify", Target: villa.Stays[0].ID, Revision: 1, Arrival: one.Arrival, Departure: one.Departure}, 409)
	header := map[string]string{"X-Reve-Profile": f.ownerID}
	f.do("GET", reservationPath(villaID), nil, f.owner, header, 404)
	f.do("POST", reservationPath(casaID), reservationChange{}, f.owner, header, 403)
	response := f.do("GET", reservationPath(casaID), nil, f.owner, header, 200)
	for _, secret := range []string{"thread-ABC", "Guest ABC", "ABC", f.id, "decisions", "accounts", "inquiries"} {
		if strings.Contains(response.Body.String(), secret) {
			t.Fatal(response.Body.String())
		}
	}
	if !strings.Contains(response.Body.String(), "2027-05-07") {
		t.Fatal(response.Body.String())
	}
}

func TestReservationUnconfiguredAndPending(t *testing.T) {
	f := &reservationFixture{policyFixture: newPolicyFixture(t)}
	f.unit = f.calendar(casaID).Units[0].ID
	f.expect("SELECT count(*) FROM booking_policy", 0)
	create := newInquiry("new")
	f.act(50, "propose", create, 409)
	create.Kind = "create"
	f.act(51, "propose", create, 200)
	v := f.calendar(casaID)
	if len(v.Decisions) != 1 || v.Decisions[0].Outcome != "escalated" || v.Decisions[0].Reason == "" || len(v.Stays) != 0 {
		t.Fatal(v)
	}
	// Simulate a provider acknowledgment still in flight. Status checks
	// must neither create a stay nor fabricate a success receipt.
	_, err := f.db.Exec(t.Context(), `UPDATE booking_proposals SET outcome='pending',method='simulator',reason='' WHERE id=$1`, reservationID(51))
	f.check(err)
	f.act(51, "reconcile", reservationCommand{Kind: "create"}, 200)
	v = f.calendar(casaID)
	if len(v.Stays) != 0 || v.Decisions[0].Outcome != "pending" {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM booking_reservation_receipts", 0)
}
