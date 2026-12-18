package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type jobVisit struct {
	Arrival   *time.Time `json:"arrival,omitempty"`
	Departure *time.Time `json:"departure,omitempty"`
}

type visitAction struct {
	ID   string    `json:"operationId"`
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
}

func (a *app) recordJobVisit(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	if account.Role != "worker" {
		writeError(w, http.StatusForbidden, "Only the assigned worker can record arrival or departure.")
		return
	}
	var input visitAction
	if !readJSON(w, r, &input) {
		return
	}
	if !validID(input.ID) || (input.Kind != "arrival" && input.Kind != "departure") ||
		input.At.IsZero() || !input.At.Equal(input.At.Truncate(time.Millisecond)) {
		writeError(w, http.StatusBadRequest, "Enter an operation ID and an arrival or departure time with millisecond precision.")
		return
	}
	id = strings.ToLower(id)
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		var visibleJob string
		err := tx.QueryRow(ctx, `SELECT j.id FROM jobs j JOIN properties p ON p.id = j.property_id
			WHERE `+jobVisible+` AND j.id = $3 FOR UPDATE OF j`, account.ID, account.Role, id).Scan(&visibleJob)
		if err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `INSERT INTO job_visit_events (job_id, kind, actor_id, operation_id, occurred_at)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, visibleJob, input.Kind, account.ID, input.ID, input.At)
		if err != nil || result.RowsAffected() == 1 {
			return err
		}

		var savedJob, savedKind string
		var savedAt time.Time
		err = tx.QueryRow(ctx, `SELECT job_id, kind, occurred_at FROM job_visit_events
			WHERE actor_id = $1 AND operation_id = $2`, account.ID, input.ID).Scan(&savedJob, &savedKind, &savedAt)
		if err == nil && savedJob == visibleJob && savedKind == input.Kind && savedAt.Equal(input.At) {
			return nil
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return workConflict("This visit event or operation ID has already been recorded.")
	})
	a.respondWork(w, r, account, id, err)
}
