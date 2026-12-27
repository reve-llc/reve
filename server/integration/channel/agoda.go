package channel

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"

	b "github.com/reve-llc/reve/server/integration"
)

const agodaSupply = "https://developer.agoda.com/supply/docs/"

func init() {
	register(Profile{Guide: &Guide{Dashboard: ycs, Inbox: ycs, Claims: ycs, Trips: "https://www.agoda.com/", ClaimName: "Agoda YCS", customize: agodaGuide}, Channel: b.Agoda, Name: "Agoda", Evidence: agodaSupply + "introduction",
		Onboarding:  "Verify Supply Connectivity credentials, property access and room mapping. Messaging requires independent enablement.",
		Requirement: agodaRequirement, Encode: encodeAgoda, Decode: decodeAgoda})
}

func agodaRequirement(op b.Operation) Requirement {
	switch op {
	case b.OpReservations, b.OpGuests, b.OpChanges, b.OpAcknowledge:
		return Requirement{agodaSupply + "booking-retrieval", "Booking retrieval for the connected property", "Confirm the booking ID and permission to retrieve amendments and cancellations. Check acknowledgment separately."}
	case b.OpAvailability, b.OpRates, b.OpMinimumStay, b.OpRestrictions, b.OpBlock, b.OpRelease, b.OpUpdateRates, b.OpUpdateMinimumStay, b.OpUpdateRestrictions:
		return Requirement{agodaSupply + "availability-and-rates", "YCS property and room access for " + string(op), "Verify the property, room and rate plan. Confirm the specific read or update operation."}
	case b.OpParticipants, b.OpConversations, b.OpMessages, b.OpAttachment:
		return Requirement{agodaSupply + "messaging-introduction", "Messaging entitlement for this property", "Verify access to the reservation conversation and attachment metadata independently of booking retrieval."}
	case b.OpSendMessage, b.OpSendAutomatedMessage, b.OpSendAttachment:
		return Requirement{agodaSupply + "messaging-introduction", "Messaging entitlement and a read_write conversation", "Confirm messaging enablement and include text. Verify delivery separately after acceptance."}
	default:
		return Requirement{agodaSupply + "introduction", "Supply Connectivity approval and property scope for " + string(op), "Confirm support with Agoda. Use the partner portal manually until approved."}
	}
}

// The pilot supplies the account, revision and integer gross alongside
// YCS-style booking attributes. Never silently discard a second booking.
type agodaEnvelope struct {
	XMLName  xml.Name       `xml:"bookings"`
	Account  string         `xml:"account,attr"`
	Revision int64          `xml:"revision,attr"`
	Bookings []agodaBooking `xml:"booking"`
}
type agodaBooking struct {
	Property  string `xml:"property_id,attr"`
	Room      string `xml:"room_id,attr"`
	ID        string `xml:"booking_id,attr"`
	Status    string `xml:"status,attr"`
	Arrival   string `xml:"arrival,attr"`
	Departure string `xml:"departure,attr"`
	Currency  string `xml:"currency,attr"`
	Gross     string `xml:"gross_minor,attr"`
}

func encodeAgoda(r Record) ([]byte, error) {
	status := map[string]string{"confirmed": "ConfirmBooking", "active": "CheckIn", "completed": "CheckOut", "cancelled": "CancelBooking", "no_show": "NoShow"}[r.State]
	if status == "" || r.Amount < 0 {
		return nil, ErrRecord
	}
	booking := agodaBooking{Property: r.Listing, Room: r.Unit, ID: r.ID, Status: status, Arrival: r.Arrival, Departure: r.Departure, Currency: r.Currency, Gross: strconv.FormatInt(r.Amount, 10)}
	return xml.Marshal(agodaEnvelope{Account: r.Account, Revision: r.Revision, Bookings: []agodaBooking{booking}})
}

func decodeAgoda(data []byte) (Record, error) {
	var r agodaEnvelope
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimSpace(data)))
	if err := d.Decode(&r); err != nil || len(r.Bookings) != 1 {
		return Record{}, ErrRecord
	}
	if _, err := d.Token(); err != io.EOF {
		return Record{}, ErrRecord
	}
	booking := r.Bookings[0]
	gross, err := strconv.ParseUint(booking.Gross, 10, 63)
	if err != nil {
		return Record{}, ErrRecord
	}
	state := map[string]string{"ConfirmBooking": "confirmed", "AmendBooking": "confirmed", "CheckIn": "active", "CheckOut": "completed", "CancelBooking": "cancelled", "NoShow": "no_show"}[booking.Status]
	if state == "" {
		return Record{}, ErrRecord
	}
	return Record{Account: r.Account, Listing: booking.Property, Unit: booking.Room, ID: booking.ID, Revision: r.Revision, State: state, Arrival: booking.Arrival, Departure: booking.Departure, Currency: booking.Currency, Amount: int64(gross)}, nil
}
