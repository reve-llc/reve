package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func testAgodaAccess(mapping string) map[string]channel.AgodaAccess {
	p, _ := channel.Lookup(b.Agoda)
	var manual []b.Operation
	for _, f := range p.Guide.Features() {
		manual = append(manual, f.Operations...)
	}
	return map[string]channel.AgodaAccess{mapping: {
		Property: "listing", Room: "room", Calendar: true, Messaging: true, Manual: manual,
		Plans:   []channel.AgodaPlan{{ID: "standard", Currency: "USD"}},
		Email:   []b.Operation{b.OpReservations, b.OpMessages, b.OpInquiries, b.OpConversations, b.OpAttachment},
		API:     []b.Operation{b.OpReservations, b.OpChanges, b.OpNotifications},
		Threads: map[string]channel.AgodaThread{"guest-thread": {State: "read_write", Files: true}, "test-thread": {State: "read_write", Files: true}},
	}}
}

const agodaMail = "Notification: confirmation\nBooking ID: ABC\nRevision: 1\nCheck-in: 2096-05-01\nCheck-out: 2096-05-04\n"

func agodaEvent(pos int64) bookingObservation {
	e := sampleObservation(pos)
	e.Arrival, e.Departure = "2096-05-01", "2096-05-04"
	e.RecordID, e.Reference = "ABC", "ABC"
	e.Agoda = &channel.AgodaPlan{ID: "standard", Currency: "USD"}
	return e
}

func TestAgodaHostActions(t *testing.T)     { testHostActions(t, b.Agoda) }
func TestAgodaSources(t *testing.T)         { testRoomSources(t, b.Agoda) }
func TestAgodaPayout(t *testing.T)          { testChannelPayout(t, b.Agoda) }
func TestAgodaClosureRecovery(t *testing.T) { testClosureRecovery(t, b.Agoda) }

func TestAgodaWithheldThread(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa Maré", b.Agoda)
	f.send("guest-inquiry", hostMessage)
	f.send("other-inquiry", strings.NewReplacer("guest-thread", "test-thread", "msg1", "msg2").Replace(hostMessage))
	cmd := hostCommand{ID: reservationID(870), Action: "prepare", Feature: 25, Fields: map[string]string{"thread": "guest-thread", "draft": "Welcome"}}
	f.host(cmd, 200)
	cmd.Action = "start"
	f.host(cmd, 200)
	cmd.ID, cmd.Action, cmd.Fields["draft"] = reservationID(872), "prepare", "New text"
	f.host(cmd, 200)
	cmd.Action = "start"
	f.host(cmd, 409)
	delete(f.binding.Agoda[f.mapping].Threads, "guest-thread")
	f.bind()
	v := f.host(hostCommand{}, 200)
	if len(v.Threads) != 1 || len(v.History) != 0 {
		t.Fatalf("wrong access: threads %d history %d", len(v.Threads), len(v.History))
	}
	cmd.ID, cmd.Action, cmd.Fields["thread"] = reservationID(871), "prepare", "test-thread"
	f.host(cmd, 200)
	cmd.Action = "start"
	f.host(cmd, 200)
}

