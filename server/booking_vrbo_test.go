package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func testVrboRental(owner, mapping string) map[string]channel.VrboAccess {
	p, _ := channel.Lookup(b.Vrbo)
	var manual []b.Operation
	for _, f := range p.Guide.Features() {
		manual = append(manual, f.Operations...)
	}
	checkout := time.Now().UTC().AddDate(0, 0, -1).Truncate(time.Second)
	return map[string]channel.VrboAccess{mapping: {
		Owner: owner, Listing: "listing", Unit: "room", Calendar: true, Inbox: true, Manual: manual,
		Manager: "test manager", ManagerScopes: []b.Operation{b.OpReservations, b.OpChanges, b.OpNotifications},
		Damage: map[string]channel.VrboDamage{"PAST": {Arrangement: "Refundable deposit", Limit: 5000, Currency: "USD",
			Checkout: checkout.Format(time.RFC3339), Deadline: checkout.AddDate(0, 0, 10).Format(time.RFC3339), Filing: true}},
	}}
}

func vrboPast(r channel.VrboAccess) string {
	checkout, _ := time.Parse(time.RFC3339, r.Damage["PAST"].Checkout)
	return strings.NewReplacer("Confirmation code: ABC", "Reservation ID: PAST", "2096-05-01", checkout.AddDate(0, 0, -3).Format(time.DateOnly), "2096-05-04", checkout.Format(time.DateOnly)).Replace(hostBooking)
}

const vrboBooking = "Notification: confirmation\nReservation ID: ABC\nRevision: 1\nCheck-in: 2096-05-01\nCheck-out: 2096-05-04\n"
const vrboApproval = "Notification: pre-approval\nThread: guest-thread\nAuthor: Guest\nRecord: msg2\nRevision: 1\nSent-at: 2026-01-02T10:00:00Z\nReply-until: 2099-01-01T10:00:00Z\nText: Pre-approved.\n"

func TestVrboHostActions(t *testing.T) { testHostActions(t, b.Vrbo) }

