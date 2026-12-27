package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (f *reservationFixture) sendDocument(id string, in providerDocument, status int) {
	f.t.Helper()
	f.do("POST", "/api/v1/booking/accounts/"+id+"/sync", map[string]any{"action": "provider", "method": "api", "kind": "reservation.read", "provider": in},
		f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
}

func TestBookingChannelDocuments(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	_, err := f.db.Exec(ctx, `UPDATE booking_connections SET channel='booking.com' WHERE id=$1`, f.id)
	f.check(err)
	villaUnit := f.calendar(villaID).Units[0].ID
	casa := f.read(f.id, casaID)
	villa := f.read(f.other, villaID)
	if casa.Provider == nil || villa.Provider == nil || casa.Provider.Name != "Booking.com" || villa.Provider.Name != "Airbnb" ||
		!strings.Contains(casa.Provider.Operations[b.OpSendMessage].Next, "messaging_api_rtb_enabled") ||
		!strings.Contains(villa.Provider.Operations[b.OpSubmitClaim].Next, "Resolution Center") {
		t.Fatal("missing distinct channel requirements")
	}
	for _, v := range []bookingPolicyView{casa, villa} {
		if len(v.Provider.Operations) != len(b.BookingOperations()) || v.Accepted != nil || v.Routes[b.OpSubmitClaim].Effective != "" {
			t.Fatal("incomplete coverage or unapproved method")
		}
	}
	f.request(f.other, villaID, f.manager, bookingPolicyChange{Action: "enable_simulator"}, 200)
	f.request(f.other, villaID, f.manager, f.rule(b.Simulation, "automatic", 10), 409) // stale policy
	rule := f.rule(b.Simulation, "automatic", 10)
	rule.Revision = 1
	f.request(f.other, villaID, f.manager, rule, 200)
	f.change(f.rule(b.Simulation, "automatic", 10), 200)
	f.startRequest(1, "ABC")
	inquiry := newInquiry("ABC")
	inquiry.UnitID = villaUnit
	f.do("POST", reservationPath(villaID), reservationChange{ID: reservationID(3), ConnectionID: f.other, Action: "propose", Command: inquiry},
		f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	doc := func(pos, rev int64, status, departure string) providerDocument {
		payload := fmt.Sprintf(`<reservation account="Casa Maré" revision="%d"><hotel_id>listing</hotel_id><id>ABC</id><status>%s</status><room><id>room</id><arrival_date>2027-05-01</arrival_date><departure_date>%s</departure_date><currencycode>USD</currencycode><totalprice>247.09</totalprice></room></reservation>`, rev, status, departure)
		return providerDocument{PropertyID: casaID, UnitID: f.unit, ListingID: "listing", ExternalUnitID: "room", Position: pos, EventID: fmt.Sprint("event-", pos), Payload: payload}
	}
	first := doc(1, 1, "new", "2027-05-05")
	other := providerDocument{PropertyID: villaID, UnitID: villaUnit, ListingID: "listing", ExternalUnitID: "room", Position: 1, EventID: "event-1",
		Payload: `{"host_account":"Villa Jacaranda","listing_id":"listing","unit_code":"room","confirmation_code":"ABC","revision":1,"status":"accepted","check_in":"2027-05-01","check_out":"2027-05-05","earnings":{"currency":"USD","gross_minor":30000}}`}
	f.sendDocument(f.id, other, 404)
	bad := first
	for _, raw := range []string{other.Payload, strings.Replace(first.Payload, "Casa Maré", "Villa Jacaranda", 1), strings.Replace(first.Payload, "247.09", "247.009", 1), first.Payload + first.Payload} {
		bad.Payload = raw
		f.sendDocument(f.id, bad, 400)
	}
	f.expect("SELECT count(*) FROM booking_sync_events", 0)
	for range 2 {
		f.sendDocument(f.id, first, 200)
		f.sendDocument(f.other, other, 200)
		f.check(runBookingSync(ctx, f.db, time.Now()))
	}
	f.expect("SELECT count(*) FROM booking_sync_events WHERE data->'gross'->>'Currency'='USD' AND data->'gross'->>'Amount' IN ('24709','30000') AND data::text NOT LIKE '%host_account%' AND data::text NOT LIKE '%totalprice%'", 2)
	f.expect("SELECT count(*) FROM booking_financial_lines", 0)
	f.expect("SELECT count(*) FROM guest_threads", 2)
	for index, property := range []string{casaID, villaID} {
		cal := f.calendar(property)
		if len(cal.Stays) != 1 || len(cal.Inquiries) != 1 || cal.Inquiries[0].StayID == nil || *cal.Inquiries[0].StayID != cal.Stays[0].ID {
			t.Fatalf("missing inquiry link %+v", cal)
		}
		incoming := f.incoming("ABC")
		if property == villaID {
			incoming.ConnectionID, incoming.UnitID = f.other, villaUnit
		}
		thread := f.receive(incoming)
		if f.receive(incoming) != thread {
			t.Fatal("duplicate message created thread")
		}
		op := reservationID(20 + index)
		reply := map[string]string{"action": "propose", "id": op, "body": "Here is your arrival information", "fault": "lost"}
		f.thread(thread, reply)
		f.thread(thread, reply)
		f.check(runGuestInbox(ctx, f.db, time.Now()))
		if v := f.thread(thread, nil); len(v.Messages) != 2 || v.Messages[1].Delivery != "uncertain" {
			t.Fatal(v)
		}
		v := f.thread(thread, map[string]string{"action": "reconcile", "id": op})
		if v.Messages[1].Delivery != "confirmed" {
			t.Fatal(v)
		}
	}
	f.expect("SELECT count(*) FROM guest_receipts", 2)
	f.expect("SELECT count(*) FROM guest_messages WHERE source='reply'", 2)
	update := doc(2, 2, "modified", "2027-05-06")
	f.sendDocument(f.id, update, 200)
	f.sendDocument(f.id, update, 200)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	f.expect("SELECT departure-arrival FROM booking_sync_stays WHERE connection_id=$1", 5, f.id)
	f.sendDocument(f.id, doc(3, 3, "cancelled", "2027-05-06"), 200)
	f.sendDocument(f.id, doc(4, 2, "modified", "2027-05-06"), 200)
	other.Payload = strings.Replace(strings.Replace(other.Payload, "accepted", "checked_out", 1), `"revision":1`, `"revision":2`, 1)
	other.Position, other.EventID = 2, "event-2"
	f.sendDocument(f.other, other, 200)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='cancelled'", 1, f.id)
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='stale'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays", 2)
	f.expect("SELECT count(*) FROM booking_proposals WHERE workflow='inventory'", 0)
	var thread string
	f.check(f.db.QueryRow(ctx, "SELECT id FROM guest_threads WHERE connection_id=$1", f.other).Scan(&thread))
	if v := f.thread(thread, nil); v.State != "completed" || len(v.Messages) != 2 || v.InquiryID != reservationID(3) {
		t.Fatal(v)
	}
	_, err = f.db.Exec(ctx, `UPDATE booking_methods SET revoked_at=now() WHERE method<>'calendar' AND connection_id=$1`, f.other)
	f.check(err)
	f.sendDocument(f.other, other, 409)
	if v := f.read(f.other, villaID); v.Routes[b.OpAvailability].Effective != b.Calendar || v.Routes[b.OpReservations].Effective != "" {
		t.Fatal("calendar grant leaked")
	}
	block := sampleObservation(1)
	block.RecordID, block.Reference, block.State = "ICAL", "", "blocked"
	f.stage(f.other, b.Calendar, block)
	f.check(runBookingSync(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 1, f.other)
	f.expect("SELECT count(*) FROM booking_browsers", 0)
	f.expect("SELECT count(*) FROM booking_outbox WHERE browser_id IS NOT NULL", 0)
	f.sendDocument(f.id, first, 200)
}

func TestBookingChannelPayout(t *testing.T) {
	testChannelPayout(t, b.BookingCom)
}

func TestVrboPayout(t *testing.T) {
	testChannelPayout(t, b.Vrbo)
}

func testChannelPayout(t *testing.T, provider b.Channel) {
	f := &bookFixture{reservationFixture: newReservationFixture(t)}
	_, err := f.db.Exec(t.Context(), `UPDATE booking_connections SET channel=$2 WHERE id=$1`, f.id, provider)
	f.check(err)
	f.elena = workspaceTestSignIn(t, f.do, f.password)("elena@example.test")
	f.otherOwner = f.one("SELECT id FROM users WHERE email='elena@example.test'")
	for _, x := range []struct {
		id, property, owner, key string
		c                        b.Channel
		dest                     *string
	}{
		{f.id, casaID, f.ownerID, f.owner, provider, &f.casa},
		{f.other, villaID, f.otherOwner, f.elena, b.Airbnb, &f.villa},
	} {
		v := f.read(x.id, x.property)
		if !v.Simulator {
			f.request(x.id, x.property, f.manager, bookingPolicyChange{Action: "enable_simulator", Revision: v.Revision}, 200)
		}
		for _, op := range []b.Operation{b.OpFinancialLines, b.OpPayouts, b.OpSettlements} {
			v = f.read(x.id, x.property)
			f.request(x.id, x.property, f.manager, bookingPolicyChange{Action: "rule", Revision: v.Revision, Rule: bookingRule{Operation: op, Method: b.Simulation, Mode: "automatic"}}, 200)
		}
		profile, _ := channel.Lookup(x.c)
		// Keep the host claim inside its checkout-relative submission window.
		departure := time.Now().UTC().AddDate(0, 0, -1)
		payload, err := profile.Encode(channel.Record{
			Account: v.Choices[0].Account.ExternalID, Listing: "listing", Unit: "room", ID: "earnings", State: "completed", Revision: 1,
			Arrival: departure.AddDate(0, 0, -4).Format(time.DateOnly), Departure: departure.Format(time.DateOnly), Currency: "USD", Amount: 20000,
		})
		f.check(err)
		unit := f.calendar(x.property).Units[0].ID
		f.sendDocument(x.id, providerDocument{PropertyID: x.property, UnitID: unit, ListingID: "listing", ExternalUnitID: "room", Position: 1, EventID: "fixture", Payload: string(payload)}, 200)
		f.check(runBookingSync(t.Context(), f.db, time.Now()))
		*x.dest = f.calendar(x.property).Stays[0].ID
		if x.c == b.Airbnb {
			open := caseCommand{Action: "open", ConnectionID: x.id, PropertyID: villaID, UnitID: unit, Kind: "host", Category: "excessive_cleaning", Severity: "major", Responsible: "guest", Note: "Documented extra cleaning"}
			k := f.recordCase(caseView{}, 601, open, 200)
			amount := int64(1500)
			k = f.recordCase(k, 602, caseCommand{Action: "prepare", StayID: *x.dest, Remedy: "recovery", Currency: "USD", Amount: &amount}, 200)
			if k.Restriction != "" || k.RuleVersion != "airbnb-resolution-pilot-1" {
				t.Fatal(k)
			}
			k = f.recordCase(k, 603, caseCommand{Action: "submit", Note: "Request recovery"}, 200)
			if k.ExternalID != "" || k.State != "open" || k.Routes[b.OpSubmitClaim].Effective != "" || k.Routes[b.OpSubmitClaim].Reason == "" {
				t.Fatal(k)
			}
			f.expect("SELECT count(*) FROM guest_case_receipts", 0)
		}
		f.termsFor(x.property, x.owner, x.key, "USD", "2027-01-01", 1000)
		gross := f.line(*x.dest, "gross", "USD", 20000)
		commission := f.line(*x.dest, "commission", "USD", -2000)
		payout := f.payout(strings.ToUpper(profile.Name), 18000, gross, commission)
		f.confirm(payout, nil, 200)
		f.match(f.bank(strings.ToUpper(profile.Name), 18000), payout, 200)
		f.expect("SELECT sum(bank) FROM finance_journal WHERE property_id=$1", 18000, x.property)
	}
	f.balanced()
}

func TestBookingChannelGrossConflict(t *testing.T) {
	f := newPolicyFixture(t)
	var page []bookingObservation
	for i, amount := range []*b.BookingAmount{
		nil,
		{Amount: 30000, Currency: "USD"},
		{Amount: 30001, Currency: "USD"},
		{Amount: 30000, Currency: "DOP"},
		{Amount: 30000, Currency: "USD"},
		nil,
	} {
		e := sampleObservation(int64(i + 1))
		e.Revision, e.Gross = 1, amount
		page = append(page, e)
	}
	f.stage(f.id, b.OfficialAPI, page...)
	f.check(runBookingSync(t.Context(), f.db, time.Now()))
	f.expect("SELECT count(*) FROM booking_sync_events WHERE position IN (3,4) AND result='review' AND stay_id IS NULL", 2)
	f.expect("SELECT count(*) FROM booking_sync_events WHERE position IN (2,5,6) AND result='linked' AND stay_id IS NOT NULL", 3)
	f.expect("SELECT count(*) FROM booking_sync_stays", 1)
	f.expect("SELECT count(*) FROM booking_financial_lines", 0)
}
