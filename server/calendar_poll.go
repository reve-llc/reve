package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
)

const calendarInterval = 15 * time.Minute

// Operators supply private URLs out of band. Neither a browser request nor
// imported data can select a fetch destination. A changed URL requires consent.
func calendarSources() map[string]string {
	var sources map[string]string
	if json.Unmarshal([]byte(os.Getenv("REVE_CALENDAR_SOURCES")), &sources) != nil {
		return nil
	}
	for id, raw := range sources {
		u, err := url.Parse(raw)
		if !validID(id) || err != nil || u.Scheme != "https" || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") || u.User != nil || u.Fragment != "" {
			delete(sources, id)
		}
	}
	return sources
}

var calendarGap = errors.New("Resolve the gap in calendar synchronization before importing new dates.")

var calendarPartial = errors.New("Partial calendar response.")

var calendarFetchError = errors.New("Calendar unavailable. Check the authorized HTTPS source. Existing blocks are retained.")

// Use the exact checked address for the connection. No proxy, redirect or
// private/local destination is needed to retrieve a public HTTPS calendar.
func dialCalendar(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" {
		return nil, calendarFetchError
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, calendarFetchError
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) ||
			(ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip)) {
			continue
		}
		var d net.Dialer
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, calendarFetchError
}

var calendarClient = &http.Client{
	Transport:     &http.Transport{DialContext: dialCalendar, DisableKeepAlives: true, MaxResponseHeaderBytes: 32768},
	Timeout:       8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func fetchCalendar(ctx context.Context, raw string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, calendarFetchError
	}
	req.Header.Set("Accept", "text/calendar")
	res, err := calendarClient.Do(req)
	if err != nil {
		return nil, calendarFetchError
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
		return nil, calendarFetchError
	}
	const limit = 1 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if len(b) > limit {
		return nil, invalidCalendar
	}
	if err != nil || res.StatusCode == http.StatusPartialContent {
		return b, calendarPartial
	}
	return b, nil
}

type calendarTarget struct{ Connection, Mapping string }

