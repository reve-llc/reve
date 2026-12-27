package channel

import (
	"encoding/json"

	b "github.com/reve-llc/reve/server/integration"
)

const expediaLodging = "https://developers.expediagroup.com/supply/lodging"

func init() {
	register(Profile{Guide: &Guide{Dashboard: partnerCentral, Inbox: partnerCentral, Claims: partnerCentral, Trips: "https://www.expedia.com/trips", ClaimName: "Partner Central", customize: expediaGuide}, Channel: b.Expedia, Name: "Expedia", Evidence: expediaLodging,
		Onboarding:  "Verify lodging connectivity partner access and property enrollment. Map room types and rate plans before inventory changes.",
		Requirement: expediaRequirement, Encode: encodeExpedia, Decode: decodeExpedia})
}

func expediaRequirement(op b.Operation) Requirement {
	switch op {
	case b.OpReservations, b.OpGuests, b.OpChanges, b.OpAcknowledge:
		return Requirement{expediaLodging, "Reservation delivery or retrieval for the connected property", "Confirm the property ID, change and cancellation delivery and any acknowledgment requirements."}
	case b.OpAvailability, b.OpRates, b.OpMinimumStay, b.OpRestrictions:
		return Requirement{expediaLodging, "Inventory or rate read access", "Verify readback for this room type and rate plan before comparing observed values."}
	case b.OpBlock, b.OpRelease, b.OpUpdateRates, b.OpUpdateMinimumStay, b.OpUpdateRestrictions:
		return Requirement{expediaLodging, "Availability and Rates write access for " + string(op), "Validate the property, room type, pricing model and rate plan. Check acceptance before recording success."}
	case b.OpConversations, b.OpMessages, b.OpParticipants, b.OpSendMessage, b.OpSendAutomatedMessage, b.OpSendAttachment, b.OpAttachment:
		return Requirement{expediaLodging, "Traveler messaging capability for this property and action", "Verify the conversation and send permissions. Reconcile an uncertain reply before retrying."}
	default:
		return Requirement{expediaLodging, "Lodging partner approval and property scope for " + string(op), "Confirm this operation with Expedia Group. Use Partner Central manually while blocked."}
	}
}

// The original single-room fixture has no allocation fields. Qualified
// deliveries always name a room stay and a physical allocation, even on cancellation.
type expediaBooking struct {
	Partner  string        `json:"partnerAccount"`
	Property string        `json:"propertyId"`
	ID       string        `json:"id"`
	Revision int64         `json:"revision"`
	Status   string        `json:"status"`
	Rooms    []expediaRoom `json:"roomStays"`
}
type expediaRoom struct {
	Stay       string `json:"roomStayId,omitempty"`
	Allocation string `json:"allocationId,omitempty"`
	Plan       string `json:"ratePlanId,omitempty"`
	Model      string `json:"pricingModel,omitempty"`
	Occupancy  string `json:"occupancy,omitempty"`
	ID         string `json:"roomTypeId"`
	Arrival    string `json:"checkInDate"`
	Departure  string `json:"checkOutDate"`
	Currency   string `json:"currencyCode"`
	Gross      *int64 `json:"totalMinor"`
}

func encodeExpedia(r Record) ([]byte, error) {
	status := map[string]string{"confirmed": "BOOKED", "active": "CHECKED_IN", "completed": "CHECKED_OUT", "cancelled": "CANCELLED", "no_show": "NO_SHOW"}[r.State]
	if status == "" || r.Amount < 0 {
		return nil, ErrRecord
	}
	room := expediaRoom{ID: r.Unit, Arrival: r.Arrival, Departure: r.Departure, Currency: r.Currency, Gross: &r.Amount}
	return json.Marshal(expediaBooking{Partner: r.Account, Property: r.Listing, ID: r.ID, Revision: r.Revision, Status: status, Rooms: []expediaRoom{room}})
}

func decodeExpedia(data []byte) (Record, error) {
	rooms, err := DecodeExpediaRooms(data)
	if err != nil || len(rooms) != 1 || rooms[0].Expedia != nil {
		return Record{}, ErrRecord
	}
	return rooms[0].Record, nil
}

func DecodeExpediaRooms(data []byte) ([]BookingFixtureRoom, error) {
	var r expediaBooking
	if len(data) > 16384 || !singleJSON(data, &r) || len(r.Rooms) < 1 || len(r.Rooms) > 50 {
		return nil, ErrRecord
	}
	state := map[string]string{"BOOKED": "confirmed", "MODIFIED": "confirmed", "CHECKED_IN": "active", "CHECKED_OUT": "completed", "CANCELLED": "cancelled", "NO_SHOW": "no_show"}[r.Status]
	if state == "" {
		return nil, ErrRecord
	}
	seen := map[string]bool{}
	var rooms []BookingFixtureRoom
	for _, room := range r.Rooms {
		if room.Gross == nil {
			return nil, ErrRecord
		}
		v := BookingFixtureRoom{Record: Record{Account: r.Partner, Listing: r.Property, Unit: room.ID, ID: r.ID, Revision: r.Revision, State: state, Arrival: room.Arrival, Departure: room.Departure, Currency: room.Currency, Amount: *room.Gross}}
		if len(r.Rooms) > 1 || room.Stay != "" || room.Allocation != "" || room.Plan != "" || room.Model != "" || room.Occupancy != "" {
			d := ExpediaStay{Reservation: r.ID, Stay: room.Stay, Type: room.ID, Plan: ExpediaPlan{room.Plan, room.Currency, room.Model, room.Occupancy}, Change: state}
			if r.Status == "MODIFIED" {
				d.Change = "amended"
			}
			if room.Stay == "" || !BookingID.MatchString(room.Allocation) || seen["allocation:"+room.Allocation] || seen["stay:"+room.Stay] || !d.Valid(BookingReference(r.ID, room.Stay), state) {
				return nil, ErrRecord
			}
			seen["allocation:"+room.Allocation], seen["stay:"+room.Stay] = true, true
			v.Unit, v.RoomReservation, v.Expedia = room.Allocation, room.Stay, &d
		}
		rooms = append(rooms, v)
	}
	return rooms, nil
}
