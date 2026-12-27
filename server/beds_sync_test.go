package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

func bedsResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}
func bedsResult(more bool, rows ...bedsBooking) *http.Response {
	if rows == nil {
		rows = []bedsBooking{}
	}
	data, _ := json.Marshal(rows)
	return bedsResponse(200, fmt.Sprintf(`{"success":true,"pages":{"nextPageExists":%v,"nextPageLink":"https://example.test/not-trusted"},"data":%s}`, more, data))
}
func bedsStay(channel string) bedsBooking {
	return bedsBooking{ID: 7, PropertyID: 61, RoomID: 62, UnitID: 1, RoomQty: 1, OfferID: 1, Channel: channel, APIReference: "ABC",
		Arrival: "2096-05-01", Departure: "2096-05-05", ModifiedTime: "2026-05-01T00:01:00Z", Status: "new"}
}
func bedsFake(t *testing.T, c bedsBinding, handle func(*http.Request) *http.Response) *int {
	t.Helper()
	old := calendarClient
	bedsTokens.Clear()
	t.Cleanup(func() { calendarClient = old; bedsTokens.Clear() })
	calls := 0
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "api.beds24.com" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected destination or credential")
		}
		if r.URL.Path == "/v2/authentication/token" {
			if r.Header.Get("refreshToken") != c.RefreshToken || c.RefreshToken == "" {
				t.Fatal("missing refresh token")
			}
			return bedsResponse(200, `{"token":"short","expiresIn":3600}`), nil
		}
		if tok := r.Header.Get("token"); tok == "" || tok != "short" && tok != c.Token || r.Header.Get("refreshToken") != "" {
			t.Fatal("wrong authentication")
		}
		if r.URL.Path == "/v2/authentication/details" {
			return bedsResponse(200, `{"validToken":true,"token":{"ownerId":60,"onlyPropertyId":61,"scopes":["read:bookings","read:inventory","write:inventory"]}}`), nil
		}
		q := r.URL.Query()
		if r.Method == "GET" && (q.Get("propertyId") != "61" || q.Get("roomId") != "62") {
			t.Fatal("wrong property or room")
		}
		if r.URL.Path == "/v2/bookings" && (!slices.Contains(q["status"], "cancelled") || q.Get("channel") != c.channel()) {
			t.Fatal("missing channel or cancellation filter")
		}
		return handle(r), nil
	})}
	return &calls
}
func TestBedsThreeSources(t *testing.T) {
	for _, replay := range []bool{false, true} {
		t.Run(fmt.Sprint("replay=", replay), func(t *testing.T) {
			ctx := t.Context()
			h := newHostForChannel(t, casaID, "Casa Maré", b.BookingCom)
			ops := operationsFixture{syncFixture: h.syncFixture, id: h.account.ID, property: h.property}
			ops.configure("automatic", "inspector@example.test")
			c := enableTestBeds(t, h, sampleBedsBinding())
			now := time.Now().UTC().Add(time.Minute)
			stay := bedsStay("booking")
			missing := false
			calls := bedsFake(t, c, func(r *http.Request) *http.Response {
				if r.URL.Path != "/v2/bookings" {
					t.Fatal("unexpected write")
				}
				if missing {
					return bedsResult(false)
				}
				return bedsResult(false, stay)
			})
			hook := func(v bedsBooking, key string, status int) {
				h.do("POST", "/api/v1/booking/beds24/"+h.mapping+"/webhook", map[string]any{"booking": v, "action": "cancelled", "guestName": "private"}, key, nil, status)
			}
			hook(stay, "incorrect", 401)
			for _, bad := range []func(*bedsBooking){func(v *bedsBooking) { v.PropertyID++ }, func(v *bedsBooking) { v.RoomID++ }, func(v *bedsBooking) { v.UnitID++ }, func(v *bedsBooking) { v.OfferID++ }, func(v *bedsBooking) { v.Channel = "airbnb" }} {
				v := stay
				bad(&v)
				hook(v, c.WebhookSecret, 401)
			}
			notice := stay
			notice.Status = "cancelled"
			hook(notice, c.WebhookSecret, 202)
			hook(notice, c.WebhookSecret, 202)
			if *calls != 0 {
				t.Fatal("webhook made an inline paid request")
			}
			h.expect("SELECT count(*) FROM beds_deliveries", 1)
			h.expect("SELECT count(*) FROM booking_guarded_dates WHERE arrival='2096-05-01'", 1)
			h.expect("SELECT count(*) FROM booking_sync_stays", 0)
			h.check(runBeds(ctx, h.db, now))
			h.expect("SELECT count(*) FROM beds_deliveries WHERE resolved_at IS NOT NULL", 1)
			h.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
			h.send("reservation", bookingComMail)
			h.check(runCalendars(ctx, h.db, now, func(context.Context, string) ([]byte, error) {
				return []byte(calendarHeader + calendarEntry("one", 1, 1, 5, "X-REVE-RESERVATION-ID:ABC\r\n") + calendarEnd), nil
			}))
			ops.sweep("2096-03-01T10:00:00Z")
			if replay {
				db, err := pgxpool.NewWithConfig(ctx, h.db.Config())
				h.check(err)
				defer db.Close()
				hook(notice, c.WebhookSecret, 202)
				h.check(runBeds(ctx, db, now.Add(recoveryInterval)))
				ops.sweep("2096-03-01T10:00:00Z")
			}
			h.expect("SELECT count(*) FROM booking_sync_stays", 1)
			h.expect("SELECT count(*) FROM booking_reservation_events", 1)
			h.expect("SELECT count(*) FROM reservation_jobs", 7)
			h.expect("SELECT count(*) FROM booking_current_sources WHERE reference='ABC' AND mapping_id=$1", 3, h.mapping)
			h.expect("SELECT count(*) FROM beds_event_refs WHERE rate_plan='standard' AND booking=7", 1)
			h.check(runBookingReconciliation(ctx, h.db, now, "", ""))
			h.expect("SELECT count(*) FROM booking_reconciliation_checks WHERE findings='[]'", 1)
			missing = true
			next := now.Add(24 * time.Hour)
			h.check(runBeds(ctx, h.db, next))
			h.check(runBookingReconciliation(ctx, h.db, next, "", ""))
			h.expect(`SELECT count(*) FROM booking_reconciliation_checks WHERE findings @> '[{"source":"beds24","reason":"missing"}]'`, 1)
			h.expect("SELECT count(*) FROM booking_unit_protections WHERE reason='comparison' AND verified_at IS NULL AND arrival='2096-05-01' AND mapping_id=$1", 1, h.mapping)
			h.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
		})
	}
}

