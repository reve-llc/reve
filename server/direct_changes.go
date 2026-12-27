package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type directChangeView struct {
	Kind      string     `json:"kind"`
	Status    string     `json:"status"`
	Arrival   string     `json:"arrival,omitempty"`
	Departure string     `json:"departure,omitempty"`
	Until     *time.Time `json:"until,omitempty"`
}

func (t *directTrip) loadChange(ctx context.Context, tx pgx.Tx) error {
	if !t.Native || t.stay == "" {
		return nil
	}
	if err := tx.QueryRow(ctx, `SELECT revision FROM booking_sync_stays WHERE id=$1 AND connection_id=$2 AND unit_id=$3`, t.stay, t.connection, t.unit).Scan(&t.Revision); err != nil {
		return err
	}
	var c directChangeView
	err := tx.QueryRow(ctx, `SELECT p.request->>'kind',CASE
        WHEN p.outcome IN ('manual','approval','pending') AND (p.request->>'revision')::bigint<>$4 THEN 'superseded'
        WHEN p.outcome IN ('manual','approval') AND d.expires_at<=clock_timestamp() THEN 'expired'
        WHEN p.outcome IN ('manual','approval','pending') THEN 'review'
        WHEN p.outcome IN ('confirmed','declined') THEN p.outcome ELSE 'contact' END,
        coalesce(p.request->>'arrival',''),coalesce(p.request->>'departure',''),d.expires_at
        FROM direct_change_requests d JOIN booking_proposals p ON p.id=d.operation_id
        WHERE d.inquiry_id=$1 AND p.connection_id=$2 AND p.request->>'target'=$3
        ORDER BY d.requested_at DESC LIMIT 1`, t.ID, t.connection, t.stay, t.Revision).Scan(&c.Kind, &c.Status, &c.Arrival, &c.Departure, &c.Until)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	t.Change = &c
	return err
}

// Checking a replacement must leave the original nights occupied. Exclude
// only this guest's exact stay and keep every other conflict in force.
func (t directTrip) replacement(ctx context.Context, tx pgx.Tx, in directCommand) (directQuote, error) {
	var q directQuote
	if !t.Native || t.stay == "" || t.State != "confirmed" || t.Revision != in.Revision || t.Change != nil && t.Change.Status == "review" {
		return q, workConflict("Refresh this trip and check any pending request before changing it.")
	}
	s, err := directAccount(ctx, tx, t.Listing)
	if err != nil {
		return q, err
	}
	if !s.native || s.unit != t.unit || s.connection != t.connection || t.Arrival <= s.today {
		return q, workConflict("Contact the property about changes on or after arrival day.")
	}
	if in.Action == "cancel" {
		return q, nil
	}
	if in.Arrival == t.Arrival && in.Departure == t.Departure {
		return q, invalidBooking("Choose different dates.")
	}
	d := directDates{Listing: t.Listing, Guests: t.Guests, Arrival: in.Arrival, Departure: in.Departure}
	q, err = s.quote(ctx, tx, d, t.ref, t.stay)
	if err != nil {
		return q, err
	}
	if q.inventoryMoney != t.Quote {
		return q, workConflict("These dates change the agreed total or currency. Contact the property for a new offer.")
	}
	if in.Action == "modify" {
		if in.Quote != q.inventoryMoney || !slices.Equal(q.Nights, in.QuotedNights) {
			return q, workConflict("Check the latest rates and fees before changing dates.")
		}
		return q, in.verifyQuote(s, d, q, t.ID)
	}
	q.issue(s, d, t.ID)
	return q, nil
}

func (a *app) tripChangeQuote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Arrival   string `json:"arrival"`
		Departure string `json:"departure"`
		Revision  int64  `json:"revision"`
	}
	if !readJSONLimit(w, r, &in, 1024) || !a.allowAuthAttempts(w, r, authBudget{"guest-requote", 180, time.Minute}) {
		return
	}
	var q directQuote
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		session, err := currentGuest(ctx, tx, r)
		if err != nil {
			return err
		}
		t, _, err := loadTrip(ctx, tx, session, r.PathValue("id"))
		if err != nil {
			return err
		}
		if !t.Native {
			return pgx.ErrNoRows
		}
		if err = t.loadChange(ctx, tx); err != nil {
			return err
		}
		q, err = t.replacement(ctx, tx, directCommand{Revision: in.Revision, directDates: directDates{Arrival: in.Arrival, Departure: in.Departure}})
		return err
	})
	writeRecord(w, q, err)
}

