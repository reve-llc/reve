package synthetic

import (
	"context"
	"errors"
	"slices"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

func valid(d b.StayDates) bool {
	_, a := time.Parse(time.DateOnly, d.CheckIn)
	_, z := time.Parse(time.DateOnly, d.CheckOut)
	return a == nil && z == nil && d.CheckIn < d.CheckOut
}

func (p *Provider) available(dates b.StayDates, except string) bool {
	for _, r := range p.stays {
		if r.Source.ExternalID != except && r.State != "cancelled" && overlaps(dates, r.Dates) {
			return false
		}
	}
	for _, block := range p.blocks {
		if overlaps(block.Dates, dates) {
			return false
		}
	}
	return true
}

func (p *Provider) total(dates b.StayDates) int64 {
	nights := func(start, end string) int64 {
		a, _ := time.Parse(time.DateOnly, start)
		z, _ := time.Parse(time.DateOnly, end)
		return (z.Unix() - a.Unix()) / 86400
	}
	gross := nights(dates.CheckIn, dates.CheckOut) * baseRate
	if overlaps(dates, p.price.Dates) {
		first := max(dates.CheckIn, p.price.Dates.CheckIn)
		last := min(dates.CheckOut, p.price.Dates.CheckOut)
		gross += nights(first, last) * (p.price.Rate.Amount - baseRate)
	}
	return gross
}

// Capture the nightly rate at confirmation or modification. Later catalog
// edits must not change the settlement for an existing stay.
func (p *Provider) charge(r *b.Reservation, gross int64) {
	r.Charges = []b.FinancialLine{{Source: p.next("charge"), ReservationID: r.Source.ExternalID, Kind: "charge", Value: b.BookingAmount{Amount: gross, Currency: "USD"}}}
}

func (p *Provider) create(r b.Reservation) (b.BookingSource, error) {
	if r.ListingID != p.mapping.ListingID || r.ExternalUnitID != p.mapping.ExternalUnitID || r.GuestID != p.guest.Source.ExternalID {
		return b.BookingSource{}, ErrScope
	}
	if !valid(r.Dates) || !p.available(r.Dates, "") {
		return b.BookingSource{}, ErrConflict
	}
	gross := p.total(r.Dates)
	if gross > b.MaxReservationGross {
		return b.BookingSource{}, ErrConflict
	}
	r.Source = p.next("stay")
	r.State = "confirmed"
	p.charge(&r, gross)
	p.stays = append(p.stays, r)
	return r.Source, nil
}

// Direct creation targets the listing. Request decisions target a request
// revision. Modify and cancel target the current reservation revision.
func (p *Provider) CreateReservation(ctx context.Context, w b.BookingWrite[b.Reservation]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpCreateReservation, w, "reservation.confirmed", func(target b.BookingSource, r b.Reservation) (b.BookingSource, error) {
		if target != p.listing.Source {
			return b.BookingSource{}, ErrScope
		}
		return p.create(r)
	})
}

func (p *Provider) AcceptReservation(ctx context.Context, w b.BookingWrite[b.ReservationRequest]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpAcceptReservation, w, "reservation.confirmed", func(target b.BookingSource, _ b.ReservationRequest) (b.BookingSource, error) {
		r := &p.requests[0]
		if target != r.Source || r.State != "pending" {
			return b.BookingSource{}, ErrConflict
		}
		src, err := p.create(b.Reservation{RequestID: target.ExternalID, ConversationID: p.thread.Source.ExternalID,
			GuestID: r.GuestID, ListingID: r.ListingID, ExternalUnitID: r.ExternalUnitID, Dates: r.Dates})
		if err != nil {
			return src, err
		}
		r.State = "accepted"
		bump(&r.Source)
		p.thread.ReservationID = src.ExternalID
		bump(&p.thread.Source)
		return src, nil
	})
}

func (p *Provider) DeclineReservation(ctx context.Context, w b.BookingWrite[b.ReservationRequest]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpDeclineReservation, w, "request.declined", func(target b.BookingSource, _ b.ReservationRequest) (b.BookingSource, error) {
		r := &p.requests[0]
		if target != r.Source || r.State != "pending" {
			return b.BookingSource{}, ErrConflict
		}
		r.State = "declined"
		bump(&r.Source)
		return r.Source, nil
	})
}

func (p *Provider) changeStay(ctx context.Context, w b.BookingWrite[b.Reservation], op b.Operation, kind string) (b.OutgoingOperation, error) {
	return write(ctx, p, op, w, kind, func(target b.BookingSource, change b.Reservation) (b.BookingSource, error) {
		for i := range p.stays {
			r := &p.stays[i]
			if r.Source.ExternalID != target.ExternalID {
				continue
			}
			if target != r.Source || r.State != "confirmed" {
				return b.BookingSource{}, ErrConflict
			}
			if op == b.OpCancelReservation {
				r.State = "cancelled"
			} else {
				if !valid(change.Dates) || !p.available(change.Dates, target.ExternalID) {
					return b.BookingSource{}, ErrConflict
				}
				gross := p.total(change.Dates)
				if gross > b.MaxReservationGross {
					return b.BookingSource{}, ErrConflict
				}
				r.Dates = change.Dates
				p.charge(r, gross)
			}
			bump(&r.Source)
			return r.Source, nil
		}
		return b.BookingSource{}, b.ErrUnknown
	})
}

