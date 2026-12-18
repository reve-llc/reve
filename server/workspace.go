package main

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Scope queries bind $1 to the session user ID and $2 to the role loaded from
// the database. Property membership is always required. Worker visibility is
// derived from assignment and never implied by membership alone.
const (
	propertyMember  = `EXISTS (SELECT FROM property_members m WHERE m.property_id = p.id AND m.user_id = $1)`
	propertyVisible = propertyMember + ` AND ($2 <> 'worker' OR EXISTS (
		SELECT FROM jobs j WHERE j.property_id = p.id AND j.worker_id = $1))`
	jobVisible   = propertyMember + ` AND ($2 <> 'worker' OR j.worker_id = $1)`
	mediaVisible = propertyMember + ` AND ($2 <> 'worker' OR j.worker_id = $1)`
	chatVisible  = propertyMember + ` AND ($2 = 'manager' OR
		($2 = 'owner' AND c.job_id IS NULL) OR ($2 = 'worker' AND j.worker_id = $1))`
)

type property struct {
	ID                 string `json:"id" db:"id"`
	Name               string `json:"name" db:"name"`
	AccessInstructions string `json:"accessInstructions" db:"access_instructions"`
}

type job struct {
	ID                 string `json:"id" db:"id"`
	Title              string `json:"title" db:"title"`
	PropertyID         string `json:"propertyId" db:"property_id"`
	PropertyName       string `json:"propertyName" db:"property_name"`
	AccessInstructions string `json:"accessInstructions" db:"access_instructions"`
	WorkerName         string `json:"workerName" db:"worker_name"`
}

func getSession(w http.ResponseWriter, _ *http.Request, account user) {
	writeJSON(w, http.StatusOK, sessionResult{User: account})
}

func (a *app) listProperties(w http.ResponseWriter, r *http.Request, account user) {
	rows, err := a.db.Query(r.Context(), `SELECT p.id, p.name, p.access_instructions FROM properties p
		WHERE `+propertyVisible+` ORDER BY p.name, p.id`, account.ID, account.Role)
	result, err := collect(rows, err, pgx.RowToStructByName[property])
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *app) getProperty(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var result property
	err := a.db.QueryRow(r.Context(), `SELECT p.id, p.name, p.access_instructions FROM properties p
		WHERE `+propertyVisible+` AND p.id = $3`, account.ID, account.Role, id).
		Scan(&result.ID, &result.Name, &result.AccessInstructions)
	writeRecord(w, result, err)
}

const jobQuery = `SELECT j.id,j.title,p.id AS property_id,p.name AS property_name,p.access_instructions,u.name AS worker_name
	FROM jobs j JOIN properties p ON p.id = j.property_id JOIN users u ON u.id = j.worker_id
	WHERE ` + jobVisible

func (a *app) listJobs(w http.ResponseWriter, r *http.Request, account user) {
	query := jobQuery
	args := []any{account.ID, account.Role}
	if selected := r.URL.Query().Get("propertyId"); selected != "" {
		if !validID(selected) {
			writeError(w, http.StatusBadRequest, "Invalid property identifier.")
			return
		}
		query += ` AND p.id = $3`
		args = append(args, selected)
	}
	rows, err := a.db.Query(r.Context(), query+` ORDER BY p.name, j.title, j.id`, args...)
	result, err := collect(rows, err, pgx.RowToStructByName[job])
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *app) getJob(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	rows, err := a.db.Query(r.Context(), jobQuery+` AND j.id = $3`, account.ID, account.Role, id)
	if err != nil {
		serverError(w, err)
		return
	}
	result, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[job])
	writeRecord(w, result, err)
}

type conversation struct {
	ID         string  `json:"id"`
	PropertyID string  `json:"propertyId"`
	JobID      *string `json:"jobId,omitempty"`
	Subject    string  `json:"subject"`
}

func (a *app) getConversation(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var result conversation
	err := a.db.QueryRow(r.Context(), `SELECT c.id,c.property_id,c.job_id,c.subject
		FROM conversations c JOIN properties p ON p.id = c.property_id LEFT JOIN jobs j ON j.id = c.job_id
		WHERE `+chatVisible+` AND c.id = $3`, account.ID, account.Role, id).
		Scan(&result.ID, &result.PropertyID, &result.JobID, &result.Subject)
	writeRecord(w, result, err)
}

func (a *app) getMedia(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var key, contentType string
	err := a.db.QueryRow(r.Context(), `SELECT media.object_key,media.content_type
		FROM media JOIN properties p ON p.id = media.property_id LEFT JOIN jobs j ON j.id = media.job_id
		WHERE `+mediaVisible+` AND media.id = $3`, account.ID, account.Role, id).Scan(&key, &contentType)
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	if a.objects == nil {
		writeError(w, http.StatusServiceUnavailable, "Media storage is unavailable.")
		return
	}
	object, err := a.objects.open(r.Context(), key, r.Header.Get("Range"), r.Method == http.MethodHead)
	switch {
	case errors.Is(err, errObjectMissing):
		missing(w)
		return
	case errors.Is(err, errObjectRange):
		writeError(w, http.StatusRequestedRangeNotSatisfiable, "The requested byte range is unavailable.")
		return
	case err != nil:
		serverError(w, err)
		return
	}
	if object.body != nil {
		defer object.body.Close()
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	if object.length != nil {
		w.Header().Set("Content-Length", fmt.Sprint(*object.length))
	}
	status := http.StatusOK
	if object.contentRange != "" {
		w.Header().Set("Content-Range", object.contentRange)
		status = http.StatusPartialContent
	}
	w.WriteHeader(status)
	if object.body != nil && r.Method != http.MethodHead {
		copyMedia(w, object.body)
	}
}

func collect[T any](rows pgx.Rows, err error, scan pgx.RowToFunc[T]) ([]T, error) {
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]T{}, rows, scan)
}

func writeRecord(w http.ResponseWriter, value any, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		missing(w)
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, value)
	}
}
