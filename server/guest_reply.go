package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

type guestReply struct {
	Mode       string `json:"mode,omitempty"`
	Listing    string `json:"listing,omitempty"`
	Allocation string `json:"allocation,omitempty"`
	Thread     string `json:"thread,omitempty"`
	Receipt    string `json:"receipt,omitempty"`
	ThreadID   string `json:"-"`
	ID         string `json:"id"`
	Body       string `json:"body"`
	File       []byte `json:"file"`
	Fault      string `json:"fault"`
}

// Store only a binding in policy history so retention can remove private
// content independently of the operation audit.
type guestIntent struct {
	Thread      string `json:"thread"`
	Fingerprint string `json:"fingerprint"`
	File        bool   `json:"file"`
	Fault       string `json:"fault"`
}

func guestReplyReason(t guestThread, p bookingPolicy, file bool, now time.Time) string {
	if t.Ambiguous {
		return "Verify the guest and conversation with the provider before replying."
	}
	if !now.Before(t.ReplyUntil) || !now.Before(t.RetainUntil) {
		return "The reply window closed. Check the provider’s permitted contact options."
	}
	route := p.Routes[b.OpSendMessage]
	if route.Effective == "" {
		return route.Reason
	}
	if route.Effective != b.Simulation && route.Effective != b.ChannelManager && !(p.Native && route.Effective == b.Native) {
		return "This method cannot address this thread. Use the simulator or reply in the provider inbox."
	}
	if file {
		attachment := p.Routes[b.OpSendAttachment]
		if attachment.Effective != route.Effective || attachment.Mode != route.Mode {
			return "Choose the same permitted method and approval mode for attachment.send and message.send."
		}
	}
	return ""
}

// Caller holds the connection lock from loadBookingPolicy. Both manual
// replies and scheduled workflows use the same stable ID and receipt check.
func sendGuestReply(ctx context.Context, tx pgx.Tx, p bookingPolicy, in guestReply, action string) error {
	if !validID(in.ID) {
		return invalidBooking("Supply a stable reply ID.")
	}
	t, err := loadGuestThread(ctx, tx, p.admin, in.ThreadID)
	if err != nil {
		return err
	}
	if t.ConnectionID != p.connection || t.PropertyID != p.property {
		return pgx.ErrNoRows
	}
	var exists bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_messages WHERE operation_id=$1 AND thread_id=$2)`, in.ID, in.ThreadID).Scan(&exists)
	if err != nil {
		return err
	}
	if action != "propose" && !exists {
		return pgx.ErrNoRows
	}
	intent := guestIntent{Thread: t.ID, File: in.File != nil, Fault: in.Fault}
	if action == "propose" {
		if p.Native && in.Fault != "" {
			return invalidBooking("Simulation is unavailable on Direct stays.")
		}
		if !guestText(in.Body) || in.Fault != "" && in.Fault != "lost" && in.Fault != "reject" {
			return invalidBooking("Check the reply text and simulation.")
		}
		if intent.File {
			if _, err = guestMedia(in.File); err != nil {
				return err
			}
		}
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		intent.Fingerprint = fmt.Sprintf("%x", sha256.Sum256(raw))
		if !exists {
			if reason := guestReplyReason(t, p, intent.File, time.Now()); reason != "" {
				return workConflict(reason)
			}
		}
	}
	request, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	err = p.act(ctx, tx, bookingIntent{Workflow: "guest.reply", ID: in.ID, Operation: b.OpSendMessage, Request: request}, action,
		func(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
			var saved guestIntent
			if err := json.Unmarshal(a.Request, &saved); err != nil {
				return false, err
			}
			if saved.Thread != t.ID {
				return false, pgx.ErrNoRows
			}
			if check {
				return verifyGuestReceipt(ctx, tx, p, a, check)
			}
			if reason := guestReplyReason(t, p, saved.File, time.Now()); reason != "" {
				return false, workConflict(reason)
			}
			if saved.File && a.Mode == "automatic" {
				var count int
				err := tx.QueryRow(ctx, `SELECT count(*) FROM booking_proposals WHERE connection_id=$1 AND property_id=$2
                    AND workflow='guest.reply' AND mode='automatic' AND request->>'file'='true'
                    AND dispatched_at>=date_trunc('day',now(),'UTC')`, p.connection, p.property).Scan(&count)
				if err != nil {
					return false, err
				}
				if count >= p.Routes[b.OpSendAttachment].DailyLimit {
					return false, workConflict("The daily automatic attachment limit has been reached.")
				}
			}
			return false, nil
		})
	if err != nil {
		return err
	}
	if !exists {
		var message string
		err = tx.QueryRow(ctx, `INSERT INTO guest_messages(connection_id,thread_id,external_id,revision,author,sent_at,body,source,read_at,operation_id)
            VALUES($1,$2,$3,1,$4,clock_timestamp(),$5,'reply',now(),$6) RETURNING id`, p.connection, t.ID, "reply:"+in.ID, t.Admin, in.Body, in.ID).Scan(&message)
		if err != nil {
			return err
		}
		if intent.File {
			if err = saveGuestFile(ctx, tx, message, "reply", in.File); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE guest_messages m SET delivery='queued' FROM booking_proposals p
       WHERE m.operation_id=$1 AND p.id=m.operation_id AND p.outcome='pending' AND m.delivery IS NULL`, in.ID)
	return err
}

