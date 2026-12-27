package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
)

// The export link is a read-only capability. Its issuer must still control
// this account, its properties and the calendar method at the time of use.
func calendarAccess(ctx context.Context, tx pgx.Tx, connection, admin string) (string, error) {
	var manager string
	if err := tx.QueryRow(ctx, `SELECT manager_id FROM booking_connections WHERE id=$1 FOR UPDATE`, connection).Scan(&manager); err != nil {
		return "", err
	}
	if admin != "" && admin != manager {
		return "", pgx.ErrNoRows
	}
	properties, err := bookingProperties(ctx, tx, manager)
	if err != nil {
		return "", err
	}
	if err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+managedBookingConnection+` AND c.id=$3`, manager, properties, connection).Scan(&connection); err != nil {
		return "", err
	}
	return manager, requireBookingMethod(ctx, tx, connection, integration.Calendar, integration.OpAvailability)
}

type calendarBlock struct {
	Source    string `json:"source"`
	Arrival   string `json:"arrival"`
	Departure string `json:"departure"`
	Conflict  bool   `json:"conflict"`
}

type calendarView struct {
	Mapping       string            `json:"mapping"`
	Title         string            `json:"title"`
	Unit          string            `json:"unit"`
	Configured    bool              `json:"configured"`
	Enabled       bool              `json:"enabled"`
	Exporting     bool              `json:"exporting"`
	Health        string            `json:"health"`
	LastFetch     *time.Time        `json:"lastFetch"`
	CoverageStart string            `json:"coverageStart"`
	CoverageEnd   string            `json:"coverageEnd"`
	Review        []calendarFinding `json:"review"`
	LastSuccess   *time.Time        `json:"lastSuccess"`
	Next          *time.Time        `json:"next"`
	Problem       string            `json:"problem"`
	Stale         bool              `json:"stale"`
	Blocks        []calendarBlock   `json:"blocks"`
}

func listCalendars(ctx context.Context, tx pgx.Tx, connection string, sources map[string]string) ([]calendarView, error) {
	rows, err := tx.Query(ctx, `SELECT m.id,l.title,u.name,c.source_hash,c.export_hash IS NOT NULL,
        c.last_success,c.refresh_after,COALESCE(c.problem,''),
        CASE WHEN c.pending THEN 'pending' ELSE COALESCE(s.health,'pending') END,s.fetched_at,COALESCE(s.coverage_start::text,''),COALESCE(s.coverage_end::text,''),
        ARRAY(SELECT json_build_object('reason',reason,'arrival',arrival,'departure',departure)
              FROM booking_calendar_incidents WHERE mapping_id=m.id AND resolved_at IS NULL
              GROUP BY reason,arrival,departure ORDER BY arrival,departure,reason),
        ARRAY(SELECT json_build_object('source',origin.channel || ' · ' || CASE WHEN b.state='blocked' THEN 'Block' ELSE 'Stay' END,
                'arrival',b.arrival,'departure',b.departure,'conflict',EXISTS(
                    SELECT FROM booking_sync_stays o WHERE o.unit_id=u.id AND o.id<>b.id AND o.state NOT IN ('cancelled','no_show')
                    AND o.arrival<b.departure AND o.departure>b.arrival))
            FROM booking_sync_stays b JOIN booking_connections origin ON origin.id=b.connection_id
            WHERE b.unit_id=u.id AND b.state NOT IN ('cancelled','no_show') ORDER BY b.arrival,b.departure,b.id)
        FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
        JOIN booking_units u ON u.id=m.unit_id LEFT JOIN booking_calendars c ON c.mapping_id=m.id
        LEFT JOIN LATERAL (SELECT health,fetched_at,coverage_start,coverage_end FROM booking_calendar_snapshots
            WHERE mapping_id=m.id ORDER BY generation DESC LIMIT 1) s ON true
        WHERE l.connection_id=$1 AND l.state='confirmed' ORDER BY l.title,u.name,m.id`, connection)
	return collect(rows, err, func(row pgx.CollectableRow) (calendarView, error) {
		var v calendarView
		var hash []byte
		err := row.Scan(&v.Mapping, &v.Title, &v.Unit, &hash, &v.Exporting, &v.LastSuccess, &v.Next, &v.Problem, &v.Health, &v.LastFetch, &v.CoverageStart, &v.CoverageEnd, &v.Review, &v.Blocks)
		v.Configured = sources[v.Mapping] != ""
		v.Enabled = hash != nil
		for i := range v.Review {
			v.Review[i].Message = calendarProblems[v.Review[i].Reason]
		}
		switch {
		case !v.Enabled:
			v.Health = "paused"
		case !v.Configured || !bytes.Equal(hash, tokenHash(sources[v.Mapping])):
			v.Health, v.Problem = "stale", calendarProblems["source"]
		case v.Next != nil && time.Since(*v.Next) > calendarInterval || v.Health != "pending" && v.LastFetch != nil && time.Since(*v.LastFetch) > calendarFreshness:
			v.Health, v.Problem = "stale", calendarProblems["missed"]
			if !slices.ContainsFunc(v.Review, func(f calendarFinding) bool { return f.Reason == "missed" }) {
				v.Review = append(v.Review, calendarFinding{Reason: "missed", Message: v.Problem})
			}
		case v.Health != "pending" && v.LastSuccess != nil && time.Since(*v.LastSuccess) > calendarFreshness:
			v.Health = "stale"
		}
		v.Stale = v.Enabled && (v.Health == "stale" || v.Problem != "")
		return v, err
	})
}

