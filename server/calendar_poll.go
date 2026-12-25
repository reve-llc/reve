package main

import (
	"bytes"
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
	if res.StatusCode != http.StatusOK {
		return nil, calendarFetchError
	}
	const limit = 1 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(b) > limit {
		return nil, calendarFetchError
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
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := calendarAccess(ctx, tx, t.Connection, ""); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE booking_calendars c SET generation=generation+1,refresh_after=$2
            FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
            WHERE c.mapping_id=$1 AND c.source_hash IS NOT NULL AND c.refresh_after<=$3 AND m.id=c.mapping_id
                AND m.ended_at IS NULL AND l.state='confirmed' AND l.connection_id=$4
            RETURNING c.generation,c.source_hash`, t.Mapping, now.Add(calendarInterval), now, t.Connection).Scan(&generation, &hash)
	})
	if err != nil {
		return err
	}
	problem := ""
	var events []calendarEvent
	if raw == "" || !bytes.Equal(tokenHash(raw), hash) {
		problem = "Source changed or unavailable. Verify the configured calendar and enable it again."
	} else if data, err := fetch(ctx, raw); err != nil {
		problem = calendarFetchError.Error()
	} else if events, err = readCalendar(data, t.Mapping); err != nil {
		problem = invalidCalendar.Error()
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		admin, err := calendarAccess(ctx, tx, t.Connection, "")
		if err != nil {
			return err
		}
		var listing, unit string
		err = tx.QueryRow(ctx, `SELECT l.listing_id,l.external_unit_id FROM booking_calendars c
            JOIN booking_mappings m ON c.mapping_id=m.id JOIN booking_listings l ON l.id=m.listing_key
            WHERE c.mapping_id=$1 AND c.generation=$2 AND m.ended_at IS NULL AND l.state='confirmed'
              AND l.connection_id=$3 FOR UPDATE OF c`, t.Mapping, generation, t.Connection).Scan(&listing, &unit)
		if err != nil {
			return err
		}
		if problem == "" {
			err = pgx.BeginFunc(ctx, tx, func(page pgx.Tx) error {
				s, err := openBookingStream(ctx, page, admin, t.Connection, integration.Calendar, integration.OpAvailability)
				if err != nil {
					return err
				}
				return importCalendar(ctx, page, s, t.Mapping, listing, unit, events, now)
			})
			if errors.Is(err, invalidCalendar) || errors.Is(err, calendarGap) {
				problem = err.Error()
			} else if err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE booking_calendars SET problem=$2,
            last_success=CASE WHEN $2='' THEN $3 ELSE last_success END WHERE mapping_id=$1`, t.Mapping, problem, now)
		return err
	})
}

// Keep a per-UID revision independent of the provider's sequence. A missing
// UID never releases nights. Only an explicit cancellation can do so.
func importCalendar(ctx context.Context, tx pgx.Tx, s bookingStream, mapping, listing, unit string, events []calendarEvent, now time.Time) error {
	var position, checkpoint int64
	if err := tx.QueryRow(ctx, `SELECT checkpoint,COALESCE((SELECT MAX(position) FROM booking_sync_events WHERE stream_id=$1),0)
        FROM booking_streams WHERE id=$1`, s.ID).Scan(&checkpoint, &position); err != nil {
		return err
	}
	if checkpoint != position {
		return calendarGap
	}
	var page []bookingObservation
	for _, e := range events {
		var previous bookingObservation
		var sequence int
		var modified int64
		err := tx.QueryRow(ctx, `SELECT sequence,modified,observation FROM booking_calendar_events WHERE mapping_id=$1 AND record_key=$2`, mapping, e.Key).
			Scan(&sequence, &modified, &previous)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			if e.Sequence < sequence || e.Sequence == sequence && e.Modified < modified {
				continue
			}
			if e.Arrival == "" {
				e.Arrival, e.Departure = previous.Arrival, previous.Departure
			}
			if e.Reference == "" {
				e.Reference = previous.Reference
			}
			if previous.Reference != "" && e.Reference != previous.Reference {
				return invalidCalendar
			}
			if e.Sequence == sequence && e.Modified == modified {
				if e.Arrival == previous.Arrival && e.Departure == previous.Departure && e.State == previous.State && e.Reference == previous.Reference {
					continue
				}
				if sequence >= 0 || modified != 0 || previous.State == "cancelled" {
					return invalidCalendar
				}
			}
		} else if e.Arrival == "" {
			return invalidCalendar
		}
		position++
		event := bookingObservation{
			Position: position, EventID: fmt.Sprintf("%s-%d", e.Key, previous.Revision+1),
			RecordID: e.Key, Reference: e.Reference, Revision: previous.Revision + 1,
			ListingID: listing, ExternalUnitID: unit, Arrival: e.Arrival, Departure: e.Departure, State: e.State,
		}
		_, err = tx.Exec(ctx, `INSERT INTO booking_calendar_events(mapping_id,record_key,sequence,modified,observation)
            VALUES ($1,$2,$3,$4,$5) ON CONFLICT(mapping_id,record_key) DO UPDATE SET sequence=excluded.sequence,
            modified=excluded.modified,observation=excluded.observation`, mapping, e.Key, e.Sequence, e.Modified, event)
		if err != nil {
			return err
		}
		page = append(page, event)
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
