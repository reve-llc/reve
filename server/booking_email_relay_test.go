package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

const mailDomain = "relay.example.test"
const testRelayKey = "test-only-relay-12345678901234567890"

func relayEnvelope(c bookingConnection, address, origin string, raw []byte) map[string]string {
	mac := hmac.New(sha256.New, []byte(testRelayKey))
	fmt.Fprintf(mac, "reve-mail-v1\n%s\n%s\n%s\n%s\n%s\n%s\n", c.ID, c.Account.Channel, c.Account.ExternalID, address, mailSender, origin)
	mac.Write(raw)
	return map[string]string{"Content-Type": "message/rfc822", "X-Reve-Verified-From": mailSender,
		"X-Reve-Recipient": address, "X-Reve-Origin": origin, "X-Reve-Signature": hex.EncodeToString(mac.Sum(nil))}
}

func providerConfirmation(account b.BookingAccount) string {
	label := map[b.Channel]string{
		b.Airbnb: "Confirmation code", b.BookingCom: "Reservation number", b.Vrbo: "Reservation ID", b.Expedia: "Itinerary number", b.Agoda: "Booking ID",
	}[account.Channel]
	body := strings.Replace(confirmation, "Reservation:", label+":", 1)
	switch account.Channel {
	case b.Airbnb, b.Vrbo, b.Agoda:
		body = strings.NewReplacer("Arrival:", "Check-in:", "Departure:", "Check-out:").Replace(body)
	}
	return fmt.Sprintf("Template: %s/v1\nAccount: %s\n%s", account.Channel, account.ExternalID, body)
}

