// Package channel contains account-specific adapters for the booking pilot.
// Wire formats and provider onboarding evidence belong here, not in domain
// objects. Registering a codec never grants production access.
package channel

import (
	"errors"
	"strconv"
	"strings"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

type Requirement struct {
	Evidence string `json:"evidence"`
	Approval string `json:"approval"`
	Next     string `json:"next"`
}

// Record is the common boundary after decoding one synthetic, single-unit
// reservation. Amount is the gross in signed minor units, never a receipt.
type Record struct {
	Account, Listing, Unit, ID, State, Arrival, Departure, Currency string
	Revision, Amount                                                int64
}

type Profile struct {
	Guide                      *Guide
	Channel                    b.Channel
	Name, Onboarding, Evidence string
	Requirement                func(b.Operation) Requirement
	Decode                     func([]byte) (Record, error)
	Encode                     func(Record) ([]byte, error)
}

var profiles = map[b.Channel]Profile{}

// Only used at package initialization. A duplicate provider is an error.
func register(p Profile) {
	if _, exists := profiles[p.Channel]; exists || p.Decode == nil || p.Encode == nil || p.Requirement == nil {
		panic("invalid booking profile: " + string(p.Channel))
	}
	profiles[p.Channel] = p
}

func Lookup(channel b.Channel) (Profile, bool) {
	p, ok := profiles[channel]
	return p, ok
}

var ErrRecord = errors.New("check the synthetic reservation format, identity, revision, dates and currency")
var ErrScope = errors.New("verify the channel account and the confirmed property and unit mapping")

// Normalize requires a trusted mapping supplied by the caller. A document
// cannot select its own channel, credentials, grant or Reve destination.
func Normalize(access b.ConnectionAccess, mapping b.PropertyMapping, data []byte) (b.Reservation, error) {
	p, ok := Lookup(access.Account.Channel)
	if !ok || access.Account != mapping.Account || mapping.State != "confirmed" || mapping.PropertyID == "" || mapping.UnitID == "" ||
		access.Connector != "simulator" || (access.Method != b.OfficialAPI && access.Method != b.Simulation) {
		return b.Reservation{}, ErrScope
	}
	for _, op := range []b.Operation{b.OpSync, b.OpReservations} {
		if err := access.Require(op); err != nil {
			return b.Reservation{}, err
		}
	}
	if len(data) == 0 || len(data) > 16384 {
		return b.Reservation{}, ErrRecord
	}
	r, err := p.Decode(data)
	if err != nil {
		return b.Reservation{}, ErrRecord
	}
	if r.Account != mapping.Account.ExternalID || r.Unit != mapping.ExternalUnitID || r.Listing != mapping.ListingID {
		return b.Reservation{}, ErrScope
	}
	for _, key := range []string{r.Account, r.Listing, r.Unit, r.ID} {
		if strings.TrimSpace(key) != key || key == "" || len(key) > 160 || strings.ContainsAny(key, "\x00\r\n") {
			return b.Reservation{}, ErrRecord
		}
	}
	switch r.State {
	case "confirmed", "active", "completed", "cancelled", "no_show":
	default:
		return b.Reservation{}, ErrRecord
	}
	a, e1 := time.Parse(time.DateOnly, r.Arrival)
	d, e2 := time.Parse(time.DateOnly, r.Departure)
	if e1 != nil || e2 != nil || a.Year() < 1 || !d.After(a) || r.Revision <= 0 || (r.Currency != "USD" && r.Currency != "DOP") || r.Amount < 0 || r.Amount > b.MaxReservationGross {
		return b.Reservation{}, ErrRecord
	}
	src := b.BookingSource{Account: mapping.Account, Method: access.Method, Connector: access.Connector, ExternalID: r.ID, Revision: strconv.FormatInt(r.Revision, 10)}
	stay := b.Reservation{Source: src, ListingID: r.Listing, ExternalUnitID: r.Unit, State: r.State, Dates: b.StayDates{CheckIn: r.Arrival, CheckOut: r.Departure}}
	src.ExternalID = "gross:" + r.ID
	stay.Charges = []b.FinancialLine{{Source: src, ReservationID: r.ID, Kind: "charge", Value: b.BookingAmount{Currency: r.Currency, Amount: r.Amount}}}
	return stay, nil
}
