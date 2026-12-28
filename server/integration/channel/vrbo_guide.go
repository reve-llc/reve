package channel

import (
	"slices"

	b "github.com/reve-llc/reve/server/integration"
)

const vrboHome = "https://www.vrbo.com/"

// Operator attestations are keyed by assignment. A manager's reservation
// access never supplies a host's manual inbox or damage filing rights.
type VrboAccess struct {
	Owner         string                `json:"ownerAccount"`
	Listing       string                `json:"listingId"`
	Unit          string                `json:"rentalUnitId"`
	Calendar      bool                  `json:"calendar"`
	Inbox         bool                  `json:"inbox"`
	Manual        []b.Operation         `json:"manual"`
	Manager       string                `json:"manager"`
	ManagerScopes []b.Operation         `json:"managerScopes"`
	Damage        map[string]VrboDamage `json:"damage"`
}

type VrboDamage struct {
	Arrangement string `json:"arrangement"`
	Limit       int64  `json:"limitMinor"`
	Currency    string `json:"currency"`
	Checkout    string `json:"checkout"`
	Deadline    string `json:"deadline"`
	Filing      bool   `json:"filing"`
}

func (a VrboAccess) AllowsManager(op b.Operation) bool {
	return a.Manager != "" && slices.Contains(a.ManagerScopes, op)
}

func vrboGuide(features []Feature) {
	for i := range features {
		f := &features[i]
		switch f.Number {
		case 1:
			f.Instruction = "Check the rental owner account and each integrated manager permission. Revoke unwanted methods independently."
		case 2:
			f.Name = "Rental listing and unit"
			f.Instruction = "Match the Vrbo listing and rental unit with the physical property and owner before sharing a calendar."
		case 3:
			f.Instruction = "Confirm calendar sharing for this rental under Calendar feeds. Keep missing events blocked until the owner verifies the nights."
		case 4:
			f.Instruction = "Test the forwarding address in Booking email. Check unknown notices in the Vrbo dashboard before retrying."
		case 18:
			f.Instruction = "Check the Vrbo inbox before accepting or declining a request. For a new reservation, enter its creation reference. Inquiries and pre-approvals hold no nights. Wait for verified booking dates."
			f.Fields = append(f.Fields, "requestChecked")
		case 19:
			f.Instruction = "Verify the reservation ID, rental unit and confirmed dates in Vrbo. Calendar occupancy alone cannot identify the traveler."
		case 22:
			f.Instruction = "Share only the Vrbo home link. Ask the traveler to sign in with the original account and open their trip."
		case 23:
			f.Name = "Inquiries and pre-approvals"
			f.Instruction = "Check the traveler thread in the Vrbo inbox. Neither an inquiry nor a pre-approval reserves dates."
		case 24:
			f.Instruction = "Check the traveler thread and confirmed reservation ID together. Resolve ambiguous matches in the Vrbo inbox."
		case 25, 26, 27:
			f.Instruction += " Verify delivery in the Vrbo inbox before retrying."
		case 31:
			f.Destination = vrboHome + "lp/b/owner-account"
		case 32:
			f.Instruction = "Check the deposit, currency, eligible limit, inspection evidence, filing rights and deadline for this reservation. File manually in Vrbo only while eligible."
			f.Fields = []string{"reference", "case", "eligibility", "evidence", "amount", "currency", "deadline"}
		case 33:
			f.Destination = vrboHome + "lp/b/owner-account"
			f.Instruction = "Track inspection evidence, decisions and deadlines separately. Alert the host before the actual Vrbo filing window closes."
		}
	}
}
