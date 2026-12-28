package main

import (
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

const guestPath = "/api/v1/booking/guest-inbox"

func (f *reservationFixture) guestRequest(path string, body any, status int, result any) {
	f.t.Helper()
	method := "GET"
	if body != nil {
		method = "POST"
	}
	res := f.do(method, guestPath+path, body, f.manager, map[string]string{"X-Reve-Profile": f.admin}, status)
	if result != nil {
		decodeSchedulingResponse(f.t, res, result)
	}
}

func (f *reservationFixture) incoming(ref string) guestIncoming {
	return guestIncoming{ConnectionID: f.id, UnitID: f.unit, Thread: "thread-" + ref, Reference: ref,
		ExternalID: "first-" + ref, Revision: 1, Author: "Guest " + ref, Body: "Directions please",
		SentAt: time.Now().UTC().Truncate(time.Second).Add(-time.Hour)}
}
func (f *reservationFixture) receive(in guestIncoming) string {
	f.t.Helper()
	var v struct{ ID string }
	f.guestRequest("", in, 200, &v)
	if !validID(v.ID) {
		f.t.Fatal("missing thread")
	}
	return v.ID
}
func (f *reservationFixture) thread(id string, body any) guestView {
	f.t.Helper()
	var v guestView
	f.guestRequest("/"+id, body, 200, &v)
	return v
}

func TestGuestInboxLifecycle(t *testing.T) {
	f := newReservationFixture(t)
	m := f.incoming("ABC")
	m.File = []byte(emailPDF)
	// The first message precedes even the local inquiry.
	id := f.receive(m)
	request := f.startRequest(71, "ABC")
	second := m
	second.File = nil
	second.ExternalID = "next"
	second.SentAt = m.SentAt.Add(time.Minute)
	second.Body = "Thank you"
	if f.receive(second) != id {
		t.Fatal("duplicate thread")
	}
	// A corroborating notification arrives before the stay exists.
	var mail emailView
	path := "/api/v1/booking/accounts/" + f.id + "/email"
	decodeSchedulingResponse(t, f.do("POST", path, map[string]string{"action": "rotate", "sender": mailSender}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &mail)
	body := "Notification: message\nThread: thread-ABC\nReservation: ABC\nAuthor: Guest ABC\nRecord: first-ABC\nSent-At: " + m.SentAt.Format(time.RFC3339) + "\nListing: listing\nUnit: room\nRevision: 1\nText: Directions please"
	f.do("POST", "/api/v1/booking/email/"+f.id, fixtureEmail("copy", body, emailPDF), mail.Bearer, map[string]string{"Content-Type": "message/rfc822", "X-Reve-Verified-From": mailSender}, 202)
	f.expect("SELECT count(*) FROM booking_email_notices WHERE guest_message_id IS NOT NULL", 1)
	f.expect("SELECT count(*) FROM guest_files", 1)
	v := f.thread(id, nil)
	if len(v.Messages) != 2 || v.Unread != 2 || v.Messages[0].Body != m.Body || !v.Messages[0].SentAt.Equal(m.SentAt) || v.InquiryID != request.Target || v.StayID != "" {
		t.Fatalf("%+v", v)
	}
	f.act(73, "propose", request, 200)
	v = f.thread(id, map[string]string{"action": "read"})
	if v.StayID == "" || v.Unread != 0 || v.State != "confirmed" {
		t.Fatal(v)
	}
	f.receive(m)
	if v = f.thread(id, nil); v.Unread != 0 {
		t.Fatal("replay marked read message unread")
	}
	m.Revision++
	m.Body = "Directions to the beach"
	m.File = nil
	f.receive(m)
	if v = f.thread(id, nil); v.Unread != 1 || len(v.Messages) != 3 || v.Messages[1].Revision != 2 {
		t.Fatal(v)
	}
	m.Body = "Contradictory import"
	f.guestRequest("", m, 409, nil)
	m.Thread = "other"
	f.guestRequest("", m, 409, nil)
	f.expect("SELECT count(*) FROM guest_threads", 1)
	f.act(74, "propose", reservationCommand{Kind: "check_in", Target: v.StayID, Revision: 1}, 200)
	f.act(75, "propose", reservationCommand{Kind: "complete", Target: v.StayID, Revision: 2}, 200)
	second.ExternalID = "after"
	second.Body = "I left a book"
	f.receive(second)
	if v = f.thread(id, nil); v.State != "completed" || len(v.Messages) != 4 {
		t.Fatal(v)
	}
}

func TestGuestInboxCancellationWindowAndAccess(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	create := newInquiry("XYZ")
	create.Kind = "create"
	f.act(76, "propose", create, 200)
	f.act(77, "propose", reservationCommand{Kind: "cancel", Target: f.calendar(casaID).Stays[0].ID, Revision: 1}, 200)
	m := f.incoming("XYZ")
	m.ReplyUntil = time.Now().Add(-time.Minute)
	m.File = []byte(emailPDF)
	id := f.receive(m)
	_, err := f.db.Exec(ctx, `WITH note AS (INSERT INTO conversations(property_id,job_id,subject) VALUES($1,$2,'Job') RETURNING id)
 INSERT INTO chat_messages(conversation_id,author_id,operation_id,body) SELECT id,$3,gen_random_uuid(),'internal job note' FROM note`, casaID, casaJob, f.admin)
	f.check(err)
	v := f.thread(id, nil)
	if v.State != "cancelled" || len(v.Messages) != 1 || !strings.Contains(v.ReplyReason, "closed") {
		t.Fatal(v)
	}
	f.guestRequest("/"+id, map[string]string{"action": "propose", "id": reservationID(78), "body": "Hello"}, 409, nil)
	var matches []guestThread
	f.guestRequest("?q=internal", nil, 200, &matches)
	if len(matches) != 0 {
		t.Fatal("internal chat exposed")
	}
	f.guestRequest("?q=Directions", nil, 200, &matches)
	if len(matches) != 1 {
		t.Fatal(matches)
	}
	file := "/" + id + "/files/" + v.Messages[0].Files[0].ID
	download := f.do("GET", guestPath+file, nil, f.manager, nil, 200)
	if download.Body.String() != emailPDF || !strings.Contains(download.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("private file")
	}
	login := workspaceTestSignIn(t, f.do, f.password)
	for _, account := range []string{f.owner, login("elena@example.test"), login("mateo@example.test")} {
		for _, url := range []string{"/" + id, file, "?q=Directions"} {
			f.do("GET", guestPath+url, nil, account, nil, 404)
		}
	}
	_, err = f.db.Exec(ctx, "DELETE FROM property_members WHERE user_id=$1 AND property_id=$2", f.admin, casaID)
	f.check(err)
	f.guestRequest("/"+id, nil, 404, nil)
	f.guestRequest(file, nil, 404, nil)
	f.guestRequest("?q=Directions", nil, 200, &matches)
	if len(matches) != 0 {
		t.Fatal("removed participant retained search")
	}
}

func TestGuestInboxDeliveryAndRetention(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	id := f.receive(f.incoming("ABC"))
	f.change(f.rule(b.Simulation, "automatic", 10), 200)
	reply := map[string]any{"action": "propose", "id": reservationID(80), "body": "Here is the map", "file": []byte(emailPDF), "fault": "lost"}
	f.guestRequest("/"+id, reply, 409, nil)
	f.change(bookingPolicyChange{Action: "rule", Rule: bookingRule{Operation: b.OpSendAttachment, Method: b.Simulation, Mode: "automatic", DailyLimit: 10}}, 200)
	reply["file"] = []byte("unsupported")
	f.guestRequest("/"+id, reply, 400, nil)
	f.expect("SELECT count(*) FROM guest_receipts", 0)
	reply["file"] = []byte(emailPDF)
	v := f.thread(id, reply)
	if len(v.Messages) != 2 || v.Messages[1].Delivery != "queued" {
		t.Fatal(v)
	}
	f.thread(id, reply)
	reply["body"] = "Edited after dispatch"
	f.guestRequest("/"+id, reply, 409, nil)
	f.check(runGuestInbox(ctx, f.db, time.Now()))
	if v = f.thread(id, nil); v.Messages[1].Delivery != "uncertain" || len(v.Messages[1].Files) != 1 {
		t.Fatal(v)
	}
	check := map[string]string{"action": "reconcile", "id": reservationID(80)}
	f.thread(id, check)
	if v = f.thread(id, check); v.Messages[1].Delivery != "confirmed" || v.ReplyReason != "" {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM guest_receipts", 1)
	f.expect("SELECT count(*) FROM guest_messages WHERE source='reply'", 1)
	reply["id"], reply["fault"] = reservationID(81), "reject"
	f.thread(id, reply)
	f.check(runGuestInbox(ctx, f.db, time.Now()))
	if v = f.thread(id, nil); v.Messages[2].Delivery != "failed" || v.Messages[2].Reason == "" {
		t.Fatal(v)
	}
	f.expect("SELECT count(*) FROM guest_receipts", 1)
	reply["id"], reply["fault"] = reservationID(82), ""
	f.thread(id, reply)
	f.change(bookingPolicyChange{Action: "disable_simulator"}, 200)
	f.check(runGuestInbox(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM guest_receipts", 1)
	f.expect("SELECT count(*) FROM guest_messages WHERE delivery='failed'", 2)
	f.check(runGuestInbox(ctx, f.db, time.Now().Add(91*24*time.Hour)))
	f.guestRequest("/"+id, nil, 404, nil)
	f.expect("SELECT count(*) FROM guest_files", 0)
	f.expect("SELECT count(*) FROM guest_messages WHERE body<>'' OR author<>''", 0)
}

func TestGuestInboxDecisionScope(t *testing.T) {
	f := newReservationFixture(t)
	a, bid := f.receive(f.incoming("ABC")), f.receive(f.incoming("XYZ"))
	f.change(f.rule(b.Simulation, "assisted", 0), 200)
	reply := map[string]string{"action": "propose", "id": reservationID(83), "body": "Welcome"}
	v := f.thread(a, reply)
	if v.Messages[1].Delivery != "approval" {
		t.Fatal(v)
	}
	reply["action"] = "approve"
	f.guestRequest("/"+bid, reply, 404, nil)
	f.thread(a, reply)
	f.check(runGuestInbox(t.Context(), f.db, time.Now()))
	if v = f.thread(a, nil); v.Messages[1].Delivery != "confirmed" {
		t.Fatal(v)
	}
}

func TestGuestInboxReceiptAfterExpiry(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	id := f.receive(f.incoming("ABC"))
	f.change(f.rule(b.Simulation, "automatic", 10), 200)
	op := reservationID(84)
	f.thread(id, map[string]string{"action": "propose", "id": op, "body": "See you soon", "fault": "lost"})
	f.check(runGuestInbox(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM guest_messages WHERE delivery='uncertain'", 1)
	_, err := f.db.Exec(ctx, `UPDATE guest_threads SET retain_until=now(),reply_until=now() WHERE id=$1`, id)
	f.check(err)
	f.guestRequest("/"+id, nil, 404, nil)
	f.check(runGuestInbox(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM guest_receipts WHERE operation_id=$1", 1, op)
	f.expect("SELECT count(*) FROM booking_proposals WHERE id=$1 AND outcome='confirmed'", 1, op)
	f.expect("SELECT count(*) FROM guest_messages WHERE body<>''", 0)
	if f.read(f.id, casaID).Routes[b.OpSendMessage].Pending {
		t.Fatal("expired response still blocks account")
	}
}

func TestGuestInboxEmailFirstExpiryAndReplay(t *testing.T) {
	f := newReservationFixture(t)
	ctx := t.Context()
	var mail emailView
	path := "/api/v1/booking/accounts/" + f.id + "/email"
	header := map[string]string{"X-Reve-Profile": f.admin}
	decodeSchedulingResponse(t, f.do("POST", path, map[string]string{"action": "rotate", "sender": mailSender}, f.manager, header, 200), &mail)
	m := f.incoming("ABC")
	body := "Notification: message\nThread: thread-ABC\nAuthor: Guest ABC\nRecord: first-ABC\nSent-At: " + m.SentAt.Format(time.RFC3339) + "\nListing: listing\nUnit: room\nRevision: 1\nText: Directions please"
	f.do("POST", "/api/v1/booking/email/"+f.id, fixtureEmail("copy", body, emailPDF), mail.Bearer, map[string]string{"Content-Type": "message/rfc822", "X-Reve-Verified-From": mailSender}, 202)
	id := f.receive(m)
	v := f.thread(id, nil)
	if len(v.Messages) != 1 || len(v.Messages[0].Files) != 1 || v.Messages[0].Source != "api" {
		t.Fatal(v)
	}
	var mailFile string
	f.check(f.db.QueryRow(ctx, `SELECT id FROM booking_email_files`).Scan(&mailFile))
	file := "/" + id + "/files/" + v.Messages[0].Files[0].ID
	f.guestRequest(file, nil, 200, nil)
	m.Author = "Other guest"
	f.guestRequest("", m, 409, nil)
	_, err := f.db.Exec(ctx, `UPDATE guest_threads SET retain_until=now() WHERE id=$1`, id)
	f.check(err)
	f.guestRequest(file, nil, 404, nil)
	f.do("GET", path+"/files/"+mailFile, nil, f.manager, nil, 404)
	f.check(runGuestInbox(ctx, f.db, time.Now()))
	f.expect("SELECT count(*) FROM booking_email_files", 0)
	f.expect("SELECT count(*) FROM booking_email_notices WHERE details ? 'Text' OR details ? 'Author'", 0)
	m.Author = "Guest ABC"
	f.guestRequest("", m, 409, nil)
}

func TestGuestInboxLegacyRevisionTime(t *testing.T) {
	f := newReservationFixture(t)
	m := f.incoming("ABC")
	id := f.receive(m)
	var mail emailView
	path := "/api/v1/booking/accounts/" + f.id + "/email"
	decodeSchedulingResponse(t, f.do("POST", path, map[string]string{"action": "rotate", "sender": mailSender}, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &mail)
	body := "Notification: message\nThread: thread-ABC\nReservation: ABC\nAuthor: Guest ABC\nRecord: first-ABC\nListing: listing\nUnit: room\nRevision: 2\nText: Updated directions"
	f.do("POST", "/api/v1/booking/email/"+f.id, fixtureEmail("revision", body, ""), mail.Bearer, map[string]string{"Content-Type": "message/rfc822", "X-Reve-Verified-From": mailSender}, 202)
	messages := f.thread(id, nil).Messages
	if len(messages) != 2 || !messages[1].SentAt.Equal(m.SentAt) {
		t.Fatal(messages)
	}
}
