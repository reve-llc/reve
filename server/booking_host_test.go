package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

type hostFixture struct {
	*syncFixture
	account                                bookingConnection
	binding                                bookingSourceConfig
	manager, path, base, mapping, property string
	headers                                map[string]string
	mail                                   emailView
}

func newHostFixture(t *testing.T, property, name string) *hostFixture {
	return newHostForChannel(t, property, name, b.Airbnb)
}

func newHostForChannel(t *testing.T, property, name string, provider b.Channel) *hostFixture {
	f := &hostFixture{syncFixture: newSyncFixture(t), property: property}
	f.manager = workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
	f.headers = map[string]string{"X-Reve-Profile": f.admin}
	account := b.BookingAccount{Channel: provider, ExternalID: name}
	f.binding = bookingSourceConfig{AdminID: f.admin, Account: account, Calendar: true, EmailSender: mailSender, EmailDomain: mailDomain, EmailRelayKey: testRelayKey,
		EmailScopes: []b.Operation{b.OpInquiries, b.OpMessages, b.OpConversations}}
	if provider == b.Agoda {
		f.binding.EmailScopes = append(f.binding.EmailScopes, b.OpAttachment)
	}
	if provider == b.Vrbo {
		f.binding.EmailScopes = append(f.binding.EmailScopes, b.OpRequests)
	}
	f.bind()
	f.change(bookingChange{Action: "connect", Mode: "production", Account: account, Method: b.Calendar}, 200)
	f.change(bookingChange{Action: "authorize", Method: b.Email}, 200)
	f.change(bookingChange{Action: "identify", PropertyID: property, Method: b.Calendar, ListingID: "listing", ExternalUnitID: "room", Title: name, UnitName: "Home"}, 200)
	f.change(bookingChange{Action: "confirm", Key: f.account.Listings[0].Key, PropertyID: property, NewUnit: "Home"}, 200)
	l := f.account.Listings[0]
	f.base = "/api/v1/booking/accounts/" + f.account.ID
	f.path = f.base + "/host?propertyId=" + property + "&unitId=" + l.UnitID + "&listingKey=" + l.Key
	v := f.host(hostCommand{}, 200)
	f.mapping = v.Mapping
	if provider == b.Agoda {
		f.binding.Agoda = testAgodaAccess(f.mapping)
		f.bind()
	}
	if provider == b.Expedia {
		f.binding.Expedia = testExpediaAccess(f.mapping)
		f.bind()
	}
	if provider == b.Vrbo {
		f.binding.Vrbo = testVrboRental(name, f.mapping)
		f.bind()
	}
	if len(v.Methods) != 0 || len(v.Features) != 37 {
		t.Fatal("unconfigured sources reported active")
	}
	t.Setenv("REVE_CALENDAR_SOURCES", fmt.Sprintf(`{"%s":"https://example.test/private"}`, f.mapping))
	f.do("POST", f.base+"/calendars", map[string]string{"action": "enable", "mapping": f.mapping}, f.manager, f.headers, 200)
	decodeSchedulingResponse(t, f.do("POST", f.base+"/email", map[string]string{"action": "rotate", "sender": mailSender}, f.manager, f.headers, 200), &f.mail)
	return f
}

func (f *hostFixture) bind() {
	data, err := json.Marshal([]bookingSourceConfig{f.binding})
	f.check(err)
	f.t.Setenv("REVE_BOOKING_SOURCES", string(data))
}

func (f *hostFixture) preview(in bookingChange) bookingChange {
	f.t.Helper()
	in.ConnectionID, in.Revision = f.account.ID, f.account.Revision
	in.Action = "preview"
	var dir bookingDirectory
	decodeSchedulingResponse(f.t, f.do("POST", "/api/v1/booking/accounts", in, f.manager, f.headers, 200), &dir)
	in.Action, in.PreviewID = "confirm", dir.Preview.ID
	return in
}

func (f *hostFixture) change(in bookingChange, code int) {
	f.t.Helper()
	in.ConnectionID, in.Revision = f.account.ID, f.account.Revision
	w := f.do("POST", "/api/v1/booking/accounts", in, f.manager, f.headers, code)
	if code == 200 {
		var dir bookingDirectory
		decodeSchedulingResponse(f.t, w, &dir)
		f.account = dir.Connections[0]
	}
}

