package main

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
)

const bookingRetryLimit = 5

type bookingStream struct {
	Connector    string
	ID           string
	ConnectionID string
	Method       integration.ConnectionMethod
	Kind         integration.Operation
	Account      integration.BookingAccount
}

// lockBookingStream serializes overlapping sweeps and rechecks the controlling
// Admin's current scope, including work outside an interactive session.
func lockBookingStream(ctx context.Context, tx pgx.Tx, id, admin string) (bookingStream, error) {
	var s bookingStream
	var manager string
	err := tx.QueryRow(ctx, `SELECT s.id,c.id,s.method,s.kind,c.channel,c.external_id,c.manager_id,s.connector
		FROM booking_streams s JOIN booking_connections c ON c.id=s.connection_id
		WHERE s.id=$1 AND s.connector=CASE WHEN c.simulated THEN 'simulator' ELSE 'production' END
		FOR UPDATE OF c`, id).Scan(&s.ID, &s.ConnectionID, &s.Method, &s.Kind,
		&s.Account.Channel, &s.Account.ExternalID, &manager, &s.Connector)
	if err != nil {
		return s, err
	}
	if admin != "" && admin != manager {
		return s, pgx.ErrNoRows
	}
	properties, err := bookingProperties(ctx, tx, manager)
	if err != nil {
		return s, err
	}
	if err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+managedBookingConnection+`
		AND c.id=$3`, manager, properties, s.ConnectionID).Scan(&s.ConnectionID); err != nil {
		return s, err
	}
	return s, requireBookingMethod(ctx, tx, s.ConnectionID, s.Method, s.Kind)
}

// The adapter supplies a stable event key and a monotonically increasing
// position within its feed. Revision orders changes to one provider record,
// independently of delivery order. No raw provider data or guest details.
type bookingObservation struct {
	Position       int64                      `json:"position"`
	EventID        string                     `json:"eventId"`
	RecordID       string                     `json:"recordId"`
	Reference      string                     `json:"reference,omitempty"`
	Revision       int64                      `json:"revision"`
	ListingID      string                     `json:"listingId"`
	ExternalUnitID string                     `json:"externalUnitId"`
	Arrival        string                     `json:"arrival"`
	Departure      string                     `json:"departure"`
	State          string                     `json:"state"`
	Gross          *integration.BookingAmount `json:"gross,omitempty"`
}

func (e bookingObservation) valid(kind integration.Operation) bool {
	if v := e.Gross; v != nil && (kind != integration.OpReservations || v.Amount < 0 || v.Amount > 999999999999 || (v.Currency != "USD" && v.Currency != "DOP")) {
		return false
	}
	_, a := time.Parse(time.DateOnly, e.Arrival)
	_, d := time.Parse(time.DateOnly, e.Departure)
	return e.Position > 0 && e.Revision > 0 && bookingText(e.EventID) && bookingText(e.RecordID) &&
		(e.Reference == "" || bookingText(e.Reference)) && bookingText(e.ListingID) && bookingText(e.ExternalUnitID) &&
		a == nil && d == nil && e.Arrival >= "0001-01-01" && e.Arrival < e.Departure &&
		(e.State == "cancelled" || kind == integration.OpAvailability && e.State == "blocked" ||
			kind == integration.OpReservations && (e.State == "confirmed" || e.State == "active" || e.State == "completed" || e.State == "no_show"))
}

