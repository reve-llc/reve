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
	register(Profile{Guide: &Guide{Dashboard: extranet, Inbox: extranet, Claims: extranet, Trips: "https://www.booking.com/myreservations.html", ClaimName: "Extranet", customize: bookingGuide}, Channel: b.BookingCom, Name: "Booking.com", Evidence: bookingPartner,
		Onboarding:  "Verify partner eligibility, machine account access and approved connection types per accommodation. Use the Extranet for unsupported actions.",
		Requirement: bookingRequirement, Decode: decodeBooking, Encode: encodeBooking})
}

func bookingRequirement(op b.Operation) Requirement {
	switch op {
	case b.OpReservations, b.OpGuests, b.OpChanges, b.OpAcknowledge:
		return Requirement{bookingDocs + "reservations-api/reservations-overview", "Reservations connection and property authorization", "Verify the property's reservation delivery and acknowledgment permissions separately."}
	case b.OpRequests, b.OpAcceptReservation, b.OpDeclineReservation:
		return Requirement{bookingDocs + "connections-api/mapping-connections", "Request access and separate decision rights", "Open the request in the Extranet and verify the decision deadline."}
	case b.OpParticipants, b.OpMessages, b.OpInquiries, b.OpConversations, b.OpSendMessage, b.OpAttachment, b.OpSendAttachment, b.OpSendAutomatedMessage:
		return Requirement{bookingDocs + "messaging-api/understanding-the-messaging-api", "Messaging connection and permission for this action", "Check the message window and verify messaging_api_rtb_enabled separately for request-to-book conversations."}
	case b.OpRates, b.OpUpdateRates, b.OpAvailability, b.OpBlock, b.OpRelease, b.OpMinimumStay, b.OpUpdateMinimumStay, b.OpRestrictions, b.OpUpdateRestrictions:
		return Requirement{bookingDocs + "b_xml-availability", "Rates & Availability property connection", "Check the room, rate plan and permission for this operation before updating inventory."}
	case b.OpFinancialLines:
		return Requirement{bookingDocs + "connections-api/mapping-connections", "Statement and commission details for this accommodation", "Verify charges, refunds and commission on the Extranet statement. Keep entries simulated."}
	case b.OpReviews, b.OpRespondToReview:
		return Requirement{bookingDocs + "connections-api/mapping-connections", "REVIEWS connection and permission for " + string(op), "Check the review window and response rights in the Extranet."}
	case b.OpPayouts, b.OpSettlements:
		return Requirement{bookingDocs + "payments-api/managing-payment-and-payout-details", "Payments eligibility and payout detail access", "Verify eligibility for the property and reservation. Keep reconciliation simulated."}
	default:
		return Requirement{bookingPartner, "Partner eligibility and property permission for " + string(op), "Confirm support for this operation with the partner team. Use the Extranet manually until approved."}
	}
}

// A B.XML-inspired synthetic fixture. Account and revision are pilot metadata.
// Live XML is handled by the approved adapter, never by this fixture codec.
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
	RoomReservation string `xml:"roomreservation_id,omitempty"`
	RatePlan        string `xml:"rate_id,omitempty"`
	Unit            string `xml:"id"`
	Arrival         string `xml:"arrival_date"`
	Departure       string `xml:"departure_date"`
	Currency        string `xml:"currencycode"`
	Gross           string `xml:"totalprice"`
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

type BookingFixtureRoom struct {
	Record
	RoomReservation, RatePlan string
	Expedia                   *ExpediaStay
}

func decodeBooking(data []byte) (Record, error) {
	rooms, err := DecodeBookingRooms(data)
	if err != nil || len(rooms) != 1 || rooms[0].RoomReservation != "" {
		return Record{}, ErrRecord
	}
	return rooms[0].Record, nil
}

func DecodeBookingRooms(data []byte) ([]BookingFixtureRoom, error) {
	var doc bookingEnvelope
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimSpace(data)))
	if len(data) > 16384 || d.Decode(&doc) != nil || len(doc.Rooms) == 0 || len(doc.Rooms) > 50 {
		return nil, ErrRecord
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, ErrRecord
	}
	var out []BookingFixtureRoom
	for _, room := range doc.Rooms {
		r, err := decodeBookingRoom(doc, room)
		if err != nil || (len(doc.Rooms) > 1 || room.RoomReservation != "" || room.RatePlan != "") &&
			(!BookingID.MatchString(room.RoomReservation) || !BookingID.MatchString(room.RatePlan)) {
			return nil, ErrRecord
		}
		out = append(out, BookingFixtureRoom{Record: r, RoomReservation: room.RoomReservation, RatePlan: room.RatePlan})
	}
	return out, nil
}

func decodeBookingRoom(doc bookingEnvelope, room bookingRoom) (Record, error) {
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
