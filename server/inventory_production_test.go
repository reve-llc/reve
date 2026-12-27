package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (f *hostFixture) nightly(in inventoryChange, status int) inventoryNight {
	f.t.Helper()
	var v inventoryNight
	method := "GET"
	var body any
	if in.Action != "" {
		in.Mapping = f.mapping
		method, body = "POST", in
	}
	var unit string
	for _, l := range f.account.Listings {
		if l.MappingID == f.mapping {
			unit = l.UnitID
		}
	}
	if unit == "" {
		f.t.Fatal("no assignment")
	}
	path := "/api/v1/properties/" + f.property + "/inventory?unitId=" + unit + "&night=2096-05-07"
	r := f.do(method, path, body, f.manager, f.headers, status)
	if status == 200 {
		decodeSchedulingResponse(f.t, r, &v)
	}
	return v
}

func TestInventoryBookingComSupply(t *testing.T) {
	f := bookingComTestSource(t, "ota-xml", false)
	a := f.binding.BookingCom[f.mapping]
	a.Connections = append(a.Connections, "RATES_AVAILABILITY")
	a.Plans = append(a.Plans, channel.RatePlan{ID: "flex", Currency: "DOP", Occupancy: "single"})
	f.binding.BookingCom[f.mapping] = a
	grant := nightlyGrant{Manual: []b.Operation{b.OpRates, b.OpUpdateMinimumStay}, API: []b.Operation{b.OpOperationStatus, b.OpUpdateRates}}
	f.binding.Nightly = map[string]nightlyGrant{f.mapping: grant}
	f.binding.Approval.Scopes = append(f.binding.Approval.Scopes, b.OpUpdateRates)
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
	original := calendarClient
	t.Cleanup(func() { calendarClient = original })
	writes, checks := 0, 0
	var receipt channel.HostReceipt
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" {
			writes++
			var w channel.HostWrite
			if json.NewDecoder(r.Body).Decode(&w) != nil || w.BookingPlan == nil || *w.BookingPlan != a.Plans[0] || w.Amount != 12525 || w.Arrival != "2096-05-07" || w.Departure != "2096-05-08" || w.Operation != b.OpUpdateRates || w.Room != "room" || w.Property != "listing" || w.Quantity != nil || w.ID != r.Header.Get("Idempotency-Key") {
				t.Errorf("unexpected write %#v", w)
			}
			f.expect("SELECT count(*) FROM booking_host_actions WHERE id=$1 AND started_at IS NOT NULL AND checked_at IS NULL", 1, w.ID)
			receipt = channel.HostReceipt{ID: w.ID, Operation: w.Operation, Hash: hex.EncodeToString(w.Hash()), State: "confirmed", Receipt: "verified-api"}
			return nil, errors.New("lost response")
		}
		checks++
		if r.Method != "GET" || r.URL.Query().Get("operation") != "operation.status" {
			t.Error("wrong lookup")
		}
		out := receipt
		if checks == 1 {
			out.Hash = "different"
		}
		data, _ := json.Marshal(out)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	fields := f.nightly(inventoryChange{}, 200).Channels[0].Supply.Fields
	if len(fields) != 11 || !fields[1].API || fields[2].Manual || fields[2].API {
		t.Fatal(fields)
	}
	rate := inventoryChange{ID: reservationID(811), Plan: fields[1].Plan, Field: "rate", Action: "observe", Listing: "listing", Room: "room", Evidence: "checked", Value: "USD 10000"}
	f.nightly(rate, 200)
	rate.Latest, rate.ID, rate.Action = rate.ID, reservationID(812), "dispatch"
	fee := rate
	fee.Field, fee.Latest = "fee", ""
	f.nightly(fee, 409)
	bad := rate
	bad.Plan.Model = "per-day"
	f.nightly(bad, 409)
	rate.Value = "DOP 12525"
	f.nightly(rate, 400)
	rate.Value = "USD 12525"
	f.nightly(rate, 200)
	f.nightly(rate, 409)
	other := inventoryChange{ID: reservationID(813), Action: "manual", Plan: fields[6].Plan, Field: "minimum", Value: "3"}
	f.nightly(other, 200)
	rate.Action = "check"
	if !f.nightly(rate, 200).Channels[0].Supply.Fields[1].Pending {
		t.Fatal("wrong hash was accepted")
	}
	fields = f.nightly(rate, 200).Channels[0].Supply.Fields
	if writes != 1 || checks != 2 || fields[1].Confirmed != "USD 12525" || fields[1].Observed != "USD 10000" || fields[2].Latest != "" || fields[6].Latest != "" || !fields[8].Pending {
		t.Fatal(writes, checks, fields)
	}
	f.expect("SELECT count(*) FROM booking_host_actions WHERE night_field='fee'", 0)
}

