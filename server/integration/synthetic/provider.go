// Package synthetic supplies an isolated, in-memory booking adapter for
// development and certification. It has no credentials, transport or ledger.
package synthetic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

const (
	baseRate = 12000
	Casa     = "Casa Maré"
	Villa    = "Villa Jacaranda"
)

var (
	ErrConflict = errors.New("synthetic booking revision or operation conflict")
	ErrScope    = errors.New("outside the synthetic account")
)

// Provider represents one channel, account and property. Separate instances
// never share mutable state, even when a test reuses the same fixture IDs.
type Provider struct {
	mu       sync.Mutex
	property string
	account  b.BookingAccount
	state
}

type receipt struct {
	request string
	result  b.OutgoingOperation
}

type state struct {
	access       b.ConnectionAccess
	now          time.Time
	serial       int
	effects      []b.OutgoingOperation
	receipts     map[string]receipt
	loseNext     bool
	eventDelay   time.Duration
	pending      []delivery
	events       []b.IncomingEvent
	acknowledged map[string]bool

	listing     b.Listing
	mapping     b.PropertyMapping
	guest       b.Guest
	participant b.Participant
	inquiry     b.Inquiry
	requests    []b.ReservationRequest
	stays       []b.Reservation
	blocks      []b.AvailabilityBlock
	price       b.Pricing
	thread      b.Conversation
	messages    []b.GuestMessage
	files       []b.Attachment
	claims      []b.Claim
	reviews     []b.Review
	payouts     []b.Payout
}

func New(channel b.Channel, property string) (*Provider, error) {
	switch channel {
	case b.BookingCom, b.Airbnb, b.Vrbo, b.Expedia, b.Agoda:
	default:
		return nil, ErrScope
	}
	slug, ok := map[string]string{Casa: "casa", Villa: "villa"}[property]
	if !ok {
		return nil, ErrScope
	}
	p := &Provider{property: property, account: b.BookingAccount{Channel: channel, ExternalID: "mock:" + string(channel) + ":" + slug}}
	p.Reset()
	return p, nil
}

func (p *Provider) source(id string) b.BookingSource {
	return b.BookingSource{Account: p.account, Method: b.Simulation, Connector: "simulator", ExternalID: p.account.ExternalID + ":" + id, Revision: "1"}
}

func (p *Provider) next(kind string) b.BookingSource {
	p.serial++
	return p.source(kind + "-" + strconv.Itoa(p.serial))
}

// Reset restores both fixtures and fault controls, including the clock.
func (p *Provider) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state = state{
		now:          time.Date(2027, 5, 1, 12, 0, 0, 0, time.UTC),
		access:       b.ConnectionAccess{Account: p.account, Method: b.Simulation, Connector: "simulator", Health: "healthy"},
		receipts:     map[string]receipt{},
		acknowledged: map[string]bool{},
	}
	// These are test grants only. They make no assertion about live access.
	for _, op := range slices.Sorted(maps.Keys(b.BookingOperations())) {
		p.access.Grants = append(p.access.Grants, string(op))
		p.access.Capabilities = append(p.access.Capabilities, b.Capability{Operation: op, Available: true, RequiredGrant: string(op)})
	}
	unit := b.RentableUnit{Source: p.source("unit"), Name: "Suite", Amenities: []string{"Kitchen"}}
	p.listing = b.Listing{Source: p.source("listing"), Name: p.property, Amenities: []string{"Pool"}, Units: []b.RentableUnit{unit}}
	listingID, unitID := p.listing.Source.ExternalID, unit.Source.ExternalID
	propertyID := "10000000-0000-4000-8000-000000000001"
	if p.property == Villa {
		propertyID = "10000000-0000-4000-8000-000000000002"
	}
	p.mapping = b.PropertyMapping{Account: p.account,
		ListingID: listingID, ExternalUnitID: unitID, PropertyID: propertyID,
		UnitID: "mock:" + propertyID + ":suite", State: "confirmed",
	}
	p.guest = b.Guest{Source: p.source("guest"), Name: "Guest at " + p.property}
	p.participant = b.Participant{Source: p.source("participant"), GuestID: p.guest.Source.ExternalID, Name: p.guest.Name, Role: "guest"}
	dates := b.StayDates{CheckIn: "2027-05-03", CheckOut: "2027-05-06"}
	p.inquiry = b.Inquiry{
		Source:    p.source("inquiry"),
		ListingID: listingID, GuestID: p.participant.GuestID,
		ConversationID: p.source("thread").ExternalID, Dates: dates,
	}
	p.thread = b.Conversation{
		Source: p.source("thread"), InquiryID: p.inquiry.Source.ExternalID,
		ListingID:    listingID,
		Participants: []b.Participant{p.participant}, ReplyUntil: p.now.AddDate(0, 1, 0),
	}
	p.messages = []b.GuestMessage{{
		Source: p.source("question"), ConversationID: p.inquiry.ConversationID,
		ParticipantID: p.participant.Source.ExternalID, Text: "Is there a kitchen?", SentAt: p.now,
	}}
	p.requests = []b.ReservationRequest{{
		Source: p.source("request"), InquiryID: p.thread.InquiryID, GuestID: p.participant.GuestID,
		ListingID:      listingID,
		ExternalUnitID: unitID, State: "pending", Dates: dates, ExpiresAt: p.now.AddDate(0, 0, 1),
	}}
	p.price = b.Pricing{
		Source:    p.source("price"),
		ListingID: listingID, ExternalUnitID: unitID, RatePlanID: "standard", Dates: dates,
		Rate: &b.BookingAmount{Amount: baseRate, Currency: "USD"},
	}
	// Two independent references on overlapping dates must survive import.
	for i, d := range []b.StayDates{{CheckIn: "2027-06-02", CheckOut: "2027-06-05"}, {CheckIn: "2027-06-04", CheckOut: "2027-06-07"}} {
		stay := b.Reservation{Source: p.source(fmt.Sprintf("overlap-%d", i+1)), GuestID: p.participant.GuestID, ListingID: listingID, ExternalUnitID: unitID, State: "confirmed", Dates: d}
		if err := p.quote(&stay); err != nil {
			panic(err)
		}
		p.stays = append(p.stays, stay)
		p.emit("reservation.confirmed", stay.Source)
	}
}