func TestBedsAirbnbRecovery(t *testing.T) {
	ctx := t.Context()
	h := newHostFixture(t, villaID, "Villa Jacaranda")
	config := sampleBedsBinding()
	config.Scopes = []b.Operation{b.OpReservations}
	config.Token, config.RefreshToken = "test-secret-read-only", ""
	c := enableTestBeds(t, h, config)
	now := time.Now().UTC().Add(time.Minute)
	stay := bedsStay("airbnb")
	delta, full := 0, 0
	through := ""
	calls := bedsFake(t, c, func(r *http.Request) *http.Response {
		q := r.URL.Query()
		if q.Get("departureFrom") != "" {
			full++
			return bedsResult(false, stay)
		}
		delta++
		if q.Get("modifiedFrom") == "" {
			t.Fatal("no recovery cursor")
		}
		switch delta {
		case 1:
			through = q.Get("modifiedTo")
			res := bedsResult(true, stay)
			res.Header.Set("X-FiveMinCreditLimit-Remaining", "0")
			res.Header.Set("X-FiveMinCreditLimit-ResetsIn", "120")
			return res
		case 2:
			if q.Get("page") != "2" || q.Get("modifiedTo") != through {
				t.Fatal("did not resume the interrupted window")
			}
			return bedsResult(false)
		case 3:
			if q.Get("page") != "1" {
				t.Fatal("cursor not reset")
			}
			stay.ModifiedTime = "2026-05-01T00:03:00Z"
			stay.Departure = "2096-05-06"
			return bedsResult(false, stay)
		case 4:
			res := bedsResponse(429, "")
			res.Header.Set("Retry-After", "240")
			return res
		default:
			return bedsResponse(403, "")
		}
	})
	h.check(runBeds(ctx, h.db, now))
	h.expect("SELECT page FROM beds_scans WHERE NOT full_scan", 2)
	before := *calls
	h.check(runBeds(ctx, h.db, now.Add(time.Minute)))
	if *calls != before || full != 0 {
		t.Fatal("quota did not stop the independent full scan")
	}
	db, err := pgxpool.NewWithConfig(ctx, h.db.Config())
	h.check(err)
	defer db.Close()
	h.check(runBeds(ctx, db, now.Add(2*time.Minute)))
	if delta != 2 || full != 1 {
		t.Fatal("lost independent cursors")
	}
	h.expect("SELECT count(*) FROM beds_scans WHERE NOT failed AND completed_through IS NOT NULL", 2)
	h.check(runBeds(ctx, db, now.Add(4*time.Minute)))
	if delta != 2 {
		t.Fatal("premature incremental poll")
	}
	h.check(runBeds(ctx, db, now.Add(5*time.Minute)))
	h.expect("SELECT count(*) FROM booking_sync_stays WHERE departure='2096-05-06' AND state='confirmed'", 1)
	h.expect("SELECT count(*) FROM beds_event_refs", 2)
	h.check(runBeds(ctx, db, now.Add(10*time.Minute)))
	before = *calls
	h.check(runBeds(ctx, db, now.Add(13*time.Minute)))
	if *calls != before {
		t.Fatal("ignored Retry-After")
	}
	h.check(runBeds(ctx, db, now.Add(14*time.Minute)))
	h.expect("SELECT count(*) FROM beds_consents WHERE enabled", 0)
	before = *calls
	h.check(runBeds(ctx, db, now.Add(time.Hour)))
	if *calls != before {
		t.Fatal("revoked connector issued more requests")
	}
}

