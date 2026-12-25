package synthetic

import (
	"context"
	"slices"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

type delivery struct {
	due   time.Time
	event b.IncomingEvent
}

func (p *Provider) emit(kind string, record b.BookingSource) {
	event := b.IncomingEvent{Source: p.next("event"), Kind: kind, Record: record, OccurredAt: p.now}
	p.schedule(event, p.eventDelay)
	p.eventDelay = 0
}

// DelayNextEvent delays delivery only. The provider state changes immediately.
func (p *Provider) DelayNextEvent(delay time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.eventDelay = delay
}

// Inject schedules a duplicate or a reordered notification. It deliberately
// does not change the authoritative record returned by a subsequent read.
func (p *Provider) Inject(event b.IncomingEvent, delay time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if event.Source.Account != p.account || event.Record.Account != p.account || event.Source.ExternalID == "" || event.Record.ExternalID == "" {
		return ErrScope
	}
	p.schedule(event, delay)
	return nil
}

func (p *Provider) schedule(event b.IncomingEvent, delay time.Duration) {
	if delay <= 0 {
		p.events = append(p.events, event)
		return
	}
	p.pending = append(p.pending, delivery{p.now.Add(delay), event})
	slices.SortStableFunc(p.pending, func(a, b delivery) int { return a.due.Compare(b.due) })
}

// Advance delivers due events in order, expires pending requests and moves
// confirmed bookings through check-in and checkout on a UTC fixture clock.
func (p *Provider) Advance(elapsed time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if elapsed < 0 {
		return
	}
	p.now = p.now.Add(elapsed)
	for len(p.pending) > 0 && !p.pending[0].due.After(p.now) {
		p.events = append(p.events, p.pending[0].event)
		p.pending = p.pending[1:]
	}
	for i := range p.requests {
		r := &p.requests[i]
		if r.State == "pending" && !p.now.Before(r.ExpiresAt) {
			r.State = "expired"
			bump(&r.Source)
			p.emit("request.expired", r.Source)
		}
	}
	today := p.now.Format(time.DateOnly)
	for i := range p.stays {
		r := &p.stays[i]
		if r.State == "confirmed" && today >= r.Dates.CheckIn {
			r.State = "active"
			bump(&r.Source)
			p.emit("reservation.active", r.Source)
		}
		if r.State == "active" && today >= r.Dates.CheckOut {
			r.State = "completed"
			bump(&r.Source)
			p.emit("reservation.completed", r.Source)
			p.checkout(*r)
		}
	}
}

func (p *Provider) Sync(ctx context.Context, cp b.SyncCheckpoint) (b.BookingPage[b.IncomingEvent], error) {
	return p.feed(ctx, cp, b.OpSync)
}

func (p *Provider) Changes(ctx context.Context, cp b.SyncCheckpoint) (b.BookingPage[b.IncomingEvent], error) {
	return p.feed(ctx, cp, b.OpChanges)
}

func (p *Provider) feed(ctx context.Context, cp b.SyncCheckpoint, op b.Operation) (b.BookingPage[b.IncomingEvent], error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.check(ctx, op); err != nil {
		return b.BookingPage[b.IncomingEvent]{}, err
	}
	if cp.ConnectionID != "" && cp.ConnectionID != p.account.ExternalID || cp.Method != "" && cp.Method != p.access.Method || cp.Connector != "" && cp.Connector != p.access.Connector {
		return b.BookingPage[b.IncomingEvent]{}, ErrScope
	}
	return page(p.events, cp.Cursor)
}

// Notifications returns a finite snapshot of all unacknowledged deliveries.
// Sync and Changes retain acknowledged events for recovery.
func (p *Provider) Notifications(ctx context.Context) (<-chan b.IncomingEvent, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.check(ctx, b.OpNotifications); err != nil {
		return nil, err
	}
	ch := make(chan b.IncomingEvent, len(p.events))
	for _, event := range p.events {
		if !p.acknowledged[event.Source.ExternalID] {
			ch <- event
		}
	}
	close(ch)
	return ch, nil
}

func (p *Provider) Acknowledge(ctx context.Context, w b.BookingWrite[b.IncomingEvent]) (b.OutgoingOperation, error) {
	return write(ctx, p, b.OpAcknowledge, w, "", func(target b.BookingSource, event b.IncomingEvent) (b.BookingSource, error) {
		if event.Source.ExternalID != "" && event.Source.ExternalID != target.ExternalID {
			return b.BookingSource{}, ErrScope
		}
		for _, known := range p.events {
			if known.Source.ExternalID == target.ExternalID {
				p.acknowledged[target.ExternalID] = true
				return known.Source, nil
			}
		}
		return b.BookingSource{}, b.ErrUnknown
	})
}
