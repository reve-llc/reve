package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func TestProductionSources(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	const path = "/api/v1/booking/accounts"
	h := map[string]string{"X-Reve-Profile": f.admin}
	manager := workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
	change := func(in bookingChange) bookingConnection {
		t.Helper()
		var directory bookingDirectory
		w := f.do("POST", path, in, manager, h, 200)
		if strings.Contains(w.Body.String(), "adapter-token") {
			t.Fatal("exposed credential")
		}
		decodeSchedulingResponse(t, w, &directory)
		for _, c := range directory.Connections {
			if c.Mode == "production" && (c.ID == in.ConnectionID || c.Account == in.Account) {
				return c
			}
		}
		t.Fatal("missing production account")
		return bookingConnection{}
	}
	casa := b.BookingAccount{Channel: b.Airbnb, ExternalID: "Casa Maré"}
	villa := b.BookingAccount{Channel: b.BookingCom, ExternalID: "Villa Jacaranda"}
	// Reusing the same account and unit names cannot promote simulator data.
	synthetic := f.connect(casaID, casa.ExternalID)
	var testUnit string
	f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_units WHERE property_id=$1", casaID).Scan(&testUnit))
	connect := bookingChange{Action: "connect", Mode: "production", Account: casa, Method: b.Calendar}
	t.Setenv("REVE_BOOKING_SOURCES", "[]")
	f.do("POST", path, connect, manager, h, 409)
	config, err := json.Marshal([]bookingSourceConfig{
		{AdminID: f.admin, Account: casa, Calendar: true, EmailSender: mailSender, EmailDomain: mailDomain, EmailRelayKey: testRelayKey, APIURL: "https://example.test/changes", APIToken: "adapter-token"},
		{AdminID: f.admin, Account: villa, Calendar: true, EmailSender: mailSender, EmailDomain: mailDomain, EmailRelayKey: testRelayKey},
	})
	f.check(err)
	t.Setenv("REVE_BOOKING_SOURCES", string(config))
	setup := func(account b.BookingAccount, property string) (bookingConnection, string, emailView) {
		t.Helper()
		connect.Account = account
		c := change(connect)
		c = change(bookingChange{Action: "authorize", ConnectionID: c.ID, Revision: c.Revision, Method: b.Email})
		c = change(bookingChange{Action: "identify", ConnectionID: c.ID, Revision: c.Revision, Method: b.Calendar, PropertyID: property,
			Title: account.ExternalID, UnitName: "Home", ListingID: "listing", ExternalUnitID: "room"})
		confirm := bookingChange{Action: "confirm", ConnectionID: c.ID, Key: c.Listings[0].Key, Revision: c.Revision, PropertyID: property}
		if property == casaID {
			confirm.UnitID = testUnit
			f.do("POST", path, confirm, manager, h, 404)
			confirm.UnitID = ""
		}
		confirm.NewUnit = account.ExternalID
		c = change(confirm)
		var mapping string
		f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_mappings WHERE listing_key=$1", c.Listings[0].Key).Scan(&mapping))
		var v emailView
		f.do("POST", path+"/"+c.ID+"/email", map[string]string{"action": "rotate", "sender": "wrong@example.test"}, manager, h, 409)
		decodeSchedulingResponse(t, f.do("POST", path+"/"+c.ID+"/email", map[string]string{"action": "rotate", "sender": mailSender}, manager, h, 200), &v)
		return c, mapping, v
	}
	a, mappingA, relayA := setup(casa, casaID)
	v, mappingV, relayV := setup(villa, villaID)
	f.do("POST", path, bookingChange{Action: "authorize", Mode: "synthetic", Method: b.OfficialAPI, ConnectionID: v.ID, Revision: v.Revision}, manager, h, 409)
	f.do("POST", path, bookingChange{Action: "authorize", Method: b.ChannelManager, ConnectionID: a.ID, Revision: a.Revision}, manager, h, 409)
	f.do("POST", path, bookingChange{Action: "publish_direct", PropertyID: casaID, UnitID: a.Listings[0].UnitID}, manager, h, 404)
	t.Setenv("REVE_CALENDAR_SOURCES", fmt.Sprintf(`{"%s":"https://example.test/a","%s":"https://example.test/v"}`, mappingA, mappingV))
	for _, pair := range []struct{ id, mapping string }{{a.ID, mappingA}, {v.ID, mappingV}} {
		f.do("POST", path+"/"+pair.id+"/calendars", map[string]string{"action": "enable", "mapping": pair.mapping}, manager, h, 200)
	}
	now := time.Now().UTC().Add(time.Minute)
	f.check(runCalendars(ctx, f.db, now, func(_ context.Context, u string) ([]byte, error) {
		if u == "https://example.test/a" {
			return nil, errors.New("feed unavailable")
		}
		return []byte(exampleCalendar), nil
	}))
	// Villa has no email yet. Calendar alone must protect its occupied nights.
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked' AND arrival='2027-05-03' AND departure='2027-05-06'", 1, v.ID)
	f.expect("SELECT checkpoint FROM booking_streams WHERE connection_id=$1 AND method='email'", 0, v.ID)
	send := func(id string, source emailView, status int) {
		c := a
		if id == v.ID {
			c = v
		}
		raw := fixtureEmail("first", providerConfirmation(c.Account), "")
		f.do("POST", "/api/v1/booking/email/"+id, raw, source.Bearer, relayEnvelope(c, source.Address, "verified", raw), status)
	}
	send(v.ID, relayA, 401)
	send(a.ID, relayA, 202)
	send(v.ID, relayV, 202)
	send(a.ID, relayA, 202)
	f.expect("SELECT count(*) FROM booking_calendars WHERE problem<>'' AND mapping_id=$1", 1, mappingA)
	f.expect("SELECT count(*) FROM booking_calendars WHERE last_success IS NOT NULL AND mapping_id=$1", 1, mappingV)
	f.expect("SELECT count(*) FROM booking_streams WHERE connector='production' AND method='email' AND checkpoint=1", 2)
	f.expect("SELECT count(*) FROM booking_source_receipts", 3)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1", 0, synthetic)
	f.expect("SELECT count(*) FROM booking_simulated_receipts", 0)

	f.do("POST", path, bookingChange{Action: "authorize", ConnectionID: a.ID, Revision: a.Revision, Method: b.OfficialAPI}, manager, h, 409)
	var bindings []bookingSourceConfig
	f.check(json.Unmarshal(config, &bindings))
	bindings[0].Approval = testAPIApproval(mappingA)
	config, err = json.Marshal(bindings)
	f.check(err)
	t.Setenv("REVE_BOOKING_SOURCES", string(config))
	a = change(bookingChange{Action: "authorize", ConnectionID: a.ID, Revision: a.Revision, Method: b.OfficialAPI})
	url := path + "/" + a.ID + "/sync"
	f.do("POST", url, map[string]any{"action": "publish", "method": "api", "kind": "reservation.read", "events": []bookingObservation{sampleObservation(1)}}, manager, h, 400)
	var hook struct{ WebhookID, Bearer string }
	decodeSchedulingResponse(t, f.do("POST", url, map[string]string{"action": "rotate", "method": "api", "kind": "reservation.read"}, manager, h, 200), &hook)
	interrupted := errors.New("abort before commit")
	err = pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		s, err := lockBookingStream(ctx, tx, hook.WebhookID, f.admin)
		if err != nil {
			return err
		}
		if err = stageBookingPage(ctx, tx, s, []bookingObservation{sampleObservation(1)}); err != nil {
			return err
		}
		if err = pollBookingPage(ctx, tx, s, now, false); err != nil {
			return err
		}
		return interrupted
	})
	if !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	f.expect("SELECT checkpoint FROM booking_streams WHERE id=$1", 0, hook.WebhookID)
	f.expect("SELECT count(*) FROM booking_source_receipts", 3)
	webhook := func(status int) {
		f.do("POST", "/api/v1/booking/webhooks/"+hook.WebhookID, recoveryPage{[]bookingObservation{sampleObservation(1)}}, hook.Bearer, nil, status)
	}
	webhook(202)
	webhook(202)
	var last time.Time
	f.check(f.db.QueryRow(ctx, "SELECT last_success FROM booking_streams WHERE id=$1", hook.WebhookID).Scan(&last))
	f.do("POST", url, map[string]string{"action": "replay", "method": "api", "kind": "reservation.read"}, manager, h, 200)
	f.expect("SELECT count(*) FROM booking_streams WHERE id=$1 AND last_success=$2", 1, hook.WebhookID, last)
	f.expect("SELECT count(*) FROM booking_source_receipts", 4)
	f.expect("SELECT count(*) FROM booking_sync_events WHERE stream_id=$1", 1, hook.WebhookID)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1", 1, a.ID)
	// Reopen the pool and scheduler on the same schema, as after restart.
	db, err := pgxpool.NewWithConfig(ctx, f.db.Config())
	f.check(err)
	defer db.Close()
	calls := 0
	fetch := func(_ context.Context, cfg bookingSourceConfig, pos int64, at time.Time) (recoveryPage, time.Time, error) {
		calls++
		if cfg.Account != casa || pos != 1 {
			t.Fatal("wrong recovery checkpoint")
		}
		if calls == 1 {
			return recoveryPage{}, at.Add(2 * recoveryInterval), errors.New("quota")
		}
		return recoveryPage{[]bookingObservation{sampleObservation(2)}}, at.Add(recoveryInterval), nil
	}
	f.check(runProductionSources(ctx, db, now, fetch))
	f.check(runProductionSources(ctx, db, now.Add(recoveryInterval), fetch))
	if calls != 1 {
		t.Fatal("poll ignored quota")
	}
	f.expect("SELECT poll_failures FROM booking_streams WHERE id=$1 AND checkpoint=1", 1, hook.WebhookID)
	backfill := map[string]string{"action": "backfill", "streamId": hook.WebhookID}
	f.do("POST", url, backfill, manager, h, 409)
	f.do("POST", path+"/"+v.ID+"/sync", backfill, manager, h, 404)
	f.expect("SELECT count(*) FROM booking_reconciliation_runs WHERE run_date=$1", 2, now.Format(time.DateOnly))
	f.check(runProductionSources(ctx, db, now.Add(2*recoveryInterval), fetch))
	f.expect("SELECT checkpoint FROM booking_streams WHERE id=$1 AND poll_failures=0", 2, hook.WebhookID)
	for _, action := range []string{"revoke", "authorize"} {
		a = change(bookingChange{Action: action, ConnectionID: a.ID, Revision: a.Revision, Method: b.OfficialAPI})
		webhook(401)
		send(a.ID, relayA, 202)
	}
	f.expect("SELECT checkpoint FROM booking_streams WHERE id=$1", 2, hook.WebhookID)
	f.expect("SELECT count(*) FROM booking_policy_history WHERE connection_id=$1 AND action='access'", 5, a.ID)
	f.do("GET", url, nil, manager, h, 200)
	_, err = f.db.Exec(ctx, "DELETE FROM property_members WHERE user_id=$1 AND property_id=$2", f.admin, casaID)
	f.check(err)
	f.do("GET", url, nil, manager, h, 404)
	send(a.ID, relayA, 401)
	send(v.ID, relayV, 202)
	f.check(runProductionSources(ctx, db, now.Add(time.Hour), fetch))
	if calls != 2 {
		t.Fatal("polled after lost access")
	}
}