func TestInventoryProductionGrants(t *testing.T) {
	for _, provider := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(provider), func(t *testing.T) {
			f := newHostForChannel(t, villaID, "Villa Jacaranda", provider)
			if provider == b.BookingCom {
				f.binding.BookingCom = map[string]channel.BookingRoomAccess{f.mapping: testBookingRoom("room", "b-xml")}
			}
			f.binding.Nightly = map[string]nightlyGrant{f.mapping: {Currency: "USD", Manual: []b.Operation{b.OpRates, b.OpUpdateRates}}}
			f.bind()
			fields := f.nightly(inventoryChange{}, 200).Channels[0].Supply.Fields
			if len(fields) != 6 || !fields[1].Manual || fields[1].API {
				t.Fatal(fields)
			}
			in := inventoryChange{Action: "manual", ID: reservationID(820), Plan: fields[1].Plan, Field: "rate", Value: "USD 3200"}
			f.do("POST", "/api/v1/properties/"+casaID+"/inventory?unitId="+f.account.Listings[0].UnitID+"&night=2096-05-07", in, f.manager, f.headers, 404)
			f.nightly(in, 200)
			f.nightly(in, 409)
			in.Action, in.Listing, in.Room, in.Evidence = "readback", "listing", "wrong", "sample"
			f.nightly(in, 409)
			in.Room = "room"
			good := f.binding
			f.binding.Nightly = nil
			f.binding.Agoda = nil
			f.binding.Expedia = nil
			f.binding.Vrbo = nil
			f.bind()
			f.nightly(in, 409)
			f.binding = good
			f.bind()
			f.change(bookingChange{Action: "disconnect"}, 200)
			f.nightly(in, 409)
			f.change(bookingChange{Action: "authorize", Method: b.Calendar}, 200)
			f.do("POST", f.base+"/calendars", map[string]string{"action": "enable", "mapping": f.mapping}, f.manager, f.headers, 200)
			fields = f.nightly(in, 200).Channels[0].Supply.Fields
			if fields[1].Confirmed != "USD 3200" || fields[1].Observed != "USD 3200" || fields[1].Pending {
				t.Fatal(fields)
			}
			f.nightly(in, 409)
			f.expect("SELECT count(*) FROM booking_host_actions WHERE outcome='verified'", 1)
		})
	}
}

func TestInventoryProductionClosures(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	rate := inventoryChange{Action: "manual", ID: reservationID(841), Plan: nightlyPlan{ID: "standard", Currency: "USD"}, Field: "rate", Value: "USD 4200"}
	f.nightly(rate, 409)
	f.binding.Nightly = map[string]nightlyGrant{f.mapping: {Manual: []b.Operation{b.OpBlock, b.OpRelease}}}
	f.bind()
	night := f.nightly(inventoryChange{Action: "edit", Settings: inventorySettings{Maintenance: new(true)}}, 200)
	block := inventoryChange{Action: "manual", ID: reservationID(842), Field: "remaining", Value: "0", Revision: night.Revision}
	f.nightly(block, 200)
	block.Action, block.Listing, block.Room, block.Evidence = "readback", "listing", "room", "closed"
	f.nightly(block, 200)
	f.check(runCalendars(t.Context(), f.db, time.Now().Add(time.Minute), func(context.Context, string) ([]byte, error) {
		return []byte(calendarHeader + calendarEntry("reve-inventory-"+block.ID, 1, 7, 8, "") + calendarEnd), nil
	}))
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE arrival='2096-05-07'", 0)

	f.nightly(inventoryChange{Action: "edit", Revision: 1, Settings: inventorySettings{Maintenance: new(false)}}, 200)
	f.check(runBookingReconciliation(t.Context(), f.db, time.Now(), f.admin, f.account.ID))
	open := inventoryChange{Action: "manual", ID: reservationID(843), Field: "remaining", Value: "1", Latest: block.ID, Revision: 2}
	f.nightly(open, 200)
	f.check(runCalendars(t.Context(), f.db, time.Now().Add(2*calendarInterval), func(context.Context, string) ([]byte, error) {
		return []byte(calendarHeader + calendarEntry("reve-inventory-"+reservationID(845), 1, 7, 8, "") + calendarEnd), nil
	}))
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE arrival='2096-05-07' AND state='blocked'", 1)
	_, err := f.db.Exec(t.Context(), "UPDATE booking_inventory_observations SET verification_id=NULL WHERE mapping_id=$1", f.mapping)
	f.check(err)
	open.Action, open.Listing, open.Room, open.Evidence = "readback", "listing", "room", "did not reopen"
	open.Value = "0"
	night = f.nightly(open, 200)
	if night.Remaining != 0 || night.Channels[0].Fields[0].Verification != "" {
		t.Fatal(night)
	}
	f.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='0' AND verification_id IS NULL", 1)
}