func (f *hostFixture) host(in hostCommand, code int) hostView {
	f.t.Helper()
	var v hostView
	method := "GET"
	var body any
	if in.Action != "" {
		method = "POST"
		in.Mapping = f.mapping
		body = in
	}
	w := f.do(method, f.path, body, f.manager, f.headers, code)
	if code == 200 {
		decodeSchedulingResponse(f.t, w, &v)
		if strings.Contains(w.Body.String(), testRelayKey) || strings.Contains(w.Body.String(), "https://example.test/private") {
			f.t.Fatal("credential exposed")
		}
	}
	return v
}

func (f *hostFixture) send(id, body string) {
	f.t.Helper()
	raw := fixtureEmail(id, fmt.Sprintf("Template: %s/v1\nAccount: %s\nListing: listing\nUnit: room\n%s", f.account.Account.Channel, f.account.Account.ExternalID, body), "")
	f.do("POST", "/api/v1/booking/email/"+f.account.ID, raw, f.mail.Bearer, relayEnvelope(f.account, f.mail.Address, "verified", raw), 202)
}

const hostMessage = "Notification: inquiry\nThread: guest-thread\nAuthor: Guest\nRecord: msg1\nRevision: 1\nSent-at: 2026-01-01T10:00:00Z\nReply-until: 2099-01-01T10:00:00Z\nText: Is the terrace open?\n"
const hostBooking = "Notification: confirmation\nConfirmation code: ABC\nRevision: 1\nCheck-in: 2096-05-01\nCheck-out: 2096-05-04\n"

