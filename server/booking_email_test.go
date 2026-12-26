package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/reve-llc/reve/server/integration"
)

const mailSender = "notifications@example.test"
const confirmation = "Notification: confirmation\nReservation: ABC\nRevision: 1\nListing: listing\nUnit: room\nArrival: 2027-05-01\nDeparture: 2027-05-05\n"
const emailPDF = "%PDF-1.4\nSynthetic document.\n%%EOF\n"

func fixtureEmail(id, body, file string) []byte {
	headers := fmt.Sprintf("From: Pilot <%s>\r\nMessage-ID: <%s@example.test>\r\nMIME-Version: 1.0\r\n", mailSender, id)
	if file == "" {
		return []byte(headers + "Content-Type: text/plain; charset=utf-8\r\n\r\n" + body)
	}
	return []byte(headers + "Content-Type: multipart/mixed; boundary=fixture\r\n\r\n" +
		"--fixture\r\nContent-Type: text/plain\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n" + body +
		"\r\n--fixture\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=receipt.pdf\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString([]byte(file)) + "\r\n--fixture--\r\n")
}

type mailFixture struct {
	*syncFixture
	connection, adminKey, path, endpoint, bearer string
	headers, relay                               map[string]string
}

func setupMail(t *testing.T) *mailFixture {
	f := newSyncFixture(t)
	m := &mailFixture{syncFixture: f, connection: f.connect(casaID, "Casa Maré"),
		adminKey: workspaceTestSignIn(t, f.do, f.password)("manager@example.test"),
		headers:  map[string]string{"X-Reve-Profile": f.admin}, relay: map[string]string{"Content-Type": "message/rfc822", "X-Reve-Verified-From": mailSender}}
	m.path = "/api/v1/booking/accounts/" + m.connection + "/email"
	m.endpoint = "/api/v1/booking/email/" + m.connection
	m.bearer = m.command(map[string]string{"action": "rotate", "sender": mailSender}).Bearer
	if !validToken(m.bearer) {
		t.Fatal("missing relay authorization")
	}
	return m
}

func (m *mailFixture) command(body map[string]string) emailView {
	method := "POST"
	if body == nil {
		method = "GET"
	}
	var v emailView
	decodeSchedulingResponse(m.t, m.do(method, m.path, body, m.adminKey, m.headers, 200), &v)
	return v
}

func (m *mailFixture) send(id, body, file string) {
	m.t.Helper()
	m.do("POST", m.endpoint, fixtureEmail(id, body, file), m.bearer, m.relay, 202)
}

func TestBookingEmailDelivery(t *testing.T) {
	m := setupMail(t)
	m.send("first", confirmation, emailPDF)
	m.send("first", confirmation, emailPDF)
	m.do("POST", m.endpoint, append([]byte("Received: by the test relay\r\n"), fixtureEmail("first", confirmation, emailPDF)...), m.bearer, m.relay, 202)
	m.send("forwarded", confirmation, emailPDF)
	m.expect("SELECT count(*) FROM booking_email_deliveries WHERE original IS NULL", 2)
	m.expect("SELECT count(*) FROM booking_email_notices WHERE kind='reservation' AND stay_id IS NOT NULL AND event_id IS NOT NULL", 1)
	m.expect("SELECT count(*) FROM booking_email_files", 1)
	m.expect("SELECT count(*) FROM booking_sync_events", 1)
	api := sampleObservation(1)
	m.stage(m.connection, integration.OfficialAPI, api)
	api.State = "blocked"
	m.stage(m.connection, integration.Calendar, api)
	m.check(runBookingSync(t.Context(), m.db, time.Now().UTC()))
	m.expect("SELECT count(*) FROM booking_sync_stays", 1)
	m.expect("SELECT count(*) FROM booking_sync_events WHERE stay_id IS NOT NULL", 3)
	m.expect("SELECT count(DISTINCT stay_id) FROM booking_sync_events", 1)
	m.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
	v := m.command(nil)
	if v.Bearer != "" || len(v.Deliveries) != 2 || len(v.Deliveries[0].Files) != 1 {
		t.Fatalf("history %+v", v.Deliveries)
	}
	path := m.path + "/files/" + v.Deliveries[0].Files[0]
	file := m.do("GET", path, nil, m.adminKey, nil, 200)
	if file.Body.String() != emailPDF || !strings.Contains(file.Header().Get("Cache-Control"), "no-store") || file.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("expected a private download")
	}
	owner := workspaceTestSignIn(t, m.do, m.password)("ines@example.test")
	m.do("GET", path, nil, owner, nil, 404)
	m.do("GET", m.path, nil, owner, nil, 404)
	villa := m.connect(villaID, "Villa Jacaranda")
	m.do("GET", strings.Replace(path, m.connection, villa, 1), nil, m.adminKey, nil, 404)
	_, err := m.db.Exec(t.Context(), "DELETE FROM property_members WHERE user_id=$1 AND property_id=$2", m.admin, casaID)
	m.check(err)
	m.do("GET", path, nil, m.adminKey, nil, 404)
	m.do("POST", m.endpoint, fixtureEmail("revoked", confirmation, ""), m.bearer, m.relay, 401)
}

