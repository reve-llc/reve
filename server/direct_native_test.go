package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

func (f *directFixture) nativeListing(property string, in listingCommand, status int) {
	f.t.Helper()
	f.do("POST", "/api/v1/booking/listings?target=native&propertyId="+property, in, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
}

func (f *directFixture) native(property string) {
	f.t.Helper()
	ctx := f.t.Context()
	var photo string
	f.check(f.db.QueryRow(ctx, "INSERT INTO booking_units(property_id,name,simulated) VALUES($1,'Guest home',false) RETURNING id", property).Scan(&f.unit))
	f.check(f.db.QueryRow(ctx, "INSERT INTO booking_listing_photos(property_id,admin_id,jpeg) VALUES($1,$2,$3) RETURNING id", property, f.admin, []byte("test photo")).Scan(&photo))
	l := directListings[property]
	content := b.ListingContent{Fields: map[string]string{"title": l.name, "location": "Cabarete", "description": "The guest home", "policies": "Quiet evenings", "amenities": "Pool", "capacity": "6", "nightly": "325.00", "currency": "USD"}, Photos: []string{photo}}
	save := listingCommand{Action: "save", UnitID: f.unit, Content: content}
	f.nativeListing(property, save, 200)
	pub := listingCommand{Action: "publish", Revision: 1, Checked: true}
	f.t.Setenv("REVE_DIRECT_BOOKINGS", "")
	f.nativeListing(property, pub, 409)
	cfg, err := json.Marshal([]directGrant{{f.admin, property, f.unit}})
	f.check(err)
	f.t.Setenv("REVE_DIRECT_BOOKINGS", string(cfg))
	f.nativeListing(property, pub, 200)
	f.sample.Listing = directHandle(property, true)
	f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_connections WHERE NOT simulated AND channel='direct' AND external_id=$1", f.sample.Listing).Scan(&f.id))
	f.view = f.read(f.id, property)
	f.refreshQuote()
}

func (f *directFixture) refreshQuote() {
	f.t.Helper()
	var quotes map[string]directQuote
	r := f.do("GET", "/api/v1/direct/search?breakdown=1&guests=2&arrival="+f.sample.Arrival+"&departure="+f.sample.Departure, nil, "", nil, 200)
	decodeSchedulingResponse(f.t, r, &quotes)
	q := quotes[f.sample.Listing]
	if q.ExpiresAt == nil || q.QuoteID == "" || len(q.Nights) == 0 {
		f.t.Fatal("missing native quote", quotes)
	}
	f.sample.ExpiresAt, f.sample.QuoteID, f.sample.Quote, f.sample.QuotedNights = q.ExpiresAt, q.QuoteID, q.inventoryMoney, q.Nights
}

func TestDirectNativeTerms(t *testing.T) {
	f := newDirectFixture(t, nil)
	demo := f.sample
	f.native(casaID)
	if f.view.Simulator || !f.view.Native || len(f.view.Choices) != 1 || f.view.Routes[b.OpAcceptReservation].Effective != b.Native {
		t.Fatal("native grant")
	}
	f.request(f.id, villaID, f.manager, nil, 404)
	f.change(bookingPolicyChange{Action: "enable_simulator"}, 409)
	for _, method := range []b.ConnectionMethod{b.Simulation, b.Calendar, b.Email, b.OfficialAPI, b.ChannelManager, b.Browser} {
		f.change(f.rule(method, "manual", 0), 409)
	}
	bad := f.sample
	bad.Guests++
	f.do("POST", directPath, bad, "", f.guest, 409)
	bad = f.sample
	later := time.Now().Add(time.Hour)
	bad.ExpiresAt = &later
	f.do("POST", directPath, bad, "", f.guest, 409)
	f.sample.Action, f.sample.Body = "inquire", "Pool?"
	ask := f.trip("", f.sample)
	if !ask.Native || ask.State != "inquiry" || ask.Policies != "Quiet evenings" {
		t.Fatal(ask)
	}
	f.expect("SELECT count(*) FROM booking_calendar_stays", 0)
	f.exec("UPDATE direct_trips SET quote_expires_at=now()-interval '1 minute'")
	f.do("POST", directPath+"/"+ask.ID, directCommand{Action: "request", ID: reservationID(1600)}, "", f.guest, 409)
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpAcceptReservation, Method: b.Native, Mode: "automatic", DailyLimit: 3}}, 200)
	f.sample.ID, f.sample.Action = reservationID(1601), "request"
	trip := f.trip("", f.sample)
	if trip.State != "confirmed" || trip.ID != f.trip("", f.sample).ID {
		t.Fatal(trip)
	}
	if f.search()["mare"] != demo.Quote {
		t.Fatal("native blocked demo")
	}
	f.expect("SELECT count(*) FROM booking_reservation_receipts", 1)
	f.expect("SELECT count(*) FROM booking_reservation_events", 1)
	f.nativeListing(casaID, listingCommand{Action: "unlist", Revision: 2, Checked: true}, 200)
	f.do("GET", directPath+"/"+trip.ID, nil, "", f.otherGuest, 404)
	t.Setenv("REVE_DIRECT_BOOKINGS", "")
	saved := f.trip(trip.ID, directCommand{Action: "message", Body: "Thanks!", ID: reservationID(1602)})
	if saved.State != "confirmed" {
		t.Fatal("lost stay")
	}
}