func TestBedsClosures(t *testing.T) {
	for _, uncertain := range []bool{true, false} {
		t.Run(fmt.Sprint("uncertain=", uncertain), func(t *testing.T) {
			ctx := t.Context()
			h := newHostFixture(t, villaID, "Villa Jacaranda")
			c := enableTestBeds(t, h, sampleBedsBinding())
			now := time.Now().UTC().Add(time.Minute)
			var night string
			h.check(h.db.QueryRow(ctx, `INSERT INTO booking_sync_stays(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
   VALUES($1,$2,'manual:closure','availability.read',1,current_date+2,current_date+3,'blocked') RETURNING arrival::text`, c.Connection, c.Unit).Scan(&night))
			writes := 0
			calls := bedsFake(t, c, func(r *http.Request) *http.Response {
				if r.URL.Path == "/v2/bookings" {
					return bedsResult(false)
				}
				if r.URL.Path != "/v2/inventory/rooms/calendar" {
					t.Fatal("unexpected operation")
				}
				if r.Method == "POST" {
					writes++
					payload, err := io.ReadAll(r.Body)
					h.check(err)
					if string(payload) != fmt.Sprintf(`[{"calendar":[{"from":"%s","override":"blackout","to":"%s"}],"roomId":62}]`, night, night) {
						t.Fatalf("unexpected closure %s", payload)
					}
					return bedsResponse(200, `[{"success":true}]`)
				}
				override, room := "none", 62
				if writes > 0 {
					override = "blackout"
					if uncertain {
						room++
					}
				}
				if r.URL.Query().Get("startDate") != night || r.URL.Query().Get("endDate") != night {
					t.Fatal("wrong receipt night")
				}
				return bedsResponse(200, fmt.Sprintf(`{"success":true,"data":[{"propertyId":61,"roomId":%d,"calendar":[{"from":"%s","to":"%s","override":"%s"}]}]}`, room, night, night, override))
			})
			h.check(runBeds(ctx, h.db, now))
			h.check(runBeds(ctx, h.db, now.Add(recoveryInterval)))
			if writes != 1 {
				t.Fatal("expected exactly one dispatch", writes)
			}
			if uncertain {
				h.expect("SELECT count(*) FROM booking_host_actions WHERE checked_at IS NULL", 1)
				h.expect("SELECT count(*) FROM booking_closure_verifications", 0)
				h.expect("SELECT count(*) FROM booking_guarded_dates WHERE arrival=$1", 2, night)
			} else {
				h.expect("SELECT count(*) FROM booking_host_actions WHERE checked_at IS NULL AND fields ? 'bedsReceipt'", 1)
				h.expect("SELECT count(*) FROM booking_closure_verifications WHERE night=$1", 0, night)
				h.expect("SELECT count(*) FROM booking_inventory_observations WHERE value='0' AND verification_id IS NOT NULL", 0)
				h.expect("SELECT count(*) FROM booking_unit_protections WHERE reason='closure' AND verified_at IS NULL AND arrival=$1", 1, night)
			}
			in := testBedsDecision(h, testBedsView(h, nil, 200))
			testBedsView(h, &in, 200)
			before := *calls
			h.check(runBeds(ctx, h.db, now.Add(time.Hour)))
			if *calls != before {
				t.Fatal("dispatch after disable")
			}
			h.send("free", hostBooking)
			h.check(runCalendars(ctx, h.db, now, func(context.Context, string) ([]byte, error) {
				return []byte(calendarHeader + calendarEntry("free", 1, 1, 4, "X-REVE-RESERVATION-ID:ABC\r\n") + calendarEnd), nil
			}))
			h.expect("SELECT count(*) FROM booking_current_sources WHERE method IN ('email','calendar') AND reference='ABC'", 2)
			if uncertain {
				h.expect("SELECT count(*) FROM booking_guarded_dates WHERE arrival=$1", 2, night)
			}
			// A channel dashboard readback remains possible even with Beds24 off.
			h.binding.Nightly = map[string]nightlyGrant{h.mapping: {Manual: []b.Operation{b.OpBlock}}}
			h.bind()
			var operation string
			h.check(h.db.QueryRow(ctx, "SELECT id FROM booking_host_actions WHERE fields ? 'bedsVersion'").Scan(&operation))
			verified := inventoryChange{Action: "readback", Mapping: c.Mapping, Listing: c.Listing, Room: c.Room, Field: "remaining", ID: operation, Value: "0", Evidence: "manual-OTA-receipt"}
			h.do("POST", "/api/v1/properties/"+c.Property+"/inventory?unitId="+c.Unit+"&night="+night, verified, h.manager, h.headers, 200)
			h.expect("SELECT count(*) FROM booking_closure_verifications WHERE night=$1", 1, night)
			h.check(runBookingReconciliation(ctx, h.db, now.Add(time.Hour), c.Admin, c.Connection))
			h.expect("SELECT count(*) FROM booking_unit_protections WHERE reason IN ('receipt','closure') AND arrival=$1 AND verified_at IS NULL", 0, night)
			if *calls != before {
				t.Fatal("paid traffic during manual resolution")
			}
		})
	}
}