func TestBookingEmailChangesAndReview(t *testing.T) {
	m := setupMail(t)
	change := strings.NewReplacer("confirmation", "change", "Revision: 1", "Revision: 2", "05-05", "05-07").Replace(confirmation)
	cancel := strings.NewReplacer("change", "cancellation", "Revision: 2", "Revision: 3").Replace(change)
	m.send("change", change, "")
	m.send("cancel", cancel, "")
	m.send("old", confirmation, "")
	m.send("again", cancel, "")
	m.expect("SELECT count(*) FROM booking_sync_stays WHERE state='cancelled' AND revision=3 AND departure='2027-05-07'", 1)
	m.expect("SELECT count(*) FROM booking_sync_events WHERE result='stale'", 1)
	m.send("unknown", "Guest secret: guest@example.test", "")
	m.send("bad-file", confirmation, "<html>Untrusted content</html>")
	m.send("ambiguous", confirmation+"Reservation: Villa-Jacaranda\n", "")
	m.send("wrong-unit", strings.NewReplacer("Revision: 1", "Revision: 4", "Unit: room", "Unit: other").Replace(confirmation), emailPDF)
	m.expect("SELECT count(*) FROM booking_email_deliveries WHERE outcome='review' AND original IS NOT NULL", 4)
	m.expect("SELECT count(*) FROM booking_email_files", 0)
	m.expect("SELECT count(*) FROM booking_sync_stays WHERE state='cancelled' AND revision=3", 1)
	v := m.do("GET", m.path, nil, m.adminKey, m.headers, 200).Body.String()
	for _, secret := range []string{"guest@example.test", "Untrusted content", "Villa-Jacaranda", emailPDF} {
		if strings.Contains(v, secret) {
			t.Fatal("review exposed raw email")
		}
	}
}

func TestBookingEmailNoticesAndReprocessing(t *testing.T) {
	m := setupMail(t)
	template := "Reservation: ABC\nListing: listing\nUnit: room\nRevision: 1\nRecord: one\nNotification: "
	m.send("inquiry", template+"message\nText: Directions please", emailPDF)
	v := m.command(nil)
	if len(v.Deliveries) != 1 || v.Deliveries[0].Outcome != "review" || len(v.Deliveries[0].Files) != 0 {
		t.Fatal(v.Deliveries)
	}
	m.send("confirmation", confirmation, "")
	retry := map[string]string{"action": "retry", "delivery": v.Deliveries[0].ID}
	m.command(retry)
	m.do("POST", m.path, retry, m.adminKey, m.headers, 404)
	m.send("guest-copy", template+"message\nText: Directions please", emailPDF)
	m.send("damage", template+"claim\nText: Damage notice\nAmount: 101.45\nCurrency: USD", "")
	m.send("payout", template+"payout\nAmount: 82.34\nCurrency: DOP", "")
	for _, kind := range []string{"message", "claim", "payout"} {
		m.expect("SELECT count(*) FROM booking_email_notices WHERE kind=$1 AND stay_id IS NOT NULL", 1, kind)
	}
	m.expect("SELECT count(*) FROM booking_email_deliveries WHERE attempts=2 AND original IS NULL", 1)
	m.expect("SELECT count(*) FROM booking_email_files", 1)
	m.expect("SELECT (details->>'Amount')::int FROM booking_email_notices WHERE kind='payout'", 8234)
	m.expect("SELECT count(*) FROM finance_journal", 0)
	m.expect("SELECT count(*) FROM finance_outbox", 0)
	m.expect("SELECT count(*) FROM booking_outbox WHERE operation<>'event.acknowledge'", 0)
}

