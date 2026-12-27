package main

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

// This method records a human check in the original channel. It has no
// transport and cannot be selected by the simulator or the delivery worker.
const manualService b.ConnectionMethod = "manual_check"

func (h hostScope) serviceGrants(v hostView) []b.Operation {
	if len(v.Methods[b.OpSync]) == 0 {
		return nil
	}
	switch {
	case v.Rental != nil:
		return v.Rental.Manual
	case v.Lodging != nil:
		return v.Lodging.Manual
	case v.Agoda != nil:
		return v.Agoda.Manual
	default:
		return bookingSource(h.admin, h.account).GuestService[h.mapping]
	}
}

// Evaluate read access before returning any review, case or private evidence.
// The connection and unit locks serialize proposals, receipts and remaps.
func servicePolicies(ctx context.Context, tx pgx.Tx, admin, mapping string, read b.Operation) (map[string]bookingPolicy, error) {
	props, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return nil, err
	}
	lock := ""
	if mapping != "" {
		if !validID(mapping) {
			return nil, pgx.ErrNoRows
		}
		lock = " FOR UPDATE OF c,u"
	}
	rows, err := tx.Query(ctx, `SELECT c.id,c.channel,c.external_id,m.id,u.property_id,u.id,l.listing_id,l.external_unit_id
        FROM booking_connections c JOIN booking_listings l ON l.connection_id=c.id
        JOIN booking_mappings m ON m.listing_key=l.id JOIN booking_units u ON u.id=m.unit_id
        WHERE `+managedBookingConnection+` AND NOT c.simulated AND c.channel<>'direct' AND u.property_id=ANY($2::uuid[])
        AND l.review_property_id=u.property_id AND l.state='confirmed' AND m.ended_at IS NULL
        AND ($3='' OR m.id=nullif($3,'')::uuid)`+lock, admin, props, mapping)
	hosts, err := collect(rows, err, func(row pgx.CollectableRow) (hostScope, error) {
		h := hostScope{admin: admin}
		err := row.Scan(&h.connection, &h.account.Channel, &h.account.ExternalID, &h.mapping, &h.property, &h.unit, &h.listing, &h.room)
		h.profile, _ = channel.Lookup(h.account.Channel)
		return h, err
	})
	if err != nil {
		return nil, err
	}
	result := map[string]bookingPolicy{}
	for _, h := range hosts {
		if !h.profile.Guided() || bookingSource(admin, h.account).mappingProblem(h.listing, h.room, h.mapping, h.property, h.unit) != "" {
			continue
		}
		var v hostView
		if err = h.access(ctx, tx, &v); err != nil {
			return nil, err
		}
		grants := h.serviceGrants(v)
		if !slices.Contains(grants, read) {
			continue
		}
		p := bookingPolicy{admin: admin, connection: h.connection, property: h.property, service: &h, Routes: map[b.Operation]bookingRoute{}}
		ops := b.BookingOperations()
		for _, op := range []b.Operation{b.OpReviews, b.OpRespondToReview, b.OpClaims, b.OpClaimStatus, b.OpSubmitClaim, b.OpRespondToClaim, b.OpEscalateClaim} {
			r := bookingRoute{bookingRule: bookingRule{Operation: op, Method: manualService, Mode: "manual"}, Direction: ops[op]}
			if slices.Contains(grants, op) {
				r.Effective = manualService
			} else {
				r.Reason = "Ask the account owner to verify " + string(op) + " access for this listing."
			}
			p.Routes[op] = r
		}
		result[h.mapping] = p
	}
	return result, nil
}

func loadServicePolicy(ctx context.Context, tx pgx.Tx, admin, connection, property, unit, mapping string, read b.Operation) (bookingPolicy, error) {
	if mapping == "" {
		return loadBookingPolicy(ctx, tx, admin, connection, property)
	}
	allowed, err := servicePolicies(ctx, tx, admin, mapping, read)
	if err != nil {
		return bookingPolicy{}, err
	}
	p, ok := allowed[mapping]
	if !ok || p.connection != connection || p.property != property || p.service.unit != unit {
		return bookingPolicy{}, pgx.ErrNoRows
	}
	return p, nil
}

func (p bookingPolicy) caseThread(ctx context.Context, tx pgx.Tx, id string) (guestThread, error) {
	if p.service == nil {
		return loadGuestThread(ctx, tx, p.admin, id)
	}
	guests, err := productionGuests(ctx, tx, p.admin, id, "")
	if err != nil {
		return guestThread{}, err
	}
	if len(guests) != 1 || guests[0].mapping != p.service.mapping {
		return guestThread{}, pgx.ErrNoRows
	}
	return guests[0].guestThread, nil
}

func (p bookingPolicy) serviceReceipt(ctx context.Context, tx pgx.Tx, id, listing, room, receipt string) error {
	if p.service == nil || p.service.listing != listing || p.service.room != room || !bookingText(receipt) {
		return invalidBooking("Compare the original listing, room and receipt with the channel.")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO guest_service_receipts(connection_id,receipt,operation_id)
        VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, p.connection, receipt, id)
	if err == nil && tag.RowsAffected() == 0 {
		return workConflict("This channel receipt already belongs to an operation.")
	}
	return err
}
