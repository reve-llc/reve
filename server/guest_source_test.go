package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func guestReadFixture(t *testing.T, provider b.Channel) (*hostFixture, string) {
	t.Helper()
	f := newHostForChannel(t, villaID, "Villa Jacaranda", provider)
	ops := []b.Operation{b.OpMessages, b.OpInquiries, b.OpConversations, b.OpAttachment}
	f.binding.APIURL, f.binding.APIToken = "https://example.test/adapter", "read-test"
	f.binding.Approval = testAPIApproval(f.mapping)
	f.binding.Approval.Scopes = append(f.binding.Approval.Scopes, ops...)
	switch provider {
	case b.BookingCom:
		f.binding.BookingCom = map[string]channel.BookingRoomAccess{f.mapping: testBookingRoom("room", "ota-xml")}
	case b.Vrbo:
		r := f.binding.Vrbo[f.mapping]
		r.ManagerScopes = append(r.ManagerScopes, ops...)
		f.binding.Vrbo[f.mapping] = r
	case b.Expedia:
		r := f.binding.Expedia[f.mapping]
		r.API = append(r.API, ops...)
		f.binding.Expedia[f.mapping] = r
	case b.Agoda:
		r := f.binding.Agoda[f.mapping]
		r.API = append(r.API, ops...)
		f.binding.Agoda[f.mapping] = r
	}
	f.bind()
	f.change(bookingChange{Action: "authorize", Method: b.OfficialAPI}, 200)
	f.send("question", hostMessage+"Participant-ID: profile-1\n")
	var id string
	f.check(f.db.QueryRow(t.Context(), "SELECT id FROM guest_threads WHERE participant='profile-1'").Scan(&id))
	return f, "/api/v1/booking/guest-inbox/" + id
}