func TestAirbnbHostSources(t *testing.T) {
	for _, test := range []struct {
		property, name string
		apiFirst       bool
	}{{casaID, "Casa Maré", true}, {villaID, "Villa Jacaranda", false}} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			f := newHostFixture(t, test.property, test.name)
			jobs := &operationsFixture{syncFixture: f.syncFixture, property: f.property, id: f.account.ID}
			jobs.configure("automatic", "inspector@example.test")
			other := casaID
			if other == test.property {
				other = villaID
			}
			f.do("GET", strings.Replace(f.path, test.property, other, 1), nil, f.manager, f.headers, 404)
			owner := workspaceTestSignIn(t, f.do, f.password)("ines@example.test")
			f.do("GET", f.path, nil, owner, nil, 404)
			f.send("inquiry", hostMessage)
			f.send("inquiry-copy", hostMessage)
			f.expect("SELECT count(*) FROM guest_threads", 1)
			f.expect("SELECT count(*) FROM booking_sync_stays", 0)
			f.binding.APIURL, f.binding.APIToken = "https://example.test/poll", "test"
			f.binding.Approval = testAPIApproval(f.mapping)
			f.binding.Approval.Free = false
			f.bind()
			f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 409)
			var hook struct{ WebhookID, Bearer string }
			enable := func() {
				f.binding.Approval.Free = true
				f.bind()
				f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
				decodeSchedulingResponse(t, f.do("POST", f.base+"/sync", map[string]string{"action": "rotate", "kind": "reservation.read", "method": "api"}, f.manager, f.headers, 200), &hook)
			}
			e := sampleObservation(1)
			e.Arrival, e.Departure = "2096-05-01", "2096-05-04"
			deliver := func(e bookingObservation, code int) {
				t.Helper()
				f.do("POST", "/api/v1/booking/webhooks/"+hook.WebhookID, recoveryPage{[]bookingObservation{e}}, hook.Bearer, nil, code)
			}
			if test.apiFirst {
				enable()
				deliver(e, 202)
			}
			now := time.Now().UTC().Add(time.Minute)
			calendar := func(data string) {
				t.Helper()
				f.check(runCalendars(ctx, f.db, now, func(context.Context, string) ([]byte, error) { return []byte(calendarHeader + data + calendarEnd), nil }))
				now = now.Add(calendarInterval)
			}
			entry := calendarEntry("anonymous", 1, 1, 4, "SUMMARY:Guest\r\n")
			calendar(entry)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 1)
			if !test.apiFirst {
				f.expect("SELECT count(*) FROM booking_reservation_events", 0)
			}
			f.send("booking", hostBooking)
			f.send("copy", hostBooking)
			if !test.apiFirst {
				enable()
			}
			bad := e
			bad.ExternalUnitID = "wrong"
			bad.RecordID = "unauthorized"
			deliver(bad, 401)
			deliver(e, 202)
			deliver(e, 202)
			f.check(runProductionSources(ctx, f.db, now, func(_ context.Context, _ bookingSourceConfig, pos int64, at time.Time) (recoveryPage, time.Time, error) {
				if pos != 1 {
					return recoveryPage{}, at, fmt.Errorf("wrong checkpoint")
				}
				return recoveryPage{[]bookingObservation{e}}, at.Add(recoveryInterval), nil
			}))
			f.expect("SELECT duplicate_deliveries FROM booking_streams WHERE method='api'", map[bool]int{true: 3, false: 2}[test.apiFirst])
			v := f.host(hostCommand{}, 200)
			if len(v.Threads) != 1 || v.Threads[0].State != "" || v.Threads[0].Reference != "" || len(v.Methods[b.OpReservations]) != 2 {
				t.Fatal(v.Threads, v.Methods)
			}
			link := hostCommand{Action: "link", Listing: "listing", Receipt: "host-check", UID: "Guest", Reference: "ABC"}
			f.host(link, 409)
			f.expect("SELECT count(*) FROM booking_sync_stays", 2)
			link.UID = "anonymous"
			f.host(link, 200)
			f.expect("SELECT count(*) FROM booking_host_links", 1)
			f.expect("SELECT count(DISTINCT stay_id) FROM booking_source_links", 1)
			f.expect("SELECT count(*) FROM booking_sync_stays", 1)
			f.expect("SELECT count(*) FROM booking_reservation_events", 1)
			for range 2 {
				jobs.sweep("2096-04-01T10:00:00Z")
			}
			f.expect("SELECT count(*) FROM reservation_jobs", 6)
			follow := strings.NewReplacer("inquiry", "message", "msg1", "msg2", "Is the terrace open?", "Thanks!").Replace(hostMessage) + "Confirmation code: ABC\n"
			f.send("follow", follow)
			e.Position, e.Revision, e.EventID, e.State = 2, 2, "second", "completed"
			deliver(e, 202)
			v = f.host(hostCommand{}, 200)
			if len(v.Threads) != 1 || len(v.Threads[0].Messages) != 2 || v.Threads[0].State != "completed" {
				t.Fatal(v.Threads)
			}
			f.change(bookingChange{Action: "revoke", Method: b.OfficialAPI}, 200)
			deliver(e, 401)
			f.send("free", strings.Replace(hostBooking, "ABC", "XYZ", 1))
			calendar("")
			v = f.host(hostCommand{}, 200)
			if !slices.Equal(v.Methods[b.OpReservations], []b.ConnectionMethod{b.Email}) || len(v.Stays) != 2 {
				t.Fatal(v.Methods, v.Stays)
			}
			f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE resolved_at IS NULL AND arrival='2096-05-01'", 1)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC' AND state='completed'", 1)
			f.expect("SELECT count(*) FROM booking_browsers", 0)
		})
	}
}

func TestAirbnbHostActions(t *testing.T) {
	testHostActions(t, b.Airbnb)
}

func TestBookingComHostActions(t *testing.T) {
	testHostActions(t, b.BookingCom)
}