func runCalendars(ctx context.Context, db *pgxpool.Pool, now time.Time, fetch func(context.Context, string) ([]byte, error)) error {
	rows, err := db.Query(ctx, `SELECT l.connection_id,c.mapping_id FROM booking_calendars c
        JOIN booking_mappings m ON m.id=c.mapping_id JOIN booking_listings l ON l.id=m.listing_key
        WHERE c.source_hash IS NOT NULL AND c.refresh_after<=$1 AND m.ended_at IS NULL AND l.state='confirmed'
        ORDER BY c.refresh_after,c.mapping_id LIMIT 3`, now)
	targets, err := collect(rows, err, pgx.RowToStructByPos[calendarTarget])
	if err != nil {
		return err
	}
	sources := calendarSources()
	var failures []error
	for _, target := range targets {
		err := refreshCalendar(ctx, db, target, now, sources[target.Mapping], fetch)
		var denied *integration.CapabilityError
		if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied) {
			// Inaccessible mappings must not starve other accounts.
			_, err = db.Exec(ctx, `UPDATE booking_calendars SET refresh_after=$2
                WHERE mapping_id=$1 AND refresh_after<=$3 AND source_hash IS NOT NULL`, target.Mapping, now.Add(calendarInterval), now)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// First reserve the scheduled refresh. Recheck access and generation after
// the fetch so revocation, rotation or reassignment wins over a slow response.
func refreshCalendar(ctx context.Context, db *pgxpool.Pool, t calendarTarget, now time.Time, raw string, fetch func(context.Context, string) ([]byte, error)) error {
	var generation int64
	var hash []byte
	var due time.Time
	var previous *time.Time
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := calendarAccess(ctx, tx, t.Connection, ""); err != nil {
			return err
		}
		if err := checkRentalCalendar(ctx, tx, t.Connection, t.Mapping); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT c.refresh_after, (SELECT fetched_at FROM booking_calendar_snapshots
            WHERE mapping_id=c.mapping_id ORDER BY generation DESC LIMIT 1)
            FROM booking_calendars c JOIN booking_mappings m ON m.id=c.mapping_id JOIN booking_listings l ON l.id=m.listing_key
            WHERE c.mapping_id=$1 AND c.source_hash IS NOT NULL AND c.refresh_after<=$2
                AND m.ended_at IS NULL AND l.state='confirmed' AND l.connection_id=$3 FOR UPDATE OF c`,
			t.Mapping, now, t.Connection).Scan(&due, &previous); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE booking_calendars SET generation=generation+1,refresh_after=$2
            WHERE mapping_id=$1 RETURNING generation,source_hash`, t.Mapping, now.Add(calendarInterval)).Scan(&generation, &hash)
	})
	if err != nil {
		return err
	}
	report := calendarReport{health: "current"}
	if now.Sub(due) > calendarInterval || previous != nil && now.Sub(*previous) > calendarFreshness {
		report.flag("missed", calendarEvent{})
	}
	if raw == "" || !bytes.Equal(tokenHash(raw), hash) {
		report.problem = "source"
	} else {
		data, err := fetch(ctx, raw)
		switch {
		case errors.Is(err, calendarPartial):
			report.calendarFeed = decodeCalendar(data, t.Mapping)
			report.problem = "partial"
		case errors.Is(err, invalidCalendar):
			report.problem = "malformed"
		case err != nil:
			report.problem = "failed"
		default:
			report.calendarFeed = decodeCalendar(data, t.Mapping)
		}
	}
	if report.problem != "" {
		report.flag(report.problem, calendarEvent{})
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		admin, err := calendarAccess(ctx, tx, t.Connection, "")
		if err != nil {
			return err
		}
		if err := checkRentalCalendar(ctx, tx, t.Connection, t.Mapping); err != nil {
			return err
		}
		var listing, unit, property, unitID string
		err = tx.QueryRow(ctx, `SELECT l.listing_id,l.external_unit_id,u.property_id,u.id FROM booking_calendars c
            JOIN booking_mappings m ON c.mapping_id=m.id JOIN booking_listings l ON l.id=m.listing_key
            JOIN booking_units u ON m.unit_id=u.id WHERE c.mapping_id=$1 AND c.generation=$2 AND m.ended_at IS NULL AND l.state='confirmed'
              AND l.connection_id=$3 FOR UPDATE OF c`, t.Mapping, generation, t.Connection).Scan(&listing, &unit, &property, &unitID)
		if err != nil {
			return err
		}
		zone, err := guestZone(ctx, tx, bookingPolicy{admin: admin, property: property})
		if err != nil {
			return err
		}
		today := now.In(zone).Format(time.DateOnly)
		if report.start == "" {
			report.start, report.end = today, "9999-12-31"
		}
		if report.problem == "" || report.problem == "partial" {
			s, err := openBookingStream(ctx, tx, admin, t.Connection, integration.Calendar, integration.OpAvailability)
			if err != nil {
				return err
			}
			err = importCalendar(ctx, tx, s, t.Mapping, listing, unit, unitID, today, &report, now)
			if errors.Is(err, calendarGap) {
				report.flag("gap", calendarEvent{})
			} else if err != nil {
				return err
			}
		}
		return report.save(ctx, tx, t.Mapping, generation, now)
	})
}

type calendarRecord struct {
	Key         string
	Sequence    int
	Modified    int64
	Observation bookingObservation
	Start, End  string
	DisputedFor *string
	Detached    bool
}

func (old calendarRecord) compare(e calendarEvent) int {
	if e.Sequence != old.Sequence {
		return cmp.Compare(e.Sequence, old.Sequence)
	}
	return cmp.Compare(e.Modified, old.Modified)
}

