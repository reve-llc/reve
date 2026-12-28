package main

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// An operator can bind identifiers verified during free source setup to a
// previously confirmed physical unit. The client cannot supply this record.
// It authorizes neither a remote catalog read nor a new provider operation.
type verifiedListing struct {
	Method         b.ConnectionMethod `json:"method"`
	ListingID      string             `json:"listingId"`
	ExternalUnitID string             `json:"externalUnitId"`
	PropertyID     string             `json:"propertyId"`
	UnitID         string             `json:"unitId"`
	Quantity       int                `json:"quantity"`
}

type bookingSetup struct {
	Dashboard string               `json:"dashboard"`
	Available []b.ConnectionMethod `json:"available"`
}

func (cfg bookingSourceConfig) matchListing(listing, unit string) (verifiedListing, string) {
	var found verifiedListing
	for _, candidate := range cfg.VerifiedListings {
		if candidate.ListingID != listing || candidate.ExternalUnitID != unit {
			continue
		}
		if found.ListingID != "" {
			return found, "Multiple records use these IDs. Ask the operator to verify one property and unit."
		}
		found = candidate
	}
	if found.ListingID != "" && found.Quantity != 1 {
		return found, "Pooled or unknown quantity. Verify a single physical allocation with the provider and update the operator record."
	}
	return found, ""
}

func (cfg bookingSourceConfig) mappingProblem(listing, room, mapping, property, unit string) string {
	match, problem := cfg.matchListing(listing, room)
	if problem != "" {
		return problem
	}
	if match.ListingID != "" && (match.PropertyID != property || match.UnitID != "" && match.UnitID != unit) {
		return "This destination conflicts with the verified identifiers. Check the property and unit with the operator."
	}
	if a, ok := cfg.BookingCom[mapping]; ok && cfg.Account.Channel == b.BookingCom && (a.Capacity != 1 || a.Accommodation != listing || a.Room != room) {
		return "Verify a single Booking.com room and quantity with the operator."
	}
	return ""
}

// The connection is locked. Changing an operator record can make an old
// assignment unsafe before an Admin opens setup again. Retain its unit and
// original routes, but require a fresh confirmation even after correction.
func (cfg bookingSourceConfig) flagConflicts(ctx context.Context, tx pgx.Tx, connection string) error {
	if len(cfg.VerifiedListings) == 0 && len(cfg.BookingCom) == 0 {
		return nil
	}
	type assignment struct{ Mapping, Property, Unit, Listing, Room string }
	rows, err := tx.Query(ctx, `SELECT m.id,u.property_id,u.id,l.listing_id,l.external_unit_id FROM booking_listings l
		JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL JOIN booking_units u ON m.unit_id=u.id
		WHERE l.connection_id=$1 AND l.state='confirmed' ORDER BY u.id FOR UPDATE OF u`, connection)
	assignments, err := collect(rows, err, pgx.RowToStructByPos[assignment])
	if err != nil {
		return err
	}
	for _, a := range assignments {
		if cfg.mappingProblem(a.Listing, a.Room, a.Mapping, a.Property, a.Unit) == "" {
			continue
		}
		if _, err = tx.Exec(ctx, `UPDATE booking_listings SET state='conflict' WHERE id=(SELECT listing_key FROM booking_mappings WHERE id=$1)`, a.Mapping); err != nil {
			return err
		}
		if err = disableBeds(ctx, tx, cfg.AdminID, connection, a.Mapping); err != nil {
			return err
		}
		if err = refreshUnitProtection(ctx, tx, a.Unit); err != nil {
			return err
		}
	}
	return nil
}

