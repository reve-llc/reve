package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/reve-llc/reve/server/integration"
	"github.com/reve-llc/reve/server/integration/channel"
)

func openBookingStream(ctx context.Context, tx pgx.Tx, admin, connection string, method integration.ConnectionMethod, kind integration.Operation) (bookingStream, error) {
	var s bookingStream
	if kind != integration.OpReservations && kind != integration.OpAvailability {
		return s, invalidBooking("Choose a reservation or availability stream.")
	}
	properties, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return s, err
	}
	if err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+managedBookingConnection+`
		AND c.id=$3 FOR UPDATE`, admin, properties, connection).Scan(&connection); err != nil {
		return s, err
	}
	if err = requireBookingMethod(ctx, tx, connection, method, kind); err != nil {
		return s, err
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO booking_streams(connection_id,method,connector,kind)
		SELECT $1,$2,CASE WHEN simulated THEN 'simulator' ELSE 'production' END,$3 FROM booking_connections WHERE id=$1 ON CONFLICT(connection_id,method,connector,kind)
		DO UPDATE SET kind=excluded.kind RETURNING id`, connection, method, kind).Scan(&id)
	if err != nil {
		return s, err
	}
	return lockBookingStream(ctx, tx, id, admin)
}

type bookingStreamView struct {
	LastAttempt  *time.Time                   `json:"lastAttempt"`
	PollFailures int                          `json:"pollFailures"`
	Connector    string                       `json:"connector"`
	NextPollAt   *time.Time                   `json:"nextPollAt"`
	ID           string                       `json:"id"`
	Method       integration.ConnectionMethod `json:"method"`
	Kind         integration.Operation        `json:"kind"`
	Checkpoint   int64                        `json:"checkpoint"`
	LastSuccess  *time.Time                   `json:"lastSuccess"`
	RetryAt      *time.Time                   `json:"retryAt"`
	Attempts     int                          `json:"attempts"`
	Problem      string                       `json:"problem"`
	Lag          int64                        `json:"lag"`
	Pending      int                          `json:"pending"`
	Uncertain    int                          `json:"uncertain"`
	Waiting      int                          `json:"waiting"`
	Conflicts    int                          `json:"conflicts"`
	Duplicates   int64                        `json:"duplicates"`
	Stale        bool                         `json:"stale"`
}

func bookingSyncStatus(ctx context.Context, tx pgx.Tx, admin, connection string) ([]bookingStreamView, error) {
	properties, err := bookingProperties(ctx, tx, admin)
	if err != nil {
		return nil, err
	}
	if err = tx.QueryRow(ctx, `SELECT c.id FROM booking_connections c WHERE `+managedBookingConnection+`
		AND c.id=$3 FOR SHARE`, admin, properties, connection).Scan(&connection); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT s.last_attempt,s.poll_failures,s.connector,s.next_poll_at,s.id,s.method,s.kind,s.checkpoint,s.last_success,s.retry_at,s.attempts,s.problem,
		COALESCE(MAX(e.position),0)-s.checkpoint,
		COUNT(*) FILTER (WHERE o.state<>'confirmed'),
		COUNT(*) FILTER (WHERE o.state='review'),
		COUNT(*) FILTER (WHERE e.result='waiting'),
		COUNT(DISTINCT e.id) FILTER (WHERE e.result='review') +
		COUNT(DISTINCT b.id) FILTER (WHERE EXISTS(
			SELECT FROM booking_current_sources h WHERE h.id=e.id AND (
				(h.arrival,h.departure)<>(b.arrival,b.departure)
				OR (h.state IN ('cancelled','no_show'))<>(b.state IN ('cancelled','no_show'))
				OR (h.kind=b.kind AND h.state<>b.state)))
			OR b.state NOT IN ('cancelled','no_show') AND EXISTS(
			SELECT FROM booking_sync_stays other WHERE other.unit_id=b.unit_id AND other.id<>b.id
			AND other.state NOT IN ('cancelled','no_show') AND other.arrival<b.departure AND other.departure>b.arrival)),
		s.duplicate_deliveries,CASE WHEN s.connector='production' THEN COALESCE(s.next_poll_at<=now()-interval '5 minutes',false) ELSE coalesce(s.last_success,s.started_at)<=now()-interval '5 minutes' END
		FROM booking_streams s LEFT JOIN booking_sync_events e ON e.stream_id=s.id
		LEFT JOIN booking_outbox o ON o.event_id=e.id LEFT JOIN booking_sync_stays b ON b.id=e.stay_id
		WHERE s.connection_id=$1 GROUP BY s.id ORDER BY s.method,s.kind`, connection)
	return collect(rows, err, pgx.RowToStructByPos[bookingStreamView])
}

