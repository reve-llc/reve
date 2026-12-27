package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

const directPath = "/api/v1/direct/trips"

type directFixture struct {
	*reservationFixture
	guest, otherGuest map[string]string
	sample            directCommand
	external          string
}

func newDirectFixture(t *testing.T, ops *operationsFixture) *directFixture {
	f := &directFixture{}
	if ops == nil {
		f.reservationFixture = newReservationFixture(t)
		f.do = workspaceTestRequester(t, (&app{db: f.db, objects: &testStore{}}).handler())
	} else {
		f.reservationFixture = &reservationFixture{policyFixture: &policyFixture{syncFixture: ops.syncFixture, manager: ops.manager, id: ops.id}}
		f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_units WHERE property_id=$1", casaID).Scan(&f.unit))
	}
	login := func() map[string]string {
		r := f.do("POST", "/api/v1/direct/session", nil, "", nil, 204)
		c := r.Result().Cookies()[0]
		if !c.HttpOnly || !c.Secure || c.Name != directCookie || !validToken(c.Value) {
			t.Fatal("guest cookie")
		}
		return map[string]string{"Cookie": c.Name + "=" + c.Value}
	}
	f.guest, f.otherGuest = login(), login()
	day := time.Now().UTC().AddDate(0, 0, 7)
	f.sample = directCommand{ID: reservationID(831), Action: "request", Guest: "Sample", Quote: inventoryMoney{Amount: 97500, Currency: "USD"},
		directDates: directDates{"mare", day.Format(time.DateOnly), day.AddDate(0, 0, 3).Format(time.DateOnly), 2}}
	if len(f.search()) != 0 {
		t.Fatal("unpublished listing")
	}
	f.external = f.id
	f.id = f.publish(casaID, f.unit)
	f.view = f.read(f.id, casaID)
	return f
}

