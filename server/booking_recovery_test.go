package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

func (f *policyFixture) monitor(connection string, body any, code int) bookingMonitor {
	f.t.Helper()
	method := "GET"
	if body != nil {
		method = "POST"
	}
	res := f.do(method, "/api/v1/booking/accounts/"+connection+"/sync", body, f.manager, map[string]string{"X-Reve-Profile": f.admin}, code)
	var v struct{ Monitor bookingMonitor }
	if code == 200 {
		if strings.Contains(res.Body.String(), "private-") || strings.Contains(res.Body.String(), "https://") {
			f.t.Fatal("private evidence exposed")
		}
		decodeSchedulingResponse(f.t, res, &v)
	}
	return v.Monitor
}

func TestRecoveryAirbnbAndVrbo(t *testing.T)  { testClosureRecovery(t, b.Airbnb) }
func TestExpediaClosureRecovery(t *testing.T) { testClosureRecovery(t, b.Expedia) }

func testClosureRecovery(t *testing.T, provider b.Channel) {
	type result struct{ Stays, Closures, Confirmations int }
	run := func(interrupted bool) result {
		f := newInventoryFixture(t, casaID)
		ctx := t.Context()
		exec := func(sql string, args ...any) { t.Helper(); _, err := f.db.Exec(ctx, sql, args...); f.check(err) }
		exec("UPDATE booking_connections SET channel=$1 WHERE id=$2", provider, f.id)
		f.rules(f.second, b.OpAvailability, b.OpBlock, b.OpRelease)
		var mapping string
		f.check(f.db.QueryRow(ctx, "SELECT m.id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1", f.id).Scan(&mapping))
		t.Setenv("REVE_CALENDAR_SOURCES", fmt.Sprintf(`{"%s":"https://example.test/private-feed"}`, mapping))
		headers := map[string]string{"X-Reve-Profile": f.admin}
		f.do("POST", "/api/v1/booking/accounts/"+f.id+"/calendars", map[string]string{"action": "enable", "mapping": mapping}, f.manager, headers, 200)
		now := time.Now().UTC()
		get := func(entries string) {
			t.Helper()
			exec("UPDATE booking_calendars SET refresh_after=$1 WHERE mapping_id=$2", now, mapping)
			f.check(runCalendars(ctx, f.db, now, func(context.Context, string) ([]byte, error) {
				return []byte(calendarHeader + entries + calendarEnd), nil
			}))
			f.check(runBookingSync(ctx, f.db, now))
			now = now.Add(time.Second)
		}
		e := sampleObservation(1)
		e.Arrival, e.Departure = "2096-05-01", "2096-05-02"
		f.stage(f.id, b.OfficialAPI, e)
		one := calendarEntry("private-key", 1, 1, 2, "X-REVE-RESERVATION-ID:ABC\r\nSUMMARY:private-guest\r\n")
		get(one)
		reconcile := map[string]string{"action": "reconcile"}
		if interrupted {
			get("")
			exec(`CREATE FUNCTION interrupt_write() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN RAISE EXCEPTION 'write failed'; END $$;
				CREATE TRIGGER interrupt_write BEFORE INSERT ON booking_inventory_observations FOR EACH ROW EXECUTE FUNCTION interrupt_write()`)
			if err := runInventory(ctx, f.db); err == nil || !strings.Contains(err.Error(), "write failed") {
				t.Fatal(err)
			}
			v := f.monitor(f.id, nil, 200).Units[0]
			if slices.ContainsFunc(v.Channels, func(c monitoredChannel) bool { return c.Closure == "verified" || c.Closure == "source" }) {
				t.Fatal(v.Channels)
			}
			n := f.notices()
			if len(n) != 1 || n[0].Open == 0 || n[0].UnitID != f.unit || n[0].Unacknowledged == 0 {
				t.Fatal(n)
			}
			if !v.Approval || !slices.ContainsFunc(v.Channels, func(c monitoredChannel) bool { return c.Channel == "vrbo" && c.Closure == "failed" }) {
				t.Fatal(v)
			}
			find := func(v monitoredUnit) syncAlert {
				t.Helper()
				for _, a := range v.Alerts {
					if a.Reason == "calendar" && a.Arrival == e.Arrival && slices.Contains(a.Causes, "empty") {
						return a
					}
				}
				t.Fatal(v)
				return syncAlert{}
			}
			alert := find(v)
			body := map[string]any{"action": "acknowledge", "unitId": f.unit, "alertId": alert.ID, "propertyId": villaID}
			f.monitor(f.id, body, 404)
			body["propertyId"] = casaID
			f.monitor(f.other, body, 404)
			f.monitor(f.second, body, 404)
			for range 2 {
				f.monitor(f.id, body, 200)
			}
			get("")
			db, err := pgxpool.NewWithConfig(ctx, f.db.Config())
			f.check(err)
			defer db.Close()
			f.do = workspaceTestRequester(t, (&app{db: db}).handler())
			after := find(f.monitor(f.id, nil, 200).Units[0])
			if after.ID != alert.ID || after.Acknowledged == nil {
				t.Fatal(after)
			}
			if f.monitor(f.other, nil, 200).Units[0].Approval {
				t.Fatal("unaffected property blocked")
			}
			f.expect("SELECT count(*) FROM booking_policy_history WHERE actor=$1 AND action='acknowledge'", 1, f.admin)
			body["action"] = "verify_calendar"
			body["evidence"] = "private-reference"
			f.monitor(f.id, body, 409)
			body["action"] = "retry_calendar"
			f.monitor(f.id, body, 200)
			get(one)
			body["action"] = "verify_calendar"
			snapshot := find(f.monitor(f.id, nil, 200).Units[0]).Generation
			if snapshot == 0 {
				t.Fatal("missing snapshot")
			}
			body["generation"] = snapshot
			get(one)
			f.monitor(f.id, body, 409)
			body["generation"] = find(f.monitor(f.id, nil, 200).Units[0]).Generation
			exec("UPDATE booking_calendar_snapshots SET coverage_end='2096-05-01' WHERE generation=$1", body["generation"])
			f.monitor(f.id, body, 409)
			get(one)
			body["generation"] = find(f.monitor(f.id, nil, 200).Units[0]).Generation
			delete(body, "evidence")
			f.monitor(f.id, body, 400)
			body["evidence"] = "private-reference"
			if !f.monitor(f.id, body, 200).Units[0].Approval {
				t.Fatal("verification reopened unit")
			}
			f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE verified_by=$1 AND evidence='private-reference' AND resolved_at IS NOT NULL", 1, f.admin)
			exec("DROP TRIGGER interrupt_write ON booking_inventory_observations")
			f.check(runInventory(ctx, f.db))
			f.monitor(f.second, reconcile, 200)
			if !f.monitor(f.id, reconcile, 200).Units[0].Approval {
				t.Fatal("missing email ignored")
			}
			for _, action := range []string{"revoke", "authorize"} {
				var rev int64
				f.check(f.db.QueryRow(ctx, "SELECT revision FROM booking_connections WHERE id=$1", f.id).Scan(&rev))
				f.do("POST", "/api/v1/booking/accounts", bookingChange{Action: action, Method: b.Email, Revision: rev, ConnectionID: f.id}, f.manager, headers, 200)
				if !f.monitor(f.id, reconcile, 200).Units[0].Approval {
					t.Fatal("access change falsely resolved missing email")
				}
			}
		}
		f.stage(f.id, b.Email, e)
		f.check(runBookingSync(ctx, f.db, now))
		f.check(runInventory(ctx, f.db))
		f.monitor(f.id, reconcile, 200)
		f.monitor(f.second, reconcile, 200)
		m := f.monitor(f.id, nil, 200)
		if m.Units[0].Approval {
			t.Fatal(m.Units)
		}
		if interrupted {
			n := f.notices()
			if len(n) != 1 || n[0].Open != 0 || n[0].UnitID != f.unit {
				t.Fatal(n)
			}
		}
		if interrupted && (m.Units[0].Recovered == nil || !slices.ContainsFunc(m.History, func(h recoveryEntry) bool {
			return h.Action == "recovered" && h.Before != "" && h.After != "" && h.Receipt != ""
		})) {
			t.Fatal(m)
		}
		var counts result
		f.check(f.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM booking_sync_stays WHERE state='confirmed'),
			(SELECT count(*) FROM booking_inventory_observations WHERE field='remaining' AND value='0'),
			(SELECT count(*) FROM booking_simulated_receipts)`).Scan(&counts.Stays, &counts.Closures, &counts.Confirmations))
		return counts
	}
	good, replayed := run(false), run(true)
	if good != (result{1, 1, 3}) || good != replayed {
		t.Fatal(good, replayed)
	}
}

func TestRecoveryBackfill(t *testing.T) {
	for i, ch := range []b.Channel{b.Airbnb, b.BookingCom, b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(ch), func(t *testing.T) {
			f := newPolicyFixture(t)
			account, other := f.id, f.other
			if i%2 == 1 {
				account, other = other, account
			}
			ctx := t.Context()
			_, err := f.db.Exec(ctx, "UPDATE booking_connections SET channel=$2 WHERE id=$1", account, ch)
			f.check(err)
			stream := f.stage(account, b.OfficialAPI, sampleObservation(2))
			f.check(runBookingSync(ctx, f.db, time.Now()))
			if !f.monitor(account, nil, 200).Units[0].Approval || f.monitor(other, nil, 200).Units[0].Approval {
				t.Fatal("bad gap scope")
			}
			body := map[string]any{"action": "backfill", "method": "api", "kind": b.OpReservations, "events": []bookingObservation{sampleObservation(1)}}
			f.monitor(account, body, 200)
			body["action"] = "replay"
			m := f.monitor(account, body, 200)
			if !m.Units[0].Approval {
				t.Fatal("replay bypassed reconciliation")
			}
			f.expect("SELECT count(*) FROM booking_streams WHERE id=$1 AND checkpoint=2 AND last_attempt IS NOT NULL", 1, stream.ID)
			f.expect("SELECT count(*) FROM booking_policy_history WHERE connection_id=$1 AND action IN ('backfill','replay') AND actor=$2", 2, account, f.admin)
			_, err = f.db.Exec(ctx, "UPDATE booking_methods SET revoked_at=now() WHERE method='api' AND connection_id=$1", account)
			f.check(err)
			f.monitor(account, body, 409)
			_, err = f.db.Exec(ctx, "DELETE FROM property_members WHERE user_id=$1", f.admin)
			f.check(err)
			f.monitor(account, nil, 404)
			f.monitor(account, body, 404)
		})
	}
}

func (f *policyFixture) notices() []syncNotice {
	f.t.Helper()
	var n []syncNotice
	decodeSchedulingResponse(f.t, f.do("GET", "/api/v1/booking/alerts", nil, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 200), &n)
	return n
}

func TestRecoveryNoticeMembership(t *testing.T) {
	f := newPolicyFixture(t)
	f.stage(f.id, b.OfficialAPI, sampleObservation(2))
	f.check(runBookingSync(t.Context(), f.db, time.Now()))
	f.monitor(f.id, nil, 200)
	if n := f.notices(); len(n) != 1 || n[0].Connection != f.id {
		t.Fatal(n)
	}
	_, err := f.db.Exec(t.Context(), "DELETE FROM property_members WHERE user_id=$1 AND property_id=$2", f.admin, casaID)
	f.check(err)
	if n := f.notices(); len(n) > 0 {
		t.Fatal(n)
	}
}

func TestRecoveryDirectSharedUnit(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.exec(`INSERT INTO booking_calendars(mapping_id,source_hash,last_success,refresh_after)
		SELECT m.id,$2,now()-interval '1 hour',now() FROM booking_mappings m
		JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$1`, f.external, tokenHash("private-feed"))
	v := f.monitor(f.id, nil, 200).Units[0]
	if !v.Approval || !slices.ContainsFunc(v.Channels, func(c monitoredChannel) bool { return c.Channel == "direct" && c.Closure == "local" }) {
		t.Fatal(v)
	}
	f.exec("UPDATE booking_calendars SET source_hash=NULL,refresh_after=NULL")
	for _, id := range []string{f.id, f.external} {
		if !f.monitor(id, map[string]string{"action": "reconcile"}, 200).Units[0].Approval {
			t.Fatal("pause cleared a stale feed")
		}
	}
}

func TestRecoveryMixedClosure(t *testing.T) {
	f := newInventoryFixture(t, casaID)
	for _, id := range []string{f.origin, f.second} {
		f.rules(id, b.OpAvailability, b.OpBlock, b.OpRelease)
	}
	a, bStay := sampleObservation(1), sampleObservation(1)
	a.Arrival, a.Departure = "2096-05-01", "2096-05-02"
	bStay.Arrival, bStay.Departure, bStay.Reference = "2096-05-05", "2096-05-06", "DEF"
	f.stage(f.origin, b.OfficialAPI, a)
	f.stage(f.second, b.OfficialAPI, bStay)
	f.check(runSchedules(t.Context(), f.db, time.Now()))
	channels := f.monitor(f.id, nil, 200).Units[0].Channels
	if len(channels) != 2 {
		t.Fatal(channels)
	}
	for _, c := range channels {
		if c.Receipt == "" || c.Closure != "verified" {
			t.Fatal(channels)
		}
	}
}
