package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/reve-llc/reve/server/integration"
)

const recoveryInterval = 5 * time.Minute

type recoveryPage struct {
	Events []bookingObservation `json:"events"`
}

type recoveryFetch func(context.Context, bookingSourceConfig, int64, time.Time) (recoveryPage, time.Time, error)

// A scoped, free adapter exposes the same ordered events as its webhook.
// Keep the destination and credentials on the server. Never propagate a
// transport error containing a private URL to the scheduler logs.
func fetchRecoveryPage(ctx context.Context, cfg bookingSourceConfig, after int64, now time.Time) (recoveryPage, time.Time, error) {
	failure := errors.New("booking recovery unavailable")
	next := now.Add(recoveryInterval)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.APIURL, nil)
	if err != nil {
		return recoveryPage{}, next, failure
	}
	q := req.URL.Query()
	q.Set("after", strconv.FormatInt(after, 10))
	q.Set("limit", "50")
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Authorization", "Bearer "+cfg.APIToken)
	req.Header.Set("Accept", "application/json")
	// Reuse the bounded public HTTPS transport, including its redirect policy.
	res, err := calendarClient.Do(req)
	if err != nil {
		return recoveryPage{}, next, failure
	}
	defer res.Body.Close()
	retry := res.Header.Get("Retry-After")
	if seconds, err := strconv.ParseUint(retry, 10, 32); err == nil {
		if retryAt := now.Add(time.Duration(seconds) * time.Second); retryAt.After(next) {
			next = retryAt
		}
	} else if retryAt, err := http.ParseTime(retry); err == nil && retryAt.After(next) {
		next = retryAt
	}
	var page recoveryPage
	const limit = 128 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit || res.StatusCode != http.StatusOK || json.Unmarshal(data, &page) != nil || page.Events == nil {
		return recoveryPage{}, next, failure
	}
	return page, next, nil
}

func runProductionSources(ctx context.Context, db *pgxpool.Pool, now time.Time, fetch recoveryFetch) error {
	// Reserve each UTC night once, even if every poll fails or is rate limited.
	_, nightErr := db.Exec(ctx, `INSERT INTO booking_reconciliation_runs(connection_id,run_date)
        SELECT DISTINCT c.id,$1::date FROM booking_connections c JOIN booking_methods m ON m.connection_id=c.id
        WHERE NOT c.simulated AND m.revoked_at IS NULL
        ON CONFLICT DO NOTHING`, now.UTC().Format(time.DateOnly))
	rows, err := db.Query(ctx, `SELECT s.id FROM booking_streams s JOIN booking_methods m
        USING(connection_id,method,connector)
        WHERE s.connector='production' AND s.method='api' AND s.next_poll_at<=$1
            AND m.revoked_at IS NULL AND m.health='healthy'
        ORDER BY s.next_poll_at,s.id LIMIT 3`, now)
	ids, err := collect(rows, err, pgx.RowTo[string])
	if err != nil {
		return errors.Join(nightErr, err)
	}
	// At most three independent polls share one bounded time window.
	// Leave room in the scheduled request for calendars and other workflows.
	pollCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	results := make(chan error, len(ids))
	for _, id := range ids {
		go func() {
			err := pollRecovery(pollCtx, db, id, now, fetch, "", "")
			var denied *integration.CapabilityError
			if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied) {
				// Move inaccessible sources behind the rest of the due queue.
				// Respect a concurrent sweep's reservation or quota delay.
				_, err = db.Exec(pollCtx, `UPDATE booking_streams s SET next_poll_at=$2,poll_failures=poll_failures+1,last_attempt=$3
                    WHERE id=$1 AND next_poll_at<=$3 AND EXISTS(SELECT FROM booking_methods m
                        WHERE (m.connection_id,m.method,m.connector)=(s.connection_id,s.method,s.connector)
                        AND m.revoked_at IS NULL AND m.health='healthy')`, id, now.Add(recoveryInterval), now)
			}
			results <- err
		}()
	}
	failures := []error{nightErr, runBookingComReceipts(ctx, db, now)}
	for range ids {
		failures = append(failures, <-results)
	}
	return errors.Join(failures...)
}

func pollRecovery(ctx context.Context, db *pgxpool.Pool, id string, now time.Time, fetch recoveryFetch, admin, connection string) error {
	var cfg bookingSourceConfig
	var checkpoint, revision int64
	reserved := now.Add(recoveryInterval)
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		s, err := lockBookingStream(ctx, tx, id, admin)
		if err != nil {
			return err
		}
		if s.Connector != "production" || s.Method != integration.OfficialAPI || (connection != "" && connection != s.ConnectionID) {
			return pgx.ErrNoRows
		}
		var manager string
		err = tx.QueryRow(ctx, `UPDATE booking_streams s SET next_poll_at=$2,last_attempt=$3
            FROM booking_connections c WHERE c.id=s.connection_id AND s.id=$1 AND s.next_poll_at<=$3
            RETURNING c.manager_id,c.revision,s.checkpoint`, id, reserved, now).Scan(&manager, &revision, &checkpoint)
		if errors.Is(err, pgx.ErrNoRows) && admin != "" {
			return workConflict("Wait for the next permitted API poll.")
		}
		if err == nil {
			cfg = bookingSource(manager, s.Account)
		}
		return err
	})
	if err != nil {
		return err
	}
	before := checkpoint
	page, next, fetchErr := fetch(ctx, cfg, checkpoint, now)
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		s, err := lockBookingStream(ctx, tx, id, cfg.AdminID)
		if err != nil {
			return err
		}
		// The quota belongs to the reserved stream. A concurrent edit may
		// invalidate fetched data, but cannot shorten the adapter's delay.
		var current int64
		err = tx.QueryRow(ctx, `UPDATE booking_streams s SET next_poll_at=greatest(next_poll_at,$2)
            FROM booking_connections c WHERE c.id=s.connection_id AND s.id=$1
            AND s.next_poll_at=$3 RETURNING s.checkpoint,c.revision`, id, next, reserved).Scan(&checkpoint, &current)
		if err != nil {
			return err
		}
		if fetchErr == nil && current == revision {
			err = pgx.BeginFunc(ctx, tx, func(work pgx.Tx) error {
				if len(page.Events) > 0 {
					if err := stageBookingPage(ctx, work, s, page.Events); err != nil {
						return err
					}
				}
				return pollBookingPage(ctx, work, s, now, false)
			})
			if err == nil {
				_, err = tx.Exec(ctx, `UPDATE booking_streams SET poll_failures=0 WHERE id=$1`, id)
				if err == nil && admin != "" {
					return recordStreamRecovery(ctx, tx, id, admin, "backfill", before)
				}
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE booking_streams SET poll_failures=poll_failures+1 WHERE id=$1`, id)
		if err == nil && admin != "" {
			return recordStreamRecovery(ctx, tx, id, admin, "backfill", before)
		}
		return err
	})
}
