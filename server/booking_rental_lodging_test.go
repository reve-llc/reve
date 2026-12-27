package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// Exercise the authorized provider-document endpoint and scheduler. The
// account, channel, property and unit are chosen independently of the body.
func (f *inventoryFixture) adapter(c b.Channel) func(int64, int64, string, string) {
	f.t.Helper()
	_, err := f.db.Exec(f.t.Context(), "UPDATE booking_connections SET channel=$1 WHERE id=$2", c, f.origin)
	f.check(err)
	v := f.read(f.origin, f.property)
	p, ok := channel.Lookup(c)
	if !ok || v.Provider == nil || v.Provider.Name != p.Name || len(v.Provider.Operations) != len(b.BookingOperations()) || v.Accepted != nil {
		f.t.Fatal("missing provider checks or unexpected paid activation")
	}
	if v.Provider.Operations[b.OpSendMessage].Approval == v.Provider.Operations[b.OpReservations].Approval || v.Routes[b.OpSendMessage].Effective != "" {
		f.t.Fatal("reservation access granted messaging")
	}
	return func(pos, rev int64, state, departure string) {
		f.t.Helper()
		arrival := "2027-05-01"
		if state == "completed" {
			checkout, err := time.Parse(time.DateOnly, departure)
			f.check(err)
			arrival = checkout.AddDate(0, 0, -4).Format(time.DateOnly)
		}
		raw, err := p.Encode(channel.Record{Account: v.Choices[0].Account.ExternalID, Listing: "listing", Unit: "room", ID: "ABC", State: state, Revision: rev, Arrival: arrival, Departure: departure, Currency: "DOP", Amount: 760021})
		f.check(err)
		in := providerDocument{PropertyID: f.property, UnitID: f.unit, ListingID: "listing", ExternalUnitID: "room", Position: pos, EventID: fmt.Sprint("receipt-", pos), Payload: string(raw)}
		f.sendDocument(f.origin, in, 200)
		f.check(runSchedules(f.t.Context(), f.db, time.Now()))
	}
}

func (f *inventoryFixture) travelerReply() {
	f.t.Helper()
	msg := f.incoming("ABC")
	msg.ConnectionID = f.origin
	thread := f.receive(msg)
	f.rules(f.origin, b.OpSendMessage)
	op := reservationID(82)
	reply := map[string]string{"action": "propose", "id": op, "body": "Welcome to your stay", "fault": "lost"}
	f.thread(thread, reply)
	f.thread(thread, reply)
	f.check(runGuestInbox(f.t.Context(), f.db, time.Now()))
	if v := f.thread(thread, nil); len(v.Messages) != 2 || v.Messages[1].Delivery != "uncertain" {
		f.t.Fatal("missing acknowledgment reported as delivery", v.Messages)
	}
	v := f.thread(thread, map[string]string{"action": "reconcile", "id": op})
	if v.Messages[1].Delivery != "confirmed" {
		f.t.Fatal(v.Messages)
	}
	f.expect("SELECT count(*) FROM guest_receipts", 1)
	f.expect("SELECT count(*) FROM guest_threads", 1)
}

func TestBookingChannelVrbo(t *testing.T) {
	f := newInventoryFixture(t, casaID)
	ctx := t.Context()
	deliver := f.adapter(b.Vrbo)
	f.startRequest(1, "ABC")
	block := sampleObservation(1)
	block.State = "blocked"
	f.stage(f.origin, b.Calendar, block)
	deliver(1, 1, "confirmed", "2027-05-05")
	v := f.calendar(casaID)
	if len(v.Stays) != 1 || len(v.Inquiries) != 1 || v.Inquiries[0].StayID == nil || *v.Inquiries[0].StayID != v.Stays[0].ID || v.Stays[0].Conflict {
		t.Fatal("Vrbo rental was not linked", v.Stays)
	}
	f.expect("SELECT count(*) FROM booking_sync_events WHERE stay_id=$1", 2, v.Stays[0].ID)
	f.travelerReply()
	// Exercise eligibility while the synthetic seven-day window is open.
	checkout := time.Now().UTC().AddDate(0, 0, -1)
	deliver(2, 2, "completed", checkout.Format(time.DateOnly))
	open := caseCommand{Action: "open", ConnectionID: f.origin, PropertyID: casaID, UnitID: f.unit, Kind: "host", Category: "damage_deposit", Severity: "major", Responsible: "guest", Note: "Broken glass"}
	k := f.recordCase(caseView{}, 201, open, 200)
	amount := int64(3500)
	k = f.recordCase(k, 202, caseCommand{Action: "prepare", StayID: v.Stays[0].ID, Remedy: "recovery", Currency: "DOP", Amount: &amount}, 200)
	if k.RuleVersion != "vrbo-deposit-pilot-1" || k.SubmitUntil.UTC().Format(time.DateOnly) != checkout.AddDate(0, 0, 7).Format(time.DateOnly) || !strings.Contains(k.Restriction, "deposit arrangement") {
		t.Fatal(k)
	}
	k = f.recordCase(k, 205, caseCommand{Action: "prepare", StayID: v.Stays[0].ID, Remedy: "recovery", Currency: "DOP", Amount: &amount, Basis: "Simulated refundable damage deposit of DOP 500.00"}, 200)
	if !strings.Contains(k.Restriction, "inspection") {
		t.Fatal(k)
	}
	_, err := f.db.Exec(ctx, `INSERT INTO inspections(id,job_id,assigned_by,inspector,standards,required) VALUES($1,$1,$2,$2,'Glass',false)`, casaJob, f.admin)
	f.check(err)
	_, err = f.db.Exec(ctx, `INSERT INTO inspection_events(operation,inspection,actor,action,note,severity,photo) VALUES($1,$1,$2,'maintenance','Broken','major',$3)`, casaJob, f.admin, evidenceJPEG(t, color.White))
	f.check(err)
	k = f.recordCase(k, 203, caseCommand{Action: "evidence", InspectionEvent: casaJob}, 200)
	if k.Restriction != "" || k.Routes[b.OpSubmitClaim].Effective != "" || k.Routes[b.OpSubmitClaim].Reason == "" {
		t.Fatal(k)
	}
	k = f.recordCase(k, 204, caseCommand{Action: "submit", Note: "Request deposit recovery"}, 200)
	if k.State != "open" || k.ExternalID != "" {
		t.Fatal(k)
	}
	f.expect("SELECT count(*) FROM guest_case_receipts", 0)
}

