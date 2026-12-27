package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

func expireBookingRequests(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	_, err := db.Exec(ctx, `WITH locked AS MATERIALIZED (
        SELECT u.id FROM booking_units u WHERE EXISTS(SELECT FROM booking_inquiries i
            WHERE i.unit_id=u.id AND i.state='request' AND i.expires_at<=$1) ORDER BY u.id FOR UPDATE)
        UPDATE booking_inquiries SET state='expired',revision=revision+1
        WHERE state='request' AND expires_at<=$1 AND unit_id IN (SELECT id FROM locked)`, now)
	return err
}

// Imported revisions can skip intermediate states but cannot reopen a stay.
func validStayTransition(from, to string) bool {
	switch from {
	case "confirmed":
		return to == "confirmed" || to == "active" || to == "completed" || to == "cancelled" || to == "no_show"
	case "active":
		return to == "active" || to == "completed" || to == "cancelled"
	}
	return from == to
}

type reservationCommand struct {
	Kind      string     `json:"kind"`
	UnitID    string     `json:"unitId"`
	Target    string     `json:"target,omitempty"`
	Revision  int64      `json:"revision,omitempty"`
	Reference string     `json:"reference,omitempty"`
	Thread    string     `json:"thread,omitempty"`
	Guest     string     `json:"guest,omitempty"`
	Arrival   string     `json:"arrival,omitempty"`
	Departure string     `json:"departure,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

type reservationChange struct {
	Action       string             `json:"action"`
	ID           string             `json:"id"`
	ConnectionID string             `json:"connectionId"`
	Command      reservationCommand `json:"command"`
}

var reservationOperations = map[string]b.Operation{
	"create": b.OpCreateReservation, "accept": b.OpAcceptReservation, "decline": b.OpDeclineReservation,
	"cancel": b.OpCancelReservation, "modify": b.OpModifyReservation, "check_in": b.OpModifyReservation,
	"complete": b.OpModifyReservation, "no_show": b.OpModifyReservation,
}

func (c reservationCommand) validate() error {
	if !validID(c.UnitID) {
		return invalidBooking("Choose a mapped unit.")
	}
	if c.Kind == "inquire" || c.Kind == "create" {
		if c.Revision != 0 || c.Target != "" || !bookingText(c.Reference) || !bookingText(c.Thread) || !bookingText(c.Guest) {
			return invalidBooking("Include a synthetic guest, conversation ID and booking reference.")
		}
	} else if !validID(c.Target) || c.Revision < 1 || c.Guest != "" || c.Thread != "" || c.Reference != "" {
		return invalidBooking("Select the current inquiry or reservation revision.")
	}
	if c.Kind != "request" && c.ExpiresAt != nil {
		return invalidBooking("Only requests can have an expiry.")
	}
	if c.Kind == "create" || c.Kind == "inquire" || c.Kind == "modify" {
		arrival, err1 := time.Parse(time.DateOnly, c.Arrival)
		departure, err2 := time.Parse(time.DateOnly, c.Departure)
		if err1 != nil || err2 != nil || arrival.Year() < 1 || !departure.After(arrival) {
			return invalidBooking("Choose a departure after arrival.")
		}
	} else if c.Arrival != "" || c.Departure != "" {
		return invalidBooking("Only new bookings and date changes take dates.")
	}
	return nil
}

func lockReservationUnit(ctx context.Context, tx pgx.Tx, p bookingPolicy, unit string) error {
	return tx.QueryRow(ctx, `SELECT u.id FROM booking_units u WHERE u.property_id=$1 AND u.id=$2
        AND EXISTS(SELECT FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
            WHERE m.unit_id=u.id AND l.connection_id=$3 AND l.state='confirmed' AND m.ended_at IS NULL)
        FOR UPDATE`, p.property, unit, p.connection).Scan(&unit)
}

func (in reservationChange) apply(ctx context.Context, tx pgx.Tx, admin, property string) error {
	if !validID(in.ConnectionID) || !validID(in.ID) {
		return invalidBooking("Use a valid connection and operation ID.")
	}
	p, err := loadBookingPolicy(ctx, tx, admin, in.ConnectionID, property)
	if err != nil {
		return err
	}
	c := in.Command
	if in.Action == "propose" {
		if err = c.validate(); err != nil {
			return err
		}
		if err = lockReservationUnit(ctx, tx, p, c.UnitID); err != nil {
			return err
		}
		// Inbound pilot messages are observations, never outbound writes.
		if c.Kind == "inquire" || c.Kind == "request" {
			if p.direct() {
				return workConflict("Use the direct guest page for this listing.")
			}
			if !p.Simulator {
				return workConflict("Enable the booking simulator for this property first.")
			}
			if c.Kind == "inquire" {
				return c.startInquiry(ctx, tx, p, in.ID)
			}
			return c.startRequest(ctx, tx, p, in.ID)
		}
	}
	request, err := json.Marshal(c)
	if err != nil {
		return err
	}
	intent := bookingIntent{Workflow: "reservation", ID: in.ID, Operation: reservationOperations[c.Kind], Request: request}
	if in.Action == "propose" && (c.Kind == "create" || c.Kind == "accept") {
		var existing bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM booking_proposals WHERE id=$1)", in.ID).Scan(&existing); err != nil {
			return err
		}
		if existing {
			return p.act(ctx, tx, intent, in.Action, dispatchReservation)
		}
		if !p.direct() {
			if err = checkListingSales(ctx, tx, p.connection, c.UnitID, ""); err != nil {
				return err
			}
		}
		if err = refreshUnitProtection(ctx, tx, c.UnitID); err != nil {
			return err
		}
		intent.AcceptanceScope, intent.Protected, err = acceptanceScope(ctx, tx, c.UnitID)
		if err != nil {
			return err
		}
		if intent.Protected && p.Routes[intent.Operation].Mode == "automatic" {
			if c.Kind == "accept" {
				err = tx.QueryRow(ctx, `SELECT reference,arrival::text,departure::text FROM booking_inquiries
					WHERE id=$1 AND unit_id=$2 AND connection_id=$3 AND revision=$4 AND state='request'
					AND expires_at>clock_timestamp()`, c.Target, c.UnitID, p.connection, c.Revision).Scan(&c.Reference, &c.Arrival, &c.Departure)
				if errors.Is(err, pgx.ErrNoRows) {
					return workConflict("The booking changed or expired.")
				}
				if err != nil {
					return err
				}
			}
			if err = c.checkAvailability(ctx, tx, p, ""); err != nil {
				return err
			}
		}
	}
	return p.act(ctx, tx, intent, in.Action, dispatchReservation)
}

// Check the original immutable fields on redelivery, even if the inquiry
// has subsequently been converted, declined or expired.
func (c reservationCommand) startRequest(ctx context.Context, tx pgx.Tx, p bookingPolicy, id string) error {
	if c.ExpiresAt == nil || c.Revision != 1 {
		return invalidBooking("Include the initial inquiry revision and a request expiry time.")
	}
	var same bool
	err := tx.QueryRow(ctx, `SELECT id=$1 AND unit_id=$2 AND expires_at=$3 FROM booking_inquiries
        WHERE connection_id=$4 AND request_id=$5`, c.Target, c.UnitID, c.ExpiresAt, p.connection, id).Scan(&same)
	if err == nil {
		if !same {
			return workConflict("This operation already has a different request.")
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE booking_inquiries SET state='request',revision=revision+1,expires_at=$5,request_id=$6
        WHERE id=$1 AND connection_id=$2 AND unit_id=$3 AND revision=$4 AND state='inquiry' AND $5>clock_timestamp()`,
		c.Target, p.connection, c.UnitID, c.Revision, c.ExpiresAt, id)
	if err == nil && tag.RowsAffected() == 0 {
		return workConflict("Check the request expiry and reload the current inquiry.")
	}
	return err
}

