package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type browserReport struct {
	Action  string               `json:"action"`
	Reason  string               `json:"reason"`
	Events  []bookingObservation `json:"events"`
	Receipt *browserReceipt      `json:"receipt"`
}

type browserReceipt struct {
	Operation string           `json:"operation"`
	Text      string           `json:"text"`
	Account   b.BookingAccount `json:"account"`
	Thread    string           `json:"thread"`
}

type browserJob struct {
	Account    b.BookingAccount `json:"account"`
	Checkpoint int64            `json:"checkpoint"`
	Action     string           `json:"action"`
	Operation  string           `json:"operation,omitempty"`
	Text       string           `json:"text,omitempty"`
}

// The caller locks the connection and checks the acting Admin's scope.
func queueBrowserReply(ctx context.Context, tx pgx.Tx, id, operation, text string) error {
	if !validID(operation) || !bookingText(text) {
		return invalidBooking("Enter a sample reply and stable operation ID.")
	}
	if err := requireBookingMethod(ctx, tx, id, b.Browser, b.OpSendMessage); err != nil {
		return err
	}
	var op string
	err := tx.QueryRow(ctx, `INSERT INTO booking_outbox AS o(id,browser_id,operation,reply) VALUES($1,$2,'message.send',$3)
        ON CONFLICT(id) DO UPDATE SET reply=excluded.reply WHERE o.browser_id=$2 AND o.reply=$3 RETURNING id`, operation, id, text).Scan(&op)
	if errors.Is(err, pgx.ErrNoRows) {
		return workConflict("This operation already has a different reply.")
	}
	return err
}

// Persist the checking state before handing work to the local browser.
// Even if the response is lost, a later claim can only inspect receipts.
func claimBrowserReply(ctx context.Context, tx pgx.Tx, id string, task *browserJob) error {
	err := requireBookingMethod(ctx, tx, id, b.Browser, b.OpSendMessage)
	var denied *b.CapabilityError
	if errors.As(err, &denied) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := requireBookingMethod(ctx, tx, id, b.Browser, b.OpOperationStatus); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH unresolved AS (
        UPDATE booking_outbox SET state='review' WHERE browser_id=$1 AND state='checking' AND attempts>=$2 AND available<=now()
        RETURNING id)
        INSERT INTO booking_delivery_history(operation_id,outcome) SELECT id,'verification exhausted' FROM unresolved`, id, bookingRetryLimit)
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `WITH candidate AS (
        SELECT id,state FROM booking_outbox WHERE browser_id=$1 AND state IN ('queued','checking')
        AND available<=now() ORDER BY available,id LIMIT 1 FOR UPDATE
    ) UPDATE booking_outbox o SET state='checking',attempts=attempts+1,available=now()+interval '30 seconds'
        FROM candidate c WHERE o.id=c.id RETURNING o.id,o.reply,
        CASE WHEN c.state='queued' THEN 'send' ELSE 'verify' END`, id).Scan(&task.Operation, &task.Text, &task.Action)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO booking_delivery_history(operation_id,outcome) VALUES($1,$2)`, task.Operation, task.Action)
	return err
}

func verifyBrowserReply(ctx context.Context, tx pgx.Tx, id string, account b.BookingAccount, receipt *browserReceipt) error {
	if receipt == nil || !validID(receipt.Operation) || receipt.Thread != "pilot-thread" || receipt.Account != account {
		return workConflict("Check the original reply in the provider thread.")
	}
	if err := requireBookingMethod(ctx, tx, id, b.Browser, b.OpSendMessage); err != nil {
		return err
	}
	if err := requireBookingMethod(ctx, tx, id, b.Browser, b.OpOperationStatus); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `WITH verified AS (
        UPDATE booking_outbox SET state='confirmed' WHERE browser_id=$1 AND id=$2 AND reply=$3
        AND state='checking' RETURNING id)
        INSERT INTO booking_delivery_history(operation_id,outcome) SELECT id,'confirmed' FROM verified`, id, receipt.Operation, receipt.Text)
	if err == nil && tag.RowsAffected() != 1 {
		return workConflict("No matching reply awaits confirmation.")
	}
	return err
}

func (a *app) browserTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !validToken(secret) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var in browserReport
	if !readJSONLimit(w, r, &in, 128<<10) {
		return
	}
	ctx := r.Context()
	task := browserJob{Action: "idle"}
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var allowed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_browsers WHERE connection_id=$1 AND secret_hash=$2)`, id, tokenHash(secret)).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return pgx.ErrNoRows
		}
		admin, account, err := browserAccount(ctx, tx, id)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE booking_browsers SET seen_at=now() WHERE connection_id=$1 AND secret_hash=$2`, id, tokenHash(secret))
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		s, err := openBookingStream(ctx, tx, admin, id, b.Browser, b.OpReservations)
		if err != nil {
			return err
		}
		task.Account = account
		var action string
		switch in.Action {
		case "poll":
			task.Action = "read"
			return tx.QueryRow(ctx, `SELECT checkpoint FROM booking_streams WHERE id=$1`, s.ID).Scan(&task.Checkpoint)
		case "read":
			if len(in.Events) > 0 {
				if err := stageBookingPage(ctx, tx, s, in.Events); err != nil {
					return err
				}
				if err := pollBookingPage(ctx, tx, s, time.Now().UTC(), false); err != nil {
					return err
				}
			}
			action = string(b.OpReservations)
		case "claim":
			return claimBrowserReply(ctx, tx, id, &task)
		case "verify":
			if err := verifyBrowserReply(ctx, tx, id, account, in.Receipt); err != nil {
				return err
			}
			action = string(b.OpSendMessage)
		case "pause":
			switch in.Reason {
			case "expired", "challenge", "changed":
			default:
				return invalidBooking("Choose an authorization or page problem.")
			}
			if _, err := tx.Exec(ctx, `UPDATE booking_methods SET health=$2 WHERE connection_id=$1 AND method='browser'`, id, in.Reason); err != nil {
				return err
			}
			return retireBrowser(ctx, tx, id)
		default:
			return invalidBooking("Unknown browser task.")
		}
		_, err = tx.Exec(ctx, `UPDATE booking_browsers SET success_at=now(),last_action=$2 WHERE connection_id=$1`, id, action)
		return err
	})
	var denied *b.CapabilityError
	if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &denied) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	writeRecord(w, task, err)
}