func TestProductionRecoveryQuota(t *testing.T) {
	now := time.Now().UTC()
	original := calendarClient
	defer func() { calendarClient = original }()
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("after") != "23" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("bad recovery request")
		}
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": []string{"900"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	_, next, err := fetchRecoveryPage(t.Context(), bookingSourceConfig{APIURL: "https://example.test", APIToken: "test"}, 23, now)
	if err == nil || !next.Equal(now.Add(15*time.Minute)) {
		t.Fatal(err, next)
	}
}

func TestProductionRecoveryFairness(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	var bindings []bookingSourceConfig
	for _, channel := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Agoda, b.Expedia} {
		bindings = append(bindings, bookingSourceConfig{AdminID: f.admin, Account: b.BookingAccount{Channel: channel, ExternalID: "recovery"}, Calendar: true, APIURL: "https://example.test", APIToken: "test"})
	}
	bind := func(cfg []bookingSourceConfig) {
		data, err := json.Marshal(cfg)
		f.check(err)
		t.Setenv("REVE_BOOKING_SOURCES", string(data))
	}
	bind(bindings)
	for i, cfg := range bindings {
		profile, _ := channel.Lookup(cfg.Account.Channel)
		if profile.Guided() {
			// The optional API may only be enabled after mapping.
			manager := workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
			var c bookingConnection
			change := func(in bookingChange) {
				var d bookingDirectory
				in.ConnectionID, in.Revision = c.ID, c.Revision
				decodeSchedulingResponse(t, f.do("POST", "/api/v1/booking/accounts", in, manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &d)
				for _, v := range d.Connections {
					if v.Account == cfg.Account {
						c = v
						return
					}
				}
				t.Fatal("missing account")
			}
			change(bookingChange{Action: "connect", Mode: "production", Account: cfg.Account, Method: b.Calendar})
			change(bookingChange{Action: "identify", Method: b.Calendar, PropertyID: casaID, ListingID: "listing", ExternalUnitID: "room", Title: "Recovery", UnitName: "Home"})
			change(bookingChange{Action: "confirm", PropertyID: casaID, Key: c.Listings[0].Key, NewUnit: string(cfg.Account.Channel)})
			var mapping string
			f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_mappings WHERE listing_key=$1", c.Listings[0].Key).Scan(&mapping))
			bindings[i].Approval = testAPIApproval(mapping)
			if cfg.Account.Channel == b.Agoda {
				bindings[i].Agoda = testAgodaAccess(mapping)
			}
			if cfg.Account.Channel == b.Expedia {
				bindings[i].Expedia = testExpediaAccess(mapping)
			}
			if cfg.Account.Channel == b.Vrbo {
				bindings[i].Vrbo = testVrboRental(cfg.Account.ExternalID, mapping)
			}
			if cfg.Account.Channel == b.BookingCom {
				bindings[i].BookingCom = map[string]channel.BookingRoomAccess{mapping: testBookingRoom("room", "b-xml")}
			}
			bind(bindings)
			change(bookingChange{Action: "authorize", Method: b.OfficialAPI})
			continue
		}
		f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
			return (bookingChange{Action: "connect", Mode: "production", Account: cfg.Account, Method: b.OfficialAPI}).apply(ctx, tx, f.admin, []string{casaID})
		}))
	}
	bind(bindings[3:])
	var calls atomic.Int32
	fetch := func(_ context.Context, _ bookingSourceConfig, _ int64, at time.Time) (recoveryPage, time.Time, error) {
		calls.Add(1)
		return recoveryPage{}, at.Add(recoveryInterval), nil
	}
	now := time.Now().Add(time.Second)
	f.check(runProductionSources(ctx, f.db, now, fetch))
	f.expect("SELECT count(*) FROM booking_streams WHERE method='api' AND poll_failures=1 AND next_poll_at>$1", 3, now)
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		var unit string
		err := tx.QueryRow(ctx, `SELECT u.id FROM booking_units u JOIN booking_mappings m ON m.unit_id=u.id
			JOIN booking_listings l ON l.id=m.listing_key JOIN booking_streams s ON s.connection_id=l.connection_id
			WHERE s.method='api' AND s.poll_failures=1 LIMIT 1 FOR UPDATE OF u`).Scan(&unit)
		if err != nil {
			return err
		}
		return refreshUnitProtection(ctx, tx, unit)
	}))
	f.expect("SELECT count(*) FROM booking_unit_protections WHERE reason='stream' AND verified_at IS NULL", 1)
	if calls.Load() != 0 {
		t.Fatal("unapproved source dispatched or batch exceeded")
	}
	f.check(runProductionSources(ctx, f.db, now, fetch))
	if calls.Load() != 2 {
		t.Fatal("inaccessible sources starved healthy sources")
	}
}

