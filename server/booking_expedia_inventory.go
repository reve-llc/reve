package main

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func (cfg bookingSourceConfig) roomMappings(property, roomType string) []string {
	var ids []string
	for id, a := range cfg.Expedia {
		if validID(id) && cfg.lodging(id, property, a.Allocation).Type == roomType && roomType != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// Close only the authorized candidates. Never guess an allocation or
// schedule work from an unassigned room. A newer attributed revision from
// the same independent source is needed before reconciliation can clear it.
func (s bookingStream) holdExpediaRooms(ctx context.Context, tx pgx.Tx, e bookingObservation, roomType string) error {
	var admin string
	if err := tx.QueryRow(ctx, "SELECT manager_id FROM booking_connections WHERE id=$1", s.ConnectionID).Scan(&admin); err != nil {
		return err
	}
	cfg := bookingSource(admin, s.Account)
	mappings := cfg.roomMappings(e.ListingID, roomType)
	rows, err := tx.Query(ctx, `SELECT m.id,u.id,u.property_id,l.external_unit_id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
		JOIN booking_units u ON u.id=m.unit_id WHERE m.id=ANY($1::uuid[]) AND l.connection_id=$2 AND l.listing_id=$3
		AND m.ended_at IS NULL AND l.state='confirmed' ORDER BY u.id FOR UPDATE OF u`, mappings, s.ConnectionID, e.ListingID)
	type candidate struct{ Mapping, Unit, Property, Allocation string }
	units, err := collect(rows, err, pgx.RowToStructByPos[candidate])
	if err != nil {
		return err
	}
	if len(units) == 0 {
		return pgx.ErrNoRows
	}
	for _, u := range units {
		a := cfg.lodging(u.Mapping, e.ListingID, u.Allocation)
		if u.Property != units[0].Property || a.Type != roomType {
			return pgx.ErrNoRows
		}
		if s.Method == b.OfficialAPI {
			d := e.Expedia
			if !slices.Contains(cfg.Approval.Mappings, u.Mapping) || !a.Plan(d.Plan) || !slices.Contains(a.Changes, d.Change) || s.Webhook && !slices.Contains(a.API, b.OpNotifications) {
				return pgx.ErrNoRows
			}
		} else if !slices.Contains(a.Email, b.OpReservations) {
			return pgx.ErrNoRows
		}
	}
	for _, u := range units {
		_, err = tx.Exec(ctx, `INSERT INTO booking_expedia_holds(mapping_id,room_type,method,reference,revision,arrival,departure)
			SELECT $1::uuid,$2,$3,$4,$5::bigint,$6::date,$7::date WHERE NOT EXISTS(
				SELECT FROM booking_current_sources WHERE connection_id=$8 AND listing_id=$9 AND method=$3 AND reference=$4 AND revision>$5)
			ON CONFLICT DO NOTHING`, u.Mapping, roomType, s.Method, e.Reference, e.Revision, e.Arrival, e.Departure, s.ConnectionID, e.ListingID)
		if err != nil {
			return err
		}
		if err = refreshUnitProtection(ctx, tx, u.Unit); err != nil {
			return err
		}
	}
	return nil
}

func (s bookingStream) releaseExpediaHolds(ctx context.Context, tx pgx.Tx, e bookingObservation) error {
	_, err := tx.Exec(ctx, `UPDATE booking_expedia_holds h SET resolved_at=clock_timestamp()
		FROM booking_expedia_rooms r,booking_mappings m JOIN booking_listings l ON l.id=m.listing_key JOIN booking_units u ON u.id=m.unit_id
		WHERE h.mapping_id=m.id AND l.connection_id=$1 AND l.listing_id=$2 AND h.reference=$3 AND h.method=$4
		AND h.resolved_at IS NULL AND h.revision<$5 AND r.connection_id=$1 AND r.reference=$3 AND r.room_type=h.room_type
		AND r.property_id=u.property_id`, s.ConnectionID, e.ListingID, e.Reference, s.Method, e.Revision)
	return err
}

type lodgingNight struct {
	Night      string `json:"night"`
	Rooms      int    `json:"rooms"`
	Bookings   int    `json:"bookings"`
	Remaining  int    `json:"remaining"`
	Unassigned int    `json:"unassigned"`
	Oversold   bool   `json:"oversold"`
}

func (h hostScope) lodgingNights(ctx context.Context, tx pgx.Tx, a channel.ExpediaAccess, start string) ([]lodgingNight, error) {
	if start == "" {
		zone, err := guestZone(ctx, tx, bookingPolicy{admin: h.admin, property: h.property})
		if err != nil {
			return nil, err
		}
		start = time.Now().In(zone).Format(time.DateOnly)
	}
	if date, err := time.Parse(time.DateOnly, start); err != nil || date.Year() < 1 {
		return nil, invalidBooking("Choose a valid first night.")
	}
	ids := bookingSource(h.admin, h.account).roomMappings(h.listing, a.Type)
	rows, err := tx.Query(ctx, `WITH rooms AS (
		SELECT m.id,u.id AS unit FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key JOIN booking_units u ON u.id=m.unit_id
		WHERE m.id=ANY($1::uuid[]) AND u.property_id=$2 AND l.connection_id=$3 AND l.listing_id=$4 AND m.ended_at IS NULL AND l.state='confirmed'
	), days AS (SELECT $5::date+i AS night FROM generate_series(0,13) i),
	counts AS (SELECT d.night,r.unit,
		(SELECT count(*) FROM booking_sync_stays s WHERE s.unit_id=r.unit AND s.state NOT IN ('cancelled','no_show') AND s.kind='reservation.read'
			AND s.arrival<=d.night AND s.departure>d.night) bookings,
		NOT EXISTS(SELECT FROM booking_sync_stays s WHERE s.unit_id=r.unit AND s.state NOT IN ('cancelled','no_show') AND s.arrival<=d.night AND s.departure>d.night
			UNION ALL SELECT FROM booking_guarded_dates g WHERE g.unit_id=r.unit AND g.arrival<=d.night AND g.departure>d.night
			UNION ALL SELECT FROM booking_inventory_nights i WHERE i.unit_id=r.unit AND i.night=d.night
				AND (settings @> '{"maintenance":true}' OR settings @> '{"hold":true}')) available
		FROM days d CROSS JOIN (SELECT DISTINCT unit FROM rooms) r),
	totals AS (SELECT night,count(*) rooms,sum(bookings)::int booked,count(*) FILTER(WHERE available) remaining,
		(SELECT count(distinct h.reference) FROM booking_expedia_holds h JOIN rooms r ON r.id=h.mapping_id
			WHERE h.arrival<=night AND h.departure>night AND h.resolved_at IS NULL) unassigned,bool_or(bookings>1) overlap
		FROM counts GROUP BY night)
	SELECT night::text,rooms,booked,remaining,unassigned,overlap OR booked+unassigned>rooms FROM totals ORDER BY night`,
		ids, h.property, h.connection, h.listing, start)
	return collect(rows, err, pgx.RowToStructByPos[lodgingNight])
}
