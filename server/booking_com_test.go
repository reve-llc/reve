package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

const bookingComMail = "Notification: confirmation\nReservation number: ABC\nRevision: 1\nArrival: 2096-05-01\nDeparture: 2096-05-05\n"

func testBookingRoom(room, format string) channel.BookingRoomAccess {
	return channel.BookingRoomAccess{Accommodation: "listing", Room: room, Capacity: 1, Format: format, Connections: []string{"RESERVATIONS", "MESSAGING"},
		RequestMessaging: true, Plans: []channel.RatePlan{{ID: "standard", Currency: "USD", Occupancy: "single"}}}
}

func bookingComTestSource(t *testing.T, format string, multi bool) *hostFixture {
	f := newHostForChannel(t, casaID, "Casa Maré", b.BookingCom)
	f.binding.APIURL, f.binding.APIToken = "https://example.test/adapter", "fixture"
	f.binding.Approval = testAPIApproval(f.mapping)
	f.binding.Approval.Scopes = append(f.binding.Approval.Scopes, b.OpAcknowledge, b.OpOperationStatus, b.OpPayouts, b.OpFinancialLines)
	f.binding.BookingCom = map[string]channel.BookingRoomAccess{f.mapping: testBookingRoom("room", format)}
	if multi {
		f.change(bookingChange{Action: "identify", Method: b.Calendar, PropertyID: casaID, ListingID: "listing", ExternalUnitID: "second", Title: "Guest house", UnitName: "Suite"}, 200)
		for _, l := range f.account.Listings {
			if l.ExternalUnitID != "second" {
				continue
			}
			f.change(bookingChange{Action: "confirm", PropertyID: casaID, Key: l.Key, NewUnit: "Suite"}, 200)
			var next string
			f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_mappings WHERE listing_key=$1", l.Key).Scan(&next))
			f.binding.BookingCom[next] = testBookingRoom("second", format)
			f.binding.Approval.Mappings = append(f.binding.Approval.Mappings, next)
		}
	}
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
	return f
}
func testRoomEvent(pos int64, format string) bookingObservation {
	e := sampleObservation(pos)
	e.Arrival, e.Departure = "2096-05-01", "2096-05-05"
	e.RecordID = e.Reference
	e.BookingCom = &bookingRoomEvent{Delivery: e.EventID, Format: format, Count: 1, Reservation: e.Reference, RatePlan: "standard"}
	return e
}