func (f *directFixture) publish(property, unit string) string {
	f.t.Helper()
	f.do("POST", "/api/v1/booking/accounts", bookingChange{Action: "publish_direct", PropertyID: property, UnitID: unit}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	var id string
	f.check(f.db.QueryRow(f.t.Context(), `SELECT id FROM booking_connections WHERE channel='direct' AND external_id=$1`, directListings[property].slug).Scan(&id))
	return id
}

func (f *directFixture) search() map[string]inventoryMoney {
	var q map[string]inventoryMoney
	r := f.do("GET", "/api/v1/direct/search?guests=2&arrival="+f.sample.Arrival+"&departure="+f.sample.Departure, nil, "", nil, 200)
	if strings.Contains(r.Body.String(), f.unit) || strings.Contains(r.Body.String(), "concierge") {
		f.t.Fatal("private data in search")
	}
	decodeSchedulingResponse(f.t, r, &q)
	return q
}

func (f *directFixture) trip(id string, in any) directTrip {
	f.t.Helper()
	path, method := directPath, "GET"
	if id != "" {
		path += "/" + id
	}
	if in != nil {
		method = "POST"
	}
	var v directTrip
	decodeSchedulingResponse(f.t, f.do(method, path, in, "", f.guest, 200), &v)
	return v
}

func (f *directFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.db.Exec(f.t.Context(), sql, args...)
	f.check(err)
}

func TestDirectHoldCompetition(t *testing.T) {
	f := newDirectFixture(t, nil)
	if f.search()["mare"] != f.sample.Quote {
		t.Fatal("published price")
	}
	f.raceHolds()
	if len(f.search()) != 0 {
		t.Fatal("held dates available")
	}
	f.check(expireBookingRequests(t.Context(), f.db, time.Now().Add(16*time.Minute)))
	if f.search()["mare"] != f.sample.Quote {
		t.Fatal("expired dates unavailable")
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 0)
	f.exec(`INSERT INTO booking_inventory_nights(unit_id,night,settings) VALUES($1,$2,'{"maintenance":true}')`, f.unit, f.sample.Arrival)
	if len(f.search()) != 0 {
		t.Fatal("maintenance ignored")
	}
}

func (f *directFixture) raceHolds() {
	t := f.t
	t.Helper()
	handler := (&app{db: f.db}).handler()
	raw, err := json.Marshal(f.sample)
	f.check(err)
	replies := make(chan int, 2)
	ready := make(chan struct{})
	for _, h := range []map[string]string{f.guest, f.otherGuest} {
		go func() {
			r := httptest.NewRequest("POST", directPath, bytes.NewReader(raw))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Cookie", h["Cookie"])
			w := httptest.NewRecorder()
			<-ready
			handler.ServeHTTP(w, r)
			replies <- w.Code
		}()
	}
	close(ready)
	a, b := <-replies, <-replies
	if min(a, b) != 200 || max(a, b) != 409 {
		t.Fatalf("hold competition %d %d", a, b)
	}
	f.expect("SELECT count(*) FROM booking_inquiries WHERE state='request'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 1)
	f.expect("SELECT count(*) FROM reservation_jobs", 0)
}

func TestDirectPricingAndDecisions(t *testing.T) {
	f := newDirectFixture(t, nil)
	bad := f.sample
	bad.Guests = 7
	f.do("POST", directPath, bad, "", f.guest, 409)
	f.exec(`INSERT INTO booking_inventory_nights(unit_id,night,settings) VALUES($1,$2,'{"minimum":4}')`, f.unit, bad.Arrival)
	if len(f.search()) != 0 {
		t.Fatal("minimum ignored")
	}
	f.exec(`UPDATE booking_inventory_nights SET settings='{"rate":{"amount":33000,"currency":"USD"},"fee":{"amount":25,"currency":"USD"}}'`)
	q := f.search()["mare"]
	if q.Amount != 98025 {
		t.Fatal(q)
	}
	f.do("POST", directPath, f.sample, "", f.guest, 409)
	f.sample.Quote = q
	trip := f.trip("", f.sample)
	command := reservationCommand{Kind: "accept", Target: trip.ID, Revision: 2}
	f.exec(`INSERT INTO booking_inventory_nights(unit_id,night,settings) VALUES($1,$2,'{"closedToDeparture":true}')`, f.unit, bad.Departure)
	f.act(840, "propose", command, 200)
	f.act(840, "decide", command, 409)
	command.Kind = "decline"
	f.act(841, "propose", command, 200)
	f.act(841, "decide", command, 200)
	if f.trip(trip.ID, nil).State != "declined" {
		t.Fatal("decline missing")
	}
	f.expect("SELECT count(*) FROM booking_reservation_events", 0)
	f.exec("DELETE FROM booking_inventory_nights WHERE night=$1", bad.Departure)
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpAcceptReservation, Method: b.Simulation, Mode: "automatic", DailyLimit: 1}}, 200)
	f.sample.ID = reservationID(842)
	if f.trip("", f.sample).State != "confirmed" {
		t.Fatal("automatic acceptance missing")
	}
	day := time.Now().UTC().AddDate(0, 0, 18)
	f.sample.Arrival, f.sample.Departure = day.Format(time.DateOnly), day.AddDate(0, 0, 3).Format(time.DateOnly)
	f.sample.ID, f.sample.Quote.Amount = reservationID(843), 97500
	if f.trip("", f.sample).State != "request" {
		t.Fatal("daily limit ignored")
	}
	f.expect("SELECT count(*) FROM booking_proposals WHERE outcome='escalated'", 1)
}
func TestDirectGuestJourney(t *testing.T) {
	ops := newOperationsFixture(t, casaID, "automatic")
	f := newDirectFixture(t, ops)
	ctx := t.Context()
	ops.path = "/api/v1/booking/accounts/" + f.id + "/operations?propertyId=" + casaID
	ops.request(operationRequest{Action: "save", Rules: ops.rules}, 200)
	inv := &inventoryFixture{reservationFixture: f.reservationFixture, property: casaID}
	inv.rules(f.external, b.OpBlock, b.OpAvailability)
	f.sample.Action, f.sample.Body = "inquire", "Is there a kettle?"
	trip := f.trip("", f.sample)
	if trip.State != "inquiry" || f.trip("", f.sample).ID != trip.ID {
		t.Fatal(trip)
	}
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	f.expect("SELECT count(*) FROM booking_guarded_dates", 0)
	var threadID string
	f.check(f.db.QueryRow(ctx, "SELECT id FROM guest_threads").Scan(&threadID))
	if v := f.thread(threadID, nil); v.InquiryID != trip.ID || v.StayID != "" || len(v.Messages) != 1 {
		t.Fatal("direct inquiry created a stay")
	}
	ask := directCommand{ID: reservationID(832), Action: "request"}
	trip = f.trip(trip.ID, ask)
	if trip.State != "request" || trip.Until == nil {
		t.Fatal(trip)
	}
	f.check(runInventory(ctx, f.db))
	f.check(runReservationOperations(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM reservation_jobs", 0)
	var approval string
	f.check(f.db.QueryRow(ctx, `SELECT id FROM booking_proposals WHERE operation='reservation.accept'`).Scan(&approval))
	for range 2 {
		f.do("POST", reservationPath(casaID), reservationChange{ID: approval, ConnectionID: f.id, Action: "decide", Command: reservationCommand{Kind: "accept"}}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
		f.check(runReservationOperations(ctx, f.db, time.Now()))
		f.check(runInventory(ctx, f.db))
	}
	if f.trip(trip.ID, ask).State != "confirmed" {
		t.Fatal("missing confirmation")
	}
	f.expect("SELECT count(*) FROM booking_sync_stays", 1)
	f.expect("SELECT count(*) FROM booking_reservation_events", 1)
	f.expect("SELECT count(*) FROM reservation_jobs", 6)
	f.expect("SELECT count(*) FROM booking_proposals WHERE operation='availability.block' AND outcome='confirmed' AND connection_id=$1", 3, f.external)
	var stay string
	f.check(f.db.QueryRow(ctx, "SELECT stay_id FROM booking_inquiries WHERE id=$1", trip.ID).Scan(&stay))
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpModifyReservation, Method: b.Simulation, Mode: "automatic", DailyLimit: 10}}, 200)
	f.act(833, "propose", reservationCommand{Kind: "check_in", Target: stay, Revision: 1}, 200)
	f.act(834, "propose", reservationCommand{Kind: "complete", Target: stay, Revision: 2}, 200)
	m := directCommand{ID: reservationID(835), Action: "message", Body: "We checked out."}
	f.trip(trip.ID, m)
	f.trip(trip.ID, m)
	if v := f.thread(threadID, nil); v.StayID != stay || v.State != "completed" || len(v.Messages) != 2 {
		t.Fatal("direct conversation lost after checkout")
	}
	m.Body = "Changed"
	f.do("POST", directPath+"/"+trip.ID, m, "", f.guest, 409)
	claim := directCommand{ID: reservationID(836), Action: "case", Category: "missing_amenities", Body: "No kettle", Refund: 1000}
	f.trip(trip.ID, claim)
	trip = f.trip(trip.ID, claim)
	if trip.State != "completed" || len(trip.Cases) != 1 || !strings.Contains(string(trip.Messages), "kettle") {
		t.Fatal(trip)
	}
	f.expect("SELECT count(*) FROM guest_cases WHERE stay_id=$1 AND requested=1000", 1, stay)
	f.expect("SELECT count(*) FROM guest_threads", 1)
	f.expect("SELECT count(*) FROM guest_messages", 2)
	f.expect("SELECT count(*) FROM finance_journal", 0)

	id := trip.Cases[0].ID
	rec := &recordsFixture{reservationFixture: f.reservationFixture, path: casePath + "/" + id}
	rec.exec(`INSERT INTO media(id,property_id,job_id,object_key,content_type) VALUES($1,$2,$1,'clean.jpg','image/jpeg')`, casaJob, casaID)
	rec.read()
	rec.link(837, "media", casaJob)
	url := directPath + "/" + trip.ID + "/cases/" + id + "/media/" + casaJob
	f.do("GET", url, nil, "", f.guest, 404)
	share := rec.command(838, "share")
	share.Source, share.Kind, share.Audience = casaJob, "media", "guest"
	rec.apply(share, 200)
	f.do("GET", url, nil, "", f.guest, 200)
	f.do("GET", url, nil, "", f.otherGuest, 404)
	f.do("GET", url, nil, f.manager, nil, 404)
	f.do("POST", directPath+"/"+trip.ID, claim, "", f.otherGuest, 404)
	share.ID, share.Revision, share.Action = reservationID(839), rec.view.Revision, "revoke"
	rec.apply(share, 200)
	f.do("GET", url, nil, "", f.guest, 404)
	f.publish(villaID, "")
	villa := f.sample
	villa.Listing, villa.Quote.Amount = "jacaranda", 187500
	var v directTrip
	decodeSchedulingResponse(t, f.do("POST", directPath, villa, "", f.otherGuest, 200), &v)
	f.do("GET", directPath+"/"+v.ID, nil, "", f.guest, 404)
	f.do("GET", strings.Replace(url, trip.ID, v.ID, 1), nil, "", f.otherGuest, 404)
	f.do("DELETE", "/api/v1/direct/session", nil, "", f.guest, 204)
	f.do("GET", directPath+"/"+trip.ID, nil, "", f.guest, 404)
}

