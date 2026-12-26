package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/jpeg"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Use matched routes, so an inspector cannot inherit a new API intended for
// existing roles just because its handler checks only for worker restrictions.
func inspectionRoute(pattern string) bool {
	switch pattern {
	case "GET /api/v1/workspace", "GET /api/v1/workspace/{kind}", "PUT /api/v1/workspace/favorites", "GET /api/v1/schedule-notifications", "PUT /api/v1/notifications/{id}/read",
		"GET /api/v1/session", "POST /api/v1/session/role", "POST /api/v1/native/session/role", "GET /api/v1/inspections", "POST /api/v1/inspections":
		return true
	}
	return false
}

const inspectionScope = ` FROM inspections i JOIN jobs j ON j.id=i.job_id
 JOIN property_members m ON m.property_id=j.property_id AND m.user_id=$1
 JOIN properties p ON p.id=j.property_id JOIN users u ON u.id=i.inspector
 WHERE j.withdrawn_at IS NULL AND ($2 IN ('manager','owner') OR ($2='worker' AND j.worker_id=$1) OR ($2='inspector' AND i.inspector=$1))`

type inspectionChange struct {
	Operation string `json:"operation"`
	ID        string `json:"id"`
	Job       string `json:"job"`
	Inspector string `json:"inspector"`
	Required  bool   `json:"required"`
	Action    string `json:"action"`
	Note      string `json:"note"`
	Severity  string `json:"severity"`
	Photo     []byte `json:"photo"`
}

func (a *app) inspections(w http.ResponseWriter, r *http.Request, u user) {
	ctx := r.Context()
	if r.Method == "GET" {
		var records, people json.RawMessage
		err := a.db.QueryRow(ctx, `SELECT coalesce(jsonb_agg(q),'[]') FROM (
 SELECT i.id,i.job_id,(SELECT scheduled_at FROM job_plans WHERE job_id=j.id) AS scheduled_at,i.required,i.standards,i.state,i.created_at,j.title,p.name property,u.name inspector,
 ARRAY(SELECT jsonb_build_object('operation',e.operation,'action',e.action,'note',e.note,'severity',e.severity,'at',e.created_at,'author',author.name,'photo',encode(e.photo,'base64'))
 FROM inspection_events e JOIN users author ON author.id=e.actor WHERE e.inspection=i.id AND ($2<>'owner' OR e.action IN ('passed','returned','corrected')) ORDER BY e.created_at) history`+inspectionScope+` ORDER BY i.created_at DESC) q`, u.ID, u.Role).Scan(&records)
		if err == nil && u.Role == "manager" {
			err = a.db.QueryRow(ctx, `SELECT coalesce(jsonb_agg(q),'[]') FROM (
 SELECT p.name property,j.title,j.id job,u.name,u.id FROM property_members m JOIN properties p ON p.id=m.property_id JOIN jobs j ON j.property_id=p.id
 JOIN property_members other ON other.property_id=p.id JOIN users u ON u.id=other.user_id AND u.role='inspector'
 WHERE m.user_id=$1 AND j.withdrawn_at IS NULL AND independent_review(j.property_id,'inspection',u.id,j.worker_id) ORDER BY p.name,j.title,u.name) q`, u.ID).Scan(&people)
		}
		if err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, 200, map[string]json.RawMessage{"records": records, "people": people})
		return
	}
	var c inspectionChange
	if !readJSONLimit(w, r, &c, 12<<20) {
		return
	}
	c.Note = strings.TrimSpace(c.Note)
	if c.Severity == "" {
		c.Severity = "minor"
	}
	if !validID(c.Operation) || c.Note == "" || len(c.Note) > 4000 || len(c.Photo) > 8<<20 || (c.Severity != "minor" && c.Severity != "major" && c.Severity != "critical") {
		writeError(w, 400, "Check the note, severity and photo size.")
		return
	}
	if len(c.Photo) > 0 {
		if _, err := jpeg.DecodeConfig(bytes.NewReader(c.Photo)); err != nil {
			writeError(w, 400, "Use a JPEG photograph.")
			return
		}
	}
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		if c.Action == "assign" {
			if u.Role != "manager" || !validID(c.Job) || !validID(c.Inspector) {
				return pgx.ErrNoRows
			}
			var id string
			return tx.QueryRow(ctx, `INSERT INTO inspections(id,job_id,assigned_by,inspector,standards,required)
 SELECT $1,j.id,$2,u.id,$5,$6 FROM jobs j JOIN property_members m ON m.property_id=j.property_id AND m.user_id=$2
 JOIN property_members a ON a.property_id=j.property_id JOIN users u ON u.id=a.user_id AND u.role='inspector'
 WHERE j.id=$3 AND u.id=$4 AND j.withdrawn_at IS NULL
 AND independent_review(j.property_id,'inspection',u.id,j.worker_id) FOR SHARE OF j ON CONFLICT(id) DO UPDATE SET id=excluded.id WHERE inspections.assigned_by=excluded.assigned_by AND inspections.job_id=excluded.job_id AND inspections.inspector=excluded.inspector AND inspections.standards=excluded.standards AND inspections.required=excluded.required RETURNING id`, c.Operation, u.ID, c.Job, c.Inspector, c.Note, c.Required).Scan(&id)
		}
		if !validID(c.ID) {
			return pgx.ErrNoRows
		}
		var state string
		if err := tx.QueryRow(ctx, "SELECT i.state"+inspectionScope+" AND i.id=$3 FOR UPDATE OF j,i", u.ID, u.Role, c.ID).Scan(&state); err != nil {
			return err
		}
		var replay bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM inspection_events WHERE inspection=$1 AND operation=$2 AND actor=$3 AND action=$4 AND note=$5 AND severity=$6 AND photo IS NOT DISTINCT FROM $7)`, c.ID, c.Operation, u.ID, c.Action, c.Note, c.Severity, c.Photo).Scan(&replay); err != nil || replay {
			return err
		}
		switch c.Action {
		case "returned", "passed":
			if u.Role != "inspector" || state != "assigned" && state != "corrected" {
				return pgx.ErrNoRows
			}
			var independent bool
			if err := tx.QueryRow(ctx, "SELECT independent_review(j.property_id,'inspection',$1,j.worker_id)"+inspectionScope+" AND i.id=$3", u.ID, u.Role, c.ID).Scan(&independent); err != nil {
				return err
			}
			if !independent {
				return workConflict("Another inspector must review your work.")
			}
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM reservation_jobs r JOIN job_entry_status g ON g.job_id=r.job_id
                WHERE r.inspection_id=$1 AND g.released_by IS NULL)`, c.ID).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return workConflict("Wait for the cleaning to be validated before inspecting.")
			}
		case "corrected":
			if u.Role != "worker" || state != "returned" {
				return pgx.ErrNoRows
			}
		case "maintenance":
		case "message":
			if u.Role == "owner" {
				return pgx.ErrNoRows
			}
		default:
			return pgx.ErrNoRows
		}
		if c.Action != "message" && c.Action != "maintenance" {
			if _, err := tx.Exec(ctx, "UPDATE inspections SET state=$1 WHERE id=$2", c.Action, c.ID); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `INSERT INTO inspection_events(operation,inspection,actor,action,note,severity,photo) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, c.Operation, c.ID, u.ID, c.Action, c.Note, c.Severity, c.Photo)
		if err == nil && tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return err
	})
	var fault *workFault
	if errors.As(err, &fault) {
		writeError(w, fault.status, fault.message)
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		missing(w)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"operation": c.Operation})
}