func (t directTrip) change(ctx context.Context, tx pgx.Tx, p bookingPolicy, op string, in directCommand) error {
	if !t.Native || (in.Action != "modify" && in.Action != "cancel") {
		return pgx.ErrNoRows
	}
	if err := t.loadChange(ctx, tx); err != nil {
		return err
	}
	if _, err := t.replacement(ctx, tx, in); err != nil {
		return err
	}
	cmd := reservationCommand{Target: t.stay, Kind: in.Action, UnitID: t.unit, Revision: in.Revision}
	if in.Action == "modify" {
		cmd.Arrival, cmd.Departure = in.Arrival, in.Departure
		if err := cmd.recheckDirect(ctx, tx, p, t.stay); err != nil {
			return err
		}
	} else if in.Arrival != "" || in.Departure != "" || in.ExpiresAt != nil || in.QuoteID != "" {
		return invalidBooking("Submit the cancellation separately from a change of dates.")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO direct_change_requests(operation_id,inquiry_id,quote_id,expires_at)
        VALUES($1,$2,NULLIF($3,''),$4)`, op, t.ID, in.QuoteID, in.ExpiresAt); err != nil {
		return err
	}
	if err := (reservationChange{Action: "propose", ID: op, ConnectionID: p.connection, Command: cmd}).apply(ctx, tx, p.admin, p.property); err != nil {
		return err
	}
	// Show origin and any deadline alongside the existing approval controls.
	note := "Guest requested cancellation. Review the terms and any refund separately."
	if in.Action == "modify" {
		note = "Guest requested new dates at the same total. Approve before " + in.ExpiresAt.UTC().Format("02 Jan 2006 15:04:05 UTC") + " or discard the proposal."
	}
	_, err := tx.Exec(ctx, `UPDATE booking_proposals SET reason=concat_ws(' ', $2::text, nullif(reason,''))
        WHERE id=$1 AND outcome IN ('manual','approval')`, op, note)
	return err
}

func (c reservationCommand) verifyGuestChange(ctx context.Context, tx pgx.Tx, p bookingPolicy, op string) error {
	if !p.Native || c.Kind != "modify" && c.Kind != "cancel" {
		return nil
	}
	var d directDates
	var id, ref, arrival string
	var in directCommand
	err := tx.QueryRow(ctx, `SELECT i.id,i.reference,d.guests,c.external_id,s.arrival::text,coalesce(r.quote_id,''),r.expires_at
        FROM direct_change_requests r JOIN direct_trips d ON d.inquiry_id=r.inquiry_id
        JOIN booking_inquiries i ON i.id=d.inquiry_id JOIN booking_connections c ON c.id=i.connection_id
        JOIN booking_sync_stays s ON s.id=i.stay_id AND s.connection_id=c.id AND s.unit_id=i.unit_id
        WHERE r.operation_id=$1 AND s.id=$2 AND i.connection_id=$3 AND i.unit_id=$4`, op, c.Target, p.connection, c.UnitID).Scan(&id, &ref, &d.Guests, &d.Listing, &arrival, &in.QuoteID, &in.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		// Independent staff actions have no guest offer. A guest proposal
		// that no longer belongs to this stay cannot use this exception.
		var linked bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM direct_change_requests WHERE operation_id=$1)", op).Scan(&linked); err != nil {
			return err
		}
		if linked {
			return workConflict("The guest request no longer matches this reservation.")
		}
		return nil
	}
	if err != nil {
		return err
	}
	source, err := directAccount(ctx, tx, d.Listing)
	if err != nil {
		return err
	}
	if !source.native || source.connection != p.connection || source.unit != c.UnitID || arrival <= source.today {
		return workConflict("Check the current stay with the guest before changing it.")
	}
	if c.Kind == "cancel" {
		return nil
	}
	d.Arrival, d.Departure = c.Arrival, c.Departure
	q, err := source.quote(ctx, tx, d, ref, c.Target)
	if err != nil {
		return err
	}
	return in.verifyQuote(source, d, q, id)
}
