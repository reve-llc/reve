package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/reve-llc/reve/server/integration"
)

const exampleCalendar = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:internal-\r\n 123\r\nSEQUENCE:2\r\nSUMMARY:Guest details USD 199\r\nX-REVE-RESERVATION-ID:ABC\r\nDTSTART;VALUE=DATE:20270503\r\nDTEND;VALUE=DATE:20270506\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestCalendarFormat(t *testing.T) {
	events, err := readCalendar([]byte(exampleCalendar), casaID)
	if err != nil || len(events) != 1 || events[0].Arrival != "2027-05-03" || events[0].Departure != "2027-05-06" || events[0].Sequence != 2 || events[0].Reference != "ABC" {
		t.Fatal(events, err)
	}
	for _, input := range []string{
		strings.TrimSuffix(exampleCalendar, "END:VCALENDAR\r\n"),
		strings.ReplaceAll(exampleCalendar, "20270503", "20270503T103000Z"),
		strings.ReplaceAll(exampleCalendar, "20270506", "20270503"),
		strings.ReplaceAll(exampleCalendar, "SEQUENCE:2", "SEQUENCE:-2"),
		strings.ReplaceAll(exampleCalendar, "SUMMARY", "RRULE:FREQ=DAILY\r\nSUMMARY"),
		exampleCalendar + exampleCalendar,
	} {
		if _, err := readCalendar([]byte(input), casaID); err == nil {
			t.Error("invalid event accepted")
		}
	}
	for _, address := range []string{"127.0.0.1:443", "[::1]:443", "10.0.0.2:443", "169.254.169.254:443", "100.64.0.1:443", "[::ffff:127.0.0.1]:443"} {
		if _, err := dialCalendar(t.Context(), "tcp", address); !errors.Is(err, calendarFetchError) {
			t.Fatal(address, err)
		}
	}
}

type calendarResponse struct {
	Calendars  []calendarView
	ExportPath string
}

type fixtureCalendarTransport func(*http.Request) (*http.Response, error)