// A status lookup needs the exact original method, recipient and payload
// digest, even when the conversation and its private content have expired.
func verifyGuestReceipt(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
	if !check {
		return false, workConflict("Verify the original receipt before sending again.")
	}
	var saved guestIntent
	if err := json.Unmarshal(a.Request, &saved); err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `UPDATE guest_messages m SET delivery='confirmed',sent_at=r.received_at
        FROM guest_receipts r WHERE m.operation_id=$1 AND m.thread_id=$2 AND r.operation_id=m.operation_id
          AND r.thread_id=m.thread_id AND r.method=$3 AND r.fingerprint=$4 AND m.connection_id=$5`,
		a.ID, saved.Thread, a.Method, saved.Fingerprint, p.connection)
	return tag.RowsAffected() == 1, err
}

type guestTask struct{ ID, Admin, Connection, Property, Thread string }

func (q guestTask) fail(ctx context.Context, tx pgx.Tx, reason string) error {
	_, err := tx.Exec(ctx, `WITH failed AS (
        UPDATE guest_messages SET delivery='failed' WHERE operation_id=$1 AND delivery='queued' RETURNING operation_id)
        UPDATE booking_proposals SET outcome='escalated',reason=$2 WHERE id IN (SELECT operation_id FROM failed)`, q.ID, reason)
	return err
}

