package main

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

const bookingRetryLimit = 5

type bookingStream struct {
	beds         *bedsBinding
	Webhook      bool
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
	Agoda          *channel.AgodaPlan         `json:"agoda,omitempty"`
	Expedia        *channel.ExpediaStay       `json:"expedia,omitempty"`
	BookingCom     *bookingRoomEvent          `json:"bookingCom,omitempty"`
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
	if v := e.Gross; v != nil && (kind != integration.OpReservations || v.Amount < 0 || v.Amount > integration.MaxReservationGross || (v.Currency != "USD" && v.Currency != "DOP")) {
		return false
	}
	_, a := time.Parse(time.DateOnly, e.Arrival)
	_, d := time.Parse(time.DateOnly, e.Departure)
	return e.Position > 0 && e.Revision > 0 && bookingText(e.EventID) && bookingText(e.RecordID) &&
		(e.Reference == "" || bookingText(e.Reference)) && bookingText(e.ListingID) && (bookingText(e.ExternalUnitID) || e.unallocated()) &&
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
	// Serialize the first durable evidence with local acceptance, even if a
	// feed gap delays application. Use the same unit order as reconciliation.
	listings, rooms := make([]string, len(page)), make([]string, len(page))
	for i, e := range page {
		listings[i], rooms[i] = e.ListingID, e.ExternalUnitID
	}
	if _, err := tx.Exec(ctx, `SELECT u.id FROM booking_units u JOIN booking_mappings m ON m.unit_id=u.id
		JOIN booking_listings l ON l.id=m.listing_key
		JOIN unnest($2::text[],$3::text[]) d(listing,room) ON d.listing=l.listing_id AND d.room=l.external_unit_id
		WHERE l.connection_id=$1 AND m.ended_at IS NULL ORDER BY u.id FOR UPDATE OF u`, s.ConnectionID, listings, rooms); err != nil {
		return err
	}
	for _, e := range page {
		if e.Agoda != nil && (s.Account.Channel != integration.Agoda || s.Method != integration.OfficialAPI || s.Kind != integration.OpReservations) {
			return invalidBooking("Choose the Agoda reservation feed.")
		}
		if s.Account.Channel == integration.Expedia && s.Method == integration.OfficialAPI && s.Kind == integration.OpReservations {
			if err := s.checkLodging(ctx, tx, e); err != nil {
				return err
			}
		} else if e.Expedia != nil {
			return invalidBooking("Choose the Expedia reservation feed.")
		}
	}
	if s.bookingComAPI() {
		if err := s.validateRooms(ctx, tx, page); err != nil {
			return err
		}
	} else {
		for _, e := range page {
			if e.BookingCom != nil {
				return invalidBooking("Choose the Booking.com reservation feed.")
			}
		}
	}
	profile, _ := channel.Lookup(s.Account.Channel)
	if s.Connector == "production" && s.Method == integration.OfficialAPI && profile.Guided() {
		// No financial access is inferred from reservation scope.
		for _, e := range page {
			if s.Account.Channel == integration.Vrbo && e.RecordID != e.Reference {
				return invalidBooking("Use the verified Vrbo reservation ID as the record and reference.")
			}
			if !emailKey.MatchString(e.Reference) || e.Gross != nil {
				return invalidBooking("Supply a verified reservation reference without financial data.")
			}
			if e.unallocated() {
				continue
			}
			// Pin the assignment before committing even a noncontiguous
			// webhook. It must not follow a remap while waiting for a gap.
			source := integration.BookingSource{Account: s.Account, Method: s.Method, Connector: s.Connector, ExternalID: e.RecordID}
			mapped, err := routeBookingRecord(ctx, tx, s.ConnectionID, source, s.Kind, e.ListingID, e.ExternalUnitID)
			if err != nil {
				return err
			}
			if mapped.State == "confirmed" && s.Account.Channel == integration.Agoda {
				if err := s.pinAgoda(ctx, tx, mapped, e); err != nil {
					return err
				}
			}
			if mapped.State == "confirmed" && s.Account.Channel == integration.Expedia {
				if err := s.pinLodging(ctx, tx, mapped, e); err != nil {
					return err
				}
			}
			if mapped.State != "confirmed" && mapped.State != "retired" {
				return pgx.ErrNoRows
			}
		}
	}
	duplicates := 0
	for _, e := range page {
		if !e.valid(s.Kind) {
			return invalidBooking("Check event identity, revision, property dates and state.")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO booking_sync_events(stream_id,position,event_key,record_key,data,webhook)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, s.ID, e.Position, e.EventID, e.RecordID, e, s.Webhook)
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
		if e.unallocated() {
			if err := s.holdExpediaRooms(ctx, tx, e, e.Expedia.Type); err != nil {
				return err
			}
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
	Webhook bool
	ID      string
	Event   bookingObservation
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
		rows, err := tx.Query(ctx, `SELECT webhook,id,data FROM booking_sync_events WHERE stream_id=$1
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
	rows, err := tx.Query(ctx, `SELECT webhook,id,data FROM booking_sync_events WHERE stream_id=$1 AND position>$2
		ORDER BY position LIMIT 50`, s.ID, pos)
	page, err := collect(rows, err, pgx.RowToStructByPos[stagedBooking])
	if err != nil {
		return err
	}
	for i, item := range page {
		if d := item.Event.BookingCom; d != nil && d.Delivery == item.Event.EventID {
			// The 50-row window can end inside a delivery after a gap.
			// Leave the entire group for the next sweep in that case.
			if len(page)-i < d.Count {
				break
			}
		}
		if item.Event.Position != pos+1 {
			return failBookingPage(ctx, tx, s.ID, now, pos, "gap")
		}
		if err := applyBookingEvent(ctx, tx, s, item); err != nil {
			return err
		}
		if s.Connector == "production" || s.Connector == "beds24" {
			_, err = tx.Exec(ctx, `INSERT INTO booking_source_receipts(event_id) VALUES($1)`, item.ID)
		}
		if err != nil {
			return err
		}
		d := item.Event.BookingCom
		if d == nil && s.Connector == "simulator" || d != nil && d.Delivery == item.Event.EventID && d.Format != "b-xml" {
			var destination []byte
			if s.Connector == "production" {
				bridge, err := s.bridge(ctx, tx)
				if err != nil {
					return err
				}
				destination = tokenHash(bridge.endpoint)
			}
			_, err = tx.Exec(ctx, `INSERT INTO booking_outbox(event_id,operation,available,destination_hash) VALUES($1,$2,$3,$4)`,
				item.ID, integration.OpAcknowledge, now, destination)
		}
		if err != nil {
			return err
		}
		pos++
	}
	_, err = tx.Exec(ctx, `UPDATE booking_streams SET checkpoint=$2,last_attempt=$3,
        last_success=CASE WHEN $4 AND checkpoint=$2 THEN last_success ELSE $3 END,
        attempts=0,retry_at=NULL,problem=''
		WHERE id=$1`, s.ID, pos, now, replay && s.Connector == "production")
	return err
}

func failBookingPage(ctx context.Context, tx pgx.Tx, id string, now time.Time, pos int64, reason string) error {
	_, err := tx.Exec(ctx, `UPDATE booking_streams SET checkpoint=$2,last_attempt=$3,attempts=LEAST(attempts+1,$5),
		retry_at=$3::timestamptz + interval '1 minute' * (1 << attempts),problem=$4 WHERE id=$1`,
		id, pos, now, reason, bookingRetryLimit)
	return err
}

func applyBookingEvent(ctx context.Context, tx pgx.Tx, s bookingStream, item stagedBooking) error {
	e := item.Event
	s.Webhook = item.Webhook
	if e.unallocated() {
		_, err := tx.Exec(ctx, `UPDATE booking_sync_events SET result='unallocated' WHERE id=$1`, item.ID)
		return err
	}
	if s.Account.Channel == integration.Expedia && s.Method == integration.OfficialAPI && s.Kind == integration.OpReservations {
		if err := s.checkLodging(ctx, tx, e); err != nil {
			return err
		}
	}
	source := integration.BookingSource{Account: s.Account, Method: s.Method, Connector: s.Connector,
		ExternalID: e.RecordID, Revision: strconv.FormatInt(e.Revision, 10)}
	var m integration.PropertyMapping
	var err error
	if s.beds != nil {
		m, err = s.beds.route(ctx, tx, e)
	} else {
		m, err = routeBookingRecord(ctx, tx, s.ConnectionID, source, s.Kind, e.ListingID, e.ExternalUnitID)
	}
	if err == nil && m.State == "confirmed" && s.Account.Channel == integration.BookingCom && e.Reference != "" {
		err = s.pinBookingRoom(ctx, tx, m, e)
	}
	if err == nil && m.State == "confirmed" && s.Account.Channel == integration.Expedia && e.Reference != "" {
		err = s.pinLodging(ctx, tx, m, e)
	}
	if err == nil && m.State == "confirmed" && s.Account.Channel == integration.Agoda {
		err = s.pinAgoda(ctx, tx, m, e)
	}
	result := "waiting"
	var stayID string
	var fault *workFault
	switch {
	case errors.As(err, &fault), err == nil && m.State == "retired":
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
	if err != nil {
		return err
	}
	switch result {
	case "applied", "linked":
		if s.Account.Channel == integration.Expedia && s.Kind == integration.OpReservations {
			if err := s.releaseExpediaHolds(ctx, tx, e); err != nil {
				return err
			}
		}
		if err = protectSourceDates(ctx, tx, stayID, false); err != nil {
			return err
		}
		// Escalate a competing external confirmation in the importing
		// transaction. Both stays and the disputed local nights survive.
		_, err = tx.Exec(ctx, `INSERT INTO booking_unit_protections(unit_id,reason,arrival,departure)
			SELECT a.unit_id,'overlap',greatest(a.arrival,b.arrival),least(a.departure,b.departure)
			FROM booking_sync_stays a JOIN booking_sync_stays b ON a.unit_id=b.unit_id
			WHERE a.id=$1 AND a.id<>b.id AND a.state NOT IN ('cancelled','no_show')
			AND b.state NOT IN ('cancelled','no_show') AND a.arrival<b.departure AND b.arrival<a.departure
			AND a.kind='reservation.read' AND b.kind='reservation.read' ON CONFLICT DO NOTHING`, stayID)
		return err
	case "review":
		// A changed reference or listing cannot transfer a source link. If
		// the incoming listing is mapped, still close those nights.
		if e.State != "cancelled" && e.State != "no_show" {
			return protectUnmatched(ctx, tx, s.ConnectionID, item.ID, e)
		}
	}
	return nil
}

// Disputes are occupancy only. Existing inventory, calendar export and
// acceptance checks see these blocks under the same physical unit lock.
// The immutable event identifies the evidence even after another replay.
func protectUnmatched(ctx context.Context, tx pgx.Tx, connection, key string, e bookingObservation) error {
	_, err := tx.Exec(ctx, `INSERT INTO booking_sync_stays(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
		SELECT l.connection_id,u.id,'dispute:'||$4,'availability.read',1,$5,$6,'blocked'
		FROM booking_listings l JOIN booking_mappings m ON m.listing_key=l.id
		JOIN booking_units u ON u.id=m.unit_id
		WHERE l.connection_id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3
		AND l.state='confirmed' AND m.ended_at IS NULL
		AND NOT EXISTS(SELECT FROM booking_sync_stays b WHERE b.connection_id=l.connection_id AND b.unit_id=u.id
		    AND b.identity='stay:'||$7 AND b.state NOT IN ('cancelled','no_show') AND b.arrival<=$5 AND b.departure>=$6)
		FOR UPDATE OF u ON CONFLICT DO NOTHING`, connection, e.ListingID, e.ExternalUnitID, key, e.Arrival, e.Departure, e.Reference)
	return err
}

// The Admin's verified local cancellation covers the known itinerary.
// An external cancellation can retire only that source's support. Every
// other active source still needs a block, even on identical dates.
func protectSourceDates(ctx context.Context, tx pgx.Tx, stay string, local bool) error {
	_, err := tx.Exec(ctx, `WITH heads AS (
		SELECT 'dispute:'||e.stream_id||':'||e.record_key AS identity,e.arrival,e.departure,b.connection_id,b.unit_id,
			e.state NOT IN ('cancelled','no_show') AND (
				e.arrival<b.arrival OR e.departure>b.departure OR
				b.state IN ('cancelled','no_show') AND NOT $2::boolean AND NOT EXISTS(
					SELECT FROM booking_reservation_receipts r JOIN booking_proposals p ON p.id=r.operation_id
					WHERE r.stay_id=b.id AND p.request->>'kind' IN ('cancel','no_show')
					AND p.dispatched_at>=e.received_at)) AS disputed
		FROM booking_sync_stays b JOIN booking_current_sources e ON e.stay_id=b.id
		WHERE b.id=$1
	), retired AS (
		UPDATE booking_sync_stays hold SET state='cancelled',revision=hold.revision+1
		FROM heads h WHERE hold.connection_id=h.connection_id AND hold.unit_id=h.unit_id
		AND hold.identity=h.identity AND hold.state='blocked' AND NOT h.disputed
	)
	INSERT INTO booking_sync_stays AS hold(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
		SELECT connection_id,unit_id,identity,'availability.read',1,arrival,departure,'blocked'
		FROM heads WHERE disputed
		ON CONFLICT (connection_id,identity) DO UPDATE SET state='blocked',revision=hold.revision+1,
			arrival=excluded.arrival,departure=excluded.departure
		WHERE hold.unit_id=excluded.unit_id AND
			(hold.state,hold.arrival,hold.departure)<>(excluded.state,excluded.arrival,excluded.departure)`, stay, local)
	return err
}

// The connection lock serializes source identity decisions. Only a verified
// link or explicit reference can join different streams, never a record key,
// guest name or date. Local commands have no incoming stream.
func mergeBookingStay(ctx context.Context, tx pgx.Tx, s bookingStream, unit string, e bookingObservation) (string, string, error) {
	if err := tx.QueryRow(ctx, "SELECT id FROM booking_units WHERE id=$1 FOR UPDATE", unit).Scan(&unit); err != nil {
		return "", "", err
	}
	if echo, err := inventoryEcho(ctx, tx, s, unit, e); err != nil || echo {
		return "", "echo", err
	}

	var prior bookingObservation
	var linked, knownRef string
	if s.ID != "" {
		err := tx.QueryRow(ctx, `SELECT stay_id,data,CASE WHEN b.identity LIKE 'stay:%' THEN substr(b.identity,6) ELSE '' END
			FROM booking_current_sources e JOIN booking_sync_stays b ON b.id=e.stay_id
			WHERE e.stream_id=$1 AND e.record_key=$2`,
			s.ID, e.RecordID).Scan(&linked, &prior, &knownRef)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", "", err
		}
		if e.Revision < prior.Revision {
			return linked, "stale", nil
		}
		if e.Revision == prior.Revision {
			if e.BookingCom != nil && prior.BookingCom != nil && e.BookingCom.RatePlan != prior.BookingCom.RatePlan || e.Arrival != prior.Arrival || e.Departure != prior.Departure || e.State != prior.State || e.Reference != prior.Reference {
				return "", "review", nil
			}
			if e.Gross != nil {
				var conflict bool
				err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_sync_events WHERE stream_id=$1
					AND record_key=$2 AND data->>'revision'=$3 AND result IN ('applied','linked')
					AND data->'gross'<>$4::jsonb)`, s.ID, e.RecordID, strconv.FormatInt(e.Revision, 10), e.Gross).Scan(&conflict)
				if err != nil {
					return "", "", err
				}
				if conflict {
					return "", "review", nil
				}
			}
			return linked, "linked", nil
		}
		if knownRef != "" {
			if e.Reference != "" && e.Reference != knownRef {
				return "", "review", nil
			}
			if e.Reference == "" {
				e.Reference = knownRef
			}
		}
	}

	identity, kind, state := "stay:"+e.Reference, s.Kind, e.State
	if e.Reference == "" {
		identity = "source:" + s.ID + ":" + e.RecordID
		kind = integration.OpAvailability
		if state != "cancelled" && state != "no_show" {
			state = "blocked"
		}
	}
	release := state == "cancelled" || state == "no_show"
	if release && (s.Method == integration.Browser || kind == integration.OpAvailability && (linked == "" || prior.Arrival != e.Arrival || prior.Departure != e.Departure)) {
		return "", "review", nil
	}
	type match struct {
		ID, Unit, Identity, State string
		Kind                      integration.Operation
		Revision                  int64
		SameDates                 bool
	}
	rows, err := tx.Query(ctx, `SELECT id,unit_id,identity,state,kind,revision,arrival=$4 AND departure=$5
		FROM booking_sync_stays WHERE connection_id=$1 AND (identity=$2 OR id=NULLIF($3,'')::uuid)
		ORDER BY identity=$2`, s.ConnectionID, identity, linked, e.Arrival, e.Departure)
	candidates, err := collect(rows, err, pgx.RowToStructByPos[match])
	if err != nil {
		return "", "", err
	}
	if len(candidates) == 0 {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO booking_sync_stays(connection_id,unit_id,identity,kind,revision,arrival,departure,state)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, s.ConnectionID, unit, identity, kind, e.Revision, e.Arrival, e.Departure, state).Scan(&id)
		return id, "applied", err
	}
	m := candidates[0]
	if m.Unit != unit {
		return "", "review", nil
	}
	// A newer change may supply a reference for a provisional block.
	// Move its history to the existing stay without firing a second stay event.
	if m.Identity != identity {
		if m.Kind != integration.OpAvailability || knownRef != "" || linked != m.ID {
			return "", "review", nil
		}
		if len(candidates) == 2 {
			if candidates[1].Unit != unit || candidates[1].Kind != integration.OpReservations {
				return "", "review", nil
			}
			if _, err := tx.Exec(ctx, `UPDATE booking_sync_events SET stay_id=$2 WHERE stay_id=$1`, m.ID, candidates[1].ID); err != nil {
				return "", "", err
			}
			if _, err = tx.Exec(ctx, `DELETE FROM booking_sync_stays WHERE id=$1`, m.ID); err != nil {
				return "", "", err
			}
			m = candidates[1]
		} else if _, err = tx.Exec(ctx, `UPDATE booking_sync_stays SET identity=$2 WHERE id=$1`, m.ID, identity); err != nil {
			return "", "", err
		}
	}
	if m.Kind == integration.OpReservations && kind == integration.OpAvailability {
		return m.ID, "linked", nil
	}
	if m.Kind == kind && m.State == state && m.SameDates {
		return m.ID, "linked", nil
	}
	if m.Kind == integration.OpReservations && !validStayTransition(m.State, state) {
		// Never resurrect a terminal stay. A later independent source is
		// still evidence of occupancy, unlike a rejected reopening from
		// a source already covered by its own or an Admin cancellation.
		if linked == m.ID && (prior.State == "cancelled" || prior.State == "no_show") {
			return linked, "stale", nil
		}
		if linked == m.ID && (m.State == "cancelled" || m.State == "no_show") {
			var local bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_reservation_receipts r
				JOIN booking_proposals p ON p.id=r.operation_id WHERE r.stay_id=$1 AND p.request->>'kind' IN ('cancel','no_show'))`, m.ID).Scan(&local); err != nil {
				return "", "", err
			}
			if local {
				return linked, "stale", nil
			}
		}
		if !release && (m.State == "cancelled" || m.State == "no_show") {
			return m.ID, "linked", nil
		}
		return "", "review", nil
	}
	if s.ID != "" && m.Kind == kind {
		var otherRecord, authoritative bool
		err = tx.QueryRow(ctx, `SELECT
			EXISTS(SELECT FROM booking_current_sources WHERE stay_id=$1 AND stream_id=$2 AND record_key<>$3),
			EXISTS(SELECT FROM booking_current_sources h WHERE h.stay_id=$1 AND h.kind='reservation.read' AND h.stream_id<>$2
				AND (h.method='api' OR h.connector='beds24' AND $4 AND EXISTS(
					SELECT FROM beds_consents c WHERE c.mapping_id=h.mapping_id AND c.enabled)))`,
			m.ID, s.ID, e.RecordID, s.Method != integration.OfficialAPI).Scan(&otherRecord, &authoritative)
		if err != nil {
			return "", "", err
		}
		if otherRecord {
			return "", "review", nil
		}
		if release && !m.SameDates {
			if linked == m.ID && prior.Arrival == e.Arrival && prior.Departure == e.Departure {
				return m.ID, "linked", nil
			}
			return "", "review", nil
		}
		// Keep the API's dates when independent observations disagree.
		// The other source's own head advances and protects its full range.
		if !release && (authoritative || s.Method == integration.Browser) {
			return m.ID, "linked", nil
		}
	}
	// The local version orders domain changes. A source's first reservation
	// can replace a calendar block regardless of its sequence number.
	version := e.Revision
	if m.Kind == kind {
		version = max(version, m.Revision+1)
	}
	_, err = tx.Exec(ctx, `UPDATE booking_sync_stays SET kind=$2,revision=$3,arrival=$4,departure=$5,state=$6 WHERE id=$1`,
		m.ID, kind, version, e.Arrival, e.Departure, state)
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
