package main

import (
	"context"
	"encoding/hex"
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

func testExpediaAccess(mapping string) map[string]channel.ExpediaAccess {
	p, _ := channel.Lookup(b.Expedia)
	var manual []b.Operation
	for _, f := range p.Guide.Features() {
		manual = append(manual, f.Operations...)
	}
	return map[string]channel.ExpediaAccess{mapping: {
		Property: "listing", Allocation: "room", Type: "suite", Calendar: true,
		Plans:  []channel.ExpediaPlan{{ID: "standard", Currency: "USD", Model: "occupancy", Occupancy: "single"}},
		Manual: manual, Email: []b.Operation{b.OpReservations, b.OpMessages, b.OpInquiries, b.OpConversations},
		API:     []b.Operation{b.OpReservations, b.OpChanges, b.OpNotifications},
		Changes: []string{"confirmed", "amended", "cancelled"},
	}}
}

const expediaMail = "Notification: confirmation\nItinerary number: ABC\nRevision: 1\nArrival: 2096-05-01\nDeparture: 2096-05-04\n"

func TestExpediaHostActions(t *testing.T) { testHostActions(t, b.Expedia) }
func TestExpediaPayout(t *testing.T)      { testChannelPayout(t, b.Expedia) }

func roomAPI(f *hostFixture, extra ...b.Operation) func(int, ...bookingObservation) {
	f.binding.APIURL, f.binding.APIToken = "https://example.test/adapter", "fixture"
	f.binding.Approval = testAPIApproval(f.mapping)
	f.binding.Approval.Scopes = append(f.binding.Approval.Scopes, extra...)
	for id, a := range f.binding.Agoda {
		if id != f.mapping {
			f.binding.Approval.Mappings = append(f.binding.Approval.Mappings, id)
		}
		a.API = append(a.API, extra...)
		f.binding.Agoda[id] = a
	}
	for id, a := range f.binding.Expedia {
		if id != f.mapping {
			f.binding.Approval.Mappings = append(f.binding.Approval.Mappings, id)
		}
		a.API = append(a.API, extra...)
		f.binding.Expedia[id] = a
	}
	f.binding.Approval.Free = false
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 409)
	f.binding.Approval.Free = true
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
	var hook struct{ WebhookID, Bearer string }
	decodeSchedulingResponse(f.t, f.do("POST", f.base+"/sync", map[string]string{"action": "rotate", "kind": "reservation.read", "method": "api"}, f.manager, f.headers, 200), &hook)
	return func(status int, events ...bookingObservation) {
		f.t.Helper()
		f.do("POST", "/api/v1/booking/webhooks/"+hook.WebhookID, recoveryPage{events}, hook.Bearer, nil, status)
	}
}

func expediaEvent(pos int64, room, ref string) bookingObservation {
	e := sampleObservation(pos)
	e.Arrival, e.Departure = "2096-05-01", "2096-05-04"
	e.ExternalUnitID = room
	e.Reference = channel.BookingReference("ABC", ref)
	e.RecordID = e.Reference
	e.Expedia = &channel.ExpediaStay{Reservation: "ABC", Stay: ref, Type: "suite", Plan: testExpediaAccess("a")["a"].Plans[0], Change: "confirmed"}
	return e
}

func expediaSecond(f *hostFixture, property string) string {
	f.change(bookingChange{Action: "identify", Method: b.Calendar, PropertyID: property, ListingID: "listing", ExternalUnitID: "second", Title: "Suite", UnitName: "Suite"}, 200)
	for _, l := range f.account.Listings {
		if l.ExternalUnitID != "second" {
			continue
		}
		f.change(bookingChange{Action: "confirm", PropertyID: property, Key: l.Key, NewUnit: "Suite"}, 200)
		var next string
		f.check(f.db.QueryRow(f.t.Context(), "SELECT id FROM booking_mappings WHERE listing_key=$1", l.Key).Scan(&next))
		a := testExpediaAccess(next)[next]
		a.Allocation = "second"
		f.binding.Expedia[next] = a
		return next
	}
	f.t.Fatal("missing allocation")
	return ""
}