func TestBookingEmailAuthorization(t *testing.T) {
	m := setupMail(t)
	raw := fixtureEmail("test", confirmation, "")
	m.do("POST", m.endpoint, raw, token(), m.relay, 401)
	m.do("POST", m.endpoint, raw, m.bearer, map[string]string{"Content-Type": "message/rfc822"}, 401)
	m.do("POST", m.endpoint, bytes.Replace(raw, []byte(mailSender), []byte("other@example.test"), 1), m.bearer, m.relay, 400)
	v := m.command(map[string]string{"action": "rotate", "sender": mailSender})
	m.do("POST", m.endpoint, raw, m.bearer, m.relay, 401)
	m.do("POST", m.endpoint, raw, v.Bearer, m.relay, 202)
	m.do("POST", m.endpoint, fixtureEmail("test", "different", ""), v.Bearer, m.relay, 409)
	c := bookingChange{ConnectionID: m.connection, Action: "revoke", Revision: 5, Method: integration.Email}
	m.do("POST", "/api/v1/booking/accounts", c, m.adminKey, m.headers, 200)
	m.do("POST", m.endpoint, raw, v.Bearer, m.relay, 401)
	c.Action, c.Revision = "authorize", 6
	m.do("POST", "/api/v1/booking/accounts", c, m.adminKey, m.headers, 200)
	m.do("POST", m.endpoint, raw, v.Bearer, m.relay, 401)
	m.expect("SELECT count(*) FROM booking_email_deliveries", 1)
}

func TestBookingEmailAmbiguousReferenceAndHistory(t *testing.T) {
	m := setupMail(t)
	m.send("confirmed", confirmation, "")
	m.send("claim", "Notification: claim\nReservation: ABC\nRecord: case\nListing: listing\nUnit: room\nRevision: 1\nText: Cleaning", "")
	// A new revision pointing at an unrelated reservation must not move
	// the existing case or expose its attachment.
	m.send("second", strings.Replace(confirmation, "ABC", "XYZ", 1), "")
	m.send("ambiguous", "Notification: claim\nReservation: XYZ\nRecord: case\nListing: listing\nUnit: room\nRevision: 2\nText: Cleaning", emailPDF)
	m.expect("SELECT count(*) FROM booking_email_notices WHERE kind='claim'", 1)
	m.expect("SELECT count(*) FROM booking_email_files", 0)
	m.expect("SELECT count(*) FROM booking_email_deliveries WHERE outcome='review'", 1)
	for i := 0; i < 47; i++ {
		m.send(fmt.Sprintf("copy-%d", i), confirmation, "")
	}
	v := m.command(nil)
	if !v.More || len(v.Deliveries) != 50 || v.Deliveries[0].Outcome != "review" {
		t.Fatal("review must be discoverable")
	}
	m.path += "?offset=50"
	v = m.command(nil)
	if v.More || len(v.Deliveries) != 1 || v.Offset != 50 {
		t.Fatal("missing last page")
	}
}

func TestBookingEmailLimits(t *testing.T) {
	m := setupMail(t)
	m.do("POST", m.endpoint, bytes.Repeat([]byte("a"), emailLimit+1), m.bearer, m.relay, 413)
	headers := append([]byte("Subject: "+strings.Repeat("a", 64<<10)+"\r\n"), fixtureEmail("headers", confirmation, "")...)
	m.do("POST", m.endpoint, headers, m.bearer, m.relay, 400)
	m.send("text", confirmation+strings.Repeat(" ", 16<<10), "")
	m.expect("SELECT count(*) FROM booking_email_deliveries WHERE outcome='review'", 1)
	m.expect("SELECT count(*) FROM booking_sync_stays", 0)
}
