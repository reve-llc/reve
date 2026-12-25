package synthetic

import (
	"context"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

func (p *Provider) Attachment(ctx context.Context, target b.BookingSource) (b.Attachment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.check(ctx, b.OpAttachment); err != nil {
		return b.Attachment{}, err
	}
	for _, file := range p.files {
		if file.Source == target {
			return clone(file)
		}
	}
	return b.Attachment{}, b.ErrUnknown
}

func (p *Provider) send(target b.BookingSource, msg b.GuestMessage) (b.BookingSource, error) {
	if target.ExternalID != p.thread.Source.ExternalID || msg.ConversationID != "" && msg.ConversationID != target.ExternalID {
		return b.BookingSource{}, ErrScope
	}
	if !p.now.Before(p.thread.ReplyUntil) {
		return b.BookingSource{}, ErrConflict
	}
	if err := p.access.Require(b.OpSendMessage); err != nil {
		return b.BookingSource{}, err
	}
	if len(msg.Attachments) > 0 {
		if err := p.access.Require(b.OpSendAttachment); err != nil {
			return b.BookingSource{}, err
		}
		for i := range msg.Attachments {
			file := &msg.Attachments[i]
			file.Source = p.next("file")
			p.files = append(p.files, *file)
			file.Content = nil // Message readers need a separate grant to fetch bytes.
		}
	}
	msg.Source = p.next("message")
	msg.ConversationID = target.ExternalID
	msg.ParticipantID = p.account.ExternalID
	msg.SentAt = p.now
	p.messages = append(p.messages, msg)
	return msg.Source, nil
}

func (p *Provider) SendMessage(ctx context.Context, w b.BookingWrite[b.GuestMessage]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpSendMessage, w, "message.sent", p.send)
}
func (p *Provider) SendAutomatedMessage(ctx context.Context, w b.BookingWrite[b.GuestMessage]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpSendAutomatedMessage, w, "message.automated", p.send)
}
func (p *Provider) SendAttachment(ctx context.Context, w b.BookingWrite[b.Attachment]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpSendAttachment, w, "attachment.sent", func(target b.BookingSource, file b.Attachment) (b.BookingSource, error) {
		if _, err := p.send(target, b.GuestMessage{Attachments: []b.Attachment{file}}); err != nil {
			return b.BookingSource{}, err
		}
		return p.files[len(p.files)-1].Source, nil
	})
}

// checkout publishes a review and a simulated USD payout. Neither represents
// a real transfer or a journal entry.
func (p *Provider) checkout(r b.Reservation) {
	review := b.Review{Source: p.next("review"), ReservationID: r.Source.ExternalID, ListingID: r.ListingID, Text: "Thank you", Rating: 5, Scale: 5, ReplyUntil: p.now.AddDate(0, 0, 14)}
	p.reviews = append(p.reviews, review)
	p.emit("review.received", review.Source)
	start, _ := time.Parse(time.DateOnly, r.Dates.CheckIn)
	end, _ := time.Parse(time.DateOnly, r.Dates.CheckOut)
	gross := int64(end.Sub(start)/(24*time.Hour)) * 12000
	payout := b.Payout{Source: p.next("payout"), State: "simulated", Total: b.BookingAmount{Amount: gross - gross/10, Currency: "USD"}}
	payout.Lines = []b.FinancialLine{
		{Source: p.next("charge"), ReservationID: r.Source.ExternalID, Kind: "charge", Value: b.BookingAmount{Amount: gross, Currency: "USD"}},
		{Source: p.next("commission"), ReservationID: r.Source.ExternalID, Kind: "commission", Value: b.BookingAmount{Amount: -gross / 10, Currency: "USD"}},
	}
	payout.Settlements = []b.Settlement{{Source: p.next("settlement"), ReservationID: r.Source.ExternalID, PayoutID: payout.Source.ExternalID, State: "simulated", Value: payout.Total, SettledAt: p.now}}
	p.payouts = append(p.payouts, payout)
	p.emit("payout.received", payout.Source)
}

func (p *Provider) RespondToReview(ctx context.Context, w b.BookingWrite[string]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpRespondToReview, w, "review.responded", func(target b.BookingSource, response string) (b.BookingSource, error) {
		for i := range p.reviews {
			r := &p.reviews[i]
			if target == r.Source && p.now.Before(r.ReplyUntil) {
				r.Response = response
				bump(&r.Source)
				return r.Source, nil
			}
		}
		return b.BookingSource{}, ErrConflict
	})
}

func (p *Provider) SubmitClaim(ctx context.Context, w b.BookingWrite[b.Claim]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpSubmitClaim, w, "claim.submitted", func(target b.BookingSource, v b.Claim) (b.BookingSource, error) {
		for _, r := range p.stays {
			if r.Source == target && (v.ReservationID == "" || v.ReservationID == target.ExternalID) {
				v.Source = p.next("claim")
				v.State = "submitted"
				v.ReservationID = target.ExternalID
				v.Decisions = nil
				v.Settlements = nil
				v.Deadlines = []b.ClaimDeadline{{Action: "respond", DueAt: p.now.AddDate(0, 0, 3)}}
				p.claims = append(p.claims, v)
				return v.Source, nil
			}
		}
		return b.BookingSource{}, b.ErrUnknown
	})
}

func (p *Provider) ClaimStatus(ctx context.Context, target b.BookingSource) (b.Claim, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.check(ctx, b.OpClaimStatus); err != nil {
		return b.Claim{}, err
	}
	if target.Account != p.account {
		return b.Claim{}, ErrScope
	}
	for _, c := range p.claims {
		if c.Source.ExternalID == target.ExternalID {
			return clone(c)
		}
	}
	return b.Claim{}, b.ErrUnknown
}

func (p *Provider) RespondToClaim(ctx context.Context, w b.BookingWrite[b.ClaimDecision]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpRespondToClaim, w, "claim.responded", func(target b.BookingSource, v b.ClaimDecision) (b.BookingSource, error) {
		for i := range p.claims {
			c := &p.claims[i]
			if c.Source == target && p.now.Before(c.Deadlines[0].DueAt) {
				v.Source = p.next("decision")
				v.DecidedAt = p.now
				c.Decisions = append(c.Decisions, v)
				c.State = "responded"
				bump(&c.Source)
				return c.Source, nil
			}
		}
		return b.BookingSource{}, ErrConflict
	})
}

func (p *Provider) EscalateClaim(ctx context.Context, w b.BookingWrite[b.Claim]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpEscalateClaim, w, "claim.escalated", func(target b.BookingSource, _ b.Claim) (b.BookingSource, error) {
		for i := range p.claims {
			c := &p.claims[i]
			if c.Source == target && c.State != "escalated" {
				c.State = "escalated"
				bump(&c.Source)
				return c.Source, nil
			}
		}
		return b.BookingSource{}, ErrConflict
	})
}
