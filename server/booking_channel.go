package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

type providerReadiness struct {
	Name       string                              `json:"name"`
	Onboarding string                              `json:"onboarding"`
	Evidence   string                              `json:"evidence"`
	Operations map[b.Operation]channel.Requirement `json:"operations"`
}

func (p bookingPolicy) providerReadiness() *providerReadiness {
	if len(p.Choices) == 0 {
		return nil
	}
	profile, ok := channel.Lookup(p.Choices[0].Account.Channel)
	if !ok {
		return nil
	}
	v := &providerReadiness{Name: profile.Name, Onboarding: profile.Onboarding, Evidence: profile.Evidence, Operations: map[b.Operation]channel.Requirement{}}
	for op := range p.Routes {
		v.Operations[op] = profile.Requirement(op)
	}
	return v
}

// The Admin selects an existing mapping independently of the fixture.
// Keep the original document out of the durable feed and out of logs.
type providerDocument struct {
	PropertyID     string `json:"propertyId"`
	UnitID         string `json:"unitId"`
	ListingID      string `json:"listingId"`
	ExternalUnitID string `json:"externalUnitId"`
	Position       int64  `json:"position"`
	EventID        string `json:"eventId"`
	Payload        string `json:"payload"`
}

func stageProviderDocument(ctx context.Context, tx pgx.Tx, admin string, s bookingStream, in providerDocument) error {
	if s.Method != b.OfficialAPI || s.Kind != b.OpReservations || !validID(in.PropertyID) || !validID(in.UnitID) {
		return invalidBooking("Choose the simulated reservation API and a confirmed property and unit.")
	}
	if _, ok := channel.Lookup(s.Account.Channel); !ok {
		return invalidBooking("This channel has no reservation adapter. Use a normalized test event.")
	}
	p, err := loadBookingPolicy(ctx, tx, admin, s.ConnectionID, in.PropertyID)
	if err != nil {
		return err
	}
	if p.Routes[s.Kind].Effective != s.Method {
		return workConflict("Select the authorized simulated API for reservation reads.")
	}
	var access b.ConnectionAccess
	for _, a := range p.Choices {
		if a.Method == s.Method {
			access = a.ConnectionAccess
			break
		}
	}

	m := b.PropertyMapping{Account: s.Account}
	err = tx.QueryRow(ctx, `SELECT l.listing_id,l.external_unit_id,l.state,u.property_id,u.id FROM booking_listings l
        JOIN booking_mappings m ON m.listing_key=l.id JOIN booking_units u ON u.id=m.unit_id
        WHERE l.connection_id=$1 AND l.state='confirmed' AND m.ended_at IS NULL AND u.property_id=$2 AND u.id=$3 AND l.listing_id=$4 AND l.external_unit_id=$5`,
		s.ConnectionID, in.PropertyID, in.UnitID, in.ListingID, in.ExternalUnitID).Scan(&m.ListingID, &m.ExternalUnitID, &m.State, &m.PropertyID, &m.UnitID)
	if err != nil {
		return err
	}
	if s.bookingComAPI() || s.Account.Channel == b.Expedia {
		decode := channel.DecodeBookingRooms
		if s.Account.Channel == b.Expedia {
			decode = channel.DecodeExpediaRooms
		}
		rooms, err := decode([]byte(in.Payload))
		if err != nil {
			return invalidBooking(err.Error())
		}
		if rooms[0].RoomReservation != "" {
			return stageRoomFixture(ctx, tx, s, in, m, access, rooms)
		}
	}
	stay, err := channel.Normalize(access, m, []byte(in.Payload))
	if err != nil {
		return invalidBooking(err.Error())
	}
	// Pin the source to this assignment before queuing. A remapping between
	// staging and polling must never deliver the record to a new property.
	pinned, err := routeBookingRecord(ctx, tx, s.ConnectionID, stay.Source, s.Kind, m.ListingID, m.ExternalUnitID)
	if err != nil {
		return err
	}
	if pinned != m {
		return workConflict("The reservation already belongs to another mapping. Review its original assignment.")
	}
	revision, err := strconv.ParseInt(stay.Source.Revision, 10, 64)
	if err != nil {
		return invalidBooking("Check the provider revision.")
	}
	e := bookingObservation{Position: in.Position, EventID: in.EventID, RecordID: stay.Source.ExternalID, Reference: stay.Source.ExternalID,
		Revision: revision, ListingID: stay.ListingID, ExternalUnitID: stay.ExternalUnitID, Arrival: stay.Dates.CheckIn, Departure: stay.Dates.CheckOut, State: stay.State,
		Gross: &stay.Charges[0].Value}
	return stageBookingPage(ctx, tx, s, []bookingObservation{e})
}

func stageRoomFixture(ctx context.Context, tx pgx.Tx, s bookingStream, in providerDocument, m b.PropertyMapping, access b.ConnectionAccess, rooms []channel.BookingFixtureRoom) error {
	if rooms[0].Unit != m.ExternalUnitID {
		return pgx.ErrNoRows
	}
	page := make([]bookingObservation, len(rooms))
	profile, _ := channel.Lookup(s.Account.Channel)
	for i, r := range rooms {
		target := m
		target.ExternalUnitID = r.Unit
		if err := tx.QueryRow(ctx, `SELECT m.unit_id FROM booking_mappings m JOIN booking_listings l ON l.id=m.listing_key
                    JOIN booking_units u ON u.id=m.unit_id WHERE l.connection_id=$1 AND l.listing_id=$2 AND l.external_unit_id=$3
                    AND u.property_id=$4 AND m.ended_at IS NULL AND l.state='confirmed'`, s.ConnectionID, m.ListingID, r.Unit, m.PropertyID).Scan(&target.UnitID); err != nil {
			return err
		}
		encoded, err := profile.Encode(r.Record)
		if err != nil {
			return invalidBooking(err.Error())
		}
		stay, err := channel.Normalize(access, target, encoded)
		if err != nil {
			return invalidBooking(err.Error())
		}
		ref := channel.BookingReference(r.ID, r.RoomReservation)
		stay.Source.ExternalID = ref
		pinned, err := routeBookingRecord(ctx, tx, s.ConnectionID, stay.Source, s.Kind, m.ListingID, r.Unit)
		if err != nil {
			return err
		}
		if pinned != target {
			return pgx.ErrNoRows
		}
		key := in.EventID
		if i > 0 {
			key = fmt.Sprintf("%s/%d", key, i+1)
		}
		page[i] = bookingObservation{Position: in.Position + int64(i), EventID: key, RecordID: ref, Reference: ref, ListingID: m.ListingID,
			ExternalUnitID: r.Unit, Revision: r.Revision, Arrival: r.Arrival, Departure: r.Departure, State: r.State, Gross: &stay.Charges[0].Value, Expedia: r.Expedia}
		if s.bookingComAPI() {
			page[i].BookingCom = &bookingRoomEvent{Format: "fixture", Delivery: in.EventID, Count: len(rooms), Reservation: r.ID, RoomReservation: r.RoomReservation, RatePlan: r.RatePlan}
		}
	}
	return stageBookingPage(ctx, tx, s, page)
}
