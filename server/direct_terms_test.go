package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

func TestDirectQuotedTerms(t *testing.T) {
	f := newDirectFixture(t, nil)
	ask := f.sample
	ask.Action, ask.Body = "inquire", "Do you have a crib?"
	var quotes map[string]directQuote
	rates := f.do("GET", "/api/v1/direct/search?breakdown=1&guests=2&arrival="+ask.Arrival+"&departure="+ask.Departure, nil, "", nil, 200)
	decodeSchedulingResponse(t, rates, &quotes)
	ask.QuotedNights = quotes["mare"].Nights
	if len(ask.QuotedNights) != 3 {
		t.Fatal(ask.QuotedNights)
	}
	trip := f.trip("", ask)
	if len(trip.QuotedNights) != 3 || trip.QuotedNights[0].Night != f.sample.Arrival || trip.QuotedNights[0].Rate != 32500 {
		t.Fatal(trip.QuotedNights)
	}
	offset := func() {
		f.exec(`INSERT INTO booking_inventory_nights(unit_id,night,settings) VALUES($1,$2,
  '{"rate":{"currency":"USD","amount":32000},"fee":{"currency":"USD","amount":500}}')`, f.unit, f.sample.Arrival)
	}
	offset()
	if f.search()["mare"] != f.sample.Quote {
		t.Fatal("expected equal total")
	}
	stale := ask
	stale.ID, stale.Action = reservationID(904), "request"
	f.do("POST", directPath, stale, "", f.guest, 409)
	request := directCommand{ID: reservationID(905), Action: "request"}
	f.do("POST", directPath+"/"+trip.ID, request, "", f.guest, 409)
	f.exec("DELETE FROM booking_inventory_nights WHERE unit_id=$1", f.unit)
	trip = f.trip(trip.ID, request)
	offset()
	cmd := reservationCommand{Kind: "accept", Target: trip.ID, Revision: 2}
	f.act(907, "propose", cmd, 200)
	f.act(907, "decide", cmd, 409)
	f.exec("DELETE FROM booking_inventory_nights WHERE unit_id=$1", f.unit)
	f.act(907, "decide", cmd, 200)
	var stay string
	f.check(f.db.QueryRow(t.Context(), "SELECT stay_id FROM booking_inquiries WHERE id=$1", trip.ID).Scan(&stay))
	start := time.Now().UTC().AddDate(0, 0, 18)
	for i, c := range []reservationCommand{
		{Kind: "modify", Target: stay, Revision: 1, Arrival: start.Format(time.DateOnly), Departure: start.AddDate(0, 0, 3).Format(time.DateOnly)},
		{Kind: "cancel", Target: stay, Revision: 2},
	} {
		f.act(908+i, "propose", c, 200)
		for range 2 {
			f.act(908+i, "decide", c, 200)
		}
	}
	changed := f.trip(trip.ID, nil)
	if changed.State != "cancelled" || changed.QuotedNights[0].Night != ask.Arrival || changed.Arrival != start.Format(time.DateOnly) {
		t.Fatal(changed)
	}
	var history []struct{ Kind string }
	f.check(json.Unmarshal(changed.History, &history))
	if len(history) != 5 || history[3].Kind != "modified" || history[4].Kind != "cancelled" {
		t.Fatal(history)
	}
	f.do("GET", directPath+"/"+trip.ID, nil, "", f.otherGuest, 404)
	f.expect("SELECT count(*) FROM direct_booking_changes WHERE stay_id=$1", 3, stay)
	f.expect("SELECT sum(delta) FROM direct_booking_changes WHERE stay_id=$1", 0, stay)
	f.expect("SELECT count(*) FROM booking_financial_lines", 0)
	const path = "/api/v1/booking/finance"
	r := f.do("GET", path, nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	if !strings.Contains(r.Body.String(), `"delta":-97500`) {
		t.Fatal(r.Body.String())
	}
	if strings.Contains(f.do("GET", path, nil, f.owner, map[string]string{"X-Reve-Profile": f.ownerID}, 200).Body.String(), "projections") {
		t.Fatal("Owner saw gross quote history")
	}
}

func TestBookingMoneySourceQuoteReplay(t *testing.T) {
	f := newSyncFixture(t)
	id := f.connect(casaID, "Quote changes")
	for i, amount := range []int64{24000, 34000, 34000, 41000, 0} {
		row := sampleObservation(int64(i + 1))
		row.Gross = &b.BookingAmount{Amount: amount, Currency: "USD"}
		if i == 2 {
			row.Revision = 2
		}
		if i >= 3 {
			row.Gross.Currency = "DOP"
		}
		if i == 4 {
			row.State, row.Gross = "cancelled", nil
		}
		f.stage(id, b.OfficialAPI, row)
		f.check(runBookingSync(t.Context(), f.db, time.Now()))
	}
	f.expect("SELECT count(*) FROM booking_quote_changes", 4)
	f.expect("SELECT count(*) FROM booking_quote_changes WHERE delta=10000 AND currency='USD'", 1)
	f.expect("SELECT count(*) FROM booking_quote_changes WHERE delta IS NULL AND currency='DOP'", 1)
	f.expect("SELECT count(*) FROM booking_quote_changes WHERE delta=-41000 AND currency='DOP'", 1)
	f.expect("SELECT count(*) FROM booking_financial_lines", 0)
}

func TestDirectAirbnbRaceAndExpiry(t *testing.T) {
	f := newDirectFixture(t, nil)
	ctx := t.Context()
	tx, err := f.db.Begin(ctx)
	f.check(err)
	defer tx.Rollback(ctx)
	s, err := openBookingStream(ctx, tx, f.admin, f.external, b.Calendar, b.OpAvailability)
	f.check(err)
	if s.Account.Channel != b.Airbnb {
		t.Fatal(s.Account.Channel)
	}
	e := sampleObservation(1)
	e.Arrival, e.Departure, e.State, e.Reference = f.sample.Arrival, f.sample.Departure, "blocked", ""
	f.check(stageBookingPage(ctx, tx, s, []bookingObservation{e}))
	f.rejectRacingRequest(tx)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	f.stage(f.external, b.Calendar, e)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM booking_calendar_stays WHERE state='blocked'", 1)
	f.exec(`INSERT INTO booking_inventory_nights(unit_id,night,settings)
		VALUES($1,$2,'{"maintenance":true}'),($1,$3,'{"maintenance":true}')`, f.unit, e.Arrival, e.Departure)
	if len(f.search()) != 0 {
		t.Fatal("overlapping closures ignored")
	}
	f.exec("DELETE FROM booking_inventory_nights WHERE unit_id=$1 AND night=$2", f.unit, e.Arrival)
	if len(f.search()) != 0 {
		t.Fatal("removing maintenance erased the Airbnb block")
	}
	start, err := time.Parse(time.DateOnly, e.Departure)
	f.check(err)
	f.sample.Arrival, f.sample.Departure = e.Departure, start.AddDate(0, 0, 3).Format(time.DateOnly)
	f.do("POST", directPath, f.sample, "", f.guest, 409)
	f.exec("DELETE FROM booking_inventory_nights WHERE unit_id=$1", f.unit)
	if f.search()["mare"] != f.sample.Quote {
		t.Fatal("checkout night unavailable")
	}
	trip := f.trip("", f.sample)
	f.expect("SELECT count(*) FROM booking_calendar_stays WHERE state='blocked'", 2)
	f.exec("UPDATE booking_inquiries SET expires_at=now()-interval '1 minute' WHERE id=$1", trip.ID)
	f.expect("SELECT count(*) FROM booking_calendar_stays WHERE state='blocked'", 1)
	if f.search()["mare"] != f.sample.Quote {
		t.Fatal("expired hold visible before sweep")
	}
	cmd := reservationCommand{Kind: "accept", Target: trip.ID, Revision: 2}
	f.act(906, "propose", cmd, 200)
	f.act(906, "decide", cmd, 409)
	f.check(expireBookingRequests(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM booking_calendar_stays WHERE state='blocked' AND connection_id=$1", 1, f.external)
	f.expect("SELECT count(*) FROM booking_reservation_events", 0)
}
