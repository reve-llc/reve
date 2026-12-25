package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

type pilotCounts struct{ Stays, Threads, Replies, Claims, Jobs, Journal, Acknowledgments int }

func TestBookingPilotRecovery(t *testing.T) {
	_, normal := runBookingPilot(t, false)
	fixture, recovered := runBookingPilot(t, true)
	want := pilotCounts{Stays: 2, Threads: 2, Replies: 1, Claims: 1, Jobs: 14, Journal: 6, Acknowledgments: 4}
	if recovered != normal || normal != want {
		t.Fatalf("uninterrupted %+v, recovered %+v", normal, recovered)
	}
	t.Logf("pilot v1, uninterrupted and recovered %+v", recovered)
	fixture.pilotAssignments()
	fixture.expect("SELECT count(DISTINCT inspector) FROM inspections JOIN jobs ON jobs.id=job_id WHERE title='Entry review' AND required", 2)
}

func (f *bookFixture) pilotStatus() bookingMonitor {
	f.t.Helper()
	var v struct{ Monitor bookingMonitor }
	decodeSchedulingResponse(f.t, f.do("GET", "/api/v1/booking/accounts/"+f.id+"/sync", nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &v)
	if v.Monitor.AsOf.IsZero() {
		f.t.Fatal("missing status snapshot")
	}
	return v.Monitor
}

func runBookingPilot(t *testing.T, interrupted bool) (*bookFixture, pilotCounts) {
	t.Helper()
	ctx := t.Context()
	f := &bookFixture{reservationFixture: newReservationFixture(t)}
	casa := &operationsFixture{syncFixture: f.syncFixture, property: casaID, id: f.id}
	villa := &operationsFixture{syncFixture: f.syncFixture, property: villaID, id: f.other}
	casa.configure("automatic", "inspect-casa@example.test")
	villa.configure("automatic", "inspect-villa@example.test")
	casa.exec("UPDATE booking_connections SET channel='booking.com' WHERE id=$1", f.id)
	headers := map[string]string{"X-Reve-Profile": f.admin}
	base := "/api/v1/booking/accounts/" + f.id
	f.change(f.rule(b.Simulation, "automatic", 10), 200)
	f.caseRoute(b.OpSubmitClaim, "automatic", 1)
	thread := f.receive(f.incoming("ABC"))
	f.startRequest(100, "ABC")
	if f.pilotStatus().RequestDue == nil {
		t.Fatal("missing request expiry")
	}

	// Process an iCal file, a trusted MIME notice and an XML API document
	// against the same inquiry, through their respective adapters.
	mapping := f.one("SELECT m.id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1", f.id)
	t.Setenv("REVE_CALENDAR_SOURCES", fmt.Sprintf(`{"%s":"https://example.test/pilot.ics"}`, mapping))
	f.do("POST", base+"/calendars", map[string]string{"action": "enable", "mapping": mapping}, f.manager, headers, 200)
	now := time.Now().UTC().Add(time.Minute)
	f.check(runCalendars(ctx, f.db, now, func(context.Context, string) ([]byte, error) {
		return []byte(strings.NewReplacer("20270503", "20270501", "20270506", "20270505").Replace(exampleCalendar)), nil
	}))
	var mail emailView
	decodeSchedulingResponse(t, f.do("POST", base+"/email", map[string]string{"action": "rotate", "sender": mailSender}, f.manager, headers, 200), &mail)
	f.do("POST", "/api/v1/booking/email/"+f.id, fixtureEmail("pilot", confirmation, ""), mail.Bearer, map[string]string{"Content-Type": "message/rfc822", "X-Reve-Verified-From": mailSender}, 202)
	profile, _ := channel.Lookup(b.BookingCom)
	data, err := profile.Encode(channel.Record{Account: "Casa Maré", Listing: "listing", Unit: "room", ID: "ABC", Revision: 1, Arrival: "2027-05-01", Departure: "2027-05-05", State: "confirmed", Currency: "USD", Amount: 20000})
	f.check(err)
	doc := providerDocument{PropertyID: casaID, UnitID: f.unit, ListingID: "listing", ExternalUnitID: "room", Position: 1, EventID: "api-1", Payload: string(data)}
	f.sendDocument(f.id, doc, 200)
	villaGuest := f.incoming("XYZ")
	villaGuest.UnitID, villaGuest.ConnectionID = f.calendar(villaID).Units[0].ID, f.other
	f.receive(villaGuest)
	other := sampleObservation(1)
	other.Reference = "XYZ"
	f.stage(f.other, b.OfficialAPI, other)

	if interrupted {
		stream := f.one("SELECT id FROM booking_streams WHERE connection_id=$1 AND method='api'", f.id)
		f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
			s, err := lockBookingStream(ctx, tx, stream, f.admin)
			if err != nil {
				return err
			}
			return pollBookingPage(ctx, tx, s, now, false)
		}))
		provider := &interruptedDelivery{simulatedBookingDelivery: simulatedBookingDelivery{f.db}}
		f.check(drainBookingOutbox(ctx, f.db, stream, now, provider))
		if provider.sends != 1 || f.pilotStatus().Uncertain != 1 {
			t.Fatal("lost acceptance was not reported")
		}
		for _, action := range []string{"revoke", "authorize"} {
			var revision int64
			f.check(f.db.QueryRow(ctx, "SELECT revision FROM booking_connections WHERE id=$1", f.id).Scan(&revision))
			f.do("POST", "/api/v1/booking/accounts", bookingChange{Action: action, ConnectionID: f.id, Method: b.OfficialAPI, Revision: revision}, f.manager, headers, 200)
			if action == "revoke" {
				f.check(runBookingSync(ctx, f.db, now.Add(time.Minute)))
				if f.pilotStatus().Uncertain != 1 {
					t.Fatal("revoked method acknowledged a delivery")
				}
			}
		}
	}
	now = now.Add(2 * time.Minute)
	f.check(runBookingSync(ctx, f.db, now))
	f.expect("SELECT count(*) FROM booking_sync_events e JOIN booking_sync_stays s ON e.stay_id=s.id WHERE s.connection_id=$1", 3, f.id)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1", 1, f.id)
	if m := f.pilotStatus(); m.Uncertain != 0 || m.RequestDue != nil {
		t.Fatal(m)
	}
	f.configureAccounting()
	casa.sweep("2027-04-01T09:00:00Z")
	if v := f.thread(thread, nil); v.StayID != f.casa || v.InquiryID != reservationID(100) {
		t.Fatal(v)
	}
	reply := map[string]string{"action": "propose", "id": reservationID(102), "body": "Directions enclosed"}
	if interrupted {
		reply["fault"] = "lost"
	}
	f.thread(thread, reply)
	f.check(runGuestInbox(ctx, f.db, now))
	k := f.recordCase(caseView{}, 103, caseCommand{Action: "open", ConnectionID: f.id, PropertyID: casaID, UnitID: f.unit, ThreadID: thread, Kind: "guest", Category: "missing_amenities", Severity: "major", Responsible: "host", Note: "Missing kettle"}, 200)
	original := k
	submit := caseCommand{Action: "submit", Note: "Please review", Lost: interrupted}
	k = f.recordCase(original, 104, submit, 200)
	if interrupted {
		if m := f.pilotStatus(); m.Uncertain != 2 || m.ClaimDue == nil || !m.ClaimDue.After(m.AsOf) || k.Pending == nil {
			t.Fatalf("missing uncertain sends %+v, case %+v", m, k)
		}
		k = f.recordCase(k, 105, caseCommand{Action: "reconcile", ProposalID: k.Pending.ID}, 200)
		f.check(runGuestInbox(ctx, f.db, now))
	}
	if v := f.thread(thread, nil); k.State != "submitted" || len(v.Messages) != 2 || v.Messages[1].Delivery != "confirmed" {
		t.Fatal("missing delivery confirmation")
	}
	f.recordCase(k, 106, caseCommand{Action: "resolve", Note: "Replaced", Amount: new(int64)}, 200)

	p := f.payout("GROUP", 29000, f.line(f.casa, "gross", "USD", 20000), f.line(f.casa, "commission", "USD", -2000), f.line(f.villa, "gross", "USD", 15000), f.line(f.villa, "commission", "USD", -1500), f.line(f.villa, "refund", "USD", -2500))
	f.confirm(p, nil, 200)
	f.match(f.bank("PART", 10000), p, 200)
	f.expect("SELECT sum(outstanding) FROM booking_money WHERE stage='payout'", 19000)
	if f.pilotStatus().Unmatched == 0 {
		t.Fatal("partial receipt concealed remaining funds")
	}
	f.match(f.bank("REST", 19000), p, 200)

	if interrupted {
		for range 2 {
			f.sendDocument(f.id, doc, 200)
			f.do("POST", base+"/sync", map[string]string{"action": "replay", "method": "api", "kind": "reservation.read"}, f.manager, headers, 200)
			f.thread(thread, reply)
			f.recordCase(original, 104, submit, 200)
			f.check(runBookingSync(ctx, f.db, now))
			f.check(runGuestInbox(ctx, f.db, now))
			casa.sweep("2027-04-01T09:00:00Z")
		}
		f.expect("SELECT duplicate_deliveries FROM booking_streams WHERE connection_id=$1 AND method='api'", 2, f.id)
		f.expect("SELECT count(*) FROM booking_delivery_history WHERE outcome='check status'", 1)
	}
	if m := f.pilotStatus(); m.Uncertain != 0 || m.Unmatched != 0 || m.ClaimDue != nil || m.QueueSeconds != 0 {
		t.Fatal(m)
	}
	f.expect("SELECT sum(owner_delta) FROM finance_journal WHERE owner_id=$1", 16000, f.ownerID)
	f.expect("SELECT sum(owner_delta) FROM finance_journal WHERE owner_id=$1", 8000, f.otherOwner)
	f.balanced()
	f.expect("SELECT count(*) FROM booking_policy WHERE accepted IS NOT NULL", 0)
	f.expect("SELECT count(*) FROM booking_outbox WHERE state<>'confirmed'", 0)
	f.expect("SELECT count(*) FROM guest_messages WHERE source='reply'", 1)
	f.expect("SELECT count(*) FROM guest_cases", 1)
	f.expect("SELECT count(*) FROM booking_money WHERE outstanding<>0", 0)
	f.expect("SELECT count(*) FROM booking_proposals WHERE outcome='pending'", 0)
	f.expect("SELECT count(*) FROM booking_delivery_history WHERE outcome='dispatch'", 4)
	if !interrupted {
		f.expect("SELECT sum(duplicate_deliveries) FROM booking_streams", 0)
	}
	var result pilotCounts
	f.check(f.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM booking_sync_stays),(SELECT count(*) FROM guest_threads),
		(SELECT count(*) FROM guest_receipts),(SELECT count(*) FROM guest_case_receipts),
		(SELECT count(*) FROM reservation_jobs),(SELECT count(*) FROM finance_journal),(SELECT count(*) FROM booking_simulated_receipts)`).
		Scan(&result.Stays, &result.Threads, &result.Replies, &result.Claims, &result.Jobs, &result.Journal, &result.Acknowledgments))
	return f, result
}

// Age one corroborating event and the last successful poll. Replaying
// the stream should clear both alerts without creating a new stay.
func (f *bookFixture) delayPilotChange() {
	e := sampleObservation(2)
	e.Revision, e.RecordID = 1, "ABC"
	s := f.stage(f.id, b.OfficialAPI, e)
	for _, q := range []string{
		"UPDATE booking_sync_events SET received_at=now()-interval '6 minutes' WHERE stream_id=$1 AND position=2",
		"UPDATE booking_streams SET last_success=now()-interval '6 minutes' WHERE id=$1",
	} {
		_, err := f.db.Exec(f.t.Context(), q, s.ID)
		f.check(err)
	}
}

func TestBookingPilotAlerts(t *testing.T) {
	f := newBookFixture(t)
	f.delayPilotChange()
	var v struct {
		Streams []bookingStreamView
		Monitor bookingMonitor
	}
	path := "/api/v1/booking/accounts/" + f.id + "/sync"
	headers := map[string]string{"X-Reve-Profile": f.admin}
	decodeSchedulingResponse(t, f.do("GET", path, nil, f.manager, headers, 200), &v)
	if len(v.Streams) != 1 || !v.Streams[0].Stale || v.Streams[0].Lag != 1 || v.Monitor.QueueSeconds < 360 {
		t.Fatal(v)
	}
	f.do("GET", path, nil, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 404)
	f.do("GET", path, nil, f.manager, map[string]string{"X-Reve-Profile": f.otherOwner}, 409)
	decodeSchedulingResponse(t, f.do("POST", path, map[string]string{"action": "replay", "method": "api", "kind": "reservation.read"}, f.manager, headers, 200), &v)
	if v.Streams[0].Stale || v.Streams[0].Lag != 0 || v.Monitor.QueueSeconds >= 300 {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1", 1, f.id)
}