func (c reservationCommand) startInquiry(ctx context.Context, tx pgx.Tx, p bookingPolicy, id string) error {
	tag, err := tx.Exec(ctx, `INSERT INTO booking_inquiries(id,connection_id,unit_id,reference,thread_id,guest,arrival,departure,state)
        SELECT $1,$2,$3,$4,$5,$6,$7,$8,'inquiry' WHERE NOT EXISTS(
            SELECT FROM booking_sync_stays WHERE connection_id=$2 AND identity='stay:'||$4 AND kind='reservation.read')
        ON CONFLICT DO NOTHING`, id, p.connection, c.UnitID, c.Reference, c.Thread, c.Guest, c.Arrival, c.Departure)
	if err == nil && tag.RowsAffected() == 0 {
		if c.Kind == "inquire" {
			var same bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_inquiries WHERE id=$1 AND connection_id=$2 AND unit_id=$3
                AND reference=$4 AND thread_id=$5 AND guest=$6 AND arrival=$7 AND departure=$8)`,
				id, p.connection, c.UnitID, c.Reference, c.Thread, c.Guest, c.Arrival, c.Departure).Scan(&same)
			if err != nil || same {
				return err
			}
		}
		return workConflict("This reference or conversation already exists. Check its history.")
	}
	return err
}

func dispatchReservation(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
	if a.Method != b.Simulation {
		return false, workConflict("Select the simulator in Booking accounts. Live reservation writes are unavailable.")
	}
	if !check {
		var c reservationCommand
		if err := json.Unmarshal(a.Request, &c); err != nil {
			return false, err
		}
		if err := lockReservationUnit(ctx, tx, p, c.UnitID); err != nil {
			return false, err
		}
		if c.Kind == "create" || c.Kind == "accept" {
			if !p.direct() {
				if err := checkListingSales(ctx, tx, p.connection, c.UnitID, ""); err != nil {
					return false, err
				}
			}
			if err := refreshUnitProtection(ctx, tx, c.UnitID); err != nil {
				return false, err
			}
			scope, protected, err := acceptanceScope(ctx, tx, c.UnitID)
			if err != nil {
				return false, err
			}
			var current bool
			if err = tx.QueryRow(ctx, `SELECT acceptance_scope IS NOT DISTINCT FROM $2::jsonb FROM booking_proposals WHERE id=$1`, a.ID, scope).Scan(&current); err != nil {
				return false, err
			}
			if !current || protected && a.Mode == "automatic" {
				return false, workConflict("The unit mapping or approval requirements changed. Discard this proposal and review the unit again.")
			}
		}
		stay, err := c.execute(ctx, tx, p, a.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, workConflict("The booking changed or the request expired. Refresh and check its history.")
		}
		if err != nil {
			return false, err
		}
		var inquiry *string
		if c.Kind == "decline" {
			inquiry = &c.Target
		}
		_, err = tx.Exec(ctx, `INSERT INTO booking_reservation_receipts(operation_id,stay_id,inquiry_id)
            VALUES($1,NULLIF($2,'')::uuid,$3)`, a.ID, stay, inquiry)
		if err != nil {
			return false, err
		}
	}
	var verified bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_reservation_receipts WHERE operation_id=$1)`, a.ID).Scan(&verified)
	return verified, err
}

