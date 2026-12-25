package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
)

type syncFixture struct {
	t               *testing.T
	db              *pgxpool.Pool
	admin, password string
	do              workspaceTestRequest
}

func newSyncFixture(t *testing.T) *syncFixture {
	f := &syncFixture{t: t, db: workspaceTestDatabase(t), password: token()}
	f.check(migrate(t.Context(), f.db))
	f.check(seed(t.Context(), f.db, f.password))
	f.check(f.db.QueryRow(t.Context(), `SELECT id FROM users WHERE email='manager@example.test'`).Scan(&f.admin))
	f.do = workspaceTestRequester(t, (&app{db: f.db}).handler())
	return f
}

func (f *syncFixture) check(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *syncFixture) expect(query string, want int, args ...any) {
	f.t.Helper()
	var got int
	f.check(f.db.QueryRow(f.t.Context(), query, args...).Scan(&got))
	if got != want {
		f.t.Fatalf("%s: got %d, want %d", query, got, want)
	}
}

func (f *syncFixture) connect(property, name string) string {
	ctx := f.t.Context()
	var id string
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		c := bookingChange{Action: "connect", Method: integration.OfficialAPI, Account: integration.BookingAccount{Channel: integration.Airbnb, ExternalID: name}}
		properties := []string{property}
		if err := c.apply(ctx, tx, f.admin, properties); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM booking_connections WHERE external_id=$1`, name).Scan(&id); err != nil {
			return err
		}
		c = bookingChange{Action: "authorize", ConnectionID: id, Revision: 1, Method: integration.Calendar}
		if err := c.apply(ctx, tx, f.admin, properties); err != nil {
			return err
		}
		c.Method = integration.Email
		c.Revision++
		if err := c.apply(ctx, tx, f.admin, properties); err != nil {
			return err
		}
		c = bookingChange{Action: "import", ConnectionID: id, Revision: 3, Method: integration.OfficialAPI,
			PropertyID: property, Title: "Synthetic", ListingID: "listing", ExternalUnitID: "room", UnitName: "Suite"}
		if err := c.apply(ctx, tx, f.admin, properties); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM booking_listings WHERE connection_id=$1`, id).Scan(&c.Key); err != nil {
			return err
		}
		c.Action = "confirm"
		c.Revision++
		c.NewUnit = name
		return c.apply(ctx, tx, f.admin, properties)
	}))
	return id
}

func sampleObservation(position int64) bookingObservation {
	return bookingObservation{Position: position, EventID: fmt.Sprint("event-", position), RecordID: "stay", Reference: "ABC",
		Revision: position, ListingID: "listing", ExternalUnitID: "room", Arrival: "2027-05-01", Departure: "2027-05-05", State: "confirmed"}
}

func (f *syncFixture) stage(connection string, method integration.ConnectionMethod, page ...bookingObservation) bookingStream {
	ctx := f.t.Context()
	kind := integration.OpReservations
	if method == integration.Calendar {
		kind = integration.OpAvailability
	}
	var s bookingStream
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		var err error
		s, err = openBookingStream(ctx, tx, f.admin, connection, method, kind)
		if err != nil {
			return err
		}
		return stageBookingPage(ctx, tx, s, page)
	}))
	return s
}

func TestBookingSyncIdentityAndRevisions(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	for i, order := range [][]integration.ConnectionMethod{
		{integration.Calendar, integration.Email, integration.OfficialAPI},
		{integration.OfficialAPI, integration.Email, integration.Calendar},
		{integration.Email, integration.Calendar, integration.OfficialAPI},
	} {
		id := f.connect(casaID, fmt.Sprint("Casa Maré ", i))
		for _, method := range order {
			e := sampleObservation(1)
			e.RecordID = string(method) + "-record"
			if method == integration.Calendar {
				e.State = "blocked"
				e.Revision = 90
			}
			f.stage(id, method, e)
			f.check(runBookingSync(ctx, f.db, now))
		}
		f.expect(`SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='confirmed'`, 1, id)
		f.expect(`SELECT count(*) FROM booking_sync_events e JOIN booking_sync_stays b ON b.id=e.stay_id WHERE b.connection_id=$1`, 3, id)
		other := sampleObservation(2)
		other.RecordID, other.Reference = "other", "XYZ"
		f.stage(id, integration.OfficialAPI, other)
		f.check(runBookingSync(ctx, f.db, now))
		f.expect(`SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1`, 2, id)
		f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
			streams, err := bookingSyncStatus(ctx, tx, f.admin, id)
			if err == nil && (len(streams) != 3 || streams[0].Conflicts != 2 || streams[0].Pending != 0 || streams[0].Lag != 0 || streams[0].LastSuccess == nil) {
				t.Errorf("missing visible overlap or sync status: %+v", streams)
			}
			return err
		}))
		cancel := sampleObservation(3)
		cancel.State = "cancelled"
		cancel.RecordID = "api-record"
		stale := sampleObservation(4)
		stale.RecordID, stale.Revision = cancel.RecordID, 2
		ambiguous := sampleObservation(5)
		ambiguous.RecordID, ambiguous.Reference = cancel.RecordID, "XYZ"
		s := f.stage(id, integration.OfficialAPI, cancel, stale, ambiguous)
		f.check(runBookingSync(ctx, f.db, now))
		f.stage(id, integration.OfficialAPI, cancel, stale, ambiguous)
		f.check(runBookingSync(ctx, f.db, now))
		f.expect(`SELECT checkpoint FROM booking_streams WHERE id=$1`, 5, s.ID)
		f.expect(`SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1 AND state='cancelled' AND revision=3`, 1, id)
		f.expect(`SELECT count(*) FROM booking_sync_events WHERE stream_id=$1 AND result='review'`, 1, s.ID)
		f.expect(`SELECT count(*) FROM booking_sync_events WHERE stream_id=$1 AND result='stale'`, 1, s.ID)
	}
}

