package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type bookingProposal struct {
	ID        string             `json:"id"`
	Operation b.Operation        `json:"operation"`
	Method    b.ConnectionMethod `json:"method"`
	Mode      string             `json:"mode"`
	Revision  int64              `json:"revision"`
	Request   json.RawMessage    `json:"request"`
	Outcome   string             `json:"outcome"`
	Reason    string             `json:"reason"`
}

type bookingIntent struct {
	Workflow        string
	ID              string
	Operation       b.Operation
	Request         json.RawMessage
	Ambiguous       bool
	AcceptanceScope string
	Protected       bool
}

// A dispatcher must record a durable intent or a verified local receipt in
// this transaction. Network calls belong to the outbox worker. A status
// check must never send. Return true only for a verified receipt.
type bookingDispatch func(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error)

func (p bookingPolicy) act(ctx context.Context, tx pgx.Tx, in bookingIntent, action string, dispatch bookingDispatch) error {
	r, ok := p.Routes[in.Operation]
	if !ok || r.Direction != "write" || !validID(in.ID) || !bookingText(in.Workflow) {
		return invalidBooking("Choose a supported booking action.")
	}
	var a bookingProposal
	err := tx.QueryRow(ctx, `SELECT method,mode,revision,request,outcome,reason FROM booking_proposals
		WHERE id=$1 AND connection_id=$2 AND property_id=$3 AND operation=$4 AND workflow=$5 FOR UPDATE`,
		in.ID, p.connection, p.property, in.Operation, in.Workflow).Scan(&a.Method, &a.Mode, &a.Revision, &a.Request, &a.Outcome, &a.Reason)
	a.ID, a.Operation = in.ID, in.Operation
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if action == "propose" {
		if err == nil {
			var same bool
			if err = tx.QueryRow(ctx, `SELECT request=$2::jsonb FROM booking_proposals WHERE id=$1`, in.ID, in.Request).Scan(&same); err != nil {
				return err
			}
			if !same {
				return workConflict("This operation already has a different request.")
			}
			return nil
		}
		if p.Revision == 0 {
			if _, err = tx.Exec(ctx, `INSERT INTO booking_policy(connection_id,property_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, p.connection, p.property); err != nil {
				return err
			}
		}
		a.Request, a.Revision, a.Method, a.Mode = in.Request, p.Revision, r.Method, r.Mode
		a.Outcome = "manual"
		switch {
		case in.Ambiguous:
			a.Outcome, a.Reason = "escalated", "Verify the recipient and source."
		case r.Effective == "":
			a.Outcome, a.Reason = "escalated", r.Reason
		case r.Mode == "observation":
			a.Outcome = "observed"
		case r.Mode == "assisted":
			a.Outcome = "approval"
		case r.Mode == "automatic":
			var count int
			err = tx.QueryRow(ctx, `SELECT count(*) FROM booking_proposals WHERE connection_id=$1 AND property_id=$2
				AND operation=$3 AND mode='automatic' AND dispatched_at>=date_trunc('day',now(),'UTC')`,
				p.connection, p.property, in.Operation).Scan(&count)
			if err != nil {
				return err
			}
			if count >= r.DailyLimit {
				a.Outcome, a.Reason = "escalated", "Daily automatic action limit reached."
			} else if in.Protected {
				a.Mode, a.Outcome, a.Reason = "assisted", "approval", "Admin approval required until this unit has been verified and reconciled."
			} else {
				a.Outcome = "pending"
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO booking_proposals(id,connection_id,property_id,operation,method,mode,revision,request,outcome,reason,workflow,acceptance_scope)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,'')::jsonb) ON CONFLICT DO NOTHING`,
			a.ID, p.connection, p.property, a.Operation, a.Method, a.Mode, a.Revision, a.Request, a.Outcome, a.Reason, in.Workflow, in.AcceptanceScope)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return workConflict("Choose a new operation ID.")
		}
	} else {
		if err != nil {
			return err
		}
		switch {
		case action == "decline" && (a.Outcome == "approval" || a.Outcome == "manual"):
			a.Outcome = "declined"
		case action == "reconcile" && a.Outcome == "pending":
			// Check the exact saved transport even if it was revoked.
		case action == "approve" && a.Outcome == "approval" || action == "decide" && a.Outcome == "manual":
			if a.Revision != p.Revision || r.Effective != a.Method || a.Method == "" {
				a.Outcome, a.Reason = "escalated", "Access or routing changed. Review before proposing again."
			} else {
				a.Outcome = "pending"
			}
		case a.Outcome == "confirmed" || a.Outcome == "declined":
			return nil
		default:
			return workConflict("This action is unavailable for the current decision.")
		}
	}
	if a.Outcome == "pending" {
		confirmed, err := dispatch(ctx, tx, p, a, action == "reconcile")
		if errors.Is(err, errHeldReply) {
			a.Outcome, a.Reason = "escalated", "Browser access changed before delivery. The held reply will not be sent."
			err = nil
		}
		if err != nil {
			return err
		}
		if confirmed {
			a.Outcome = "confirmed"
		}
	}
	_, err = tx.Exec(ctx, `UPDATE booking_proposals SET outcome=$2,reason=$3,
		dispatched_at=CASE WHEN $2 IN ('pending','confirmed') THEN COALESCE(dispatched_at,clock_timestamp()) ELSE NULL END WHERE id=$1`, a.ID, a.Outcome, a.Reason)
	if err != nil {
		return err
	}
	return p.audit(ctx, tx, action, map[string]any{"id": a.ID, "method": a.Method, "operation": a.Operation, "mode": a.Mode, "outcome": a.Outcome})
}