func TestDirectNativeInboxAndCheckout(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.native(casaID)
	for _, op := range []b.Operation{b.OpSendMessage, b.OpSendAutomatedMessage, b.OpAcceptReservation, b.OpModifyReservation} {
		f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: op, Method: b.Native, Mode: "automatic", DailyLimit: 2}}, 200)
	}
	rules := &guestRulesFixture{f.reservationFixture, "/api/v1/booking/accounts/" + f.id + "/guest-rules?propertyId=" + casaID}
	rules.edit(guestTemplate("confirmation", "automatic"), 200)
	trip := f.trip("", f.sample)
	if trip.State != "confirmed" {
		t.Fatal("stay was not confirmed")
	}
	f.nativeListing(casaID, listingCommand{Action: "unlist", Revision: 2, Checked: true}, 200)
	now := time.Now()
	rules.sweep(now)
	f.expect("SELECT count(*) FROM guest_messages WHERE delivery='queued'", 1)
	if string(f.trip(trip.ID, nil).Messages) != "[]" {
		t.Fatal("unconfirmed reply")
	}
	for range 2 {
		rules.deliver(now)
		rules.sweep(now)
	}
	f.expect("SELECT count(*) FROM guest_receipts WHERE method='native'", 1)
	var thread, stay string
	f.check(f.db.QueryRow(t.Context(), "SELECT t.id,i.stay_id FROM guest_threads t JOIN booking_inquiries i ON i.thread_id=t.external_id WHERE i.id=$1", trip.ID).Scan(&thread, &stay))
	v := f.thread(thread, nil)
	if !v.Native || len(v.Messages) != 1 || v.Messages[0].Body != "Welcome Sample to Casa Maré" || v.Messages[0].Delivery != "confirmed" {
		t.Fatal(v)
	}
	review := directCommand{ID: reservationID(1660), Action: "review", Rating: 5, Body: "Great views"}
	f.do("POST", directPath+"/"+trip.ID, review, "", f.guest, 409)
	f.act(1642, "propose", reservationCommand{Kind: "check_in", Revision: 1, Target: stay}, 200)
	f.act(1643, "propose", reservationCommand{Kind: "complete", Revision: 2, Target: stay}, 200)
	path := directPath + "/" + trip.ID
	cmd := directCommand{ID: reservationID(1644), Action: "message", Body: "Our checkout receipt", File: []byte("bad file")}
	f.do("POST", path, cmd, "", f.guest, 400)
	cmd.File = []byte(emailPDF)
	f.trip(trip.ID, cmd)
	f.trip(trip.ID, cmd)
	v = f.thread(thread, nil)
	if len(v.Messages) != 2 || len(v.Messages[1].Files) != 1 {
		t.Fatal(v)
	}
	file := "/files/" + v.Messages[1].Files[0].ID
	f.do("GET", path+file, nil, "", f.otherGuest, 404)
	f.do("GET", path+file, nil, "", f.guest, 200)
	f.do("GET", "/api/v1/booking/guest-inbox/"+thread+file, nil, f.manager, nil, 200)
	issue := directCommand{Action: "case", ID: reservationID(1645), Category: "missing_amenities", Body: "No kettle", Refund: 1500}
	f.trip(trip.ID, issue)
	after := f.trip(trip.ID, issue)
	if after.State != "completed" || len(after.Cases) != 1 {
		t.Fatal(after)
	}
	f.expect("SELECT count(*) FROM guest_cases WHERE stay_id=$1 AND requested=1500", 1, stay)
	records := recordsFixture{reservationFixture: f.reservationFixture, path: casePath + "/" + after.Cases[0].ID}
	records.read()
	attachment := v.Messages[1].Files[0].ID
	records.link(1650, "attachment", attachment)
	f.do("GET", records.path+"/records/attachment/"+attachment, nil, f.manager, nil, 200)
	f.do("GET", records.path+"/records/attachment/"+attachment, nil, f.owner, nil, 404)

	f.do("POST", path, review, "", f.otherGuest, 404)
	f.trip(trip.ID, review)
	if r := f.trip(trip.ID, review).Review; r == nil || r.Body != review.Body || r.Rating != 5 || r.Response != "" {
		t.Fatal(r)
	}
	review.ID = reservationID(1661)
	f.do("POST", path, review, "", f.guest, 409)
	var id string
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM guest_reviews WHERE external_id=$1", trip.ID).Scan(&id))
	f.do("GET", reviewPath+"/"+id, nil, f.owner, nil, 403)
	f.do("POST", reviewPath, incomingReview{Connection: f.id, Unit: f.unit, External: trip.ID, Revision: 2, ReviewedAt: time.Now(), Rating: 2, Scale: 5}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 404)
	r := &reviewFixture{reservationFixture: f.reservationFixture, path: reviewPath + "/" + id, index: 1670}
	r.refresh()
	r.changeReview(reviewAction{Action: "note", Note: "Private manager note"}, 200)
	r.changeReview(reviewAction{Action: "draft", Phrases: []int{0, 1, 0}}, 200)
	r.changeReview(reviewAction{Action: "propose"}, 200)
	if f.trip(trip.ID, nil).Review.Response != "" {
		t.Fatal("draft visible")
	}
	proof := r.changeReview(reviewAction{Action: "decide"}, 200)
	r.changeReview(proof, 200)
	r.changeReview(reviewAction{Action: "propose"}, 409)
	out := f.do("GET", path, nil, "", f.guest, 200).Body.String()
	if !strings.Contains(out, reviewPhrases[0][0]) || strings.Contains(out, "Private manager note") {
		t.Fatal("trip response mismatch")
	}
	f.expect("SELECT count(*) FROM guest_review_receipts", 1)
	f.expect("SELECT count(*) FROM finance_journal", 0)
}

