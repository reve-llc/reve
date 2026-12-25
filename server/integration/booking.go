package integration

import (
	"context"
	"errors"
	"strings"
)

// BookingProvider is the common port for one account and connector. An
// adapter implements only the additional interfaces it supports. Capabilities
// must reflect the current connection, including property-specific grants.
// Check ConnectionAccess.Require immediately before each domain operation.
// Bootstrap, inspection and revocation use the controlling Admin's authority.
type BookingProvider interface {
	Connect(context.Context, BookingAccount) (ConnectionAccess, error)
	Disconnect(context.Context) error
	Health(context.Context) (string, error)
	Capabilities(context.Context) (ConnectionAccess, error)
	Sync(context.Context, SyncCheckpoint) (BookingPage[IncomingEvent], error)
	OperationStatus(ctx context.Context, operationID string) (OutgoingOperation, error)
}

// BookingPage uses an opaque next cursor. Empty means the last page.
type BookingPage[T any] struct {
	Records []T
	Next    string
}

// BookingQuery limits reads within the adapter's account. An empty ID requests
// a page of the records the caller may access. Dates are optional.
type BookingQuery struct {
	ID, ListingID, ExternalUnitID, Cursor string
	Dates                                 StayDates
}

// BookingWrite binds the normalized request to an idempotency key and target
// revision. An uncertain result must be reconciled before another submission.
type BookingWrite[T any] struct {
	OperationID string
	Target      BookingSource
	Value       T
}

type ListingProvider interface {
	Listings(context.Context, BookingQuery) (BookingPage[Listing], error)
	Mappings(context.Context, BookingQuery) (BookingPage[PropertyMapping], error)
}

type GuestProvider interface {
	Guests(context.Context, BookingQuery) (BookingPage[Guest], error)
	Participants(context.Context, BookingQuery) (BookingPage[Participant], error)
}

type ReservationProvider interface {
	Requests(context.Context, BookingQuery) (BookingPage[ReservationRequest], error)
	Reservations(context.Context, BookingQuery) (BookingPage[Reservation], error)
	CreateReservation(context.Context, BookingWrite[Reservation]) (OutgoingOperation, error)
	AcceptReservation(context.Context, BookingWrite[ReservationRequest]) (OutgoingOperation, error)
	DeclineReservation(context.Context, BookingWrite[ReservationRequest]) (OutgoingOperation, error)
	ModifyReservation(context.Context, BookingWrite[Reservation]) (OutgoingOperation, error)
	CancelReservation(context.Context, BookingWrite[Reservation]) (OutgoingOperation, error)
}

type AvailabilityProvider interface {
	Availability(context.Context, BookingQuery) (BookingPage[Availability], error)
	Block(context.Context, BookingWrite[AvailabilityBlock]) (OutgoingOperation, error)
	Release(context.Context, BookingWrite[AvailabilityBlock]) (OutgoingOperation, error)
}

// Pricing returns only the requested fields after RequirePricingRead.
// UpdatePricing calls RequirePricing on the complete patch before any write.
type PricingProvider interface {
	Pricing(ctx context.Context, query BookingQuery, fields ...Operation) (BookingPage[Pricing], error)
	UpdatePricing(context.Context, BookingWrite[Pricing]) (OutgoingOperation, error)
}

type ConversationProvider interface {
	Inquiries(context.Context, BookingQuery) (BookingPage[Inquiry], error)
	Conversations(context.Context, BookingQuery) (BookingPage[Conversation], error)
	Messages(context.Context, BookingQuery) (BookingPage[GuestMessage], error)
	Attachment(context.Context, BookingSource) (Attachment, error)
}

// Each write targets a conversation in BookingWrite.Target. File and automated
// sends need their own separate permissions in addition to message.send.
type MessagingProvider interface {
	SendMessage(context.Context, BookingWrite[GuestMessage]) (OutgoingOperation, error)
	SendAttachment(context.Context, BookingWrite[Attachment]) (OutgoingOperation, error)
	SendAutomatedMessage(context.Context, BookingWrite[GuestMessage]) (OutgoingOperation, error)
}

type ClaimProvider interface {
	Claims(context.Context, BookingQuery) (BookingPage[Claim], error)
	SubmitClaim(context.Context, BookingWrite[Claim]) (OutgoingOperation, error)
	RespondToClaim(context.Context, BookingWrite[ClaimDecision]) (OutgoingOperation, error)
	EscalateClaim(context.Context, BookingWrite[Claim]) (OutgoingOperation, error)
	ClaimStatus(context.Context, BookingSource) (Claim, error)
}

type PayoutProvider interface {
	FinancialLines(context.Context, BookingQuery) (BookingPage[FinancialLine], error)
	Payouts(context.Context, BookingQuery) (BookingPage[Payout], error)
	Settlements(context.Context, BookingQuery) (BookingPage[Settlement], error)
}

type ReviewProvider interface {
	Reviews(context.Context, BookingQuery) (BookingPage[Review], error)
	RespondToReview(context.Context, BookingWrite[string]) (OutgoingOperation, error)
}

type EventProvider interface {
	Notifications(context.Context) (<-chan IncomingEvent, error)
	Changes(context.Context, SyncCheckpoint) (BookingPage[IncomingEvent], error)
	Acknowledge(context.Context, BookingWrite[IncomingEvent]) (OutgoingOperation, error)
}

// SendReply checks every permission before dispatch. Text-only access never
// permits uploading a file. Standalone uploads use SendAttachment separately.
func SendReply(ctx context.Context, sender interface {
	BookingProvider
	MessagingProvider
}, w BookingWrite[GuestMessage], automated bool) (OutgoingOperation, error) {
	if w.OperationID == "" || w.Target.ExternalID == "" || (w.Value.ConversationID != "" && w.Value.ConversationID != w.Target.ExternalID) {
		return OutgoingOperation{}, errors.New("provide a stable operation ID and one conversation target")
	}
	a, err := sender.Capabilities(ctx)
	if err != nil {
		return OutgoingOperation{}, err
	}
	// Thread IDs are unique only within their originating channel account.
	// An authorized reply may use a different connector from the import.
	if a.Account != w.Target.Account || strings.TrimSpace(string(a.Account.Channel)) == "" || strings.TrimSpace(a.Account.ExternalID) == "" {
		return OutgoingOperation{}, errors.New("select a sender authorized for the conversation account")
	}
	if err := a.Require(OpSendMessage); err != nil {
		return OutgoingOperation{}, err
	}
	if len(w.Value.Attachments) != 0 {
		if err := a.Require(OpSendAttachment); err != nil {
			return OutgoingOperation{}, err
		}
	}
	if automated {
		if err := a.Require(OpSendAutomatedMessage); err != nil {
			return OutgoingOperation{}, err
		}
		return sender.SendAutomatedMessage(ctx, w)
	}
	return sender.SendMessage(ctx, w)
}