func TestBookingSyncAuthenticationAndGaps(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	id := f.connect(casaID, "casa")
	path := "/api/v1/booking/accounts/" + id + "/sync"
	login := workspaceTestSignIn(t, f.do, f.password)
	manager := login("manager@example.test")
	h := map[string]string{"X-Reve-Profile": f.admin}
	f.do("GET", path, nil, "", nil, 401)
	f.do("GET", path, nil, manager, nil, 409)
	f.do("GET", path, nil, login("ines@example.test"), nil, 404)
	type hook struct{ WebhookID, Bearer string }
	rotate := func() hook {
		var response hook
		body := map[string]any{"action": "rotate", "kind": "reservation.read", "method": "api"}
		decodeSchedulingResponse(t, f.do("POST", path, body, manager, h, 200), &response)
		return response
	}
	old, access := rotate(), rotate()
	webhook := "/api/v1/booking/webhooks/" + access.WebhookID
	body := map[string]any{"events": []bookingObservation{sampleObservation(2)}}
	f.do("POST", webhook, body, "", nil, 401)
	f.do("POST", webhook, body, old.Bearer, nil, 401)
	f.do("POST", webhook, body, manager, nil, 401)
	f.do("POST", webhook, body, access.Bearer, nil, 202)
	f.do("POST", webhook, body, access.Bearer, nil, 202)
	bad := sampleObservation(2)
	bad.State = "cancelled"
	f.do("POST", webhook, map[string]any{"events": []bookingObservation{sampleObservation(1), bad}}, access.Bearer, nil, 409)
	f.expect(`SELECT count(*) FROM booking_sync_events`, 1)
	now := time.Now().UTC()
	f.check(runBookingSync(ctx, f.db, now))
	f.check(runBookingSync(ctx, f.db, now))
	f.expect(`SELECT attempts FROM booking_streams WHERE id=$1 AND problem='gap' AND checkpoint=0`, 1, access.WebhookID)
	for i := 1; i <= bookingRetryLimit; i++ {
		f.check(runBookingSync(ctx, f.db, now.Add(time.Duration(i)*time.Hour)))
	}
	f.expect(`SELECT attempts FROM booking_streams WHERE id=$1`, bookingRetryLimit, access.WebhookID)
	f.expect(`SELECT count(*) FROM booking_outbox`, 0)
	f.do("POST", path, map[string]any{"action": "publish", "method": "api", "kind": "reservation.read", "events": []bookingObservation{sampleObservation(1)}}, manager, h, 200)
	f.check(runSchedules(ctx, f.db, now.Add(6*time.Hour)))
	f.expect(`SELECT checkpoint FROM booking_streams WHERE id=$1 AND attempts=0`, 2, access.WebhookID)
	f.expect(`SELECT count(*) FROM booking_simulated_receipts`, 2)
	for i, action := range []string{"revoke", "authorize"} {
		f.do("POST", "/api/v1/booking/accounts", bookingChange{Action: action, Method: integration.OfficialAPI, ConnectionID: id, Revision: int64(5 + i)}, manager, h, 200)
		f.do("POST", webhook, body, access.Bearer, nil, 401)
	}
	_, err := f.db.Exec(ctx, `DELETE FROM property_members WHERE user_id=$1 AND property_id=$2`, f.admin, casaID)
	f.check(err)
	f.do("GET", path, nil, manager, h, 404)
}

type interruptedDelivery struct {
	simulatedBookingDelivery
	sends       int
	checks      int
	unavailable bool
}

