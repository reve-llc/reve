package integration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

var (
	_ BookingTransactionProvider = (*Simulator)(nil)
	_ BankProvider               = (*Simulator)(nil)
	_ PaymentProvider            = (*Simulator)(nil)
	_ AccountingProvider         = (*Simulator)(nil)
)

// Exercise the narrow parts of the adapter contract in use here. Embedding
// the remaining ports leaves any unplanned dispatch visible as a test failure.
type syntheticProfile struct {
	BookingProvider
	ReservationProvider
	ConversationProvider
	MessagingProvider
	access ConnectionAccess
	source BookingSource
	sends  int
}

func (p *syntheticProfile) Capabilities(context.Context) (ConnectionAccess, error) {
	return p.access, nil
}

func (p *syntheticProfile) Reservations(_ context.Context, q BookingQuery) (BookingPage[Reservation], error) {
	if err := p.access.Require(OpReservations); err != nil {
		return BookingPage[Reservation]{}, err
	}
	return BookingPage[Reservation]{Records: []Reservation{{
		Source: p.source, ListingID: q.ListingID, State: "confirmed",
		Dates: StayDates{"2027-05-03", "2027-05-06"},
	}}}, nil
}

func (p *syntheticProfile) Conversations(_ context.Context, q BookingQuery) (BookingPage[Conversation], error) {
	if err := p.access.Require(OpConversations); err != nil {
		return BookingPage[Conversation]{}, err
	}
	return BookingPage[Conversation]{Records: []Conversation{{Source: p.source, ListingID: q.ListingID}}}, nil
}

func (p *syntheticProfile) SendMessage(_ context.Context, w BookingWrite[GuestMessage]) (OutgoingOperation, error) {
	p.sends++
	return OutgoingOperation{ID: w.OperationID, State: "confirmed"}, nil
}

func TestReservationContract(t *testing.T) {
	for i, channel := range []Channel{BookingCom, Airbnb, Vrbo, Expedia, Agoda, Direct} {
		source := BookingSource{
			Account: BookingAccount{Channel: channel, ExternalID: "mock-host"},
			Method:  Simulation, Connector: "pilot", ExternalID: fmt.Sprintf("stay-%d", i), Revision: fmt.Sprint(i + 1),
		}
		var provider ReservationProvider = &syntheticProfile{source: source, access: ConnectionAccess{
			Account: source.Account, Method: Simulation, Health: "healthy", Grants: []string{"reservation.read"},
			Capabilities: []Capability{{Operation: OpReservations, Available: true}},
		}}
		page, err := provider.Reservations(t.Context(), BookingQuery{ListingID: "Casa Maré"})
		if err != nil || len(page.Records) != 1 {
			t.Fatalf("%s: %v, %v", channel, page, err)
		}
		got := page.Records[0]
		if got.Source != source || got.ListingID != "Casa Maré" || got.State != "confirmed" || got.Dates != (StayDates{"2027-05-03", "2027-05-06"}) {
			t.Errorf("%s lost normalized fields or source: %+v", channel, got)
		}
	}
}

func TestReadOnlyConversation(t *testing.T) {
	p := &syntheticProfile{
		source: BookingSource{ExternalID: "thread", Method: Simulation, Account: BookingAccount{Vrbo, "mock-host"}},
		access: ConnectionAccess{
			Account: BookingAccount{Vrbo, "mock-host"}, Method: Simulation, Health: "healthy", Grants: []string{"conversation.read"},
			Capabilities: []Capability{
				{Operation: OpConversations, Available: true},
				{Operation: OpSendMessage, Available: true, RequiredGrant: "pilot:reply"},
			},
		},
	}
	var reader ConversationProvider = p
	page, err := reader.Conversations(t.Context(), BookingQuery{ListingID: "Villa Jacaranda"})
	if err != nil || len(page.Records) != 1 || page.Records[0].ListingID != "Villa Jacaranda" {
		t.Fatal(page, err)
	}
	write := BookingWrite[GuestMessage]{OperationID: "reply-1", Target: page.Records[0].Source, Value: GuestMessage{Text: "Welcome"}}
	_, err = SendReply(t.Context(), p, write, false)
	var denied *CapabilityError
	if !errors.As(err, &denied) || denied.RequiredGrant != "pilot:reply" || denied.Operation != OpSendMessage || denied.Method != Simulation || p.sends != 0 {
		t.Fatal(err, p.sends)
	}
	p.access.Grants = append(p.access.Grants, "pilot:reply")
	if _, err = SendReply(t.Context(), p, write, false); err != nil || p.sends != 1 {
		t.Fatal(err, p.sends)
	}
	if _, err := SendReply(t.Context(), p, write, true); !errors.As(err, &denied) || denied.Operation != OpSendAutomatedMessage || p.sends != 1 {
		t.Fatal(err, p.sends)
	}
	write.Value.ConversationID = "different"
	if _, err := SendReply(t.Context(), p, write, false); err == nil || p.sends != 1 {
		t.Fatal(err, p.sends)
	}
	write.Value.ConversationID = write.Target.ExternalID
	write.Value.Attachments = []Attachment{{Name: "invoice.pdf"}}
	if _, err := SendReply(t.Context(), p, write, false); !errors.As(err, &denied) || denied.Operation != OpSendAttachment || p.sends != 1 {
		t.Fatal(err, p.sends)
	}
}