func (f fixtureCalendarTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBookingCalendar(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	id := f.connect(casaID, "Casa Maré")
	login := workspaceTestSignIn(t, f.do, f.password)
	manager, owner := login("manager@example.test"), login("ines@example.test")
	headers := map[string]string{"X-Reve-Profile": f.admin}
	path := "/api/v1/booking/accounts/" + id + "/calendars"
	admin := func(action, mapping string) calendarResponse {
		t.Helper()
		verb := "GET"
		var data any
		if action != "" {
			verb = "POST"
			data = map[string]string{"action": action, "mapping": mapping}
		}
		w := f.do(verb, path, data, manager, headers, 200)
		if strings.Contains(w.Body.String(), "private-source") {
			t.Fatal("source exposed")
		}
		var r calendarResponse
		f.check(json.Unmarshal(w.Body.Bytes(), &r))
		return r
	}
	f.do("GET", path, nil, owner, nil, 404)
	f.do("GET", path, nil, manager, nil, 409)
	mapping := admin("", "").Calendars[0].Mapping
	f.do("POST", path, map[string]string{"action": "enable", "mapping": mapping}, manager, headers, 409)
	raw := "https://example.test/private-source.ics"
	t.Setenv("REVE_CALENDAR_SOURCES", fmt.Sprintf(`{"%s":"%s"}`, mapping, raw))
	if !admin("enable", mapping).Calendars[0].Enabled {
		t.Fatal("import disabled")
	}
	now := time.Now().UTC().Add(time.Minute)
	calls := 0
	refresh := func(feed string, fail bool) {
		t.Helper()
		now = now.Add(calendarInterval)
		f.check(runCalendars(ctx, f.db, now, func(_ context.Context, u string) ([]byte, error) {
			if u != raw {
				t.Fatal("unexpected feed")
			}
			calls++
			if fail {
				return nil, errors.New(u)
			}
			return []byte(feed), nil
		}))
	}
	refresh(exampleCalendar, false)
	f.check(runCalendars(ctx, f.db, now, func(context.Context, string) ([]byte, error) { t.Fatal("early refresh"); return nil, nil }))
	refresh(exampleCalendar, false)
	if calls != 2 {
		t.Fatal(calls)
	}
	f.expect(`SELECT COUNT(*) FROM booking_sync_stays WHERE state='blocked' AND departure-arrival=3 AND departure='2027-05-06'`, 1)
	f.expect(`SELECT COUNT(*) FROM booking_sync_events`, 1)
	f.expect(`SELECT COUNT(*) FROM booking_sync_events WHERE data::text LIKE '%Guest details%'`, 0)
	e := sampleObservation(1)
	e.Arrival, e.Departure = "2027-05-03", "2027-05-06"
	f.stage(id, integration.OfficialAPI, e)
	f.check(runBookingSync(ctx, f.db, now))
	f.expect(`SELECT COUNT(*) FROM booking_sync_stays`, 1)
	f.expect(`SELECT COUNT(*) FROM booking_sync_stays WHERE state='confirmed'`, 1)
	f.expect(`SELECT COUNT(DISTINCT stay_id) FROM booking_sync_events`, 1)
	maintenance := strings.NewReplacer("internal-", "maintenance-", "X-REVE-RESERVATION-ID:ABC\r\n", "", "20270503", "20270505", "20270506", "20270507").Replace(exampleCalendar)
	refresh(maintenance, false)
	refresh("", true)
	v := admin("", "").Calendars[0]
	if len(v.Blocks) != 2 || !v.Blocks[0].Conflict || !v.Blocks[1].Conflict || !v.Stale || v.LastSuccess == nil || v.Problem == "" {
		t.Fatalf("overlap/failure %+v", v)
	}
	refresh("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n", false)
	f.expect(`SELECT COUNT(*) FROM booking_sync_stays WHERE state='blocked'`, 1)
	refresh(strings.ReplaceAll(maintenance, "SEQUENCE:2", "SEQUENCE:3\r\nSTATUS:CANCELLED"), false)
	refresh(maintenance, false)
	f.expect(`SELECT COUNT(*) FROM booking_sync_stays WHERE state='cancelled'`, 1)
	refresh(strings.ReplaceAll(exampleCalendar, "SEQUENCE:2", "SEQUENCE:5\r\nSTATUS:CANCELLED"), false)
	f.expect(`SELECT COUNT(*) FROM booking_sync_stays WHERE state='confirmed'`, 1)
	// Run the actual scheduler against an isolated transport. Changing the
	// approved source cannot silently start a different import.
	original := calendarClient
	t.Cleanup(func() { calendarClient = original })
	requests := 0
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != raw || r.Header.Get("Accept") != "text/calendar" {
			t.Fatal("unexpected scheduled request")
		}
		requests++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(maintenance))}, nil
	})}
	now = now.Add(calendarInterval)
	f.check(runSchedules(ctx, f.db, now))
	if requests != 1 {
		t.Fatalf("scheduler requests %d", requests)
	}
	t.Setenv("REVE_CALENDAR_SOURCES", fmt.Sprintf(`{"%s":"https://example.test/other.ics"}`, mapping))
	f.check(runSchedules(ctx, f.db, now.Add(calendarInterval)))
	if requests != 1 || !admin("", "").Calendars[0].Stale {
		t.Fatal("source change needs approval")
	}
	if pending := admin("enable", mapping).Calendars[0]; pending.Health != "pending" || pending.LastSuccess == nil || len(pending.Review) == 0 {
		t.Fatalf("reauthorization lost the baseline or certified an unchecked source: %+v", pending)
	}
	f.check(runCalendars(ctx, f.db, now.Add(2*calendarInterval), func(context.Context, string) ([]byte, error) {
		admin("pause", mapping)
		return []byte(strings.ReplaceAll(maintenance, "maintenance-", "late-")), nil
	}))
	f.expect(`SELECT COUNT(*) FROM booking_sync_stays WHERE state='blocked'`, 0)
	before := calls
	refresh(maintenance, false)
	if calls != before {
		t.Fatal("paused feed refreshed")
	}
}

