package main

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	b "github.com/reve-llc/reve/server/integration"
)

type scheduleDecision struct {
	ID, Decision, Outcome, Reason string
	Hash, Recipient               []byte
	RuleID                        string
	Escalated                     bool
}

func (d scheduleDecision) record(ctx context.Context, tx pgx.Tx, p bookingPolicy, r guestRule, plan guestPlan, decision, reason string, now time.Time) error {
	escalate := decision == "blocked"
	tag, err := tx.Exec(ctx, `UPDATE guest_schedules SET decision=$2,reason=$3,
        deadline=coalesce($4,deadline),escalated_at=CASE WHEN $5 THEN coalesce(escalated_at,$6) ELSE escalated_at END
        WHERE id=$1 AND (decision<>$2 OR reason<>$3 OR deadline<>$4 OR ($5 AND escalated_at IS NULL))`,
		d.ID, decision, reason, nullableDeadline(plan.Deadline), escalate, now)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if decision == "dismissed" || decision == "cancelled" || decision == "replaced" || escalate {
		// Disarm only proposals that have not reached the provider. Never
		// retry a delivery for which there may already be an acknowledgment.
		_, err = tx.Exec(ctx, `WITH stop AS (
            UPDATE guest_messages SET delivery='failed' WHERE operation_id=$1 AND (delivery IS NULL OR delivery='queued')
            RETURNING operation_id)
            UPDATE booking_proposals SET outcome='escalated',reason=$2 WHERE id IN(SELECT operation_id FROM stop)
            AND outcome IN ('approval','manual','pending')`, d.ID, reason)
		if err != nil {
			return err
		}
	}
	return p.audit(ctx, tx, "guest."+decision, map[string]any{"id": d.ID, "workflow": r.Workflow, "version": r.Version, "reason": reason, "escalated": escalate && !d.Escalated})
}