func testAPIApproval(mapping string) channel.APIApproval {
	return channel.APIApproval{Program: "program-test", HostConsent: "host-test", Free: true, Scopes: []b.Operation{b.OpReservations, b.OpChanges, b.OpNotifications}, Mappings: []string{mapping}}
}

func TestRecoveryConcurrentEdit(t *testing.T) {
	f := newHostFixture(t, casaID, "Casa")
	roomAPI(f)
	ctx := t.Context()
	var id string
	f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_streams WHERE connection_id=$1 AND method='api'", f.account.ID).Scan(&id))
	now := time.Now().Add(time.Second)
	fetch := func(context.Context, bookingSourceConfig, int64, time.Time) (recoveryPage, time.Time, error) {
		f.change(bookingChange{Action: "discover", Method: b.Calendar}, 200)
		return recoveryPage{}, now.Add(time.Hour), errors.New("quota")
	}
	f.check(pollRecovery(ctx, f.db, id, now, fetch, "", ""))
	f.expect("SELECT count(*) FROM booking_streams WHERE id=$1 AND next_poll_at=$2 AND poll_failures=1", 1, id, now.Add(time.Hour))
	stale := func(context.Context, bookingSourceConfig, int64, time.Time) (recoveryPage, time.Time, error) {
		f.change(bookingChange{Action: "discover", Method: b.Calendar}, 200)
		return recoveryPage{[]bookingObservation{sampleObservation(1)}}, now.Add(2 * time.Hour), nil
	}
	f.check(pollRecovery(ctx, f.db, id, now.Add(time.Hour), stale, "", ""))
	f.expect("SELECT count(*) FROM booking_sync_events WHERE stream_id=$1", 0, id)
}