func (a *app) bookingSync(w http.ResponseWriter, r *http.Request, account user) {
	if account.Role != "manager" {
		missing(w)
		return
	}
	if r.Header.Get("X-Reve-Profile") != account.ID {
		writeError(w, http.StatusConflict, "Reload your current workspace to continue.")
		return
	}
	connection, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var input struct {
		recoveryRequest
		Action   string                       `json:"action"`
		Method   integration.ConnectionMethod `json:"method"`
		Kind     integration.Operation        `json:"kind"`
		Provider providerDocument             `json:"provider"`
		Events   []bookingObservation         `json:"events"`
	}
	mutate := r.Method == http.MethodPost
	if mutate && !readJSONLimit(w, r, &input, 128<<10) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	var response struct {
		Reconciliation *reconciliationStatus `json:"reconciliation,omitempty"`
		Streams        []bookingStreamView   `json:"streams"`
		Monitor        bookingMonitor        `json:"monitor"`
		WebhookID      string                `json:"webhookId,omitempty"`
		Bearer         string                `json:"bearer,omitempty"`
	}
	if mutate && input.Action == "reconcile" {
		if err := runBookingReconciliation(ctx, a.db, time.Now(), account.ID, connection); err != nil {
			writeRecord(w, nil, err)
			return
		}
	}
	remoteBackfill := mutate && input.Action == "backfill" && input.StreamID != ""
	if remoteBackfill {
		if !validID(input.StreamID) {
			missing(w)
			return
		}
		if err := pollRecovery(ctx, a.db, input.StreamID, time.Now(), fetchRecoveryPage, account.ID, connection); err != nil {
			var denied *integration.CapabilityError
			if errors.As(err, &denied) {
				err = workConflict(denied.Error())
			}
			writeRecord(w, nil, err)
			return
		}
	}
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if mutate && (input.Action == "acknowledge" || input.Action == "verify_calendar" || input.Action == "retry_calendar") {
			if err := input.apply(ctx, tx, account.ID, connection, input.Action); err != nil {
				return err
			}
		} else if mutate && input.Action != "reconcile" && !remoteBackfill {
			if input.Method == integration.Browser && input.Action != "replay" {
				return invalidBooking("Only the paired browser can supply browser observations.")
			}
			s, err := openBookingStream(ctx, tx, account.ID, connection, input.Method, input.Kind)
			if err != nil {
				return err
			}
			if s.Connector == "production" && input.Action != "replay" && !(input.Action == "rotate" && s.Method == integration.OfficialAPI) {
				return invalidBooking("Production imports require a verified source.")
			}
			switch input.Action {
			case "rotate":
				if err := s.requireWebhook(ctx, tx); err != nil {
					return err
				}
				response.WebhookID = s.ID
				response.Bearer = token()
				_, err = tx.Exec(ctx, `UPDATE booking_streams SET webhook_hash=$2 WHERE id=$1`, s.ID, tokenHash(response.Bearer))
			case "provider":
				err = stageProviderDocument(ctx, tx, account.ID, s, input.Provider)
			case "publish":
				err = stageBookingPage(ctx, tx, s, input.Events)
			case "replay", "backfill":
				err = replaySource(ctx, tx, s, account.ID, input.Action, input.Events)
			default:
				return invalidBooking("Choose provider, publish, rotate or replay.")
			}
			if err != nil {
				return err
			}
		}
		var err error
		response.Streams, err = bookingSyncStatus(ctx, tx, account.ID, connection)
		if err != nil {
			return err
		}
		response.Reconciliation, err = latestReconciliation(ctx, tx, account.ID, connection)
		if err != nil {
			return err
		}
		return response.Monitor.load(ctx, tx, account.ID, connection)
	})
	var denied *integration.CapabilityError
	if errors.As(err, &denied) {
		err = workConflict(denied.Error())
	}
	writeRecord(w, response, err)
}

// A method-scoped bearer authenticates the webhook independently
// of a browser session. It permits ingestion only, never reads or replay.
func (a *app) bookingWebhook(w http.ResponseWriter, r *http.Request) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !validToken(raw) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var page struct {
		Events []bookingObservation `json:"events"`
	}
	if !readJSONLimit(w, r, &page, 128<<10) {
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_streams WHERE id=$1 AND webhook_hash=$2)`, id, tokenHash(raw)).Scan(&allowed)
		if err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		s, err := lockBookingStream(ctx, tx, id, "")
		if err != nil {
			return err
		}
		if err := s.requireWebhook(ctx, tx); err != nil {
			return err
		}
		// Check again under lock in case rotation raced this request.
		if err = tx.QueryRow(ctx, `SELECT id FROM booking_streams WHERE id=$1 AND webhook_hash=$2`, id, tokenHash(raw)).Scan(&id); err != nil {
			return err
		}
		s.Webhook = true
		if err := stageBookingPage(ctx, tx, s, page.Events); err != nil {
			return err
		}
		if s.Connector == "production" {
			return pollBookingPage(ctx, tx, s, time.Now().UTC(), false)
		}
		return nil
	})
	var denied *integration.CapabilityError
	switch {
	case err == nil:
		w.WriteHeader(http.StatusAccepted)
	case errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied):
		w.WriteHeader(http.StatusUnauthorized)
	default:
		writeRecord(w, nil, err)
	}
}

func (s bookingStream) requireWebhook(ctx context.Context, tx pgx.Tx) error {
	profile, _ := channel.Lookup(s.Account.Channel)
	if s.Connector == "production" && profile.Guided() {
		if s.Method != integration.OfficialAPI {
			return pgx.ErrNoRows
		}
		return requireBookingMethod(ctx, tx, s.ConnectionID, s.Method, integration.OpNotifications)
	}
	return nil
}
