package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// TestHostGuideClients runs the compiled React client against two accounts
// with identical external listing, reservation and guest thread identifiers.
// Use the real intake handlers with local data and no scheduler or vendor calls.
func TestHostGuideClients(t *testing.T) {
	provider := b.Channel(os.Getenv("REVE_TEST_PROVIDER"))
	if provider == "" {
		t.Skip("set REVE_TEST_PROVIDER to run the Chrome rehearsal")
	}
	runHostClients(t, provider, false)
}

func TestBedsClients(t *testing.T) {
	if os.Getenv("REVE_BEDS_CLIENTS") != "1" {
		t.Skip("set REVE_BEDS_CLIENTS=1 for the Beds24 Chrome rehearsal")
	}
	runHostClients(t, b.BookingCom, true)
}

func runHostClients(t *testing.T, provider b.Channel, beds bool) {
	var offers []bedsBinding
	profile, ok := channel.Lookup(provider)
	if !ok || !profile.Guided() {
		t.Fatal("choose a supported host guide")
	}
	f := newSyncFixture(t)
	manager := workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
	const path = "/api/v1/booking/accounts"
	h := map[string]string{"X-Reve-Profile": f.admin}
	bindings := []bookingSourceConfig{}
	sources := map[string]string{}
	for i, pid := range []string{casaID, villaID} {
		code := []string{"Test Casa", "Test Villa"}[i]
		account := b.BookingAccount{Channel: provider, ExternalID: code}
		bindings = append(bindings, bookingSourceConfig{
			AdminID: f.admin, Account: account, Calendar: true,
			EmailSender: mailSender, EmailDomain: mailDomain, EmailRelayKey: testRelayKey,
			EmailScopes: []b.Operation{b.OpMessages, b.OpInquiries, b.OpConversations},
		})
		if provider == b.Agoda {
			bindings[i].EmailScopes = append(bindings[i].EmailScopes, b.OpAttachment)
		}
		cfg, err := json.Marshal(bindings)
		f.check(err)
		t.Setenv("REVE_BOOKING_SOURCES", string(cfg))
		var c bookingConnection
		change := func(in bookingChange) {
			var dir bookingDirectory
			in.ConnectionID = c.ID
			in.Revision = c.Revision
			decodeSchedulingResponse(t, f.do("POST", path, in, manager, h, 200), &dir)
			for _, item := range dir.Connections {
				if item.Account == account && item.Mode == "production" {
					c = item
					return
				}
			}
			t.Fatal("no production connection")
		}
		change(bookingChange{Action: "connect", Mode: "production", Account: account, Method: b.Calendar})
		change(bookingChange{Action: "authorize", Method: b.Email})
		var v emailView
		decodeSchedulingResponse(t, f.do("POST", path+"/"+c.ID+"/email", map[string]string{"action": "rotate", "sender": mailSender}, manager, h, 200), &v)
		deliver := func(origin, name, body string) {
			raw := fixtureEmail(name, body, "")
			f.do("POST", "/api/v1/booking/email/"+c.ID, raw, v.Bearer, relayEnvelope(c, v.Address, origin, raw), 202)
		}
		deliver("test", "pilot-test", "Reve forwarding test")
		// A second confirmation predates the mapping. Replay it in the
		// compiled client after checking this account's first free imports.
		deliver("verified", "held", strings.NewReplacer("2027-05", "2096-07", "ABC", "HELD").Replace(providerConfirmation(account)))
		change(bookingChange{Action: "identify", Method: b.Calendar, PropertyID: pid, Title: "Pilot " + code, UnitName: "Home", ListingID: "listing", ExternalUnitID: "room"})
		change(bookingChange{Action: "confirm", Key: c.Listings[0].Key, PropertyID: pid, NewUnit: "Guest house"})
		var mapping string
		f.check(f.db.QueryRow(t.Context(), "SELECT id FROM booking_mappings WHERE listing_key=$1", c.Listings[0].Key).Scan(&mapping))
		if beds {
			offer := testBedsConfig(&hostFixture{syncFixture: f, account: c, property: pid, mapping: mapping}, sampleBedsBinding())
			offer.BedsProperty += int64(i)
			offer.BedsRoom += int64(i)
			offer.Offer.Amount += int64(500 * i)
			offer.WebhookSecret += pid
			offers = append(offers, offer)
			writeTestBeds(t, offers...)
			// Stop each test account before the scheduler can look up its delivery.
			host := &hostFixture{syncFixture: f, base: path + "/" + c.ID, manager: manager, property: pid, mapping: mapping, headers: h}
			approve := testBedsDecision(host, testBedsView(host, nil, 200), b.OpReservations, b.OpNotifications)
			disable := testBedsDecision(host, testBedsView(host, &approve, 200))
			notification := bedsStay("booking")
			notification.RoomID, notification.PropertyID = offer.BedsRoom, offer.BedsProperty
			f.do("POST", "/api/v1/booking/beds24/"+mapping+"/webhook", map[string]any{"booking": notification}, offer.WebhookSecret, nil, 202)
			testBedsView(host, &disable, 200)
		}
		if provider == b.Airbnb || provider == b.BookingCom {
			bindings[i].GuestService = map[string][]b.Operation{mapping: {b.OpReviews, b.OpRespondToReview, b.OpClaims, b.OpSubmitClaim, b.OpRespondToClaim, b.OpClaimStatus}}
			cfg, err = json.Marshal(bindings)
			f.check(err)
			t.Setenv("REVE_BOOKING_SOURCES", string(cfg))
		}
		if provider == b.Airbnb {
			bindings[i].Nightly = map[string]nightlyGrant{mapping: {Currency: "USD", Manual: []b.Operation{b.OpUpdateRates, b.OpRates}}}
			cfg, err = json.Marshal(bindings)
			f.check(err)
			t.Setenv("REVE_BOOKING_SOURCES", string(cfg))
		}
		if provider == b.Vrbo || provider == b.Expedia || provider == b.Agoda {
			if provider == b.Agoda {
				bindings[i].Agoda = testAgodaAccess(mapping)
			} else if provider == b.Expedia {
				bindings[i].Expedia = testExpediaAccess(mapping)
				a := bindings[i].Expedia[mapping]
				variant := a.Plans[0]
				variant.Currency = "DOP"
				a.Plans = append(a.Plans, variant)
				bindings[i].Expedia[mapping] = a
			} else {
				bindings[i].Vrbo = testVrboRental(code, mapping)
			}
			cfg, err = json.Marshal(bindings)
			f.check(err)
			t.Setenv("REVE_BOOKING_SOURCES", string(cfg))
		}
		header := "Template: " + string(provider) + "/v1\nAccount: " + account.ExternalID + "\n"
		thread := "\nThread: test-thread\nAuthor: Sample\nSent-At: " + time.Now().UTC().Format(time.RFC3339) + "\nListing: listing\nUnit: room\nRevision: 1\n"
		deliver("verified", "inquiry", header+"Notification: inquiry\nRecord: msg1"+thread+"Text: Is "+code+" available?\n")
		if provider == b.Vrbo {
			deliver("verified", "pre-approved", header+"Notification: pre-approval\nRecord: msg3"+thread+"Text: Pre-approved without a hold.\n")
		}
		f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1", 0, c.ID)
		confirmation := strings.ReplaceAll(providerConfirmation(account), "2027-", "2096-")
		deliver("verified", "provider-1", confirmation)
		deliver("verified", "provider-2", confirmation)
		deliver("verified", "reply", header+"Notification: message\nRecord: msg2"+thread+reservationMailFormats[provider].reference+": ABC\nText: Thank you "+code+"!\n")
		count := 2
		if provider == b.Vrbo {
			count++
			deliver("verified", "past", header+"Listing: listing\nUnit: room\n"+vrboPast(bindings[i].Vrbo[mapping]))
		}
		f.expect("SELECT count(*) FROM guest_messages g JOIN guest_threads t ON t.id=g.thread_id WHERE t.connection_id=$1 AND t.reference='ABC'", count, c.ID)
		sources[mapping] = "https://example.test/" + mapping
		encoded, err := json.Marshal(sources)
		f.check(err)
		t.Setenv("REVE_CALENDAR_SOURCES", string(encoded))
		f.do("POST", path+"/"+c.ID+"/calendars", map[string]string{"action": "enable", "mapping": mapping}, manager, h, 200)
	}
	f.check(runCalendars(t.Context(), f.db, time.Now().UTC().Add(time.Minute), func(context.Context, string) ([]byte, error) {
		return []byte(calendarHeader + calendarEntry("linked", 1, 1, 5, "X-REVE-RESERVATION-ID:ABC\r\n") + calendarEnd), nil
	}))
	stays := 2
	if provider == b.Vrbo {
		stays = 4
	}
	f.expect("SELECT count(*) FROM booking_sync_stays", stays)
	f.expect("SELECT count(*) FROM booking_current_sources WHERE method='calendar'", 2)
	f.expect("SELECT count(*) FROM booking_current_sources WHERE method='email' AND state='confirmed'", stays)
	server := httptest.NewServer((&app{db: f.db, localHTTP: true, webDir: "../web/dist", objects: &testStore{}}).handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	script := "guide.mjs"
	if beds {
		script = "beds24.mjs"
	}
	cmd := exec.CommandContext(ctx, "node", "../scripts/owner-browser/"+script, server.URL, profile.Guide.Claims)
	cmd.Stdin = strings.NewReader(f.password)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Chrome host guide: %v\n%s", err, out)
	}
	if beds {
		f.expect("SELECT count(*) FROM beds_consents WHERE NOT enabled AND version=4", 2)
		f.expect("SELECT count(*) FROM beds_decisions WHERE actor=$1", 8, f.admin)
		f.expect("SELECT count(*) FROM beds_reviews WHERE admin_id=$1", 2, f.admin)
		f.expect("SELECT count(*) FROM beds_requests", 0)
		f.expect("SELECT count(*) FROM booking_methods WHERE revoked_at IS NULL AND method IN ('calendar','email')", 4)
		f.expect("SELECT count(*) FROM booking_sync_stays", stays)
		return
	}
	f.expect("SELECT count(*) FROM guest_case_receipts WHERE operation='claim.respond'", 2)
	f.expect("SELECT count(*) FROM guest_review_receipts", 2)
	f.expect("SELECT count(*) FROM booking_email_deliveries WHERE outcome='linked' AND attempts=2", 2)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE identity='stay:HELD' AND state='confirmed'", 2)
	f.expect("SELECT count(*) FROM booking_sync_stays", stays+2)
	f.expect("SELECT count(*) FROM booking_remap_previews", 2)
	if provider == b.Airbnb {
		f.expect("SELECT count(*) FROM booking_host_actions WHERE reply_policy->>'mode'='manual' AND outcome='verified'", 2)
		f.expect("SELECT count(*) FROM booking_host_actions WHERE night_field='rate' AND outcome='verified' AND observed_value='USD 17825'", 2)
		f.expect("SELECT count(*) FROM booking_host_actions WHERE feature=18 AND outcome='unchanged'", 2)
	}
}