func nullableDeadline(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// The connection lock serializes the sweep, inbox actions and provider
// receipts. No second operation is created while acceptance is uncertain.
func (r guestRule) schedule(ctx context.Context, tx pgx.Tx, p bookingPolicy, c guestContext, zone *time.Location, now time.Time) error {
	plan := r.plan(c, zone)
	var d scheduleDecision
	err := tx.QueryRow(ctx, `SELECT a.id,a.decision,coalesce(m.delivery,b.outcome,''),coalesce(b.reason,''),
        a.context_hash,a.recipient_hash,a.rule_id,a.escalated_at IS NOT NULL FROM guest_schedules a
        LEFT JOIN booking_proposals b ON b.id=a.id LEFT JOIN guest_messages m ON m.operation_id=a.id
        WHERE a.thread_id=$1 AND a.workflow=$2 AND a.decision NOT IN ('cancelled','replaced') FOR UPDATE OF a`,
		c.ID, r.Workflow).Scan(&d.ID, &d.Decision, &d.Outcome, &d.Reason, &d.Hash, &d.Recipient, &d.RuleID, &d.Escalated)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	switch d.Outcome {
	case "confirmed", "uncertain", "declined":
		return nil
	}
	if d.Decision == "dismissed" {
		return nil
	}
	if d.ID != "" && plan.Event != "" && d.RuleID == r.ID && !bytes.Equal(d.Recipient, plan.Recipient[:]) {
		return d.record(ctx, tx, p, r, plan, "blocked", "The recipient changed. Verify the guest before approving a new version.", now)
	}
	if d.ID != "" && (plan.Event == "" || !bytes.Equal(plan.Hash[:], d.Hash)) {
		action := "replaced"
		if plan.Event == "" {
			action = "cancelled"
		}
		if err := d.record(ctx, tx, p, r, guestPlan{}, action, "Stay, recipient or approved template changed.", now); err != nil {
			return err
		}
		d = scheduleDecision{}
	}
	if plan.Event == "" {
		return nil
	}
	if d.ID == "" {
		err = tx.QueryRow(ctx, `INSERT INTO guest_schedules(rule_id,thread_id,workflow,event_id,context_hash,due_at,deadline,decision,assigned_to,recipient_hash)
            VALUES($1,$2,$3,$4,$5,$6,$7,'scheduled',$8,$9) RETURNING id`, r.ID, c.ID, r.Workflow, plan.Event, plan.Hash[:], plan.Due, plan.Deadline, p.admin, plan.Recipient[:]).Scan(&d.ID)
		if err != nil {
			return err
		}
		if err := p.audit(ctx, tx, "guest.scheduled", map[string]any{"id": d.ID, "event": plan.Event, "workflow": r.Workflow, "version": r.Version, "due": plan.Due}); err != nil {
			return err
		}
	}
	if r.Workflow == "inquiry" {
		if answered, err := inquiryAnswered(ctx, tx, c.ID, plan.Due); err != nil {
			return err
		} else if answered {
			return d.record(ctx, tx, p, r, plan, "dismissed", inquiryCovered, now)
		}
	}
	if d.Outcome == "observed" {
		return nil
	}
	block := func(reason string) error { return d.record(ctx, tx, p, r, plan, "blocked", reason, now) }
	if !now.Before(plan.Deadline) {
		return block("Response overdue. Review the provider window and follow up manually.")
	}
	if plan.Reason != "" {
		return block(plan.Reason)
	}
	if d.Outcome == "escalated" || d.Outcome == "failed" {
		return block(d.Reason)
	}
	if d.Outcome != "" {
		return d.record(ctx, tx, p, r, plan, "proposed", "", now)
	}
	if now.Before(plan.Due) {
		return d.record(ctx, tx, p, r, plan, "scheduled", "", now)
	}
	if p.Routes[b.OpSendMessage].Pending {
		return d.record(ctx, tx, p, r, plan, "scheduled", "Waiting for the previous inbox receipt.", now)
	}
	route, reason := r.route(p)
	if reason != "" {
		return block(reason)
	}
	p.Routes = maps.Clone(p.Routes)
	p.Routes[b.OpSendMessage] = route
	if err := sendGuestReply(ctx, tx, p, guestReply{ID: d.ID, ThreadID: c.ID, Body: plan.Body}, "propose"); err != nil {
		return err
	}
	return d.record(ctx, tx, p, r, plan, "proposed", "", now)
}

func runGuestSchedules(ctx context.Context, db *pgxpool.Pool, now time.Time) error {
	rows, err := db.Query(ctx, `SELECT DISTINCT c.manager_id,c.id,r.property_id FROM guest_rules r JOIN booking_connections c ON c.id=r.connection_id`)
	targets, err := collect(rows, err, pgx.RowToStructByPos[reservationScope])
	if err != nil {
		return err
	}
	var failures []error
	for _, s := range targets {
		err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			p, err := loadBookingPolicy(ctx, tx, s.Manager, s.Connection, s.Property)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			return evaluateGuestRules(ctx, tx, p, now)
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func evaluateGuestRules(ctx context.Context, tx pgx.Tx, p bookingPolicy, now time.Time) error {
	zone, err := guestZone(ctx, tx, p)
	if err != nil {
		return err
	}
	rules, err := guestRules(ctx, tx, p)
	if err != nil {
		return err
	}
	threads, err := guestThreads(ctx, tx, p.admin, "", "")
	if err != nil {
		return err
	}
	for _, t := range threads {
		if t.ConnectionID != p.connection || t.PropertyID != p.property {
			continue
		}
		c, err := messageContext(ctx, tx, t)
		if err != nil {
			return err
		}
		for _, r := range rules {
			if err := r.schedule(ctx, tx, p, c, zone, now); err != nil {
				return err
			}
		}
	}
	return nil
}

const inquiryCovered = "An inbox reply already covers this inquiry."

func inquiryAnswered(ctx context.Context, tx pgx.Tx, thread string, due time.Time) (bool, error) {
	var answered bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM guest_messages WHERE thread_id=$1
		AND delivery IN ('confirmed','uncertain') AND sent_at>=$2)`, thread, due).Scan(&answered)
	return answered, err
}

// Called immediately before dispatch, including proposals approved through
// the inbox after the last scheduler tick. Receipt checks bypass this path.
func validateScheduledReply(ctx context.Context, tx pgx.Tx, p bookingPolicy, t guestThread, id string, now time.Time) (string, error) {
	var workflow, decision, body string
	var hash []byte
	err := tx.QueryRow(ctx, `SELECT a.workflow,a.context_hash,a.decision,m.body FROM guest_schedules a
        JOIN guest_messages m ON m.operation_id=a.id WHERE a.id=$1 AND a.thread_id=$2`, id, t.ID).Scan(&workflow, &hash, &decision, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	rules, err := guestRules(ctx, tx, p)
	if err != nil {
		return "", err
	}
	c, err := messageContext(ctx, tx, t)
	if err != nil {
		return "", err
	}
	zone, err := guestZone(ctx, tx, p)
	if err != nil {
		return "", err
	}
	for _, r := range rules {
		if r.Workflow != workflow {
			continue
		}
		plan := r.plan(c, zone)
		if workflow == "inquiry" && plan.Event != "" {
			if answered, err := inquiryAnswered(ctx, tx, t.ID, plan.Due); err != nil {
				return "", err
			} else if answered {
				d := scheduleDecision{ID: id}
				return inquiryCovered, d.record(ctx, tx, p, r, plan, "dismissed", inquiryCovered, now)
			}
		}
		if decision != "proposed" || plan.Event == "" || !bytes.Equal(hash, plan.Hash[:]) || plan.Body != body ||
			now.Before(plan.Due) || !now.Before(plan.Deadline) || plan.Reason != "" {
			break
		}
		route, reason := r.route(p)
		if reason != "" {
			return reason, nil
		}
		if route.Mode == "automatic" {
			var count int
			err := tx.QueryRow(ctx, `SELECT count(*) FROM guest_receipts g JOIN booking_proposals b ON b.id=g.operation_id
                WHERE b.connection_id=$1 AND b.property_id=$2 AND b.mode='automatic'
                AND g.received_at>=date_trunc('day',$3::timestamptz,'UTC')`, p.connection, p.property, now).Scan(&count)
			if err != nil {
				return "", err
			}
			if count >= route.DailyLimit {
				return "Daily automatic reply limit reached. Review manually.", nil
			}
		}
		return "", nil
	}
	return "The approved template, stay, recipient or response window changed. Check the schedule.", nil
}