// Exercise the production intake boundary entirely with local relay fixtures.
func TestVerifiedBookingEmail(t *testing.T) {
	for i, channel := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(channel), func(t *testing.T) {
			f := newSyncFixture(t)
			ctx := t.Context()
			account := b.BookingAccount{Channel: channel, ExternalID: "Casa Maré"}
			property := casaID
			if i%2 == 1 {
				property, account.ExternalID = villaID, "Villa Jacaranda"
			}
			cfg := bookingSourceConfig{AdminID: f.admin, Account: account, EmailDomain: mailDomain, EmailSender: mailSender}
			bind := func() {
				config, err := json.Marshal([]bookingSourceConfig{cfg})
				f.check(err)
				t.Setenv("REVE_BOOKING_SOURCES", string(config))
			}
			bind()
			const path = "/api/v1/booking/accounts"
			headers := map[string]string{"X-Reve-Profile": f.admin}
			manager := workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
			connect := bookingChange{Action: "connect", Mode: "production", Account: account, Method: b.Email}
			f.do("POST", path, connect, manager, headers, 409)
			cfg.EmailRelayKey = testRelayKey
			bind()
			change := func(in bookingChange) bookingConnection {
				t.Helper()
				var directory bookingDirectory
				decodeSchedulingResponse(t, f.do("POST", path, in, manager, headers, 200), &directory)
				return directory.Connections[0]
			}
			c := change(connect)
			f.do("POST", path, bookingChange{Action: "authorize", Method: b.OfficialAPI, ConnectionID: c.ID, Revision: c.Revision}, manager, headers, 409)
			m := &mailFixture{syncFixture: f, connection: c.ID, path: path + "/" + c.ID + "/email", endpoint: "/api/v1/booking/email/" + c.ID, adminKey: manager, headers: headers}
			rotate := map[string]string{"action": "rotate", "sender": mailSender}
			source := m.command(rotate)
			if !strings.HasSuffix(source.Address, "@"+mailDomain) || source.TestedAt != nil || source.VerifiedAt != nil || source.ApprovedSender != mailSender {
				t.Fatal("bad initial relay settings")
			}
			send := func(id, origin, body string) {
				t.Helper()
				raw := fixtureEmail(id, body, "")
				f.do("POST", m.endpoint, raw, source.Bearer, relayEnvelope(c, source.Address, origin, raw), 202)
			}
			body := providerConfirmation(account)
			send("bad-test", "test", body)
			if v := m.command(nil); v.Problem == "" || v.TestedAt != nil {
				t.Fatal("test accepted reservation payload")
			}
			send("test", "test", "Reve forwarding test")
			if v := m.command(nil); v.Problem != "" || v.TestedAt == nil || v.VerifiedAt != nil || v.Bearer != "" {
				t.Fatal("incorrect test status")
			}
			raw := fixtureEmail("original", body, "")
			valid := relayEnvelope(c, source.Address, "verified", raw)
			f.do("POST", m.endpoint, append(raw, ' '), source.Bearer, valid, 401)
			wrong := c
			wrong.Account.ExternalID = "unrelated"
			f.do("POST", m.endpoint, raw, source.Bearer, relayEnvelope(wrong, source.Address, "verified", raw), 401)
			f.do("POST", m.endpoint, raw, source.Bearer, relayEnvelope(c, "other@"+mailDomain, "verified", raw), 401)
			delete(valid, "X-Reve-Signature")
			f.do("POST", m.endpoint, raw, source.Bearer, valid, 401)
			f.expect("SELECT count(*) FROM booking_email_deliveries", 0)

			// The first import waits for mapping. A second provider record with
			// the same dates then takes the uninterrupted path for comparison.
			send("original", "verified", body)
			review := m.command(nil)
			if len(review.Deliveries) != 1 || !review.Deliveries[0].Retryable || review.VerifiedAt == nil {
				t.Fatal("missing mapping review")
			}
			f.expect("SELECT checkpoint FROM booking_streams WHERE method='email'", 0)
			c = change(bookingChange{Action: "identify", ConnectionID: c.ID, Revision: c.Revision, Method: b.Email, PropertyID: property, Title: account.ExternalID, UnitName: "Home", ListingID: "listing", ExternalUnitID: "room"})
			c = change(bookingChange{Action: "confirm", ConnectionID: c.ID, Revision: c.Revision, PropertyID: property, Key: c.Listings[0].Key, NewUnit: "Home"})
			if channel == b.Vrbo || channel == b.Expedia || channel == b.Agoda {
				var mapping string
				f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_mappings WHERE listing_key=$1", c.Listings[0].Key).Scan(&mapping))
				if channel == b.Agoda {
					cfg.Agoda = testAgodaAccess(mapping)
				} else if channel == b.Expedia {
					cfg.Expedia = testExpediaAccess(mapping)
				} else {
					cfg.Vrbo = testVrboRental(account.ExternalID, mapping)
				}
				bind()
			}
			retry := map[string]string{"action": "retry", "delivery": review.Deliveries[0].ID}
			m.command(retry)
			f.do("POST", m.path, retry, manager, headers, 404)
			send("original", "verified", body)
			send("copy", "verified", body)
			f.expect("SELECT count(*) FROM booking_email_deliveries WHERE original IS NULL AND parser=$1", 2, string(channel)+"/v1")
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
			f.expect("SELECT checkpoint FROM booking_streams WHERE method='email'", 1)
			withFile := fixtureEmail("direct", strings.Replace(body, "ABC", "XYZ", 1), emailPDF)
			f.do("POST", m.endpoint, withFile, source.Bearer, relayEnvelope(c, source.Address, "verified", withFile), 202)
			f.expect("SELECT count(*) FROM booking_email_files", 0)
			f.expect("SELECT count(DISTINCT (unit_id,state,arrival,departure,revision)) FROM booking_sync_stays", 1)
			f.expect("SELECT count(*) FROM booking_sync_stays", 2)

			amended := strings.NewReplacer("confirmation", "amendment", "Revision: 1", "Revision: 3", "05-05", "05-08").Replace(body)
			stale := strings.Replace(body, "Revision: 1", "Revision: 2", 1)
			cancel := strings.NewReplacer("amendment", "cancellation", "Revision: 3", "Revision: 4").Replace(amended)
			send("changed", "verified", amended)
			send("late", "verified", stale)
			send("spoof", "unverified", cancel)
			if v := m.command(nil); !strings.Contains(v.Problem, "not verified") {
				t.Fatal("missing origin warning")
			}
			send("unknown", "verified", strings.Replace(cancel, "/v1", "/v2", 1))
			send("misdirected", "verified", strings.Replace(cancel, account.ExternalID, "Other account", 1))
			send("conflict", "verified", strings.Replace(amended, "05-08", "05-06", 1))
			f.expect("SELECT count(*) FROM booking_sync_events WHERE result='stale'", 1)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC' AND state='confirmed' AND revision=3 AND departure='2027-05-08'", 1)
			f.expect("SELECT count(*) FROM booking_email_deliveries WHERE original IS NOT NULL AND outcome='review'", 3)
			f.expect("SELECT checkpoint FROM booking_streams WHERE method='email'", 4)
			send("cancel", "verified", cancel)
			f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:ABC' AND state='cancelled' AND revision=4", 1)

			old := source
			pending := m.command(nil).Deliveries[0]
			source = m.command(rotate)
			if old.Address == source.Address || source.VerifiedAt != nil || source.TestedAt != nil {
				t.Fatal("old route still active")
			}
			f.do("POST", m.path, map[string]string{"action": "retry", "delivery": pending.ID}, manager, headers, 404)
			f.do("POST", m.endpoint, raw, source.Bearer, relayEnvelope(c, old.Address, "verified", raw), 401)
			f.do("POST", m.endpoint, raw, old.Bearer, relayEnvelope(c, source.Address, "verified", raw), 401)
			f.check(expireBookingEmail(ctx, f.db, time.Now().Add(31*24*time.Hour)))
			f.expect("SELECT count(*) FROM booking_email_deliveries WHERE original IS NOT NULL", 0)
			m.command(map[string]string{"action": "revoke"})
			f.do("POST", m.endpoint, raw, source.Bearer, relayEnvelope(c, source.Address, "verified", raw), 401)
		})
	}
}
