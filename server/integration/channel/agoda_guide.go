package channel

import (
	"slices"

	b "github.com/reve-llc/reve/server/integration"
)

const ycs = "https://ycs.agoda.com/"

// The operator verifies one independently sellable room per assignment.
// Messaging enrollment never grants access to a particular conversation.
type AgodaAccess struct {
	Manager       string                 `json:"manager,omitempty"`
	ManagerScopes []b.Operation          `json:"managerScopes,omitempty"`
	Property      string                 `json:"propertyId"`
	Room          string                 `json:"roomId"`
	Plans         []AgodaPlan            `json:"ratePlans"`
	Calendar      bool                   `json:"calendar"`
	Email         []b.Operation          `json:"email"`
	API           []b.Operation          `json:"api"`
	Manual        []b.Operation          `json:"manual"`
	Messaging     bool                   `json:"messaging"`
	Threads       map[string]AgodaThread `json:"threads"`
}

type AgodaPlan struct {
	ID       string `json:"id"`
	Currency string `json:"currency"`
}

type AgodaThread struct {
	State string `json:"state"`
	Files bool   `json:"files"`
}

func (a AgodaAccess) Thread(id string) AgodaThread {
	t := a.Threads[id]
	if !a.Messaging || (t.State != "read_only" && t.State != "read_write") {
		return AgodaThread{}
	}
	return t
}

func (a AgodaAccess) ValidPlans() bool {
	seen := map[string]bool{}
	for _, p := range a.Plans {
		if !BookingID.MatchString(p.ID) || seen[p.ID] || p.Currency != "USD" && p.Currency != "DOP" {
			return false
		}
		seen[p.ID] = true
	}
	return len(a.Plans) > 0
}

func (a AgodaAccess) Allows(method b.ConnectionMethod, op b.Operation) bool {
	switch method {
	case b.Calendar:
		return a.Calendar && (op == b.OpAvailability || op == b.OpSync)
	case b.Email:
		if op == b.OpSync || op == b.OpReservations {
			return slices.Contains(a.Email, b.OpReservations)
		}
		return a.Messaging && slices.Contains(a.Email, b.OpMessages) && slices.Contains(a.Email, op)
	case b.OfficialAPI:
		has := func(op b.Operation) bool { return slices.Contains(a.API, op) }
		switch op {
		case b.OpReservations, b.OpChanges, b.OpNotifications:
			return has(op) && has(b.OpReservations) && has(b.OpChanges) && a.ValidPlans()
		case b.OpOperationStatus:
			return has(op)
		case b.OpUpdateRates:
			return has(op) && has(b.OpOperationStatus) && a.ValidPlans()
		case b.OpBlock:
			return has(op) && has(b.OpOperationStatus)
		case b.OpMessages, b.OpInquiries, b.OpConversations, b.OpAttachment:
			return a.Messaging && has(b.OpMessages) && has(op) && (has(b.OpInquiries) || has(b.OpConversations))
		case b.OpSendAutomatedMessage:
			return has(op) && a.Allows(method, b.OpSendMessage)
		case b.OpSendMessage:
			return has(op) && has(b.OpOperationStatus) && a.Messaging
		case b.OpSync:
			return a.Allows(method, b.OpReservations) || has(b.OpOperationStatus)
		}
	}
	return false
}

func agodaGuide(features []Feature) {
	for i := range features {
		f := &features[i]
		switch f.Number {
		case 2:
			f.Name = "Property, room and rate plans"
			f.Instruction = "Match the property, room and each plan in Agoda YCS. Resolve pooled rooms before confirming one physical unit."
		case 3:
			f.Instruction = "Check room export eligibility in Agoda YCS. Keep verified notices active if calendar sharing is unavailable."
		case 10, 15, 17:
			f.Fields = append(f.Fields, "ratePlan")
			f.Instruction += " Verify the rate plan and currency for this room in Agoda YCS."
		case 13:
			f.Instruction = "Compare local nights with this room’s availability in Agoda YCS. Check unresolved counts before opening sales."
		case 14:
			f.Fields = append(f.Fields, "quantity")
			f.Instruction = "Block one mapped room or release it manually in Agoda YCS. Check every night before verifying closure in the property calendar."
		case 19, 20, 21:
			f.Instruction += " Compare the original Agoda booking ID, room and latest revision in YCS."
		case 22:
			f.Instruction = "Share only the Agoda guest link. Ask the guest to sign in with the original account and open My bookings."
		case 23, 24:
			f.Instruction += " Verify messaging enrollment separately from booking retrieval."
		case 25:
			f.Instruction = "Check the writable conversation and recipient. Verify delivery in Agoda YCS before retrying."
		case 26:
			f.Fields = append(f.Fields, "draft")
			f.Operations = append(f.Operations, b.OpSendMessage)
			f.Instruction = "Include accompanying text. Check file eligibility and privacy separately. Omit unsupported files and notify the Admin."
		case 27:
			f.Fields = append(f.Fields, "content")
			f.Instruction = "Check automation and content permissions, timing and the writable conversation. Hold the draft for human review in Agoda YCS."
		}
		if f.Number == 14 || f.Number == 15 || f.Number == 25 {
			f.Operations = append(f.Operations, b.OpOperationStatus)
		}
	}
}