func TestBedsManagerGrants(t *testing.T) {
	for _, provider := range []b.Channel{b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(provider), func(t *testing.T) {
			h := newHostForChannel(t, villaID, "Villa Jacaranda", provider)
			cfg := sampleBedsBinding()
			cfg.Scopes = []b.Operation{b.OpReservations}
			cfg = testBedsConfig(h, cfg)
			writeTestBeds(t, cfg)
			stay := bedsStay(string(provider))
			stay.Departure = "2096-05-04"
			calls := bedsFake(t, cfg, func(*http.Request) *http.Response { return bedsResult(false, stay) })
			ctx := t.Context()
			now := time.Now().UTC().Add(time.Minute)
			if testBedsView(h, nil, 200).Offer != nil {
				t.Fatal("unsupported route available")
			}
			h.check(runBeds(ctx, h.db, now))
			if *calls != 0 {
				t.Fatal("unapproved dispatch")
			}
			var notice string
			switch provider {
			case b.Vrbo:
				v := h.binding.Vrbo[h.mapping]
				v.Manager, v.ManagerScopes = "beds24", cfg.Scopes
				h.binding.Vrbo[h.mapping] = v
				notice = vrboBooking
			case b.Expedia:
				v := h.binding.Expedia[h.mapping]
				v.Manager, v.ManagerScopes = "beds24", cfg.Scopes
				h.binding.Expedia[h.mapping] = v
				notice = expediaMail
			case b.Agoda:
				v := h.binding.Agoda[h.mapping]
				v.Manager, v.ManagerScopes = "beds24", cfg.Scopes
				h.binding.Agoda[h.mapping] = v
				notice = agodaMail
			}
			h.bind()
			c := enableTestBeds(t, h, cfg)
			h.check(runBeds(ctx, h.db, now))
			h.send("confirmed", notice)
			h.expect("SELECT count(*) FROM booking_current_sources WHERE reference='ABC' AND mapping_id=$1", 2, h.mapping)
			h.expect("SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'", 1)
			before := *calls
			c.Offer.Version = "changed"
			writeTestBeds(t, c)
			h.check(runBeds(ctx, h.db, now.Add(recoveryInterval)))
			h.expect("SELECT count(*) FROM beds_consents WHERE enabled", 0)
			if *calls != before {
				t.Fatal("traffic under stale terms")
			}
		})
	}
	if (bedsBinding{Account: b.BookingAccount{Channel: b.Direct}}).channel() != "" {
		t.Fatal("Direct cannot be routed to Beds24")
	}
}