func TestExpediaRoomScopes(t *testing.T) {
	f := newHostForChannel(t, villaID, "Villa Jacaranda", b.Expedia)
	second := expediaSecond(f, villaID)
	post := roomAPI(f)
	a, c := expediaEvent(1, "room", "A"), expediaEvent(2, "second", "B")
	first, other := f.binding.Expedia[f.mapping], f.binding.Expedia[second]
	denied := other
	denied.API = other.API[:2]
	f.binding.Expedia[second] = denied
	f.bind()
	post(401, a, c)
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	f.binding.Expedia[second] = other
	f.bind()
	for _, field := range []string{"currency", "plan", "model", "type", "allocation"} {
		bad := expediaEvent(1, "room", "A")
		switch field {
		case "currency":
			bad.Expedia.Plan.Currency = "DOP"
		case "plan":
			bad.Expedia.Plan.ID = "other"
		case "model":
			bad.Expedia.Plan.Model, bad.Expedia.Plan.Occupancy = "per-day", "room"
		case "type":
			bad.Expedia.Type = "other"
		case "allocation":
			bad.ExternalUnitID = "unknown"
		}
		post(401, bad)
	}
	post(202, a, c)
	post(202, a, c)
	amend := expediaEvent(3, "room", "A")
	amend.Departure = "2096-05-06"
	denied = first
	denied.Changes = []string{"confirmed"}
	f.binding.Expedia[f.mapping] = denied
	f.bind()
	post(401, amend)
	amend.Expedia.Change = "amended"
	post(401, amend)
	f.binding.Expedia[f.mapping] = first
	f.bind()
	post(202, amend)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/A' AND departure='2096-05-06'", 1)
	cancel := expediaEvent(4, "room", "A")
	cancel.Departure, cancel.State, cancel.Expedia.Change = amend.Departure, "cancelled", "cancelled"
	denied = first
	denied.Changes = first.Changes[:2]
	f.binding.Expedia[f.mapping] = denied
	f.bind()
	post(401, cancel)
	f.binding.Expedia[f.mapping] = first
	f.bind()
	post(202, cancel)
	amend.Position, amend.EventID = 5, "late"
	post(202, amend)
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='stale'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/A' AND state='cancelled'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/B' AND state='confirmed' AND departure='2096-05-04'", 1)
	f.expect("SELECT count(*) FROM booking_reservation_events", 4)
	f.send("incorrect", expediaMail)
	f.expect("SELECT count(*) FROM booking_email_deliveries WHERE outcome='review'", 1)
}

func TestExpediaCrossProperty(t *testing.T) {
	f := newHostForChannel(t, villaID, "Villa Jacaranda", b.Expedia)
	expediaSecond(f, casaID)
	post := roomAPI(f)
	post(409, expediaEvent(1, "room", "A"), expediaEvent(2, "second", "B"))
	f.expect("SELECT count(*) FROM booking_sync_events", 0)
	f.do("GET", strings.Replace(f.path, villaID, casaID, 1), nil, f.manager, f.headers, 404)
}