// Execute only the proposal stored by the policy engine. The same transaction
// holds the connection and unit locks through verification and event creation.
func (c reservationCommand) execute(ctx context.Context, tx pgx.Tx, p bookingPolicy, id string) (string, error) {
	switch c.Kind {
	case "decline":
		err := tx.QueryRow(ctx, `UPDATE booking_inquiries SET state='declined',revision=revision+1
            WHERE id=$1 AND unit_id=$2 AND connection_id=$3 AND revision=$4
            AND state='request' AND expires_at>clock_timestamp() RETURNING id`, c.Target, c.UnitID, p.connection, c.Revision).Scan(&id)
		return "", err
	case "accept":
		err := tx.QueryRow(ctx, `SELECT reference,arrival::text,departure::text FROM booking_inquiries
            WHERE id=$1 AND unit_id=$2 AND connection_id=$3 AND revision=$4
            AND state='request' AND expires_at>clock_timestamp() FOR UPDATE`, c.Target, c.UnitID, p.connection, c.Revision).
			Scan(&c.Reference, &c.Arrival, &c.Departure)
		if err != nil {
			return "", err
		}
	case "create":
		if p.direct() {
			return "", workConflict("Use the direct guest page for this listing.")
		}
		if err := c.startInquiry(ctx, tx, p, id); err != nil {
			return "", err
		}
	default:
		return c.updateStay(ctx, tx, p)
	}
	if p.direct() {
		if err := c.recheckDirect(ctx, tx, p, ""); err != nil {
			return "", err
		}
	} else if err := c.checkAvailability(ctx, tx, p, ""); err != nil {
		return "", err
	}
	stay, result, err := mergeBookingStay(ctx, tx, bookingStream{ConnectionID: p.connection, Kind: b.OpReservations}, c.UnitID,
		bookingObservation{Reference: c.Reference, RecordID: c.Reference, Arrival: c.Arrival, Departure: c.Departure, Revision: 1, State: "confirmed"})
	if err == nil && result != "applied" {
		return "", workConflict("Check the existing reservation for this reference.")
	}
	if err == nil {
		err = protectSourceDates(ctx, tx, stay, true)
	}
	return stay, err
}

