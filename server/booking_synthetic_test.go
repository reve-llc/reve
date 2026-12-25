package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/synthetic"
)

// Exercise the durable queue against the provider's actual receipt, rather
// than inferring success from a local operation or a simulated bank row.
func TestSyntheticBookingSync(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	p, err := synthetic.New(b.Airbnb, synthetic.Casa)
	f.check(err)
	access, err := p.Capabilities(ctx)
	f.check(err)
	id := f.connect(casaID, access.Account.ExternalID)
	page, err := p.Sync(ctx, b.SyncCheckpoint{})
	f.check(err)
	event := page.Records[0]
	observe := func(position int64, event b.IncomingEvent) bookingObservation {
		page, err := p.Reservations(ctx, b.BookingQuery{ID: event.Record.ExternalID})
		f.check(err)
		r := page.Records[0]
		revision, err := strconv.ParseInt(r.Source.Revision, 10, 64)
		f.check(err)
		return bookingObservation{Position: position, EventID: event.Source.ExternalID, RecordID: r.Source.ExternalID,
			Revision: revision, ListingID: r.ListingID, ExternalUnitID: r.ExternalUnitID, Arrival: r.Dates.CheckIn, Departure: r.Dates.CheckOut, State: r.State}
	}
	initial := observe(1, event)
	// Map the synthetic listing through the same Admin workflow as an import.
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		change := bookingChange{Action: "import", ConnectionID: id, Method: b.OfficialAPI, PropertyID: casaID, ListingID: initial.ListingID,
			ExternalUnitID: initial.ExternalUnitID, Title: synthetic.Casa, UnitName: "Suite"}
		if err := tx.QueryRow(ctx, "SELECT revision FROM booking_connections WHERE id=$1", id).Scan(&change.Revision); err != nil {
			return err
		}
		if err := change.apply(ctx, tx, f.admin, []string{casaID}); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT id FROM booking_listings WHERE connection_id=$1 AND listing_id=$2", id, initial.ListingID).Scan(&change.Key); err != nil {
			return err
		}
		change.Action, change.NewUnit = "confirm", "Suite"
		change.Revision++
		return change.apply(ctx, tx, f.admin, []string{casaID})
	}))
	now := event.OccurredAt
	poll := func(observation bookingObservation) {
		t.Helper()
		s := f.stage(id, b.OfficialAPI, observation)
		f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error { return pollBookingPage(ctx, tx, s, now, false) }))
		f.check(drainBookingOutbox(ctx, f.db, s.ID, now, p))
	}
	p.LoseNextResponse()
	poll(initial)
	f.expect("SELECT count(*) FROM booking_outbox WHERE state='checking'", 1)
	now = now.Add(time.Minute)
	poll(initial)
	f.expect("SELECT count(*) FROM booking_outbox WHERE state='confirmed'", 1)
	p.DelayNextEvent(time.Hour)
	_, err = p.CancelReservation(ctx, b.BookingWrite[b.Reservation]{OperationID: "cancel", Target: event.Record})
	f.check(err)
	p.Advance(time.Hour)
	now = now.Add(time.Hour)
	events, err := p.Notifications(ctx)
	f.check(err)
	for delivery := range events {
		if delivery.Kind == "reservation.cancelled" {
			cancelled := observe(2, delivery)
			poll(cancelled)
			poll(cancelled)
		}
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='cancelled'", 1)
	f.expect("SELECT count(*) FROM booking_outbox WHERE state='confirmed'", 2)
	f.expect("SELECT count(*) FROM booking_delivery_history WHERE outcome='dispatch'", 2)
	if len(p.Effects()) != 3 {
		t.Fatalf("want two acknowledgments and one cancellation: %+v", p.Effects())
	}
}
