// Package bookingtest provides a reusable booking contract for sandbox
// adapters. Run it only against resettable fixtures with no live transport.
package bookingtest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

// Fixture combines normalized ports with controls implemented by the test
// harness. Production providers need no test-only methods.
type Fixture interface {
	b.BookingProvider
	b.ListingProvider
	b.GuestProvider
	b.ReservationProvider
	b.AvailabilityProvider
	b.PricingProvider
	b.ConversationProvider
	b.MessagingProvider
	b.ClaimProvider
	b.PayoutProvider
	b.ReviewProvider
	b.EventProvider

	Reset()
	Advance(time.Duration)
	SetSupported(b.Operation, bool)
	ExpireGrant(b.Operation)
	SetOffline(bool)
	LoseNextResponse()
	DelayNextEvent(time.Duration)
	Inject(b.IncomingEvent, time.Duration) error
	Effects() []b.OutgoingOperation
}

// Certify checks domain behavior rather than provider-specific identifiers.
// A fixture starts on May 1 with one pending inquiry and a pair of overlapping
// stays in June. A single record fits on each page.
func Certify(t *testing.T, p Fixture) {
	t.Helper()
	t.Run("repeatable lifecycle", func(t *testing.T) {
		first := journey(t, p)
		second := journey(t, p)
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("reset changed results: %#v vs %#v", first, second)
		}
	})
	t.Run("lost reply and delayed cancellation", func(t *testing.T) { recovery(t, p) })
	t.Run("independent grants", func(t *testing.T) { permissions(t, p) })
	t.Run("inventory and requests", func(t *testing.T) { inventory(t, p) })
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func one[T any](t *testing.T, read func(context.Context, b.BookingQuery) (b.BookingPage[T], error), q b.BookingQuery) T {
	t.Helper()
	result, err := read(t.Context(), q)
	check(t, err)
	if len(result.Records) != 1 {
		t.Fatalf("wanted one record for %+v, got %+v", q, result)
	}
	return result.Records[0]
}

func dispatch[T any](t *testing.T, send func(context.Context, b.BookingWrite[T]) (b.OutgoingOperation, error), id string, target b.BookingSource, v T) b.BookingSource {
	t.Helper()
	result, err := send(t.Context(), b.BookingWrite[T]{OperationID: id, Target: target, Value: v})
	check(t, err)
	if result.ID != id || result.State != "confirmed" || result.Result.Account != target.Account || result.Result.ExternalID == "" || result.Result.Revision == "" {
		t.Fatalf("unconfirmed or unscoped result: %+v", result)
	}
	return result.Result
}

type outcome struct {
	stay    b.Reservation
	thread  b.Conversation
	review  b.Review
	dispute b.Claim
	payout  b.Payout
	effects []b.OutgoingOperation
}