func TestExpediaDispatch(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa Maré", b.Expedia)
	f.send("booking", expediaMail)
	f.send("guest", strings.Replace(hostMessage, "inquiry", "message", 1)+"Itinerary number: ABC\n")
	roomAPI(f, b.OpOperationStatus, b.OpUpdateRates, b.OpSendMessage)
	orig := calendarClient
	t.Cleanup(func() { calendarClient = orig })
	writes, checks := 0, 0
	var receipt channel.HostReceipt
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
		id := r.URL.Query().Get("operationId")
		if r.Header.Get("Authorization") != "Bearer fixture" || !validID(id) {
			return nil, errors.New("unapproved transport")
		}
		if r.Method == "POST" {
			writes++
			var w channel.HostWrite
			if json.NewDecoder(r.Body).Decode(&w) != nil || w.ID != id || r.Header.Get("Idempotency-Key") != id || w.Account != f.binding.Account.ExternalID || w.Property != "listing" || w.Allocation != "room" || w.Type != "suite" || string(w.Operation) != r.URL.Query().Get("operation") {
				return nil, errors.New("wrong target")
			}
			f.expect("SELECT count(*) FROM booking_host_actions WHERE id=$1 AND started_at IS NOT NULL AND checked_at IS NULL", 1, id)
			receipt = channel.HostReceipt{ID: id, Operation: w.Operation, Hash: hex.EncodeToString(w.Hash()), State: "confirmed", Receipt: "receipt-" + id}
			if w.Operation == b.OpSendMessage {
				if w.Thread != "guest-thread" || w.Reference != "ABC" || w.Text != "Welcome!" {
					t.Error("wrong recipient")
				}
				return nil, errors.New("receipt lost")
			}
			if w.Amount != 15050 || w.Plan == nil || w.Plan.ID != "standard" || w.Plan.Currency != "USD" {
				t.Error("wrong rate")
			}
		} else {
			checks++
			if r.URL.Query().Get("operation") != "operation.status" {
				t.Error("missing status query")
			}
		}
		out := receipt
		if checks == 1 {
			out.Hash = "another request"
		}
		body, _ := json.Marshal(out)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	rate := hostCommand{Action: "prepare", Feature: 15, ID: reservationID(720), Fields: map[string]string{
		"arrival": "2096-06-01", "departure": "2096-06-04", "roomType": "suite", "ratePlan": "standard", "currency": "USD", "pricingModel": "occupancy", "occupancy": "single", "amount": "150.50"}}
	f.host(rate, 200)
	rate.Action = "dispatch"
	v := f.host(rate, 200)
	if v.History[0].Outcome != "verified" || v.History[0].Receipt != receipt.Receipt {
		t.Fatal(v.History)
	}
	f.host(rate, 409)
	rate.Action, rate.ID = "prepare", reservationID(721)
	f.host(rate, 200)
	full := f.binding.Expedia[f.mapping]
	a := full
	a.API = []b.Operation{b.OpReservations, b.OpChanges, b.OpNotifications, b.OpOperationStatus, b.OpSendMessage}
	f.binding.Expedia[f.mapping] = a
	f.bind()
	rate.Action = "dispatch"
	f.host(rate, 409)
	msg := hostCommand{Action: "prepare", Feature: 25, ID: reservationID(722), Fields: map[string]string{"thread": "guest-thread", "draft": "Welcome!"}}
	f.host(msg, 200)
	msg.Action = "dispatch"
	hidden := a
	hidden.Email = a.Email[:3]
	f.binding.Expedia[f.mapping] = hidden
	f.bind()
	if v := f.host(hostCommand{}, 200); len(v.Threads) != 0 {
		t.Fatal("conversation read remained after revocation")
	}
	f.host(msg, 409)
	f.binding.Expedia[f.mapping] = a
	f.bind()
	v = f.host(msg, 200)
	if !v.History[0].Bridge || v.History[0].Checked != nil {
		t.Fatal(v.History)
	}
	f.host(msg, 409)
	msg.Action = "check"
	a.API = a.API[:3]
	f.binding.Expedia[f.mapping] = a
	f.bind()
	f.host(msg, 409)
	a.API = append(a.API, b.OpOperationStatus)
	f.binding.Expedia[f.mapping] = a
	f.bind()
	f.host(msg, 200)
	f.expect("SELECT count(*) FROM booking_host_actions WHERE feature=25 AND checked_at IS NULL", 1)
	f.host(msg, 200)
	f.host(msg, 200)
	f.expect("SELECT count(*) FROM booking_host_actions WHERE feature=25 AND outcome='verified'", 1)
	if writes != 2 || checks != 2 {
		t.Fatal(writes, checks)
	}
}

func TestExpediaUnassigned(t *testing.T) {
	for _, method := range []b.ConnectionMethod{b.Email, b.OfficialAPI} {
		t.Run(string(method), func(t *testing.T) {
			f := newHostForChannel(t, villaID, "Villa", b.Expedia)
			expediaSecond(f, villaID)
			f.path += "&night=2096-05-01"
			post := roomAPI(f)
			if method == b.Email {
				raw := fixtureEmail("unresolved", "Template: expedia/v1\nAccount: Villa\nListing: listing\n"+expediaMail+"Room type ID: suite\nRoom stay ID: A\n", "")
				f.do("POST", "/api/v1/booking/email/"+f.account.ID, raw, f.mail.Bearer, relayEnvelope(f.account, f.mail.Address, "verified", raw), 202)
			} else {
				post(202, expediaEvent(1, "", "A"))
			}
			f.expect("SELECT count(*) FROM booking_sync_stays", 0)
			f.expect("SELECT count(*) FROM booking_expedia_holds WHERE resolved_at IS NULL", 2)
			v := f.host(hostCommand{}, 200)
			if len(v.Nights) != 14 || !v.Approval || v.Nights[0].Unassigned != 1 || v.Nights[0].Remaining != 0 || v.Nights[3].Remaining != 2 {
				t.Fatal(v.Nights)
			}
			if method == b.Email {
				f.change(bookingChange{Action: "discover", Method: b.Calendar}, 200)
				if len(f.account.Waiting) != 0 {
					t.Fatal(f.account.Waiting)
				}
				f.change(bookingChange{Action: "identify", Method: b.Email, ListingID: "listing", ExternalUnitID: "?", Title: "Suite", UnitName: "Suite", PropertyID: villaID}, 400)
				f.send("resolved", strings.Replace(expediaMail, "Revision: 1", "Revision: 2", 1)+"Room type ID: suite\nRoom stay ID: A\n")
			} else {
				post(202, expediaEvent(2, "room", "A"))
			}
			f.expect("SELECT count(*) FROM booking_expedia_holds WHERE resolved_at IS NULL", 0)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/A'", 1)
			v = f.host(hostCommand{}, 200)
			if !v.Approval || v.Nights[0].Unassigned != 0 || v.Nights[0].Bookings != 1 {
				t.Fatal(v.Nights)
			}
		})
	}
}