func testHostActions(t *testing.T, provider b.Channel) {
	f := newHostForChannel(t, villaID, "Villa Jacaranda", provider)
	dashboard := "https://www.airbnb.com/"
	if provider == b.Agoda {
		dashboard = "https://ycs.agoda.com/"
		f.send("reservation", agodaMail)
	} else if provider == b.Expedia {
		dashboard = "https://www.expediapartnercentral.com/"
		f.send("reservation", expediaMail)
	} else if provider == b.BookingCom {
		dashboard = "https://admin.booking.com/"
		f.send("reservation", bookingComMail)
		f.binding.BookingCom = map[string]channel.BookingRoomAccess{f.mapping: testBookingRoom("room", "ota-xml")}
		f.bind()
	} else if provider == b.Vrbo {
		dashboard = "https://www.vrbo.com/"
		f.send("reservation", vrboBooking)
		f.send("past", vrboPast(f.binding.Vrbo[f.mapping]))
	} else {
		f.send("reservation", hostBooking)
	}
	if provider == b.BookingCom || provider == b.Airbnb {
		f.binding.GuestService = map[string][]b.Operation{f.mapping: {b.OpClaims, b.OpReviews}}
		f.binding.Nightly = map[string]nightlyGrant{f.mapping: {Currency: "USD", Manual: []b.Operation{b.OpBlock, b.OpRates, b.OpUpdateRates, b.OpFees, b.OpUpdateFees, b.OpRestrictions, b.OpUpdateRestrictions, b.OpMinimumStay, b.OpUpdateMinimumStay}}}
		f.bind()
	}
	f.send("question", hostMessage)
	values := map[string]string{"status": "active", "reference": "ABC", "thread": "guest-thread", "amount": "20.50", "currency": "USD", "sales": "pause",
		"arrival": "2096-06-01", "departure": "2096-06-04", "deadline": "2096-05-10T10:00:00Z", "before": "old", "after": "new",
		"minimum": "3", "inventory": "block", "quantity": "0", "ratePlan": "standard", "occupancy": "single", "pricingModel": "occupancy", "roomType": "suite", "decision": "decline", "type": "PDF", "checkin": "allowed", "checkout": "closed"}
	v := f.host(hostCommand{}, 200)
	for i, feature := range v.Features {
		t.Run(feature.Name, func(t *testing.T) {
			prefix := dashboard
			if provider == b.Agoda && feature.Number == 22 {
				prefix = "https://www.agoda.com/"
			}
			if provider == b.Expedia && feature.Number == 22 {
				prefix = "https://www.expedia.com/"
			}
			if provider == b.BookingCom && feature.Number == 22 {
				prefix = "https://www.booking.com/"
			}
			if provider == b.Vrbo && feature.Number == 32 {
				prefix = "https://help.vrbo.com/"
			}
			if feature.Number != i+1 || feature.Instruction == "" || !strings.HasPrefix(feature.Destination, prefix) {
				t.Fatal(feature)
			}
			for _, op := range feature.Operations {
				active := len(v.Methods[op]) > 0
				want := slices.Contains([]b.Operation{b.OpReservations, b.OpAvailability, b.OpInquiries, b.OpMessages, b.OpConversations, b.OpSync}, op)
				if provider == b.Vrbo && op == b.OpRequests || provider == b.Agoda && op == b.OpAttachment {
					want = true
				}
				if active != want {
					t.Fatalf("%s active=%v", op, active)
				}
				t.Logf("%s methods=%v · %s", op, v.Methods[op], feature.Instruction)
			}
			cmd := hostCommand{ID: reservationID(500 + i), Action: "prepare", Feature: feature.Number, Fields: map[string]string{}}
			f.host(cmd, 400)
			if len(feature.Fields) == 0 {
				return
			}
			for _, key := range feature.Fields {
				value := values[key]
				if value == "" {
					value = "yes"
				}
				cmd.Fields[key] = value
			}
			if provider == b.Vrbo && feature.Number == 32 {
				cmd.Fields["reference"] = "PAST"
				cmd.Fields["deadline"] = f.binding.Vrbo[f.mapping].Damage["PAST"].Deadline
			}
			if provider == b.Agoda && feature.Number == 26 {
				cmd.Fields["draft"] = "Accompanying text"
			}
			if feature.Number == 27 {
				cmd.Fields["draft"] = "Other reply"
			}
			if feature.Number == 20 {
				cmd.Fields["arrival"], cmd.Fields["departure"] = "2096-07-01", "2096-07-04"
			}
			f.host(cmd, 200)
			f.host(cmd, 200)
			cmd.Action = "start"
			cmd.Quote, cmd.Currency = "20.50", "USD"
			if feature.Number >= 29 && feature.Number <= 33 {
				f.host(cmd, 409)
				cmd.Action = "discarded"
				f.host(cmd, 200)
				return
			}
			if provider == b.Agoda {
				full := f.binding.Agoda[f.mapping]
				denied := full
				denied.Manual = nil
				f.binding.Agoda[f.mapping] = denied
				f.bind()
				f.host(cmd, 409)
				f.binding.Agoda[f.mapping] = full
				f.bind()
				cmd.Allocation = "room"
			}
			if provider == b.Expedia {
				access := f.binding.Expedia[f.mapping]
				denied := access
				denied.Manual = nil
				f.binding.Expedia[f.mapping] = denied
				f.bind()
				f.host(cmd, 409)
				f.binding.Expedia[f.mapping] = access
				f.bind()
				cmd.Allocation = "room"
			}
			if provider == b.Vrbo {
				access := f.binding.Vrbo[f.mapping]
				denied := access
				denied.Manual = nil
				f.binding.Vrbo[f.mapping] = denied
				f.bind()
				f.host(cmd, 409)
				f.binding.Vrbo[f.mapping] = access
				f.bind()
			}
			f.host(cmd, 200)
			f.host(cmd, 409)
			cmd.Action = "verified"
			f.host(cmd, 400)
			cmd.Listing, cmd.Receipt = "other", "provider-receipt"
			f.host(cmd, 400)
			cmd.Listing = "listing"
			cmd.Thread = "guest-thread"
			if feature.Number == 19 || feature.Number == 20 || feature.Number == 21 {
				f.host(cmd, 409)
				cmd.Action = "unchanged"
			}
			f.host(cmd, 200)
			f.host(cmd, 200)
		})
	}
	f.expect("SELECT count(*) FROM booking_host_actions WHERE checked_at IS NOT NULL", 22)
	f.expect("SELECT count(*) FROM booking_browsers", 0)
	f.expect("SELECT count(*) FROM booking_outbox", 0)
	f.expect("SELECT count(*) FROM guest_case_receipts", 0)
	f.expect("SELECT count(*) FROM booking_financial_lines", 0)
	f.change(bookingChange{Action: "disconnect"}, 200)
	off := f.host(hostCommand{}, 200)
	// Revoking all source methods also hides private messages, reviews and cases.
	threads, visible := 0, 14
	if len(off.Methods) != 0 || len(off.Threads) != threads || len(off.History) != visible {
		t.Fatal("disabled methods affected audit history")
	}
	for _, feature := range off.Features {
		for _, op := range feature.Operations {
			if len(off.Methods[op]) != 0 {
				t.Fatal(feature.Name, op)
			}
		}
	}
}

