package integration

import (
	"fmt"
	"slices"
)

// MaxReservationGross is the largest total accepted in a reservation record, in minor units.
const MaxReservationGross = 999_999_999_999

// Operation names double as the default Reve grants. Adapters can supply a
// more specific provider grant on a Capability.
type Operation string

const (
	OpConnect              Operation = "connection.connect"
	OpDisconnect           Operation = "connection.disconnect"
	OpHealth               Operation = "connection.health"
	OpCapabilities         Operation = "connection.capabilities"
	OpSync                 Operation = "connection.sync"
	OpOperationStatus      Operation = "operation.status"
	OpListings             Operation = "listing.read"
	OpMappings             Operation = "mapping.read"
	OpGuests               Operation = "guest.read"
	OpParticipants         Operation = "participant.read"
	OpRequests             Operation = "request.read"
	OpReservations         Operation = "reservation.read"
	OpCreateReservation    Operation = "reservation.create"
	OpAcceptReservation    Operation = "reservation.accept"
	OpDeclineReservation   Operation = "reservation.decline"
	OpModifyReservation    Operation = "reservation.modify"
	OpCancelReservation    Operation = "reservation.cancel"
	OpAvailability         Operation = "availability.read"
	OpBlock                Operation = "availability.block"
	OpRelease              Operation = "availability.release"
	OpRates                Operation = "rate.read"
	OpUpdateRates          Operation = "rate.update"
	OpFees                 Operation = "fee.read"
	OpUpdateFees           Operation = "fee.update"
	OpMinimumStay          Operation = "minimum_stay.read"
	OpUpdateMinimumStay    Operation = "minimum_stay.update"
	OpRestrictions         Operation = "restriction.read"
	OpUpdateRestrictions   Operation = "restriction.update"
	OpInquiries            Operation = "inquiry.read"
	OpConversations        Operation = "conversation.read"
	OpMessages             Operation = "message.read"
	OpAttachment           Operation = "attachment.read"
	OpSendMessage          Operation = "message.send"
	OpSendAttachment       Operation = "attachment.send"
	OpSendAutomatedMessage Operation = "message.automate"
	OpClaims               Operation = "claim.read"
	OpSubmitClaim          Operation = "claim.submit"
	OpRespondToClaim       Operation = "claim.respond"
	OpEscalateClaim        Operation = "claim.escalate"
	OpClaimStatus          Operation = "claim.status"
	OpFinancialLines       Operation = "financial_line.read"
	OpPayouts              Operation = "payout.read"
	OpSettlements          Operation = "settlement.read"
	OpReviews              Operation = "review.read"
	OpRespondToReview      Operation = "review.respond"
	OpNotifications        Operation = "event.receive"
	OpChanges              Operation = "event.changes"
	OpAcknowledge          Operation = "event.acknowledge"
)

// BookingOperations lists the default grants and their direction. A read
// never implies a corresponding write, even within the same interface.
func BookingOperations() map[Operation]string {
	return map[Operation]string{
		OpConnect: "write", OpDisconnect: "write", OpHealth: "read",
		OpCapabilities: "read", OpSync: "read", OpOperationStatus: "read",
		OpListings: "read", OpMappings: "read", OpGuests: "read", OpParticipants: "read",
		OpRequests: "read", OpReservations: "read", OpCreateReservation: "write",
		OpAcceptReservation: "write", OpDeclineReservation: "write",
		OpModifyReservation: "write", OpCancelReservation: "write",
		OpAvailability: "read", OpBlock: "write", OpRelease: "write",
		OpRates: "read", OpUpdateRates: "write", OpFees: "read", OpUpdateFees: "write",
		OpMinimumStay: "read", OpUpdateMinimumStay: "write",
		OpRestrictions: "read", OpUpdateRestrictions: "write",
		OpInquiries: "read", OpConversations: "read", OpMessages: "read", OpAttachment: "read",
		OpSendMessage: "write", OpSendAttachment: "write", OpSendAutomatedMessage: "write",
		OpClaims: "read", OpSubmitClaim: "write", OpRespondToClaim: "write",
		OpEscalateClaim: "write", OpClaimStatus: "read",
		OpFinancialLines: "read", OpPayouts: "read", OpSettlements: "read",
		OpReviews: "read", OpRespondToReview: "write",
		OpNotifications: "read", OpChanges: "read", OpAcknowledge: "write",
	}
}