func TestGuestSourceProviderPermissions(t *testing.T) {
	for _, provider := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(provider), func(t *testing.T) {
			f, path := guestReadFixture(t, provider)
			raw := func(action string, status int) string {
				method := "GET"
				var body any
				if action != "" {
					method = "POST"
					body = map[string]string{"action": action}
				}
				return f.do(method, path, body, f.manager, f.headers, status).Body.String()
			}
			orig := calendarClient
			t.Cleanup(func() { calendarClient = orig })
			var calls int
			sent, _ := time.Parse(time.RFC3339, "2026-01-01T10:00:00Z")
			record := channel.GuestRecord{Position: 1, ID: "msg1", Revision: 1, Body: "Is the terrace open?", Author: "Guest", SentAt: sent, ReplyUntil: time.Now().Add(3 * time.Hour), RetainUntil: time.Now().Add(24 * time.Hour)}
			file := []byte("%PDF-1.7\nGuest test")
			next := record
			next.Position, next.ID, next.Body, next.File = 2, "msg2", "Read through the channel.", file
			page := channel.GuestPage{GuestRead: channel.GuestRead{Channel: provider, Account: f.account.Account.ExternalID, Listing: "listing", Room: "room", Thread: "guest-thread"}, Participant: "profile-1", Messages: []channel.GuestRecord{record, next}}
			wantFiles := true
			calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				q := r.URL.Query()
				if r.Method != "GET" || r.URL.Host != "example.test" || r.Header.Get("Authorization") != "Bearer read-test" || q.Get("operation") != "message.read" || q.Get("partnerAccount") != f.account.Account.ExternalID ||
					q.Get("propertyId") != "listing" || q.Get("roomId") != "room" || q.Get("threadId") != "guest-thread" || q.Get("includeFiles") != strconv.FormatBool(wantFiles) || q.Get("after") != strconv.FormatInt(page.After, 10) {
					t.Error("wrong read scope")
				}
				data, err := json.Marshal(page)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, err
			})}
			page.Room = "other"
			raw("refresh", 409)
			page.Room = "room"
			page.Participant = "profile-2"
			if conflict := raw("refresh", 200); !strings.Contains(conflict, `"ambiguous":true`) || !strings.Contains(conflict, `"mode":"draft"`) {
				t.Fatal("participant conflict did not suspend replies")
			}
			page.Participant = "profile-1"
			page.Messages[1].Position = 3
			raw("refresh", 409)
			page.Messages[1].Position = 2
			page.Messages[1].Author = "Unrelated"
			raw("refresh", 200)
			f.expect("SELECT count(*) FROM guest_message_sources WHERE source='api'", 0)
			f.expect("SELECT count(*) FROM guest_threads WHERE source_position=0", 1)
			page.Messages[1].Author = "Guest"
			page.More = true
			body := raw("refresh", 200)
			if !strings.Contains(body, `"sourceMore":true`) || strings.Count(body, record.Body) != 1 || strings.Count(body, next.Body) != 1 || strings.Contains(body, "profile-1") {
				t.Fatal("identity or provenance mismatch")
			}
			f.expect("SELECT count(*) FROM guest_message_sources", 3)
			var fileID string
			f.check(f.db.QueryRow(t.Context(), "SELECT id FROM guest_files").Scan(&fileID))
			if !slices.Equal(f.do("GET", path+"/files/"+fileID, nil, f.manager, f.headers, 200).Body.Bytes(), file) {
				t.Fatal("wrong file")
			}
			f.expect("SELECT count(*) FROM guest_threads WHERE source_position=2 AND source_more", 1)
			page.More = false
			page.After = 2
			records := page.Messages
			page.Messages = []channel.GuestRecord{}
			if strings.Contains(raw("refresh", 200), `"sourceMore":true`) {
				t.Fatal("empty final page kept the conversation incomplete")
			}
			f.expect("SELECT count(*) FROM guest_threads WHERE source_position=2 AND NOT source_more", 1)
			page.Messages = records
			page.Messages[0].Position, page.Messages[1].Position = 3, 4
			raw("refresh", 200)
			f.send("question-copy", hostMessage+"Participant-ID: profile-1\n")
			f.send("unrelated", strings.Replace(hostMessage, "msg1", "msg3", 1)+"Participant-ID: profile-2\n")
			f.expect("SELECT count(*) FROM guest_messages", 2)
			f.expect("SELECT count(*) FROM guest_files", 1)
			f.expect("SELECT count(*) FROM guest_threads WHERE source_position=4 AND NOT source_more AND NOT source_conflict", 1)
			f.expect("SELECT count(*) FROM booking_sync_stays", 0)
			page.After = 4
			page.Participant = "wrong"
			page.Messages = []channel.GuestRecord{}
			raw("refresh", 200)
			f.expect("SELECT count(*) FROM guest_threads WHERE source_conflict", 1)
			page.Participant = "profile-1"
			raw("refresh", 200)
			f.expect("SELECT count(*) FROM guest_threads WHERE source_conflict", 1)
			msg := record
			msg.Position = 5
			page.Messages = []channel.GuestRecord{msg}
			raw("refresh", 200)
			f.expect("SELECT count(*) FROM guest_threads WHERE source_conflict", 0)
			if provider == b.Agoda {
				f.binding.Agoda[f.mapping].Threads["guest-thread"] = channel.AgodaThread{State: "read_only", Files: false}
				f.bind()
				wantFiles = false
				page.After = 5
				next.Position = 6
				page.Messages = []channel.GuestRecord{next}
				raw("refresh", 409)
				page.Messages = []channel.GuestRecord{}
				raw("refresh", 200)
				f.do("GET", path+"/files/"+fileID, nil, f.manager, f.headers, 404)
			}
			before := calls
			if provider == b.BookingCom {
				a := f.binding.BookingCom[f.mapping]
				a.RequestMessaging = false
				f.binding.BookingCom[f.mapping] = a
			} else {
				f.binding.Approval.Scopes = slices.DeleteFunc(f.binding.Approval.Scopes, func(o b.Operation) bool { return o == b.OpInquiries })
			}
			f.bind()
			raw("refresh", 409)
			body = raw("", 200)
			if before != calls || strings.Contains(body, next.Body) || !strings.Contains(body, record.Body) {
				t.Fatal("revoked channel still active or email lost")
			}
			f.do("GET", path+"/files/"+fileID, nil, f.manager, f.headers, 404)
			f.expect("SELECT count(*) FROM booking_methods WHERE method='api' AND 'reservation.read'=ANY(grants)", 1)
			guide := f.host(hostCommand{}, 200)
			if len(guide.Threads) != 1 || len(guide.Threads[0].Messages) != 1 || guide.Threads[0].Messages[0] != record.Body {
				t.Fatal("host guide showed a withdrawn record or lost email access")
			}
			search := f.do("GET", "/api/v1/booking/guest-inbox?q=channel", nil, f.manager, f.headers, 200)
			if strings.Contains(search.Body.String(), "guest-thread") {
				t.Fatal("search matched hidden content")
			}
			f.check(runGuestInbox(t.Context(), f.db, time.Now().Add(25*time.Hour)))
			raw("", 404)
			f.expect("SELECT count(*) FROM guest_threads WHERE participant<>''", 0)
			f.expect("SELECT count(*) FROM guest_file_sources", 0)
			f.expect("SELECT count(*) FROM guest_messages WHERE body<>'' OR author<>''", 0)
			f.expect("SELECT count(*) FROM booking_email_notices WHERE details?'Participant'", 0)
		})
	}
}
