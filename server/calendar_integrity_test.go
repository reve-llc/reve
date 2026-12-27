package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

const calendarHeader = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n"
const calendarEnd = "END:VCALENDAR\r\n"

func calendarEntry(uid string, revision, start, end int, extra string) string {
	return fmt.Sprintf("BEGIN:VEVENT\r\nUID:%s\r\nSEQUENCE:%d\r\nDTSTART;VALUE=DATE:209605%02d\r\nDTEND;VALUE=DATE:209605%02d\r\n%sEND:VEVENT\r\n", uid, revision, start, end, extra)
}

// Exercise approved account bindings and the real Admin handlers. Only the
// HTTPS reads are replaced, and no test uses a real provider destination.
func TestCalendarIntegrity(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	manager := workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
	headers := map[string]string{"X-Reve-Profile": f.admin}
	const path = "/api/v1/booking/accounts"
	var bindings []bookingSourceConfig
	sources := map[string]string{}
	type target struct{ id, mapping, url, path string }
	connect := func(channel b.Channel, property, name string) target {
		t.Helper()
		account := b.BookingAccount{Channel: channel, ExternalID: name}
		in := bookingChange{Action: "connect", Mode: "production", Account: account, Method: b.Calendar}
		f.do("POST", path, in, manager, headers, 409)
		bindings = append(bindings, bookingSourceConfig{AdminID: f.admin, Account: account, Calendar: true})
		data, err := json.Marshal(bindings)
		f.check(err)
		t.Setenv("REVE_BOOKING_SOURCES", string(data))
		f.do("POST", path, in, manager, headers, 200)
		var c target
		f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_connections WHERE channel=$1 AND external_id=$2", channel, name).Scan(&c.id))
		f.do("POST", path, bookingChange{Action: "identify", ConnectionID: c.id, Revision: 1, Method: b.Calendar, PropertyID: property, Title: name, UnitName: "Home", ListingID: "listing", ExternalUnitID: "room"}, manager, headers, 200)
		var key string
		f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_listings WHERE connection_id=$1", c.id).Scan(&key))
		f.do("POST", path, bookingChange{Action: "confirm", ConnectionID: c.id, Revision: 2, PropertyID: property, Key: key, NewUnit: name}, manager, headers, 200)
		f.check(f.db.QueryRow(ctx, "SELECT id FROM booking_mappings WHERE listing_key=$1", key).Scan(&c.mapping))
		if channel == b.Vrbo {
			bindings[len(bindings)-1].Vrbo = testVrboRental(name, c.mapping)
			data, err = json.Marshal(bindings)
			f.check(err)
			t.Setenv("REVE_BOOKING_SOURCES", string(data))
		}
		c.url, c.path = "https://example.test/private-"+string(channel), path+"/"+c.id+"/calendars"
		sources[c.mapping] = c.url
		data, err = json.Marshal(sources)
		f.check(err)
		t.Setenv("REVE_CALENDAR_SOURCES", string(data))
		f.do("POST", c.path, map[string]string{"action": "enable", "mapping": c.mapping}, manager, headers, 200)
		return c
	}
	t.Setenv("REVE_BOOKING_SOURCES", "[]")
	f.do("POST", path, bookingChange{Action: "connect", Mode: "production", Account: b.BookingAccount{Channel: b.Direct, ExternalID: "Reve"}, Method: b.Calendar}, manager, headers, 400)
	casa := connect(b.Airbnb, casaID, "Casa Maré")
	villa := connect(b.Vrbo, villaID, "Villa Jacaranda")
	healthy := connect(b.BookingCom, casaID, "Booking.com control")
	f.do("POST", villa.path, map[string]string{"action": "pause", "mapping": casa.mapping}, manager, headers, 404)
	now := time.Now().UTC().Truncate(time.Second).Add(time.Minute)
	_, err := f.db.Exec(ctx, "UPDATE booking_calendars SET refresh_after=$1", now)
	f.check(err)
	one := calendarEntry("private-A", 2, 3, 6, "")
	next := calendarEntry("private-B", 1, 6, 7, "")
	baseline := calendarHeader + one + calendarEnd
	pool := f.db
	check := func(a, v string) {
		t.Helper()
		f.check(runCalendars(ctx, pool, now, func(_ context.Context, url string) ([]byte, error) {
			switch url {
			case casa.url:
				return []byte(a), nil
			case villa.url:
				return []byte(v), nil
			case healthy.url:
				return []byte(baseline), nil
			}
			t.Fatal("unexpected feed")
			return nil, nil
		}))
		now = now.Add(calendarInterval)
	}
	view := func(c target, health string, reasons ...string) calendarView {
		t.Helper()
		w := f.do("GET", c.path, nil, manager, headers, 200)
		if strings.Contains(w.Body.String(), "private-") {
			t.Fatal("private URL or UID exposed")
		}
		var r calendarResponse
		decodeSchedulingResponse(t, w, &r)
		v := r.Calendars[0]
		if v.Health != health || v.LastFetch == nil || v.LastSuccess == nil {
			t.Fatalf("wanted %s, got %+v", health, v)
		}
		for _, reason := range reasons {
			if !slices.ContainsFunc(v.Review, func(v calendarFinding) bool { return v.Reason == reason && v.Message != "" }) {
				t.Fatalf("missing %s: %+v", reason, v)
			}
		}
		return v
	}
	check(baseline, baseline)
	check(baseline, baseline)
	first := view(casa, "current")
	f.expect("SELECT count(*) FROM booking_calendar_contents", 3)
	f.expect("SELECT count(*) FROM booking_calendar_snapshots", 6)
	f.expect("SELECT count(*) FROM booking_sync_events", 3)
	check(calendarHeader+next+calendarEnd, calendarHeader+calendarEntry("private-A", 1, 3, 6, "")+calendarEnd)
	view(casa, "incomplete", "missing")
	view(villa, "inconsistent", "older")
	disputed := calendarHeader + calendarEntry("private-A", 2, 8, 10, "") + calendarEnd
	check(calendarHeader+calendarEnd, disputed)
	check("", disputed)
	v := view(casa, "incomplete", "missing", "empty", "empty_response")
	if !first.LastSuccess.Equal(*v.LastSuccess) || len(v.Blocks) != 2 || v.Blocks[0].Conflict || v.Blocks[1].Conflict {
		t.Fatalf("baseline or adjacent nights changed: %+v", v)
	}
	verify := func() {
		t.Helper()
		v := view(villa, "inconsistent", "older", "conflict")
		if len(v.Blocks) != 2 || len(v.Review) != 2 || v.Blocks[0].Arrival != "2096-05-03" || v.Blocks[1].Arrival != "2096-05-08" {
			t.Fatalf("unstable disputed nights: %+v", v)
		}
		f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='confirmed'", 0, villa.id)
		f.expect("SELECT count(*) FROM booking_source_receipts", 5)
	}
	verify()
	pool, err = pgxpool.NewWithConfig(ctx, f.db.Config())
	f.check(err)
	defer pool.Close()
	check("", disputed)
	verify()
	if v := view(healthy, "current"); len(v.Review) != 0 || !v.LastSuccess.Equal(now.Add(-calendarInterval)) {
		t.Fatal(v)
	}
	now = now.Add(calendarInterval)
	check(calendarHeader+one+next+calendarEnd, baseline)
	if v := view(healthy, "current"); len(v.Review) != 0 {
		t.Fatal("exactly two intervals is within the freshness budget")
	}
	now = now.Add(calendarInterval + time.Second)
	check(calendarHeader+one+next+calendarEnd, baseline)
	view(healthy, "current", "missed")
	view(casa, "current", "missed", "missing", "empty")
	view(villa, "current", "missed", "older", "conflict")
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE state='blocked'", 5)
	f.expect("SELECT count(*) FROM booking_calendar_contents WHERE events::text LIKE '%private-%'", 0)
	_, err = f.db.Exec(ctx, "DELETE FROM property_members WHERE user_id=$1 AND property_id=$2", f.admin, casaID)
	f.check(err)
	f.do("GET", casa.path, nil, manager, headers, 404)
	view(villa, "current", "conflict")
}