// stageBookingPage is the shared entry point after authenticating the source
// and locking its stream. Redelivery must match the complete original event.
func stageBookingPage(ctx context.Context, tx pgx.Tx, s bookingStream, page []bookingObservation) error {
	if len(page) == 0 || len(page) > 50 {
		return invalidBooking("Supply between one and 50 changes.")
	}
	duplicates := 0
	for _, e := range page {
		if !e.valid(s.Kind) {
			return invalidBooking("Check event identity, revision, property dates and state.")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO booking_sync_events(stream_id,position,event_key,record_key,data)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, s.ID, e.Position, e.EventID, e.RecordID, e)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var same bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_sync_events
				WHERE stream_id=$1 AND position=$2 AND data=$3::jsonb)`, s.ID, e.Position, e).Scan(&same); err != nil {
				return err
			}
			if !same {
				return workConflict("An event or position was reused with different data. Check the source feed.")
			}
			duplicates++
			continue
		}
		// Arrival of a missing change resumes a stalled stream immediately.
		if _, err = tx.Exec(ctx, `UPDATE booking_streams SET attempts=0,retry_at=NULL,problem=''
			WHERE id=$1 AND checkpoint=$2::bigint-1 AND problem='gap'`, s.ID, e.Position); err != nil {
			return err
		}
	}
	if duplicates > 0 {
		_, err := tx.Exec(ctx, "UPDATE booking_streams SET duplicate_deliveries=duplicate_deliveries+$2 WHERE id=$1", s.ID, duplicates)
		return err
	}
	return nil
}

type stagedBooking struct {
	ID    string
	Event bookingObservation
}

// pollBookingPage consumes a contiguous page and advances its checkpoint
// in the same transaction as the records and their outgoing acknowledgments.
// Replaying a quarantined event never advances the cursor or creates a new ack.
func pollBookingPage(ctx context.Context, tx pgx.Tx, s bookingStream, now time.Time, replay bool) error {
	var pos int64
	var attempts int
	var next *time.Time
	if err := tx.QueryRow(ctx, `SELECT checkpoint,attempts,retry_at FROM booking_streams WHERE id=$1`, s.ID).
		Scan(&pos, &attempts, &next); err != nil {
		return err
	}
	if replay {
		if _, err := tx.Exec(ctx, `UPDATE booking_streams SET attempts=0 WHERE id=$1`, s.ID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id,data FROM booking_sync_events WHERE stream_id=$1
			AND result IN ('waiting','review') ORDER BY replayed_at NULLS FIRST,position LIMIT 50`, s.ID)
		waiting, err := collect(rows, err, pgx.RowToStructByPos[stagedBooking])
		if err != nil {
			return err
		}
		for _, item := range waiting {
			if err := applyBookingEvent(ctx, tx, s, item); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE booking_sync_events SET replayed_at=$2 WHERE id=$1`, item.ID, now); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `WITH resumed AS (
			UPDATE booking_outbox o SET state='checking',available=$2,attempts=0
			FROM booking_sync_events e WHERE e.id=o.event_id AND e.stream_id=$1 AND o.state='review'
			RETURNING o.id)
			INSERT INTO booking_delivery_history(operation_id,outcome) SELECT id,'operator requested status check' FROM resumed`, s.ID, now); err != nil {
			return err
		}
	} else if attempts >= bookingRetryLimit || next != nil && next.After(now) {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT id,data FROM booking_sync_events WHERE stream_id=$1 AND position>$2
		ORDER BY position LIMIT 50`, s.ID, pos)
	page, err := collect(rows, err, pgx.RowToStructByPos[stagedBooking])
	if err != nil {
		return err
	}
	for _, item := range page {
		if item.Event.Position != pos+1 {
			return failBookingPage(ctx, tx, s.ID, now, pos, "gap")
		}
		if err := applyBookingEvent(ctx, tx, s, item); err != nil {
			return err
		}
		if s.Connector == "production" {
			_, err = tx.Exec(ctx, `INSERT INTO booking_source_receipts(event_id) VALUES($1)`, item.ID)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO booking_outbox(event_id,operation,available) VALUES($1,$2,$3)`,
				item.ID, integration.OpAcknowledge, now)
		}
		if err != nil {
			return err
		}
		pos++
	}
	_, err = tx.Exec(ctx, `UPDATE booking_streams SET checkpoint=$2,
        last_success=CASE WHEN $4 AND checkpoint=$2 THEN last_success ELSE $3 END,
        attempts=0,retry_at=NULL,problem=''
		WHERE id=$1`, s.ID, pos, now, replay && s.Connector == "production")
	return err
}

func failBookingPage(ctx context.Context, tx pgx.Tx, id string, now time.Time, pos int64, reason string) error {
	_, err := tx.Exec(ctx, `UPDATE booking_streams SET checkpoint=$2,attempts=LEAST(attempts+1,$5),
		retry_at=$3::timestamptz + interval '1 minute' * (1 << attempts),problem=$4 WHERE id=$1`,
		id, pos, now, reason, bookingRetryLimit)
	return err
}

func applyBookingEvent(ctx context.Context, tx pgx.Tx, s bookingStream, item stagedBooking) error {
	e := item.Event
	source := integration.BookingSource{Account: s.Account, Method: s.Method, Connector: s.Connector,
		ExternalID: e.RecordID, Revision: strconv.FormatInt(e.Revision, 10)}
	m, err := routeBookingRecord(ctx, tx, s.ConnectionID, source, s.Kind, e.ListingID, e.ExternalUnitID)
	result := "waiting"
	var stayID string
	var fault *workFault
	switch {
	case errors.As(err, &fault):
		result = "review"
	case err != nil:
		return err
	case m.State == "confirmed":
		stayID, result, err = mergeBookingStay(ctx, tx, s, m.UnitID, e)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE booking_sync_events SET result=$2,stay_id=NULLIF($3,'')::uuid WHERE id=$1`,
		item.ID, result, stayID)
	return err
}

