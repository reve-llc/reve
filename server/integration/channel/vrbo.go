package channel

import (
	"encoding/json"

	b "github.com/reve-llc/reve/server/integration"
)

const vrboHelp = "https://help.vrbo.com/articles/"

func init() {
	register(Profile{Guide: &Guide{Dashboard: vrboHome + "lp/b/owner-account", Inbox: vrboHome + "lp/b/owner-account", Claims: vrboHelp + "How-do-I-file-a-damage-deposit-claim", Trips: vrboHome, ClaimName: "Damage deposit", customize: vrboGuide}, Channel: b.Vrbo, Name: "Vrbo", Evidence: vrboHelp + "About-Vrbo-integration",
		Onboarding:  "Verify rental software connectivity, the linked Vrbo account and each listing. Confirm inbox and deposit permissions separately.",
		Requirement: vrboRequirement, Encode: encodeVrbo, Decode: decodeVrbo})
}

func vrboRequirement(op b.Operation) Requirement {
	switch op {
	case b.OpAvailability:
		return Requirement{vrboHelp + "How-do-I-import-my-iCal-or-Google-calendar", "Calendar authorization or rental availability access", "Confirm the listing supports calendar exchange. Reconcile blocks by reservation reference."}
	case b.OpRequests, b.OpInquiries, b.OpMessages, b.OpConversations, b.OpParticipants, b.OpAttachment, b.OpSendAttachment, b.OpSendMessage, b.OpSendAutomatedMessage:
		return Requirement{vrboHelp + "How-do-I-use-the-Inbox", "Messaging API permission for this listing and action", "Verify inquiry, reply and attachment permissions separately. Use the Vrbo inbox manually while blocked."}
	case b.OpClaims, b.OpSubmitClaim, b.OpRespondToClaim, b.OpEscalateClaim, b.OpClaimStatus:
		return Requirement{vrboHelp + "How-do-damage-deposits-work", "Deposit eligibility and a separate grant for " + string(op), "Verify the damage arrangement, checkout deadline and inspection evidence. File manually in Vrbo unless submission is authorized."}
	default:
		return Requirement{vrboHelp + "About-Vrbo-integration", "Approved rental connectivity and listing permission for " + string(op), "Check the listing and this action with the connectivity provider. Use the dashboard manually until confirmed."}
	}
}

// A pilot rental booking. Inquiries and pre-approvals are separate from
// occupancy, even when the traveler uses the same reference.
type vrboRental struct {
	Account   string `json:"ownerAccount"`
	Listing   string `json:"listingId"`
	Unit      string `json:"rentalUnitId"`
	ID        string `json:"reservationId"`
	Revision  int64  `json:"version"`
	Status    string `json:"status"`
	Arrival   string `json:"arrivalDate"`
	Departure string `json:"departureDate"`
	Currency  string `json:"currency"`
	Gross     *int64 `json:"rentalTotalMinor"`
}

func encodeVrbo(r Record) ([]byte, error) {
	status := map[string]string{"confirmed": "BOOKED", "active": "IN_HOUSE", "completed": "CHECKED_OUT", "cancelled": "CANCELED", "no_show": "NO_SHOW"}[r.State]
	if status == "" || r.Amount < 0 {
		return nil, ErrRecord
	}
	return json.Marshal(vrboRental{Account: r.Account, Listing: r.Listing, Unit: r.Unit, ID: r.ID, Revision: r.Revision, Status: status, Arrival: r.Arrival, Departure: r.Departure, Currency: r.Currency, Gross: &r.Amount})
}

func decodeVrbo(data []byte) (Record, error) {
	var r vrboRental
	if !singleJSON(data, &r) || r.Gross == nil {
		return Record{}, ErrRecord
	}
	state := map[string]string{"BOOKED": "confirmed", "IN_HOUSE": "active", "CHECKED_OUT": "completed", "CANCELED": "cancelled", "NO_SHOW": "no_show"}[r.Status]
	if state == "" {
		return Record{}, ErrRecord
	}
	return Record{Account: r.Account, Listing: r.Listing, Unit: r.Unit, ID: r.ID, Revision: r.Revision, State: state, Arrival: r.Arrival, Departure: r.Departure, Currency: r.Currency, Amount: *r.Gross}, nil
}
