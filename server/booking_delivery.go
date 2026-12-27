package main

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
)

// Narrow subset of BookingProvider and EventProvider used for durable
// acknowledgments. Only an authoritative not_applied permits another send.
type bookingDelivery interface {
	Acknowledge(context.Context, integration.BookingWrite[integration.IncomingEvent]) (integration.OutgoingOperation, error)
	OperationStatus(context.Context, string) (integration.OutgoingOperation, error)
}

type bookingAttempt struct {
	Bridge     bookingComDelivery
	Write      integration.BookingWrite[integration.IncomingEvent]
	Generation int64
	Attempts   int
	Check      bool
}

// Persist intent before crossing the provider boundary. An expired lease
// always resumes with a status lookup, even after process death.
func claimBookingDelivery(ctx context.Context, db *pgxpool.Pool, streamID string, now time.Time) (bookingAttempt, error) {
	var a bookingAttempt
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		s, err := lockBookingStream(ctx, tx, streamID, "")
		if err != nil {
			return err
		}
		var e bookingObservation
		var received time.Time
		// Select only acknowledgments that the current bridge can process.
		// An older destination or withdrawn room grant must not strand
		// later, independent reservations on this account.
		var destination []byte
		var plans map[string][]string
		if s.Connector == "production" {
			if !s.bookingComAPI() {
				return pgx.ErrNoRows
			}
			var admin string
			if err := tx.QueryRow(ctx, "SELECT manager_id FROM booking_connections WHERE id=$1", s.ConnectionID).Scan(&admin); err != nil {
				return err
			}
			cfg := bookingSource(admin, s.Account)
			a.Bridge = bookingComDelivery{cfg.APIURL, cfg.APIToken}
			destination = tokenHash(a.Bridge.endpoint)
			plans = map[string][]string{}
			for _, mapping := range cfg.Approval.Mappings {
				room := cfg.BookingCom[mapping]
				if room.Format != "ota-xml" {
					continue
				}
				for _, plan := range room.Plans {
					plans[mapping] = append(plans[mapping], plan.ID)
				}
			}
		}
		err = tx.QueryRow(ctx, `SELECT o.id,o.state='checking',o.attempts+1,o.generation+1,e.data,e.received_at
			FROM booking_outbox o JOIN booking_sync_events e ON e.id=o.event_id
			WHERE e.stream_id=$1 AND o.state IN ('queued','checking') AND o.available<=$2
            AND o.destination_hash IS NOT DISTINCT FROM $4::bytea
            AND (NOT (e.data ? 'bookingCom') OR (e.data->'bookingCom'->>'roomCount')::int=(
                SELECT count(*) FROM booking_source_links r JOIN booking_mappings m ON m.id=r.mapping_id
                WHERE r.stream_id=e.stream_id AND r.position>=e.position
                    AND r.position<e.position+(e.data->'bookingCom'->>'roomCount')::int
                    AND r.result IN ('applied','linked','stale') AND r.stay_id IS NOT NULL AND m.ended_at IS NULL
                    AND ($4::bytea IS NULL OR ($5::jsonb->(m.id::text)) ? (r.data->'bookingCom'->>'ratePlanId'))))
			AND o.operation=$3 ORDER BY o.available,e.position LIMIT 1 FOR UPDATE OF o SKIP LOCKED`,
			s.ID, now, integration.OpAcknowledge, destination, plans).Scan(&a.Write.OperationID, &a.Check, &a.Attempts, &a.Generation, &e, &received)
		if err != nil {
			return err
		}
		op := integration.OpAcknowledge
		action := "dispatch"
		if a.Check {
			op = integration.OpOperationStatus
			action = "check status"
		}
		if err := requireBookingMethod(ctx, tx, s.ConnectionID, s.Method, op); err != nil {
			return err
		}
		if e.BookingCom != nil {
			rows, err := tx.Query(ctx, `SELECT data FROM booking_source_links WHERE stream_id=$1 AND position>=$2
                AND position<$2::bigint+$3 AND result IN ('linked','applied','stale') AND stay_id IS NOT NULL ORDER BY position`, s.ID, e.Position, e.BookingCom.Count)
			page, err := collect(rows, err, pgx.RowTo[bookingObservation])
			if err != nil {
				return err
			}
			if len(page) != e.BookingCom.Count {
				return pgx.ErrNoRows
			}
			if err = s.validateRooms(ctx, tx, page); err != nil {
				return err
			}
		}
		if s.Connector == "production" && (e.BookingCom == nil || e.BookingCom.Format != "ota-xml") {
			return pgx.ErrNoRows
		}
		source := integration.BookingSource{Account: s.Account, Method: s.Method, Connector: s.Connector,
			ExternalID: e.EventID, Revision: strconv.FormatInt(e.Revision, 10)}
		record := source
		record.ExternalID = e.RecordID
		a.Write.Target = source
		a.Write.Value = integration.IncomingEvent{Source: source, Record: record, Kind: string(s.Kind), OccurredAt: received}
		if _, err = tx.Exec(ctx, `UPDATE booking_outbox SET state='checking',generation=$2,attempts=$3,
			available=$4 WHERE id=$1`, a.Write.OperationID, a.Generation, a.Attempts, now.Add(time.Minute)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO booking_delivery_history(operation_id,outcome) VALUES($1,$2)`,
			a.Write.OperationID, action)
		return err
	})
	return a, err
}

func drainBookingOutbox(ctx context.Context, db *pgxpool.Pool, streamID string, now time.Time, provider bookingDelivery) error {
	for range 50 {
		a, err := claimBookingDelivery(ctx, db, streamID, now)
		var denied *integration.CapabilityError
		if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied) {
			return nil
		}
		if err != nil {
			return err
		}
		if a.Write.Target.Connector == "production" {
			provider = a.Bridge
		}
		id := a.Write.OperationID
		var result integration.OutgoingOperation
		call, cancel := context.WithTimeout(ctx, 5*time.Second)
		if a.Check {
			result, err = provider.OperationStatus(call, id)
		} else {
			result, err = provider.Acknowledge(call, a.Write)
		}
		cancel()
		matches := err == nil && result.ID == id && result.Operation == integration.OpAcknowledge && result.Target == a.Write.Target
		state := "checking"
		switch {
		case matches && result.State == "confirmed":
			state = "confirmed"
		case a.Attempts >= bookingRetryLimit || errors.Is(err, integration.ErrUnknown):
			state = "review"
		case a.Check && matches && result.State == "not_applied":
			state = "queued"
		case a.Check && err == nil && result.State != "pending":
			state = "review"
		}
		_, err = db.Exec(ctx, `WITH saved AS (
			UPDATE booking_outbox SET state=$3,available=$4 WHERE id=$1 AND generation=$2
			RETURNING id)
			INSERT INTO booking_delivery_history(operation_id,outcome) SELECT id,$3 FROM saved`,
			id, a.Generation, state, now.Add(time.Minute<<min(a.Attempts-1, bookingRetryLimit)))
		if err != nil {
			return err
		}
	}
	return nil
}

// The simulated provider keeps its own durable receipts. Replaying a request
// with the same operation ID returns the original result across restarts.
type simulatedBookingDelivery struct{ db *pgxpool.Pool }

func (p simulatedBookingDelivery) Acknowledge(ctx context.Context, w integration.BookingWrite[integration.IncomingEvent]) (integration.OutgoingOperation, error) {
	result := integration.OutgoingOperation{ID: w.OperationID, Operation: integration.OpAcknowledge,
		Target: w.Target, State: "confirmed"}
	_, err := p.db.Exec(ctx, `INSERT INTO booking_simulated_receipts(operation_id,result)
		VALUES($1,$2) ON CONFLICT DO NOTHING`, w.OperationID, result)
	if err != nil {
		return integration.OutgoingOperation{}, err
	}
	return p.OperationStatus(ctx, w.OperationID)
}

func (p simulatedBookingDelivery) OperationStatus(ctx context.Context, id string) (integration.OutgoingOperation, error) {
	var result integration.OutgoingOperation
	err := p.db.QueryRow(ctx, `SELECT result FROM booking_simulated_receipts
		WHERE operation_id=$1`, id).Scan(&result)
	if errors.Is(err, pgx.ErrNoRows) {
		// This simulator owns the complete receipt set. Resolve the exact
		// original target even for a negative status report.
		result.ID, result.State = id, "not_applied"
		t := &result.Target
		err = p.db.QueryRow(ctx, `SELECT o.operation,c.channel,c.external_id,s.method,s.connector,e.event_key,e.data->>'revision'
			FROM booking_outbox o JOIN booking_sync_events e ON e.id=o.event_id
			JOIN booking_streams s ON s.id=e.stream_id JOIN booking_connections c ON c.id=s.connection_id
			WHERE o.id=$1 AND c.simulated AND s.connector='simulator'`, id).Scan(&result.Operation,
			&t.Account.Channel, &t.Account.ExternalID, &t.Method, &t.Connector, &t.ExternalID, &t.Revision)
	}
	return result, err
}
