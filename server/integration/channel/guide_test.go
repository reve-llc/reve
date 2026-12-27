package channel

import (
	"testing"

	b "github.com/reve-llc/reve/server/integration"
)

func TestAirbnbApproval(t *testing.T) {
	valid := APIApproval{Program: "test", HostConsent: "test", Free: true, Mappings: []string{"assignment"}, Scopes: []b.Operation{b.OpReservations, b.OpChanges, b.OpNotifications, b.OpSubmitClaim, b.OpSendMessage}}
	for op := range b.BookingOperations() {
		want := op == b.OpReservations || op == b.OpChanges || op == b.OpNotifications
		if valid.Allows(op) != want {
			t.Fatal(op)
		}
	}
	for _, remove := range []func(*APIApproval){
		func(a *APIApproval) { a.Program = "" },
		func(a *APIApproval) { a.HostConsent = "" },
		func(a *APIApproval) { a.Free = false },
		func(a *APIApproval) { a.Mappings = nil },
		func(a *APIApproval) { a.Scopes = []b.Operation{b.OpChanges} },
		func(a *APIApproval) { a.Scopes = []b.Operation{b.OpReservations} },
	} {
		v := valid
		remove(&v)
		if v.Allows(b.OpReservations) || v.Allows(b.OpChanges) || v.Allows(b.OpNotifications) {
			t.Fatal("incomplete approval enabled import")
		}
	}
	valid.Scopes = valid.Scopes[:2]
	if !valid.Allows(b.OpChanges) || valid.Allows(b.OpNotifications) {
		t.Fatal("webhook permission crossed into polling")
	}
}