func TestDirectNativeAirbnbBeforeDecision(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.native(casaID)
	ctx := t.Context()
	other := directFixture{reservationFixture: &reservationFixture{policyFixture: &policyFixture{syncFixture: f.syncFixture, manager: f.manager}}, sample: f.sample}
	other.native(villaID)
	grants, err := json.Marshal([]directGrant{{f.admin, casaID, f.unit}, {f.admin, villaID, other.unit}})
	f.check(err)
	t.Setenv("REVE_DIRECT_BOOKINGS", string(grants))
	// Approved free sources share the same physical production unit.
	account := b.BookingAccount{Channel: b.Airbnb, ExternalID: "Guest home"}
	cfg, err := json.Marshal([]bookingSourceConfig{{AdminID: f.admin, Account: account, Calendar: true, EmailDomain: mailDomain, EmailSender: mailSender, EmailRelayKey: testRelayKey}})
	f.check(err)
	t.Setenv("REVE_BOOKING_SOURCES", string(cfg))
	const path = "/api/v1/booking/accounts"
	h := map[string]string{"X-Reve-Profile": f.admin}
	var c bookingConnection
	change := func(in bookingChange) {
		in.ConnectionID, in.Revision = c.ID, c.Revision
		var dir bookingDirectory
		decodeSchedulingResponse(t, f.do("POST", path, in, f.manager, h, 200), &dir)
		for _, item := range dir.Connections {
			if item.Account == account && item.Mode == "production" {
				c = item
				return
			}
		}
		t.Fatal("missing Airbnb account")
	}
	change(bookingChange{Action: "connect", Mode: "production", Method: b.Calendar, Account: account})
	change(bookingChange{Action: "authorize", Method: b.Email})
	change(bookingChange{Action: "identify", Method: b.Calendar, PropertyID: casaID, Title: "Guest home", UnitName: "Home", ListingID: "listing", ExternalUnitID: "room"})
	change(bookingChange{Action: "confirm", PropertyID: casaID, UnitID: f.unit, Key: c.Listings[0].Key})
	mapping := c.Listings[0].MappingID
	t.Setenv("REVE_CALENDAR_SOURCES", `{"`+mapping+`":"https://example.test/casa.ics"}`)
	f.do("POST", path+"/"+c.ID+"/calendars", map[string]string{"action": "enable", "mapping": mapping}, f.manager, h, 200)
	var email emailView
	decodeSchedulingResponse(t, f.do("POST", path+"/"+c.ID+"/email", map[string]string{"action": "rotate", "sender": mailSender}, f.manager, h, 200), &email)
	deliver := func(origin, id, body string) {
		raw := fixtureEmail(id, body, "")
		f.do("POST", "/api/v1/booking/email/"+c.ID, raw, email.Bearer, relayEnvelope(c, email.Address, origin, raw), 202)
	}
	deliver("test", "test", "Reve forwarding test")
	trip := f.trip("", f.sample)
	if trip.State != "request" {
		t.Fatal(trip.State)
	}
	body := strings.NewReplacer("2027-05-01", trip.Arrival, "2027-05-05", trip.Departure).Replace(providerConfirmation(account))
	for range 2 {
		deliver("verified", "airbnb", body)
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='confirmed'", 1, c.ID)
	decide := reservationChange{ID: trip.ID, Action: "decide", ConnectionID: f.id, Command: reservationCommand{Kind: "accept"}}
	f.do("POST", reservationPath(casaID), decide, f.manager, h, 409)
	f.check(expireBookingRequests(ctx, f.db, time.Now().Add(16*time.Minute)))
	if got := f.search(); got[f.sample.Listing].Amount != 0 || got[other.sample.Listing].Amount == 0 {
		t.Fatal("incorrect property availability", got)
	}
	f.expect("SELECT count(*) FROM booking_calendar_stays WHERE unit_id=$1 AND state='confirmed'", 1, f.unit)

	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpAcceptReservation, Method: b.Native, Mode: "automatic", DailyLimit: 5}}, 200)
	day := time.Now().UTC().AddDate(0, 0, 18)
	f.sample.ID, f.sample.Arrival, f.sample.Departure = reservationID(1660), day.Format(time.DateOnly), day.AddDate(0, 0, 3).Format(time.DateOnly)
	f.refreshQuote()
	pending := f.trip("", f.sample)
	f.expect("SELECT count(*) FROM booking_proposals WHERE id=$1 AND outcome='approval'", 1, pending.ID)
	f.expect("SELECT count(*) FROM booking_unit_protections WHERE unit_id=$1 AND reason='comparison' AND recovered_at IS NULL", 1, f.unit)
	f.check(runBookingReconciliation(ctx, f.db, time.Now(), f.admin, c.ID))
	f.check(expireBookingRequests(ctx, f.db, time.Now().Add(16*time.Minute)))
	event := strings.NewReplacer("20960501", strings.ReplaceAll(trip.Arrival, "-", ""), "20960505", strings.ReplaceAll(trip.Departure, "-", "")).Replace(calendarEntry("linked", 1, 1, 5, "X-REVE-RESERVATION-ID:ABC\r\n"))
	f.check(runCalendars(ctx, f.db, time.Now().Add(time.Minute), func(context.Context, string) ([]byte, error) {
		return []byte(calendarHeader + event + calendarEnd), nil
	}))
	f.expect("SELECT count(*) FROM booking_current_sources WHERE connection_id=$1", 2, c.ID)
	for _, id := range []string{c.ID, f.id} {
		f.check(runBookingReconciliation(ctx, f.db, time.Now(), f.admin, id))
	}
	f.expect("SELECT count(*) FROM booking_unit_protections WHERE unit_id=$1 AND recovered_at IS NULL", 0, f.unit)
	f.sample.ID = reservationID(1661)
	if f.trip("", f.sample).State != "confirmed" {
		t.Fatal("automatic acceptance not restored")
	}
}

