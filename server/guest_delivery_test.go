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
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (f *hostFixture) inbox(path string, in any, code int) guestView {
	f.t.Helper()
	method := "GET"
	if in != nil {
		method = "POST"
	}
	r := f.do(method, path, in, f.manager, f.headers, code)
	var v guestView
	if code == 200 {
		decodeSchedulingResponse(f.t, r, &v)
	}
	return v
}

func TestGuestProductionDelivery(t *testing.T) {
	for _, mode := range []string{"automatic", "assisted"} {
		t.Run(mode, func(t *testing.T) {
			f, path := guestReadFixture(t, b.Airbnb)
			f.binding.GuestReplies = map[string]guestReplyPolicy{f.mapping: {Mode: mode, DailyLimit: 1}}
			f.binding.Approval.Scopes = append(f.binding.Approval.Scopes, b.OpSendMessage, b.OpOperationStatus, b.OpSendAutomatedMessage)
			f.bind()
			f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
			orig := calendarClient
			t.Cleanup(func() { calendarClient = orig })
			var receipt channel.HostReceipt
			var sends, checks int
			id := reservationID(731)
			respond := func(v any) (*http.Response, error) {
				data, err := json.Marshal(v)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, err
			}
			calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
				q := r.URL.Query()
				if q.Get("operation") == "message.read" {
					return respond(channel.GuestPage{GuestRead: channel.GuestRead{Channel: b.Airbnb, Account: f.account.Account.ExternalID, Listing: "listing", Room: "room", Thread: "guest-thread"},
						Participant: "profile-1", Messages: []channel.GuestRecord{{Position: 1, ID: "later", Revision: 1, Body: "Is there a pool?", Author: "Guest",
							SentAt: time.Now().Add(-time.Minute), ReplyUntil: time.Now().Add(time.Hour), RetainUntil: time.Now().Add(24 * time.Hour)}}})
				}
				if q.Get("operationId") != id {
					t.Fatal("wrong operation")
				}
				if r.Method == "POST" {
					sends++
					var w channel.HostWrite
					f.check(json.NewDecoder(r.Body).Decode(&w))
					if w.Participant != "profile-1" || w.Thread != "guest-thread" || w.Property != "listing" || w.Room != "room" || w.Text != "Yes!" ||
						w.ID != id || w.Operation != b.OpSendMessage || w.Account != f.account.Account.ExternalID || r.Header.Get("Idempotency-Key") != id {
						t.Fatal("wrong recipient, payload or operation")
					}
					f.expect("SELECT count(*) FROM booking_host_actions WHERE id=$1 AND started_at IS NOT NULL AND checked_at IS NULL", 1, id)
					receipt = channel.HostReceipt{ID: id, Operation: w.Operation, Hash: hex.EncodeToString(w.Hash()), State: "confirmed", Receipt: "checked"}
					if mode == "automatic" {
						return nil, errors.New("lost response")
					}
					return respond(receipt)
				}
				if q.Get("operation") != "operation.status" || r.Method != "GET" {
					t.Fatal("unexpected call")
				}
				checks++
				v := receipt
				if checks == 1 {
					v.Hash = "another reply"
				}
				return respond(v)
			})}
			proposal := map[string]string{"action": "propose", "id": id, "body": "Yes!", "mode": mode}
			f.inbox(path, proposal, 409) // No authorized API participant yet.
			view := f.inbox(path, map[string]string{"action": "refresh"}, 200)
			if view.Mode != mode || !view.Production {
				t.Fatal(view.Method, view.Mode, view.ReplyReason)
			}
			// Reproduce a new notification changing the window between the two transactions.
			_, err := f.db.Exec(t.Context(), `CREATE FUNCTION change_window() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				UPDATE guest_threads SET reply_until=reply_until+interval '1 minute' WHERE id=NEW.thread_id;
				RETURN NEW;
			END $$;
			CREATE TRIGGER guest_window AFTER UPDATE OF started_at ON booking_host_actions
			FOR EACH ROW WHEN (NEW.started_at IS NOT NULL) EXECUTE FUNCTION change_window()`)
			f.check(err)
			blocked := map[string]string{"id": reservationID(730), "body": "Blocked", "action": "propose", "mode": mode}
			if mode == "assisted" {
				f.inbox(path, blocked, 200)
				blocked["action"] = "approve"
			}
			f.inbox(path, blocked, 409)
			f.expect("SELECT count(*) FROM booking_host_actions WHERE outcome='discarded' AND started_at IS NULL", 1)
			if sends+checks != 0 {
				t.Fatal("dispatched after change")
			}
			_, err = f.db.Exec(t.Context(), "DROP TRIGGER guest_window ON booking_host_actions")
			f.check(err)
			view = f.inbox(path, proposal, 200)
			f.inbox(path, proposal, 200)
			f.send("inquiry-replay", hostMessage+"Participant-ID: profile-1\n")
			f.expect("SELECT count(*) FROM guest_messages", 2)
			f.expect("SELECT count(*) FROM booking_sync_stays", 0)
			f.host(hostCommand{ID: id, Feature: 25, Action: "start"}, 404)
			if mode == "automatic" {
				monitor := func() bookingMonitor {
					return (&policyFixture{syncFixture: f.syncFixture, manager: f.manager}).monitor(f.account.ID, nil, 200)
				}
				if m := monitor(); m.Uncertain != 1 {
					t.Fatal(m)
				}
				if view.Messages[3].Delivery != "uncertain" || !strings.Contains(view.ReplyReason, "daily") {
					t.Fatal("missing uncertainty or limit")
				}
				f.inbox(path, map[string]string{"action": "propose", "id": reservationID(732), "mode": mode, "body": "More"}, 409)
				f.binding.Approval.Scopes = slices.DeleteFunc(f.binding.Approval.Scopes, func(op b.Operation) bool { return op == b.OpSendMessage })
				f.bind()
				check := map[string]string{"action": "reconcile", "id": id}
				if f.inbox(path, check, 200).Messages[3].Delivery != "uncertain" {
					t.Fatal("wrong receipt accepted")
				}
				view = f.inbox(path, check, 200)
				f.inbox(path, check, 200)
				if m := monitor(); m.Uncertain != 0 {
					t.Fatal(m)
				}
				if checks != 2 {
					t.Fatal(checks)
				}
			} else {
				if sends != 0 || view.Messages[3].Delivery != "approval" {
					t.Fatal("approval bypass")
				}
				approve := map[string]string{"action": "approve", "id": id}
				endpoint := f.binding.APIURL
				f.binding.APIURL = "https://example.test/changed"
				f.bind()
				f.inbox(path, approve, 409)
				f.binding.APIURL = endpoint
				f.bind()
				for _, query := range []string{"UPDATE guest_threads SET participant='other'", "UPDATE guest_threads SET participant='profile-1',source_more=true"} {
					_, err := f.db.Exec(t.Context(), query)
					f.check(err)
					f.inbox(path, approve, 409)
				}
				_, err := f.db.Exec(t.Context(), "UPDATE guest_threads SET source_more=false")
				f.check(err)
				view = f.inbox(path, approve, 200)
				f.inbox(path, approve, 200)
			}
			if sends != 1 || view.Messages[3].Delivery != "verified" || view.Messages[3].Reason != "checked" {
				t.Fatal(sends, view.Messages[3])
			}
			f.expect("SELECT count(*) FROM booking_host_actions WHERE outcome='verified'", 1)
			f.check(runGuestInbox(t.Context(), f.db, time.Now().Add(48*time.Hour)))
			f.expect("SELECT count(*) FROM guest_threads WHERE participant='' AND purged", 1)
			f.expect("SELECT count(*) FROM booking_host_actions WHERE fields='{}' AND receipt='expired'", 1)
		})
	}
}