// One connection lock covers identity, source links and revision decisions.
// An occupancy feed cannot overwrite a booking, even with a larger local
// revision. Same dates alone never identify an existing stay.
func mergeBookingStay(ctx context.Context, tx pgx.Tx, s bookingStream, unit string, e bookingObservation) (string, string, error) {
	// Serialize inventory decisions with every import, including holds
	// from other connections. Independent provider stays remain visible.
	if err := tx.QueryRow(ctx, "SELECT id FROM booking_units WHERE id=$1 FOR UPDATE", unit).Scan(&unit); err != nil {
		return "", "", err
	}
	if echo, err := inventoryEcho(ctx, tx, s, unit, e); err != nil || echo {
		return "", "echo", err
	}
	identity := "stay:" + e.Reference
	if e.Reference == "" {
		identity = "stay:" + e.RecordID
		if s.Kind == integration.OpAvailability {
			identity = "block:" + e.RecordID
		}
	}
	type match struct {
		ID, Unit, Identity, State string
		Kind                      integration.Operation
		Revision                  int64
		Same                      bool
	}
	rows, err := tx.Query(ctx, `SELECT b.id,b.unit_id,b.identity,b.state,b.kind,b.revision,
		(b.state=$5 AND b.arrival=$6 AND b.departure=$7)
		FROM booking_sync_stays b WHERE b.connection_id=$1 AND (b.identity=$2 OR b.id IN (
			SELECT e.stay_id FROM booking_sync_events e JOIN booking_streams s ON s.id=e.stream_id
			WHERE s.connection_id=$1 AND s.kind=$3 AND e.record_key=$4 AND e.stay_id IS NOT NULL))
		ORDER BY b.identity=$2 LIMIT 3`, s.ConnectionID, identity, s.Kind, e.RecordID, e.State, e.Arrival, e.Departure)
	candidates, err := collect(rows, err, pgx.RowToStructByPos[match])
	if err != nil {
		return "", "", err
	}
	if len(candidates) == 0 {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO booking_sync_stays(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, s.ConnectionID, unit, identity, s.Kind, e.Revision, e.Arrival, e.Departure, e.State).Scan(&id)
		return id, "applied", err
	}
	m := candidates[0]
	// A newer change to the same provisional calendar UID may finally
	// include its provider reference. Preserve every source and the stable
	// reservation ID if a reservation already arrived by another method.
	if s.Kind == integration.OpAvailability && m.Kind == s.Kind && m.Identity == "block:"+e.RecordID &&
		e.Reference != "" && m.Unit == unit && e.Revision > m.Revision {
		switch {
		case len(candidates) == 1:
			if _, err := tx.Exec(ctx, `UPDATE booking_sync_stays SET identity=$2 WHERE id=$1`, m.ID, identity); err != nil {
				return "", "", err
			}
			m.Identity = identity
		case len(candidates) == 2 && candidates[1].Unit == unit && candidates[1].Identity == identity &&
			candidates[1].Kind == integration.OpReservations:
			if _, err := tx.Exec(ctx, `UPDATE booking_sync_events SET stay_id=$2 WHERE stay_id=$1`, m.ID, candidates[1].ID); err != nil {
				return "", "", err
			}
			_, err := tx.Exec(ctx, `DELETE FROM booking_sync_stays WHERE id=$1`, m.ID)
			return candidates[1].ID, "linked", err
		}
	}
	switch {
	case len(candidates) > 1 || m.Unit != unit || e.Reference != "" && m.Identity != identity:
		return "", "review", nil
	case m.Kind == integration.OpReservations && s.Kind == integration.OpAvailability:
		return m.ID, "linked", nil
	case m.Kind == s.Kind && e.Revision < m.Revision:
		return m.ID, "stale", nil
	case m.Kind == s.Kind && e.Revision == m.Revision:
		if !m.Same {
			return "", "review", nil
		}
		// A corroborating source may omit the gross. If both sources
		// supplied it for this revision, require identical minor units
		// and currency before linking a second event to the stay.
		if e.Gross != nil {
			var conflict bool
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_sync_events
				WHERE stay_id=$1 AND data->>'revision'=$2 AND data->'gross'<>$3::jsonb)`,
				m.ID, strconv.FormatInt(e.Revision, 10), e.Gross).Scan(&conflict)
			if err != nil {
				return "", "", err
			}
			if conflict {
				return "", "review", nil
			}
		}
		return m.ID, "linked", nil
	case m.Kind == integration.OpReservations && !validStayTransition(m.State, e.State):
		return "", "review", nil
	}
	_, err = tx.Exec(ctx, `UPDATE booking_sync_stays SET kind=$2,revision=$3,arrival=$4,departure=$5,state=$6 WHERE id=$1`,
		m.ID, s.Kind, e.Revision, e.Arrival, e.Departure, e.State)
	return m.ID, "applied", err
}

// A failed page rolls back atomically. Its retry budget lives outside that
// savepoint so malformed data cannot make one account monopolize the sweep.
func runBookingSync(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	rows, err := db.Query(ctx, `SELECT s.id FROM booking_streams s JOIN booking_methods m
		USING(connection_id,method,connector) WHERE s.connector='simulator' AND m.revoked_at IS NULL
		AND m.health='healthy' ORDER BY s.last_success NULLS FIRST,s.id`)
	ids, err := collect(rows, err, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// A stalled method must leave time for the other accounts.
		streamCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := pgx.BeginFunc(streamCtx, db, func(tx pgx.Tx) error {
			ctx := streamCtx
			s, err := lockBookingStream(ctx, tx, id, "")
			if err != nil {
				return err
			}
			err = pgx.BeginFunc(ctx, tx, func(page pgx.Tx) error {
				return pollBookingPage(ctx, page, s, now, false)
			})
			if err == nil {
				return nil
			}
			var pos int64
			if scan := tx.QueryRow(ctx, `SELECT checkpoint FROM booking_streams WHERE id=$1`, id).Scan(&pos); scan != nil {
				return scan
			}
			return failBookingPage(ctx, tx, id, now, pos, "import")
		})
		var denied *integration.CapabilityError
		if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied) {
			cancel()
			continue
		}
		if err == nil {
			err = drainBookingOutbox(streamCtx, db, id, now, simulatedBookingDelivery{db})
		}
		cancel()
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