func TestDirectNativeRates(t *testing.T) {
	f := newDirectFixture(t, nil)
	demoUnit := f.unit
	f.native(casaID)
	for _, unit := range []string{demoUnit, f.unit} {
		f.nativeListing(villaID, listingCommand{Action: "save", UnitID: unit}, 404)
	}
	inv := &inventoryFixture{reservationFixture: f.reservationFixture, path: "/api/v1/properties/" + casaID + "/inventory?unitId=" + f.unit + "&night=" + f.sample.Arrival}
	night := inv.night(nil, 200)
	if len(night.Channels) != 1 || !night.Channels[0].Native {
		t.Fatal(night)
	}
	change := inventoryChange{Action: "direct_price", Mapping: night.Channels[0].Mapping, Settings: inventorySettings{Fee: &inventoryMoney{Currency: "DOP", Amount: 99}}}
	bad := change
	bad.Mapping = reservationID(1670)
	inv.night(bad, 404)
	bad.Action = "edit"
	inv.night(bad, 409)
	night = inv.night(change, 200)
	if f.search()[f.sample.Listing].Amount != 0 {
		t.Fatal("mixed currency quote")
	}
	change.Revision = night.Revision
	change.Settings.Fee.Currency = "USD"
	night = inv.night(change, 200)
	f.do("POST", directPath, f.sample, "", f.guest, 409)
	f.refreshQuote()
	if f.sample.Quote.Amount != 97599 || f.sample.QuotedNights[0].Fee != 99 {
		t.Fatal(f.sample.Quote)
	}
	change.Revision = night.Revision
	closed := true
	change.Settings = inventorySettings{Arrival: &closed}
	inv.night(change, 200)
	if f.search()[f.sample.Listing].Amount != 0 {
		t.Fatal("arrival rule ignored")
	}
}