func (p *Provider) SetOffline(offline bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.access.Health = "healthy"
	if offline {
		p.access.Health = "offline"
	}
}

func (p *Provider) SetSupported(op b.Operation, supported bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.access.Capabilities {
		c := &p.access.Capabilities[i]
		if c.Operation == op {
			c.Available = supported
			c.Limitation = ""
			if !supported {
				c.Limitation = "select a synthetic method supporting this operation"
			}
		}
	}
}

func (p *Provider) ExpireGrant(op b.Operation) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.access.Grants = slices.DeleteFunc(p.access.Grants, func(g string) bool { return g == string(op) })
}

// LoseNextResponse commits the next new write and drops its response.
func (p *Provider) LoseNextResponse() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loseNext = true
}

func (p *Provider) Effects() []b.OutgoingOperation {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.effects)
}

func (p *Provider) snapshot() b.ConnectionAccess {
	a := p.access
	a.Grants = slices.Clone(a.Grants)
	a.Capabilities = slices.Clone(a.Capabilities)
	return a
}

func (p *Provider) Connect(ctx context.Context, account b.BookingAccount) (b.ConnectionAccess, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if account != p.account {
		return b.ConnectionAccess{}, ErrScope
	}
	if err := ctx.Err(); err != nil {
		return b.ConnectionAccess{}, err
	}
	if p.access.Health == "offline" {
		return b.ConnectionAccess{}, b.ErrOffline
	}
	p.access.Revoked = false
	return p.snapshot(), nil
}

func (p *Provider) Disconnect(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	p.access.Revoked = true
	return nil
}

func (p *Provider) Health(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.access.Revoked {
		return "revoked", ctx.Err()
	}
	return p.access.Health, ctx.Err()
}

func (p *Provider) Capabilities(ctx context.Context) (b.ConnectionAccess, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snapshot(), ctx.Err()
}

func (p *Provider) check(ctx context.Context, op b.Operation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.access.Health == "offline" {
		return b.ErrOffline
	}
	return p.access.Require(op)
}

func (p *Provider) OperationStatus(ctx context.Context, id string) (b.OutgoingOperation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.check(ctx, b.OpOperationStatus); err != nil {
		return b.OutgoingOperation{}, err
	}
	if saved, ok := p.receipts[id]; ok {
		return saved.result, nil
	}
	return b.OutgoingOperation{}, b.ErrUnknown
}

// Round-trip normalized values at the synthetic boundary. A caller cannot
// mutate stored evidence or previously recorded requests through a slice.
func clone[T any](value T) (T, error) {
	var dst T
	data, err := json.Marshal(value)
	if err != nil {
		return dst, err
	}
	err = json.Unmarshal(data, &dst)
	return dst, err
}

func bump(src *b.BookingSource) {
	n, _ := strconv.Atoi(src.Revision)
	src.Revision = strconv.Itoa(n + 1)
}

// write serializes authorization, idempotency, the state change and delivery
// of its event. A replay with a different operation or payload conflicts.
func write[T any](ctx context.Context, p *Provider, op b.Operation, w b.BookingWrite[T], kind string, apply func(b.BookingSource, T) (b.BookingSource, error)) (b.OutgoingOperation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var zero b.OutgoingOperation
	if err := p.check(ctx, op); err != nil {
		return zero, err
	}
	if w.Target.Account != p.account || w.Target.ExternalID == "" || w.OperationID == "" {
		return zero, ErrScope
	}
	data, err := json.Marshal(w)
	if err != nil {
		return zero, err
	}
	key := string(op) + ":" + string(data)
	if saved, ok := p.receipts[w.OperationID]; ok {
		if saved.request != key {
			return zero, ErrConflict
		}
		return saved.result, nil
	}
	var request b.BookingWrite[T]
	if err := json.Unmarshal(data, &request); err != nil {
		return zero, err
	}
	result, err := apply(request.Target, request.Value)
	if err != nil {
		return zero, err
	}
	effect := b.OutgoingOperation{ID: w.OperationID, ConnectionID: p.account.ExternalID, Operation: op, Target: w.Target, State: "confirmed", Result: result}
	p.receipts[w.OperationID] = receipt{request: key, result: effect}
	p.effects = append(p.effects, effect)
	if kind != "" {
		p.emit(kind, result)
	}
	if p.loseNext {
		p.loseNext = false
		effect.State = "uncertain"
		effect.Result = b.BookingSource{}
		return effect, b.ErrOffline
	}
	return effect, nil
}