func TestExpediaSources(t *testing.T) { testRoomSources(t, b.Expedia) }
func testRoomSources(t *testing.T, provider b.Channel) {
	for i, order := range []string{"ACE", "EAC", "CEA", "AEC", "ECA", "CAE"} {
		t.Run(order, func(t *testing.T) {
			ctx := t.Context()
			pid, name := casaID, "Casa Maré"
			if i%2 == 1 {
				pid, name = villaID, "Villa Jacaranda"
			}
			f := newHostForChannel(t, pid, name, provider)
			jobs := &operationsFixture{syncFixture: f.syncFixture, property: f.property, id: f.account.ID}
			jobs.configure("automatic", "inspector@example.test")
			post := roomAPI(f)
			e := expediaEvent(1, "room", "A")
			mail := expediaMail + "Room stay ID: A\n"
			if provider == b.Agoda {
				e = agodaEvent(1)
				mail = agodaMail
			}
			now := time.Now().UTC().Add(time.Minute)
			calendar := func(entries string) {
				f.check(runCalendars(ctx, f.db, now, func(context.Context, string) ([]byte, error) {
					return []byte(calendarHeader + entries + calendarEnd), nil
				}))
				now = now.Add(calendarInterval)
			}
			for j, source := range order {
				switch source {
				case 'C':
					calendar(calendarEntry("room-a", 1, 1, 4, "X-REVE-RESERVATION-ID:"+e.Reference+"\r\n"))
					if j == 0 {
						f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 1)
					}
				case 'E':
					f.send("book", mail)
					if i%2 == 0 {
						f.send("book-copy", mail)
					}
				case 'A':
					post(202, e)
					if i%2 == 0 {
						post(202, e)
					}
				}
			}
			f.check(runProductionSources(ctx, f.db, now, func(_ context.Context, _ bookingSourceConfig, pos int64, at time.Time) (recoveryPage, time.Time, error) {
				if pos != 1 {
					t.Errorf("checkpoint %d", pos)
				}
				return recoveryPage{[]bookingObservation{e}}, at.Add(recoveryInterval), nil
			}))
			f.expect("SELECT count(*) FROM booking_current_sources", 3)
			f.expect("SELECT count(*) FROM booking_reservation_events", 1)
			f.expect("SELECT count(*) FROM booking_sync_stays", 1)
			for range 2 {
				jobs.sweep("2096-04-01T10:00:00Z")
			}
			f.expect("SELECT count(*) FROM reservation_jobs", 6)
			f.change(bookingChange{Action: "revoke", Method: b.OfficialAPI}, 200)
			post(401, e)
			f.send("other", strings.Replace(mail, "ABC", "XYZ", 1))
			calendar("")
			f.path += "&night=2096-05-01"
			v := f.host(hostCommand{}, 200)
			if len(v.Stays) != 2 || len(v.Methods[b.OpReservations]) != 1 || len(v.Methods[b.OpAvailability]) != 1 || !v.Nights[0].Oversold || v.Nights[0].Remaining != 0 {
				t.Fatal(v.Nights, v.Methods)
			}
			f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE resolved_at IS NULL AND arrival='2096-05-01'", 1)
		})
	}
}

