package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

// Operator approval authorizes new sales only. Revoking it must leave
// confirmed guests, their conversations and servicing rules intact.
type directGrant struct {
	Admin    string `json:"adminId"`
	Property string `json:"propertyId"`
	Unit     string `json:"unitId"`
}

func directSales(admin, property, unit string) bool {
	var grants []directGrant
	return validID(unit) && json.Unmarshal([]byte(os.Getenv("REVE_DIRECT_BOOKINGS")), &grants) == nil &&
		slices.Contains(grants, directGrant{admin, property, unit})
}

func directHandle(property string, native bool) string {
	if native {
		return "live-" + directSlug(property)
	}
	return directSlug(property)
}

func (s directSource) open() bool {
	return s.state == "published" && (!s.native || s.content != nil && directSales(s.admin, s.property, s.unit))
}

// Sign the exact local dates, party, itemized amount and publication.
// Trip-specific offers cannot be reused for a new request or another stay.
func (q directQuote) signature(s directSource, d directDates, trip string) string {
	mac := hmac.New(sha256.New, s.key)
	_ = json.NewEncoder(mac).Encode([]any{s.connection, s.unit, s.content, d, trip, q.inventoryMoney, q.Nights, q.ExpiresAt.UTC()})
	return hex.EncodeToString(mac.Sum(nil))
}

func (q *directQuote) issue(s directSource, d directDates, trip string) {
	expiry := time.Now().UTC().Add(15 * time.Minute).Truncate(time.Second)
	q.ExpiresAt = &expiry
	q.QuoteID = q.signature(s, d, trip)
}

func (in directCommand) verifyQuote(s directSource, d directDates, q directQuote, trip string) error {
	q.ExpiresAt = in.ExpiresAt
	if len(s.key) != 32 || in.ExpiresAt == nil || !in.ExpiresAt.After(time.Now()) ||
		!hmac.Equal([]byte(in.QuoteID), []byte(q.signature(s, d, trip))) {
		return workConflict("This quote expired or changed. Check dates and prices again.")
	}
	return nil
}

var directWrites = []b.Operation{b.OpAcceptReservation, b.OpDeclineReservation, b.OpCancelReservation, b.OpModifyReservation, b.OpSendMessage, b.OpSendAttachment, b.OpRespondToReview}

func nativeChoice(account b.BookingAccount) bookingChoice {
	a := b.ConnectionAccess{Account: account, Method: b.Native, Connector: "native", Health: "healthy"}
	for _, op := range append(slices.Clone(directWrites), b.OpReviews, b.OpSendAutomatedMessage, b.OpMessages, b.OpAttachment, b.OpReservations, b.OpAvailability, b.OpInquiries, b.OpConversations) {
		a.Grants = append(a.Grants, string(op))
		a.Capabilities = append(a.Capabilities, b.Capability{Operation: op, Available: true, RequiredGrant: string(op)})
	}
	return bookingChoice{a, "Only this property's Direct reservations, reviews and guest conversations. Settlement is simulated."}
}