func TestDirectNativeRace(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.native(casaID)
	f.raceHolds()
	f.exec(`INSERT INTO booking_inventory_nights(unit_id,night,settings) VALUES($1,$2,'{"maintenance":true}')`, f.unit, f.sample.Arrival)
	f.check(expireBookingRequests(t.Context(), f.db, time.Now().Add(16*time.Minute)))
	if f.search()[f.sample.Listing].Amount != 0 {
		t.Fatal("expiry released maintenance")
	}
	f.expect("SELECT count(*) FROM booking_calendar_stays WHERE unit_id=$1 AND state='blocked'", 0, f.unit)
	f.exec("DELETE FROM booking_inventory_nights WHERE unit_id=$1", f.unit)
	if f.search()[f.sample.Listing] != f.sample.Quote {
		t.Fatal("hold kept after expiry")
	}
}

func TestDirectNativeServiceHandoff(t *testing.T) {
	ops := newOperationsFixture(t, casaID, "automatic")
	f := newDirectFixture(t, ops)
	f.native(casaID)
	ops.path = "/api/v1/booking/accounts/" + f.id + "/operations?propertyId=" + casaID
	ops.request(operationRequest{Action: "save", Rules: ops.rules}, 200)
	trip := f.trip("", f.sample)
	f.check(runReservationOperations(t.Context(), f.db, time.Now()))
	f.expect("SELECT count(*) FROM reservation_jobs", 0)
	for range 2 {
		f.do("POST", reservationPath(casaID), reservationChange{ID: trip.ID, ConnectionID: f.id, Action: "decide", Command: reservationCommand{Kind: "accept"}}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
		f.check(runReservationOperations(t.Context(), f.db, time.Now()))
		f.expect("SELECT count(*) FROM reservation_jobs", 6)
		f.expect("SELECT count(*) FROM booking_reservation_events", 1)
	}
}

func TestDirectNativeGuestReplyTime(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.native(casaID)
	trip := f.trip("", f.sample)
	var thread string
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM guest_threads WHERE external_id=$1", trip.ID).Scan(&thread))
	id := reservationID(2510)
	f.thread(thread, map[string]string{"action": "propose", "id": id, "body": "Welcome"})
	f.trip(trip.ID, directCommand{ID: reservationID(2511), Action: "message", Body: "Where is the key?"})
	f.thread(thread, map[string]string{"action": "decide", "id": id})
	f.check(runGuestInbox(t.Context(), f.db, time.Now()))
	var messages []guestMessage
	f.check(json.Unmarshal(f.trip(trip.ID, nil).Messages, &messages))
	if len(messages) != 2 || messages[1].Body != "Welcome" {
		t.Fatal(messages)
	}
	f.expect("SELECT count(*) FROM guest_receipts r JOIN guest_messages m USING(operation_id) WHERE r.received_at=m.sent_at", 1)
}

func TestDirectNativeCaseSharingAndAwards(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.native(casaID)
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpAcceptReservation, Method: b.Native, Mode: "automatic", DailyLimit: 2}}, 200)
	trip := f.trip("", f.sample)
	var thread, stay string
	f.check(f.db.QueryRow(t.Context(), "SELECT t.id,i.stay_id FROM guest_threads t JOIN booking_inquiries i ON i.thread_id=t.external_id WHERE i.id=$1", trip.ID).Scan(&thread, &stay))
	c := caseCommand{Action: "open", ConnectionID: f.id, PropertyID: casaID, UnitID: f.unit, ThreadID: thread, Kind: "host", Category: "missing_equipment", Severity: "minor", Responsible: "guest", Note: "Missing towel"}
	v := f.recordCase(caseView{}, 2710, c, 200)
	amount := int64(100)
	prepare := caseCommand{Action: "prepare", Remedy: "recovery", Amount: &amount, Currency: "USD", Basis: "Towel", StayID: stay}
	v = f.recordCase(v, 2711, prepare, 200)
	rec := recordsFixture{reservationFixture: f.reservationFixture, path: casePath + "/" + v.ID}
	rec.exec(`INSERT INTO media(id,property_id,job_id,object_key,content_type) VALUES($1,$2,$1,'clean.jpg','image/jpeg')`, casaJob, casaID)
	rec.read()
	rec.link(2712, "media", casaJob)
	share := rec.command(2713, "share")
	share.Source, share.Kind, share.Audience = casaJob, "media", "guest"
	rec.apply(share, 409)
	f.do("GET", rec.path+"/preview", nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 404)
	share.Audience = "owner"
	rec.apply(share, 200)
	prepare.StayID = ""
	f.recordCase(v, 2714, prepare, 409)
	// A previously prepared award must still be repairable before resolution.
	f.exec("UPDATE guest_cases SET stay_id=NULL WHERE id=$1", v.ID)
	f.recordCase(v, 2715, caseCommand{Action: "resolve", Amount: &amount, Note: "Replacement"}, 409)
	prepare.StayID = stay
	v = f.recordCase(v, 2716, prepare, 200)
	f.recordCase(v, 2717, caseCommand{Action: "resolve", Amount: &amount, Note: "Replacement"}, 200)

}
