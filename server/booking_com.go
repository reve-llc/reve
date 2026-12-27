package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// The approved adapter flattens each delivery to contiguous room positions.
// The first position owns the delivery ID and the sole OTA acknowledgment.
// Raw XML, payment and guest fields never enter this feed.
type bookingRoomEvent struct {
	Format          string `json:"format"`
	Delivery        string `json:"deliveryId"`
	Count           int    `json:"roomCount"`
	Reservation     string `json:"reservationId"`
	RoomReservation string `json:"roomReservationId"`
	RatePlan        string `json:"ratePlanId"`
}

func (s bookingStream) bookingComAPI() bool {
	return s.Account.Channel == b.BookingCom && s.Method == b.OfficialAPI && s.Kind == b.OpReservations
}

func (cfg bookingSourceConfig) roomAccess(mapping, listing, room string) channel.BookingRoomAccess {
	a := cfg.BookingCom[mapping]
	if a.Accommodation != listing || a.Room != room {
		return channel.BookingRoomAccess{}
	}
	return a
}

// A grant for OTA receipts must include status lookup. B.XML is read only.
func (cfg bookingSourceConfig) otaReceipts() bool {
	if !slices.Contains(cfg.Approval.Scopes, b.OpAcknowledge) || !slices.Contains(cfg.Approval.Scopes, b.OpOperationStatus) {
		return false
	}
	for _, id := range cfg.Approval.Mappings {
		if a := cfg.BookingCom[id]; a.Format == "ota-xml" && a.Reservations() {
			return true
		}
	}
	return false
}

func (s bookingStream) validateRooms(ctx context.Context, tx pgx.Tx, page []bookingObservation) error {
	var cfg bookingSourceConfig
	if s.Connector == "production" {
		var admin string
		if err := tx.QueryRow(ctx, "SELECT manager_id FROM booking_connections WHERE id=$1", s.ConnectionID).Scan(&admin); err != nil {
			return err
		}
		cfg = bookingSource(admin, s.Account)
	}
	for len(page) > 0 {
		first := page[0]
		d := first.BookingCom
		if d == nil && s.Connector == "simulator" {
			page = page[1:]
			continue
		}
		if d == nil || !channel.BookingID.MatchString(d.Delivery) || d.Count < 1 || d.Count > len(page) {
			return invalidBooking("Supply a complete Booking.com delivery with its original room identifiers.")
		}
		seen := map[string]bool{}
		var property string
		for i, e := range page[:d.Count] {
			room := e.BookingCom
			key := d.Delivery
			if i > 0 {
				key = fmt.Sprintf("%s/%d", key, i+1)
			}
			if room == nil || room.Count != d.Count || room.Delivery != d.Delivery || room.Reservation != d.Reservation ||
				room.Format != d.Format || first.ListingID != e.ListingID || first.Revision != e.Revision || e.Position != first.Position+int64(i) ||
				e.EventID != key || !channel.BookingID.MatchString(room.RatePlan) || (d.Count > 1 && room.RoomReservation == "") ||
				e.Reference == "" || e.Reference != channel.BookingReference(d.Reservation, room.RoomReservation) || e.RecordID != e.Reference ||
				seen[e.Reference] {
				return invalidBooking("Check Booking.com reservation, room references, positions and rate plans.")
			}
			seen[e.Reference] = true
			var mapping, unit, pid string
			err := tx.QueryRow(ctx, `SELECT m.id,m.unit_id,u.property_id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
				JOIN booking_units u ON u.id=m.unit_id WHERE l.connection_id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3
				AND m.ended_at IS NULL AND l.state='confirmed'`, s.ConnectionID, e.ListingID, e.ExternalUnitID).Scan(&mapping, &unit, &pid)
			if err != nil {
				return err
			}
			if property != "" && property != pid || seen["unit:"+unit] {
				return pgx.ErrNoRows
			}
			property = pid
			seen["unit:"+unit] = true
			if s.Connector == "production" {
				a := cfg.roomAccess(mapping, e.ListingID, e.ExternalUnitID)
				if !slices.Contains(cfg.Approval.Mappings, mapping) || !a.Reservations() || a.Format != d.Format ||
					!slices.ContainsFunc(a.Plans, func(p channel.RatePlan) bool { return p.ID == room.RatePlan }) {
					return pgx.ErrNoRows
				}
			} else if d.Format != "fixture" {
				return invalidBooking("Choose a simulated Booking.com fixture.")
			}
		}
		page = page[d.Count:]
	}
	return nil
}

// Pin the same identity convention on every source. An unqualified
// confirmation must not create a second stay for a known multi-room booking.
func (s bookingStream) pinBookingRoom(ctx context.Context, tx pgx.Tx, mapped b.PropertyMapping, e bookingObservation) error {
	number, room, qualified := strings.Cut(e.Reference, "/")
	if channel.BookingReference(number, room) != e.Reference {
		return workConflict("Verify the Booking.com room reservation ID.")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO booking_com_reservations AS r(connection_id,reservation_id,property_id,accommodation_id,qualified)
			VALUES($1,$2,$3,$4,$5) ON CONFLICT (connection_id,reservation_id) DO UPDATE SET reservation_id=r.reservation_id
			WHERE (r.property_id,r.accommodation_id,r.qualified)=(excluded.property_id,excluded.accommodation_id,excluded.qualified)`,
		s.ConnectionID, number, mapped.PropertyID, e.ListingID, qualified)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return workConflict("Check the original Booking.com property and room identity.")
	}

	return nil
}