func TestBookingComRoomRecovery(t *testing.T) {
	ctx := t.Context()
	f := bookingComTestSource(t, "ota-xml", true)
	var hook struct{ WebhookID, Bearer string }
	decodeSchedulingResponse(t, f.do("POST", f.base+"/sync", map[string]string{"action": "rotate", "kind": "reservation.read", "method": "api"}, f.manager, f.headers, 200), &hook)
	post := func(status int, page ...bookingObservation) {
		t.Helper()
		f.do("POST", "/api/v1/booking/webhooks/"+hook.WebhookID, recoveryPage{page}, hook.Bearer, nil, status)
	}
	a, c := testRoomEvent(1, "ota-xml"), testRoomEvent(1, "ota-xml")
	a.BookingCom.Count, a.BookingCom.RoomReservation, a.Reference, a.RecordID = 2, "A", "ABC/A", "ABC/A"
	c.BookingCom.Count, c.BookingCom.RoomReservation, c.Reference, c.RecordID = 2, "B", "ABC/B", "ABC/B"
	c.Position, c.EventID, c.ExternalUnitID = 2, "event-1/2", "second"
	post(400, a)
	c.BookingCom.RatePlan = "unknown"
	post(401, a, c)
	c.BookingCom.RatePlan = "standard"
	c.ExternalUnitID = "unmapped"
	post(401, a, c)
	c.ExternalUnitID = "second"
	post(400, sampleObservation(1))
	now := time.Now().UTC().Add(time.Minute)
	stop := errors.New("abort before commit")
	err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		s, err := lockBookingStream(ctx, tx, hook.WebhookID, f.admin)
		if err != nil {
			return err
		}
		if err = stageBookingPage(ctx, tx, s, []bookingObservation{a, c}); err != nil {
			return err
		}
		if err = pollBookingPage(ctx, tx, s, now, false); err != nil {
			return err
		}
		f.expect("SELECT count(*) FROM booking_outbox", 0)
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	f.expect("SELECT count(*) FROM booking_source_receipts", 0)
	post(202, a, c)
	post(202, a, c)
	f.expect("SELECT count(*) FROM booking_sync_stays", 2)
	f.expect("SELECT count(*) FROM booking_source_receipts", 2)
	f.expect("SELECT count(*) FROM booking_outbox", 1)
	m := testRoomEvent(3, "ota-xml")
	m.Reference, m.RecordID, m.BookingCom.RoomReservation, m.Departure = "ABC/A", "ABC/A", "A", "2096-05-06"
	post(202, m)
	post(202, m)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/A' AND departure='2096-05-06'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/B' AND departure='2096-05-05' AND state='confirmed' AND revision=1", 1)
	f.expect("SELECT count(*) FROM booking_outbox", 2)
	original := calendarClient
	t.Cleanup(func() { calendarClient = original })
	writes, checks := 0, 0
	receipts := map[string]b.OutgoingOperation{}
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
		id := r.URL.Query().Get("operationId")
		if r.Header.Get("Authorization") != "Bearer fixture" || !validID(id) {
			return nil, errors.New("unexpected bridge call")
		}
		if r.Method == "POST" {
			writes++
			var target b.BookingSource
			if json.NewDecoder(r.Body).Decode(&target) != nil || target.Account != f.binding.Account || target.Connector != "production" || r.Header.Get("Idempotency-Key") != id || r.URL.Query().Get("operation") != "event.acknowledge" {
				return nil, errors.New("wrong target")
			}
			receipts[id] = b.OutgoingOperation{ID: id, Target: target, Operation: b.OpAcknowledge, State: "confirmed"}
			if writes == 1 {
				return nil, errors.New("lost receipt")
			}
		} else {
			checks++
			if r.URL.Query().Get("operation") != "operation.status" {
				return nil, errors.New("wrong lookup")
			}
		}
		body, _ := json.Marshal(receipts[id])
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	f.check(runBookingComReceipts(ctx, f.db, now))
	f.expect("SELECT count(*) FROM booking_outbox WHERE state='checking'", 1)
	f.check(runBookingComReceipts(ctx, f.db, now.Add(2*time.Minute)))
	if writes != 2 || checks != 1 {
		t.Fatal(writes, checks)
	}
	f.expect("SELECT count(*) FROM booking_outbox WHERE state='confirmed'", 2)
	f.expect("SELECT count(*) FROM booking_simulated_receipts", 0)
	f.check(runBookingReconciliation(ctx, f.db, now, f.admin, f.account.ID))
	post(202, a, c)
	f.expect("SELECT count(*) FROM booking_outbox", 2)
}

