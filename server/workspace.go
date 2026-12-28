package main

import (
	"context"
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
		SELECT FROM jobs j WHERE j.property_id = p.id AND j.worker_id = $1 AND j.withdrawn_at IS NULL))`
	jobVisible   = propertyMember + ` AND j.withdrawn_at IS NULL AND ($2 <> 'worker' OR j.worker_id = $1)`
	mediaVisible = propertyMember + ` AND ($2 <> 'worker' OR (j.worker_id = $1 AND j.withdrawn_at IS NULL))`
	chatVisible  = propertyMember + ` AND ($2 = 'manager' OR
		($2 = 'owner' AND c.job_id IS NULL) OR ($2 = 'worker' AND j.worker_id = $1 AND j.withdrawn_at IS NULL))`
)

type property struct {
	ID                 string `json:"id" db:"id"`
	Name               string `json:"name" db:"name"`
	AccessInstructions string `json:"accessInstructions" db:"access_instructions"`
}

type job struct {
	Unassigned           bool                `json:"unassigned,omitempty" db:"unassigned"`
	Kind                 string              `json:"kind,omitempty" db:"kind"`
	Automatic            bool                `json:"automatic,omitempty" db:"automatic"`
	ID                   string              `json:"id" db:"id"`
	Title                string              `json:"title" db:"title"`
	PropertyID           string              `json:"propertyId" db:"property_id"`
	PropertyName         string              `json:"propertyName" db:"property_name"`
	AccessInstructions   string              `json:"accessInstructions" db:"access_instructions"`
	WorkerName           string              `json:"workerName" db:"worker_name"`
	Schedule             *schedule           `json:"schedule,omitempty" db:"schedule"`
	Checklist            *assignedChecklist  `json:"checklist,omitempty" db:"checklist"`
	WorkState            *string             `json:"workState,omitempty" db:"work_state"`
	PickList             []supplyItem        `json:"pickList,omitempty" db:"pick_list"`
	OpenClaims           int                 `json:"openClaims,omitempty" db:"open_claims"`
	SourceClaimJobID     *string             `json:"sourceClaimJobId,omitempty" db:"source_claim_job_id"`
	SourceClaimID        *string             `json:"sourceClaimId,omitempty" db:"source_claim_id"`
	CheckoutAccessMethod *string             `json:"checkoutAccessMethod,omitempty" db:"checkout_access_method"`
	CheckinMode          *string             `json:"checkinMode,omitempty" db:"checkin_mode"`
	EntryGate            *entryGate          `json:"entryGate,omitempty" db:"entry_gate"`
	LinkedCleaningJobs   []linkedTurnoverJob `json:"linkedCleaningJobs,omitempty" db:"linked_cleaning_jobs"`
	LinkedCheckinJobs    []linkedTurnoverJob `json:"linkedCheckinJobs,omitempty" db:"linked_checkin_jobs"`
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

type assignedChecklist struct {
	checklistVersion
	PropertyInstructions string   `json:"propertyInstructions"`
	ProblemSpots         []string `json:"problemSpots"`
}

// A property's exterior step runs first. Its other additions follow the template.
const regularAssignedSteps = `CASE WHEN plan.evidence_steps->0->>'preEntry' = 'true'
	THEN jsonb_build_array(plan.evidence_steps->0) || v.steps || (plan.evidence_steps - 0)
	ELSE v.steps || plan.evidence_steps END`

// Expose task work as one optional-evidence action for existing sync clients.
const assignedSteps = `COALESCE(CASE WHEN plan.task_instructions IS NOT NULL THEN
	jsonb_build_array(jsonb_build_object('title','Task','instructions',plan.task_instructions)) END,
	plan.checkout_steps, plan.checkin_steps, ` + regularAssignedSteps + `)`

const jobQuery = `SELECT j.id,j.title,
	CASE WHEN plan.task_instructions IS NOT NULL THEN 'task' WHEN plan.job_id IS NOT NULL THEN 'workflow' ELSE '' END AS kind,
	(EXISTS(SELECT FROM automatic_jobs auto WHERE auto.job_id=j.id) OR EXISTS(SELECT FROM reservation_jobs r WHERE r.job_id=j.id)) AS automatic,p.id AS property_id,p.name AS property_name,
	COALESCE(plan.access_instructions,p.access_instructions) AS access_instructions,COALESCE(u.name,'Unassigned') AS worker_name,j.worker_id IS NULL AS unassigned,
	CASE WHEN plan.job_id IS NOT NULL THEN jsonb_strip_nulls(jsonb_build_object(
		'accessStart',plan.access_start,'accessEnd',plan.access_end,'scheduledAt',plan.scheduled_at,
		'guestArrivalAt',plan.guest_arrival_at,'leadMinutes',plan.lead_minutes,'dueAt',plan.due_at
	)) END AS schedule,
	CASE WHEN plan.job_id IS NOT NULL THEN jsonb_build_object(
		'id',COALESCE(v.id::text,''),'templateId',COALESCE(t.id::text,''),'title',COALESCE(t.title,'Task'),
		'serviceType',COALESCE(t.service_type,'task'),'version',COALESCE(v.version,0),
		'steps',` + assignedSteps + `,'propertyInstructions',plan.property_instructions,'problemSpots',plan.problem_spots
	) END AS checklist,
	CASE WHEN plan.job_id IS NOT NULL THEN COALESCE(work.state,'in_progress') END AS work_state,
	COALESCE(plan.pick_list,'[]'::jsonb) AS pick_list,
	open_claims.total AS open_claims,
	origin.job_id AS source_claim_job_id,origin.id AS source_claim_id,
	plan.checkout_access_method,plan.checkin_mode,` + entryGateRecord + ` AS entry_gate,
	` + linkedCleaningRecords + ` AS linked_cleaning_jobs,` + linkedCheckinRecords + ` AS linked_checkin_jobs
	FROM jobs j JOIN properties p ON p.id=j.property_id LEFT JOIN users u ON u.id=j.worker_id
	LEFT JOIN job_plans plan ON plan.job_id=j.id LEFT JOIN checklist_versions v ON v.id=plan.checklist_version_id
	LEFT JOIN checklist_templates t ON t.id=v.template_id LEFT JOIN job_work work ON work.job_id=j.id
	LEFT JOIN worker_claims origin ON origin.follow_up_job_id=j.id AND $2='manager'
	CROSS JOIN LATERAL (
		SELECT count(*) AS total FROM worker_claims WHERE $2='manager' AND job_id=j.id AND resolution IS NULL
	) open_claims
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
	rows, err := a.db.Query(r.Context(), query+` ORDER BY CASE WHEN $2='manager' AND (j.worker_id IS NULL OR work.state IN ('blocked','flagged') OR open_claims.total>0) THEN 0 ELSE 1 END, p.name, j.title, j.id`, args...)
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
	result, err := queryJob(r.Context(), a.db, account, id)
	writeRecord(w, result, err)
}

type jobQueryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func queryJob(ctx context.Context, db jobQueryer, account user, id string) (job, error) {
	rows, err := db.Query(ctx, jobQuery+` AND j.id = $3`, account.ID, account.Role, id)
	if err != nil {
		return job{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[job])
}

func (a *app) getMedia(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	var key, contentType string
	err := a.db.QueryRow(r.Context(), `SELECT media.object_key,media.content_type
		FROM media JOIN properties p ON p.id = media.property_id LEFT JOIN jobs j ON j.id = media.job_id
		WHERE `+mediaVisible+` AND media.id = $3 AND media.object_key NOT LIKE 'evidence/stock/%'
		AND (media.private_to_worker IS NULL OR $2='manager' OR media.private_to_worker=$1)`, account.ID, account.Role, id).Scan(&key, &contentType)
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	a.serveMedia(w, r, key, contentType)
}

func (a *app) serveMedia(w http.ResponseWriter, r *http.Request, key, contentType string) {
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
	var hold workdayHold
	if errors.As(err, &hold) {
		writeJSON(w, http.StatusConflict, map[string]string{"code": "workday_hold", "error": hold.Error()})
		return
	}
	var fault *workFault
	if errors.As(err, &fault) {
		writeError(w, fault.status, fault.message)
		return
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		missing(w)
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, value)
	}
}