func TestReservationProviderExpedia(t *testing.T) {
	for _, test := range []struct {
		property, name string
		replay         bool
	}{{casaID, "Casa Maré", false}, {villaID, "Villa Jacaranda", true}} {
		t.Run(test.name, func(t *testing.T) {
			f := newHostForChannel(t, test.property, test.name, b.Expedia)
			jobs := &operationsFixture{syncFixture: f.syncFixture, property: f.property, id: f.account.ID}
			jobs.configure("automatic", "inspector@example.test")
			post := roomAPI(f)
			deliver := func(e bookingObservation) {
				post(202, e)
				jobs.sweep("2096-04-02T12:00:00Z")
				if test.replay {
					post(202, e)
					jobs.sweep("2096-04-02T12:00:00Z")
				}
			}
			e := expediaEvent(1, "room", "A")
			deliver(e)
			f.expect("SELECT count(*) FROM reservation_jobs", 6)
			move := hostCommand{ID: reservationID(900), Feature: 20, Action: "prepare", Fields: map[string]string{"reference": "ABC/A", "arrival": e.Arrival, "departure": "2096-05-06", "amount": "250.00", "currency": "USD", "deadline": "2096-04-30T00:00:00Z"}}
			f.host(move, 200)
			move.Action, move.Currency, move.Quote = "start", "DOP", "250"
			f.host(move, 409)
			move.Currency = "USD"
			f.host(move, 200)
			move.Action, move.Listing, move.Allocation, move.Receipt = "verified", "listing", "room", "check"
			f.host(move, 409)
			e = expediaEvent(2, "room", "A")
			e.Expedia.Change, e.Departure = "amended", "2096-05-06"
			deliver(e)
			f.host(move, 200)
			f.expect("SELECT count(*) FROM reservation_jobs", 8)
			cancel := hostCommand{ID: reservationID(901), Feature: 21, Action: "prepare", Fields: map[string]string{"reference": "ABC/A", "reason": "Requested by guest"}}
			f.host(cancel, 200)
			cancel.Action = "start"
			f.host(cancel, 200)
			e = expediaEvent(3, "room", "A")
			e.Expedia.Change, e.Departure, e.State = "cancelled", "2096-05-06", "cancelled"
			deliver(e)
			cancel.Action, cancel.Listing, cancel.Allocation, cancel.Receipt = "verified", "listing", "room", "cancelled"
			f.host(cancel, 200)
			f.expect("SELECT count(*) FROM booking_reservation_events", 3)
			f.expect("SELECT count(*) FROM reservation_jobs JOIN jobs j ON j.id=job_id WHERE withdrawn_at IS NOT NULL", 8)
			f.expect("SELECT count(*) FROM booking_host_actions WHERE outcome='verified'", 2)
		})
	}
}

func TestReservationProviderLifecycle(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	in := hostCommand{ID: reservationID(933), Feature: 18, Action: "prepare", Fields: map[string]string{
		"decision": "create", "request": "create-stay", "arrival": "2096-05-01", "departure": "2096-05-04", "amount": "315", "currency": "USD", "deadline": "2096-04-30T00:00:00Z"}}
	f.host(in, 200)
	in.Action, in.Quote, in.Currency = "start", "315", "USD"
	f.host(in, 200)
	in.Action, in.Listing, in.Receipt, in.Reference = "verified", "listing", "checked", "ABC"
	f.host(in, 409)
	f.send("confirmed", hostBooking)
	f.host(in, 200)
	for i, state := range []string{"active", "completed"} {
		visit := hostCommand{ID: reservationID(934 + i), Feature: 19, Action: "prepare", Fields: map[string]string{"reference": "ABC", "status": state}}
		f.host(visit, 200)
		visit.Action = "start"
		f.host(visit, 200)
		visit.Action, visit.Listing, visit.Receipt, visit.Reference = "verified", "listing", "status-"+state, "wrong"
		f.host(visit, 409)
		visit.Reference = "ABC"
		f.host(visit, 200)
		f.host(visit, 200)
		f.expect("SELECT count(*) FROM booking_reservation_events WHERE state=$1", 1, state)
	}
	f.expect("SELECT count(*) FROM booking_reservation_events", 3)
}