func journey(t *testing.T, p Fixture) outcome {
	t.Helper()
	p.Reset()
	ctx := t.Context()
	access, err := p.Capabilities(ctx)
	check(t, err)
	check(t, p.Disconnect(ctx))
	health, err := p.Health(ctx)
	check(t, err)
	if health == "healthy" {
		t.Fatal("disconnect left account healthy")
	}
	_, err = p.Connect(ctx, access.Account)
	check(t, err)
	listing := one(t, p.Listings, b.BookingQuery{})
	q := b.BookingQuery{ListingID: listing.Source.ExternalID}
	mapping := one(t, p.Mappings, q)
	guest := one(t, p.Guests, q)
	participant := one(t, p.Participants, q)
	inquiry := one(t, p.Inquiries, q)
	request := one(t, p.Requests, q)
	thread := one(t, p.Conversations, q)
	message := one(t, p.Messages, q)
	if mapping.Account != access.Account || mapping.ExternalUnitID != listing.Units[0].Source.ExternalID || participant.GuestID != guest.Source.ExternalID ||
		inquiry.GuestID != participant.GuestID || request.InquiryID != inquiry.Source.ExternalID || thread.ReservationID != "" || thread.Source.ExternalID != inquiry.ConversationID || message.ConversationID != thread.Source.ExternalID {
		t.Fatal("broken pre-booking identity")
	}
	staySource := dispatch(t, p.AcceptReservation, "accept", request.Source, request)
	thread = one(t, p.Conversations, q)
	if thread.ReservationID != staySource.ExternalID || one(t, p.Messages, q).Source != message.Source {
		t.Fatal("confirmation lost inquiry history")
	}
	dispatch(t, p.SendAutomatedMessage, "welcome", thread.Source, b.GuestMessage{Text: "Welcome"})
	fileSource := dispatch(t, p.SendAttachment, "file", thread.Source, b.Attachment{Name: "guide.txt", Content: []byte("Kitchen")})
	file, err := p.Attachment(ctx, fileSource)
	check(t, err)
	if string(file.Content) != "Kitchen" {
		t.Fatal("attachment lost")
	}
	p.Advance(2 * 24 * time.Hour)
	stayQuery := b.BookingQuery{ID: staySource.ExternalID}
	if one(t, p.Reservations, stayQuery).State != "active" {
		t.Fatal("missing check-in")
	}
	p.Advance(3 * 24 * time.Hour)
	stay := one(t, p.Reservations, stayQuery)
	if stay.State != "completed" || stay.ConversationID != thread.Source.ExternalID {
		t.Fatal("missing checkout or conversation link")
	}
	dispatch(t, p.SendMessage, "follow-up", thread.Source, b.GuestMessage{Text: "Thank you for staying"})
	review := one(t, p.Reviews, q)
	dispatch(t, p.RespondToReview, "respond", review.Source, "Thank you")
	review = one(t, p.Reviews, q)
	if review.Response != "Thank you" || review.ReservationID != staySource.ExternalID {
		t.Fatal("missing published response")
	}
	claim := dispatch(t, p.SubmitClaim, "submit", stay.Source, b.Claim{Initiator: "host", Category: "damage", Requested: &b.BookingAmount{Amount: 2000, Currency: "USD"}})
	response := dispatch(t, p.RespondToClaim, "response", claim, b.ClaimDecision{Actor: "guest", Outcome: "disputed"})
	dispatch(t, p.EscalateClaim, "escalate", response, b.Claim{})
	dispute, err := p.ClaimStatus(ctx, claim)
	check(t, err)
	if dispute.State != "escalated" || len(dispute.Decisions) != 1 || one(t, p.Claims, q).ReservationID != staySource.ExternalID {
		t.Fatal("missing dispute history")
	}
	payout := one(t, p.Payouts, q)
	settlement := one(t, p.Settlements, q)
	if len(payout.Lines) != 2 || one(t, p.FinancialLines, q).ReservationID != staySource.ExternalID || settlement.PayoutID != payout.Source.ExternalID ||
		settlement.Value != payout.Total || payout.Total.Amount != payout.Lines[0].Value.Amount+payout.Lines[1].Value.Amount {
		t.Fatal("payout does not reconcile")
	}
	effects := p.Effects()
	if len(effects) != 8 {
		t.Fatalf("got %d effects, want 8", len(effects))
	}
	return outcome{stay, thread, review, dispute, payout, effects}
}

func recovery(t *testing.T, p Fixture) {
	p.Reset()
	ctx := t.Context()
	first, err := p.Sync(ctx, b.SyncCheckpoint{})
	check(t, err)
	if first.Next == "" || len(first.Records) != 1 {
		t.Fatal("fixture did not page")
	}
	next, err := p.Changes(ctx, b.SyncCheckpoint{Cursor: first.Next})
	check(t, err)
	if next.Next != "" || len(next.Records) != 1 || first.Records[0].Record.ExternalID == next.Records[0].Record.ExternalID {
		t.Fatal("overlap identities lost")
	}
	stay := one(t, p.Reservations, b.BookingQuery{ID: first.Records[0].Record.ExternalID})
	other := one(t, p.Reservations, b.BookingQuery{ID: next.Records[0].Record.ExternalID})
	if stay.Dates.CheckOut <= other.Dates.CheckIn || other.Dates.CheckOut <= stay.Dates.CheckIn {
		t.Fatal("missing independent overlap")
	}
	p.DelayNextEvent(time.Hour)
	cancelled := dispatch(t, p.CancelReservation, "cancel", stay.Source, stay)
	dispatch(t, p.CancelReservation, "cancel", stay.Source, stay)
	check(t, p.Inject(first.Records[0], 2*time.Hour))
	thread := one(t, p.Conversations, b.BookingQuery{})
	w := b.BookingWrite[b.GuestMessage]{OperationID: "reply", Target: thread.Source, Value: b.GuestMessage{Text: "Yes"}}
	p.LoseNextResponse()
	uncertain, err := b.SendReply(ctx, p, w, false)
	if err == nil || uncertain.State != "uncertain" || uncertain.ID != w.OperationID {
		t.Fatal("lost reply falsely confirmed or untraceable")
	}
	p.SetOffline(true)
	if _, err := p.OperationStatus(ctx, w.OperationID); !errors.Is(err, b.ErrOffline) {
		t.Fatal("outage hid uncertainty", err)
	}
	p.SetOffline(false)
	receipt, err := p.OperationStatus(ctx, w.OperationID)
	check(t, err)
	retry, err := b.SendReply(ctx, p, w, false)
	check(t, err)
	if retry != receipt || receipt.State != "confirmed" || len(p.Effects()) != 2 {
		t.Fatal("duplicate cancellation or reply")
	}
	read := func() []b.IncomingEvent {
		ch, err := p.Notifications(ctx)
		check(t, err)
		var events []b.IncomingEvent
		for event := range ch {
			events = append(events, event)
		}
		return events
	}
	if events := read(); len(events) != 3 || events[2].Record != receipt.Result {
		t.Fatal("wrong delivery order before cancellation")
	}
	p.Advance(2 * time.Hour)
	events := read()
	if len(events) != 5 || events[3].Record != cancelled || events[4] != first.Records[0] {
		t.Fatal("missing delayed cancellation or reordered duplicate")
	}
	if one(t, p.Reservations, b.BookingQuery{ID: stay.Source.ExternalID}).State != "cancelled" {
		t.Fatal("old notification resurrected stay")
	}
	dispatch(t, p.Acknowledge, "ack", events[0].Source, events[0])
	if len(read()) != 3 {
		t.Fatal("acknowledgment did not cover duplicate")
	}
}