func TestDirectSessionRenewal(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.exec("UPDATE direct_sessions SET expires_at=now()+interval '2 days'")
	f.sample.Action, f.sample.Body = "inquire", "Hello"
	r := f.do("POST", directPath, f.sample, "", f.guest, 200)
	if r.Header().Get("Cache-Control") != "private, no-store" || r.Result().Cookies()[0].MaxAge != 90*86400 {
		t.Fatal("session not renewed")
	}
	f.expect("SELECT count(*) FROM direct_sessions WHERE expires_at>now()+interval '89 days'", 1)
	var trip directTrip
	decodeSchedulingResponse(t, r, &trip)
	f.exec("UPDATE guest_threads SET retain_until=now()+interval '15 days'")
	f.do("POST", directPath+"/"+trip.ID, directCommand{Action: "request", ID: reservationID(844)}, "", f.guest, 409)
	f.expect("SELECT count(*) FROM guest_threads WHERE retain_until<now()+interval '16 days'", 1)
}

func TestDirectReplyFiles(t *testing.T) {
	f := newDirectFixture(t, nil)
	trip := f.trip("", f.sample)
	inquiry := f.calendar(casaID).Inquiries[0]
	if inquiry.Direct == nil || inquiry.Direct.Amount != trip.Quote.Amount || inquiry.Direct.Guests != trip.Guests || inquiry.Conversation == nil {
		t.Fatal(inquiry)
	}
	thread := *inquiry.Conversation
	reply := map[string]any{"action": "propose", "id": reservationID(845), "body": "Welcome", "file": []byte(emailPDF), "fault": "lost"}
	v := f.thread(thread, reply)
	file := v.Messages[0].Files[0].ID
	url := directPath + "/" + trip.ID + "/files/" + file
	f.do("GET", url, nil, "", f.guest, 404)
	f.thread(thread, map[string]any{"action": "decide", "id": reservationID(845)})
	f.check(runGuestInbox(t.Context(), f.db, time.Now()))
	if strings.Contains(string(f.trip(trip.ID, nil).Messages), "Welcome") {
		t.Fatal("unconfirmed reply visible")
	}
	f.do("GET", url, nil, "", f.guest, 404)
	f.check(runGuestInbox(t.Context(), f.db, time.Now()))
	if !strings.Contains(string(f.trip(trip.ID, nil).Messages), file) {
		t.Fatal("missing confirmed attachment")
	}
	f.do("GET", url, nil, "", f.guest, 200)
	f.do("GET", url, nil, "", f.otherGuest, 404)
	f.check(runGuestInbox(t.Context(), f.db, time.Now().Add(91*24*time.Hour)))
	f.do("GET", url, nil, "", f.guest, 404)
}