func TestExpediaSyntheticCapacity(t *testing.T) {
	f := newInventoryFixture(t, villaID)
	ctx := t.Context()
	f.adapter(b.Expedia)
	var sibling string
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		next := bookingChange{ConnectionID: f.origin, PropertyID: villaID, Action: "import", Method: b.OfficialAPI, ListingID: "listing", ExternalUnitID: "second", Title: "Other", UnitName: "Suite", NewUnit: "Guest house"}
		if err := next.importListing(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT id FROM booking_listings WHERE connection_id=$1 AND external_unit_id='second'", f.origin).Scan(&next.Key); err != nil {
			return err
		}
		if err := next.confirm(ctx, tx, f.admin); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT unit_id FROM booking_mappings WHERE listing_key=$1", next.Key).Scan(&sibling)
	}))
	doc := providerDocument{PropertyID: villaID, UnitID: f.unit, ListingID: "listing", ExternalUnitID: "room", Position: 1, EventID: "book"}
	room := func(ref, id, departure string) string {
		return fmt.Sprintf(`{"roomStayId":"%s","allocationId":"%s","roomTypeId":"suite","ratePlanId":"standard","pricingModel":"occupancy","occupancy":"single","checkInDate":"2027-05-01","checkOutDate":"%s","currencyCode":"USD","totalMinor":24709}`, ref, id, departure)
	}
	send := func(pos, revision int, status, rooms string, code int) {
		t.Helper()
		doc.Position, doc.EventID = int64(pos), fmt.Sprint("event-", pos)
		doc.Payload = fmt.Sprintf(`{"partnerAccount":"Villa Jacaranda","propertyId":"listing","id":"ABC","revision":%d,"status":"%s","roomStays":[%s]}`, revision, status, rooms)
		f.sendDocument(f.origin, doc, code)
		if code == 200 {
			f.check(runSchedules(ctx, f.db, time.Now()))
		}
	}
	a := room("A", "room", "2027-05-05")
	send(1, 1, "BOOKED", a+","+room("B", "room", "2027-05-05"), 400)
	send(1, 1, "BOOKED", a+","+room("B", "second", "2027-05-05"), 200)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 2)
	a = room("A", "room", "2027-05-06")
	send(3, 2, "MODIFIED", a, 200)
	send(4, 3, "CANCELLED", a, 200)
	send(5, 2, "MODIFIED", a, 200)
	for _, id := range []string{f.origin, f.second} {
		f.check(runBookingReconciliation(ctx, f.db, time.Now(), f.admin, id))
	}
	if n := f.night(nil, 200); n.Remaining != 1 || n.Bookings != 0 {
		t.Fatal(n)
	}
	f.path = strings.Replace(f.path, f.unit, sibling, 1)
	if n := f.night(nil, 200); n.Remaining != 0 || n.Bookings != 1 {
		t.Fatal(n)
	}
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='stale'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC/B' AND state='confirmed' AND departure='2027-05-05'", 1)
}

func TestExpediaWebhookGap(t *testing.T) {
	f := newHostForChannel(t, villaID, "Villa", b.Expedia)
	next := expediaSecond(f, villaID)
	post := roomAPI(f)
	post(202, expediaEvent(2, "second", "B"))
	previous := f.binding.Expedia[next]
	pollOnly := previous
	pollOnly.API = previous.API[:2]
	f.binding.Expedia[next] = pollOnly
	f.bind()
	first := expediaEvent(1, "room", "A")
	post(401, first)
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	f.binding.Expedia[next] = previous
	f.bind()
	post(202, first)
	f.expect("SELECT count(*) FROM booking_sync_stays", 2)
	f.stage(f.account.ID, b.OfficialAPI, expediaEvent(4, "second", "B"))
	f.binding.Expedia[next] = pollOnly
	f.bind()
	post(202, expediaEvent(3, "room", "A"))
	f.expect("SELECT checkpoint FROM booking_streams WHERE method='api'", 4)
}

func TestExpediaRestrictionCurrency(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa", b.Expedia)
	a := f.binding.Expedia[f.mapping]
	plan := a.Plans[0]
	plan.Currency = "DOP"
	a.Plans = append(a.Plans, plan)
	f.binding.Expedia[f.mapping] = a
	f.bind()
	cmd := hostCommand{Action: "prepare", Feature: 17, ID: reservationID(838), Fields: map[string]string{
		"arrival": "2096-06-01", "departure": "2096-06-04", "minimum": "2", "checkin": "allowed", "checkout": "allowed",
		"roomType": a.Type, "ratePlan": plan.ID, "occupancy": plan.Occupancy, "pricingModel": plan.Model,
	}}
	f.host(cmd, 400)
	cmd.Fields["currency"] = plan.Currency
	f.host(cmd, 200)
	cmd.Action = "start"
	a.Plans = a.Plans[:1]
	f.binding.Expedia[f.mapping] = a
	f.bind()
	f.host(cmd, 409)
	a.Plans = append(a.Plans, plan)
	f.binding.Expedia[f.mapping] = a
	f.bind()
	f.host(cmd, 200)
}