func TestVrboRental(t *testing.T) {
	for _, test := range []struct {
		property, name, order string
		replay                bool
	}{
		{casaID, "Casa Maré", "CEA", true}, {villaID, "Villa Jacaranda", "CAE", false},
		{casaID, "Casa Maré", "EAC", false}, {villaID, "Villa Jacaranda", "ECA", true},
		{casaID, "Casa Maré", "AEC", true}, {villaID, "Villa Jacaranda", "ACE", false},
	} {
		t.Run(test.name+"/"+test.order, func(t *testing.T) {
			ctx := t.Context()
			f := newHostForChannel(t, test.property, test.name, b.Vrbo)
			jobs := &operationsFixture{syncFixture: f.syncFixture, property: f.property, id: f.account.ID}
			jobs.configure("automatic", "inspector@example.test")
			other := casaID
			if other == test.property {
				other = villaID
			}
			f.do("GET", strings.Replace(f.path, f.property, other, 1), nil, f.manager, f.headers, 404)
			owner := workspaceTestSignIn(t, f.do, f.password)("ines@example.test")
			f.do("GET", f.path, nil, owner, nil, 404)
			f.send("inquiry", hostMessage)
			f.send("approval", vrboApproval)
			if test.replay {
				f.send("copy", vrboApproval)
				f.send("late", hostMessage)
			}
			v := f.host(hostCommand{}, 200)
			if len(v.Threads) != 1 || v.Threads[0].Stage != "pre-approval" || v.Threads[0].Reference != "" || v.Threads[0].State != "" {
				t.Fatal(v.Threads)
			}
			f.expect("SELECT count(*) FROM booking_sync_stays", 0)
			f.expect("SELECT count(*) FROM booking_reservation_events", 0)
			f.expect("SELECT count(*) FROM booking_guarded_dates", 0)
			f.binding.APIURL, f.binding.APIToken = "https://example.test/poll", "test"
			f.binding.Approval = testAPIApproval(f.mapping)
			f.binding.Approval.Free = false
			f.bind()
			f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 409)
			f.binding.Approval.Free = true
			good := f.binding.Vrbo[f.mapping]
			bad := good
			bad.ManagerScopes = []b.Operation{b.OpReservations}
			f.binding.Vrbo[f.mapping] = bad
			f.bind()
			f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 409)
			f.binding.Vrbo[f.mapping] = good
			f.bind()
			f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
			var hook struct{ WebhookID, Bearer string }
			decodeSchedulingResponse(t, f.do("POST", f.base+"/sync", map[string]string{"action": "rotate", "kind": "reservation.read", "method": "api"}, f.manager, f.headers, 200), &hook)
			e := sampleObservation(1)
			e.RecordID, e.Arrival, e.Departure = "ABC", "2096-05-01", "2096-05-04"
			deliver := func(event bookingObservation, code int) {
				t.Helper()
				f.do("POST", "/api/v1/booking/webhooks/"+hook.WebhookID, recoveryPage{[]bookingObservation{event}}, hook.Bearer, nil, code)
			}
			wrong := e
			wrong.ExternalUnitID = "other"
			deliver(wrong, 401)
			wrong = e
			wrong.RecordID = "other"
			deliver(wrong, 400)
			wrong = e
			wrong.State = "pre-approved"
			deliver(wrong, 400)
			now := time.Now().UTC().Add(time.Minute)
			calendar := func(events string) {
				f.check(runCalendars(ctx, f.db, now, func(context.Context, string) ([]byte, error) {
					return []byte(calendarHeader + events + calendarEnd), nil
				}))
				now = now.Add(calendarInterval)
			}
			for i, method := range test.order {
				switch method {
				case 'A':
					deliver(e, 202)
					if test.replay {
						deliver(e, 202)
					}
				case 'C':
					calendar(calendarEntry("uid", 1, 1, 4, "X-REVE-RESERVATION-ID:ABC\r\n"))
					if i == 0 {
						f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 1)
						f.expect("SELECT count(*) FROM booking_reservation_events", 0)
					}
				case 'E':
					f.send("booking", vrboBooking+"Thread: guest-thread\n")
					if test.replay {
						f.send("copy-booking", vrboBooking+"Thread: guest-thread\n")
					}
				}
			}
			f.check(runProductionSources(ctx, f.db, now, func(_ context.Context, _ bookingSourceConfig, pos int64, at time.Time) (recoveryPage, time.Time, error) {
				if pos != 1 {
					t.Errorf("checkpoint %d", pos)
				}
				return recoveryPage{[]bookingObservation{e}}, at.Add(recoveryInterval), nil
			}))
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed' AND identity='stay:ABC'", 1)
			f.expect("SELECT count(*) FROM booking_sync_stays", 1)
			f.expect("SELECT count(*) FROM booking_current_sources", 3)
			f.expect("SELECT count(*) FROM booking_reservation_events", 1)
			f.expect("SELECT count(*) FROM guest_threads", 1)
			for range 2 {
				jobs.sweep("2096-04-01T10:00:00Z")
			}
			f.expect("SELECT count(*) FROM reservation_jobs", 6)
			v = f.host(hostCommand{}, 200)
			if len(v.Threads) != 1 || v.Threads[0].Reference != "ABC" || v.Threads[0].State != "confirmed" || len(v.Threads[0].Messages) != 2 {
				t.Fatal(v.Threads)
			}
			bad.ManagerScopes = []b.Operation{b.OpReservations, b.OpChanges}
			f.binding.Vrbo[f.mapping] = bad
			f.bind()
			deliver(e, 401)
			f.change(bookingChange{Action: "revoke", Method: b.OfficialAPI}, 200)
			f.send("free", strings.Replace(vrboBooking, "ABC", "XYZ", 1))
			calendar("")
			v = f.host(hostCommand{}, 200)
			if !slices.Equal(v.Methods[b.OpReservations], []b.ConnectionMethod{b.Email}) || len(v.Stays) != 2 {
				t.Fatal(v.Methods, v.Stays)
			}
			f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE resolved_at IS NULL AND arrival='2096-05-01'", 1)
		})
	}
}

