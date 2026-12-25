package synthetic_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/bookingtest"
	"github.com/reve-llc/reve/server/integration/synthetic"
)

func TestCertification(t *testing.T) {
	for _, channel := range []integration.Channel{integration.BookingCom, integration.Airbnb, integration.Vrbo, integration.Expedia, integration.Agoda} {
		for _, property := range []string{synthetic.Casa, synthetic.Villa} {
			t.Run(string(channel)+"/"+property, func(t *testing.T) {
				t.Parallel()
				p, err := synthetic.New(channel, property)
				if err != nil {
					t.Fatal(err)
				}
				bookingtest.Certify(t, p)
			})
		}
	}
}

func TestAccountAndConnectorIsolation(t *testing.T) {
	ctx := t.Context()
	casa, err := synthetic.New(integration.Airbnb, synthetic.Casa)
	if err != nil {
		t.Fatal(err)
	}
	villa, err := synthetic.New(integration.Airbnb, synthetic.Villa)
	if err != nil {
		t.Fatal(err)
	}
	threads, err := casa.Conversations(ctx, integration.BookingQuery{})
	if err != nil {
		t.Fatal(err)
	}
	target := threads.Records[0].Source
	target.Method = integration.Email
	target.Connector = "mock:inbox"
	w := integration.BookingWrite[integration.GuestMessage]{OperationID: "reply", Target: target, Value: integration.GuestMessage{Text: "Welcome"}}
	if _, err := integration.SendReply(ctx, villa, w, false); err == nil {
		t.Fatal("reply crossed accounts")
	}
	for _, account := range []integration.BookingAccount{{}, {Channel: integration.Vrbo, ExternalID: target.Account.ExternalID}, {Channel: integration.Airbnb}} {
		w.Target.Account = account
		if _, err := integration.SendReply(ctx, casa, w, false); err == nil {
			t.Fatal("invalid account", account)
		}
	}
	w.Target = target
	casa.ExpireGrant(integration.OpSendAutomatedMessage)
	if _, err := integration.SendReply(ctx, casa, w, true); err == nil {
		t.Fatal("automation ran without grant")
	}
	if len(casa.Effects()) != 0 || len(villa.Effects()) != 0 {
		t.Fatal("rejected reply sent")
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if _, err := integration.SendReply(ctx, casa, w, false); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	w.Value.Text = "Different"
	if _, err := integration.SendReply(ctx, casa, w, false); !errors.Is(err, synthetic.ErrConflict) {
		t.Fatal("changed payload accepted", err)
	}
	if len(casa.Effects()) != 1 || len(villa.Effects()) != 0 {
		t.Fatal("expected a single delivery via another connector on the same account")
	}
}

func TestSnapshotsAndMethodLimits(t *testing.T) {
	ctx := t.Context()
	p, err := synthetic.New(integration.Agoda, synthetic.Casa)
	if err != nil {
		t.Fatal(err)
	}
	q := integration.BookingQuery{}
	price, err := p.Pricing(ctx, q, integration.OpRates)
	if err != nil {
		t.Fatal(err)
	}
	patch := price.Records[0]
	patch.Rate.Amount = 1
	patch.Fees = []integration.FinancialLine{}
	p.SetSupported(integration.OpUpdateFees, false)
	var denied *integration.CapabilityError
	if _, err := p.UpdatePricing(ctx, integration.BookingWrite[integration.Pricing]{OperationID: "patch", Target: patch.Source, Value: patch}); !errors.As(err, &denied) || denied.Operation != integration.OpUpdateFees {
		t.Fatal("fees allowed", err)
	}
	price, err = p.Pricing(ctx, q, integration.OpRates)
	if err != nil || price.Records[0].Rate.Amount != 12000 || len(p.Effects()) != 0 {
		t.Fatal("denied patch changed rate", err)
	}
	calls, err := p.Conversations(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	p.LoseNextResponse()
	out, err := p.SendMessage(ctx, integration.BookingWrite[integration.GuestMessage]{OperationID: "manual-check", Target: calls.Records[0].Source, Value: integration.GuestMessage{Text: "Follow up"}})
	if !errors.Is(err, integration.ErrOffline) || out.State != "uncertain" {
		t.Fatal(err, out)
	}
	p.SetSupported(integration.OpOperationStatus, false)
	if _, err := p.OperationStatus(ctx, out.ID); !errors.As(err, &denied) || len(p.Effects()) != 1 {
		t.Fatal("unverified send should remain unresolved", err)
	}
}

func TestSettlementUsesConfirmedRate(t *testing.T) {
	ctx := t.Context()
	p, err := synthetic.New(integration.Expedia, synthetic.Casa)
	if err != nil {
		t.Fatal(err)
	}
	q := integration.BookingQuery{}
	setRate := func(id string, amount int64) {
		t.Helper()
		page, err := p.Pricing(ctx, q, integration.OpRates)
		if err != nil {
			t.Fatal(err)
		}
		price := page.Records[0]
		price.Rate.Amount = amount
		if _, err := p.UpdatePricing(ctx, integration.BookingWrite[integration.Pricing]{OperationID: id, Target: price.Source, Value: price}); err != nil {
			t.Fatal(err)
		}
	}
	setRate("before", 15000)
	reqs, err := p.Requests(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AcceptReservation(ctx, integration.BookingWrite[integration.ReservationRequest]{OperationID: "accept", Target: reqs.Records[0].Source}); err != nil {
		t.Fatal(err)
	}
	setRate("after", 18000)
	p.Advance(5 * 24 * time.Hour)
	payouts, err := p.Payouts(ctx, q)
	if err != nil || len(payouts.Records) != 1 || payouts.Records[0].Total.Amount != 40500 {
		t.Fatalf("three nights at USD 150 less 10%% commission: %+v, %v", payouts, err)
	}
}