func TestInventoryProductionSharedPlan(t *testing.T) {
	f := newHostForChannel(t, villaID, "Villa Jacaranda", b.Expedia)
	second := expediaSecond(f, villaID)
	f.bind()
	original := f.mapping
	request := hostCommand{ID: reservationID(958), Feature: 18, Action: "prepare", Quote: "200", Currency: "USD", Fields: map[string]string{
		"decision": "accept", "request": "test", "arrival": "2096-05-07", "departure": "2096-05-09", "amount": "200", "currency": "USD", "deadline": "2096-04-30T00:00:00Z"}}
	f.host(request, 200)
	request.Action = "start"
	f.mapping = second
	night := f.nightly(inventoryChange{}, 200)
	plan := night.Channels[0].Supply.Fields[1].Plan
	rate := inventoryChange{ID: reservationID(959), Field: "rate", Action: "manual", Plan: plan, Value: "USD 33300"}
	f.nightly(rate, 200)
	a := f.binding.Expedia[second]
	disabled := a
	disabled.Plans = nil
	f.binding.Expedia[second] = disabled
	f.bind()
	if !f.nightly(inventoryChange{}, 200).Channels[0].Supply.Restore {
		t.Fatal("lost pending action")
	}
	f.binding.Expedia[second] = a
	f.bind()
	f.mapping = original
	f.host(request, 409)
	guide := hostCommand{ID: reservationID(960), Action: "prepare", Feature: 15, Fields: map[string]string{
		"arrival": "2096-05-06", "departure": "2096-05-08", "amount": "104", "currency": "USD", "pricingModel": "occupancy", "occupancy": "single", "roomType": "suite", "ratePlan": "standard"}}
	f.host(guide, 200)
	guide.Action = "start"
	f.host(guide, 409)
	f.mapping = second
	rate.Action, rate.Listing, rate.Room, rate.Evidence = "readback", "listing", "second", "confirmed-rate"
	f.nightly(rate, 200)
	f.mapping = original
	f.host(request, 409)
	f.host(guide, 200)
	f.mapping = second
	rate.Action, rate.ID, rate.Latest = "manual", reservationID(961), rate.ID
	f.nightly(rate, 409)
}

func TestInventoryBookingComGuideMissingPlan(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa Maré", b.BookingCom)
	f.binding.Nightly = map[string]nightlyGrant{f.mapping: {Manual: []b.Operation{b.OpRates, b.OpUpdateRates, b.OpRestrictions, b.OpUpdateRestrictions, b.OpMinimumStay, b.OpUpdateMinimumStay, b.OpBlock}}}
	f.bind()
	block := hostCommand{Action: "prepare", ID: reservationID(971), Feature: 14, Fields: map[string]string{"arrival": "2096-05-01", "departure": "2096-05-03", "inventory": "block", "quantity": "0"}}
	f.host(block, 200)
	block.Action = "start"
	f.host(block, 409)
	room := testBookingRoom("room", "b-xml")
	room.Plans = nil
	f.binding.BookingCom = map[string]channel.BookingRoomAccess{f.mapping: room}
	f.bind()
	for _, cmd := range []hostCommand{
		{Action: "prepare", ID: reservationID(972), Feature: 15, Fields: map[string]string{"arrival": "2096-05-01", "departure": "2096-05-03", "amount": "185", "currency": "USD", "ratePlan": "standard", "occupancy": "single"}},
		{Action: "prepare", ID: reservationID(973), Feature: 17, Fields: map[string]string{"arrival": "2096-05-01", "departure": "2096-05-03", "minimum": "2", "checkin": "closed", "checkout": "allowed", "ratePlan": "standard", "occupancy": "single"}},
	} {
		f.host(cmd, 200)
		cmd.Action = "start"
		f.host(cmd, 409)
	}
	f.expect("SELECT count(*) FROM booking_host_actions WHERE started_at IS NOT NULL", 0)
}
