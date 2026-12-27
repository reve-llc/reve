package main

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

// External quotes belong to the channel. Pin the scope and every relevant
// local pricing change at preparation. The Admin checks the live total again
// at start, while the unit lock excludes a competing local acceptance.
func (h hostScope) reservationScope(ctx context.Context, tx pgx.Tx, fields map[string]string) (string, error) {
	if err := refreshUnitProtection(ctx, tx, h.unit); err != nil {
		return "", err
	}
	approval, _, err := acceptanceScope(ctx, tx, h.unit)
	if err != nil {
		return "", err
	}
	var scope string
	// A provider quote may not identify a plan. In that case every pricing
	// change on the same listing and dates requires a fresh review.
	var pending bool
	err = tx.QueryRow(ctx, `SELECT jsonb_build_object('approval',$1::jsonb,
        'changes',coalesce(array_agg(a.id ORDER BY a.id),'{}'))::text,coalesce(bool_or(a.checked_at IS NULL),false)
        FROM booking_host_actions a JOIN booking_mappings m ON m.id=a.mapping_id
        JOIN booking_listings l ON l.id=m.listing_key WHERE l.connection_id=$2 AND l.listing_id=$3
        AND feature BETWEEN 15 AND 17 AND started_at IS NOT NULL
        AND (fields->>'arrival' IS NULL OR fields->>'arrival'<=$5 AND fields->>'departure'>$4)`,
		approval, h.connection, h.listing, fields["arrival"], fields["departure"]).Scan(&scope, &pending)
	if err == nil && pending {
		return "", workConflict("Verify pending pricing changes on this listing first.")
	}
	return scope, err
}

func (h hostScope) verifyReservationAccess(v hostView, feature int, fields map[string]string) error {
	if len(v.Methods[b.OpReservations]) == 0 {
		return workConflict("Restore verified reservation access before changing this booking.")
	}
	var manual []b.Operation
	switch {
	case v.Rental != nil:
		manual = v.Rental.Manual
	case v.Lodging != nil:
		manual = v.Lodging.Manual
	case v.Agoda != nil:
		manual = v.Agoda.Manual
	default:
		return nil
	}
	op := b.OpModifyReservation
	if feature == 18 {
		op = b.Operation("reservation." + fields["decision"])
	}
	if feature == 21 {
		op = b.OpCancelReservation
	}
	if !slices.Contains(manual, op) {
		return workConflict("Restore manual permission for " + string(op) + " before proceeding.")
	}
	return nil
}

func (h hostScope) startReservation(ctx context.Context, tx pgx.Tx, v hostView, in hostCommand, fields map[string]string) error {
	if err := h.verifyReservationAccess(v, in.Feature, fields); err != nil {
		return err
	}
	var pending bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_host_actions a JOIN booking_host_actions target ON target.id=$1
        WHERE a.mapping_id=target.mapping_id AND a.started_at IS NOT NULL AND a.feature BETWEEN 18 AND 21
        AND (a.stay_id=target.stay_id AND a.checked_at IS NULL OR a.fields->>'request'=target.fields->>'request'
        AND (a.checked_at IS NULL OR a.outcome='verified')))`, in.ID).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return workConflict("Check the previous decision for this reservation first.")
	}
	if in.Feature == 19 || in.Feature == 20 {
		var valid bool
		if err := tx.QueryRow(ctx, `SELECT CASE WHEN a.feature=20 THEN (s.arrival,s.departure)<>((a.fields->>'arrival')::date,(a.fields->>'departure')::date)
            AND (s.state<>'active' OR s.arrival::text=a.fields->>'arrival')
            WHEN s.state='confirmed' THEN a.fields->>'status' IN ('active','no_show')
            ELSE s.state='active' AND a.fields->>'status'='completed' END
            FROM booking_host_actions a JOIN booking_sync_stays s ON s.id=a.stay_id WHERE a.id=$1`, in.ID).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return workConflict("Review the stay status and dates. Only departure can change after check-in.")
		}
	}
	if in.Feature == 19 || in.Feature == 21 || fields["decision"] == "decline" {
		return nil
	}
	amount, err := b.Money(in.Quote)
	prepared, _ := b.Money(fields["amount"])
	if err != nil || prepared != amount || fields["currency"] != in.Currency {
		return workConflict("Check the current quote and currency against the preparation.")
	}
	scope, err := h.reservationScope(ctx, tx, fields)
	if err != nil {
		return err
	}
	var current bool
	err = tx.QueryRow(ctx, `SELECT reservation_scope IS NOT DISTINCT FROM $2::jsonb FROM booking_host_actions WHERE id=$1`, in.ID, scope).Scan(&current)
	if err == nil && !current {
		return workConflict("Pricing, permissions or the unit changed. Verify outstanding changes and prepare a fresh decision.")
	}
	return err
}

// A manual arrival or checkout can advance an existing stay. A no-show
// releases nights, so it always requires a matching provider update.
func (h hostScope) recordVisit(ctx context.Context, tx pgx.Tx, in hostCommand, fields map[string]string) error {
	if !slices.Contains([]string{"active", "completed"}, fields["status"]) || in.Reference != fields["reference"] {
		return workConflict("Verify the exact reservation. A no-show requires an independent channel update.")
	}
	tag, err := tx.Exec(ctx, `UPDATE booking_sync_stays s SET state=$2,revision=s.revision+1
        FROM booking_host_actions a WHERE a.id=$1 AND a.stay_id=s.id AND a.revision=s.revision
        AND s.connection_id=$3 AND s.unit_id=$4 AND (s.state='confirmed' AND $2='active' OR s.state='active' AND $2='completed')`,
		in.ID, fields["status"], h.connection, h.unit)
	if err == nil && tag.RowsAffected() != 1 {
		return workConflict("Review the newest reservation before recording this status.")
	}
	return err
}
