package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

// Only the approved OTA bridge understands these normalized delivery IDs.
// It owns the opaque vendor tokens and must resolve authoritative status.
type bookingComDelivery struct {
	endpoint, token string
}

func (p bookingComDelivery) Acknowledge(ctx context.Context, w b.BookingWrite[b.IncomingEvent]) (b.OutgoingOperation, error) {
	return p.request(ctx, w.OperationID, &w.Target)
}
func (p bookingComDelivery) OperationStatus(ctx context.Context, id string) (b.OutgoingOperation, error) {
	return p.request(ctx, id, nil)
}

func (p bookingComDelivery) request(ctx context.Context, id string, target *b.BookingSource) (b.OutgoingOperation, error) {
	var result b.OutgoingOperation
	unavailable := errors.New("Booking.com receipt unavailable")
	method := http.MethodGet
	op := b.OpOperationStatus
	var body io.Reader
	if target != nil {
		method = http.MethodPost
		op = b.OpAcknowledge
		data, err := json.Marshal(target)
		if err != nil {
			return result, unavailable
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.endpoint, body)
	if err != nil {
		return result, unavailable
	}
	q := req.URL.Query()
	q.Set("operation", string(op))
	q.Set("operationId", id)
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Accept", "application/json")
	if target != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", id)
	}
	res, err := calendarClient.Do(req)
	if err != nil {
		return result, unavailable
	}
	defer res.Body.Close()
	const limit = 8192
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit || res.StatusCode != http.StatusOK || json.Unmarshal(raw, &result) != nil {
		return result, unavailable
	}
	return result, nil
}

// Sweep independently of inbound quota and webhook traffic. Reserve a bounded
// time slot so a failed receipt cannot delay free sources on other accounts.
func runBookingComReceipts(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	rows, err := db.Query(ctx, `SELECT s.id FROM booking_outbox o JOIN booking_sync_events e ON e.id=o.event_id
		JOIN booking_streams s ON s.id=e.stream_id JOIN booking_methods m USING(connection_id,method,connector)
		WHERE s.connector='production' AND o.destination_hash IS NOT NULL AND o.state IN ('queued','checking')
		AND o.available<=$1 AND m.revoked_at IS NULL AND m.health='healthy'
		GROUP BY s.id ORDER BY min(o.available),s.id LIMIT 3`, now)
	ids, err := collect(rows, err, pgx.RowTo[string])
	if err != nil {
		return err
	}
	run, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	done := make(chan error, len(ids))
	for _, id := range ids {
		go func() {
			err := drainBookingOutbox(run, db, id, now, nil)
			if err == nil {
				// Missing or superseded authorization cannot monopolize
				// the next sweep ahead of other active accounts.
				_, err = db.Exec(run, `UPDATE booking_outbox o SET available=$3 FROM booking_sync_events e
                    WHERE e.id=o.event_id AND e.stream_id=$1 AND o.state IN ('queued','checking')
                    AND o.available<=$2`, id, now, now.Add(time.Minute))
			}
			done <- err
		}()
	}
	var failures []error
	for range ids {
		failures = append(failures, <-done)
	}
	return errors.Join(failures...)
}

func (s bookingStream) bridge(ctx context.Context, tx pgx.Tx) (bookingComDelivery, error) {
	var admin string
	if err := tx.QueryRow(ctx, "SELECT manager_id FROM booking_connections WHERE id=$1", s.ConnectionID).Scan(&admin); err != nil {
		return bookingComDelivery{}, err
	}
	cfg := bookingSource(admin, s.Account)
	return bookingComDelivery{cfg.APIURL, cfg.APIToken}, nil
}