func TestAgodaRoomScopes(t *testing.T) {
	f := newHostForChannel(t, villaID, "Villa Jacaranda", b.Agoda)
	f.do("GET", strings.Replace(f.path, villaID, casaID, 1), nil, f.manager, f.headers, 404)
	f.change(bookingChange{Action: "identify", Method: b.Calendar, PropertyID: casaID, ListingID: "other", ExternalUnitID: "second", Title: "Casa Maré", UnitName: "Home"}, 200)
	var next string
	for _, l := range f.account.Listings {
		if l.ListingID == "other" {
			f.change(bookingChange{Action: "confirm", Key: l.Key, PropertyID: casaID, NewUnit: "Home"}, 200)
			f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_mappings WHERE listing_key=$1", l.Key).Scan(&next))
		}
	}
	second := testAgodaAccess(next)[next]
	second.Room, second.Property = "second", "other"
	f.binding.Agoda[next] = second
	post := roomAPI(f)
	for _, mutate := range []func(*bookingObservation){
		func(e *bookingObservation) { e.ListingID = "other" },
		func(e *bookingObservation) { e.ExternalUnitID = "second" },
		func(e *bookingObservation) { e.RecordID = "unrelated" },
		func(e *bookingObservation) { e.Agoda = nil },
		func(e *bookingObservation) { e.Agoda.ID = "other" },
		func(e *bookingObservation) { e.Agoda.Currency = "DOP" },
	} {
		e := agodaEvent(1)
		mutate(&e)
		post(401, e)
	}
	f.expect("SELECT count(*) FROM booking_sync_events", 0)
	first := agodaEvent(1)
	amend := agodaEvent(2)
	amend.Departure = "2096-05-06"
	post(202, amend)
	full := f.binding.Agoda[f.mapping]
	pollOnly := full
	pollOnly.API = full.API[:2]
	f.binding.Agoda[f.mapping] = pollOnly
	f.bind()
	other := agodaEvent(1)
	other.Reference, other.RecordID, other.ListingID, other.ExternalUnitID = "XYZ", "XYZ", "other", "second"
	post(401, other) // A queued webhook cannot cross a later revocation.
	f.expect("SELECT count(*) FROM booking_sync_stays", 0)
	f.binding.Agoda[f.mapping] = full
	f.bind()
	post(202, first)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC' AND departure='2096-05-06'", 1)
	other.Position, other.EventID, other.Reference, other.RecordID = 3, "third", "ABC", "ABC"
	post(409, other)
	// Withdrawing an unrelated room grant leaves this room operational.
	second.API = nil
	f.binding.Agoda[next] = second
	f.bind()
	other.RecordID, other.Reference = "XYZ", "XYZ"
	post(401, other)
	f.expect("SELECT count(*) FROM booking_agoda_rooms WHERE mapping_id=$1", 1, f.mapping)
	cancel := agodaEvent(3)
	cancel.Departure, cancel.State = amend.Departure, "cancelled"
	post(202, cancel)
	post(202, cancel)
	amend.Position, amend.EventID = 4, "late"
	post(202, amend)
	f.expect("SELECT count(*) FROM booking_sync_events WHERE result='stale'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC' AND state='cancelled'", 1)
}

type agodaTransport struct {
	writes []channel.HostWrite
	checks int
}

func mockAgoda(f *hostFixture) *agodaTransport {
	t := f.t
	orig := calendarClient
	t.Cleanup(func() { calendarClient = orig })
	mock := &agodaTransport{}
	receipts := map[string]channel.HostReceipt{}
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
		id := r.URL.Query().Get("operationId")
		if r.Header.Get("Authorization") != "Bearer fixture" || !validID(id) || r.URL.Host != "example.test" {
			t.Error("unapproved transport")
		}
		if r.Method == "POST" {
			var w channel.HostWrite
			if json.NewDecoder(r.Body).Decode(&w) != nil || w.ID != id || r.Header.Get("Idempotency-Key") != id || w.Account != f.binding.Account.ExternalID || w.Property != "listing" || w.Room != "room" || string(w.Operation) != r.URL.Query().Get("operation") {
				t.Error("unapproved target")
			}
			mock.writes = append(mock.writes, w)
			f.expect("SELECT count(*) FROM booking_host_actions WHERE id=$1 AND started_at IS NOT NULL AND checked_at IS NULL", 1, id)
			receipts[id] = channel.HostReceipt{ID: id, Operation: w.Operation, Hash: hex.EncodeToString(w.Hash()), State: "confirmed", Receipt: "receipt-" + id}
			if w.Operation == b.OpSendMessage {
				return nil, errors.New("reply receipt lost")
			}
		} else {
			mock.checks++
			if r.Method != "GET" || r.URL.Query().Get("operation") != "operation.status" {
				t.Error("expected a status check")
			}
		}
		result := receipts[id]
		if r.Method == "GET" && mock.checks == 1 {
			result.Hash = "different"
		}
		data, _ := json.Marshal(result)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	return mock
}