func (c *bookingConnection) setup(ctx context.Context, tx pgx.Tx, manager string) error {
	profile, _ := channel.Lookup(c.Account.Channel)
	if !profile.Guided() {
		return nil
	}
	c.Setup.Dashboard = profile.Guide.Dashboard
	c.Setup.Available = []b.ConnectionMethod{}
	cfg := bookingSource(manager, c.Account)
	for _, method := range []b.ConnectionMethod{b.Calendar, b.Email, b.OfficialAPI} {
		if c.Mode == "production" {
			if len(cfg.capabilities(method)) == 0 {
				continue
			}
			if method == b.OfficialAPI {
				if err := approvedAPI(ctx, tx, c.ID, cfg); errors.Is(err, pgx.ErrNoRows) {
					continue
				} else if err != nil {
					return err
				}
			}
		}
		c.Setup.Available = append(c.Setup.Available, method)
	}
	for i := range c.Listings {
		l := &c.Listings[i]
		if c.Mode == "production" {
			l.Check = cfg.mappingProblem(l.ListingID, l.ExternalUnitID, l.MappingID, l.ReviewPropertyID, l.UnitID)
			if l.Check != "" && l.State == "confirmed" {
				l.State = "conflict"
			}
			if l.State == "confirmed" {
				l.Gaps = cfg.freeSourceGaps(*l)
				h := hostScope{directory: c, admin: manager, account: c.Account, profile: profile, connection: c.ID, mapping: l.MappingID, listing: l.ListingID, room: l.ExternalUnitID, unit: l.UnitID, property: l.PropertyID}
				var v hostView
				if err := h.access(ctx, tx, &v); err != nil {
					return err
				}
				l.GuestService = h.serviceGrants(v)
			}
		}
	}
	c.Waiting = slices.DeleteFunc(c.Waiting, func(row bookingWait) bool {
		return !slices.ContainsFunc(c.Methods, func(m b.ConnectionAccess) bool {
			return m.Method == row.Method && m.Inspect(b.OpSync).Available
		})
	})
	return nil
}

// An approved account may still lack the grant for an individual room.
func (cfg bookingSourceConfig) freeSourceGaps(l bookingListing) []b.ConnectionMethod {
	calendar, email := true, true
	switch cfg.Account.Channel {
	case b.Vrbo:
		a := cfg.rentalAccess(l.MappingID, l.ListingID, l.ExternalUnitID)
		calendar, email = a.Calendar, a.Owner != ""
	case b.Expedia:
		a := cfg.lodging(l.MappingID, l.ListingID, l.ExternalUnitID)
		calendar, email = a.Calendar, slices.Contains(a.Email, b.OpReservations)
	case b.Agoda:
		a := cfg.agodaRoom(l.MappingID, l.ListingID, l.ExternalUnitID)
		calendar, email = a.Calendar, a.Allows(b.Email, b.OpReservations)
	}
	var gaps []b.ConnectionMethod
	if !calendar && cfg.Calendar {
		gaps = append(gaps, b.Calendar)
	}
	if !email && cfg.approvedRelay() {
		gaps = append(gaps, b.Email)
	}
	return gaps
}

func (in bookingChange) startSetup(ctx context.Context, tx pgx.Tx, admin string, properties []string) error {
	if err := in.authorize(ctx, tx, admin); err != nil {
		return err
	}
	if in.Mode != "production" || (in.Method != b.Calendar && in.Method != b.Email) {
		return nil
	}
	return in.discover(ctx, tx, admin, properties)
}

func (in bookingChange) discover(ctx context.Context, tx pgx.Tx, admin string, properties []string) error {
	if in.Mode != "production" || (in.Method != b.Calendar && in.Method != b.Email) {
		return workConflict("Choose an authorized calendar or email source.")
	}
	op := b.OpReservations
	if in.Method == b.Calendar {
		op = b.OpAvailability
	}
	if err := requireBookingMethod(ctx, tx, in.ConnectionID, in.Method, op); err != nil {
		return workConflict("Check the source permission before discovering listings.")
	}
	cfg := bookingSource(admin, in.Account)
	if err := cfg.flagConflicts(ctx, tx, in.ConnectionID); err != nil {
		return err
	}
	for _, item := range cfg.VerifiedListings {
		if item.Method != in.Method || !slices.Contains(properties, item.PropertyID) || !bookingText(item.ListingID) || !bookingText(item.ExternalUnitID) {
			continue
		}
		var key, property, state string
		err := tx.QueryRow(ctx, `INSERT INTO booking_listings AS l(connection_id,listing_id,external_unit_id,title,unit_name,amenities,review_property_id,state)
			VALUES($1,$2,$3,$2,$3,'{}',$4,'pending') ON CONFLICT(connection_id,listing_id,external_unit_id)
			DO UPDATE SET listing_id=l.listing_id RETURNING id,review_property_id,state`, in.ConnectionID, item.ListingID, item.ExternalUnitID, item.PropertyID).Scan(&key, &property, &state)
		if err != nil {
			return err
		}
		_, problem := cfg.matchListing(item.ListingID, item.ExternalUnitID)
		if problem != "" || property != item.PropertyID {
			if _, err = tx.Exec(ctx, `UPDATE booking_listings SET state='conflict' WHERE id=$1`, key); err != nil {
				return err
			}
			continue
		}
		if !validID(item.UnitID) || state != "pending" {
			continue
		}
		// Require an active confirmation controlled by this same Admin in
		// the same namespace. Never allocate a unit from a name or address.
		var unit string
		err = tx.QueryRow(ctx, `SELECT u.id FROM booking_units u JOIN booking_mappings m ON m.unit_id=u.id
			JOIN booking_listings l ON l.id=m.listing_key JOIN booking_connections c ON c.id=l.connection_id
			WHERE u.id=$1 AND u.property_id=$2 AND NOT u.simulated AND NOT c.simulated AND c.manager_id=$3
			AND m.ended_at IS NULL AND l.state='confirmed' LIMIT 1 FOR SHARE OF m`, item.UnitID, property, admin).Scan(&unit)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		next := bookingChange{Key: key, ConnectionID: in.ConnectionID, PropertyID: property, UnitID: unit, matched: true}
		if err = next.confirm(ctx, tx, admin); err != nil {
			return err
		}
	}
	return nil
}

