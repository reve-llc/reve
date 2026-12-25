// Package integration defines ports for booking and financial integrations. Providers must
// preserve operation IDs through lost responses and status lookups.
package integration

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

type Account struct {
	ID, Currency string
	Balance      int64
}
type Transaction struct {
	Date         string `json:"date"`
	Reference    string `json:"reference"`
	Currency     string `json:"currency"`
	Counterparty string `json:"counterparty"`
	Kind         string `json:"kind"`
	Amount       int64  `json:"amount"`
	Deduction    int64  `json:"deduction"`
}
type Page struct {
	Records []Transaction
	Cursor  string
	More    bool
}
type BankProvider interface {
	Accounts(context.Context) ([]Account, error)
	Balance(context.Context, string) (Account, error)
	Transactions(ctx context.Context, account, cursor string) (Page, error)
}
type Instruction struct {
	ID, Beneficiary, Currency string
	Amount                    int64
}
type Result struct{ Reference, State string }
type PaymentProvider interface {
	Beneficiaries(context.Context) ([]string, error)
	Initiate(context.Context, Instruction) (Result, error)
	Status(context.Context, string) (Result, error)
	Cancel(context.Context, string) (Result, error)
	Refund(context.Context, Instruction) (Result, error)
}
type Submission struct {
	ID      string
	Payload []byte
}
type AccountingProvider interface {
	Journal(context.Context, Submission) (Result, error)
	Invoice(context.Context, Submission) (Result, error)
	Status(context.Context, string) (Result, error)
}
type StatementImporter interface {
	Statement(string, []byte) ([]Transaction, error)
}

// BookingTransactionProvider retains the legacy transaction simulator during migration.
// New booking adapters implement BookingProvider and their supported domain interfaces.
type BookingTransactionProvider interface {
	Bookings(ctx context.Context, cursor string) (Page, error)
}
type DocumentExtractor interface {
	Extract(context.Context, string, []byte) (string, error)
}
type Message struct{ Timestamp, Author, Text, Attachment string }
type ConversationImporter interface {
	Conversation([]byte) ([]Message, error)
}

var ErrOffline = errors.New("mock provider unavailable")
var ErrUnknown = errors.New("no provider record")

// Simulator has its own namespace and never writes to the property ledger.
type Simulator struct {
	Offline, Duplicate, FailSync, LoseResponse bool
	Outcome                                    string
	mu                                         sync.Mutex
	results                                    map[string]Result
}

func (s *Simulator) Accounts(context.Context) ([]Account, error) {
	if s.Offline {
		return nil, ErrOffline
	}
	return []Account{{"mock:bank", "USD", 194000}}, nil
}
func (s *Simulator) Balance(ctx context.Context, id string) (Account, error) {
	rows, err := s.Accounts(ctx)
	if err != nil {
		return Account{}, err
	}
	if rows[0].ID != id {
		return Account{}, ErrUnknown
	}
	return rows[0], nil
}
func (s *Simulator) Transactions(ctx context.Context, account, cursor string) (Page, error) {
	if _, err := s.Balance(ctx, account); err != nil {
		return Page{}, err
	}
	switch cursor {
	case "":
		tx := Transaction{"2026-12-10", "mock:payout", "USD", "Mock stays", "booking", 200000, 20000}
		rows := []Transaction{tx}
		if s.Duplicate {
			rows = append(rows, tx)
		}
		return Page{rows, "1", true}, nil
	case "1":
		return Page{[]Transaction{{"2026-12-08", "mock:delayed", "USD", "Mock stays", "refund", -6000, 0}}, "2", false}, nil
	default:
		return Page{Cursor: cursor}, nil
	}
}
func (s *Simulator) Bookings(ctx context.Context, cursor string) (Page, error) {
	return s.Transactions(ctx, "mock:bank", cursor)
}
func (s *Simulator) Beneficiaries(context.Context) ([]string, error) {
	return []string{"mock:supplier"}, nil
}
func (s *Simulator) Status(_ context.Context, id string) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Offline {
		return Result{}, ErrOffline
	}
	r, ok := s.results[id]
	if !ok {
		return Result{}, ErrUnknown
	}
	return r, nil
}
func (s *Simulator) store(id, state string) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Offline {
		return Result{}, ErrOffline
	}
	if s.results == nil {
		s.results = make(map[string]Result)
	}
	if r, ok := s.results[id]; ok {
		return r, nil
	}
	r := Result{"mock:" + id, state}
	s.results[id] = r
	if s.LoseResponse {
		return Result{}, ErrOffline
	}
	return r, nil
}
func (s *Simulator) Initiate(_ context.Context, i Instruction) (Result, error) {
	state := s.Outcome
	if state == "" {
		state = "settled"
	}
	switch state {
	case "settled", "pending", "rejected", "reversed":
	default:
		return Result{}, fmt.Errorf("unknown payment status %q", state)
	}
	return s.store(i.ID, state)
}
func (s *Simulator) Cancel(_ context.Context, id string) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.results[id]
	if !ok {
		return Result{}, ErrUnknown
	}
	if r.State == "pending" {
		r.State = "cancelled"
		s.results[id] = r
	}
	return r, nil
}
func (s *Simulator) Refund(_ context.Context, i Instruction) (Result, error) {
	return s.store(i.ID, "reversed")
}
func (s *Simulator) Journal(_ context.Context, i Submission) (Result, error) {
	if s.FailSync {
		return Result{}, ErrOffline
	}
	return s.store(i.ID, "accepted")
}
func (s *Simulator) Invoice(ctx context.Context, i Submission) (Result, error) {
	return s.Journal(ctx, i)
}

// Submit resolves uncertain responses before retrying an instruction.
func Submit(ctx context.Context, p PaymentProvider, i Instruction) (Result, error) {
	result, err := p.Status(ctx, i.ID)
	if errors.Is(err, ErrUnknown) {
		return p.Initiate(ctx, i)
	}
	return result, err
}