func TestAgodaRevocation(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa Maré", b.Agoda)
	post := roomAPI(f, b.OpOperationStatus, b.OpSendMessage, b.OpBlock, b.OpUpdateRates)
	mock := mockAgoda(f)
	post(202, agodaEvent(1))
	post(202, agodaEvent(1))
	guest := func(id string) {
		text := strings.NewReplacer("inquiry", "message", "msg1", id).Replace(hostMessage)
		raw := fixtureEmail(id, "Template: agoda/v1\nAccount: Casa Maré\nListing: listing\nUnit: room\n"+text+"Booking ID: ABC\n", emailPDF)
		f.do("POST", "/api/v1/booking/email/"+f.account.ID, raw, f.mail.Bearer, relayEnvelope(f.account, f.mail.Address, "verified", raw), 202)
	}
	guest("private")
	var file, thread string
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_email_files").Scan(&file))
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM guest_threads").Scan(&thread))
	url := f.base + "/email/files/" + file
	f.do("GET", url, nil, f.manager, nil, 200)
	owner := workspaceTestSignIn(t, f.do, f.password)("elena@example.test")
	f.do("GET", url, nil, owner, nil, 404)
	f.do("GET", f.path, nil, owner, nil, 404)
	f.do("GET", guestPath+"/"+thread, nil, owner, nil, 404)
	email := func() string { return f.do("GET", f.base+"/email", nil, f.manager, f.headers, 200).Body.String() }
	if !strings.Contains(email(), file) {
		t.Fatal("missing file")
	}
	msg := hostCommand{ID: reservationID(820), Action: "prepare", Feature: 25, Fields: map[string]string{"thread": "guest-thread", "draft": "Welcome!"}}
	f.host(msg, 200)
	attachment := hostCommand{ID: reservationID(821), Action: "prepare", Feature: 26, Fields: map[string]string{"thread": "guest-thread", "media": "private attachment", "type": "PDF", "private": "yes", "draft": " "}}
	f.host(attachment, 400)
	attachment.Fields["draft"] = "See the map"
	f.host(attachment, 200)
	attachment.Action = "start"
	msg.Action = "dispatch"
	a := f.binding.Agoda[f.mapping]
	save := func() { f.binding.Agoda[f.mapping] = a; f.bind() }
	a.Threads["guest-thread"] = channel.AgodaThread{State: "read_only"}
	save()
	f.host(msg, 409)
	f.host(attachment, 409)
	f.do("GET", url, nil, f.manager, nil, 404)
	if v := f.host(hostCommand{}, 200); len(v.Threads) != 1 || v.Threads[0].Writable || len(v.History) != 1 || strings.Contains(email(), file) {
		t.Fatal("read-only or file restriction failed")
	}
	guest("another")
	f.expect("SELECT count(*) FROM booking_email_deliveries WHERE outcome='file omitted'", 1)
	f.expect("SELECT count(*) FROM booking_email_files", 1)
	a.Threads["guest-thread"] = channel.AgodaThread{State: "read_write", Files: true}
	save()
	f.host(msg, 200)
	f.host(msg, 409)
	f.host(attachment, 409)
	a.Messaging = false
	save()
	f.host(attachment, 409)
	msg.Action = "check"
	f.host(msg, 409)
	f.do("GET", url, nil, f.manager, nil, 404)
	if body := email(); strings.Contains(body, "private") || strings.Contains(body, file) {
		t.Fatal("revoked notice still visible")
	}
	guest("held")
	f.expect("SELECT count(*) FROM guest_messages", 2)
	amend := agodaEvent(2)
	amend.Departure = "2096-05-06"
	post(202, amend)
	if v := f.host(hostCommand{}, 200); len(v.Threads) != 0 || len(v.History) != 0 || len(v.Stays) != 1 || v.Stays[0].Departure != amend.Departure || len(v.Methods[b.OpSendMessage]) != 0 {
		t.Fatal(v.Threads, v.History, v.Stays, v.Methods)
	}
	block := hostCommand{ID: reservationID(822), Action: "prepare", Feature: 14, Fields: map[string]string{"arrival": "2096-05-01", "departure": "2096-05-06", "inventory": "block", "quantity": "0"}}
	f.host(block, 200)
	block.Action = "dispatch"
	if v := f.host(block, 200); v.History[0].Outcome != "verified" {
		t.Fatal("missing block receipt")
	}
	f.host(block, 409)
	if len(mock.writes) != 2 || mock.writes[0].Reference != "ABC" || mock.writes[0].Text != "Welcome!" || mock.writes[0].Thread != "guest-thread" || mock.writes[1].Operation != b.OpBlock || mock.writes[1].Quantity == nil || *mock.writes[1].Quantity != 0 || mock.checks != 0 {
		t.Fatal(mock)
	}
	a.Messaging = true
	save()
	f.host(msg, 200)
	f.expect("SELECT count(*) FROM booking_host_actions WHERE feature=25 AND checked_at IS NULL", 1)
	f.host(msg, 200)
	f.host(msg, 200)
	f.expect("SELECT count(*) FROM booking_host_actions WHERE feature=25 AND outcome='verified'", 1)
	if len(mock.writes) != 2 || mock.checks != 2 {
		t.Fatal(mock)
	}
	f.expect("SELECT count(*) FROM guest_threads", 1)
}