// The original manual browser form has no property selector. Once any property
// on the account has a reply rule, require the property-scoped workflow.
// Preserve idempotent retries of the same outbox operation.
func allowDirectBrowserReply(ctx context.Context, tx pgx.Tx, connection, id string) error {
	if !validID(id) {
		return invalidBooking("Provide a stable reply ID.")
	}
	var blocked bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
        SELECT FROM booking_rules WHERE connection_id=$1 AND operation='message.send'
        UNION ALL SELECT FROM booking_proposals WHERE connection_id=$1 AND operation='message.send' AND (outcome='pending' OR id=$2)
        UNION ALL SELECT FROM booking_outbox WHERE browser_id=$1 AND id<>$2
            AND (state IN ('queued','checking') OR (state='review' AND attempts>0)))`, connection, id).Scan(&blocked)
	if err != nil {
		return err
	}
	if blocked {
		return workConflict("Use Routing and costs to check outstanding replies and follow the property’s reply rule.")
	}
	return nil
}

type pilotReply struct {
	Body      string `json:"body"`
	Ambiguous bool   `json:"ambiguous"`
}

var errHeldReply = errors.New("reply held before dispatch")

func dispatchPilotReply(ctx context.Context, tx pgx.Tx, p bookingPolicy, a bookingProposal, check bool) (bool, error) {
	var reply pilotReply
	if err := json.Unmarshal(a.Request, &reply); err != nil {
		return false, err
	}
	if a.Method == b.Browser {
		if check {
			var confirmed, held bool
			err := tx.QueryRow(ctx, `SELECT state='confirmed',state='review' AND attempts=0 FROM booking_outbox WHERE id=$1 AND browser_id=$2 AND reply=$3`, a.ID, p.connection, reply.Body).Scan(&confirmed, &held)
			if err == nil && held {
				return false, errHeldReply
			}
			return confirmed, err
		}
		return false, queueBrowserReply(ctx, tx, p.connection, a.ID, reply.Body)
	}
	if a.Method != b.Simulation && a.Method != b.ChannelManager {
		return false, workConflict("This method has no pilot reply adapter.")
	}
	if !check {
		var terms *bookingOffer
		if a.Method == b.ChannelManager {
			terms = p.Accepted
		}
		if _, err := tx.Exec(ctx, `INSERT INTO booking_mock_replies(operation_id,method,terms,body) VALUES($1,$2,$3,$4)`, a.ID, a.Method, terms, reply.Body); err != nil {
			return false, err
		}
	}
	var confirmed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM booking_mock_replies WHERE operation_id=$1 AND method=$2 AND body=$3)`, a.ID, a.Method, reply.Body).Scan(&confirmed)
	return confirmed, err
}
