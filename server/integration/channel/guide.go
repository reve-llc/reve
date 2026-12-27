package channel

import (
	"slices"

	b "github.com/reve-llc/reve/server/integration"
)

// Guide describes human steps, never a remote transport or a grant. Field
// names also select the server-side validators for a local preparation.
type Guide struct {
	Dashboard, Inbox, Claims, Trips string
	ClaimName                       string
	customize                       func([]Feature)
}

type Feature struct {
	Number      int           `json:"number"`
	Name        string        `json:"name"`
	Instruction string        `json:"instruction"`
	Destination string        `json:"destination"`
	Operations  []b.Operation `json:"operations"`
	Fields      []string      `json:"fields"`
}

func (g Guide) Features() []Feature {
	features := []Feature{
		{1, "Account access", "Check the host account and revoke each unwanted method under Connection methods.", g.Dashboard, []b.Operation{b.OpConnect, b.OpDisconnect}, nil},
		{2, "Listing and unit", "Compare the external identifiers with Listings and units before confirming the mapping.", g.Dashboard, []b.Operation{b.OpListings, b.OpMappings}, nil},
		{3, "Calendar occupancy", "Authorize the private export in Calendar feeds. Check disputed nights with the host.", g.Dashboard, []b.Operation{b.OpAvailability}, nil},
		{4, "Booking notices", "Test the forwarding rule in Booking email. Check the sender and any notices awaiting review.", g.Dashboard, []b.Operation{b.OpReservations}, nil},
		{5, "Source comparison", "Verify the booking reference before linking a calendar block. Run Reconcile now under Synchronization.", g.Dashboard, []b.Operation{b.OpSync, b.OpChanges, b.OpNotifications}, nil},
		{6, "Recovery", "Check each closure on the channel. Resolve open alerts and reconcile all affected accounts.", g.Dashboard, []b.Operation{b.OpHealth, b.OpOperationStatus}, nil},
		{7, "Listing draft", "Check for an existing listing first. Prepare a local title and summary for this property.", g.Dashboard, []b.Operation{"listing.create"}, []string{"title", "summary"}},
		{8, "Amenities and photos", "Check translation and media rights before uploading to the listing.", g.Dashboard, []b.Operation{"listing.populate"}, []string{"locale", "summary", "amenities", "media", "licensed"}},
		{9, "Edit content", "Compare the current provider value again before replacing it. Preserve any intervening edits.", g.Dashboard, []b.Operation{b.OpListings, "listing.edit"}, []string{"field", "before", "after"}},
		{10, "Publish listing", "Check required content, nightly price and availability. Verify the published ID against this mapping.", g.Dashboard, []b.Operation{"listing.publish"}, []string{"content", "amount", "currency", "arrival", "departure", "checked"}},
		{11, "Pause or resume sales", "Verify the sales state on the channel after changing it. Check existing instant bookings.", g.Dashboard, []b.Operation{"listing.pause", "listing.resume"}, []string{"sales"}},
		{12, "Unlist", "Review future stays. Confirm removal on the channel and retain this mapping for existing stays and conversations.", g.Dashboard, []b.Operation{"listing.unlist"}, []string{"reason"}},
		{13, "Nightly availability", "Review occupied dates, local holds and disputed nights in the property calendar. Check uncovered dates directly.", g.Dashboard, []b.Operation{b.OpAvailability}, nil},
		{14, "Block or release nights", "Use the private export under Calendar feeds. Verify the actual nights on the channel before recording closure in the property calendar.", g.Dashboard, []b.Operation{b.OpBlock, b.OpRelease}, []string{"inventory", "arrival", "departure"}},
		{15, "Nightly rate", "Check the nightly rate and currency separately from fees.", g.Dashboard, []b.Operation{b.OpRates, b.OpUpdateRates}, []string{"arrival", "departure", "amount", "currency"}},
		{16, "Fees", "Verify the fee component and basis separately from nightly rates.", g.Dashboard, []b.Operation{b.OpFees, b.OpUpdateFees}, []string{"component", "basis", "amount", "currency"}},
		{17, "Stay restrictions", "Check minimum stay and arrival and departure restrictions independently.", g.Dashboard, []b.Operation{b.OpMinimumStay, b.OpUpdateMinimumStay, b.OpRestrictions, b.OpUpdateRestrictions}, []string{"arrival", "departure", "minimum", "checkin", "checkout"}},
		{18, "Booking request", "Review availability and the deadline before deciding in the host dashboard. Wait for a verified confirmation to create a stay.", g.Dashboard, []b.Operation{b.OpRequests, b.OpAcceptReservation, b.OpDeclineReservation}, []string{"request", "arrival", "departure", "deadline", "decision"}},
		{19, "Confirmed reservation", "Check the confirmation code against an authorized source. Keep anonymous occupancy separate until verified.", g.Dashboard, []b.Operation{b.OpReservations, b.OpCreateReservation}, nil},
		{20, "Change a stay", "Confirm both date ranges on the channel. Wait for a newer verified amendment.", g.Dashboard, []b.Operation{b.OpModifyReservation}, []string{"reference", "arrival", "departure"}},
		{21, "Cancel a stay", "Check the cancellation and all remaining calendar blocks. A local note cannot release nights.", g.Dashboard, []b.Operation{b.OpCancelReservation}, []string{"reference", "reason"}},
		{22, "Guest self-service", "Share only the guest trips link. Ask the guest to sign in with the original booking account.", g.Trips, []b.Operation{"guest.self_service"}, nil},
		{23, "Pre-booking inquiries", "Check the original thread in the host inbox. An inquiry never holds nights.", g.Inbox, []b.Operation{b.OpInquiries}, nil},
		{24, "Guest history", "Check missing messages in the host inbox. Link by thread and confirmation code only.", g.Inbox, []b.Operation{b.OpConversations, b.OpMessages}, nil},
		{25, "Guest reply", "Recheck the recipient in the host inbox before sending. Check sent messages before trying again.", g.Inbox, []b.Operation{b.OpSendMessage}, []string{"thread", "draft"}},
		{26, "Attachment", "Review file type, recipient and privacy. Upload directly only if permitted. Omit the file otherwise.", g.Inbox, []b.Operation{b.OpAttachment, b.OpSendAttachment}, []string{"thread", "media", "type", "private"}},
		{27, "Scheduled message", "Review the draft, timing and channel policy. Automation requires separate content and automation grants.", g.Inbox, []b.Operation{b.OpSendMessage, b.OpSendAutomatedMessage}, []string{"thread", "draft", "deadline"}},
		{28, "Property work", "Set Reservation jobs rules and check staffing exceptions. Only canonical stays schedule work.", g.Dashboard, []b.Operation{b.OpReservations}, nil},
		{29, "Guest review", "Record permitted content and the provider response window.", g.Dashboard, []b.Operation{b.OpReviews}, []string{"reference", "review", "summary", "deadline"}},
		{30, "Review response", "Recheck the review, response window and publication rights before posting.", g.Dashboard, []b.Operation{b.OpRespondToReview}, []string{"review", "draft", "deadline", "rights"}},
		{31, "Private complaint", "Keep internal details private. Escalate through support from the original thread.", g.Claims, []b.Operation{b.OpClaims}, []string{"thread", "case", "summary"}},
		{32, g.ClaimName + " claim", "Verify eligibility and amount. File manually in the " + g.ClaimName + " and save the provider case reference.", g.Claims, []b.Operation{b.OpSubmitClaim}, []string{"reference", "case", "eligibility", "amount", "currency", "deadline"}},
		{33, "Case follow-up", "Compare evidence and deadlines with the provider case. Record each escalation or decision separately.", g.Claims, []b.Operation{b.OpClaimStatus, b.OpRespondToClaim, b.OpEscalateClaim}, []string{"case", "evidence", "deadline", "summary"}},
		{34, "Hosting earnings", "Review the reservation, statement line and currency. Use synthetic data in Booking accounting.", g.Dashboard, []b.Operation{b.OpFinancialLines}, nil},
		{35, "Deductions and refunds", "Match each adjustment to its original charge in simulated Booking accounting.", g.Dashboard, []b.Operation{b.OpFinancialLines}, nil},
		{36, "Settlement", "Compare statement totals and references with simulated receipts. Leave unmatched amounts open.", g.Dashboard, []b.Operation{b.OpPayouts, b.OpSettlements}, nil},
		{37, "Owner allocations", "Check simulated journals and property allocations by currency before posting. Keep internal details private.", g.Dashboard, []b.Operation{"journal.post"}, nil},
	}
	if g.customize != nil {
		g.customize(features)
	}
	return features
}

func (p Profile) Guided() bool { return p.Guide != nil }

// The optional recovery adapter is read-only. A server URL or a host's
// consent alone never establishes program eligibility or an operation scope.
type APIApproval struct {
	Program     string        `json:"program"`
	HostConsent string        `json:"hostConsent"`
	Free        bool          `json:"free"`
	Scopes      []b.Operation `json:"scopes"`
	Mappings    []string      `json:"mappings"`
}

func (a APIApproval) Allows(op b.Operation) bool {
	return a.Program != "" && a.HostConsent != "" && a.Free && len(a.Mappings) > 0 &&
		slices.Contains(a.Scopes, b.OpReservations) && slices.Contains(a.Scopes, b.OpChanges) &&
		(op == b.OpReservations || op == b.OpChanges || op == b.OpNotifications && slices.Contains(a.Scopes, op))
}