func TestBookingComGrants(t *testing.T) {
	f := bookingComTestSource(t, "b-xml", false)
	f.send("inquiry", hostMessage)
	cmd := hostCommand{ID: reservationID(700), Action: "prepare", Feature: 25, Fields: map[string]string{"thread": "guest-thread", "draft": "Private response"}}
	f.host(cmd, 200)
	grant := f.binding.BookingCom[f.mapping]
	grant.RequestMessaging = false
	f.binding.BookingCom[f.mapping] = grant
	f.bind()
	cmd.Action = "start"
	f.host(cmd, 409)
	e := testRoomEvent(1, "b-xml")
	s := f.stage(f.account.ID, b.OfficialAPI, e)
	now := time.Now().UTC().Add(time.Minute)
	f.check(pollRecovery(t.Context(), f.db, s.ID, now, func(_ context.Context, _ bookingSourceConfig, _ int64, at time.Time) (recoveryPage, time.Time, error) {
		return recoveryPage{[]bookingObservation{e}}, at.Add(recoveryInterval), nil
	}, f.admin, f.account.ID))
	v := f.host(hostCommand{}, 200)
	if len(v.Stays) != 1 || len(v.Methods[b.OpReservations]) != 2 || len(v.Methods[b.OpAcknowledge]) != 0 || len(v.Methods[b.OpPayouts]) != 0 || len(v.Methods[b.OpFinancialLines]) != 0 || v.Requirements[b.OpPayouts] == v.Requirements[b.OpFinancialLines] {
		t.Fatal(v.Methods)
	}
	f.expect("SELECT count(*) FROM booking_outbox", 0)
	f.expect("SELECT count(*) FROM booking_financial_lines", 0)
	grant.RequestMessaging = true
	f.binding.BookingCom[f.mapping] = grant
	f.bind()
	f.host(cmd, 200)
	f.binding.Approval.Free = false
	f.bind()
	f.send("free", strings.Replace(bookingComMail, "ABC", "XYZ", 1))
	v = f.host(hostCommand{}, 200)
	if len(v.Stays) != 2 || len(v.Methods[b.OpReservations]) != 1 || len(v.Methods[b.OpAvailability]) != 1 {
		t.Fatal(v.Methods)
	}
	f.do("GET", strings.Replace(f.path, casaID, villaID, 1), nil, f.manager, f.headers, 404)
}

func TestBookingComIdentity(t *testing.T) {
	for _, emailFirst := range []bool{false, true} {
		t.Run(fmt.Sprint(emailFirst), func(t *testing.T) {
			f := bookingComTestSource(t, "b-xml", false)
			e := testRoomEvent(1, "b-xml")
			e.Reference, e.RecordID, e.BookingCom.RoomReservation = "ABC/A", "ABC/A", "A"
			if emailFirst {
				f.send("bare", bookingComMail)
			}
			s := f.stage(f.account.ID, b.OfficialAPI, e)
			f.check(pgx.BeginFunc(t.Context(), f.db, func(tx pgx.Tx) error { return pollBookingPage(t.Context(), tx, s, time.Now(), false) }))
			if !emailFirst {
				f.send("bare", bookingComMail)
			}
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
			f.expect("SELECT (SELECT count(*) FROM booking_email_deliveries WHERE outcome='review')+(SELECT count(*) FROM booking_sync_events WHERE result='review')", 1)
		})
	}
}

func TestBookingComSyntheticRooms(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE booking_connections SET channel='booking.com' WHERE id=$1", f.id); err != nil {
			return err
		}
		next := bookingChange{ConnectionID: f.id, PropertyID: casaID, Action: "import", Method: b.OfficialAPI, ListingID: "listing", ExternalUnitID: "second", Title: "Other", UnitName: "Suite", NewUnit: "Guest house"}
		if err := next.importListing(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT id FROM booking_listings WHERE connection_id=$1 AND external_unit_id='second'", f.id).Scan(&next.Key); err != nil {
			return err
		}
		return next.confirm(ctx, tx, f.admin)
	}))
	room := func(id, ref string) string {
		return fmt.Sprintf(`<room><id>%s</id><roomreservation_id>%s</roomreservation_id><rate_id>standard</rate_id><arrival_date>2096-05-01</arrival_date><departure_date>2096-05-05</departure_date><currencycode>USD</currencycode><totalprice>247.09</totalprice></room>`, id, ref)
	}
	doc := providerDocument{PropertyID: casaID, UnitID: f.unit, ListingID: "listing", ExternalUnitID: "room", Position: 1, EventID: "pair",
		Payload: `<reservation account="Casa Maré" revision="1"><hotel_id>listing</hotel_id><id>ABC</id><status>new</status>` + room("room", "A") + room("second", "B") + "</reservation>"}
	bad := doc
	bad.Payload = strings.Replace(doc.Payload, "second", "unknown", 1)
	f.sendDocument(f.id, bad, 404)
	for range 2 {
		f.sendDocument(f.id, doc, 200)
		f.check(runBookingSync(ctx, f.db, time.Now()))
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 2)
	f.expect("SELECT count(*) FROM booking_simulated_receipts", 1)
	doc.Position, doc.EventID = 3, "cancel-B"
	doc.Payload = strings.NewReplacer(`revision="1"`, `revision="2"`, "new", "cancelled", room("room", "A"), "").Replace(doc.Payload)
	doc.ExternalUnitID = "second"
	f.check(f.db.QueryRow(ctx, `SELECT m.unit_id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1 AND l.external_unit_id='second'`, f.id).Scan(&doc.UnitID))
	f.sendDocument(f.id, doc, 200)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/A' AND state='confirmed'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/B' AND state='cancelled'", 1)
	f.expect("SELECT count(*) FROM booking_simulated_receipts", 2)
}