func TestGuestProductionFallback(t *testing.T) {
	for _, provider := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(provider), func(t *testing.T) {
			f := newHostForChannel(t, casaID, "Casa Maré", provider)
			f.send("question", hostMessage)
			path := guestPath + "/" + f.host(hostCommand{}, 200).Threads[0].ID
			if provider == b.Agoda {
				f.binding.Agoda[f.mapping].Threads["guest-thread"] = channel.AgodaThread{State: "read_only"}
				f.bind()
			}
			v := f.inbox(path, nil, 200)
			if v.CanRefresh || v.Method == "api" || v.Destination == "" || v.FileReason == "" {
				t.Fatal("unverified method")
			}
			id := reservationID(770)
			f.inbox(path, map[string]any{"action": "propose", "body": "local", "mode": v.Mode, "file": []byte(emailPDF), "id": id}, 400)
			cmd := map[string]string{"action": "propose", "body": "local", "mode": v.Mode, "id": id}
			f.inbox(path, cmd, 200)
			cmd["action"] = "approve"
			f.inbox(path, cmd, 409)
			cmd["action"] = "decide"
			if provider == b.BookingCom || provider == b.Agoda {
				if v.Mode != "draft" {
					t.Fatal(v.Mode)
				}
				f.inbox(path, cmd, 409)
			} else {
				f.inbox(path, cmd, 200)
				cmd["action"], cmd["thread"], cmd["allocation"], cmd["listing"], cmd["receipt"] = "verified", "other", "room", "listing", "seen"
				f.inbox(path, cmd, 400)
				cmd["thread"] = "guest-thread"
				f.inbox(path, cmd, 200)
				f.inbox(path, cmd, 200)
				cmd["receipt"] = "different"
				f.inbox(path, cmd, 409)
				cmd["action"] = "unchanged"
				f.inbox(path, cmd, 409)
			}
			f.binding.GuestReplies = map[string]guestReplyPolicy{f.mapping: {Mode: "observation"}}
			f.bind()
			if provider == b.Expedia {
				cmd["action"], cmd["mode"], cmd["id"] = "propose", "observation", reservationID(771)
				f.inbox(path, cmd, 200)
				cmd["action"] = "decide"
				f.inbox(path, cmd, 409)
			}
			f.expect("SELECT count(*) FROM booking_host_actions WHERE bridge_hash IS NOT NULL", 0)
			f.send("booking", map[b.Channel]string{b.Airbnb: hostBooking, b.Vrbo: vrboBooking, b.BookingCom: bookingComMail, b.Expedia: expediaMail, b.Agoda: agodaMail}[provider])
			f.expect("SELECT count(*) FROM booking_sync_stays", 1)
			f.change(bookingChange{Action: "revoke", Method: b.Email}, 200)
			f.inbox(path, nil, 404)
			if r := f.do("GET", guestPath+"?q=terrace", nil, f.manager, f.headers, 200); strings.Contains(r.Body.String(), "guest-thread") {
				t.Fatal("private match")
			}
			if guide := f.host(hostCommand{}, 200); len(guide.Threads) != 0 || len(guide.History) != 0 {
				t.Fatal("grant revoked")
			}
		})
	}
}