func TestBedsWrongOwner(t *testing.T) {
	h := newHostFixture(t, casaID, "Casa Maré")
	cfg := sampleBedsBinding()
	cfg.BedsAccount++
	c := enableTestBeds(t, h, cfg)
	bedsFake(t, c, func(*http.Request) *http.Response { t.Fatal("cross-account call"); return nil })
	h.check(runBeds(t.Context(), h.db, time.Now().UTC()))
	h.expect("SELECT count(*) FROM beds_consents WHERE enabled", 0)
	h.expect("SELECT count(*) FROM beds_requests WHERE operation='GET /bookings'", 0)
}

func TestBedsInvalidPage(t *testing.T) {
	h := newHostFixture(t, casaID, "Casa Maré")
	cfg := sampleBedsBinding()
	cfg.Scopes = []b.Operation{b.OpReservations}
	c := enableTestBeds(t, h, cfg)
	ctx := t.Context()
	now := time.Now().UTC().Add(time.Minute)
	good, bad := bedsStay("airbnb"), bedsStay("booking")
	bad.ID++
	bedsFake(t, c, func(r *http.Request) *http.Response {
		if r.URL.Query().Get("page") != "1" {
			t.Fatal("advanced past failed page")
		}
		return bedsResult(false, good, bad)
	})
	h.check(runBeds(ctx, h.db, now))
	h.expect("SELECT count(*) FROM beds_scans WHERE failed AND completed_through IS NULL", 2)
	h.expect("SELECT count(*) FROM booking_unit_protections WHERE reason='stream' AND mapping_id=$1", 1, h.mapping)
	h.expect("SELECT count(*) FROM booking_sync_stays", 0)
	bad.Channel, bad.UnitID = "airbnb", 2
	h.check(runBeds(ctx, h.db, now.Add(time.Minute)))
	h.expect("SELECT count(*) FROM beds_scans WHERE failed AND page=1", 2)
	h.expect("SELECT count(*) FROM booking_sync_stays", 0)
}

