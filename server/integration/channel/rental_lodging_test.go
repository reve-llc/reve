package channel

import (
	"errors"
	"strings"
	"testing"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/synthetic"
)

func TestRentalAndLodgingDocuments(t *testing.T) {
	for _, c := range []b.Channel{b.Vrbo, b.Expedia, b.Agoda} {
		t.Run(string(c), func(t *testing.T) {
			p, ok := Lookup(c)
			if !ok {
				t.Fatal("adapter missing")
			}
			r := Record{Account: "pilot", Listing: "listing", Unit: "room", ID: "ABC", Revision: 2, Arrival: "2027-05-01", Departure: "2027-05-05", Currency: "DOP", Amount: 450021}
			for _, state := range []string{"active", "completed", "cancelled", "no_show", "confirmed"} {
				r.State = state
				buf, err := p.Encode(r)
				if err != nil {
					t.Fatal(err)
				}
				got, err := p.Decode(buf)
				if err != nil || got != r {
					t.Fatal(got, err)
				}
				if _, err = p.Decode(append(buf, buf...)); !errors.Is(err, ErrRecord) {
					t.Fatal("accepted multiple documents")
				}
			}
			buf, _ := p.Encode(r)
			raw := string(buf)
			switch c {
			case b.Vrbo:
				if _, err := p.Decode([]byte(strings.Replace(raw, "BOOKED", "PRE_APPROVED", 1))); err == nil {
					t.Fatal("pre-approval blocked nights")
				}
			case b.Expedia:
				bad := strings.Replace(raw, `"roomStays":[`, `"roomStays":[{},`, 1)
				if _, err := p.Decode([]byte(bad)); err == nil {
					t.Fatal("accepted multiple rooms")
				}
				raw = strings.Replace(raw, "BOOKED", "MODIFIED", 1)
			case b.Agoda:
				if _, err := p.Decode([]byte(strings.Replace(raw, "450021", "", 1))); err == nil {
					t.Fatal("accepted an empty gross amount")
				}
				if _, err := p.Decode([]byte(strings.Replace(raw, "</bookings>", "<booking/></bookings>", 1))); err == nil {
					t.Fatal("accepted multiple bookings")
				}
				raw = strings.Replace(raw, "ConfirmBooking", "AmendBooking", 1)
			}
			if got, err := p.Decode([]byte(raw)); err != nil || got != r {
				t.Fatal(got, err)
			}
			if _, err := p.Decode([]byte(strings.Replace(raw, "450021", "4500.21", 1))); err == nil {
				t.Fatal("accepted fractional minor units")
			}
		})
	}
}

func TestExpediaRateGrant(t *testing.T) {
	p, err := NewSandbox(b.Expedia, synthetic.Villa)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	q := b.BookingQuery{}
	inventory, err := p.Availability(ctx, q)
	if err != nil || len(inventory.Records) != 1 || inventory.Records[0].ExternalUnitID != p.mapping.ExternalUnitID {
		t.Fatal(inventory, err)
	}
	read := func() b.Pricing {
		prices, err := p.Pricing(ctx, q, b.OpRates)
		if err != nil || len(prices.Records) != 1 || prices.Records[0].Rate == nil {
			t.Fatal(prices, err)
		}
		return prices.Records[0]
	}
	w := b.BookingWrite[b.Pricing]{OperationID: "rate", Target: read().Source, Value: b.Pricing{Rate: &b.BookingAmount{Currency: "USD", Amount: 17200}}}
	receipt, err := p.UpdatePricing(ctx, w)
	confirmed := read()
	if err != nil || receipt.State != "confirmed" || receipt.Result != confirmed.Source || confirmed.Rate.Amount != 17200 {
		t.Fatal(receipt, err)
	}
	p.ExpireGrant(b.OpUpdateRates)
	w.OperationID, w.Target, w.Value.Rate = "denied", confirmed.Source, &b.BookingAmount{Currency: "USD", Amount: 15100}
	var denied *b.CapabilityError
	if _, err := p.UpdatePricing(ctx, w); !errors.As(err, &denied) || denied.Operation != b.OpUpdateRates {
		t.Fatal(err)
	}
	if got := read(); got.Source != confirmed.Source || *got.Rate != *confirmed.Rate || len(p.Effects()) != 1 {
		t.Fatal("unauthorized update changed the rate", got)
	}
}

func TestAgodaIndependentMessagingGrant(t *testing.T) {
	p, err := NewSandbox(b.Agoda, synthetic.Casa)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	q := b.BookingQuery{}
	threads, err := p.Conversations(ctx, q)
	if err != nil || len(threads.Records) != 1 {
		t.Fatal(threads, err)
	}
	p.ExpireGrant(b.OpSendMessage)
	reply := b.BookingWrite[b.GuestMessage]{OperationID: "denied", Target: threads.Records[0].Source, Value: b.GuestMessage{Text: "Directions"}}
	var denied *b.CapabilityError
	if _, err := b.SendReply(ctx, p, reply, false); !errors.As(err, &denied) || denied.RequiredGrant != "message.send" || len(p.Effects()) != 0 {
		t.Fatal(err)
	}
	if reservations, err := p.Reservations(ctx, q); err != nil || len(reservations.Records) == 0 {
		t.Fatal(reservations, err)
	}
}