func TestAirbnbHostPending(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	f.send("reservation", hostBooking)
	amend := hostCommand{ID: reservationID(600), Action: "prepare", Feature: 20, Quote: "150", Currency: "USD", Fields: map[string]string{"amount": "150", "currency": "USD", "deadline": "2096-05-10T12:00:00Z", "reference": "ABC", "arrival": "2096-06-01", "departure": "2096-06-04"}}
	f.host(amend, 200)
	amend.Action = "start"
	if !f.host(amend, 200).Approval {
		t.Fatal("pending amendment left unit unguarded")
	}
	f.expect("SELECT count(*) FROM booking_guarded_dates WHERE arrival='2096-06-01'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE arrival='2096-05-01'", 1)
	remap := bookingChange{Action: "confirm", Key: f.account.Listings[0].Key, PropertyID: villaID, NewUnit: "Replacement"}
	f.change(remap, 409)
	remap.Action = "preview"
	f.change(remap, 409)
	f.change(bookingChange{Action: "identify", Method: b.Email, PropertyID: villaID, ListingID: "listing", ExternalUnitID: "room", Title: "Reassigned", UnitName: "Home"}, 409)
	amend.Action, amend.Receipt, amend.Listing = "verified", "checked", "listing"
	f.host(amend, 409)
	f.send("amended", strings.NewReplacer("confirmation", "amendment", "Revision: 1", "Revision: 2", "2096-05", "2096-06").Replace(hostBooking))
	f.expect("SELECT count(*) FROM booking_guarded_dates WHERE arrival='2096-05-01'", 1)
	f.host(amend, 200)
	f.expect("SELECT count(*) FROM booking_unit_protections WHERE reason='receipt' AND verified_at IS NOT NULL AND recovered_at IS NULL", 2)
	cancel := hostCommand{ID: reservationID(601), Action: "prepare", Feature: 21, Fields: map[string]string{"reference": "ABC", "reason": "Requested by host"}}
	f.host(cancel, 200)
	cancel.Action = "start"
	f.host(cancel, 200)
	f.send("cancelled", strings.NewReplacer("confirmation", "cancellation", "Revision: 1", "Revision: 3", "2096-05", "2096-06").Replace(hostBooking))
	cancel.Action, cancel.Receipt, cancel.Listing = "verified", "cancel-receipt", "listing"
	f.host(cancel, 200)
	f.change(f.preview(remap), 200)
	f.host(hostCommand{}, 404)
}