func TestVrboClaimCheck(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa Maré", b.Vrbo)
	r := f.binding.Vrbo[f.mapping]
	f.send("past", vrboPast(r))
	f.send("future", vrboBooking)
	good := r.Damage["PAST"]
	cmd := hostCommand{ID: reservationID(600), Action: "prepare", Feature: 32, Fields: map[string]string{
		"case": "glass", "reference": "PAST", "amount": "30.00", "currency": "USD", "deadline": good.Deadline, "evidence": "Inspection 45", "eligibility": "Glass replacement"}}
	f.host(cmd, 200)
	cmd.Action = "start"
	for _, change := range []func(*channel.VrboDamage){
		func(d *channel.VrboDamage) { d.Arrangement = "" },
		func(d *channel.VrboDamage) { d.Limit = 2999 },
		func(d *channel.VrboDamage) { d.Currency = "DOP" },
		func(d *channel.VrboDamage) { d.Filing = false },
		func(d *channel.VrboDamage) { d.Checkout = "" },
		func(d *channel.VrboDamage) { d.Checkout = time.Now().AddDate(0, 0, -2).Format(time.RFC3339) },
		func(d *channel.VrboDamage) { d.Deadline = time.Now().Add(-time.Minute).Format(time.RFC3339) },
		func(d *channel.VrboDamage) { d.Deadline = "invalid" },
	} {
		d := good
		change(&d)
		r.Damage["PAST"] = d
		f.bind()
		f.host(cmd, 409)
	}
	f.send("other", strings.Replace(vrboBooking, "ABC", "XYZ", 1))
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:XYZ'", 1)
	if !slices.Contains(f.host(hostCommand{}, 200).Methods[b.OpAvailability], b.Calendar) {
		t.Fatal("claim settings disrupted calendar")
	}
	for i, ref := range []string{"ABC", "PAST"} {
		d := good
		if ref == "ABC" {
			d.Checkout = "2096-05-04T12:00:00Z"
			d.Deadline = "2096-05-07T12:00:00Z"
		} else {
			checkout, _ := time.Parse(time.RFC3339, d.Checkout)
			d.Deadline = checkout.AddDate(0, 0, 14).Add(time.Second).Format(time.RFC3339)
		}
		r.Damage[ref] = d
		f.bind()
		cmd.Action, cmd.ID, cmd.Fields["reference"], cmd.Fields["deadline"] = "prepare", reservationID(601+i), ref, d.Deadline
		f.host(cmd, 200)
		cmd.Action = "start"
		f.host(cmd, 409)
	}
	f.expect("SELECT count(*) FROM booking_host_actions WHERE started_at IS NOT NULL", 0)
	f.expect("SELECT count(*) FROM guest_case_receipts", 0)
}

func TestVrboInbox(t *testing.T) {
	f := newHostForChannel(t, villaID, "Villa Jacaranda", b.Vrbo)
	good := f.binding.Vrbo[f.mapping]
	set := func(r channel.VrboAccess) { f.binding.Vrbo[f.mapping] = r; f.bind() }
	r := good
	r.Owner = "Other owner"
	set(r)
	f.send("wrong", hostMessage)
	if len(f.host(hostCommand{}, 200).Methods) != 0 {
		t.Fatal("owner mismatch accepted")
	}
	f.do("POST", f.base+"/calendars", map[string]string{"action": "rotate", "mapping": f.mapping}, f.manager, f.headers, 404)
	f.check(runCalendars(t.Context(), f.db, time.Now().Add(time.Minute), func(context.Context, string) ([]byte, error) {
		t.Fatal("calendar read without owner")
		return nil, nil
	}))
	r = good
	r.Inbox = false
	set(r)
	f.send("denied", hostMessage)
	f.expect("SELECT count(*) FROM guest_threads", 0)
	set(good)
	f.send("first", vrboBooking+"Thread: guest-thread\n")
	f.send("approval", vrboApproval)
	f.send("question", hostMessage)
	f.send("question-copy", hostMessage)
	f.expect("SELECT count(*) FROM guest_threads WHERE reference='ABC'", 1)
	f.send("invalid", vrboApproval+"Reservation ID: OTHER\n")
	f.send("request", strings.NewReplacer("pre-approval", "request", "msg2", "msg3", "guest-thread", "new-thread").Replace(vrboApproval))
	f.expect("SELECT count(*) FROM booking_email_notices WHERE details->>'Stage'='request'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays", 1)
	decision := hostCommand{ID: reservationID(605), Feature: 18, Action: "prepare", Fields: map[string]string{
		"amount": "150", "currency": "USD", "request": "msg2", "arrival": "2096-07-01", "departure": "2096-07-04", "deadline": "2096-06-20T12:00:00Z", "decision": "accept",
	}}
	f.host(decision, 400)
	decision.Fields["decision"], decision.Fields["request"] = "create", "new-stay"
	f.host(decision, 200)
	decision.ID = reservationID(606)
	decision.Fields["decision"], decision.Fields["request"], decision.Fields["requestChecked"] = "accept", "msg2", "yes"
	f.host(decision, 200)
	decision.Action = "start"
	f.host(decision, 409)
	f.expect("SELECT count(*) FROM booking_guarded_dates", 0)
	cmd := hostCommand{ID: reservationID(601), Feature: 25, Action: "prepare", Fields: map[string]string{"thread": "guest-thread", "draft": "Thank you!"}}
	f.host(cmd, 200)
	cmd.Action = "start"
	set(r)
	f.host(cmd, 409)
	set(good)
	f.host(cmd, 200)
	other := cmd
	other.ID, other.Action = reservationID(602), "prepare"
	f.host(other, 200)
	other.Action = "start"
	f.host(other, 409)
	cmd.Action, cmd.Listing, cmd.Thread, cmd.Receipt = "verified", "listing", "new-thread", "inbox-1"
	f.host(cmd, 400)
	cmd.Thread = "guest-thread"
	f.host(cmd, 200)
	f.host(cmd, 200)
	f.host(other, 409)
	f.expect("SELECT count(*) FROM booking_host_actions WHERE outcome='verified'", 1)
	f.expect("SELECT count(*) FROM guest_receipts", 0)
}

