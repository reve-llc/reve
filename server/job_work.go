package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	workInProgress = "in_progress"
	workBlocked    = "blocked"
	workFlagged    = "flagged"
	workCompleted  = "completed"
	workException  = "exception"
)

type jobWork struct {
	Attempt        int                   `json:"attempt"`
	State          string                `json:"state"`
	CompletedSteps int                   `json:"completedSteps"`
	CompletedAt    *time.Time            `json:"completedAt,omitempty"`
	CheckinOutcome *string               `json:"checkinOutcome,omitempty"`
	Reference      *walkthroughReference `json:"reference,omitempty"`
	Evidence       []workEvidence        `json:"evidence"`
	History        []workEvent           `json:"history"`
	Supplies       jobSupplies           `json:"supplies"`
	Visit          jobVisit              `json:"visit"`
	EntryGate      *entryGate            `json:"entryGate,omitempty"`
}

type workEvidence struct {
	MediaID     string `json:"mediaId"`
	OperationID string `json:"operationId"`
	Attempt     int    `json:"attempt"`
	Step        int    `json:"step"`
	Kind        string `json:"kind"`
}

type workEvent struct {
	ReportID string    `json:"reportId,omitempty"`
	Attempt  int       `json:"attempt"`
	Kind     string    `json:"kind"`
	Actor    string    `json:"actor"`
	Note     string    `json:"note"`
	At       time.Time `json:"at"`
}

type workTarget struct {
	task         bool
	propertyID   string
	steps        []checklistStep
	work         jobWork
	checkout     bool
	entryBlocked bool
}

type workFault struct {
	status  int
	message string
}

func (e *workFault) Error() string { return e.message }

func workConflict(message string) error { return &workFault{http.StatusConflict, message} }

func (a *app) respondWork(w http.ResponseWriter, r *http.Request, account user, id string, err error) {
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	result, err := a.readJobWork(r.Context(), account, id)
	writeRecord(w, result, err)
}

func (a *app) readJobWork(ctx context.Context, account user, id string) (jobWork, error) {
	var work jobWork
	var policy fulfillmentPolicy
	err := a.db.QueryRow(ctx, `SELECT COALESCE(w.attempt,1),COALESCE(w.state,'in_progress'),
		COALESCE(w.completed_steps,0),w.completed_at,`+referenceRecord+`,
		CASE WHEN w.state='completed' THEN CASE plan.checkin_mode
			WHEN 'staffed' THEN 'staffed_handoff' WHEN 'self' THEN 'ready_for_self_checkin' END END,
		COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'mediaId',e.media_id,'operationId',o.operation_id,'attempt',o.attempt,
			'step',o.step_index,'kind',o.evidence_kind) ORDER BY o.id)
			FROM job_work_operations o JOIN job_work_evidence e ON e.operation_id=o.id
			WHERE o.job_id=j.id AND o.accepted_at IS NOT NULL),'[]'::jsonb),
		COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'reportId',CASE WHEN o.kind IN ('block','flag') THEN o.id::text END,
			'attempt',o.attempt,'kind',o.kind,'actor',u.name,'note',o.note,'at',o.accepted_at) ORDER BY o.id)
			FROM job_work_operations o JOIN users u ON u.id=o.actor_id
			WHERE o.job_id=j.id AND o.accepted_at IS NOT NULL
			AND o.kind IN ('block','flag','resume','rework','exception','exception_release')),'[]'::jsonb),
		`+jobSupplySnapshot+`,
		COALESCE((SELECT jsonb_object_agg(kind, occurred_at)
			FROM job_visit_events WHERE job_id=j.id),'{}'::jsonb),`+entryGateRecord+`,p.fulfillment_policy
		FROM jobs j JOIN properties p ON p.id=j.property_id LEFT JOIN job_plans plan ON plan.job_id=j.id
		LEFT JOIN checklist_versions v ON v.id=plan.checklist_version_id `+referenceJoin+` LEFT JOIN job_work w ON w.job_id=j.id WHERE `+jobVisible+` AND j.id=$3`, account.ID, account.Role, id).
		Scan(&work.Attempt, &work.State, &work.CompletedSteps, &work.CompletedAt, &work.Reference, &work.CheckinOutcome,
			&work.Evidence, &work.History, &work.Supplies, &work.Visit, &work.EntryGate, &policy)
	if err == nil {
		work.Supplies.applyPurchaseEligibility(policy)
	}
	return work, err
}