func TestBookingCalendarExport(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	id := f.connect(villaID, "Villa Jacaranda")
	other := f.connect(villaID, "Separate channel")
	path := "/api/v1/booking/accounts/" + id + "/calendars"
	h := map[string]string{"X-Reve-Profile": f.admin}
	manager := workspaceTestSignIn(t, f.do, f.password)("manager@example.test")
	var mapping, unit string
	f.check(f.db.QueryRow(ctx, `SELECT m.id,m.unit_id FROM booking_mappings m JOIN booking_listings l ON m.listing_key=l.id WHERE l.connection_id=$1`, id).Scan(&mapping, &unit))
	control := func(action string) string {
		t.Helper()
		var out calendarResponse
		decodeSchedulingResponse(t, f.do("POST", path, map[string]string{"action": action, "mapping": mapping}, manager, h, 200), &out)
		return out.ExportPath
	}
	f.do("POST", "/api/v1/booking/accounts/"+other+"/calendars", map[string]string{"action": "rotate", "mapping": mapping}, manager, h, 404)
	now := time.Now().UTC()
	f.stage(id, integration.OfficialAPI, sampleObservation(1))
	f.check(runBookingSync(ctx, f.db, now))
	link := control("rotate")
	get := func() string {
		response := f.do("GET", link, nil, "", nil, 200)
		if !strings.Contains(response.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("cacheable private calendar")
		}
		return response.Body.String()
	}
	if strings.Contains(get(), "VEVENT") {
		t.Fatal("echoed own occupancy")
	}
	// The other listing uses the same account and unit, but is a separate origin.
	_, err := f.db.Exec(ctx, `WITH sibling AS (
        INSERT INTO booking_listings(connection_id,listing_id,external_unit_id,title,unit_name,amenities,review_property_id,state)
        VALUES($1,'sibling','room','Studio','Studio','{}',$2,'confirmed') RETURNING id)
        INSERT INTO booking_mappings(listing_key,unit_id,confirmed_by) SELECT id,$3,$4 FROM sibling`, id, villaID, unit, f.admin)
	f.check(err)
	sibling := sampleObservation(2)
	sibling.ListingID, sibling.RecordID, sibling.Reference = "sibling", "other", "DEF"
	f.stage(id, integration.OfficialAPI, sibling)
	f.check(runBookingSync(ctx, f.db, now))
	if strings.Count(get(), "BEGIN:VEVENT") != 1 {
		t.Fatal("missing sibling listing")
	}
	_, err = f.db.Exec(ctx, `INSERT INTO booking_sync_stays(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
        VALUES($1,$2,'private USD 199','reservation.read',4,'2027-05-03','2027-05-06','confirmed')`, other, unit)
	f.check(err)
	feed := get()
	if feed != get() || strings.Count(feed, "BEGIN:VEVENT") != 2 || !strings.Contains(feed, "DTEND;VALUE=DATE:20270506") {
		t.Fatal("unstable export")
	}
	for _, secret := range []string{"Villa", "USD", "private", "ABC", other, unit, "Guest"} {
		if strings.Contains(feed, secret) {
			t.Fatal("export disclosed", secret)
		}
	}
	t.Setenv("REVE_CALENDAR_SOURCES", fmt.Sprintf(`{"%s":"https://example.test/roundtrip"}`, mapping))
	control("enable")
	for i := 1; i <= 2; i++ {
		f.check(runCalendars(ctx, f.db, now.Add(time.Duration(i)*time.Hour), func(context.Context, string) ([]byte, error) { return []byte(feed), nil }))
	}
	f.expect(`SELECT COUNT(*) FROM booking_sync_stays`, 3)
	f.expect(`SELECT COUNT(*) FROM booking_calendar_events`, 0)
	_, err = f.db.Exec(ctx, `UPDATE booking_sync_stays SET state='cancelled',revision=revision+1 WHERE connection_id=$1`, other)
	f.check(err)
	if current := get(); !strings.Contains(current, "STATUS:CANCELLED") || !strings.Contains(current, "SEQUENCE:1") {
		t.Fatal("missing cancellation")
	}
	prior := link
	link = control("rotate")
	f.do("GET", prior, nil, "", nil, 404)
	get()
	control("disable")
	f.do("GET", link, nil, "", nil, 404)
	link = control("rotate")
	f.do("POST", "/api/v1/booking/accounts", map[string]any{"action": "revoke", "method": "calendar", "connectionId": id, "revision": 5}, manager, h, 200)
	f.do("GET", link, nil, "", nil, 404)
	f.do("POST", "/api/v1/booking/accounts", map[string]any{"action": "authorize", "method": "calendar", "connectionId": id, "revision": 6}, manager, h, 200)
	f.do("GET", link, nil, "", nil, 404)
	before := control("rotate")
	_, err = f.db.Exec(ctx, `DELETE FROM property_members WHERE user_id=$1 AND property_id=$2`, f.admin, villaID)
	f.check(err)
	f.do("GET", before, nil, "", nil, 404)
}

func TestCalendarPartialHTTP(t *testing.T) {
	original := calendarClient
	t.Cleanup(func() { calendarClient = original })
	calendarClient = &http.Client{Transport: fixtureCalendarTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusPartialContent, Body: io.NopCloser(strings.NewReader(exampleCalendar))}, nil
	})}
	data, err := fetchCalendar(t.Context(), "https://example.test/partial")
	if !errors.Is(err, calendarPartial) || len(decodeCalendar(data, casaID).events) != 1 {
		t.Fatal("partial result lost or treated as complete")
	}
}
