package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type bookingPolicyChange struct {
	Action    string        `json:"action"`
	Revision  int64         `json:"revision"`
	Offer     *bookingOffer `json:"offer"`
	Rule      bookingRule   `json:"rule"`
	ID        string        `json:"id"`
	Body      string        `json:"body"`
	Ambiguous bool          `json:"ambiguous"`
}

type policyAudit struct {
	At     time.Time       `json:"at"`
	Actor  string          `json:"actor"`
	Action string          `json:"action"`
	Detail json.RawMessage `json:"detail"`
}

type bookingPolicyView struct {
	bookingPolicy
	Provider  *providerReadiness `json:"provider,omitempty"`
	History   []policyAudit      `json:"history"`
	Proposals []bookingProposal  `json:"proposals"`
}

func (a *app) bookingPolicy(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if u.Role != "manager" {
		writeError(w, http.StatusForbidden, "Only Admins can set connection policies.")
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, http.StatusConflict, "Reload your current workspace.")
		return
	}
	connection, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	property := r.URL.Query().Get("propertyId")
	var in bookingPolicyChange
	mutate := r.Method == http.MethodPost
	if mutate && !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var v bookingPolicyView
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		p, err := loadBookingPolicy(ctx, tx, u.ID, connection, property)
		if err != nil {
			return err
		}
		if mutate {
			if in.Revision != p.Revision {
				return workConflict("Routing changed. Refresh to review the latest policy.")
			}
			if _, err = tx.Exec(ctx, `INSERT INTO booking_policy(connection_id,property_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, connection, property); err != nil {
				return err
			}
			if err = p.apply(ctx, tx, in); err != nil {
				return err
			}
			p, err = loadBookingPolicy(ctx, tx, u.ID, connection, property)
			if err != nil {
				return err
			}
		}
		v.bookingPolicy = p
		v.Provider = p.providerReadiness()
		rows, err := tx.Query(ctx, `SELECT recorded_at,actor,action,detail FROM booking_policy_history
			WHERE connection_id=$1 AND (property_id=$2 OR property_id IS NULL) ORDER BY id DESC LIMIT 25`, connection, property)
		v.History, err = collect(rows, err, pgx.RowToStructByPos[policyAudit])
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id,operation,method,mode,revision,request,outcome,reason FROM booking_proposals
			WHERE connection_id=$1 AND property_id=$2 AND operation='message.send' AND workflow='pilot.reply'
			ORDER BY outcome IN ('approval','manual','pending') DESC,created_at DESC LIMIT 50`, connection, property)
		v.Proposals, err = collect(rows, err, pgx.RowToStructByPos[bookingProposal])
		return err
	})
	writeRecord(w, v, err)
}

func (p bookingPolicy) audit(ctx context.Context, tx pgx.Tx, action string, detail any) error {
	_, err := tx.Exec(ctx, `INSERT INTO booking_policy_history(connection_id,property_id,actor,action,detail)
		VALUES($1,$2,$3,$4,$5)`, p.connection, p.property, p.admin, action, detail)
	return err
}

func (p bookingPolicy) apply(ctx context.Context, tx pgx.Tx, in bookingPolicyChange) error {
	if p.Native && (in.Action != "rule" || in.Rule.Method != "" && in.Rule.Method != b.Native) {
		return workConflict("Use native Direct rules only. Manage Direct sales in Property listings.")
	}
	var detail any = map[string]bool{}
	switch in.Action {
	case "accept":
		if in.Offer == nil || *in.Offer != p.Offer {
			return workConflict("Review the current price and approve the exact terms for this account.")
		}
		p.Accepted = in.Offer
		detail = p.Offer
	case "revoke":
		if p.Accepted == nil {
			return workConflict("There are no accepted terms.")
		}
		detail = *p.Accepted
		p.Accepted = nil
	case "enable_simulator", "disable_simulator":
		p.Simulator = in.Action == "enable_simulator"
	case "rule":
		r := in.Rule
		old, ok := p.Routes[r.Operation]
		if !ok || r.Operation == b.OpConnect || r.Operation == b.OpDisconnect || r.Operation == b.OpAcknowledge {
			return invalidBooking("Choose a routable operation.")
		}
		if old.Pending && old.Method != r.Method {
			return workConflict("Check pending operations on their original method before switching.")
		}
		if old.Direction == "read" {
			if r.Mode != "automatic" || r.DailyLimit != 0 {
				return invalidBooking("Routine reads run unattended.")
			}
		} else {
			switch r.Mode {
			case "manual", "assisted", "observation":
				if r.DailyLimit != 0 {
					return invalidBooking("Daily limits apply only to automatic actions.")
				}
			case "automatic":
				if r.DailyLimit < 1 || r.DailyLimit > 10000 {
					return invalidBooking("Set an automatic limit of 1 to 10,000 actions per UTC day.")
				}
			default:
				return invalidBooking("Choose a supported action mode.")
			}
		}
		candidate := bookingRoute{bookingRule: r, Direction: old.Direction}
		if method, reason := p.resolve(candidate); r.Method != "" && method == "" {
			return workConflict(reason)
		}
		_, err := tx.Exec(ctx, `INSERT INTO booking_rules(connection_id,property_id,operation,method,mode,daily_limit)
			VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(connection_id,property_id,operation)
			DO UPDATE SET method=excluded.method,mode=excluded.mode,daily_limit=excluded.daily_limit`,
			p.connection, p.property, r.Operation, r.Method, r.Mode, r.DailyLimit)
		if err != nil {
			return err
		}
		detail = r
	case "propose", "approve", "decide", "decline", "reconcile":
		if !validID(in.ID) {
			return invalidBooking("Supply a stable proposal ID.")
		}
		request, err := json.Marshal(pilotReply{Body: in.Body, Ambiguous: in.Ambiguous})
		if err != nil {
			return err
		}
		if in.Action == "propose" && !bookingText(in.Body) {
			return invalidBooking("Enter a short synthetic reply.")
		}
		return p.act(ctx, tx, bookingIntent{ID: in.ID, Workflow: "pilot.reply", Operation: b.OpSendMessage, Request: request, Ambiguous: in.Ambiguous}, in.Action, dispatchPilotReply)
	default:
		return invalidBooking("Choose an access, routing or proposal action.")
	}
	_, err := tx.Exec(ctx, `UPDATE booking_policy SET revision=revision+1,simulator=$3,accepted=$4 WHERE connection_id=$1 AND property_id=$2`, p.connection, p.property, p.Simulator, p.Accepted)
	if err != nil {
		return err
	}
	return p.audit(ctx, tx, in.Action, detail)
}