func (p *interruptedDelivery) Acknowledge(ctx context.Context, w integration.BookingWrite[integration.IncomingEvent]) (integration.OutgoingOperation, error) {
	p.sends++
	_, err := p.simulatedBookingDelivery.Acknowledge(ctx, w)
	if err != nil {
		return integration.OutgoingOperation{}, err
	}
	return integration.OutgoingOperation{}, errors.New("connection interrupted")
}
func (p *interruptedDelivery) OperationStatus(ctx context.Context, id string) (integration.OutgoingOperation, error) {
	p.checks++
	if p.unavailable {
		return integration.OutgoingOperation{}, integration.ErrUnknown
	}
	return p.simulatedBookingDelivery.OperationStatus(ctx, id)
}

func TestBookingSyncDeliveryRecovery(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	id := f.connect(casaID, "casa")
	s := f.stage(id, integration.OfficialAPI, sampleObservation(1))
	// Simulate stopping after committing the page, before any delivery.
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		return pollBookingPage(ctx, tx, s, now, false)
	}))
	f.expect(`SELECT checkpoint FROM booking_streams WHERE id=$1`, 1, s.ID)
	f.expect(`SELECT count(*) FROM booking_simulated_receipts`, 0)
	f.stage(id, integration.OfficialAPI, sampleObservation(1))
	p := &interruptedDelivery{simulatedBookingDelivery: simulatedBookingDelivery{f.db}}
	f.check(drainBookingOutbox(ctx, f.db, s.ID, now, p))
	f.expect(`SELECT count(*) FROM booking_outbox WHERE state='checking'`, 1)
	f.check(drainBookingOutbox(ctx, f.db, s.ID, now.Add(time.Minute), p))
	f.expect(`SELECT count(*) FROM booking_outbox WHERE state='confirmed'`, 1)
	f.expect(`SELECT count(*) FROM booking_simulated_receipts`, 1)
	if p.sends != 1 || p.checks != 1 {
		t.Fatalf("dispatch=%d status=%d", p.sends, p.checks)
	}

	now = now.Add(time.Hour)
	f.stage(id, integration.OfficialAPI, sampleObservation(2))
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		return pollBookingPage(ctx, tx, s, now, false)
	}))
	p.unavailable = true
	f.check(drainBookingOutbox(ctx, f.db, s.ID, now, p))
	f.check(drainBookingOutbox(ctx, f.db, s.ID, now.Add(time.Minute), p))
	f.expect(`SELECT count(*) FROM booking_outbox WHERE state='review'`, 1)
	villa := f.connect(villaID, "villa")
	f.stage(villa, integration.OfficialAPI, sampleObservation(1))
	f.check(runBookingSync(ctx, f.db, now.Add(time.Hour)))
	f.expect(`SELECT count(*) FROM booking_outbox WHERE state='confirmed'`, 2)
	f.expect(`SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1`, 1, villa)
	login := workspaceTestSignIn(t, f.do, f.password)
	manager := login("manager@example.test")
	body := map[string]any{"action": "replay", "method": "api", "kind": "reservation.read"}
	f.do("POST", "/api/v1/booking/accounts/"+id+"/sync", body, manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	p.unavailable = false
	f.check(drainBookingOutbox(ctx, f.db, s.ID, now.Add(2*time.Hour), p))
	f.expect(`SELECT count(*) FROM booking_outbox WHERE state='confirmed'`, 3)
	f.expect(`SELECT count(*) FROM booking_simulated_receipts`, 3)
	f.expect(`SELECT count(*) FROM booking_delivery_history WHERE outcome='dispatch'`, 3)
	if p.sends != 2 || p.checks != 3 {
		t.Fatal(p)
	}
}

func TestBookingBackfillAndLateReference(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	for _, apiFirst := range []bool{true, false} {
		id := f.connect(casaID, fmt.Sprint("Casa Maré ", apiFirst))
		first := sampleObservation(1)
		first.Reference, first.RecordID, first.State = "", "uid", "blocked"
		later := first
		later.Position, later.EventID, later.Revision, later.Reference = 3, "event-3", 3, "ABC"
		s := f.stage(id, integration.Calendar, first, later)
		f.check(runBookingSync(ctx, f.db, now))
		f.expect(`SELECT checkpoint FROM booking_streams WHERE id=$1 AND problem='gap'`, 1, s.ID)
		if apiFirst {
			f.stage(id, integration.OfficialAPI, sampleObservation(1))
			f.check(runBookingSync(ctx, f.db, now))
			f.expect(`SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1`, 2, id)
		}
		missing := first
		missing.Position, missing.EventID, missing.Revision = 2, "event-2", 2
		f.stage(id, integration.Calendar, missing)
		f.check(runBookingSync(ctx, f.db, now))
		f.expect(`SELECT checkpoint FROM booking_streams WHERE id=$1 AND problem=''`, 3, s.ID)
		if !apiFirst {
			f.stage(id, integration.OfficialAPI, sampleObservation(1))
			f.check(runBookingSync(ctx, f.db, now))
		}
		f.expect(`SELECT count(*) FROM booking_sync_stays WHERE connection_id=$1`, 1, id)
		f.expect(`SELECT count(*) FROM booking_sync_events e JOIN booking_sync_stays b ON b.id=e.stay_id WHERE b.connection_id=$1 AND b.state='confirmed'`, 4, id)
	}
}