// Keep provider revisions separate from the increasing ingestion position.
// Only a complete, newer event may move a known block or cancel it.
func importCalendar(ctx context.Context, tx pgx.Tx, s bookingStream, mapping, listing, unit, unitID, today string, report *calendarReport, now time.Time) error {
	var position, checkpoint int64
	if err := tx.QueryRow(ctx, `SELECT checkpoint,COALESCE((SELECT MAX(position) FROM booking_sync_events WHERE stream_id=$1),0)
        FROM booking_streams WHERE id=$1`, s.ID).Scan(&checkpoint, &position); err != nil {
		return err
	}
	if checkpoint != position {
		return calendarGap
	}

	rows, err := tx.Query(ctx, `SELECT record_key,sequence,modified,observation,coverage_start::text,coverage_end::text,disputed_for,detached
        FROM booking_calendar_events WHERE mapping_id=$1`, mapping)
	records, err := collect(rows, err, pgx.RowToStructByPos[calendarRecord])
	if err != nil {
		return err
	}
	prior, ambiguous := report.compareCoverage(records, today)
	incomplete := report.health == "incomplete"
	var page []bookingObservation
	add := func(e calendarEvent, disputedFor string, detached bool) error {
		previous := prior[e.Key].Observation
		position++
		event := bookingObservation{
			Position: position, EventID: fmt.Sprintf("%s-%d", e.Key, previous.Revision+1),
			RecordID: e.Key, Reference: e.Reference, Revision: previous.Revision + 1,
			ListingID: listing, ExternalUnitID: unit, Arrival: e.Arrival, Departure: e.Departure, State: e.State,
		}
		_, err := tx.Exec(ctx, `INSERT INTO booking_calendar_events(mapping_id,record_key,sequence,modified,observation,coverage_start,coverage_end,disputed_for,detached)
            VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9) ON CONFLICT(mapping_id,record_key) DO UPDATE SET sequence=excluded.sequence,
            modified=excluded.modified,observation=excluded.observation,coverage_start=excluded.coverage_start,coverage_end=excluded.coverage_end`,
			mapping, e.Key, e.Sequence, e.Modified, event, report.start, report.end, disputedFor, detached)
		if err != nil {
			return err
		}
		prior[e.Key] = calendarRecord{Key: e.Key, Sequence: e.Sequence, Modified: e.Modified, Observation: event, Detached: detached}
		if detached {
			// Preserve the provider reference as evidence, but route this
			// separate block by UID. A cancellation cannot cross that boundary.
			event.Reference = ""
		}
		page = append(page, event)
		return nil
	}
	for _, e := range report.events {
		old, found := prior[e.Key]
		if !found && !ambiguous[e.Key] && e.operation != "" {
			echo, err := inventoryEcho(ctx, tx, s, unitID, bookingObservation{RecordID: "reve-inventory-" + e.operation, Reference: e.Reference,
				ListingID: listing, ExternalUnitID: unit, Arrival: e.Arrival, Departure: e.Departure, State: e.State})
			if err != nil {
				return err
			}
			if echo {
				continue
			}
		}
		o := old.Observation
		if e.Arrival == "" {
			e.Arrival, e.Departure = o.Arrival, o.Departure
		}
		if e.Reference == "" {
			e.Reference = o.Reference
		}
		sameRange := o.Arrival == e.Arrival && o.Departure == e.Departure
		reason := ""
		detached := old.Detached
		unchanged := found && old.compare(e) == 0 && sameRange && o.State == e.State && o.Reference == e.Reference
		switch {
		case ambiguous[e.Key]:
			reason = "conflict"
		case found && old.compare(e) < 0:
			reason = "older"
		case unchanged && (e.Reference == "" || e.State == "cancelled"):
			continue
		case e.State == "cancelled" && (!found || old.compare(e) <= 0 || !sameRange || report.problem != "" || e.Reference != o.Reference):
			reason = "cancellation"
		case found && !unchanged && (old.compare(e) == 0 || o.Reference != "" && e.Reference != o.Reference || report.problem != "" || !sameRange && incomplete):
			reason = "conflict"
		case e.Reference != "" && !detached:
			conflict, err := conflictingCalendarReference(ctx, tx, s.ConnectionID, unitID, e)
			if err != nil {
				return err
			}
			if conflict {
				if !found {
					detached = true
					report.flag("reference", e)
				} else {
					reason = "reference"
				}
			}
		}
		if detached && found && e.State != "cancelled" {
			report.flag("reference", e)
		}
		if unchanged && reason == "" {
			continue
		}
		if reason != "" {
			report.flag(reason, e)
			if e.State == "cancelled" || reason == "older" && o.State == "cancelled" || sameRange && o.State == "blocked" && reason != "reference" {
				continue
			}
			// A disputed range has its own stable, mapping-scoped block.
			// Preserve the previous UID revision and all other holds.
			original := e.Key
			e.Key = fmt.Sprintf("dispute-%x", tokenHash(original+e.Arrival+e.Departure))
			e.Reference = ""
			if hold := prior[e.Key]; hold.Observation.State == "blocked" {
				// A repeated range may carry fresher evidence. A later
				// cancellation must supersede the strongest revision seen.
				if hold.compare(e) > 0 {
					if _, err := tx.Exec(ctx, `UPDATE booking_calendar_events SET sequence=$3,modified=$4
                        WHERE mapping_id=$1 AND record_key=$2`, mapping, e.Key, e.Sequence, e.Modified); err != nil {
						return err
					}
					hold.Sequence, hold.Modified = e.Sequence, e.Modified
					prior[e.Key] = hold
				}
				continue
			}
			if err := add(e, original, false); err != nil {
				return err
			}
			continue
		}
		if err := add(e, "", detached); err != nil {
			return err
		}
		if e.State == "cancelled" {
			for _, hold := range records {
				if hold.DisputedFor != nil && *hold.DisputedFor == e.Key && hold.Observation.State == "blocked" && hold.compare(e) > 0 {
					release := e
					release.Key, release.Reference, release.Arrival, release.Departure = hold.Key, "", hold.Observation.Arrival, hold.Observation.Departure
					if err := add(release, e.Key, false); err != nil {
						return err
					}
				}
			}
		}
	}
	for batch := range slices.Chunk(page, 50) {
		if err := stageBookingPage(ctx, tx, s, batch); err != nil {
			return err
		}
		if err := pollBookingPage(ctx, tx, s, now, false); err != nil {
			return err
		}
	}
	return nil
}

