package channel

import (
	"encoding/json"

	b "github.com/reve-llc/reve/server/integration"
)

const airbnbTerms = "https://www.airbnb.com/help/article/3418"

func init() {
	register(Profile{Guide: &Guide{
		Dashboard: "https://www.airbnb.com/hosting", Inbox: "https://www.airbnb.com/hosting/inbox",
		Claims: "https://www.airbnb.com/resolutions", Trips: "https://www.airbnb.com/trips", ClaimName: "Resolution Center",
	}, Channel: b.Airbnb, Name: "Airbnb", Evidence: airbnbTerms,
		Onboarding:  "API program approval, granted scopes and host consent are separate checks. Browser automation stays off without explicit platform permission.",
		Requirement: airbnbRequirement, Decode: decodeAirbnb, Encode: encodeAirbnb})
}

func airbnbRequirement(op b.Operation) Requirement {
	switch op {
	case b.OpAvailability:
		return Requirement{"https://www.airbnb.com/help/article/99", "Host-authorized private calendar or approved availability scope", "Use calendar sync for occupancy only. Verify a separate grant before making changes."}
	case b.OpClaims, b.OpSubmitClaim, b.OpRespondToClaim, b.OpEscalateClaim, b.OpClaimStatus:
		return Requirement{"https://www.airbnb.com/help/article/3591", "Resolution Center access for this action", "Prepare evidence locally. Use the Resolution Center manually and record confirmation separately."}
	case b.OpPayouts, b.OpSettlements, b.OpFinancialLines:
		return Requirement{airbnbTerms, "Earnings data scope and host consent", "Check the approved financial data scope. Keep reconciliation simulated."}
	case b.OpConnect, b.OpHealth:
		return Requirement{"https://www.airbnb.com/help/article/2908", "API program authorization or explicit platform permission for automation", "Check the partner agreement and approved scopes before asking the host to connect."}
	default:
		return Requirement{airbnbTerms, "API program approval, host consent and scope for " + string(op), "Verify this operation in the approved partner agreement. Use Airbnb manually until authorized."}
	}
}

// Synthetic contract only. Validate against the partner-specific API and
// approved scopes before adding any network transport.
type airbnbEnvelope struct {
	Host      string         `json:"host_account"`
	Listing   string         `json:"listing_id"`
	Unit      string         `json:"unit_code"`
	ID        string         `json:"confirmation_code"`
	Revision  int64          `json:"revision"`
	Status    string         `json:"status"`
	Arrival   string         `json:"check_in"`
	Departure string         `json:"check_out"`
	Earnings  airbnbEarnings `json:"earnings"`
}
type airbnbEarnings struct {
	Currency string `json:"currency"`
	Gross    *int64 `json:"gross_minor"`
}

func encodeAirbnb(r Record) ([]byte, error) {
	status := map[string]string{"confirmed": "accepted", "cancelled": "canceled", "active": "checked_in", "completed": "checked_out", "no_show": "no_show"}[r.State]
	if status == "" || r.Amount < 0 {
		return nil, ErrRecord
	}
	return json.Marshal(airbnbEnvelope{Host: r.Account, Listing: r.Listing, Unit: r.Unit, ID: r.ID, Revision: r.Revision, Status: status, Arrival: r.Arrival, Departure: r.Departure, Earnings: airbnbEarnings{Currency: r.Currency, Gross: &r.Amount}})
}

func decodeAirbnb(data []byte) (Record, error) {
	var doc airbnbEnvelope
	if !singleJSON(data, &doc) || doc.Earnings.Gross == nil {
		return Record{}, ErrRecord
	}
	state := map[string]string{"accepted": "confirmed", "canceled": "cancelled", "checked_in": "active", "checked_out": "completed", "no_show": "no_show"}[doc.Status]
	if state == "" {
		return Record{}, ErrRecord
	}
	return Record{Account: doc.Host, Listing: doc.Listing, Unit: doc.Unit, ID: doc.ID, Revision: doc.Revision, State: state, Arrival: doc.Arrival, Departure: doc.Departure, Currency: doc.Earnings.Currency, Amount: *doc.Earnings.Gross}, nil
}