func (a *app) getJobWork(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if ok {
		a.respondWork(w, r, account, id, nil)
	}
}

func lockWorkTarget(ctx context.Context, tx pgx.Tx, account user, id string) (workTarget, error) {
	var target workTarget
	// Lock the job before reading mutable work state. Under READ COMMITTED the
	// second statement sees the result of the previous transaction holding this lock.
	err := tx.QueryRow(ctx, `SELECT p.id,plan.task_instructions IS NOT NULL,`+assignedSteps+`,`+referenceRecord+`,plan.checkout_access_method IS NOT NULL
		FROM jobs j JOIN properties p ON p.id=j.property_id
		JOIN job_plans plan ON plan.job_id=j.id LEFT JOIN checklist_versions v ON v.id=plan.checklist_version_id
		`+referenceJoin+` WHERE `+jobVisible+` AND j.id=$3 FOR UPDATE OF j`, account.ID, account.Role, id).
		Scan(&target.propertyID, &target.task, &target.steps, &target.work.Reference, &target.checkout)
	if err != nil {
		return target, err
	}
	err = tx.QueryRow(ctx, `SELECT COALESCE(w.attempt,1),COALESCE(w.state,'in_progress'),
		COALESCE(w.completed_steps,0),w.completed_at,
		EXISTS (SELECT FROM job_entry_status gate WHERE gate.job_id=j.id AND gate.released_by IS NULL)
		FROM jobs j LEFT JOIN job_work w ON w.job_id=j.id WHERE j.id=$1`, id).
		Scan(&target.work.Attempt, &target.work.State, &target.work.CompletedSteps, &target.work.CompletedAt, &target.entryBlocked)
	return target, err
}

type workOperation struct {
	id       int64
	accepted bool
}

type operationInput struct {
	ID      string `json:"operationId"`
	Attempt int    `json:"attempt"`
	Kind    string `json:"kind"`
	Step    *int   `json:"step,omitempty"`
	Note    string `json:"note,omitempty"`
}

func reserveWorkOperation(ctx context.Context, tx pgx.Tx, actor, job string, input operationInput, evidenceKind *string, fingerprint []byte) (workOperation, error) {
	var operation workOperation
	err := tx.QueryRow(ctx, `INSERT INTO job_work_operations(actor_id,operation_id,job_id,attempt,kind,fingerprint,
		step_index,evidence_kind,note) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (actor_id,operation_id) DO NOTHING RETURNING id`,
		actor, input.ID, job, input.Attempt, input.Kind, fingerprint, input.Step, evidenceKind, input.Note).Scan(&operation.id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return operation, err
	}
	var existingJob string
	var prior []byte
	err = tx.QueryRow(ctx, `SELECT id,job_id,fingerprint,accepted_at IS NOT NULL
		FROM job_work_operations WHERE actor_id=$1 AND operation_id=$2`, actor, input.ID).
		Scan(&operation.id, &existingJob, &prior, &operation.accepted)
	if err == nil && (existingJob != job || !bytes.Equal(prior, fingerprint)) {
		return workOperation{}, workConflict("This operation ID was already used for different work.")
	}
	return operation, err
}

func acceptWorkOperation(ctx context.Context, tx pgx.Tx, operationID int64) error {
	_, err := tx.Exec(ctx, `UPDATE job_work_operations SET accepted_at=now() WHERE id=$1`, operationID)
	return err
}

