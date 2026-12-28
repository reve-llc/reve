package channel

import (
	"errors"
	"strings"
	"testing"

	b "github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/bookingtest"
	"github.com/reve-llc/reve/server/integration/synthetic"
)

func TestChannelCertification(t *testing.T) {
	for c, profile := range profiles {
		t.Run(profile.Name, func(t *testing.T) {
			for op := range b.BookingOperations() {
				req := profile.Requirement(op)
				if req.Approval == "" || req.Next == "" || !strings.HasPrefix(req.Evidence, "https://") {
					t.Fatal(op, req)
				}
			}
			for _, property := range []string{synthetic.Casa, synthetic.Villa} {
				t.Run(property, func(t *testing.T) {
					p, err := NewSandbox(c, property)
					if err != nil {
						t.Fatal(err)
					}
					bookingtest.Certify(t, p)
				})
			}
			t.Run("isolation and grants", func(t *testing.T) {
				ctx := t.Context()
				casa, err := NewSandbox(c, synthetic.Casa)
				if err != nil {
					t.Fatal(err)
				}
				villa, err := NewSandbox(c, synthetic.Villa)
				if err != nil {
					t.Fatal(err)
				}
				m := casa.mapping
				fixture := Record{Account: m.Account.ExternalID, Listing: m.ListingID, Unit: m.ExternalUnitID, ID: "ABC", State: "confirmed", Revision: 2, Arrival: "2027-04-03", Departure: "2027-04-05", Currency: "DOP", Amount: 123401}
				data, err := profile.Encode(fixture)
				if err != nil {
					t.Fatal(err)
				}
				access, err := casa.Capabilities(ctx)
				if err != nil {
					t.Fatal(err)
				}
				r, err := Normalize(access, m, data)
				if err != nil || r.Source.Revision != "2" || r.Charges[0].Value.Currency != "DOP" || r.Charges[0].Value.Amount != 123401 {
					t.Fatal(r, err)
				}
				if _, err := Normalize(access, villa.mapping, data); !errors.Is(err, ErrScope) {
					t.Fatal(err)
				}
				other, err := villa.Capabilities(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := Normalize(other, villa.mapping, data); !errors.Is(err, ErrScope) {
					t.Fatal(err)
				}
				if _, err := villa.CancelReservation(ctx, b.BookingWrite[b.Reservation]{Target: r.Source, OperationID: "outside", Value: r}); err == nil || len(villa.Effects()) != 0 {
					t.Fatal("cross-property write")
				}
				for _, change := range []func(*Record){
					func(v *Record) { v.Unit += "x" }, func(v *Record) { v.Listing += "x" }, func(v *Record) { v.Currency = "EUR" },
					func(v *Record) { v.Arrival = v.Departure }, func(v *Record) { v.Revision = 0 }, func(v *Record) { v.ID = " " },
				} {
					v := fixture
					change(&v)
					raw, err := profile.Encode(v)
					if err == nil {
						if _, err := Normalize(access, m, raw); err == nil {
							t.Fatalf("accepted %+v", v)
						}
					}
				}
				for _, method := range []b.ConnectionMethod{b.Browser, b.Calendar, b.Email, b.ChannelManager} {
					a := access
					a.Method = method
					if _, err := Normalize(a, m, data); !errors.Is(err, ErrScope) {
						t.Fatal(method, err)
					}
				}
				access.Revoked = true
				if _, err := Normalize(access, m, data); err == nil {
					t.Fatal("accepted revoked account")
				}
				casa.ExpireGrant(b.OpBlock)
				q := b.BookingQuery{}
				price, err := casa.Pricing(ctx, q, b.OpRates)
				if err != nil {
					t.Fatal(err)
				}
				v := b.Pricing{Rate: &b.BookingAmount{Currency: "USD", Amount: 13500}}
				if _, err := casa.UpdatePricing(ctx, b.BookingWrite[b.Pricing]{OperationID: "price", Target: price.Records[0].Source, Value: v}); err != nil {
					t.Fatal(err)
				}
				price, err = casa.Pricing(ctx, q, b.OpRates)
				if err != nil || price.Records[0].Rate.Amount != 13500 {
					t.Fatal(err)
				}
				listing, err := casa.Listings(ctx, q)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := casa.Block(ctx, b.BookingWrite[b.AvailabilityBlock]{OperationID: "block", Target: listing.Records[0].Units[0].Source, Value: b.AvailabilityBlock{Dates: r.Dates}}); err == nil || len(casa.Effects()) != 1 {
					t.Fatal("price grant allowed block")
				}
			})
		})
	}
}

func TestSandboxRejectsUnreadableStay(t *testing.T) {
	ctx := t.Context()
	p, err := NewSandbox(b.Airbnb, synthetic.Casa)
	if err != nil {
		t.Fatal(err)
	}
	q := b.BookingQuery{}
	price, err := p.Pricing(ctx, q, b.OpRates)
	if err != nil {
		t.Fatal(err)
	}
	value := b.Pricing{Rate: &b.BookingAmount{Currency: "USD", Amount: 400_000_000_000}}
	if _, err = p.UpdatePricing(ctx, b.BookingWrite[b.Pricing]{OperationID: "price", Target: price.Records[0].Source, Value: value}); err != nil {
		t.Fatal(err)
	}
	requests, err := p.Requests(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.AcceptReservation(ctx, b.BookingWrite[b.ReservationRequest]{OperationID: "accept", Target: requests.Records[0].Source}); !errors.Is(err, synthetic.ErrConflict) {
		t.Fatal("confirmed a total beyond the channel record limit")
	}
	if requests, err = p.Requests(ctx, q); err != nil || requests.Records[0].State != "pending" {
		t.Fatal(requests, err)
	}
	page, err := p.Reservations(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	original := page.Records[0]
	change := b.BookingWrite[b.Reservation]{OperationID: "modify", Target: original.Source, Value: b.Reservation{Dates: requests.Records[0].Dates}}
	if _, err = p.ModifyReservation(ctx, change); !errors.Is(err, synthetic.ErrConflict) {
		t.Fatal(err)
	}
	page, err = p.Reservations(ctx, b.BookingQuery{ID: original.Source.ExternalID})
	if err != nil || len(page.Records) != 1 || page.Records[0].Dates != original.Dates || page.Records[0].Source != original.Source {
		t.Fatal("failed update changed the original reservation", page, err)
	}
}