func permissions(t *testing.T, p Fixture) {
	p.Reset()
	ctx := t.Context()
	p.SetSupported(b.OpSubmitClaim, false)
	stay := one(t, p.Reservations, b.BookingQuery{})
	_, err := p.SubmitClaim(ctx, b.BookingWrite[b.Claim]{OperationID: "disabled", Target: stay.Source})
	var denied *b.CapabilityError
	if !errors.As(err, &denied) || denied.Operation != b.OpSubmitClaim || denied.RequiredGrant == "" {
		t.Fatal("missing claim capability error", err)
	}
	claims, err := p.Claims(ctx, b.BookingQuery{})
	check(t, err)
	if len(claims.Records) != 0 || len(p.Effects()) != 0 {
		t.Fatal("unsupported claim submitted")
	}
	p.ExpireGrant(b.OpSendMessage)
	thread := one(t, p.Conversations, b.BookingQuery{})
	_, err = p.SendMessage(ctx, b.BookingWrite[b.GuestMessage]{OperationID: "expired", Target: thread.Source})
	if !errors.As(err, &denied) || denied.Operation != b.OpSendMessage || len(p.Effects()) != 0 {
		t.Fatal("expired grant allowed dispatch")
	}
}

func inventory(t *testing.T, p Fixture) {
	p.Reset()
	ctx := t.Context()
	r := one(t, p.Requests, b.BookingQuery{})
	dispatch(t, p.DeclineReservation, "decline", r.Source, r)
	if one(t, p.Requests, b.BookingQuery{}).State != "declined" {
		t.Fatal("request still open")
	}
	listing := one(t, p.Listings, b.BookingQuery{})
	q := b.BookingQuery{Dates: r.Dates}
	block := dispatch(t, p.Block, "close", listing.Units[0].Source, b.AvailabilityBlock{Dates: r.Dates})
	if one(t, p.Availability, q).Remaining != 0 {
		t.Fatal("block ignored")
	}
	dispatch(t, p.Release, "open", block, b.AvailabilityBlock{})
	if one(t, p.Availability, q).Remaining != 1 {
		t.Fatal("release ignored")
	}
	price, err := p.Pricing(ctx, q, b.OpRates)
	check(t, err)
	n := 3
	dispatch(t, p.UpdatePricing, "minimum", price.Records[0].Source, b.Pricing{MinimumStay: &n})
	updated, err := p.Pricing(ctx, q, b.OpMinimumStay)
	check(t, err)
	if updated.Records[0].Rate != nil || updated.Records[0].MinimumStay == nil || *updated.Records[0].MinimumStay != 3 {
		t.Fatal("incorrect pricing field selection")
	}
	v := b.Reservation{ListingID: r.ListingID, ExternalUnitID: r.ExternalUnitID, GuestID: r.GuestID, Dates: r.Dates}
	stay := dispatch(t, p.CreateReservation, "create", listing.Source, v)
	v.Dates.CheckOut = "2027-05-07"
	dispatch(t, p.ModifyReservation, "extend", stay, v)
	if one(t, p.Reservations, b.BookingQuery{ID: stay.ExternalID}).Dates != v.Dates {
		t.Fatal("stay change lost")
	}
}