func (a *app) updateJobWork(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	id = strings.ToLower(id)
	var input struct {
		operationInput
		ReportID string `json:"reportId,omitempty"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	input.ID = strings.ToLower(input.ID)
	input.Note = strings.TrimSpace(input.Note)
	roles := map[string]string{
		"step": "worker", "block": "worker", "flag": "worker",
		"resume": "manager", "rework": "manager", "exception": "manager", exceptionRelease: "manager",
	}
	role, recognized := roles[input.Kind]
	if !recognized || !validID(input.ID) || input.Attempt <= 0 ||
		(input.Kind == "step" && (input.Step == nil || *input.Step < 0 || input.Note != "")) ||
		(input.Kind != "step" && (input.Step != nil || input.Note == "" || len(input.Note) > 2000)) {
		writeError(w, http.StatusBadRequest, "Choose a valid checklist action and include a note for any report or decision.")
		return
	}
	if account.Role != role {
		writeError(w, http.StatusForbidden, "This action is unavailable in your workspace.")
		return
	}
	payload, _ := json.Marshal(input)
	fingerprint := sha256.Sum256(payload)
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		target, err := lockWorkTarget(ctx, tx, account, id)
		if err != nil {
			return err
		}
		operation, err := reserveWorkOperation(ctx, tx, account.ID, id, input.operationInput, nil, fingerprint[:])
		if err != nil || operation.accepted {
			return err
		}
		if input.Attempt != target.work.Attempt {
			return workConflict("The manager requested rework. Open the updated checklist.")
		}
		if role == "manager" {
			// Older clients can decide only the first report of an attempt.
			// After resume, require the exact report displayed for review.
			var current bool
			err := tx.QueryRow(ctx, `SELECT COALESCE(max(id)::text=$3,false) OR ($3='' AND count(*)=1)
				FROM job_work_operations WHERE job_id=$1 AND attempt=$2
				AND accepted_at IS NOT NULL AND kind IN ('flag','block')`, id, input.Attempt, input.ReportID).Scan(&current)
			if err != nil {
				return err
			}
			if !current {
				return workConflict("The report changed. Refresh the job before deciding.")
			}
		}
		if err := applyWorkAction(ctx, tx, id, &target, input.operationInput); err != nil {
			return err
		}
		if err := saveWork(ctx, tx, id, target); err != nil {
			return err
		}
		return acceptWorkOperation(ctx, tx, operation.id)
	})
	a.respondWork(w, r, account, id, err)
}

func saveWork(ctx context.Context, tx pgx.Tx, id string, target workTarget) error {
	work := target.work
	if _, err := tx.Exec(ctx, `INSERT INTO job_work(job_id,attempt,state,completed_steps,completed_at)
			VALUES ($1,$2,$3,$4,CASE WHEN $3='completed' THEN now() END) ON CONFLICT (job_id) DO UPDATE
			SET attempt=excluded.attempt,state=excluded.state,completed_steps=excluded.completed_steps,
				completed_at=excluded.completed_at`, id, work.Attempt, work.State, work.CompletedSteps); err != nil {
		return err
	}
	if work.State == workCompleted {
		var serviceType string
		err := tx.QueryRow(ctx, `SELECT COALESCE(t.service_type,'task') FROM job_plans plan
				LEFT JOIN checklist_versions v ON v.id=plan.checklist_version_id LEFT JOIN checklist_templates t ON t.id=v.template_id
				WHERE plan.job_id=$1`, id).Scan(&serviceType)
		if err != nil {
			return err
		}
		if err := notifyPropertyOwners(ctx, tx, target.propertyID, "service_completed", id, serviceType); err != nil {
			return err
		}
	}
	return nil
}

func hasCapture(ctx context.Context, tx pgx.Tx, job string, attempt, index int, kind string) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM job_work_operations o
 JOIN job_work_evidence e ON e.operation_id=o.id
 WHERE o.job_id=$1 AND o.attempt=$2 AND o.step_index=$3 AND o.evidence_kind=$4
 AND o.accepted_at IS NOT NULL)`, job, attempt, index, kind).Scan(&found)
	return found, err
}

