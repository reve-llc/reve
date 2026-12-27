package main

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

func TestBookingComReceiptScopeChange(t *testing.T) {
	for _, change := range []string{"destination", "plan"} {
		t.Run(change, func(t *testing.T) {
			f := bookingComTestSource(t, "ota-xml", false)
			ctx := t.Context()
			queue := func(e bookingObservation) bookingStream {
				t.Helper()
				s := f.stage(f.account.ID, b.OfficialAPI, e)
				f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error { return pollBookingPage(ctx, tx, s, time.Now().UTC(), false) }))
				return s
			}
			queue(testRoomEvent(1, "ota-xml"))
			if change == "destination" {
				f.binding.APIURL = "https://example.test/replacement"
			} else {
				f.binding.BookingCom[f.mapping].Plans[0].ID = "replacement"
			}
			f.bind()
			e := testRoomEvent(2, "ota-xml")
			e.BookingCom.RatePlan = f.binding.BookingCom[f.mapping].Plans[0].ID
			e.Reference, e.RecordID, e.BookingCom.Reservation = "XYZ", "XYZ", "XYZ"
			e.Arrival, e.Departure = "2096-07-01", "2096-07-05"
			s := queue(e)
			now := time.Now().UTC().Add(time.Minute)
			a, err := claimBookingDelivery(ctx, f.db, s.ID, now)
			f.check(err)
			if a.Write.Target.ExternalID != e.EventID || a.Bridge.endpoint != f.binding.APIURL {
				t.Fatal("the current grant may acknowledge only its matching deliveries")
			}
			f.expect("SELECT count(*) FROM booking_outbox WHERE state='queued' AND attempts=0", 1)
		})
	}
}

func TestBookingComDeliveryAcrossPollWindow(t *testing.T) {
	f := bookingComTestSource(t, "ota-xml", true)
	ctx := t.Context()
	// Positions 50 and 51 form one delivery. Position 50 alone cannot commit.
	room := func(n int64, key, ref, unit string) bookingObservation {
		e := testRoomEvent(n, "ota-xml")
		e.Revision, e.EventID, e.Reference, e.ExternalUnitID = 1, key, "group/"+ref, unit
		e.RecordID = e.Reference
		e.BookingCom.Delivery, e.BookingCom.Reservation, e.BookingCom.RoomReservation, e.BookingCom.Count = "both", "group", ref, 2
		return e
	}
	pair := []bookingObservation{room(50, "both", "A", "room"), room(51, "both/2", "B", "second")}
	s := f.stage(f.account.ID, b.OfficialAPI, pair...)
	poll := func() {
		t.Helper()
		f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error { return pollBookingPage(ctx, tx, s, time.Now().UTC(), false) }))
	}
	poll()
	f.expect("SELECT count(*) FROM booking_outbox", 0)
	var missing []bookingObservation
	for n := int64(1); n < 50; n++ {
		e := testRoomEvent(n, "ota-xml")
		e.Arrival, e.Departure = "2096-04-03", "2096-04-04"
		missing = append(missing, e)
	}
	f.stage(f.account.ID, b.OfficialAPI, missing...)
	poll()
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity LIKE 'stay:group/%'", 0)
	f.expect("SELECT count(*) FROM booking_outbox", 49)
	poll()
	f.stage(f.account.ID, b.OfficialAPI, pair...)
	poll()
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity LIKE 'stay:group/%'", 2)
	f.expect("SELECT count(*) FROM booking_outbox", 50)
	f.expect("SELECT checkpoint FROM booking_streams WHERE id=$1", 51, s.ID)
}