func TestBedsAccountThrottle(t *testing.T) {
	ctx := t.Context()
	h := newHostFixture(t, casaID, "Casa Maré")
	cfg := sampleBedsBinding()
	cfg.HourlyLimit = 3
	c := enableTestBeds(t, h, cfg)
	now := time.Now().UTC()
	old := calendarClient
	bedsTokens.Clear()
	t.Cleanup(func() { calendarClient = old; bedsTokens.Clear() })
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	bounded, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	h.check(runBedsStep(bounded, h.db, now, c.Mapping, "delta"))
	h.expect("SELECT count(*) FROM beds_requests", 1)
	h.expect("SELECT count(*) FROM beds_quota WHERE failures=1 AND retry_at>$1", 1, now)
	other := h.connect(villaID, "Separate fixture")
	var mapping string
	h.check(h.db.QueryRow(ctx, "SELECT m.id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1", other).Scan(&mapping))
	h.check(pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
		client := bedsClient{bedsBinding: c, tx: tx, now: now}
		client.Mapping = mapping
		if client.reserve(ctx, "test") != errBedsQuota {
			t.Fatal("account backoff was bypassed on a sibling mapping")
		}
		client.now = now.Add(2 * time.Minute)
		for range 2 {
			if err := client.reserve(ctx, "test"); err != nil {
				return err
			}
		}
		if client.reserve(ctx, "test") != errBedsQuota {
			t.Fatal("rolling account cap was bypassed")
		}
		client.BedsAccount++
		return client.reserve(ctx, "test")
	}))
}

func TestBedsIndependentOverride(t *testing.T) {
	ctx := t.Context()
	h := newHostFixture(t, casaID, "Casa Maré")
	c := enableTestBeds(t, h, sampleBedsBinding())
	now := time.Now().UTC().Add(time.Minute)
	var first, second string
	h.check(h.db.QueryRow(ctx, `INSERT INTO booking_sync_stays(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
 VALUES($1,$2,'manual:lock','availability.read',1,current_date+2,current_date+4,'blocked') RETURNING arrival::text,(arrival+1)::text`, c.Connection, c.Unit).Scan(&first, &second))
	writes := 0
	bedsFake(t, c, func(r *http.Request) *http.Response {
		if r.URL.Path == "/v2/bookings" {
			return bedsResult(false)
		}
		if r.Method == "POST" {
			writes++
			data, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(data), second) || strings.Contains(string(data), first) {
				t.Fatal("wrote to an independent block")
			}
			return bedsResponse(200, `[{"success":true}]`)
		}
		night := r.URL.Query().Get("startDate")
		override := "blackout"
		if night == second && writes == 0 {
			override = "none"
		}
		return bedsResponse(200, fmt.Sprintf(`{"success":true,"data":[{"propertyId":61,"roomId":62,"calendar":[{"from":"%s","to":"%s","override":"%s"}]}]}`, night, night, override))
	})
	h.check(runBeds(ctx, h.db, now))
	h.check(runBeds(ctx, h.db, now.Add(time.Minute)))
	if writes != 1 {
		t.Fatal("later closure was starved")
	}
	h.expect("SELECT count(*) FROM booking_host_actions WHERE fields->>'arrival'=$1", 0, first)
	h.expect("SELECT count(*) FROM booking_host_actions WHERE fields->>'arrival'=$1 AND fields ? 'bedsReceipt'", 1, second)
}

func TestBedsStoppedDelivery(t *testing.T) {
	h := newHostFixture(t, casaID, "Casa Maré")
	c := enableTestBeds(t, h, sampleBedsBinding())
	stay := bedsStay("airbnb")
	h.do("POST", "/api/v1/booking/beds24/"+c.Mapping+"/webhook", map[string]any{"booking": stay}, c.WebhookSecret, nil, 202)
	disable := testBedsDecision(h, testBedsView(h, nil, 200))
	testBedsView(h, &disable, 200)
	c = enableTestBeds(t, h, c)
	bedsFake(t, c, func(r *http.Request) *http.Response {
		if r.URL.Query().Get("id") != "" {
			t.Fatal("revived a stopped delivery")
		}
		return bedsResult(false, stay)
	})
	h.check(runBeds(t.Context(), h.db, time.Now().UTC().Add(time.Minute)))
	h.expect("SELECT count(*) FROM beds_deliveries WHERE reference='ABC' AND stopped_at IS NOT NULL AND resolved_at IS NULL", 1)
}
