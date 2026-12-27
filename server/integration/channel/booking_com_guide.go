package channel

import (
	"regexp"
	"slices"

	b "github.com/reve-llc/reve/server/integration"
)

const extranet = "https://admin.booking.com/"

type RatePlan struct {
	ID        string `json:"id"`
	Currency  string `json:"currency"`
	Occupancy string `json:"occupancy"`
}

// BookingRoomAccess describes operator-verified evidence for one assignment.
// An Extranet check or a read grant never permits an API write.
type BookingRoomAccess struct {
	Accommodation    string     `json:"accommodationId"`
	Room             string     `json:"roomId"`
	Capacity         int        `json:"capacity"`
	Plans            []RatePlan `json:"ratePlans"`
	Connections      []string   `json:"connections"`
	Format           string     `json:"reservationFormat"`
	RequestMessaging bool       `json:"messaging_api_rtb_enabled"`
}

func (a BookingRoomAccess) Reservations() bool {
	if a.Capacity != 1 || len(a.Plans) == 0 || !slices.Contains(a.Connections, "RESERVATIONS") ||
		(a.Format != "ota-xml" && a.Format != "b-xml") {
		return false
	}
	seen := map[string]bool{}
	for _, p := range a.Plans {
		if !BookingID.MatchString(p.ID) || seen[p.ID] || (p.Currency != "USD" && p.Currency != "DOP") || !BookingID.MatchString(p.Occupancy) {
			return false
		}
		seen[p.ID] = true
	}
	return true
}

func (a BookingRoomAccess) PreBooking() bool {
	return a.RequestMessaging && slices.Contains(a.Connections, "MESSAGING")
}

var BookingID = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,72}$`)

// Retain the original reference for a one-room booking. Distinct room
// reservations must use the same qualified reference on every source.
func BookingReference(reservation, room string) string {
	if !BookingID.MatchString(reservation) {
		return ""
	}
	if room == "" {
		return reservation
	}
	if !BookingID.MatchString(room) {
		return ""
	}
	return reservation + "/" + room
}

func bookingGuide(features []Feature) {
	for i := range features {
		f := &features[i]
		switch f.Number {
		case 2:
			f.Name = "Accommodation, room and rate plans"
			f.Instruction = "Confirm the accommodation ID, room ID and each rate plan in the Extranet. Check pooled room capacity before mapping to one unit."
		case 3:
			f.Instruction = "Check room export eligibility under Calendar sync in the Extranet. Compare occupancy manually if this room cannot export a calendar."
		case 4:
			f.Instruction = "Test the account forwarding rule under Booking email. Verify unknown formats against Reservations in the Extranet."
		case 13:
			f.Instruction = "Compare room quantities by local date under Rates & availability in the Extranet. A calendar block cannot establish remaining capacity."
		case 14:
			f.Instruction = "Close or release only this room under Rates & availability in the Extranet. Verify the new quantity and each affected night before confirming closure."
			f.Fields = append(f.Fields, "quantity")
		case 15, 17:
			f.Instruction = "Verify this room’s rate plan, occupancy model, currency and restrictions under Rates & availability in the Extranet."
			f.Fields = append(f.Fields, "ratePlan", "occupancy")
		case 18:
			f.Instruction = "Check the request and decision deadline in the Extranet. Decide there before expiry. A message cannot confirm a stay."
		case 19:
			f.Operations = append(f.Operations, b.OpAcknowledge)
			f.Instruction = "Verify the reservation number and each room reservation ID in the Extranet. Check OTA XML acknowledgment status separately. B.XML has no acknowledgment."
		case 20, 21:
			f.Instruction += " Verify the exact room reservation in the Extranet. Leave other rooms unchanged."
		case 22:
			f.Instruction = "Share the Booking.com bookings link only. Ask the guest to open the original reservation and check the confirmation email."
		case 23, 25, 26, 27:
			f.Instruction += " Check request-to-book messaging separately. Use the Extranet inbox before expiry if the reply is held."
		case 35:
			f.Name = "Commission, deductions and refunds"
			f.Instruction = "Compare each commission, fee and refund with its original reservation line in the Extranet statement. Keep adjustments simulated."
		case 36:
			f.Instruction = "Check payout eligibility and settlement details separately for this accommodation. Match only simulated receipts against the Extranet report."
		}
	}
}