var operationDirections = BookingOperations()

type Capability struct {
	Operation     Operation `json:"operation"`
	Available     bool      `json:"available"`
	RequiredGrant string    `json:"requiredGrant"`
	Limitation    string    `json:"limitation,omitempty"`
}

// ConnectionAccess is a trusted snapshot for one method on one account.
// Capabilities describe supported operations, Grants describe actual access.
// Never accept this snapshot from an untrusted caller.
type ConnectionAccess struct {
	Account      BookingAccount   `json:"account,omitzero"`
	Method       ConnectionMethod `json:"method"`
	Connector    string           `json:"connector"`
	Health       string           `json:"health"`
	Revoked      bool             `json:"revoked"`
	Grants       []string         `json:"grants"`
	Capabilities []Capability     `json:"capabilities"`
}

type CapabilityError struct {
	Method                ConnectionMethod
	Operation             Operation
	RequiredGrant, Reason string
}

func (e *CapabilityError) Error() string {
	return fmt.Sprintf("%s via %s requires %s: %s", e.Operation, e.Method, e.RequiredGrant, e.Reason)
}

// Require checks an individual adapter operation. The caller still checks
// profile, property membership and workflow authorization separately.
func (a ConnectionAccess) Require(op Operation) error {
	c := a.Inspect(op)
	if c.Available {
		return nil
	}
	return &CapabilityError{Method: a.Method, Operation: op, RequiredGrant: c.RequiredGrant, Reason: c.Limitation}
}

// Inspect returns the effective permission including method support, health,
// revocation and grants. Recheck Require on a fresh snapshot before dispatch.
func (a ConnectionAccess) Inspect(op Operation) Capability {
	c := Capability{Operation: op, RequiredGrant: string(op)}
	var match *Capability
	for i := range a.Capabilities {
		if a.Capabilities[i].Operation != op {
			continue
		}
		if match != nil {
			c.Limitation = "resolve duplicate capability declarations"
			return c
		}
		match = &a.Capabilities[i]
		if match.RequiredGrant != "" {
			c.RequiredGrant = match.RequiredGrant
		}
	}
	switch a.Method {
	case OfficialAPI, DelegatedAPI, Browser, Calendar, Email, ChannelManager, Simulation, Native:
	default:
		c.Limitation = "select a supported connection method"
		return c
	}
	switch {
	case operationDirections[op] == "" || match == nil:
		c.Limitation = "select a connector that supports this operation"
	case a.Revoked || a.Health != "healthy":
		c.Limitation = "restore the connection and reauthorize access"
	case !match.Available:
		c.Limitation = match.Limitation
		if c.Limitation == "" {
			c.Limitation = "enable this operation with the provider"
		}
	case !slices.Contains(a.Grants, c.RequiredGrant):
		c.Limitation = "obtain the missing grant"
	default:
		c.Available = true
	}
	return c
}

// RequirePricing checks every field before a partial update reaches a
// provider. Reading and writing the same field require distinct grants.
func (a ConnectionAccess) RequirePricing(p Pricing) error {
	var fields []Operation
	if p.Rate != nil {
		fields = append(fields, OpUpdateRates)
	}
	if p.Fees != nil {
		fields = append(fields, OpUpdateFees)
	}
	if p.MinimumStay != nil {
		fields = append(fields, OpUpdateMinimumStay)
	}
	if p.ClosedToArrival != nil || p.ClosedToDeparture != nil {
		fields = append(fields, OpUpdateRestrictions)
	}
	if len(fields) == 0 {
		return fmt.Errorf("no pricing changes supplied")
	}
	for _, op := range fields {
		if err := a.Require(op); err != nil {
			return err
		}
	}
	return nil
}

// RequirePricingRead rejects empty selections and unrelated grants even
// when the connection can update prices.
func (a ConnectionAccess) RequirePricingRead(fields ...Operation) error {
	if len(fields) == 0 {
		return fmt.Errorf("select at least one pricing field")
	}
	for _, op := range fields {
		switch op {
		case OpRates, OpFees, OpMinimumStay, OpRestrictions:
			if err := a.Require(op); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s is not a pricing read", op)
		}
	}
	return nil
}