func (report *calendarReport) compareCoverage(records []calendarRecord, today string) (map[string]calendarRecord, map[string]bool) {
	prior := map[string]calendarRecord{}
	incoming := map[string]calendarEvent{}
	ambiguous := map[string]bool{}
	for _, e := range report.events {
		if other, ok := incoming[e.Key]; ok && other != e {
			ambiguous[e.Key] = true
		}
		incoming[e.Key] = e
	}
	for _, old := range records {
		prior[old.Key] = old
		o := old.Observation
		if _, found := incoming[old.Key]; found || old.DisputedFor != nil || o.State == "cancelled" {
			continue
		}
		from := max(today, report.start, old.Start, o.Arrival)
		to := min(report.end, old.End, o.Departure)
		if from < to {
			reason := "missing"
			if len(incoming) == 0 {
				reason = "empty"
			}
			report.flag(reason, calendarEvent{Key: old.Key, Arrival: from, Departure: to})
		}
	}

	return prior, ambiguous
}

func conflictingCalendarReference(ctx context.Context, tx pgx.Tx, connection, unitID string, e calendarEvent) (bool, error) {
	// A provider reference cannot grant one UID control over a
	// different UID, or let an already linked stay hide new nights.
	var shared, disagrees bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_calendar_events e
                JOIN booking_mappings m ON m.id=e.mapping_id JOIN booking_listings l ON l.id=m.listing_key
                WHERE l.connection_id=$1 AND e.record_key<>$2 AND NOT e.detached AND e.observation->>'reference'=$3),
                EXISTS(SELECT FROM booking_sync_stays WHERE connection_id=$1 AND identity='stay:'||$3
                AND kind='reservation.read' AND (unit_id<>$4 OR state IN ('cancelled','no_show') OR arrival<>$5 OR departure<>$6))`,
		connection, e.Key, e.Reference, unitID, e.Arrival, e.Departure).Scan(&shared, &disagrees)
	if err != nil {
		return false, err
	}
	return shared || disagrees && e.State != "cancelled", nil
}