func TestBookingComReceiptScope(t *testing.T) {
	f := bookingComTestSource(t, "ota-xml", false)
	ctx := t.Context()
	apply := func(e bookingObservation) bookingStream {
		s := f.stage(f.account.ID, b.OfficialAPI, e)
		f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error { return pollBookingPage(ctx, tx, s, time.Now(), false) }))
		return s
	}
	e := testRoomEvent(1, "ota-xml")
	s := apply(e)
	now := time.Now().Add(time.Minute)
	scope := f.binding.Approval.Scopes
	f.binding.Approval.Scopes = scope[:3]
	f.bind()
	if _, err := claimBookingDelivery(ctx, f.db, s.ID, now); err == nil {
		t.Fatal("acknowledged without grant")
	}
	f.binding.Approval.Scopes = scope
	f.bind()
	if _, err := claimBookingDelivery(ctx, f.db, s.ID, now); err != nil {
		t.Fatal(err)
	}
	e.Position, e.EventID, e.Arrival, e.BookingCom.Delivery = 2, "conflict", "2096-05-02", "conflict"
	apply(e)
	e = testRoomEvent(3, "ota-xml")
	e.RecordID, e.Reference, e.BookingCom.Reservation = "XYZ", "XYZ", "XYZ"
	apply(e)
	a, err := claimBookingDelivery(ctx, f.db, s.ID, now)
	f.check(err)
	if a.Write.Target.ExternalID != e.EventID {
		t.Fatal("stalled on conflicting delivery")
	}
	f.change(bookingChange{Action: "confirm", Key: f.account.Listings[0].Key, PropertyID: casaID, NewUnit: "Replacement"}, 200)
	var next string
	f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_mappings WHERE listing_key=$1 AND ended_at IS NULL", f.account.Listings[0].Key).Scan(&next))
	f.binding.Approval.Mappings = []string{next}
	f.binding.BookingCom[next] = testBookingRoom("room", "ota-xml")
	f.bind()
	if _, err := claimBookingDelivery(ctx, f.db, s.ID, now.Add(2*time.Minute)); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("old authorization followed reassignment", err)
	}
}

func TestBookingComCalendarGap(t *testing.T) {
	f := newHostForChannel(t, villaID, "Villa Jacaranda", b.BookingCom)
	now := time.Now().UTC().Add(time.Minute)
	calendar := func(body string) {
		f.check(runCalendars(t.Context(), f.db, now, func(context.Context, string) ([]byte, error) {
			return []byte(calendarHeader + body + calendarEnd), nil
		}))
		now = now.Add(calendarInterval)
	}
	calendar(calendarEntry("one", 1, 1, 5, "X-REVE-RESERVATION-ID:ABC/A\r\n"))
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 1)
	f.send("qualified", bookingComMail+"Room reservation ID: A\n")
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
	calendar("")
	f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE resolved_at IS NULL", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
	f.expect("SELECT count(*) FROM booking_reservation_events", 1)
}