func applyWorkAction(ctx context.Context, tx pgx.Tx, job string, target *workTarget, input operationInput) error {
	work := &target.work
	if input.Kind == "step" || input.Kind == "block" || input.Kind == "flag" {
		if work.State != workInProgress {
			return workConflict("This job is no longer available for checklist work.")
		}
	} else if work.State != workBlocked && work.State != workFlagged {
		return workConflict("This job is no longer waiting for a manager decision.")
	}

	if input.Kind == "resume" || input.Kind == "rework" || input.Kind == "step" {
		var blocked bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM worker_claims
			WHERE job_id=$1 AND blocks_readiness AND resolution IS NULL)`, job).Scan(&blocked)
		if err != nil {
			return err
		}
		if blocked {
			return workConflict("Complete the readiness-blocking supply or repair claim before continuing.")
		}
	}
	switch input.Kind {
	case "step":
		step, err := currentWorkStep(*target, *input.Step)
		if err != nil {
			return err
		}
		if !target.task {
			if len(step.RequiredEvidence) != 1 {
				return workConflict("Refresh the workflow before continuing.")
			}
			kind := step.RequiredEvidence[0]
			accepted, err := hasCapture(ctx, tx, job, input.Attempt, *input.Step, kind)
			if err != nil {
				return err
			}
			if !accepted {
				return workConflict("Capture a " + kind + " for this step.")
			}
		}
		work.CompletedSteps++
		if work.CompletedSteps == len(target.steps) {
			if err := checkStockCompletion(ctx, tx, job, work.Attempt); err != nil {
				return err
			}
			work.State = workCompleted
		}
	case "block":
		work.State = workBlocked
	case "flag":
		work.State = workFlagged
	case "resume":
		work.State = workInProgress
	case "rework":
		work.Attempt++
		work.CompletedSteps = 0
		work.State = workInProgress
	case exceptionRelease:
		if !target.checkout {
			return workConflict("Only guest checkout can release cleaning by exception.")
		}
		work.State = workException
	case "exception":
		var repair bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM worker_claims
			WHERE follow_up_job_id=$1 AND kind='repair' AND tracked AND resolution IS NULL)`, job).Scan(&repair); err != nil {
			return err
		}
		if repair {
			return workConflict("Resume or request rework so the technician can complete the repair.")
		}
		work.State = workException
	}
	return nil
}

func currentWorkStep(target workTarget, index int) (checklistStep, error) {
	if target.entryBlocked {
		return checklistStep{}, workConflict("Wait for the server to confirm that entry is released.")
	}
	if target.work.State != workInProgress || index != target.work.CompletedSteps ||
		index < 0 || index >= len(target.steps) {
		if target.work.CompletedSteps < len(target.steps) && target.steps[target.work.CompletedSteps].PreEntry {
			return checklistStep{}, workConflict("Complete the exterior photo step before starting indoor work.")
		}
		return checklistStep{}, workConflict("Open the current checklist step before continuing.")
	}
	return target.steps[index], nil
}

func blockForFulfillment(ctx context.Context, tx pgx.Tx, account user, job, operationID string) error {
	target, err := lockWorkTarget(ctx, tx, account, job)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && target.work.State != workInProgress) {
		return nil
	}
	if err != nil {
		return err
	}
	input := operationInput{ID: operationID, Attempt: target.work.Attempt, Kind: "block",
		Note: "A supply or repair claim blocks property readiness."}
	payload, _ := json.Marshal(input)
	fingerprint := sha256.Sum256(payload)
	operation, err := reserveWorkOperation(ctx, tx, account.ID, job, input, nil, fingerprint[:])
	if err != nil || operation.accepted {
		return err
	}
	if err := applyWorkAction(ctx, tx, job, &target, input); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO job_work(job_id,attempt,state,completed_steps)
		VALUES ($1,$2,$3,$4) ON CONFLICT (job_id) DO UPDATE SET state=excluded.state`,
		job, target.work.Attempt, target.work.State, target.work.CompletedSteps); err != nil {
		return err
	}
	return acceptWorkOperation(ctx, tx, operation.id)
}
