package synthetic

import (
	"context"
	"errors"
	"strconv"

	b "github.com/reve-llc/reve/server/integration"
)

// Keep pages small so even the initial overlap fixture exercises pagination.
func page[T any](records []T, cursor string) (b.BookingPage[T], error) {
	var result b.BookingPage[T]
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 || n > len(records) {
			return result, errors.New("invalid synthetic cursor")
		}
		start = n
	}
	end := min(start+1, len(records))
	if end < len(records) {
		result.Next = strconv.Itoa(end)
	}
	var err error
	result.Records, err = clone(records[start:end])
	return result, err
}

func overlaps(a, b b.StayDates) bool {
	return (a.CheckIn == "" || b.CheckOut == "" || a.CheckIn < b.CheckOut) && (a.CheckOut == "" || b.CheckIn == "" || a.CheckOut > b.CheckIn)
}

// All fixture records belong to a single listing and external unit.
func read[T any](ctx context.Context, p *Provider, op b.Operation, q b.BookingQuery, rows func() []T, source func(T) b.BookingSource) (b.BookingPage[T], error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.check(ctx, op); err != nil {
		return b.BookingPage[T]{}, err
	}
	var matched []T
	if p.matches(q) {
		for _, row := range rows() {
			if q.ID != "" && q.ID != source(row).ExternalID {
				continue
			}
			switch v := any(row).(type) {
			case b.Reservation:
				if !overlaps(q.Dates, v.Dates) {
					continue
				}
			case b.ReservationRequest:
				if !overlaps(q.Dates, v.Dates) {
					continue
				}
			case b.Inquiry:
				if !overlaps(q.Dates, v.Dates) {
					continue
				}
			}
			matched = append(matched, row)
		}
	}
	return page(matched, q.Cursor)
}

func (p *Provider) matches(q b.BookingQuery) bool {
	return (q.ListingID == "" || q.ListingID == p.mapping.ListingID) && (q.ExternalUnitID == "" || q.ExternalUnitID == p.mapping.ExternalUnitID)
}

func (p *Provider) Listings(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Listing], error) {
	return read(ctx, p, b.OpListings, q, func() []b.Listing { return []b.Listing{p.listing} }, func(v b.Listing) b.BookingSource { return v.Source })
}
func (p *Provider) Mappings(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.PropertyMapping], error) {
	return read(ctx, p, b.OpMappings, q, func() []b.PropertyMapping { return []b.PropertyMapping{p.mapping} }, func(v b.PropertyMapping) b.BookingSource { return p.listing.Source })
}
func (p *Provider) Guests(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Guest], error) {
	return read(ctx, p, b.OpGuests, q, func() []b.Guest { return []b.Guest{p.guest} }, func(v b.Guest) b.BookingSource { return v.Source })
}
func (p *Provider) Participants(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Participant], error) {
	return read(ctx, p, b.OpParticipants, q, func() []b.Participant { return []b.Participant{p.participant} }, func(v b.Participant) b.BookingSource { return v.Source })
}
func (p *Provider) Requests(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.ReservationRequest], error) {
	return read(ctx, p, b.OpRequests, q, func() []b.ReservationRequest { return p.requests }, func(v b.ReservationRequest) b.BookingSource { return v.Source })
}
func (p *Provider) Reservations(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Reservation], error) {
	return read(ctx, p, b.OpReservations, q, func() []b.Reservation { return p.stays }, func(v b.Reservation) b.BookingSource { return v.Source })
}
func (p *Provider) Inquiries(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Inquiry], error) {
	return read(ctx, p, b.OpInquiries, q, func() []b.Inquiry { return []b.Inquiry{p.inquiry} }, func(v b.Inquiry) b.BookingSource { return v.Source })
}
func (p *Provider) Conversations(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Conversation], error) {
	return read(ctx, p, b.OpConversations, q, func() []b.Conversation { return []b.Conversation{p.thread} }, func(v b.Conversation) b.BookingSource { return v.Source })
}
func (p *Provider) Messages(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.GuestMessage], error) {
	return read(ctx, p, b.OpMessages, q, func() []b.GuestMessage { return p.messages }, func(v b.GuestMessage) b.BookingSource { return v.Source })
}
func (p *Provider) Claims(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Claim], error) {
	return read(ctx, p, b.OpClaims, q, func() []b.Claim { return p.claims }, func(v b.Claim) b.BookingSource { return v.Source })
}
func (p *Provider) Reviews(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Review], error) {
	return read(ctx, p, b.OpReviews, q, func() []b.Review { return p.reviews }, func(v b.Review) b.BookingSource { return v.Source })
}
func (p *Provider) FinancialLines(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.FinancialLine], error) {
	return read(ctx, p, b.OpFinancialLines, q, func() []b.FinancialLine {
		var rows []b.FinancialLine
		for _, payout := range p.payouts {
			rows = append(rows, payout.Lines...)
		}
		return rows
	}, func(v b.FinancialLine) b.BookingSource { return v.Source })
}
func (p *Provider) Payouts(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Payout], error) {
	return read(ctx, p, b.OpPayouts, q, func() []b.Payout { return p.payouts }, func(v b.Payout) b.BookingSource { return v.Source })
}
func (p *Provider) Settlements(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Settlement], error) {
	return read(ctx, p, b.OpSettlements, q, func() []b.Settlement {
		var rows []b.Settlement
		for _, payout := range p.payouts {
			rows = append(rows, payout.Settlements...)
		}
		return rows
	}, func(v b.Settlement) b.BookingSource { return v.Source })
}
