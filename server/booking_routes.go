package main

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// routeBookingRecord runs inside the import transaction, before any guest
// data is released or side effects are created. Commit pending/conflict
// references for review and replay after confirmation. A confirmed record
// keeps its first assignment even when its listing moves to a different unit.
func routeBookingRecord(ctx context.Context, tx pgx.Tx, connectionID string, source integration.BookingSource, kind integration.Operation, listingID, externalUnitID string) (integration.PropertyMapping, error) {
	m := integration.PropertyMapping{Account: source.Account, ListingID: listingID, ExternalUnitID: externalUnitID, State: "pending"}
	supported := kind == integration.OpReservations || kind == integration.OpAvailability
	if !supported || !bookingText(source.ExternalID) || !bookingText(listingID) || !bookingText(externalUnitID) {
		return m, invalidBooking("Check the booking source and record identity.")
	}
	var manager string
	err := tx.QueryRow(ctx, `SELECT manager_id FROM booking_connections
		WHERE id=$1 AND channel=$2 AND external_id=$3 AND $4=CASE WHEN simulated THEN 'simulator' ELSE 'production' END FOR UPDATE`,
		connectionID, source.Account.Channel, source.Account.ExternalID, source.Connector).Scan(&manager)
	if err != nil {
		return m, err
	}
	properties, err := bookingProperties(ctx, tx, manager)
	if err != nil {
		return m, err
	}
	if err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+managedBookingConnection+`
		AND c.id=$3`, manager, properties, connectionID).Scan(&connectionID); err != nil {
		return m, err
	}
	if err = requireBookingMethod(ctx, tx, connectionID, source.Method, kind); err != nil {
		return m, err
	}
	// Adopt legacy routes once, retaining the original assignment.
	if _, err = tx.Exec(ctx, `UPDATE booking_record_routes SET method=$4
        WHERE connection_id=$1 AND kind=$2 AND external_id=$3 AND method=''`, connectionID, kind, source.ExternalID, source.Method); err != nil {
		return m, err
	}
	var original *string
	err = tx.QueryRow(ctx, `INSERT INTO booking_record_routes AS r(connection_id,kind,external_id,listing_id,external_unit_id,method)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT(connection_id,method,kind,external_id) DO UPDATE SET external_id=excluded.external_id
		RETURNING r.mapping_id,r.listing_id,r.external_unit_id`,
		connectionID, kind, source.ExternalID, listingID, externalUnitID, source.Method).Scan(&original, &m.ListingID, &m.ExternalUnitID)
	if err != nil {
		return m, err
	}
	if m.ListingID != listingID || m.ExternalUnitID != externalUnitID {
		return m, workConflict("The source record references a different listing or unit.")
	}
	var assignment, active *string
	err = tx.QueryRow(ctx, `SELECT COALESCE(l.state,'pending'),COALESCE($4::uuid,a.id),a.id
		FROM (SELECT 1) base
		LEFT JOIN booking_listings l ON l.connection_id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3
		LEFT JOIN booking_mappings a ON a.listing_key=l.id AND a.ended_at IS NULL`,
		connectionID, listingID, externalUnitID, original).Scan(&m.State, &assignment, &active)
	if err != nil || m.State != "confirmed" {
		return m, err
	}
	profile, _ := channel.Lookup(source.Account.Channel)
	if source.Connector == "production" && source.Method == integration.OfficialAPI && profile.Guided() {
		cfg := bookingSource(manager, source.Account)
		if active == nil || !slices.Contains(cfg.Approval.Mappings, *active) {
			return m, pgx.ErrNoRows
		}
		// Only the current assignment is approved. Preserve the route, and
		// quarantine this record without importing it into either property.
		if original != nil && *original != *active {
			m.State = "retired"
			return m, nil
		}
	}
	if source.Connector == "production" && source.Account.Channel == integration.Vrbo {
		if assignment == nil || bookingSource(manager, source.Account).rentalAccess(*assignment, listingID, externalUnitID).Owner == "" {
			return m, pgx.ErrNoRows
		}
	}
	err = tx.QueryRow(ctx, `SELECT u.property_id,u.id FROM booking_mappings a
		JOIN booking_units u ON u.id=a.unit_id
		WHERE a.id=$1 AND u.property_id=ANY($2::uuid[])`, assignment, properties).Scan(&m.PropertyID, &m.UnitID)
	if err != nil {
		return m, err
	}
	if original == nil {
		_, err = tx.Exec(ctx, `UPDATE booking_record_routes SET mapping_id=$4
			WHERE connection_id=$1 AND kind=$2 AND external_id=$3 AND method=$5`, connectionID, kind, source.ExternalID, assignment, source.Method)
	}
	return m, err
}