func (c reservationCommand) checkAvailability(ctx context.Context, tx pgx.Tx, p bookingPolicy, except string) error {
	var conflict bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_sync_stays WHERE unit_id=$1
        AND arrival<$3 AND departure>$2 AND state NOT IN ('cancelled','no_show')
        AND id IS DISTINCT FROM NULLIF($4,'')::uuid
        AND NOT EXISTS (SELECT FROM booking_inquiries i JOIN direct_trips d ON d.inquiry_id=i.id
            WHERE i.connection_id=booking_sync_stays.connection_id AND 'stay:'||i.reference=booking_sync_stays.identity
            AND booking_sync_stays.kind='availability.read' AND i.state='request' AND i.expires_at<=clock_timestamp())
        AND NOT(connection_id=$5 AND identity='stay:'||$6 AND kind='availability.read'
            AND EXISTS(SELECT FROM booking_connections WHERE id=$5 AND channel='direct'))
        UNION ALL SELECT FROM booking_guarded_dates WHERE unit_id=$1 AND arrival<$3 AND departure>$2
        UNION ALL SELECT FROM booking_inventory_nights WHERE unit_id=$1 AND night>=$2 AND night<$3
        AND (settings @> '{"maintenance":true}' OR settings @> '{"hold":true}'))`,
		c.UnitID, c.Arrival, c.Departure, except, p.connection, c.Reference).Scan(&conflict)
	if err == nil && conflict {
		return workConflict("Another reservation or block holds these nights. Review the calendar first.")
	}
	return err
}

func (c reservationCommand) updateStay(ctx context.Context, tx pgx.Tx, p bookingPolicy) (string, error) {
	var state, arrival, departure string
	err := tx.QueryRow(ctx, `SELECT state,arrival::text,departure::text FROM booking_sync_stays
        WHERE id=$1 AND connection_id=$2 AND unit_id=$3 AND revision=$4 AND kind='reservation.read' FOR UPDATE`,
		c.Target, p.connection, c.UnitID, c.Revision).Scan(&state, &arrival, &departure)
	if err != nil {
		return "", err
	}
	next := map[string]string{"cancel": "cancelled", "check_in": "active", "no_show": "no_show", "complete": "completed", "modify": state}[c.Kind]
	if (state != "confirmed" && state != "active") || !validStayTransition(state, next) ||
		c.Kind == "complete" && state != "active" || c.Kind == "check_in" && state != "confirmed" {
		return "", workConflict("This action is unavailable for the current stay status.")
	}
	if c.Kind == "modify" {
		if c.Arrival == arrival && c.Departure == departure || state == "active" && c.Arrival != arrival {
			return "", workConflict("Change the stay dates. After check-in only departure can move.")
		}
		if p.direct() {
			if err := c.recheckDirect(ctx, tx, p, c.Target); err != nil {
				return "", err
			}
		} else if err = c.checkAvailability(ctx, tx, p, c.Target); err != nil {
			return "", err
		}
		arrival, departure = c.Arrival, c.Departure
	}
	_, err = tx.Exec(ctx, `UPDATE booking_sync_stays SET state=$2,arrival=$3,departure=$4,revision=revision+1 WHERE id=$1`, c.Target, next, arrival, departure)
	if err == nil {
		err = protectSourceDates(ctx, tx, c.Target, true)
	}
	return c.Target, err
}