func TestGuestProductionContinuity(t *testing.T) {
	for _, provider := range []b.Channel{b.Airbnb, b.Vrbo} {
		t.Run(string(provider), func(t *testing.T) {
			f := newHostForChannel(t, casaID, "Casa Maré", provider)
			f.send("question", hostMessage)
			f.send("copy", hostMessage)
			id := f.host(hostCommand{}, 200).Threads[0].ID
			path := guestPath + "/" + id
			view := f.inbox(path, nil, 200)
			if view.StayID != "" || len(view.Messages) != 1 {
				t.Fatal(view)
			}
			f.expect("SELECT count(*) FROM booking_sync_stays", 0)
			f.expect("SELECT count(*) FROM booking_guarded_dates", 0)
			if provider == b.Vrbo {
				f.send("confirmed", vrboBooking+"Thread: guest-thread\n")
				if f.inbox(path, nil, 200).State != "confirmed" {
					t.Fatal("stay not linked")
				}
				f.binding.APIURL, f.binding.APIToken = "https://example.test/poll", "test"
				f.binding.Approval = testAPIApproval(f.mapping)
				f.bind()
				f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
				var hook struct{ WebhookID, Bearer string }
				decodeSchedulingResponse(t, f.do("POST", f.base+"/sync", map[string]string{"action": "rotate", "kind": "reservation.read", "method": "api"}, f.manager, f.headers, 200), &hook)
				e := sampleObservation(1)
				e.RecordID, e.Arrival, e.Departure, e.State, e.Revision = "ABC", "2096-05-01", "2096-05-04", "completed", 2
				for range 2 {
					f.do("POST", "/api/v1/booking/webhooks/"+hook.WebhookID, recoveryPage{[]bookingObservation{e}}, hook.Bearer, nil, 202)
				}
				if f.inbox(path, nil, 200).State != "completed" {
					t.Fatal("checkout not linked")
				}
			}
			listing := f.listing(f.mapping, listingCommand{Action: "save", Content: sampleListing(f.property)}, 200)
			for _, step := range []struct{ action, state string }{{"publish", "published"}, {"unlist", "unlisted"}} {
				listing = f.listing(f.mapping, listingCommand{Action: step.action, Checked: true, Revision: listing.Revision}, 200)
				listing = f.listing(f.mapping, f.verify(listing, step.state), 200)
			}
			f.send("after", strings.NewReplacer("inquiry", "message", "msg1", "after", "Is the terrace open?", "Thanks!").Replace(hostMessage))
			view = f.inbox(path, map[string]string{"action": "propose", "mode": "manual", "id": reservationID(780), "body": "You are welcome"}, 200)
			if view.ID != id || len(view.Messages) != 3 || view.Messages[2].Delivery != "manual" {
				t.Fatal("history lost", view)
			}
			f.expect("SELECT count(*) FROM guest_threads", 1)
		})
	}
}
