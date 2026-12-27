package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	b "github.com/reve-llc/reve/server/integration"
)

type guestRuleChange struct {
	Action string    `json:"action"`
	Rule   guestRule `json:"rule"`
	ID     string    `json:"id"`
}

type guestScheduleRow struct {
	ID        string     `json:"id"`
	Workflow  string     `json:"workflow"`
	Version   int64      `json:"version"`
	Thread    string     `json:"thread"`
	Unit      string     `json:"unit"`
	Admin     string     `json:"admin"`
	Due       time.Time  `json:"due"`
	Deadline  time.Time  `json:"deadline"`
	Outcome   string     `json:"outcome"`
	Reason    string     `json:"reason"`
	Escalated *time.Time `json:"escalated"`
}

type guestRuleView struct {
	Native    bool               `json:"native,omitempty"`
	Zone      string             `json:"zone"`
	Mode      string             `json:"mode"`
	Rules     []guestRule        `json:"rules"`
	Schedules []guestScheduleRow `json:"schedules"`
}

func (in guestRuleChange) apply(ctx context.Context, tx pgx.Tx, p bookingPolicy) error {
	switch in.Action {
	case "save":
		r := in.Rule
		if err := r.validate(); err != nil {
			return err
		}
		var version int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(version),0) FROM guest_rules
            WHERE connection_id=$1 AND property_id=$2 AND workflow=$3`, p.connection, p.property, r.Workflow).Scan(&version); err != nil {
			return err
		}
		if version != r.Version {
			return workConflict("The template changed. Refresh and review the current version.")
		}
		r.Version++
		if _, err := tx.Exec(ctx, `INSERT INTO guest_rules(connection_id,property_id,workflow,version,settings,actor)
            VALUES($1,$2,$3,$4,$5,$6)`, p.connection, p.property, r.Workflow, r.Version, r.Settings, p.admin); err != nil {
			return err
		}
		if err := p.audit(ctx, tx, "guest.rule", map[string]any{"workflow": r.Workflow, "version": r.Version, "approved": r.Settings.Approved, "mode": r.Settings.Mode}); err != nil {
			return err
		}
		return evaluateGuestRules(ctx, tx, p, time.Now())
	case "dismiss":
		if !validID(in.ID) {
			return invalidBooking("Select a blocked schedule.")
		}
		tag, err := tx.Exec(ctx, `UPDATE guest_schedules a SET decision='dismissed',reason='Reviewed by the assigned Admin.'
            FROM guest_rules r WHERE r.id=a.rule_id AND a.assigned_to=$1 AND a.id=$2 AND r.connection_id=$3
            AND r.property_id=$4 AND a.decision='blocked'`, p.admin, in.ID, p.connection, p.property)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return workConflict("Refresh and review the current schedule.")
		}
		return p.audit(ctx, tx, "guest.dismissed", map[string]string{"id": in.ID})
	}
	return invalidBooking("Choose a template or blocked message.")
}

func (a *app) guestAutomation(w http.ResponseWriter, r *http.Request, u user) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !requireManager(w, u) {
		return
	}
	if r.Header.Get("X-Reve-Profile") != u.ID {
		writeError(w, 409, "Reload your current workspace.")
		return
	}
	connection, property := r.PathValue("id"), r.URL.Query().Get("propertyId")
	if !validID(connection) || !validID(property) {
		missing(w)
		return
	}
	var in guestRuleChange
	mutate := r.Method == http.MethodPost
	if mutate && !readJSON(w, r, &in) {
		return
	}
	var view guestRuleView
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		p, err := loadBookingPolicy(ctx, tx, u.ID, connection, property)
		if err != nil {
			return err
		}
		if mutate {
			if err := in.apply(ctx, tx, p); err != nil {
				return err
			}
		}
		zone, err := guestZone(ctx, tx, p)
		if err != nil {
			return err
		}
		view.Native = p.Native
		view.Zone = zone.String()
		view.Mode = p.Routes[b.OpSendMessage].Mode
		view.Rules, err = guestRules(ctx, tx, p)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT s.id,s.workflow,r.version,t.id,u.name,admin.name,s.due_at,s.deadline,
            CASE WHEN s.decision='proposed' THEN coalesce(m.delivery,b.outcome,s.decision) ELSE s.decision END,
            coalesce(nullif(s.reason,''),b.reason,''),s.escalated_at
            FROM guest_schedules s JOIN guest_rules r ON r.id=s.rule_id
            JOIN guest_threads t ON t.id=s.thread_id JOIN booking_units u ON u.id=t.unit_id
            JOIN users admin ON admin.id=s.assigned_to
            LEFT JOIN booking_proposals b ON b.id=s.id LEFT JOIN guest_messages m ON m.operation_id=s.id
            WHERE r.connection_id=$1 AND r.property_id=$2 AND s.assigned_to=$3 AND NOT t.purged AND t.retain_until>now()
            AND EXISTS(SELECT FROM booking_mappings a JOIN booking_listings l ON l.id=a.listing_key
                WHERE a.unit_id=t.unit_id AND a.ended_at IS NULL AND l.connection_id=$1 AND l.state='confirmed')
            ORDER BY (s.decision='blocked') DESC,(s.decision IN('scheduled','proposed') AND m.delivery IS DISTINCT FROM 'confirmed') DESC,s.deadline,s.id`,
			connection, property, u.ID)
		view.Schedules, err = collect(rows, err, pgx.RowToStructByPos[guestScheduleRow])
		return err
	})
	writeRecord(w, view, err)
}