func TestVrboInboxAttachment(t *testing.T) {
	f := newHostForChannel(t, casaID, "Casa Maré", b.Vrbo)
	deliver := func(id string) {
		raw := fixtureEmail(id, "Template: vrbo/v1\nAccount: Casa Maré\nListing: listing\nUnit: room\n"+hostMessage, emailPDF)
		f.do("POST", "/api/v1/booking/email/"+f.account.ID, raw, f.mail.Bearer, relayEnvelope(f.account, f.mail.Address, "verified", raw), 202)
	}
	deliver("denied-file")
	f.expect("SELECT count(*) FROM booking_email_files", 0)
	f.binding.EmailScopes = append(f.binding.EmailScopes, b.OpAttachment)
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.Email}, 200)
	deliver("allowed-file")
	var file string
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_email_files").Scan(&file))
	listed := func() bool {
		return strings.Contains(f.do("GET", f.base+"/email", nil, f.manager, f.headers, 200).Body.String(), file)
	}
	if !listed() {
		t.Fatal("missing authorized download")
	}
	path := f.base + "/email/files/" + file
	if f.do("GET", path, nil, f.manager, nil, 200).Body.String() != emailPDF {
		t.Fatal("attachment did not match")
	}
	r := f.binding.Vrbo[f.mapping]
	r.Inbox = false
	f.binding.Vrbo[f.mapping] = r
	f.bind()
	f.do("GET", path, nil, f.manager, nil, 404)
	if listed() {
		t.Fatal("revoked file offered in history")
	}
	if len(f.host(hostCommand{}, 200).Threads) != 0 {
		t.Fatal("traveler history visible without inbox permission")
	}
}

func TestVrboSameSecondNotices(t *testing.T) {
	f := newHostForChannel(t, casaID, "Test cabin", b.Vrbo)
	for i := range 2 {
		first := strings.NewReplacer("Revision: 1", "Revision: 2", "guest-thread", fmt.Sprintf("thread%d", i), "msg1", fmt.Sprintf("inquiry%d", i)).Replace(hostMessage)
		second := strings.NewReplacer("Revision: 2", "Revision: 1", "Notification: inquiry", "Notification: pre-approval", fmt.Sprintf("inquiry%d", i), fmt.Sprintf("pre%d", i), "Is the terrace open?", "Pre-approved").Replace(first)
		if i%2 == 0 {
			f.send(fmt.Sprintf("early-%d", i), first)
			f.send(fmt.Sprintf("late-%d", i), second)
		} else {
			f.send(fmt.Sprintf("early-%d", i), second)
			f.send(fmt.Sprintf("late-%d", i), first)
		}
	}
	v := f.host(hostCommand{}, 200)
	if len(v.Threads) != 2 || len(v.Stays) != 0 {
		t.Fatal("wrong counts", len(v.Threads), len(v.Stays))
	}
	for _, thread := range v.Threads {
		if thread.Stage != "pre-approval" {
			t.Errorf("stage %s lost pre-approval after same-second inquiry", thread.Stage)
		}
	}
}