type wrongDelivery struct {
	simulatedBookingDelivery
	negative integration.OutgoingOperation
}

func (p wrongDelivery) OperationStatus(context.Context, string) (integration.OutgoingOperation, error) {
	return p.negative, nil
}

func TestBookingCrashBeforeDispatch(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	now := time.Now().UTC()
	s := f.stage(f.connect(villaID, "villa"), integration.OfficialAPI, sampleObservation(1), sampleObservation(2), sampleObservation(3))
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		return pollBookingPage(ctx, tx, s, now, false)
	}))
	p := simulatedBookingDelivery{f.db}
	for range 3 {
		claim, err := claimBookingDelivery(ctx, f.db, s.ID, now)
		f.check(err)
		if claim.Check {
			t.Fatal("expected initial dispatch")
		}
	}
	rows, err := f.db.Query(ctx, `SELECT id FROM booking_outbox ORDER BY id`)
	ids, err := collect(rows, err, pgx.RowTo[string])
	f.check(err)
	for i, id := range ids {
		negative, err := p.OperationStatus(ctx, id)
		f.check(err)
		if i == 0 {
			negative.Target.Account.ExternalID = "other"
		}
		if i == 1 {
			negative.Operation = integration.OpSendMessage
		}
		_, err = f.db.Exec(ctx, `UPDATE booking_outbox SET available=$2 WHERE id=$1`, id, now)
		f.check(err)
		f.check(drainBookingOutbox(ctx, f.db, s.ID, now, wrongDelivery{p, negative}))
	}
	f.expect(`SELECT count(*) FROM booking_outbox WHERE state='review'`, 2)
	f.expect(`SELECT count(*) FROM booking_outbox WHERE state='queued'`, 1)
	f.check(runBookingSync(ctx, f.db, now.Add(time.Hour)))
	f.expect(`SELECT count(*) FROM booking_simulated_receipts`, 1)
}

func TestBookingSyncRollbackAndMappingReplay(t *testing.T) {
	f := newSyncFixture(t)
	ctx := t.Context()
	id := f.connect(casaID, "casa")
	now := time.Now().UTC()
	unknown := sampleObservation(2)
	unknown.ListingID, unknown.RecordID, unknown.Reference = "new-listing", "other", "other"
	s := f.stage(id, integration.OfficialAPI, sampleObservation(1), unknown)
	interrupted := errors.New("interrupted before page commit")
	err := pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		if err := pollBookingPage(ctx, tx, s, now, false); err != nil {
			return err
		}
		return interrupted
	})
	if !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	f.expect(`SELECT checkpoint FROM booking_streams WHERE id=$1`, 0, s.ID)
	f.expect(`SELECT count(*) FROM booking_sync_stays`, 0)
	f.expect(`SELECT count(*) FROM booking_outbox`, 0)
	f.check(runBookingSync(ctx, f.db, now))
	f.expect(`SELECT count(*) FROM booking_sync_stays`, 1)
	f.expect(`SELECT count(*) FROM booking_sync_events WHERE result='waiting'`, 1)
	f.check(pgx.BeginFunc(ctx, f.db, func(tx pgx.Tx) error {
		c := bookingChange{Action: "import", ConnectionID: id, Revision: 5, Method: integration.OfficialAPI,
			PropertyID: casaID, Title: "New", ListingID: unknown.ListingID, ExternalUnitID: "room", UnitName: "Suite 2"}
		if err := c.apply(ctx, tx, f.admin, []string{casaID}); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM booking_listings WHERE connection_id=$1 AND listing_id=$2`, id, unknown.ListingID).Scan(&c.Key); err != nil {
			return err
		}
		c.Action, c.NewUnit, c.Revision = "confirm", "Suite 2", 6
		return c.apply(ctx, tx, f.admin, []string{casaID})
	}))
	login := workspaceTestSignIn(t, f.do, f.password)
	manager := login("manager@example.test")
	for range 2 {
		f.do("POST", "/api/v1/booking/accounts/"+id+"/sync", map[string]any{"action": "replay", "method": "api", "kind": "reservation.read"}, manager, map[string]string{"X-Reve-Profile": f.admin}, 200)
	}
	f.expect(`SELECT count(*) FROM booking_sync_stays`, 2)
	f.expect(`SELECT count(*) FROM booking_sync_events WHERE result='waiting'`, 0)
	f.expect(`SELECT count(*) FROM booking_outbox WHERE state='confirmed'`, 2)
	f.expect(`SELECT count(*) FROM booking_simulated_receipts`, 2)
}
