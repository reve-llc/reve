package channel

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	b "github.com/reve-llc/reve/server/integration"
)

const bookingPartner = "https://connect.booking.com/"
const bookingDocs = "https://developers.booking.com/connectivity/docs/"

func init() {
	register(Profile{Channel: b.BookingCom, Name: "Booking.com", Evidence: bookingPartner,
		Onboarding:  "New connectivity integrations are paused. Verify existing partner eligibility and each property's connection types in the partner portal.",
		Requirement: bookingRequirement, Decode: decodeBooking, Encode: encodeBooking})
}

func bookingRequirement(op b.Operation) Requirement {
	switch op {
	case b.OpReservations, b.OpGuests, b.OpChanges, b.OpAcknowledge:
		return Requirement{bookingDocs + "reservations-api/reservations-overview", "Reservations connection and property authorization", "Verify the property's reservation delivery and acknowledgment permissions separately."}
	case b.OpRequests, b.OpParticipants, b.OpMessages, b.OpInquiries, b.OpConversations, b.OpSendMessage, b.OpAttachment, b.OpSendAttachment, b.OpSendAutomatedMessage:
		return Requirement{bookingDocs + "messaging-api/understanding-the-messaging-api", "Messaging connection and permission for this action", "Check the message window and verify messaging_api_rtb_enabled separately for request-to-book conversations."}
	case b.OpRates, b.OpUpdateRates, b.OpAvailability, b.OpBlock, b.OpRelease, b.OpMinimumStay, b.OpUpdateMinimumStay, b.OpRestrictions, b.OpUpdateRestrictions:
		return Requirement{bookingDocs + "b_xml-availability", "Rates & Availability property connection", "Check the room, rate plan and permission for this operation before updating inventory."}
	case b.OpPayouts, b.OpSettlements, b.OpFinancialLines:
		return Requirement{bookingDocs + "payments-api/managing-payment-and-payout-details", "Payments eligibility and payout detail access", "Verify eligibility for the property and reservation. Keep reconciliation simulated."}
	default:
		return Requirement{bookingPartner, "Partner eligibility and property permission for " + string(op), "Confirm support for this operation with the partner team. Use the Extranet manually until approved."}
	}
}

// A B.XML-inspired single-room fixture. Account and revision come from
// the test delivery envelope. Production multi-room bookings need their
// own identity and revision rules before they can be accepted.
type bookingEnvelope struct {
	XMLName  xml.Name      `xml:"reservation"`
	Account  string        `xml:"account,attr"`
	Revision int64         `xml:"revision,attr"`
	Listing  string        `xml:"hotel_id"`
	ID       string        `xml:"id"`
	Status   string        `xml:"status"`
	Rooms    []bookingRoom `xml:"room"`
}
type bookingRoom struct {
	Unit      string `xml:"id"`
	Arrival   string `xml:"arrival_date"`
	Departure string `xml:"departure_date"`
	Currency  string `xml:"currencycode"`
	Gross     string `xml:"totalprice"`
}

func encodeBooking(r Record) ([]byte, error) {
	status := map[string]string{"confirmed": "new", "active": "checked_in", "completed": "checked_out", "cancelled": "cancelled", "no_show": "no_show"}[r.State]
	if status == "" || r.Amount < 0 {
		return nil, ErrRecord
	}
	room := bookingRoom{Unit: r.Unit, Arrival: r.Arrival, Departure: r.Departure, Currency: r.Currency, Gross: fmt.Sprintf("%d.%02d", r.Amount/100, r.Amount%100)}
	return xml.Marshal(bookingEnvelope{Account: r.Account, Revision: r.Revision, Listing: r.Listing, ID: r.ID, Status: status, Rooms: []bookingRoom{room}})
}

var bookingPrice = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,2})?$`)

func decodeBooking(data []byte) (Record, error) {
	var doc bookingEnvelope
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimSpace(data)))
	if err := d.Decode(&doc); err != nil || len(doc.Rooms) != 1 {
		return Record{}, ErrRecord
	}
	if _, err := d.Token(); err != io.EOF {
		return Record{}, ErrRecord
	}
	room := doc.Rooms[0]
	if !bookingPrice.MatchString(room.Gross) {
		return Record{}, ErrRecord
	}
	whole, fraction, _ := strings.Cut(room.Gross, ".")
	gross, err := strconv.ParseInt(whole+(fraction + "00")[:2], 10, 64)
	state := map[string]string{"new": "confirmed", "modified": "confirmed", "checked_in": "active", "checked_out": "completed", "cancelled": "cancelled", "no_show": "no_show"}[doc.Status]
	if err != nil || state == "" {
		return Record{}, ErrRecord
	}
	return Record{Account: doc.Account, Revision: doc.Revision, Listing: doc.Listing, Unit: room.Unit, ID: doc.ID, State: state, Arrival: room.Arrival, Departure: room.Departure, Currency: room.Currency, Amount: gross}, nil
}