func TestSendReplyRequiresConversationAccount(t *testing.T) {
	host := BookingAccount{Vrbo, "mock-host"}
	for _, tc := range []struct {
		name           string
		sender, target BookingAccount
		wantSends      int
	}{
		{"wrong account", host, BookingAccount{Vrbo, "other-host"}, 0},
		{"wrong channel", host, BookingAccount{Airbnb, "mock-host"}, 0},
		{"missing sender", BookingAccount{}, host, 0},
		{"missing target", host, BookingAccount{}, 0},
		{"missing channel on both", BookingAccount{"", "mock-host"}, BookingAccount{"", "mock-host"}, 0},
		{"missing account on both", BookingAccount{Vrbo, ""}, BookingAccount{Vrbo, ""}, 0},
		{"same account across connectors", host, host, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sender := &syntheticProfile{access: ConnectionAccess{
				Account: tc.sender, Method: OfficialAPI, Connector: "partner", Health: "healthy",
				Grants: []string{"message.send"}, Capabilities: []Capability{{Operation: OpSendMessage, Available: true}},
			}}
			write := BookingWrite[GuestMessage]{
				OperationID: "reply-1",
				Target:      BookingSource{Account: tc.target, Method: Email, Connector: "inbox", ExternalID: "shared-thread"},
				Value:       GuestMessage{ConversationID: "shared-thread", Text: "Welcome"},
			}
			_, err := SendReply(t.Context(), sender, write, false)
			if (err == nil) != (tc.wantSends == 1) || sender.sends != tc.wantSends {
				t.Fatal(err, sender.sends)
			}
		})
	}
}

func TestAccessFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*ConnectionAccess)
	}{
		{"revoked", func(a *ConnectionAccess) { a.Revoked = true }},
		{"offline", func(a *ConnectionAccess) { a.Health = "offline" }},
		{"unknown method", func(a *ConnectionAccess) { a.Method = "other" }},
		{"missing operation", func(a *ConnectionAccess) { a.Capabilities = nil }},
		{"unavailable", func(a *ConnectionAccess) { a.Capabilities[0].Available = false }},
		{"duplicate", func(a *ConnectionAccess) { a.Capabilities = append(a.Capabilities, a.Capabilities[0]) }},
		{"missing grant", func(a *ConnectionAccess) { a.Grants = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := ConnectionAccess{Method: OfficialAPI, Health: "healthy", Grants: []string{"claim.submit"}, Capabilities: []Capability{{Operation: OpSubmitClaim, Available: true}}}
			tc.change(&a)
			c := a.Inspect(OpSubmitClaim)
			if c.Available || c.RequiredGrant != "claim.submit" || c.Limitation == "" || a.Require(OpSubmitClaim) == nil {
				t.Fatal(c)
			}
		})
	}
}

func TestPartialPricingGrants(t *testing.T) {
	a := ConnectionAccess{Method: Simulation, Health: "healthy", Grants: []string{"rate.update"}, Capabilities: []Capability{{Operation: OpUpdateRates, Available: true}}}
	rate := &BookingAmount{Currency: "USD", Amount: 12000}
	if err := a.RequirePricing(Pricing{Rate: rate}); err != nil {
		t.Fatal(err)
	}
	if a.RequirePricingRead(OpRates) == nil || a.RequirePricingRead(OpUpdateRates) == nil {
		t.Fatal("write grant allowed a pricing read")
	}
	stay, closed := 3, false
	for op, patch := range map[Operation]Pricing{
		OpUpdateFees:         {Rate: rate, Fees: []FinancialLine{}},
		OpUpdateRestrictions: {Rate: rate, ClosedToArrival: &closed},
		OpUpdateMinimumStay:  {Rate: rate, MinimumStay: &stay},
	} {
		var denied *CapabilityError
		if err := a.RequirePricing(patch); !errors.As(err, &denied) || denied.Operation != op {
			t.Fatal(op, err)
		}
	}
}

func TestBookingMatrixCoversEveryPort(t *testing.T) {
	matrix, err := os.ReadFile("../../docs/booking-providers.md")
	if err != nil {
		t.Fatal(err)
	}
	methods := map[string]bool{}
	for _, port := range []reflect.Type{
		reflect.TypeFor[BookingProvider](), reflect.TypeFor[ListingProvider](), reflect.TypeFor[GuestProvider](),
		reflect.TypeFor[ReservationProvider](), reflect.TypeFor[AvailabilityProvider](), reflect.TypeFor[PricingProvider](),
		reflect.TypeFor[ConversationProvider](), reflect.TypeFor[MessagingProvider](), reflect.TypeFor[ClaimProvider](),
		reflect.TypeFor[PayoutProvider](), reflect.TypeFor[ReviewProvider](), reflect.TypeFor[EventProvider](),
	} {
		for i := range port.NumMethod() {
			methods[port.Name()+"."+port.Method(i).Name] = false
		}
	}
	ops := BookingOperations()
	for line := range strings.Lines(string(matrix)) {
		cols := strings.Split(strings.Trim(strings.TrimSpace(line), "| "), " | ")
		if !strings.HasPrefix(line, "| ") || !strings.Contains(cols[0], "Provider.") {
			continue
		}
		if len(cols) != 8 {
			t.Fatal("missing channel column", line)
		}
		if _, ok := methods[cols[0]]; !ok {
			t.Error("unknown method", cols[0])
		}
		methods[cols[0]] = true
		op := Operation(cols[1])
		if ops[op] != cols[2] {
			t.Error("unknown, duplicated or misdirected operation", line)
		}
		delete(ops, op)
	}
	if len(ops) != 0 {
		t.Error("undocumented operations", ops)
	}
	for name, found := range methods {
		if !found {
			t.Error("undocumented method", name)
		}
	}
}