func TestBookingChannelExpedia(t *testing.T) {
	f := newInventoryFixture(t, villaID)
	deliver := f.adapter(b.Expedia)
	deliver(1, 1, "confirmed", "2027-05-05")
	f.travelerReply()
	deliver(2, 2, "confirmed", "2027-05-06")
	f.expect("SELECT departure-arrival FROM booking_sync_stays WHERE connection_id=$1", 5, f.origin)
	if n := f.night(nil, 200); n.Bookings != 1 || n.Remaining != 0 {
		t.Fatal(n)
	}
	deliver(3, 3, "cancelled", "2027-05-06")
	deliver(4, 2, "confirmed", "2027-05-06")
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='stale'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='cancelled'", 1)
	if n := f.night(nil, 200); n.Bookings != 0 || n.Remaining != 0 || len(n.Protection) == 0 {
		t.Fatal(n)
	}
	for _, id := range []string{f.origin, f.second} {
		f.check(runBookingReconciliation(t.Context(), f.db, time.Now(), f.admin, id))
	}
	if n := f.night(nil, 200); n.Bookings != 0 || n.Remaining != 1 || len(n.Protection) != 0 {
		t.Fatal(n)
	}
}

func TestBookingChannelAgoda(t *testing.T) {
	f := newInventoryFixture(t, casaID)
	ctx := t.Context()
	deliver := f.adapter(b.Agoda)
	f.rules(f.origin, b.OpSendMessage, b.OpAvailability, b.OpBlock, b.OpRelease, b.OpRates, b.OpUpdateRates)
	f.night(inventoryChange{Action: "edit", Settings: inventorySettings{Rate: &inventoryMoney{12600, "USD"}, Maintenance: new(true)}}, 200)
	var id string
	f.check(f.db.QueryRow(ctx, "SELECT operation_id FROM booking_inventory_observations WHERE value='0' AND night='2027-05-01'").Scan(&id))
	for i := int64(1); i <= 2; i++ {
		echo := sampleObservation(i)
		echo.State, echo.Departure, echo.RecordID, echo.Reference = "blocked", "2027-05-02", "reve-inventory-"+id, ""
		f.stage(f.origin, b.Calendar, echo)
		f.check(runSchedules(ctx, f.db, time.Now()))
	}
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='echo'", 2)
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 2)
	f.night(inventoryChange{Action: "edit", Revision: 1, Settings: inventorySettings{Maintenance: new(false)}}, 200)
	deliver(1, 1, "confirmed", "2027-05-05")
	deliver(1, 1, "confirmed", "2027-05-05")
	incoming := f.incoming("ABC")
	thread := f.receive(incoming)
	if v := f.thread(thread, nil); v.StayID == "" || v.ReplyReason != "" || f.receive(incoming) != thread {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM guest_threads", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays", 1)
	otherOwner := workspaceTestSignIn(t, f.do, f.password)("elena@example.test")
	f.do("GET", guestPath+"/"+thread, nil, otherOwner, nil, 404)
	// Revoke the simulated send method, keeping the API reservation grant.
	f.view = f.read(f.origin, casaID)
	f.change(bookingPolicyChange{Action: "disable_simulator"}, 200)
	if reason := f.thread(thread, nil).ReplyReason; !strings.Contains(reason, "message.send") {
		t.Fatal(reason)
	}
	f.guestRequest("/"+thread, map[string]string{"action": "propose", "id": reservationID(91), "body": "Welcome"}, 409, nil)
	deliver(2, 2, "confirmed", "2027-05-06")
	f.expect("SELECT departure-arrival FROM booking_sync_stays WHERE connection_id=$1", 5, f.origin)
	f.expect("SELECT count(*) FROM guest_receipts", 0)
}
