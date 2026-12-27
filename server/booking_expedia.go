package main

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (cfg bookingSourceConfig) lodging(mapping, property, allocation string) channel.ExpediaAccess {
	a := cfg.Expedia[mapping]
	if a.Property != property || a.Allocation != allocation || !channel.BookingID.MatchString(a.Type) || !channel.BookingID.MatchString(allocation) {
		return channel.ExpediaAccess{}
	}
	return a
}

func (cfg bookingSourceConfig) lodgingScope(op b.Operation) bool {
	if !slices.Contains(cfg.Approval.Scopes, op) {
		return false
	}
	for _, id := range cfg.Approval.Mappings {
		if slices.Contains(cfg.Expedia[id].API, op) {
			return true
		}
	}
	return false
}

// Recheck allocation-specific access even for a delivery held behind a gap.
// An inbound change permission cannot authorize an outbound amendment.
func (s bookingStream) checkLodging(ctx context.Context, tx pgx.Tx, e bookingObservation) error {
	d := e.Expedia
	if d == nil && s.Connector == "simulator" {
		return nil
	}
	if d == nil || !d.Valid(e.Reference, e.State) || e.RecordID != e.Reference {
		return invalidBooking("Check the Expedia itinerary, room stay and pricing details.")
	}
	if e.unallocated() {
		if s.Connector != "production" || d.Stay == "" || e.State != "confirmed" {
			return pgx.ErrNoRows
		}
		return nil
	}
	if s.Connector == "simulator" {
		return nil
	}
	var admin, mapping string
	err := tx.QueryRow(ctx, `SELECT c.manager_id,m.id FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
		JOIN booking_mappings m ON m.listing_key=l.id WHERE c.id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3
		AND m.ended_at IS NULL AND l.state='confirmed'`, s.ConnectionID, e.ListingID, e.ExternalUnitID).Scan(&admin, &mapping)
	if err != nil {
		return err
	}
	cfg := bookingSource(admin, s.Account)
	a := cfg.lodging(mapping, e.ListingID, e.ExternalUnitID)
	if s.Webhook {
		if !slices.Contains(a.API, b.OpNotifications) {
			return pgx.ErrNoRows
		}
		if err := requireBookingMethod(ctx, tx, s.ConnectionID, b.OfficialAPI, b.OpNotifications); err != nil {
			return err
		}
	}
	if !slices.Contains(cfg.Approval.Mappings, mapping) || !a.Recovery() || a.Type != d.Type || !a.Plan(d.Plan) || !slices.Contains(a.Changes, d.Change) {
		return pgx.ErrNoRows
	}
	if !slices.Contains(a.Changes, "amended") {
		var changed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_sync_stays s WHERE s.connection_id=$1 AND s.identity='stay:'||$2
			AND s.kind='reservation.read' AND (s.arrival<>$3 OR s.departure<>$4)
			AND NOT EXISTS(SELECT FROM booking_current_sources e WHERE e.stay_id=s.id AND e.stream_id=$5 AND e.revision>=$6))`,
			s.ConnectionID, e.Reference, e.Arrival, e.Departure, s.ID, e.Revision).Scan(&changed); err != nil {
			return err
		}
		if changed {
			return pgx.ErrNoRows
		}
	}
	return nil
}

// The account lock serializes first assignment across calendar, relay and
// recovery. A bare itinerary and qualified rooms must never coexist.
func (s bookingStream) pinLodging(ctx context.Context, tx pgx.Tx, m b.PropertyMapping, e bookingObservation) error {
	number, room, qualified := strings.Cut(e.Reference, "/")
	if channel.BookingReference(number, room) != e.Reference {
		return workConflict("Verify the Expedia itinerary and room stay.")
	}
	var roomType string
	var plan *channel.ExpediaPlan
	if e.Expedia != nil {
		roomType, plan = e.Expedia.Type, &e.Expedia.Plan
	} else if s.Connector == "production" {
		var admin, mapping string
		if err := tx.QueryRow(ctx, `SELECT c.manager_id,m.id FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
			JOIN booking_mappings m ON m.listing_key=l.id WHERE c.id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3 AND m.unit_id=$4
			AND l.state='confirmed' AND m.ended_at IS NULL`, s.ConnectionID, e.ListingID, e.ExternalUnitID, m.UnitID).Scan(&admin, &mapping); err != nil {
			return err
		}
		roomType = bookingSource(admin, s.Account).lodging(mapping, e.ListingID, e.ExternalUnitID).Type
		if roomType == "" {
			return pgx.ErrNoRows
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO booking_expedia_rooms AS r(connection_id,reference,reservation_id,property_id,listing_id,unit_id,allocation,room_type,plan)
		SELECT $1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9 WHERE NOT EXISTS(
			SELECT FROM booking_expedia_rooms WHERE connection_id=$1 AND reservation_id=$3 AND
			(property_id<>$4 OR listing_id<>$5 OR (reference<>reservation_id)<>$10 OR (reference<>$2 AND unit_id=$6)))
		ON CONFLICT(connection_id,reference) DO UPDATE SET room_type=coalesce(r.room_type,excluded.room_type),plan=coalesce(r.plan,excluded.plan)
		WHERE r.unit_id=excluded.unit_id AND r.allocation=excluded.allocation AND
		(r.room_type IS NULL OR excluded.room_type IS NULL OR r.room_type=excluded.room_type)
		AND (r.plan IS NULL OR excluded.plan IS NULL OR r.plan=excluded.plan)`,
		s.ConnectionID, e.Reference, number, m.PropertyID, e.ListingID, m.UnitID, e.ExternalUnitID, roomType, plan, qualified)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return workConflict("Check the original Expedia property, allocation and rate plan.")
	}
	return nil
}

func (e bookingObservation) unallocated() bool { return e.Expedia != nil && e.ExternalUnitID == "" }
