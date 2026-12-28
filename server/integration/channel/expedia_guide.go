package channel

import (
	"slices"

	b "github.com/reve-llc/reve/server/integration"
)

const partnerCentral = "https://www.expediapartnercentral.com/"

// Each allocation maps exactly one physical unit. The room type may repeat.
// The bridge translates partner-specific models to this small set.
type ExpediaPlan struct {
	ID        string `json:"id"`
	Currency  string `json:"currency"`
	Model     string `json:"pricingModel"`
	Occupancy string `json:"occupancy"`
}

func (p ExpediaPlan) Valid() bool {
	return BookingID.MatchString(p.ID) && (p.Currency == "USD" || p.Currency == "DOP") &&
		(p.Model == "per-day" && p.Occupancy == "room" || p.Model == "occupancy" && BookingID.MatchString(p.Occupancy) && p.Occupancy != "room")
}

type ExpediaAccess struct {
	Manager       string        `json:"manager,omitempty"`
	ManagerScopes []b.Operation `json:"managerScopes,omitempty"`
	Property      string        `json:"propertyId"`
	Type          string        `json:"roomTypeId"`
	Allocation    string        `json:"allocationId"`
	Plans         []ExpediaPlan `json:"ratePlans"`
	Calendar      bool          `json:"calendar"`
	Email         []b.Operation `json:"email"`
	Manual        []b.Operation `json:"manual"`
	API           []b.Operation `json:"api"`
	Changes       []string      `json:"changes"`
}

func (a ExpediaAccess) Plan(p ExpediaPlan) bool {
	return p.Valid() && slices.Contains(a.Plans, p)
}

func (a ExpediaAccess) Recovery() bool {
	return slices.Contains(a.API, b.OpReservations) && slices.Contains(a.API, b.OpChanges) && len(a.Changes) > 0
}

type ExpediaStay struct {
	Reservation string      `json:"reservationId"`
	Stay        string      `json:"roomStayId"`
	Type        string      `json:"roomTypeId"`
	Plan        ExpediaPlan `json:"ratePlan"`
	Change      string      `json:"change"`
}

func (e ExpediaStay) Valid(ref, state string) bool {
	return ref != "" && BookingReference(e.Reservation, e.Stay) == ref && BookingID.MatchString(e.Type) && e.Plan.Valid() &&
		(e.Change == state || e.Change == "amended" && state == "confirmed")
}

func expediaGuide(features []Feature) {
	for i := range features {
		f := &features[i]
		switch f.Number {
		case 2:
			f.Name = "Property, room type and allocation"
			f.Instruction = "Check each physical allocation, room type and rate plan in Partner Central. Never assign an entire room type to one unit."
		case 3:
			f.Instruction = "Verify a private calendar for this allocation before scheduling imports. If unavailable, compare verified notices with Partner Central."
		case 10, 15, 17:
			f.Fields = append(f.Fields, "roomType", "ratePlan", "pricingModel", "occupancy")
			if f.Number == 17 {
				f.Fields = append(f.Fields, "currency")
			}
			f.Instruction += " Compare room type, rate plan, pricing model, occupancy and currency in Partner Central."
		case 13:
			f.Instruction = "Compare room-type counts in Partner Central against all mapped units for each night. Escalate oversold or unassigned rooms."
		case 14:
			f.Fields = append(f.Fields, "roomType", "quantity")
			f.Instruction = "Change this allocation by one room only. Verify the resulting room-type count and each affected night in Partner Central."
		case 19, 20, 21:
			f.Instruction += " Match the Expedia itinerary and exact room stay in Partner Central. Leave all other rooms unchanged."
		case 22:
			f.Instruction = "Share only the Expedia trips link. Ask the traveler to sign in with the original account."
		case 23, 24, 25, 26, 27:
			f.Instruction += " Verify the traveler and thread in Partner Central. Check delivery before repeating any action."
		case 35:
			f.Instruction = "Match deductions and refunds against the lodging statement and verified settlement model in Partner Central. Keep entries simulated."
		}
		if f.Number == 15 || f.Number == 25 {
			f.Operations = append(f.Operations, b.OpOperationStatus)
		}
	}
}