func (a *app) bookingCalendars(w http.ResponseWriter, r *http.Request, account user) {
	if account.Role != "manager" {
		missing(w)
		return
	}
	if r.Header.Get("X-Reve-Profile") != account.ID {
		writeError(w, http.StatusConflict, "Reload your current workspace to continue.")
		return
	}
	connection, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var input struct{ Action, Mapping string }
	mutate := r.Method == http.MethodPost
	if mutate && !readJSON(w, r, &input) {
		return
	}
	sources := calendarSources()
	var response struct {
		Calendars  []calendarView `json:"calendars"`
		ExportPath string         `json:"exportPath,omitempty"`
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if _, err := calendarAccess(ctx, tx, connection, account.ID); err != nil {
			return err
		}
		if mutate {
			if !validID(input.Mapping) {
				return pgx.ErrNoRows
			}
			var mapping string
			err := tx.QueryRow(ctx, `INSERT INTO booking_calendars(mapping_id)
                SELECT m.id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
                WHERE m.id=$1 AND m.ended_at IS NULL AND l.connection_id=$2 AND l.state='confirmed'
                ON CONFLICT(mapping_id) DO UPDATE SET mapping_id=excluded.mapping_id RETURNING mapping_id`, input.Mapping, connection).Scan(&mapping)
			if err != nil {
				return err
			}
			if input.Action == "enable" || input.Action == "rotate" {
				if err := checkRentalCalendar(ctx, tx, connection, mapping); err != nil {
					return err
				}
			}
			switch input.Action {
			case "enable":
				if sources[mapping] == "" {
					return workConflict("Configure an authorized calendar for this mapping first.")
				}
				_, err = tx.Exec(ctx, `UPDATE booking_calendars SET source_hash=$2,refresh_after=now(),generation=generation+1,pending=true,problem=''
                    WHERE mapping_id=$1`, mapping, tokenHash(sources[mapping]))
			case "pause":
				_, err = tx.Exec(ctx, `UPDATE booking_calendars SET source_hash=NULL,refresh_after=NULL,problem='',generation=generation+1
                    WHERE mapping_id=$1`, mapping)
			case "rotate":
				secret := token()
				response.ExportPath = "/api/v1/calendar/" + secret
				_, err = tx.Exec(ctx, `UPDATE booking_calendars SET export_hash=$2 WHERE mapping_id=$1`, mapping, tokenHash(secret))
			case "disable":
				_, err = tx.Exec(ctx, `UPDATE booking_calendars SET export_hash=NULL WHERE mapping_id=$1`, mapping)
			default:
				return invalidBooking("Choose enable, pause, rotate or disable.")
			}
			if err != nil {
				return err
			}
		}
		var err error
		response.Calendars, err = listCalendars(ctx, tx, connection, sources)
		return err
	})
	var denied *integration.CapabilityError
	if errors.As(err, &denied) {
		err = workConflict(denied.Error())
	}
	writeRecord(w, response, err)
}

func (a *app) exportCalendar(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("token")
	if !validToken(raw) {
		missing(w)
		return
	}
	hash := tokenHash(raw)
	ctx := r.Context()
	var items []exportedNightRange
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var connection, unit, mapping string
		if err := tx.QueryRow(ctx, `SELECT l.connection_id FROM booking_calendars c JOIN booking_mappings m ON c.mapping_id=m.id
            JOIN booking_listings l ON l.id=m.listing_key WHERE c.export_hash=$1`, hash).Scan(&connection); err != nil {
			return err
		}
		if _, err := calendarAccess(ctx, tx, connection, ""); err != nil {
			return err
		}
		// Recheck the secret and mapping after taking the connection lock.
		if err := tx.QueryRow(ctx, `SELECT m.unit_id,m.id FROM booking_calendars c JOIN booking_mappings m ON c.mapping_id=m.id
            JOIN booking_listings l ON l.id=m.listing_key WHERE c.export_hash=$1 AND m.ended_at IS NULL
               AND l.connection_id=$2 AND l.state='confirmed'`, hash, connection).Scan(&unit, &mapping); err != nil {
			return err
		}
		if err := checkRentalCalendar(ctx, tx, connection, mapping); err != nil {
			return err
		}
		// Two listings on one channel account can advertise the same unit.
		// Suppress only occupancy already observed through this mapping.
		rows, err := tx.Query(ctx, `SELECT b.id::text,b.arrival::text,b.departure::text,b.state,b.calendar_modified,b.calendar_sequence
            FROM booking_sync_stays b WHERE b.unit_id=$1 AND NOT EXISTS (
                SELECT FROM booking_sync_events e JOIN booking_streams s ON s.id=e.stream_id
                JOIN booking_record_routes r ON r.connection_id=s.connection_id AND r.kind=s.kind AND r.method=s.method AND r.external_id=e.record_key
                WHERE e.stay_id=b.id AND r.mapping_id=$2)
            UNION ALL SELECT 'local-'||unit_id||'-'||night,night::text,(night+1)::text,
                CASE WHEN settings @> '{"maintenance":true}' OR settings @> '{"hold":true}' THEN 'blocked' ELSE 'cancelled' END,
                modified,revision FROM booking_inventory_nights WHERE unit_id=$1 AND settings ?| ARRAY['maintenance','hold']
            ORDER BY 2,1`, unit, mapping)
		items, err = collect(rows, err, pgx.RowToStructByPos[exportedNightRange])
		return err
	})
	var denied *integration.CapabilityError
	if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied) {
		missing(w)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="occupancy.ics"`)
	w.Write(calendarBytes(items))
}