func TestAgodaSupplyOnly(t *testing.T) {
	f := newHostForChannel(t, villaID, "Villa Jacaranda", b.Agoda)
	mock := mockAgoda(f)
	f.binding.APIURL, f.binding.APIToken = "https://example.test/adapter", "fixture"
	f.binding.Approval = testAPIApproval(f.mapping)
	f.binding.Approval.Scopes = []b.Operation{b.OpUpdateRates, b.OpOperationStatus}
	a := f.binding.Agoda[f.mapping]
	a.API = slices.Clone(f.binding.Approval.Scopes)
	a.Messaging = false
	f.binding.Agoda[f.mapping] = a
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
	f.expect("SELECT count(*) FROM booking_streams WHERE method='api'", 0)
	if v := f.host(hostCommand{}, 200); !slices.Equal(v.Methods[b.OpReservations], []b.ConnectionMethod{b.Email}) || !slices.Equal(v.Methods[b.OpUpdateRates], []b.ConnectionMethod{b.OfficialAPI}) || len(v.Methods[b.OpRates]) != 0 || len(v.Methods[b.OpSendMessage]) != 0 {
		t.Fatal(v.Methods)
	}
	rate := hostCommand{Action: "prepare", ID: reservationID(824), Feature: 15, Fields: map[string]string{"ratePlan": "standard", "currency": "USD", "amount": "185.20", "arrival": "2096-06-01", "departure": "2096-06-04"}}
	f.host(rate, 200)
	rate.Action = "dispatch"
	for _, change := range []func(*channel.AgodaAccess){
		func(a *channel.AgodaAccess) { a.Plans = nil },
		func(a *channel.AgodaAccess) { a.Plans = []channel.AgodaPlan{{ID: "standard", Currency: "DOP"}} },
		func(a *channel.AgodaAccess) { a.Plans = append(a.Plans, a.Plans[0]) },
		func(a *channel.AgodaAccess) { a.API = a.API[:1] },
		func(a *channel.AgodaAccess) { a.API = a.API[1:] },
	} {
		bad := a
		change(&bad)
		f.binding.Agoda[f.mapping] = bad
		f.bind()
		f.host(rate, 409)
	}
	f.binding.Agoda[f.mapping] = a
	f.bind()
	f.host(rate, 200)
	f.host(rate, 409)
	if len(mock.writes) != 1 || mock.writes[0].Amount != 18520 || mock.writes[0].AgodaPlan == nil || *mock.writes[0].AgodaPlan != a.Plans[0] {
		t.Fatal(mock)
	}
}

func TestAgodaReadsNeedSync(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa", b.Agoda)
	f.binding.APIURL, f.binding.APIToken = "https://example.test/poll", "fixture"
	f.binding.Approval = testAPIApproval(f.mapping)
	a := f.binding.Agoda[f.mapping]
	a.Messaging = true
	a.API = []b.Operation{b.OpMessages, b.OpConversations}
	f.binding.Approval.Scopes = a.API
	f.binding.Agoda[f.mapping] = a
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 409)
	f.change(bookingChange{Action: "discover", Method: b.Calendar}, 200)
	if slices.Contains(f.account.Setup.Available, b.OfficialAPI) {
		t.Fatal("offered API reads without synchronization")
	}
}

func TestAgodaRetiredRoute(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa", b.Agoda)
	post := roomAPI(f)
	post(202, agodaEvent(1))
	old := f.mapping
	move := f.preview(bookingChange{Key: f.account.Listings[0].Key, PropertyID: villaID, NewUnit: "Replacement"})
	f.change(move, 200)
	f.mapping = f.account.Listings[0].MappingID
	f.binding.Agoda = testAgodaAccess(f.mapping)
	post = roomAPI(f)
	// A replacement room's adapter must still send its approved plan.
	changed := agodaEvent(2)
	changed.Agoda.Currency = "DOP"
	post(401, changed)
	post(202, agodaEvent(2))
	f.expect("SELECT count(*) FROM booking_agoda_rooms WHERE mapping_id=$1", 1, old)
	f.expect("SELECT count(*) FROM booking_sync_events WHERE position=2 AND result='review'", 1)
}