func TestCalendarCoverageAndCancellations(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	manager := workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
	headers := map[string]string{"X-Reve-Profile": f.admin}
	sources := map[string]string{}
	t.Setenv("REVE_BOOKING_SOURCES", "[]")
	setup := func(channel b.Channel, property, name string) string {
		f.do("POST", "/api/v1/booking/accounts", bookingChange{Action: "connect", Mode: "production", Account: b.BookingAccount{Channel: channel, ExternalID: name}, Method: b.Calendar}, manager, headers, 409)
		id := f.connect(property, name)
		_, err := f.db.Exec(ctx, "UPDATE booking_connections SET channel=$1 WHERE id=$2", channel, id)
		f.check(err)
		var mapping string
		f.check(f.db.QueryRow(ctx, `SELECT m.id FROM booking_mappings m JOIN booking_listings l ON m.listing_key=l.id WHERE l.connection_id=$1`, id).Scan(&mapping))
		sources[mapping] = "https://example.test/" + string(channel)
		data, err := json.Marshal(sources)
		f.check(err)
		t.Setenv("REVE_CALENDAR_SOURCES", string(data))
		f.do("POST", "/api/v1/booking/accounts/"+id+"/calendars", map[string]string{"action": "enable", "mapping": mapping}, manager, headers, 200)
		return id
	}
	casa := setup(b.Expedia, casaID, "Casa Maré")
	villa := setup(b.Agoda, villaID, "Villa Jacaranda")
	now := time.Now().UTC().Add(time.Minute)
	refresh := func(a, v string) {
		t.Helper()
		f.check(runCalendars(ctx, f.db, now, func(_ context.Context, url string) ([]byte, error) {
			if url == "https://example.test/"+string(b.Expedia) {
				return []byte(a), nil
			}
			return []byte(v), nil
		}))
		now = now.Add(calendarInterval)
	}
	const ref = "X-REVE-RESERVATION-ID:ABC\r\n"
	const cancel = "STATUS:CANCELLED\r\n"
	a := calendarEntry("a", 2, 3, 6, "")
	another := calendarEntry("addition", 1, 7, 10, "")
	b1 := calendarEntry("b", 1, 6, 9, ref)
	b2 := calendarEntry("second", 1, 9, 11, ref)
	refresh(calendarHeader+a+calendarEnd, calendarHeader+b1+b2+calendarEnd)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 2, villa)
	// The previous checkout is outside this coverage. Cancellation on a
	// distinct UID that happens to share its reference releases only that UID.
	later := calendarHeader + "X-REVE-COVERAGE-START:20960506\r\nX-REVE-COVERAGE-END:20960601\r\n" + calendarEnd
	refresh(later, calendarHeader+calendarEntry("b", 2, 6, 9, ref+cancel)+b2+calendarEnd)
	f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE reason IN ('missing','empty')", 0)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked' AND arrival='2096-05-09'", 1, villa)
	// An unversioned or equal-revision cancellation is insufficient. Even
	// a newer cancellation cannot release a block on a truncated read.
	bad := calendarHeader + calendarEntry("a", 3, 3, 6, cancel) + another + "BEGIN:VEVENT\r\nUID:cut"
	refresh(bad, calendarHeader+calendarEntry("second", 1, 9, 11, ref+cancel)+calendarEnd)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 2, casa)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 1, villa)
	f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE reason IN ('partial','cancellation')", 3)
	refresh("not a calendar", calendarHeader+calendarEntry("second", 2, 9, 11, ref+cancel)+calendarEnd)
	f.expect("SELECT count(*) FROM booking_calendar_incidents WHERE reason='malformed'", 1)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 0, villa)
	// The known reservation and a contradictory calendar range both close
	// nights. Its newer calendar cancellation cannot affect the reservation.
	stay := sampleObservation(1)
	stay.Arrival, stay.Departure = "2096-05-15", "2096-05-18"
	f.stage(casa, b.OfficialAPI, stay)
	f.check(runBookingSync(ctx, f.db, now))
	linked := calendarEntry("linked", 1, 15, 18, ref)
	refresh(calendarHeader+a+another+linked+calendarEnd, calendarHeader+calendarEnd)
	for range 2 {
		refresh(calendarHeader+calendarEntry("a", 2, 21, 22, "")+another+calendarEntry("linked", 2, 17, 19, ref)+calendarEnd, calendarHeader+calendarEnd)
	}
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked'", 4, casa)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='confirmed'", 1, casa)
	refresh(calendarHeader+a+another+calendarEntry("linked", 3, 15, 18, ref+cancel)+calendarEnd, calendarHeader+calendarEnd)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='confirmed'", 1, casa)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked' AND arrival='2096-05-21'", 1, casa)
	f.expect("SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='blocked' AND arrival='2096-05-17'", 0, casa)
}