// Replay only this assignment's waiting evidence. Reuse live permission
// checks and the original processing paths, without advancing other streams,
// repeating receipts, or resuming unrelated outbound operations.
func (in bookingChange) replayMapping(ctx context.Context, tx pgx.Tx, admin string) error {
	if !validID(in.Key) || !validID(in.UnitID) || !validID(in.PropertyID) {
		return pgx.ErrNoRows
	}
	err := tx.QueryRow(ctx, `SELECT l.listing_id,l.external_unit_id FROM booking_listings l
		JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL JOIN booking_units u ON u.id=m.unit_id
		WHERE l.connection_id=$1 AND l.id=$2 AND l.state='confirmed' AND m.unit_id=$3 AND u.property_id=$4`,
		in.ConnectionID, in.Key, in.UnitID, in.PropertyID).Scan(&in.ListingID, &in.ExternalUnitID)
	if err != nil {
		return err
	}
	if err = requireBookingMethod(ctx, tx, in.ConnectionID, in.Method, b.OpSync); err != nil {
		return err
	}
	if in.Mode == "production" {
		if err = bookingSource(admin, in.Account).flagConflicts(ctx, tx, in.ConnectionID); err != nil {
			return err
		}
	}
	if in.Method == b.Email {
		if err = lockEmailAccount(ctx, tx, in.ConnectionID, admin); err != nil {
			return err
		}
		route, err := loadMailRoute(ctx, tx, in.ConnectionID, admin)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT d.id FROM booking_email_deliveries d JOIN booking_email_sources s USING(connection_id)
			WHERE d.connection_id=$1 AND d.listing_id=$2 AND d.external_unit_id=$3 AND outcome='review'
			AND d.recipient=s.address AND d.sender=s.sender AND original IS NOT NULL AND received_at>now()-interval '30 days'
			ORDER BY attempts,received_at,d.id LIMIT 50`, in.ConnectionID, in.ListingID, in.ExternalUnitID)
		deliveries, err := collect(rows, err, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range deliveries {
			if err = retryBookingEmail(ctx, tx, in.ConnectionID, admin, id, route); err != nil {
				return err
			}
		}
	}
	rows, err := tx.Query(ctx, `SELECT s.id,e.webhook,e.id,e.data FROM booking_sync_events e JOIN booking_streams s ON s.id=e.stream_id
		WHERE s.connection_id=$1 AND s.method=$2 AND e.result='waiting'
		AND e.data->>'listingId'=$3 AND e.data->>'externalUnitId'=$4 ORDER BY s.id,e.position LIMIT 50`,
		in.ConnectionID, in.Method, in.ListingID, in.ExternalUnitID)
	type waitingEvent struct {
		stream string
		item   stagedBooking
	}
	items, err := collect(rows, err, func(row pgx.CollectableRow) (waitingEvent, error) {
		var e waitingEvent
		err := row.Scan(&e.stream, &e.item.Webhook, &e.item.ID, &e.item.Event)
		return e, err
	})
	if err != nil {
		return err
	}
	for _, e := range items {
		s, err := lockBookingStream(ctx, tx, e.stream, admin)
		if err != nil {
			return err
		}
		if err = applyBookingEvent(ctx, tx, s, e.item); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE booking_sync_events SET replayed_at=now() WHERE id=$1", e.item.ID); err != nil {
			return err
		}
	}
	p := bookingPolicy{admin: admin, connection: in.ConnectionID, property: in.PropertyID}
	return p.audit(ctx, tx, "replay", map[string]any{"unitId": in.UnitID, "listingKey": in.Key, "source": in.Method})
}
