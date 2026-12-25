package channel

import (
	"context"
	"strconv"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/synthetic"
)

// Sandbox uses the resettable provider as a local test transport. It has
// no live credentials. Operations unrelated to the reservation envelope
// retain the shared pilot's grants, receipts and fault controls.
type Sandbox struct {
	*synthetic.Provider
	profile Profile
	mapping b.PropertyMapping
}

func NewSandbox(c b.Channel, property string) (*Sandbox, error) {
	profile, ok := Lookup(c)
	if !ok {
		return nil, ErrScope
	}
	p, err := synthetic.New(c, property)
	if err != nil {
		return nil, err
	}
	page, err := p.Mappings(context.Background(), b.BookingQuery{})
	if err != nil {
		return nil, err
	}
	if len(page.Records) != 1 {
		return nil, ErrScope
	}
	return &Sandbox{Provider: p, profile: profile, mapping: page.Records[0]}, nil
}

// Exercise the same wire boundary as a staged document on every read.
// Links to separately managed inquiries and charges stay in the fixture.
func (p *Sandbox) Reservations(ctx context.Context, q b.BookingQuery) (b.BookingPage[b.Reservation], error) {
	var empty b.BookingPage[b.Reservation]
	page, err := p.Provider.Reservations(ctx, q)
	if err != nil {
		return empty, err
	}
	access, err := p.Capabilities(ctx)
	if err != nil {
		return empty, err
	}
	for i, stay := range page.Records {
		rev, err := strconv.ParseInt(stay.Source.Revision, 10, 64)
		if err != nil || len(stay.Charges) != 1 {
			return empty, ErrRecord
		}
		gross := stay.Charges[0].Value
		data, err := p.profile.Encode(Record{Account: stay.Source.Account.ExternalID, Listing: stay.ListingID, Unit: stay.ExternalUnitID, ID: stay.Source.ExternalID,
			Revision: rev, State: stay.State, Arrival: stay.Dates.CheckIn, Departure: stay.Dates.CheckOut, Amount: gross.Amount, Currency: gross.Currency})
		if err != nil {
			return empty, err
		}
		normalized, err := Normalize(access, p.mapping, data)
		if err != nil {
			return empty, err
		}
		normalized.RequestID, normalized.ConversationID, normalized.GuestID = stay.RequestID, stay.ConversationID, stay.GuestID
		normalized.Charges[0].Source = stay.Charges[0].Source
		page.Records[i] = normalized
	}
	return page, nil
}