func TestAirbnbHostThreadExpiry(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	f.binding.EmailScopes = []b.Operation{b.OpMessages}
	f.bind()
	f.send("denied", hostMessage)
	f.expect("SELECT count(*) FROM guest_threads", 0)
	f.binding.EmailScopes = append(f.binding.EmailScopes, b.OpInquiries)
	f.bind()
	f.send("received", hostMessage)
	cmd := hostCommand{ID: reservationID(700), Action: "prepare", Feature: 25, Fields: map[string]string{"thread": "guest-thread", "draft": "Private response"}}
	f.host(cmd, 200)
	cmd.Action = "start"
	f.host(cmd, 200)
	f.check(runGuestInbox(t.Context(), f.db, time.Now().Add(91*24*time.Hour)))
	f.expect("SELECT count(*) FROM booking_host_actions WHERE fields='{}' AND outcome='expired' AND checked_at IS NOT NULL", 1)
	f.send("new", strings.NewReplacer("guest-thread", "second-thread", "msg1", "msg2").Replace(hostMessage))
	cmd.ID, cmd.Action, cmd.Fields["thread"] = reservationID(701), "prepare", "second-thread"
	f.host(cmd, 200)
	cmd.Action = "start"
	f.host(cmd, 200)
}

// A webhook waiting for an earlier revision must stay on its original
// assignment even if the operator later approves the replacement.
func TestAirbnbHostMappingGap(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa Maré")
	f.binding.APIURL, f.binding.APIToken = "https://example.test/poll", "sample"
	f.binding.Approval = testAPIApproval(f.mapping)
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
	var hook struct{ WebhookID, Bearer string }
	decodeSchedulingResponse(t, f.do("POST", f.base+"/sync", map[string]string{"action": "rotate", "kind": "reservation.read", "method": "api"}, f.manager, f.headers, 200), &hook)
	e := sampleObservation(2)
	send := func(status int) {
		t.Helper()
		f.do("POST", "/api/v1/booking/webhooks/"+hook.WebhookID, recoveryPage{[]bookingObservation{e}}, hook.Bearer, nil, status)
	}
	send(202)
	f.expect("SELECT count(*) FROM booking_record_routes WHERE mapping_id=$1 AND method='api'", 1, f.mapping)
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	f.change(f.preview(bookingChange{Key: f.account.Listings[0].Key, PropertyID: villaID, NewUnit: "Replacement"}), 200)
	send(401)
	var mapping string
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_mappings WHERE listing_key=$1 AND ended_at IS NULL", f.account.Listings[0].Key).Scan(&mapping))
	f.binding.Approval = testAPIApproval(mapping)
	f.bind()
	send(401)
	f.expect("SELECT count(*) FROM booking_record_routes WHERE mapping_id=$1 AND method='api'", 1, f.mapping)
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	ctx := t.Context()
	first := sampleObservation(1)
	first.RecordID, first.Reference = "other", "DEF"
	next := sampleObservation(3)
	next.State = "cancelled"
	f.stage(f.account.ID, b.OfficialAPI, first, next)
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		stream, err := lockBookingStream(ctx, tx, hook.WebhookID, f.admin)
		if err != nil {
			return err
		}
		return pollBookingPage(ctx, tx, stream, time.Now().Add(time.Hour), false)
	}))
	f.expect("SELECT checkpoint FROM booking_streams WHERE id=$1", 3, hook.WebhookID)
	f.expect("SELECT count(*) FROM booking_sync_events WHERE record_key='stay' AND result='review'", 2)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:DEF'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC'", 0)
}