// Synthetic acceptance and recording the receipt are atomic. A missing
// acknowledgment leaves an uncertain operation which can only be checked.
func (q guestTask) process(ctx context.Context, tx pgx.Tx, now time.Time) error {
	p, err := loadBookingPolicy(ctx, tx, q.Admin, q.Connection, q.Property)
	if errors.Is(err, pgx.ErrNoRows) {
		return q.fail(ctx, tx, "Restore access and verify the mapping before proposing another reply.")
	}
	if err != nil {
		return err
	}
	var saved guestIntent
	var revision int64
	var method b.ConnectionMethod
	var delivery string
	err = tx.QueryRow(ctx, `SELECT p.request,p.revision,p.method,m.delivery FROM booking_proposals p JOIN guest_messages m ON m.operation_id=p.id
        WHERE p.id=$1 AND p.outcome='pending' AND p.workflow='guest.reply' AND m.thread_id=$2 FOR UPDATE OF p,m`, q.ID, q.Thread).
		Scan(&saved, &revision, &method, &delivery)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	reconcile := func() error {
		return p.act(ctx, tx, bookingIntent{ID: q.ID, Workflow: "guest.reply", Operation: b.OpSendMessage}, "reconcile", verifyGuestReceipt)
	}
	if delivery == "uncertain" {
		return reconcile()
	}
	if delivery != "queued" {
		return nil
	}
	t, err := loadGuestThread(ctx, tx, q.Admin, q.Thread)
	if errors.Is(err, pgx.ErrNoRows) {
		return q.fail(ctx, tx, "This conversation expired or is no longer mapped.")
	}
	if err != nil {
		return err
	}
	// Ignore our own pending marker only for this already-queued operation.
	r := p.Routes[b.OpSendMessage]
	r.Pending = false
	r.Effective, r.Reason = p.resolve(r)
	p.Routes[b.OpSendMessage] = r
	if revision != p.Revision || r.Effective != method || saved.Thread != t.ID || t.ConnectionID != p.connection || t.PropertyID != p.property {
		return q.fail(ctx, tx, "Access or routing changed before delivery. Review the original method.")
	}
	// A sweep can wait for other jobs and account locks. Keep a simulated
	// future tick, but never validate a send using a stale sweep timestamp.
	if current := time.Now(); current.After(now) {
		now = current
	}
	if reason := guestReplyReason(t, p, saved.File, now); reason != "" {
		return q.fail(ctx, tx, reason)
	}
	if reason, err := validateScheduledReply(ctx, tx, p, t, q.ID, now); err != nil {
		return err
	} else if reason != "" {
		return q.fail(ctx, tx, reason)
	}
	if saved.Fault == "reject" {
		return q.fail(ctx, tx, "The simulator rejected this reply. Review it before proposing a new one.")
	}
	var terms *bookingOffer
	if method == b.ChannelManager {
		terms = p.Accepted
	}
	_, err = tx.Exec(ctx, `INSERT INTO guest_receipts(operation_id,thread_id,method,terms,fingerprint)
        VALUES($1,$2,$3,$4,$5)`, q.ID, q.Thread, method, terms, saved.Fingerprint)
	if err != nil {
		return err
	}
	if saved.Fault == "lost" {
		_, err = tx.Exec(ctx, `UPDATE guest_messages SET delivery='uncertain' WHERE operation_id=$1`, q.ID)
		return err
	}
	return reconcile()
}

func runGuestInbox(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	rows, err := db.Query(ctx, `SELECT p.id,c.manager_id,c.id,p.property_id,m.thread_id FROM guest_messages m
        JOIN booking_proposals p ON p.id=m.operation_id JOIN booking_connections c ON c.id=p.connection_id
        WHERE m.delivery IN ('queued','uncertain') ORDER BY p.created_at`)
	tasks, err := collect(rows, err, pgx.RowToStructByPos[guestTask])
	if err != nil {
		return err
	}
	var failures []error
	for _, q := range tasks {
		if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return q.process(ctx, tx, now) }); err != nil {
			failures = append(failures, err)
		}
	}
	// Hide expired threads immediately on reads, then erase private content
	// and both copies of an emailed file. Keep identities for deduplication.
	_, err = db.Exec(ctx, `WITH expired AS (
        UPDATE guest_threads SET purged=true,guest='',participant='' WHERE NOT purged AND retain_until<=$1 RETURNING id
    ), drafts AS (
        UPDATE booking_host_actions SET fields='{}',receipt=CASE WHEN receipt IS NOT NULL THEN 'expired' END,
            checked_at=coalesce(checked_at,clock_timestamp()),outcome=coalesce(outcome,'expired')
        WHERE thread_id IN (SELECT id FROM expired)
    ), cleared AS (
        UPDATE guest_messages SET body='',author='' WHERE thread_id IN (SELECT id FROM expired) RETURNING id
    ), notices AS (
        UPDATE booking_email_notices SET details=details-'Text'-'Author'-'Participant' WHERE guest_message_id IN (SELECT id FROM cleared) RETURNING id
    ), mail_files AS (
        DELETE FROM booking_email_files WHERE notice_id IN (SELECT id FROM notices)
    ) DELETE FROM guest_files WHERE message_id IN (SELECT id FROM cleared)`, now)
	return errors.Join(append(failures, err)...)
}