func (p *Provider) ModifyReservation(ctx context.Context, w b.BookingWrite[b.Reservation]) (b.OutgoingOperation, error) {
	return p.changeStay(ctx, w, b.OpModifyReservation, "reservation.modified")
}
func (p *Provider) CancelReservation(ctx context.Context, w b.BookingWrite[b.Reservation]) (b.OutgoingOperation, error) {
	return p.changeStay(ctx, w, b.OpCancelReservation, "reservation.cancelled")
}

func (p *Provider) Availability(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Availability], error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var empty b.BookingPage[b.Availability]
	if err := p.check(ctx, b.OpAvailability); err != nil {
		return empty, err
	}
	if !p.matches(q) || q.ID != "" && q.ID != p.mapping.ExternalUnitID {
		return empty, nil
	}
	a := b.Availability{Source: p.listing.Units[0].Source, ListingID: p.mapping.ListingID, ExternalUnitID: p.mapping.ExternalUnitID, Dates: q.Dates}
	if p.available(q.Dates, "") {
		a.Remaining = 1
	}
	for _, block := range p.blocks {
		if overlaps(q.Dates, block.Dates) {
			a.Blocks = append(a.Blocks, block)
		}
	}
	return page([]b.Availability{a}, q.Cursor)
}

func (p *Provider) Block(ctx context.Context, w b.BookingWrite[b.AvailabilityBlock]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpBlock, w, "availability.blocked", func(target b.BookingSource, v b.AvailabilityBlock) (b.BookingSource, error) {
		if target != p.listing.Units[0].Source {
			return b.BookingSource{}, ErrScope
		}
		if !valid(v.Dates) || !p.available(v.Dates, "") {
			return b.BookingSource{}, ErrConflict
		}
		v.ListingID, v.ExternalUnitID = p.mapping.ListingID, p.mapping.ExternalUnitID
		v.Source = p.next("block")
		p.blocks = append(p.blocks, v)
		return v.Source, nil
	})
}

func (p *Provider) Release(ctx context.Context, w b.BookingWrite[b.AvailabilityBlock]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpRelease, w, "availability.released", func(target b.BookingSource, _ b.AvailabilityBlock) (b.BookingSource, error) {
		for i, block := range p.blocks {
			if block.Source == target {
				p.blocks = slices.Delete(p.blocks, i, i+1)
				bump(&target)
				return target, nil
			}
		}
		return b.BookingSource{}, b.ErrUnknown
	})
}

func (p *Provider) Pricing(ctx context.Context, q b.BookingQuery, fields ...b.Operation) (b.BookingPage[b.Pricing], error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var empty b.BookingPage[b.Pricing]
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if p.access.Health == "offline" {
		return empty, b.ErrOffline
	}
	if err := p.access.RequirePricingRead(fields...); err != nil {
		return empty, err
	}
	r := p.price
	if !p.matches(q) || q.ID != "" && q.ID != r.Source.ExternalID || !overlaps(q.Dates, r.Dates) {
		return empty, nil
	}
	if !slices.Contains(fields, b.OpRates) {
		r.Rate = nil
	}
	if !slices.Contains(fields, b.OpMinimumStay) {
		r.MinimumStay = nil
	}
	if !slices.Contains(fields, b.OpFees) {
		r.Fees = nil
	}
	if !slices.Contains(fields, b.OpRestrictions) {
		r.ClosedToArrival = nil
		r.ClosedToDeparture = nil
	}
	return page([]b.Pricing{r}, q.Cursor)
}

func (p *Provider) UpdatePricing(ctx context.Context, w b.BookingWrite[b.Pricing]) (b.OutgoingOperation, error) {
	op := b.OpUpdateRates
	switch {
	case w.Value.Rate != nil:
	case w.Value.Fees != nil:
		op = b.OpUpdateFees
	case w.Value.MinimumStay != nil:
		op = b.OpUpdateMinimumStay
	case w.Value.ClosedToArrival != nil || w.Value.ClosedToDeparture != nil:
		op = b.OpUpdateRestrictions
	default:
		return b.OutgoingOperation{}, errors.New("empty synthetic pricing patch")
	}
	return write(ctx, p, op, w, "pricing.updated", func(target b.BookingSource, v b.Pricing) (b.BookingSource, error) {
		if err := p.access.RequirePricing(v); err != nil {
			return b.BookingSource{}, err
		}
		if target != p.price.Source {
			return b.BookingSource{}, ErrConflict
		}
		if v.Rate != nil {
			// Bound the rate so even the longest ISO date range fits in int64.
			if v.Rate.Currency != "USD" || v.Rate.Amount <= 0 || v.Rate.Amount > 999999999999 {
				return b.BookingSource{}, errors.New("expected a positive synthetic USD rate of at most 12 digits")
			}
			p.price.Rate = v.Rate
		}
		if v.Fees != nil {
			p.price.Fees = v.Fees
		}
		if v.MinimumStay != nil {
			p.price.MinimumStay = v.MinimumStay
		}
		if v.ClosedToArrival != nil {
			p.price.ClosedToArrival = v.ClosedToArrival
		}
		if v.ClosedToDeparture != nil {
			p.price.ClosedToDeparture = v.ClosedToDeparture
		}
		bump(&p.price.Source)
		return p.price.Source, nil
	})
}
